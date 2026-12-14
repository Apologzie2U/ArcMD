package app

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var phoneBtnColors = &ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}, Colors: true}
var phoneBtnScale = &ui.Transition{Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Pose: true}

// Keep 48 DIP targets even for the small symbols in the bottom bar.
func phoneButton(el ui.Element, key, label string, run func()) ui.Element {
	return el.Key(key).Role(ui.RoleButton).Label(label).Focusable().OnClick(run).
		Style(s.MinHeight(48), s.Align(s.Center), s.Radius(14), s.Cursor(s.CursorPointer),
			ui.Animate(phoneBtnColors),
			s.Hover(s.Background(s.Palette.Text.Alpha(.065))), s.Pressed(s.Background(s.Palette.Text.Alpha(.12))),
			s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Accent)))
}

func phoneRipple(el ui.Element, pressScale, reduceMotion bool) ui.Element {
	el.Style(s.Overflow(s.Clip))
	mobile.Ink(el)
	if pressScale && !reduceMotion {
		el.Style(ui.Animate(phoneBtnScale), s.Pressed(s.Scale(.96)))
	}
	return el
}

func phoneIcon(key, label string, icon *ui.SVG, run func()) ui.Element {
	el := phoneButton(ui.Box(), "phone-"+key, i18n.T(label), run).
		Style(s.Width(48), s.Height(48), s.NoShrink(true), s.Radius(24), s.Justify(s.Center))
	phoneRipple(el, true, ui.Untrack(ui.Current().Preferences).ReduceMotion)
	return el.Children(func() { ui.Icon(icon).Style(s.FontSize(21), s.TextColor(s.Palette.Text)) })
}

func phoneTitle(label string, size float32) {
	ui.Text(label).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
}

func phoneCaption(label string) {
	ui.Text(label).Style(s.FontSize(13), s.FontWeight(550), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
}

func (p *phoneUI) dockTheme() *ui.Theme {
	return p.spaceBarTheme(p.chrome.Get())
}

func (p *phoneUI) homeBar() {
	ui.Themed(p.dockTheme).
		Key("phone-dock").Style(s.Background(s.Transparent), s.Padding(6, 16, 8, 16), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Height(50), s.Align(s.Center), s.Background(func() s.Color { return phoneField(p.dockTheme()) }), s.Radius(25)).Children(func() {
			sb := phoneButton(ui.Row(), "phone-search", i18n.T("搜索文档"), func() { p.present("search") }).
				Style(s.Grow(1), s.MinWidth(0), s.Height(50), s.Radius(25), s.Gap(10), s.Padding(0, 18))
			phoneRipple(sb, false, p.reduceMotion)
			sb.Children(func() {
				ui.Icon(iconSearch).Style(s.FontSize(19), s.TextColor(s.Palette.TextMuted))
				ui.Text(i18n.T("搜索文档")).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Box().Style(s.Height(19), s.Width(1), s.Background(s.Palette.Text.Alpha(.15)))
			phoneIcon("recent", "继续写作", iconLayers, func() { p.recent.Set(true) }).Style(s.Margin(0, 4, 0, 0))
		})
		ui.Row().Style(s.Align(s.Center), s.Height(54)).Children(func() {
			lib := phoneButton(ui.Box(), "phone-library", i18n.T("资料库"), func() { p.openLibrary(p.library.page) }).
				Style(s.Width(48), s.Height(48), s.NoShrink(true), s.Justify(s.Center))
			phoneRipple(lib, true, p.reduceMotion)
			lib.Children(func() {
				glyph := ui.Box().Style(s.Width(30), s.Height(30), s.Scale(1.38))
				ui.Watch(func() bool { return p.dockTheme().Dark }, func(_, _ bool) { glyph.Repaint() })
				glyph.Draw(func(pt *ui.Painter, r ui.Rect) { libraryGlyph(pt, r, p.dockTheme().Dark) })
			})
			p.spaceBar()
			phoneIcon("new", "新建文档", iconPlus, func() { p.createDocument("") }).OnLongPress(func() { p.hapticMedium(); p.present("create") }).
				Style(s.Background(s.Palette.Text.Alpha(.09)))
		})
	})
}

func (p *phoneUI) spacePage(sp *space.Space) {
	type state struct {
		sidebar uint64
		dark    bool
		width   float32
	}
	c := ui.Current()
	modelView(p.App, func() state { return state{p.sidebarRevision, p.docTheme.Dark, c.Size().Get().Width} }, func() {
		ui.Row().Style(s.Height(78), s.Align(s.Center), s.Padding(0, 14, 0, 21), s.NoShrink(true)).Children(func() {
			phoneButton(ui.Row(), "phone-title:"+sp.ID, i18n.T("空间"), func() { p.present("spaces") }).
				Style(s.Grow(1), s.MinWidth(0), s.Gap(7), s.Padding(0, 4)).Children(func() {
				phoneTitle(sp.Name, 25)
				ui.Icon(iconChevronDown).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
			phoneIcon("daily:"+sp.ID, "今日笔记", iconCalendar, func() {
				p.openDaily()
				if rel, ok := p.dailyNotePath(sp, today()); ok && p.doc != nil && p.doc.space == sp && p.doc.rel == rel {
					p.writing.Set(true)
				}
			})
			phoneIcon("palette:"+sp.ID, "空间主题", iconPalette, p.editTheme)
			phoneIcon("more:"+sp.ID, "空间菜单", iconEllipsis, func() { p.present("menu") })
		})
	})
	// Preserve the scroll position of each Space while the contents change.
	ui.ScrollView().Key("phone-space:"+sp.ID).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(0, 14, 22, 14)).Children(func() {
		modelView(p.App, func() state { return state{p.sidebarRevision, p.docTheme.Dark, c.Size().Get().Width} }, func() {
			look := lookOf(space.ThemeOf(sp), p.docTheme.Dark)
			t := spaceTheme(p.docTheme, look)
			tree, err := p.treeOf(sp)
			if err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger))
				p.button("phone-retry", i18n.T("重新载入"), sbtnSecondary, false).OnClick(p.refreshTree)
				return
			}
			p.favoriteTiles(sp, t)
			if len(tree) == 0 {
				ui.Column().Style(s.Align(s.Center), s.Padding(54, 12), s.Gap(12)).Children(func() {
					ui.Image(homeBeaverBitmap()).Style(s.Width(76), s.Height(64))
					phoneTitle(i18n.T("这里还没有文档"), 17)
					p.button("phone-first", i18n.T("新建文档"), sbtnPrimary, false).Style(s.Height(48)).OnClick(func() { p.createDocument("") })
				})
			}
		})
		items := func() []phoneFileItem {
			p.watchModel()
			rows := p.listedNodes(sp)
			out := make([]phoneFileItem, 0, len(rows))
			pinned := ""
			for _, n := range rows {
				div := false
				if sp.IsPinned(n.Path) {
					pinned = n.Path
				} else if pinned != "" && !strings.HasPrefix(n.Path, pinned+"/") {
					div = true
					pinned = ""
				}
				out = append(out, phoneFileItem{path: n.Path, dir: n.Dir, childCount: len(n.Children), dividerAbove: div})
			}
			return out
		}
		ui.For(items, func(it phoneFileItem) string { return it.path }, func(it phoneFileItem) {
			p.fileRow(sp, it)
		})
	})
}

type phoneFileItem struct {
	path         string
	dir          bool
	childCount   int
	dividerAbove bool
}

func (it phoneFileItem) title() string {
	if it.dir {
		return path.Base(it.path)
	}
	return vault.Title(it.path)
}

func (p *phoneUI) favoriteTiles(sp *space.Space, t *ui.Theme) {
	favs := p.state.Favorites
	if len(favs) == 0 {
		return
	}
	cols := min(4, max(2, int((min(float32(740), ui.Current().Size().Peek().Width)-30)/84)))
	ui.Column().Style(s.Padding(2, 6, 16, 6), s.Gap(8), s.NoShrink(true)).Children(func() {
		for i := 0; i < len(favs); i += cols {
			ui.Row().Style(s.Gap(8)).Children(func() {
				for _, f := range favs[i:min(i+cols, len(favs))] {
					at := place{f.Space, f.Path}
					title := vault.Title(f.Path)
					selected := p.doc != nil && p.doc.rel == f.Path && p.doc.space.ID == f.Space && p.state.ActiveSpace() == sp
					tile := phoneButton(ui.Column(), "phone-star:"+sp.ID+"/"+f.Space+"/"+f.Path, title, func() { p.showDocument(at) }).
						Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(72), s.Justify(s.Center), s.Gap(6), s.Radius(16), s.Padding(0, 8), s.Background(favoriteFill(t, selected, false))).
						OnLongPress(func() { p.hapticMedium(); p.actions(at) })
					phoneRipple(tile, true, p.reduceMotion)
					tile.Children(func() {
						fileIconWithInk(f.Path, title, 23, s.Palette.Text.Alpha(.66))
						ui.Text(docName(title)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true), s.MaxWidth(s.Percent(100)))
					})
				}
				if i > 0 {
					for j := len(favs) - i; j < cols; j++ {
						ui.Box().Style(s.Width(0), s.Grow(1))
					}
				}
			})
		}
	})
}

func (p *phoneUI) fileRow(sp *space.Space, it phoneFileItem) {
	at := place{sp.ID, it.path}
	title := it.title()
	depth := min(4, strings.Count(it.path, "/"))
	key := sp.ID + "/" + it.path
	wrap := ui.Column().Style(s.NoShrink(true))
	if !p.reduceMotion && depth > 0 {
		wrap.Style(
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
			s.Enter(s.Opacity(0), s.Y(-4)),
		)
	}
	wrap.Children(func() {
		if it.dividerAbove {
			ui.Box().Style(s.Height(1), s.NoShrink(true), s.Margin(9, 14), s.Background(s.Palette.Text.Alpha(.12)))
		}
		line := ui.Row().Style(s.Height(56), s.NoShrink(true), s.Radius(15), s.Align(s.Center),
			s.Background(func() s.Color {
				p.watchModel()
				if !it.dir && sp.LastOpen == it.path {
					return s.Palette.Text.Alpha(.062)
				}
				return s.Transparent
			}))
		line.Children(func() {
			row := phoneButton(ui.Row(), "phone-file:"+key, title, func() {
				if it.dir {
					p.toggleFolder(it.path)
				} else {
					p.showDocument(at)
				}
			}).Style(s.Grow(1), s.MinWidth(0), s.Height(56), s.Gap(12), s.Padding(0, 6, 0, float32(14+19*depth)))
			if it.dir {
				row.Expanded(func() bool { p.watchModel(); return sp.IsExpanded(it.path) }).OnLongPress(func() { p.hapticMedium(); p.actions(at) })
			} else {
				row.OnLongPress(func() { p.hapticMedium(); p.actions(at) })
			}
			phoneRipple(row, false, p.reduceMotion)
			row.Children(func() {
				if it.dir {
					look := lookOf(space.ThemeOf(sp), p.docTheme.Dark)
					ui.Box().Style(s.Width(21), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						folderGlyph(look, sp.IsExpanded(it.path), false, func() bool { p.watchModel(); return sp.IsExpanded(it.path) }).Style(s.Scale(1.25))
					})
				} else {
					fileIconWithInk(it.path, title, 21, s.Palette.Text.Alpha(.66))
				}
				ui.Text(docName(title)).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(16.5), s.FontWeight(500), s.SingleLine(true), s.TextColor(s.Palette.Text))
				ui.Spacer()
				ui.Show(func() bool { p.watchModel(); return sp.IsPinned(it.path) }, func() {
					ui.Icon(iconPin).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				})
				if it.dir {
					phoneCaption(fmt.Sprint(it.childCount))
					chev := ui.Icon(iconChevronRight).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted),
						s.Rotate(func() float32 {
							p.watchModel()
							if sp.IsExpanded(it.path) {
								return 90
							}
							return 0
						}))
					if !p.reduceMotion {
						chev.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Pose: true}))
					}
				}
			})
			if it.dir {
				phoneIcon("add:"+key, "在其中新建文档", iconPlus, func() { p.createDocument(it.path) }).Style(s.Opacity(.58))
			} else {
				phoneIcon("actions:"+key, "文档操作", iconEllipsis, func() { p.actions(at) }).Style(s.Opacity(.50))
			}
		})
	})
}
