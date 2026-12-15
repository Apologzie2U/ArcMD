package app

import mygostyle "github.com/egoist/mygo/style"

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// pickReplacementImage retains the document and block identities across the
// native dialog. Switching panes or deleting the block cannot redirect it.
func (a *App) pickReplacementImage(d *document, id, expected string) {
	isPDF := editor.IsPDFURL(expected)
	isHTML := editor.IsHTMLURL(expected)
	isEPUB := editor.IsEPUBURL(expected)
	current := func() bool {
		ed := d.activeRichEditor()
		if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || a.residentDocument(d.space.ID, d.rel) != d {
			return false
		}
		for _, leaf := range ed.Doc.Leaves() {
			if leaf.Block.ID == id {
				return leaf.Block.Kind == "image" && leaf.Block.URL == expected
			}
		}
		return false
	}
	if !current() {
		return
	}
	done := func(files []string) {
		if len(files) == 0 || !current() {
			return
		}
		data, err := os.ReadFile(files[0])
		if err == nil {
			switch {
			case isPDF:
				if pdoc, pErr := pdfdoc.OpenBytes(data); pErr != nil {
					err = pErr
				} else {
					pdoc.Close()
				}
			case isHTML || isEPUB:
				if bdoc, bErr := bookdoc.OpenBytes(filepath.Base(files[0]), data); bErr != nil {
					err = bErr
				} else {
					bdoc.Close()
				}
			default:
				_, _, err = imagecodec.Decode(bytes.NewReader(data))
			}
		}
		if err != nil {
			switch {
			case isPDF:
				a.notify("无法使用所选的 PDF。%v", err)
			case isHTML || isEPUB:
				a.notify("无法使用所选的文档。%v", err)
			default:
				a.notify("无法使用所选的图片。%v", err)
			}
			return
		}
		active := a.doc == d
		a.withDocument(d, func() {
			rel, err := a.writeAsset(path.Dir(d.rel), filepath.Base(files[0]), data)
			if err != nil {
				a.notify("替换图片失败。%v", err)
				return
			}
			if d.ed.ReplaceImage(id, expected, rel) && active {
				d.ed.Focus()
			}
		})
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	title := i18n.T("重新选择图片")
	filters := []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: imageExtensions}}
	switch {
	case isPDF:
		title = i18n.T("重新选择 PDF")
		filters = []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}}
	case isEPUB:
		title = i18n.T("重新选择 EPUB")
		filters = []mygo.FileFilter{{Name: "EPUB", Extensions: []string{"epub"}}}
	case isHTML:
		title = i18n.T("重新选择 HTML")
		filters = []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html", "htm"}}}
	}
	opts := mygo.OpenDialogOptions{Parent: win, Title: title, Filters: filters}
	go func() {
		files, err := mygo.Dialog.Open(opts)
		win.Update(func() {
			if err != nil {
				a.notify("无法选择图片。%v", err)
				return
			}
			done(files)
		})
	}()
}

// pickReplacementInlineImage picks a new picture for the inline image run at
// UTF-16 offset at when it still points to expected.
func (a *App) pickReplacementInlineImage(d *document, at int, expected string) {
	current := func() bool {
		ed := d.activeRichEditor()
		if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || a.residentDocument(d.space.ID, d.rel) != d {
			return false
		}
		leaf := ed.Doc.Leaves()
		pos := 0
		for _, l := range leaf {
			if l.Block == nil {
				continue
			}
			_ = pos
		}
		return ed.Engine != nil && ed.Len() > at
	}
	if !current() {
		return
	}
	done := func(files []string) {
		if len(files) == 0 || !current() {
			return
		}
		data, err := os.ReadFile(files[0])
		if err == nil {
			if _, _, decErr := imagecodec.Decode(bytes.NewReader(data)); decErr != nil {
				if looksLikeSVG(data) {
					_, err = ui.ParseSVG(data)
				} else {
					err = decErr
				}
			}
		}
		if err != nil {
			a.notify("无法使用所选的图片。%v", err)
			return
		}
		active := a.doc == d
		a.withDocument(d, func() {
			rel, werr := a.writeAssetFor(d, path.Dir(d.rel), filepath.Base(files[0]), data)
			if werr != nil {
				a.notify("替换图片失败。%v", werr)
				return
			}
			if ed := d.activeRichEditor(); ed != nil && !ed.ReadOnly {
				if ed.Engine.ReplaceInlineImage(at, expected, rel) {
					ed.InvalidateImage(expected)
					ed.InvalidateImage(rel)
					if active {
						ed.Focus()
					}
				}
			}
		})
	}
	if a.pickFiles != nil {
		a.pickFiles(done)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	opts := mygo.OpenDialogOptions{
		Parent:  win,
		Title:   i18n.T("重新选择图片"),
		Filters: []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: append(append([]string(nil), imageExtensions...), "svg")}},
	}
	go func() {
		files, err := mygo.Dialog.Open(opts)
		win.Update(func() {
			if err != nil {
				a.notify("无法选择图片。%v", err)
				return
			}
			done(files)
		})
	}()
}

func (a *App) revealImage(d *document, src string) {
	file, err := d.displayImage(src)
	if err != nil {
		return
	}
	for {
		_, err := os.Stat(file)
		if err == nil {
			if a.revealFile != nil {
				a.revealFile(file)
			} else {
				mygo.Shell.ShowItemInFolder(file)
			}
			return
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(file) == file {
			a.notify("无法定位图片。%v", err)
			return
		}
		file = filepath.Dir(file)
	}
}

func (a *App) resolveImageAbsPath(d *document, src string) string {
	if d == nil || src == "" || isRemoteImageURL(src) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:") {
		return ""
	}
	full, err := d.displayImage(src)
	if err != nil {
		return ""
	}
	return full
}

func (a *App) readImageBytes(d *document, src string) (data []byte, defaultName, fullPath string, isLocal bool, err error) {
	if d == nil || src == "" {
		return nil, "", "", false, errors.New("empty image URL")
	}
	if isRemoteImageURL(src) {
		cachePath := a.remoteImageCachePath(src)
		if cachePath == "" {
			return nil, "", "", false, errors.New("remote image cache unavailable")
		}
		b, problem, ok := readRegularImageFile(cachePath, maxRemoteImageBytes)
		if !ok {
			if problem == editor.ImageMissing {
				return nil, "", "", false, errors.New("image not cached yet")
			}
			return nil, "", "", false, errors.New("unreadable cached image")
		}
		name := remoteDownloadFileName(src, b)
		return b, name, cachePath, false, nil
	}
	full, err := d.displayImage(src)
	if err != nil {
		return nil, "", "", false, err
	}
	b, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok {
		return nil, "", "", false, errors.New("unreadable local image")
	}
	return b, filepath.Base(full), full, true, nil
}

func remoteDownloadFileName(rawURL string, data []byte) string {
	name := "image"
	if u, err := neturl.Parse(strings.TrimSpace(rawURL)); err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "." && base != "/" {
			name = base
		}
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" || (!isImage(name) && ext != ".svg") {
		switch {
		case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
			ext = ".png"
		case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
			ext = ".jpg"
		case bytes.HasPrefix(data, []byte("GIF8")):
			ext = ".gif"
		case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
			ext = ".webp"
		case looksLikeSVG(data):
			ext = ".svg"
		default:
			ext = ".png"
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if stem == "" {
			stem = "image"
		}
		name = stem + ext
	}
	return name
}

func (a *App) encodeImageAsPNG(data []byte, fileName string) ([]byte, error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return data, nil
	}
	if isSVGPathOrName(fileName) || looksLikeSVG(data) {
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return nil, err
		}
		sw, sh := svg.Size()
		if !(sw > 0 && sh > 0) || math.IsNaN(float64(sw)) || math.IsNaN(float64(sh)) {
			return nil, errors.New("invalid SVG dimensions")
		}
		const maxEdge float32 = 2048
		if sw > maxEdge || sh > maxEdge {
			s := maxEdge / max(sw, sh)
			sw *= s
			sh *= s
		}
		iw, ih := max(1, int(math.Ceil(float64(sw)))), max(1, int(math.Ceil(float64(sh))))
		img := ui.Render(func() {
			ui.Box().Style(mygostyle.Width(float32(iw)), mygostyle.Height(float32(ih))).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Image(svg, r, ui.Contain)
			})
		}, iw, ih, 1)
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	img, _, err := imagecodec.Decode(bytes.NewReader(data))
	if err != nil {
		bmp, bErr := ui.DecodeBitmap(data)
		if bErr != nil {
			return nil, err
		}
		w, h := bmp.Size()
		if w <= 0 || h <= 0 {
			return nil, errors.New("empty bitmap")
		}
		rendered := ui.Render(func() {
			ui.Box().Style(mygostyle.Width(float32(w)), mygostyle.Height(float32(h))).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Image(bmp, r, ui.Contain)
			})
		}, w, h, 1)
		img = rendered
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (a *App) copyImageToClipboard(d *document, src string) {
	data, name, _, _, err := a.readImageBytes(d, src)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	pngBytes, err := a.encodeImageAsPNG(data, name)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	if err := a.writeClipboardImage(pngBytes); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	a.notify("已复制图片")
}

func (a *App) saveImageAs(d *document, src string) {
	data, defaultName, _, _, err := a.readImageBytes(d, src)
	if err != nil {
		a.notify("另存为失败。%v", err)
		return
	}
	writeOut := func(dst string) {
		if dst == "" {
			return
		}
		if werr := fsutil.WriteFileAtomic(dst, data, 0o644); werr != nil {
			a.notify("另存为失败。%v", werr)
			return
		}
		a.notify("已保存图片到 %s", filepath.Base(dst))
	}
	if a.saveImageDialog != nil {
		a.saveImageDialog(defaultName, writeOut)
		return
	}
	win := a.win
	if win == nil {
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(defaultName)), ".")
	var filters []mygo.FileFilter
	if ext != "" {
		filters = []mygo.FileFilter{{Name: i18n.T("图片"), Extensions: []string{ext}}}
	}
	opts := mygo.SaveDialogOptions{
		Parent:            win,
		Title:             i18n.T("图片另存为"),
		DefaultPath:       defaultName,
		Filters:           filters,
		CreateDirectories: true,
	}
	go func() {
		dst, derr := mygo.Dialog.Save(opts)
		win.Update(func() {
			if derr != nil {
				a.notify("另存为失败。%v", derr)
				return
			}
			writeOut(dst)
		})
	}()
}

func (a *App) openImageExternal(d *document, src string) {
	if isRemoteImageURL(src) {
		if a.openExternal != nil {
			a.openExternal(src)
		} else if err := mygo.Shell.OpenExternal(src); err != nil {
			a.notify("无法打开图片链接。%v", err)
		}
		return
	}
	full, err := d.displayImage(src)
	if err != nil {
		a.notify("无法打开图片。%v", err)
		return
	}
	if a.openExternal != nil {
		a.openExternal(full)
		return
	}
	if err := mygo.Shell.OpenPath(full); err != nil {
		a.notify("无法打开图片。%v", err)
	}
}

func (a *App) reloadImage(d *document, src string) {
	if d == nil || src == "" {
		return
	}
	if isRemoteImageURL(src) {
		a.remoteImages.mu.Lock()
		delete(a.remoteImages.failed, src)
		delete(a.remoteImages.loading, src)
		a.remoteImages.mu.Unlock()
		if cachePath := a.remoteImageCachePath(src); cachePath != "" {
			_ = os.Remove(cachePath)
		}
	} else {
		a.invalidateResolvedImages()
	}
	d.clearImageCache(src)
	d.invalidateImage(src)
}

func (a *App) downloadRemoteImageToLocal(d *document, id string, inlineAt int, src string) {
	ed := d.activeRichEditor()
	if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil || !isRemoteImageURL(src) {
		return
	}
	apply := func(data []byte, ferr error) {
		if ferr != nil || len(data) == 0 {
			a.notify("下载图片失败。%v", ferr)
			return
		}
		if d.closed.Load() || d.loadErr != nil || d.activeRichEditor() == nil || d.ed.ReadOnly || a.residentDocument(d.space.ID, d.rel) != d {
			return
		}
		name := remoteDownloadFileName(src, data)
		a.withDocument(d, func() {
			rel, werr := a.writeAssetFor(d, path.Dir(d.rel), name, data)
			if werr != nil {
				a.notify("下载图片失败。%v", werr)
				return
			}
			active := d.activeRichEditor()
			if active == nil || active.ReadOnly {
				return
			}
			ok := false
			if inlineAt >= 0 {
				ok = active.Engine.ReplaceInlineImage(inlineAt, src, rel)
			} else {
				ok = active.ReplaceImage(id, src, rel)
			}
			if ok {
				a.invalidateResolvedImages()
				d.clearImageCache(src)
				d.clearImageCache(rel)
				d.invalidateImage(src)
				d.invalidateImage(rel)
				a.notify("已下载到本地附件")
			}
		})
	}

	if cachePath := a.remoteImageCachePath(src); cachePath != "" {
		if data, _, ok := readRegularImageFile(cachePath, maxRemoteImageBytes); ok && len(data) > 0 {
			apply(data, nil)
			return
		}
	}

	post := a.asyncPost()
	if post == nil {
		data, err := a.fetchRemoteImageBytes(src)
		apply(data, err)
		return
	}
	go func() {
		data, err := a.fetchRemoteImageBytes(src)
		post(func() { apply(data, err) })
	}()
}

func (a *App) trashImageFile(d *document, src string) bool {
	if d == nil || d.space == nil || d.space.IsExternal() || src == "" || isRemoteImageURL(src) {
		return false
	}
	resolved, err := resolveSpaceImage(d.space, d.rel, src)
	if err != nil || resolved == "" {
		return false
	}
	rootEval := canonicalPath(d.space.Root)
	targetEval := canonicalPath(resolved)
	relToRoot, relErr := filepath.Rel(rootEval, targetEval)
	if relErr != nil || !filepath.IsLocal(relToRoot) || relToRoot == "." {
		return false
	}
	if info, stErr := os.Lstat(resolved); stErr != nil || !info.Mode().IsRegular() {
		return false
	}
	// The editor has already removed the image block/run before invoking TrashImageFile.
	// Refuse if any other reference still points to this file.
	if a.collectSpaceAttachmentRefs(d.space, false)[targetEval] > 0 {
		a.notify("图片仍在其他位置被引用，已保留原文件。")
		return false
	}
	relSlash := filepath.ToSlash(relToRoot)
	kept, ok := a.keepDeletedAsset(d.space.ID, d.space.Name, d.space.Root, relSlash)
	itemTrashPath, err := a.trashItemResult(resolved)
	if err != nil {
		if ok {
			a.bin.Forget(kept)
		}
		a.notify("移至废纸篓失败。%v", err)
		return false
	}
	a.recordOSTrashPaths(&kept, ok, itemTrashPath, "")
	a.invalidateResolvedImages()
	d.clearImageCache(src)
	a.refreshTree()
	a.notify("已删除图片，原文件已移至「最近删除」")
	return true
}

func stripImageSuffix(stem string, suffixes ...string) string {
	for {
		trimmed := strings.TrimRightFunc(stem, func(r rune) bool {
			return unicode.IsDigit(r) || r == ' '
		})
		trimmed = strings.TrimRight(trimmed, "-")
		matched := false
		for _, sfx := range suffixes {
			if strings.HasSuffix(trimmed, sfx) {
				stem = strings.TrimSuffix(trimmed, sfx)
				matched = true
				break
			}
			if strings.HasSuffix(stem, sfx) {
				stem = strings.TrimSuffix(stem, sfx)
				matched = true
				break
			}
		}
		if !matched {
			break
		}
	}
	if stem == "" {
		return "image"
	}
	return stem
}

func stripCropSuffix(stem string) string {
	return stripImageSuffix(stem, "-裁剪", "-cropped")
}

func stripTransformSuffix(stem string) string {
	return stripImageSuffix(stem, "-旋转", "-翻转", "-rotated", "-flipped")
}

func encodeTransformedImage(img image.Image, ext string) ([]byte, error) {
	var out bytes.Buffer
	if ext == ".jpg" || ext == ".jpeg" {
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 92}); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// writeMutatedImage applies an already-encoded image back into d/expected:
// when overwriteSafe is true it safely backs up the single-referenced Space
// file and overwrites in place (converting non-PNG/JPEG formats to PNG);
// otherwise it writes a new PNG beside the document and updates the URL.
func (a *App) writeMutatedImage(d *document, id string, inlineAt int, expected, full string, img image.Image, overwriteSafe bool, copySuffix, overwriteMsg, fallbackMsg, failTpl string) bool {
	if overwriteSafe {
		if safeFull, relSlash, safeOK := a.canSafelyMutateSpaceImage(d, expected); safeOK {
			ext := strings.ToLower(filepath.Ext(safeFull))
			switch ext {
			case ".png", ".jpg", ".jpeg":
				encoded, encErr := encodeTransformedImage(img, ext)
				if encErr != nil {
					a.notify(failTpl, encErr)
					return false
				}
				kept, keptOK := a.keepDeletedAsset(d.space.ID, d.space.Name, d.space.Root, relSlash)
				if terr := a.trashItem(safeFull); terr != nil {
					if keptOK {
						a.bin.Forget(kept)
					}
					a.notify("备份原图失败。%v", terr)
					return false
				}
				if werr := fsutil.WriteFileAtomic(safeFull, encoded, 0o644); werr != nil {
					if keptOK {
						_, _ = a.bin.Restore(kept, d.space.Root)
					}
					a.notify(failTpl, werr)
					return false
				}
				a.markSelfWrite(safeFull)
				a.invalidateResolvedImages()
				d.clearImageCache(expected)
				d.invalidateImage(expected)
				if overwriteMsg != "" {
					a.notify("%s", i18n.T(overwriteMsg))
				}
				return true
			default:
				encoded, encErr := encodeTransformedImage(img, ".png")
				if encErr != nil {
					a.notify(failTpl, encErr)
					return false
				}
				stem := stripImageSuffix(strings.TrimSuffix(filepath.Base(safeFull), filepath.Ext(safeFull)), "-裁剪", "-cropped", "-旋转", "-翻转", "-rotated", "-flipped")
				ok := false
				a.withDocument(d, func() {
					rel, werr := a.writeAssetFor(d, path.Dir(d.rel), stem+".png", encoded)
					if werr != nil {
						a.notify(failTpl, werr)
						return
					}
					active := d.activeRichEditor()
					if active == nil || active.ReadOnly {
						return
					}
					if inlineAt >= 0 {
						ok = active.Engine.ReplaceInlineImage(inlineAt, expected, rel)
					} else {
						ok = active.ReplaceImage(id, expected, rel)
					}
					if ok {
						kept, keptOK := a.keepDeletedAsset(d.space.ID, d.space.Name, d.space.Root, relSlash)
						if terr := a.trashItem(safeFull); terr != nil && keptOK {
							a.bin.Forget(kept)
						}
						a.invalidateResolvedImages()
						d.clearImageCache(expected)
						d.invalidateImage(expected)
						d.invalidateImage(rel)
						if overwriteMsg != "" {
							a.notify("%s", i18n.T(overwriteMsg))
						}
					}
				})
				return ok
			}
		}
	}

	encoded, encErr := encodeTransformedImage(img, ".png")
	if encErr != nil {
		a.notify(failTpl, encErr)
		return false
	}
	stem := stripImageSuffix(strings.TrimSuffix(filepath.Base(full), filepath.Ext(full)), "-裁剪", "-cropped", "-旋转", "-翻转", "-rotated", "-flipped")
	name := stem + i18n.T(copySuffix)
	ok := false
	a.withDocument(d, func() {
		rel, werr := a.writeAssetFor(d, path.Dir(d.rel), name, encoded)
		if werr != nil {
			a.notify(failTpl, werr)
			return
		}
		active := d.activeRichEditor()
		if active == nil || active.ReadOnly {
			return
		}
		if inlineAt >= 0 {
			ok = active.Engine.ReplaceInlineImage(inlineAt, expected, rel)
		} else {
			ok = active.ReplaceImage(id, expected, rel)
		}
		if ok {
			a.invalidateResolvedImages()
			d.clearImageCache(expected)
			d.invalidateImage(expected)
			d.invalidateImage(rel)
			if fallbackMsg != "" {
				a.notify("%s", i18n.T(fallbackMsg))
			}
		}
	})
	return ok
}

func applyImageTransform(src image.Image, op editor.ImageTransform) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	rgba, ok := src.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	}
	outW, outH := w, h
	if op == editor.ImageRotateCW || op == editor.ImageRotateCCW {
		outW, outH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	srcPix, dstPix := rgba.Pix, dst.Pix
	srcStride, dstStride := rgba.Stride, dst.Stride
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch op {
			case editor.ImageRotateCW:
				dx, dy = h-1-y, x
			case editor.ImageRotateCCW:
				dx, dy = y, w-1-x
			case editor.ImageRotate180:
				dx, dy = w-1-x, h-1-y
			case editor.ImageFlipH:
				dx, dy = w-1-x, y
			case editor.ImageFlipV:
				dx, dy = x, h-1-y
			default:
				return nil
			}
			si := y*srcStride + x*4
			di := dy*dstStride + dx*4
			copy(dstPix[di:di+4], srcPix[si:si+4])
		}
	}
	return dst
}

func (a *App) transformImage(d *document, id string, inlineAt int, expected string, op editor.ImageTransform) {
	ed := d.activeRichEditor()
	if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil {
		return
	}
	full, err := d.displayImage(expected)
	if err != nil {
		a.notify("旋转图片失败。%v", err)
		return
	}
	data, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	var src image.Image
	if ok {
		src, _, err = image.Decode(bytes.NewReader(data))
	} else {
		err = errors.New("unreadable image")
	}
	if err != nil {
		a.notify("旋转图片失败。%v", err)
		return
	}
	out := applyImageTransform(src, op)
	if out == nil {
		return
	}
	isFlip := op == editor.ImageFlipH || op == editor.ImageFlipV
	suffix := "-旋转.png"
	overwriteMsg := "已旋转图片（原图已备份到「最近删除」）"
	if isFlip {
		suffix = "-翻转.png"
		overwriteMsg = "已翻转图片（原图已备份到「最近删除」）"
	}
	if !a.writeMutatedImage(d, id, inlineAt, expected, full, out, true, suffix, overwriteMsg, "图片被多处引用或位于空间外，已另存为新文件", "旋转图片失败。%v") {
		return
	}
	if op == editor.ImageRotateCW || op == editor.ImageRotateCCW {
		a.withDocument(d, func() {
			active := d.activeRichEditor()
			if active == nil || active.ReadOnly {
				return
			}
			if inlineAt >= 0 {
				leaf := active.Engine.LeafAt(inlineAt)
				if leaf.Block != nil {
					for _, r := range leaf.Block.Runs {
						if r.IsImage() && r.Image.Width > 0 && r.Image.Height > 0 {
							active.Engine.SetInlineImageSize(inlineAt, r.Image.Height, r.Image.Width)
							break
						}
					}
				}
			} else if leaf, ok := active.Engine.LeafByID(id); ok && leaf.Block != nil && leaf.Block.ImageWidth > 0 && leaf.Block.ImageHeight > 0 {
				w, h := leaf.Block.ImageWidth, leaf.Block.ImageHeight
				active.Engine.Edit(func() {
					if l, ok := active.Engine.LeafByID(id); ok {
						l.Block.ImageWidth, l.Block.ImageHeight = h, w
					}
				})
			}
		})
	}
}

// cropImage keeps the part r of the picture id of d. When overwrite is true
// and the picture is a single-reference local file inside the space, it safely
// backs up the original into Trash/最近删除 and writes the cropped image in
// place; otherwise it writes a new PNG copy and points the picture at it.
func (a *App) cropImage(d *document, id, expected string, r image.Rectangle, overwrite bool) {
	ed := d.activeRichEditor()
	if d == nil || ed == nil || ed.ReadOnly || d.loadErr != nil {
		return
	}
	full, err := d.displayImage(expected)
	if err != nil {
		a.notify("无法裁剪这张图片。%v", err)
		return
	}
	data, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	var src image.Image
	if ok {
		src, _, err = image.Decode(bytes.NewReader(data))
	} else {
		err = errors.New("unreadable image")
	}
	if err != nil {
		a.notify("无法裁剪这张图片。%v", err)
		return
	}
	r = r.Intersect(src.Bounds().Sub(src.Bounds().Min)).Add(src.Bounds().Min)
	if r.Empty() {
		return
	}
	cut := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(cut, cut.Bounds(), src, r.Min, draw.Src)

	a.writeMutatedImage(d, id, -1, expected, full, cut, overwrite, "-裁剪.png", "已裁剪并覆盖原图（原图已备份到「最近删除」）", "", "裁剪图片失败。%v")
}
