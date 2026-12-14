package app

import (
	"cmp"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/mdz"
	"github.com/Ciao1019/ArcMD/internal/prefs"
)

const (
	readingPositionsFile    = "reading-positions.json"
	readingPositionsVersion = 1
	maxReadingPositions     = 500
)

type readingPosition struct {
	Kind          string  `json:"kind"`
	ScrollY       float32 `json:"scrollY,omitempty"`
	SourceScrollY float32 `json:"sourceScrollY,omitempty"`
	Chapter       int     `json:"chapter,omitempty"`
	Page          int     `json:"page,omitempty"`
	PageFrac      float32 `json:"pageFrac,omitempty"`
	MDZPage       string  `json:"mdzPage,omitempty"`
	HasZoom       bool    `json:"hasZoom,omitempty"`
	Zoom          float32 `json:"zoom,omitempty"`
	FitMode       uint8   `json:"fitMode,omitempty"`
	PanX          float32 `json:"panX,omitempty"`
	PanY          float32 `json:"panY,omitempty"`
	UpdatedAt     int64   `json:"updatedAt,omitempty"`
}

type readingPositionEntry struct {
	Space string `json:"space"`
	Path  string `json:"path"`
	readingPosition
}

type readingPositionsFileData struct {
	Version int                    `json:"version"`
	Entries []readingPositionEntry `json:"entries"`
}

func sameReadingPosition(a, b readingPosition) bool {
	return a.Kind == b.Kind &&
		a.Chapter == b.Chapter &&
		a.Page == b.Page &&
		a.MDZPage == b.MDZPage &&
		a.HasZoom == b.HasZoom &&
		a.FitMode == b.FitMode &&
		math.Abs(float64(a.ScrollY-b.ScrollY)) < 0.5 &&
		math.Abs(float64(a.SourceScrollY-b.SourceScrollY)) < 0.5 &&
		math.Abs(float64(a.PageFrac-b.PageFrac)) < 0.002 &&
		math.Abs(float64(a.Zoom-b.Zoom)) < 0.002 &&
		math.Abs(float64(a.PanX-b.PanX)) < 0.5 &&
		math.Abs(float64(a.PanY-b.PanY)) < 0.5
}

func captureReadingPosition(d *document) (pos readingPosition, isDefault bool, ok bool) {
	if d == nil || d.space == nil || d.rel == "" || d.loadErr != nil || d.closed.Load() || d.isDatabase() {
		return readingPosition{}, false, false
	}
	if d.isWhiteboard() {
		panX, panY, zoom, custom := d.board.Viewport()
		if !custom {
			return readingPosition{Kind: "board"}, true, true
		}
		pos = readingPosition{Kind: "board", HasZoom: true, Zoom: zoom, PanX: panX, PanY: panY}
		return pos, false, true
	}
	hasZoom := d.hasDocZoom
	var docZoom float32
	if hasZoom {
		docZoom = prefs.NormalizePageZoom(d.docZoom)
	}
	if d.isBook() {
		ch, y := d.book.Position()
		pos = readingPosition{Kind: "book", Chapter: ch, ScrollY: y, HasZoom: hasZoom, Zoom: docZoom}
		isDefault = ch == 0 && y < 1 && !hasZoom
		return pos, isDefault, true
	}
	if d.isPDF() {
		page, frac := d.pdf.Position()
		zoom, fitMode := d.pdf.ViewState()
		pos = readingPosition{Kind: "pdf", Page: page, PageFrac: frac, Zoom: zoom, FitMode: uint8(fitMode)}
		isDefault = page == 0 && frac < 0.002 && fitMode == editor.PDFFitWidth && math.Abs(float64(zoom-1.0)) < 0.002
		return pos, isDefault, true
	}
	if d.isMDZ() {
		if d.mdz == nil || d.mdz.archive == nil {
			return readingPosition{}, false, false
		}
		cur := d.mdz.currentPage
		var y float32
		if ed := d.mdz.editors[cur]; ed != nil {
			y = max(0, ed.Scroll.Y())
		}
		pos = readingPosition{Kind: "mdz", MDZPage: cur, ScrollY: y, HasZoom: hasZoom, Zoom: docZoom}
		isDefault = (cur == "" || cur == d.mdz.archive.EntryPoint()) && y < 1 && !hasZoom
		return pos, isDefault, true
	}
	pos = readingPosition{Kind: "doc", HasZoom: hasZoom, Zoom: docZoom}
	if d.source {
		pos.SourceScrollY = max(0, d.previewScroll.Y())
	} else if d.ed != nil {
		pos.ScrollY = max(0, d.ed.Scroll.Y())
	}
	isDefault = pos.ScrollY < 1 && pos.SourceScrollY < 1 && !hasZoom
	return pos, isDefault, true
}

func (a *App) rememberReadingPositionNoSave(d *document) {
	if a == nil {
		return
	}
	pos, isDefault, ok := captureReadingPosition(d)
	if !ok {
		return
	}
	if a.readingPos == nil {
		a.readingPos = make(map[place]readingPosition)
	}
	key := place{d.space.ID, d.rel}
	old, exists := a.readingPos[key]
	if pos.Kind == "doc" && exists && old.Kind == "doc" {
		if d.source {
			pos.ScrollY = old.ScrollY
		} else {
			pos.SourceScrollY = old.SourceScrollY
		}
		isDefault = pos.ScrollY < 1 && pos.SourceScrollY < 1 && !pos.HasZoom
	}
	if isDefault {
		if exists {
			delete(a.readingPos, key)
			a.readingPosDirty = true
		}
		return
	}
	if !exists || !sameReadingPosition(old, pos) {
		pos.UpdatedAt = time.Now().UnixNano()
		a.readingPos[key] = pos
		a.readingPosDirty = true
	}
}

func (a *App) rememberReadingPosition(d *document) {
	if a == nil {
		return
	}
	a.rememberReadingPositionNoSave(d)
	if a.readingPosDirty {
		a.saveReadingPositions()
	}
}

func (a *App) restoreReadingPosition(d *document) {
	if a == nil || d == nil || d.space == nil || d.rel == "" || d.loadErr != nil {
		return
	}
	pos, ok := a.readingPos[place{d.space.ID, d.rel}]
	if !ok {
		return
	}
	if d.isWhiteboard() {
		if pos.Kind == "board" && pos.Zoom > 0 {
			d.board.RestoreViewport(pos.PanX, pos.PanY, pos.Zoom)
		}
		return
	}
	if d.isBook() {
		if pos.Kind == "book" {
			d.book.RestorePosition(pos.Chapter, pos.ScrollY)
			restoreDocZoomField(d, pos)
		}
		return
	}
	if d.isPDF() {
		if pos.Kind == "pdf" {
			if pos.Zoom > 0 || pos.FitMode != 0 {
				d.pdf.RestoreViewState(pos.Zoom, editor.PDFFitMode(pos.FitMode))
			}
			d.pdf.RestorePosition(pos.Page, pos.PageFrac)
		}
		return
	}
	if d.isMDZ() {
		if pos.Kind == "mdz" && d.mdz != nil && d.mdz.archive != nil {
			if pos.MDZPage != "" && d.mdz.archive.HasFile(pos.MDZPage) && mdz.IsMarkdownPath(pos.MDZPage) {
				d.mdz.openPage(pos.MDZPage, false, "")
				d.mdz.history = []string{pos.MDZPage}
				d.mdz.historyAt = 0
			}
			if pos.ScrollY > 0 {
				if ed := d.mdz.activeEditor(); ed != nil {
					ed.Scroll.SetY(pos.ScrollY)
				}
			}
			restoreDocZoomField(d, pos)
		}
		return
	}
	if pos.Kind == "doc" {
		if d.source {
			if pos.SourceScrollY > 0 {
				d.previewScroll.SetY(pos.SourceScrollY)
			}
		} else if pos.ScrollY > 0 && d.ed != nil {
			d.ed.Scroll.SetY(pos.ScrollY)
		}
		restoreDocZoomField(d, pos)
	}
}

func restoreDocZoomField(d *document, pos readingPosition) {
	if d == nil {
		return
	}
	if pos.HasZoom || pos.Zoom > 0 {
		z := pos.Zoom
		if z <= 0 {
			z = prefs.DefaultPageZoom
		}
		d.hasDocZoom = true
		d.docZoom = prefs.NormalizePageZoom(z)
	}
}

// preserveDocumentViewState carries the reading lock and zoom across reloads.
func preserveDocumentViewState(from, to *document) {
	if from == nil || to == nil {
		return
	}
	// A reload must never unlock the editor, including inherently read-only files.
	if from.ed != nil && from.ed.ReadOnly && to.ed != nil && !to.ed.ReadOnly {
		to.ed.SetReadOnly(true)
	}
	if from.isWhiteboard() && to.isWhiteboard() {
		to.boardReadOnly = from.boardReadOnly
	}
	if from.baseZoom > 0 {
		to.baseZoom = from.baseZoom
	}
	if from.hasDocZoom && !to.hasDocZoom {
		to.hasDocZoom = true
		to.docZoom = from.docZoom
	}
}

func (a *App) flushReadingPositions() {
	if a == nil {
		return
	}
	for _, d := range a.openDocs {
		a.rememberReadingPositionNoSave(d)
	}
	for _, w := range a.windows {
		if w != nil {
			a.rememberReadingPositionNoSave(w.doc)
		}
	}
	a.rememberPanePositions()
}

// Capture all panes before hiding the group. A reader can zoom or scroll
// a document without giving its pane focus. Write the group in one pass.
func (a *App) rememberPanePositions() {
	if a.split != nil {
		for _, p := range a.split.panes {
			if p != nil && p.doc != a.doc {
				a.rememberReadingPositionNoSave(p.doc)
			}
		}
	}
	a.rememberReadingPosition(a.doc)
}

func (a *App) readingPositionsPath() string {
	if a == nil || a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, readingPositionsFile)
}

func (a *App) loadReadingPositions() {
	if a == nil {
		return
	}
	if a.readingPos == nil {
		a.readingPos = make(map[place]readingPosition)
	}
	p := a.readingPositionsPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var data readingPositionsFileData
	if err := json.Unmarshal(raw, &data); err != nil {
		return
	}
	for _, ent := range data.Entries {
		if ent.Space == "" || ent.Path == "" || ent.Kind == "" {
			continue
		}
		if (ent.Kind == "doc" || ent.Kind == "book" || ent.Kind == "mdz") && ent.Zoom > 0 {
			ent.HasZoom = true
		}
		a.readingPos[place{ent.Space, ent.Path}] = ent.readingPosition
	}
	a.readingPosDirty = false
}

func (a *App) saveReadingPositions() {
	if a == nil {
		return
	}
	p := a.readingPositionsPath()
	if p == "" {
		a.readingPosDirty = false
		return
	}
	entries := make([]readingPositionEntry, 0, len(a.readingPos))
	for k, pos := range a.readingPos {
		entries = append(entries, readingPositionEntry{
			Space:           k.space,
			Path:            k.rel,
			readingPosition: pos,
		})
	}
	slices.SortFunc(entries, func(x, y readingPositionEntry) int {
		if c := cmp.Compare(y.UpdatedAt, x.UpdatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(x.Space, y.Space); c != 0 {
			return c
		}
		return cmp.Compare(x.Path, y.Path)
	})
	if len(entries) > maxReadingPositions {
		for _, drop := range entries[maxReadingPositions:] {
			delete(a.readingPos, place{drop.Space, drop.Path})
		}
		entries = entries[:maxReadingPositions]
	}
	payload := readingPositionsFileData{
		Version: readingPositionsVersion,
		Entries: entries,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if err := os.MkdirAll(a.cfg.ConfigDir, 0o700); err != nil {
		return
	}
	if err := fsutil.WriteFileAtomic(p, raw, 0o600); err == nil {
		a.readingPosDirty = false
	}
}

func (a *App) followReadingPositions(fromID, from, toID, to string) {
	if a == nil || len(a.readingPos) == 0 {
		return
	}
	type movedEntry struct {
		oldKey place
		newKey place
		pos    readingPosition
	}
	var moved []movedEntry
	for k, pos := range a.readingPos {
		if k.space == fromID && under(k.rel, from) {
			moved = append(moved, movedEntry{
				oldKey: k,
				newKey: place{toID, to + k.rel[len(from):]},
				pos:    pos,
			})
		}
	}
	if len(moved) == 0 {
		return
	}
	for _, m := range moved {
		delete(a.readingPos, m.oldKey)
	}
	for _, m := range moved {
		a.readingPos[m.newKey] = m.pos
	}
	a.readingPosDirty = true
	a.saveReadingPositions()
}

func (a *App) forgetReadingPositions(spaceID, rel string) {
	if a == nil || len(a.readingPos) == 0 {
		return
	}
	changed := false
	for k := range a.readingPos {
		if k.space == spaceID && under(k.rel, rel) {
			delete(a.readingPos, k)
			changed = true
		}
	}
	if changed {
		a.readingPosDirty = true
		a.saveReadingPositions()
	}
}

func (a *App) forgetSpaceReadingPositions(spaceID string) {
	if a == nil || len(a.readingPos) == 0 {
		return
	}
	changed := false
	for k := range a.readingPos {
		if k.space == spaceID {
			delete(a.readingPos, k)
			changed = true
		}
	}
	if changed {
		a.readingPosDirty = true
		a.saveReadingPositions()
	}
}
