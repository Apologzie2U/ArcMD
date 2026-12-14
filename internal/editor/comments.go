package editor

import (
	"slices"
	"sort"
	"strconv"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CommentSpan describes a visible comment highlight range inside a single leaf block.
type CommentSpan struct {
	ThreadID string
	BlockID  string
	Start    int // Leaf-local UTF-16 start offset (inclusive)
	End      int // Leaf-local UTF-16 end offset (exclusive)
	Resolved bool
	Active   bool
	Hover    bool
	Draft    bool
}

// CommentSelection captures a single-leaf selection snapshot at the moment
// the user triggers comment creation.
type CommentSelection struct {
	BlockID     string
	Start       int // Leaf-local UTF-16 start offset
	End         int // Leaf-local UTF-16 end offset
	GlobalStart int
	GlobalEnd   int
	Quote       string
	AnchorRect  ui.Rect
}

type commentBadgeHit struct {
	blockID string
	count   int
	active  bool
	rect    ui.Rect // Local editor surface coordinates
}

// CanCommentSelection reports whether the active selection can be anchored to
// a new comment (non-empty, single-leaf, not mid-IME or cross-cell).
func (e *Editor) CanCommentSelection() bool {
	_, ok := e.CommentSelectionSnapshot()
	return ok
}

// CommentSelectionSnapshot returns a snapshot of the current selection if it is
// valid for creating a single-leaf comment.
func (e *Editor) CommentSelectionSnapshot() (CommentSelection, bool) {
	if e == nil || e.Engine == nil || e.Doc == nil || e.Composing() || e.dragging {
		return CommentSelection{}, false
	}
	if _, _, across := e.cellRange(); across {
		return CommentSelection{}, false
	}
	if len(e.blocks.ids) > 0 {
		return CommentSelection{}, false
	}
	sel := e.Selection().Range
	a, z := min(sel.Start, sel.End), max(sel.Start, sel.End)
	if a >= z {
		return CommentSelection{}, false
	}
	first := e.Engine.LeafAt(a)
	if first.Block == nil || a < first.Start || z > first.End {
		return CommentSelection{}, false
	}
	anchorRect, _ := e.CommentAnchorRect(first.Block.ID, a-first.Start, z-first.Start)
	return CommentSelection{
		BlockID:     first.Block.ID,
		Start:       a - first.Start,
		End:         z - first.Start,
		GlobalStart: a,
		GlobalEnd:   z,
		Quote:       e.slice(a, z),
		AnchorRect:  anchorRect,
	}, true
}

// TriggerCommentSelection snapshots the current selection and invokes
// Options.OnCommentSelection when valid.
func (e *Editor) TriggerCommentSelection() bool {
	if e.onCommentSelection == nil {
		return false
	}
	snap, ok := e.CommentSelectionSnapshot()
	if !ok {
		return false
	}
	e.onCommentSelection(snap)
	return true
}

// CommentAnchorRect returns the window-space bounding rectangle covering the
// local UTF-16 range [start, end) inside blockID.
func (e *Editor) CommentAnchorRect(blockID string, start, end int) (ui.Rect, bool) {
	if e == nil || e.Engine == nil || blockID == "" {
		return ui.Rect{}, false
	}
	leaf, ok := e.Engine.LeafByID(blockID)
	if !ok {
		return ui.Rect{}, false
	}
	spanLen := max(0, leaf.End-leaf.Start)
	s0 := leaf.Start + max(0, min(start, spanLen))
	s1 := leaf.Start + max(s0-leaf.Start, min(end, spanLen))
	first, _, ok := e.BoundsForRange(ui.TextInputRange{Start: s0, End: s0})
	if !ok {
		return ui.Rect{}, false
	}
	rect := first
	if last, _, ok2 := e.BoundsForRange(ui.TextInputRange{Start: s1, End: s1}); ok2 {
		if last.Y == first.Y {
			x0 := min(first.X, last.X)
			x1 := max(first.X, last.X)
			rect = ui.Rect{X: x0, Y: first.Y, W: max(12, x1-x0), H: first.H}
		} else {
			y0 := min(first.Y, last.Y)
			y1 := max(first.Y+first.H, last.Y+last.H)
			rect = ui.Rect{X: first.X, Y: y0, W: max(24, e.width-e.padding-e.rightPadding), H: max(first.H, y1-y0)}
		}
	}
	if e.mount != nil && e.mount.surface.Valid() {
		sb := e.surfaceBounds(e.mount.surface)
		rect.X += sb.X
		rect.Y += sb.Y
	}
	return rect, true
}

// ScrollToComment unfolds any collapsed ancestors hiding blockID, scrolls the
// target range into view, and flashes the block briefly.
func (e *Editor) ScrollToComment(blockID string, start, end int) bool {
	if e == nil || e.Engine == nil || blockID == "" {
		return false
	}
	e.Engine.Reveal(blockID)
	leaf, ok := e.Engine.LeafByID(blockID)
	if !ok {
		return false
	}
	var frac float32
	if total := leaf.End - leaf.Start; total > 0 && start > 0 {
		frac = min(1, max(0, float32(start)/float32(total)))
	}
	e.LocateBlock(blockID, frac, true)
	return true
}

func (e *Editor) commentSpansForBlock(blockID string) []CommentSpan {
	if len(e.comments) == 0 || blockID == "" {
		return nil
	}
	var out []CommentSpan
	for _, c := range e.comments {
		if c.BlockID == blockID && c.End > c.Start {
			out = append(out, c)
		}
	}
	return out
}

func (e *Editor) commentSegmentColors(spans []CommentSpan, segStart, segEnd int) (fill, underline mygostyle.Color, underlineH float32, covered bool) {
	var openCount int
	var hasActive, hasHover, hasDraft, hasOpen, hasResolved bool
	for _, sp := range spans {
		if sp.Start <= segStart && segEnd <= sp.End {
			covered = true
			if sp.Draft {
				hasDraft = true
				continue
			}
			if sp.Active {
				hasActive = true
			}
			if sp.Hover || (e.commentHoverID != "" && sp.ThreadID == e.commentHoverID) {
				hasHover = true
			}
			if sp.Resolved {
				hasResolved = true
			} else {
				hasOpen = true
				openCount++
			}
		}
	}
	if !covered {
		return mygostyle.Color{}, mygostyle.Color{}, 0, false
	}
	cs := e.page.Comment
	switch {
	case hasDraft:
		return cs.DraftFill, cs.DraftUnderline, 2, true
	case hasOpen:
		overlapping := openCount > 1
		if hasActive || hasHover {
			f := cs.ActiveFill
			if overlapping && cs.OverlapActive.A > 0 {
				f = cs.OverlapActive
			}
			return f, cs.ActiveUnderline, 2, true
		}
		f := cs.Fill
		if overlapping && cs.OverlapFill.A > 0 {
			f = cs.OverlapFill
		}
		return f, cs.Underline, 2, true
	case hasResolved:
		f := cs.ResolvedFill
		u := cs.ResolvedLine
		if hasActive || hasHover {
			f = scaleColorAlpha(f, 1.8)
			u = scaleColorAlpha(u, 1.8)
		}
		return f, u, 1, true
	}
	return mygostyle.Color{}, mygostyle.Color{}, 0, false
}

// paintRowComments renders Plate-style inline comment highlights and crisp
// 2px bottom underlines for a single text row inside its active clip.
func (e *Editor) paintRowComments(p *ui.Painter, bounds ui.Rect, r row, dx, dy, scrollX, scrollY float32) {
	if len(e.comments) == 0 || r.layout == nil || r.leaf.Block == nil {
		return
	}
	spans := e.commentSpansForBlock(r.leaf.Block.ID)
	if len(spans) == 0 {
		return
	}
	leafLen := document.Len(r.leaf.Block.Text())
	pts := make([]int, 0, len(spans)*2)
	clamped := make([]CommentSpan, 0, len(spans))
	for _, sp := range spans {
		s0 := max(0, min(sp.Start, leafLen))
		s1 := max(s0, min(sp.End, leafLen))
		if s0 >= s1 {
			continue
		}
		sp.Start, sp.End = s0, s1
		clamped = append(clamped, sp)
		pts = append(pts, s0, s1)
	}
	if len(pts) < 2 {
		return
	}
	slices.Sort(pts)
	pts = slices.Compact(pts)
	for i := 0; i+1 < len(pts); i++ {
		seg0, seg1 := pts[i], pts[i+1]
		if seg0 >= seg1 {
			continue
		}
		fill, underline, uh, ok := e.commentSegmentColors(clamped, seg0, seg1)
		if !ok {
			continue
		}
		for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: seg0, End: seg1}) {
			rect.X += bounds.X + r.x + dx - scrollX
			rect.Y += bounds.Y + r.y + dy - scrollY
			p.Fill(rect, fill, 2)
			if uh > 0 && underline.A > 0 {
				p.Fill(ui.Rect{X: rect.X, Y: rect.Y + rect.H - uh, W: rect.W, H: uh}, underline, 0)
			}
		}
	}
}

// paintCommentBadges renders Plate BlockDiscussion-style compact comment count
// pills in the right margin of blocks that carry visible comment threads.
func (e *Editor) paintCommentBadges(p *ui.Painter, bounds ui.Rect) {
	e.commentBadges = e.commentBadges[:0]
	if len(e.comments) == 0 || e.printing {
		return
	}
	type blockAgg struct {
		threads map[string]struct{}
		active  bool
		firstY  float32
		hasRow  bool
	}
	aggs := make(map[string]*blockAgg)
	var order []string

	blockToOwner := make(map[string]string)
	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.leaf.Block != nil {
			owner := r.leaf.Owner
			if owner == "" {
				owner = r.leaf.Block.ID
			}
			blockToOwner[r.leaf.Block.ID] = owner
		}
	}

	for _, sp := range e.comments {
		if sp.Draft || sp.ThreadID == "" || sp.End <= sp.Start {
			continue
		}
		owner, ok := blockToOwner[sp.BlockID]
		if !ok {
			continue
		}
		ag, exists := aggs[owner]
		if !exists {
			ag = &blockAgg{threads: make(map[string]struct{})}
			aggs[owner] = ag
			order = append(order, owner)
		}
		ag.threads[sp.ThreadID] = struct{}{}
		if sp.Active {
			ag.active = true
		}
	}
	if len(order) == 0 {
		return
	}

	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.leaf.Block == nil || r.layout == nil {
			continue
		}
		if r.rect.Y+r.rect.H < e.Scroll.Y() || r.rect.Y > e.Scroll.Y()+e.viewport+40 {
			continue
		}
		owner := r.leaf.Owner
		if owner == "" {
			owner = r.leaf.Block.ID
		}
		ag, ok := aggs[owner]
		if !ok || ag.hasRow {
			continue
		}
		_, dy := e.visualOffset(r)
		ag.firstY = r.rect.Y + dy + 2
		ag.hasRow = true
	}

	z := e.zoomFactor()
	cs := e.page.Comment
	badgeH := 22 * z
	iconS := 12 * z
	padX := 6 * z
	gap := 3.5 * z
	contentRight := e.width - e.rightPadding

	for _, owner := range order {
		ag := aggs[owner]
		if !ag.hasRow {
			continue
		}
		count := len(ag.threads)
		label := strconv.Itoa(count)
		tl := e.cachedTextLayout(label, textlayout.Font{Family: "system-ui", Size: 11 * z, Weight: 600})
		tw, th := tl.Size()
		badgeW := padX*2 + iconS + gap + tw

		localX := contentRight + 10
		if _, marked := e.bookmarks.marks[owner]; marked && contentRight+34+badgeW <= e.width-8 {
			localX = contentRight + 34
		}
		if localX+badgeW > e.width-8 {
			localX = max(e.padding, e.width-badgeW-8)
		}
		localY := ag.firstY

		hitRect := ui.Rect{X: localX, Y: localY, W: badgeW, H: badgeH}
		e.commentBadges = append(e.commentBadges, commentBadgeHit{
			blockID: owner,
			count:   count,
			active:  ag.active,
			rect:    hitRect,
		})

		hovered := e.commentHoverBadge == owner
		bg := cs.BadgeFill
		ink := cs.BadgeInk
		if ag.active {
			bg = cs.BadgeActive
			ink = cs.BadgeActiveInk
		} else if hovered {
			bg = cs.BadgeHover
		}

		drawRect := ui.Rect{X: bounds.X + hitRect.X, Y: bounds.Y + hitRect.Y, W: hitRect.W, H: hitRect.H}
		p.Fill(drawRect, bg, 6*z)
		ix := drawRect.X + padX
		p.Icon(iconMessageSquareText, ui.Rect{X: ix, Y: drawRect.Y + (drawRect.H-iconS)/2, W: iconS, H: iconS}, ink)
		tl.Draw(p, ix+iconS+gap, drawRect.Y+(drawRect.H-th)/2, ink)
	}
}

func (e *Editor) commentBadgeAt(x, y float32) (string, ui.Rect, bool) {
	for _, b := range e.commentBadges {
		if x >= b.rect.X && x <= b.rect.X+b.rect.W && y >= b.rect.Y && y <= b.rect.Y+b.rect.H {
			r := b.rect
			if e.mount != nil && e.mount.surface.Valid() {
				sb := e.surfaceBounds(e.mount.surface)
				r.X += sb.X
				r.Y += sb.Y
			}
			return b.blockID, r, true
		}
	}
	return "", ui.Rect{}, false
}

// commentAtPoint returns the highest-priority visible comment thread ID under
// local editor surface coordinates (x, y), plus its window anchor rect.
func (e *Editor) commentAtPoint(x, y float32) (string, ui.Rect) {
	if len(e.comments) == 0 {
		return "", ui.Rect{}
	}
	var bestID string
	var bestSpan CommentSpan
	bestPri := -1
	bestLen := 1 << 30
	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.layout == nil {
			continue
		}
		spans := e.commentSpansForBlock(r.leaf.Block.ID)
		if len(spans) == 0 {
			continue
		}
		leafLen := document.Len(r.leaf.Block.Text())
		dx, dy := e.visualOffset(r)
		_, _, _, _, scrollX, noWrap := e.codeScrollFor(r)
		_, _, _, _, scrollY, compact := e.codeVScrollFor(r)
		sx, sy := float32(0), float32(0)
		if noWrap {
			sx = scrollX
		}
		if compact {
			sy = scrollY
		}
		for _, sp := range spans {
			if sp.Draft {
				continue
			}
			s0 := max(0, min(sp.Start, leafLen))
			s1 := max(s0, min(sp.End, leafLen))
			if s0 >= s1 {
				continue
			}
			for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: s0, End: s1}) {
				rect.X += r.x + dx - sx
				rect.Y += r.y + dy - sy
				if x >= rect.X && x <= rect.X+rect.W && y >= rect.Y && y <= rect.Y+rect.H {
					pri := 2
					if sp.Active {
						pri = 3
					} else if sp.Resolved {
						pri = 1
					}
					spanLen := s1 - s0
					if pri > bestPri || (pri == bestPri && spanLen < bestLen) {
						bestPri = pri
						bestLen = spanLen
						bestID = sp.ThreadID
						bestSpan = sp
					}
				}
			}
		}
	}
	if bestID == "" {
		return "", ui.Rect{}
	}
	anchorRect, _ := e.CommentAnchorRect(bestSpan.BlockID, bestSpan.Start, bestSpan.End)
	return bestID, anchorRect
}

func sameCommentSpans(a, b []CommentSpan) bool {
	return slices.Equal(a, b)
}

// sortCommentThreadsByOrder is a tiny helper kept in case callers inspect badge order.
func sortCommentIDs(ids []string) {
	sort.Strings(ids)
}
