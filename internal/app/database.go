package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const untitledDatabase = "未命名数据库"

type dbPeekState struct {
	open           bool
	mode           string // dbview.OpenSidePeek | dbview.OpenCenterPeek
	pendingMode    string
	dbDoc          *document
	recordID       string
	doc            *document
	inlineBody     string
	inlineTargetID string
	inlineEd       *editor.Editor
	inlineEdVer    uint64
	editingTitle   bool
	titleDraft     string
	propsExpanded  bool
	panelWidth     float32
	lastDocVer     uint64
	resizing       bool
}

type pageDBEntry struct {
	dbRel string
	store *database.Store
	state *dbview.State
}

type sidebarDBView struct {
	ID      string
	Name    string
	Type    database.ViewType
	Primary bool
}

type sidebarDBMeta struct {
	nodeModNano int64
	modTime     time.Time
	size        int64
	views       []sidebarDBView
}

type sidebarDBViewRename struct {
	spaceID string
	dbRel   string
	viewID  string
	draft   string
	pending bool
}

func (d *document) isDatabase() bool {
	return d != nil && d.dbView != nil && d.dbView.Store != nil
}

func databaseSpaceRoot(sp *space.Space, rel string) (spaceRoot, dbRel string) {
	if sp == nil {
		return "", rel
	}
	if sp.IsExternal() {
		if full, ok := sp.ExternalFiles[rel]; ok && full != "" {
			return filepath.Dir(full), filepath.Base(full)
		}
		return "", filepath.Base(rel)
	}
	return sp.Root, filepath.ToSlash(rel)
}

func openDatabaseDocument(sp *space.Space, rel, text string) *document {
	d := &document{space: sp, rel: rel, diskText: text}
	db, err := database.DecodeDatabaseMarkdown(text)
	if err != nil {
		d.loadErr = err
		db = database.NewDefault(vault.Title(rel), database.SourceConfig{Type: database.SourceFolder})
	}
	spaceRoot, dbRel := databaseSpaceRoot(sp, rel)
	store := database.NewStore(spaceRoot, dbRel, db)
	if d.loadErr == nil && spaceRoot != "" {
		if _, rerr := store.Refresh(nil); rerr != nil {
			d.saveErr = rerr
		}
	}
	d.dbView = dbview.NewState(store)
	d.dbBaseline = db.Digest()
	d.dbSavedRev = store.Revision()
	d.dbDirtySnapshot = false
	d.ed = editor.FromOwnedDocument(model.New())
	d.initLazyBaseline()
	d.source = false
	return d
}

func (d *document) databaseDigest() [32]byte {
	if !d.isDatabase() {
		return [32]byte{}
	}
	return d.dbView.Store.Database().Digest()
}

func (d *document) databaseDirty() bool {
	if !d.isDatabase() {
		return false
	}
	return d.dbDirtySnapshot || d.databaseDigest() != d.dbBaseline
}

func (d *document) writeDatabase(force bool) error {
	if !d.isDatabase() {
		return nil
	}
	if !d.databaseDirty() && !force {
		d.saveErr = nil
		return nil
	}
	if !force {
		disk, err := readFile(d.space, d.rel)
		switch {
		case isMissingDocFile(d.space, d.rel, err):
			d.missing = true
			return errMissing
		case err != nil:
			d.saveErr = err
			return err
		case disk != d.diskText:
			d.conflict, d.diskNow = true, disk
			return errConflict
		}
	}
	text, err := d.dbView.Store.EncodeMarkdown(time.Now())
	if err == nil {
		err = writeFile(d.space, d.rel, text)
	}
	if err != nil {
		d.saveErr = err
		return err
	}
	before := d.diskText
	d.diskText = text
	d.dbBaseline = d.databaseDigest()
	d.dbSavedRev = d.dbView.Store.Revision()
	d.dbDirtySnapshot = false
	d.saveErr = nil
	d.recordVersion(before)
	d.conflict, d.missing, d.diskNow = false, false, ""
	d.dirtyRev, d.dirtyKnown, d.dirtyNow = d.dbView.Store.Revision(), true, false
	d.dirtyVersion = d.dbView.Version()
	d.justSaved = true
	return nil
}

// newDatabase creates a new amphibious .db.md database in dir of the active
// space and opens it immediately.
func (a *App) newDatabase(dir string) {
	a.newDatabaseNamed(dir, "")
}

func (a *App) liveDocsForSpace(sp *space.Space) []database.LiveDoc {
	if sp == nil {
		return nil
	}
	now := time.Now()
	var out []database.LiveDoc
	for _, res := range a.residentDocuments() {
		if res == nil || res.space != sp || res.loadErr != nil {
			continue
		}
		if res.isDatabase() || res.isWhiteboard() || res.isPDF() {
			continue
		}
		if !vault.IsMarkdown(res.rel) {
			continue
		}
		if !res.hasUnsavedChanges() && !(a.dbPeek.open && a.dbPeek.doc == res) && res != a.doc {
			continue
		}
		out = append(out, database.LiveDoc{
			Path:      filepath.ToSlash(res.rel),
			Text:      res.text(),
			UpdatedAt: now,
		})
	}
	return out
}

func (a *App) refreshOpenDatabases(spaceID string) {
	a.refreshOpenDatabasesExcept(spaceID)
}

func (a *App) refreshOpenDatabasesExcept(spaceID string, skip ...*database.Store) {
	sp := a.state.Get(spaceID)
	if sp == nil {
		return
	}
	live := a.liveDocsForSpace(sp)
	refreshStore := func(st *database.Store) {
		if st == nil {
			return
		}
		if !slices.Contains(skip, st) {
			_, _ = st.Refresh(live)
		}
		st.InvalidateComputed()
	}
	for _, res := range a.residentDocuments() {
		if res != nil && res.space == sp && res.loadErr == nil && res.isDatabase() {
			refreshStore(res.dbView.Store)
		}
	}
	if a.dbPeek.open && a.dbPeek.dbDoc != nil && a.dbPeek.dbDoc.space == sp && a.dbPeek.dbDoc.isDatabase() {
		refreshStore(a.dbPeek.dbDoc.dbView.Store)
	}
	for k, entry := range a.pageDBCache {
		if entry != nil && entry.store != nil && strings.HasPrefix(k, spaceID+"\x00") {
			refreshStore(entry.store)
		}
	}
	for k, entry := range a.embedDBs {
		if entry != nil && entry.store != nil && strings.HasPrefix(k, spaceID+"\x00") {
			refreshStore(entry.store)
		}
	}
}

type appRelationHost struct {
	app *App
	sp  *space.Space
	src *database.Store
}

func (h *appRelationHost) resolveTargetRel(spaceRoot, targetDB string) string {
	rel := filepath.ToSlash(strings.TrimSpace(targetDB))
	if rel == "" {
		return ""
	}
	if vault.IsDatabase(rel) {
		return rel
	}
	if infos, err := database.ListSpaceDatabases(spaceRoot); err == nil {
		for _, info := range infos {
			if info.ID == targetDB || info.Title == targetDB || strings.TrimSuffix(info.RelPath, vault.ExtDatabase) == rel {
				return info.RelPath
			}
		}
	}
	return rel
}

func (h *appRelationHost) findOpenStore(targetDB string) (*database.Store, *document, string) {
	if h == nil || h.app == nil || h.sp == nil {
		return nil, nil, ""
	}
	targetClean := filepath.ToSlash(strings.TrimSpace(targetDB))
	for _, res := range h.app.residentDocuments() {
		if res != nil && res.space == h.sp && res.loadErr == nil && res.isDatabase() {
			db := res.dbView.Store.Database()
			if filepath.ToSlash(res.rel) == targetClean ||
				(db != nil && (db.ID == targetDB || db.Title == targetDB)) ||
				strings.TrimSuffix(filepath.ToSlash(res.rel), vault.ExtDatabase) == targetClean {
				return res.dbView.Store, res, res.rel
			}
		}
	}
	for k, entry := range h.app.pageDBCache {
		if entry != nil && entry.store != nil && strings.HasPrefix(k, h.sp.ID+"\x00") {
			db := entry.store.Database()
			if filepath.ToSlash(entry.dbRel) == targetClean ||
				(db != nil && (db.ID == targetDB || db.Title == targetDB)) ||
				strings.TrimSuffix(filepath.ToSlash(entry.dbRel), vault.ExtDatabase) == targetClean {
				return entry.store, nil, entry.dbRel
			}
		}
	}
	for k, entry := range h.app.embedDBs {
		if entry != nil && entry.store != nil && strings.HasPrefix(k, h.sp.ID+"\x00") {
			db := entry.store.Database()
			if filepath.ToSlash(entry.dbRel) == targetClean ||
				(db != nil && (db.ID == targetDB || db.Title == targetDB)) ||
				strings.TrimSuffix(filepath.ToSlash(entry.dbRel), vault.ExtDatabase) == targetClean {
				return entry.store, nil, entry.dbRel
			}
		}
	}
	return nil, nil, ""
}

func (h *appRelationHost) ResolveDatabase(spaceRoot, targetDB string) (*database.Database, []*database.Record, error) {
	if st, _, _ := h.findOpenStore(targetDB); st != nil {
		return st.Database(), st.Records(), nil
	}
	targetRel := h.resolveTargetRel(spaceRoot, targetDB)
	if targetRel == "" {
		return nil, nil, fmt.Errorf("database: relation target %q not found", targetDB)
	}
	extStore, err := database.Open(spaceRoot, targetRel, h.app.liveDocsForSpace(h.sp))
	if err != nil {
		return nil, nil, err
	}
	h.app.attachRelationHost(h.sp, extStore)
	return extStore.Database(), extStore.Records(), nil
}

func (h *appRelationHost) SyncExternalRelation(spaceRoot, targetDB, syncedPropID, sourceRef string, addTargets, removeTargets []string) ([]string, error) {
	if extStore, extDoc, _ := h.findOpenStore(targetDB); extStore != nil {
		affected, err := extStore.ApplySymmetricRelationDelta(syncedPropID, sourceRef, addTargets, removeTargets)
		if err == nil && len(affected) > 0 {
			h.app.flushDatabaseEditsToDocs(h.sp, extDoc, extStore, affected)
			h.app.refreshOpenDatabasesExcept(h.sp.ID, h.src, extStore)
		}
		return affected, err
	}
	targetRel := h.resolveTargetRel(spaceRoot, targetDB)
	if targetRel == "" || spaceRoot == "" {
		return nil, nil
	}
	extStore, err := database.Open(spaceRoot, targetRel, h.app.liveDocsForSpace(h.sp))
	if err != nil {
		return nil, err
	}
	affected, err := extStore.ApplySymmetricRelationDelta(syncedPropID, sourceRef, addTargets, removeTargets)
	if err == nil {
		if len(affected) > 0 {
			h.app.flushDatabaseEditsToDocs(h.sp, nil, extStore, affected)
		}
		if !h.sp.IsExternal() {
			if encoded, encErr := extStore.EncodeMarkdown(time.Now()); encErr == nil {
				if disk, rErr := readFile(h.sp, targetRel); rErr == nil && disk != encoded {
					_ = writeFile(h.sp, targetRel, encoded)
				}
			}
		}
		h.app.refreshOpenDatabasesExcept(h.sp.ID, h.src)
	}
	return affected, err
}

func (a *App) syncDatabaseEditsToDocs(sp *space.Space, dbDoc *document, store *database.Store, affectedPaths []string) {
	if sp == nil || store == nil {
		return
	}
	a.flushDatabaseEditsToDocs(sp, dbDoc, store, affectedPaths)
	a.refreshOpenDatabases(sp.ID)
	a.refreshSearch()
	a.modelChanged()
}

func (a *App) flushDatabaseEditsToDocs(sp *space.Space, dbDoc *document, store *database.Store, affectedPaths []string) {
	if sp == nil || store == nil {
		return
	}
	if dbDoc != nil {
		dbDoc.dbDirtySnapshot = true
	}
	db := store.Database()
	var schema []database.Property
	if db != nil {
		schema = db.Properties
	}
	for _, rel := range affectedPaths {
		rel = filepath.ToSlash(rel)
		rec := store.RecordByPath(rel)
		if rec == nil {
			continue
		}
		if res := a.residentDocument(sp.ID, rel); res != nil && res.loadErr == nil && !res.isDatabase() && !res.isWhiteboard() && !res.isPDF() && res.ed != nil {
			if !res.ed.ReadOnly {
				wasDirty := res.hasUnsavedChanges()
				var fm *database.FrontmatterDoc
				if strings.TrimSpace(res.ed.Doc.Frontmatter) != "" {
					fm, _, _, _ = database.SplitFrontmatter("---\n" + res.ed.Doc.Frontmatter + "\n---\n")
				} else {
					fm = &database.FrontmatterDoc{}
				}
				database.WritePropsToFrontmatter(schema, fm, rec.Props)
				res.ed.Engine.SetFrontmatter(fm.Format())

				if rec.Title != "" && len(res.ed.Doc.Blocks) > 0 &&
					res.ed.Doc.Blocks[0].Kind == "heading" &&
					res.ed.Doc.Blocks[0].Level == 1 &&
					res.ed.Doc.Blocks[0].Text() != rec.Title {
					blk := res.ed.Doc.Blocks[0]
					anchor, caret := res.ed.Engine.Anchor, res.ed.Engine.Caret
					res.ed.Engine.ReplaceBlockRuns(blk.ID, []model.Run{{Text: rec.Title}}, anchor, caret, res.ed.Engine.Typing, res.ed.Engine.Explicit)
				}
				if (a.autosaveEnabled() || !wasDirty) && !res.ed.Composing() {
					_ = res.write(false)
				}
				if a.dbPeek.open && a.dbPeek.doc == res {
					a.dbPeek.lastDocVer = res.ed.Version()
				}
			}
			continue
		}
		if err := store.FlushRecord(rec.ID); err != nil {
			a.notify("保存失败。%v", err)
		}
	}
	if dbDoc == nil && !sp.IsExternal() {
		a.flushCachedDatabaseMarkdown(sp, store)
	}
}

func (a *App) flushCachedDatabaseMarkdown(sp *space.Space, store *database.Store) {
	if sp == nil || sp.IsExternal() || store == nil {
		return
	}
	flushRel := func(dbRel string) {
		encoded, err := store.EncodeMarkdown(time.Now())
		if err != nil {
			return
		}
		disk, err := readFile(sp, dbRel)
		if err != nil || disk == encoded {
			return
		}
		_ = writeFile(sp, dbRel, encoded)
	}
	for _, entry := range a.pageDBCache {
		if entry != nil && entry.store == store && entry.dbRel != "" {
			flushRel(entry.dbRel)
			return
		}
	}
	for _, entry := range a.embedDBs {
		if entry != nil && entry.store == store && entry.dbRel != "" {
			flushRel(entry.dbRel)
			return
		}
	}
}

func (a *App) followDatabaseRecordMove(sp *space.Space, from, to string) {
	if sp == nil || from == to {
		return
	}
	a.invalidatePageDBCache(sp.ID)

	if vault.IsDatabase(from) && vault.IsDatabase(to) {
		oldDir := strings.TrimSuffix(from, vault.ExtDatabase)
		newDir := strings.TrimSuffix(to, vault.ExtDatabase)
		if oldDir != "" && newDir != "" && oldDir != newDir {
			if fullOld, err := resolveFile(sp, oldDir); err == nil {
				if info, serr := os.Stat(fullOld); serr == nil && info.IsDir() {
					if fullNew, nerr := resolveFile(sp, newDir); nerr == nil {
						if _, existErr := os.Stat(fullNew); errors.Is(existErr, fs.ErrNotExist) {
							a.releasePDFHandles(sp, oldDir)
							var movedDir string
							var mvErr error
							if parentDir(oldDir) == parentDir(newDir) {
								movedDir, mvErr = vault.Rename(sp.Root, oldDir, path.Base(newDir))
							} else {
								movedDir, mvErr = vault.Move(sp.Root, oldDir, parentDir(newDir))
							}
							if mvErr == nil && movedDir != "" {
								if !sp.IsExternal() {
									if cErr := comments.MoveDir(sp.Root, oldDir, sp.Root, movedDir); cErr != nil {
										a.notify("迁移目录评论失败：%v", cErr)
									}
								}
								a.state.Renamed(sp.ID, oldDir, movedDir)
								a.followOpenDocMove(sp, oldDir, movedDir)
								a.followCopied(sp.ID, oldDir, sp.ID, movedDir)
								a.saveState()
							} else {
								a.reopenResidentPDFs(sp, oldDir)
							}
						}
					}
				}
			}
		}
		for _, res := range a.residentDocuments() {
			if res != nil && res.space == sp && res.isDatabase() && res.rel == to {
				db := res.dbView.Store.Database()
				oldTitle := vault.Title(from)
				newTitle := vault.Title(to)
				if db != nil && db.Title == oldTitle && newTitle != "" && newTitle != db.Title {
					_ = res.dbView.Store.SetTitle(newTitle)
				}
				spaceRoot, dbRel := databaseSpaceRoot(sp, to)
				fresh := database.NewStore(spaceRoot, dbRel, res.dbView.Store.Database())
				_, _ = fresh.Refresh(a.liveDocsForSpace(sp))
				res.dbView.Store = fresh
				res.dbDirtySnapshot = true
			}
		}
		return
	}

	for _, res := range a.residentDocuments() {
		if res != nil && res.space == sp && res.loadErr == nil && res.isDatabase() {
			res.dbView.Store.RenameRecordPath(from, to)
			_, _ = res.dbView.Store.Refresh(a.liveDocsForSpace(sp))
			res.dbDirtySnapshot = true
		}
	}
	if a.dbPeek.open && a.dbPeek.dbDoc != nil && a.dbPeek.dbDoc.space == sp && a.dbPeek.doc != nil && under(a.dbPeek.doc.rel, from) {
		relTail := a.dbPeek.doc.rel[len(from):]
		a.dbPeek.doc.rel = to + relTail
		if a.dbPeek.recordID == from {
			a.dbPeek.recordID = to + relTail
		}
	}
}

func (a *App) renameDatabaseTitle(sp *space.Space, dbDoc *document, newTitle string) error {
	name := strings.TrimSpace(newTitle)
	if name == "" || sp == nil || sp.IsExternal() || dbDoc == nil || !dbDoc.isDatabase() {
		return nil
	}
	rel := dbDoc.rel
	if name == vault.Title(rel) {
		if err := dbDoc.dbView.Store.SetTitle(name); err != nil {
			a.notify("重命名 %s 失败。%v", path.Base(rel), err)
			return err
		}
		if a.autosaveEnabled() {
			_ = dbDoc.writeDatabase(false)
		}
		a.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, nil)
		return nil
	}
	if a.autosaveEnabled() && !a.flush() {
		return errors.New("save failed")
	}
	rel = dbDoc.rel
	sources := a.renameSources(sp, rel)
	to, err := a.renameWithResources(sp, rel, name)
	if err != nil {
		a.notify("重命名 %s 失败。%v", path.Base(rel), err)
		return err
	}
	if to != rel {
		a.moved(sp, rel, to)
		if vault.IsDocument(rel) {
			a.relinkDoc(sp, rel, to, sources)
		}
	}
	finalTitle := vault.Title(dbDoc.rel)
	if finalTitle != "" && dbDoc.dbView.Store.Database() != nil && dbDoc.dbView.Store.Database().Title != finalTitle {
		_ = dbDoc.dbView.Store.SetTitle(finalTitle)
	}
	a.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, nil)
	if a.autosaveEnabled() {
		_ = dbDoc.writeDatabase(false)
	}
	return nil
}

func (a *App) followOpenDocMove(sp *space.Space, from, to string) {
	for p, od := range a.openDocs {
		if od != nil && od.space == sp && under(od.rel, from) {
			delete(a.openDocs, p)
			od.rel = to + od.rel[len(from):]
			od.syncMovedPath()
			a.openDocs[place{sp.ID, od.rel}] = od
		}
	}
	if a.doc != nil && a.doc.space == sp && under(a.doc.rel, from) {
		a.doc.rel = to + a.doc.rel[len(from):]
		a.doc.syncMovedPath()
	}
}

const maxDBThumbCache = 128

func (a *App) clearDBThumbCache(spaceID string) {
	if len(a.dbThumbCache) == 0 {
		a.dbThumbOrder = nil
		return
	}
	if spaceID == "" {
		for _, c := range a.dbThumbCache {
			if c.resource.Bitmap != nil {
				c.resource.Bitmap.ReleasePixels()
			}
		}
		clear(a.dbThumbCache)
		a.dbThumbOrder = nil
		return
	}
	prefix := spaceID + "\x00"
	for k, c := range a.dbThumbCache {
		if strings.HasPrefix(k, prefix) {
			if c.resource.Bitmap != nil {
				c.resource.Bitmap.ReleasePixels()
			}
			delete(a.dbThumbCache, k)
		}
	}
	a.dbThumbOrder = slices.DeleteFunc(a.dbThumbOrder, func(k string) bool {
		return strings.HasPrefix(k, prefix)
	})
}

func (a *App) invalidatePageDBCache(spaceID string) {
	a.clearDBThumbCache(spaceID)
	if spaceID == "" {
		if a.pageDBCache != nil {
			clear(a.pageDBCache)
		}
		if a.embedDBs != nil {
			clear(a.embedDBs)
		}
		if a.dbViewListCache != nil {
			clear(a.dbViewListCache)
		}
		return
	}
	prefix := spaceID + "\x00"
	for k := range a.pageDBCache {
		if strings.HasPrefix(k, prefix) {
			delete(a.pageDBCache, k)
		}
	}
	for k := range a.embedDBs {
		if strings.HasPrefix(k, prefix) {
			delete(a.embedDBs, k)
		}
	}
	for k := range a.dbViewListCache {
		if strings.HasPrefix(k, prefix) {
			delete(a.dbViewListCache, k)
		}
	}
}

func (a *App) trashDatabaseBackingPath(sp *space.Space, rel string) bool {
	if sp == nil || sp.IsExternal() || rel == "" {
		return false
	}
	if a.autosaveEnabled() {
		_ = a.flush()
	}
	p, err := resolveFile(sp, rel)
	if err != nil {
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), err)
		return false
	}
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if a.renameSpace == sp.ID && a.renaming != "" && under(a.renaming, rel) {
		a.renaming = ""
		a.openAfterRename = ""
	}
	kept, ok, commentArchID, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, rel)
	if kErr != nil {
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), kErr)
		return false
	}
	a.releasePDFHandles(sp, rel)
	itemTrashPath, assetsTrashPath, err := a.trashDocOrItemResult(sp, rel, p)
	if err != nil {
		a.reopenResidentPDFs(sp, rel)
		if ok {
			a.bin.Forget(kept)
		}
		if !sp.IsExternal() && commentArchID != "" {
			comments.DiscardTrashBackup(sp.Root, commentArchID)
		}
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), err)
		return false
	}
	a.recordOSTrashPaths(&kept, ok, itemTrashPath, assetsTrashPath)
	for _, d := range a.residentDocuments() {
		if d.space == sp && within(d.rel, rel) {
			if d == a.dbPeek.doc {
				a.closeRecordPeek()
			} else {
				a.closeOpen(sp, d.rel)
			}
			a.replaceReferences(d, nil)
		}
	}
	a.forgetPicks(sp.ID, rel)
	a.forgetCopied(sp.ID, rel)
	a.state.Forget(sp.ID, rel)
	delete(a.pageTrees, sp.ID)
	a.saveState()
	return true
}

func (a *App) databaseOptionsFor(d *document) dbview.Options {
	if d == nil || !d.isDatabase() {
		return dbview.Options{}
	}
	return a.databaseOptionsForStore(d.space, d.dbView.Store, d, d)
}

func (a *App) databaseOptionsForStore(sp *space.Space, store *database.Store, dbDoc, hostDoc *document) dbview.Options {
	now := time.Now()
	if a.services != nil {
		now = a.services.Now()
	}
	ro := sp == nil || sp.IsExternal()
	if !ro && store != nil && !store.HasRelationResolver() {
		host := &appRelationHost{app: a, sp: sp, src: store}
		store.SetRelationResolver(host)
		store.SetRelationSyncer(host)
	}
	return dbview.Options{
		ReadOnly: ro,
		Now:      now,
		ListSpaceDBs: func() []database.SpaceDBInfo {
			if sp == nil || sp.IsExternal() || sp.Root == "" {
				return nil
			}
			dbs, _ := database.ListSpaceDatabases(sp.Root)
			return dbs
		},
		LoadImage: func(recPath, imgURL string) *ui.Bitmap {
			return a.loadDatabaseRecordImage(sp, dbDoc, hostDoc, recPath, imgURL)
		},
		OnChanged: func(affected []string) {
			a.syncDatabaseEditsToDocs(sp, dbDoc, store, affected)
		},
		OnRenameTitle: func() func(string) error {
			if ro || dbDoc == nil || !dbDoc.isDatabase() || !vault.IsDatabase(dbDoc.rel) {
				return nil
			}
			return func(newTitle string) error {
				return a.renameDatabaseTitle(sp, dbDoc, newTitle)
			}
		}(),
		OnAfterCreate: func(rec *database.Record) {
			if dbDoc != nil {
				dbDoc.dbDirtySnapshot = true
			} else if sp != nil {
				a.flushCachedDatabaseMarkdown(sp, store)
			}
			a.invalidatePageDBCache(spaceIDOf(sp))
			a.refreshTree()
			a.refreshSearch()
		},
		OnOpenRecord: func(rec *database.Record, mode string) {
			a.openRecordPeek(dbDoc, store, sp, rec, mode)
		},
		OnOpenRelationTarget: func(targetDB, ref string) {
			if sp == nil {
				return
			}
			_, tRecs, rerr := store.ResolveTargetDatabase(targetDB)
			if rerr == nil {
				if tr := database.MatchRelationRecord(tRecs, ref); tr != nil {
					if targetDB == "" || (dbDoc != nil && filepath.ToSlash(targetDB) == filepath.ToSlash(dbDoc.rel)) {
						a.openRecordPeek(dbDoc, store, sp, tr, dbview.OpenSidePeek)
						return
					}
					if tr.Path != "" {
						a.openIn(sp, tr.Path)
						return
					}
				}
			}
			if !strings.HasSuffix(ref, ".md") {
				cand := filepath.ToSlash(strings.TrimSpace(ref) + ".md")
				if cand != ".md" {
					a.openIn(sp, cand)
				}
			}
		},
		OnTrashRecords: func(backingPaths []string) {
			if sp == nil || sp.IsExternal() {
				return
			}
			anyDeleted := false
			for _, rel := range backingPaths {
				if a.trashDatabaseBackingPath(sp, rel) {
					anyDeleted = true
				}
			}
			if a.dbPeek.open && a.dbPeek.dbDoc == dbDoc && dbDoc != nil {
				if store.Record(a.dbPeek.recordID) == nil {
					a.closeRecordPeek()
				}
			}
			if dbDoc != nil {
				dbDoc.dbDirtySnapshot = true
			}
			if anyDeleted {
				a.refreshTree()
				a.refreshSearch()
			}
			a.refreshOpenDatabases(spaceIDOf(sp))
		},
		OnOpenURL: func(rawURL string) {
			if ui.SafeToOpen(rawURL) && a.win != nil {
				mygo.Shell.OpenExternal(rawURL)
			}
		},
		OnNotify: func(msg string) {
			a.notify("%s", msg)
		},
	}
}

func spaceIDOf(sp *space.Space) string {
	if sp == nil {
		return ""
	}
	return sp.ID
}

func (a *App) loadDatabaseRecordImage(sp *space.Space, dbDoc, hostDoc *document, recPath, imgURL string) *ui.Bitmap {
	imgURL = strings.TrimSpace(imgURL)
	if imgURL == "" || sp == nil || sp.Root == "" {
		return nil
	}
	if strings.HasPrefix(imgURL, "http://") || strings.HasPrefix(imgURL, "https://") || strings.HasPrefix(imgURL, "data:") {
		return nil
	}

	rel := filepath.ToSlash(recPath)
	if rel == "" && dbDoc != nil {
		rel = filepath.ToSlash(dbDoc.rel)
	}

	owner := dbDoc
	if owner == nil {
		owner = hostDoc
	}
	if owner == nil {
		owner = a.doc
	}
	resKey := imageKey{doc: owner, url: "db:" + sp.ID + "\x00" + rel + "\x00" + imgURL}
	resolvedEntry, cached := a.imgResolved[resKey]
	if !cached {
		var full string
		var err error
		if rel != "" {
			full, err = resolveSpaceImage(sp, rel, imgURL)
		} else {
			full, err = vault.Resolve(sp.Root, filepath.ToSlash(imgURL))
		}
		if err == nil && full != "" {
			if relToRoot, relErr := filepath.Rel(sp.Root, full); relErr == nil && filepath.IsLocal(relToRoot) && relToRoot != "." {
				if resolved, resErr := vault.Resolve(sp.Root, filepath.ToSlash(relToRoot)); resErr == nil {
					if info, stErr := os.Stat(resolved); stErr == nil && !info.IsDir() {
						resolvedEntry = resolvedImage{full: resolved}
					} else {
						resolvedEntry = resolvedImage{err: errMissing}
					}
				} else {
					resolvedEntry = resolvedImage{err: resErr}
				}
			} else {
				resolvedEntry = resolvedImage{err: vault.ErrOutside}
			}
		} else {
			if err == nil {
				err = errMissing
			}
			resolvedEntry = resolvedImage{err: err}
		}
		if owner == nil || a.documentContext > 0 || a.isResidentDocument(owner) {
			if a.imgResolved == nil {
				a.imgResolved = map[imageKey]resolvedImage{}
			}
			a.imgResolved[resKey] = resolvedEntry
		}
	}
	full := resolvedEntry.full
	if resolvedEntry.err != nil || full == "" {
		return nil
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return nil
	}

	modNano, size := info.ModTime().UnixNano(), info.Size()
	if dbDoc != nil {
		if dbDoc.closed.Load() {
			return nil
		}
		if dbDoc.imgCache == nil {
			dbDoc.imgCache = make(map[string]cachedImage)
		}
		cacheKey := "dbthumb:" + full
		if c, ok := dbDoc.imgCache[cacheKey]; ok && c.modNano == modNano && c.size == size {
			return c.resource.Bitmap
		}
		res := decodeLocalImageThumb(full)
		if res.Bitmap != nil {
			res.LoadedAt = time.Now()
		}
		dbDoc.imgCache[cacheKey] = cachedImage{
			modNano:  modNano,
			size:     size,
			resource: res,
		}
		return res.Bitmap
	}

	thumbKey := sp.ID + "\x00" + full
	if c, ok := a.dbThumbCache[thumbKey]; ok && c.modNano == modNano && c.size == size {
		if idx := slices.Index(a.dbThumbOrder, thumbKey); idx >= 0 {
			a.dbThumbOrder = slices.Delete(a.dbThumbOrder, idx, idx+1)
			a.dbThumbOrder = append(a.dbThumbOrder, thumbKey)
		}
		return c.resource.Bitmap
	}
	res := decodeLocalImageThumb(full)
	if res.Bitmap != nil {
		res.LoadedAt = time.Now()
	}
	if a.dbThumbCache == nil {
		a.dbThumbCache = make(map[string]cachedImage, maxDBThumbCache)
	}
	if prev, ok := a.dbThumbCache[thumbKey]; ok && prev.resource.Bitmap != nil && prev.resource.Bitmap != res.Bitmap {
		prev.resource.Bitmap.ReleasePixels()
	}
	a.dbThumbCache[thumbKey] = cachedImage{
		modNano:  modNano,
		size:     size,
		resource: res,
	}
	if idx := slices.Index(a.dbThumbOrder, thumbKey); idx >= 0 {
		a.dbThumbOrder = slices.Delete(a.dbThumbOrder, idx, idx+1)
	}
	a.dbThumbOrder = append(a.dbThumbOrder, thumbKey)
	for len(a.dbThumbCache) > maxDBThumbCache && len(a.dbThumbOrder) > 0 {
		oldest := a.dbThumbOrder[0]
		a.dbThumbOrder = a.dbThumbOrder[1:]
		if old, ok := a.dbThumbCache[oldest]; ok {
			if old.resource.Bitmap != nil {
				old.resource.Bitmap.ReleasePixels()
			}
			delete(a.dbThumbCache, oldest)
		}
	}
	return res.Bitmap
}

func (a *App) openRecordPeek(dbDoc *document, store *database.Store, sp *space.Space, rec *database.Record, mode string) {
	defer a.modelChanged()
	if rec == nil || sp == nil {
		return
	}
	if mode == "" {
		mode = dbview.OpenSidePeek
	}
	if dbDoc == nil && rec.Path != "" {
		a.closeRecordPeek()
		a.openIn(sp, rec.Path)
		return
	}
	if mode == dbview.OpenFullPage {
		targetPath := rec.Path
		a.closeRecordPeek()
		if targetPath != "" {
			a.openIn(sp, targetPath)
		}
		return
	}

	// Switching records: detach previous peek doc cleanly without leaking bitmaps.
	if a.dbPeek.doc != nil && a.dbPeek.doc.rel != rec.Path {
		a.detachPeekDoc()
	}

	if !a.dbPeek.open {
		a.dbPeek.propsExpanded = true
	}
	if !a.dbPeek.open || a.dbPeek.recordID != rec.ID {
		a.dbPeek.editingTitle = false
		a.dbPeek.titleDraft = ""
	}
	a.dbPeek.open = true
	a.dbPeek.mode = mode
	a.dbPeek.dbDoc = dbDoc
	a.dbPeek.recordID = rec.ID

	if rec.Path == "" {
		a.dbPeek.doc = nil
		if a.dbPeek.inlineEd == nil || a.dbPeek.inlineTargetID != rec.ID {
			if a.dbPeek.inlineEd != nil {
				a.dbPeek.inlineEd.ClearImages()
			}
			a.dbPeek.inlineEd = editor.New(rec.Body)
			a.dbPeek.inlineEdVer = a.dbPeek.inlineEd.Version()
		}
		a.dbPeek.inlineBody = rec.Body
		a.dbPeek.inlineTargetID = rec.ID
		a.dbPeek.lastDocVer = 0
		return
	}
	if a.dbPeek.inlineEd != nil {
		a.dbPeek.inlineEd.ClearImages()
	}
	a.dbPeek.inlineEd = nil
	a.dbPeek.inlineEdVer = 0

	if a.dbPeek.doc == nil || a.dbPeek.doc.space != sp || a.dbPeek.doc.rel != rec.Path {
		if existing := a.residentDocument(sp.ID, rec.Path); existing != nil && existing.loadErr == nil {
			a.dbPeek.doc = existing
		} else {
			text, err := readFile(sp, rec.Path)
			if err != nil {
				a.notify("打开记录失败。%v", err)
				a.closeRecordPeek()
				return
			}
			doc := a.openDoc(sp, rec.Path, text, false)
			a.dbPeek.doc = doc
		}
	}
	if a.dbPeek.doc != nil && a.dbPeek.doc.ed != nil {
		a.dbPeek.lastDocVer = a.dbPeek.doc.ed.Version()
		if a.dbPeek.doc.loadErr == nil {
			a.dbPeek.doc.ed.Focus()
		}
	}
}

func (a *App) detachPeekDoc() {
	prev := a.dbPeek.doc
	a.dbPeek.doc = nil
	a.dbPeek.lastDocVer = 0
	if prev == nil {
		return
	}
	if a.autosaveEnabled() && prev.hasUnsavedChanges() && prev.loadErr == nil {
		_ = prev.save()
	}
	for _, r := range a.residentDocuments() {
		if r == prev {
			return
		}
	}
	prev.close()
}

func (a *App) closeRecordPeek() {
	if !a.dbPeek.open && a.dbPeek.doc == nil {
		return
	}
	defer a.modelChanged()
	a.detachPeekDoc()
	a.dbPeek.open = false
	a.dbPeek.mode = ""
	a.dbPeek.pendingMode = ""
	a.dbPeek.dbDoc = nil
	a.dbPeek.recordID = ""
	a.dbPeek.inlineBody = ""
	a.dbPeek.inlineTargetID = ""
	if a.dbPeek.inlineEd != nil {
		a.dbPeek.inlineEd.ClearImages()
	}
	a.dbPeek.inlineEd = nil
	a.dbPeek.inlineEdVer = 0
	a.dbPeek.editingTitle = false
	a.dbPeek.titleDraft = ""
	a.dbPeek.propsExpanded = false
	a.dbPeek.resizing = false
}

func (a *App) applyPendingDatabasePeekMode() {
	if a.dbPeek.pendingMode == "" {
		return
	}
	a.dbPeek.mode = a.dbPeek.pendingMode
	a.dbPeek.pendingMode = ""
}

func (a *App) syncInlinePeekBody() {
	if !a.dbPeek.open || a.dbPeek.doc != nil || a.dbPeek.inlineEd == nil || a.dbPeek.dbDoc == nil || !a.dbPeek.dbDoc.isDatabase() {
		return
	}
	ver := a.dbPeek.inlineEd.Version()
	if ver == a.dbPeek.inlineEdVer {
		return
	}
	a.dbPeek.inlineEdVer = ver
	md := editor.ExportMarkdownWithLineEnding(a.dbPeek.inlineEd.Committed(), "\n")
	a.dbPeek.inlineBody = md
	if r := a.dbPeek.dbDoc.dbView.Store.Record(a.dbPeek.recordID); r != nil {
		r.Body = md
		a.dbPeek.dbDoc.dbDirtySnapshot = true
	}
}

func (a *App) syncPeekBodyEdits() {
	if !a.dbPeek.open {
		return
	}
	if a.dbPeek.doc == nil {
		a.syncInlinePeekBody()
		return
	}
	pd := a.dbPeek.doc
	if pd.loadErr != nil || pd.ed == nil {
		return
	}
	if ver := pd.ed.Version(); ver != a.dbPeek.lastDocVer {
		a.dbPeek.lastDocVer = ver
		if pd.space != nil {
			a.refreshOpenDatabases(pd.space.ID)
		}
	}
	if pd.justSaved {
		pd.justSaved = false
		if pd.space != nil {
			a.refreshOpenDatabases(pd.space.ID)
		}
		a.refreshSearch()
	}
}

func (a *App) databaseWorkspace(d *document, cardWidth float32) {
	if d == nil || !d.isDatabase() {
		return
	}
	opts := a.databaseOptionsFor(d)
	opts.HideViewTabs = true
	opts.Compact = a.cfg.Phone
	if a.dbPeek.panelWidth <= 0 {
		a.dbPeek.panelWidth = min(float32(500), max(float32(340), cardWidth*0.44))
	}
	maxSide := max(float32(280), cardWidth-280)
	minSide := min(maxSide, float32(300))

	peekSpring := ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.03}}

	ui.Row().Key(d.viewKey()+":ws").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Overflow(style.Clip)).Children(func() {
		ui.Column().Key(d.viewKey()+":main").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
			dbview.View(d.dbView, opts)
		})

		ui.DynamicOn(func() bool {
			a.watchModel()
			return a.dbPeek.open && a.dbPeek.dbDoc == d && a.dbPeek.mode == dbview.OpenSidePeek && a.dbPeek.recordID != ""
		}, func(open bool) {
			if !open {
				a.dbPeek.resizing = false
				return
			}
			curW := min(maxSide, max(minSide, a.dbPeek.panelWidth))
			div := ui.Box().Key("db-peek-divider").Style(style.Width(6), style.Height(style.Percent(100)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeEW)).Focusable().Role(ui.RoleSplitter).
				Label(i18n.T("调整预览面板宽度")).Tooltip(i18n.T("调整预览面板宽度"))
			size := ui.NewSignal(curW)
			splitter(div, false, func(dx float32) {
				curW = min(maxSide, max(minSide, curW-dx))
				a.dbPeek.panelWidth = curW
				size.Set(curW)
			}, func() {
				curW = min(maxSide, max(minSide, cardWidth*.44))
				a.dbPeek.panelWidth = curW
				size.Set(curW)
			})
			dt := a.documentTheme(a.paperDark)
			drawer := ui.Themed(dt).Key("db-side-peek").Style(style.Width(size.Get), style.NoShrink(true), style.MinHeight(0), style.Background(dt.Background), style.BorderColor(dt.Border), style.Shadow(style.BoxShadow{X: -6, Y: 0, Blur: 20, Spread: -4, Color: black.Alpha(0.08)}), style.Overflow(style.Clip), style.BorderWidth(0, 0, 0, 1))
			if !a.reduceMotion {
				drawer.Style(style.Of(ui.Animate(&ui.Transition{Animation: peekSpring, Width: !a.dbPeek.resizing, ExitDuration: 150 * time.Millisecond, ExitEase: ui.EaseIn, Opacity: true, Pose: true}), style.Enter(style.X(24), style.Opacity(0.88)), style.Exit(style.X(24), style.Collapse(true), style.Opacity(0))))
			}
			drawer.Children(func() {
				type peekContentKey struct {
					recordID string
					doc      *document
					store    *database.Store
				}
				var last peekContentKey
				ui.DynamicOn(func() peekContentKey {
					a.watchModel()
					if a.dbPeek.open && a.dbPeek.dbDoc == d && a.dbPeek.mode == dbview.OpenSidePeek && a.dbPeek.recordID != "" {
						var st *database.Store
						if d.dbView != nil {
							st = d.dbView.Store
						}
						last = peekContentKey{recordID: a.dbPeek.recordID, doc: a.dbPeek.doc, store: st}
					}
					return last
				}, func(k peekContentKey) {
					if k.recordID == "" {
						return
					}
					a.databasePeekContent(d, size.Peek())
				})
			})
		})
	})
}

func (a *App) databasePeekModal() {
	c := ui.Current()
	if !a.dbPeek.open || a.dbPeek.mode != dbview.OpenCenterPeek || a.dbPeek.dbDoc == nil {
		return
	}
	d := a.dbPeek.dbDoc
	if !d.isDatabase() {
		a.closeRecordPeek()
		return
	}
	a.syncPeekBodyEdits()

	dt := a.documentTheme(a.paperDark)
	modalSpring := ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.04}}
	a.dialog("db-center-peek", &a.dbPeek.open, a.closeRecordPeek, func(backdrop, panel ui.Element) {
		styleModalBackdrop(backdrop, c.Theme(), a.look)
		backdrop.Style(style.Padding(28, 32))
		panel.Style(style.Width(760)).Style(style.MaxWidth(style.Percent(90)), style.Height(style.Percent(86))).Style(style.MinHeight(360)).
			Style(style.Background(dt.Background)).Style(style.Radius(14)).
			Style(style.BorderWidth(1), style.BorderColor(dt.Border)).
			Style(style.Shadow(style.BoxShadow{X: 0, Y: 20, Blur: 56, Spread: -6, Color: black.Alpha(0.28)})).Style(style.Overflow(style.Clip))
		if !a.reduceMotion {
			backdrop.Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0))))
			panel.Style(style.Of(ui.Animate(&ui.Transition{Animation: modalSpring, ExitDuration: 130 * time.Millisecond, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(12), style.Scale(0.96), style.Opacity(0.85)), style.Exit(style.Y(10), style.Scale(0.97), style.Opacity(0))))
		}
		panel.Children(func() {
			ui.Themed(dt).Key("db-center-peek-theme").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(style.Transparent)).Children(func() {
				type centerPeekKey struct {
					dbDoc    *document
					recordID string
					doc      *document
					store    *database.Store
				}
				var last centerPeekKey
				ui.DynamicOn(func() centerPeekKey {
					a.watchModel()
					if a.dbPeek.open && a.dbPeek.mode == dbview.OpenCenterPeek && a.dbPeek.dbDoc != nil && a.dbPeek.recordID != "" {
						var st *database.Store
						if a.dbPeek.dbDoc.dbView != nil {
							st = a.dbPeek.dbDoc.dbView.Store
						}
						last = centerPeekKey{dbDoc: a.dbPeek.dbDoc, recordID: a.dbPeek.recordID, doc: a.dbPeek.doc, store: st}
					}
					return last
				}, func(k centerPeekKey) {
					if k.dbDoc == nil || k.recordID == "" {
						return
					}
					a.databasePeekContent(k.dbDoc, 760)
				})
			})
		})
	})

}

func (a *App) databasePeekContent(dbDoc *document, width float32) {
	c := ui.Current()
	if dbDoc == nil || !dbDoc.isDatabase() {
		return
	}
	store := dbDoc.dbView.Store
	rec := store.Record(a.dbPeek.recordID)
	if rec == nil {
		a.closeRecordPeek()
		return
	}

	cleanedUp := false
	storeRev := ui.NewSignal(uint64(0))
	initialRev, cancelRev := store.ObserveRevision(func(next uint64) {
		c.Post(func() {
			if cleanedUp || !a.dbPeek.open || a.dbPeek.dbDoc != dbDoc || a.dbPeek.recordID != rec.ID {
				return
			}
			if store.Record(a.dbPeek.recordID) == nil {
				a.closeRecordPeek()
				return
			}
			storeRev.Set(next)
		})
	})
	storeRev.Set(initialRev)
	ui.OnCleanup(func() {
		cleanedUp = true
		cancelRev()
	})

	opts := a.databaseOptionsFor(dbDoc)

	// Peek header bar with mode switcher (Side / Center / Full Page) & Close.
	ui.Row().Key("peek-header").Style(style.Height(40), style.Padding(0, 12, 0, 16), style.Gap(6), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.DynamicOn(storeRev.Get, func(uint64) {
				cur := store.Record(a.dbPeek.recordID)
				title := ""
				if cur != nil {
					title = cur.Title
					if title == "" {
						title = vault.Title(cur.Path)
					}
				}
				if title == "" {
					title = i18n.T("无标题")
				}
				ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
		})

		iconButton("peek-side", iconSidebar, i18n.T("侧边预览"), i18n.T("侧边预览"), a.dbPeek.mode == dbview.OpenSidePeek).Style(style.Width(26), style.Height(26)).OnClick(func() {
			if a.dbPeek.mode != dbview.OpenSidePeek {
				a.dbPeek.pendingMode = dbview.OpenSidePeek
				c.After(0, func() { a.applyPendingDatabasePeekMode(); a.modelChanged() })
			}
		})
		iconButton("peek-center", iconChevronsUpDown, i18n.T("居中弹窗"), i18n.T("居中弹窗"), a.dbPeek.mode == dbview.OpenCenterPeek).Style(style.Width(26), style.Height(26)).OnClick(func() {
			if a.dbPeek.mode != dbview.OpenCenterPeek {
				a.dbPeek.pendingMode = dbview.OpenCenterPeek
				c.After(0, func() { a.applyPendingDatabasePeekMode(); a.modelChanged() })
			}
		})
		if rec.Path != "" {
			iconButton("peek-full", iconMaximize2, i18n.T("打开为整页"), i18n.T("打开为整页"), false).Style(style.Width(26), style.Height(26)).OnClick(func() {
				a.openRecordPeek(dbDoc, store, dbDoc.space, rec, dbview.OpenFullPage)
			})
		}
		iconButton("peek-close", iconX, i18n.T("关闭预览"), i18n.T("关闭预览"), false).Style(style.Width(26), style.Height(26)).OnClick(func() {
			a.closeRecordPeek()
		})
	})

	// Editable, multi-line wrapping title below the compact header bar.
	type peekTitleKey struct {
		editing bool
		rev     uint64
	}
	ui.Box().Key("peek-title:" + rec.ID).Style(style.Padding(12, 16, 4, 16)).Children(func() {
		ui.DynamicOn(func() peekTitleKey {
			a.watchModel()
			db := store.SchemaSnapshot()
			var tp *database.Property
			if db != nil {
				tp = db.TitleProperty()
			}
			editing := a.dbPeek.editingTitle && tp != nil && !opts.ReadOnly
			rev := uint64(0)
			if !editing {
				rev = storeRev.Get()
			}
			return peekTitleKey{editing: editing, rev: rev}
		}, func(k peekTitleKey) {
			cur := store.Record(a.dbPeek.recordID)
			if cur == nil {
				return
			}
			db := store.SchemaSnapshot()
			var tp *database.Property
			if db != nil {
				tp = db.TitleProperty()
			}
			if k.editing && tp != nil {
				commitTitle := func() {
					if !a.dbPeek.editingTitle {
						return
					}
					next := strings.TrimSpace(a.dbPeek.titleDraft)
					a.dbPeek.editingTitle = false
					a.dbPeek.titleDraft = ""
					if next != cur.Title {
						affected, err := store.SetCell(cur.ID, tp.ID, database.TextValue(next))
						if err != nil {
							a.notify("%v", err)
							return
						}
						if opts.OnChanged != nil {
							opts.OnChanged(affected)
						}
					}
					a.modelChanged()
				}
				cancelTitle := func() {
					a.dbPeek.editingTitle = false
					a.dbPeek.titleDraft = ""
					a.modelChanged()
				}
				in := uimenu.InlineInput(&a.dbPeek.titleDraft, commitTitle, cancelTitle, nil)
				in.Style(style.Width(style.Percent(100)), style.MinHeight(32), style.Padding(4, 8), style.Radius(6),
					style.FontSize(18), style.FontWeight(700),
					style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.TextColor(style.Palette.Text)).
					AutoFocus().Label(tp.Name)
				return
			}
			displayTitle := strings.TrimSpace(cur.Title)
			if displayTitle == "" {
				displayTitle = vault.Title(cur.Path)
			}
			if displayTitle == "" {
				displayTitle = i18n.T("无标题")
			}
			titleRow := ui.Box().Key("peek-title-btn:"+cur.ID).Style(style.Padding(2, 4), style.Radius(6))
			if tp != nil && !opts.ReadOnly {
				titleRow.Style(style.Cursor(style.CursorText), style.Hover(style.Background(style.Palette.Text.Alpha(0.04)))).
					Role(ui.RoleButton).Label(i18n.T("重命名"))
				titleRow.OnClick(func() {
					if latest := store.Record(a.dbPeek.recordID); latest != nil {
						a.dbPeek.titleDraft = latest.Title
					} else {
						a.dbPeek.titleDraft = cur.Title
					}
					a.dbPeek.editingTitle = true
					a.modelChanged()
				})
			}
			titleRow.Children(func() {
				ui.Text(displayTitle).Style(style.FontSize(18), style.FontWeight(700), style.LineHeight(1.35), style.TextColor(style.Palette.Text), style.Wrap(true))
			})
		})
	})

	// Collapsible property table above document body (expanded by default).
	peekCollapsed := !a.dbPeek.propsExpanded
	peekOpts := opts
	peekOpts.OnPropsToggle = func(collapsed bool) {
		a.dbPeek.propsExpanded = !collapsed
		a.modelChanged()
	}
	dbview.PagePropertiesView(store, rec.ID, dbDoc.dbView, &peekCollapsed, peekOpts)

	// Record body editor or inline note markdown editor.
	if pd := a.dbPeek.doc; pd != nil {
		if pd.loadErr != nil {
			ui.Box().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
				ui.Text(pd.loadErr.Error()).Style(style.FontSize(13), style.TextColor(style.Palette.Danger))
			})
			return
		}
		edOpts := a.editorOptionsFor(max(float32(220), width-24), false, pd)
		edOpts.Outline = false
		edOpts.SetOutline = nil
		edOpts.Minimap = false
		edOpts.FullWidth = true
		edOpts.HideFrontmatter = true
		edOpts.ShowWordBadge = false
		edOpts.Column = max(float32(220), width-36)
		ui.Column().Key("peek-body").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
			editor.View(pd.ed, edOpts)
		})
		return
	}

	// Inline database record body Markdown editor.
	ui.Column().Key("peek-inline-body").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
		ui.DynamicOn(func() *editor.Editor {
			a.watchModel()
			_ = storeRev.Get()
			if cleanedUp || !a.dbPeek.open || a.dbPeek.dbDoc != dbDoc || a.dbPeek.recordID != rec.ID || a.dbPeek.doc != nil {
				return nil
			}
			if a.dbPeek.inlineEd == nil || a.dbPeek.inlineTargetID != rec.ID {
				if a.dbPeek.inlineEd != nil {
					a.dbPeek.inlineEd.ClearImages()
				}
				a.dbPeek.inlineEd = editor.New(a.dbPeek.inlineBody)
				a.dbPeek.inlineEdVer = a.dbPeek.inlineEd.Version()
				a.dbPeek.inlineTargetID = rec.ID
			} else if cur := store.Record(rec.ID); cur != nil && cur.Body != a.dbPeek.inlineBody {
				a.dbPeek.inlineBody = cur.Body
				if a.dbPeek.inlineEd != nil {
					a.dbPeek.inlineEd.ClearImages()
				}
				a.dbPeek.inlineEd = editor.New(a.dbPeek.inlineBody)
				a.dbPeek.inlineEdVer = a.dbPeek.inlineEd.Version()
			}
			return a.dbPeek.inlineEd
		}, func(ed *editor.Editor) {
			if ed == nil {
				return
			}
			ed.SetReadOnly(opts.ReadOnly)
			edOpts := a.editorOptionsFor(max(float32(220), width-24), false, dbDoc)
			edOpts.OnDocumentChange = func() { a.syncInlinePeekBody() }
			edOpts.Outline = false
			edOpts.SetOutline = nil
			edOpts.Minimap = false
			edOpts.FullWidth = true
			edOpts.HideFrontmatter = true
			edOpts.ShowWordBadge = false
			edOpts.Column = max(float32(220), width-36)
			editor.View(ed, edOpts)
		})
	})
}

func (a *App) databaseCorner(d *document) {
	c := ui.Current()
	if !d.isDatabase() {
		return
	}
	res := d.dbView.Store.Query(d.dbView.Store.SchemaSnapshot().ActiveView, database.QueryOptions{Now: c.Now()})
	label := fmt.Sprintf(i18n.T("%d 条记录"), res.TotalCount)
	ui.Box().Key("db-corner-count").Style(style.Height(22), style.Padding(0, 8, 0, 8), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Text.Alpha(0.06))).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
	})
}

func (a *App) owningDatabaseFor(d *document) (*database.Store, string, *dbview.State, *document) {
	if d == nil || d.space == nil || d.loadErr != nil || d.isDatabase() || d.isWhiteboard() || d.isPDF() {
		return nil, "", nil, nil
	}
	if !vault.IsMarkdown(d.rel) {
		return nil, "", nil, nil
	}
	rel := filepath.ToSlash(d.rel)

	// 1. Prefer any open resident database in memory.
	for _, res := range a.residentDocuments() {
		if res != nil && res.space == d.space && res.loadErr == nil && res.isDatabase() {
			if rec := res.dbView.Store.RecordByPath(rel); rec != nil {
				return res.dbView.Store, rec.ID, res.dbView, res
			}
		}
	}

	// 2. Consult cached lookup for this document.
	key := d.space.ID + "\x00" + rel
	if entry, ok := a.pageDBCache[key]; ok {
		if entry == nil || entry.store == nil {
			return nil, "", nil, nil
		}
		if rec := entry.store.RecordByPath(rel); rec != nil {
			return entry.store, rec.ID, entry.state, nil
		}
		return nil, "", nil, nil
	}

	// 3. Probe candidate .db.md databases: first sibling <parentDir>.db.md, then any .db.md in space tree.
	var candidates []string
	if dir := parentDir(rel); dir != "" {
		candidates = append(candidates, dir+vault.ExtDatabase)
	}
	var walkTree func(nodes []*vault.Node)
	walkTree = func(nodes []*vault.Node) {
		for _, n := range nodes {
			if n.Dir {
				walkTree(n.Children)
			} else if vault.IsDatabase(n.Path) && !slices.Contains(candidates, n.Path) {
				candidates = append(candidates, n.Path)
			}
		}
	}
	tree, _ := a.treeOf(d.space)
	walkTree(tree)

	if a.pageDBCache == nil {
		a.pageDBCache = make(map[string]*pageDBEntry)
	}
	if len(candidates) == 0 {
		a.pageDBCache[key] = &pageDBEntry{}
		return nil, "", nil, nil
	}

	var live []database.LiveDoc
	for _, cand := range candidates {
		raw, err := readFile(d.space, cand)
		if err != nil {
			continue
		}
		db, err := database.DecodeDatabaseMarkdown(raw)
		if err != nil {
			continue
		}
		spaceRoot, dbRel := databaseSpaceRoot(d.space, cand)
		store := database.NewStore(spaceRoot, dbRel, db)
		srcDir := store.ResolveSourceDir()
		if db.Source.Type != database.SourceSpace && srcDir != "" && !strings.HasPrefix(rel, srcDir+"/") {
			continue
		}
		if live == nil {
			live = []database.LiveDoc{{Path: rel, Text: d.text(), UpdatedAt: time.Now()}}
		}
		_, _ = store.Refresh(live)
		if rec := store.RecordByPath(rel); rec != nil {
			st := dbview.NewState(store)
			a.pageDBCache[key] = &pageDBEntry{dbRel: cand, store: store, state: st}
			return store, rec.ID, st, nil
		}
	}

	a.pageDBCache[key] = &pageDBEntry{}
	return nil, "", nil, nil
}

func (a *App) pagePropertiesHeader(d *document) {
	if d == nil || d.source || d.loadErr != nil || d.isDatabase() || d.isWhiteboard() || d.isPDF() {
		return
	}
	store, recID, st, dbDoc := a.owningDatabaseFor(d)
	if store == nil || recID == "" {
		return
	}
	if a.pagePropsExpanded == nil {
		a.pagePropsExpanded = make(map[string]bool)
	}
	key := d.space.ID + "\x00" + d.rel
	collapsed := !a.pagePropsExpanded[key]
	opts := a.databaseOptionsForStore(d.space, store, dbDoc, d)
	ui.Themed(a.documentTheme(a.paperDark)).Key("page-props:" + key).Style(style.Background(style.Transparent)).Children(func() {
		dbview.PagePropertiesView(store, recID, st, &collapsed, opts)
	})
	a.pagePropsExpanded[key] = !collapsed
}

func siblingsInNodes(tree []*vault.Node, dir string) []*vault.Node {
	if dir == "" || dir == "." {
		return tree
	}
	if parent := vault.Find(tree, dir); parent != nil && parent.Dir {
		return parent.Children
	}
	return nil
}

// managedFolderFor returns the sibling folder managed by dbNode (i.e. "<stem>/"
// alongside "<stem>.db.md") so the sidebar can fold it cleanly underneath.
func (a *App) managedFolderFor(sp *space.Space, dbNode *vault.Node) *vault.Node {
	if sp == nil || dbNode == nil || dbNode.Dir || !vault.IsDatabase(dbNode.Path) {
		return nil
	}
	tree, _ := a.treeOf(sp)
	sibs := siblingsInNodes(tree, parentDir(dbNode.Path))
	target := strings.TrimSuffix(dbNode.Path, vault.ExtDatabase)
	for _, s := range sibs {
		if s.Dir && s.Path == target {
			return s
		}
	}
	return nil
}

func sidebarViewsFromDatabase(db *database.Database) []sidebarDBView {
	if db == nil {
		return nil
	}
	primaryID := db.PrimaryViewID()
	views := make([]sidebarDBView, 0, len(db.Views))
	for _, v := range db.Views {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			if spec, ok := dbview.ViewSpecFor(v.Type); ok {
				name = spec.Label()
			} else {
				name = string(v.Type)
			}
		}
		views = append(views, sidebarDBView{
			ID:      v.ID,
			Name:    name,
			Type:    v.Type,
			Primary: v.ID == primaryID,
		})
	}
	return views
}

// sidebarViewsFor returns the cached view list of dbRel in sp without doing
// redundant disk I/O per frame. Resident open databases always return live views.
func (a *App) sidebarViewsFor(sp *space.Space, dbRel string, nodeMod time.Time) []sidebarDBView {
	if sp == nil || !vault.IsDatabase(dbRel) {
		return nil
	}
	if res := a.residentDocument(sp.ID, dbRel); res != nil && res.loadErr == nil && res.isDatabase() {
		return sidebarViewsFromDatabase(res.dbView.Store.Database())
	}
	key := sp.ID + "\x00" + dbRel
	nodeModNano := nodeMod.UnixNano()
	if !nodeMod.IsZero() && a.dbViewListCache != nil {
		if entry, ok := a.dbViewListCache[key]; ok && entry != nil &&
			(entry.nodeModNano == nodeModNano || entry.modTime.UnixNano() == nodeModNano) {
			return entry.views
		}
	}
	full, err := resolveFile(sp, dbRel)
	if err != nil {
		return nil
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return nil
	}
	if a.dbViewListCache != nil {
		if entry, ok := a.dbViewListCache[key]; ok && entry != nil &&
			entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
			entry.nodeModNano = nodeModNano
			return entry.views
		}
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil
	}
	db, err := database.DecodeDatabaseMarkdown(string(raw))
	if err != nil {
		return nil
	}
	views := sidebarViewsFromDatabase(db)
	if a.dbViewListCache == nil {
		a.dbViewListCache = make(map[string]*sidebarDBMeta)
	}
	a.dbViewListCache[key] = &sidebarDBMeta{
		nodeModNano: nodeModNano,
		modTime:     info.ModTime(),
		size:        info.Size(),
		views:       views,
	}
	return views
}

func (a *App) openDatabaseView(sp *space.Space, dbRel, viewID string) {
	if sp == nil || !vault.IsDatabase(dbRel) {
		return
	}
	if a.doc == nil || a.doc.space != sp || a.doc.rel != dbRel {
		a.openIn(sp, dbRel)
	}
	if a.doc != nil && a.doc.space == sp && a.doc.rel == dbRel && a.doc.isDatabase() {
		if viewID != "" {
			a.doc.dbView.SetActiveView(viewID)
			a.doc.dbView.Focus()
			a.syncDatabaseEditsToDocs(sp, a.doc, a.doc.dbView.Store, nil)
		}
	}
}

func (a *App) addDatabaseViewInSidebar(sp *space.Space, dbRel string, vt database.ViewType) {
	if sp == nil || sp.IsExternal() || !vault.IsDatabase(dbRel) {
		return
	}
	a.openIn(sp, dbRel)
	if a.doc == nil || a.doc.space != sp || a.doc.rel != dbRel || !a.doc.isDatabase() {
		return
	}
	st := a.doc.dbView
	db := st.Store.Database()
	vc := dbview.NewViewConfig(vt, "", db)
	if err := st.Store.AddView(vc, true); err != nil {
		a.notify("%v", err)
		return
	}
	sp.SetExpanded(dbRel, true)
	a.saveState()
	a.syncDatabaseEditsToDocs(sp, a.doc, st.Store, nil)
	st.Focus()
}

func (a *App) duplicateDatabaseViewInSidebar(sp *space.Space, dbRel, viewID string) {
	if sp == nil || sp.IsExternal() || !vault.IsDatabase(dbRel) {
		return
	}
	a.openIn(sp, dbRel)
	if a.doc == nil || a.doc.space != sp || a.doc.rel != dbRel || !a.doc.isDatabase() {
		return
	}
	if _, err := a.doc.dbView.Store.DuplicateView(viewID); err != nil {
		a.notify("%v", err)
		return
	}
	sp.SetExpanded(dbRel, true)
	a.saveState()
	a.syncDatabaseEditsToDocs(sp, a.doc, a.doc.dbView.Store, nil)
}

func (a *App) deleteDatabaseViewInSidebar(sp *space.Space, dbRel, viewID string) {
	if sp == nil || sp.IsExternal() || !vault.IsDatabase(dbRel) {
		return
	}
	a.openIn(sp, dbRel)
	if a.doc == nil || a.doc.space != sp || a.doc.rel != dbRel || !a.doc.isDatabase() {
		return
	}
	if err := a.doc.dbView.Store.DeleteView(viewID); err != nil {
		a.notify("%v", err)
		return
	}
	a.syncDatabaseEditsToDocs(sp, a.doc, a.doc.dbView.Store, nil)
}

func (a *App) renameDatabaseViewInSidebar(sp *space.Space, dbRel, viewID, newName string) {
	newName = strings.TrimSpace(newName)
	if newName == "" || sp == nil || sp.IsExternal() || !vault.IsDatabase(dbRel) {
		return
	}
	a.openIn(sp, dbRel)
	if a.doc == nil || a.doc.space != sp || a.doc.rel != dbRel || !a.doc.isDatabase() {
		return
	}
	db := a.doc.dbView.Store.Database()
	for _, v := range db.Views {
		if v.ID == viewID {
			if v.Name == newName {
				return
			}
			updated := v.Clone()
			updated.Name = newName
			if err := a.doc.dbView.Store.UpdateView(updated); err != nil {
				a.notify("%v", err)
				return
			}
			a.sidebarChanged()
			a.syncDatabaseEditsToDocs(sp, a.doc, a.doc.dbView.Store, nil)
			return
		}
	}
}

// databaseNodeMenu appends database-specific view creation and folder toggle
// entries to a database node's sidebar context menu.
func (a *App) databaseNodeMenu(m *editor.PopupMenu, sp *space.Space, n *vault.Node) {
	if sp == nil || n == nil || n.Dir || !vault.IsDatabase(n.Path) {
		return
	}
	if !sp.IsExternal() {
		submenuItem(m, iconPlus, i18n.T("新建视图"), func(sub *editor.PopupMenu) {
			for _, spec := range dbview.EnabledViewSpecs() {
				vt := spec.Type
				menuItem(sub, dbview.ViewIcon(vt), spec.Label()).OnClick(func() {
					a.addDatabaseViewInSidebar(sp, n.Path, vt)
				})
			}
		})
	}
	viewLabel, viewIcon := i18n.T("展开视图"), iconChevronDown
	if sp.IsExpanded(n.Path) {
		viewLabel, viewIcon = i18n.T("收起视图"), iconChevronUp
	}
	menuItem(m, viewIcon, viewLabel).OnClick(func() {
		sp.SetExpanded(n.Path, !sp.IsExpanded(n.Path))
		a.saveState()
	})
	if mdir := a.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
		label, dataIcon := i18n.T("展开数据文件"), iconFolder
		if sp.IsExpanded(mdir.Path) {
			label, dataIcon = i18n.T("收起数据文件"), iconFolderOpen
		}
		menuItem(m, dataIcon, label).OnClick(func() {
			sp.SetExpanded(mdir.Path, !sp.IsExpanded(mdir.Path))
			a.saveState()
		})
	}
	m.Separator()
}

// databaseViewTree renders a Feishu/WPS-style collapsible child tree of views
// directly beneath a database node in the sidebar.
func (a *App) databaseViewTree(sp *space.Space, n *vault.Node, depth int, live bool) {
	c := ui.Current()
	if sp == nil || n == nil || n.Dir || !vault.IsDatabase(n.Path) || !sp.IsExpanded(n.Path) {
		return
	}
	views := a.sidebarViewsFor(sp, n.Path, n.Modified)
	if len(views) == 0 {
		return
	}
	t := spaceTheme(a.baseTheme(c), a.columnLook(sp))
	indent := float32(depth * 16)
	isDocActive := a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path && a.doc.isDatabase()
	activeViewID := ""
	if isDocActive {
		activeViewID = a.doc.dbView.ActiveViewID()
	}

	col := ui.Column().Key("db-views:" + sp.ID + "/" + n.Path).Style(style.Gap(1))
	tr := &ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true, ExitDuration: 140 * time.Millisecond, ExitEase: ui.EaseOut}
	if a.sidebarRowMatchEnabled(live, false) {
		tr.Match = sidebarRowMatch{sp.ID, "db-views", n.Path}
	}
	col.Style(style.Of(ui.Animate(tr), style.Enter(style.Y(-6), style.Opacity(0)), style.Exit(style.Y(-6), style.Opacity(0))))
	col.Children(func() {
		for _, v := range views {
			vw := v
			chosen := isDocActive && activeViewID == vw.ID
			renaming := live && a.dbViewRename.spaceID == sp.ID && a.dbViewRename.dbRel == n.Path && a.dbViewRename.viewID == vw.ID
			if renaming {
				ui.Row().Key("dbv-ren:"+sp.ID+"/"+n.Path+"/"+vw.ID).Style(style.Height(32), style.Margin(0, 0, 0, indent), style.Padding(0, 8, 0, 10), style.Radius(8), style.Gap(7), style.Background(glass(t)), style.Align(style.Center)).Children(func() {
					ui.Icon(dbview.ViewIcon(vw.Type)).Style(style.FontSize(13), style.TextColor(style.Palette.Accent))
					cancel := func() { a.dbViewRename = sidebarDBViewRename{} }
					in := uimenu.InlineInput(&a.dbViewRename.draft, func() {
						next := a.dbViewRename.draft
						cancel()
						a.renameDatabaseViewInSidebar(sp, n.Path, vw.ID, next)
					}, cancel, nil)
					in.AutoFocus().Key("view-name").Label(i18n.T("视图名称")).Style(style.Grow(1), style.MinWidth(0), style.Height(24), style.Padding(0, 6), style.Radius(5), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Accent), style.FontSize(13), style.TextColor(style.Palette.Text))
				})
				continue
			}

			row := ui.Row().Key("dbv:"+sp.ID+"/"+n.Path+"/"+vw.ID).Style(style.Height(32), style.Margin(0, 0, 0, indent), style.Padding(0, 8, 0, 10), style.Radius(8), style.Gap(7), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
				Role(ui.RoleTreeItem).AccessSelected(chosen).Label(vw.Name)
			switch {
			case chosen:
				row.Style(style.Background(glass(t)))
			case live:
				row.Style(style.Hover(style.Background(hoverFill(t))))
			}
			row.Children(func() {
				iconCol := style.Palette.TextMuted
				textCol := style.Palette.Text
				if chosen {
					iconCol = style.Palette.Accent
				}
				ui.Icon(dbview.ViewIcon(vw.Type)).Style(style.FontSize(13), style.TextColor(iconCol))
				lbl := ui.Text(vw.Name).Style(style.FontSize(13), style.TextColor(textCol), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				if chosen {
					lbl.Style(style.FontWeight(style.Weight(500)))
				}
				if vw.Primary {
					ui.Box().Style(style.Padding(1, 5), style.Radius(4), style.Background(style.Palette.Text.Alpha(0.06)), style.NoShrink(true)).Children(func() {
						ui.Text(i18n.T("主视图")).Style(style.FontSize(10), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
					})
				}
			})
			row.OnClick(func() {
				if live {
					a.openDatabaseView(sp, n.Path, vw.ID)
				}
			})
			if live && !sp.IsExternal() {
				a.contextMenu(row, func(m *editor.PopupMenu) {
					a.holdSidebarMenu()
					menuItem(m, iconPencil, i18n.T("重命名视图…")).OnClick(func() {
						a.dbViewRename = sidebarDBViewRename{
							spaceID: sp.ID,
							dbRel:   n.Path,
							viewID:  vw.ID,
							draft:   vw.Name,
							pending: true,
						}
					})
					menuItem(m, iconCopyPlus, i18n.T("复制视图")).OnClick(func() {
						a.duplicateDatabaseViewInSidebar(sp, n.Path, vw.ID)
					})
					if !vw.Primary && len(views) > 1 {
						m.Separator()
						menuDangerItem(m, iconTrash, i18n.T("删除视图")).OnClick(func() {
							a.deleteDatabaseViewInSidebar(sp, n.Path, vw.ID)
						})
					}
				})
			}
		}

		if !sp.IsExternal() {
			var addRow ui.Element
			if live {
				addRow = a.menuButton(func(m *editor.PopupMenu) {
					a.holdSidebarMenu()
					for _, spec := range dbview.EnabledViewSpecs() {
						vt := spec.Type
						menuItem(m, dbview.ViewIcon(vt), spec.Label()).OnClick(func() {
							a.addDatabaseViewInSidebar(sp, n.Path, vt)
						})
					}
				})
				addRow.Style(style.Cursor(style.CursorPointer)).Style(style.Hover(style.Background(hoverFill(t))))
			} else {
				addRow = ui.Row()
			}
			addRow.Key("dbv-add:"+sp.ID+"/"+n.Path).Style(style.Height(28), style.Margin(0, 0, 0, indent), style.Padding(0, 8, 0, 10), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Justify(style.Start)).
				Label(i18n.T("新建视图"))
			addRow.Children(func() {
				ui.Icon(iconPlus).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				ui.Text(i18n.T("新建视图")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			})
		}
	})
}

// isFoldedDBDir reports whether folder path dir is hidden at its own level
// because its sibling "<dir>.db.md" row is visible in the tree and folds it
// underneath.
func (a *App) isFoldedDBDir(sp *space.Space, dir string) bool {
	if sp == nil || dir == "" || dir == "." || sp.IsPinned(dir) {
		return false
	}
	tree, _ := a.treeOf(sp)
	sibs := siblingsInNodes(tree, parentDir(dir))
	dbPath := dir + vault.ExtDatabase
	for _, s := range sibs {
		if !s.Dir && s.Path == dbPath {
			if a.state.IsFavorite(sp.ID, dbPath) || a.grouped(sp, dbPath) {
				return false
			}
			return true
		}
	}
	return false
}

// isFoldedDBFolder reports whether folder n is hidden at its own level because
// its sibling "<name>.db.md" row is visible in the tree and folds it underneath.
func (a *App) isFoldedDBFolder(sp *space.Space, n *vault.Node) bool {
	if n == nil || !n.Dir {
		return false
	}
	return a.isFoldedDBDir(sp, n.Path)
}

type embedDBEntry struct {
	dbRel string
	store *database.Store
}

func (a *App) resolveDatabaseRef(d *document, target string) (*space.Space, string, bool) {
	if d == nil || d.space == nil || d.space.IsExternal() {
		return nil, "", false
	}
	sp := d.space
	clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(target)), "/"))
	if clean == "" || clean == "." {
		return nil, "", false
	}
	var cands []string
	if dir := path.Dir(filepath.ToSlash(d.rel)); dir != "" && dir != "." {
		relCand := path.Clean(path.Join(dir, clean))
		if filepath.IsLocal(filepath.FromSlash(relCand)) {
			cands = append(cands, relCand)
		}
	}
	if filepath.IsLocal(filepath.FromSlash(clean)) {
		cands = append(cands, clean)
	}
	for _, cand := range cands {
		if !vault.IsDatabase(cand) {
			continue
		}
		if full, err := resolveFile(sp, cand); err == nil {
			if st, serr := os.Stat(full); serr == nil && !st.IsDir() {
				return sp, cand, true
			}
		}
	}
	if infos, err := database.ListSpaceDatabases(sp.Root); err == nil {
		for _, info := range infos {
			if info.ID == target || info.Title == target || info.RelPath == clean || strings.TrimSuffix(info.RelPath, vault.ExtDatabase) == clean {
				return sp, info.RelPath, true
			}
		}
	}
	return nil, "", false
}

func (a *App) loadDatabaseFor(d *document, target string) (*database.Store, dbview.Options, uint64, error) {
	sp, dbRel, ok := a.resolveDatabaseRef(d, target)
	if !ok {
		return nil, dbview.Options{}, 0, fmt.Errorf(i18n.T("找不到关联数据库：%s"), target)
	}
	if res := a.residentDocument(sp.ID, dbRel); res != nil && res.loadErr == nil && res.isDatabase() {
		opts := a.databaseOptionsForStore(sp, res.dbView.Store, res, d)
		opts.Embedded = true
		return res.dbView.Store, opts, res.dbView.Store.Revision(), nil
	}
	key := sp.ID + "\x00" + dbRel
	if a.embedDBs != nil {
		if entry, exists := a.embedDBs[key]; exists && entry != nil && entry.store != nil {
			opts := a.databaseOptionsForStore(sp, entry.store, nil, d)
			opts.Embedded = true
			return entry.store, opts, entry.store.Revision(), nil
		}
	}
	store, err := database.Open(sp.Root, dbRel, a.liveDocsForSpace(sp))
	if err != nil {
		return nil, dbview.Options{}, 0, err
	}
	if a.embedDBs == nil {
		a.embedDBs = make(map[string]*embedDBEntry)
	}
	a.embedDBs[key] = &embedDBEntry{dbRel: dbRel, store: store}
	opts := a.databaseOptionsForStore(sp, store, nil, d)
	opts.Embedded = true
	return store, opts, store.Revision(), nil
}

func (a *App) openDatabaseFrom(d *document, target, viewID string, split bool) {
	sp, rel, ok := a.resolveDatabaseRef(d, target)
	if !ok {
		a.notify("找不到关联数据库：%s", target)
		return
	}
	applyView := func(td *document) {
		if td != nil && td.isDatabase() && viewID != "" {
			td.dbView.SetActiveView(viewID)
		}
	}
	if split {
		a.openSplit(sp, rel, false, false)
		applyView(a.residentDocument(sp.ID, rel))
		return
	}
	a.navigateInPane(d, func() {
		a.openIn(sp, rel)
		if a.doc != nil && a.doc.rel == rel {
			applyView(a.doc)
		}
	})
}

func (a *App) createEmbeddedDatabaseFor(d *document, title string) (string, string, string, error) {
	if d == nil || d.space == nil || d.space.IsExternal() {
		return "", "", "", errors.New("external space is read-only")
	}
	sp := d.space
	docDir := path.Dir(filepath.ToSlash(d.rel))
	if docDir == "." {
		docDir = ""
	}
	baseTitle := strings.TrimSpace(title)
	if baseTitle == "" {
		baseTitle = i18n.T(untitledDatabase)
	}
	db := database.NewDefault(baseTitle, database.SourceConfig{Type: database.SourceFolder})
	content, err := database.EncodeDatabaseMarkdownRelative(docDir, db, nil)
	if err != nil {
		return "", "", "", err
	}
	rel, err := vault.CreateFile(sp.Root, docDir, baseTitle, vault.ExtDatabase, content)
	if err != nil {
		return "", "", "", err
	}
	rel = filepath.ToSlash(rel)
	if actualTitle := vault.Title(rel); actualTitle != "" && actualTitle != db.Title {
		db.Title = actualTitle
		if updated, encErr := database.EncodeDatabaseMarkdownRelative(docDir, db, nil); encErr == nil {
			_ = writeFile(sp, rel, updated)
		}
	}
	if a.embedDBs == nil {
		a.embedDBs = make(map[string]*embedDBEntry)
	}
	store := database.NewStore(sp.Root, rel, db)
	a.embedDBs[sp.ID+"\x00"+rel] = &embedDBEntry{dbRel: rel, store: store}
	a.refreshTree()
	a.refreshSearch()
	snap := database.RenderGFMSnapshot(docDir, db, nil)
	return rel, db.ActiveView, snap, nil
}

func (a *App) databaseSnapshotFor(d *document, target, viewID string) string {
	store, _, _, err := a.loadDatabaseFor(d, target)
	if err != nil || store == nil || store.Database() == nil {
		return ""
	}
	if d != nil && d.space != nil {
		_, _ = store.Refresh(a.liveDocsForSpace(d.space))
	}
	docDir := ""
	if d != nil {
		docDir = path.Dir(filepath.ToSlash(d.rel))
		if docDir == "." {
			docDir = ""
		}
	}
	db := store.Database()
	res := store.Query(viewID, database.QueryOptions{Now: time.Now()})
	return database.RenderGFMSnapshot(docDir, db, res)
}

// documentForExport returns d's committed document with any embedded database
// Linked View snapshots refreshed from their live databases. The live editor
// buffer and undo history are not modified.
func (a *App) documentForExport(d *document) *model.Document {
	if d == nil || d.ed == nil {
		return nil
	}
	doc := d.committedForRead()
	if doc == nil {
		return nil
	}
	var hasEmbed func(blocks []*model.Block) bool
	hasEmbed = func(blocks []*model.Block) bool {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			if b.Kind == "raw" {
				if spec, _, ok := editor.ParseDatabaseEmbed(b.Text()); ok && spec.Target != "" {
					return true
				}
			}
			if len(b.Children) > 0 && hasEmbed(b.Children) {
				return true
			}
		}
		return false
	}
	if !hasEmbed(doc.Blocks) {
		return doc
	}
	cloned := doc.Clone()
	var refreshBlocks func(blocks []*model.Block)
	refreshBlocks = func(blocks []*model.Block) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			if b.Kind == "raw" {
				if spec, _, ok := editor.ParseDatabaseEmbed(b.Text()); ok && spec.Target != "" {
					if snap := strings.TrimSpace(a.databaseSnapshotFor(d, spec.Target, spec.ViewID)); snap != "" {
						formatted := editor.FormatDatabaseEmbed(spec, snap)
						if formatted != b.Text() {
							b.Runs = []model.Run{{Text: formatted}}
						}
					}
				}
			}
			if len(b.Children) > 0 {
				refreshBlocks(b.Children)
			}
		}
	}
	refreshBlocks(cloned.Blocks)
	return cloned
}

func (a *App) exportDatabaseCSV(d *document) (string, error) {
	if d == nil || !d.isDatabase() || d.space == nil || d.loadErr != nil {
		return "", errors.New("no active database")
	}
	viewID := ""
	if v := d.dbView.ActiveView(); v != nil {
		viewID = v.ID
	}
	csvBytes, err := d.dbView.Store.ExportViewCSV(viewID, database.QueryOptions{Now: time.Now()}, database.CSVExportOptions{IncludeBOM: true})
	if err != nil {
		a.notify("导出失败。%v", err)
		return "", err
	}
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		a.notify("导出失败。%v", err)
		return "", err
	}
	dir := path.Dir(nameOnDisk)
	if dir == "." {
		dir = ""
	}
	baseName := sanitizeName(strings.TrimSuffix(d.title(), vault.ExtDatabase))
	if baseName == "" {
		baseName = "database"
	}
	for i := 1; i < 1000; i++ {
		name := baseName
		if i > 1 {
			name = fmt.Sprintf("%s %d", baseName, i)
		}
		rel := path.Join(dir, name+".csv")
		full, rerr := vault.Resolve(root, rel)
		if rerr != nil {
			a.notify("导出失败。%v", rerr)
			return "", rerr
		}
		err = fsutil.CreateFileAtomic(full, csvBytes, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			a.notify("导出失败。%v", err)
			return "", err
		}
		a.notify("已导出 %s", rel)
		a.refreshTree()
		if a.win != nil {
			mygo.Shell.ShowItemInFolder(full)
		}
		return filepath.ToSlash(rel), nil
	}
	err = errors.New("too many csv exports")
	a.notify("导出失败。%v", err)
	return "", err
}

func (a *App) importCSVFromPath(sp *space.Space, dir, csvPath string, intoDoc *document) (string, database.CSVImportResult, error) {
	var res database.CSVImportResult
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return "", res, errors.New("external space is read-only")
	}
	f, err := os.Open(csvPath)
	if err != nil {
		a.notify("导入 CSV 失败。%v", err)
		return "", res, err
	}
	defer f.Close()

	if intoDoc != nil && intoDoc.isDatabase() && intoDoc.space == sp && intoDoc.loadErr == nil {
		res, err = database.ImportCSVIntoStore(intoDoc.dbView.Store, f)
		if err != nil {
			a.notify("导入 CSV 失败。%v", err)
			return intoDoc.rel, res, err
		}
		intoDoc.dbDirtySnapshot = true
		_ = intoDoc.writeDatabase(false)
		a.refreshOpenDatabases(sp.ID)
		a.refreshTree()
		a.refreshSearch()
		a.notify(fmt.Sprintf(i18n.T("已导入 %d 条记录"), res.CreatedRecords))
		return intoDoc.rel, res, nil
	}

	title := strings.TrimSuffix(filepath.Base(csvPath), filepath.Ext(csvPath))
	dbRel, res, err := database.ImportCSVAsNewDatabase(sp.Root, dir, title, f)
	if err != nil {
		a.notify("导入 CSV 失败。%v", err)
		return "", res, err
	}
	a.invalidatePageDBCache(sp.ID)
	a.refreshTree()
	a.refreshSearch()
	if dir != "" {
		sp.SetExpanded(dir, true)
		a.saveState()
	}
	a.openIn(sp, dbRel)
	a.notify(fmt.Sprintf(i18n.T("已导入 %d 条记录"), res.CreatedRecords))
	return dbRel, res, nil
}

func (a *App) importNotionFromPath(sp *space.Space, dir, srcPath string) (database.NotionImportResult, error) {
	var res database.NotionImportResult
	if sp == nil || sp.IsExternal() || sp.Root == "" {
		return res, errors.New("external space is read-only")
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		a.notify("导入 Notion 失败。%v", err)
		return res, err
	}
	if info.IsDir() {
		res, err = database.ImportNotionDir(sp.Root, dir, srcPath)
	} else {
		res, err = database.ImportNotionZIP(sp.Root, dir, srcPath)
	}
	if err != nil {
		a.notify("导入 Notion 失败。%v", err)
		return res, err
	}
	a.invalidatePageDBCache(sp.ID)
	a.refreshTree()
	a.refreshSearch()
	if len(res.Databases) > 0 {
		a.openIn(sp, res.Databases[0])
	} else if len(res.StandaloneNotes) > 0 {
		a.openIn(sp, res.StandaloneNotes[0])
	}
	a.notify(fmt.Sprintf(i18n.T("已导入 %d 个数据库，%d 条记录，%d 篇独立文档"), len(res.Databases), res.Records, len(res.StandaloneNotes)))
	return res, nil
}

func (a *App) pickAndImportCSV(intoDoc *document) {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || a.win == nil {
		return
	}
	dir := a.currentDir()
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   i18n.T("选择 CSV 文件…"),
			Filters: []mygo.FileFilter{{Name: "CSV", Extensions: []string{"csv"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		p := paths[0]
		win.Update(func() {
			_, _, _ = a.importCSVFromPath(sp, dir, p, intoDoc)
		})
	}()
}

func (a *App) pickAndImportNotionZIP() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || a.win == nil {
		return
	}
	dir := a.currentDir()
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   i18n.T("选择 Notion 导出 ZIP…"),
			Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		p := paths[0]
		win.Update(func() {
			_, _ = a.importNotionFromPath(sp, dir, p)
		})
	}()
}

func (a *App) pickAndImportNotionFolder() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || a.win == nil {
		return
	}
	dir := a.currentDir()
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     i18n.T("选择 Notion 导出文件夹…"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		p := paths[0]
		win.Update(func() {
			_, _ = a.importNotionFromPath(sp, dir, p)
		})
	}()
}
