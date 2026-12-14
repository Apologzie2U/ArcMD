package editor

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Native Mermaid diagram blocks render as clean centered vector diagrams at
// rest, and expand into a unified editing card (live preview on top, language
// bar + monospace Mermaid source well below) while focused, empty, errored, or
// matching an active find query.
const (
	mermaidMargin   = float32(18)
	mermaidPadX     = float32(14)
	mermaidPadY     = float32(10)
	mermaidHeaderH  = float32(34)
	mermaidPreviewY = float32(14)
	mermaidMaxH     = float32(520)

	defaultMermaidFlowchart = "flowchart LR\n    A[开始] --> B{条件判断}\n    B -- 通过 --> C[执行]\n    B -. 拒绝 .-> D[结束]"
	defaultMermaidSequence  = "sequenceDiagram\n    participant U as 客户端\n    participant S as 服务端\n    U->>+S: 请求数据\n    S-->>-U: 返回结果"
	defaultMermaidState     = "stateDiagram-v2\n    [*] --> 待处理\n    待处理 --> 处理中: 开始\n    处理中 --> 已完成: 成功\n    处理中 --> 失败: 异常\n    已完成 --> [*]\n    失败 --> [*]"
	defaultMermaidTimeline  = "timeline\n    title 项目迭代流程\n    v1.0 : 需求评审\n         : 原型设计\n    v1.1 : 核心开发\n         : 联调测试\n    v2.0 : 正式发布"
)

type mermaidShape struct {
	src  string
	diag mermaid.Diagram
	err  error
}

type mermaidViewer struct {
	open       bool
	fitAll     bool
	needsAlign bool
	zoom       float32
	pan        ui.Point
	shownScale float32
	shownPan   ui.Point
	zoomAtTime time.Time
	title      string
	diag       mermaid.Diagram
}

// watchMermaid keeps the live editor open while editing its source.
func (e *Editor) watchMermaid() { e.mermaidEditing = e.activeMermaid() }

func (e *Editor) activeMermaid() string {
	if b := e.activeSourceBlock(e.mermaidEditing); isMermaidBlock(b) {
		return b.ID
	}
	return ""
}

// Tab leaves a collapsed diagram preview. Its open source uses the usual
// code-block indentation commands.
func (e *Editor) tabFromMermaidPreview() bool {
	if e.sourcePreview.id == "" || e.ReadOnly || e.Anchor != e.Caret {
		return false
	}
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.ID != e.sourcePreview.id || !isMermaidBlock(leaf.Block) || leaf.Parent == nil {
		return false
	}
	if leaf.Index+1 < len(*leaf.Parent) {
		next := (*leaf.Parent)[leaf.Index+1]
		for _, l := range e.Doc.Leaves() {
			if l.Block.ID == next.ID || l.Owner == next.ID {
				e.SetSelection(l.Start, l.Start)
				e.reveal = true
				return true
			}
		}
	}
	e.Engine.Edit(func() {
		next := document.NewBlock("paragraph", "")
		next.Indent = leaf.Block.Indent
		*leaf.Parent = append((*leaf.Parent)[:leaf.Index+1], append([]*document.Block{next}, (*leaf.Parent)[leaf.Index+1:]...)...)
		e.Engine.FocusBlock(next.ID)
	})
	e.sync()
	e.reveal = true
	return true
}

// InsertMermaidFlowchart inserts a starter Mermaid flowchart at the caret.
func (e *Editor) InsertMermaidFlowchart() { e.insertMermaidBlock(defaultMermaidFlowchart) }

// InsertMermaidSequence inserts a starter Mermaid sequence diagram at the caret.
func (e *Editor) InsertMermaidSequence() { e.insertMermaidBlock(defaultMermaidSequence) }

// InsertMermaidState inserts a starter Mermaid state diagram at the caret.
func (e *Editor) InsertMermaidState() { e.insertMermaidBlock(defaultMermaidState) }

// InsertMermaidTimeline inserts a starter Mermaid timeline diagram at the caret.
func (e *Editor) InsertMermaidTimeline() { e.insertMermaidBlock(defaultMermaidTimeline) }

func (e *Editor) insertMermaidBlock(src string) {
	if e.ReadOnly {
		return
	}
	b := document.NewBlock("code", src)
	b.Language = "mermaid"
	leaf := e.Engine.LeafAt(e.Caret)
	if leaf.Block.Kind == "paragraph" && leaf.Block.Text() == "" {
		e.Engine.Edit(func() {
			leaf.Block.Kind = "code"
			leaf.Block.Language = "mermaid"
			leaf.Block.Runs = []document.Run{{Text: src}}
			leaf.Block.Comments = nil
			e.Engine.FocusBlock(leaf.Block.ID)
		})
	} else {
		e.Engine.Insert(b)
	}
	e.sync()
	e.Focus()
	e.reveal = true
}

func (e *Editor) mermaidTextLayout(text string, size float32, bold bool, align int, maxW float32) *textlayout.TextLayout {
	weight := 400
	if bold {
		weight = 600
	}
	key := fmt.Sprintf("%s|%g|%d|%d|%g", text, size, weight, align, maxW)
	if l, ok := e.mermaidLayouts[key]; ok {
		return l
	}
	if e.mermaidLayouts == nil || len(e.mermaidLayouts) > 4096 {
		e.mermaidLayouts = map[string]*textlayout.TextLayout{}
	}
	var shapeAlign style.Alignment
	switch {
	case align < 0:
		shapeAlign = style.Start
	case align > 0:
		shapeAlign = style.End
	default:
		shapeAlign = style.Center
	}
	l := textlayout.ShapeRichTextWith(
		[]ui.Span{{Text: text, Style: style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)))}},
		style.Of(style.Font("system-ui"), style.FontSize(size), style.FontWeight(weight)),
		ui.TextShape{Width: maxW, Align: shapeAlign},
	)
	e.mermaidLayouts[key] = l
	return l
}

func (e *Editor) measureMermaid(text string, size float32, bold bool) (w, h float32) {
	if text == "" {
		return 0, size * 1.3
	}
	l := e.mermaidTextLayout(text, size, bold, 0, 0)
	return l.Size()
}

func (e *Editor) diagram(id, src string) mermaidShape {
	if s, ok := e.mermaids[id]; ok && s.src == src {
		return s
	}
	if e.mermaids == nil {
		e.mermaids = map[string]mermaidShape{}
	}
	diag, err := mermaid.ParseAndLayout(src, e.measureMermaid)
	s := mermaidShape{src: src, diag: diag, err: err}
	e.mermaids[id] = s
	return s
}

func (e *Editor) hasActiveMatchIn(leaf document.Leaf) bool {
	if !e.find.open || e.find.query == "" || len(e.find.matches) == 0 {
		return false
	}
	for _, m := range e.find.matches {
		if m.End >= leaf.Start && m.Start <= leaf.End {
			return true
		}
	}
	return false
}

// mermaidRow computes card height, diagram scale, and source baseline r.y for a
// Mermaid code block. At rest (hidden=true) only the centered diagram is shown.
func (e *Editor) mermaidRow(r *row, textH, gap float32) (total float32, wellOff float32) {
	b := r.leaf.Block
	src := strings.TrimSpace(b.Text())
	r.mermaidScale = 1
	r.mermaidHidden = e.mermaidEditing != b.ID && src != "" && !e.hasActiveMatchIn(r.leaf)
	if e.printing {
		r.mermaidHidden = src != ""
	}
	r.mermaidTop = mermaidMargin
	r.mermaidErr = ""
	r.mermaidError = nil
	r.mermaid = nil

	previewH := float32(36)
	if src != "" {
		shape := e.diagram(b.ID, src)
		if shape.err != nil {
			r.mermaidErr = i18n.T("图表语法有误：") + shape.err.Error()
			r.mermaidError = textlayout.ShapeText(r.mermaidErr, style.Of(style.Font("system-ui"), style.FontSize(12)), max(24, r.rect.W-2*mermaidPadX))
			_, errorH := r.mermaidError.Size()
			previewH = max(22, errorH)
			if !e.printing {
				r.mermaidHidden = false
			}
		} else {
			diag := shape.diag
			r.mermaid = &diag
			availW := max(24, r.rect.W)
			if !r.mermaidHidden {
				availW = max(24, r.rect.W-2*mermaidPadX)
			}
			z := e.zoomFactor()
			scale := z
			if diag.W*scale > availW {
				scale = availW / diag.W
			}
			if !r.mermaidHidden {
				maxH := mermaidMaxH * z
				if diag.H*scale > maxH {
					scale = min(scale, maxH/diag.H)
				}
			} else if e.printing && e.printPageH > 0 && e.printPageH < 1e6 {
				// Fit a printed diagram onto a single A4 page, while interactive
				// reading lets tall sequence diagrams flow naturally at full width.
				const mermaidPrintMaxH = float32(850)
				if diag.H*scale > mermaidPrintMaxH {
					scale = min(scale, mermaidPrintMaxH/diag.H)
				}
			}
			r.mermaidScale = max(0.1, scale)
			previewH = max(36, diag.H*r.mermaidScale)
		}
	}

	if r.mermaidHidden {
		r.mermaidPanel = 0
		r.y = r.rect.Y + mermaidMargin
		return 2*mermaidMargin + previewH + gap, 0
	}

	r.mermaidTop = mermaidMargin + mermaidPreviewY
	wellTop := r.mermaidTop + previewH + 14
	r.y = r.rect.Y + wellTop + mermaidHeaderH + mermaidPadY
	wellH := mermaidHeaderH + mermaidPadY + textH + mermaidPadY + 6
	r.mermaidPanel = (wellTop - mermaidMargin) + wellH + 10
	return mermaidMargin + r.mermaidPanel + mermaidMargin + gap, wellTop
}

func mermaidLanguageButton(d decoration) ui.Rect {
	if d.mermaidHidden {
		return ui.Rect{}
	}
	return ui.Rect{X: d.rect.X + 18, Y: d.rect.Y + d.mermaidWellOff + 6, W: 104, H: 22}
}

func mermaidCopyButton(d decoration) ui.Rect {
	if d.mermaidHidden {
		return ui.Rect{X: d.rect.X + d.rect.W - 70, Y: d.rect.Y + 6, W: 64, H: 22}
	}
	return ui.Rect{X: d.rect.X + d.rect.W - 82, Y: d.rect.Y + d.mermaidWellOff + 6, W: 64, H: 22}
}

func mermaidEditButton(d decoration) ui.Rect {
	if !d.mermaidHidden {
		return ui.Rect{}
	}
	return ui.Rect{X: d.rect.X + d.rect.W - 138, Y: d.rect.Y + 6, W: 62, H: 22}
}

func mermaidZoomButton(d decoration, readOnly bool) ui.Rect {
	if !d.mermaidHidden {
		return ui.Rect{}
	}
	x := d.rect.X + d.rect.W - 206
	if readOnly {
		x = d.rect.X + d.rect.W - 138
	}
	return ui.Rect{X: x, Y: d.rect.Y + 6, W: 62, H: 22}
}

func (e *Editor) openMermaidPreview(id string) bool {
	b := e.blockByID(id)
	if b == nil || !isMermaidBlock(b) {
		return false
	}
	src := strings.TrimSpace(b.Text())
	if src == "" {
		return false
	}
	shape := e.diagram(id, src)
	if shape.err != nil {
		return false
	}
	title := i18n.T("流程图")
	switch shape.diag.Kind {
	case "sequence":
		title = i18n.T("时序图")
	case "state":
		title = i18n.T("状态图")
	case "timeline":
		title = i18n.T("时间线图")
	}
	e.mermaidViewer = mermaidViewer{
		open:       true,
		needsAlign: true,
		title:      title,
		diag:       shape.diag,
	}
	e.invalidate()
	return true
}

func (e *Editor) focusBlockStart(id string) bool {
	if e.ReadOnly {
		return false
	}
	if leaf, ok := e.Engine.LeafByID(id); ok {
		e.SetSelection(leaf.Start, leaf.Start)
		e.Focus()
		e.reveal = true
		return true
	}
	return false
}

// paintMermaidDecoration draws the unified card background, CodeFill source
// well, language bar, and gutter line numbers before selection and text run.
func (e *Editor) paintMermaidDecoration(p *ui.Painter, bounds ui.Rect, d decoration, ddx, ddy float32, t *ui.Theme) {
	if d.mermaidHidden {
		return
	}
	x := bounds.X + d.rect.X + ddx
	y := bounds.Y + d.rect.Y + ddy
	cardH := max(60, d.rect.H-2*mermaidMargin)
	card := ui.Rect{X: x, Y: y + mermaidMargin, W: d.rect.W, H: cardH}
	p.Shadow(card, 12, 0, 4, 16, 0, e.page.MathShadow)
	p.Fill(card, e.page.Popover, 12)
	border := e.page.MathBorder
	if idx, ok := e.rowIDs[d.id]; ok && e.indexedRow(idx).mermaidError != nil {
		border = t.Danger.Alpha(0.5)
	}
	p.Border(card, border, 1, 12)

	wellY := y + d.mermaidWellOff
	wellH := (card.Y + card.H - 10) - wellY
	if d.rect.W > 24 && wellH > 12 {
		well := ui.Rect{X: x + 10, Y: wellY, W: d.rect.W - 20, H: wellH}
		p.Fill(well, e.page.CodeFill, 8)
		p.Border(well, e.page.CodeBorder, 1, 8)

		lb := mermaidLanguageButton(d)
		lb.X += bounds.X + ddx
		lb.Y += bounds.Y + ddy
		e.paintLanguage(p, lb, d, t)

		if !e.printing && well.W >= 240 {
			hint := textlayout.ShapeText("↵↵", style.Of(style.Font("system-ui"), style.FontSize(11), style.FontWeight(500)), 0)
			hw, hh := hint.Size()
			pill := ui.Rect{X: well.X + well.W - hw - 92, Y: well.Y + 6, W: hw + 10, H: max(18, hh+4)}
			p.Fill(pill, t.Accent.Alpha(0.10), 4)
			hint.Draw(p, pill.X+5, pill.Y+(pill.H-hh)/2, t.Accent.Alpha(0.85))
		}
		e.paintLineNumbers(p, ui.Rect{X: bounds.X + ddx, Y: bounds.Y + ddy, W: bounds.W, H: bounds.H}, d)
	}
}

func (e *Editor) paintMermaidHover(p *ui.Painter, bounds ui.Rect, d decoration, t *ui.Theme) {
	if e.printing {
		return
	}
	ddy := e.ownerVisualDY(d.ownerID)
	offset := func(r ui.Rect) ui.Rect {
		r.X += bounds.X
		r.Y += bounds.Y + ddy
		return r
	}
	copied := d.id == e.copiedID && p.Now().Sub(e.copiedAt) < 1500*time.Millisecond
	if copied {
		p.RepaintAfter(1500*time.Millisecond - p.Now().Sub(e.copiedAt))
	}
	hoveredCard := e.hovered(d.rect, 0)
	if !copied && !hoveredCard {
		return
	}

	if d.mermaidHidden && hoveredCard && d.rect.W >= 220 {
		zrDoc := mermaidZoomButton(d, e.ReadOnly)
		if zrDoc.W > 0 {
			zr := offset(zrDoc)
			if e.hovered(zrDoc, 0) {
				p.Fill(zr, e.page.Hover, 4)
			}
			fg := e.page.Caption
			p.Icon(iconMaximize, ui.Rect{X: zr.X + 4, Y: zr.Y + 4, W: 14, H: 14}, fg)
			span := ui.Span{Text: i18n.T("放大"), Style: style.Of(style.FontSize(13), style.TextColor(fg))}
			_, th := measureSpan(p, span)
			p.RichText(zr.X+22, zr.Y+(zr.H-th)/2, 0, span)
		}
	}

	if d.mermaidHidden && hoveredCard && !e.ReadOnly {
		erDoc := mermaidEditButton(d)
		if erDoc.W > 0 {
			er := offset(erDoc)
			if e.hovered(erDoc, 0) {
				p.Fill(er, e.page.Hover, 4)
			}
			fg := e.page.Caption
			p.Icon(iconPencil, ui.Rect{X: er.X + 4, Y: er.Y + 4, W: 14, H: 14}, fg)
			span := ui.Span{Text: i18n.T("编辑"), Style: style.Of(style.FontSize(13), style.TextColor(fg))}
			_, th := measureSpan(p, span)
			p.RichText(er.X+22, er.Y+(er.H-th)/2, 0, span)
		}
	}

	crDoc := mermaidCopyButton(d)
	if d.rect.W >= 180 && (copied || hoveredCard) {
		cr := offset(crDoc)
		if e.hovered(crDoc, 0) {
			p.Fill(cr, e.page.Hover, 4)
		}
		icon, label := iconCopy, i18n.T("复制")
		fg := e.page.Caption
		scale := float32(1)
		if copied {
			icon, label = iconCheck, i18n.T("已复制")
			fg = t.Accent
			if elapsed := p.Now().Sub(e.copiedAt); elapsed >= 0 && elapsed < 160*time.Millisecond && !e.reduceMotion {
				u := float64(elapsed) / float64(160*time.Millisecond)
				scale = 1 + 0.08*float32(math.Sin(math.Pi*u))
				p.AnimationFrame()
			}
		}
		drawBtn := func() {
			p.Icon(icon, ui.Rect{X: cr.X + 4, Y: cr.Y + 4, W: 14, H: 14}, fg)
			span := ui.Span{Text: label, Style: style.Of(style.FontSize(13), style.TextColor(fg))}
			_, th := measureSpan(p, span)
			p.RichText(cr.X+22, cr.Y+(cr.H-th)/2, 0, span)
		}
		if scale != 1 {
			p.Transform(ui.Scaling(scale, scale).Around(cr.X+cr.W/2, cr.Y+cr.H/2), drawBtn)
		} else {
			drawBtn()
		}
	}
}

// paintMermaid draws the live or collapsed Mermaid diagram preview and returns
// whether it hides the raw Mermaid source text beneath it.
func (e *Editor) paintMermaid(p *ui.Painter, bounds ui.Rect, r row, t *ui.Theme) bool {
	if !isMermaidBlock(r.leaf.Block) {
		return false
	}
	dx, dy := e.visualOffset(r)
	x, y := bounds.X+r.rect.X+dx, bounds.Y+r.rect.Y+dy

	if r.mermaidError != nil {
		ew, _ := r.mermaidError.Size()
		r.mermaidError.Draw(p, x+(r.rect.W-ew)/2, y+r.mermaidTop, t.Danger)
		return false
	}
	if r.mermaid == nil {
		if !e.printing {
			hint := textlayout.ShapeText(i18n.T("输入 Mermaid 流程图、时序图、状态图或时间线图"), style.Of(style.Font("system-ui"), style.FontSize(14)), 0)
			hw, hh := hint.Size()
			hint.Draw(p, x+(r.rect.W-hw)/2, y+r.mermaidTop+(36-hh)/2, e.page.Placeholder)
		}
		return r.mermaidHidden
	}

	diag, scale := *r.mermaid, r.mermaidScale
	w := diag.W * scale
	fx := x + (r.rect.W-w)/2
	fy := y + r.mermaidTop
	if scale != 1 {
		p.Transform(ui.Scaling(scale, scale).Around(fx, fy), func() {
			e.paintMermaidDiagram(p, diag, fx, fy, t)
		})
	} else {
		e.paintMermaidDiagram(p, diag, fx, fy, t)
	}
	return r.mermaidHidden
}

func mermaidBlueCallout(pg Page) Callout {
	if c, ok := pg.Callouts[""]; ok && c.Fill.A > 0 {
		return c
	}
	return pg.Callouts["blue"]
}

func (e *Editor) paintMermaidDiagram(p *ui.Painter, diag mermaid.Diagram, ox, oy float32, t *ui.Theme) {
	pg := e.page
	blue := mermaidBlueCallout(pg)
	yellow := pg.Callouts["yellow"]

	// 1. Background containers (subgraphs & fragments).
	for _, s := range diag.Shapes {
		if s.Role == mermaid.RoleSubgraph || s.Role == mermaid.RoleFragment {
			e.paintMermaidShape(p, s, ox, oy, t, pg, blue, yellow)
		}
	}

	// 2. Edges & sequence paths.
	for _, pathOp := range diag.Paths {
		e.paintMermaidPath(p, pathOp, ox, oy, t, pg)
	}

	// 3. Foreground shapes (nodes, actors, activations, notes).
	for _, s := range diag.Shapes {
		if s.Role != mermaid.RoleSubgraph && s.Role != mermaid.RoleFragment {
			e.paintMermaidShape(p, s, ox, oy, t, pg, blue, yellow)
		}
	}

	// 4. Labels (with subtle paper pill behind edge labels so text reads clearly).
	for _, lb := range diag.Labels {
		lx := ox + lb.X
		ly := oy + lb.Y
		fg := t.Text
		if lb.Role == mermaid.RoleSubgraph || lb.Role == mermaid.RoleFragment {
			fg = pg.Caption
		}
		if lb.Pill {
			pill := ui.Rect{X: lx - 4, Y: ly - 1, W: lb.W + 8, H: lb.H + 2}
			p.Fill(pill, t.Background.Alpha(0.92), 4)
		}
		tl := e.mermaidTextLayout(lb.Text, lb.Size, lb.Bold, lb.Align, max(8, lb.W))
		_, th := tl.Size()
		drawY := ly + (lb.H-th)/2
		tl.Draw(p, lx, drawY, fg)
	}
}

func mermaidShapeColors(s mermaid.ShapeOp, t *ui.Theme, pg Page, blue, yellow Callout) (fill, border style.Color, strokeW float32) {
	strokeW = 1.25
	switch s.Role {
	case mermaid.RoleSubgraph, mermaid.RoleFragment:
		if s.Kind == mermaid.ShapePentagon {
			return pg.CodeHover.Alpha(0.28), pg.CodeBorder, 1
		}
		if s.Fill[3] > 0 {
			raw := style.RGB(s.Fill[0], s.Fill[1], s.Fill[2])
			a := float32(s.Fill[3]) / 255
			if t.Dark {
				return t.Background.Mix(raw, 0.18*a), raw.Alpha(0.40), 1
			}
			return t.Background.Mix(raw, 0.45*a), raw.Mix(t.Text, 0.22).Alpha(0.55), 1
		}
		return pg.CodeFill.Alpha(0.50), pg.CodeBorder, 1
	case mermaid.RoleActor:
		if s.Fill[3] > 0 {
			raw := style.RGB(s.Fill[0], s.Fill[1], s.Fill[2])
			a := float32(s.Fill[3]) / 255
			if t.Dark {
				return t.Background.Mix(raw, 0.28*a), raw.Alpha(0.62), strokeW
			}
			return t.Background.Mix(raw, 0.24*a), raw.Mix(t.Text, 0.18).Alpha(0.55), strokeW
		}
		return blue.Fill, blue.Border, strokeW
	case mermaid.RoleNote:
		return yellow.Fill, yellow.Border, strokeW
	case mermaid.RoleActivation:
		return t.Accent.Alpha(0.18), t.Accent.Alpha(0.68), 1
	default:
		if s.Fill[3] > 0 {
			raw := style.RGB(s.Fill[0], s.Fill[1], s.Fill[2])
			a := float32(s.Fill[3]) / 255
			if t.Dark {
				return t.Background.Mix(raw, 0.16*a), raw.Alpha(0.42), strokeW
			}
			return t.Background.Mix(raw, 0.14*a), raw.Mix(t.Text, 0.12).Alpha(0.38), strokeW
		}
		return pg.CodeFill, t.Accent.Alpha(0.45), strokeW
	}
}

func (e *Editor) paintMermaidShape(p *ui.Painter, s mermaid.ShapeOp, ox, oy float32, t *ui.Theme, pg Page, blue, yellow Callout) {
	x, y, w, h := ox+s.X, oy+s.Y, s.W, s.H
	r := ui.Rect{X: x, Y: y, W: w, H: h}
	fill, border, strokeW := mermaidShapeColors(s, t, pg, blue, yellow)

	strokeOutline := func(path *ui.Path) {
		if s.Dashed {
			path.Dash(0, 5, 4)
		}
		p.StrokePath(path, strokeW, border)
	}

	switch s.Kind {
	case mermaid.ShapeRect:
		p.Fill(r, fill, s.Radius)
		if s.Dashed {
			p.StrokeDashed(r, border, s.Radius, strokeW)
		} else {
			p.Border(r, border, strokeW, s.Radius)
		}

	case mermaid.ShapeRound:
		rad := max(s.Radius, 6)
		p.Fill(r, fill, rad)
		if s.Dashed {
			p.StrokeDashed(r, border, rad, strokeW)
		} else {
			p.Border(r, border, strokeW, rad)
		}
		if s.DividerY > 0 && s.DividerY < h {
			p.Line(x, y+s.DividerY, x+w, y+s.DividerY, 1, border)
		}

	case mermaid.ShapeStadium:
		rad := min(w, h) / 2
		p.Fill(r, fill, rad)
		p.Border(r, border, strokeW, rad)

	case mermaid.ShapeCircle:
		rad := min(w, h) / 2
		var path ui.Path
		path.Circle(x+w/2, y+h/2, rad)
		p.FillPath(&path, fill)
		p.StrokePath(&path, strokeW, border)

	case mermaid.ShapeSubroutine:
		p.Fill(r, fill, 4)
		p.Border(r, border, strokeW, 4)
		inset := min(8, w*0.14)
		p.Line(x+inset, y, x+inset, y+h, strokeW, border)
		p.Line(x+w-inset, y, x+w-inset, y+h, strokeW, border)

	case mermaid.ShapeCylinder:
		ry := min(7, h*0.18)
		kx := w * 0.28
		var body ui.Path
		body.MoveTo(x, y+ry)
		body.LineTo(x, y+h-ry)
		body.CubeTo(x, y+h-ry+ry*0.9, x+kx, y+h, x+w/2, y+h)
		body.CubeTo(x+w-kx, y+h, x+w, y+h-ry+ry*0.9, x+w, y+h-ry)
		body.LineTo(x+w, y+ry)
		body.CubeTo(x+w, y+ry-ry*0.9, x+w-kx, y, x+w/2, y)
		body.CubeTo(x+kx, y, x, y+ry-ry*0.9, x, y+ry)
		body.Close()
		p.FillPath(&body, fill)
		p.StrokePath(&body, strokeW, border)

		var frontRim ui.Path
		frontRim.MoveTo(x, y+ry)
		frontRim.CubeTo(x, y+ry+ry*0.9, x+kx, y+2*ry, x+w/2, y+2*ry)
		frontRim.CubeTo(x+w-kx, y+2*ry, x+w, y+ry+ry*0.9, x+w, y+ry)
		p.StrokePath(&frontRim, strokeW, border)

	case mermaid.ShapeDiamond:
		cx, cy := x+w/2, y+h/2
		var path ui.Path
		path.MoveTo(cx, y)
		path.LineTo(x+w, cy)
		path.LineTo(cx, y+h)
		path.LineTo(x, cy)
		path.Close()
		p.FillPath(&path, fill)
		p.StrokePath(&path, strokeW, border)

	case mermaid.ShapeHexagon:
		inset := min(14, w*0.18)
		cy := y + h/2
		var path ui.Path
		path.MoveTo(x+inset, y)
		path.LineTo(x+w-inset, y)
		path.LineTo(x+w, cy)
		path.LineTo(x+w-inset, y+h)
		path.LineTo(x+inset, y+h)
		path.LineTo(x, cy)
		path.Close()
		p.FillPath(&path, fill)
		p.StrokePath(&path, strokeW, border)

	case mermaid.ShapeParallelogram:
		skew := min(14, w*0.18)
		var path ui.Path
		path.MoveTo(x+skew, y)
		path.LineTo(x+w, y)
		path.LineTo(x+w-skew, y+h)
		path.LineTo(x, y+h)
		path.Close()
		p.FillPath(&path, fill)
		p.StrokePath(&path, strokeW, border)

	case mermaid.ShapePentagon:
		cut := min(7, min(w, h)*0.35)
		var path ui.Path
		path.MoveTo(x, y)
		path.LineTo(x+w, y)
		path.LineTo(x+w, y+h-cut)
		path.LineTo(x+w-cut, y+h)
		path.LineTo(x, y+h)
		path.Close()
		p.FillPath(&path, fill)
		strokeOutline(&path)

	case mermaid.ShapeActor:
		cx := x + w/2
		headR := min(w, h) * 0.22
		headY := y + headR + 1
		var head ui.Path
		head.Circle(cx, headY, headR)
		p.FillPath(&head, fill)
		p.StrokePath(&head, strokeW, border)

		neckY := headY + headR
		hipY := y + h*0.66
		armY := y + h*0.44
		p.Line(cx, neckY, cx, hipY, strokeW, border)
		p.Line(cx-headR*1.5, armY, cx+headR*1.5, armY, strokeW, border)
		p.Line(cx, hipY, cx-headR*1.2, y+h-1, strokeW, border)
		p.Line(cx, hipY, cx+headR*1.2, y+h-1, strokeW, border)

	case mermaid.ShapeStartState:
		rad := min(w, h) / 2
		var path ui.Path
		path.Circle(x+w/2, y+h/2, rad)
		p.FillPath(&path, t.Text.Alpha(0.85))

	case mermaid.ShapeEndState:
		cx, cy := x+w/2, y+h/2
		rad := min(w, h) / 2
		ink := t.Text.Alpha(0.85)
		var outer, inner ui.Path
		outer.Circle(cx, cy, rad)
		p.FillPath(&outer, t.Background)
		p.StrokePath(&outer, 1.5, ink)
		inner.Circle(cx, cy, rad*0.52)
		p.FillPath(&inner, ink)

	case mermaid.ShapeBar:
		p.Fill(r, t.Text.Alpha(0.85), min(3, min(w, h)/2))
	}
}

func (e *Editor) paintMermaidPath(p *ui.Painter, op mermaid.PathOp, ox, oy float32, t *ui.Theme, pg Page) {
	if len(op.Points) < 2 {
		return
	}
	pts := make([][2]float32, len(op.Points))
	for i, pt := range op.Points {
		pts[i] = [2]float32{ox + pt[0], oy + pt[1]}
	}

	col := pg.Caption
	width := float32(1.35)
	if op.Style == mermaid.EdgeThick {
		width = 2.3
		col = t.Text.Alpha(0.72)
	} else if op.Role == mermaid.RoleFragment {
		col = pg.CodeBorder
		width = 1
	}

	// Shorten shaft slightly when terminating at a filled arrowhead so the blunt
	// line cap does not poke past the tip.
	drawPts := append([][2]float32(nil), pts...)
	if op.StartMarker == mermaid.MarkerArrow {
		if ux, uy, d := segDirLen(pts[1], pts[0]); d >= 8 {
			drawPts[0] = [2]float32{pts[0][0] - ux*5, pts[0][1] - uy*5}
		}
	}
	if op.EndMarker == mermaid.MarkerArrow {
		n := len(drawPts)
		if ux, uy, d := segDirLen(drawPts[n-2], drawPts[n-1]); d >= 8 {
			drawPts[n-1] = [2]float32{pts[n-1][0] - ux*5, pts[n-1][1] - uy*5}
		}
	}

	var path ui.Path
	path.Cap(ui.RoundCap).Join(ui.RoundJoin)
	path.MoveTo(drawPts[0][0], drawPts[0][1])
	if op.Smooth && len(drawPts) >= 3 {
		for i := 1; i < len(drawPts)-1; i++ {
			prev, cur, next := drawPts[i-1], drawPts[i], drawPts[i+1]
			ux1, uy1, d1 := segDirLen(prev, cur)
			ux2, uy2, d2 := segDirLen(cur, next)
			if d1 < 2 || d2 < 2 {
				path.LineTo(cur[0], cur[1])
				continue
			}
			rad := min(float32(8), min(d1, d2)*0.35)
			inX, inY := cur[0]-ux1*rad, cur[1]-uy1*rad
			outX, outY := cur[0]+ux2*rad, cur[1]+uy2*rad
			path.LineTo(inX, inY)
			path.QuadTo(cur[0], cur[1], outX, outY)
		}
		last := drawPts[len(drawPts)-1]
		path.LineTo(last[0], last[1])
	} else {
		for _, pt := range drawPts[1:] {
			path.LineTo(pt[0], pt[1])
		}
	}
	if op.Style == mermaid.EdgeDashed {
		path.Dash(0, 5, 4)
	}
	p.StrokePath(&path, width, col)

	if op.StartMarker != mermaid.MarkerNone {
		if ux, uy, ok := segUnit(pts[1], pts[0]); ok {
			paintMermaidMarker(p, op.StartMarker, pts[0][0], pts[0][1], ux, uy, width, col, t.Background)
		}
	}
	if op.EndMarker != mermaid.MarkerNone {
		n := len(pts)
		if ux, uy, ok := segUnit(pts[n-2], pts[n-1]); ok {
			paintMermaidMarker(p, op.EndMarker, pts[n-1][0], pts[n-1][1], ux, uy, width, col, t.Background)
		}
	}
}

func paintMermaidMarker(p *ui.Painter, m mermaid.MarkerKind, tipX, tipY, ux, uy, strokeW float32, col, bg style.Color) {
	px, py := -uy, ux
	switch m {
	case mermaid.MarkerArrow:
		size := float32(9)
		halfW := float32(4.2)
		var tri ui.Path
		tri.MoveTo(tipX, tipY)
		tri.LineTo(tipX-ux*size+px*halfW, tipY-uy*size+py*halfW)
		tri.LineTo(tipX-ux*size-px*halfW, tipY-uy*size-py*halfW)
		tri.Close()
		p.FillPath(&tri, col)

	case mermaid.MarkerOpenArrow:
		size := float32(8.5)
		halfW := float32(4.5)
		var v ui.Path
		v.Cap(ui.RoundCap).Join(ui.RoundJoin)
		v.MoveTo(tipX-ux*size+px*halfW, tipY-uy*size+py*halfW)
		v.LineTo(tipX, tipY)
		v.LineTo(tipX-ux*size-px*halfW, tipY-uy*size-py*halfW)
		p.StrokePath(&v, max(1.3, strokeW), col)

	case mermaid.MarkerCircle:
		r := float32(3.8)
		cx, cy := tipX-ux*r, tipY-uy*r
		var circ ui.Path
		circ.Circle(cx, cy, r)
		p.FillPath(&circ, bg)
		p.StrokePath(&circ, max(1.3, strokeW), col)

	case mermaid.MarkerCross:
		r := float32(3.8)
		cx, cy := tipX-ux*5, tipY-uy*5
		dx1, dy1 := (ux+px)*r*0.75, (uy+py)*r*0.75
		dx2, dy2 := (ux-px)*r*0.75, (uy-py)*r*0.75
		p.Line(cx-dx1, cy-dy1, cx+dx1, cy+dy1, max(1.4, strokeW), col)
		p.Line(cx-dx2, cy-dy2, cx+dx2, cy+dy2, max(1.4, strokeW), col)
	}
}

func segDirLen(a, b [2]float32) (ux, uy, dist float32) {
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	d := float32(math.Hypot(float64(dx), float64(dy)))
	if d < 0.001 {
		return 0, 0, 0
	}
	return dx / d, dy / d, d
}

func segUnit(a, b [2]float32) (ux, uy float32, ok bool) {
	u, v, d := segDirLen(a, b)
	return u, v, d >= 0.001
}

func (v *mermaidViewer) scaleFor(w, h float32) float32 {
	if v.zoom > 0 {
		return v.zoom
	}
	dw, dh := max(1, v.diag.W), max(1, v.diag.H)
	if v.fitAll {
		return min(float32(1), (w-32)/dw, (h-32)/dh)
	}
	// Default to full readable width (up to 100%) so tall sequence diagrams
	// start crisp and scroll vertically instead of shrinking to fit height.
	return min(float32(1), (w-32)/dw)
}

func (v *mermaidViewer) clampPan(w, h float32) {
	scale := v.scaleFor(w, h)
	mx := max(0, (v.diag.W*scale+32-w)/2)
	my := max(0, (v.diag.H*scale+32-h)/2)
	v.pan.X = max(-mx, min(mx, v.pan.X))
	v.pan.Y = max(-my, min(my, v.pan.Y))
}

func (v *mermaidViewer) zoomAt(scale, x, y, w, h float32) {
	old := v.scaleFor(w, h)
	next := max(float32(0.1), min(8, scale))
	ratio := next / old
	v.pan.X = (v.pan.X-(x-w/2))*ratio + (x - w/2)
	v.pan.Y = (v.pan.Y-(y-h/2))*ratio + (y - h/2)
	v.zoom = next
	v.fitAll = false
	v.clampPan(w, h)
}

func (e *Editor) mermaidPreview() {
	c := ui.Current()
	v := &e.mermaidViewer
	if !v.open || v.diag.W <= 0 || v.diag.H <= 0 {
		return
	}

	w, h := c.Size().Get().Width, c.Size().Get().Height
	w, h = max(220, w-48), max(180, h-48)
	vw, vh := max(48, w-24), max(48, h-66)
	if v.needsAlign {
		v.needsAlign = false
		s := v.scaleFor(vw, vh)
		if v.diag.H*s+32 > vh {
			// Start at the top of tall diagrams so participants read first.
			v.pan.Y = (v.diag.H*s + 32 - vh) / 2
		}
		v.clampPan(vw, vh)
		v.shownScale, v.shownPan = s, v.pan
	}

	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			v.open = false
			e.invalidate()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		panel.Key("mermaid-preview")
		updates := ui.NewSignal(uint64(0))
		notify := func() { updates.Set(updates.Peek() + 1) }
		backdrop.Style(style.Background(e.page.Scrim)).Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0))))
		panel.Style(style.Width(w), style.Height(h)).Style(style.Padding(12)).Style(style.Gap(10)).Style(style.Radius(12)).Style(style.Background(style.Palette.Background)).Label(i18n.T("图表预览")).
			Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0), style.Scale(0.97))))
		ui.Row().Style(style.Height(32), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(v.title).Style(style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.FontSize(14), style.FontWeight(600))
			ui.DynamicOn(updates.Get, func(uint64) {
				fitLabel := i18n.T("适应窗口")
				if v.fitAll && v.zoom == 0 {
					fitLabel = i18n.T("原始大小")
				}
				ui.Button(fitLabel).Key("mermaid-fit").OnClick(func() {
					if v.fitAll && v.zoom == 0 {
						v.fitAll = false
						v.zoom = 1
						v.pan = ui.Point{}
						if v.diag.H+32 > vh {
							v.pan.Y = (v.diag.H + 32 - vh) / 2
						}
					} else {
						v.fitAll = true
						v.zoom = 0
						v.pan = ui.Point{}
					}
					v.clampPan(vw, vh)
					notify()
				})
			})
			ui.Button("−").Label(i18n.T("缩小图表")).OnClick(func() {
				v.zoomAt(v.scaleFor(vw, vh)/1.2, vw/2, vh/2, vw, vh)
				notify()
			})
			ui.Text(func() string {
				updates.Get()
				return fmt.Sprintf("%.0f%%", v.scaleFor(vw, vh)*100)
			}).Style(style.FontSize(12), style.Width(44), style.TextAlign(style.Center))
			ui.Button("+").Label(i18n.T("放大图表")).OnClick(func() {
				v.zoomAt(v.scaleFor(vw, vh)*1.2, vw/2, vh/2, vw, vh)
				notify()
			})
			ui.Button(i18n.T("关闭")).Tooltip(i18n.T("关闭 (Esc)")).OnClick(func() {
				open.Set(false)
			})
		})
		e.mermaidPreviewCanvas(vw, vh, updates.Get, notify)
	})

}

func (e *Editor) mermaidPreviewCanvas(w, h float32, watch func() uint64, notify func()) {
	c := ui.Current()
	v := &e.mermaidViewer
	canvas := ui.Box().Key("mermaid-preview-canvas").Style(style.Width(w), style.Height(h)).Style(style.Overflow(style.Clip), style.Cursor(style.CursorGrab)).Focusable().
		Role(ui.RoleImage).Label(i18n.T("图表预览画布：滚轮缩放，拖动平移"))
	canvas.Style(style.Pressed(style.Cursor(style.CursorGrabbing)))
	ui.Effect(func() {
		watch()
		_ = c.Theme()
		_ = c.Preferences().ReduceMotion
		canvas.Repaint()
	})
	dragBy(canvas, func(dx, dy float32) {
		v.pan.X += dx
		v.pan.Y += dy
		v.clampPan(w, h)
		v.shownPan = v.pan
		canvas.Repaint()
	}, nil)

	handleCanvasInput := canvasinput.Handler(func(ev canvasinput.Event) bool {

		switch ev.Kind {
		case canvasinput.Zoom:
			v.zoomAt(v.scaleFor(w, h)*ev.Scale, ev.X, ev.Y, w, h)
			v.shownScale = v.scaleFor(w, h)
			v.shownPan = v.pan
			notify()
			return true
		case canvasinput.Scroll:
			if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
				v.zoomAt(v.scaleFor(w, h)*float32(math.Exp(-float64(ev.DY)*0.003)), ev.X, ev.Y, w, h)
			} else {
				v.pan.X -= ev.DX
				v.pan.Y -= ev.DY
				v.clampPan(w, h)
				v.shownPan = v.pan
			}
			notify()
			return true
		case canvasinput.KeyDown:
			switch ev.Key {
			case ui.KeyEqual:
				v.zoomAt(v.scaleFor(w, h)*1.2, w/2, h/2, w, h)
			case ui.KeyMinus:
				v.zoomAt(v.scaleFor(w, h)/1.2, w/2, h/2, w, h)
			case ui.KeyLeft:
				v.pan.X += 40
			case ui.KeyRight:
				v.pan.X -= 40
			case ui.KeyUp:
				v.pan.Y += 40
			case ui.KeyDown:
				v.pan.Y -= 40
			case ui.Key0:
				v.zoom, v.fitAll, v.pan = 0, false, ui.Point{}
				s := v.scaleFor(w, h)
				if v.diag.H*s+32 > h {
					v.pan.Y = (v.diag.H*s + 32 - h) / 2
				}
			default:
				return false
			}
			v.clampPan(w, h)
			notify()
			return true
		}
		return false
	})
	handleCanvasInput.Keys(canvas)
	handleCanvasInput.Gestures(canvas)
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		v.clampPan(w, h)
		targetScale := v.scaleFor(w, h)
		targetPan := v.pan
		now := p.Now()
		if v.shownScale <= 0 || c.Preferences().ReduceMotion {
			v.shownScale, v.shownPan, v.zoomAtTime = targetScale, targetPan, now
		} else {
			dt := now.Sub(v.zoomAtTime).Seconds()
			v.zoomAtTime = now
			if dt > 0 && dt < 0.25 {
				alpha := 1 - float32(math.Exp(-dt/0.036))
				v.shownScale += (targetScale - v.shownScale) * alpha
				v.shownPan.X += (targetPan.X - v.shownPan.X) * alpha
				v.shownPan.Y += (targetPan.Y - v.shownPan.Y) * alpha
			}
			if math.Abs(float64(targetScale-v.shownScale)) < 0.0015 &&
				math.Abs(float64(targetPan.X-v.shownPan.X)) < 0.35 &&
				math.Abs(float64(targetPan.Y-v.shownPan.Y)) < 0.35 {
				v.shownScale, v.shownPan = targetScale, targetPan
			} else {
				p.RepaintNext()
			}
		}
		t := c.Theme()

		scale, pan := v.shownScale, v.shownPan
		if scale <= 0 {
			scale = targetScale
		}
		pw, ph := v.diag.W*scale, v.diag.H*scale
		ox := r.X + (w-pw)/2 + pan.X
		oy := r.Y + (h-ph)/2 + pan.Y
		if scale != 1 {
			p.Transform(ui.Scaling(scale, scale).Around(ox, oy), func() {
				e.paintMermaidDiagram(p, v.diag, ox, oy, t)
			})
		} else {
			e.paintMermaidDiagram(p, v.diag, ox, oy, t)
		}
	})
}
