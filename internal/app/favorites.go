package app

import (
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The favorites are the documents pinned to the top of the sidebar, as
// Arc's and Cra's (MIT) measurements of them: the same in every space,
// tiles 47 DIPs tall with 13 DIP corners and the document's icon, in as
// many columns (up to four) as keep a tile as wide as it is tall, then the
// fewest that need no more rows. A document or a tile dragged over them
// opens a slot under the pointer, the tiles after it sliding one slot
// along over 0.15 s, and letting go puts it there. Under the tiles a strip
// takes a document dropped on it ("添加到收藏"); with no favorites a card
// stands in for the tiles until its × closes it.

// Favorite tiles as Arc 1.171 draws them (Cra's FavoritesLayout and
// FavoriteTileView).
const (
	favoriteTileH  = 47
	favoriteGap    = 8
	favoriteCorner = 13
	favoriteIcon   = 20
	// favoriteCardH is the empty card's fill; the list goes 4 DIPs below.
	favoriteCardH = 93.5
)

// favoriteSlide is how the tiles move aside: fast at first, over 0.15 s,
// as Arc's do in a 60 fps capture.
var favoriteSlide = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}

// favoriteDrag is a favorite's tile being dragged to another place.
type favoriteDrag struct{ index int }

// favDrop is the slot the favorites hold open for what is dragged over
// them: a favorite (from, its index) or a document of the list (rel).
type favDrop struct {
	from int // -1 for a document of the list
	rel  string
	slot int
}

// favoriteLayout is the columns of n favorites in a grid width wide and
// the tiles' width: the most columns, up to four, that keep a tile at
// least as wide as it is tall, then the fewest that need no more rows (one
// favorite fills the row, five go 3 + 2).
func favoriteLayout(n int, width float32) (cols int, tileW float32) {
	widest := 1
	for k := 4; k >= 1; k-- {
		if (width-float32(k-1)*favoriteGap)/float32(k) >= favoriteTileH {
			widest = k
			break
		}
	}
	cols = widest
	if n > 0 {
		rows := (n + widest - 1) / widest
		cols = (n + rows - 1) / rows
	}
	return cols, (width - float32(cols-1)*favoriteGap) / float32(cols)
}

// favoriteGrid is the grid of n slots: its columns, the tiles' width and
// its height.
type favoriteGrid struct {
	n, cols  int
	tileW, h float32
}

func (a *App) gridOf(n int) favoriteGrid {
	cols, w := favoriteLayout(n, a.favoriteGridWidth())
	g := favoriteGrid{n: n, cols: cols, tileW: w}
	if rows := (n + cols - 1) / cols; rows > 0 {
		g.h = float32(rows)*favoriteTileH + float32(rows-1)*favoriteGap
	}
	return g
}

// position is where the slot i goes, on a half DIP as Arc puts each tile.
func (g favoriteGrid) position(i int) ui.Point {
	r, col := i/g.cols, i%g.cols
	x := float32(int(float32(col)*(g.tileW+favoriteGap)*2+0.5)) / 2
	return ui.Point{X: x, Y: float32(r) * (favoriteTileH + favoriteGap)}
}

// slotAt is the slot a tile dragged to (x, y) would land in: the one under
// it, a gap going to the nearer side, past the last tile the last slot.
func (g favoriteGrid) slotAt(x, y float32) int {
	if g.n == 0 {
		return 0
	}
	rows := (g.n + g.cols - 1) / g.cols
	row := min(max(int((y+favoriteGap/2)/(favoriteTileH+favoriteGap)), 0), rows-1)
	col := min(max(int((x+favoriteGap/2)/(g.tileW+favoriteGap)), 0), g.cols-1)
	return min(row*g.cols+col, g.n-1)
}

// favoritesVisible reports whether the favorites section takes space above
// the space header: whenever favorites exist, the empty hint card is still
// shown, or a drag is holding open a favorites slot.
func (a *App) favoritesVisible() bool {
	return len(a.state.Favorites) > 0 || !a.state.FavoritesHintDismissed || a.favDrop != nil
}

// acceptsFavoriteDrop reports whether d contains at least one document not yet
// in the favorites.
func (a *App) acceptsFavoriteDrop(d dragged) bool {
	for _, p := range a.dragDocsOf(d) {
		if !a.state.IsFavorite(d.space, p) {
			return true
		}
	}
	return false
}

// favorites builds the favorites: the grid and the strip under it, or the
// card standing for none. When forceStrip is true (dragging a document over
// the top bar while favorites are hidden), the drop strip opens immediately.
func (a *App) favorites(forceStrip bool, grid *ui.Memo[favoriteGrid], height *ui.Animated) {
	favs := a.state.Favorites
	drop := a.favDrop
	if len(favs) == 0 && !a.state.FavoritesHintDismissed {
		a.favStripOver = false
		a.favoritesCard()
		return
	}
	// The tiles keeping a place: all but a favorite dragged over the grid.
	resting := make([]int, 0, len(favs))
	for i := range favs {
		if drop == nil || drop.from != i {
			resting = append(resting, i)
		}
	}
	col := ui.Column().Key("favorites").Style(s.Padding(0, 10, 0, 10))
	a.tourMark("favorites", col)
	col.Children(func() {
		// The height the layout takes is the animated one, so the list
		// under the tiles slides with them rather than jumping when a slot
		// adds a row.
		box := ui.Box().Key("favorites-grid").Label(i18n.T("收藏"))
		box.Style(s.Height(height.Get))
		a.favoritesDrag(box, resting)
		dragging := false
		box.Children(func() {
			for k, i := range resting {
				slot := k
				if drop != nil && k >= drop.slot {
					slot = k + 1
				}
				if a.favoriteTile(i, favs[i], grid, slot, false) {
					dragging = true
				}
			}
			if drop != nil && drop.from >= 0 && drop.from < len(favs) {
				// The favorite dragged waits, hidden, in the open slot.
				if a.favoriteTile(drop.from, favs[drop.from], grid, drop.slot, true) {
					dragging = true
				}
			}
		})
		// A favorite's drag that ended anywhere gives its slot back.
		if drop != nil && drop.from >= 0 && !dragging {
			a.favDrop = nil
		}
		if len(favs) > 0 {
			ui.Box().Style(s.Height(4))
		}
		a.favoritesStrip(len(favs) > 0, forceStrip)
	})
}

// favoritesDrag opens a slot under a document or a favorite dragged over
// the grid box, and puts it there when let go.
func (a *App) favoritesDrag(box ui.Element, resting []int) {
	slotUnder := func(at ui.Point) int { r := box.Bounds(); return a.gridOf(len(resting)+1).slotAt(at.X-r.X, at.Y-r.Y) }
	a.trackDragCard(box)
	box.OnDrop[sidebarDrag](func(dropped sidebarDrag, at ui.Point) {
		defer a.modelChanged()
		if d, ok := dropped.(favoriteDrag); ok {
			slot := slotUnder(at)
			if a.favDrop != nil {
				slot = a.favDrop.slot
			}
			a.state.MoveFavorite(d.index, slot)
			a.saveState()
			a.favDrop = nil
			return
		}
		if d, ok := dropped.(dragged); ok {
			slot := slotUnder(at)
			if a.favDrop != nil {
				slot = a.favDrop.slot
			}
			a.dragGrab.consumed = true
			a.pinAt(d, slot)
			a.favDrop, a.listDrop = nil, nil
			return
		}
	})
	box.OnDragMove[sidebarDrag](func(over sidebarDrag, at ui.Point) {
		defer a.modelChanged()
		if d, ok := over.(favoriteDrag); ok {
			a.favDrop = &favDrop{from: d.index, slot: slotUnder(at)}
			return
		}
		if d, ok := over.(dragged); ok && len(a.dragDocsOf(d)) > 0 {
			from := a.state.FavoriteIndex(d.space, d.rel)
			a.favDrop = &favDrop{from: from, rel: d.rel, slot: slotUnder(at)}
			return
		}
	})
	box.OnDragOver[sidebarDrag](func(_ sidebarDrag, over bool) {
		if over {
			return
		}
		// A document of the list gives its slot back as it leaves; a favorite
		// keeps it open until its drag ends.
		if a.favDrop != nil && a.favDrop.rel != "" {
			a.favDrop = nil
			a.modelChanged()
		}
	})
}

// favoriteTile shows the favorite at index i in the given grid slot.
// A hidden tile is the favorite being dragged, waiting in the open slot.
// It reports whether the tile is being dragged.
func (a *App) favoriteTile(i int, f space.Favorite, grid *ui.Memo[favoriteGrid], slot int, hidden bool) bool {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.look)
	sp := a.state.Get(f.Space)
	title := vault.Title(f.Path)
	tip := title
	if sp != nil && sp != a.state.ActiveSpace() {
		tip = title + " · " + sp.Name
	}
	open := !a.updates.whatsNewOpen && a.doc != nil && a.doc.space == sp && a.doc.rel == f.Path
	position := func() ui.Point { return grid.Get().position(slot) }
	width := func() float32 { return grid.Get().tileW }
	tile := ui.Box().Key("favorite:"+f.Space+"/"+f.Path).Style(s.Position(s.Absolute),
		s.Left(func() float32 { return position().X }), s.Top(func() float32 { return position().Y }),
		s.Width(width), s.Height(favoriteTileH), s.Radius(favoriteCorner), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), ui.Animate(&ui.Transition{Animation: favoriteSlide, Position: true, Size: true})).
		Focusable().Role(ui.RoleButton).
		Label(title).Tooltip(tip).AccessSelected(open).Drag(favoriteDrag{i})

	dragging := ui.NewSignal(a.favDragging && a.favDrop != nil && a.favDrop.from == i)
	tile.OnDragging(func(on bool) {
		dragging.Set(on)
		a.favDragging = on
		if !on {
			a.favDrop = nil
		}
		a.modelChanged()
	})
	hovered := hoverState(tile)
	tile.Style(s.Background(func() s.Color { return favoriteFill(t, open, hovered.Get() && !dragging.Get()) })).Style(s.TextColor(s.Palette.Text))
	ui.Watch(func() bool { return hovered.Get() && !dragging.Get() }, func(over, _ bool) {
		if over && sp != nil {
			// The favorites' tiles sit in the sidebar's margin, so the card
			// lines up with the rows'.
			b := tile.Bounds()
			b.W = a.sidebarPaneWidth() - rowInset - b.X
			a.hoverRow(previewDoc, sp, f.Path, b)
		} else {
			a.leavePreviewRow(place{f.Space, f.Path})
		}
	})
	if open {
		tile.Style(s.BorderWidth(2), s.BorderColor(favoriteRim(t)))
	}
	tile.Style(s.Opacity(func() float32 { return b2f(!hidden && !dragging.Get()) }))
	tile.Children(func() {
		if leadingEmoji(title) != "" {
			fileIcon(f.Path, title, favoriteIcon)
			return
		}
		ui.Column().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(2), s.Padding(0, 5, 0, 5), s.MaxWidth(width)).Children(func() {
			fileIcon(f.Path, title, 16)
			ui.Text(docName(title)).Style(s.FontSize(10), s.TextColor(s.Palette.Text.Alpha(0.76)), s.SingleLine(true), s.MaxWidth(func() float32 { return max(12, width()-10) }))
		})
	})
	if sp != nil && a.renameSpace == sp.ID && a.renaming == f.Path {
		a.renameUnder(tile)
	}
	a.contextMenu(tile, func(m *editor.PopupMenu) {
		a.holdSidebarMenu()
		menuItem(m, iconColumns2, i18n.T("在分屏中打开")).Disabled(sp == nil || a.doc == nil && a.split == nil).OnClick(func() {
			a.openSplit(sp, f.Path, false, false)
		})
		menuItem(m, iconPencil, i18n.T("重命名…")).Disabled(sp == nil).OnClick(func() {
			a.renameIn(sp, f.Path)
		})
		menuItem(m, iconCopy, i18n.T("复制")).Shortcut(ui.Cmd, ui.KeyC).Disabled(sp == nil).OnClick(func() {
			a.copyEntries(sp, []string{f.Path})
		})
		menuItem(m, iconStarOff, i18n.T("从收藏中移除")).OnClick(func() {
			a.toggleFavorite(sp, f.Path)
		})
		m.Separator()
		a.copyPathMenuItems(m, sp, []string{f.Path})
		menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).Disabled(sp == nil).OnClick(func() {
			a.revealIn(sp, f.Path)
		})
	})
	tile.OnShortcut(ui.Cmd, ui.KeyC, func() {
		if sp != nil && a.renaming == "" && !c.FocusTakesText() && !a.modalBlocksSidebarKeys() {
			a.copyEntries(sp, []string{f.Path})
		}
	})
	tile.OnClick(func() {
		a.openFavorite(f)
	})
	return dragging.Get()
}

// renameUnder edits a favorite's name in a field floating under its tile,
// the tile having no room for one: Enter or leaving it keeps the name,
// Escape gives up, as in a row.
func (a *App) renameUnder(tile ui.Element) {
	c := ui.Current()
	look := previewColors(c.Theme(), a.look)
	ui.AttachTo(tile, ui.Placement{Side: ui.SideBottom, Offset: 6}, func(card ui.Element) {
		card.Key("rename-favorite").Style(s.Margin(6, 0, 6, 0), s.Width(200), s.Padding(6, 6), s.Radius(10), s.Background(look.fill), s.BorderWidth(0.5), s.BorderColor(look.outline), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: look.shadow}))
		card.Children(func() { a.renameField() })
	})
}

// favoritesStrip is the strip under the tiles: 6 DIPs of nothing (0 while
// favorites are hidden at rest), 36 saying "添加到收藏" while a document not
// pinned yet is dragged over it.
func (a *App) favoritesStrip(has, forceTarget bool) {
	baseH := float32(0)
	if has {
		baseH = 6
	}
	over := ui.NewSignal(forceTarget)
	targeted := func() bool { return forceTarget || over.Get() }
	strip := ui.Box().Key("favorites-strip").Style(s.Radius(10), s.Align(s.Center), s.Justify(s.Center))
	a.trackDragCard(strip)
	strip.OnDrop[dragged](func(d dragged, _ ui.Point) {
		if !a.acceptsFavoriteDrop(d) {
			return
		}
		a.dragGrab.consumed = true
		a.pinAt(d, len(a.state.Favorites))
		a.listDrop = nil
		a.favStripOver = false
		a.modelChanged()
	})
	strip.OnDragOver[dragged](func(d dragged, in bool) {
		t := in && a.acceptsFavoriteDrop(d)
		over.Set(t)
		a.favStripOver = forceTarget || t
	})
	strip.Style(
		s.Height(func() float32 {
			if targeted() {
				return 36
			}
			return baseH
		}),
		ui.Animate(&ui.Transition{Animation: listAnim, Height: true}),
		s.Dynamic(func() s.Attr {
			if targeted() {
				return s.Background(hoverFill(spaceTheme(a.baseTheme(ui.Current()), a.look)))
			}
			return s.Attr{}
		}),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		if targeted() {
			p.StrokeDashed(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, s.Palette.TextMuted.Alpha(0.6), 10, 1)
		}
	})
	strip.Children(func() {
		ui.Show(targeted, func() {
			ui.Text(i18n.T("添加到收藏")).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		})
	})
}

// favoritesCard is Arc's empty favorites: a card where the tiles go, a
// star badge, "拖动以添加收藏" and a line on what they are. It takes a
// dragged document, the line going solid, the fill lighter and the rest
// half faded, and its × closes it for good.
func (a *App) favoritesCard() {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.look)
	col := ui.Column().Key("favorites").Style(s.Padding(0, 10, 0, 10))
	a.tourMark("favorites", col)
	col.Children(func() {
		card := ui.Column().Key("favorites-card").Style(s.Height(favoriteCardH), s.Radius(12), s.Align(s.Center)).Label(i18n.T("收藏"))
		a.trackDragCard(card)
		card.OnDrop[dragged](func(d dragged, _ ui.Point) {
			if len(a.dragDocsOf(d)) == 0 {
				return
			}
			a.dragGrab.consumed = true
			a.pinAt(d, 0)
			a.listDrop = nil
			a.modelChanged()
		})
		over := ui.NewSignal(false)
		card.OnDragOver[dragged](func(d dragged, in bool) { over.Set(in && len(a.dragDocsOf(d)) > 0) })
		card.Children(func() {
			ui.DynamicOn(over.Get, func(targeted bool) {
				ink := s.Palette.Text
				text := s.Palette.Text
				if t.Dark {
					text = white.Alpha(0.85)
				}
				fill := white.Alpha(0.14)
				switch {
				case t.Dark && targeted:
					fill = s.Color{}
				case t.Dark:
					fill = black.Alpha(0.135)
				case targeted:
					fill = white.Alpha(0.32)
				}
				card.Style(s.Background(fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					edge := ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}
					if targeted {
						p.Border(edge, ink.Alpha(0.3), 1, 11.5)
					} else {
						p.StrokeDashed(edge, ink.Alpha(0.3), 11.5, 1)
					}
				})
				{
					content := ui.Column().Key("card-content").Style(s.Grow(1), s.AlignSelf(s.Stretch), s.Align(s.Center))
					if targeted {
						content.Style(ui.LiveOpacity(0.5))
					}
					content.Children(func() {
						star := white.Alpha(0.95)
						if t.Dark {
							star = s.RGB(40, 40, 40)
						}
						ui.Box().Style(s.Width(16), s.Height(16)).Style(s.Margin(11.75, 0, 0, 0), s.Radius(8), s.Background(ink), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Icon(iconStar).Style(s.FontSize(10), s.TextColor(star))
						})
						ui.Text(i18n.T("拖动以添加收藏")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(text), s.Margin(5.75, 0, 0, 0), s.NoWrap(true))
						ui.Text(i18n.T("收藏常用的文档，在每个空间都能一键打开")).Style(s.FontSize(11), s.LineHeight(15.0/11), s.TextColor(text.Alpha(0.7)), s.MaxWidth(150), s.Margin(3.5, 0, 0, 0), s.TextAlign(s.Center))
					})
					x := ui.Box().Key("card-close").Style(s.Position(s.Absolute), s.Right(8), s.Top(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Style(s.Width(14), s.Height(14)).
						Focusable().Role(ui.RoleButton).Label(i18n.T("关闭")).Tooltip(i18n.T("不再显示"))
					x.Children(func() {
						ui.Icon(iconX).Style(s.FontSize(10), s.TextColor(text.Alpha(0.7)))
					})
					x.OnClick(func() {
						a.state.FavoritesHintDismissed = true
						a.saveState()
					})
				}
			})
		})
		ui.Box().Style(s.Height(4))
	})
}

// isDoc reports whether rel is a document of the active space's tree.
func (a *App) isDoc(rel string) bool {
	for _, d := range a.docs {
		if d.Path == rel {
			return true
		}
	}
	return false
}

// isDocOf reports whether the row d is a document: of the active space, one
// of its listed documents; of another, a document by its name.
func (a *App) isDocOf(d dragged) bool {
	if a.foreign(d) {
		return a.state.Get(d.space) != nil && vault.IsDocument(d.rel)
	}
	return a.isDoc(d.rel)
}

// dragDocsOf returns every document in d's drag bundle (just d.rel, or all
// picked documents when d is part of a multi-selection).
func (a *App) dragDocsOf(d dragged) []string {
	var docs []string
	for _, p := range a.rawGroupFor(d.space, d.rel) {
		if a.isDocOf(dragged{d.space, p}) {
			docs = append(docs, p)
		}
	}
	return docs
}

// pinAt pins the dragged document d (and any companion picked documents),
// of its own space, among the favorites starting at index i, or moves it
// there when it is pinned already. Folders are not pinned.
func (a *App) pinAt(d dragged, i int) {
	sp := a.state.Get(d.space)
	docs := a.dragDocsOf(d)
	if sp == nil || len(docs) == 0 {
		return
	}
	at := i
	for _, rel := range docs {
		if !a.state.IsFavorite(sp.ID, rel) {
			a.state.ToggleFavorite(sp.ID, rel)
		}
		sp.PromoteExternal(rel)
		sp.Unpin(rel) // one item is pinned or a favorite, never both
		a.state.MoveFavorite(a.state.FavoriteIndex(sp.ID, rel), at)
		at = min(at+1, len(a.state.Favorites))
	}
	if len(docs) > 1 {
		a.clearPicks("")
	}
	a.saveState()
}
