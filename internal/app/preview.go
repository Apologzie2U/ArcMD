package app

import (
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pinyin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Resting the pointer on a closed folder previews what it holds, as Arc's
// folder preview does (Cra's FolderPreview, MIT, measured on Arc 1.171): a
// dark card right of the sidebar lists every document in it, nested
// folders included, most recently changed first with how long ago, under
// a "搜索…" field that already has the keys; ↑↓ and ↩ pick one, Escape,
// leaving or a click elsewhere closes it. Resting on a document shows the
// same card with a thumbnail of the document, drawn by the editor small.

// Measured on Arc 1.171 (Cra's FolderPreviewMetrics).
const (
	previewW          = 240
	previewMaxH       = 320
	previewCorner     = 10
	previewSearchH    = 48
	previewListInset  = 4
	previewRowPitch   = 45
	previewRowFill    = 44
	previewRowCorner  = 4
	previewSideInset  = 4
	previewIconCenter = 20
	previewTextX      = 36
	previewGap        = 4
	previewWindowGap  = 18
	previewStartScale = 0.85
	// previewThumbW is the width the editor lays a thumbnail out at; the
	// thumbnail is the card's width less its margins.
	previewThumbW = 520
	previewThumbH = 150
)

// The row turns hovered, 0.45 s later the preview fades in over 90 ms,
// growing from 0.85 at the middle of its left edge; it fades out over 80 ms
// once the pointer is elsewhere, crossing to it allowed 60 ms.
const (
	previewOpenDelay  = 450 * time.Millisecond
	previewFadeIn     = 90 * time.Millisecond
	previewFadeOut    = 80 * time.Millisecond
	previewCloseGrace = 60 * time.Millisecond
)

// The kinds of preview.
const (
	previewFolder = iota + 1
	previewDoc
)

// previewTarget is a row the pointer rests on: a folder or a document of a
// space, and where its row was.
type previewTarget struct {
	kind   int
	space  *space.Space
	rel    string
	anchor ui.Rect
}

func (t previewTarget) same(o previewTarget) bool {
	return t.kind == o.kind && t.space == o.space && t.rel == o.rel
}

// previewItem is a document of a folder's preview.
type previewItem struct {
	rel, title string
	changed    time.Time
}

// preview is the preview's state across frames.
type preview struct {
	// hover is the row under the pointer this frame, gathered as the rows
	// are built; resting is the one it has rested on since restingSince.
	hover        *previewTarget
	resting      *previewTarget
	restingSince time.Time
	// shown is the preview open, or fading out until closingAt.
	shown     *previewTarget
	shownMod  time.Time
	overCard  bool
	closing   bool
	closingAt time.Time
	leftAt    time.Time
	// The folder's documents, the search and the row picked; extended
	// once typed or arrowed in, when only Escape, a pick or a click
	// elsewhere closes it.
	items    []previewItem
	query    string
	selected int
	extended bool
	// thumbs are the documents the thumbnails draw, by space and path,
	// with the time their file was changed, bounded in LRU order.
	thumbs     map[string]thumb
	thumbOrder []string
	// refocus gives the editor the keys back once the search field had
	// them.
	refocus bool
	// suppress prevents the hover preview from popping up on a row the user
	// just clicked until the pointer leaves that row; pointer tracks whichever
	// sidebar row is currently under the pointer (expanded folders included).
	pointer  place
	suppress place
	// col are the card's colors this frame, in the space's look.
	col previewLook
}

type thumb struct {
	doc     *document
	changed time.Time
	rev     uint64
}

// hoverRow tells the preview the pointer is over a row this frame.
func (a *App) hoverRow(kind int, sp *space.Space, rel string, anchor ui.Rect) {
	a.preview.hover = &previewTarget{kind: kind, space: sp, rel: rel, anchor: anchor}
	a.preview.pointer = place{sp.ID, rel}
	a.modelChanged()
}

func (a *App) leavePreviewRow(id place) {
	if a.preview.pointer == id {
		a.preview.pointer = place{}
		a.preview.hover = nil
		a.modelChanged()
	}
}

func (a *App) previewView() {
	// The search field keeps its focus while hover timers and filtering run.
	ui.DynamicOn(func() *previewTarget {
		a.watchModel()
		return a.preview.shown
	}, func(target *previewTarget) {
		if target != nil {
			a.previewCard()
		}
	})
}

func (a *App) updatePreview(c *ui.Context) {
	p := &a.preview
	now := c.Now()
	if a.focus || a.library.open || (a.folded() && !a.peek) {
		// The space sidebar that owns the preview is gone. Discard any
		// pending hover and let the new surface keep keyboard focus.
		p.hover, p.pointer = nil, place{}
		a.dismissPreview()
	}
	hover := p.hover
	pointer := p.pointer
	if a.listDragging || a.carrying != nil || a.dragSettle.active || a.listDrop != nil || a.favDrop != nil || a.renaming != "" || a.spaceForm.open || len(a.picks) > 0 || c.Modifiers()&(ui.Cmd|ui.Shift) != 0 {
		hover = nil
	}
	if p.suppress != (place{}) {
		if pointer != p.suppress {
			p.suppress = place{}
		} else if hover != nil && hover.space != nil && hover.space.ID == p.suppress.space && hover.rel == p.suppress.rel {
			hover = nil
		}
	}
	// The pointer resting: a new row starts the wait, the same row ends it.
	switch {
	case hover == nil:
		p.resting = nil
	case p.resting == nil || !p.resting.same(*hover):
		p.resting, p.restingSince = hover, now
	default:
		p.resting.anchor = hover.anchor
	}
	open := p.shown != nil && !p.closing
	overPanel := open && p.overCard
	switch {
	case open && hover != nil && hover.same(*p.shown):
		p.shown.anchor = hover.anchor
		p.leftAt = time.Time{}
	case open && (overPanel || p.extended):
		p.leftAt = time.Time{}
	case open:
		if p.leftAt.IsZero() {
			p.leftAt = now
		}
		if wait := previewCloseGrace - now.Sub(p.leftAt); wait > 0 {
			a.wakeModelAfter(wait)
		} else {
			a.closePreview(now)
		}
	}
	if r := p.resting; r != nil && (p.shown == nil || p.closing || !r.same(*p.shown)) && !overPanel {
		if wait := previewOpenDelay - now.Sub(p.restingSince); wait > 0 {
			a.wakeModelAfter(wait)
		} else {
			a.openPreview(*r)
		}
	}
	if p.shown == nil {
		a.dropOpenThumbs("")
		return
	}
	if p.closing && now.Sub(p.closingAt) >= previewFadeOut {
		p.shown, p.closing = nil, false
		a.dropOpenThumbs("")
		return
	}
	if p.closing {
		a.wakeModelAfter(previewFadeOut - now.Sub(p.closingAt))
	}
}

// openPreview opens the preview of the row rested on.
func (a *App) openPreview(t previewTarget) {
	p := &a.preview
	if t.kind == previewFolder {
		items := a.folderItems(t.space, t.rel)
		if len(items) == 0 {
			return
		}
		p.items = items
	} else if a.thumbOf(t.space, t.rel) == nil {
		return
	}
	if p.shown == nil || p.closing {
		p.refocus = a.doc != nil && a.doc.ed.Focused()
	}
	tt := t
	p.shown, p.closing, p.leftAt = &tt, false, time.Time{}
	a.modelChanged()
	p.query, p.selected, p.extended = "", 0, false
}

// dismissPreview closes any open preview without restoring focus to the
// document editor, for sidebar interactions that keep focus in the sidebar.
func (a *App) dismissPreview() {
	a.preview.refocus = false
	a.closePreview(a.now)
}

// closePreview fades the preview out.
func (a *App) closePreview(now time.Time) {
	p := &a.preview
	if p.shown == nil || p.closing {
		return
	}
	p.closing, p.closingAt, p.extended = true, now, false
	if p.shown.kind == previewDoc {
		a.scheduleHeapTrim()
	}
	if p.hover != nil && p.shown.same(*p.hover) {
		p.suppress = place{p.hover.space.ID, p.hover.rel}
	}
	if p.refocus && a.doc != nil {
		a.doc.ed.Focus()
	}
	p.refocus = false
	a.modelChanged()
}

// folderItems are the documents under the folder rel of the space, at any
// depth, most recently changed first (Arc sorts by last visit).
func (a *App) folderItems(sp *space.Space, rel string) []previewItem {
	nodes, _ := a.treeOf(sp)
	n := vault.Find(nodes, rel)
	if n == nil {
		return nil
	}
	var out []previewItem
	var walk func([]*vault.Node)
	walk = func(nodes []*vault.Node) {
		for _, k := range nodes {
			if k.Dir {
				walk(k.Children)
				continue
			}
			it := previewItem{rel: k.Path, title: k.Title(), changed: k.Modified}
			if it.changed.IsZero() {
				if p, err := resolveFile(sp, k.Path); err == nil {
					if info, err := os.Stat(p); err == nil {
						it.changed = info.ModTime()
					}
				}
			}
			out = append(out, it)
		}
	}
	walk(n.Children)
	slices.SortStableFunc(out, func(x, y previewItem) int { return y.changed.Compare(x.changed) })
	return out
}

// thumbOf is the document a thumbnail of rel draws, read again when its
// file changed.
const (
	previewMaxBlocks        = 25
	maxPreviewThumbs        = 8
	previewMaxMarkdownBytes = 64 << 10
)

func (a *App) touchThumb(key string) {
	p := &a.preview
	if idx := slices.Index(p.thumbOrder, key); idx >= 0 {
		p.thumbOrder = slices.Delete(p.thumbOrder, idx, idx+1)
	}
	p.thumbOrder = append(p.thumbOrder, key)
}

func (a *App) dropOpenThumbs(keepKey string) {
	p := &a.preview
	if len(p.thumbs) == 0 {
		return
	}
	removed := false
	for k, th := range p.thumbs {
		if strings.HasPrefix(k, "open/") && k != keepKey {
			if th.doc != nil {
				th.doc.close()
			}
			delete(p.thumbs, k)
			if idx := slices.Index(p.thumbOrder, k); idx >= 0 {
				p.thumbOrder = slices.Delete(p.thumbOrder, idx, idx+1)
			}
			removed = true
		}
	}
	if removed && len(p.thumbs) == 0 {
		p.thumbs = nil
		p.thumbOrder = nil
	}
}

func (a *App) putThumb(key string, th thumb) {
	p := &a.preview
	if p.thumbs == nil {
		p.thumbs = make(map[string]thumb, maxPreviewThumbs)
	}
	if prev, ok := p.thumbs[key]; ok && prev.doc != nil && prev.doc != th.doc {
		prev.doc.close()
	}
	p.thumbs[key] = th
	a.touchThumb(key)
	keepOpen := ""
	if a.doc != nil && a.doc.space != nil {
		keepOpen = "open/" + a.doc.space.ID + "/" + a.doc.rel
	}
	a.dropOpenThumbs(keepOpen)
	evicted := false
	for len(p.thumbs) > maxPreviewThumbs && len(p.thumbOrder) > 0 {
		oldest := p.thumbOrder[0]
		p.thumbOrder = p.thumbOrder[1:]
		if old, ok := p.thumbs[oldest]; ok {
			if old.doc != nil {
				old.doc.close()
			}
			delete(p.thumbs, oldest)
			evicted = true
		}
	}
	if evicted {
		compact := make(map[string]thumb, len(p.thumbs))
		for k, v := range p.thumbs {
			compact[k] = v
		}
		p.thumbs = compact
	}
}

func clonePreviewPrefix(src *model.Document) *model.Document {
	if src == nil {
		return model.New()
	}
	limit := min(len(src.Blocks), previewMaxBlocks)
	out := *src
	out.ImportSource = ""
	out.Blocks = make([]*model.Block, limit)
	for i := 0; i < limit; i++ {
		out.Blocks[i] = src.Blocks[i].Clone()
	}
	return &out
}

// A single long line or code fence can span an entire document. Read one
// byte beyond the budget to detect a cut through a UTF-8 character.
func readPreviewText(sp *space.Space, rel, full string, size int64) (string, error) {
	if !vault.IsMarkdown(rel) || size <= previewMaxMarkdownBytes {
		return readFile(sp, rel)
	}
	f, err := os.Open(full)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var text strings.Builder
	text.Grow(previewMaxMarkdownBytes + 1)
	_, err = io.Copy(&text, io.LimitReader(f, previewMaxMarkdownBytes+1))
	return text.String(), err
}

func truncateMarkdownForPreview(text string) string {
	const maxLines = 220
	if len(text) <= 8192 {
		return text
	}
	originalLen := len(text)
	if len(text) > previewMaxMarkdownBytes {
		end := previewMaxMarkdownBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	inFence := false
	lines := 0
	for i := 0; i < len(text); {
		nl := strings.IndexByte(text[i:], '\n')
		end := len(text)
		if nl >= 0 {
			end = i + nl + 1
		}
		line := strings.TrimSpace(text[i:end])
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
		}
		lines++
		i = end
		if lines >= maxLines && !inFence {
			text = text[:i]
			break
		}
	}
	if len(text) < originalLen {
		// Runs can point into the parser's input even without ImportSource.
		return strings.Clone(text)
	}
	return text
}

func (a *App) treeModTime(sp *space.Space, rel string) (time.Time, bool) {
	if sp == nil || sp.IsExternal() {
		return time.Time{}, false
	}
	if sp == a.state.ActiveSpace() && len(a.tree) > 0 {
		if n := vault.Find(a.tree, rel); n != nil && !n.Modified.IsZero() {
			return n.Modified, true
		}
	} else if pt, ok := a.pageTrees[sp.ID]; ok {
		if n := vault.Find(pt.nodes, rel); n != nil && !n.Modified.IsZero() {
			return n.Modified, true
		}
	}
	return time.Time{}, false
}

func (a *App) fileModTime(sp *space.Space, rel string) time.Time {
	if mod, ok := a.treeModTime(sp, rel); ok {
		return mod
	}
	if full, err := resolveFile(sp, rel); err == nil {
		if info, err := os.Stat(full); err == nil {
			return info.ModTime()
		}
	}
	return time.Time{}
}

func (a *App) thumbOf(sp *space.Space, rel string) *document {
	p := &a.preview
	alreadyShown := p.shown != nil && !p.closing && p.shown.kind == previewDoc && p.shown.space == sp && p.shown.rel == rel
	if a.doc != nil && a.doc.space == sp && a.doc.rel == rel {
		key := "open/" + sp.ID + "/" + rel
		mod := p.shownMod
		if !alreadyShown || mod.IsZero() {
			mod = a.fileModTime(sp, rel)
			p.shownMod = mod
		}
		if a.doc.isPDF() || a.doc.isBook() || a.doc.isMDZ() || a.doc.isDatabase() {
			return a.doc
		}
		if a.doc.isWhiteboard() {
			rev := a.doc.board.Revision()
			if th, ok := p.thumbs[key]; ok && th.rev == rev {
				a.touchThumb(key)
				if !th.changed.IsZero() {
					p.shownMod = th.changed
				}
				return th.doc
			}
			d := &document{space: sp, rel: rel, board: editor.NewBoard(a.doc.board.SceneSnapshot()), loadErr: a.doc.loadErr}
			a.putThumb(key, thumb{doc: d, changed: mod, rev: rev})
			return d
		}
		// The open one, as edited, in an editor of its own: one editor
		// takes one place in a frame. Only the top blocks can fit in the
		// 150 DIP thumbnail card, so long documents skip cloning the rest.
		rev := a.doc.ed.Revision() ^ (a.doc.sourceVersion << 32)
		if th, ok := p.thumbs[key]; ok && th.rev == rev {
			a.touchThumb(key)
			if !th.changed.IsZero() {
				p.shownMod = th.changed
			}
			return th.doc
		}
		var cloned *model.Document
		if a.doc.sourceHasPendingEdits() {
			cloned = clonePreviewPrefix(editor.ImportMarkdown(truncateMarkdownForPreview(a.doc.preview)))
		} else {
			cloned = clonePreviewPrefix(a.doc.ed.Committed())
		}
		d := &document{space: sp, rel: rel, ed: editor.FromOwnedDocument(cloned)}
		a.putThumb(key, thumb{doc: d, changed: mod, rev: rev})
		return d
	}
	key := sp.ID + "/" + rel
	if alreadyShown {
		if th, ok := p.thumbs[key]; ok {
			if mod, hasTree := a.treeModTime(sp, rel); !hasTree || th.changed.Equal(mod) {
				a.touchThumb(key)
				p.shownMod = th.changed
				return th.doc
			}
		}
	}
	full, err := resolveFile(sp, rel)
	if err != nil {
		return nil
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil
	}
	p.shownMod = info.ModTime()
	if th, ok := p.thumbs[key]; ok && th.changed.Equal(info.ModTime()) {
		a.touchThumb(key)
		return th.doc
	}
	if vault.IsPDF(rel) {
		d := openPDFDocument(sp, rel, "")
		a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
		return d
	}
	if vault.IsBook(rel) {
		d := openBookDocument(sp, rel, "")
		a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
		return d
	}
	if vault.IsMDZ(rel) {
		d := openMDZDocument(sp, rel, "")
		a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
		return d
	}
	text, err := readPreviewText(sp, rel, full, info.Size())
	if err != nil {
		return nil
	}
	if vault.IsDatabase(rel) {
		db, loadErr := database.DecodeDatabaseMarkdown(text)
		var d *document
		if loadErr != nil {
			d = &document{space: sp, rel: rel, loadErr: loadErr}
		} else {
			store := database.NewStore("", rel, db)
			d = &document{space: sp, rel: rel, dbView: dbview.NewState(store)}
		}
		a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
		return d
	}
	if vault.IsWhiteboard(rel) {
		scene, loadErr := whiteboard.Decode(text)
		d := &document{space: sp, rel: rel, board: editor.NewBoard(scene), loadErr: loadErr}
		a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
		return d
	}
	var doc *model.Document
	var loadErr error
	if strings.EqualFold(path.Ext(rel), ".arcmd") {
		doc, loadErr = model.Decode(text)
		if loadErr != nil {
			doc = model.New()
		}
	} else {
		doc = editor.ImportMarkdown(truncateMarkdownForPreview(text))
	}
	doc.ImportSource = ""
	if len(doc.Blocks) > previewMaxBlocks {
		// A subslice still owns every block in the original backing array.
		doc.Blocks = slices.Clone(doc.Blocks[:previewMaxBlocks])
	}
	d := &document{space: sp, rel: rel, ed: editor.FromOwnedDocument(doc), loadErr: loadErr}
	a.putThumb(key, thumb{doc: d, changed: info.ModTime()})
	return d
}

// previewHeight is the card's height: the search field, a hairline and a
// row of 45 for each document, six and more stopping at 320 and
// scrolling; a thumbnail's card holds it and a line under it.
func (a *App) previewHeight() float32 {
	p := &a.preview
	if p.shown != nil && p.shown.kind == previewDoc {
		return 8 + previewThumbH + previewRowPitch + 4
	}
	return min(previewSearchH+1+previewListInset+float32(max(len(p.items), 1))*previewRowPitch, previewMaxH)
}

// previewRect is where the card goes: right of the sidebar, centered on the
// row, kept 18 DIPs inside the window.
func (a *App) previewRect() ui.Rect {
	c := ui.Current()
	p := &a.preview

	wh := c.Size().Peek().Height
	h := a.previewHeight()
	r := p.shown.anchor
	x := r.X + r.W + rowInset + previewGap
	y := r.Y + r.H/2 - h/2
	y = max(min(y, wh-previewWindowGap-h), previewWindowGap)
	return ui.Rect{X: x, Y: y, W: previewW, H: h}
}

// previewCard draws the card, fading and growing in, fading out.
func (a *App) previewCard() {
	c := ui.Current()
	p := &a.preview
	r := a.previewRect()
	p.col = previewColors(ui.Untrack(func() *ui.Theme { return c.Theme() }), a.look)
	col := p.col
	ui.Overlay(func() {
		card := ui.Column().Key("preview").Style(s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Radius(previewCorner), s.Background(col.fill), s.Shadow(s.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: col.shadow}), s.Overflow(s.Clip)).Style(s.Width(r.W), s.Height(r.H)).
			Style(s.Origin(0, 0.5))
		card.OnHover(func(in bool) { p.overCard = in; a.modelChanged() })
		ui.OnCleanup(func() { p.overCard = false })
		card.Style(s.Enter(s.Scale(previewStartScale), s.Opacity(0)),
			s.Opacity(func() float32 { a.watchModel(); return b2f(!p.closing) }),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: previewFadeIn, Ease: ui.EaseOut}, Pose: true, Opacity: true}))
		card.Draw(func(pt *ui.Painter, b ui.Rect) {
			// Two half-DIP rims: an outline, a faint light line inside.
			pt.Border(ui.Rect{X: b.X + 0.25, Y: b.Y + 0.25, W: b.W - 0.5, H: b.H - 0.5}, col.outline, 0.5, previewCorner-0.25)
			pt.Border(ui.Rect{X: b.X + 0.75, Y: b.Y + 0.75, W: b.W - 1.5, H: b.H - 1.5}, col.rim, 0.5, previewCorner-0.75)
		})
		card.Children(func() {
			if p.shown.kind == previewFolder {
				a.folderPreview()
			} else {
				a.docPreview()
			}
		})
	})
}

// folderPreview is the folder's card: the search field, a hairline, and
// the documents.
func (a *App) folderPreview() {
	c := ui.Current()
	p := &a.preview
	t := p.shown
	shownItems := ui.NewMemoFunc(func() []previewItem {
		a.watchModel()
		words := strings.Fields(strings.ToLower(p.query))
		var shown []previewItem
		for _, it := range p.items {
			hay := strings.ToLower(it.title + " " + it.rel)
			ok := true
			for _, w := range words {
				if !pinyin.ContainsToken(hay, w) {
					ok = false
					break
				}
			}
			if ok {
				shown = append(shown, it)
			}
		}
		return shown
	}, slices.Equal)
	ui.Watch(func() int { return len(shownItems.Get()) }, func(n, _ int) { p.selected = min(max(p.selected, 0), max(n-1, 0)) })
	ui.Row().Key("search").Style(s.Height(previewSearchH), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(previewIconCenter - 7))
		ui.Icon(iconSearch).Style(s.FontSize(13), s.TextColor(p.col.muted))
		ui.Box().Style(s.Width(previewTextX - previewIconCenter - 7))
		in := a.textInput(&p.query).Placeholder(i18n.T("搜索 ") + path.Base(t.rel) + "…")
		in.Style(s.Grow(1), s.MinWidth(0), s.Height(24), s.Padding(0), s.TextColor(p.col.title), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.FontSize(13)).Label(i18n.T("搜索文件夹"))

		if !p.closing {
			in.AutoFocus()
		}
		in.OnChange(func() { p.extended, p.selected = true, 0; a.modelChanged() })
		in.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				p.extended, p.selected = true, min(p.selected+1, max(0, len(shownItems.Get())-1))
			case ui.KeyUp:
				p.extended, p.selected = true, max(p.selected-1, 0)
			case ui.KeyEscape:
				a.closePreview(c.Now())
			default:
				return false
			}
			a.modelChanged()
			return true
		})
		in.OnSubmit(func() {
			shown := shownItems.Get()
			if p.selected >= 0 && p.selected < len(shown) {
				a.pickPreview(shown[p.selected].rel)
			}
		})
		ui.Box().Style(s.Width(12))
	})
	ui.Box().Style(s.Height(1), s.Background(p.col.hairline))
	ui.Dynamic(func() {
		shown := shownItems.Get()
		if len(shown) == 0 {
			ui.Text(i18n.T("没有符合搜索的文档 🤔")).Style(s.FontSize(13), s.TextColor(p.col.muted), s.MaxWidth(192), s.TextAlign(s.Center), s.AlignSelf(s.Center), s.Margin(24, 0, 0, 0))
			return
		}
		list := ui.ScrollView().Key("preview-rows").Style(s.Grow(1), s.MinHeight(0), s.Padding(previewListInset, 0, previewListInset, 0))
		now := c.Now()
		list.Children(func() {
			for i, it := range shown {
				row := ui.Row().Key("item:"+it.rel).Style(s.Height(previewRowPitch), s.NoShrink(true), s.Padding(0, previewSideInset, 0, previewSideInset), s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Label(it.title)
				hover := hoverState(row)
				row.Children(func() {
					fill := ui.Row().Style(s.Grow(1), s.Height(previewRowFill), s.Radius(previewRowCorner), s.Align(s.Center), s.AlignSelf(s.Start))
					fill.Style(s.Background(func() s.Color {
						a.watchModel()
						if i == p.selected || hover.Get() {
							return p.col.row
						}
						return s.Transparent
					}))
					fill.Children(func() {
						ui.Box().Style(s.Width(previewIconCenter - previewSideInset - 8))
						fileIcon(it.rel, it.title, 16)
						ui.Box().Style(s.Width(previewTextX - previewIconCenter - 8))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.PaddingEnd(10)).Children(func() {
							ui.Text(docName(it.title)).Style(s.FontSize(13), s.TextColor(p.col.title), s.SingleLine(true))
							ui.Text(i18n.T("修改于")+ago(it.changed, now)).Style(s.FontSize(11), s.TextColor(p.col.muted), s.NoWrap(true))
						})
					})
				})
				if i == p.selected {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
				a.contextMenu(row, func(m *editor.PopupMenu) {
					p.extended = true
					menuItem(m, iconFile, i18n.T("打开")).OnClick(func() {
						a.pickPreview(it.rel)
					})
					menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
						a.revealIn(t.space, it.rel)
					})
				})
				row.OnClick(func() {
					a.pickPreview(it.rel)
				})
			}
		})
	})
}

// pickPreview opens a document of the folder's preview, closing it.
func (a *App) pickPreview(rel string) {
	c := ui.Current()
	sp := a.preview.shown.space
	a.preview.refocus = false
	a.closePreview(c.Now())
	if sp == a.state.ActiveSpace() {
		a.open(rel)
	} else {
		a.openIn(sp, rel)
	}
	if a.doc != nil {
		if a.doc.isPDF() {
			a.doc.pdf.Focus()
		} else if a.doc.isBook() {
			a.doc.book.Focus()
		} else if a.doc.isMDZ() {
			a.doc.mdz.focusPage()
		} else if a.doc.isWhiteboard() {
			a.doc.board.Focus()
		} else if a.doc.isDatabase() {
			a.doc.dbView.Focus()
		} else {
			a.doc.ed.Focus()
		}
	}
}

// docPreview is a document's card: its thumbnail on the paper, its name
// and when it changed.
func (a *App) docPreview() {
	c := ui.Current()
	p := &a.preview
	t := p.shown
	d := a.thumbOf(t.space, t.rel)
	if d == nil {
		return
	}
	const thumbW = previewW - 16
	scale := float32(thumbW) / previewThumbW
	dt := documentTheme(a.paperDark)
	paper := ui.Box().Key("paper").Style(s.Width(thumbW), s.Height(previewThumbH)).Style(s.Margin(8, 8, 0, 8), s.Radius(6), s.Background(dt.Background), s.Overflow(s.Clip))
	if dt.Dark {
		// Dark paper on a dark card needs an edge to read as a page.
		paper.Style(s.BorderWidth(1), s.BorderColor(dt.Border))
	}
	if d.isWhiteboard() {
		pg := pageStyle(a.paperDark)
		paper.Style(s.Background(pg.Whiteboard.Canvas))
		paper.Draw(func(pt *ui.Painter, r ui.Rect) {
			if d.board != nil && d.board.Scene != nil {
				editor.PaintSceneFit(pt, r, d.board.Scene, pg.Whiteboard, dt, 10)
			}
		})
	} else if d.isDatabase() {
		paper.Children(func() {
			db := d.dbView.Store.Database()
			res := d.dbView.Store.Query(db.ActiveView, database.QueryOptions{})
			ui.Column().Key("db-preview").Style(s.Grow(1), s.Padding(12), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconDatabase).Style(s.FontSize(15), s.TextColor(dt.Accent))
					ui.Text(db.Title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(dt.Text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Padding(2, 6), s.Radius(4), s.Background(dt.Text.Alpha(0.06))).Children(func() {
						ui.Textf(i18n.T("%d 个视图"), len(db.Views)).Style(s.FontSize(10.5), s.TextColor(dt.TextMuted))
					})
					ui.Box().Style(s.Padding(2, 6), s.Radius(4), s.Background(dt.Text.Alpha(0.06))).Children(func() {
						ui.Textf(i18n.T("%d 条记录"), res.TotalCount).Style(s.FontSize(10.5), s.TextColor(dt.TextMuted))
					})
				})
				ui.Box().Style(s.Height(1), s.Width(s.Percent(100)), s.Background(dt.Border))
				maxRows := min(4, len(res.Rows))
				for i := 0; i < maxRows; i++ {
					rec := res.Rows[i]
					rowTitle := rec.Title
					if rowTitle == "" {
						rowTitle = vault.Title(rec.Path)
					}
					ui.Row().Key(fmt.Sprintf("p-row-%d", i)).Style(s.Height(18), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Box().Style(s.Width(5), s.Height(5)).Style(s.Radius(2.5), s.Background(dt.Accent.Alpha(0.65)))
						ui.Text(rowTitle).Style(s.FontSize(11), s.TextColor(dt.Text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})
	} else if d.isPDF() {
		paper.Style(s.Background(dt.Background.Mix(dt.Text, 0.04)))
		paper.Draw(func(pt *ui.Painter, r ui.Rect) {
			if d.pdf == nil || d.pdf.Doc == nil || d.pdf.PageCount() == 0 {
				return
			}
			info := d.pdf.Doc.PageInfo(0)
			aspect := float32(info.Aspect())
			pad := float32(6)
			availW, availH := max(20, r.W-2*pad), max(20, r.H-2*pad)
			pw, ph := availW, availW/aspect
			if ph > availH {
				ph = availH
				pw = ph * aspect
			}
			dst := ui.Rect{X: r.X + (r.W-pw)/2, Y: r.Y + (r.H-ph)/2, W: pw, H: ph}
			pt.Fill(dst, s.RGB(255, 255, 255), 3)
			if bmp := d.pdf.PreviewBitmap(0); bmp != nil {
				pt.Clip(dst, 3, func() {
					pt.Image(bmp, dst, ui.Contain)
				})
			}
			pt.Border(dst, s.RGBA(0, 0, 0, 0.10), 1, 3)
		})
	} else if d.isMDZ() {
		paper.Draw(func(pt *ui.Painter, r ui.Rect) {
			if d.mdz == nil || d.mdz.archive == nil {
				return
			}
			d.mdz.ensurePreview()
			title := d.mdz.previewTitle
			if title == "" {
				title = docName(d.title())
			}
			paintExcerptPreview(pt, r, dt, d.mdz.previewCover, "MDZ", title, d.mdz.previewExcerpt)
		})
	} else if d.isBook() {
		paper.Draw(func(pt *ui.Painter, r ui.Rect) {
			if d.book == nil || d.book.Doc == nil || d.book.ChapterCount() == 0 {
				return
			}
			var cover *ui.Bitmap
			tag := "HTML"
			if d.book.IsEPUB() {
				tag = "EPUB"
				cover = d.book.CoverBitmap()
			}
			title := d.book.Doc.Title()
			if title == "" {
				title = docName(d.title())
			}
			_, paras := d.book.Doc.ChapterPreview(d.book.CurrentChapter, 3)
			paintExcerptPreview(pt, r, dt, cover, tag, title, strings.Join(paras, "\n"))
		})
	} else {
		paper.Children(func() {
			page := ui.Themed(dt).Key("thumb:"+t.space.ID+"/"+t.rel).Style(s.Position(s.Absolute), s.Left(0), s.Top(0)).
				Style(s.Width(previewThumbW), s.Height(previewThumbH/scale)).Style(s.Origin(0, 0)).Style(s.Scale(scale)).Disabled(true)
			page.Children(func() {
				editor.View(d.ed, editor.Options{
					Width:               previewThumbW,
					Theme:               dt,
					Page:                pageStyle(a.paperDark),
					LoadImage:           d.thumbImageResource,
					ProbeImage:          func(url string) editor.ImageResource { return a.probeImageResourceFor(d, url) },
					StaticPreviewHeight: previewThumbH / scale,
					LoadNoteSection:     func(ref string) (editor.NoteSection, error) { return a.loadNoteSectionFor(d, ref) },
				})
			})
		})
	}
	title := vault.Title(t.rel)
	ui.Row().Key("thumb-meta").Style(s.Height(previewRowPitch), s.Padding(0, previewSideInset, 0, previewSideInset), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(previewIconCenter - previewSideInset - 8))
		fileIcon(t.rel, title, 16)
		ui.Box().Style(s.Width(previewTextX - previewIconCenter - 8))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.PaddingEnd(10)).Children(func() {
			ui.Text(docName(title)).Style(s.FontSize(13), s.TextColor(p.col.title), s.SingleLine(true))
			where := t.space.Name
			if dir := parentDir(t.rel); dir != "" {
				where += " / " + dir
			}
			changed := p.shownMod
			if th, ok := p.thumbs[t.space.ID+"/"+t.rel]; ok && !th.changed.IsZero() {
				changed = th.changed
			} else if th, ok := p.thumbs["open/"+t.space.ID+"/"+t.rel]; ok && !th.changed.IsZero() {
				changed = th.changed
			}
			if !changed.IsZero() {
				where += i18n.T(" · 修改于") + ago(changed, c.Now())
			}
			ui.Text(where).Style(s.FontSize(11), s.TextColor(p.col.muted), s.SingleLine(true))
		})
	})
}

// paintExcerptPreview draws a thumbnail card for HTML, EPUB and MDZ documents
// strictly clipped inside the paper rect, with a bottom fade when the excerpt
// exceeds the card height so text never bleeds over the footer row.
func paintExcerptPreview(pt *ui.Painter, r ui.Rect, dt *ui.Theme, cover *ui.Bitmap, tag, title, excerpt string) {
	inner, rad := r, float32(6)
	if dt.Dark {
		inner = ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}
		rad = 5
	}
	pt.Clip(inner, rad, func() {
		pad := float32(12)
		x, y, w := r.X+pad, r.Y+pad, max(20, r.W-2*pad)
		if cover != nil {
			covW, covH := float32(46), float32(66)
			cov := ui.Rect{X: x, Y: y, W: covW, H: covH}
			pt.Clip(cov, 3, func() { pt.Image(cover, cov, ui.Cover) })
			pt.Border(cov, dt.Border, 1, 3)
			x += covW + 10
			w = max(20, w-covW-10)
		}
		heading := tag
		if title != "" {
			heading = tag + " · " + title
		}
		head := textlayout.ShapeText(heading, s.Of(s.Font("system-ui"), s.FontSize(11), s.FontWeight(600)), w)
		_, hh := head.Size()
		head.Draw(pt, x, y, dt.Text)
		y += hh + 6
		bottom := y
		if excerpt != "" {
			body := textlayout.ShapeText(excerpt, s.Of(s.Font("system-ui"), s.FontSize(9.5), s.LineHeight(1.45)), w)
			_, bh := body.Size()
			body.Draw(pt, x, y, dt.TextMuted)
			bottom = y + bh
		}
		if bottom > r.Y+r.H-pad {
			fadeH := min(float32(28), r.H*0.35)
			fade := ui.Rect{X: inner.X, Y: inner.Y + inner.H - fadeH, W: inner.W, H: fadeH}
			pt.FillGradient(fade, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: dt.Background.Alpha(0), At: 0},
					{Color: dt.Background, At: 0.78},
					{Color: dt.Background, At: 1},
				},
			}, 0)
		}
	})
}

// ago is how long ago t was, as Arc words it: "刚刚", "3 小时前".
func ago(t, now time.Time) string {
	if t.IsZero() {
		return i18n.T("未知时间")
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return i18n.T("刚刚")
	case d < time.Hour:
		return fmt.Sprintf(i18n.T(" %d 分钟前"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 小时前"), int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 天前"), int(d.Hours()/24))
	case d < 30*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 周前"), int(d.Hours()/24/7))
	case d < 365*24*time.Hour:
		return fmt.Sprintf(i18n.T(" %d 个月前"), int(d.Hours()/24/30))
	}
	return fmt.Sprintf(i18n.T(" %d 年前"), int(d.Hours()/24/365))
}
