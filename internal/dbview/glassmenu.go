package dbview

import (
	"time"

	"github.com/Ciao1019/ArcMD/internal/uimenu"
	uiglass "github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func dbGlassMenuBtnOptions(base ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var out ui.PopoverMenuButtonOptions
	if len(base) != 0 {
		out = base[0]
	}
	out.Panel = uimenu.Panel(ui.Current().Theme())
	out.Item = s.Of(s.Height(30), s.Radius(8), s.Padding(0, 10))
	return out
}

func dbMenuItemContent(icon *ui.SVG, label string, danger bool) func(ui.MenuItemContent) {
	return func(mc ui.MenuItemContent) {
		row := ui.Row().Style(s.Align(s.Center), s.Gap(9), s.MinWidth(0), s.MinHeight(22))
		row.Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.FontSize(14.5), s.NoShrink(true))
			} else {
				ui.Box().Style(s.Width(14.5), s.Height(14.5), s.NoShrink(true))
			}
			ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0))
		})
	}
}

func dbMenuItem(m *ui.Menu, icon *ui.SVG, label string) *ui.MenuItem {
	return m.Item(label).Content(dbMenuItemContent(icon, label, false))
}

func dbDangerMenuItem(m *ui.Menu, icon *ui.SVG, label string) *ui.MenuItem {
	return m.Item(label).Danger().Content(dbMenuItemContent(icon, label, true))
}

func dbSubmenuItem(m *ui.Menu, icon *ui.SVG, label string, build func(*ui.Menu)) *ui.MenuItem {
	return m.Submenu(label, build).Content(dbMenuItemContent(icon, label, false))
}

func dbColorMenuItem(m *ui.Menu, dark bool, colorName string) *ui.MenuItem {
	label := colorLabel(colorName)
	return m.Item(label).Content(func(mc ui.MenuItemContent) {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
			dot := ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true))
			border, normal, highlighted := float32(.75), float32(.18), float32(.55)
			if colorName == "default" {
				border, normal, highlighted = 1.25, .45, .80
			} else {
				dot.Style(s.Background(StatusDotColor(dark, colorName)))
			}
			dot.Style(s.BorderWidth(border), s.BorderColor(func() s.Color {
				if mc.Highlighted.Get() {
					return uimenu.Highlight(ui.Current().Theme().Dark).OnFill.Alpha(highlighted)
				}
				return s.Palette.Text.Alpha(normal)
			}))
			ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0))
		})
	})
}

// columnMenu draws the property menu using the same rows for a secondary
// click on the header and a press on the column's menu button.
type columnMenu struct {
	parts   *ui.MenuParts
	panel   ui.Element
	pal     Palette
	rows    []ui.Element
	colors  []s.Color
	pointer *ui.Signal[bool]
	point   *ui.Signal[ui.Point]
	outside *ui.Signal[bool]
	openSub *ui.Signal[ui.Element]
}

func (m *columnMenu) rowActive(row ui.Element) bool {
	if !row.Focused() {
		return false
	}
	if !m.pointer.Get() {
		return true
	}
	if m.outside.Get() {
		return false
	}
	return row.Bounds().Contains(m.point.Get())
}

func (m *columnMenu) rowActivePeek(row ui.Element) bool {
	if !row.Focused() {
		return false
	}
	if !m.pointer.Peek() {
		return true
	}
	if m.outside.Peek() {
		return false
	}
	return row.Bounds().Contains(m.point.Peek())
}

func styleDBGlassSurface(panel ui.Element, t *ui.Theme, drawExtra func(*ui.Painter, ui.Rect)) {
	white := s.RGB(255, 255, 255)
	black := s.RGB(0, 0, 0)
	var (
		glassTint s.Color
		opaqueBg  s.Color
		clarity   float32
		sheenTop  s.Color
		sheenBot  s.Color
		rimGrad   ui.LinearGradient
		shadow    s.Color
	)
	if t.Dark {
		glassTint = s.RGBA(44, 47, 56, 0.44)
		opaqueBg = s.RGB(44, 47, 56)
		clarity = 0.25
		sheenTop = white.Alpha(0.11)
		sheenBot = white.Alpha(0.01)
		rimGrad = ui.LinearGradient{
			Angle: 145,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.32), At: 0},
				{Color: white.Alpha(0.10), At: 0.48},
				{Color: white.Alpha(0.20), At: 1},
			},
		}
		shadow = black.Alpha(0.50)
	} else {
		glassTint = white.Alpha(0.58)
		opaqueBg = white
		clarity = 0.20
		sheenTop = white.Alpha(0.42)
		sheenBot = white.Alpha(0.06)
		rimGrad = ui.LinearGradient{
			Angle: 145,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.96), At: 0},
				{Color: t.Text.Alpha(0.10), At: 0.48},
				{Color: white.Alpha(0.76), At: 1},
			},
		}
		shadow = t.Text.Alpha(0.16)
	}
	panel.Style(s.MinWidth(188), s.Radius(14), s.Padding(6), s.Gap(2), s.Background(s.Transparent),
		s.BorderWidth(1), ui.BorderGradient(rimGrad),
		s.Shadow(s.BoxShadow{Y: 14, Blur: 34, Spread: -6, Color: shadow}),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Opacity: true, Pose: true}),
		s.Enter(s.Opacity(0.9), s.Scale(0.96), s.Y(3))).
		Material(uimenu.GlassMaterial{Glass: uiglass.Glass{Style: uiglass.Regular, Tint: glassTint, Clarity: clarity}, Opaque: opaqueBg}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: sheenTop, At: 0},
					{Color: s.Transparent, At: 0.50},
					{Color: sheenBot, At: 1},
				},
			}, 14)
			if drawExtra != nil {
				drawExtra(p, r)
			}
		})
}

func columnMenuPopup(parts *ui.MenuParts, pal Palette, build func(*columnMenu), place ...ui.Placement) {
	openColumnMenuPopup(parts, pal, nil, ui.Element{}, build, place...)
}

func openColumnMenuPopup(parts *ui.MenuParts, pal Palette, parent *columnMenu, trigger ui.Element, build func(*columnMenu), place ...ui.Placement) {
	parts.Popup(func(panel ui.Element) {
		if parent != nil {
			ui.Current().Post(func() {
				parent.openSub.Set(trigger)
				parent.panel.Repaint()
			})
			ui.OnCleanup(func() {
				if parent.openSub.Peek() == trigger {
					parent.openSub.Set(ui.Element{})
					parent.panel.Repaint()
				}
			})
		}
		t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
		m := &columnMenu{
			parts:   parts,
			panel:   panel,
			pal:     pal,
			pointer: ui.NewSignal(false),
			point:   ui.NewSignal(ui.Point{}),
			outside: ui.NewSignal(false),
			openSub: ui.NewSignal(ui.Element{}),
		}
		panel.OnPointerMove(func(x, y float32) {
			r := panel.Bounds()
			m.point.Set(ui.Point{X: r.X + x, Y: r.Y + y})
			m.outside.Set(false)
			m.pointer.Set(true)
			panel.Repaint()
		})
		panel.OnHover(func(in bool) {
			m.outside.Set(!in)
			panel.Repaint()
		})
		panel.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown {
				m.pointer.Set(false)
				m.outside.Set(false)
				panel.Repaint()
			}
		})
		pill := new(dbMenuPillState)
		styleDBGlassSurface(panel, t, func(p *ui.Painter, r ui.Rect) {
			target := dbMenuPillTarget{}
			panelBox := panel.LayoutBounds()
			for i, row := range m.rows {
				if m.rowActivePeek(row) {
					rb := row.LayoutBounds()
					rb.X -= panelBox.X
					rb.Y -= panelBox.Y
					target = dbMenuPillTarget{active: true, rowID: i, rect: rb, color: m.colors[i], radius: 8}
					break
				}
			}
			if !target.active {
				if sub := m.openSub.Peek(); sub != (ui.Element{}) {
					for i, row := range m.rows {
						if row == sub {
							rb := row.LayoutBounds()
							rb.X -= panelBox.X
							rb.Y -= panelBox.Y
							target = dbMenuPillTarget{active: true, rowID: i, rect: rb, color: uimenu.Highlight(t.Dark).ParentFill, radius: 8}
							break
						}
					}
				}
			}
			paintDBMenuPill(p, r, 14, pill, target)
		})
		build(m)
	}, place...)
}

func (m *columnMenu) separator() {
	m.parts.Separator().Style(s.Height(1), s.Margin(3, 6), s.Background(m.pal.Border))
}
func (m *columnMenu) row(el ui.Element, icon *ui.SVG, label string, danger, sub, checked bool) ui.Element {
	hi := uimenu.Highlight(ui.Current().Theme().Dark)
	accent := hi.Fill
	hiInk := hi.OnFill
	ink := m.pal.Text
	if danger {
		accent = s.RGB(220, 38, 38)
		hiInk = s.RGB(255, 255, 255)
		ink = m.pal.Danger
	}
	if ui.Current().Preferences().ReduceMotion {
		el.Style(s.Hover(s.Background(accent), s.TextColor(hiInk)), s.Focused(s.Background(accent)))
	}
	m.rows = append(m.rows, el)
	m.colors = append(m.colors, accent)
	el.Label(label).FocusRing(false).Style(s.Height(30), s.Padding(0, 10), s.Radius(8), s.Align(s.Center), s.Gap(9), s.Cursor(s.CursorPointer),
		s.TextColor(ink), s.When(func() bool { return m.rowActive(el) }, s.TextColor(hiInk))).
		OnFocus(func(on bool) {
			if on && m.outside.Peek() {
				m.pointer.Set(false)
				m.outside.Set(false)
			}
			m.panel.Repaint()
		})
	el.Children(func() {
		ui.Icon(icon).Style(s.FontSize(14.5), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1))
		if sub {
			ui.Icon(iconChevronRight).Style(s.FontSize(13))
		} else if checked {
			ui.Icon(iconCheck).Style(s.FontSize(13))
		}
	})
	return el
}
func (m *columnMenu) item(icon *ui.SVG, label string, checked ...bool) ui.Element {
	on := len(checked) > 0 && checked[0]
	return m.row(m.parts.Item().Checked(on), icon, label, false, false, on)
}
func (m *columnMenu) dangerItem(icon *ui.SVG, label string) ui.Element {
	return m.row(m.parts.Item(), icon, label, true, false, false)
}
func (m *columnMenu) submenu(icon *ui.SVG, label string, build func(*columnMenu)) {
	sub := m.parts.Submenu()
	trigger := m.row(sub.Trigger, icon, label, false, true, false)
	// The trigger ends 7 DIPs inside the panel. Leave 4 DIPs of visible space.
	openColumnMenuPopup(sub, m.pal, m, trigger, build, ui.Placement{Side: ui.SideRight, Offset: 11, EdgeMargin: 15})
}
