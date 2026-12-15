package app

import (
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pinyin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The library is Arc's Library (Cra's LibraryView): not a window but a
// mode of the sidebar, opened by the button at its foot (⇧⌘L). The sidebar
// widens and shows a rail of pages on the left, the page beside it:
//
//   - 空间, every space as a card in its own theme, the sidebar as wide as
//     the cards need (Arc's Spaces page);
//   - 插件, the plugins, empty until the market opens;
//   - 最近删除, what was deleted recently, as Arc's archive.
//
// As Arc's, it is left by the shortcut, Escape or the back arrow, never by
// a click elsewhere, and reopens on the page last shown. Measured by Cra on
// Arc 1.170: a 113 DIP rail with a faint wash brightening to the right and
// a hairline; page buttons 97×80, 20 apart, centred; a 304 DIP list with a
// 36 DIP search field and 56 DIP rows; the back arrow 32×32, 8 in.

type libraryPage int

const (
	libSpaces libraryPage = iota
	libCards
	libPlugins
	libTrash
)

var libraryPages = []struct {
	page  libraryPage
	title string
	icon  *ui.SVG
}{
	{libSpaces, "空间", iconSpaces},
	{libCards, "卡片", iconLayers},
	{libPlugins, "插件", iconPlugins},
	{libTrash, "最近删除", iconTrash},
}

const (
	libraryRail     = 113
	libraryList     = 304
	libraryButtonW  = 97
	libraryButtonH  = 80
	libraryRowH     = 56
	libraryHeaderH  = 40
	libraryCardW    = 240
	libraryCardGap  = 24
	libraryCardLead = 27
	libraryInset    = 48 // the cards from the window's top and bottom
	libraryPlus     = 29
	libraryPlusGap  = 34
	libraryTrail    = 37.5
	libraryPageRoom = 56 // what the Spaces page leaves the document
	librarySlide    = 14 // how far the library slides in from the left
	librarySlideIn  = 120 * time.Millisecond
	libraryCardRow  = 30
)

// library is the state of the library: shown or not, and its pages'.
type library struct {
	open bool
	page libraryPage // the page shown, kept while it is closed
	// frames counts the frames since it opened or closed, for the slide.
	frames int
	// trees and errs are each space's folder by ID, read as it opened.
	trees map[string][]*vault.Node
	errs  map[string]error
	cards uistate.ScrollPosition
	// move is the card the pointer drags to reorder the spaces.
	move *cardMove
	// spring is the closed folder held under a card drag, waiting to open.
	spring     cardSpring
	springSeen bool
	// query filters what was deleted; items is what the bin lists.
	query string
	items []trashbin.Item
	err   error
}

// cardDragged is a file or folder row dragged out of a library space card.
type cardDragged struct {
	space, rel string
	dir        bool
}

// cardSpring tracks a closed folder in a library card held under a drag.
type cardSpring struct {
	space, rel string
	since      time.Time
}

// canDropOnCard reports whether a dragged file or folder can land on dst's root.
func canDropOnCard(d cardDragged, dst *space.Space) bool {
	if dst == nil || dst.IsExternal() {
		return false
	}
	if d.space != dst.ID {
		return true
	}
	return parentDir(d.rel) != ""
}

// canDropInCardFolder reports whether a dragged file or folder can land in folderRel of dst.
func canDropInCardFolder(d cardDragged, dst *space.Space, folderRel string) bool {
	if dst == nil || dst.IsExternal() {
		return false
	}
	if d.space != dst.ID {
		return true
	}
	return !under(folderRel, d.rel) && parentDir(d.rel) != folderRel
}

// moveInSpace moves rel inside sp into dir ("" for root) and refreshes the library trees.
func (a *App) moveInSpace(sp *space.Space, rel, dir string) string {
	if sp == nil || sp.IsExternal() || under(dir, rel) || parentDir(rel) == dir {
		return ""
	}
	moving := a.residentDocument(sp.ID, rel)
	if !a.flush() {
		return ""
	}
	if moving != nil {
		rel = moving.rel
	}
	from := parentDir(rel)
	to, _, err := a.moveWithResources(sp, rel, sp, dir)
	if err != nil {
		a.notify("移动 %s 失败。%v", path.Base(rel), err)
		return ""
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	a.movedAfterRelocate(sp, rel, to)
	delete(a.pageTrees, sp.ID)
	if a.library.open && a.library.page == libSpaces {
		a.loadLibrary()
	}
	a.offerUndo(i18n.T("已移到「")+folderName(sp, dir)+"」", path.Base(to), func() {
		a.moveInSpace(sp, to, from)
	})
	return to
}

// dropInLibrary moves a dragged row onto dst's root or dir.
func (a *App) dropInLibrary(d cardDragged, dst *space.Space, dir string) {
	if dst == nil || dst.IsExternal() {
		return
	}
	if d.space != dst.ID {
		a.moveAcross(d.space, d.rel, dst.ID, dir)
		return
	}
	a.moveInSpace(dst, d.rel, dir)
}

// openLibrary shows the library on page.
func (a *App) openLibrary(page libraryPage) {
	defer a.modelChanged()
	a.finishSpaceEdit()
	a.focus = false
	a.qa.focusInput = false
	a.clearPendingDocumentFocus()
	a.moreMenuOpen = false
	a.peek = false
	a.peekLeave = time.Time{}
	a.home.closeOverlays()
	l := &a.library
	if !l.open {
		l.frames = 0
	}
	l.open, l.page = true, page
	a.spaceForm = spaceForm{knob: -1}
	a.renaming = ""
	a.palette.open = false
	a.loadLibrary()
}

// loadLibrary reads what the page shows.
func (a *App) loadLibrary() {
	l := &a.library
	switch l.page {
	case libSpaces:
		l.trees = make(map[string][]*vault.Node, len(a.state.Spaces))
		l.errs = make(map[string]error)
		for _, s := range a.state.Spaces {
			if s.ID == a.treeFor {
				l.trees[s.ID], l.errs[s.ID] = a.tree, a.treeErr
				continue
			}
			l.trees[s.ID], l.errs[s.ID] = readTree(s)
		}
	case libCards:
		a.refreshCards()
	case libTrash:
		l.items, l.err = a.bin.List(time.Now())
	case libPlugins:
		a.reloadPlugins()
		a.fetchPluginRegistry(false)
	}
}

// clearLibraryState resets the library overlay state without altering focus,
// used when another exclusive surface (focus mode, Space Desk, sidebar, etc.)
// takes over.
func (a *App) clearLibraryState() {
	if a.library.open || a.library.frames != 0 || a.library.move != nil {
		a.library.open, a.library.frames, a.library.move, a.library.spring = false, 0, nil, cardSpring{}
	}
}

// closeLibrary gives the sidebar back its spaces.
func (a *App) closeLibrary() {
	defer a.modelChanged()
	if !a.library.open {
		return
	}
	a.clearLibraryState()
	if !a.focus && !a.modalBlocksSidebarKeys() {
		a.focusActiveDocument(false)
	}
}

// toggleLibrary opens the library on the page last shown, or closes it.
func (a *App) toggleLibrary() {
	if !a.focus && a.library.open {
		a.closeLibrary()
		return
	}
	a.openLibrary(a.library.page)
}

// toggleOverview opens the library on its spaces, or closes it there.
func (a *App) toggleOverview() {
	if !a.focus && a.library.open && a.library.page == libSpaces {
		a.closeLibrary()
		return
	}
	a.openLibrary(libSpaces)
}

// openTrash shows what was deleted recently.
func (a *App) openTrash() { a.openLibrary(libTrash) }

// openPlugins shows the plugins.
func (a *App) openPlugins() { a.openLibrary(libPlugins) }

// libraryWidth is the sidebar's width with the library in it, the window
// width wide: the rail and the list, or on the Spaces page as wide as
// every card needs, leaving the document some room (the cards scroll
// sideways when they do not fit).
func (a *App) libraryWidth(window float32) float32 {
	base := float32(libraryRail + libraryList)
	if a.library.page == libCards {
		room := float32(libraryPageRoom)
		if caption := a.captionWidth(); caption > 0 {
			room = 8 + 30 + 2 + caption
		}
		want := min(float32(1060), max(float32(760), window-room))
		return max(base, min(want, window-room))
	}
	if a.library.page != libSpaces {
		return base
	}
	n := float32(len(a.state.Spaces))
	want := libraryRail + libraryCardLead + n*libraryCardW + max(n-1, 0)*libraryCardGap + libraryPlusGap + libraryPlus + libraryTrail
	room := float32(libraryPageRoom)
	if caption := a.captionWidth(); caption > 0 {
		room = 8 + 30 + 2 + caption
	}
	return max(base, min(want, window-room))
}

// libraryInk is the library's ink: black on light chrome, white on dark,
// faded per use.
func libraryInk(t *ui.Theme) style.Color { return pick(t, black, white) }

// libraryView is the sidebar while the library is open, width wide.
func (a *App) libraryView(width float32) {
	l := &a.library
	row := ui.Row().Key("library").Style(style.Width(func() float32 { a.watchModel(); return a.libraryWidth(ui.Current().Size().Get().Width) }), style.Grow(1), style.Align(style.Stretch))
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.modalBlocksLibraryEsc() {
			return
		}
		if m := l.move; m != nil && !m.settling {
			m.canceled = true // Escape gives up a card's drag first
		} else {
			a.closeLibrary()
		}
	})
	// It slides in from a little to the left, as Arc's.
	row.Style(style.Enter(style.X(-librarySlide)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: librarySlideIn, Ease: ui.EaseOut}, Pose: true}))
	row.Children(func() {
		type railState struct {
			page libraryPage
			bar  ui.TitleBar
		}
		ui.DynamicOn(func() railState {
			a.watchModel()
			return railState{l.page, ui.Current().TitleBar().Get()}
		}, func(s railState) {
			a.libraryRail(s.bar)
		})
		ui.Column().Key("library-page").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			type pageState struct {
				page     libraryPage
				dark     bool
				darkness int
			}
			ui.DynamicOn(func() pageState {
				a.watchModel()
				if l.page == libSpaces {
					return pageState{page: libSpaces}
				}
				return pageState{l.page, a.look.Dark, int(a.look.darkness*100 + 0.5)}
			}, func(s pageState) {
				switch s.page {
				case libSpaces:
					a.librarySpaces()
				case libCards:
					a.libraryCards()
				case libPlugins:
					a.libraryPlugins()
				case libTrash:
					a.libraryTrash()
				}
			})
		})
	})
}

// libraryRail is the column of pages: a faint wash brightening to the
// right and ending in a hairline, the page buttons centred, the back
// arrow at the foot.
func (a *App) libraryRail(bar ui.TitleBar) {
	c := ui.Current()
	railTheme := func() *ui.Theme {
		a.watchModel()
		if a.chromeTheme != nil {
			return a.chromeTheme
		}
		return spaceTheme(a.baseTheme(c), a.look)
	}
	railInk := func() style.Color { return libraryInk(railTheme()) }
	rail := ui.Column().Key("library-rail").Style(style.Width(libraryRail), style.NoShrink(true), style.Align(style.Center)).DragWindow()
	ui.Watch(railInk, func(_, _ style.Color) {
		rail.Repaint()
	})
	rail.Draw(func(p *ui.Painter, r ui.Rect) {
		ink := ui.Untrack(railInk)
		wash := ui.Rect{X: r.X, Y: r.Y, W: r.W - 1, H: r.H}
		p.FillGradient(wash, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: ink.Alpha(0.02), At: 0}, {Color: ink.Alpha(0.045), At: 1},
		}}, 0)
		p.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: r.H}, ink.Alpha(0.09), 0)
	})
	rail.Children(func() {
		ui.Box().Style(style.Height(max(bar.Height, 46)), style.NoShrink(true))
		ui.Spacer()
		ui.Column().Style(style.Gap(20)).Children(func() {
			for _, pg := range libraryPages {
				a.libraryButton(pg.page, i18n.T(pg.title), pg.icon, railInk)
			}
		})
		ui.Spacer()
		ui.Row().Style(style.AlignSelf(style.Stretch), style.Height(32), style.Margin(0, 0, 8, 8)).Children(func() {
			b := ui.Box().Key("library-back").Style(style.Width(32), style.Height(32)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Role(ui.RoleButton).Label(i18n.T("退出资料库")).Tooltip(i18n.T("退出资料库 (Esc)"))
			backOver := hoverState(b)
			b.Style(style.Background(func() style.Color {
				if backOver.Get() {
					return hoverFill(railTheme())
				}
				return style.Transparent
			}))
			b.Children(func() {
				ui.Icon(iconBack).Style(style.FontSize(15), style.TextColor(func() style.Color { return railInk().Alpha(0.6) }))
			})
			b.OnClick(func() {
				a.closeLibrary()
			})
		})
	})
}

// libraryButton is a page's button on the rail: its glyph and name, the
// page shown on a light fill with its glyph in the space's accent.
func (a *App) libraryButton(page libraryPage, title string, icon *ui.SVG, railInk func() style.Color) {
	chosen := a.library.page == page
	b := ui.Column().Key("page:"+title).Style(style.Width(libraryButtonW), style.Height(libraryButtonH)).Style(style.Radius(12), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleTab).Label(title).AccessSelected(chosen)
	if chosen && a.library.page != libTrash && a.library.page != libCards {
		// The keys leave the document, which would take Escape, for the
		// page shown; the trash page's search takes them there.
		b.AutoFocus()
	}
	over := hoverState(b)
	b.Style(style.Background(func() style.Color {
		if chosen {
			return railInk().Alpha(0.07)
		}
		if over.Get() {
			return railInk().Alpha(0.04)
		}
		return style.Transparent
	}))
	b.Children(func() {
		ui.Box().Style(style.Height(21))
		if chosen {
			ui.Icon(icon).Style(style.FontSize(19), style.TextColor(style.Palette.Accent))
		} else {
			ui.Icon(icon).Style(style.FontSize(19), style.TextColor(func() style.Color { return railInk().Alpha(0.6) }))
		}
		ui.Box().Style(style.Height(9))
		alpha := float32(0.6)
		if chosen {
			alpha = 0.82
		}
		ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(func() style.Color { return railInk().Alpha(alpha) }), style.NoWrap(true))
	})
	b.OnClick(func() {
		if !chosen {
			a.openLibrary(page)
		}
	})
}

type spaceLookKey struct {
	baseDark bool
	lookDark bool
	solid    bool
	noise    uint16
	darkness uint16
	accent   style.Color
	text     style.Color
	muted    style.Color
	stops    [5]style.Color
}

func (a *App) spaceLookKeyOf(s *space.Space, c *ui.Context) spaceLookKey {
	base := a.baseTheme(c)
	look := lookOf(space.ThemeOf(s), base.Dark)
	k := spaceLookKey{
		baseDark: base.Dark,
		lookDark: look.Dark,
		solid:    look.Solid,
		noise:    uint16(look.Noise*1000 + 0.5),
		darkness: uint16(look.darkness*1000 + 0.5),
		accent:   look.accent,
		text:     look.text,
		muted:    look.muted,
	}
	if len(look.stops) > 0 {
		copy(k.stops[:], resample(look.stops, len(k.stops)))
	}
	return k
}

// librarySpaces is the Spaces page: a card for every space in its own
// theme, and + making another.
func (a *App) librarySpaces() {
	c := ui.Current()
	row := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinHeight(0)).Key("library-cards").TrackScroll(a.library.cards.Track()).
		FocusGroup(ui.Horizontal)
	// The cards are as tall as the row, which a scroll does not give its
	// content by itself. Fall back to the window height on the first build
	// pass before row.Size() is measured so cards do not collapse for one frame.
	size := row.Size()
	height := func() float32 {
		if h := size.Get().Height; h > 0 {
			return max(h, 160)
		}
		return max(c.Size().Get().Height, 160)
	}
	row.Children(func() {
		ui.Row().Style(style.Height(height), style.PaddingStart(libraryCardLead), style.PaddingEnd(libraryTrail), style.Padding(libraryInset, 0, libraryInset, 0), style.Gap(libraryCardGap), style.Align(style.Stretch)).Children(func() {
			// Keep each card, its grip and its scroll list mounted while the pointer moves,
			// the order changes, or TimeGradient ticks. A pose moves the held card between its siblings.
			ui.For(func() []*space.Space { a.watchModel(); return a.state.Spaces },
				func(sp *space.Space) string { return sp.ID }, func(sp *space.Space) {
					card := a.spaceCard(sp)
					type cardMotion struct {
						pose style.Transform
						z    int
					}
					var prevMotion cardMotion
					hasMotion := false
					ui.Effect(func() {
						a.watchModel()
						m := a.library.move
						pose := style.Transform{}
						z := 0
						if m != nil {
							index := slices.Index(a.state.Spaces, sp)
							slot := m.cardTarget(len(a.state.Spaces))
							if m.id == sp.ID {
								x, moving := a.movedCardX(c.Now())
								pose.X = x - cardSlotX(index)
								z = 1
								if !m.settling {
									pose.Scale = 1.02
									pose.Y = -4
								} else if moving {
									a.wakeModelAfter(time.Second / 60)
								} else {
									a.library.move = nil
									a.modelChanged()
								}
							} else if !m.settling {
								if index > m.from && index <= slot {
									pose.X = -cardStride
								}
								if index < m.from && index >= slot {
									pose.X = cardStride
								}
							}
						}
						cur := cardMotion{pose: pose, z: z}
						if !hasMotion || cur != prevMotion {
							prevMotion = cur
							hasMotion = true
							card.Style(style.Pose(pose), style.ZIndex(z))
						}
					})
				})
			plus := ui.Box().Key("library-new-space").Style(style.Width(libraryPlus), style.Height(libraryPlus)).Style(style.NoShrink(true), style.AlignSelf(style.Center), style.Margin(0, 0, 0, libraryPlusGap-libraryCardGap), style.Radius(libraryPlus/2), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Background(style.Palette.Accent)).Focusable().Role(ui.RoleButton).Label(i18n.T("新建空间")).Tooltip(i18n.T("新建空间"))
			plus.Style(style.Hover(style.Background(style.Palette.AccentHover)))
			plus.Children(func() { ui.Icon(iconPlus).Style(style.FontSize(16), style.TextColor(white)) })
			a.contextMenu(plus, func(m *editor.PopupMenu) {
				menuItem(m, iconPlus, i18n.T("新建空白空间…")).OnClick(func() {
					a.closeLibrary()
					a.newSpaceForm()
				})
				menuItem(m, iconFolderOpen, i18n.T("打开已有文件夹作为空间…")).OnClick(func() {
					a.closeLibrary()
					a.openFolderAsSpace()
				})
				if a.canPullCloudSpaces() {
					m.Separator()
					menuItem(m, iconCloud, i18n.T("从云端拉取空间…")).OnClick(func() {
						a.closeLibrary()
						a.openCloudSyncPull()
					})
				}
			})
			plus.OnClick(func() {
				a.closeLibrary()
				a.newSpaceForm()
			})
		})
	})
}

// spaceCard is one space's card on the Spaces page: its name, folders and
// documents, and a foot to make a document or open the space's menu.
// moved is the card the grip drags or one gliding into its slot, which the
// caller places; the others slide as the slots change.
func (a *App) spaceCard(s *space.Space) ui.Element {
	c := ui.Current()
	base := a.baseTheme(c)
	curLook := lookOf(space.ThemeOf(s), base.Dark)
	cardTheme := ui.NewSignalFunc(spaceTheme(base, curLook), func(a, b *ui.Theme) bool { return reflect.DeepEqual(a, b) })
	isActive := func() bool {
		a.watchModel()
		return s == a.state.ActiveSpace()
	}
	canInteract := true
	card := ui.Themed(cardTheme).Key("card-"+s.ID).Style(style.Width(libraryCardW), style.NoShrink(true), style.Radius(14), style.Padding(8), style.Gap(4), style.Overflow(style.Clip)).Role(ui.RoleGroup).Label(s.Name)
	card.Style(ui.Animate(&ui.Transition{Animation: listAnim, Position: true}))
	dropOver, dropCross := ui.NewSignal(false), ui.NewSignal(false)
	if canInteract && !s.IsExternal() {
		card.OnDrop(func(d cardDragged, _ ui.Point) {
			if canDropOnCard(d, s) {
				a.dropInLibrary(d, s, "")
				a.modelChanged()
			}
		}).OnDragOver(func(d cardDragged, in bool) { dropCross.Set(d.space != s.ID); dropOver.Set(in && canDropOnCard(d, s)) })
	}
	over := hoverState(card)
	if canInteract {
		card.OnClick(func() {
			if s == a.state.ActiveSpace() {
				return
			}
			a.switchSpace(s.ID)
			if a.state.ActiveSpace() == s {
				a.closeLibrary()
			}
		})
	}
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		active := s == a.state.ActiveSpace()
		curLook.paint(p, r, 14, false)
		if active {
			p.Fill(r, white.Alpha(0.22), 14)
		}
		if dropOver.Peek() {
			p.Fill(r, cardTheme.Peek().Accent.Alpha(0.10), 14)
		} else if canInteract && !active && over.Peek() {
			p.Fill(r, white.Alpha(0.08), 14)
		}
	})
	type cardVisual struct {
		active   bool
		hovered  bool
		dropping bool
	}
	readVisual := func() cardVisual {
		active := isActive()
		return cardVisual{
			active:   active,
			hovered:  canInteract && !active && over.Get(),
			dropping: dropOver.Get(),
		}
	}
	applyVisual := func(v cardVisual) {
		t := cardTheme.Peek()
		switch {
		case v.dropping:
			card.Style(style.BorderWidth(2), style.BorderColor(t.Accent.Alpha(0.85)))
		case v.active:
			card.Style(style.BorderWidth(2), style.BorderColor(white.Alpha(0.7)))
		case v.hovered:
			card.Style(style.BorderWidth(1.5), style.BorderColor(white.Alpha(0.45)))
		default:
			card.Style(style.BorderWidth(1), style.BorderColor(t.Border.Alpha(0.4)))
		}
		if v.active {
			card.Style(style.Cursor(style.CursorDefault), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: black.Alpha(0.18)}))
		} else {
			card.Style(style.Cursor(style.CursorPointer), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: black.Alpha(0.1)}))
		}
	}
	applyVisual(ui.Untrack(readVisual))
	ui.Watch(readVisual, func(v, _ cardVisual) {
		applyVisual(v)
		card.Repaint()
	})
	ui.Watch(func() spaceLookKey {
		a.watchModel()
		return a.spaceLookKeyOf(s, c)
	}, func(spaceLookKey, spaceLookKey) {
		base := a.baseTheme(c)
		curLook = lookOf(space.ThemeOf(s), base.Dark)
		cardTheme.Set(spaceTheme(base, curLook))
		applyVisual(ui.Untrack(readVisual))
		card.Repaint()
	})
	card.Children(func() {
		h := ui.Row().Key("head").Style(style.Height(34), style.Padding(0, 8, 0, 8), style.Gap(8), style.Radius(9), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("打开空间 ") + s.Name)
		hovered := hoverState(h)
		h.Style(style.Background(func() style.Color {
			if hovered.Get() {
				return hoverFill(cardTheme.Get())
			}
			return style.Transparent
		}))
		h.Children(func() {
			type glyphKey struct {
				icon, symbol, name string
			}
			ui.DynamicOn(func() glyphKey {
				a.watchModel()
				return glyphKey{s.Icon, s.Symbol, s.Name}
			}, func(g glyphKey) {
				spaceGlyph(g.icon, g.symbol, g.name, 15, style.Palette.Accent)
			})
			ui.Text(func() string { a.watchModel(); return s.Name }).Style(style.FontWeight(650), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			edit := ui.Box().Key("edit").Role(ui.RoleButton).Style(style.Width(26), style.Height(26), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Label(i18n.T("编辑空间")).Tooltip(i18n.T("编辑空间"))
			editOver := hoverState(edit)
			edit.Style(
				style.Opacity(func() float32 { return b2f(hovered.Get()) }),
				style.Background(func() style.Color {
					if editOver.Get() {
						return hoverFill(cardTheme.Get())
					}
					return style.Transparent
				}),
			)
			edit.Children(func() {
				ui.Icon(iconPalette).Style(style.FontSize(16), style.TextColor(style.Palette.Text.Alpha(0.72)))
			})
			edit.OnClick(func() {
				a.closeLibrary()
				a.editSpace(s)
			})
		})
		h.OnClick(func() {
			a.switchSpace(s.ID)
			if a.state.ActiveSpace() == s {
				a.closeLibrary()
			}
		})
		body := ui.ScrollView().Key("body").Style(style.Grow(1), style.MinHeight(0), style.Gap(1))
		body.Children(func() {
			type contents struct {
				revision uint64
				first    *vault.Node
				count    int
				err      string
				openDoc  string
				dark     bool
			}
			ui.DynamicOn(func() contents {
				a.watchModel()
				vs := a.library.trees[s.ID]
				openDoc := ""
				if a.doc != nil && a.doc.space == s {
					openDoc = a.doc.rel
				}
				v := contents{revision: a.sidebarRevision, count: len(vs), err: errText(a.library.errs[s.ID]), openDoc: openDoc, dark: cardTheme.Get().Dark}
				if len(vs) > 0 {
					v.first = vs[0]
				}
				return v
			}, func(contents) {
				if err := a.library.errs[s.ID]; err != nil {
					ui.Text(i18n.T("读取文件夹失败。")+err.Error()).Style(style.TextColor(style.Palette.Danger), style.FontSize(12), style.Padding(4, 8))
					return
				}
				nodes := a.library.trees[s.ID]
				if len(nodes) == 0 {
					ui.Text(i18n.T("暂无文档")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(6, 10))
				}
				a.cardNodes(s, nodes, 0)
			})
		})
		ui.Row().Key("foot").Style(style.Height(30), style.Gap(2), style.Align(style.Center)).Children(func() {
			grip := a.cardGrip(s, cardTheme)
			ui.Spacer()
			ui.Show(dropOver.Get, func() {
				hint := func() string {
					if dropCross.Get() {
						return i18n.T("移到此空间")
					}
					return i18n.T("移到根目录")
				}
				ui.Text(hint).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.NoWrap(true))
				ui.Spacer()
			})
			menu := a.menuButton(func(m *editor.PopupMenu) {
				menuItem(m, iconPalette, i18n.T("编辑空间…")).OnClick(func() {
					a.closeLibrary()
					a.editSpace(s)
				})
				menuItem(m, iconFilePlus, i18n.T("新建文档")).Disabled(s.IsExternal()).OnClick(func() {
					a.switchSpace(s.ID)
					if a.state.ActiveSpace() == s {
						a.newDoc("")
					}
				})
				if s.IsExternal() {
					menuItem(m, iconBroom, a.externalCleanMenuLabel(s)).Disabled(len(s.ExternalFiles) == 0).OnClick(func() {
						a.cleanMissingExternal(s)
					})
					m.Separator()
					menuDangerItem(m, iconTrash, i18n.T("清空并隐藏外部空间")).Disabled(a.regularSpaceCount() == 0).OnClick(func() {
						a.clearAndHideExternal()
					})
				} else {
					menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
						revealDir(s.Root)
					})
					m.Separator()
					menuDangerItem(m, iconTrash, i18n.T("从 ArcMD 移除")).Disabled(a.regularSpaceCount() < 2).OnClick(func() {
						a.removeSpace(s.ID)
						a.loadLibrary()
					})
				}
			})
			menu.Key("menu").Style(style.Width(28), style.Height(28), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Label(s.Name + i18n.T(" 的菜单")).Tooltip(i18n.T("更多"))
			menuOver := hoverState(menu)
			menu.Style(style.Background(func() style.Color {
				if menuOver.Get() {
					return hoverFill(cardTheme.Get())
				}
				return style.Transparent
			}))
			menu.Children(func() {
				ui.Icon(iconEllipsis).Style(style.FontSize(16), style.TextColor(style.Palette.Text.Alpha(0.72)))
			})
			ui.Watch(func() string { a.watchModel(); return s.Name }, func(name, _ string) {
				card.Label(name)
				h.Label(i18n.T("打开空间 ") + name)
				grip.Label(i18n.T("移动空间 ") + name)
				menu.Label(name + i18n.T(" 的菜单"))
			})
		})
	})
	return card
}

// cardNodes builds a card's folders and documents.
func (a *App) cardNodes(s *space.Space, nodes []*vault.Node, depth int) {
	c := ui.Current()
	for _, n := range nodes {
		if !n.Dir {
			a.cardDoc(s, n, depth)
			continue
		}
		t := c.Theme()
		open := s.IsExpanded(n.Path)
		row := a.cardRow("dir:"+n.Path, n.Title(), depth).Role(ui.RoleTreeItem).Expanded(open)
		into := ui.NewSignal(false)
		if a.library.move == nil {
			row.Drag(cardDragged{space: s.ID, rel: n.Path, dir: true})
			row.OnDragging(func(in bool) {
				alpha := float32(1)
				if in {
					alpha = .4
				}
				row.Style(style.Opacity(alpha))
			})
			if !s.IsExternal() {
				row.OnDrop(func(d cardDragged, _ ui.Point) {
					if canDropInCardFolder(d, s, n.Path) {
						a.dropInLibrary(d, s, n.Path)
						a.modelChanged()
					}
				})
				var cancel func()
				row.OnDragOver(func(d cardDragged, in bool) {
					if cancel != nil {
						cancel()
						cancel = nil
					}
					ok := in && canDropInCardFolder(d, s, n.Path)
					into.Set(ok)
					if ok && !s.IsExpanded(n.Path) {
						cancel = c.After(springDelay, func() { s.SetExpanded(n.Path, true); a.saveState(); a.modelChanged() })
					}
				})
				ui.OnCleanup(func() {
					if cancel != nil {
						cancel()
					}
				})
			}
		}
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			if into.Get() {
				p.Fill(r, hoverFill(t), 8)
				p.Border(r, style.Palette.Accent.Alpha(.75), 1.5, 8)
			}
		})
		row.Children(func() {
			icon := iconFolder
			if open {
				icon = iconFolderOpen
			}
			ui.Icon(icon).Style(style.FontSize(15), style.TextColor(style.Palette.Accent))
			ui.Text(n.Title()).Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			ui.Show(into.Get, func() {
				cardIntoBadge()
			})
		})
		row.OnClick(func() {
			s.SetExpanded(n.Path, !open)
			a.saveState()
		})
		if s.IsExpanded(n.Path) {
			a.cardNodes(s, n.Children, depth+1)
		}
	}
}

// cardIntoBadge is the pill shown on a library card folder while a drag hovers over it.
func cardIntoBadge() {
	c := ui.Current()
	t := c.Theme()
	fill := white.Alpha(0.9)
	if t.Dark {
		fill = white.Alpha(0.14)
	}
	ui.Row().Key("into-badge").Style(style.Position(style.Absolute), style.Right(6), style.Top(4), style.Height(22), style.Padding(0, 8, 0, 8), style.Gap(4), style.Radius(11), style.Align(style.Center), style.Background(fill), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: black.Alpha(0.08)})).Children(func() {
		ui.Icon(iconFolder).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
		ui.Text(i18n.T("移到文件夹")).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Text), style.NoWrap(true))
	})
}

// cardDoc is a document's row in a card; the open document is glass. A
// click opens it in its space and closes the library.
func (a *App) cardDoc(s *space.Space, n *vault.Node, depth int) {
	c := ui.Current()
	t := c.Theme()
	rel, title := n.Path, n.Title()
	missing := s.IsExternal() && n.Missing
	chosen := a.doc != nil && a.doc.space == s && a.doc.rel == rel
	row := a.cardRow("doc:"+rel, title, depth).Role(ui.RoleTreeItem).AccessSelected(chosen)
	if !missing && a.library.move == nil {
		row.Drag(cardDragged{space: s.ID, rel: rel})
		row.OnDragging(func(in bool) {
			alpha := float32(1)
			if in {
				alpha = .4
			}
			row.Style(style.Opacity(alpha))
		})
	}
	if missing {
		row.Tooltip(i18n.T("文件已不存在") + " · " + s.ExternalFiles[rel])
	}
	if chosen {
		row.Style(style.Background(glass(t))).Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: black.Alpha(0.07)}))
	}
	row.Children(func() {
		if icon := fileIcon(rel, title, 15); missing {
			icon.Style(ui.LiveOpacity(closedIconAlpha))
		}
		ink := style.Palette.Text
		if missing {
			ink = closedInk(t)
		}
		name := ui.Text(docName(title)).Style(style.FontSize(13), style.TextColor(ink), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if chosen {
			name.Style(style.FontWeight(style.Weight(600)))
		}
		if missing {
			ui.Icon(iconAlert).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.NoShrink(true))
		}
	})
	row.OnClick(func() {
		a.switchSpaceOnly(s.ID)
		if a.state.ActiveSpace() != s {
			return // the open document could not be saved
		}
		a.open(rel)
		a.closeLibrary()
	})
}

// cardRow is the frame shared by a card's rows.
func (a *App) cardRow(key, label string, depth int) ui.Element {
	c := ui.Current()
	t := c.Theme()
	row := ui.Row().Key(key).Style(style.Height(libraryCardRow), style.NoShrink(true), style.PaddingStart(float32(8+depth*16)), style.PaddingEnd(8), style.Gap(8), style.Radius(8), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Label(label).Tooltip(label)
	row.Style(style.Hover(style.Background(hoverFill(t))))
	return row
}

// libraryEmpty is a page with nothing on it: a glyph, a title and a line
// saying why.
func libraryEmpty(icon *ui.SVG, title, detail string) {
	c := ui.Current()
	ink := libraryInk(c.Theme())
	ui.Column().Key("library-empty").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 16, 0, 16), style.Align(style.Center)).Children(func() {
		// Keep the desktop offset, but let both margins give way equally
		// when the keyboard leaves only a short area above the tab bar.
		spacer := func() { ui.Box().Style(style.Height(0), style.Grow(1), style.MaxHeight(168)) }
		spacer()
		ui.Icon(icon).Style(style.FontSize(30), style.TextColor(ink.Alpha(0.45)))
		ui.Box().Style(style.Height(12))
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(ink.Alpha(0.9)), style.TextAlign(style.Center))
		ui.Box().Style(style.Height(8))
		ui.Text(detail).Style(style.FontSize(14), style.TextColor(ink.Alpha(0.7)), style.TextAlign(style.Center), style.MaxWidth(260))
		spacer()
	})
}

// libraryTrash is the Recently Deleted page, as Arc's archive: a search
// field, then what was deleted under the day it was, newest first.
func (a *App) libraryTrash() {
	c := ui.Current()
	l := &a.library
	t := c.Theme()
	ink := libraryInk(t)
	barH, barMargin, barRad, barPadX, iconFS, inputH, inputFS := float32(36), style.Margin(10, 8, 0, 7), float32(10), float32(12), float32(14), float32(24), float32(14)
	if a.cfg.Phone {
		barH, barMargin, barRad, barPadX, iconFS, inputH, inputFS = 48, style.Margin(4, 4, 8, 4), 16, 14, 18, 32, 15
	}
	ui.Row().Key("trash-search").Style(style.Height(barH), style.NoShrink(true), barMargin, style.Radius(barRad), style.Padding(0, barPadX, 0, barPadX), style.Gap(10), style.Align(style.Center), style.Background(librarySearch(t))).Children(func() {
		ui.Icon(iconSearch).Style(style.FontSize(iconFS), style.TextColor(ink.Alpha(0.5)))
		field := a.textInput(&l.query).Placeholder(i18n.T("搜索最近删除…")).Style(style.Grow(1), style.MinWidth(0), style.Height(inputH), style.Padding(0), style.TextColor(ink.Alpha(0.82)), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent), style.FontSize(inputFS)).Label(i18n.T("搜索最近删除"))
		if !a.cfg.Phone {
			field.AutoFocus()
		}
	})
	type listing struct {
		query, err string
		first      *trashbin.Item
		count      int
	}
	ui.DynamicOn(func() listing {
		a.watchModel()
		v := listing{query: l.query, err: errText(l.err), count: len(l.items)}
		if v.count > 0 {
			v.first = &l.items[0]
		}
		return v
	}, func(listing) { a.libraryTrashRows(l, ink) })
}

func (a *App) libraryTrashRows(l *library, ink style.Color) {
	switch {
	case l.err != nil:
		ui.Text(i18n.T("读取失败。")+l.err.Error()).Style(style.TextColor(style.Palette.Danger), style.FontSize(13), style.Margin(16, 12, 0, 12))
		return
	case len(l.items) == 0:
		libraryEmpty(iconTrash, i18n.T("这里什么都没有"), i18n.T("从 ArcMD 删除的文档和文件夹会在这里保留 30 天，可以放回原处。"))
		return
	}
	words := strings.Fields(strings.ToLower(l.query))
	var shown []trashbin.Item
	for _, it := range l.items {
		hay := strings.ToLower(it.Name() + " " + it.SpaceName + " " + it.Path)
		ok := true
		for _, w := range words {
			if !pinyin.ContainsToken(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			shown = append(shown, it)
		}
	}
	if len(shown) == 0 {
		ui.Text(i18n.T("没有符合搜索的项目")).Style(style.FontSize(13), style.TextColor(ink.Alpha(0.55)), style.AlignSelf(style.Center), style.Margin(24, 0, 0, 0))
		return
	}
	now := time.Now()
	ui.ScrollView().Key("trash-list").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		day := ""
		for _, it := range shown {
			if d := dayLabel(it.Deleted, now); d != day {
				day = d
				ui.Row().Key("day:"+d).Style(style.Height(libraryHeaderH), style.NoShrink(true), style.Padding(0, 0, 6, 11), style.Align(style.End)).Children(func() {
					ui.Text(d).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink.Alpha(0.6)))
				})
			}
			a.trashRow(it, now)
		}
	})
}

// trashRow is a deleted item's row: its icon on a faint tile, its name
// over where it was and when it went, and, under the pointer, the bin
// (forget ArcMD's copy) and the arrow putting it back. A click puts it
// back too, as a click on an archived tab restores it in Arc.
func (a *App) trashRow(it trashbin.Item, now time.Time) {
	c := ui.Current()
	t := c.Theme()
	ink := libraryInk(t)
	name := it.Name()
	title := name
	if !it.Dir {
		title = vault.Title(it.Path)
	}
	where := it.SpaceName
	if dir := path.Dir(it.Path); dir != "." {
		where += " / " + dir
	}
	rowH, tileSize, tileRad, folderFS, fileFS, titleFS, subFS := float32(libraryRowH), float32(24), float32(6), float32(15), float32(16), float32(14), float32(12)
	if a.cfg.Phone {
		rowH, tileSize, tileRad, folderFS, fileFS, titleFS, subFS = 66, 34, 9, 19, 20, 15.5, 13
	}
	renderRow := func(consumeTap func() bool) {
		ui.Row().Key("trash:"+it.ID).Style(style.Height(rowH), style.NoShrink(true), style.Padding(2, 4, 2, 4)).Children(func() {
			card := ui.Row().Key("card").Style(style.Grow(1), style.MinWidth(0), style.Radius(10), style.PaddingStart(9), style.PaddingEnd(14), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(title).Tooltip(where + " / " + name)
			hovered := hoverState(card)
			card.Style(style.Hover(style.Background(hoverFill(t))))
			acted := false
			card.Children(func() {
				ui.Box().Style(style.Width(tileSize), style.Height(tileSize)).Style(style.NoShrink(true), style.Radius(tileRad), style.Align(style.Center), style.Justify(style.Center), style.Background(ink.Alpha(0.04))).Children(func() {
					if it.Dir {
						ui.Icon(iconFolder).Style(style.FontSize(folderFS), style.TextColor(ink.Alpha(0.55)))
					} else {
						fileIcon(it.Path, title, fileFS)
					}
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(docName(title)).Style(style.FontSize(titleFS), style.TextColor(ink.Alpha(0.82)), style.SingleLine(true))
					ui.Text(where+" · "+strings.TrimSpace(ago(it.Deleted, now))+i18n.T("删除")).Style(style.FontSize(subFS), style.TextColor(ink.Alpha(0.55)), style.SingleLine(true))
				})
				if a.cfg.Phone {
					phoneButton(ui.Box(), "restore:"+it.ID, i18n.T("恢复 ")+name, func() {
						if consumeTap != nil && consumeTap() {
							acted = true
							return
						}
						acted = true
						a.hapticLight()
						a.restoreDeleted(it)
					}).Style(style.Width(48), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
						ui.Icon(iconUndo).Style(style.FontSize(19), style.TextColor(ink.Alpha(.78)))
					})
					return
				}
				forget := a.trashButton("forget", iconTrash, i18n.T("从列表移除 ")+name, i18n.T("只移除 ArcMD 保留的副本，系统废纸篓中的原件不受影响"), hovered)
				forget.OnClick(func() {
					acted = true
					if err := a.bin.Forget(it); err != nil {
						a.notify("清理「%s」的评论存储失败：%v", it.Name(), err)
					}
					a.library.items, a.library.err = a.bin.List(time.Now())
					a.modelChanged()
				})
				restore := a.trashButton("restore", iconUndo, i18n.T("恢复 ")+name, i18n.T("放回原处"), hovered).Style(style.Margin(0, 0, 0, 10))
				restore.OnClick(func() {
					acted = true
					a.restoreDeleted(it)
				})
			})
			card.OnClick(func() {
				if consumeTap != nil && consumeTap() {
					return
				}
				if !acted {
					a.restoreDeleted(it)
				}
			})
		})
	}
	if a.cfg.Phone {
		forgetItem := func() {
			a.hapticWarning()
			if err := a.bin.Forget(it); err != nil {
				a.notify("清理「%s」的评论存储失败：%v", it.Name(), err)
			}
			a.library.items, a.library.err = a.bin.List(time.Now())
			a.modelChanged()
		}
		phoneSwipeRow("trash-swipe:"+it.ID, a.reduceMotion, []phoneSwipeAction{
			{key: "restore:" + it.ID, label: i18n.T("恢复"), onTap: func() { a.hapticLight(); a.restoreDeleted(it) }},
			{key: "forget:" + it.ID, label: i18n.T("移除"), destructive: true, onTap: forgetItem},
		}, renderRow)
		return
	}
	renderRow(nil)
}

// trashButton is a row's hover button: shown while the row is under the
// pointer or the button has the keys.
func (a *App) trashButton(key string, icon *ui.SVG, label, tip string, rowHovered *ui.Signal[bool]) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := ui.Box().Key(key).Style(style.Width(24), style.Height(24)).Style(style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
		Focusable().Role(ui.RoleButton).Label(label).Tooltip(tip)
	b.Style(style.Hover(style.Background(hoverFill(t))))
	focus := ui.NewSignal(false)
	b.OnFocus(focus.Set)
	b.Style(style.Opacity(func() float32 { return b2f(rowHovered.Get() || focus.Get()) }))
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), style.TextColor(libraryInk(t).Alpha(0.6)))
	})
	return b
}

// dayLabel is the header of the day t was: 今天, 昨天, or its date.
func dayLabel(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	today := time.Date(y2, m2, d2, 0, 0, 0, 0, now.Location())
	day := time.Date(y1, m1, d1, 0, 0, 0, 0, t.Location())
	switch {
	case day.Equal(today):
		return i18n.T("今天")
	case day.Equal(today.AddDate(0, 0, -1)):
		return i18n.T("昨天")
	case y1 == y2:
		return t.Format(i18n.T("1月2日"))
	}
	return t.Format(i18n.T("2006年1月2日"))
}

// libraryFootButton is the library's button at the sidebar's foot: Arc's
// Library glyph, as Cra draws it (LibraryGlyph), a quiet square like the
// toolbar's buttons.
func (a *App) libraryFootButton(themeOf func() *ui.Theme) ui.Element {
	b := ui.Box().Key("library").Style(style.Width(30), style.Height(30)).Style(style.NoShrink(true), style.Radius(8), style.Cursor(style.CursorPointer)).Focusable().
		Role(ui.RoleButton).Label(i18n.T("资料库")).Tooltip(a.withKey(i18n.T("资料库"), "library")).Checked(a.library.open)
	ui.Watch(func() bool { a.watchModel(); return a.library.open }, func(open, _ bool) {
		b.Checked(open)
	})
	over := hoverState(b)
	b.Style(style.Background(func() style.Color {
		a.watchModel()
		if a.library.open || over.Get() {
			return hoverFill(themeOf())
		}
		return style.Transparent
	}))
	ui.Effect(func() {
		themeOf()
		b.Repaint()
	})
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		libraryGlyph(p, r, ui.Untrack(func() bool { return themeOf().Dark }))
	})
	return b
}

// libraryGlyph draws Arc's Library glyph centred in r: a filled box with
// a light slot near its top, and a puff of confetti rising from it, a
// cloud, a dot and a triangle. The shapes are Cra's in a 28 DIP square.
func libraryGlyph(p *ui.Painter, r ui.Rect, dark bool) {
	ink, slot := black.Alpha(0.26), white.Alpha(0.7)
	if dark {
		ink, slot = white.Alpha(0.55), black.Alpha(0.5)
	}
	x0 := r.X + (r.W-28)/2
	y0 := r.Y + (r.H-28)/2
	at := func(x, y float32) (float32, float32) { return x0 + x, y0 + y }
	// The box and its slot.
	bx, by := at(7, 13)
	p.Fill(ui.Rect{X: bx, Y: by, W: 14, H: 11}, ink, 2.5)
	sx, sy := at(11.5, 15.4)
	p.Fill(ui.Rect{X: sx, Y: sy, W: 5, H: 1.6}, slot, 0.8)
	// The cloud: one outline, so its lobes do not darken where they meet.
	cloud := &ui.Path{}
	cloud.MoveTo(at(8.6, 10))
	cloud.LineTo(at(14.9, 10))
	c1x, c1y := at(16.7, 10)
	c2x, c2y := at(16.7, 7.1)
	ex, ey := at(14.9, 7.1)
	cloud.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
	c1x, c1y = at(14.8, 3.4)
	c2x, c2y = at(10.1, 3.4)
	ex, ey = at(10.1, 6.4)
	cloud.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
	c1x, c1y = at(7.2, 6.0)
	c2x, c2y = at(6.7, 10)
	ex, ey = at(8.6, 10)
	cloud.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
	cloud.Close()
	p.FillPath(cloud, ink)
	// The dot, raised, and the triangle.
	dx, dy := at(18.3, 5)
	p.FillPath((&ui.Path{}).Circle(dx, dy, 1), ink)
	tri := &ui.Path{}
	tri.MoveTo(at(22.5, 5))
	tri.LineTo(at(24.7, 9))
	tri.LineTo(at(20.3, 9))
	tri.Close()
	p.FillPath(tri, ink)
}
