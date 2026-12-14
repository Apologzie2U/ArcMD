package editor

import (
	"math"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type imageDropMode uint8

const (
	imageDropNone imageDropMode = iota
	imageDropSide
	imageDropInRow
	imageDropLine
)

type imageDropTarget struct {
	mode      imageDropMode
	targetID  string // Target standalone picture ID for imageDropSide.
	columnsID string // Target columns block ID for imageDropInRow.
	colIndex  int    // Insertion index (0..n) or destination column (0..n-1) when reorder is true.
	reorder   bool
	right     bool
	insertAt  int     // Top-level block index for imageDropLine.
	lineY     float32 // Document-space Y for imageDropLine indicator.
	rowTop    float32
	rowH      float32
}

type imageDragState struct {
	id         string
	ownerID    string
	holding    bool
	active     bool
	wasActive  bool
	startDoc   ui.Point
	curDoc     ui.Point
	prevDocX   float32
	tiltDeg    float32
	grabOffset ui.Point
	srcRect    ui.Rect
	aspect     float32
	resource   ImageResource
	target     imageDropTarget
}

func clampedImageAspect(w, h float32) float32 {
	if w > 0 && h > 0 {
		return max(float32(0.45), min(float32(3.2), w/h))
	}
	return float32(4.0 / 3.0)
}

func (e *Editor) isImageDragged(id string) bool {
	if id == "" {
		return false
	}
	if e.imgDrag.active && e.imgDrag.id == id {
		return true
	}
	if e.dragID == id && e.dragActive && e.handleImageDrop.mode != imageDropNone && e.handleImageDrop.mode != imageDropLine {
		return true
	}
	return false
}

func (e *Editor) startImageDrag(id, ownerID string, fig *imageFigure, pt ui.Point) {
	if e.ReadOnly || fig == nil {
		return
	}
	iw, ih := fig.resource.IntrinsicSize()
	aspect := clampedImageAspect(fig.bounds.W, fig.bounds.H)
	if iw > 0 && ih > 0 {
		aspect = clampedImageAspect(iw, ih)
	}
	e.imgDrag = imageDragState{
		id:         id,
		ownerID:    ownerID,
		holding:    true,
		startDoc:   pt,
		curDoc:     pt,
		prevDocX:   pt.X,
		tiltDeg:    -2.5,
		grabOffset: ui.Point{X: pt.X - fig.bounds.X, Y: pt.Y - fig.bounds.Y},
		srcRect:    fig.bounds,
		aspect:     aspect,
		resource:   fig.resource,
	}
}

func (e *Editor) moveImageDrag(pt ui.Point) bool {
	d := &e.imgDrag
	if !d.holding {
		return false
	}
	wasActive := d.active
	prevTarget := d.target
	dx := pt.X - d.curDoc.X
	d.curDoc = pt
	if !d.active && math.Hypot(float64(pt.X-d.startDoc.X), float64(pt.Y-d.startDoc.Y)) > 6 {
		d.active = true
		d.wasActive = true
		d.prevDocX = pt.X
		e.clearBlocks()
		if e.imageCaptionID != "" {
			e.imageCaptionID = ""
			e.ready = false
		}
	}
	if d.active {
		vx := pt.X - d.prevDocX
		d.prevDocX = pt.X
		targetTilt := max(float32(-6), min(float32(6), -2.5+vx*0.25))
		d.tiltDeg += (targetTilt - d.tiltDeg) * 0.35
		if math.Abs(float64(dx)) < 0.05 {
			d.tiltDeg += (-2.5 - d.tiltDeg) * 0.25
		}
		d.target = e.resolveImageDropTarget(d.id, pt.X, pt.Y)
		e.motion.moving = true
	}
	return !wasActive && d.active || prevTarget != d.target
}

func (e *Editor) cancelImageDrag() {
	if !e.imgDrag.holding && !e.imgDrag.active {
		return
	}
	e.imgDrag = imageDragState{}
	e.ready = false
	e.invalidate()
}

func (e *Editor) commitImageDrag() bool {
	d := e.imgDrag
	e.imgDrag = imageDragState{wasActive: d.wasActive}
	if !d.holding || !d.active {
		return false
	}
	return e.applyImageDropTarget(d.id, d.target, e.floatingImageCardDocRect(d))
}

func (e *Editor) applyImageDropTarget(sourceID string, target imageDropTarget, seedRect ui.Rect) bool {
	if e.ReadOnly || sourceID == "" || target.mode == imageDropNone {
		return false
	}
	var extra map[string]ui.Rect
	if seedRect.W > 0 && seedRect.H > 0 {
		extra = map[string]ui.Rect{sourceID: seedRect}
	}
	switch target.mode {
	case imageDropSide:
		e.seedImageMotion(extra)
		ok := e.Engine.PlaceSideBySide(sourceID, target.targetID, target.right)
		if ok {
			e.ready = false
		}
		return ok
	case imageDropInRow:
		e.seedImageMotion(extra)
		var ok bool
		if target.reorder {
			srcCol := e.imageColumnIndex(target.columnsID, sourceID)
			ok = e.Engine.MoveColumnInRow(target.columnsID, srcCol, target.colIndex)
		} else {
			ok = e.Engine.InsertIntoColumns(sourceID, target.columnsID, target.colIndex)
		}
		if ok {
			e.ready = false
		}
		return ok
	case imageDropLine:
		e.seedImageMotion(extra)
		if e.isTopLevelBlock(sourceID) {
			curIdx := -1
			for i, b := range e.Doc.Blocks {
				if b.ID == sourceID {
					curIdx = i
					break
				}
			}
			if curIdx >= 0 && target.insertAt != curIdx && target.insertAt != curIdx+1 {
				e.Engine.MoveBlocks([]string{sourceID}, target.insertAt)
				e.ready = false
				return true
			}
			return false
		}
		ok := e.Engine.ExtractFromColumns(sourceID, target.insertAt)
		if ok {
			e.ready = false
		}
		return ok
	}
	return false
}

func (e *Editor) isTopLevelBlock(id string) bool {
	for _, b := range e.Doc.Blocks {
		if b.ID == id {
			return true
		}
	}
	return false
}

func (e *Editor) imageColumnIndex(columnsID, blockID string) int {
	for _, b := range e.Doc.Blocks {
		if b.ID == columnsID {
			for ci, col := range b.Children {
				if len(col.Children) > 0 && col.Children[0].ID == blockID {
					return ci
				}
			}
		}
	}
	return -1
}

func (e *Editor) resolveImageDropTarget(sourceID string, px, py float32) imageDropTarget {
	if sourceID == "" {
		return imageDropTarget{}
	}
	minX := e.padding - 24
	maxX := e.padding + e.bodyWidth() + 24
	bodyW := e.bodyWidth()

	for topIdx, b := range e.Doc.Blocks {
		if isImageRow(b) {
			var (
				rowTop    = float32(1e9)
				rowBottom = float32(-1e9)
				centers   []float32
				centerYs  []float32
				srcCol    = -1
			)
			for ci, col := range b.Children {
				pic := col.Children[0]
				if pic.ID == sourceID {
					srcCol = ci
				}
				idx, ok := e.rowIDs[pic.ID]
				if !ok {
					centers = nil
					break
				}
				f := e.indexedRow(idx).picture
				if f == nil {
					centers = nil
					break
				}
				rowTop = min(rowTop, f.bounds.Y)
				rowBottom = max(rowBottom, f.bounds.Y+f.bounds.H)
				centers = append(centers, f.bounds.X+f.bounds.W/2)
				centerYs = append(centerYs, f.bounds.Y+f.bounds.H/2)
			}
			if len(centers) != len(b.Children) || rowBottom <= rowTop {
				continue
			}
			rowH := rowBottom - rowTop
			bandPad := rowH * 0.12
			stacked := imageRowStacked(bodyW, len(b.Children))
			if srcCol >= 0 {
				// Keep reorder active across the whole row height.
				if py >= rowTop-20 && py <= rowBottom+20 && px >= minX && px <= maxX {
					destCol := 0
					bestDist := float32(1e9)
					if stacked {
						for ci, cy := range centerYs {
							if d := abs32(py - cy); d < bestDist {
								bestDist = d
								destCol = ci
							}
						}
					} else {
						for ci, cx := range centers {
							if d := abs32(px - cx); d < bestDist {
								bestDist = d
								destCol = ci
							}
						}
					}
					return imageDropTarget{
						mode:      imageDropInRow,
						columnsID: b.ID,
						colIndex:  destCol,
						reorder:   true,
						rowTop:    rowTop,
						rowH:      rowH,
					}
				}
			} else if !stacked && !imageRowStacked(bodyW, len(b.Children)+1) && len(b.Children) < document.MaxColumns && py >= rowTop+bandPad && py <= rowBottom-bandPad && px >= minX && px <= maxX {
				colIndex := 0
				for _, cx := range centers {
					if px >= cx {
						colIndex++
					}
				}
				return imageDropTarget{
					mode:      imageDropInRow,
					columnsID: b.ID,
					colIndex:  colIndex,
					rowTop:    rowTop,
					rowH:      rowH,
				}
			}
		} else if isPictureBlock(b) && b.ID != sourceID && !imageRowStacked(bodyW, 2) {
			idx, ok := e.rowIDs[b.ID]
			if !ok {
				continue
			}
			f := e.indexedRow(idx).picture
			if f == nil || f.bounds.W <= 0 || f.bounds.H <= 0 {
				continue
			}
			fb := f.bounds
			bandPad := fb.H * 0.14
			if py >= fb.Y+bandPad && py <= fb.Y+fb.H-bandPad && px >= minX && px <= maxX {
				return imageDropTarget{
					mode:     imageDropSide,
					targetID: b.ID,
					right:    px >= fb.X+fb.W/2,
					rowTop:   fb.Y,
					rowH:     fb.H,
				}
			}
		}
		_ = topIdx
	}

	insertAt, lineY := e.fileDropAt(py)
	for i, b := range e.Doc.Blocks {
		if b.ID == sourceID && (insertAt == i || insertAt == i+1) {
			return imageDropTarget{}
		}
	}
	return imageDropTarget{
		mode:     imageDropLine,
		insertAt: insertAt,
		lineY:    lineY,
	}
}

func (e *Editor) activeImageDragParams() (srcID string, srcAspect float32, target imageDropTarget, ok bool) {
	if e.imgDrag.active {
		return e.imgDrag.id, e.imgDrag.aspect, e.imgDrag.target, true
	}
	if e.dragID != "" && e.dragActive && e.handleImageDrop.mode != imageDropNone {
		aspect := float32(4.0 / 3.0)
		if idx, found := e.rowIDs[e.dragID]; found {
			if f := e.indexedRow(idx).picture; f != nil {
				aspect = clampedImageAspect(f.bounds.W, f.bounds.H)
			}
		}
		return e.dragID, aspect, e.handleImageDrop, true
	}
	return "", 0, imageDropTarget{}, false
}

func (e *Editor) computeImageDragReflow() (preview map[string]ui.Rect, slot ui.Rect, barX float32, hasSlot bool) {
	srcID, srcAspect, target, ok := e.activeImageDragParams()
	if !ok || (target.mode != imageDropSide && target.mode != imageDropInRow) {
		return nil, ui.Rect{}, 0, false
	}
	bodyW := max(float32(120), e.bodyWidth())

	switch target.mode {
	case imageDropSide:
		idx, found := e.rowIDs[target.targetID]
		if !found {
			return nil, ui.Rect{}, 0, false
		}
		f := e.indexedRow(idx).picture
		if f == nil {
			return nil, ui.Rect{}, 0, false
		}
		tgtAspect := clampedImageAspect(f.bounds.W, f.bounds.H)
		avail := max(float32(96), bodyW-imageRowGap)
		var ws []float32
		if !target.right {
			ws = distributeWidthsWithMin([]float32{srcAspect, tgtAspect}, avail)
			slotH := ws[0] / srcAspect
			tgtH := ws[1] / tgtAspect
			slot = ui.Rect{X: e.padding, Y: f.bounds.Y, W: ws[0], H: slotH}
			tgtRect := ui.Rect{X: e.padding + ws[0] + imageRowGap, Y: f.bounds.Y, W: ws[1], H: tgtH}
			return map[string]ui.Rect{target.targetID: tgtRect}, slot, slot.X + slot.W + imageRowGap/2, true
		}
		ws = distributeWidthsWithMin([]float32{tgtAspect, srcAspect}, avail)
		tgtH := ws[0] / tgtAspect
		slotH := ws[1] / srcAspect
		tgtRect := ui.Rect{X: e.padding, Y: f.bounds.Y, W: ws[0], H: tgtH}
		slot = ui.Rect{X: e.padding + ws[0] + imageRowGap, Y: f.bounds.Y, W: ws[1], H: slotH}
		return map[string]ui.Rect{target.targetID: tgtRect}, slot, slot.X - imageRowGap/2, true

	case imageDropInRow:
		var colsBlock *document.Block
		for _, b := range e.Doc.Blocks {
			if b.ID == target.columnsID && isImageRow(b) {
				colsBlock = b
				break
			}
		}
		if colsBlock == nil {
			return nil, ui.Rect{}, 0, false
		}
		n := len(colsBlock.Children)
		if target.reorder {
			srcCol := e.imageColumnIndex(target.columnsID, srcID)
			if srcCol < 0 || target.colIndex < 0 || target.colIndex >= n {
				return nil, ui.Rect{}, 0, false
			}
			order := make([]int, 0, n)
			for i := 0; i < n; i++ {
				if i != srcCol {
					order = append(order, i)
				}
			}
			order = append(append(append([]int(nil), order[:target.colIndex]...), srcCol), order[target.colIndex:]...)
			preview = make(map[string]ui.Rect, n)
			if imageRowStacked(bodyW, n) {
				cy := target.rowTop
				for _, origIdx := range order {
					pic := colsBlock.Children[origIdx].Children[0]
					idx, found := e.rowIDs[pic.ID]
					if !found || e.indexedRow(idx).picture == nil {
						continue
					}
					fb := e.indexedRow(idx).picture.bounds
					rect := ui.Rect{X: fb.X, Y: cy, W: fb.W, H: fb.H}
					if origIdx == srcCol {
						slot = rect
						hasSlot = true
						barX = rect.X + rect.W/2
					} else {
						preview[pic.ID] = rect
					}
					cy += fb.H + 16
				}
				return preview, slot, barX, hasSlot
			}
			cx := e.padding
			for _, origIdx := range order {
				pic := colsBlock.Children[origIdx].Children[0]
				idx, found := e.rowIDs[pic.ID]
				if !found || e.indexedRow(idx).picture == nil {
					continue
				}
				fb := e.indexedRow(idx).picture.bounds
				rect := ui.Rect{X: cx, Y: fb.Y, W: fb.W, H: fb.H}
				if origIdx == srcCol {
					slot = rect
					hasSlot = true
					barX = rect.X + rect.W/2
				} else {
					preview[pic.ID] = rect
				}
				cx += fb.W + imageRowGap
			}
			return preview, slot, barX, hasSlot
		}

		// Inserting a new picture into an existing row: all n existing pictures
		// smoothly part to open a proportional equal-height slot.
		aspects := make([]float32, 0, n+1)
		origPics := make([]*document.Block, 0, n)
		rowTop := target.rowTop
		for _, col := range colsBlock.Children {
			pic := col.Children[0]
			origPics = append(origPics, pic)
			a := float32(4.0 / 3.0)
			if idx, found := e.rowIDs[pic.ID]; found {
				if f := e.indexedRow(idx).picture; f != nil {
					a = clampedImageAspect(f.bounds.W, f.bounds.H)
					rowTop = min(rowTop, f.bounds.Y)
				}
			}
			aspects = append(aspects, a)
		}
		pos := max(0, min(target.colIndex, n))
		aspects = append(append(append([]float32(nil), aspects[:pos]...), srcAspect), aspects[pos:]...)
		avail := max(float32((n+1)*48), bodyW-float32(n)*imageRowGap)
		ws := distributeWidthsWithMin(aspects, avail)
		preview = make(map[string]ui.Rect, n)
		cx := e.padding
		origIdx := 0
		for k := 0; k < len(ws); k++ {
			w := ws[k]
			h := w / aspects[k]
			if k == pos {
				slot = ui.Rect{X: cx, Y: rowTop, W: w, H: h}
				hasSlot = true
				switch {
				case pos == 0:
					barX = cx - 4
				case pos == n:
					barX = cx + w + 4
				default:
					barX = cx - imageRowGap/2
				}
			} else {
				preview[origPics[origIdx].ID] = ui.Rect{X: cx, Y: rowTop, W: w, H: h}
				origIdx++
			}
			cx += w + imageRowGap
		}
		return preview, slot, barX, hasSlot
	}
	return nil, ui.Rect{}, 0, false
}

func (e *Editor) imageDragPreviewRects() map[string]ui.Rect {
	preview, _, _, _ := e.computeImageDragReflow()
	return preview
}

func (e *Editor) floatingImageCardDocRect(d imageDragState) ui.Rect {
	if !d.active {
		return ui.Rect{}
	}
	const maxW, maxH = float32(148), float32(112)
	aspect := d.aspect
	if aspect <= 0 {
		aspect = float32(4.0 / 3.0)
	}
	pw := maxW
	ph := pw / aspect
	if ph > maxH {
		ph = maxH
		pw = ph * aspect
	}
	pw = max(56, pw)
	ph = max(44, ph)
	return ui.Rect{
		X: d.curDoc.X - pw/2,
		Y: d.curDoc.Y - ph/2,
		W: pw,
		H: ph,
	}
}

func (e *Editor) paintImageDragOverlay(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if e.printing {
		return
	}
	_, _, target, ok := e.activeImageDragParams()
	if ok {
		switch target.mode {
		case imageDropSide, imageDropInRow:
			_, slot, _, hasSlot := e.computeImageDragReflow()
			if hasSlot {
				sr := ui.Rect{X: bounds.X + slot.X, Y: bounds.Y + slot.Y, W: slot.W, H: slot.H}
				p.Fill(sr, t.Accent.Alpha(0.08), 8)
				p.StrokeDashed(sr, t.Accent.Alpha(0.82), 8, 1.75)
				if !target.reorder && sr.W >= 84 && sr.H >= 40 {
					label := i18n.T("并排显示")
					txt := textlayout.ShapeText(label, style.Of(style.Font("system-ui"), style.FontSize(12), style.FontWeight(600)), 0)
					tw, th := txt.Size()
					pw, ph := tw+18, max(24, th+8)
					if pw <= sr.W-12 {
						pill := ui.Rect{X: sr.X + (sr.W-pw)/2, Y: sr.Y + (sr.H-ph)/2, W: pw, H: ph}
						p.Fill(pill, e.page.Popover.Alpha(0.92), ph/2)
						p.Border(pill, t.Accent.Alpha(0.45), 1, ph/2)
						txt.Draw(p, pill.X+9, pill.Y+(ph-th)/2, t.Accent)
					}
				}
			}
		case imageDropLine:
			ly := bounds.Y + target.lineY - 4
			lx := bounds.X + e.padding
			lw := max(48, e.bodyWidth())
			p.Fill(ui.Rect{X: lx, Y: ly - 1.5, W: lw, H: 3}, t.Accent, 1.5)
			p.Fill(ui.Rect{X: lx - 3, Y: ly - 4, W: 8, H: 8}, t.Accent, 4)
		}
	}

	if !e.imgDrag.active {
		return
	}
	cardDoc := e.floatingImageCardDocRect(e.imgDrag)
	card := ui.Rect{
		X: bounds.X + cardDoc.X,
		Y: bounds.Y + cardDoc.Y,
		W: cardDoc.W,
		H: cardDoc.H,
	}
	deg := e.imgDrag.tiltDeg
	if e.reduceMotion {
		deg = 0
	}
	cx, cy := card.X+card.W/2, card.Y+card.H/2
	p.Transform(ui.Rotation(deg).Around(cx, cy), func() {
		p.Shadow(card, 8, 0, 8, 22, 0, e.page.MathShadow)
		p.Fill(card, e.page.Popover, 8)
		photo := ui.Rect{X: card.X + 3, Y: card.Y + 3, W: max(1, card.W-6), H: max(1, card.H-6)}
		p.Clip(photo, 6, func() {
			if bmp := e.imgDrag.resource.BitmapFor(t.Dark); bmp != nil {
				p.Image(bmp, photo, ui.Cover)
			} else if svg := e.imgDrag.resource.SVGFor(t.Dark); svg != nil {
				p.Image(svg, snapSVGRect(photo), ui.Contain)
			} else {
				p.Fill(photo, t.Accent.Alpha(0.12), 6)
				p.Icon(iconImage, ui.Rect{X: photo.X + (photo.W-20)/2, Y: photo.Y + (photo.H-20)/2, W: 20, H: 20}, t.Accent)
			}
		})
		p.Border(card, t.Accent.Alpha(0.70), 1.5, 8)
	})
}
