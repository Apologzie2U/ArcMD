package app

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fileDropFadeDur  = 180 * time.Millisecond
	fileDropEnterDur = 320 * time.Millisecond
	fileDropPulseDur = 700 * time.Millisecond
	fileDropLandDur  = 220 * time.Millisecond
)

type fileDropKind uint8

const (
	fileDropNone fileDropKind = iota
	fileDropWindow
	fileDropSidebar
	fileDropFolder
	fileDropSpaceBar
)

type fileDropState struct {
	over       bool
	targetKind fileDropKind
	targetDir  string
	targetName string
	overSince  time.Time
	lastKind   fileDropKind
	lastName   string
	pulse      map[place]time.Time
	landAt     time.Time
}

var (
	fileDropLabelsOnce sync.Once
	fileDropMDLabel    *textlayout.TextLayout
	fileDropPDFLabel   *textlayout.TextLayout
)

func fileDropCardLabels() (md, pdf *textlayout.TextLayout) {
	fileDropLabelsOnce.Do(func() {
		font := textlayout.Font{Family: "system-ui", Size: 9.5, Weight: 700}

		fileDropMDLabel = textlayout.ShapeText("MD", font.Style(), 0)
		fileDropPDFLabel = textlayout.ShapeText("PDF", font.Style(), 0)
	})
	return fileDropMDLabel, fileDropPDFLabel
}

// isImportableDoc reports whether name is a Markdown (.md), MDZip (.mdz),
// PDF (.pdf), HTML, or EPUB file allowed for external drag-and-drop import.
func isImportableDoc(name string) bool {
	ext := filepath.Ext(name)
	return strings.EqualFold(ext, ".md") || strings.EqualFold(ext, ".mdz") ||
		strings.EqualFold(ext, ".pdf") || strings.EqualFold(ext, ".html") ||
		strings.EqualFold(ext, ".htm") || strings.EqualFold(ext, ".epub")
}

func isMarkdownFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".md")
}

func sameImportableExt(a, b string) bool {
	ea := strings.ToLower(filepath.Ext(a))
	eb := strings.ToLower(filepath.Ext(b))
	if ea == ".htm" {
		ea = ".html"
	}
	if eb == ".htm" {
		eb = ".html"
	}
	return ea == eb
}

func (a *App) setFileDropOver(kind fileDropKind, dir, name string) {
	a.fileDrop.over = true
	a.fileDrop.targetKind = kind
	a.fileDrop.targetDir = dir
	a.fileDrop.targetName = name
}

func (a *App) fileDropTarget(over bool, kind fileDropKind, dir, name string) {
	if over {
		a.setFileDropOver(kind, dir, name)
	} else if a.fileDrop.targetKind == kind && a.fileDrop.targetDir == dir {
		a.fileDrop.over = false
		a.fileDrop.targetKind = fileDropNone
	}
	a.modelChanged()
}

// existingSpaceRel reports whether src already resides inside dir of sp.Root
// so dropping a file or folder onto its own directory avoids duplicating it.
func existingSpaceRel(sp *space.Space, dir, src string) (string, bool) {
	if sp == nil || sp.IsExternal() {
		return "", false
	}
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return "", false
	}
	base := filepath.Base(srcAbs)
	if strings.HasPrefix(base, ".") || base == "node_modules" || base == "assets" {
		return "", false
	}
	srcDir := filepath.Dir(srcAbs)
	if eval, err := filepath.EvalSymlinks(srcDir); err == nil {
		srcDir = eval
	}
	dstDir := sp.Root
	if dir != "" {
		resolved, err := vault.Resolve(sp.Root, dir)
		if err != nil {
			return "", false
		}
		dstDir = resolved
	}
	if eval, err := filepath.EvalSymlinks(dstDir); err == nil {
		dstDir = eval
	}
	srcInfo, err1 := os.Stat(srcDir)
	dstInfo, err2 := os.Stat(dstDir)
	if err1 != nil || err2 != nil || !os.SameFile(srcInfo, dstInfo) {
		return "", false
	}
	rel := base
	if dir != "" {
		rel = path.Join(dir, rel)
	}
	return rel, true
}

// importDroppedFiles copies external folders and supported document files into
// dir of sp (or registers dropped files in the external space), skipping
// unsupported entries with a notice, then opens the first imported document.
func (a *App) importDroppedFiles(sp *space.Space, dir string, paths []string) {
	if !a.confirmFileDrop(nil, sp, paths, func() { a.importDroppedFiles(sp, dir, paths) }) {
		return
	}
	if rel, _ := a.importDroppedPaths(sp, dir, paths); rel != "" {
		a.openIn(sp, rel)
	}
}

// Decide whether to leave the receiving editor before copying any files or
// registering external ones. An unsupported drop should only produce a notice.
func (a *App) confirmFileDrop(w *docWindow, sp *space.Space, paths []string, retry func()) bool {
	if sp == nil || len(paths) == 0 || a.state.Get(sp.ID) != sp {
		return false
	}
	if w != nil && (w.doc == nil || !slices.Contains(a.windows, w)) {
		return false
	}
	if !a.autosaveEnabled() && !slices.ContainsFunc(paths, func(src string) bool {
		info, err := os.Stat(src)
		if err != nil {
			return false
		}
		if info.IsDir() {
			return !sp.IsExternal()
		}
		full, err := filepath.EvalSymlinks(src)
		return err == nil && info.Mode().IsRegular() && isImportableDoc(src) && sameImportableExt(src, full)
	}) {
		return true
	}
	if w == nil {
		return a.confirmNavigation(retry)
	}
	if !a.autosaveEnabled() {
		return a.confirmLeaveDocs([]*document{w.doc}, retry)
	}
	return a.flushDocs([]*document{w.doc})
}

// importDroppedPaths imports a batch without navigating away from the editor.
// It returns the first document and its original drop index. Slots handled
// by another space stay empty, so an empty folder cannot win navigation
// on behalf of a later file.
func (a *App) importDroppedPaths(sp *space.Space, dir string, paths []string) (string, int) {
	if sp == nil || len(paths) == 0 {
		return "", -1
	}
	var created, skipped []string
	rels := make([]string, len(paths))
	dirs := map[string]bool{}
	for i, src := range paths {
		if src == "" {
			continue
		}
		info, err := os.Stat(src)
		if err != nil {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		if info.IsDir() {
			if sp.IsExternal() {
				skipped = append(skipped, filepath.Base(src))
				continue
			}
			if rel, ok := existingSpaceRel(sp, dir, src); ok {
				rels[i], dirs[rel] = rel, true
				continue
			}
			rel, err := vault.ImportFolder(src, sp.Root, dir)
			if err != nil {
				a.notify("导入 %s 失败。%v", filepath.Base(src), err)
				continue
			}
			created = append(created, rel)
			rels[i], dirs[rel] = rel, true
			continue
		}
		if !info.Mode().IsRegular() || !isImportableDoc(src) {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		full, err := filepath.Abs(src)
		if err == nil {
			full, err = filepath.EvalSymlinks(full)
		}
		if err != nil {
			a.notify("导入 %s 失败。%v", filepath.Base(src), err)
			continue
		}
		if !isImportableDoc(full) || !sameImportableExt(src, full) {
			skipped = append(skipped, filepath.Base(src))
			continue
		}
		if sp.IsExternal() {
			rels[i] = sp.AddExternal(full)
			created = append(created, rels[i])
			continue
		}
		if rel, ok := existingSpaceRel(sp, dir, src); ok {
			rels[i] = rel
			continue
		}
		rel, err := vault.ImportFile(src, sp.Root, dir)
		if err != nil {
			a.notify("导入 %s 失败。%v", filepath.Base(src), err)
			continue
		}
		created = append(created, rel)
		rels[i] = rel
	}
	if len(skipped) > 0 {
		if sp.IsExternal() {
			a.notify("仅支持拖入 Markdown (.md)、MDZip (.mdz)、PDF、HTML 和 EPUB 文档：%s 未导入。", strings.Join(skipped, "、"))
		} else {
			a.notify("仅支持拖入文件夹及 Markdown (.md)、MDZip (.mdz)、PDF、HTML 和 EPUB 文档：%s 未导入。", strings.Join(skipped, "、"))
		}
	}
	if !slices.ContainsFunc(rels, func(rel string) bool { return rel != "" }) {
		return "", -1
	}
	expandDirChain(sp, dir)
	for d := range dirs {
		sp.SetExpanded(d, true)
	}
	if len(created) > 0 {
		a.clearPicks("")
		a.dismissPreview()
		a.saveState()
		delete(a.pageTrees, sp.ID)
		a.refreshTree()
		a.refreshSearch()
		if !a.now.IsZero() {
			if a.fileDrop.pulse == nil {
				a.fileDrop.pulse = make(map[place]time.Time, len(created))
			}
			for _, rel := range created {
				a.fileDrop.pulse[place{sp.ID, rel}] = a.now
			}
		}
		if !sp.IsExternal() {
			targets := a.trackUndoCopies(sp.ID, created)
			a.offerUndo(fmt.Sprintf(i18n.T("已导入到「%s」"), folderName(sp, dir)), countLabel(created), func() {
				a.trashCopied(targets)
			})
		}
	} else if len(dirs) > 0 {
		a.saveState()
	}
	firstDoc, index := a.firstImportedDoc(sp, rels, dirs)
	if firstDoc != "" && len(created) > 0 && !a.now.IsZero() {
		a.fileDrop.landAt = a.now
	}
	return firstDoc, index
}

func (a *App) firstImportedDoc(sp *space.Space, rels []string, dirs map[string]bool) (string, int) {
	for i, rel := range rels {
		if rel == "" {
			continue
		}
		if !dirs[rel] {
			return rel, i
		}
		if sp == a.state.ActiveSpace() {
			if node := vault.Find(a.tree, rel); node != nil {
				if doc := firstTreeDoc(node); doc != "" {
					return doc, i
				}
				continue
			}
		}
		if full, err := vault.Resolve(sp.Root, rel); err == nil {
			if docs, err := vault.List(full); err == nil && len(docs) > 0 {
				return path.Join(rel, docs[0].Path), i
			}
		}
	}
	return "", -1
}

func firstTreeDoc(n *vault.Node) string {
	if n == nil {
		return ""
	}
	if !n.Dir {
		return n.Path
	}
	for _, ch := range n.Children {
		if !ch.Dir {
			return ch.Path
		}
	}
	for _, ch := range n.Children {
		if ch.Dir {
			if doc := firstTreeDoc(ch); doc != "" {
				return doc
			}
		}
	}
	return ""
}

// pickAndImportFolder opens a system directory picker and copies the selected
// folder into the active space's current folder.
func (a *App) pickAndImportFolder() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || a.win == nil {
		return
	}
	spaceID := sp.ID
	dir := a.currentDir()
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     i18n.T("选择要导入的文件夹…"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		p := paths[0]
		win.Update(func() {
			cur := a.state.Get(spaceID)
			if cur == nil || cur.IsExternal() {
				return
			}
			targetDir := dir
			if targetDir != "" {
				if full, err := vault.Resolve(cur.Root, targetDir); err != nil {
					targetDir = ""
				} else if fi, err := os.Stat(full); err != nil || !fi.IsDir() {
					targetDir = ""
				}
			}
			a.importDroppedFiles(cur, targetDir, []string{p})
		})
	}()
}

// Window and editor drops open Markdown files in place: a file that already
// lives in a folder space opens there (the deepest space wins, as for file
// associations), and any other one opens in the external space. Sidebar
// drops retain explicit import semantics. Register the whole batch before
// navigating once, so a pending save decision applies to the entire drop,
// then open the batch's first document.
func (a *App) handleWindowOrEditorFileDrop(w *docWindow, sp *space.Space, dir string, paths []string) {
	if sp == nil || len(paths) == 0 {
		return
	}
	var external, imported []string
	// Keep only the first Markdown target. Other resident files already
	// belong to their spaces, and the batch opens a single document.
	var target *space.Space
	var targetRel string
	firstMarkdown := len(paths)
	for i, p := range paths {
		if isMarkdownFile(p) {
			full, err := filepath.Abs(p)
			if err == nil {
				full, err = filepath.EvalSymlinks(full)
			}
			if err == nil && isMarkdownFile(full) {
				if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
					if w != nil && len(paths) == 1 && a.focusVisibleFile(info) {
						return
					}
					if owner, rel := a.folderSpaceForFile(full); owner != nil {
						if target == nil {
							target, targetRel, firstMarkdown = owner, rel, i
						}
						continue
					}
					// The external space registers out-of-space files
					// through its own import below.
					if !sp.IsExternal() {
						if external == nil {
							external = make([]string, len(paths))
						}
						external[i] = full
						continue
					}
				}
			}
		}
		if imported == nil {
			imported = make([]string, len(paths))
		}
		imported[i] = p
	}
	if !a.confirmFileDrop(w, sp, paths, func() { a.handleWindowOrEditorFileDrop(w, sp, dir, paths) }) {
		return
	}
	var ext *space.Space
	if len(external) > 0 {
		var err error
		if ext, err = a.externalSpace(); err != nil {
			a.notify("无法打开文件。%v", err)
			return
		}
	}
	regularRel, firstImport := a.importDroppedPaths(sp, dir, imported)
	externalRel, firstExternal := a.importDroppedPaths(ext, "", external)
	if externalRel != "" && firstExternal < firstMarkdown {
		target, targetRel, firstMarkdown = ext, externalRel, firstExternal
	}
	if regularRel != "" && firstImport < firstMarkdown {
		if w == nil {
			a.openIn(sp, regularRel)
			return
		}
		target, targetRel = sp, regularRel
	}
	if target == nil {
		return
	}
	if w != nil {
		a.openDroppedInWindow(w, target, targetRel)
	} else {
		a.showSystemDocument(target, targetRel)
	}
}

// handleEditorFileDrop routes files dropped onto an open document editor:
// images keep inline insertion, .md files open in place, folders and
// other importable docs import into the active space, and remaining drops fall
// back to insertImages (PDF/book blocks or skip notice).
func (a *App) handleEditorFileDrop(d *document, paths []string, at int) {
	if d == nil || d.closed.Load() {
		return
	}
	// Resolve the destination while the main document is still visible to
	// residentDocument. Only inline edits use a temporary document context.
	var w *docWindow
	sp := a.state.ActiveSpace()
	peek := a.dbPeek.open && a.dbPeek.doc == d
	if !a.activateDocument(d) && !peek {
		w = a.windowOf(d.space.ID, d.rel)
		if w == nil || w.doc != d {
			return
		}
		sp = d.space
	}
	dir := ""
	if d.space == sp && path.Dir(d.rel) != "." {
		dir = path.Dir(d.rel)
	}
	// In a picture drop, keep the existing inline PDF/book and skip-notice
	// behavior. Route real Markdown files separately so they are not lost.
	var markdown, others []string
	hasImage, hasFolder := false, false
	for _, p := range paths {
		info, err := os.Stat(p)
		if err == nil && info.Mode().IsRegular() {
			if isMarkdownFile(p) || vault.IsMDZ(p) {
				markdown = append(markdown, p)
				continue
			}
			hasImage = hasImage || isImage(p)
		} else if err == nil && info.IsDir() && sp != nil && !sp.IsExternal() {
			hasFolder = true
		}
		others = append(others, p)
	}
	switch {
	case hasImage && len(markdown) != 0:
		a.insertImagesFor(d, others, at, func() {
			// A late upload may finish after a manual switch. Never navigate
			// the user's new document or replace another pending save prompt.
			if a.unsaved.open || d.closed.Load() {
				return
			}
			if w != nil {
				if w.doc != d {
					return
				}
			} else if a.state.ActiveSpace() != sp || a.doc != d && !(peek && a.dbPeek.open && a.dbPeek.doc == d) {
				return
			}
			a.handleWindowOrEditorFileDrop(w, sp, dir, markdown)
		})
	case !hasImage && (len(markdown) != 0 || hasFolder):
		a.handleWindowOrEditorFileDrop(w, sp, dir, paths)
	default:
		a.insertImagesFor(d, paths, at, nil)
	}
}

// applyImportPulse animates a freshly imported sidebar row sliding in and
// glowing with an accent highlight pulse, returning the glow alpha in [0, 1].
func (a *App) applyImportPulse(row ui.Element, p place) float32 {
	c := ui.Current()
	if len(a.fileDrop.pulse) == 0 {
		return 0
	}
	start, ok := a.fileDrop.pulse[p]
	if !ok {
		return 0
	}
	if a.reduceMotion || start.IsZero() {
		delete(a.fileDrop.pulse, p)
		return 0
	}
	elapsed := c.Now().Sub(start)
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed >= fileDropPulseDur {
		delete(a.fileDrop.pulse, p)
		return 0
	}
	if elapsed < fileDropEnterDur {
		u := float32(elapsed) / float32(fileDropEnterDur)
		inv := 1 - u
		k := 1 - inv*inv*inv
		row.Style(s.Translate(-10*(1-k), 0)).Style(ui.LiveOpacity(0.25 + 0.75*k))
	}
	a.wakeModelAfter(0)
	return 1 - float32(elapsed)/float32(fileDropPulseDur)
}

// fileDropOverlayView draws the non-interactive drop target card or sidebar
// pill while external files are dragged over the window.
func (a *App) fileDropOverlayView() {
	c := ui.Current()
	type indicator struct {
		kind fileDropKind
		name string
	}
	ui.DynamicOn(func() indicator {
		a.watchModel()
		if !a.fileDrop.over {
			return indicator{}
		}
		return indicator{a.fileDrop.targetKind, a.fileDrop.targetName}
	}, func(current indicator) {
		if current.kind == fileDropNone {
			return
		}
		kind, name := current.kind, current.name
		ui.Overlay(func() {
			root := ui.Box().Key("file-drop-overlay").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: fileDropFadeDur}, Opacity: true})).IgnoreInput(true)
			const v = float32(1)
			t := c.Theme()
			cols := previewColors(t, a.look)
			since := c.Now()
			wave := func(p *ui.Painter, speed float64) float32 {
				if a.reduceMotion {
					return 0
				}
				p.RepaintNext()
				return float32(math.Sin(p.Now().Sub(since).Seconds() * speed))
			}
			sp := a.state.ActiveSpace()
			external := sp != nil && sp.IsExternal()
			windowTitle := fmt.Sprintf(i18n.T("松手打开或导入到「%s」"), name)
			windowHint := i18n.T("外部 .md 原位打开，文件夹与其它文档导入")
			sidebarHint := i18n.T("文件夹 / .md / .pdf 等")
			if external {
				windowTitle = fmt.Sprintf(i18n.T("松手导入到「%s」"), name)
				windowHint = i18n.T("仅支持 Markdown (.md)、PDF、HTML 和 EPUB")
				sidebarHint = i18n.T("仅支持 .md / .pdf / .html / .epub")
			}

			switch kind {
			case fileDropWindow:
				scrimAlpha := float32(0.14)
				if t.Dark {
					scrimAlpha = 0.32
				}
				root.Style(s.Background(black.Alpha(scrimAlpha*v))).Style(s.Align(s.Center), s.Justify(s.Center))
				root.Children(func() {
					card := ui.Column().Key("file-drop-card").Style(s.Width(340), s.Height(214), s.Radius(18), s.Padding(20, 22), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Background(cols.fill), s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: scaleAlpha(cols.shadow, v)}), s.Opacity(v)).Style(s.Scale(0.94 + 0.06*v))

					card.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Border(r, scaleAlpha(cols.rim, v), 1, 18)
						inset := ui.Rect{X: r.X + 7, Y: r.Y + 7, W: max(0, r.W-14), H: max(0, r.H-14)}
						p.Fill(inset, s.Palette.Accent.Alpha(0.045*v), 12)
						p.StrokeDashed(inset, s.Palette.Accent.Alpha(.65+.25*(.5+.5*wave(p, 3.2))), 12, 1.5)
					})
					card.Children(func() {
						glyph := ui.Box().Key("file-drop-glyph").Style(s.Width(148), s.Height(84))
						glyph.Draw(func(p *ui.Painter, r ui.Rect) {
							paintFannedDocCards(p, r, t, cols, a.paperDark, v, 2.5*wave(p, 2.4))
						})
						ui.Text(windowTitle).
							Style(s.FontSize(15), s.FontWeight(600), s.TextColor(cols.title), s.SingleLine(true))
						ui.Text(windowHint).
							Style(s.FontSize(12), s.TextColor(cols.muted), s.SingleLine(true))
					})
				})
			case fileDropSidebar, fileDropFolder:
				root.Children(func() {
					pill := ui.Row().Key("file-drop-pill").Style(s.Position(s.Absolute), s.Left(10), s.Bottom(56), s.Width(func() float32 { a.watchModel(); return max(80, a.sidebarPaneWidth()-20) }), s.Padding(10, 12), s.Radius(12), s.Gap(10), s.Align(s.Center), s.Background(cols.fill), s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 22, Spread: 0, Color: scaleAlpha(cols.shadow, v)}), s.Opacity(v)).Style(s.Translate(0, 8*(1-v)))
					pill.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Border(r, scaleAlpha(cols.rim, v), 1, 12)
						inset := ui.Rect{X: r.X + 2.5, Y: r.Y + 2.5, W: max(0, r.W-5), H: max(0, r.H-5)}
						p.StrokeDashed(inset, s.Palette.Accent.Alpha((0.55+0.25*(.5+.5*wave(p, 3.2)))*v), 10, 1.25)
					})
					pill.Children(func() {
						glyph := ui.Box().Key("file-drop-mini").Style(s.Width(34), s.Height(28)).Style(s.NoShrink(true))
						glyph.Draw(func(p *ui.Painter, r ui.Rect) {
							paintMiniFannedDocCards(p, r, t, cols, a.paperDark, v)
						})
						ui.Column().Key("file-drop-pill-text").Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Textf(i18n.T("导入到「%s」"), name).
								Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(cols.title), s.SingleLine(true))
							ui.Text(sidebarHint).
								Style(s.FontSize(11), s.TextColor(cols.muted), s.SingleLine(true))
						})
					})
				})
			case fileDropSpaceBar:
				root.Children(func() {
					pill := ui.Row().Key("file-drop-spacebar-pill").Style(s.Position(s.Absolute), s.Left(10), s.Bottom(48), s.Width(func() float32 { a.watchModel(); return max(80, a.sidebarPaneWidth()-20) }), s.Padding(10, 12), s.Radius(12), s.Gap(10), s.Align(s.Center), s.Background(cols.fill), s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 22, Spread: 0, Color: scaleAlpha(cols.shadow, v)}), s.Opacity(v)).Style(s.Translate(0, 8*(1-v)))
					pill.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Border(r, scaleAlpha(cols.rim, v), 1, 12)
						inset := ui.Rect{X: r.X + 2.5, Y: r.Y + 2.5, W: max(0, r.W-5), H: max(0, r.H-5)}
						p.StrokeDashed(inset, s.Palette.Accent.Alpha((0.55+0.25*(.5+.5*wave(p, 3.2)))*v), 10, 1.25)
					})
					pill.Children(func() {
						ui.Icon(iconFolderOpen).Style(s.FontSize(18), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						ui.Column().Key("file-drop-spacebar-text").Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(i18n.T("打开文件夹作为空间")).
								Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(cols.title), s.SingleLine(true))
							ui.Text(i18n.T("就地使用，不拷贝文件")).
								Style(s.FontSize(11), s.TextColor(cols.muted), s.SingleLine(true))
						})
					})
				})
			}
		})
	})
}

func paintFannedDocCards(p *ui.Painter, r ui.Rect, t *ui.Theme, cols previewLook, paperDark bool, v, floatOffset float32) {
	docTh := documentTheme(paperDark)
	paper := docTh.Background.Alpha(v)
	lineInk := docTh.TextMuted.Alpha(0.28 * v)
	rim := scaleAlpha(cols.outline, v)
	shadow := scaleAlpha(cols.shadow, 0.75*v)
	mdLabel, pdfLabel := fileDropCardLabels()

	cx, cy := r.X+r.W/2, r.Y+r.H/2
	const cardW, cardH = float32(48), float32(60)

	paintCard := func(card ui.Rect, deg float32, accent s.Color, label *textlayout.TextLayout) {
		mx, my := card.X+card.W/2, card.Y+card.H/2
		p.Transform(ui.Rotation(deg).Around(mx, my), func() {
			p.Shadow(card, 8, 0, 5, 14, 0, shadow)
			p.Fill(card, paper, 8)
			p.Border(card, rim, 1, 8)
			p.Fill(ui.Rect{X: card.X + 8, Y: card.Y + 9, W: 18, H: 3.5}, accent.Alpha(0.75*v), 1.75)
			p.Fill(ui.Rect{X: card.X + 8, Y: card.Y + 17, W: card.W - 16, H: 2.5}, lineInk, 1.25)
			p.Fill(ui.Rect{X: card.X + 8, Y: card.Y + 23, W: card.W - 22, H: 2.5}, lineInk, 1.25)
			pill := ui.Rect{X: card.X + 8, Y: card.Y + card.H - 21, W: card.W - 16, H: 14}
			p.Fill(pill, accent.Alpha(0.14*v), 4)
			lw, lh := label.Size()
			label.Draw(p, pill.X+(pill.W-lw)/2, pill.Y+(pill.H-lh)/2, accent.Alpha(v))
		})
	}

	left := ui.Rect{X: cx - cardW + 1 + 4*(1-v), Y: cy - cardH/2 - 2 - floatOffset, W: cardW, H: cardH}
	right := ui.Rect{X: cx - 1 - 4*(1-v), Y: cy - cardH/2 + 2 + floatOffset, W: cardW, H: cardH}
	paintCard(left, -8.5*v, t.Accent, mdLabel)
	paintCard(right, 8.5*v, t.Danger, pdfLabel)
}

func paintMiniFannedDocCards(p *ui.Painter, r ui.Rect, t *ui.Theme, cols previewLook, paperDark bool, v float32) {
	docTh := documentTheme(paperDark)
	paper := docTh.Background.Alpha(v)
	rim := scaleAlpha(cols.outline, v)
	shadow := scaleAlpha(cols.shadow, 0.5*v)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	const cardW, cardH = float32(15), float32(20)

	paintMini := func(card ui.Rect, deg float32, accent s.Color) {
		p.Transform(ui.Rotation(deg).Around(card.X+card.W/2, card.Y+card.H/2), func() {
			p.Shadow(card, 4, 0, 2, 6, 0, shadow)
			p.Fill(card, paper, 4)
			p.Border(card, rim, 0.85, 4)
			p.Fill(ui.Rect{X: card.X + 3, Y: card.Y + 4, W: card.W - 6, H: 2.5}, accent.Alpha(0.8*v), 1)
			p.Fill(ui.Rect{X: card.X + 3, Y: card.Y + 9, W: card.W - 6, H: 1.5}, docTh.TextMuted.Alpha(0.3*v), 0.75)
			p.Fill(ui.Rect{X: card.X + 3, Y: card.Y + 13, W: card.W - 8, H: 1.5}, docTh.TextMuted.Alpha(0.3*v), 0.75)
		})
	}

	paintMini(ui.Rect{X: cx - cardW + 3, Y: cy - cardH/2 - 1, W: cardW, H: cardH}, -8*v, t.Accent)
	paintMini(ui.Rect{X: cx - 3, Y: cy - cardH/2 + 1, W: cardW, H: cardH}, 8*v, t.Danger)
}
