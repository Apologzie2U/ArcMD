package editor

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type toolDef struct {
	tool  BoardTool
	icon  *ui.SVG
	label string
	key   string
}

var boardTools = []toolDef{
	{ToolHand, iconHand, "抓手", "H"},
	{ToolSelect, iconPointer, "选择", "V"},
	{ToolRect, iconSquare, "矩形", "R"},
	{ToolDiamond, iconDiamond, "菱形", "D"},
	{ToolEllipse, iconCircle, "椭圆", "O"},
}

var boardSecondaryTools = []toolDef{
	{ToolArrow, iconArrowUpRight, "箭头", "A"},
	{ToolLine, iconMinusLine, "直线", "L"},
	{ToolFreedraw, iconPencil, "自由画笔", "P"},
	{ToolText, iconType, "文字", "T"},
	{ToolNote, iconStickyNote, "文档便签", "N"},
	{ToolFrame, iconFrame, "画框", "F"},
	{ToolLaser, iconLaser, "激光笔", "K"},
	{ToolEraser, iconEraser, "橡皮擦", "E"},
}

type commandTextClient struct {
	run func(name string, do bool) bool
}

func (commandTextClient) InsertText(string, bool, int, int)   {}
func (commandTextClient) Compose(string, int, bool, int, int) {}
func (commandTextClient) EndComposition()                     {}
func (commandTextClient) TextInputState() ui.TextInputState   { return ui.TextInputState{} }
func (commandTextClient) RefusesComposition() bool            { return true }
func (c commandTextClient) Command(name string, run bool) bool {
	if c.run != nil {
		return c.run(name, run)
	}
	return false
}

// BoardView renders an interactive Excalidraw-style whiteboard inside the
// surrounding container and returns its root element.
func BoardView(b *Board, o BoardOptions) ui.Element {
	c := ui.Current()
	if b == nil {
		return ui.Box()
	}
	if o.Theme == nil {
		o.Theme = c.Theme()
	}
	pg := pageOf(o.Page, o.Theme)
	wb := pg.Whiteboard
	b.ReadOnly = o.ReadOnly
	b.liveMods = c.Modifiers()

	root := ui.Box().Key("whiteboard-root").Style(s.Grow(1), s.Width(s.Percent(100)), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
	root.Children(func() {
		services := c
		canvas := ui.Box().Key("board-canvas").Style(s.Width(s.Fill), s.Height(s.Fill)).Focusable().FocusRing(false).
			Role(ui.RoleGroup).Label(i18n.T("手绘白板"))
		canvas.TextClient(commandTextClient{run: func(name string, do bool) bool {
			switch name {
			case "selectAll":
				if len(b.Scene.Elements) == 0 {
					return false
				}
				if do {
					b.Selected = map[string]bool{}
					for _, el := range b.Scene.Elements {
						if el != nil {
							b.Selected[el.ID] = true
						}
					}
					b.changed()
				}
				return true
			case "copy":
				if len(b.selectedList()) == 0 {
					return false
				}
				if do && b.copySelected(services.WriteClipboard) {
					b.changed()
				}
				return true
			case "cut":
				if b.ReadOnly || len(b.selectedList()) == 0 {
					return false
				}
				if do && b.cutSelected(services.WriteClipboard, o) {
					b.changed()
				}
				return true
			case "paste":
				if b.ReadOnly {
					return false
				}
				if do && b.pasteFromClipboard(services.Clipboard().Text, o) {
					b.changed()
				}
				return true
			case "delete":
				if b.ReadOnly || len(b.selectedList()) == 0 {
					return false
				}
				if do {
					if b.deleteSelected() && o.OnChange != nil {
						o.OnChange()
					}
					b.changed()
				}
				return true
			case "undo":
				if b.ReadOnly || !b.History.CanUndo() {
					return false
				}
				if do {
					if b.Undo() && o.OnChange != nil {
						o.OnChange()
					}
					b.changed()
				}
				return true
			case "redo":
				if b.ReadOnly || !b.History.CanRedo() {
					return false
				}
				if do {
					if b.Redo() && o.OnChange != nil {
						o.OnChange()
					}
					b.changed()
				}
				return true
			}
			return false
		}})
		canvasSize := canvas.Size()
		ui.Effect(func() {
			b.observe()
			size := canvasSize.Get()
			if size.Width > 0 && size.Height > 0 {
				b.ensureViewportFit(size.Width, size.Height)
			}
			if b.RequestFocus {
				canvas.Focus()
				b.RequestFocus = false
			}
			canvas.Style(s.Cursor(b.cursorFor()))
			canvas.Repaint()
		})
		canvas.OnHover(func(in bool) {
			if !in {
				b.hoverValid = false
				canvas.Style(s.Cursor(b.cursorFor()))
				canvas.Repaint()
			}
		})
		handleCanvasInput := canvasinput.Handler(func(ev canvasinput.Event) bool {
			handled := b.handleInput(ev, b.lastRect, services.Clipboard().Text, services.WriteClipboard, o)
			canvas.Style(s.Cursor(b.cursorFor()))
			if handled && ev.Kind != canvasinput.PointerMove {
				b.changed()
			}
			if ev.Kind == canvasinput.PointerMove {
				canvas.Repaint()
			}
			return handled
		})
		handleCanvasInput.Keys(canvas)
		handleCanvasInput.Gestures(canvas)
		handleCanvasInput.PointerEvents(canvas)
		glassContextMenu(canvas, o.Theme, pg, func(m *PopupMenu) {
			b.buildContextMenu(m, services.Clipboard().Text, services.WriteClipboard, o)
		})
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			b.lastRect = r
			b.ensureViewportFit(r.W, r.H)
			b.paintCanvas(p, r, wb, o.Theme, o)
			if len(b.Scene.Elements) == 0 && b.editingID == "" {
				b.paintEmptyPrompt(p, r, wb, o.Theme)
			}
		})

		ui.DynamicOn(func() string { b.observe(); return b.editingID }, func(string) { b.inlineTextOverlay(wb, o) })
		ui.DynamicOn(b.observe, func(uint64) {

			if !b.ReadOnly {
				b.floatingToolIsland(wb, o)
				if o.Compact {
					b.compactStyleBar(wb, o)
				} else {
					b.floatingStylePanel(wb, o)
				}
				b.shapesPopover(wb, o)
				b.mermaidPopover(wb, o)
				b.libraryDrawer(wb, o)
			}
			b.bottomZoomBar(wb, o)

			if b.ReadOnly && !o.Compact {
				b.readOnlyChip(wb, o)
			}
		})
		ui.DynamicOn(func() bool { b.observe(); return b.linkPopoverOpen }, func(bool) { b.linkPickerPopover(wb, o) })
	})
	return root
}

// Corner renders the whiteboard controls in the document toolbar's right corner.
func (b *Board) Corner(o BoardOptions, setReadOnly func(bool)) {
	c := ui.Current()
	if b == nil {
		return
	}
	if o.Theme == nil {
		o.Theme = c.Theme()
	}
	pg := pageOf(o.Page, o.Theme)
	wb := pg.Whiteboard
	t := o.Theme

	ui.Row().Key("board-corner").Style(s.Gap(2), s.Align(s.Center)).Children(func() {
		count := len(b.Scene.Elements)
		countLabel := fmt.Sprintf(i18n.T("%d 个图形"), count)
		if count == 0 {
			countLabel = i18n.T("白板暂无图形")
		}
		ui.Text(countLabel).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(0, 6), s.NoWrap(true))

		linkAnchor := toolButton("board-links", iconLink, i18n.T("关联文档"), b.linksPanelOpen)
		b.linkedDocsPopover(linkAnchor, wb, t, o)

		if o.ExportSVG != nil {
			toolButton("board-svg", iconCopy, i18n.T("导出 SVG"), false).OnClick(func() {
				o.ExportSVG()
			})
		}

		icon, tip := iconUnlocked, i18n.T("编辑中，点击设为只读")
		if b.ReadOnly {
			icon, tip = iconLocked, i18n.T("只读，点击恢复编辑")
		}
		toolButton("board-lock", icon, tip, b.ReadOnly).OnClick(func() {
			if setReadOnly != nil {
				setReadOnly(!b.ReadOnly)
			}
		})
	})
}

func (b *Board) linkedDocsPopover(anchor ui.Element, wb WhiteboardStyle, t *ui.Theme, o BoardOptions) {
	open := ui.NewSignal(b.linksPanelOpen)
	ui.Watch(open.Get, func(on, _ bool) { b.linksPanelOpen = on })
	anchor.OnClick(func() { open.Set(!open.Peek()) })
	ui.Popover(anchor, open, func(panel ui.Element) {
		col := panel.Key("board-links-pop").Style(s.Width(250), s.Padding(10), s.Gap(8), s.Radius(10), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: wb.IslandShadow}))
		col.Children(func() {
			ui.Dynamic(func() {
				seen := map[string]bool{}
				var targets []string
				for _, l := range b.Scene.WikiLinks() {
					k := strings.ToLower(l.Target)
					if !seen[k] {
						seen[k] = true
						targets = append(targets, l.Target)
					}
				}
				var mentions []string
				var loading bool
				if o.LinkedMentions != nil {
					mentions, loading = o.LinkedMentions()
				}
				if !loading && len(targets) == 0 && len(mentions) == 0 {
					ui.Text(i18n.T("白板暂无关联文档")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(t.Text))
					ui.Text(i18n.T("在图形属性或文字中输入 [[文档名]] 即可关联")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
					return
				}
				if len(targets) > 0 {
					ui.Text(i18n.T("当前白板关联的文档")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(t.TextMuted))
					for _, target := range targets {
						row := ui.ButtonBase().Key("link-to:"+target).Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer))
						row.Style(s.Hover(s.Background(t.SurfaceHover)))
						row.Children(func() {
							ui.Icon(iconLink).Style(s.FontSize(13), s.TextColor(wb.ActiveInk))
							ui.Text(target).Style(s.FontSize(13), s.TextColor(t.Text), s.SingleLine(true), s.Grow(1))
							ui.Text("↗").Style(s.FontSize(12), s.TextColor(t.TextMuted))
						})
						row.OnClick(func() {
							if o.OpenWiki != nil {
								open.Set(false)
								o.OpenWiki(target, false)
							}
						})
					}
				}
				if loading {
					ui.Text(i18n.T("正在查找…")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				}
				if len(mentions) > 0 {
					ui.Text(i18n.T("引用了当前白板的文档")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(t.TextMuted), s.Padding(4, 0, 0, 0))
					for _, doc := range mentions {
						row := ui.ButtonBase().Key("mention:"+doc).Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer))
						row.Style(s.Hover(s.Background(t.SurfaceHover)))
						row.Children(func() {
							ui.Icon(iconParagraph).Style(s.FontSize(13), s.TextColor(t.TextMuted))
							ui.Text(doc).Style(s.FontSize(13), s.TextColor(t.Text), s.SingleLine(true), s.Grow(1))
						})
						row.OnClick(func() {
							if o.OpenWiki != nil {
								open.Set(false)
								o.OpenWiki(doc, false)
							}
						})
					}
				}
			})
		})
	})
}

func (b *Board) paintEmptyPrompt(p *ui.Painter, rect ui.Rect, wb WhiteboardStyle, t *ui.Theme) {
	msg := i18n.T("从工具栏选择图形或直接拖拽绘制，双击任意处输入文字，支持 [[文档]] 双链")
	tl := textlayout.ShapeRichTextWith(
		[]ui.Span{{Text: msg, Style: s.FontSize(13)}},
		s.Of(s.Font("system-ui"), s.FontSize(13)),
		ui.TextShape{Width: max(120, rect.W-64), Align: s.Center},
	)
	tw, th := tl.Size()
	tl.Draw(p, rect.X+(rect.W-tw)/2, rect.Y+(rect.H-th)/2, t.TextMuted.Alpha(0.75))
}

func (b *Board) readOnlyChip(wb WhiteboardStyle, o BoardOptions) {
	ui.Row().Key("board-ro-chip").Style(s.Position(s.Absolute), s.Top(12), s.Right(14), s.Height(28), s.Padding(0, 10, 0, 10), s.Radius(8), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Align(s.Center)).
		Children(func() {
			ui.Text(i18n.T("白板为只读 · 点击右上角的锁恢复编辑")).Style(s.FontSize(11), s.TextColor(o.Theme.TextMuted), s.NoWrap(true))
		})
}

func (b *Board) floatingToolIsland(wb WhiteboardStyle, o BoardOptions) {
	t := o.Theme
	barH, barPad, barGap, barRad := float32(38), float32(6), float32(2), float32(12)
	if o.Phone {
		barH, barPad, barGap, barRad = 46, 8, 4, 14
	}
	toolBtn := func(id string, icon *ui.SVG, tip string, active bool) ui.Element {
		return b.islandBtn(id, icon, tip, active, o.Phone, wb, t)
	}
	ui.Row().Key("board-tool-bar-wrap").Style(s.Position(s.Absolute), s.Top(10), s.Left(8), s.Right(8), s.Justify(s.Center)).PassThrough(true).Children(func() {
		bar := ui.ScrollView().Key("board-tool-bar").Style(s.Direction(s.Horizontal), s.MaxWidth(s.Percent(100)), s.Overflow(s.ScrollX), s.Height(barH), s.Padding(0, barPad, 0, barPad), s.Gap(barGap), s.Radius(barRad), s.Align(s.Center), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: wb.IslandShadow}))
		bar.Children(func() {
			lockIcon := iconUnlocked
			if b.ToolLocked {
				lockIcon = iconLocked
			}
			lockBtn := toolBtn("tool-lock", lockIcon, i18n.T("锁定工具")+" (Q)", b.ToolLocked)
			lockBtn.OnClick(func() {
				b.ToolLocked = !b.ToolLocked
				b.changed()
			})
			b.islandDivider(wb)

			for _, def := range boardTools {
				active := b.Tool == def.tool
				btn := toolBtn("tool-"+def.key, def.icon, i18n.T(def.label)+" ("+def.key+")", active)
				btn.OnClick(func() {
					b.Tool = def.tool
					if def.tool == ToolFreedraw {
						b.Selected = map[string]bool{}
					}
					b.shapesPopoverOpen = false
					b.Focus()
					b.changed()
				})
			}

			extActive := b.shapesPopoverOpen || isExtendedShapeTool(b.Tool)
			extIcon := extendedShapeIcon(b.Tool)
			extBtn := toolBtn("tool-more-shapes", extIcon, i18n.T("更多手绘图形")+" (S)", extActive)
			extBtn.OnClick(func() {
				b.shapesPopoverOpen = !b.shapesPopoverOpen
				b.mermaidOpen = false
				b.changed()
			})

			for _, def := range boardSecondaryTools {
				if o.Compact && def.tool == ToolFrame {
					continue
				}
				active := b.Tool == def.tool
				btn := toolBtn("tool-"+def.key, def.icon, i18n.T(def.label)+" ("+def.key+")", active)
				btn.OnClick(func() {
					b.Tool = def.tool
					b.shapesPopoverOpen = false
					b.Focus()
					b.changed()
				})
			}

			b.islandDivider(wb)
			if !o.Compact {
				toolBtn("tool-mermaid", iconWorkflow, i18n.T("Mermaid 生成手绘图形"), b.mermaidOpen).OnClick(func() {
					b.mermaidOpen = !b.mermaidOpen
					b.shapesPopoverOpen = false
					b.changed()
				})
			}
			toolBtn("tool-library", iconLibrary, i18n.T("组件素材库")+" (B)", b.libraryOpen).OnClick(func() {
				b.libraryOpen = !b.libraryOpen
				b.shapesPopoverOpen = false
				b.changed()
			})
			gridBtn := toolBtn("tool-grid", iconBoardGrid, i18n.T("切换点阵网格"), b.ShowGrid).Label(i18n.T("切换点阵网格"))
			gridBtn.OnClick(func() {
				b.ShowGrid = !b.ShowGrid
				b.Scene.AppState.GridModeEnabled = new(b.ShowGrid)
				b.bump(true)
			})
			if o.Compact {
				if o.ExpandModal != nil {
					toolBtn("tool-expand", iconMaximize, i18n.T("放大画布"), false).OnClick(func() {
						o.ExpandModal()
					})
				}
				if o.Done != nil {
					doneBtn := ui.ButtonBase().Key("board-done").Style(s.Height(26), s.Padding(0, 10, 0, 10), s.Radius(7), s.NoShrink(true), s.Background(t.Accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
					doneBtn.Children(func() {
						ui.Text(i18n.T("完成")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.AccentText), s.NoWrap(true))
					})
					doneBtn.OnClick(func() {
						b.commitTextEdit(o)
						o.Done()
					})
				}
			}
		})
	})
}

func (b *Board) islandIconBtn(id string, icon *ui.SVG, tip string, active bool, wb WhiteboardStyle, t *ui.Theme) ui.Element {
	return b.islandBtn(id, icon, tip, active, false, wb, t)
}

func (b *Board) islandBtn(id string, icon *ui.SVG, tip string, active, phone bool, wb WhiteboardStyle, t *ui.Theme) ui.Element {
	size, rad, iconFS := float32(28), float32(8), float32(15)
	if phone {
		size, rad, iconFS = 36, 10, 17
	}
	btn := ui.ButtonBase().Key(id).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(rad), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(tip)
	fg := t.Text
	if active {
		btn.Style(s.Background(wb.ActiveFill))
		fg = wb.ActiveInk
	} else {
		btn.Style(s.Hover(s.Background(t.SurfaceHover)))
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.FontSize(iconFS), s.TextColor(fg))
	})
	return btn
}

func (b *Board) islandDivider(wb WhiteboardStyle) {
	ui.Box().Style(s.Width(1), s.Height(18), s.NoShrink(true), s.Margin(0, 3), s.Background(wb.IslandBorder))
}

func (b *Board) compactStyleBar(wb WhiteboardStyle, o BoardOptions) {
	sel := b.selectedList()
	if len(sel) == 0 && b.editingGroupID == "" && (b.Tool == ToolSelect || b.Tool == ToolHand || b.Tool == ToolEraser || b.Tool == ToolLaser) {
		return
	}
	t := o.Theme
	props := b.activeProps()
	strokeCol, fillCol, fillStyle, rough := props.stroke, props.fill, props.fillStyle, props.rough
	sharedGID := whiteboard.SharedGroupID(sel, b.editingGroupID)

	ui.Row().Key("board-compact-style-wrap").Style(s.Position(s.Absolute), s.Top(54), s.Left(8), s.Right(8), s.Justify(s.Center)).PassThrough(true).Children(func() {
		bar := ui.Row().Key("board-compact-style").Style(s.MaxWidth(s.Percent(100)), s.Overflow(s.ScrollX), s.Height(32), s.Padding(0, 8, 0, 8), s.Gap(4), s.Radius(10), s.Align(s.Center), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: 0, Color: wb.IslandShadow}))
		bar.Children(func() {
			if len(sel) > 0 || (b.Tool != ToolSelect && b.Tool != ToolHand && b.Tool != ToolEraser && b.Tool != ToolLaser) {
				for _, name := range []string{"ink", "red", "green", "blue", "orange", "purple"} {
					col := resolveBoardStroke(wb, name, t)
					b.colorSwatchBtn("csc-"+name, col, strokeCol == name, false, wb, t).OnClick(func() {
						b.setStrokeColor(name, o)
					})
				}
				b.islandDivider(wb)
				hasFill := fillCol != ""
				b.pillChoice("cf-tgl", i18n.T("斜线"), hasFill && fillStyle == whiteboard.FillHachure, wb, t).OnClick(func() {
					if hasFill && fillStyle == whiteboard.FillHachure {
						b.setFillColor("", o)
					} else {
						b.FillStyle = whiteboard.FillHachure
						b.setFillColor(strokeCol, o)
						b.applyStyleToSelection(func(el *whiteboard.Element) { el.FillStyle = whiteboard.FillHachure })
					}
				})
				b.pillChoice("cr-tgl", i18n.T("手绘"), rough > 0, wb, t).OnClick(func() {
					next := 1
					if rough > 0 {
						next = 0
					}
					b.Roughness = next
					b.applyStyleToSelection(func(el *whiteboard.Element) { el.Roughness = next })
					if o.OnChange != nil {
						o.OnChange()
					}
				})
			}
			if sharedGID != "" {
				if len(sel) > 0 {
					b.islandDivider(wb)
				}
				b.pillChoice("c-enter-grp", i18n.T("编辑内部"), false, wb, t).OnClick(func() {
					b.enterGroup(sharedGID, "")
				})
				b.pillChoice("c-ungrp", i18n.T("取消编组"), false, wb, t).OnClick(func() {
					b.ungroupSelected(o)
				})
			} else if b.editingGroupID != "" {
				if len(sel) > 0 {
					b.islandDivider(wb)
				}
				b.pillChoice("c-exit-grp", i18n.T("完成组编辑"), true, wb, t).OnClick(func() {
					b.exitGroup(true)
				})
			}
			if len(sel) > 0 {
				b.islandDivider(wb)
				b.islandIconBtn("cdel", iconTrash, i18n.T("删除"), false, wb, t).OnClick(func() {
					b.deleteSelected()
					if o.OnChange != nil {
						o.OnChange()
					}
				})
			}
		})
	})
}

func (b *Board) styleSection(t *ui.Theme, title string, fn func()) {
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(i18n.T(title)).Style(s.FontSize(11), s.TextColor(t.TextMuted))
		fn()
	})
}

func (b *Board) colorSwatchBtn(id string, col s.Color, active, slash bool, wb WhiteboardStyle, t *ui.Theme) ui.Element {
	btn := ui.ButtonBase().Key(id).Style(s.Width(22), s.Height(22)).Style(s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	if active {
		btn.Style(s.BorderWidth(2), s.BorderColor(wb.Selection))
	} else {
		btn.Style(s.BorderWidth(1), s.BorderColor(t.Border.Alpha(0.6)))
	}
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		inner := ui.Rect{X: r.X + 3, Y: r.Y + 3, W: r.W - 6, H: r.H - 6}
		p.Fill(inner, col, 4)
		if slash {
			p.Line(inner.X+2, inner.Y+inner.H-2, inner.X+inner.W-2, inner.Y+2, 1.5, t.Danger)
		}
	})
	return btn
}

func (b *Board) pillChoice(id, label string, active bool, wb WhiteboardStyle, t *ui.Theme) ui.Element {
	btn := ui.ButtonBase().Key(id).Style(s.Grow(1), s.Height(24), s.Padding(0, 6, 0, 6), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	fg := t.Text
	if active {
		btn.Style(s.Background(wb.ActiveFill))
		fg = wb.ActiveInk
	} else {
		btn.Style(s.Background(t.SurfaceHover.Alpha(0.65)))
	}
	btn.Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(fg), s.NoWrap(true))
	})
	return btn
}

func (b *Board) bottomZoomBar(wb WhiteboardStyle, o BoardOptions) {
	t := o.Theme
	ui.Row().Key("board-bottom-bar").Style(s.Position(s.Absolute), s.Left(14), s.Bottom(12), s.Gap(8), s.Align(s.Center)).Children(func() {
		zoomBox := ui.Row().Key("zoom-capsule").Style(s.Height(32), s.Padding(0, 4, 0, 4), s.Gap(2), s.Radius(10), s.Align(s.Center), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 12, Spread: 0, Color: wb.IslandShadow}))
		zoomBox.Children(func() {
			b.islandIconBtn("zoom-out", iconRule, i18n.T("缩小"), false, wb, t).OnClick(func() {
				b.zoomAtCenter(1 / 1.2)
				b.changed()
			})
			pct := fmt.Sprintf("%d%%", int(math.Round(float64(b.Zoom*100))))
			resetBtn := ui.ButtonBase().Key("zoom-reset").Style(s.Height(26), s.Padding(0, 6, 0, 6), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("重置缩放"))
			resetBtn.Style(s.Hover(s.Background(t.SurfaceHover)))
			resetBtn.Children(func() {
				ui.Text(pct).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(t.Text), s.NoWrap(true))
			})
			resetBtn.OnClick(func() {
				b.zoomToAtCenter(1)
				b.changed()
			})
			b.islandIconBtn("zoom-in", iconPlus, i18n.T("放大"), false, wb, t).OnClick(func() {
				b.zoomAtCenter(1.2)
				b.changed()
			})
			b.islandIconBtn("zoom-fit", iconFit, i18n.T("适应画布"), false, wb, t).OnClick(func() {
				b.userViewport = false
				b.FitToContent(b.lastRect)
				b.autoFitW, b.autoFitH = b.lastRect.W, b.lastRect.H
				b.changed()
			})
		})

		if !b.ReadOnly {
			histBox := ui.Row().Key("hist-capsule").Style(s.Height(32), s.Padding(0, 4, 0, 4), s.Gap(2), s.Radius(10), s.Align(s.Center), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 12, Spread: 0, Color: wb.IslandShadow}))
			histBox.Children(func() {
				uBtn := b.islandIconBtn("board-undo", iconUndo, i18n.T("撤销")+" (⌘Z)", false, wb, t)
				if !b.History.CanUndo() {
					uBtn.Style(ui.LiveOpacity(0.35)).Disabled(true)
				}
				uBtn.OnClick(func() {
					if b.Undo() && o.OnChange != nil {
						o.OnChange()
					}
				})
				rBtn := b.islandIconBtn("board-redo", iconRedo, i18n.T("重做")+" (⇧⌘Z)", false, wb, t)
				if !b.History.CanRedo() {
					rBtn.Style(ui.LiveOpacity(0.35)).Disabled(true)
				}
				rBtn.OnClick(func() {
					if b.Redo() && o.OnChange != nil {
						o.OnChange()
					}
				})
			})
		}
	})
}

func (b *Board) linkPickerPopover(wb WhiteboardStyle, o BoardOptions) {
	if !b.linkPopoverOpen || o.WikiSuggest == nil {
		return
	}
	sel := b.selectedList()
	if len(sel) != 1 {
		b.linkPopoverOpen = false
		return
	}
	t := o.Theme
	el := sel[0]
	box := ui.Column().Key("board-link-picker").Style(s.Position(s.Absolute), s.Left(228), s.Top(160), s.Width(240), s.Padding(10), s.Gap(6), s.Radius(10), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: wb.IslandShadow}))
	box.Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("关联文档")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.Text), s.Grow(1))
			closeBtn := ui.ButtonBase().Key("lp-close").Style(s.Width(20), s.Height(20)).Style(s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			closeBtn.Children(func() {
				ui.Icon(iconClose).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			})
			closeBtn.OnClick(func() {
				b.linkPopoverOpen = false
				b.changed()
			})
		})
		query := ui.NewSignal(b.linkSearchQuery)
		in := ui.SearchField(query).Placeholder(i18n.T("链接到文档")).Key("lp-query").Style(s.Height(28)).AutoFocus()
		in.OnChange(func() { b.linkSearchQuery = query.Peek() })
		ui.Shortcut(0, ui.KeyEscape, func() {
			b.linkPopoverOpen = false
			b.changed()
			return
		})
		ui.DynamicOn(query.Get, func(q string) {
			matches := o.WikiSuggest(q)
			for i, name := range matches {
				if i >= 8 {
					break
				}
				row := ui.ButtonBase().Key("lp-item-"+name).Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer))
				row.Style(s.Hover(s.Background(t.SurfaceHover)))
				row.Children(func() {
					ui.Icon(iconLink).Style(s.FontSize(13), s.TextColor(wb.ActiveInk))
					ui.Text(name).Style(s.FontSize(13), s.TextColor(t.Text), s.SingleLine(true), s.Grow(1))
				})
				row.OnClick(func() {
					b.History.Record(b.Scene)
					el.Link = "[[" + name + "]]"
					if strings.TrimSpace(el.Text) == "" {
						el.Text = "[[" + name + "]]"
					}
					el.Version++
					b.bump(true)
					b.linkPopoverOpen = false
					if o.OnChange != nil {
						o.OnChange()
					}
				})
			}
		})
	})
}

func (b *Board) inlineTextOverlay(wb WhiteboardStyle, o BoardOptions) {
	if b.editingID == "" || b.ReadOnly {
		return
	}
	el := b.Scene.ElementByID(b.editingID)
	if el == nil {
		b.editingID = ""
		return
	}
	t := o.Theme
	eb := whiteboard.ElementBounds(el)
	if eb.W < 140 {
		eb.W = 180
	}
	if eb.H < 44 {
		eb.H = 48
	}
	sx := b.PanX + eb.X*b.Zoom
	sy := b.PanY + eb.Y*b.Zoom
	sw := max(120, eb.W*b.Zoom)
	sh := max(44, eb.H*b.Zoom)

	bg := wb.Canvas.Alpha(0.95)
	if el.Kind == whiteboard.KindNote {
		bg = wb.NoteFill
	}
	col := ui.Column().Key("board-text-edit:"+el.ID).Style(s.Position(s.Absolute), s.Left(sx), s.Top(sy), s.Width(sw), s.MinHeight(sh), s.Radius(8), s.Background(bg), s.BorderWidth(1.5), s.BorderColor(wb.Selection), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: wb.IslandShadow}), s.Padding(4))
	col.Children(func() {
		draft := ui.NewSignal(b.editText)
		finish := func() {
			if b.editingID != el.ID {
				return
			}
			b.commitTextEdit(o)
			b.Focus()
			b.changed()
		}
		ta := uimenu.EditingTextArea(draft, finish)
		ta.Key("ta:" + el.ID)
		ta.OnChange(func() { b.editText = draft.Peek(); el.Text = b.editText; el.Version++; b.bump(false) })
		ta.OnTextKey(func(ev ui.TextKey) bool {
			if (ev.Key == ui.KeyEscape && ev.Mods == 0) || (ev.Key == ui.KeyEnter && ev.Mods == ui.Cmd) {
				finish()
				return true
			}
			return false
		})
		ta.Style(s.Width(sw - 8)).Style(s.MinHeight(sh - 8)).
			Style(s.FontSize(max(13, el.FontSize*min(1.4, b.Zoom)))).Style(s.Font(boardFontFamily(el.FontFamily)))
		if b.editJustOpened {
			ta.Focus()
			b.editJustOpened = false
		}

		// Detect [[ for wiki-link auto-suggest while typing in whiteboard text.
		ui.DynamicOn(draft.Get, func(text string) {
			if o.WikiSuggest != nil {
				if idx := strings.LastIndex(text, "[["); idx >= 0 && !strings.Contains(text[idx:], "]]") {
					q := b.editText[idx+2:]
					if !strings.ContainsRune(q, '\n') {
						matches := o.WikiSuggest(q)
						if len(matches) > 0 {
							ui.Column().Key("board-wiki-suggest").Style(s.Width(min(220, max(160, sw))), s.Padding(4), s.Gap(2), s.Background(wb.IslandFill), s.BorderWidth(1), s.BorderColor(wb.IslandBorder), s.Radius(8)).Children(func() {
								for i, m := range matches {
									if i >= 6 {
										break
									}
									btn := ui.ButtonBase().Key("bw:"+m).Style(s.Height(24), s.Padding(0, 6, 0, 6), s.Radius(5), s.Align(s.Center), s.Cursor(s.CursorPointer))
									btn.KeepFocus().Style(s.Hover(s.Background(t.SurfaceHover)))
									btn.Children(func() {
										ui.Text(m).Style(s.FontSize(12), s.TextColor(t.Text), s.SingleLine(true))
									})
									btn.OnClick(func() {
										b.editText = b.editText[:idx] + "[[" + m + "]]"
										el.Text = b.editText
										if el.Link == "" {
											el.Link = "[[" + m + "]]"
										}
										el.Version++
										b.commitTextEdit(o)
										b.Focus()
									})
								}
							})
						}
					}
				}
			}

		})
	})
}

func (b *Board) startTextEdit(el *whiteboard.Element) {
	if el == nil || b.ReadOnly {
		return
	}
	defer b.changed()
	b.editBefore = b.Scene.Clone()
	b.editingID = el.ID
	b.editText = el.Text
	b.editJustOpened = true
	b.editWasFocused = false
	b.Selected = map[string]bool{el.ID: true}
}

func (b *Board) commitTextEdit(o BoardOptions) {
	if b.editingID == "" {
		return
	}
	DismissNativeIME()
	el := b.Scene.ElementByID(b.editingID)
	if el != nil {
		el.Text = b.editText
		if el.Kind == whiteboard.KindText {
			w, h := whiteboard.EstimateTextBounds(el.Text, el.FontSize)
			el.W, el.H = w, h
		}
		if el.Kind == whiteboard.KindText && strings.TrimSpace(el.Text) == "" {
			b.Scene.Elements = slices.DeleteFunc(b.Scene.Elements, func(x *whiteboard.Element) bool { return x.ID == el.ID })
			delete(b.Selected, el.ID)
		}
		el.Version++
		if b.editBefore != nil && b.editBefore.Digest() != b.Scene.Digest() {
			b.History.Record(b.editBefore)
			b.bump(true)
			if o.OnChange != nil {
				o.OnChange()
			}
		}
	}
	b.editingID = ""
	b.editBefore = nil
	b.editWasFocused = false
}

func (b *Board) updateHover(sx, sy float32) {
	if b.hoverValid && (absf(sx-b.hoverScene[0]) > 2 || absf(sy-b.hoverScene[1]) > 2) {
		b.hoverMovedSinceCopy = true
	}
	b.hoverScene = [2]float32{sx, sy}
	b.hoverValid = true
}

func cursorForHandle(h whiteboard.HandleKind) s.CursorShape {
	switch h {
	case whiteboard.HandleNW, whiteboard.HandleSE:
		return s.CursorResizeNWSE
	case whiteboard.HandleNE, whiteboard.HandleSW:
		return s.CursorResizeNESW
	case whiteboard.HandleN, whiteboard.HandleS:
		return s.CursorResizeNS
	case whiteboard.HandleE, whiteboard.HandleW:
		return s.CursorResizeEW
	case whiteboard.HandleStart, whiteboard.HandleMid, whiteboard.HandleEnd:
		return s.CursorMove
	}
	return s.CursorDefault
}

func (b *Board) cursorFor() s.CursorShape {
	inside := b.hoverValid
	sx, sy := b.hoverScene[0], b.hoverScene[1]
	lx, ly := b.sceneToScreen(ui.Rect{}, sx, sy)
	if b.panning || b.spaceDown || b.Tool == ToolHand {
		if b.dragMode == dragPan {
			return s.CursorGrabbing
		}
		return s.CursorGrab
	}
	if b.dragMode == dragResize {
		if cur := cursorForHandle(b.dragHandle); cur != s.CursorDefault {
			return cur
		}
	}
	if b.Tool != ToolSelect && b.Tool != ToolEraser {
		return s.CursorCrosshair
	}
	if !inside {
		return s.CursorDefault
	}
	rect := b.lastRect
	if b.groupPill.groupID != "" {
		pr := b.groupPill.rect
		if lx >= pr.X-rect.X && lx <= pr.X-rect.X+pr.W &&
			ly >= pr.Y-rect.Y && ly <= pr.Y-rect.Y+pr.H {
			return s.CursorPointer
		}
	}
	for _, pill := range b.linkPills {
		if lx >= pill.rect.X-rect.X && lx <= pill.rect.X-rect.X+pill.rect.W &&
			ly >= pill.rect.Y-rect.Y && ly <= pill.rect.Y-rect.Y+pill.rect.H {
			return s.CursorPointer
		}
	}
	sel := b.selectedList()
	if len(sel) == 1 && !b.ReadOnly {
		if cur := cursorForHandle(whiteboard.HitHandle(sel[0], sx, sy, b.Zoom)); cur != s.CursorDefault {
			return cur
		}
		if _, ok := whiteboard.HitConnectPort(sel[0], sx, sy, b.Zoom); ok {
			return s.CursorCrosshair
		}
	} else if len(sel) >= 2 && !b.ReadOnly && hasUnlockedElements(sel) {
		if cur := cursorForHandle(whiteboard.HitBoxHandle(whiteboard.SelectionBounds(sel), sx, sy, b.Zoom)); cur != s.CursorDefault {
			return cur
		}
	}
	if b.Tool == ToolSelect && whiteboard.HitTest(b.Scene, sx, sy, 6/max(0.25, b.Zoom)) != nil {
		return s.CursorMove
	}
	return s.CursorDefault
}

func (b *Board) handleInput(ev canvasinput.Event, rect ui.Rect, readClip func() string, writeClip func(string), o BoardOptions) bool {

	switch ev.Kind {
	case canvasinput.KeyDown:
		if ev.Key == ui.KeySpace && b.editingID == "" {
			b.spaceDown = true
			return true
		}
		return b.handleKeyDown(ev, readClip, writeClip, o)
	case canvasinput.KeyUp:
		if ev.Key == ui.KeySpace {
			b.spaceDown = false
			return true
		}
	case canvasinput.Scroll:
		if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
			factor := float32(math.Pow(1.008, float64(-ev.DY)))
			b.zoomAtPoint(ev.X, ev.Y, factor)
			return true
		}
		if o.Compact && !b.spaceDown && b.Tool != ToolHand && ev.Mods&ui.Alt == 0 {
			return false // let the parent Markdown scroll view scroll naturally
		}
		b.PanX -= ev.DX
		b.PanY -= ev.DY
		b.userViewport = true
		return true
	case canvasinput.Zoom:
		b.zoomAtPoint(ev.X, ev.Y, ev.Scale)
		return true
	case canvasinput.Command:
		return b.handleCommand(ev.Text, readClip, writeClip, o)
	case canvasinput.PointerDown:
		return b.handlePointerDown(ev, rect, o)
	case canvasinput.PointerMove:
		return b.handlePointerMove(ev, o)
	case canvasinput.PointerUp:
		return b.handlePointerUp(ev, o)
	}
	return false
}

func (b *Board) handleKeyDown(ev canvasinput.Event, readClip func() string, writeClip func(string), o BoardOptions) bool {
	if b.editingID != "" {
		return false
	}
	cmd := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	if cmd {
		switch ev.Key {
		case ui.KeyZ:
			if b.ReadOnly {
				return false
			}
			if shift {
				if b.Redo() && o.OnChange != nil {
					o.OnChange()
				}
			} else {
				if b.Undo() && o.OnChange != nil {
					o.OnChange()
				}
			}
			return true
		case ui.KeyC:
			if !shift {
				return b.copySelected(writeClip)
			}
		case ui.KeyX:
			if !shift {
				return b.cutSelected(writeClip, o)
			}
		case ui.KeyV:
			if !shift {
				return b.pasteFromClipboard(readClip, o)
			}
		case ui.KeyA:
			b.Selected = map[string]bool{}
			for _, el := range b.Scene.Elements {
				if el != nil {
					b.Selected[el.ID] = true
				}
			}
			return true
		case ui.KeyD:
			if b.duplicateSelected() && o.OnChange != nil {
				o.OnChange()
			}
			return true
		case ui.KeyG:
			if shift {
				b.ungroupSelected(o)
			} else {
				b.groupSelected(o)
			}
			return true
		case ui.KeyEqual:
			b.zoomAtCenter(1.2)
			return true
		case ui.KeyMinus:
			b.zoomAtCenter(1 / 1.2)
			return true
		case ui.Key0:
			b.zoomToAtCenter(1)
			return true
		}
		return false
	}
	if ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyEscape:
		if b.shapesPopoverOpen || b.mermaidOpen || b.libraryOpen || b.linkPopoverOpen {
			b.shapesPopoverOpen = false
			b.mermaidOpen = false
			b.libraryOpen = false
			b.linkPopoverOpen = false
			return true
		}
		if b.editingGroupID != "" {
			b.exitGroup(true)
			return true
		}
		if len(b.Selected) > 0 {
			b.Selected = map[string]bool{}
			return true
		}
		if b.Tool != ToolSelect {
			b.Tool = ToolSelect
			return true
		}
		return false
	case ui.KeyBackspace, ui.KeyDelete:
		if b.deleteSelected() && o.OnChange != nil {
			o.OnChange()
		}
		return true
	case ui.KeyEnter:
		if !b.ReadOnly {
			sel := b.selectedList()
			if len(sel) == 1 {
				b.startTextEdit(sel[0])
				return true
			}
			if sharedGID := whiteboard.SharedGroupID(sel, b.editingGroupID); sharedGID != "" {
				b.enterGroup(sharedGID, "")
				return true
			}
		}
	case ui.KeyQ:
		b.ToolLocked = !b.ToolLocked
		return true
	case ui.KeyH:
		b.Tool = ToolHand
		b.shapesPopoverOpen = false
		return true
	case ui.KeyV, ui.Key1:
		b.Tool = ToolSelect
		b.shapesPopoverOpen = false
		return true
	case ui.KeyR, ui.Key2:
		b.Tool = ToolRect
		b.shapesPopoverOpen = false
		return true
	case ui.KeyD, ui.Key3:
		b.Tool = ToolDiamond
		b.shapesPopoverOpen = false
		return true
	case ui.KeyO, ui.Key4:
		b.Tool = ToolEllipse
		b.shapesPopoverOpen = false
		return true
	case ui.KeyS:
		if !b.ReadOnly {
			b.shapesPopoverOpen = !b.shapesPopoverOpen
			b.mermaidOpen = false
			return true
		}
	case ui.KeyA, ui.Key5:
		b.Tool = ToolArrow
		b.shapesPopoverOpen = false
		return true
	case ui.KeyL, ui.Key6:
		b.Tool = ToolLine
		b.shapesPopoverOpen = false
		return true
	case ui.KeyP, ui.Key7:
		b.Tool = ToolFreedraw
		b.Selected = map[string]bool{}
		b.shapesPopoverOpen = false
		return true
	case ui.KeyT, ui.Key8:
		b.Tool = ToolText
		b.shapesPopoverOpen = false
		return true
	case ui.KeyN, ui.Key9:
		b.Tool = ToolNote
		b.shapesPopoverOpen = false
		return true
	case ui.KeyF:
		b.Tool = ToolFrame
		b.shapesPopoverOpen = false
		return true
	case ui.KeyK:
		b.Tool = ToolLaser
		b.shapesPopoverOpen = false
		return true
	case ui.KeyB:
		if !b.ReadOnly {
			b.libraryOpen = !b.libraryOpen
			b.shapesPopoverOpen = false
			return true
		}
	case ui.KeyE, ui.Key0:
		b.Tool = ToolEraser
		b.shapesPopoverOpen = false
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if !b.ReadOnly && len(b.Selected) > 0 {
			var dx, dy float32
			switch ev.Key {
			case ui.KeyLeft:
				dx = -2
			case ui.KeyRight:
				dx = 2
			case ui.KeyUp:
				dy = -2
			case ui.KeyDown:
				dy = 2
			}
			b.History.Record(b.Scene)
			whiteboard.MoveElements(b.Scene, b.selectedIDs(), dx, dy)
			b.bump(true)
			if o.OnChange != nil {
				o.OnChange()
			}
			return true
		}
	}
	return false
}

func (b *Board) handleCommand(cmd string, readClip func() string, writeClip func(string), o BoardOptions) bool {
	if b.editingID != "" {
		return false
	}
	switch cmd {
	case "copy":
		return b.copySelected(writeClip)
	case "cut":
		return b.cutSelected(writeClip, o)
	case "paste", "pasteAndMatchStyle":
		return b.pasteFromClipboard(readClip, o)
	case "undo":
		if b.Undo() && o.OnChange != nil {
			o.OnChange()
		}
		return true
	case "redo":
		if b.Redo() && o.OnChange != nil {
			o.OnChange()
		}
		return true
	case "selectAll":
		b.Selected = map[string]bool{}
		for _, el := range b.Scene.Elements {
			if el != nil {
				b.Selected[el.ID] = true
			}
		}
		return true
	case "delete":
		if b.deleteSelected() && o.OnChange != nil {
			o.OnChange()
		}
		return true
	}
	return false
}

func (b *Board) newElementFromDefaults(kind whiteboard.ElementKind, x, y float32) *whiteboard.Element {
	el := whiteboard.NewElement(kind, x, y, 2, 2)
	el.StrokeColor = b.StrokeColor
	el.FillColor = b.FillColor
	el.FillStyle = b.FillStyle
	el.StrokeWidth = b.StrokeWidth
	el.StrokeStyle = b.StrokeStyle
	el.Roughness = b.Roughness
	el.Roundness = b.Roundness
	if b.Opacity > 0 {
		el.Opacity = b.Opacity
	}
	if b.FontSize > 0 {
		el.FontSize = b.FontSize
	}
	el.FontFamily = b.FontFamily
	if kind == whiteboard.KindNote && b.FillColor == "" {
		el.FillColor = "orange"
	}
	if kind == whiteboard.KindActor {
		el.FillStyle = whiteboard.FillNone
	}
	if kind == whiteboard.KindArrow || kind == whiteboard.KindLine {
		el.Points = [][2]float32{{0, 0}, {0, 0}}
		el.Smooth = b.ArrowRouting == "curved"
		el.Elbowed = b.ArrowRouting == "elbow"
		if kind == whiteboard.KindArrow {
			el.StartArrowhead = b.StartArrowhead
			el.EndArrowhead = b.EndArrowhead
			if el.EndArrowhead == whiteboard.ArrowNone && el.StartArrowhead == whiteboard.ArrowNone {
				el.EndArrowhead = whiteboard.ArrowOpen
			}
		} else {
			el.StartArrowhead = whiteboard.ArrowNone
			el.EndArrowhead = whiteboard.ArrowNone
		}
	}
	return el
}

func (b *Board) clearBindPreview() {
	b.bindPreviewID = ""
	b.bindPreviewInside = false
	b.bindPreviewMidpoint = [2]float32{}
	b.bindPreviewHasMid = false
	b.bindPreviewElbow = false
}

func (b *Board) resolveArrowEndBinding(el *whiteboard.Element, isStart bool, px, py, rawX, rawY float32, mods ui.Modifiers) {
	b.clearBindPreview()
	setBinding := func(bind *whiteboard.Binding) {
		if isStart {
			el.StartBinding = bind
		} else {
			el.EndBinding = bind
		}
	}
	if el == nil || el.Kind != whiteboard.KindArrow {
		setBinding(nil)
		return
	}
	// Cmd/Ctrl disables binding completely (matching Excalidraw).
	if mods&(ui.Cmd|ui.Ctrl) != 0 {
		setBinding(nil)
		return
	}
	angleLocked := mods&ui.Shift != 0
	altInside := mods&ui.Alt != 0

	var otherID string
	if len(el.Points) <= 2 && !altInside {
		if isStart && el.EndBinding != nil {
			otherID = el.EndBinding.ElementID
		} else if !isStart && el.StartBinding != nil {
			otherID = el.StartBinding.ElementID
		}
	}

	hitX, hitY := px, py
	if angleLocked {
		hitX, hitY = rawX, rawY
	}
	target := whiteboard.FindBindTargetExcluding(b.Scene, hitX, hitY, whiteboard.MaxBindingDistance(b.Zoom), el.ID, otherID)
	if target == nil {
		setBinding(nil)
		return
	}

	b.bindPreviewID = target.ID
	b.bindPreviewElbow = el.Elbowed
	inside := whiteboard.IsPointStrictlyInsideElement(target, hitX, hitY)
	gap := whiteboard.DefaultBindingGap(target)
	fromConnectPort := b.dragMode == dragCreate && b.arrowStartPort >= 0

	if altInside || (inside && !el.Elbowed && !fromConnectPort) {
		fp := whiteboard.NormalizeFixedPoint(target, px, py)
		b.bindPreviewInside = true
		setBinding(&whiteboard.Binding{
			ElementID:  target.ID,
			Gap:        gap,
			FixedPoint: &fp,
			Mode:       whiteboard.BindInside,
		})
		return
	}

	var fp [2]float32
	if !angleLocked {
		if midPt, _, snapped := whiteboard.SnapToMidpoint(target, px, py, b.Zoom, el.Elbowed); snapped {
			b.bindPreviewMidpoint = midPt
			b.bindPreviewHasMid = true
			if el.Elbowed {
				fp = whiteboard.ComputeElbowFixedPoint(target, midPt[0], midPt[1], true)
			} else {
				fp = whiteboard.NormalizeFixedPoint(target, midPt[0], midPt[1])
			}
			setBinding(&whiteboard.Binding{
				ElementID:  target.ID,
				Gap:        gap,
				FixedPoint: &fp,
				Mode:       whiteboard.BindOrbit,
			})
			return
		}
	}

	if el.Elbowed {
		fp = whiteboard.ComputeElbowFixedPoint(target, px, py, false)
	} else {
		fp = whiteboard.ComputeOrbitFixedPoint(b.Scene, el, target, isStart, px, py)
	}
	setBinding(&whiteboard.Binding{
		ElementID:  target.ID,
		Gap:        gap,
		FixedPoint: &fp,
		Mode:       whiteboard.BindOrbit,
	})
}

func (b *Board) startBoundArrowCreate(el *whiteboard.Element, sx, sy, startX, startY float32, startBindID string, portIdx int, mods ui.Modifiers) {
	b.clearBindPreview()
	b.arrowStartPort = -1
	b.arrowStartInitialID = ""
	b.arrowStartWasInside = false
	b.arrowStartAltInside = false

	if startBindID != "" {
		st := b.Scene.ElementByID(startBindID)
		fp := whiteboard.ConnectPortFixedPoint(st, portIdx, el.Elbowed)
		el.StartBinding = &whiteboard.Binding{
			ElementID:  startBindID,
			Gap:        whiteboard.DefaultBindingGap(st),
			FixedPoint: &fp,
			Mode:       whiteboard.BindOrbit,
		}
		b.arrowStartPort = portIdx
		b.arrowStartInitialID = startBindID
	} else if el.Kind == whiteboard.KindArrow && mods&(ui.Cmd|ui.Ctrl) == 0 {
		if target := whiteboard.FindBindTarget(b.Scene, el.ID, sx, sy, whiteboard.MaxBindingDistance(b.Zoom)); target != nil {
			inside := whiteboard.IsPointStrictlyInsideElement(target, sx, sy)
			altInside := mods&ui.Alt != 0
			gap := whiteboard.DefaultBindingGap(target)
			b.arrowStartInitialID = target.ID
			b.arrowStartWasInside = inside
			b.arrowStartAltInside = altInside
			if inside || altInside {
				fp := whiteboard.NormalizeFixedPoint(target, sx, sy)
				el.StartBinding = &whiteboard.Binding{
					ElementID:  target.ID,
					Gap:        gap,
					FixedPoint: &fp,
					Mode:       whiteboard.BindInside,
				}
			} else if midPt, _, snapped := whiteboard.SnapToMidpoint(target, sx, sy, b.Zoom, el.Elbowed); snapped {
				var fp [2]float32
				if el.Elbowed {
					fp = whiteboard.ComputeElbowFixedPoint(target, midPt[0], midPt[1], true)
				} else {
					fp = whiteboard.NormalizeFixedPoint(target, midPt[0], midPt[1])
				}
				el.StartBinding = &whiteboard.Binding{
					ElementID:  target.ID,
					Gap:        gap,
					FixedPoint: &fp,
					Mode:       whiteboard.BindOrbit,
				}
			} else {
				var fp [2]float32
				if el.Elbowed {
					fp = whiteboard.ComputeElbowFixedPoint(target, sx, sy, false)
				} else {
					fp = whiteboard.ComputeOrbitFixedPoint(b.Scene, el, target, true, sx, sy)
				}
				el.StartBinding = &whiteboard.Binding{
					ElementID:  target.ID,
					Gap:        gap,
					FixedPoint: &fp,
					Mode:       whiteboard.BindOrbit,
				}
			}
		}
	}
	b.Scene.Elements = append(b.Scene.Elements, el)
	b.creatingID = el.ID
	if el.Kind == whiteboard.KindFreedraw {
		b.Selected = map[string]bool{}
	} else {
		b.Selected = map[string]bool{el.ID: true}
	}
	b.dragMode = dragCreate
	b.dragStartScene = [2]float32{startX, startY}
	b.dragLastScene = [2]float32{sx, sy}
	b.dragMoved = false
}

func (b *Board) handlePointerDown(ev canvasinput.Event, rect ui.Rect, o BoardOptions) bool {
	b.commitTextEdit(o)
	b.shapesPopoverOpen = false
	b.Focus()

	// Check floating group action pill ("✎ 编辑内部" / "组内编辑 · 完成 (Esc)").
	if b.groupPill.groupID != "" {
		lx := rect.X + ev.X
		ly := rect.Y + ev.Y
		pr := b.groupPill.rect
		if lx >= pr.X && lx <= pr.X+pr.W && ly >= pr.Y && ly <= pr.Y+pr.H {
			if b.groupPill.exiting {
				b.exitGroup(true)
			} else {
				b.enterGroup(b.groupPill.groupID, "")
			}
			return true
		}
	}

	// Check clickable ↗ linked-document badges first.
	for _, pill := range b.linkPills {
		lx := rect.X + ev.X
		ly := rect.Y + ev.Y
		if lx >= pill.rect.X && lx <= pill.rect.X+pill.rect.W && ly >= pill.rect.Y && ly <= pill.rect.Y+pill.rect.H {
			if o.OpenWiki != nil {
				o.OpenWiki(pill.target, ev.Mods&ui.Alt != 0)
			}
			return true
		}
	}

	sx, sy := b.localToScene(ev.X, ev.Y)
	if ev.Button == 2 || (ev.Button == 0 && (b.spaceDown || b.Tool == ToolHand)) {
		b.dragMode = dragPan
		b.panning = true
		b.dragStartScreen = [2]float32{ev.X, ev.Y}
		return true
	}
	if ev.Button != 0 {
		return false
	}

	tol := 6 / max(0.25, b.Zoom)
	if ev.Mods&ui.Cmd != 0 && (b.Tool == ToolSelect || b.ReadOnly) {
		if hit := whiteboard.HitTest(b.Scene, sx, sy, tol); hit != nil {
			if target, _, ok := hit.LinkTarget(); ok && o.OpenWiki != nil {
				o.OpenWiki(target, ev.Mods&ui.Alt != 0)
				return true
			}
			if !b.ReadOnly && len(hit.GroupIDs) > 0 {
				b.editingGroupID = hit.GroupIDs[0]
				b.Selected = map[string]bool{hit.ID: true}
				b.contextElementID = hit.ID
				b.userViewport = true
				b.History.Begin(b.Scene)
				b.dragMode = dragMove
				b.dragStartScene = [2]float32{sx, sy}
				b.dragLastScene = [2]float32{sx, sy}
				b.dragMoved = false
				return true
			}
		}
	}

	if b.Tool == ToolLaser {
		b.dragMode = dragLaser
		b.laserTrail = append(b.laserTrail, laserSample{x: sx, y: sy, at: ev.Time})
		return true
	}

	if b.ReadOnly {
		b.dragMode = dragPan
		b.panning = true
		b.dragStartScreen = [2]float32{ev.X, ev.Y}
		return true
	}

	if b.Tool == ToolEraser {
		b.userViewport = true
		b.History.Begin(b.Scene)
		b.dragMode = dragErase
		b.eraseAt(sx, sy, tol)
		return true
	}

	if b.Tool == ToolText {
		b.userViewport = true
		b.History.Record(b.Scene)
		el := whiteboard.NewElement(whiteboard.KindText, sx, sy-12, 160, 32)
		el.StrokeColor = b.StrokeColor
		el.FontFamily = b.FontFamily
		if b.FontSize > 0 {
			el.FontSize = b.FontSize
		}
		if b.Opacity > 0 {
			el.Opacity = b.Opacity
		}
		if b.editingGroupID != "" {
			el.GroupIDs = whiteboard.GroupChainFor(b.Scene, b.editingGroupID)
		}
		b.Scene.Elements = append(b.Scene.Elements, el)
		b.bump(true)
		b.startTextEdit(el)
		if !b.ToolLocked {
			b.Tool = ToolSelect
		}
		return true
	}

	if b.Tool != ToolSelect {
		b.userViewport = true
		b.History.Begin(b.Scene)
		kind := toolToKind(b.Tool)
		el := b.newElementFromDefaults(kind, sx, sy)
		if b.editingGroupID != "" {
			el.GroupIDs = whiteboard.GroupChainFor(b.Scene, b.editingGroupID)
		}
		b.startBoundArrowCreate(el, sx, sy, sx, sy, "", -1, ev.Mods)
		return true
	}

	// Selection tool.
	if ev.Clicks >= 2 {
		b.userViewport = true
		if hit := whiteboard.HitTest(b.Scene, sx, sy, tol); hit != nil {
			if b.editingGroupID != "" && !whiteboard.ElementInGroup(hit, b.editingGroupID) {
				b.editingGroupID = ""
			}
			if nextGID := whiteboard.NextGroupToEnter(hit, b.editingGroupID); nextGID != "" {
				b.enterGroup(nextGID, hit.ID)
				return true
			}
			b.startTextEdit(hit)
			return true
		}
		if b.editingGroupID != "" {
			igb := whiteboard.GroupBounds(b.Scene, b.editingGroupID)
			expanded := whiteboard.Box{X: igb.X - 12, Y: igb.Y - 12, W: igb.W + 24, H: igb.H + 24}
			if igb.Empty() || !expanded.Contains(sx, sy) {
				b.editingGroupID = ""
			}
		}
		b.History.Record(b.Scene)
		el := whiteboard.NewElement(whiteboard.KindText, sx, sy-12, 160, 32)
		el.StrokeColor = b.StrokeColor
		el.FontFamily = b.FontFamily
		if b.editingGroupID != "" {
			el.GroupIDs = whiteboard.GroupChainFor(b.Scene, b.editingGroupID)
		}
		b.Scene.Elements = append(b.Scene.Elements, el)
		b.bump(true)
		b.startTextEdit(el)
		return true
	}

	sel := b.selectedList()
	if len(sel) == 1 {
		if handle := whiteboard.HitHandle(sel[0], sx, sy, b.Zoom); handle != whiteboard.HandleNone {
			b.userViewport = true
			b.History.Begin(b.Scene)
			b.dragMode = dragResize
			b.dragHandle = handle
			b.resizeTargetID = sel[0].ID
			b.resizeOrig = sel[0].Clone()
			b.resizeOrigGroup = nil
			b.resizeOrigBounds = whiteboard.Box{}
			b.dragStartScene = [2]float32{sx, sy}
			b.dragMoved = false
			return true
		}
		if portPt, portIdx, ok := whiteboard.HitConnectPortIndex(sel[0], sx, sy, b.Zoom); ok {
			b.userViewport = true
			b.History.Begin(b.Scene)
			el := b.newElementFromDefaults(whiteboard.KindArrow, portPt[0], portPt[1])
			if b.editingGroupID != "" && whiteboard.ElementInGroup(sel[0], b.editingGroupID) {
				el.GroupIDs = whiteboard.GroupChainFor(b.Scene, b.editingGroupID)
			}
			b.startBoundArrowCreate(el, sx, sy, portPt[0], portPt[1], sel[0].ID, portIdx, ev.Mods)
			return true
		}
	} else if len(sel) >= 2 && hasUnlockedElements(sel) {
		gb := whiteboard.SelectionBounds(sel)
		if handle := whiteboard.HitBoxHandle(gb, sx, sy, b.Zoom); handle != whiteboard.HandleNone {
			items, _ := b.selectedWithFrameChildren()
			origMap := make(map[string]*whiteboard.Element, len(items))
			for _, item := range items {
				if item != nil {
					origMap[item.ID] = item.Clone()
				}
			}
			b.userViewport = true
			b.History.Begin(b.Scene)
			b.dragMode = dragResize
			b.dragHandle = handle
			b.resizeTargetID = ""
			b.resizeOrig = nil
			b.resizeOrigGroup = origMap
			b.resizeOrigBounds = gb
			b.dragStartScene = [2]float32{sx, sy}
			b.dragMoved = false
			return true
		}
	}

	if hit := whiteboard.HitTest(b.Scene, sx, sy, tol); hit != nil {
		b.contextElementID = hit.ID
		if b.editingGroupID != "" && !whiteboard.ElementInGroup(hit, b.editingGroupID) {
			b.editingGroupID = ""
		}
		if ev.Mods&ui.Shift != 0 {
			if b.Selected[hit.ID] {
				for id := range whiteboard.ExpandGroupSelectionWithin(b.Scene, map[string]bool{hit.ID: true}, b.editingGroupID) {
					delete(b.Selected, id)
				}
			} else {
				for id := range whiteboard.ExpandGroupSelectionWithin(b.Scene, map[string]bool{hit.ID: true}, b.editingGroupID) {
					b.Selected[id] = true
				}
			}
			return true
		}
		if !b.Selected[hit.ID] {
			b.Selected = whiteboard.ExpandGroupSelectionWithin(b.Scene, map[string]bool{hit.ID: true}, b.editingGroupID)
		}
		b.userViewport = true
		b.History.Begin(b.Scene)
		if ev.Mods&ui.Alt != 0 {
			// Alt-drag duplicates the selected elements immediately before dragging.
			b.duplicateSelectionWithoutHistory()
		}
		b.dragMode = dragMove
		b.dragStartScene = [2]float32{sx, sy}
		b.dragLastScene = [2]float32{sx, sy}
		b.dragMoved = false
		return true
	}

	if b.editingGroupID != "" {
		igb := whiteboard.GroupBounds(b.Scene, b.editingGroupID)
		expanded := whiteboard.Box{X: igb.X - 12, Y: igb.Y - 12, W: igb.W + 24, H: igb.H + 24}
		if igb.Empty() || !expanded.Contains(sx, sy) {
			b.editingGroupID = ""
		}
	}
	b.contextElementID = ""
	b.Selected = map[string]bool{}
	b.dragMode = dragMarquee
	b.dragStartScene = [2]float32{sx, sy}
	b.marquee = &whiteboard.Box{X: sx, Y: sy, W: 0, H: 0}
	return true
}

func (b *Board) duplicateSelectionWithoutHistory() {
	items, _ := b.selectedWithFrameChildren()
	nextSel := map[string]bool{}
	idMap := map[string]string{}
	groupMap := map[string]string{}
	var copies []*whiteboard.Element
	for _, el := range items {
		cp := el.Clone()
		cp.ID = whiteboard.NewID()
		cp.Seed = whiteboard.NewSeed()
		cp.Version++
		if len(cp.GroupIDs) > 0 {
			remapped := make([]string, 0, len(cp.GroupIDs))
			for _, gid := range cp.GroupIDs {
				if gid == "" {
					continue
				}
				ng, ok := groupMap[gid]
				if !ok {
					ng = whiteboard.NewID()
					groupMap[gid] = ng
				}
				remapped = append(remapped, ng)
			}
			cp.GroupIDs = remapped
		}
		idMap[el.ID] = cp.ID
		copies = append(copies, cp)
		if b.Selected[el.ID] {
			nextSel[cp.ID] = true
		}
	}
	for _, cp := range copies {
		if cp.StartBinding != nil {
			if mapped, ok := idMap[cp.StartBinding.ElementID]; ok {
				cp.StartBinding.ElementID = mapped
			}
		}
		if cp.EndBinding != nil {
			if mapped, ok := idMap[cp.EndBinding.ElementID]; ok {
				cp.EndBinding.ElementID = mapped
			}
		}
		if cp.FrameID != "" {
			if mapped, ok := idMap[cp.FrameID]; ok {
				cp.FrameID = mapped
			}
		}
	}
	b.Scene.Elements = append(b.Scene.Elements, copies...)
	b.Selected = nextSel
}

func (b *Board) handlePointerMove(ev canvasinput.Event, o BoardOptions) bool {
	sx, sy := b.localToScene(ev.X, ev.Y)
	b.updateHover(sx, sy)
	if b.dragMode == dragNone {
		return false
	}
	switch b.dragMode {
	case dragPan:
		b.PanX += ev.X - b.dragStartScreen[0]
		b.PanY += ev.Y - b.dragStartScreen[1]
		b.dragStartScreen = [2]float32{ev.X, ev.Y}
		b.userViewport = true
		return true
	case dragErase:
		b.eraseAt(sx, sy, 8/max(0.25, b.Zoom))
		return true
	case dragLaser:
		b.laserTrail = append(b.laserTrail, laserSample{x: sx, y: sy, at: ev.Time})
		if len(b.laserTrail) > 512 {
			b.laserTrail = b.laserTrail[len(b.laserTrail)-512:]
		}
		return true
	case dragMarquee:
		x0 := min(b.dragStartScene[0], sx)
		y0 := min(b.dragStartScene[1], sy)
		x1 := max(b.dragStartScene[0], sx)
		y1 := max(b.dragStartScene[1], sy)
		box := whiteboard.Box{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		b.marquee = &box
		b.Selected = map[string]bool{}
		for _, id := range whiteboard.ElementsInRect(b.Scene, box) {
			if b.editingGroupID == "" || whiteboard.ElementInGroup(b.Scene.ElementByID(id), b.editingGroupID) {
				b.Selected[id] = true
			}
		}
		b.Selected = whiteboard.ExpandGroupSelectionWithin(b.Scene, b.Selected, b.editingGroupID)
		return true
	case dragMove:
		selNow := b.selectedList()
		singleBoundArrow := len(selNow) == 1 && (selNow[0].Kind == whiteboard.KindArrow || selNow[0].Kind == whiteboard.KindLine) &&
			(selNow[0].StartBinding != nil || selNow[0].EndBinding != nil)
		if singleBoundArrow && !b.dragMoved && absf(sx-b.dragStartScene[0]) <= 4 && absf(sy-b.dragStartScene[1]) <= 4 {
			return true
		}
		dx := sx - b.dragLastScene[0]
		dy := sy - b.dragLastScene[1]
		if !b.dragMoved && (absf(sx-b.dragStartScene[0]) > 2 || absf(sy-b.dragStartScene[1]) > 2) {
			b.dragMoved = true
		}
		whiteboard.MoveElements(b.Scene, b.selectedIDs(), dx, dy)
		// Compute snap guides on the bounding box of selected elements.
		if sel := b.selectedList(); len(sel) > 0 && ev.Mods&ui.Cmd == 0 {
			box := selectionBounds(sel)
			guides, snapDX, snapDY := whiteboard.ComputeSnapGuides(b.Scene, b.Selected, box, 5/max(0.25, b.Zoom))
			b.guides = guides
			if snapDX != 0 || snapDY != 0 {
				whiteboard.MoveElements(b.Scene, b.selectedIDs(), snapDX, snapDY)
				sx += snapDX
				sy += snapDY
			}
		}
		b.dragLastScene = [2]float32{sx, sy}
		b.bump(false)
		return true
	case dragResize:
		dx := sx - b.dragStartScene[0]
		dy := sy - b.dragStartScene[1]
		b.dragMoved = true
		if len(b.resizeOrigGroup) > 0 {
			whiteboard.ResizeElements(b.Scene, b.resizeOrigBounds, b.resizeOrigGroup, b.dragHandle, dx, dy, ev.Mods&ui.Shift != 0)
			b.bump(false)
			return true
		}
		el := b.Scene.ElementByID(b.resizeTargetID)
		if el == nil || b.resizeOrig == nil {
			return true
		}
		whiteboard.ResizeElement(el, b.resizeOrig, b.dragHandle, dx, dy, ev.Mods&ui.Shift != 0)
		b.clearBindPreview()
		if (el.Kind == whiteboard.KindArrow || el.Kind == whiteboard.KindLine) && (b.dragHandle == whiteboard.HandleStart || b.dragHandle == whiteboard.HandleEnd) {
			isStart := b.dragHandle == whiteboard.HandleStart
			if el.Elbowed && len(el.Points) >= 2 {
				last := el.Points[len(el.Points)-1]
				el.Points = [][2]float32{{0, 0}, last}
				el.W, el.H = last[0], last[1]
			}
			var hx, hy float32
			if isStart {
				hx, hy = el.X+el.Points[0][0], el.Y+el.Points[0][1]
			} else {
				last := el.Points[len(el.Points)-1]
				hx, hy = el.X+last[0], el.Y+last[1]
			}
			if el.Kind == whiteboard.KindArrow {
				b.resolveArrowEndBinding(el, isStart, hx, hy, sx, sy, ev.Mods)
			} else {
				if isStart {
					el.StartBinding = nil
				} else {
					el.EndBinding = nil
				}
			}
			whiteboard.UpdateElementBinding(b.Scene, el)
			if el.Elbowed && el.StartBinding == nil && el.EndBinding == nil {
				whiteboard.RouteElbowArrow(b.Scene, el)
			}
		} else {
			whiteboard.UpdateBindings(b.Scene)
		}
		b.bump(false)
		return true
	case dragCreate:
		el := b.Scene.ElementByID(b.creatingID)
		if el == nil {
			return true
		}
		if absf(sx-b.dragStartScene[0]) > 4 || absf(sy-b.dragStartScene[1]) > 4 {
			b.dragMoved = true
		}
		switch el.Kind {
		case whiteboard.KindFreedraw:
			last := el.Points[len(el.Points)-1]
			lx, ly := sx-el.X, sy-el.Y
			if math.Hypot(float64(lx-last[0]), float64(ly-last[1])) >= 2.5 {
				el.Points = append(el.Points, [2]float32{lx, ly})
				el.Version++
			}
		case whiteboard.KindArrow, whiteboard.KindLine:
			endX, endY := sx, sy
			angleLocked := ev.Mods&ui.Shift != 0
			if angleLocked {
				endX, endY = whiteboard.SnapAngle15(b.dragStartScene[0], b.dragStartScene[1], sx, sy)
			}
			// Always rebuild from the original press origin so UpdateElementBinding
			// never accumulates drift or flips the arrow backwards while dragging.
			el.X, el.Y = b.dragStartScene[0], b.dragStartScene[1]
			el.Points = [][2]float32{{0, 0}, {endX - el.X, endY - el.Y}}
			el.W, el.H = el.Points[1][0], el.Points[1][1]
			b.clearBindPreview()

			if el.Kind == whiteboard.KindArrow {
				// Transition a new arrow that started inside a shape from inside-mode
				// to orbit-mode once the pointer leaves that shape (unless Alt was held).
				if b.arrowStartInitialID != "" && b.arrowStartPort < 0 && el.StartBinding != nil && el.StartBinding.ElementID == b.arrowStartInitialID {
					if startTarget := b.Scene.ElementByID(b.arrowStartInitialID); startTarget != nil && b.arrowStartWasInside && !b.arrowStartAltInside {
						if whiteboard.IsPointInsideElement(startTarget, endX, endY) {
							fp := whiteboard.NormalizeFixedPoint(startTarget, b.dragStartScene[0], b.dragStartScene[1])
							el.StartBinding.Mode = whiteboard.BindInside
							el.StartBinding.FixedPoint = &fp
						} else if el.Elbowed {
							sb := whiteboard.ElementBounds(startTarget)
							scx, scy := sb.Center()
							nx := (endX - scx) / max(1, sb.W/2)
							ny := (endY - scy) / max(1, sb.H/2)
							var exX, exY float32
							if absf(nx) >= absf(ny) {
								exY = b.dragStartScene[1]
								if nx >= 0 {
									exX = sb.X + sb.W + 10
								} else {
									exX = sb.X - 10
								}
							} else {
								exX = b.dragStartScene[0]
								if ny >= 0 {
									exY = sb.Y + sb.H + 10
								} else {
									exY = sb.Y - 10
								}
							}
							snapped := false
							if mp, _, ok := whiteboard.SnapToMidpoint(startTarget, exX, exY, b.Zoom, true); ok {
								exX, exY, snapped = mp[0], mp[1], true
							}
							fp := whiteboard.ComputeElbowFixedPoint(startTarget, exX, exY, snapped)
							el.StartBinding.Mode = whiteboard.BindOrbit
							el.StartBinding.FixedPoint = &fp
						} else {
							fp := whiteboard.NormalizeFixedPoint(startTarget, b.dragStartScene[0], b.dragStartScene[1])
							if angleLocked {
								fp = [2]float32{0.5, 0.5}
							}
							el.StartBinding.Mode = whiteboard.BindOrbit
							el.StartBinding.FixedPoint = &fp
						}
					}
				}
				b.resolveArrowEndBinding(el, false, endX, endY, sx, sy, ev.Mods)
				whiteboard.UpdateElementBinding(b.Scene, el)
			}
			if el.Elbowed && el.StartBinding == nil && el.EndBinding == nil {
				whiteboard.RouteElbowArrow(b.Scene, el)
			}
			el.Version++
		default:
			x0, y0 := b.dragStartScene[0], b.dragStartScene[1]
			w, h := sx-x0, sy-y0
			if ev.Mods&ui.Shift != 0 {
				m := max(absf(w), absf(h))
				if w < 0 {
					w = -m
				} else {
					w = m
				}
				if h < 0 {
					h = -m
				} else {
					h = m
				}
			}
			el.X = min(x0, x0+w)
			el.Y = min(y0, y0+h)
			el.W = absf(w)
			el.H = absf(h)
			el.Version++
		}
		b.bump(false)
		return true
	}
	return false
}

func (b *Board) handlePointerUp(ev canvasinput.Event, o BoardOptions) bool {
	if b.dragMode == dragNone {
		return false
	}
	mode := b.dragMode
	b.dragMode = dragNone
	b.panning = false
	b.guides = nil
	b.clearBindPreview()
	b.arrowStartPort = -1
	b.arrowStartInitialID = ""
	b.arrowStartWasInside = false
	b.arrowStartAltInside = false
	b.marquee = nil

	switch mode {
	case dragPan, dragMarquee, dragLaser:
		return true
	case dragCreate:
		el := b.Scene.ElementByID(b.creatingID)
		b.creatingID = ""
		if el != nil && !b.dragMoved {
			switch el.Kind {
			case whiteboard.KindArrow, whiteboard.KindLine:
				dx, dy := float32(120), float32(0)
				if el.StartBinding != nil {
					if target := b.Scene.ElementByID(el.StartBinding.ElementID); target != nil {
						if el.StartBinding.Mode == whiteboard.BindInside {
							el.StartBinding.Mode = whiteboard.BindOrbit
							fp := [2]float32{0.5, 0.5}
							el.StartBinding.FixedPoint = &fp
						}
						cx, cy := whiteboard.ElementBounds(target).Center()
						vx, vy := b.dragStartScene[0]-cx, b.dragStartScene[1]-cy
						if absf(vx) >= absf(vy) {
							if vx < 0 {
								dx = -96
							} else {
								dx = 96
							}
							dy = 0
						} else {
							dx = 0
							if vy < 0 {
								dy = -96
							} else {
								dy = 96
							}
						}
					}
				}
				el.X, el.Y = b.dragStartScene[0], b.dragStartScene[1]
				el.W, el.H = dx, dy
				el.Points = [][2]float32{{0, 0}, {dx, dy}}
				whiteboard.UpdateElementBinding(b.Scene, el)
				if el.Elbowed && el.StartBinding == nil && el.EndBinding == nil {
					whiteboard.RouteElbowArrow(b.Scene, el)
				}
			case whiteboard.KindFreedraw:
				// single dot kept as-is
			case whiteboard.KindNote:
				el.W, el.H = 200, 124
			case whiteboard.KindActor:
				el.W, el.H = 84, 124
			case whiteboard.KindCylinder, whiteboard.KindStar:
				el.W, el.H = 110, 100
			default:
				el.W, el.H = 140, 84
			}
			el.Version++
		}
		if el != nil && b.editingGroupID != "" && (el.Kind == whiteboard.KindArrow || el.Kind == whiteboard.KindLine) && len(el.GroupIDs) > 0 {
			outStart := el.StartBinding != nil && !whiteboard.ElementInGroup(b.Scene.ElementByID(el.StartBinding.ElementID), b.editingGroupID)
			outEnd := el.EndBinding != nil && !whiteboard.ElementInGroup(b.Scene.ElementByID(el.EndBinding.ElementID), b.editingGroupID)
			if outStart || outEnd {
				el.GroupIDs = nil
			}
		}
		if b.History.Commit(b.Scene) {
			b.bump(true)
			if o.OnChange != nil {
				o.OnChange()
			}
		}
		if el != nil && el.Kind == whiteboard.KindNote && !b.dragMoved {
			b.startTextEdit(el)
		}
		if !b.ToolLocked && (el == nil || el.Kind != whiteboard.KindFreedraw) {
			b.Tool = ToolSelect
		}
		return true
	case dragMove, dragResize, dragErase:
		b.resizeOrig = nil
		b.resizeTargetID = ""
		b.resizeOrigGroup = nil
		b.resizeOrigBounds = whiteboard.Box{}
		if b.History.Commit(b.Scene) {
			b.bump(true)
			if o.OnChange != nil {
				o.OnChange()
			}
		}
		return true
	}
	return false
}

func (b *Board) eraseAt(sx, sy, tol float32) {
	hit := whiteboard.HitTest(b.Scene, sx, sy, tol)
	if hit == nil {
		return
	}
	b.Scene.Elements = slices.DeleteFunc(b.Scene.Elements, func(x *whiteboard.Element) bool {
		return x != nil && x.ID == hit.ID
	})
	delete(b.Selected, hit.ID)
	b.bump(false)
}

func (b *Board) buildContextMenu(m *PopupMenu, readClip func() string, writeClip func(string), o BoardOptions) {
	if len(b.Selected) == 1 {
		el := b.selectedList()[0]
		if target, _, ok := el.LinkTarget(); ok && o.OpenWiki != nil {
			GlassMenuItem(m, iconFileDoc, i18n.T("打开关联文档")+" · "+target).OnClick(func() {
				o.OpenWiki(target, false)
			})
			GlassMenuItem(m, iconExternalSplit, i18n.T("在分屏中打开关联文档")).OnClick(func() {
				o.OpenWiki(target, true)
			})
			m.Separator()
		}
	}
	hasClipboardMenu := false
	if len(b.Selected) > 0 {
		GlassMenuItem(m, iconCopy, i18n.T("复制")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
			b.copySelected(writeClip)
		})
		hasClipboardMenu = true
		if !b.ReadOnly {
			GlassMenuItem(m, iconScissors, i18n.T("剪切")).Shortcut(ui.Cmd, ui.KeyX).OnClick(func() {
				b.cutSelected(writeClip, o)
			})
		}
	}
	if !b.ReadOnly && readClip != nil && strings.TrimSpace(readClip()) != "" {
		GlassMenuItem(m, iconClipboard, i18n.T("粘贴")).Shortcut(ui.Cmd, ui.KeyV).OnClick(func() {
			b.pasteFromClipboard(readClip, o)
		})
		hasClipboardMenu = true
	}
	if hasClipboardMenu {
		m.Separator()
	}
	if !b.ReadOnly && len(b.Selected) > 0 {
		GlassMenuItem(m, iconDuplicate, i18n.T("创建副本")).Shortcut(ui.Cmd, ui.KeyD).OnClick(func() {
			if b.duplicateSelected() && o.OnChange != nil {
				o.OnChange()
			}
		})
		GlassMenuItem(m, iconArrowUp, i18n.T("置顶一层")).OnClick(func() {
			b.zOrderSelected(true)
			if o.OnChange != nil {
				o.OnChange()
			}
		})
		GlassMenuItem(m, iconArrowDown, i18n.T("置底一层")).OnClick(func() {
			b.zOrderSelected(false)
			if o.OnChange != nil {
				o.OnChange()
			}
		})
		GlassDangerMenuItem(m, iconTrash, i18n.T("删除")).Shortcut(0, ui.KeyBackspace).OnClick(func() {
			if b.deleteSelected() && o.OnChange != nil {
				o.OnChange()
			}
		})
		selNow := b.selectedList()
		if sharedGID := whiteboard.SharedGroupID(selNow, b.editingGroupID); sharedGID != "" {
			m.Separator()
			GlassMenuItem(m, iconGroup, i18n.T("进入组内编辑")).Shortcut(0, ui.KeyEnter).OnClick(func() {
				b.enterGroup(sharedGID, "")
			})
		}
		if len(b.Selected) >= 2 {
			if whiteboard.SharedGroupID(selNow, b.editingGroupID) == "" {
				m.Separator()
			}
			GlassMenuItem(m, iconGroup, i18n.T("编组")).Shortcut(ui.Cmd, ui.KeyG).OnClick(func() {
				b.groupSelected(o)
			})
		}
		for _, el := range selNow {
			if len(el.GroupIDs) > 0 {
				GlassMenuItem(m, iconGroup, i18n.T("取消编组")).Shortcut(ui.Cmd|ui.Shift, ui.KeyG).OnClick(func() {
					b.ungroupSelected(o)
				})
				break
			}
		}
		m.Separator()
	}
	if !b.ReadOnly && b.editingGroupID != "" {
		GlassMenuItem(m, iconClose, i18n.T("退出组内编辑")).Shortcut(0, ui.KeyEscape).OnClick(func() {
			b.exitGroup(true)
		})
		m.Separator()
	}
	GlassMenuItem(m, iconFit, i18n.T("适应画布")).OnClick(func() {
		b.userViewport = false
		b.FitToContent(b.lastRect)
		b.changed()
	})
	GlassMenuItem(m, iconRefreshCW, i18n.T("重置缩放")).OnClick(func() {
		b.zoomToAtCenter(1)
		b.changed()
	})
	if o.ExportSVG != nil {
		m.Separator()
		GlassMenuItem(m, iconExternalLink, i18n.T("导出 SVG")).OnClick(func() {
			o.ExportSVG()
		})
	}
}

func (b *Board) zoomAtCenter(factor float32) {
	cx := b.lastRect.W / 2
	cy := b.lastRect.H / 2
	b.zoomAtPoint(cx, cy, factor)
}

func (b *Board) zoomToAtCenter(target float32) {
	if b.Zoom <= 0 {
		b.Zoom = 1
	}
	b.zoomAtCenter(target / b.Zoom)
}

func (b *Board) zoomAtPoint(lx, ly, factor float32) {
	if b.Zoom <= 0 {
		b.Zoom = 1
	}
	next := clampZoom(b.Zoom * factor)
	b.userViewport = true
	if next == b.Zoom {
		return
	}
	sx, sy := b.localToScene(lx, ly)
	b.Zoom = next
	b.PanX = lx - sx*next
	b.PanY = ly - sy*next
}

func (b *Board) selectedIDs() []string {
	var ids []string
	for id := range b.Selected {
		ids = append(ids, id)
	}
	return ids
}

func selectionBounds(sel []*whiteboard.Element) whiteboard.Box {
	return whiteboard.SelectionBounds(sel)
}

func toolToKind(t BoardTool) whiteboard.ElementKind {
	switch t {
	case ToolDiamond:
		return whiteboard.KindDiamond
	case ToolEllipse:
		return whiteboard.KindEllipse
	case ToolArrow:
		return whiteboard.KindArrow
	case ToolLine:
		return whiteboard.KindLine
	case ToolFreedraw:
		return whiteboard.KindFreedraw
	case ToolText:
		return whiteboard.KindText
	case ToolNote:
		return whiteboard.KindNote
	case ToolFrame:
		return whiteboard.KindFrame
	case ToolTriangle:
		return whiteboard.KindTriangle
	case ToolParallelogram:
		return whiteboard.KindParallelogram
	case ToolHexagon:
		return whiteboard.KindHexagon
	case ToolCylinder:
		return whiteboard.KindCylinder
	case ToolCloud:
		return whiteboard.KindCloud
	case ToolStar:
		return whiteboard.KindStar
	case ToolCallout:
		return whiteboard.KindCallout
	case ToolDocument:
		return whiteboard.KindDocument
	case ToolStadium:
		return whiteboard.KindStadium
	case ToolActor:
		return whiteboard.KindActor
	default:
		return whiteboard.KindRectangle
	}
}
