package app

import (
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) glassMenuOpts() style.Attr {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	return editor.GlassPopoverMenuOptions(t, a.pageStyle(t.Dark))
}

func (a *App) glassMenuBtnOpts(base ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	return editor.GlassPopoverMenuButtonOptions(t, a.pageStyle(t.Dark), base...)
}

func (a *App) contextMenu(el ui.Element, build func(*editor.PopupMenu)) ui.Element {
	return editor.GlassContextMenuPage(el, style.Attr{}, func() editor.Page { return a.pageStyle(ui.Current().Theme().Dark) }, nil, a.modelChanged, build)
}

func (a *App) menuButton(build func(*editor.PopupMenu), base ...ui.PopoverMenuButtonOptions) ui.Element {
	var opts ui.PopoverMenuButtonOptions
	if len(base) > 0 {
		opts = base[0]
	}
	open := opts.Open
	if open == nil {
		open = ui.NewSignal(false)
		opts.Open = open
	}
	if opts.Placement.Offset == 0 {
		opts.Placement.Offset = 4
	}
	parts := ui.MenuBase(open)
	editor.GlassPopupPage(parts, a.glassMenuBtnOpts(opts), func() editor.Page { return a.pageStyle(ui.Current().Theme().Dark) }, nil, a.modelChanged, build)
	return parts.Trigger
}

func (a *App) iconMenuButton(key string, icon *ui.SVG, label, tip string, disabled bool, build func(*editor.PopupMenu), base ...ui.PopoverMenuButtonOptions) ui.Element {
	b := a.menuButton(build, base...)
	return styleIconButton(b, ui.Untrack(func() *ui.Theme { return ui.Current().Theme() }), key, icon, label, tip, disabled)
}

func menuItem(m *editor.PopupMenu, icon *ui.SVG, label string) *editor.PopupItem {
	return editor.GlassMenuItem(m, icon, label)
}

func menuCheckItem(m *editor.PopupMenu, icon *ui.SVG, label string, checked bool) *editor.PopupItem {
	return editor.GlassCheckMenuItem(m, icon, label, checked)
}

// menuChoiceItem is a text-only item with a trailing check while checked,
// for menus whose items have no icons.
func menuChoiceItem(m *editor.PopupMenu, label string, checked bool) *editor.PopupItem {
	return editor.GlassChoiceItem(m, label, checked)
}

func menuDangerItem(m *editor.PopupMenu, icon *ui.SVG, label string) *editor.PopupItem {
	return editor.GlassDangerMenuItem(m, icon, label)
}

func submenuItem(m *editor.PopupMenu, icon *ui.SVG, label string, build func(*editor.PopupMenu)) *editor.PopupItem {
	return editor.GlassSubmenuItem(m, icon, label, build)
}

func (a *App) glassInput(el ui.Element) ui.Element {
	return editor.GlassTextInputPage(el, func() editor.Page { return a.pageStyle(ui.Current().Theme().Dark) })
}

func (a *App) textInput(value *string) *ui.TextInputElement {
	draft := ui.NewSignal(*value)
	ui.Watch(func() string { a.watchModel(); return *value }, func(text, _ string) { draft.Set(text) })
	return uimenu.BoundTextInput(draft).OnChange(func() { *value = draft.Peek(); a.modelChanged() })
}

func (a *App) textArea(value *string) *ui.TextAreaElement {
	draft := ui.NewSignal(*value)
	ui.Watch(func() string { a.watchModel(); return *value }, func(text, _ string) { draft.Set(text) })
	syncDraft := func() {
		if text := draft.Peek(); *value != text {
			*value = text
			a.modelChanged()
		}
	}
	// MyGo restores undo/redo snapshots through the value signal without
	// firing OnChange. Keep normal edits synchronous for other handlers.
	ui.Watch(draft.Get, func(_, _ string) { syncDraft() })
	return uimenu.BoundTextArea(draft).OnChange(syncDraft)
}

func glassTextInput(value *string) *ui.TextInputElement {
	return uimenu.TextInput(value)
}
