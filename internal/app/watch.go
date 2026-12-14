package app

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// errConflict and errMissing stop a save that would overwrite a change made
// elsewhere, or bring back a file someone moved or deleted, until the user
// chooses (conflictBar).
var (
	errConflict = errors.New("文件已在其他地方修改")
	errMissing  = errors.New("文件已被移动或删除")
)

// watchFunc follows the folder at root, calling changed on the main thread
// with what changed in it, and returns how to stop. Tests leave it nil.
type watchFunc func(root string, changed func([]mygo.FileEvent)) (stop func())

// folderWatch is a running watch of a space's folder.
type folderWatch struct {
	root  string
	alive *atomic.Bool
	stop  func()
}

// watchFolder is the watchFunc of the running app. The watch starts on a
// goroutine, since WatchFiles returns only once the whole tree is enrolled.
// If the watch ends unexpectedly (e.g. disconnected network share or removed
// folder), it marks itself dead so the next syncWatches can re-enroll it.
func (a *App) watchFolder(root string, changed func([]mygo.FileEvent)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	alive := &atomic.Bool{}
	alive.Store(true)
	a.pendingWatchAlive = alive
	go func() {
		markDead := func() {
			alive.Store(false)
			if ctx.Err() == nil && a.win != nil {
				a.win.Update(func() { a.pruneDeadWatches() })
			}
		}
		w, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
			Recursive: true,
			// The same folders vault.List leaves out, so that a busy .git
			// does not wake the window.
			Ignore: func(p string, isDir bool) bool {
				slash := filepath.ToSlash(p)
				name := path.Base(slash)
				if name == ".arcmd" || strings.HasSuffix(slash, "/.arcmd") {
					return false
				}
				if strings.Contains(slash, "/.arcmd/history") || strings.HasPrefix(slash, ".arcmd/history") ||
					strings.Contains(slash, "/.arcmd/templates") || strings.HasPrefix(slash, ".arcmd/templates") {
					return true
				}
				if strings.Contains(slash, "/.arcmd/comments") || strings.HasPrefix(slash, ".arcmd/comments") {
					if isDir {
						return name == "trash"
					}
					return filepath.Ext(name) != ".json"
				}
				return strings.HasPrefix(name, ".") || isDir && name == "node_modules"
			},
		})
		if err != nil {
			markDead()
			return
		}
		for {
			events, err := w.Next(ctx)
			if err != nil {
				markDead()
				return
			}
			a.win.Update(func() { changed(events) })
		}
	}()
	return cancel
}

func (a *App) pruneDeadWatches() {
	for id, w := range a.watches {
		if w.alive != nil && !w.alive.Load() {
			delete(a.watches, id)
		}
	}
}

// syncWatches keeps a watch on the active space's folder and on the folder
// of the open document, a favorite of another space perhaps, and stops the
// others.
func (a *App) syncWatches() {
	if a.watchFiles == nil {
		return
	}
	want := map[string]*space.Space{}
	if sp := a.state.ActiveSpace(); sp != nil {
		want[sp.ID] = sp
	}
	if a.doc != nil {
		want[a.doc.space.ID] = a.doc.space
	}
	for _, session := range a.sessions {
		if session.split != nil {
			for _, p := range session.split.panes {
				if p.doc != nil {
					want[p.doc.space.ID] = p.doc.space
				}
			}
		}
	}
	type target struct {
		sp        *space.Space
		root, rel string
	}
	targets := map[string]target{}
	for id, sp := range want {
		if sp.IsExternal() {
			for rel := range sp.ExternalFiles {
				if full, err := vault.Files(sp.ExternalFiles).Resolve(rel); err == nil {
					targets[id+":"+rel] = target{sp, full, rel}
				}
			}
		} else {
			targets[id] = target{sp: sp, root: sp.Root}
		}
	}
	a.pruneDeadWatches()
	for id, w := range a.watches {
		if target, ok := targets[id]; !ok || target.root != w.root {
			w.stop()
			delete(a.watches, id)
		}
	}
	for id, target := range targets {
		if _, ok := a.watches[id]; ok {
			continue
		}
		if a.watches == nil {
			a.watches = map[string]folderWatch{}
		}
		a.pendingWatchAlive = nil
		stop := a.watchFiles(target.root, func(events []mygo.FileEvent) {
			defer a.modelChanged()
			if target.sp.IsExternal() {
				a.externalChanged(target.sp, target.rel, target.root, events)
			} else {
				a.filesChanged(target.sp.ID, events)
			}
		})
		alive := a.pendingWatchAlive
		a.pendingWatchAlive = nil
		a.watches[id] = folderWatch{target.root, alive, stop}
	}
}

// A single-file watch never enumerates the external file's parent tree.
func (a *App) externalChanged(sp *space.Space, rel, full string, events []mygo.FileEvent) {
	if sp.ExternalFiles[rel] != full {
		return // a stopped watch may still have a queued callback
	}
	a.invalidateConflictsCache()
	for _, e := range events {
		if e.Op == mygo.FileRename && e.OldPath == filepath.Base(full) && vault.IsDocument(e.Path) {
			if next, err := vault.Resolve(filepath.Dir(full), e.Path); err == nil {
				to := sp.AddExternal(next)
				a.moved(sp, rel, to)
				rel, full = to, next
			}
		}
	}
	for _, d := range a.residentDocuments() {
		if d.space == sp && d.rel == rel {
			a.withDocument(d, a.checkDisk)
		}
	}
	a.refreshExternalTree(sp)
}

// filesChanged follows changes to the folder of the space with the ID:
// files appearing, going or moving redraw its tree, and a change to the
// open document's file reloads or guards it (checkDisk). Writes alone keep
// the tree, as autosave writes the open document often.
func (a *App) filesChanged(id string, events []mygo.FileEvent) {
	sp := a.state.Get(id)
	if sp == nil {
		return
	}
	a.invalidateResolvedImages()
	defer a.modelChanged()
	for _, d := range a.visibleDocuments() {
		if d.ed != nil {
			d.ed.RefreshResources()
		}
		if d.sourcePreviewEd != nil {
			d.sourcePreviewEd.RefreshResources()
		}
	}
	a.invalidateConflictsCache()
	// Where files moved to, and whether attachments may have moved into the
	// space's folder — both read before a.moved follows the renames below,
	// which also updates the space's attachment folder.
	moves := renameMoves(sp, events)
	attachmentsMoved := a.attachmentsTouched(sp, events)
	docs := a.residentDocuments()
	touched := map[*document]bool{}
	structural := false
	var treeNodes []*vault.Node
	treeLoaded := false
	cardsTouched := false
	var touchedCommentSidecars map[string]bool
	for _, e := range events {
		if e.Path == "." || within(e.Path, cards.DirName) || within(e.OldPath, cards.DirName) {
			cardsTouched = true
		}
		ep := filepath.ToSlash(e.Path)
		op := filepath.ToSlash(e.OldPath)
		if (strings.HasPrefix(ep, ".arcmd/comments/") && filepath.Ext(ep) == ".json" && !strings.HasPrefix(ep, ".arcmd/comments/trash/")) ||
			(strings.HasPrefix(op, ".arcmd/comments/") && filepath.Ext(op) == ".json" && !strings.HasPrefix(op, ".arcmd/comments/trash/")) {
			if touchedCommentSidecars == nil {
				touchedCommentSidecars = make(map[string]bool)
			}
			if ep != "" {
				touchedCommentSidecars[filepath.Base(ep)] = true
			}
			if op != "" {
				touchedCommentSidecars[filepath.Base(op)] = true
			}
		}
		if e.Path == "." || vault.IsDocument(e.Path) || vault.IsDocument(e.OldPath) || e.Op != mygo.FileWrite {
			a.home.indexDirty = true
		}
		if e.Op != mygo.FileWrite {
			if !treeLoaded {
				treeNodes, _ = a.treeOf(sp)
				treeLoaded = true
			}
			if !knownWatcherOverwrite(treeNodes, e) {
				structural = true
			}
		}
		for _, d := range docs {
			if d.space != sp {
				continue
			}
			if e.Path == "." || within(d.rel, e.Path) || e.Op == mygo.FileRename && within(d.rel, e.OldPath) {
				touched[d] = true
			}
		}
		if e.Op == mygo.FileRename && e.OldPath != "" && !strings.HasPrefix(path.Base(e.OldPath), ".") {
			a.moved(sp, e.OldPath, e.Path)
		}
		if e.Op == mygo.FileRemove && !sp.IsExternal() && vault.IsDocument(e.Path) && a.residentDocument(sp.ID, e.Path) == nil {
			if full, err := vault.Resolve(sp.Root, e.Path); err == nil {
				if _, err := os.Lstat(full); errors.Is(err, os.ErrNotExist) {
					if err := comments.ArchiveMissing(sp.Root, e.Path); err != nil {
						a.notify("清理「%s」的评论存储失败：%v", path.Base(e.Path), err)
					}
				}
			}
		}
		if e.Op == mygo.FileRemove && attachmentFolder(sp) != "" && within(sp.AttachmentsDir, e.Path) {
			if folder, ok := folderPath(sp.Root, sp.AttachmentsDir); ok {
				if _, err := os.Stat(folder); errors.Is(err, os.ErrNotExist) {
					sp.SetAttachmentsDir("")
					delete(a.attachmentRelinks, sp.ID)
					a.saveState()
				}
			}
		}
	}
	if cardsTouched && a.cardIndex != nil {
		a.releaseNoteResource(a.cardImgDocs[id])
		delete(a.cardImgDocs, id)
		a.refreshCards()
	}
	if structural {
		delete(a.pageTrees, id)
		if a.state.ActiveSpace() == sp {
			a.refreshTree()
		}
	}
	for _, d := range docs {
		if touched[d] {
			a.withDocument(d, a.checkDisk)
		}
	}
	if attachmentsMoved {
		a.relinkAttachments(sp, moves)
	}
	if len(events) > 0 {
		a.invalidatePageDBCache(id)
		a.refreshOpenDatabases(id)
	}
	if len(touchedCommentSidecars) > 0 {
		for _, d := range docs {
			if d.space == sp && d.supportsComments() {
				base := filepath.Base(comments.SidecarPath(sp.Root, d.rel))
				if touchedCommentSidecars[base] {
					a.reloadDocCommentsFromDisk(d)
				}
			}
		}
	}

}

// knownWatcherOverwrite reports whether an atomic save overwrite emitted as
// FileCreate or temp-dotfile FileRename targets a document already in the tree.
func knownWatcherOverwrite(nodes []*vault.Node, e mygo.FileEvent) bool {
	switch e.Op {
	case mygo.FileWrite:
		return true
	case mygo.FileCreate:
		return nodes != nil && vault.Find(nodes, e.Path) != nil
	case mygo.FileRename:
		return nodes != nil && (e.OldPath == "" || strings.HasPrefix(path.Base(e.OldPath), ".")) && vault.Find(nodes, e.Path) != nil
	default:
		return false
	}
}

// within reports whether rel is p or inside the folder p.
func within(rel, p string) bool {
	return rel == p || strings.HasPrefix(rel, p+"/")
}

// checkDisk compares the open document's file with what ArcMD last read
// or wrote. A change replaces a document without unsaved edits; with
// edits, it waits for the user (conflictBar). A file gone closes a
// document without edits, and keeps one with edits open, unsaved.
func (a *App) checkDisk() {
	defer a.modelChanged()
	d := a.doc
	if d == nil {
		return
	}
	if d.pollAsyncSave(); d.saving {
		return
	}
	text, err := readDocSource(d.space, d.rel)
	if d.pollAsyncSave(); d.saving {
		return
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !(d.space.IsExternal() && vault.Files(d.space.ExternalFiles).Missing(d.rel)) {
			return
		}
		if d.loadErr != nil || !d.hasUnsavedChanges() {
			a.closeMissing()
			return
		}
		d.missing, d.conflict = true, false
		return
	}
	d.missing = false
	if text == d.diskText {
		d.conflict = false
		return
	}
	if d.loadErr != nil || !d.hasUnsavedChanges() {
		a.replaceDoc(text)
		return
	}
	d.conflict, d.diskNow = true, text
}

// replaceDoc shows text as the open document, where the old one was
// scrolled to.
func (a *App) replaceDoc(text string) {
	old := a.doc
	d := a.openDoc(old.space, old.rel, text, old.source)
	if old.isWhiteboard() && d.isWhiteboard() {
		d.board.PreserveViewport(old.board)
	} else if old.isPDF() && d.isPDF() {
		zoom, fit := old.pdf.ViewState()
		page, frac := old.pdf.Position()
		d.pdf.RestoreViewState(zoom, fit)
		d.pdf.RestorePosition(page, frac)
		d.pdf.SidebarOpen = old.pdf.SidebarOpen
	} else if old.isBook() && d.isBook() {
		ch, sy := old.book.Position()
		d.book.RestorePosition(ch, sy)
		d.book.SidebarOpen = old.book.SidebarOpen
		d.book.ShowSource = old.book.ShowSource
	} else if old.isMDZ() && d.isMDZ() {
		d.mdz.preserveFrom(old.mdz)
	} else if old.isDatabase() && d.isDatabase() {
		if v := old.dbView.Store.Database().ActiveView; v != "" {
			d.dbView.SetActiveView(v)
		}
	} else {
		d.ed.Scroll = old.ed.Scroll
		if old.source {
			d.previewScroll = old.previewScroll
		}
	}
	a.search.writeSeq++
	d.savedSeq = a.search.writeSeq
	a.replaceReferences(old, d)
	a.refreshSearch()
}

// closeMissing closes the open document whose file is gone.
func (a *App) closeMissing() {
	d := a.doc
	if d.supportsComments() {
		if err := comments.ArchiveMissing(d.space.Root, d.rel); err != nil {
			d.missing = true
			a.notify("清理「%s」的评论存储失败：%v", d.title(), err)
			return
		}
	}
	a.replaceReferences(d, nil)
	a.forgetCopied(d.space.ID, d.rel)
	a.state.Forget(d.space.ID, d.rel)
	a.forgetReadingPositions(d.space.ID, d.rel)
	a.saveState()
	a.notify("「%s」已被移动或删除。", d.title())
}

// useDisk drops the edits of a document in conflict for its file.
func (a *App) useDisk() {
	d := a.doc
	if d == nil {
		return
	}
	if d.missing {
		a.closeMissing()
		return
	}
	if d.conflict {
		a.replaceDoc(d.diskNow)
	}
}

// keepMine writes the edits of a document in conflict over its file, or
// where its file was.
func (a *App) keepMine() {
	d := a.doc
	if d == nil {
		return
	}
	if err := d.write(true); err != nil {
		a.notify("保存 %s 失败。%v", d.title(), err)
		return
	}
	a.syncSavedSearch(d)
	if d.space.IsExternal() {
		a.refreshExternalTree(d.space)
	} else {
		a.refreshTree()
	}
}

// conflictBar sits over a document whose file changed or went elsewhere
// while it has unsaved edits. Autosave waits until the user chooses.
func (a *App) conflictBar() {
	a.conflictBarFor(a.doc)
}

func (a *App) documentConflictBars(d *document) {
	type state struct {
		conflict, missing bool
		generation        uint64
		path              string
	}
	ui.DynamicOn(func() state { a.watchModel(); return state{d.conflict, d.missing, a.docConflictGen, d.rel} }, func(state) {
		a.conflictBarFor(d)
		a.syncConflictBarFor(d)
	})
}

func (a *App) conflictBarFor(d *document) {
	if d == nil || !d.conflict && !d.missing {
		return
	}

	msg := "「" + d.title() + i18n.T("」已在其他地方修改，这里还有未保存的修改。")
	mine, theirs := i18n.T("保留我的修改"), i18n.T("使用磁盘上的版本")
	if d.missing {
		msg = "「" + d.title() + i18n.T("」的文件已被移动或删除，这里还有未保存的修改。")
		mine, theirs = i18n.T("重新保存到原位置"), i18n.T("放弃修改并关闭")
	}
	ui.Row().Key("conflict").Style(s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.Warning.Alpha(0.14))).Role(ui.RoleStatus).Children(func() {
		ui.Icon(iconAlert).Style(s.FontSize(15), s.TextColor(s.Palette.Warning))
		ui.Text(msg).Style(s.Grow(1), s.MinWidth(0))
		if d.conflict && !d.missing && !d.isWhiteboard() && !d.isDatabase() {
			a.button("merge3", i18n.T("三栏合并…"), sbtnSecondary, false).OnClick(func() {
				a.activateDocument(d)
				a.openMergeForDiskConflict(d)
			})
		}
		a.button("theirs", theirs, sbtnSecondary, false).OnClick(func() {
			a.activateDocument(d)
			a.useDisk()
		})
		a.button("mine", mine, sbtnPrimary, false).OnClick(func() {
			a.activateDocument(d)
			a.keepMine()
		})
	})
}
