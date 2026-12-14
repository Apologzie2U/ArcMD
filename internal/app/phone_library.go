package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// The same Library pages and last selection as the desktop rail, with the
// tabs at thumb height and a full-width content area.
func (p *phoneUI) libraryView() {
	ui.Shortcut(0, ui.KeyBack, p.closeLibrary)
	ui.Shortcut(0, ui.KeyEscape, p.closeLibrary)
	ui.Row().Style(s.Height(74), s.Padding(0, 14, 0, 24), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		phoneTitle(i18n.T("资料库"), 25)
		ui.Spacer()
		ui.Show(func() bool { p.watchModel(); return p.library.page == libSpaces }, func() {
			phoneIcon("library-add", "新建空间", iconPlus, func() { p.present("space") }).Style(s.Margin(0, 6, 0, 0))
		})
		phoneIcon("exit-library", "关闭资料库", iconX, p.closeLibrary).Style(s.Background(s.Palette.Text.Alpha(.075)))
	})
	// Browsing the library is independent of opening a space. Keep the
	// visible space when visiting another tab, even after rotating.
	page := ui.NewSignal(p.activeIndex())
	tab := ui.NewSignal(int(p.library.page))
	ui.Watch(tab.Get, func(next, prev int) {
		if to := libraryPages[next].page; p.library.open && p.library.page != to {
			if prev != next {
				p.hapticSelection()
			}
			p.openLibrary(to)
		}
	})
	panel := ui.Column().Role(ui.RoleTabPanel).Key("phone-library-content").
		Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip))
	panel.Children(func() {
		modelView(p.App, func() libraryPage { return p.library.page }, func() {
			if p.library.page == libSpaces {
				p.librarySpaces(page)
				return
			}
			body := ui.Column().Key(fmt.Sprint("phone-library:", p.library.page)).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 12))
			p.enter(body)
			body.Children(func() {
				switch p.library.page {
				case libCards:
					p.libraryCards()
				case libPlugins:
					p.libraryPlugins()
				case libTrash:
					p.libraryTrash()
				}
			})
		})
	})
	p.libraryTabs(tab)
}

// The tab strip stays mounted through page changes. TabsBase owns tap,
// keyboard navigation and focus. A horizontal drag previews its destination
// without loading the plugin catalog or other pages on the way past.
func (p *phoneUI) libraryTabs(selected *ui.Signal[int]) {
	c := ui.Current()
	n := len(libraryPages)
	preview := ui.NewSignal[float32](-1)
	position := func() float32 {
		if x := preview.Get(); x >= 0 {
			return x
		}
		return float32(selected.Get())
	}
	curH := func() float32 {
		if c.SafeArea().Get().Bottom > 120 {
			return 48
		}
		return 60
	}
	slide := &ui.Transition{Animation: ui.Animation{Duration: 155 * time.Millisecond, Ease: ui.EaseOut}, Pose: true}
	ui.Themed(p.dockTheme).Key("phone-library-bar").Style(
		s.Dynamic(func() s.Attr {
			if c.SafeArea().Get().Bottom > 120 {
				return s.Margin(4, 14, 4, 14)
			}
			return s.Margin(8, 14, 10, 14)
		}),
		s.Padding(4), s.Radius(26),
		s.NoShrink(true), s.Background(func() s.Color { return librarySearch(p.dockTheme()) })).Children(func() {
		tabs := ui.TabsBase(selected)
		bar := tabs.List.Key("phone-library-tabs").Label(i18n.T("资料库")).Style(s.Direction(s.Horizontal), s.Height(curH), s.NoShrink(true))
		var pressed bool
		var start float32
		bar.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				pressed, start = ev.Button == 0, ev.X
			case ui.PointerMove:
				if !pressed || (preview.Peek() < 0 && abs32(ev.X-start) < swipeDecide) {
					return
				}
				w := max(1, bar.Bounds().W)
				preview.Set(min(float32(n-1), max(0, ev.X*float32(n)/w-.5)))
			case ui.PointerRelease, ui.PointerCancel:
				pressed = false
				if ev.Kind == ui.PointerRelease && preview.Peek() >= 0 && ev.Y >= 0 && ev.Y <= curH() && ev.X >= 0 && ev.X < bar.Bounds().W {
					selected.Set(min(n-1, int(ev.X*float32(n)/bar.Bounds().W)))
				}
				preview.Set(-1)
			}
		})
		bar.Children(func() {
			ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Height(curH),
				s.Width(s.Percent(100/float32(n))), s.Radius(22), s.Background(func() s.Color { return glass(p.dockTheme()) }),
				s.Dynamic(func() s.Attr {
					var motion *ui.Transition
					if preview.Get() < 0 && !ui.Current().Preferences().ReduceMotion {
						motion = slide
					}
					return s.Of(s.TranslatePercent(position()*100, 0), ui.Animate(motion))
				}))
			for i, pg := range libraryPages {
				label := i18n.T(pg.title)
				caption := label
				if pg.page == libTrash && i18n.English() {
					caption = "Trash" // Keep the full name for screen readers.
				}
				active := func() bool { return selected.Get() == i }
				tabs.Tab().Key(fmt.Sprint("phone-library-tab:", i)).Label(label).AccessSelected(active).
					Style(s.Direction(s.Vertical), s.Height(curH), s.Grow(1), s.Width(0), s.MinWidth(0),
						s.Align(s.Center), s.Justify(s.Center), s.Gap(3), s.Radius(22), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.Text.Alpha(.045))), s.Pressed(s.Background(s.Palette.Text.Alpha(.09))),
						s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))).Children(func() {
					ink := func() s.Color { return s.Palette.Text.Alpha(1 - .38*min(1, abs32(position()-float32(i)))) }
					ui.Icon(pg.icon).Style(s.FontSize(20), s.TextColor(ink))
					ui.Text(caption).Style(s.FontSize(11.5), s.FontWeight(550), s.TextColor(ink), s.SingleLine(true), s.MaxWidth(s.Percent(100)))
				})
			}
		})
	})
}

// One horizontal page per space. The header and its theme control stay
// visible while the documents in that space scroll independently.
func (p *phoneUI) librarySpaces(page *ui.Signal[int]) {
	spaces := p.state.Spaces
	count := len(spaces)
	if count == 0 {
		return
	}
	step := func(by int) { page.Set(max(0, min(count-1, page.Peek()+by))) }
	ui.Shortcut(ui.Alt, ui.KeyLeft, func() { step(-1) })
	ui.Shortcut(ui.Alt, ui.KeyRight, func() { step(1) })
	mobile.PageView(page, count, func(i int) {
		off := func() bool { return page.Get() != i }
		ui.Column().Key("overview-page:"+spaces[i].ID).AccessHidden(off).IgnoreInput(off).
			Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 6, 10, 6)).Children(func() {
			p.librarySpaceCard(spaces[i])
		})
	}).Key("phone-library-spaces").Style(s.Margin(0, 22), s.MinHeight(0), s.Overflow(s.Visible))
	if count < 2 {
		return
	}
	ui.Row().Style(s.Height(48), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Gap(10)).Children(func() {
		phoneIcon("library-prev", "上一个空间", iconChevronLeft, func() { step(-1) }).Disabled(func() bool { return page.Get() == 0 })
		if count <= 9 {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				for i := range count {
					on := func() bool { return page.Get() == i }
					dot := ui.Box().Key(fmt.Sprintf("dot-%d", i)).Style(s.Width(func() float32 {
						if on() {
							return 18
						}
						return 6
					}), s.Height(6), s.Radius(3),
						s.Background(func() s.Color {
							if on() {
								return s.Palette.Text.Alpha(.85)
							}
							return s.Palette.Text.Alpha(.24)
						}))
					if !p.reduceMotion {
						dot.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Width: true, Colors: true}))
					}
				}
			})
		} else {
			ui.Text(func() string { return fmt.Sprintf("%d / %d", page.Get()+1, count) }).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		}
		phoneIcon("library-next", "下一个空间", iconChevronRight, func() { step(1) }).Disabled(func() bool { return page.Get() == count-1 })
	})
}

func (p *phoneUI) librarySpaceCard(sp *space.Space) {
	look := lookOf(space.ThemeOf(sp), p.docTheme.Dark)
	t := spaceTheme(p.docTheme, look)
	open := func() {
		p.switchSpace(sp.ID)
		if p.state.ActiveSpace() == sp {
			p.closeLibrary()
		}
	}
	card := ui.Themed(t).Key("phone-overview:"+sp.ID).Style(s.Grow(1), s.MinHeight(0), s.Radius(26), s.Overflow(s.Clip),
		s.Padding(10, 10, 12, 10), s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(t.Text.Alpha(.12)),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: cardShadow(t)}))
	card.Draw(func(pt *ui.Painter, r ui.Rect) { look.paint(pt, r, 26, false) })
	card.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Height(56), s.NoShrink(true)).Children(func() {
			phoneButton(ui.Row(), "choose:"+sp.ID, sp.Name, open).Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 10), s.Gap(10)).Children(func() {
				spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 23, t.Text)
				phoneTitle(sp.Name, 20)
				if sp == p.state.ActiveSpace() {
					ui.Icon(iconCheck).Style(s.FontSize(17), s.TextColor(t.TextMuted))
				} else {
					ui.Icon(iconChevronRight).Style(s.FontSize(17), s.TextColor(t.TextMuted))
				}
			})
			phoneIcon("edit:"+sp.ID, "编辑主题", iconPalette, func() {
				p.switchSpace(sp.ID)
				if p.state.ActiveSpace() == sp {
					p.editTheme()
				}
			})
		})
		tree := p.library.trees[sp.ID]
		ui.ScrollView().Key("library-files:"+sp.ID).Style(s.Grow(1), s.MinHeight(0), s.Padding(6, 0)).Children(func() {
			if err := p.library.errs[sp.ID]; err != nil {
				ui.Text(err.Error()).Style(s.TextColor(s.Palette.Danger), s.Padding(8))
				return
			}
			if len(tree) == 0 {
				phoneButton(ui.Row(), "empty:"+sp.ID, i18n.T("这里还没有文档"), open).Style(s.Padding(0, 12)).Children(func() { phoneCaption(i18n.T("这里还没有文档")) })
				return
			}
			entry := func(n *vault.Node, pinned bool) {
				phoneButton(ui.Row(), "entry:"+sp.ID+"/"+n.Path, n.Title(), func() {
					if n.Dir {
						open()
						if p.state.ActiveSpace() == sp && !sp.IsExpanded(n.Path) {
							p.toggleFolder(n.Path)
						}
					} else {
						p.showDocument(place{sp.ID, n.Path})
					}
				}).Style(s.Height(50), s.NoShrink(true), s.Padding(0, 12), s.Gap(12)).Children(func() {
					if n.Dir {
						folderGlyph(look, false, false)
					} else {
						fileIconWithInk(n.Path, n.Title(), 18, docIconInk(t))
					}
					ui.Text(docName(n.Title())).Style(s.FontSize(15.5), s.TextColor(t.Text), s.MinWidth(0), s.Grow(1), s.SingleLine(true))
					if pinned {
						ui.Icon(iconPin).Style(s.FontSize(14), s.TextColor(t.TextMuted))
					}
					if n.Dir {
						ui.Icon(iconChevronRight).Style(s.FontSize(15), s.TextColor(t.TextMuted))
					}
				})
			}
			var pinned bool
			for _, rel := range sp.Pins {
				if n := vault.Find(tree, rel); n != nil {
					entry(n, true)
					pinned = true
				}
			}
			for _, n := range tree {
				if sp.IsPinned(n.Path) {
					continue
				}
				if pinned {
					ui.Box().Style(s.Height(1), s.NoShrink(true), s.Margin(8, 12), s.Background(t.Text.Alpha(.13)))
					pinned = false
				}
				entry(n, false)
			}
		})
	})
}

func (p *phoneUI) libraryCards() {
	query := ui.NewSignal(p.cardUI.query)
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Margin(4, 4, 10, 4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Height(48), s.Grow(1), s.MinWidth(0), s.Radius(16), s.Padding(0, 14), s.Gap(10), s.Align(s.Center),
			s.Background(func() s.Color { return librarySearch(ui.Current().Theme()) })).Children(func() {
			ui.Icon(iconSearch).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(query).Placeholder(i18n.T("搜索卡片")).Label(i18n.T("搜索卡片")).
				Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.FontSize(15))
		})
		phoneIcon("add-card", "新建卡片", iconPlus, func() { p.openNewCardModal(); p.present("card") }).
			Style(s.Radius(16), s.Background(func() s.Color { return librarySearch(ui.Current().Theme()) }))
	})
	initial := 0
	if p.cardUI.allSpaces {
		initial = 1
	}
	scope := ui.NewSignal(initial)
	options := ui.Segmented(scope, i18n.T("当前空间"), i18n.T("全部空间")).FillEqually()
	options.Key("phone-card-scope").Label(i18n.T("范围")).Style(s.Width(s.Auto), s.Margin(0, 4), s.Radius(16), s.Padding(3),
		s.BorderWidth(0), s.Background(s.Palette.Text.Alpha(.06))).OnChange(func() {
		p.cardUI.allSpaces = scope.Peek() == 1
		p.hapticSelection()
		p.modelChanged()
	})
	for i := range 2 {
		idx := i
		options.Choice(idx).Style(s.Height(44), s.Radius(13), s.FontSize(14),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Colors: true}),
			s.Dynamic(func() s.Attr {
				if scope.Get() == idx {
					return s.Of(s.Background(glass(ui.Current().Theme())), s.TextColor(s.Palette.Text))
				}
				return s.Of(s.Background(s.Transparent))
			}))
	}
	type listing struct {
		query string
		all   bool
		gen   uint64
	}
	ui.DynamicOn(func() listing { p.watchModel(); return listing{query.Get(), p.cardUI.allSpaces, p.cardGen} }, func(v listing) {
		p.cardUI.query = v.query
		filter := cards.Filter{Query: v.query}
		if !v.all {
			filter.SpaceID = p.state.Active
		}
		items := p.ensureCardIndex().Query(filter)
		if len(items) == 0 {
			if strings.TrimSpace(v.query) != "" {
				libraryEmpty(iconSearch, i18n.T("没有符合搜索的项目"), "")
			} else {
				libraryEmpty(iconLayers, i18n.T("还没有知识卡片"), i18n.T("轻点右上角的＋创建卡片"))
			}
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(10), s.Padding(12, 4)).Children(func() {
			for _, it := range items {
				phoneButton(ui.Column(), "card:"+it.SpaceID+"/"+it.ID, it.Title, func() {
					p.openCardModal(it, false)
					p.present("card")
				}).Style(s.Align(s.Stretch), s.NoShrink(true), s.Gap(8), s.Padding(16), s.Background(func() s.Color { return glass(ui.Current().Theme()) })).Children(func() {
					phoneTitle(it.Title, 17)
					if it.Excerpt != "" {
						ui.Text(it.Excerpt).Style(s.FontSize(14), s.TextColor(s.Palette.Text))
					}
					phoneCaption(strings.TrimSpace(it.SpaceName + "  " + strings.Join(it.Tags, " · ")))
				})
			}
		})
	})
}

func (p *phoneUI) editCardSheet() {
	m := &p.cardModal
	title, body := ui.NewSignal(m.title), ui.NewSignal(m.body)
	tags := ui.NewSignal(strings.Join(m.tags, ", "))
	ui.TextInput(title).Placeholder(i18n.T("标题")).Label(i18n.T("标题")).Style(s.Height(48), s.Padding(0, 12), s.FontSize(17), s.NoShrink(true))
	ui.TextArea(body).Label(i18n.T("内容")).Style(s.Grow(1), s.MinHeight(48), s.Padding(12), s.FontSize(16))
	ui.TextInput(tags).Placeholder(i18n.T("标签")).Label(i18n.T("标签")).Style(s.Height(44), s.Padding(0, 12), s.NoShrink(true))
	p.button("save-card", i18n.T("保存"), sbtnPrimary, false).Style(s.Height(48), s.NoShrink(true)).Disabled(func() bool {
		return strings.TrimSpace(title.Get()) == "" && strings.TrimSpace(body.Get()) == "" && p.cardModalSource().Empty()
	}).OnClick(func() {
		m.title, m.body = title.Peek(), body.Peek()
		m.tags = nil
		for _, tag := range strings.Split(strings.ReplaceAll(tags.Peek(), "，", ","), ",") {
			p.addCardModalTag(strings.TrimSpace(tag))
		}
		if p.saveCardModal() {
			p.dismissSheets()
		}
	})
}

type phoneSwipeAction struct {
	key         string
	label       string
	color       s.Color
	destructive bool
	onTap       func()
}

func phoneSwipeRow(key string, reduceMotion bool, actions []phoneSwipeAction, content func(consumeTap func() bool)) ui.Element {
	c := ui.Current()
	const actionW = 74
	totalW := float32(len(actions)) * actionW
	rest := ui.NewSignal[float32](0)
	drag := ui.NewSignal[float32](0)
	dragging := ui.NewSignal(false)
	box := ui.Box().Key(key).Style(s.Width(s.Fill), s.Overflow(s.Clip))
	box.Children(func() {
		shown := ui.NewMemo(func() bool { return dragging.Get() || rest.Get() < 0 })
		ui.Show(shown, func() {
			clip := ui.Box().Style(
				s.Position(s.Absolute), s.Top(2), s.Bottom(2), s.Right(4),
				s.Overflow(s.Clip), s.Align(s.End),
				s.Width(func() float32 {
					return max(0, -(rest.Get()+drag.Get())-4)
				}),
			)
			if !reduceMotion {
				clip.Style(
					ui.Animate(&ui.Transition{Animation: ui.Snappy, Opacity: true}),
					s.Enter(s.Opacity(0)),
					s.Exit(s.Opacity(0)),
				)
			}
			clip.Children(func() {
				strip := ui.Row().Style(s.Height(s.Fill), s.Gap(4), s.Align(s.Stretch), s.NoShrink(true))
				strip.Children(func() {
					for _, act := range actions {
						a := act
						bg := a.color
						if !bg.IsSet() {
							bg = s.Palette.Accent
							if a.destructive {
								bg = s.Palette.Danger
							}
						}
						btn := phoneButton(ui.Row(), "swipe-"+a.key, a.label, func() {
							rest.Set(0)
							if a.onTap != nil {
								a.onTap()
							}
						}).Style(s.Width(actionW-4), s.MinHeight(0), s.NoShrink(true), s.Radius(12), s.Justify(s.Center), s.Background(bg))
						btn.Children(func() {
							ui.Text(a.label).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.RGB(255, 255, 255)), s.SingleLine(true))
						})
					}
				})
			})
		})
		face := ui.Box().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
			x := rest.Get() + drag.Get()
			if dragging.Get() || reduceMotion {
				return s.Of(s.X(x), ui.Animate(nil))
			}
			return s.Of(s.X(x), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true}))
		}))
		var startX, lastX float32
		var lastAt time.Time
		var vx float32
		var moved, down bool
		consumeTap := func() bool {
			if moved || rest.Peek() != 0 {
				rest.Set(0)
				return true
			}
			return false
		}
		face.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
			now := c.Now()
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				down, moved = true, false
				startX, lastX, lastAt, vx = ev.Window.X, ev.Window.X, now, 0
			case ui.PointerMove:
				if !down {
					return
				}
				dx := ev.Window.X - startX
				if !moved && abs32(dx) < swipeDecide {
					return
				}
				if !moved {
					moved = true
					dragging.Set(true)
				}
				if dt := now.Sub(lastAt).Seconds(); dt > 0.001 {
					vx = (ev.Window.X - lastX) / float32(dt)
				}
				lastX, lastAt = ev.Window.X, now
				next := rest.Peek() + dx
				if next > 0 {
					next *= 0.25
				} else if next < -totalW {
					next = -totalW + (next+totalW)*0.25
				}
				drag.Set(next - rest.Peek())
			case ui.PointerRelease, ui.PointerCancel:
				if !down {
					return
				}
				down = false
				if !moved {
					return
				}
				cur := rest.Peek() + drag.Peek()
				dragging.Set(false)
				drag.Set(0)
				if ev.Kind == ui.PointerCancel {
					return
				}
				projected := cur + vx*0.12
				if projected < -totalW*0.42 {
					rest.Set(-totalW)
				} else {
					rest.Set(0)
				}
			}
		}).OnClick(func() {
			if !moved && rest.Peek() != 0 {
				rest.Set(0)
			}
		})
		face.Children(func() { content(consumeTap) })
	})
	return box
}
