package editor

// Tables show bars above their columns and left of their rows: a press on
// a bar selects its row or column and shows a toolbar to insert beside it
// or delete it; dragging a row bar reorders rows with live sliding neighbors;
// a "+" pin on a boundary previews a dashed seam and inserts a line there.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// tableBar is the thickness of the bars; tableBarGap parts them from
	// the grid.
	tableBar    = 10
	tableBarGap = 4
)

// tableSelection is a selected row or column of a table.
type tableSelection struct {
	id    string
	rows  bool
	index int
	ok    bool
}

type tableRowDrag struct {
	id      string
	from    int
	to      int
	startY  float32
	y       float32
	holding bool
	active  bool
}

type tableColDrag struct {
	id      string
	from    int
	to      int
	startX  float32
	x       float32
	holding bool
	active  bool
}

// columnBar and rowBar are the bar segments of column or row i.
func columnBar(d decoration, i int) ui.Rect {
	return ui.Rect{X: d.cols[i], Y: d.rect.Y - tableBarGap - tableBar, W: d.cols[i+1] - d.cols[i], H: tableBar}
}
func rowBar(d decoration, i int) ui.Rect {
	return ui.Rect{X: d.rect.X - tableBarGap - tableBar, Y: d.rows[i], W: tableBar, H: d.rows[i+1] - d.rows[i]}
}

// pin is the "+" on boundary k of the column bar (cols) or the row bar.
func pin(d decoration, cols bool, k int) ui.Rect {
	if cols {
		return ui.Rect{X: d.cols[k] - 8, Y: d.rect.Y - tableBarGap - tableBar/2 - 8, W: 16, H: 16}
	}
	return ui.Rect{X: d.rect.X - tableBarGap - tableBar/2 - 8, Y: d.rows[k] - 8, W: 16, H: 16}
}

// barsShown reports whether table d shows its bars: under the pointer,
// holding the caret, dragging a row/column, or with a line selected.
func (e *Editor) barsShown(d decoration) bool {
	if e.tableDrag.active && e.tableDrag.id == d.id {
		return true
	}
	if e.tableColDrag.active && e.tableColDrag.id == d.id {
		return true
	}
	if e.resizing != nil && e.resizing.id == d.id {
		return true
	}
	if e.tableSel.ok && e.tableSel.id == d.id {
		return true
	}
	if e.focused && e.Engine.LeafAt(e.Caret).Owner == d.id {
		return true
	}
	return e.hovered(ui.Rect{X: d.rect.X - 24, Y: d.rect.Y - 24, W: d.rect.W + 24, H: d.rect.H + 24}, 0)
}

// hoveredPin is the boundary pin under the pointer, if any.
func (e *Editor) hoveredPin(d decoration) (cols bool, k int, ok bool) {
	p := e.pointer
	if !e.pointerInside || e.dragging || e.tableDrag.holding || e.tableColDrag.holding || e.resizing != nil {
		return false, 0, false
	}
	near := func(r ui.Rect) bool { return p.X >= r.X && p.X <= r.X+r.W && p.Y >= r.Y && p.Y <= r.Y+r.H }
	for k := range d.cols {
		if near(pin(d, true, k)) {
			return true, k, true
		}
	}
	for k := range d.rows {
		if near(pin(d, false, k)) {
			return false, k, true
		}
	}
	return false, 0, false
}

// selectedLine is the table selection's decoration, if it still exists.
func (e *Editor) selectedLine() (decoration, bool) {
	if !e.tableSel.ok {
		return decoration{}, false
	}
	if di, ok := e.decorationIDs[e.tableSel.id]; ok {
		d := *e.indexedDecoration(di)
		if d.kind == "table" {
			n := len(d.cols) - 1
			if e.tableSel.rows {
				n = len(d.rows) - 1
			}
			if e.tableSel.index < n {
				return d, true
			}
		}
	}
	e.tableSel = tableSelection{}
	return decoration{}, false
}

func findParentBlocks(list *[]*document.Block, id string) (*[]*document.Block, int) {
	for i, b := range *list {
		if b.ID == id {
			return list, i
		}
		if b.Kind == "columns" || b.Kind == "column" {
			if p, idx := findParentBlocks(&b.Children, id); p != nil {
				return p, idx
			}
		}
	}
	return nil, -1
}

func (e *Editor) tableDecoration(id string) (decoration, bool) {
	if di, ok := e.decorationIDs[id]; ok {
		d := *e.indexedDecoration(di)
		if d.kind == "table" && d.id == id {
			return d, true
		}
	}
	return decoration{}, false
}

// tableDragShift returns the target vertical displacement for rowIdx while
// dragging another row in the same table.
func (e *Editor) tableDragShift(tableID string, rowIdx int) float32 {
	if !e.tableDrag.active || e.tableDrag.id != tableID || e.tableDrag.from == e.tableDrag.to {
		return 0
	}
	d, ok := e.tableDecoration(tableID)
	if !ok || e.tableDrag.from < 0 || e.tableDrag.from >= len(d.rows)-1 {
		return 0
	}
	dragH := d.rows[e.tableDrag.from+1] - d.rows[e.tableDrag.from]
	if e.tableDrag.from < e.tableDrag.to && rowIdx > e.tableDrag.from && rowIdx <= e.tableDrag.to {
		return -dragH
	}
	if e.tableDrag.to < e.tableDrag.from && rowIdx >= e.tableDrag.to && rowIdx < e.tableDrag.from {
		return dragH
	}
	return 0
}

func (e *Editor) tableDragLandingY(d decoration) float32 {
	from, to := e.tableDrag.from, e.tableDrag.to
	if from < 0 || from >= len(d.rows)-1 || to < 0 || to >= len(d.rows)-1 {
		return d.rect.Y
	}
	dragH := d.rows[from+1] - d.rows[from]
	if to <= from {
		return d.rows[to]
	}
	return d.rows[to+1] - dragH
}

// tableColDragShift returns the target horizontal displacement for colIdx while
// dragging another column in the same table.
func (e *Editor) tableColDragShift(tableID string, colIdx int) float32 {
	if !e.tableColDrag.active || e.tableColDrag.id != tableID || e.tableColDrag.from == e.tableColDrag.to {
		return 0
	}
	d, ok := e.tableDecoration(tableID)
	if !ok || e.tableColDrag.from < 0 || e.tableColDrag.from >= len(d.cols)-1 {
		return 0
	}
	dragW := d.cols[e.tableColDrag.from+1] - d.cols[e.tableColDrag.from]
	if e.tableColDrag.from < e.tableColDrag.to && colIdx > e.tableColDrag.from && colIdx <= e.tableColDrag.to {
		return -dragW
	}
	if e.tableColDrag.to < e.tableColDrag.from && colIdx >= e.tableColDrag.to && colIdx < e.tableColDrag.from {
		return dragW
	}
	return 0
}

func (e *Editor) tableColDragLandingX(d decoration) float32 {
	from, to := e.tableColDrag.from, e.tableColDrag.to
	if from < 0 || from >= len(d.cols)-1 || to < 0 || to >= len(d.cols)-1 {
		return d.rect.X
	}
	dragW := d.cols[from+1] - d.cols[from]
	if to <= from {
		return d.cols[to]
	}
	return d.cols[to+1] - dragW
}

func clampedResizeDelta(r *columnHandle, resizeX float32, movedFar bool) (delta float32, snapped bool) {
	delta, snapped, _ = clampedResizeDeltaEx(r, resizeX, movedFar)
	return delta, snapped
}

func clampedResizeDeltaEx(r *columnHandle, resizeX float32, movedFar bool) (delta float32, snapped bool, equalSnap bool) {
	if r == nil || r.col < 0 || r.col+1 >= len(r.widths) {
		return 0, false, false
	}
	raw := resizeX - r.x
	lo := 48 - r.widths[r.col]
	hi := r.widths[r.col+1] - 48
	if r.isImageRow && len(r.equalWidths) == len(r.widths) {
		allOthersEqual := true
		for k := range r.widths {
			if k == r.col || k == r.col+1 {
				continue
			}
			if abs32(r.widths[k]-r.equalWidths[k]) > 1.5 {
				allOthersEqual = false
				break
			}
		}
		if allOthersEqual {
			eqDelta := r.equalWidths[r.col] - r.widths[r.col]
			if eqDelta >= lo && eqDelta <= hi && abs32(raw-eqDelta) <= 6 && (abs32(eqDelta) > 1 || movedFar) {
				return eqDelta, true, true
			}
		} else {
			pairEq := r.equalWidths[r.col] + r.equalWidths[r.col+1]
			if pairEq > 0 {
				pairW := r.widths[r.col] + r.widths[r.col+1]
				localW0 := pairW * r.equalWidths[r.col] / pairEq
				localDelta := localW0 - r.widths[r.col]
				if localDelta >= lo && localDelta <= hi && abs32(raw-localDelta) <= 6 && (abs32(localDelta) > 1 || movedFar) {
					return localDelta, true, false
				}
			}
		}
	}
	equalDelta := (r.widths[r.col+1] - r.widths[r.col]) * 0.5
	if equalDelta >= lo && equalDelta <= hi && abs32(raw-equalDelta) <= 6 && (abs32(equalDelta) > 1 || movedFar) {
		return equalDelta, true, false
	}
	return max(lo, min(raw, hi)), false, false
}

func (e *Editor) tableDragPointer(ev canvasinput.Event) bool {
	if e.tableColDrag.holding {

		switch ev.Kind {
		case canvasinput.PointerMove:
			e.tableColDrag.x = ev.X
			if !e.tableColDrag.active && abs32(ev.X-e.tableColDrag.startX) > 4 {
				e.tableColDrag.active = true
				e.tableSel = tableSelection{}
			}
			if e.tableColDrag.active {
				if d, ok := e.tableDecoration(e.tableColDrag.id); ok && len(d.cols) >= 3 {
					n := len(d.cols) - 1
					target := n - 1
					for i := 0; i < n; i++ {
						if ev.X < d.cols[i+1] {
							target = i
							break
						}
					}
					e.tableColDrag.to = target
				}
			}
			return true
		case canvasinput.PointerUp:
			drag := e.tableColDrag
			e.tableColDrag = tableColDrag{}
			if drag.active && drag.from != drag.to {
				if d, ok := e.tableDecoration(drag.id); ok && e.motion.tableCols != nil {
					if tb := e.blockByID(drag.id); tb != nil && len(tb.Children) > 0 && len(tb.Children[0].Children)+1 == len(d.cols) {
						dragW := d.cols[drag.from+1] - d.cols[drag.from]
						for i, cell := range tb.Children[0].Children {
							shift := float32(0)
							if i == drag.from {
								shift = drag.x - drag.startX
							} else if drag.from < drag.to && i > drag.from && i <= drag.to {
								shift = -dragW
							} else if drag.to < drag.from && i >= drag.to && i < drag.from {
								shift = dragW
							}
							if s, ok := e.motion.tableCols[cell.ID]; ok {
								s.laidX += shift
								e.motion.tableCols[cell.ID] = s
							}
						}
					}
				}
				e.Engine.MoveTableColumn(drag.id, drag.from, drag.to)
				e.sync()
				e.Focus()
			}
			return true
		}
		return false
	}
	if !e.tableDrag.holding {
		return false
	}
	switch ev.Kind {
	case canvasinput.PointerMove:
		e.tableDrag.y = ev.Y
		if !e.tableDrag.active && abs32(ev.Y-e.tableDrag.startY) > 4 {
			e.tableDrag.active = true
			e.tableSel = tableSelection{}
		}
		if e.tableDrag.active {
			if d, ok := e.tableDecoration(e.tableDrag.id); ok && len(d.rows) >= 3 {
				n := len(d.rows) - 1
				target := n - 1
				for i := 0; i < n; i++ {
					if ev.Y < d.rows[i+1] {
						target = i
						break
					}
				}
				e.tableDrag.to = target
			}
		}
		return true
	case canvasinput.PointerUp:
		drag := e.tableDrag
		e.tableDrag = tableRowDrag{}
		if drag.active && drag.from != drag.to {
			if d, ok := e.tableDecoration(drag.id); ok && e.motion.tableRows != nil {
				if tb := e.blockByID(drag.id); tb != nil && len(tb.Children)+1 == len(d.rows) {
					for i, tr := range tb.Children {
						shift := float32(0)
						if i == drag.from {
							shift = drag.y - drag.startY
						} else if drag.from < drag.to && i > drag.from && i <= drag.to {
							shift = -(d.rows[drag.from+1] - d.rows[drag.from])
						} else if drag.to < drag.from && i >= drag.to && i < drag.from {
							shift = d.rows[drag.from+1] - d.rows[drag.from]
						}
						if s, ok := e.motion.tableRows[tr.ID]; ok {
							s.laidY += shift
							e.motion.tableRows[tr.ID] = s
						}
					}
				}
			}
			e.Engine.MoveTableRow(drag.id, drag.from, drag.to)
			e.sync()
			e.Focus()
		}
		return true
	}
	return false
}

// cellEnter handles Enter inside a table cell: moves down to the same column,
// appends a new row at the bottom, or exits out of a trailing empty row.
func (e *Editor) cellEnter() bool {
	if e.ReadOnly || e.Anchor != e.Caret {
		return false
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.Kind != "cell" {
		return false
	}
	table, rowIdx, colIdx, ok := e.Engine.CellAt(leaf.Block.ID)
	if !ok || table == nil || len(table.Children) == 0 {
		return false
	}
	spanCols, spanRows := document.Span(leaf.Block)
	nextRow := rowIdx + spanRows

	focusCellAt := func(t *document.Block, r, c int) bool {
		if r < 0 || r >= len(t.Children) || len(t.Children[r].Children) == 0 {
			return false
		}
		c = max(0, min(c, len(t.Children[r].Children)-1))
		target := t.Children[r].Children[c]
		for ci := c; ci >= 0 && target.ColSpan < 0; ci-- {
			target = t.Children[r].Children[ci]
		}
		for ri := r; ri >= 0 && target.RowSpan < 0; ri-- {
			target = t.Children[ri].Children[min(c, len(t.Children[ri].Children)-1)]
		}
		if l, ok := e.Engine.LeafByID(target.ID); ok {
			e.SetSelection(l.End, l.End)
			e.reveal = true
			return true
		}
		return false
	}

	if nextRow < len(table.Children) {
		return focusCellAt(table, nextRow, colIdx)
	}

	// Enter on a blank trailing data row (from any column) exits the table
	// cleanly into a paragraph below, trimming the extra blank row when more
	// than one data row exists and no vertical merge spans into it.
	if rowIdx >= 1 {
		covered := document.CoveredCells(table)
		rowEmpty := true
		for _, cell := range table.Children[rowIdx].Children {
			if covered[cell] {
				continue
			}
			if tableCellHasContent(cell) {
				rowEmpty = false
				break
			}
		}
		if rowEmpty {
			tableID := table.ID
			trimTrailing := len(table.Children) > 2 && !tableRowHasIncomingSpan(table, rowIdx)
			e.Engine.Edit(func() {
				if trimTrailing {
					e.Engine.TableDelete(tableID, true, rowIdx)
				}
				if parent, idx := findParentBlocks(&e.Doc.Blocks, tableID); parent != nil {
					next := document.NewBlock("paragraph", "")
					*parent = slices.Insert(*parent, idx+1, next)
					e.Engine.FocusBlock(next.ID)
				}
			})
			e.sync()
			e.reveal = true
			return true
		}
	}

	numCols := len(table.Children[rowIdx].Children)
	targetCol := colIdx
	if colIdx+spanCols >= numCols && numCols > 1 && strings.TrimSpace(table.Children[rowIdx].Children[0].Text()) != "" {
		targetCol = 0
	}
	tableID := table.ID
	e.Engine.ResizeTable(true, 1)
	e.sync()
	for _, b := range e.Doc.Blocks {
		if b.ID == tableID {
			return focusCellAt(b, len(b.Children)-1, targetCol)
		}
	}
	if updated, _, _, ok := e.Engine.CellAt(leaf.Block.ID); ok {
		return focusCellAt(updated, len(updated.Children)-1, targetCol)
	}
	return true
}

func tableRowHasIncomingSpan(table *document.Block, rowIdx int) bool {
	for r := 0; r < rowIdx && r < len(table.Children); r++ {
		for _, cell := range table.Children[r].Children {
			_, spanRows := document.Span(cell)
			if r+spanRows > rowIdx {
				return true
			}
		}
	}
	return false
}

func tableCellHasContent(cell *document.Block) bool {
	if cell == nil {
		return false
	}
	if strings.TrimSpace(cell.Text()) != "" {
		return true
	}
	return slices.ContainsFunc(cell.Runs, document.Run.IsImage)
}

func (e *Editor) atTableBottomLastLine(position int) (*document.Block, bool) {
	leaf := e.Engine.LeafAt(position)
	if leaf.Block == nil || leaf.Block.Kind != "cell" {
		return nil, false
	}
	table, rowIdx, _, ok := e.Engine.CellAt(leaf.Block.ID)
	if !ok || table == nil || len(table.Children) == 0 {
		return nil, false
	}
	_, spanRows := document.Span(leaf.Block)
	if rowIdx+spanRows < len(table.Children) {
		return nil, false
	}
	if idx := e.rowIndexAt(position); idx >= 0 {
		cur := e.ensureRow(idx)
		if cur.layout != nil {
			local := max(0, min(position-cur.leaf.Start, cur.leaf.End-cur.leaf.Start))
			if lineIdx, count := visualLineIndex(cur.layout, local); count > 1 && lineIdx < count-1 {
				return nil, false
			}
		}
	}
	return table, true
}

// exitTrailingTableDown appends and focuses an empty paragraph when pressing
// Down on the last visual line of a table's bottom row with no following block
// in the same container (top-level document or column).
func (e *Editor) exitTrailingTableDown(position int) bool {
	if e.ReadOnly || e.Anchor != e.Caret {
		return false
	}
	table, ok := e.atTableBottomLastLine(position)
	if !ok {
		return false
	}
	parent, idx := findParentBlocks(&e.Doc.Blocks, table.ID)
	if parent == nil || idx != len(*parent)-1 {
		return false
	}
	tableID := table.ID
	e.UnmarkText()
	e.clearBlocks()
	e.tableSel = tableSelection{}
	e.Engine.Edit(func() {
		if p, i := findParentBlocks(&e.Doc.Blocks, tableID); p != nil {
			next := document.NewBlock("paragraph", "")
			*p = slices.Insert(*p, i+1, next)
			e.Engine.FocusBlock(next.ID)
		}
	})
	e.sync()
	e.reveal, e.vertical = true, false
	return true
}

// focusBlockAfterTable is a fallback for Down at the bottom line of a table
// when a following sibling exists in the same container but spatial vertical
// movement did not advance into it (e.g. a folded or zero-height sibling).
func (e *Editor) focusBlockAfterTable(position int) bool {
	if e.Anchor != e.Caret {
		return false
	}
	table, ok := e.atTableBottomLastLine(position)
	if !ok {
		return false
	}
	parent, idx := findParentBlocks(&e.Doc.Blocks, table.ID)
	if parent == nil || idx+1 >= len(*parent) {
		return false
	}
	nextID := (*parent)[idx+1].ID
	e.Engine.Reveal(nextID)
	e.Engine.FocusBlock(nextID)
	e.sync()
	e.reveal, e.vertical = true, false
	return e.Caret != position
}

// paintTables draws the bars, pins, dashed seam previews, row/column drag slots,
// and live column-width resize feedback.
func (e *Editor) paintTables(p *ui.Painter, bounds ui.Rect) {
	pg := e.page
	for i := range e.visibleDecorations(24) {
		d := *e.indexedDecoration(i)
		// Include the bars and insertion pins above and beside the table.
		if d.kind != "table" || d.rect.Y+d.rect.H+24 < e.Scroll.Y() || d.rect.Y-24 > e.Scroll.Y()+e.viewport || len(d.cols) < 2 || !e.barsShown(d) {
			continue
		}
		ownerDY := e.ownerVisualDY(d.id)
		offset := func(r ui.Rect) ui.Rect {
			r.X += bounds.X
			r.Y += bounds.Y + ownerDY
			return r
		}
		sel := e.tableSel
		selected := func(rows bool, i int) bool { return sel.ok && sel.id == d.id && sel.rows == rows && sel.index == i }
		// The selected line's cells, red while its delete is under the
		// pointer.
		if sel.ok && sel.id == d.id {
			var r ui.Rect
			if sel.rows && sel.index < len(d.rows)-1 {
				ry := e.tableRowVisualDY(d.id, sel.index)
				r = ui.Rect{X: d.rect.X, Y: d.rows[sel.index] + ry, W: d.rect.W, H: d.rows[sel.index+1] - d.rows[sel.index]}
			} else if !sel.rows && sel.index < len(d.cols)-1 {
				cx := e.tableColVisualDX(d.id, sel.index)
				r = ui.Rect{X: d.cols[sel.index] + cx, Y: d.rect.Y, W: d.cols[sel.index+1] - d.cols[sel.index], H: d.rect.H}
			}
			fill := pg.CellSelected
			if e.tableDanger {
				fill = pg.DangerCell
			}
			p.Clip(offset(d.rect), 8, func() { p.Fill(offset(r), fill, 0) })
		}
		if id, r, ok := e.cellRange(); ok && id == d.id {
			cells := ui.Rect{X: d.cols[r.Col0], Y: d.rows[r.Row0], W: d.cols[r.Col1+1] - d.cols[r.Col0], H: d.rows[r.Row1+1] - d.rows[r.Row0]}
			p.Clip(offset(d.rect), 8, func() { p.Fill(offset(cells), pg.CellSelected, 0) })
		}
		for i := 0; i < len(d.cols)-1; i++ {
			cb := columnBar(d, i)
			cx := e.tableColVisualDX(d.id, i)
			if e.tableColDrag.active && e.tableColDrag.id == d.id && e.tableColDrag.from == i {
				cx += e.tableColDrag.x - e.tableColDrag.startX
			}
			vis := offset(cb)
			vis.X += cx
			e.paintBar(p, vis, cb, selected(false, i) || e.tableColDrag.active && e.tableColDrag.id == d.id && e.tableColDrag.from == i)
		}
		for i := 0; i < len(d.rows)-1; i++ {
			rb := rowBar(d, i)
			ry := e.tableRowVisualDY(d.id, i)
			if e.tableDrag.active && e.tableDrag.id == d.id && e.tableDrag.from == i {
				ry += e.tableDrag.y - e.tableDrag.startY
			}
			vis := offset(rb)
			vis.Y += ry
			e.paintBar(p, vis, rb, selected(true, i) || e.tableDrag.active && e.tableDrag.id == d.id && e.tableDrag.from == i)
		}
		if e.tableColDrag.active && e.tableColDrag.id == d.id && e.tableColDrag.from < len(d.cols)-1 {
			dragW := d.cols[e.tableColDrag.from+1] - d.cols[e.tableColDrag.from]
			slot := offset(ui.Rect{X: e.tableColDragLandingX(d), Y: d.rect.Y, W: dragW, H: d.rect.H})
			p.Fill(slot, pg.Marker.Alpha(0.08), 4)
			p.StrokeDashed(slot, pg.Marker.Alpha(0.65), 4, 1.25)

			liftedX := d.cols[e.tableColDrag.from] + (e.tableColDrag.x - e.tableColDrag.startX)
			lifted := offset(ui.Rect{X: liftedX, Y: d.rect.Y, W: dragW, H: d.rect.H})
			p.Shadow(lifted, 6, 0, 4, 14, 0, pg.MathShadow)
			p.Fill(lifted, pg.Popover.Alpha(0.88), 6)
			p.Border(lifted, pg.Marker.Alpha(0.75), 1.5, 6)
		}
		if e.tableDrag.active && e.tableDrag.id == d.id && e.tableDrag.from < len(d.rows)-1 {
			dragH := d.rows[e.tableDrag.from+1] - d.rows[e.tableDrag.from]
			slot := offset(ui.Rect{X: d.rect.X, Y: e.tableDragLandingY(d), W: d.rect.W, H: dragH})
			p.Fill(slot, pg.Marker.Alpha(0.08), 4)
			p.StrokeDashed(slot, pg.Marker.Alpha(0.65), 4, 1.25)

			liftedY := d.rows[e.tableDrag.from] + (e.tableDrag.y - e.tableDrag.startY)
			lifted := offset(ui.Rect{X: d.rect.X, Y: liftedY, W: d.rect.W, H: dragH})
			p.Shadow(lifted, 6, 0, 4, 14, 0, pg.MathShadow)
			p.Fill(lifted, pg.Popover.Alpha(0.88), 6)
			p.Border(lifted, pg.Marker.Alpha(0.75), 1.5, 6)
		}
		if e.resizing != nil && e.resizing.id == d.id {
			e.paintColumnResizePreview(p, bounds, d, ownerDY)
		}
		if cols, k, ok := e.hoveredPin(d); ok {
			r := offset(pin(d, cols, k))
			if cols {
				slot := ui.Rect{X: r.X + 4, Y: bounds.Y + d.rect.Y + ownerDY, W: 8, H: d.rect.H}
				p.Fill(slot, pg.Marker.Alpha(0.10), 3)
				p.StrokeDashed(slot, pg.Marker.Alpha(0.75), 3, 1)
			} else {
				slot := ui.Rect{X: bounds.X + d.rect.X, Y: r.Y + 4, W: d.rect.W, H: 8}
				p.Fill(slot, pg.Marker.Alpha(0.10), 3)
				p.StrokeDashed(slot, pg.Marker.Alpha(0.75), 3, 1)
			}
			p.Fill(r, pg.Marker, 8)
			p.Icon(iconPlus, ui.Rect{X: r.X + 3, Y: r.Y + 3, W: 10, H: 10}, pg.OnMarker)
		}
	}
}

func (e *Editor) paintColumnResizePreview(p *ui.Painter, bounds ui.Rect, d decoration, ownerDY float32) {
	r := e.resizing
	if r == nil || r.col < 0 || r.col+1 >= len(r.widths) {
		return
	}
	delta, snapped := clampedResizeDelta(r, e.resizeX, e.resizeMoved)
	lineX := bounds.X + r.x + delta
	topY := bounds.Y + d.rect.Y + ownerDY
	lineColor := e.page.Marker
	if snapped {
		lineColor = p.Theme().Accent
	}
	p.Fill(ui.Rect{X: lineX - 1, Y: topY, W: 2, H: d.rect.H}, lineColor, 1)

	w0 := r.widths[r.col] + delta
	w1 := r.widths[r.col+1] - delta
	total := max(1, r.width)
	pct0 := int(math.Round(float64(w0 * 100 / total)))
	pct1 := int(math.Round(float64(w1 * 100 / total)))
	label := fmt.Sprintf("%d%% · %d%%", pct0, pct1)
	span := ui.Span{Text: label, Style: style.Of(style.FontSize(11.5), style.FontWeight(600), style.TextColor(e.page.OnScrim), style.FontFeatures("tnum"))}
	tw, th := measureSpan(p, span)
	pw, ph := tw+14, float32(22)
	pill := ui.Rect{
		X: max(bounds.X+d.rect.X, min(lineX-pw/2, bounds.X+d.rect.X+d.rect.W-pw)),
		Y: topY - tableBarGap - tableBar - ph - 4,
		W: pw,
		H: ph,
	}
	p.Fill(pill, e.page.Scrim, 6)
	if snapped {
		p.Border(pill, lineColor.Alpha(0.85), 1, 6)
	}
	p.RichText(pill.X+7, pill.Y+(ph-th)/2, 0, span)
}

// paintBar draws one bar segment at r (local is its page rectangle).
func (e *Editor) paintBar(p *ui.Painter, r, local ui.Rect, selected bool) {
	pg := e.page
	fill := pg.BarFill
	switch {
	case selected && e.tableDanger:
		fill = pg.Danger
	case selected:
		fill = pg.BarSelected
	case e.hovered(local, 0):
		fill = pg.BarHover
	}
	if r.W > r.H {
		r.X, r.W = r.X+1, r.W-2
	} else {
		r.Y, r.H = r.Y+1, r.H-2
	}
	p.Fill(r, fill, 3)
}

// tableControl runs a press on table d's pins or bars.
func (e *Editor) tableControl(d decoration, x, y float32) bool {
	if len(d.cols) < 2 || !e.barsShown(d) {
		return false
	}
	in := func(r ui.Rect) bool { return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H }
	insert := func(cols bool, k int) {
		e.tableSel = tableSelection{}
		e.Engine.TableInsert(d.id, !cols, k)
		e.sync()
		e.RequestFocus, e.reveal = true, true
	}
	for k := range d.cols {
		if in(pin(d, true, k)) {
			insert(true, k)
			return true
		}
	}
	for k := range d.rows {
		if in(pin(d, false, k)) {
			insert(false, k)
			return true
		}
	}
	for i := 0; i < len(d.cols)-1; i++ {
		if in(columnBar(d, i)) {
			e.tableSel = tableSelection{id: d.id, index: i, ok: true}
			if len(d.cols)-1 >= 2 {
				e.tableColDrag = tableColDrag{id: d.id, from: i, to: i, startX: x, x: x, holding: true}
			}
			return true
		}
	}
	for i := 0; i < len(d.rows)-1; i++ {
		if in(rowBar(d, i)) {
			e.tableSel = tableSelection{id: d.id, rows: true, index: i, ok: true}
			if len(d.rows)-1 >= 2 {
				e.tableDrag = tableRowDrag{id: d.id, from: i, to: i, startY: y, y: y, holding: true}
			}
			return true
		}
	}
	return false
}

// SelectTableLine selects row (rows) or column index of table id, as a
// press on its bar does.
func (e *Editor) SelectTableLine(id string, rows bool, index int) {
	e.tableSel = tableSelection{id: id, rows: rows, index: index, ok: true}
}

// deleteTableLine deletes the selected row or column.
func (e *Editor) deleteTableLine() {
	sel := e.tableSel
	e.tableSel, e.tableDanger = tableSelection{}, false
	e.Engine.TableDelete(sel.id, sel.rows, sel.index)
	e.sync()
	e.RequestFocus, e.reveal = true, true
}

// cellRange is the rectangle of cells a text selection spans when it
// runs across two or more cells of one table, grown over merged cells.
func (e *Editor) cellRange() (string, document.CellRange, bool) {
	sel := e.Selection().Range
	if sel.Start == sel.End {
		return "", document.CellRange{}, false
	}
	a, z := e.Engine.LeafAt(sel.Start), e.Engine.LeafAt(sel.End)
	if a.Block == z.Block || a.Block.Kind != "cell" || z.Block.Kind != "cell" || a.Owner != z.Owner {
		return "", document.CellRange{}, false
	}
	table, r0, c0, ok0 := e.Engine.CellAt(a.Block.ID)
	_, r1, c1, ok1 := e.Engine.CellAt(z.Block.ID)
	if !ok0 || !ok1 {
		return "", document.CellRange{}, false
	}
	r := document.CellRange{Row0: min(r0, r1), Col0: min(c0, c1), Row1: max(r0, r1), Col1: max(c0, c1)}
	return table.ID, document.Expand(table, r), true
}

// caretCell is the merged cell holding the caret, if any.
func (e *Editor) caretCell() (*document.Block, bool) {
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.Kind != "cell" {
		return nil, false
	}
	cols, rows := document.Span(leaf.Block)
	return leaf.Block, cols > 1 || rows > 1
}

// cellFillButton opens the cell background panel.
func (e *Editor) cellFillButton() {
	b := ui.ButtonBase().Key("table:fill").Style(style.Width(24), style.Height(24)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("单元格背景颜色")).Tooltip(i18n.T("单元格背景颜色")).KeepFocus()
	b.Style(style.Hover(style.Background(e.page.Hover)))
	if e.cellFillOpen {
		b.Style(style.Background(e.page.Hover))
	}
	b.Children(func() {
		ui.Icon(iconPaintBucket).Style(style.FontSize(18), style.TextColor(e.page.CodeText))
	})
	b.OnClick(func() {
		e.cellFillOpen, e.cellFillOpened = !e.cellFillOpen, true
		e.invalidate()
	})
}

// cellFillPanel picks the background of the cells of r in table id.
func (e *Editor) cellFillPanel(posX, posY func() float32, id string, r document.CellRange, current string) {
	if !e.cellFillOpen {
		return
	}

	pg := e.page
	panel := ui.Column().Key("cell-fill-panel").Style(style.Position(style.Absolute), style.Left(posX), style.Top(posY), style.Width(230), style.Padding(4, 10, 12, 10))
	e.popover(panel).Children(func() {
		ui.Text(i18n.T("单元格背景颜色")).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.Margin(7, 0, 4, 0))
		names := append([]string{""}, document.TextHighlights...)
		ui.Column().Style(style.Gap(4)).Children(func() {
			for row := 0; row < len(names); row += 8 {
				ui.Row().Key(row).Style(style.Justify(style.SpaceBetween)).Children(func() {
					for _, name := range names[row:min(row+8, len(names))] {
						label := i18n.T("无背景颜色")
						if name != "" {
							label = i18n.T("单元格背景：") + ColorName(name, true)
						}
						s := ui.ButtonBase().Key("cf:"+name).Style(style.Width(26), style.Height(26)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(label).Tooltip(label).KeepFocus()
						if current == name {
							s.Style(style.BorderWidth(2), style.BorderColor(pg.CodeHover))
						} else {
							s.Style(style.Hover(style.Background(pg.Hover)))
						}
						s.Children(func() {
							box := ui.Box().Style(style.Width(22), style.Height(22)).Style(style.Radius(2), style.BorderWidth(1), style.BorderColor(pg.Hover))
							if name == "" {
								box.Style(style.Background(style.Palette.Background)).Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									ui.Icon(iconSlash).Style(style.FontSize(20), style.TextColor(pg.Placeholder))
								})
							} else {
								box.Style(style.Background(pg.CellFills[name]))
							}
						})
						s.OnClick(func() {
							e.Engine.SetCellBackground(id, r, name)
							e.cellFillOpen = false
							e.Focus()
						})
					}
				})
			}
		})
	})
	panel.OnPressOutside(func() { e.cellFillOpen = false; e.invalidate() })
	e.cellFillOpened = false
}

type tableToolbarMode uint8

const (
	tableToolbarNone tableToolbarMode = iota
	tableToolbarCells
	tableToolbarLine
	tableToolbarMergedCaret
)

type tableToolbarKey struct {
	mode            tableToolbarMode
	tableID         string
	cellID          string
	r               document.CellRange
	rows            bool
	index           int
	canSort         bool
	hasCustomWidths bool
	merged          bool
	single          bool
	style           document.Style
	align, valign   string
	bg              string
	fillOpen        bool
}

func (e *Editor) tableMenuOpen() bool {
	return e.cellFillOpen || e.cellAlignOpen || e.cellVAlignOpen
}

func (e *Editor) hasCompetingPopup() bool {
	return e.slashOpen || e.ctxMenuOpen || e.menuOpen || e.linkOpen ||
		e.colorOpen || e.langOpen || e.listNumOpen || e.wiki.open ||
		e.complete.open || e.calc.open || e.dbPickerOpen ||
		e.markPop.open || e.annotatePanel || e.inlineEditing != ""
}

func (e *Editor) cellAlignPair(table *document.Block, r document.CellRange) (align, valign, bg string) {
	if table == nil || r.Row0 < 0 || r.Row0 >= len(table.Children) || r.Col0 < 0 || r.Col0 >= len(table.Children[r.Row0].Children) {
		return "", "", ""
	}
	cell := table.Children[r.Row0].Children[r.Col0]
	return cell.Align, normCellVAlign(cell.VAlign), cell.Background
}

func (e *Editor) tableToolbarState() tableToolbarKey {
	if e.ReadOnly {
		return tableToolbarKey{}
	}
	activeFocus := e.focused || e.tableMenuOpen()
	if id, r, ok := e.cellRange(); ok && activeFocus && !e.dragging {
		d, ok := e.tableDecoration(id)
		if !ok || len(d.cols) <= r.Col1+1 || len(d.rows) <= r.Row1+1 {
			return tableToolbarKey{}
		}
		table := e.blockByID(id)
		if table == nil || table.Kind != "table" {
			return tableToolbarKey{}
		}
		merged := false
		for ri := r.Row0; ri <= r.Row1 && ri < len(table.Children); ri++ {
			for ci := r.Col0; ci <= r.Col1 && ci < len(table.Children[ri].Children); ci++ {
				if cols, rows := document.Span(table.Children[ri].Children[ci]); cols > 1 || rows > 1 {
					merged = true
				}
			}
		}
		single := merged && func() bool {
			cols, rows := document.Span(table.Children[r.Row0].Children[r.Col0])
			return r.Row1-r.Row0+1 == rows && r.Col1-r.Col0+1 == cols
		}()
		align, valign, bg := e.cellAlignPair(table, r)
		return tableToolbarKey{
			mode:     tableToolbarCells,
			tableID:  id,
			r:        r,
			merged:   merged,
			single:   single,
			style:    e.Engine.CellsStyle(id, r),
			align:    align,
			valign:   valign,
			bg:       bg,
			fillOpen: e.cellFillOpen,
		}
	}
	if d, ok := e.selectedLine(); ok {
		sel := e.tableSel
		lines := document.CellRange{Row0: 0, Col0: sel.index, Row1: len(d.rows) - 2, Col1: sel.index}
		if sel.rows {
			lines = document.CellRange{Row0: sel.index, Col0: 0, Row1: sel.index, Col1: len(d.cols) - 2}
		}
		table := e.blockByID(sel.id)
		align, valign, bg := e.cellAlignPair(table, lines)
		return tableToolbarKey{
			mode:            tableToolbarLine,
			tableID:         sel.id,
			r:               lines,
			rows:            sel.rows,
			index:           sel.index,
			canSort:         !sel.rows && e.Doc.CanSortTable(sel.id),
			hasCustomWidths: table != nil && len(table.Widths) > 0,
			style:           e.Engine.CellsStyle(sel.id, lines),
			align:           align,
			valign:          valign,
			bg:              bg,
			fillOpen:        e.cellFillOpen,
		}
	}
	if cell, ok := e.caretCell(); ok && activeFocus && !e.dragging && e.Anchor == e.Caret && !e.hasCompetingPopup() {
		table, row, col, ok := e.Engine.CellAt(cell.ID)
		if !ok || table == nil {
			return tableToolbarKey{}
		}
		d, ok := e.tableDecoration(table.ID)
		if !ok || col >= len(d.cols)-1 || row >= len(d.rows)-1 {
			return tableToolbarKey{}
		}
		cr := document.CellRange{Row0: row, Col0: col, Row1: row, Col1: col}
		align, valign, bg := e.cellAlignPair(table, cr)
		return tableToolbarKey{
			mode:     tableToolbarMergedCaret,
			tableID:  table.ID,
			cellID:   cell.ID,
			r:        cr,
			align:    align,
			valign:   valign,
			bg:       bg,
			fillOpen: e.cellFillOpen,
		}
	}
	return tableToolbarKey{}
}

func (e *Editor) clampTableToolbarRect(surface ui.Element, rawX, aboveY, belowY, barW float32) (x, y float32) {
	c := ui.Current()
	bounds := e.surfaceBounds(surface)
	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	x = bounds.X + rawX
	if windowW > 0 {
		x = max(8, min(x, max(8, windowW-barW-12)))
	} else {
		x = max(8, x)
	}
	sy := min(max(0, e.Scroll.Y()), e.outlineState.scrollMax)
	top := bounds.Y + sy
	bottom := top + e.viewport
	if e.viewport <= 0 && windowH > 0 {
		bottom = windowH
	}
	y = bounds.Y + aboveY
	if y < top+4 {
		y = bounds.Y + belowY
		if bottom > top && y+40 > bottom-4 {
			y = top + 8
		}
	}
	return x, y
}

func (e *Editor) tableFillPanelPos(barPos func() (float32, float32)) (posX, posY func() float32) {
	c := ui.Current()
	posX = func() float32 {
		bx, _ := barPos()
		windowW := c.Size().Peek().Width
		if windowW > 0 {
			return max(8, min(bx, max(8, windowW-230-12)))
		}
		return max(8, bx)
	}
	posY = func() float32 {
		_, by := barPos()
		windowH := c.Size().Peek().Height
		if windowH > 0 && by+44+130 > windowH-8 && by-134 >= 8 {
			return by - 134
		}
		return by + 44
	}
	return posX, posY
}

// tableToolbar floats over a selected row or column (insert before,
// insert after, align, format, background, delete), over cells selected
// across (merge, split, align, format, background), or over a single
// merged cell holding the caret (split, vertical align, background).
func (e *Editor) tableToolbar(surface ui.Element, layoutUpdate *ui.Signal[uint64], st tableToolbarKey) {
	switch st.mode {
	case tableToolbarCells:
		e.cellToolbar(surface, layoutUpdate, st)
	case tableToolbarLine:
		e.lineToolbar(surface, layoutUpdate, st)
	case tableToolbarMergedCaret:
		e.mergedCellToolbar(surface, layoutUpdate, st)
	default:
		e.tableDanger, e.cellFillOpen, e.cellAlignOpen, e.cellVAlignOpen = false, false, false, false
	}
}

func (e *Editor) lineToolbar(surface ui.Element, layoutUpdate *ui.Signal[uint64], st tableToolbarKey) {
	before, after, remove := i18n.T("在左侧插入列"), i18n.T("在右侧插入列"), i18n.T("删除列")
	beforeIcon, afterIcon := iconInsertLeft, iconInsertRight
	if st.rows {
		before, after, remove = i18n.T("在上方插入行"), i18n.T("在下方插入行"), i18n.T("删除行")
		beforeIcon, afterIcon = iconInsertAbove, iconInsertBelow
	}
	barW := float32(254)
	if st.canSort {
		barW += 67
	}
	if st.hasCustomWidths {
		barW += 30
	}
	barPos := func() (float32, float32) {
		layoutUpdate.Get()
		d, ok := e.tableDecoration(st.tableID)
		if !ok {
			return 8, 8
		}
		if st.rows {
			idx := min(max(0, st.index), max(0, len(d.rows)-2))
			below := d.rows[min(idx+1, len(d.rows)-1)] + 6
			return e.clampTableToolbarRect(surface, d.rect.X, d.rows[idx]-46, below, barW)
		}
		idx := min(max(0, st.index), max(0, len(d.cols)-2))
		above := d.rect.Y - tableBarGap - tableBar - 46
		below := d.rect.Y + d.rect.H + 6
		return e.clampTableToolbarRect(surface, d.cols[idx], above, below, barW)
	}
	posX := func() float32 { x, _ := barPos(); return x }
	posY := func() float32 { _, y := barPos(); return y }
	fillX, fillY := e.tableFillPanelPos(barPos)

	themedOverlay(func() {
		bar := ui.Row().Key("table-toolbar").Style(style.Position(style.Absolute), style.Left(posX), style.Top(posY), style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center))
		e.popover(bar).Children(func() {
			insert := func(at int) {
				id, rows := st.tableID, st.rows
				e.tableSel, e.tableDanger = tableSelection{}, false
				e.Engine.TableInsert(id, rows, at)
				e.sync()
				e.RequestFocus, e.reveal = true, true
			}
			markButton(e.page, "table:before", beforeIcon, before, false).OnClick(func() {
				insert(st.index)
			})
			markButton(e.page, "table:after", afterIcon, after, false).OnClick(func() {
				insert(st.index + 1)
			})
			e.cellFillButton()
			ui.Box().Style(style.Width(1), style.Height(20)).Style(style.Background(style.Palette.Border))
			markButton(e.page, "table:bold", iconBold, i18n.T("加粗"), st.style.Bold).OnClick(func() {
				e.Engine.ToggleCells(st.tableID, st.r, "bold")
				e.sync()
				e.Focus()
			})
			e.cellAlignButtons(surface, "table", st.tableID, st.r, st.align)
			e.cellVAlignButtons(surface, "table", st.tableID, st.r, st.valign)
			if st.canSort {
				ui.Box().Style(style.Width(1), style.Height(20)).Style(style.Background(style.Palette.Border))
				// A column sorts the rows below the header by it.
				for _, s := range []struct {
					key, tip string
					icon     *ui.SVG
					desc     bool
				}{{"table:sort-up", i18n.T("按此列升序排序"), iconSortUp, false}, {"table:sort-down", i18n.T("按此列降序排序"), iconSortDown, true}} {
					markButton(e.page, s.key, s.icon, s.tip, false).OnClick(func() {
						id, col := st.tableID, st.index
						e.tableSel, e.tableDanger = tableSelection{}, false
						e.Engine.SortTable(id, col, s.desc)
						e.sync()
						e.Focus()
					})
				}
			}
			if st.hasCustomWidths {
				markButton(e.page, "table:auto-widths", iconRotateCcw, i18n.T("恢复自动列宽"), false).OnClick(func() {
					e.Engine.SetWidths(st.tableID, nil)
					e.sync()
					e.Focus()
				})
			}
			ui.Box().Style(style.Width(1), style.Height(20)).Style(style.Background(style.Palette.Border))
			del := ui.ButtonBase().Key("table:delete").Style(style.Width(24), style.Height(24)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(remove).Tooltip(remove + " (⌫)").KeepFocus()
			del.OnHover(func(in bool) {
				e.tableDanger = in
				e.repaintSurfaces()
			})
			del.Style(style.Hover(style.Background(e.page.DangerCell)))
			del.Children(func() {
				ui.Icon(iconTrash).Style(style.FontSize(18), style.TextColor(e.page.Danger))
			})
			del.OnClick(func() {
				e.deleteTableLine()
			})
		})
		e.cellFillPanel(fillX, fillY, st.tableID, st.r, "")
	})
}

func (e *Editor) cellAlignButtons(surface ui.Element, prefix, tableID string, r document.CellRange, cur string) {
	c := ui.Current()
	icon := iconAlignLeft
	if cur == "center" {
		icon = iconAlignCenter
	} else if cur == "right" {
		icon = iconAlignRight
	}
	was := e.cellAlignOpen
	shown := ui.NewSignal(was)
	parts := ui.MenuBase(shown)
	b := parts.Trigger
	b.Key(prefix+":align").Style(style.Width(34), style.Height(24), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(e.page.Hover))).Label(i18n.T("水平对齐")).Tooltip(i18n.T("水平对齐")).KeepFocus()
	if was {
		b.Style(style.Background(e.page.Hover))
	}
	opts := GlassPopoverMenuButtonOptions(c.Theme(), e.page, ui.PopoverMenuButtonOptions{Open: shown})
	GlassPopupPage(parts, opts, func() Page { return e.page }, nil, nil, func(m *PopupMenu) {
		for _, a := range []struct {
			icon      *ui.SVG
			name, val string
		}{
			{iconAlignLeft, i18n.T("左对齐"), "left"},
			{iconAlignCenter, i18n.T("居中对齐"), "center"},
			{iconAlignRight, i18n.T("右对齐"), "right"},
		} {
			checked := cur == a.val || (a.val == "left" && cur == "")
			GlassCheckMenuItem(m, a.icon, a.name, checked).OnClick(func() {
				e.Engine.SetCellAlign(tableID, r, a.val)
				e.sync()
				e.Focus()
			})
		}
	})
	ui.Watch(shown.Get, func(on, prev bool) {
		e.cellAlignOpen = on
		if on && !prev {
			DismissNativeIME()
			e.cellFillOpen = false
		}
		if !on && prev && !e.focused {
			surface.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
	b.Children(func() {
		ui.Row().Style(style.Grow(1), style.Gap(2), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(16), style.TextColor(e.page.CodeText))
			ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(e.page.Placeholder))
		})
	})
}

func (e *Editor) cellVAlignButtons(surface ui.Element, prefix, tableID string, r document.CellRange, cur string) {
	c := ui.Current()
	icon := iconAlignTop
	if cur == "middle" {
		icon = iconAlignMiddle
	} else if cur == "bottom" {
		icon = iconAlignBottom
	}
	was := e.cellVAlignOpen
	shown := ui.NewSignal(was)
	parts := ui.MenuBase(shown)
	b := parts.Trigger
	b.Key(prefix+":valign").Style(style.Width(34), style.Height(24), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(e.page.Hover))).Label(i18n.T("垂直对齐")).Tooltip(i18n.T("垂直对齐")).KeepFocus()
	if was {
		b.Style(style.Background(e.page.Hover))
	}
	opts := GlassPopoverMenuButtonOptions(c.Theme(), e.page, ui.PopoverMenuButtonOptions{Open: shown})
	GlassPopupPage(parts, opts, func() Page { return e.page }, nil, nil, func(m *PopupMenu) {
		for _, va := range []struct {
			icon      *ui.SVG
			name, val string
		}{
			{iconAlignTop, i18n.T("顶部对齐"), ""},
			{iconAlignMiddle, i18n.T("垂直居中"), "middle"},
			{iconAlignBottom, i18n.T("底部对齐"), "bottom"},
		} {
			GlassCheckMenuItem(m, va.icon, va.name, cur == va.val).OnClick(func() {
				e.Engine.SetCellVAlign(tableID, r, va.val)
				e.sync()
				e.Focus()
			})
		}
	})
	ui.Watch(shown.Get, func(on, prev bool) {
		e.cellVAlignOpen = on
		if on && !prev {
			DismissNativeIME()
			e.cellFillOpen = false
		}
		if !on && prev && !e.focused {
			surface.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
	b.Children(func() {
		ui.Row().Style(style.Grow(1), style.Gap(2), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(16), style.TextColor(e.page.CodeText))
			ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(e.page.Placeholder))
		})
	})
}

// mergedCellToolbar floats over a single merged cell holding the caret so
// users can split (unmerge) it or adjust vertical alignment directly.
func (e *Editor) mergedCellToolbar(surface ui.Element, layoutUpdate *ui.Signal[uint64], st tableToolbarKey) {
	const barW = float32(110)
	barPos := func() (float32, float32) {
		layoutUpdate.Get()
		d, ok := e.tableDecoration(st.tableID)
		if !ok || st.r.Col0 >= len(d.cols)-1 || st.r.Row0 >= len(d.rows)-1 {
			return 8, 8
		}
		spanRows := 1
		if cell := e.blockByID(st.cellID); cell != nil {
			_, spanRows = document.Span(cell)
		}
		above := d.rows[st.r.Row0] - 46
		below := d.rows[min(st.r.Row0+spanRows, len(d.rows)-1)] + 6
		return e.clampTableToolbarRect(surface, d.cols[st.r.Col0], above, below, barW)
	}
	posX := func() float32 { x, _ := barPos(); return x }
	posY := func() float32 { _, y := barPos(); return y }
	fillX, fillY := e.tableFillPanelPos(barPos)

	themedOverlay(func() {
		bar := ui.Row().Key("merged-cell-toolbar").Style(style.Position(style.Absolute), style.Left(posX), style.Top(posY), style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center))
		e.popover(bar).Children(func() {
			markButton(e.page, "merged:split", iconSplit, i18n.T("取消合并单元格"), false).OnClick(func() {
				e.Engine.SplitCell(st.cellID)
				e.sync()
				e.Focus()
			})
			e.cellVAlignButtons(surface, "merged", st.tableID, st.r, st.valign)
			e.cellFillButton()
		})
		e.cellFillPanel(fillX, fillY, st.tableID, st.r, st.bg)
	})
}

// cellToolbar floats over cells selected across: merge, split, alignment,
// inline formatting, and background.
func (e *Editor) cellToolbar(surface ui.Element, layoutUpdate *ui.Signal[uint64], st tableToolbarKey) {
	barW := float32(314)
	if !st.single {
		barW += 30
	}
	if st.merged {
		barW += 30
	}
	barPos := func() (float32, float32) {
		layoutUpdate.Get()
		d, ok := e.tableDecoration(st.tableID)
		if !ok || len(d.cols) <= st.r.Col1+1 || len(d.rows) <= st.r.Row1+1 {
			return 8, 8
		}
		above := d.rows[st.r.Row0] - 46
		below := d.rows[min(st.r.Row1+1, len(d.rows)-1)] + 6
		return e.clampTableToolbarRect(surface, d.cols[st.r.Col0], above, below, barW)
	}
	posX := func() float32 { x, _ := barPos(); return x }
	posY := func() float32 { _, y := barPos(); return y }
	fillX, fillY := e.tableFillPanelPos(barPos)

	themedOverlay(func() {
		bar := ui.Row().Key("cell-toolbar").Style(style.Position(style.Absolute), style.Left(posX), style.Top(posY), style.Height(40), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center))
		e.popover(bar).Children(func() {
			if !st.single {
				markButton(e.page, "cell:merge", iconMerge, i18n.T("合并单元格"), false).OnClick(func() {
					e.Engine.MergeCells(st.tableID, st.r)
					e.sync()
					e.Focus()
				})
			}
			if st.merged {
				markButton(e.page, "cell:split", iconSplit, i18n.T("拆分单元格"), false).OnClick(func() {
					table := e.blockByID(st.tableID)
					if table == nil {
						return
					}
					e.Engine.Edit(func() {
						for ri := st.r.Row0; ri <= st.r.Row1 && ri < len(table.Children); ri++ {
							for ci := st.r.Col0; ci <= st.r.Col1 && ci < len(table.Children[ri].Children); ci++ {
								if cell := table.Children[ri].Children[ci]; cell.ColSpan > 1 || cell.RowSpan > 1 {
									e.Engine.SplitCell(cell.ID)
								}
							}
						}
					})
					e.sync()
					e.Focus()
				})
			}
			e.cellFillButton()
			ui.Box().Style(style.Width(1), style.Height(20)).Style(style.Background(style.Palette.Border))
			e.cellAlignButtons(surface, "cell", st.tableID, st.r, st.align)
			e.cellVAlignButtons(surface, "cell", st.tableID, st.r, st.valign)
			ui.Box().Style(style.Width(1), style.Height(20)).Style(style.Background(style.Palette.Border))
			toggle := func(key string, icon *ui.SVG, tip, mark string, on bool) {
				markButton(e.page, key, icon, tip, on).OnClick(func() {
					e.Engine.ToggleCells(st.tableID, st.r, mark)
					e.sync()
					e.Focus()
				})
			}
			toggle("cell:bold", iconBold, i18n.T("加粗 (⌘B)"), "bold", st.style.Bold)
			toggle("cell:italic", iconItalic, i18n.T("倾斜 (⌘I)"), "italic", st.style.Italic)
			toggle("cell:underline", iconUnderline, i18n.T("下划线 (⌘U)"), "underline", st.style.Underline)
			toggle("cell:strike", iconStrike, i18n.T("删除线 (⇧⌘X)"), "strike", st.style.Strike)
			toggle("cell:code", iconCode, i18n.T("行内代码 (⌘E)"), "code", st.style.Code)
			markButton(e.page, "cell:clear", iconRemoveFormatting, i18n.T("清除样式"), false).OnClick(func() {
				e.Engine.ClearCellsFormatting(st.tableID, st.r)
				e.sync()
				e.Focus()
			})
		})
		e.cellFillPanel(fillX, fillY, st.tableID, st.r, st.bg)
	})
}

// MergeSelectedCells merges the cells the selection runs across.
func (e *Editor) MergeSelectedCells() {
	if id, r, ok := e.cellRange(); ok {
		e.Engine.MergeCells(id, r)
		e.sync()
	}
}

// SplitCaretCell splits the merged cell holding the caret.
func (e *Editor) SplitCaretCell() {
	if cell, ok := e.caretCell(); ok {
		e.Engine.SplitCell(cell.ID)
		e.sync()
	}
}

// SortCaretColumn sorts the table holding the caret by the caret's column.
// It reports whether there was a table it could sort.
func (e *Editor) SortCaretColumn(descending bool) bool {
	cell, ok := e.caretCell()
	if !ok {
		return false
	}
	table, _, col, ok := e.Engine.CellAt(cell.ID)
	if !ok || !e.Doc.CanSortTable(table.ID) {
		return false
	}
	e.Engine.SortTable(table.ID, col, descending)
	e.sync()
	return true
}
