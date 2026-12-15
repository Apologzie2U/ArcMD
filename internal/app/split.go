package app

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

// Split geometry follows Cra's SplitPaneLayout (MIT, Victor Kildahl):
// ten-point gaps, 200-point minimums, six-point equal-share snapping.
const splitGap, splitMinimum, splitSnap = float32(10), float32(200), float32(6)
const splitLimit = 4

type splitPane struct {
	doc         *document
	history     []place
	at          int
	factor      float32
	shownFactor float32
	shownReady  bool
	bounds      ui.Rect
}

func (p *splitPane) visualFactor() float32 {
	if p.shownReady {
		return p.shownFactor
	}
	return p.factor
}

// A group belongs to a space session. Leaving it keeps its editors and
// ratios, so choosing its sidebar row restores the same workspace.
type splitGroup struct {
	panes    []*splitPane
	active   int
	vertical bool
	// The raw drag distance is independent of visual snapping/clamping.
	dragPane                 *splitPane
	dragOrigin, dragDistance float32
	dragSnapped              bool
	animAt                   time.Time
}

func (s *splitGroup) stepFactors() (animating bool) {
	c := ui.Current()
	now := c.Now()
	if c.Preferences().ReduceMotion || s.dragPane != nil {
		for _, p := range s.panes {
			p.shownFactor, p.shownReady = p.factor, true
		}
		s.animAt = now
		return false
	}
	dt := 0.0
	if !s.animAt.IsZero() {
		dt = now.Sub(s.animAt).Seconds()
		if dt < 0 {
			dt = 0
		}
		if dt > 0.25 {
			dt = 0.25
		}
	}
	s.animAt = now
	alpha := float32(0)
	if dt > 0 {
		alpha = 1 - float32(math.Exp(-dt/0.045))
	}
	for _, p := range s.panes {
		if !p.shownReady {
			p.shownFactor, p.shownReady = p.factor, true
			continue
		}
		if alpha > 0 {
			p.shownFactor += (p.factor - p.shownFactor) * alpha
		}
		if math.Abs(float64(p.factor-p.shownFactor)) < 0.0015 {
			p.shownFactor = p.factor
		} else {
			animating = true
		}
	}
	return animating
}

func (a *App) syncSplit() {
	if a.documentContext > 0 {
		return
	}
	if s := a.split; s != nil && s.active < len(s.panes) {
		p := s.panes[s.active]
		p.doc, p.history, p.at = a.doc, a.history, a.at
	}
}

func (a *App) focusPane(index int, keyboard bool) {
	defer a.modelChanged()
	s := a.split
	if s == nil || index < 0 || index >= len(s.panes) {
		return
	}
	remount := a.focus
	if keyboard {
		a.focus = false
		a.clearLibraryState()
	}
	a.syncSplit()
	if a.doc != nil && s.active != index {
		a.doc.clearPendingFocus()
		a.doc.ed.UnmarkText()
	}
	s.active = index
	p := s.panes[index]
	a.doc, a.history, a.at = p.doc, p.history, p.at
	if keyboard && a.doc != nil {
		a.focusActiveDocument(remount)
	}
}

func (a *App) activateDocument(d *document) bool {
	if a.doc == d {
		return true
	}
	if s := a.split; s != nil {
		for i, p := range s.panes {
			if p.doc == d {
				a.focusPane(i, false)
				return true
			}
		}
	}
	return false
}

func (a *App) cyclePane() {
	if a.split != nil {
		a.focusPane((a.split.active+1)%len(a.split.panes), true)
	}
}

// replacingSplitDocs returns unpinned editors that would lose their group
// when installing a new split. The group can be suspended behind a single doc.
func (a *App) replacingSplitDocs(keep []*document) []*document {
	var leaving []*document
	add := func(d *document) {
		if d != nil && !inPins(d.space, d.rel) && !slices.Contains(keep, d) && !slices.Contains(leaving, d) {
			leaving = append(leaving, d)
		}
	}
	add(a.doc)
	if s := a.session(a.state.ActiveSpace().ID).split; s != nil {
		for _, p := range s.panes {
			add(p.doc)
		}
	}
	return leaving
}

func (a *App) beginSplit(target *document, retry func()) bool {
	if a.split != nil && len(a.split.panes) >= splitLimit {
		a.notify("最多同时打开四个分屏。")
		return false
	}
	var leaving []*document
	if a.split == nil {
		if a.doc == nil {
			return false
		}
		leaving = a.replacingSplitDocs([]*document{a.doc, target})
	}
	if !a.confirmLeaveDocs(leaving, retry) {
		return false
	}
	if a.split != nil {
		a.focus = false
		return true
	}
	s := &splitGroup{panes: []*splitPane{{doc: a.doc, history: slices.Clone(a.history), at: a.at, factor: 1, shownFactor: 1, shownReady: true}}}
	a.split = s
	a.session(a.state.ActiveSpace().ID).split = s
	a.retireClosedDocuments(leaving...)
	a.focus = false
	return true
}

func (a *App) addSplitPane() {
	if !a.beginSplit(nil, a.addSplitPane) {
		return
	}
	a.telemetryInc(telemetry.FeatWorkspaceSplit)
	a.clearLibraryState()
	a.syncSplit()
	index := a.split.active + 1
	a.split.panes = slices.Insert(a.split.panes, index, &splitPane{shownFactor: 0.16, shownReady: true})
	a.equalSplit()
	a.focusPane(index, false)
	a.openPalette()
	a.palette.pane = a.split.panes[index]
}

func (a *App) equalSplit() {
	defer a.modelChanged()
	if s := a.split; s != nil {
		for _, p := range s.panes {
			p.factor = 1 / float32(len(s.panes))
		}
	}
}

// openSplit adds a document without moving or duplicating its file. The
// same document never has two independently writable editor instances.
func (a *App) openSplit(sp *space.Space, rel string, leading bool, vertical bool) {
	defer a.modelChanged()
	if sp == nil || !vault.IsDocument(rel) {
		return
	}
	a.telemetryInc(telemetry.FeatWorkspaceSplit)
	if s := a.split; s != nil {
		a.syncSplit()
		for i, p := range s.panes {
			if p.doc != nil && p.doc.space == sp && p.doc.rel == rel {
				a.focusPane(i, true)
				return
			}
		}
	}
	if a.doc != nil && a.doc.space == sp && a.doc.rel == rel {
		a.addSplitPane()
		return
	}
	if a.split != nil && a.doc == nil {
		a.fillPane(a.split.panes[a.split.active], sp.ID, rel)
		return
	}
	text, err := readDocSource(sp, rel)
	if err != nil {
		if a.noteMissingExternal(sp, rel, err) {
			return
		}
		a.notify("打开 %s 失败。%v", vault.Title(rel), err)
		return
	}
	d := a.residentDocument(sp.ID, rel)
	if !a.beginSplit(d, func() { a.openSplit(sp, rel, leading, vertical) }) {
		return
	}
	s := a.split
	if d == nil {
		d = a.openDoc(sp, rel, text, false)
		a.restoreReadingPosition(d)
	}
	index := s.active + 1
	if leading {
		index--
	}
	a.syncSplit()
	s.panes = slices.Insert(s.panes, index, &splitPane{doc: d, history: []place{{sp.ID, rel}}, shownFactor: 0.16, shownReady: true})
	if leading {
		s.active++
	}
	if len(s.panes) == 2 {
		s.vertical = vertical
	}
	a.equalSplit()
	a.focusPane(index, true)
}

func (a *App) closePane(index int) {
	defer a.modelChanged()
	s := a.split
	if s == nil || index < 0 || index >= len(s.panes) {
		return
	}
	a.syncSplit()
	closed := s.panes[index].doc
	var leaving []*document
	if closed != nil && !inPins(closed.space, closed.rel) {
		leaving = []*document{closed}
	}
	if !a.confirmLeaveDocs(leaving, func() { a.closePane(index) }) {
		return
	}
	a.clearPendingDocumentFocus()
	a.focus = false
	a.clearLibraryState()
	a.rememberReadingPosition(closed)
	s.panes = slices.Delete(s.panes, index, index+1)
	if index < s.active {
		s.active--
	}
	s.active = min(s.active, len(s.panes)-1)
	a.selectSplitActive()
	if len(s.panes) < 2 {
		a.split = nil
		if sp := a.state.ActiveSpace(); sp != nil {
			a.session(sp.ID).split = nil
		}
	} else {
		a.equalSplit()
	}
	// Removing a pane rebuilds the split layout, or mounts the single-document view.
	a.focusActiveDocument(true)
	a.retireClosedDocuments(closed)
}

func (a *App) selectSplitActive() {
	if s := a.split; s != nil && len(s.panes) > 0 {
		p := s.panes[s.active]
		a.doc, a.history, a.at = p.doc, p.history, p.at
	}
}

func (a *App) separateSplit() {
	s := a.split
	if s == nil {
		return
	}
	a.syncSplit()
	var leaving []*document
	if len(s.panes) <= 2 {
		for i, p := range s.panes {
			if i != s.active && p.doc != nil && !inPins(p.doc.space, p.doc.rel) {
				leaving = append(leaving, p.doc)
			}
		}
	}
	if !a.confirmLeaveDocs(leaving, a.separateSplit) {
		return
	}
	a.rememberPanePositions()
	s.panes = slices.Delete(s.panes, s.active, s.active+1)
	s.active = min(s.active, len(s.panes)-1)
	a.equalSplit()
	a.split = nil
	session := a.session(a.state.ActiveSpace().ID)
	session.splitShown = false
	var dropped []*document
	if len(s.panes) < 2 {
		for _, p := range s.panes {
			dropped = append(dropped, p.doc)
		}
		session.split = nil
	}
	if a.doc != nil {
		a.doc.ed.Focus()
	}
	if len(dropped) > 0 {
		a.retireClosedDocuments(dropped...)
	}
	a.modelChanged()
}

func (a *App) suspendSplit() {
	a.syncSplit()
	a.rememberPanePositions()
	a.split = nil
}

func (a *App) restoreSplit(s *splitGroup, index int) bool {
	if s == nil {
		return false
	}
	if !a.confirmLeaveDocs(a.leavingCurrentDoc(), func() { a.restoreSplit(s, index) }) {
		return false
	}
	a.suspendSplit()
	a.split = s
	s.active = min(max(index, 0), len(s.panes)-1)
	a.selectSplitActive()
	return true
}

// residentDocuments includes the suspended groups and pinned editors, so
// file watches, moves and link rewrites cannot overlook a second editor.
func (a *App) residentDocuments() []*document {
	a.syncSplit()
	seen := map[*document]bool{}
	var out []*document
	add := func(d *document) {
		if d != nil && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	add(a.doc)
	if a.dbPeek.open && a.dbPeek.doc != nil {
		add(a.dbPeek.doc)
	}
	for _, s := range a.sessions {
		add(s.doc)
		if s.split != nil {
			for _, p := range s.split.panes {
				add(p.doc)
			}
		}
	}
	for _, d := range a.openDocs {
		add(d)
	}
	for _, w := range a.windows {
		add(w.doc)
	}
	return out
}

func (a *App) residentDocument(id, rel string) *document {
	for _, d := range a.residentDocuments() {
		if d.space.ID == id && d.rel == rel {
			return d
		}
	}
	return nil
}

// visibleDocuments lists the documents on screen: the active pane or split
// panes, plus the database record peek, which is drawn beside the board, table
// or gallery. The peek must count as visible, or the window maintenance evicts
// its decoded images every frame and pictures in a record never appear.
func (a *App) visibleDocuments() []*document {
	a.syncSplit()
	var out []*document
	seen := map[*document]bool{}
	add := func(d *document) {
		if d != nil && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if a.split == nil {
		add(a.doc)
	} else {
		for _, p := range a.split.panes {
			add(p.doc)
		}
	}
	if a.dbPeek.open {
		add(a.dbPeek.doc)
	}
	return out
}

// withDocument runs a file operation in its document's context without
// changing the selected pane. Replacements propagate to every reference.
func (a *App) withDocument(d *document, fn func()) {
	a.syncSplit()
	selected := a.doc
	a.doc = d
	a.documentContext++
	fn()
	a.documentContext--
	replacement := a.doc
	for _, s := range a.sessions {
		if s.doc == d {
			s.doc = replacement
		}
		if s.split != nil {
			for _, p := range s.split.panes {
				if p.doc == d {
					p.doc = replacement
				}
			}
		}
	}
	for key, v := range a.openDocs {
		if v == d {
			if replacement == nil {
				delete(a.openDocs, key)
			} else {
				a.openDocs[key] = replacement
			}
		}
	}
	for _, w := range a.windows {
		if w.doc == d {
			w.doc = replacement
		}
	}
	if a.dbPeek.doc == d {
		a.dbPeek.doc = replacement
	}
	if a.dbPeek.dbDoc == d {
		a.dbPeek.dbDoc = replacement
	}
	if selected != d {
		a.doc = selected
	}
	if a.documentContext == 0 && replacement != d {
		a.retireClosedDocuments(d)
	}
}

func splitLengths(panes []*splitPane, total float32) []float32 {
	return splitLengthsBy(panes, total, func(p *splitPane) float32 { return p.factor })
}

func splitVisualLengths(panes []*splitPane, total float32) []float32 {
	return splitLengthsBy(panes, total, func(p *splitPane) float32 { return p.visualFactor() })
}

func splitLengthsBy(panes []*splitPane, total float32, share func(*splitPane) float32) []float32 {
	available := max(0, total-splitGap*float32(len(panes)-1))
	minimum := min(splitMinimum, available/float32(len(panes)))
	lengths := make([]float32, len(panes))
	sum := float32(0)
	for _, p := range panes {
		sum += max(0, share(p))
	}
	for i, p := range panes {
		if sum == 0 {
			lengths[i] = available / float32(len(panes))
		} else {
			lengths[i] = available * max(0, share(p)) / sum
		}
	}
	for range panes {
		deficit, flex := float32(0), float32(0)
		for i, n := range lengths {
			if n < minimum {
				deficit += minimum - n
				lengths[i] = minimum
			} else {
				flex += n - minimum
			}
		}
		if deficit == 0 || flex == 0 {
			break
		}
		for i, n := range lengths {
			if n > minimum {
				lengths[i] -= deficit * (n - minimum) / flex
			}
		}
	}
	return lengths
}

// fillPane replaces just the selected pane, retaining its navigation history.
func (a *App) fillPane(pane *splitPane, id, rel string) bool {
	s := a.split
	if s == nil {
		return false
	}
	index := slices.Index(s.panes, pane)
	if index < 0 || a.state.Get(id) == nil {
		return false
	}
	a.focusPane(index, false)
	a.paneNavigation = true
	defer func() { a.paneNavigation = false; a.syncSplit() }()
	a.openIn(a.state.Get(id), rel)
	return a.doc != nil && a.doc.space.ID == id && a.doc.rel == rel
}

func (a *App) runPaletteAction(act action) {
	if act.danger && a.palette.confirm != act.title {
		a.palette.confirm = act.title // the second Enter runs it
		return
	}
	a.palette.confirm = ""
	a.telemetryInc(telemetry.FeatWorkspacePaletteExec)
	if act.kind == i18n.T("内容") || strings.TrimSpace(a.palette.query) != "" {
		a.telemetryInc(telemetry.FeatWorkspaceSearchExec)
	}
	if act.kind == i18n.T("命令") && !act.danger && a.palette.pane == nil && !a.palette.bookmarks {
		a.rememberCommand(act.title)
	}
	pane := a.palette.pane
	if pane != nil && act.doc.rel == "" {
		act.run()
		a.palette.pane = pane
		return
	}
	a.palette.open = false
	a.palette.pane = nil
	if act.doc.rel != "" {
		a.clearPicks("")
	}
	if pane != nil && act.doc.rel != "" {
		if a.fillPane(pane, act.doc.space, act.doc.rel) && act.kind == i18n.T("内容") && a.doc.loadErr == nil {
			a.doc.ed.FindTextWithFallback(strings.TrimSpace(a.palette.query), act.findTerm)
		}
		return
	}
	act.run()
}

func (a *App) replaceReferences(old, replacement *document) {
	preserveDocumentViewState(old, replacement)
	if a.doc == old {
		a.doc = replacement
	}
	if old != nil {
		if replacement == nil {
			if a.dbPeek.doc == old || a.dbPeek.dbDoc == old {
				a.closeRecordPeek()
			}
		} else {
			if a.dbPeek.doc == old {
				a.dbPeek.doc = replacement
			}
			if a.dbPeek.dbDoc == old {
				a.dbPeek.dbDoc = replacement
			}
		}
	}
	for _, w := range a.windows {
		if w.doc == old && old != nil {
			w.doc = replacement
		}
	}
	for _, session := range a.sessions {
		if session.doc == old {
			session.doc = replacement
		}
		if session.split != nil {
			for _, p := range session.split.panes {
				if p.doc == old {
					p.doc = replacement
				}
			}
		}
	}
	for key, d := range a.openDocs {
		if d == old {
			delete(a.openDocs, key)
			if replacement != nil {
				a.openDocs[place{replacement.space.ID, replacement.rel}] = replacement
			}
		}
	}
	if old != nil && old != replacement {
		a.retireClosedDocuments(old)
	}
}

func (a *App) followSplitPaths(fromID, from, toID, to string) {
	for _, d := range a.residentDocuments() {
		if d.space.ID == fromID && within(d.rel, from) {
			d.space = a.state.Get(toID)
			d.rel = to + d.rel[len(from):]
			d.syncMovedPath()
		}
	}
	rewrite := func(h []place) {
		for i, p := range h {
			if p.space == fromID && within(p.rel, from) {
				h[i] = place{toID, to + p.rel[len(from):]}
			}
		}
	}
	rewrite(a.history)
	for _, session := range a.sessions {
		if session.split != nil {
			for _, p := range session.split.panes {
				rewrite(p.history)
			}
		}
	}
}

// Ordinary documents belong to their group's segmented sidebar row. Pins
// and favorites keep their established location, as in Cra.
func (a *App) grouped(sp *space.Space, rel string) bool {
	if inPins(sp, rel) {
		return false
	}
	session := a.session(sp.ID)
	if session.splitDeferred {
		if sp.Split != nil && len(sp.Split.Panes) >= 2 && len(sp.Split.Panes) <= splitLimit {
			for _, ref := range sp.Split.Panes {
				if ref.Space == sp.ID && ref.Path == rel {
					return true
				}
			}
		}
		return false
	}
	if s := session.split; s != nil {
		for _, p := range s.panes {
			if p.doc != nil && p.doc.space == sp && p.doc.rel == rel {
				return true
			}
		}
	}
	return false
}

// A suspended group's conflict must be reachable even when it prevents
// navigation. Reveal it directly, without re-entering the save guard.
func (a *App) showSaveFailure(d *document) {
	// A detached editor already has a window for its conflict. Installing it
	// as the main document as well would replace an unrelated draft.
	if w := a.windowOf(d.space.ID, d.rel); w != nil && w.doc == d {
		w.win.Focus()
		return
	}
	if a.activateDocument(d) {
		d.ed.Focus()
		return
	}
	if a.documentContext > 0 {
		return
	}
	if sp := a.state.ActiveSpace(); sp != nil {
		session := a.session(sp.ID)
		session.doc, session.splitShown = a.doc, a.split != nil
	}
	a.suspendSplit()
	for id, session := range a.sessions {
		if s := session.split; s != nil {
			for i, p := range s.panes {
				if p.doc == d {
					a.state.SetActive(id)
					a.syncTree()
					a.split = s
					s.active = i
					a.selectSplitActive()
					return
				}
			}
		}
	}
	a.doc = d
	a.history = []place{{d.space.ID, d.rel}}
	a.at = 0
}

func (a *App) navigateInPane(d *document, fn func()) {
	if !a.activateDocument(d) {
		return
	}
	previous := a.paneNavigation
	a.paneNavigation = a.split != nil
	defer func() { a.paneNavigation = previous; a.syncSplit() }()
	fn()
}
