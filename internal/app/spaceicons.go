package app

import (
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The space icon picker follows Arc's as Cra (MIT) measured it: a 272-wide
// popover above the active space icon with emoji / symbol tabs and a
// remove button, a search field, and a six-column grid that opens on the
// current emoji's row, with a bar of categories below it.
// The symbol tab is Arc's 56 glyphs as their nearest Lucide ones.

const (
	// pickerW is the picker's width, as Arc's; pickerCell is the pitch of
	// its grids, six to a row beside the scroll bar.
	pickerW    = 272
	pickerCell = 32
)

// emojiEntry is one emoji of the picker and its name, which search matches.
type emojiEntry struct{ emoji, name string }

// emojiCategory is a run of the picker's emoji and the glyph of its button
// on the category bar.
type emojiCategory struct {
	id, label string
	icon      string // Lucide name
	first     int    // index of its first emoji in emojiAll
}

var (
	emojiAll        []emojiEntry
	emojiCategories []emojiCategory
)

func init() {
	icons := map[string][2]string{
		"smileys": {"face-slightly-smiling", "表情"}, "nature": {"sun", "自然"}, "food": {"coffee", "食物"},
		"activities": {"trophy", "活动"}, "travel": {"truck", "旅行"}, "objects": {"gift", "物品"},
		"symbols": {"heart", "符号"}, "flags": {"flag", "旗帜"},
	}
	for _, d := range emojiData {
		emojiCategories = append(emojiCategories, emojiCategory{id: d.id, icon: icons[d.id][0], label: icons[d.id][1], first: len(emojiAll)})
		for line := range strings.SplitSeq(d.lines, "\n") {
			if e, name, ok := strings.Cut(line, " "); ok {
				emojiAll = append(emojiAll, emojiEntry{e, name})
			}
		}
	}
}

// searchEmoji returns the emoji whose names hold every word of the query.
func searchEmoji(query string) []int {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	var out []int
	for i, e := range emojiAll {
		ok := true
		for _, w := range words {
			if !strings.Contains(e.name, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, i)
		}
	}
	return out
}

// emojiIndex is the place of the emoji in emojiAll, or -1.
func emojiIndex(emoji string) int {
	for i, e := range emojiAll {
		if e.emoji == emoji {
			return i
		}
	}
	return -1
}

// spaceGlyph draws a space's icon: its symbol, else its emoji, else the
// first letter of its name.
func spaceGlyph(emoji, symbol, name string, size float32, color s.Color) ui.Element {

	if svg := lucideIcons[symbol]; svg != nil {
		return ui.Icon(svg).Style(s.FontSize(size*0.92), s.TextColor(color))
	}
	if emoji != "" {
		return ui.Text(emoji).Style(s.FontSize(size), s.TextColor(color))
	}
	return ui.Text(monogram(vault.Title(name))).Style(s.FontSize(size*0.85), s.FontWeight(650), s.TextColor(color))
}

// iconPickerState remembers the search, tab and initial scroll until the popover mounts.
type iconPickerState struct {
	symbols bool
	query   string
	scroll  int
	open    *ui.Signal[bool]
}

func (f *spaceForm) setPickerOpen(open bool) {
	f.iconsOpen = open
	if f.picker.open != nil {
		f.picker.open.Set(open)
	}
}

// openIconPicker opens the picker on the tab of the form's icon, the
// current emoji's row at the top.
func (f *spaceForm) openIconPicker() {
	f.picker.symbols = f.symbol != ""
	f.picker.query = ""
	f.picker.scroll = -1
	if i := emojiIndex(f.icon); i >= 0 {
		f.picker.scroll = i
	}
	f.setPickerOpen(true)
}

// iconPicker is anchored above the space switcher, or below a new draft's icon.
func (a *App) iconPicker(f *spaceForm, anchor ui.Element) {
	c := ui.Current()
	fill, _, rim := spaceEditorSurface(f.theme, c.Theme().Dark)
	open := ui.NewSignal(f.iconsOpen)
	f.picker.open = open
	ui.OnCleanup(func() {
		if f.picker.open == open {
			f.picker.open = nil
		}
	})
	ui.Watch(open.Get, func(on, wasOpen bool) {
		if wasOpen && !on && f.iconsOpen {
			f.iconsOpen = false
			a.modelChanged()
			if f.id != "" {
				a.cancelSpaceForm()
			}
		}
	})
	choose := func(icon, symbol string) {
		f.icon, f.symbol = icon, symbol
		f.setPickerOpen(false)
		if f.id != "" {
			a.submitSpace()
		}
	}
	place := ui.Placement{Side: ui.SideBottom}
	if f.id != "" {
		place = ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 10}
	}
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Key("space-icons").OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) })
		a.observeModel(panel)
		panel.Style(s.Width(pickerW)).Style(s.Height(310)).Style(s.Padding(10, 10, 8, 10)).Style(s.Radius(18)).
			Style(ui.GradientFill(fill)).Style(s.BorderWidth(0.5), s.BorderColor(rim)).Style(s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: black.Alpha(0.20)})).
			Role(ui.RoleDialog).Label(i18n.T("选择空间图标"))
		tab := ui.NewSignal(f.picker.symbols)
		panel.Children(func() {
			a.pickerHeader(f, tab, choose)
			ui.DynamicOn(tab.Get, func(symbols bool) {
				if symbols {
					symbolGrid(f, choose, false)
				} else {
					emojiGrid(f, choose, func() { open.Set(false) }, false)
				}
			})
		})
		// The small pointer keeps the picker visually attached to the
		// space icon even when the window edge shifts the panel sideways.
		if f.id != "" {
			panel.Draw(func(p *ui.Painter, r ui.Rect) {
				x := min(r.X+r.W-22, max(r.X+22, anchor.Bounds().X+anchor.Bounds().W/2))
				var tail ui.Path
				tail.MoveTo(x-9, r.Y+r.H-1)
				tail.LineTo(x, r.Y+r.H+9)
				tail.LineTo(x+9, r.Y+r.H-1)
				p.FillPath(&tail, fill.To)
			})
		}
	}, place)
}

// pickerHeader is the Emoji / Icon tabs and the button removing the icon.
func (a *App) pickerHeader(f *spaceForm, symbols *ui.Signal[bool], choose func(string, string)) {
	phone := a.cfg.Phone
	padL, tabH, tabPadX, tabR, tabFS, rmSize := float32(22), float32(26), float32(8), float32(6), float32(13), float32(28)
	if phone {
		padL, tabH, tabPadX, tabR, tabFS, rmSize = 0, 40, 14, 10, 14, 44
	}
	ui.Row().Style(s.Padding(0, 0, 0, padL), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Row().Key("icon-tabs").Style(s.Gap(4)).
			Role(ui.RoleTabList).Label(i18n.T("图标类型")).Children(func() {
			for _, tab := range []struct {
				label   string
				symbols bool
			}{{i18n.T("表情符号"), false}, {i18n.T("图标集"), true}} {
				on := func() bool { return symbols.Get() == tab.symbols }
				b := ui.Box().Key("tab-"+tab.label).Style(s.Height(tabH), s.Padding(0, tabPadX, 0, tabPadX), s.Radius(tabR), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
					Focusable().Role(ui.RoleTab).Label(tab.label).AccessSelected(on)
				b.Style(s.Background(func() s.Color {
					if on() {
						return s.Palette.Text.Alpha(0.10)
					}
					return s.Transparent
				}))
				b.Children(func() {
					color := func() s.Color {
						if on() {
							return s.Palette.Text
						}
						return s.Palette.TextMuted
					}
					ui.Text(tab.label).Style(s.FontSize(tabFS), s.FontWeight(600), s.TextColor(color))
				})

				b.OnClick(func() {
					f.picker.symbols = tab.symbols
					symbols.Set(tab.symbols)
				})
			}
		})
		ui.Spacer()

		rmBtn := iconButton("remove-icon", lucideIcons["trash"], i18n.T("移除图标"), i18n.T("移除图标"), f.icon == "" && f.symbol == "").Style(s.Width(rmSize), s.Height(rmSize)).OnClick(func() {
			choose("", "")
		})
		if phone {
			rmBtn.Style(s.Radius(12))
		}
	})
}

// emojiGrid is the Emoji tab: the search field, the grid and the category
// bar.
func emojiGrid(f *spaceForm, choose func(string, string), close func(), phone bool) {
	p := &f.picker

	query := ui.NewSignal(p.query)
	field := uimenu.BoundTextInput(query).Placeholder(i18n.T("搜索表情符号"))
	if phone {
		field.Style(s.Height(46), s.Margin(4, 0, 0, 0), s.Padding(0, 12), s.FontSize(15), s.Radius(14), s.Background(s.Palette.Background.Alpha(.3)), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(.14))).Label(i18n.T("搜索表情"))
	} else {
		field.Style(s.Height(26), s.Margin(8, 0, 0, 0), s.Padding(2, 6), s.Radius(10), s.Background(s.Palette.Background.Alpha(.3)), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(.14))).Label(i18n.T("搜索表情")).Tooltip(i18n.T("按英文名称搜索表情")).AutoFocus()
	}
	all := make([]int, len(emojiAll))
	for i := range all {
		all[i] = i
	}
	matches := ui.NewMemoFunc(func() []int {
		q := query.Get()
		if strings.TrimSpace(q) == "" {
			return all
		}
		return searchEmoji(q)
	}, slices.Equal)
	selected := ui.NewSignal(-1)
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape && k.Mods == 0 {
			close()
			return true
		}
		return false
	})
	field.OnChange(func() { p.query = query.Peek(); selected.Set(-1) })
	ui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
		ui.Text(i18n.T("未能找到相关表情")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(24, 0), s.AlignSelf(s.Center))
	})
	cellSize, tileSize, tileRad, emojiFS := float32(pickerCell), float32(27.5), float32(5), float32(21)
	if phone {
		cellSize, tileSize, tileRad, emojiFS = 48, 42, 10, 26
	}
	grid := ui.GridView(matches.Get, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		e := emojiAll[i]
		on := e.emoji == f.icon && f.symbol == ""
		cell := ui.Box().Style(s.Grow(1), s.Height(cellSize), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			Role(ui.RoleButton).Label(e.emoji + " " + e.name).Tooltip(e.name)

		cell.Draw(func(pt *ui.Painter, r ui.Rect) {
			tile := ui.Rect{X: r.X + (r.W-tileSize)/2, Y: r.Y + (r.H-tileSize)/2, W: tileSize, H: tileSize}
			switch {
			case on:
				pt.Fill(tile, s.Palette.Text.Alpha(0.16), tileRad)
			case pt.Hovered():
				pt.Fill(tile, s.Palette.Text.Alpha(0.08), tileRad)
			}
		})
		cell.Children(func() { ui.Text(e.emoji).Style(s.FontSize(emojiFS)) })

		cell.OnClick(func() {
			choose(e.emoji, "")
		})
	}).CellSize(cellSize, cellSize).Select(selected).ItemLabel(func(i int) string { return emojiAll[i].name }).OnActivate(func(i int) { choose(emojiAll[i].emoji, "") })
	grid.Key("emoji-grid").Style(s.Grow(1), s.MinHeight(0), s.Margin(8, 0, 0, 0))
	field.OnShortcut(0, ui.KeyDown, func() {
		if items := matches.Get(); len(items) > 0 {
			selected.Set(items[0])
			grid.Focus()
			grid.ScrollTo(0, s.Start)
		}
	})
	if p.scroll >= 0 && strings.TrimSpace(p.query) == "" {
		grid.ScrollTo(p.scroll, s.Start)
	}
	p.scroll = -1

	ui.Box().Style(s.Height(1), s.Background(s.Palette.Text.Alpha(0.08)))
	ui.Row().Key("emoji-categories").Style(s.Justify(s.SpaceBetween)).Children(func() {

		for _, cat := range emojiCategories {
			b := ui.Box().Key("cat-"+cat.id).Style(s.Width(28), s.Height(26)).Style(s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
				Focusable().Role(ui.RoleButton).Label(i18n.T(cat.label)).Tooltip(i18n.T(cat.label))
			catIconFS := float32(14)
			if phone {
				b.Style(s.Width(0), s.Grow(1), s.Height(42), s.Radius(10))
				catIconFS = 18
			}
			b.Style(s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
			b.Children(func() { ui.Icon(lucideIcons[cat.icon]).Style(s.FontSize(catIconFS)) })
			b.OnClick(func() {
				p.query = ""
				query.Set("")
				selected.Set(-1)
				grid.ScrollTo(cat.first, s.Start)
			})
		}
	})
}

// symbolGrid is the symbol tab: Arc's 56 glyphs in a scrollable six-column grid.
func symbolGrid(f *spaceForm, choose func(string, string), phone bool) {
	ui.ScrollView().Key("symbol-scroll").Style(s.Grow(1), s.MinHeight(0), s.Margin(8, 0, 0, 0)).Children(func() {
		grid := ui.Box().Key("symbols").Style(s.Columns(s.Repeat(6, s.Fr(1))), s.Gap(8), s.AlignSelf(s.Center)).Label(i18n.T("图标列表")).FocusGroup(ui.Horizontal)
		cellW, cellH, tileRad, iconFS := float32(pickerCell), float32(pickerCell), float32(5), float32(15)
		if phone {
			grid.Style(s.Width(s.Fill), s.Gap(6), s.Padding(4, 0))
			cellH, tileRad, iconFS = 48, 10, 21
		}
		grid.Children(func() {

			for _, name := range spaceSymbols {
				on := name == f.symbol
				b := ui.Box().Key("symbol:"+name).Style(s.Width(cellW), s.Height(cellH)).Style(s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
					Focusable().Role(ui.RoleButton).Label(i18n.T("图标 ") + name).Tooltip(name).Checked(on)
				if phone {
					b.Style(s.Width(s.Fill))
				}

				b.Draw(func(p *ui.Painter, r ui.Rect) {
					inset := float32(1)
					if phone {
						inset = 2
					}
					tile := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - inset*2, H: r.H - inset*2}
					switch {
					case on:
						p.Fill(tile, s.Palette.Text.Alpha(0.16), tileRad)
					case p.Hovered():
						p.Fill(tile, s.Palette.Text.Alpha(0.1), tileRad)
					}
				})
				b.Children(func() { ui.Icon(lucideIcons[name]).Style(s.FontSize(iconFS), s.TextColor(s.Palette.Text)) })

				b.OnClick(func() {
					choose("", name)
				})
			}
		})
	})
}

// emojiAliases are GitHub's shortcodes for emoji people type most, beside
// the names of the catalog.
var emojiAliases = []editor.EmojiItem{
	{Emoji: "😄", Name: "smile"}, {Emoji: "😂", Name: "joy"}, {Emoji: "😆", Name: "laughing"}, {Emoji: "😉", Name: "wink"},
	{Emoji: "😢", Name: "cry"}, {Emoji: "😭", Name: "sob"}, {Emoji: "🤔", Name: "thinking"}, {Emoji: "👍", Name: "+1"},
	{Emoji: "👎", Name: "-1"}, {Emoji: "👌", Name: "ok_hand"}, {Emoji: "👏", Name: "clap"}, {Emoji: "🙏", Name: "pray"},
	{Emoji: "❤️", Name: "heart"}, {Emoji: "🎉", Name: "tada"}, {Emoji: "🔥", Name: "fire"}, {Emoji: "🚀", Name: "rocket"},
	{Emoji: "👀", Name: "eyes"}, {Emoji: "⭐", Name: "star"}, {Emoji: "✅", Name: "white_check_mark"}, {Emoji: "❌", Name: "x"},
	{Emoji: "⚠️", Name: "warning"}, {Emoji: "💡", Name: "bulb"}, {Emoji: "📌", Name: "pushpin"}, {Emoji: "📝", Name: "memo"},
}

// shortcode is the :shortcode: of a catalog name: lower case, words joined
// by underscores, punctuation dropped.
func shortcode(name string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r == ' ' || r == '-':
			out.WriteByte('_')
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_':
			out.WriteRune(r)
		}
	}
	return out.String()
}

// suggestEmoji lists the emoji for a :shortcode: being typed: GitHub's
// common ones and the catalog's names, those starting with what is typed
// before those holding it, at most eight.
func suggestEmoji(typed string) []editor.EmojiItem {
	typed = strings.ToLower(typed)
	var first, then []editor.EmojiItem
	seen := map[string]bool{}
	add := func(it editor.EmojiItem) {
		if seen[it.Name] {
			return
		}
		switch {
		case strings.HasPrefix(it.Name, typed):
			seen[it.Name] = true
			first = append(first, it)
		case strings.Contains(it.Name, typed):
			seen[it.Name] = true
			then = append(then, it)
		}
	}
	for _, it := range emojiAliases {
		add(it)
	}
	for _, e := range emojiAll {
		add(editor.EmojiItem{Emoji: e.emoji, Name: shortcode(e.name)})
	}
	out := append(first, then...)
	return out[:min(len(out), 8)]
}
