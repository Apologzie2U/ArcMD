package app

import (
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *phoneUI) editTheme() {
	p.editSpace(p.state.ActiveSpace())
	p.dismissSheets()
	p.editing.Set(true)
}

func (p *phoneUI) editIcon() {
	p.editSpaceProperty(p.state.ActiveSpace(), "icon")
	p.present("icon")
}

func (p *phoneUI) iconsSheet() {
	f := &p.spaceForm
	tab := ui.NewSignal(f.picker.symbols)
	choose := func(icon, symbol string) {
		f.icon, f.symbol = icon, symbol
		p.hapticSelection()
		p.submitSpace()
		p.dismissSheets()
	}
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(s.Percent(100)), s.AlignSelf(s.Center), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
		p.pickerHeader(f, tab, choose)
		ui.DynamicOn(tab.Get, func(symbols bool) {
			if symbols {
				symbolGrid(f, choose, true)
			} else {
				emojiGrid(f, choose, p.dismissSheets, true)
			}
		})
	})
}

// A dedicated page leaves the whole backdrop live, including its grain.
// The pad has no vertical sheet gesture competing for a finger drag.
func (p *phoneUI) themeEditor() {
	f := &p.spaceForm
	done := func() {
		p.submitSpace()
		if !f.open {
			p.editing.Set(false)
		}
	}
	cancel := func() { p.cancelSpaceForm(); p.editing.Set(false) }
	ui.Shortcut(0, ui.KeyEscape, done)
	ui.Shortcut(0, ui.KeyBack, done)
	ui.Shortcut(0, ui.KeyEnter, done)
	c := ui.Current()
	ui.Row().Style(s.Height(66), s.NoShrink(true), s.Padding(0, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
		phoneIcon("theme-cancel", "取消", iconX, cancel)
		ui.Text(f.name).Style(s.Grow(1), s.MinWidth(0), s.TextAlign(s.Center), s.FontWeight(600), s.FontSize(18), s.SingleLine(true), s.TextColor(s.Palette.Text))
		confirm := "完成"
		if f.id == "" {
			confirm = "创建"
		}
		phoneIcon("theme-done", confirm, iconCheck, done).Style(s.Background(s.Palette.Text.Alpha(.12)))
	})
	ui.DynamicOn(c.Size().Get, func(dim ui.Size) {
		size := min(float32(padSize), max(210, dim.Width-40), max(210, dim.Height-270))
		width := min(float32(378), dim.Width-20)
		panel := func() {
			card := ui.Column().Role(ui.RoleDialog).Label(i18n.T("空间主题")).Key("phone-theme-editor").
				Style(s.Width(width), s.NoShrink(true), s.AlignSelf(s.Center), s.Padding(14, 0), s.Gap(10), s.Align(s.Center), s.Radius(26))
			p.observeModel(card)
			card.Style(s.Dynamic(func() s.Attr {
				p.watchModel()
				fill, _, rim := spaceEditorSurface(f.theme, false)
				return s.Of(ui.GradientFill(fill), s.BorderWidth(.5), s.BorderColor(rim))
			}))
			_, ink, _ := spaceEditorSurface(f.theme, false)
			card.Children(func() { p.themeControls(f, ink, size, width-4) })
		}
		if dim.Height < 488 {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 0, 16, 0)).Children(panel)
		} else {
			ui.Spacer()
			panel()
			ui.Spacer()
		}
	})
}
