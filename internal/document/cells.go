package document

import "strings"

// Cell styles and merged cells. A merged cell keeps every cell of the grid: the top left one spans the
// others, which stay empty and out of the text, so rows stay rectangular.

// CellRange is a rectangle of a table's cells, inclusive.
type CellRange struct {
	Row0, Col0, Row1, Col1 int
}

// table is block id when it is a table.
func (e *Engine) table(id string) *Block {
	if parent, index := e.find(id); parent != nil && (*parent)[index].Kind == "table" {
		return (*parent)[index]
	}
	return nil
}

// CellAt finds a cell: its table and position.
func (d *Document) CellAt(cellID string) (table *Block, row, col int, ok bool) {
	var walk func([]*Block) bool
	walk = func(blocks []*Block) bool {
		for _, b := range blocks {
			if b.Kind == "table" {
				for r, tr := range b.Children {
					for c, cell := range tr.Children {
						if cell.ID == cellID {
							table, row, col, ok = b, r, c, true
							return true
						}
					}
				}
				continue
			}
			if walk(b.Children) {
				return true
			}
		}
		return false
	}
	walk(d.Blocks)
	return
}

// Expand grows r until no merged cell crosses its edge.
func Expand(table *Block, r CellRange) CellRange {
	for {
		grown := r
		for ri, row := range table.Children {
			for ci, cell := range row.Children {
				cols, rows := Span(cell)
				r1, c1 := ri+rows-1, ci+cols-1
				if ri <= grown.Row1 && r1 >= grown.Row0 && ci <= grown.Col1 && c1 >= grown.Col0 {
					grown.Row0, grown.Col0 = min(grown.Row0, ri), min(grown.Col0, ci)
					grown.Row1, grown.Col1 = max(grown.Row1, r1), max(grown.Col1, c1)
				}
			}
		}
		if grown == r {
			return r
		}
		r = grown
	}
}

// SetCellBackground fills the cells of r in table id; "" clears.
func (e *Engine) SetCellBackground(id string, r CellRange, name string) {
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				row.Children[ci].Background = name
			}
		}
	})
}

// SetCellAlign sets horizontal alignment ("", "left", "center", "right")
// for all cells in r of table id.
func (e *Engine) SetCellAlign(id string, r CellRange, align string) {
	if align == "left" {
		align = ""
	}
	if align != "" && align != "center" && align != "right" {
		return
	}
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				row.Children[ci].Align = align
			}
		}
	})
}

// SetCellVAlign sets vertical alignment ("", "top", "middle", "bottom")
// for all cells in r of table id.
func (e *Engine) SetCellVAlign(id string, r CellRange, valign string) {
	if valign == "top" {
		valign = ""
	}
	if valign != "" && valign != "middle" && valign != "bottom" {
		return
	}
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				row.Children[ci].VAlign = valign
			}
		}
	})
}

// CellsStyle returns the common inline styles shared across all non-empty
// uncovered cells in r of table id.
func (e *Engine) CellsStyle(id string, r CellRange) Style {
	table := e.table(id)
	if table == nil {
		return Style{}
	}
	covered := CoveredCells(table)
	var common Style
	seen := false
	for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
		row := table.Children[ri]
		for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
			cell := row.Children[ci]
			if covered[cell] {
				continue
			}
			for _, run := range cell.Runs {
				if run.Text == "" && !run.IsImage() {
					continue
				}
				if !seen {
					common = run.Style
					seen = true
					continue
				}
				common.Bold = common.Bold && run.Style.Bold
				common.Italic = common.Italic && run.Style.Italic
				common.Underline = common.Underline && run.Style.Underline
				common.Strike = common.Strike && run.Style.Strike
				common.Code = common.Code && run.Style.Code
				common.Kbd = common.Kbd && run.Style.Kbd
				if common.Color != run.Style.Color {
					common.Color = ""
				}
				if common.Highlight != run.Style.Highlight {
					common.Highlight = ""
				}
			}
		}
	}
	return common
}

// ToggleCells toggles an inline style mark across all uncovered cells in r.
func (e *Engine) ToggleCells(id string, r CellRange, mark string) {
	if e.ReadOnly {
		return
	}
	st := e.CellsStyle(id, r)
	if mark == "highlight" {
		next := "light-yellow"
		if st.Highlight != "" {
			next = ""
		}
		e.SetCellsTextColor(id, r, nil, &next)
		return
	}
	get := func(s *Style) *bool {
		switch mark {
		case "bold":
			return &s.Bold
		case "italic":
			return &s.Italic
		case "underline":
			return &s.Underline
		case "strike":
			return &s.Strike
		case "kbd":
			return &s.Kbd
		case "code":
			return &s.Code
		default:
			return nil
		}
	}
	if get(&st) == nil {
		return
	}
	on := !*get(&st)
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		covered := CoveredCells(table)
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				cell := row.Children[ci]
				if covered[cell] || len(cell.Runs) == 0 {
					continue
				}
				runs := make([]Run, len(cell.Runs))
				for i, run := range cell.Runs {
					*get(&run.Style) = on
					if on {
						switch mark {
						case "kbd":
							run.Style.Code = false
						case "code":
							run.Style.Kbd = false
						}
					}
					runs[i] = run
				}
				cell.Runs = Compact(runs)
			}
		}
	})
}

// SetCellsTextColor sets text color and/or highlight across all uncovered cells in r.
func (e *Engine) SetCellsTextColor(id string, r CellRange, color, highlight *string) {
	if e.ReadOnly {
		return
	}
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		covered := CoveredCells(table)
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				cell := row.Children[ci]
				if covered[cell] || len(cell.Runs) == 0 {
					continue
				}
				runs := make([]Run, len(cell.Runs))
				for i, run := range cell.Runs {
					if color != nil {
						run.Style.Color = *color
					}
					if highlight != nil {
						run.Style.Highlight = *highlight
					}
					runs[i] = run
				}
				cell.Runs = Compact(runs)
			}
		}
	})
}

// ClearCellsFormatting clears inline styles across all uncovered cells in r.
func (e *Engine) ClearCellsFormatting(id string, r CellRange) {
	if e.ReadOnly {
		return
	}
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		covered := CoveredCells(table)
		for ri := max(0, r.Row0); ri <= min(r.Row1, len(table.Children)-1); ri++ {
			row := table.Children[ri]
			for ci := max(0, r.Col0); ci <= min(r.Col1, len(row.Children)-1); ci++ {
				cell := row.Children[ci]
				if covered[cell] || len(cell.Runs) == 0 {
					continue
				}
				runs := make([]Run, len(cell.Runs))
				for i, run := range cell.Runs {
					run.Style = Style{NoMath: run.Style.NoMath}
					runs[i] = run
				}
				cell.Runs = Compact(runs)
			}
		}
	})
}

// MergeCells merges r, grown over merged cells it crosses, into its top
// left cell; their texts join on separate lines.
func (e *Engine) MergeCells(id string, r CellRange) {
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		r = Expand(table, r)
		if r.Row0 == r.Row1 && r.Col0 == r.Col1 {
			return
		}
		anchor := table.Children[r.Row0].Children[r.Col0]
		runs := anchor.Runs
		comments := anchor.Comments
		for ri := r.Row0; ri <= r.Row1; ri++ {
			for ci := r.Col0; ci <= r.Col1; ci++ {
				cell := table.Children[ri].Children[ci]
				if cell == anchor {
					continue
				}
				if cell.Text() != "" || len(cell.Comments) > 0 {
					if len(runs) > 0 && strings.TrimSpace(blockText(runs)) != "" && cell.Text() != "" {
						runs = append(runs, Run{Text: "\n"})
					}
					if len(cell.Comments) > 0 {
						comments = MergeComments(comments, Len(blockText(runs)), cell.Comments)
					}
					runs = append(runs, cell.Runs...)
				}
				cell.Runs, cell.Comments, cell.ColSpan, cell.RowSpan = nil, nil, 0, 0
			}
		}
		anchor.Runs = Compact(runs)
		anchor.Comments = comments
		anchor.ColSpan, anchor.RowSpan = r.Col1-r.Col0+1, r.Row1-r.Row0+1
		e.FocusBlock(anchor.ID)
	})
}

// SplitCell undoes the merge of cell id; the cells it covered come back
// empty.
func (e *Engine) SplitCell(cellID string) {
	e.Edit(func() {
		if _, _, _, ok := e.Doc.CellAt(cellID); !ok {
			return
		}
		if parent, index := e.find(cellID); parent != nil {
			cell := (*parent)[index]
			cell.ColSpan, cell.RowSpan = 0, 0
		}
		e.FocusBlock(cellID)
	})
}

// MoveTableRow reorders row from to index to within table id as one history
// step, normalizing any multi-row cell spans afterwards.
func (e *Engine) MoveTableRow(id string, from, to int) {
	e.Edit(func() {
		table := e.table(id)
		if table == nil {
			return
		}
		n := len(table.Children)
		if from < 0 || from >= n {
			return
		}
		to = max(0, min(to, n-1))
		if from == to {
			return
		}
		row := table.Children[from]
		rest := append(append([]*Block(nil), table.Children[:from]...), table.Children[from+1:]...)
		table.Children = append(append(append([]*Block(nil), rest[:to]...), row), rest[to:]...)
		normalizeSpans(table)
		if len(row.Children) > 0 {
			e.FocusBlock(row.Children[0].ID)
		}
	})
}

// MoveTableColumn reorders column from to index to within table id as one
// history step, moving column widths in lockstep and normalizing merged spans.
func (e *Engine) MoveTableColumn(id string, from, to int) {
	e.Edit(func() {
		table := e.table(id)
		if table == nil || len(table.Children) == 0 {
			return
		}
		cols := len(table.Children[0].Children)
		if from < 0 || from >= cols {
			return
		}
		to = max(0, min(to, cols-1))
		if from == to {
			return
		}
		for _, row := range table.Children {
			if len(row.Children) != cols {
				continue
			}
			cell := row.Children[from]
			rest := append(append([]*Block(nil), row.Children[:from]...), row.Children[from+1:]...)
			row.Children = append(append(append([]*Block(nil), rest[:to]...), cell), rest[to:]...)
		}
		if len(table.Widths) == cols {
			w := table.Widths[from]
			rest := append(append([]float32(nil), table.Widths[:from]...), table.Widths[from+1:]...)
			table.Widths = append(append(append([]float32(nil), rest[:to]...), w), rest[to:]...)
		}
		normalizeSpans(table)
		if len(table.Children[0].Children) > to {
			e.FocusBlock(table.Children[0].Children[to].ID)
		}
	})
}

// shiftSpans keeps merged cells whole when a row (rows) or column is
// inserted (delta 1) or deleted (delta -1) at line at, before the change.
// A merge the line passes through grows or shrinks; a deleted line that
// holds a merge's anchor hands it to the next cell down or right.
func shiftSpans(table *Block, rows bool, at, delta int) {
	for ri, row := range table.Children {
		for ci, cell := range row.Children {
			cols, span := Span(cell)
			start, length := ri, span
			if !rows {
				start, length = ci, cols
			}
			if length == 1 {
				continue
			}
			grow := func(n int) {
				if rows {
					cell.RowSpan = n
				} else {
					cell.ColSpan = n
				}
			}
			switch {
			case delta > 0 && start < at && at < start+length:
				grow(length + 1)
			case delta < 0 && start < at && at < start+length:
				grow(length - 1)
			case delta < 0 && start == at:
				// The anchor's line goes: the next cell takes over.
				var next *Block
				if rows && ri+1 < len(table.Children) {
					next = table.Children[ri+1].Children[ci]
				} else if !rows && ci+1 < len(row.Children) {
					next = row.Children[ci+1]
				}
				if next != nil {
					next.Runs, next.Background = cell.Runs, cell.Background
					next.Align, next.VAlign = cell.Align, cell.VAlign
					next.ColSpan, next.RowSpan = cell.ColSpan, cell.RowSpan
					if rows {
						next.RowSpan = length - 1
					} else {
						next.ColSpan = length - 1
					}
				}
				cell.ColSpan, cell.RowSpan = 0, 0
			}
		}
	}
}

// normalizeSpans makes merged cells valid after any reshaping: inside the
// table, not overlapping, and with the cells they cover empty.
func normalizeSpans(table *Block) {
	taken := map[[2]int]bool{}
	for ri, row := range table.Children {
		for ci, cell := range row.Children {
			if taken[[2]int{ri, ci}] {
				cell.ColSpan, cell.RowSpan, cell.Runs, cell.Comments = 0, 0, nil, nil
				continue
			}
			cols, rows := Span(cell)
			cols = min(cols, len(row.Children)-ci)
			rows = min(rows, len(table.Children)-ri)
			// Shrink rather than overlap a merge found earlier.
			for rr := ri; rr < ri+rows; rr++ {
				for cc := ci; cc < ci+cols; cc++ {
					if (rr != ri || cc != ci) && taken[[2]int{rr, cc}] {
						cols, rows = 1, 1
					}
				}
			}
			cell.ColSpan, cell.RowSpan = 0, 0
			if cols > 1 {
				cell.ColSpan = cols
			}
			if rows > 1 {
				cell.RowSpan = rows
			}
			for rr := ri; rr < ri+rows; rr++ {
				for cc := ci; cc < ci+cols; cc++ {
					taken[[2]int{rr, cc}] = true
				}
			}
		}
	}
}

// sliceTableRange builds a standalone table block containing the cells of r
// from table, preserving runs, comments, alignment, background, spans, and
// proportional column widths.
func sliceTableRange(table *Block, r CellRange) *Block {
	if table == nil || len(table.Children) == 0 {
		return nil
	}
	r0 := max(0, r.Row0)
	r1 := min(r.Row1, len(table.Children)-1)
	if r0 > r1 {
		return nil
	}
	cols := len(table.Children[0].Children)
	c0 := max(0, r.Col0)
	c1 := min(r.Col1, cols-1)
	if c0 > c1 {
		return nil
	}
	out := &Block{ID: NewID(), Kind: "table"}
	if len(table.Widths) == cols {
		out.Widths = append([]float32(nil), table.Widths[c0:c1+1]...)
	}
	for ri := r0; ri <= r1; ri++ {
		srcRow := table.Children[ri]
		row := &Block{ID: NewID(), Kind: "row"}
		for ci := c0; ci <= c1; ci++ {
			if ci < len(srcRow.Children) {
				cell := srcRow.Children[ci].Clone()
				cell.ID = NewID()
				row.Children = append(row.Children, cell)
			} else {
				row.Children = append(row.Children, NewBlock("cell", ""))
			}
		}
		out.Children = append(out.Children, row)
	}
	normalizeSpans(out)
	return out
}

// pasteTableIntoCell pastes src (a table block) into the table containing
// dstCellID, anchored at that cell. The destination table grows rows/columns
// automatically when needed, and cell runs, styles, alignments, backgrounds,
// and spans are preserved.
func (e *Engine) pasteTableIntoCell(dstCellID string, src *Block) bool {
	if src == nil || src.Kind != "table" || len(src.Children) == 0 {
		return false
	}
	dstTable, dstRow, dstCol, ok := e.Doc.CellAt(dstCellID)
	if !ok || dstTable == nil || len(dstTable.Children) == 0 {
		return false
	}
	srcRows := len(src.Children)
	srcCols := 0
	for _, sr := range src.Children {
		if len(sr.Children) > srcCols {
			srcCols = len(sr.Children)
		}
	}
	if srcRows == 0 || srcCols == 0 {
		return false
	}

	dstCols := len(dstTable.Children[0].Children)
	needCols := dstCol + srcCols
	if needCols > dstCols {
		addCols := needCols - dstCols
		for _, row := range dstTable.Children {
			for k := 0; k < addCols; k++ {
				row.Children = append(row.Children, NewBlock("cell", ""))
			}
		}
		if len(dstTable.Widths) == dstCols && dstCols > 0 {
			sum := float32(0)
			for _, w := range dstTable.Widths {
				sum += w
			}
			avg := sum / float32(dstCols)
			for k := 0; k < addCols; k++ {
				dstTable.Widths = append(dstTable.Widths, avg)
			}
		}
		dstCols = needCols
	}

	needRows := dstRow + srcRows
	for len(dstTable.Children) < needRows {
		row := &Block{ID: NewID(), Kind: "row"}
		for c := 0; c < dstCols; c++ {
			row.Children = append(row.Children, NewBlock("cell", ""))
		}
		dstTable.Children = append(dstTable.Children, row)
	}

	// Unmerge any existing spans in dstTable that intersect the target region.
	endRow, endCol := dstRow+srcRows-1, dstCol+srcCols-1
	for ri, row := range dstTable.Children {
		for ci, cell := range row.Children {
			sc, sr := Span(cell)
			if sc == 1 && sr == 1 {
				continue
			}
			if ri <= endRow && ri+sr-1 >= dstRow && ci <= endCol && ci+sc-1 >= dstCol {
				cell.ColSpan, cell.RowSpan = 0, 0
			}
		}
	}

	for r := 0; r < srcRows; r++ {
		sr := src.Children[r]
		for c := 0; c < srcCols; c++ {
			dstCell := dstTable.Children[dstRow+r].Children[dstCol+c]
			if c < len(sr.Children) {
				sc := sr.Children[c]
				dstCell.Runs = Compact(append([]Run(nil), sc.Runs...))
				dstCell.Comments = append([]InlineComment(nil), sc.Comments...)
				dstCell.Align = sc.Align
				dstCell.VAlign = sc.VAlign
				dstCell.Background = sc.Background
				dstCell.ColSpan = sc.ColSpan
				dstCell.RowSpan = sc.RowSpan
			} else {
				dstCell.Runs, dstCell.Comments = nil, nil
				dstCell.Align, dstCell.VAlign, dstCell.Background = "", "", ""
				dstCell.ColSpan, dstCell.RowSpan = 0, 0
			}
		}
	}

	normalizeSpans(dstTable)
	covered := CoveredCells(dstTable)
	focusID := dstTable.Children[dstRow].Children[dstCol].ID
	for r := endRow; r >= dstRow; r-- {
		found := false
		for c := endCol; c >= dstCol; c-- {
			cell := dstTable.Children[r].Children[c]
			if !covered[cell] {
				focusID = cell.ID
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	e.FocusBlock(focusID)
	if leaf, ok := e.LeafByID(focusID); ok {
		e.Anchor, e.Caret = leaf.End, leaf.End
	}
	return true
}
