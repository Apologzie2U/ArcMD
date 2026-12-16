package editor

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/tex"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// Virtualization activates only on large documents so ordinary notes and
	// resize tests continue to use the exact eager layout path.
	virtualizeLeafThreshold   = 800
	virtualizeTextThreshold   = 120_000
	maxCachedShapes           = 768
	cacheTrimHysteresis       = 128
	virtualOverscanMin        = 1200
	visibleMaterializeMargin  = 200
	overscanMaterializeBudget = 32
	maxMaterializePasses      = 64
)

// runsStamp is a pointer-free 128-bit fingerprint of a block's styled runs so
// thousands of offscreen height hints retain zero heap pointers for GC.
type runsStamp struct {
	lo uint64
	hi uint64
}

func makeRunsStamp(runs []document.Run) runsStamp {
	lo := uint64(14695981039346656037)
	hi := uint64(0x9e3779b97f4a7c15) ^ uint64(len(runs))
	const prime2 = uint64(6364136223846793005)
	lo = fnvMixUint64(lo, uint64(len(runs)))
	for i := range runs {
		r := &runs[i]
		lo = fnvMixStyle(lo, r.Style)
		lo = fnvMixString(lo, r.Text)
		if !r.Image.IsZero() {
			lo = fnvMixInlineImage(lo, r.Image)
			hi ^= fnvMixInlineImage(hi, r.Image)
		}
		hi = (hi^uint64(len(r.Text)))*prime2 + uint64(i+1)
		if r.Style != (document.Style{}) {
			hi ^= fnvMixStyle(hi, r.Style)
		}
		for j := 0; j < len(r.Text); j++ {
			hi = (hi ^ uint64(r.Text[j]) ^ uint64(j+1)<<8) * prime2
		}
	}
	return runsStamp{lo: lo, hi: hi}
}

func fontStamp(f textlayout.Font) uint64 {
	h := uint64(14695981039346656037)
	h = fnvMixString(h, f.Family)
	h = fnvMixString(h, f.Features)
	h = fnvMixUint32(h, math.Float32bits(f.Size))
	h = fnvMixUint32(h, math.Float32bits(f.LineHeight))
	h = fnvMixUint64(h, uint64(f.Weight))
	if f.Italic {
		h = fnvMixByte(h, 1)
	} else {
		h = fnvMixByte(h, 0)
	}
	return h
}

type heightHint struct {
	width    float32
	height   float32
	fontHash uint64
	stamp    runsStamp
	exact    bool
}

type blockMetric struct {
	font       textlayout.Font
	left       float32
	right      float32
	top        float32
	bottom     float32
	gap        float32
	shapeWidth float32
}

func (e *Editor) shouldVirtualize() bool {
	if e.printing {
		return false
	}
	return e.Engine.LeafCount() > virtualizeLeafThreshold || e.Engine.TextLength() > virtualizeTextThreshold
}

func (e *Editor) virtualWindow() (top, bottom float32) {
	vp := e.viewport
	if vp <= 0 {
		vp = 900
	}
	overscan := max(float32(virtualOverscanMin), vp)
	return e.Scroll.Y() - overscan, e.Scroll.Y() + vp + overscan
}

func (e *Editor) nextCacheClock() uint64 {
	e.cacheClock++
	return e.cacheClock
}

func canDeferKind(kind string) bool {
	switch kind {
	case "image", "rule", "columns", "cell":
		return false
	}
	return true
}

func tableStamp(b *document.Block) runsStamp {
	lo := uint64(14695981039346656037)
	hi := uint64(0x9e3779b97f4a7c15) ^ uint64(len(b.Children))
	lo = fnvMixUint64(lo, uint64(len(b.Widths)))
	for _, w := range b.Widths {
		lo = fnvMixUint32(lo, math.Float32bits(w))
	}
	for ri, tr := range b.Children {
		hi = fnvMixUint64(hi, uint64(ri+1)<<8|uint64(len(tr.Children)))
		for _, cell := range tr.Children {
			st := makeRunsStamp(cell.Runs)
			lo = fnvMixUint64(lo, st.lo^uint64(cell.ColSpan)<<16^uint64(cell.RowSpan))
			if cell.VAlign != "" {
				lo = fnvMixUint64(lo, uint64(cell.VAlign[0])<<24)
			}
			hi = fnvMixUint64(hi, st.hi)
		}
	}
	return runsStamp{lo: lo, hi: hi}
}

func (e *Editor) recordTableHeight(b *document.Block, width float32, cols int, stamp runsStamp, innerH float32) {
	if e.heightHints == nil {
		e.heightHints = make(map[string]heightHint, 64)
	}
	meta := uint64(math.Float32bits(e.zoomFactor()))<<32 | uint64(len(b.Children))<<16 | uint64(cols)
	e.heightHints[b.ID] = heightHint{
		width:    width,
		height:   innerH,
		fontHash: meta,
		stamp:    stamp,
		exact:    true,
	}
}

func (e *Editor) estimateTableInnerHeight(b *document.Block, w float32, widths []float32, cols int, stamp runsStamp) float32 {
	z := e.zoomFactor()
	nrows := len(b.Children)
	meta := uint64(math.Float32bits(z))<<32 | uint64(nrows)<<16 | uint64(cols)
	if e.heightHints != nil {
		if hint, ok := e.heightHints[b.ID]; ok && hint.width == w && hint.fontHash == meta && hint.stamp == stamp {
			return max(42*z, hint.height)
		}
	}
	total := float32(0)
	for _, tr := range b.Children {
		rh := float32(42) * z
		for ci, cell := range tr.Children {
			if ci < len(widths) {
				cw := max(24, widths[ci]-28*z)
				lines := 1
				cur := float32(0)
				for _, run := range cell.Runs {
					for _, r := range run.Text {
						if r == '\n' {
							lines++
							cur = 0
							continue
						}
						adv := float32(7.5) * z
						if r >= 0x1100 {
							adv = 14 * z
						}
						if cur+adv > cw && cur > 0 {
							lines++
							cur = adv
						} else {
							cur += adv
						}
					}
				}
				rh = max(rh, float32(lines)*22*z+4*z)
			}
		}
		total += rh
	}
	if e.heightHints == nil {
		e.heightHints = make(map[string]heightHint, 64)
	}
	e.heightHints[b.ID] = heightHint{
		width:    w,
		height:   total,
		fontHash: meta,
		stamp:    stamp,
		exact:    false,
	}
	return total
}

type cachedTableWidths struct {
	cols     int
	padX     float32
	fontSize float32
	stamp    runsStamp
	allEmpty bool
	nat      []float32
	mathNeed []float32
}

func (e *Editor) cachedTableNaturalWidths(b *document.Block, padX float32) cachedTableWidths {
	cols := 0
	if len(b.Children) > 0 {
		cols = len(b.Children[0].Children)
	}
	if cols == 0 {
		return cachedTableWidths{allEmpty: true}
	}
	fontSize := float32(14) * e.zoomFactor()
	if e.mapTablePreview {
		fontSize = mapCellFont
	}
	stamp := tableStamp(b)
	if cached, ok := e.tableWidths[b.ID]; ok && cached.cols == cols && cached.padX == padX && cached.fontSize == fontSize && cached.stamp == stamp {
		return cached
	}
	nat := make([]float32, cols)
	mathNeed := make([]float32, cols)
	baseEmpty := 2*padX + 28
	for i := range nat {
		nat[i] = baseEmpty
	}
	covered := document.CoveredCells(b)
	nrows := len(b.Children)
	nonEmpty := false

	measureCell := func(cell *document.Block, isHeader bool) (cellNat, cellMath float32) {
		txt := cell.Text()
		if txt == "" {
			return baseEmpty, 0
		}
		nonEmpty = true
		hasDollar := strings.IndexByte(txt, '$') >= 0
		var tokens []inlineToken
		if hasDollar {
			tokens = inlineTokensInBlock(cell, txt)
		}
		tokIdx := 0
		lineStart := 0
		for pos := 0; pos <= len(txt); pos++ {
			if pos < len(txt) && txt[pos] != '\n' {
				continue
			}
			lineW := float32(0)
			lineMathW := float32(0)
			cur := lineStart
			for tokIdx < len(tokens) && tokens[tokIdx].end <= pos {
				tk := tokens[tokIdx]
				tokIdx++
				if tk.start < cur {
					continue
				}
				lineW += estimateSegmentAdvance(txt[cur:tk.start], fontSize)
				a, z := document.Len(txt[:tk.start]), document.Len(txt[:tk.end])
				if tk.note == "" && tokenAllowed(cell, a, z) {
					if box, err := tex.LayoutInline(tk.source, fontSize*1.1, e.mathMeasurer()); err == nil {
						mw := box.W + 8
						lineW += mw
						lineMathW += mw
						cur = tk.end
						continue
					}
				}
				lineW += estimateSegmentAdvance(txt[tk.start:tk.end], fontSize)
				cur = tk.end
			}
			if cur < pos {
				lineW += estimateSegmentAdvance(txt[cur:pos], fontSize)
			}
			// Cap pure prose so a long sentence wraps instead of starving neighbor
			// columns, while never capping inline formulas below their natural width.
			proseW := lineW - lineMathW
			if isHeader {
				// Table headers render at semibold weight, which advances wider than regular prose.
				proseW *= 1.06
			}
			cappedLineW := lineMathW + min(proseW, 380)
			extraPad := float32(8)
			if isHeader {
				extraPad = 14
			}
			if lineMathW > 0 {
				extraPad = 20
			}
			cellNat = max(cellNat, 2*padX+extraPad+cappedLineW)
			if lineMathW > 0 {
				cellMath = max(cellMath, 2*padX+12+lineMathW)
			}
			lineStart = pos + 1
		}
		return cellNat, cellMath
	}

	type spanCell struct {
		ci, span              int
		cellNat, cellMathNeed float32
	}
	var spans []spanCell
	for ri, tr := range b.Children {
		isHeader := ri == 0
		for ci, cell := range tr.Children {
			if covered[cell] {
				continue
			}
			spanCols, _ := document.Span(cell)
			spanCols = min(spanCols, cols-ci)
			_ = nrows
			cNat, cMath := measureCell(cell, isHeader)
			if spanCols <= 1 {
				nat[ci] = max(nat[ci], cNat)
				mathNeed[ci] = max(mathNeed[ci], cMath)
			} else {
				spans = append(spans, spanCell{ci: ci, span: spanCols, cellNat: cNat, cellMathNeed: cMath})
			}
		}
	}
	for _, sc := range spans {
		sumNat, sumMath := float32(0), float32(0)
		for k := sc.ci; k < sc.ci+sc.span; k++ {
			sumNat += nat[k]
			sumMath += mathNeed[k]
		}
		if sc.cellNat > sumNat {
			each := (sc.cellNat - sumNat) / float32(sc.span)
			for k := sc.ci; k < sc.ci+sc.span; k++ {
				nat[k] += each
			}
		}
		if sc.cellMathNeed > sumMath {
			each := (sc.cellMathNeed - sumMath) / float32(sc.span)
			for k := sc.ci; k < sc.ci+sc.span; k++ {
				mathNeed[k] += each
			}
		}
	}
	out := cachedTableWidths{
		cols:     cols,
		padX:     padX,
		fontSize: fontSize,
		stamp:    stamp,
		allEmpty: !nonEmpty,
		nat:      nat,
		mathNeed: mathNeed,
	}
	if e.tableWidths == nil {
		e.tableWidths = make(map[string]cachedTableWidths, 32)
	} else if len(e.tableWidths) > maxCachedShapes {
		clear(e.tableWidths)
	}
	e.tableWidths[b.ID] = out
	return out
}

func estimateSegmentAdvance(s string, fontSize float32) float32 {
	w := float32(0)
	for _, r := range s {
		switch {
		case r == '\t':
			w += fontSize * 2.0
		case r >= 0x1100:
			w += fontSize * 1.02
		case r > 0x7f:
			w += fontSize * 0.72
		default:
			w += fontSize * 0.58
		}
	}
	return w
}

func distributeTableWidths(cw cachedTableWidths, w float32) []float32 {
	cols := cw.cols
	widths := make([]float32, cols)
	if cols == 0 {
		return widths
	}
	if cw.allEmpty {
		each := w / float32(cols)
		for i := range widths {
			widths[i] = each
		}
		return widths
	}
	baseMin := min(float32(52), w/float32(cols))
	colMin := make([]float32, cols)
	colNat := make([]float32, cols)
	sumMin, sumNat := float32(0), float32(0)
	for i := range cols {
		colMin[i] = max(baseMin, cw.mathNeed[i])
		colNat[i] = max(colMin[i], cw.nat[i])
		sumMin += colMin[i]
		sumNat += colNat[i]
	}
	switch {
	case sumNat <= w && sumNat > 0:
		extra := w - sumNat
		equalEach := extra * 0.5 / float32(cols)
		propPool := extra - equalEach*float32(cols)
		for i := range cols {
			widths[i] = colNat[i] + equalEach + propPool*(colNat[i]/sumNat)
		}
	case sumMin <= w:
		rem := w - sumMin
		flex := float32(0)
		for i := range cols {
			flex += colNat[i] - colMin[i]
		}
		for i := range cols {
			if flex > 0 {
				widths[i] = colMin[i] + rem*((colNat[i]-colMin[i])/flex)
			} else {
				widths[i] = colMin[i] + rem/float32(cols)
			}
		}
	default:
		rem := max(0, w-baseMin*float32(cols))
		flex := float32(0)
		for i := range cols {
			flex += max(0, colNat[i]-baseMin)
		}
		for i := range cols {
			if flex > 0 {
				widths[i] = baseMin + rem*(max(0, colNat[i]-baseMin)/flex)
			} else {
				widths[i] = w / float32(cols)
			}
		}
	}
	return widths
}

// tableSpan gives a top-level table wider horizontal room on wide pages when
// many columns or inline formulas naturally exceed the standard prose column,
// while keeping margins for its left block handle and right bookmark mark.
func (e *Editor) tableSpan(b *document.Block, pageW, bodyW float32) (x, w float32) {
	if b == nil || b.Kind != "table" || b.Indent > 0 || e.printing || e.mapTablePreview || len(b.Children) == 0 || len(b.Children[0].Children) == 0 {
		return e.padding, bodyW
	}
	availW := max(bodyW, pageW-160)
	if availW <= bodyW {
		return e.padding, bodyW
	}
	cw := e.cachedTableNaturalWidths(b, 14*e.zoomFactor())
	wantW := bodyW
	if len(b.Widths) == cw.cols {
		sum := float32(0)
		for _, v := range b.Widths {
			sum += v
		}
		if sum > 0 {
			for i, v := range b.Widths {
				if v > 0 && cw.mathNeed[i] > 0 {
					wantW = max(wantW, cw.mathNeed[i]*sum/v)
				}
			}
		}
	} else if !cw.allEmpty {
		baseMin := min(float32(52), bodyW/float32(cw.cols))
		sumNat, sumMathMin := float32(0), float32(0)
		hasMath := false
		for i := range cw.cols {
			sumNat += cw.nat[i]
			if cw.mathNeed[i] > 0 {
				hasMath = true
			}
			sumMathMin += max(baseMin, cw.mathNeed[i])
		}
		// Keep ordinary 1-4 column prose tables aligned to bodyW; only expand
		// past the prose column for 5+ column tables or unbreakable wide math.
		if cw.cols >= 5 {
			wantW = max(wantW, sumNat)
		} else if hasMath && sumMathMin > bodyW {
			wantW = max(wantW, sumMathMin)
		}
	}
	tw := min(availW, wantW)
	if tw <= bodyW+0.5 {
		return e.padding, bodyW
	}
	return (pageW - tw) / 2, tw
}

func (e *Editor) layoutTable(b *document.Block, x, y, w float32, canDefer bool, winTop, winBottom float32, leafOf func(string) document.Leaf, cellTop *float32, header *bool, blockLayout func(*document.Block, float32, float32, float32) float32) float32 {
	if len(b.Children) == 0 || b.Children[0] == nil || len(b.Children[0].Children) == 0 {
		return 0
	}
	z := e.zoomFactor()
	padX, padY, minRow, extra := float32(14)*z, float32(7)*z, float32(42)*z, float32(4)*z
	if e.mapTablePreview {
		padX, padY, minRow, extra = mapCellX, mapCellY, mapCellMinRow, 2*mapCellY
	}
	start := y
	y += 22
	top := y
	cols := len(b.Children[0].Children)
	var widths []float32
	var tStamp runsStamp
	if len(b.Widths) == cols {
		widths = make([]float32, cols)
		sum := float32(0)
		for _, v := range b.Widths {
			sum += v
		}
		if sum <= 0 {
			sum = float32(cols)
		}
		for i, v := range b.Widths {
			if v <= 0 {
				v = 1
			}
			widths[i] = w * v / sum
		}
		if canDefer || e.shouldVirtualize() {
			tStamp = tableStamp(b)
		}
	} else {
		cw := e.cachedTableNaturalWidths(b, padX)
		widths = distributeTableWidths(cw, w)
		if canDefer || e.shouldVirtualize() {
			tStamp = cw.stamp
		}
	}
	colEdges := []float32{x}
	for _, cw := range widths {
		colEdges = append(colEdges, colEdges[len(colEdges)-1]+cw)
	}
	covered := document.CoveredCells(b)
	nrows := len(b.Children)
	if canDefer {
		estInner := e.estimateTableInnerHeight(b, w, widths, cols, tStamp)
		estTotal := estInner + 44
		if start+estTotal < winTop || start > winBottom {
			rowH := estInner / float32(max(1, nrows))
			rowEdges := make([]float32, nrows+1)
			ry := top
			rowEdges[0] = ry
			for ri := 0; ri < nrows; ri++ {
				ry += rowH
				rowEdges[ri+1] = ry
			}
			table := ui.Rect{X: x, Y: top, W: w, H: estInner}
			var cells []decoration
			for ri, tr := range b.Children {
				for ci, cell := range tr.Children {
					if ci >= cols || covered[cell] {
						continue
					}
					leaf := leafOf(cell.ID)
					if leaf.Block == nil {
						continue
					}
					spanCols, spanRows := document.Span(cell)
					spanCols, spanRows = min(spanCols, cols-ci), min(spanRows, nrows-ri)
					rect := ui.Rect{X: colEdges[ci], Y: rowEdges[ri], W: colEdges[ci+spanCols] - colEdges[ci], H: rowEdges[ri+spanRows] - rowEdges[ri]}
					e.rows = append(e.rows, row{
						leafRevision: e.Revision(),
						leaf:         leaf,
						rect:         rect,
						x:            colEdges[ci] + padX,
						y:            rect.Y + padY,
						size:         14 * z,
						tableHeader:  ri == 0,
					})
					cells = append(cells, decoration{kind: "cell", rect: rect, table: table, header: ri == 0, right: ci+spanCols < cols, below: ri+spanRows < nrows, tone: cell.Background, id: cell.ID, ownerID: b.ID, rowIdx: ri, colIdx: ci, rowSpan: spanRows, colSpan: spanCols})
				}
			}
			e.decorations = append(e.decorations, cells...)
			e.decorations = append(e.decorations, decoration{kind: "table", rect: table, id: b.ID, ownerID: b.ID, cols: colEdges, rows: rowEdges})
			cx := x
			for col := 0; col < cols-1; col++ {
				cx += widths[col]
				e.resizers = append(e.resizers, columnHandle{id: b.ID, col: col, x: cx, y: top, h: estInner, width: w, widths: widths})
			}
			return estTotal
		}
	}

	var cells []decoration
	type placed struct {
		index, r, c, rows, cols int
		h                       float32
		cell                    *document.Block
	}
	var spots []placed
	heights := make([]float32, nrows)
	rowTop := top
	for ri, tr := range b.Children {
		heights[ri] = minRow
		*header = ri == 0
		*cellTop = rowTop
		for ci, cell := range tr.Children {
			if ci >= cols || covered[cell] {
				continue
			}
			spanCols, spanRows := document.Span(cell)
			spanCols, spanRows = min(spanCols, cols-ci), min(spanRows, nrows-ri)
			cw := colEdges[ci+spanCols] - colEdges[ci]
			index := len(e.rows)
			h := blockLayout(cell, colEdges[ci]+padX, 0, max(24, cw-2*padX)) + extra
			if len(e.rows) <= index {
				continue
			}
			spots = append(spots, placed{index, ri, ci, spanRows, spanCols, h, cell})
			if spanRows == 1 {
				heights[ri] = max(heights[ri], h)
			}
		}
		*header = false
		rowTop += heights[ri]
	}
	*cellTop = 0
	for _, sp := range spots {
		if sp.rows > 1 {
			sum := float32(0)
			for _, h := range heights[sp.r : sp.r+sp.rows] {
				sum += h
			}
			if sum < sp.h {
				heights[sp.r+sp.rows-1] += sp.h - sum
			}
		}
	}
	rowEdges := []float32{y}
	for _, h := range heights {
		y += h
		rowEdges = append(rowEdges, y)
	}
	for _, sp := range spots {
		rect := ui.Rect{X: colEdges[sp.c], Y: rowEdges[sp.r], W: colEdges[sp.c+sp.cols] - colEdges[sp.c], H: rowEdges[sp.r+sp.rows] - rowEdges[sp.r]}
		r := &e.rows[sp.index]
		contentH := max(0, sp.h-extra)
		availH := rect.H - 2*padY
		dy := padY
		if availH > contentH {
			switch sp.cell.VAlign {
			case "middle":
				dy = padY + (availH-contentH)*0.5
			case "bottom":
				dy = rect.H - padY - contentH
			}
		}
		r.y += rect.Y + dy
		r.rect = rect
		cells = append(cells, decoration{kind: "cell", rect: rect, header: sp.r == 0, right: sp.c+sp.cols < cols, below: sp.r+sp.rows < nrows, tone: sp.cell.Background, id: sp.cell.ID, ownerID: b.ID, rowIdx: sp.r, colIdx: sp.c, rowSpan: sp.rows, colSpan: sp.cols})
	}
	table := ui.Rect{X: x, Y: top, W: w, H: y - top}
	for _, d := range cells {
		d.table = table
		e.decorations = append(e.decorations, d)
	}
	e.decorations = append(e.decorations, decoration{kind: "table", rect: table, id: b.ID, ownerID: b.ID, cols: colEdges, rows: rowEdges})
	cx := x
	for col := 0; col < cols-1; col++ {
		cx += widths[col]
		e.resizers = append(e.resizers, columnHandle{id: b.ID, col: col, x: cx, y: top, h: y - top, width: w, widths: widths})
	}
	if e.shouldVirtualize() {
		e.recordTableHeight(b, w, cols, tStamp, y-top)
	}
	return y - start + 22
}

func (e *Editor) blockMetrics(b *document.Block, w float32, header bool) blockMetric {
	// Body text is 16 on 26 with 8 between blocks; table cells are 14 on 22.
	z := e.zoomFactor()
	baseSize := float32(16)
	if e.readingSize >= 12 && e.readingSize <= 28 {
		baseSize = e.readingSize
	}
	m := blockMetric{
		font:   textlayout.Font{Family: bodyFamily(e.fontFamily), Size: baseSize * z, LineHeight: 26.0 / 16},
		bottom: 8 * z,
		gap:    8 * z,
	}
	if e.readingLine >= 1.2 && e.readingLine <= 2.2 {
		m.font.LineHeight = e.readingLine
	}
	if b.Kind == "cell" {
		m.font.Size, m.font.LineHeight = 14*z, 22.0/14
		if e.mapTablePreview {
			m.font.Size, m.font.LineHeight = mapCellFont, 1.25
			m.bottom, m.gap = 0, 0
		}
	}
	switch b.Kind {
	case "heading":
		level := min(6, max(1, b.Level))
		baseH := []float32{26, 22, 20, 18, 16, 16}[level-1]
		m.font.Size = baseH * z
		m.font.LineHeight = []float32{36.4, 30.8, 28, 25.2, 26, 26}[level-1] / baseH
		m.font.Weight = e.page.HeadingFontWeight()
		if number := e.layoutInputs.headingNumbers[b.ID]; number != "" {
			m.left = headingNumberInset(number, m.font.Size)
		}
		m.top = []float32{26, 22, 20, 18, 18, 16}[level-1] * z
		m.bottom = []float32{10, 8, 8, 8, 8, 8}[level-1] * z
		if len(e.Doc.Blocks) > 0 && e.Doc.Blocks[0].ID == b.ID {
			m.top = 0
			if b.Level <= 1 {
				// A level-1 first heading is the page title: 34 on 55.25.
				m.font.Size, m.font.LineHeight = 34*z, 55.25/34
				m.bottom = 22 * z
			}
		}
	case "code", "raw", "math":
		m.font.Family, m.font.Size, m.font.LineHeight = e.codeFamily(), 14*z, 22.0/14
		m.gap = 8 * z
		m.left, m.right, m.top, m.bottom = 20*z, 20*z, 16*z, 16*z+m.gap
		if b.Kind == "code" {
			if isNormalCodeBlock(b) {
				m.left, m.right, m.top, m.bottom = max(float32(48), 56*z), 18*z, 48*z, 14*z+m.gap
			} else {
				m.left, m.top, m.bottom = max(float32(44), 60*z), 40, 26*z+m.gap
			}
		} else if b.Kind == "raw" && isHTMLCommentBlock(b.Text()) {
			m.top = 34
		}
		if b.Kind == "math" {
			m.font.Size, m.font.LineHeight = 14.4*z, 22.0/14.4
			m.left, m.right = mathSourcePadX, mathSourcePadX
		}
	case "quote":
		m.left, m.top, m.bottom, m.gap = 14*z, 0, 8*z, 8*z
	case "callout":
		m.gap = 8 * z
		m.left, m.right, m.top, m.bottom = 48*z, 16*z, 16*z, 16*z+m.gap
	case "bullet", "numbered", "task":
		m.left = (24 + float32(b.Indent)*24) * z
		m.bottom = 8 * z
		if number, ok := e.layoutInputs.listNumbers[b.ID]; ok {
			// Deep lists need room for a marker wider than the usual gutter;
			// keep single-digit top-level markers ("1."-"9.") aligned to 24*z.
			extra := max(0, float32(len(number.label(number.ordinal)))*8+6-24) * z
			m.left += min(extra, max(0, w-m.left-24*z))
		}
	case "toggle":
		m.left = (20 + float32(b.Indent)*20) * z
	}
	if b.Kind == "footnote" {
		m.left, m.top = 36*z, 12*z
	}
	m.shapeWidth = max(24, w-m.left-m.right)
	_ = header
	return m
}

func (e *Editor) blockShapeKey(b *document.Block, font textlayout.Font, header bool) shapeStyle {
	revealed := ""
	if strings.HasPrefix(e.inlineEditing, b.ID+":") {
		revealed = e.inlineEditing
	}
	lang := ""
	if b.Kind == "code" {
		lang = b.Language
	}
	return shapeStyle{font: font, align: e.effectiveBlockAlign(b, header), kind: b.Kind, language: lang, revealed: revealed, notes: e.noteKey(), checked: b.Checked, header: header, noWrap: e.isCodeNoWrap(b)}
}

func (e *Editor) blockSpans(b *document.Block, font textlayout.Font, header bool, theme *ui.Theme) []ui.Span {
	pg := e.page
	if b.Kind == "code" {
		if e.codeLex == nil {
			e.codeLex = map[string]*codeLexCache{}
		}
		spans := codeSpansFor(b.ID, b.Language, b.Text(), pg, e.codeLex)
		if len(spans) == 0 {
			return []ui.Span{{Text: ""}}
		}
		return spans
	}
	spans := make([]ui.Span, 0, len(b.Runs))
	var attrBuf [16]mygostyle.Attr
	for _, run := range b.Runs {
		if run.IsImage() {
			spans = append(spans, ui.Span{Text: run.Text})
			continue
		}
		style := run.Style
		attrs := attrBuf[:0]
		if style.Italic {
			attrs = append(attrs, mygostyle.Italic(true))
		}
		if style.Underline {
			attrs = append(attrs, mygostyle.Underline(true))
		}
		if style.Strike {
			attrs = append(attrs, mygostyle.Strikethrough(true))
		}
		if style.Script != "" {
			attrs = append(attrs, mygostyle.FontSize(font.Size*.72))
			if style.Script == "sub" {
				attrs = append(attrs, mygostyle.BaselineShift(-font.Size*.18))
			} else {
				attrs = append(attrs, mygostyle.BaselineShift(font.Size*.35))
			}
		}
		if b.Kind == "heading" && pg.HeadingText != (mygostyle.Color{}) {
			attrs = append(attrs, mygostyle.TextColor(pg.HeadingText), mygostyle.DecorationColor(pg.HeadingText))
		} else if header && pg.TableHeaderText != (mygostyle.Color{}) {
			attrs = append(attrs, mygostyle.TextColor(pg.TableHeaderText), mygostyle.DecorationColor(pg.TableHeaderText))
		}
		weight := 0
		if style.Bold {
			weight = max(e.boldWeight(), font.Weight)
			attrs = append(attrs, mygostyle.FontWeight(mygostyle.Weight(weight)))
			if pg.BoldText != (mygostyle.Color{}) {
				attrs = append(attrs, mygostyle.TextColor(pg.BoldText), mygostyle.DecorationColor(pg.BoldText))
			}
		}
		if style.Kbd {
			attrs = append(attrs, mygostyle.Font("system-ui"))
			if style.Script == "" {
				attrs = append(attrs, mygostyle.FontSize(font.Size*.84))
			}
			weight = max(weight, 500)
			attrs = append(attrs, mygostyle.FontWeight(mygostyle.Weight(weight)), mygostyle.TextColor(pg.InlineText))
		}
		if style.Code {
			attrs = append(attrs, mygostyle.Font(e.codeFamily()), mygostyle.FontSize(font.Size*.875), mygostyle.Background(pg.InlineFill), mygostyle.Radius(4), mygostyle.TextColor(pg.InlineText))
		}
		if style.Link != "" {
			attrs = append(attrs, mygostyle.TextColor(theme.Accent), mygostyle.Underline(style.Underline), mygostyle.DecorationColor(theme.Accent.Alpha(.35)))
		}
		if c, ok := pg.TextColors[style.Color]; ok {
			attrs = append(attrs, mygostyle.TextColor(c), mygostyle.DecorationColor(c))
		}
		if !style.Kbd && style.Highlight != "" {
			if style.Highlight == "light-yellow" && pg.HighlightDefault != (mygostyle.Color{}) {
				attrs = append(attrs, mygostyle.Background(pg.HighlightDefault), mygostyle.Radius(2))
			} else if c, ok := pg.Highlights[style.Highlight]; ok {
				attrs = append(attrs, mygostyle.Background(c), mygostyle.Radius(2))
			}
		}
		switch {
		case header:
			if !style.Bold && !style.Kbd {
				weight = e.tableHeaderWeight()
			} else {
				weight = max(weight, e.tableHeaderWeight())
			}
			attrs = append(attrs, mygostyle.FontWeight(mygostyle.Weight(weight)))
		case b.Kind == "quote":
			attrs = append(attrs, mygostyle.TextColor(pg.Caption))
		case b.Kind == "task" && b.Checked:
			attrs = append(attrs, mygostyle.TextColor(pg.TaskDone), mygostyle.Strikethrough(true), mygostyle.DecorationColor(pg.TaskDone))
		}
		span := ui.Span{Text: run.Text}
		if len(attrs) > 0 {
			span.Style = mygostyle.Of(attrs...)
		}
		if style.Link == "" && !style.Code && !style.Kbd && b.Kind != "code" && b.Kind != "raw" && b.Kind != "math" && strings.ContainsAny(run.Text, "[#") {
			spans = append(spans, e.wikiSpans(span, run, b.Kind, font.Size, theme)...)
			continue
		}
		spans = append(spans, span)
	}
	if b.Kind != "math" && b.Kind != "raw" {
		spans = padDecoratedSpans(spans, b.Runs, font.Size)
	}
	if len(spans) == 0 {
		spans = []ui.Span{{Text: ""}}
	}
	return spans
}

func (e *Editor) shapeBlock(b *document.Block, key shapeStyle, shapeWidth float32, theme *ui.Theme) cachedShape {
	font := key.font
	spans := e.blockSpans(b, font, key.header, theme)
	align := mygostyle.Start
	if key.align == "center" {
		align = mygostyle.Center
	}
	if key.align == "right" {
		align = mygostyle.End
	}
	if b.Kind == "image" {
		align = mygostyle.Center
	}
	layoutWidth := shapeWidth
	if key.noWrap {
		layoutWidth = 0
	}
	return cachedShape{
		key:      key,
		runs:     slices.Clone(b.Runs),
		width:    shapeWidth,
		layout:   e.shapeInline(b, spans, font, ui.TextShape{Width: layoutWidth, Align: align}),
		lastUsed: e.nextCacheClock(),
	}
}

func (e *Editor) recordExactHeight(id string, width, height float32, font textlayout.Font, runs []document.Run) {
	if e.heightHints == nil {
		e.heightHints = make(map[string]heightHint, 64)
	}
	e.heightHints[id] = heightHint{
		width:    width,
		height:   height,
		fontHash: fontStamp(font),
		stamp:    makeRunsStamp(runs),
		exact:    true,
	}
}

// estimateBlockHeight predicts wrapped text height without invoking CoreText
// or allocating span slices. Exact measurements and unchanged heuristic estimates
// are reused via heightHints while content, font, and wrap width match.
func (e *Editor) estimateBlockHeight(b *document.Block, font textlayout.Font, shapeWidth float32) float32 {
	if e.isCodeFolded(b) {
		z := e.zoomFactor()
		return codeFoldedCardHeight(z) + 8*z
	}
	lineH := font.Size * font.LineHeight
	fHash := fontStamp(font)
	stamp := makeRunsStamp(b.Runs)
	if e.heightHints != nil {
		if hint, ok := e.heightHints[b.ID]; ok && hint.width == shapeWidth && hint.fontHash == fHash && hint.stamp == stamp {
			if b.Kind == "math" || isMermaidBlock(b) || isWhiteboardBlock(b) {
				return max(hint.height, 40)
			}
			return max(hint.height, lineH)
		}
	}
	if b.Kind == "math" {
		est := float32(62 + 8)
		if e.heightHints == nil {
			e.heightHints = make(map[string]heightHint, 64)
		}
		e.heightHints[b.ID] = heightHint{width: shapeWidth, height: est, fontHash: fHash, stamp: stamp, exact: false}
		return est
	}
	if isMermaidBlock(b) || isWhiteboardBlock(b) {
		est := float32(180 + 8)
		if e.heightHints == nil {
			e.heightHints = make(map[string]heightHint, 64)
		}
		e.heightHints[b.ID] = heightHint{width: shapeWidth, height: est, fontHash: fHash, stamp: stamp, exact: false}
		return est
	}
	noWrap := shapeWidth < 0
	avail := shapeWidth
	if noWrap {
		avail = -shapeWidth
	} else if font.Family != e.codeFamily() {
		// Word-boundary wrapping breaks slightly earlier than glyph sums.
		avail *= 0.94
	}
	avail = max(16, avail)
	lines := 1
	curW := float32(0)
	baseMono := font.Family == e.codeFamily()
	for i := range b.Runs {
		run := &b.Runs[i]
		if run.IsImage() {
			imgW := run.Image.Width
			if imgW <= 0 {
				imgW = max(24, font.Size*4)
			}
			imgW = min(avail, imgW*e.zoomFactor())
			if !noWrap && curW+imgW > avail && curW > 0 {
				lines++
				curW = imgW
			} else {
				curW += imgW
			}
			if run.Image.Height > 0 {
				extraLines := int(math.Ceil(float64(run.Image.Height * e.zoomFactor() / max(1, lineH))))
				if extraLines > 1 {
					lines += extraLines - 1
				}
			}
			continue
		}
		size := font.Size
		mono := baseMono || run.Style.Code
		if run.Style.Code {
			size *= 0.875
		} else if run.Style.Kbd && run.Style.Script == "" {
			size *= 0.84
		} else if run.Style.Script != "" {
			size *= 0.72
		}
		for _, r := range run.Text {
			if r == '\n' || r == '\u2028' {
				lines++
				curW = 0
				continue
			}
			if noWrap {
				continue
			}
			var adv float32
			switch {
			case r >= 0x1100:
				adv = size
			case r == '\t':
				if mono {
					adv = 2.4 * size
				} else {
					adv = 2 * size
				}
			case mono:
				adv = 0.60 * size
			case r < 0x80:
				switch r {
				case 'i', 'I', 'l', '1', '!', '|', '.', ',', ';', ':', '\'', '"', '[', ']', '(', ')', ' ':
					adv = 0.30 * size
				case 'M', 'W', 'm', 'w', '@', '#', '%', '&':
					adv = 0.78 * size
				default:
					if r >= 'A' && r <= 'Z' {
						adv = 0.65 * size
					} else {
						adv = 0.52 * size
					}
				}
			default:
				adv = 0.58 * size
			}
			if curW+adv > avail && curW > 0 {
				lines++
				curW = adv
			} else {
				curW += adv
			}
		}
	}
	est := float32(lines) * lineH
	if e.heightHints == nil {
		e.heightHints = make(map[string]heightHint, 64)
	}
	e.heightHints[b.ID] = heightHint{
		width:    shapeWidth,
		height:   est,
		fontHash: fHash,
		stamp:    stamp,
		exact:    false,
	}
	return est
}

func (e *Editor) activeBlockOwners() (caretID, anchorID, revealID, caretOwner, anchorOwner, revealOwner string) {
	cl := e.Engine.LeafAt(e.Caret)
	caretID, caretOwner = cl.Block.ID, cl.Owner
	if e.Anchor != e.Caret {
		al := e.Engine.LeafAt(e.Anchor)
		anchorID, anchorOwner = al.Block.ID, al.Owner
	}
	if e.revealAt != nil {
		rl := e.Engine.LeafAt(e.revealAt.Start)
		revealID, revealOwner = rl.Block.ID, rl.Owner
	}
	return caretID, anchorID, revealID, caretOwner, anchorOwner, revealOwner
}

func (e *Editor) activeBlockIDs() (caretID, anchorID, revealID string) {
	caretID, anchorID, revealID, _, _, _ = e.activeBlockOwners()
	return caretID, anchorID, revealID
}

// ensureRow returns row i with its TextLayout shaped and cached, materializing
// deferred offscreen blocks on demand without breaking reading anchors.
func (e *Editor) ensureRow(i int) *row {
	r := e.indexedRow(i)
	if r.layout != nil {
		if b := r.leaf.Block; b != nil {
			if cached, ok := e.cache[b.ID]; ok {
				cached.lastUsed = e.nextCacheClock()
				e.cache[b.ID] = cached
			}
		}
		return r
	}
	e.materializeRows([]int{i}, &e.cacheTheme)
	return e.indexedRow(i)
}

// materializeViewport shapes visible rows synchronously, budgets offscreen
// overscan shaping across frames, and trims offscreen TextLayouts beyond LRU.
func (e *Editor) materializeViewport(o Options) {
	if !e.shouldVirtualize() {
		return
	}
	vp := e.viewport
	if vp <= 0 {
		vp = 900
	}
	for range maxMaterializePasses {
		scrollY := e.Scroll.Y()
		targets := e.collectUnshapedRows(scrollY-visibleMaterializeMargin, scrollY+vp+visibleMaterializeMargin, true)
		if len(targets) == 0 || e.materializeRows(targets, o.Theme) == 0 {
			break
		}
	}

	over := min(float32(virtualOverscanMin), max(float32(600), vp*0.75))
	scrollY := e.Scroll.Y()
	overTargets := e.collectUnshapedRows(scrollY-over, scrollY+vp+over, false)
	moreOverscan := false
	if len(overTargets) > 0 {
		vpMid := scrollY + vp/2
		slices.SortFunc(overTargets, func(a, b int) int {
			ra, rb := e.indexedRow(a), e.indexedRow(b)
			da := abs32(ra.rect.Y + ra.rect.H/2 - vpMid)
			db := abs32(rb.rect.Y + rb.rect.H/2 - vpMid)
			if da < db {
				return -1
			}
			if da > db {
				return 1
			}
			if a < b {
				return -1
			}
			if a > b {
				return 1
			}
			return 0
		})
		batch := make([]int, 0, min(len(overTargets), overscanMaterializeBudget))
		seenTables := make(map[string]bool)
		cost := 0
		for _, idx := range overTargets {
			r := e.indexedRow(idx)
			if r.leaf.Block != nil && r.leaf.Block.Kind == "cell" && r.leaf.Owner != r.leaf.Block.ID {
				if seenTables[r.leaf.Owner] {
					continue
				}
				tblCost := 0
				if e.hasLazyY {
					if hi, ok := e.handleIDs[r.leaf.Owner]; ok && hi < len(e.handleEnds) {
						prevEnd := 0
						if hi > 0 {
							prevEnd = e.handleEnds[hi-1].rowEnd
						}
						tblCost = max(1, e.handleEnds[hi].rowEnd-prevEnd)
					}
				}
				if tblCost == 0 {
					from, to := idx, idx+1
					for from > 0 && e.indexedRow(from-1).leaf.Owner == r.leaf.Owner {
						from--
					}
					for to < len(e.rows) && e.indexedRow(to).leaf.Owner == r.leaf.Owner {
						to++
					}
					tblCost = max(1, to-from)
				}
				if len(batch) > 0 && cost+tblCost > overscanMaterializeBudget {
					moreOverscan = true
					break
				}
				seenTables[r.leaf.Owner] = true
				batch = append(batch, idx)
				cost += tblCost
			} else {
				if len(batch) > 0 && cost+1 > overscanMaterializeBudget {
					moreOverscan = true
					break
				}
				batch = append(batch, idx)
				cost++
			}
		}
		if len(batch) > 0 {
			slices.Sort(batch)
			if e.materializeRows(batch, o.Theme) == 0 {
				moreOverscan = false
			}
		}
	}

	winTop, winBottom := e.virtualWindow()
	e.trimShapeCache(winTop, winBottom)
	if moreOverscan && len(e.cache)+overscanMaterializeBudget < maxCachedShapes {
		e.updateAfter(16 * time.Millisecond)
	}
}

// ensureVisibleShaped shapes any deferred rows inside [Scroll.Y-slack, Scroll.Y+viewport+slack]
// before paint traverses rowSpace/decorationSpace.
func (e *Editor) ensureVisibleShaped(slack float32, theme *ui.Theme) {
	if !e.shouldVirtualize() || theme == nil {
		return
	}
	for range maxMaterializePasses {
		targets := e.collectUnshapedRows(e.Scroll.Y()-slack, e.Scroll.Y()+e.viewport+slack, false)
		if len(targets) == 0 || e.materializeRows(targets, theme) == 0 {
			return
		}
	}
}

func (e *Editor) collectUnshapedRows(top, bottom float32, includeActive bool) []int {
	var targets []int
	for i := range e.rowSpace.between(top, bottom) {
		if e.indexedRow(i).layout == nil {
			targets = append(targets, i)
		}
	}
	if includeActive {
		caretID, anchorID, revealID := e.activeBlockIDs()
		for _, id := range []string{caretID, anchorID, revealID} {
			if id == "" {
				continue
			}
			if idx, ok := e.rowIDs[id]; ok && e.indexedRow(idx).layout == nil {
				targets = append(targets, idx)
			}
		}
	}
	if len(targets) > 1 {
		slices.Sort(targets)
		targets = slices.Compact(targets)
	}
	return targets
}

func (e *Editor) syncMotionAfterShift(owner string, afterY, dy float32) {
	if dy == 0 {
		return
	}
	hi, hasHI := e.handleIDs[owner]
	for id, bs := range e.motion.blocks {
		if mhi, ok := e.handleIDs[id]; ok {
			if (hasHI && mhi > hi) || (!hasHI && e.indexedHandle(mhi).top >= afterY) {
				bs.laidY += dy
				e.motion.blocks[id] = bs
			}
		}
	}
}

func (e *Editor) resizerRangeForOwner(owner string) (start, end int) {
	start, end = 0, len(e.resizers)
	if e.hasLazyY {
		if hi, ok := e.handleIDs[owner]; ok && hi < len(e.handleEnds) {
			if hi > 0 {
				start = e.handleEnds[hi-1].resEnd
			}
			end = e.handleEnds[hi].resEnd
		}
	}
	return start, end
}

func (e *Editor) materializeTable(rowIndex int, owner string, o Options) bool {
	table := e.blockByID(owner)
	if table == nil || table.Kind != "table" {
		return false
	}
	di, found := e.decorationIDs[owner]
	if !found {
		return false
	}
	oldTable := *e.indexedDecoration(di)
	if oldTable.kind != "table" {
		return false
	}
	from, to := rowIndex, rowIndex+1
	for from > 0 && e.indexedRow(from-1).leaf.Owner == owner {
		from--
	}
	for to < len(e.rows) && e.indexedRow(to).leaf.Owner == owner {
		to++
	}
	leaves := make(map[string]document.Leaf, to-from)
	for k := from; k < to; k++ {
		rk := e.indexedRow(k)
		if rk.leaf.Block == nil {
			return false
		}
		leaf, ok := e.Engine.LeafByID(rk.leaf.Block.ID)
		if !ok {
			return false
		}
		leaves[leaf.Block.ID] = leaf
	}
	rows, decorations, resizers := e.rows, e.decorations, e.resizers
	e.rows, e.decorations, e.resizers = nil, nil, nil
	layout := e.blockLayouter(o, func(id string) document.Leaf { return leaves[id] }, nil, true)
	start := oldTable.rect.Y - 22
	height := layout(table, oldTable.rect.X, start, oldTable.rect.W)
	updated, decorated, handles := e.rows, e.decorations, e.resizers
	e.rows, e.decorations, e.resizers = rows, decorations, resizers
	if len(updated) != to-from || len(decorated) == 0 {
		return false
	}
	for k := range updated {
		r := updated[k]
		r.yApplied = e.rowYOff.query64(from + k)
		e.rows[from+k] = r
		e.rowSpace.update(from+k, r.rect)
	}
	decEnd := di + 1
	decStart := decEnd - len(decorated)
	for k := range decorated {
		dc := decorated[k]
		dc.yApplied = e.decYOff.query64(decStart + k)
		e.decorations[decStart+k] = dc
		e.decorationSpace.update(decStart+k, dc.rect)
	}
	newTable := decorated[len(decorated)-1]
	if newTable.kind == "table" {
		if e.motion.tableRows != nil && len(table.Children)+1 == len(newTable.rows) {
			for ri, tr := range table.Children {
				if _, ok := e.motion.tableRows[tr.ID]; ok {
					e.motion.tableRows[tr.ID] = blockSlide{laidY: newTable.rows[ri] - newTable.rect.Y}
				}
			}
		}
		if e.motion.tableCols != nil && len(table.Children) > 0 && len(table.Children[0].Children)+1 == len(newTable.cols) {
			for ci, cell := range table.Children[0].Children {
				if _, ok := e.motion.tableCols[cell.ID]; ok {
					e.motion.tableCols[cell.ID] = blockSlide{laidX: newTable.cols[ci] - newTable.rect.X}
				}
			}
		}
	}
	next := 0
	resStart, resEnd := e.resizerRangeForOwner(owner)
	for j := resStart; j < resEnd; j++ {
		if e.resizers[j].id == owner && next < len(handles) {
			rs := handles[next]
			rs.yApplied = e.resizerYOff.query64(j)
			e.resizers[j] = rs
			next++
		}
	}
	oldTotal := oldTable.rect.H + 44
	dy := height - oldTotal
	e.shiftFollowing(to, start+oldTotal, dy, decStart, decEnd, owner, 0)
	e.syncMotionAfterShift(owner, start+oldTotal, dy)
	return true
}

// materializeRows shapes ascending row indices using O(log B) suffix Fenwick
// shifts while preserving the current reading anchor and scroll glide target.
func (e *Editor) materializeRows(targets []int, theme *ui.Theme) int {
	if len(targets) == 0 || theme == nil {
		return 0
	}
	anchor := e.materializeAnchor()
	if e.cache == nil {
		e.cache = make(map[string]cachedShape)
	}
	o := e.layoutOptions()
	o.Theme = theme
	seenTables := make(map[string]bool)
	shaped := 0

	for _, idx := range targets {
		if idx < 0 || idx >= len(e.rows) {
			continue
		}
		r := e.indexedRow(idx)
		if r.layout != nil || r.leaf.Block == nil {
			continue
		}
		b := r.leaf.Block
		if b.Kind == "cell" && r.leaf.Owner != b.ID {
			if seenTables[r.leaf.Owner] {
				continue
			}
			seenTables[r.leaf.Owner] = true
			if e.materializeTable(idx, r.leaf.Owner, o) {
				shaped++
			}
			continue
		}

		origY, origH := r.rect.Y, r.rect.H
		m := e.blockMetrics(b, r.rect.W, r.tableHeader)
		key := e.blockShapeKey(b, m.font, r.tableHeader)
		cached, ok := e.cache[b.ID]
		if !ok || cached.key != key || cached.width != m.shapeWidth || !slices.Equal(cached.runs, b.Runs) {
			cached = e.shapeBlock(b, key, m.shapeWidth, theme)
			e.cache[b.ID] = cached
		} else {
			cached.lastUsed = e.nextCacheClock()
			e.cache[b.ID] = cached
		}
		r.layout = cached.layout
		if cached.layout != nil && cached.layout.hasImages {
			e.hasLayoutImages = true
		}
		shaped++
		_, h := cached.layout.Size()
		h = max(h, m.font.Size*m.font.LineHeight)
		newH := e.applyCodeCompact(r, m.top, m.bottom, m.gap, h)
		r.y = origY + m.top
		if b.Kind == "math" {
			newH = e.mathRow(r, h)
			r.rect.H = newH
		}
		var wellOff float32
		if isMermaidBlock(b) {
			newH, wellOff = e.mermaidRow(r, h, m.gap)
			r.rect.H = newH
		}
		if isWhiteboardBlock(b) {
			newH = e.whiteboardRow(r, e.layoutOptions(), m.gap)
		}
		if canDeferKind(b.Kind) {
			hintH := h
			if b.Kind == "math" || isMermaidBlock(b) || isWhiteboardBlock(b) {
				hintH = newH
			}
			e.recordExactHeight(b.ID, e.hintWidthFor(b, m.shapeWidth), hintH, m.font, b.Runs)
		}
		e.rowSpace.update(idx, r.rect)

		decStart, decEnd := -1, -1
		if di, hasDec := e.decorationIDs[b.ID]; hasDec {
			dc := e.indexedDecoration(di)
			if dc.kind == "block-bg" {
				dc.rect = blockBackgroundRect(b, r.rect.X, origY, r.rect.W, m.top, m.bottom, newH, m.gap, e.zoomFactor())
			} else {
				dc.rect.H = newH - m.gap
			}
			if isWhiteboardBlock(b) {
				dc.boardEditing = r.boardEditing
				dc.rect = r.boardRect
			} else if isMermaidBlock(b) {
				dc.mermaidHidden = r.mermaidHidden
				dc.mermaidWellOff = wellOff
			} else if b.Kind == "code" {
				e.populateCodeDecoration(dc, b, *r)
			}
			e.decorationSpace.update(di, dc.rect)
			decStart, decEnd = di, di+1
		}

		handleShift := float32(0)
		if hi, hasH := e.handleIDs[b.ID]; hasH {
			hd := e.indexedHandle(hi)
			prevY := hd.rect.Y
			hd.rect.Y = e.blockHandleY(origY, *r)
			handleShift = hd.rect.Y - prevY
		}
		dy := newH - origH
		e.shiftFollowing(idx+1, origY+origH, dy, decStart, decEnd, b.ID, handleShift)
		e.syncMotionAfterShift(b.ID, origY+origH, dy)
	}
	e.restoreResizeAnchor(anchor)
	return shaped
}

// trimShapeCache evicts the least-recently-used offscreen TextLayouts once the
// cache grows past budget, recording exact heightHints before freeing memory.
func (e *Editor) trimShapeCache(winTop, winBottom float32) {
	if len(e.cache) <= maxCachedShapes+cacheTrimHysteresis {
		return
	}
	e.trimShapeCacheOutside(winTop, winBottom)
	if len(e.cache) <= maxCachedShapes+cacheTrimHysteresis {
		return
	}
	vp := e.viewport
	if vp <= 0 {
		vp = 900
	}
	e.trimShapeCacheOutside(e.Scroll.Y()-visibleMaterializeMargin, e.Scroll.Y()+vp+visibleMaterializeMargin)
}

func (e *Editor) trimShapeCacheOutside(winTop, winBottom float32) {
	if len(e.cache) <= maxCachedShapes+cacheTrimHysteresis {
		return
	}
	caretID, anchorID, revealID := e.activeBlockIDs()
	type candidate struct {
		id   string
		used uint64
		row  int
	}
	candidates := make([]candidate, 0, len(e.cache)-maxCachedShapes)
	for id, cached := range e.cache {
		if id == caretID || id == anchorID || id == revealID || id == e.dragID || id == e.mathEditing || id == e.mermaidEditing || strings.HasPrefix(e.inlineEditing, id+":") {
			continue
		}
		idx, ok := e.rowIDs[id]
		if !ok {
			candidates = append(candidates, candidate{id: id, used: cached.lastUsed, row: -1})
			continue
		}
		r := e.indexedRow(idx)
		if r.leaf.Block == nil {
			continue
		}
		if r.leaf.Block.Kind == "cell" {
			tdi, tok := e.decorationIDs[r.leaf.Owner]
			if !tok {
				continue
			}
			td := *e.indexedDecoration(tdi)
			if td.kind != "table" || (td.rect.Y+td.rect.H >= winTop && td.rect.Y <= winBottom) {
				continue
			}
		} else {
			if r.leaf.Owner != id || !canDeferKind(r.leaf.Block.Kind) {
				continue
			}
			if r.rect.Y+r.rect.H >= winTop && r.rect.Y <= winBottom {
				continue
			}
		}
		candidates = append(candidates, candidate{id: id, used: cached.lastUsed, row: idx})
	}
	need := len(e.cache) - maxCachedShapes
	if need <= 0 || len(candidates) == 0 {
		return
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.used < b.used {
			return -1
		}
		if a.used > b.used {
			return 1
		}
		return 0
	})
	if len(candidates) > need {
		candidates = candidates[:need]
	}
	if e.heightHints == nil {
		e.heightHints = make(map[string]heightHint, len(candidates))
	}
	for _, c := range candidates {
		cached := e.cache[c.id]
		if cached.layout != nil {
			hw := cached.width
			if cached.key.noWrap {
				hw = -hw
			}
			var r *row
			if c.row >= 0 && c.row < len(e.rows) {
				r = e.indexedRow(c.row)
			}
			if r != nil && r.leaf.Block != nil && (r.leaf.Block.Kind == "math" || isMermaidBlock(r.leaf.Block) || isWhiteboardBlock(r.leaf.Block)) {
				e.recordExactHeight(c.id, hw, r.rect.H, cached.key.font, cached.runs)
			} else {
				_, h := cached.layout.Size()
				h = max(h, cached.key.font.Size*cached.key.font.LineHeight)
				e.recordExactHeight(c.id, hw, h, cached.key.font, cached.runs)
			}
		}
		delete(e.cache, c.id)
		if c.row >= 0 && c.row < len(e.rows) && e.rows[c.row].leaf.Block != nil && e.rows[c.row].leaf.Block.ID == c.id {
			e.rows[c.row].layout = nil
		}
	}
}
