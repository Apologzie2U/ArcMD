package editor

import (
	"fmt"
	"math"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	columnInset = float32(12)
	imageRowGap = float32(12)
)

func isPictureBlock(b *document.Block) bool { return document.IsPictureBlock(b) }
func isImageRow(b *document.Block) bool     { return document.IsImageRow(b) }

func distributeWidthsWithMin(weights []float32, avail float32) []float32 {
	n := len(weights)
	widths := make([]float32, n)
	if n == 0 {
		return widths
	}
	var sum float32
	for _, v := range weights {
		if v > 0 {
			sum += v
		} else {
			sum = 0
			break
		}
	}
	if sum > 0 {
		for i, v := range weights {
			widths[i] = avail * v / sum
		}
	} else {
		each := avail / float32(n)
		for i := range widths {
			widths[i] = each
		}
	}
	minW := min(float32(64), avail/float32(n))
	for range widths {
		deficit, flex := float32(0), float32(0)
		for i, cw := range widths {
			if cw < minW {
				deficit += minW - cw
				widths[i] = minW
			} else {
				flex += cw - minW
			}
		}
		if deficit == 0 || flex == 0 {
			break
		}
		for i, cw := range widths {
			if cw > minW {
				widths[i] -= deficit * (cw - minW) / flex
			}
		}
	}
	return widths
}

func (e *Editor) imageRowAspectWidths(b *document.Block, avail, y float32, o Options) []float32 {
	n := len(b.Children)
	aspects := make([]float32, n)
	for i, col := range b.Children {
		aspect := float32(4.0 / 3.0)
		if len(col.Children) > 0 {
			res := e.layoutImageResource(col.Children[0].URL, y, o)
			if iw, ih := res.IntrinsicSize(); iw > 0 && ih > 0 {
				aspect = max(float32(0.45), min(float32(3.2), iw/ih))
			}
		}
		aspects[i] = aspect
	}
	return distributeWidthsWithMin(aspects, avail)
}

func normalizedColumnWidths(b *document.Block, avail float32) []float32 {
	n := len(b.Children)
	if n == 0 {
		return nil
	}
	if len(b.Widths) == n {
		return distributeWidthsWithMin(b.Widths, avail)
	}
	return distributeWidthsWithMin(make([]float32, n), avail)
}

func imageRowStacked(w float32, n int) bool {
	return w < max(float32(320), float32(n)*110)
}

// layoutColumns gives each column a stable writing area. Empty columns
// remain large enough to discover and click, including when stacked.
func (e *Editor) layoutColumns(b *document.Block, x, y, w float32, hidden map[string]string, o Options, layout func(*document.Block, float32, float32, float32) float32) float32 {
	imgRow := isImageRow(b)
	gap := float32(24)
	inset := columnInset
	minHeight := float32(72)
	n := len(b.Children)
	stacked := w < 480
	if imgRow {
		gap = imageRowGap
		inset = 0
		minHeight = 48
		stacked = imageRowStacked(w, n)
	}
	var widths, equalWidths []float32
	avail := max(float32(n*48), w-float32(n-1)*gap)
	if !stacked {
		if imgRow {
			equalWidths = e.imageRowAspectWidths(b, avail, y, o)
			if len(b.Widths) == n {
				widths = normalizedColumnWidths(b, avail)
			} else {
				widths = append([]float32(nil), equalWidths...)
			}
			if e.resizing != nil && e.resizing.id == b.ID && e.resizing.isImageRow && len(e.resizing.widths) == n {
				widths = append([]float32(nil), e.resizing.widths...)
				delta, _, _ := clampedResizeDeltaEx(e.resizing, e.resizeX, e.resizeMoved)
				widths[e.resizing.col] += delta
				widths[e.resizing.col+1] -= delta
			}
		} else {
			widths = normalizedColumnWidths(b, avail)
		}
	}
	top, bottom := y, y
	cx := x
	colRights := make([]float32, n)
	prevInRow, prevRowID, prevRowCol, prevRowCount := e.inImageRow, e.imageRowID, e.imageRowCol, e.imageRowCount
	for i, column := range b.Children {
		cw := w
		if !stacked {
			cw = widths[i]
		} else {
			cx = x
		}
		start := len(e.rows)
		cy := y + inset
		e.inImageRow, e.imageRowID, e.imageRowCol, e.imageRowCount = imgRow, b.ID, i, n
		for _, child := range column.Children {
			if hidden[child.ID] == "" {
				cy += layout(child, cx+inset, cy, max(24, cw-2*inset))
			}
		}
		e.inImageRow, e.imageRowID, e.imageRowCol, e.imageRowCount = prevInRow, prevRowID, prevRowCol, prevRowCount
		h := max(minHeight, cy-y+inset)
		r := ui.Rect{X: cx, Y: y, W: cw, H: h}
		empty := document.Empty(column)
		if empty && start < len(e.rows) && e.rows[start].leaf.Block.Kind == "paragraph" {
			for j := start; j < len(e.rows); j++ {
				e.rows[j].emptyColumn = true
			}
			if len(e.rows) == start+1 {
				// The entire empty area accepts a click, not just its text line.
				e.rows[start].rect = r
			}
		}
		e.decorations = append(e.decorations, decoration{kind: "column", rect: r, id: column.ID, ownerID: b.ID, column: column, empty: empty, imageRow: imgRow})
		colRights[i] = cx + cw
		bottom = max(bottom, y+h)
		if stacked {
			y = bottom + 12
		} else {
			cx += cw + gap
		}
	}
	if !stacked && n >= 2 {
		groupH := bottom - top
		var resWidths []float32
		if imgRow && e.resizing != nil && e.resizing.id == b.ID && e.resizing.isImageRow {
			resWidths = e.resizing.widths
		} else {
			resWidths = widths
		}
		for col := 0; col < n-1; col++ {
			seamX := colRights[col] + gap/2
			e.resizers = append(e.resizers, columnHandle{
				id:          b.ID,
				col:         col,
				x:           seamX,
				y:           top,
				h:           groupH,
				width:       avail,
				widths:      resWidths,
				equalWidths: equalWidths,
				isColumns:   true,
				isImageRow:  imgRow,
			})
			e.hasColumnResizers = true
		}
	}
	spacing := float32(12)
	if imgRow {
		spacing = 8
	}
	return bottom - top + spacing
}

func (e *Editor) hoveredResizer() *columnHandle {
	if e.ReadOnly || !e.pointerInside || e.dragging || e.dragID != "" || len(e.resizers) == 0 {
		return nil
	}
	px, py := e.pointer.X, e.pointer.Y
	start, end := 0, len(e.resizers)
	if e.hasLazyY && len(e.handleEnds) == len(e.handles) && len(e.handles) > 0 {
		hs, he := e.visibleHandleRange(py, py)
		if hs >= len(e.handleEnds) || he == 0 {
			return nil
		}
		if hs > 0 {
			start = e.handleEnds[hs-1].resEnd
		}
		end = e.handleEnds[min(he, len(e.handleEnds))-1].resEnd
	}
	for i := start; i < end; i++ {
		r := e.indexedResizer(i)
		if math.Abs(float64(px-r.x)) < 5 && py >= r.y && py <= r.y+r.h {
			return r
		}
	}
	return nil
}

// paintColumnsResizers draws the subtle middle-seam grip on hovered multi-column
// blocks.
func (e *Editor) paintColumnsResizers(p *ui.Painter, bounds ui.Rect) {
	if e.ReadOnly || !e.hasColumnResizers || e.resizing != nil {
		return
	}
	for i := range e.resizers {
		if !e.resizers[i].isColumns {
			continue
		}
		res := e.indexedResizer(i)
		if res.y+res.h < e.Scroll.Y()-40 || res.y > e.Scroll.Y()+e.viewport+40 {
			continue
		}
		ownerDY := e.ownerVisualDY(res.id)
		nearSeam := e.pointerInside && math.Abs(float64(e.pointer.X-res.x)) < 6 && e.pointer.Y >= res.y && e.pointer.Y <= res.y+res.h
		inGroup := e.hoverID == res.id || (e.focused && e.Engine.LeafAt(e.Caret).Owner == res.id)
		if !nearSeam && !inGroup {
			continue
		}
		gripH := min(float32(28), max(16, res.h*0.32))
		grip := ui.Rect{
			X: bounds.X + res.x - 2,
			Y: bounds.Y + res.y + ownerDY + (res.h-gripH)/2,
			W: 4,
			H: gripH,
		}
		col := e.page.BarFill
		if nearSeam {
			col = e.page.BarHover
		}
		p.Fill(grip, col, 2)
	}
}

// paintActiveColumnResizer draws the live guide line and percentage pill while
// dragging a column or image-row seam on top of row contents.
func (e *Editor) paintActiveColumnResizer(p *ui.Painter, bounds ui.Rect) {
	if e.ReadOnly || e.resizing == nil || !e.resizing.isColumns {
		return
	}
	r := e.resizing
	ownerDY := e.ownerVisualDY(r.id)
	delta, snapped, equalSnap := clampedResizeDeltaEx(r, e.resizeX, e.resizeMoved)
	lineX := bounds.X + r.x + delta
	topY := bounds.Y + r.y + ownerDY
	lineColor := e.page.Marker
	if snapped {
		lineColor = p.Theme().Accent
	}
	liveH := r.h
	for i := range e.resizers {
		if res := e.indexedResizer(i); res.id == r.id && res.col == r.col {
			liveH = res.h
			break
		}
	}
	p.Fill(ui.Rect{X: lineX - 1, Y: topY, W: 2, H: liveH}, lineColor, 1)

	w0 := r.widths[r.col] + delta
	w1 := r.widths[r.col+1] - delta
	total := max(1, r.width)
	pct0 := int(math.Round(float64(w0 * 100 / total)))
	pct1 := int(math.Round(float64(w1 * 100 / total)))
	label := fmt.Sprintf("%d%% · %d%%", pct0, pct1)
	if equalSnap {
		label = fmt.Sprintf("%d%% · %d%% · %s", pct0, pct1, i18n.T("等高"))
	}
	span := ui.Span{Text: label, Style: s.Of(s.FontSize(11.5), s.FontWeight(600), s.TextColor(e.page.OnScrim), s.FontFeatures("tnum"))}
	tw, th := measureSpan(p, span)
	pw, ph := tw+14, float32(22)
	minX := bounds.X + e.padding
	maxX := bounds.X + max(e.padding, e.width-e.rightPadding-pw)
	pillY := topY - ph - 6
	if r.isImageRow {
		pillY = topY + 12
	}
	pill := ui.Rect{
		X: max(minX, min(lineX-pw/2, maxX)),
		Y: pillY,
		W: pw,
		H: ph,
	}
	p.Fill(pill, e.page.Scrim.Alpha(0.86), 6)
	if snapped {
		p.Border(pill, lineColor.Alpha(0.85), 1, 6)
	}
	p.RichText(pill.X+7, pill.Y+(ph-th)/2, 0, span)
}

// paintColumn keeps the scaffold quiet once there is content, and never
// participates in document storage or printing.
func (e *Editor) paintColumn(p *ui.Painter, r ui.Rect, d decoration) {
	if d.imageRow {
		return
	}
	active := e.focused && e.Engine.LeafAt(e.Caret).Parent == &d.column.Children
	if !d.empty && !active && !e.hovered(d.rect, 0) {
		return
	}
	p.StrokeDashed(r, e.page.TableLine, 8, 1)
}

// columnTab switches between sibling columns without inserting whitespace.
// Lists, code, table cells and selections keep their existing Tab behavior.
func (e *Editor) columnTab(backward bool) bool {
	if e.Anchor != e.Caret || e.mark != nil {
		return false
	}
	leaf := e.Engine.LeafAt(e.Caret)
	switch leaf.Block.Kind {
	case "paragraph", "heading", "quote", "callout":
	default:
		return false
	}
	var group *document.Block
	index := 0
	var find func([]*document.Block)
	find = func(blocks []*document.Block) {
		for _, b := range blocks {
			if b.Kind == "columns" {
				for i, col := range b.Children {
					if &col.Children == leaf.Parent {
						group, index = b, i
						return
					}
				}
			}
			find(b.Children)
			if group != nil {
				return
			}
		}
	}
	find(e.Doc.Blocks)
	if group == nil {
		return false
	}
	step := 1
	if backward {
		step = -1
	}
	column := group.Children[(index+step+len(group.Children))%len(group.Children)]
	// Find the first visible leaf, also for nested content and folded sections.
	ids := make(map[string]bool)
	var collect func(*document.Block)
	collect = func(b *document.Block) {
		ids[b.ID] = true
		for _, child := range b.Children {
			collect(child)
		}
	}
	collect(column)
	for i := range e.rows {
		r := e.indexedRow(i)
		if ids[r.leaf.Block.ID] {
			e.SetSelection(r.leaf.Start, r.leaf.Start)
			e.reveal, e.vertical = true, false
			return true
		}
	}
	return false
}
