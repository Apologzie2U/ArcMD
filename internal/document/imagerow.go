package document

import (
	"net/url"
	"path"
	"strings"
)

// MaxColumns is the maximum number of columns a columns block may hold.
const MaxColumns = 5

func cleanMediaURL(raw string) string {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if decoded, err := url.PathUnescape(clean); err == nil {
		clean = decoded
	}
	return strings.ReplaceAll(clean, `\`, "/")
}

// IsPictureBlock reports whether b is a plain picture image block (excluding
// embedded whiteboards, PDFs, EPUBs, and HTML books stored as Kind "image").
func IsPictureBlock(b *Block) bool {
	if b == nil || b.Kind != "image" {
		return false
	}
	low := strings.ToLower(path.Base(cleanMediaURL(b.URL)))
	for _, suffix := range []string{".excalidraw.svg", ".excalidraw", ".pdf", ".epub", ".html", ".htm"} {
		if len(low) > len(suffix) && strings.HasSuffix(low, suffix) {
			return false
		}
	}
	return true
}

// IsImageRow reports whether b is a multi-column block whose columns each hold
// a single plain picture block.
func IsImageRow(b *Block) bool {
	if b == nil || b.Kind != "columns" || len(b.Children) < 2 {
		return false
	}
	for _, col := range b.Children {
		if col == nil || col.Kind != "column" || len(col.Children) != 1 || !IsPictureBlock(col.Children[0]) {
			return false
		}
	}
	return true
}

func clearPicturePlacement(b *Block) {
	if IsPictureBlock(b) {
		b.ImageWidth = 0
		b.ImageHeight = 0
		b.Align = ""
	}
}

func (e *Engine) findBlockInColumns(id string) (cols *Block, topIdx, colIdx, childIdx int) {
	for ti, top := range e.Doc.Blocks {
		if top.Kind != "columns" {
			continue
		}
		for ci, col := range top.Children {
			for bi, child := range col.Children {
				if child.ID == id {
					return top, ti, ci, bi
				}
			}
		}
	}
	return nil, -1, -1, -1
}

func (e *Engine) detachBlockForMove(id string) (blk *Block, unwrappedAt, unwrappedDelta int, ok bool) {
	if i := e.topIndex(id); i >= 0 {
		blk = e.Doc.Blocks[i]
		e.Doc.Blocks = append(e.Doc.Blocks[:i], e.Doc.Blocks[i+1:]...)
		return blk, i, -1, true
	}
	cols, topIdx, colIdx, childIdx := e.findBlockInColumns(id)
	if cols == nil {
		return nil, -1, 0, false
	}
	col := cols.Children[colIdx]
	blk = col.Children[childIdx]
	col.Children = append(col.Children[:childIdx], col.Children[childIdx+1:]...)
	if len(col.Children) == 0 {
		cols.Children = append(cols.Children[:colIdx], cols.Children[colIdx+1:]...)
		if len(cols.Children) == 1 {
			rem := cols.Children[0].Children
			e.Doc.Blocks = append(append(append([]*Block(nil), e.Doc.Blocks[:topIdx]...), rem...), e.Doc.Blocks[topIdx+1:]...)
			return blk, topIdx, len(rem) - 1, true
		}
		if IsImageRow(cols) {
			cols.Widths = nil
		} else if len(cols.Widths) == len(cols.Children)+1 {
			cols.Widths = append(cols.Widths[:colIdx], cols.Widths[colIdx+1:]...)
		}
	}
	return blk, -1, 0, true
}

func (e *Engine) moveColumnLocked(cols *Block, fromCol, toCol int) bool {
	n := len(cols.Children)
	if fromCol < 0 || fromCol >= n || toCol < 0 || toCol >= n || fromCol == toCol {
		return false
	}
	col := cols.Children[fromCol]
	cols.Children = append(cols.Children[:fromCol], cols.Children[fromCol+1:]...)
	cols.Children = append(append(append([]*Block(nil), cols.Children[:toCol]...), col), cols.Children[toCol:]...)
	if len(cols.Widths) == n {
		w := cols.Widths[fromCol]
		cols.Widths = append(cols.Widths[:fromCol], cols.Widths[fromCol+1:]...)
		cols.Widths = append(append(append([]float32(nil), cols.Widths[:toCol]...), w), cols.Widths[toCol:]...)
	}
	return true
}

func (e *Engine) hasMovableBlock(id string) bool {
	if e.topIndex(id) >= 0 {
		return true
	}
	cols, _, _, _ := e.findBlockInColumns(id)
	return cols != nil
}

// PlaceSideBySide places sourceID beside targetID (to its left when !right, or
// right when right). If targetID is a top-level block, it wraps both into a
// 2-column row; if targetID is inside or is a columns block, it inserts into
// or reorders within that columns block.
func (e *Engine) PlaceSideBySide(sourceID, targetID string, right bool) bool {
	if e.ReadOnly || sourceID == "" || targetID == "" || sourceID == targetID {
		return false
	}
	if !e.hasMovableBlock(sourceID) {
		return false
	}
	if srcTop := e.topIndex(sourceID); srcTop >= 0 && e.Doc.Blocks[srcTop].Kind == "columns" {
		// Nested columns blocks are invalid per Document.Validate().
		return false
	}

	// Pre-validate target before opening an Edit transaction so failed calls
	// never record an empty undo entry.
	if targetTop := e.topIndex(targetID); targetTop >= 0 {
		tb := e.Doc.Blocks[targetTop]
		if tb.Kind == "columns" {
			colIndex := 0
			if right {
				colIndex = len(tb.Children)
			}
			return e.InsertIntoColumns(sourceID, tb.ID, colIndex)
		}
		changed := false
		e.Edit(func() {
			src, _, _, ok := e.detachBlockForMove(sourceID)
			if !ok {
				return
			}
			ti := e.topIndex(targetID)
			if ti < 0 {
				return
			}
			tgt := e.Doc.Blocks[ti]
			if IsPictureBlock(src) && IsPictureBlock(tgt) {
				clearPicturePlacement(src)
				clearPicturePlacement(tgt)
			}
			leftCol := &Block{ID: NewID(), Kind: "column", Children: []*Block{src}}
			rightCol := &Block{ID: NewID(), Kind: "column", Children: []*Block{tgt}}
			if right {
				leftCol, rightCol = rightCol, leftCol
			}
			cols := &Block{
				ID:       NewID(),
				Kind:     "columns",
				Children: []*Block{leftCol, rightCol},
			}
			e.Doc.Blocks[ti] = cols
			e.FocusBlock(src.ID)
			changed = true
		})
		return changed
	}

	destCols, _, targetCol, _ := e.findBlockInColumns(targetID)
	if destCols == nil {
		return false
	}
	colIndex := targetCol
	if right {
		colIndex++
	}
	return e.InsertIntoColumns(sourceID, destCols.ID, colIndex)
}

// InsertIntoColumns inserts sourceID into columnsID at colIndex (0..len), or
// reorders its column when sourceID already belongs to columnsID.
func (e *Engine) InsertIntoColumns(sourceID, columnsID string, colIndex int) bool {
	if e.ReadOnly || sourceID == "" || columnsID == "" || sourceID == columnsID {
		return false
	}
	if !e.hasMovableBlock(sourceID) {
		return false
	}
	if srcTop := e.topIndex(sourceID); srcTop >= 0 && e.Doc.Blocks[srcTop].Kind == "columns" {
		return false
	}
	ci := e.topIndex(columnsID)
	if ci < 0 || e.Doc.Blocks[ci].Kind != "columns" {
		return false
	}
	dest := e.Doc.Blocks[ci]

	if srcCols, _, srcCol, _ := e.findBlockInColumns(sourceID); srcCols == dest {
		if len(dest.Children[srcCol].Children) == 1 {
			toCol := max(0, min(colIndex, len(dest.Children)))
			if srcCol < toCol {
				toCol--
			}
			toCol = max(0, min(toCol, len(dest.Children)-1))
			if toCol == srcCol {
				return false
			}
			changed := false
			e.Edit(func() {
				if e.moveColumnLocked(dest, srcCol, toCol) {
					e.FocusBlock(sourceID)
					changed = true
				}
			})
			return changed
		}
	}

	if len(dest.Children) >= MaxColumns {
		return false
	}

	changed := false
	e.Edit(func() {
		src, _, _, ok := e.detachBlockForMove(sourceID)
		if !ok {
			return
		}
		di := e.topIndex(columnsID)
		if di < 0 || e.Doc.Blocks[di].Kind != "columns" {
			return
		}
		dest := e.Doc.Blocks[di]
		if len(dest.Children) >= MaxColumns {
			return
		}
		pos := max(0, min(colIndex, len(dest.Children)))
		if IsPictureBlock(src) {
			clearPicturePlacement(src)
		}
		newCol := &Block{ID: NewID(), Kind: "column", Children: []*Block{src}}
		dest.Children = append(append(append([]*Block(nil), dest.Children[:pos]...), newCol), dest.Children[pos:]...)
		if IsImageRow(dest) {
			dest.Widths = nil
		} else if len(dest.Widths) == len(dest.Children)-1 {
			var avg float32
			for _, w := range dest.Widths {
				avg += w
			}
			if avg <= 0 {
				avg = 1
			} else {
				avg /= float32(len(dest.Widths))
			}
			dest.Widths = append(append(append([]float32(nil), dest.Widths[:pos]...), avg), dest.Widths[pos:]...)
		}
		e.FocusBlock(src.ID)
		changed = true
	})
	return changed
}

// MergeBlocksIntoColumns combines 2..MaxColumns top-level blocks into a single
// columns block placed where the first selected block stood.
func (e *Engine) MergeBlocksIntoColumns(ids []string) bool {
	if e.ReadOnly {
		return false
	}
	set := e.exactSet(ids)
	if len(set) < 2 || len(set) > MaxColumns {
		return false
	}
	allPics := true
	for _, idx := range set {
		b := e.Doc.Blocks[idx]
		if b.Kind == "columns" {
			return false
		}
		if !IsPictureBlock(b) {
			allPics = false
		}
	}
	changed := false
	e.Edit(func() {
		columns := make([]*Block, 0, len(set))
		remove := make(map[int]bool, len(set))
		firstIdx := set[0]
		for _, idx := range set {
			b := e.Doc.Blocks[idx]
			if allPics {
				clearPicturePlacement(b)
			}
			columns = append(columns, &Block{ID: NewID(), Kind: "column", Children: []*Block{b}})
			remove[idx] = true
		}
		cols := &Block{
			ID:       NewID(),
			Kind:     "columns",
			Children: columns,
		}
		next := make([]*Block, 0, len(e.Doc.Blocks)-len(set)+1)
		for i, b := range e.Doc.Blocks {
			if i == firstIdx {
				next = append(next, cols)
				continue
			}
			if remove[i] {
				continue
			}
			next = append(next, b)
		}
		e.Doc.Blocks = next
		e.FocusBlock(columns[0].Children[0].ID)
		changed = true
	})
	return changed
}

// ExtractFromColumns moves blockID out of its enclosing columns block into the
// top-level document at topInsertAt (or right after the columns block when < 0).
func (e *Engine) ExtractFromColumns(blockID string, topInsertAt int) bool {
	if e.ReadOnly || blockID == "" {
		return false
	}
	cols, topIdx, _, _ := e.findBlockInColumns(blockID)
	if cols == nil {
		return false
	}
	changed := false
	e.Edit(func() {
		src, unwrappedAt, unwrappedDelta, ok := e.detachBlockForMove(blockID)
		if !ok {
			return
		}
		insertAt := topInsertAt
		if insertAt < 0 {
			if unwrappedAt >= 0 {
				insertAt = topIdx + 1 + unwrappedDelta
			} else {
				insertAt = topIdx + 1
			}
		} else {
			if unwrappedAt >= 0 && insertAt > unwrappedAt {
				insertAt += unwrappedDelta
			}
		}
		insertAt = max(0, min(insertAt, len(e.Doc.Blocks)))
		e.Doc.Blocks = append(append(append([]*Block(nil), e.Doc.Blocks[:insertAt]...), src), e.Doc.Blocks[insertAt:]...)
		e.FocusBlock(src.ID)
		changed = true
	})
	return changed
}

// SplitColumns unwraps columnsID in place, turning every column's children into
// consecutive top-level blocks.
func (e *Engine) SplitColumns(columnsID string) bool {
	if e.ReadOnly || columnsID == "" {
		return false
	}
	topIdx := e.topIndex(columnsID)
	if topIdx < 0 || e.Doc.Blocks[topIdx].Kind != "columns" {
		return false
	}
	changed := false
	e.Edit(func() {
		ti := e.topIndex(columnsID)
		if ti < 0 || e.Doc.Blocks[ti].Kind != "columns" {
			return
		}
		cols := e.Doc.Blocks[ti]
		var extracted []*Block
		for _, col := range cols.Children {
			extracted = append(extracted, col.Children...)
		}
		if len(extracted) == 0 {
			extracted = []*Block{NewBlock("paragraph", "")}
		}
		e.Doc.Blocks = append(append(append([]*Block(nil), e.Doc.Blocks[:ti]...), extracted...), e.Doc.Blocks[ti+1:]...)
		e.FocusBlock(extracted[0].ID)
		changed = true
	})
	return changed
}

// MoveColumnInRow reorders column fromCol to toCol inside columnsID.
func (e *Engine) MoveColumnInRow(columnsID string, fromCol, toCol int) bool {
	if e.ReadOnly || columnsID == "" {
		return false
	}
	ti := e.topIndex(columnsID)
	if ti < 0 || e.Doc.Blocks[ti].Kind != "columns" {
		return false
	}
	cols := e.Doc.Blocks[ti]
	if fromCol < 0 || fromCol >= len(cols.Children) || toCol < 0 || toCol >= len(cols.Children) || fromCol == toCol {
		return false
	}
	changed := false
	e.Edit(func() {
		idx := e.topIndex(columnsID)
		if idx < 0 || e.Doc.Blocks[idx].Kind != "columns" {
			return
		}
		c := e.Doc.Blocks[idx]
		if e.moveColumnLocked(c, fromCol, toCol) {
			if len(c.Children[toCol].Children) > 0 {
				e.FocusBlock(c.Children[toCol].Children[0].ID)
			}
			changed = true
		}
	})
	return changed
}
