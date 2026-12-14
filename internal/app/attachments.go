package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
)

const assetsDir = "assets"

var imageExtensions = []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"}

// pickImages asks for pictures, copies them beside the document and
// inserts them at the caret as one step of the undo history.
func (a *App) pickImages() {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	done := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) == d {
			a.withDocument(d, func() { a.insertImages(paths, -1) })
		}
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("插入图片"), Multiple: true,
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			win.Update(func() { done(paths) })
		}
	}()
}

// pickCover asks for a picture for the open document's cover, copies it
// beside the document and gives its URL to done.
func (a *App) pickCover(done func(url string)) {
	d := a.doc
	if d == nil || d.ed.ReadOnly {
		return
	}
	got := func(paths []string) {
		if a.residentDocument(d.space.ID, d.rel) != d || d.ed.ReadOnly || len(paths) == 0 {
			return
		}
		if !isImage(paths[0]) {
			a.notify("封面只能是图片（%s）。", strings.Join(imageExtensions, "、"))
			return
		}
		var rel string
		var err error
		a.withDocument(d, func() { rel, _, err = a.copyAsset(path.Dir(d.rel), paths[0]) })
		if err != nil {
			a.notify("设置封面失败。%v", err)
			return
		}
		done(rel)
	}
	if a.pickFiles != nil {
		a.pickFiles(got)
		return
	}
	win := a.win
	opts := mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择封面图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err == nil && len(paths) > 0 {
			win.Update(func() { got(paths) })
		}
	}()
}

// isImage reports whether a file's name says it is a picture ArcMD shows.
func isImage(name string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return slices.Contains(imageExtensions, ext)
}

// insertImages copies the pictures among paths beside the document and
// inserts them, in order, as one step of the undo history: before the
// top-level block at index, or at the caret for -1. Files that are no
// pictures, folders included, are left out with a notice, as Markdown
// has no attachments.
func (a *App) insertImages(paths []string, at int) {
	a.insertImagesFor(a.doc, paths, at, nil)
}

// Navigation after a mixed drop must run outside withDocument, even when the
// image host replies synchronously or we fall back to a local attachment.
func (a *App) insertImagesFor(d *document, paths []string, at int, done func()) {
	var pending []pendingImage
	if d == a.doc {
		pending = a.insertLocalImages(paths, at)
	} else if d != nil {
		a.withDocument(d, func() { pending = a.insertLocalImages(paths, at) })
	}
	if len(pending) != 0 {
		a.uploadImagesViaHost(d, pending, at, done)
	} else if done != nil {
		done()
	}
}

func (a *App) insertLocalImages(paths []string, at int) []pendingImage {
	if a.doc == nil || a.doc.isWhiteboard() || a.doc.isPDF() || a.doc.isBook() || a.doc.isMDZ() || a.doc.isDatabase() || a.doc.ed.ReadOnly {
		return nil
	}
	d := a.doc
	if d.loadErr != nil || d.activeRichEditor() == nil {
		return nil
	}
	autoUpload := a.imageHostAutoUploadEnabled()
	var blocks []*model.Block
	var toUpload []pendingImage
	var skipped []string
	for _, src := range paths {
		info, statErr := os.Stat(src)
		if statErr == nil && info.IsDir() || (!isImage(src) && !vault.IsPDF(src) && !vault.IsBook(src)) {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		if autoUpload && isImage(src) {
			data, err := os.ReadFile(src)
			if err != nil {
				a.notify("插入 %s 失败。%v", filepath.Base(src), err)
				continue
			}
			toUpload = append(toUpload, pendingImage{
				name: filepath.Base(src),
				alt:  filepath.Base(src),
				data: data,
			})
			continue
		}
		rel, _, err := a.copyAsset(path.Dir(d.rel), src)
		if err != nil {
			a.notify("插入 %s 失败。%v", filepath.Base(src), err)
			continue
		}
		blocks = append(blocks, imageBlock(filepath.Base(src), rel))
	}
	if len(skipped) > 0 {
		supported := append(slices.Clone(imageExtensions), "pdf", "epub", "html", "htm")
		a.notify("只能插入图片、PDF、HTML 或 EPUB（%s）：%s 未插入。", strings.Join(supported, "、"), strings.Join(skipped, "、"))
	}
	a.placeImages(blocks, at)
	return toUpload
}

// pasteImage saves a picture pasted from the clipboard beside the document
// (preserving GIF bytes as .gif and otherwise saving as .png) and inserts it
// at the caret, or uploads it to the configured image-host plugin when enabled.
func (a *App) pasteImage(data []byte) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	d := a.doc
	if d == nil || d.loadErr != nil || d.activeRichEditor() == nil {
		return
	}
	now := time.Now()
	if a.pasteNow != nil {
		now = a.pasteNow()
	}
	stamp := now.Format("20060102-150405")
	fileName := stamp + ".png"
	contentType := "image/png"
	if bytes.HasPrefix(data, []byte("GIF8")) {
		fileName = stamp + ".gif"
		contentType = "image/gif"
	}
	if a.imageHostAutoUploadEnabled() {
		a.uploadImagesViaHost(d, []pendingImage{{
			name:        fileName,
			alt:         i18n.T("粘贴的图片"),
			contentType: contentType,
			data:        data,
		}}, -1, nil)
		return
	}
	rel, err := a.writeAsset(path.Dir(d.rel), fileName, data)
	if err != nil {
		a.notify("粘贴图片失败。%v", err)
		return
	}
	a.placeImages([]*model.Block{imageBlock(i18n.T("粘贴的图片"), rel)}, -1)
}

func imageBlock(alt, rel string) *model.Block {
	block := model.NewBlock("image", alt)
	block.URL = rel
	return block
}

// placeImages inserts image blocks as one step of the history: before the
// top-level block at index, or at the caret for -1.
func (a *App) placeImages(blocks []*model.Block, at int) {
	if a.doc == nil || a.doc.ed.ReadOnly {
		return
	}
	if len(blocks) == 0 {
		return
	}
	ed := a.doc.activeRichEditor()
	if ed == nil || ed.ReadOnly {
		return
	}
	if at >= 0 {
		ed.Engine.InsertAt(at, blocks...)
	} else {
		ed.Engine.Edit(func() {
			for _, block := range blocks {
				ed.Engine.Insert(block)
			}
		})
	}
	last := blocks[len(blocks)-1]
	if vault.IsPDF(last.URL) || vault.IsBook(last.URL) {
		ed.FocusBlock(last.ID)
		ed.Focus()
		return
	}
	if len(blocks) > 1 {
		ids := make([]string, 0, len(blocks))
		allPics := true
		for _, b := range blocks {
			if vault.IsPDF(b.URL) || vault.IsBook(b.URL) {
				allPics = false
				break
			}
			ids = append(ids, b.ID)
		}
		if allPics {
			ed.FocusInsertedImages(ids)
			return
		}
	}
	ed.FocusInsertedImage(last.ID)
}

// copyAsset copies the file at src into the folder assets beside the
// documents of dir, under a name not taken yet, and returns its URL from
// them, and its bytes.
func (a *App) copyAsset(dir, src string) (string, []byte, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return "", nil, err
	}
	rel, err := a.writeAsset(dir, filepath.Base(src), data)
	return rel, data, err
}

// writeAsset writes data into the folder assets beside the documents of
// dir as a new file named for name, numbered when the name is taken, and
// returns its URL from them. It never replaces a file.
func (a *App) writeAsset(dir, name string, data []byte) (string, error) {
	return a.writeAssetFor(a.doc, dir, name, data)
}

func (a *App) writeAssetFor(d *document, dir, name string, data []byte) (string, error) {
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		return "", err
	}
	// Attachments go beside the document unless the space names a folder of
	// its own; an external space always keeps them beside the open file.
	// The URL is relative to the document, so the Markdown also shows the
	// picture in GitHub, VS Code and the HTML export.
	var existingURLs []string
	if d.ed != nil {
		existingURLs = d.ed.ImageURLs()
		if d.ed.Doc != nil && d.ed.Doc.Cover != "" {
			existingURLs = append(existingURLs, d.ed.Doc.Cover)
		}
	}
	writeDir, urlDir := path.Join(dir, assetsDir), assetsDir
	folderMode := false
	if d.space.IsExternal() {
		writeDir = path.Join(path.Dir(nameOnDisk), assetsDir)
	} else {
		dest := resolveDocAssetDest(d.space, dir, d.rel, existingURLs...)
		writeDir, urlDir, folderMode = dest.writeDir, dest.urlDir, dest.folderMode
	}
	base := assetName(name)
	ext := vault.FileExt(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		rel := path.Join(urlDir, name)
		full, err := vault.Resolve(root, path.Join(writeDir, name))
		if err != nil {
			return "", err
		}
		if _, err := os.Lstat(full); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return "", err
		}
		if err := fsutil.CreateFileAtomic(full, data, 0o644); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue // taken meanwhile
			}
			return "", err
		}
		a.markSelfWrite(full)
		if folderMode {
			rel = docRelativeURL(dir, path.Join(urlDir, name))
		} else {
			rel = escapeImagePath(rel)
		}
		return rel, nil
	}
}

// assetName is a file's name as a URL can hold it without escapes:
// spaces and the characters Markdown's links mind become dashes.
func assetName(name string) string {
	r := strings.NewReplacer(" ", "-", "(", "-", ")", "-", "[", "-", "]", "-", "<", "-", ">", "-", "#", "-", "?", "-", "%", "-")
	name = r.Replace(name)
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}
