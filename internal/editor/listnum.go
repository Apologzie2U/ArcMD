package editor

import (
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func parseListStartInput(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 999999 {
		return 0, false
	}
	return n, true
}

func (e *Editor) numberedMarkerLabel(r row) string {
	indent := r.leaf.Block.Indent
	if e.mapListNumber > 0 {
		indent = e.mapListIndent
	}
	return e.numberedMarkerWithOrdinal(r.leaf.Block.ID, indent, max(1, r.number))
}

func (e *Editor) numberedMarkerWithOrdinal(id string, indent, ordinal int) string {
	if number, ok := e.layoutInputs.listNumbers[id]; ok {
		return number.label(ordinal)
	}
	return listNumber(ordinal, indent) + "."
}

// The marker's right edge and line height are independent of text width.
// Reject pointer hits outside them before shaping the label.
func numberedMarkerLine(r row, line ui.Rect, z float32) ui.Rect {
	return ui.Rect{X: r.x - 2*z, Y: r.y + line.Y, H: max(line.H, 26*z)}
}

func numberedMarkerBox(line ui.Rect, label string, z float32) ui.Rect {
	w, _ := textlayout.ShapeRichText([]ui.Span{{Text: label, Style: style.Of(style.FontSize(16*z), style.FontFeatures("tnum"))}}, style.FontSize(16*z), 0).Size()
	line.W = max(22*z, w+8*z)
	line.X -= line.W
	return line
}

func (e *Editor) numberedMarkerRect(r row) ui.Rect {
	if r.leaf.Block == nil || r.leaf.Block.Kind != "numbered" || r.layout == nil {
		return ui.Rect{}
	}
	z := e.zoomFactor()
	return numberedMarkerBox(numberedMarkerLine(r, r.layout.Caret(0), z), e.numberedMarkerLabel(r), z)
}

func (e *Editor) numberedMarkerHit(r row, x, y float32) ui.Rect {
	if r.leaf.Block == nil || r.leaf.Block.Kind != "numbered" || r.layout == nil {
		return ui.Rect{}
	}
	dx, dy := e.visualOffset(r)
	z := e.zoomFactor()
	if x > r.x-2*z+dx {
		return ui.Rect{}
	}
	line := numberedMarkerLine(r, r.layout.Caret(0), z)
	if y < line.Y+dy || y > line.Y+dy+line.H {
		return ui.Rect{}
	}
	box := numberedMarkerBox(line, e.numberedMarkerLabel(r), z)
	if x < box.X+dx || x > box.X+dx+box.W {
		return ui.Rect{}
	}
	return box
}

func (e *Editor) hoveredNumberedMarker() *row {
	if e.ReadOnly || e.printing || !e.pointerInside {
		return nil
	}
	for i := range e.visibleRows(1) {
		r := *e.indexedRow(i)
		if e.numberedMarkerHit(r, e.pointer.X, e.pointer.Y).W > 0 {
			return &r
		}
	}
	return nil
}

func (e *Editor) clickNumberedMarker(x, y float32) bool {
	if e.ReadOnly || e.printing {
		return false
	}
	for i := range e.visibleRows(1) {
		r := *e.indexedRow(i)
		if box := e.numberedMarkerHit(r, x, y); box.W > 0 {
			e.FocusBlock(r.leaf.Block.ID)
			e.openListNumPopover(r.leaf.Block.ID, r.number, box, false)
			return true
		}
	}
	return false
}

func (e *Editor) listNumInfo(id string) (b *document.Block, curNum, prevNum int, adjacent bool) {
	slice, idx := e.Engine.BlockSlice(id)
	if idx < 0 || idx >= len(slice) {
		return nil, 0, 0, false
	}
	b = slice[idx]
	if b == nil || b.Kind != "numbered" {
		return nil, 0, 0, false
	}
	nums := document.ListNumbers(slice[:idx+1])
	curNum = nums[idx]
	prevNum, adjacent = document.PreviousListNumber(slice, idx)
	return b, curNum, prevNum, adjacent
}

func (e *Editor) openListNumPopover(id string, curNum int, at ui.Rect, focusInput bool) {
	if e.ReadOnly || id == "" {
		return
	}
	if curNum <= 0 {
		if _, n, _, _ := e.listNumInfo(id); n > 0 {
			curNum = n
		}
	}
	e.menuOpen, e.menuSub = false, ""
	e.colorOpen, e.slashOpen = false, false
	e.closeLangPicker()
	e.listNumOpen = true
	e.listNumOpened = false
	e.listNumID = id
	e.listNumAt = at
	e.listNumText = strconv.Itoa(max(1, curNum))
	e.listNumFocusInput = focusInput
	e.listNumRevision = e.Revision()
	e.invalidate()
}

func (e *Editor) listNumPopover(surface ui.Element) {
	c := ui.Current()
	if !e.listNumOpen || e.ReadOnly {
		return
	}
	ui.Shortcut(0, ui.KeyEscape, func() { e.listNumOpen = false; e.Focus(); e.invalidate() })
	if e.Revision() != e.listNumRevision {
		e.listNumOpen = false
		e.Focus()
		return
	}
	b, curNum, prevNum, adjacent := e.listNumInfo(e.listNumID)
	if b == nil {
		e.listNumOpen = false
		return
	}
	showContinue := prevNum > 0 && (!adjacent || b.Start > 0)
	showRestart := curNum > 1

	popW := float32(236)
	popH := float32(94)
	if showContinue {
		popH += 32
	}
	if showRestart {
		popH += 32
	}
	if showContinue || showRestart {
		popH += 9
	}

	bounds := e.surfaceBounds(surface)

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	anchor := ui.Rect{
		X: bounds.X + e.listNumAt.X,
		Y: bounds.Y + e.listNumAt.Y + e.ownerVisualDY(e.listNumID),
		W: e.listNumAt.W,
		H: e.listNumAt.H,
	}
	x, y, _ := placeMenu(anchor, popW, popH, 6, windowW, windowH)

	themedOverlay(func() {
		panel := ui.Column().Key("list-num-popover").Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(popW), style.Padding(8), style.Gap(2), style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: style.Palette.Text.Alpha(.12)})).Style(popoverTransition)
		panel.Children(func() {
			if showContinue {
				hint := e.numberedMarkerWithOrdinal(b.ID, b.Indent, prevNum+1)
				e.menuRow("ln-continue", iconOrdered, e.page.CodeText, i18n.T("继续之前的编号"), hint, false).OnClick(func() {
					e.Engine.ContinueListNumbering(b.ID)
					e.sync()
					e.listNumOpen = false
					e.Focus()
					return
				})
			}
			if showRestart {
				hint := e.numberedMarkerWithOrdinal(b.ID, b.Indent, 1)
				e.menuRow("ln-restart", iconSquarePlus, e.page.CodeText, i18n.T("开始新列表"), hint, false).OnClick(func() {
					e.Engine.SetListStart(b.ID, 1)
					e.sync()
					e.listNumOpen = false
					e.Focus()
					return
				})
			}
			if showContinue || showRestart {
				menuSeparator()
			}
			ui.Column().Style(style.Padding(4, 6, 4, 6), style.Gap(6)).Children(func() {
				ui.Text(i18n.T("修改编号值")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(e.page.Caption))
				value := ui.NewSignal(e.listNumText)
				valid := func() bool { _, ok := parseListStartInput(value.Get()); return ok }
				apply := func() {
					if val, ok := parseListStartInput(value.Peek()); ok {
						e.Engine.SetListStart(b.ID, val)
						e.sync()
						e.listNumOpen = false
						e.Focus()
						e.invalidate()
					}
				}
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					inp := uimenu.BoundTextInput(value).Placeholder("1")
					inp.Style(style.Grow(1), style.MinWidth(0)).Label(i18n.T("修改编号值"))
					inp.OnChange(func() { e.listNumText = value.Peek() })
					inp.OnSubmit(apply)
					if e.listNumFocusInput && !e.listNumOpened {
						inp.AutoFocus()
						c.After(0, func() {
							if inp.Valid() {
								inp.Focus()
								inp.SetTextSelection(0, len(value.Peek()))
							}
						})
						e.listNumOpened = true
					}
					ui.PrimaryButton(i18n.T("确定")).Disabled(func() bool { return !valid() }).OnClick(apply)
				})
				ui.Text(i18n.T("请输入 1–999999 的正整数")).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger)).Hidden(func() bool { return valid() || strings.TrimSpace(value.Get()) == "" })
			})
		})
		panel.OnPressOutside(func() {
			e.listNumOpen = false
			e.Focus()
		})
	})
}
