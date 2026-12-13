package app

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	qaMermaidPad       = float32(14)
	qaMermaidMinHeight = float32(88)
	qaMermaidMaxHeight = float32(340)
	qaMermaidCacheMax  = 64
	qaMermaidLayoutMax = 2048
)

type qaMermaidCacheEntry struct {
	diag mermaid.Diagram
	err  error
}

var (
	qaMermaidCacheMu sync.Mutex
	qaMermaidCache   = map[string]qaMermaidCacheEntry{}
	qaMermaidHits    uint64
	qaMermaidMisses  uint64

	qaMermaidLayoutMu sync.Mutex
	qaMermaidLayouts  = map[string]*textlayout.TextLayout{}
)

func isQAMermaidLang(lang string) bool {
	return strings.EqualFold(strings.TrimSpace(lang), "mermaid")
}

// qaMermaidFenceOpen reports whether a raw Markdown fenced code block is still
// missing its closing fence (for example while an assistant reply is streaming).
func qaMermaidFenceOpen(raw string) bool {
	trimmed := strings.TrimRight(raw, "\r\n")
	if trimmed == "" {
		return false
	}
	firstNL := strings.IndexByte(trimmed, '\n')
	firstLine := trimmed
	if firstNL >= 0 {
		firstLine = trimmed[:firstNL]
	}
	firstLine = strings.TrimLeft(firstLine, " \t>")
	if len(firstLine) < 3 || (firstLine[0] != '`' && firstLine[0] != '~') {
		return false
	}
	fenceCh := firstLine[0]
	fenceLen := 0
	for fenceLen < len(firstLine) && firstLine[fenceLen] == fenceCh {
		fenceLen++
	}
	if fenceLen < 3 {
		return false
	}
	if firstNL < 0 {
		return true
	}
	lastNL := strings.LastIndexByte(trimmed, '\n')
	lastLine := strings.TrimLeft(trimmed[lastNL+1:], " \t>")
	closeLen := 0
	for closeLen < len(lastLine) && lastLine[closeLen] == fenceCh {
		closeLen++
	}
	if closeLen < fenceLen {
		return true
	}
	return strings.Trim(lastLine[closeLen:], " \t\r") != ""
}

func qaMermaidTextLayout(text string, size float32, bold bool, align int, maxW float32) *textlayout.TextLayout {
	weight := 400
	if bold {
		weight = 600
	}
	key := fmt.Sprintf("%s|%g|%d|%d|%g", text, size, weight, align, maxW)

	qaMermaidLayoutMu.Lock()
	if l, ok := qaMermaidLayouts[key]; ok {
		qaMermaidLayoutMu.Unlock()
		return l
	}
	qaMermaidLayoutMu.Unlock()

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

	qaMermaidLayoutMu.Lock()
	if len(qaMermaidLayouts) >= qaMermaidLayoutMax {
		clear(qaMermaidLayouts)
	}
	qaMermaidLayouts[key] = l
	qaMermaidLayoutMu.Unlock()
	return l
}

func qaMermaidMeasure(text string, size float32, bold bool) (w, h float32) {
	if text == "" {
		return 0, size * 1.3
	}
	return qaMermaidTextLayout(text, size, bold, 0, 0).Size()
}

// qaParseMermaid parses and lays out Mermaid source with a bounded in-memory
// cache so repeated UI frames do not re-parse identical diagrams.
func qaParseMermaid(src string) (mermaid.Diagram, error) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return mermaid.Diagram{}, fmt.Errorf("empty mermaid diagram")
	}

	qaMermaidCacheMu.Lock()
	if ent, ok := qaMermaidCache[trimmed]; ok {
		qaMermaidHits++
		qaMermaidCacheMu.Unlock()
		return ent.diag, ent.err
	}
	qaMermaidMisses++
	qaMermaidCacheMu.Unlock()

	diag, err := mermaid.ParseAndLayout(trimmed, qaMermaidMeasure)
	if err == nil && (diag.W <= 0 || diag.H <= 0) {
		err = fmt.Errorf("zero mermaid bounds")
	}

	qaMermaidCacheMu.Lock()
	if len(qaMermaidCache) >= qaMermaidCacheMax {
		clear(qaMermaidCache)
	}
	qaMermaidCache[trimmed] = qaMermaidCacheEntry{diag: diag, err: err}
	qaMermaidCacheMu.Unlock()
	return diag, err
}

func qaMermaidKindLabel(kind string) string {
	switch kind {
	case "sequence":
		return i18n.T("时序图")
	case "state":
		return i18n.T("状态图")
	case "timeline":
		return i18n.T("时间线图")
	default:
		return i18n.T("流程图")
	}
}

func (a *App) qaMermaidPaperDark() bool {
	c := ui.Current()
	if a != nil {
		return a.paperDark
	}
	return c.Theme().Dark
}

func (a *App) qaMermaidDocTheme(dark bool) *ui.Theme {
	if a != nil {
		return a.documentTheme(dark)
	}
	return documentTheme(dark)
}

func (a *App) qaMermaidPageStyle(dark bool) editor.Page {
	if a != nil {
		return a.pageStyle(dark)
	}
	return pageStyle(dark)
}

// qaMermaidCard renders a Mermaid code block inside the assistant chat panel as
// a native vector preview card with Source/Preview toggle, Copy, Insert into
// Doc, and Save as Whiteboard actions. Incomplete or unparseable Mermaid blocks
// (such as during streaming) fall back quietly to qaMarkdownCode without errors.
func (a *App) qaMermaidCard(turn *qaTurn, b *qaBlock) {
	// Streaming protection: keep showing as a normal code block while the
	// fenced block is still open during streaming.
	c := ui.Current()
	if turn != nil && (turn.running || turn.revealing || turn.view.streaming) && qaMermaidFenceOpen(b.raw) {
		qaMarkdownCode(b, a.qaReadingStyle())
		return
	}

	diag, err := qaParseMermaid(b.text)
	if err != nil {
		qaMarkdownCode(b, a.qaReadingStyle())
		return
	}

	paperDark := a.qaMermaidPaperDark()
	docTheme := a.qaMermaidDocTheme(paperDark)
	pg := a.qaMermaidPageStyle(paperDark)
	state := qaCodeStateFor(b)
	anim := ui.Animation{Duration: 150 * time.Millisecond, Ease: qaCiteEase}

	card := ui.Column().Key("mermaid-card").Style(style.Radius(12), style.Background(pg.CodeFill), style.Shadow(style.BoxShadow{X: 0, Y: 1.5, Blur: 4, Spread: 0, Color: pg.CodeCard.Shadow}), style.Overflow(style.Clip))
	card.Style(style.BorderWidth(1), style.BorderColor(pg.CodeBorder), style.Hover(style.BorderColor(pg.CodeCard.BorderHover)), ui.Animate(&ui.Transition{Animation: anim, Colors: true}))
	changed := ui.NewSignal(0)
	refresh := func() { changed.Set(changed.Peek() + 1) }
	card.Children(func() {
		ui.DynamicOn(changed.Get, func(int) {
			const copyFeedbackDur = 1500 * time.Millisecond
			wait := state.copiedAt.Add(copyFeedbackDur).Sub(c.Now())
			copied := !state.copiedAt.IsZero() && wait > 0
			if copied {
				ui.OnCleanup(c.After(wait, refresh))
			}

			// Header bar: diagram type + Source/Preview toggle + Copy.
			ui.Row().Key("head").Style(style.Height(34), style.Padding(0, 8, 0, 11), style.Gap(6), style.Align(style.Center), style.Background(pg.CodeCard.HeaderFill)).Children(func() {
				ui.Icon(iconWorkflow).Style(style.FontSize(13), style.TextColor(pg.CodeCard.HeaderMuted), style.NoShrink(true))
				ui.Text("Mermaid").Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pg.CodeCard.HeaderInk), style.NoWrap(true))
				ui.Row().Key("kind").Style(style.Radius(999), style.Padding(1, 6), style.Align(style.Center), style.Background(pg.CodeCard.BadgeFill)).Children(func() {
					ui.Text(qaMermaidKindLabel(diag.Kind)).Style(style.FontSize(10.5), style.TextColor(pg.CodeCard.HeaderMuted), style.NoWrap(true))
				})

				ui.Spacer()

				toggleIcon, toggleText, toggleTip := iconCode, i18n.T("源码"), i18n.T("查看 Mermaid 源码")
				if state.showSource {
					toggleIcon, toggleText, toggleTip = iconWorkflow, i18n.T("预览"), i18n.T("切换图形预览")
				}
				qaMermaidPillButton("toggle-source", toggleIcon, toggleText, toggleTip, pg, state.showSource, false).OnClick(func() {
					state.showSource = !state.showSource
					refresh()
				})

				copyBtn := ui.Row().Key("copy").Style(style.Radius(6), style.Padding(4, 8), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("复制代码")).Tooltip(i18n.T("复制代码"))
				if copied {
					copyBtn.Style(style.Background(pg.CodeCard.CopiedFill))
					copyBtn.Children(func() {
						ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(pg.CodeCard.CopiedInk))
						ui.Text(i18n.T("已复制")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pg.CodeCard.CopiedInk), style.NoWrap(true))
					})
				} else {
					pillBg := pg.CodeCard.PillFill
					copyBtn.Style(style.Hover(style.Background(pg.CodeCard.PillHover)))
					copyBtn.Style(style.Background(pillBg))
					copyBtn.Children(func() {
						ui.Icon(iconCopy).Style(style.FontSize(12), style.TextColor(pg.CodeCard.HeaderInk))
						ui.Text(i18n.T("复制")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pg.CodeCard.HeaderInk), style.NoWrap(true))
					})
				}
				copyBtn.OnClick(func() {
					c.WriteClipboard(b.text)
					state.copiedAt = c.Now()
					refresh()
				})
			})

			ui.Box().Key("div-top").Style(style.Height(1), style.Background(pg.CodeCard.HeaderDivider))

			// Body: native vector diagram preview or highlighted Mermaid source.
			if state.showSource {
				spans := editor.CodeSpansFor("mermaid", b.text, pg)
				qaCodeText(spans, a.qaReadingStyle())
			} else {
				estW := float32(320)
				if state.canvasW > 40 {
					estW = state.canvasW
				} else if a != nil && a.qa.shown > 80 {
					estW = a.qa.shown - 46
				}
				availW := max(60, estW-2*qaMermaidPad)
				scale := float32(1)
				if diag.W > availW {
					scale = availW / diag.W
				}
				maxBodyH := qaMermaidMaxHeight - 2*qaMermaidPad
				if diag.H*scale > maxBodyH {
					scale = maxBodyH / diag.H
				}
				scale = max(0.1, scale)
				boxH := min(qaMermaidMaxHeight, max(qaMermaidMinHeight, diag.H*scale+2*qaMermaidPad))

				canvas := ui.Box().Key("canvas").Style(style.Height(boxH), style.Background(docTheme.Background), style.Overflow(style.Clip)).
					Role(ui.RoleImage).Label(i18n.T("Mermaid 图表预览"))
				canvas.Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W > 40 && math.Abs(float64(r.W-state.canvasW)) > 1 {
						state.canvasW = r.W
						p.RepaintNext()
					}
					aw := max(24, r.W-2*qaMermaidPad)
					ah := max(24, r.H-2*qaMermaidPad)
					drawScale := min(float32(1), aw/max(1, diag.W), ah/max(1, diag.H))
					drawScale = max(0.05, drawScale)
					dw := diag.W * drawScale
					dh := diag.H * drawScale
					ox := r.X + (r.W-dw)/2
					oy := r.Y + (r.H-dh)/2
					p.Clip(r, 0, func() {
						if drawScale != 1 {
							p.Transform(ui.Scaling(drawScale, drawScale).Around(ox, oy), func() {
								paintQAMermaidDiagram(p, diag, ox, oy, docTheme, pg)
							})
						} else {
							paintQAMermaidDiagram(p, diag, ox, oy, docTheme, pg)
						}
					})
				})
			}

			ui.Box().Key("div-bot").Style(style.Height(1), style.Background(pg.CodeCard.HeaderDivider))

			// Footer action bar: Insert into current document + Save as Whiteboard.
			ui.Row().Key("foot").Style(style.Height(34), style.Padding(0, 8), style.Gap(6), style.Align(style.Center), style.Background(pg.CodeCard.HeaderFill)).Children(func() {
				ui.Spacer()

				canInsert := a.canInsertMermaidIntoDoc()
				insertTip := i18n.T("插入到当前打开的 Markdown 文档")
				if !canInsert {
					insertTip = i18n.T("请先打开一篇 Markdown 文档")
				}
				qaMermaidPillButton("insert-doc", iconFilePlus, i18n.T("插入文档"), insertTip, pg, false, !canInsert).OnClick(func() {
					a.insertMermaidIntoCurrentDoc(b.text)
				})

				canBoard := a.canSaveMermaidAsWhiteboard()
				qaMermaidPillButton("save-board", iconWhiteboard, i18n.T("存为白板"), i18n.T("将图表另存为手绘白板"), pg, false, !canBoard).OnClick(func() {
					a.saveMermaidAsWhiteboard(b.text)
				})
			})
		})
	})
}

func qaMermaidPillButton(key string, icon *ui.SVG, label, tooltip string, pg editor.Page, active, muted bool) ui.Element {
	btn := ui.Row().Key(key).Style(style.Radius(6), style.Padding(4, 8), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(label).Tooltip(tooltip)

	bg := pg.CodeCard.PillFill
	ink := pg.CodeCard.HeaderInk
	if active {
		bg = pg.CodeCard.ActivePillFill
		ink = pg.CodeCard.ActivePillInk
	} else if muted {
		ink = pg.CodeCard.HeaderMuted
	}
	if !active {
		btn.Style(style.Hover(style.Background(pg.CodeCard.PillHover)))
	}
	btn.Style(style.Background(bg))
	if muted {
		btn.Style(ui.LiveOpacity(0.75))
	}
	btn.Children(func() {
		ui.Icon(icon).Style(style.FontSize(12), style.TextColor(ink))
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(ink), style.NoWrap(true))
	})
	return btn
}

// currentMarkdownDoc returns the currently open editable Markdown document,
// or nil when no document is open or when the active view is non-Markdown.
func (a *App) currentMarkdownDoc() *document {
	if a == nil || a.doc == nil || a.doc.loadErr != nil {
		return nil
	}
	d := a.doc
	if d.isWhiteboard() || d.isDatabase() || d.isPDF() || d.isBook() || d.isMDZ() || d.ed == nil {
		return nil
	}
	return d
}

func (a *App) canInsertMermaidIntoDoc() bool {
	d := a.currentMarkdownDoc()
	return d != nil && !d.ed.ReadOnly
}

func (a *App) canSaveMermaidAsWhiteboard() bool {
	if a == nil || a.state == nil {
		return false
	}
	sp := a.state.ActiveSpace()
	return sp != nil && !sp.IsExternal()
}

// insertMermaidIntoCurrentDoc inserts a Mermaid fenced code block into the
// currently open Markdown document after the caret/selection (or replacing an
// empty paragraph at the caret) as a single undoable Engine edit.
func (a *App) insertMermaidIntoCurrentDoc(mermaidSrc string) bool {
	if a == nil {
		return false
	}
	d := a.currentMarkdownDoc()
	if d == nil {
		a.notify("请先打开一篇 Markdown 文档")
		return false
	}
	if d.ed.ReadOnly {
		a.notify("当前文档处于只读模式")
		return false
	}
	code := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(mermaidSrc, "\r\n", "\n"), "\r", "\n"))
	if code == "" {
		return false
	}

	if d.source {
		d.syncSourceToModel()
	}
	d.ed.UnmarkText()

	block := model.NewBlock("code", code)
	block.Language = "mermaid"

	if d.ed.Anchor > d.ed.Caret {
		// Backward selection: insert right after the selection end block.
		leaf := d.ed.Engine.LeafAt(d.ed.Anchor)
		idx := len(d.ed.Doc.Blocks)
		for i, blk := range d.ed.Doc.Blocks {
			if blk.ID == leaf.Owner {
				idx = i + 1
				break
			}
		}
		d.ed.Engine.InsertAt(idx, block)
	} else {
		d.ed.Engine.Insert(block)
	}

	d.ed.RevealBlock(block.ID)
	if d.source {
		d.refreshSourceFromModel()
	}
	a.notify("已插入到当前文档")
	return true
}

// saveMermaidAsWhiteboard converts Mermaid source into a hand-drawn whiteboard
// file (.excalidraw.svg) with a non-colliding filename in the active Space,
// refreshes the sidebar tree, opens the whiteboard, and notifies the user.
func (a *App) saveMermaidAsWhiteboard(mermaidSrc string) (string, bool) {
	if a == nil || a.state == nil {
		return "", false
	}
	sp := a.state.ActiveSpace()
	if sp == nil {
		return "", false
	}
	if sp.IsExternal() {
		a.notify("请在普通空间中另存为白板。")
		return "", false
	}
	if !a.flush() {
		return "", false
	}

	code := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(mermaidSrc, "\r\n", "\n"), "\r", "\n"))
	elems, err := editor.ConvertMermaidToWhiteboard(code, 420, 260)
	if err != nil {
		a.notify("转为白板失败：%v", err)
		return "", false
	}

	scene := whiteboard.NewScene()
	scene.Elements = append(scene.Elements, elems...)
	whiteboard.UpdateBindings(scene)

	content, err := whiteboard.ExportEmbeddedSVG(scene, whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		a.notify("生成白板失败：%v", err)
		return "", false
	}

	rel, err := vault.CreateFile(sp.Root, "", i18n.T("图表"), vault.ExtWhiteboard, content)
	if err != nil {
		a.notify("保存白板失败：%v", err)
		return "", false
	}

	clear(a.wbCache)
	a.wbOrder = nil
	a.clearPicks("")
	a.refreshTree()
	a.open(rel)
	if d := a.doc; d != nil && d.rel == rel && d.board != nil {
		d.board.Focus()
	}
	a.refreshSearch()
	a.notify("已另存为白板：%s", vault.Title(rel))
	return rel, true
}

// --- Vector Mermaid Diagram Painting (mirrors internal/editor/mermaid.go) ---

func qaMermaidBlueCallout(pg editor.Page) editor.Callout {
	if c, ok := pg.Callouts[""]; ok && c.Fill.A > 0 {
		return c
	}
	return pg.Callouts["blue"]
}

func paintQAMermaidDiagram(p *ui.Painter, diag mermaid.Diagram, ox, oy float32, t *ui.Theme, pg editor.Page) {
	blue := qaMermaidBlueCallout(pg)
	yellow := pg.Callouts["yellow"]

	// 1. Background containers (subgraphs & fragments).
	for _, s := range diag.Shapes {
		if s.Role == mermaid.RoleSubgraph || s.Role == mermaid.RoleFragment {
			paintQAMermaidShape(p, s, ox, oy, t, pg, blue, yellow)
		}
	}

	// 2. Edges & sequence paths.
	for _, pathOp := range diag.Paths {
		paintQAMermaidPath(p, pathOp, ox, oy, t, pg)
	}

	// 3. Foreground shapes (nodes, actors, activations, notes).
	for _, s := range diag.Shapes {
		if s.Role != mermaid.RoleSubgraph && s.Role != mermaid.RoleFragment {
			paintQAMermaidShape(p, s, ox, oy, t, pg, blue, yellow)
		}
	}

	// 4. Labels.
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
		tl := qaMermaidTextLayout(lb.Text, lb.Size, lb.Bold, lb.Align, max(8, lb.W))
		_, th := tl.Size()
		drawY := ly + (lb.H-th)/2
		tl.Draw(p, lx, drawY, fg)
	}
}

func qaMermaidShapeColors(s mermaid.ShapeOp, t *ui.Theme, pg editor.Page, blue, yellow editor.Callout) (fill, border style.Color, strokeW float32) {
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

func paintQAMermaidShape(p *ui.Painter, s mermaid.ShapeOp, ox, oy float32, t *ui.Theme, pg editor.Page, blue, yellow editor.Callout) {
	x, y, w, h := ox+s.X, oy+s.Y, s.W, s.H
	r := ui.Rect{X: x, Y: y, W: w, H: h}
	fill, border, strokeW := qaMermaidShapeColors(s, t, pg, blue, yellow)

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

func paintQAMermaidPath(p *ui.Painter, op mermaid.PathOp, ox, oy float32, t *ui.Theme, pg editor.Page) {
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

	drawPts := append([][2]float32(nil), pts...)
	if op.StartMarker == mermaid.MarkerArrow {
		if ux, uy, d := qaMermaidSegDirLen(pts[1], pts[0]); d >= 8 {
			drawPts[0] = [2]float32{pts[0][0] - ux*5, pts[0][1] - uy*5}
		}
	}
	if op.EndMarker == mermaid.MarkerArrow {
		n := len(drawPts)
		if ux, uy, d := qaMermaidSegDirLen(drawPts[n-2], drawPts[n-1]); d >= 8 {
			drawPts[n-1] = [2]float32{pts[n-1][0] - ux*5, pts[n-1][1] - uy*5}
		}
	}

	var path ui.Path
	path.Cap(ui.RoundCap).Join(ui.RoundJoin)
	path.MoveTo(drawPts[0][0], drawPts[0][1])
	if op.Smooth && len(drawPts) >= 3 {
		for i := 1; i < len(drawPts)-1; i++ {
			prev, cur, next := drawPts[i-1], drawPts[i], drawPts[i+1]
			ux1, uy1, d1 := qaMermaidSegDirLen(prev, cur)
			ux2, uy2, d2 := qaMermaidSegDirLen(cur, next)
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
		if ux, uy, ok := qaMermaidSegUnit(pts[1], pts[0]); ok {
			paintQAMermaidMarker(p, op.StartMarker, pts[0][0], pts[0][1], ux, uy, width, col, t.Background)
		}
	}
	if op.EndMarker != mermaid.MarkerNone {
		n := len(pts)
		if ux, uy, ok := qaMermaidSegUnit(pts[n-2], pts[n-1]); ok {
			paintQAMermaidMarker(p, op.EndMarker, pts[n-1][0], pts[n-1][1], ux, uy, width, col, t.Background)
		}
	}
}

func paintQAMermaidMarker(p *ui.Painter, m mermaid.MarkerKind, tipX, tipY, ux, uy, strokeW float32, col, bg style.Color) {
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

func qaMermaidSegDirLen(a, b [2]float32) (ux, uy, dist float32) {
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	d := float32(math.Hypot(float64(dx), float64(dy)))
	if d < 0.001 {
		return 0, 0, 0
	}
	return dx / d, dy / d, d
}

func qaMermaidSegUnit(a, b [2]float32) (ux, uy float32, ok bool) {
	u, v, d := qaMermaidSegDirLen(a, b)
	return u, v, d >= 0.001
}
