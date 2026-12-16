package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fontSlot int

const (
	fontSlotUI fontSlot = iota
	fontSlotBody
	fontSlotBodyLatin
	fontSlotCode
)

type fontChoice struct {
	family, label, preset string
	imported, monospaced  bool
	isPreset              bool
}

func (c fontChoice) key() string {
	if c.isPreset {
		return "preset:" + c.preset
	}
	return "font:" + strings.ToLower(c.family)
}

func fontMatches(name, query string) bool {
	search := strings.ToLower(name)
	// Native Windows catalogs expose English names. Common Chinese family
	// aliases keep familiar searches useful without inventing installed fonts.
	for _, alias := range []struct{ latin, chinese string }{
		{"microsoft yahei", "微软雅黑"}, {"simsun", "宋体"}, {"simhei", "黑体"},
		{"kaiti", "楷体"}, {"fangsong", "仿宋"}, {"pingfang", "苹方"},
		{"source han sans", "思源黑体"}, {"source han serif", "思源宋体"},
		{"noto sans cjk", "思源黑体"}, {"noto serif cjk", "思源宋体"},
	} {
		if strings.Contains(search, alias.latin) {
			search += " " + alias.chinese
		}
	}
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(search, word) {
			return false
		}
	}
	return true
}

func (a *App) fontChoices(query string, slot fontSlot) []fontChoice {
	var out []fontChoice
	switch slot {
	case fontSlotUI:
		if label := i18n.T("系统"); fontMatches(label+" system system-ui default", query) {
			out = append(out, fontChoice{label: label, isPreset: true})
		}
	case fontSlotBodyLatin:
		if label := i18n.T("跟随正文字体"); fontMatches(label+" follow body latin english default", query) {
			out = append(out, fontChoice{label: label, isPreset: true})
		}
	case fontSlotCode:
		if label := i18n.T("默认等宽"); fontMatches(label+" monospace", query) {
			out = append(out, fontChoice{label: label, isPreset: true, monospaced: true})
		}
	default:
		labels := []string{"系统", "衬线", "楷体", "等宽"}
		for i, preset := range prefs.Fonts {
			if label := i18n.T(labels[i]); fontMatches(label+" "+preset, query) {
				out = append(out, fontChoice{label: label, preset: preset, isPreset: true, monospaced: preset == "mono"})
			}
		}
	}
	var imported, system []fontChoice
	seen := map[string]int{}
	for _, asset := range a.fonts.assets {
		for _, face := range asset.Faces {
			key := strings.ToLower(face.Family)
			if at, ok := seen[key]; ok {
				imported[at].monospaced = imported[at].monospaced || face.Monospaced
				continue
			}
			seen[key] = len(imported)
			imported = append(imported, fontChoice{family: face.Family, label: face.Family, imported: true, monospaced: face.Monospaced})
		}
	}
	for _, font := range a.fonts.families {
		if font.Registered || strings.TrimSpace(font.Name) == "" {
			continue
		}
		key := strings.ToLower(font.Name)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = -1
		system = append(system, fontChoice{family: font.Name, label: font.Name, monospaced: font.Monospaced})
	}
	less := func(a, b fontChoice) int { return strings.Compare(strings.ToLower(a.label), strings.ToLower(b.label)) }
	slices.SortFunc(imported, less)
	slices.SortFunc(system, less)
	for _, choices := range [][]fontChoice{imported, system} {
		for _, choice := range choices {
			if fontMatches(choice.label, query) {
				out = append(out, choice)
			}
		}
	}
	return out
}

func (a *App) fontChoiceLabel(slot fontSlot) string {
	switch slot {
	case fontSlotUI:
		if a.prefs.UIFontFamily != "" {
			return a.prefs.UIFontFamily
		}
		return i18n.T("系统")
	case fontSlotBodyLatin:
		if a.prefs.LatinFontFamily != "" {
			return a.prefs.LatinFontFamily
		}
		return i18n.T("跟随正文字体")
	case fontSlotCode:
		if a.prefs.CodeFontFamily != "" {
			return a.prefs.CodeFontFamily
		}
		return i18n.T("默认等宽")
	default:
		if a.prefs.FontFamily != "" {
			return a.prefs.FontFamily
		}
		for _, choice := range a.fontChoices("", fontSlotBody) {
			if choice.isPreset && choice.preset == a.prefs.Font {
				return choice.label
			}
		}
		return i18n.T("系统")
	}
}

func (a *App) applyFontChoice(choice fontChoice, slot fontSlot) {
	switch slot {
	case fontSlotUI:
		a.prefs.UIFontFamily = choice.family
	case fontSlotBodyLatin:
		a.prefs.LatinFontFamily = choice.family
	case fontSlotCode:
		a.prefs.CodeFontFamily = choice.family
	default:
		a.prefs.FontFamily = choice.family
		if choice.isPreset {
			a.prefs.Font = choice.preset
		}
	}
	a.savePrefs()
}

func (a *App) settingsFontPicker(pal settingsLook, slot fontSlot) {
	label, note, aria, key := i18n.T("正文字体"), "", i18n.T("选择正文字体"), "body-font"
	switch slot {
	case fontSlotUI:
		label, aria, key = i18n.T("界面字体"), i18n.T("选择界面字体"), "ui-font"
	case fontSlotBodyLatin:
		label = i18n.T("正文英文字体")
		note = i18n.T("优先用于正文中的英文与数字；默认跟随正文字体。")
		aria = i18n.T("选择正文英文字体")
		key = "body-latin-font"
	case fontSlotCode:
		label, aria, key = i18n.T("源码与代码字体"), i18n.T("选择源码与代码字体"), "code-font"
	}
	ui.Row().Key(key).Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		if note == "" {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text), style.Grow(1), style.MinWidth(0))
		} else {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
				ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
				ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
			})
		}
		open := ui.NewSignal(false)
		button := settingsBtn(pal, "picker", "", sbtnSecondary, false).Label(aria).
			Style(style.MaxWidth(240), style.MinWidth(112), style.MinHeight(32))
		button.Children(func() {
			ui.Text(a.fontChoiceLabel(slot)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.btnText), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			ui.Icon(iconChevronDown).Style(style.FontSize(13), style.TextColor(pal.muted), style.NoShrink(true))
		})
		button.OnClick(func() {
			a.ensureFontCatalog()
			open.Set(!open.Peek())
		})
		ui.PopoverBase(button, open, func(panel ui.Element) {
			t := ui.Current().Theme()
			pg := a.pageStyle(t.Dark)
			look := editor.GlassMenuLookOf(t, pg)
			editor.StyleGlassMenuPanel(panel, t, pg).Key("font-picker").Style(style.Width(300), style.MaxWidth(ui.Current().Size().Peek().Width-24), style.Overflow(style.Clip))
			query, selected := ui.NewSignal(""), ui.NewSignal(0)
			choices := ui.NewMemoFunc(func() []fontChoice { a.watchModel(); return a.fontChoices(query.Get(), slot) }, slices.Equal)
			var list *ui.ListElement[fontChoice, string]
			input := uimenu.BoundTextInput(query).Placeholder(i18n.T("搜索字体…"))
			input.AutoFocus()
			input.Label(i18n.T("搜索字体"))
			input.Style(style.Height(30), style.FontSize(12.5), style.Padding(0, 10), style.Radius(editor.GlassMenuRowRadius), style.TextColor(look.Text),
				style.Background(look.Text.Alpha(0.05)), style.BorderWidth(1), style.BorderColor(look.Text.Alpha(0.10)))
			input.OnChange(func() {
				selected.Set(0)
				if list != nil {
					list.ScrollTo(0, style.Start)
				}
			})
			input.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 || (k.Key != ui.KeyDown && k.Key != ui.KeyUp) {
					return false
				}
				items := choices.Peek()
				if len(items) > 0 {
					delta := 1
					if k.Key == ui.KeyUp {
						delta = -1
					}
					at := (selected.Peek() + delta + len(items)) % len(items)
					selected.Set(at)
					list.ScrollTo(at, style.Center)
				}
				return true
			})
			pick := func(choice fontChoice) { open.Set(false); a.applyFontChoice(choice, slot) }
			input.OnSubmit(func() {
				if items := choices.Peek(); len(items) > 0 {
					pick(items[max(0, min(selected.Peek(), len(items)-1))])
				}
			})
			ui.Show(func() bool { a.watchModel(); return a.fonts.loading }, func() {
				ui.Text(i18n.T("正在读取系统字体…")).Style(style.FontSize(12), style.TextColor(look.Muted), style.Padding(6, 10))
			})
			ui.Show(func() bool { return len(choices.Get()) == 0 }, func() {
				ui.Text(i18n.T("未找到匹配的字体")).Style(style.FontSize(12.5), style.TextColor(look.Muted), style.Padding(16, 10))
			})
			list = ui.List(choices.Get, fontChoice.key, func(choice fontChoice, row ui.ListRow) {
				active := func() bool { return selected.Get() == row.Index() }
				item := ui.ButtonBase().Label(i18n.T("字体：")+choice.label).KeepFocus().Style(style.Direction(style.Horizontal), style.Align(style.Center),
					style.Gap(8), style.Height(editor.GlassMenuRowHeight), style.Padding(0, 10), style.Radius(editor.GlassMenuRowRadius), style.Cursor(style.CursorPointer),
					style.TextColor(look.Text), style.Hover(style.Background(look.Highlight), style.TextColor(look.OnHighlight)),
					style.When(active, style.Background(look.Highlight), style.TextColor(look.OnHighlight)))
				item.Children(func() {
					ui.Text(choice.label).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					if choice.imported {
						ui.Text(i18n.T("已导入")).Style(style.FontSize(10.5), style.NoShrink(true))
					} else if choice.monospaced && !choice.isPreset {
						ui.Text(i18n.T("等宽")).Style(style.FontSize(10.5), style.NoShrink(true))
					}
					var current string
					switch slot {
					case fontSlotUI:
						current = a.prefs.UIFontFamily
					case fontSlotBodyLatin:
						current = a.prefs.LatinFontFamily
					case fontSlotCode:
						current = a.prefs.CodeFontFamily
					default:
						current = a.prefs.FontFamily
					}
					checked := current != "" && current == choice.family || current == "" && choice.isPreset && (slot != fontSlotBody || choice.preset == a.prefs.Font)
					if checked {
						ui.Icon(iconCheck).Style(style.FontSize(13), style.NoShrink(true))
					}
				})
				item.OnClick(func() { pick(choice) })
			}).RowHeight(editor.GlassMenuRowHeight).Overscan(3)
			list.Key("font-results").Style(style.Height(func() float32 { return min(240, float32(len(choices.Get()))*editor.GlassMenuRowHeight) }), style.Width(style.Fill))
		})
	})
}

func (a *App) settingsImportedFonts(pal settingsLook) {
	ui.Column().Key("imported-fonts").Style(style.Padding(12, 0), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(i18n.T("本地字体")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
				ui.Text(i18n.T("导入 TTF、OTF 或字体集合，选用后立即生效。")).Style(style.FontSize(12), style.TextColor(pal.muted), style.LineHeight(1.4))
			})
			ui.DynamicOn(func() bool { a.watchModel(); return a.fonts.importing }, func(busy bool) {
				label := i18n.T("导入字体…")
				if busy {
					label = i18n.T("正在导入…")
				}
				settingsBtn(pal, "import", label, sbtnSecondary, busy).OnClick(a.chooseFontFiles)
			})
		})
		ui.DynamicOn(func() uint64 { a.watchModel(); return a.fonts.revision }, func(uint64) {
			for _, asset := range a.fonts.assets {
				label := strings.Join(asset.Families(), " / ")
				if len(asset.Faces) == 1 && asset.Faces[0].Style != "" {
					label += " · " + asset.Faces[0].Style
				}
				ui.Row().Key(asset.ID).Style(style.Padding(6, 10), style.Gap(10), style.Align(style.Center), style.Radius(8), style.Background(pal.wellBg)).Children(func() {
					ui.Text(label).Style(style.FontSize(12.5), style.TextColor(pal.text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					settingsBtn(pal, "remove", i18n.T("移除"), sbtnGhost, false).Label(fmt.Sprintf(i18n.T("移除字体：%s"), label)).
						Tooltip(i18n.T("字体将从 ArcMD 字体库移除，重新启动后完整卸载。")).OnClick(func() { a.removeFontAsset(asset.ID) })
				})
			}
		})
	})
}
