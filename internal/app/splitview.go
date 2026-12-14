package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Reuse the existing Lucide panel glyph for split controls.
var iconSplit = iconSidebar

func (a *App) splitView() {
	c := ui.Current()
	type structure struct {
		group            *splitGroup
		panes            [splitLimit]*splitPane
		vertical, folded bool
		bar              ui.TitleBar
		caption          float32
	}
	ui.DynamicOn(func() structure {
		a.watchModel()
		k := structure{group: a.split, folded: a.folded(), bar: c.TitleBar().Get(), caption: max(0, a.captionWidth()-a.qa.shown)}
		if a.split != nil {
			copy(k.panes[:], a.split.panes)
			k.vertical = a.split.vertical
		}
		return k
	}, func(k structure) {
		if k.group != nil {
			a.splitLayout(k.group, k.bar, k.caption)
		}
	})
}

func (a *App) splitLayout(s *splitGroup, bar ui.TitleBar, caption float32) {
	if a.folded() {
		ui.Row().Key("split-window-bar").Style(style.Height(max(36, bar.Height)), style.Padding(0, bar.Right+caption, 0, bar.Left+4), style.Align(style.Center)).DragWindow().Children(func() {
			iconButton("sidebar", iconSidebar, i18n.T("展开侧边栏"), a.withKey(i18n.T("展开侧边栏"), "sidebar"), false).OnClick(func() {
				a.toggleSidebar()
			})
			ui.Spacer()
			a.moreMenu()
		})
	} else {
		// Left controls sit above the sidebar. Right controls need a full
		// title-bar band so they cannot cover the top pane's toolbar.
		height := float32(8)
		if bar.Right > 0 {
			height = max(height, bar.Height)
		}
		ui.Box().Style(style.Height(height)).DragWindow()
	}
	area := ui.Box().Key("split-area").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
	size := area.Size()
	panes := slices.Clone(s.panes)
	// Pane identities stay mounted as the divider moves. A short frame loop
	// drives the saved factors to their targets after a reset or a new pane.
	tick := ui.NewSignal(uint64(0))
	s.animAt = ui.Current().Now()
	animation := ui.OnFrame(func(ui.Frame) bool {
		moving := s.stepFactors()
		tick.Set(tick.Peek() + 1)
		return moving
	})
	ui.Watch(func() [splitLimit]float32 {
		a.watchModel()
		var target [splitLimit]float32
		for i, p := range panes {
			target[i] = p.factor
		}
		return target
	}, func(_, _ [splitLimit]float32) { animation.Start() })
	rects := ui.NewMemo(func() [splitLimit]ui.Rect {
		tick.Get()
		a.watchModel()
		sz := size.Get()
		total := sz.Width
		if s.vertical {
			total = sz.Height
		}
		lengths := splitVisualLengths(panes, total)
		var result [splitLimit]ui.Rect
		var pos float32
		for i, length := range lengths {
			r := ui.Rect{X: pos, W: length, H: sz.Height}
			if s.vertical {
				r = ui.Rect{Y: pos, W: sz.Width, H: length}
			}
			result[i] = r
			pos += length + splitGap
		}
		return result
	})
	area.Children(func() {
		for i, pane := range panes {
			rect := func() ui.Rect { return rects.Get()[i] }
			e := ui.Column().Key(fmt.Sprintf("pane:%p", pane)).Style(style.Position(style.Absolute), style.MinWidth(0), style.MinHeight(0),
				style.Left(func() float32 { return rect().X }), style.Top(func() float32 { return rect().Y }),
				style.Width(func() float32 { return rect().W }), style.Height(func() float32 { return rect().H }))
			e.DrawOver(func(_ *ui.Painter, _ ui.Rect) { pane.bounds = e.Bounds() })
			e.ObserveInput(func(ev ui.InputEvent) {
				if a.split == s && s.active != i && (ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText) {
					a.focusPane(i, false)
				}
			})
			reserve := float32(0)
			if !a.folded() && (s.vertical && i == 0 || !s.vertical && i == len(panes)-1) {
				reserve = caption
			}
			e.Children(func() {
				ui.DynamicOn(func() documentPresentation { return a.pagePresentation(pane.doc) }, func(documentPresentation) {
					a.splitPaneView(s, pane, i, func() float32 { return rect().W }, reserve)
				})
			})
		}
		// The divider overlaps the adjacent cards for a larger grab area.
		for i := 0; i < len(panes)-1; i++ {
			a.splitDivider(s, i, func() ui.Rect { return rects.Get()[i] }, func() []float32 {
				r := rects.Get()
				out := make([]float32, len(panes))
				for j := range panes {
					if s.vertical {
						out[j] = r[j].H
					} else {
						out[j] = r[j].W
					}
				}
				return out
			})
		}
	})
}

func (a *App) splitPaneView(s *splitGroup, pane *splitPane, index int, width func() float32, caption float32) {
	c := ui.Current()
	d := pane.doc
	card := ui.Themed(func() *ui.Theme { a.watchModel(); return a.documentTheme(a.paperDark) }).Key("card").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Radius(10), style.Overflow(style.Clip)).Label(fmt.Sprintf(i18n.T("分屏 %d"), index+1))
	card.Style(style.Dynamic(func() style.Attr {
		a.watchModel()
		t := spaceTheme(a.baseTheme(c), a.look)
		if d == nil {
			return style.Of(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: cardShadow(t)}), style.Background(splitEmpty(t)))
		}
		return style.Of(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: cardShadow(t)}))
	}))
	a.splitDropTargetFor(card, index)
	card.Children(func() {
		type barState struct {
			wide, icon, format       bool
			rel                      string
			at, history              int
			dirty, saveErr, conflict bool
			missing                  bool
			options                  uint64
			width                    int
			dark                     bool
			darkness                 int
			paperDark                bool
		}
		ui.DynamicOn(func() barState {
			a.watchModel()
			rawW := width()
			w := rawW - caption
			k := barState{
				wide: w >= 260, icon: w >= 325, format: w >= 480, at: pane.at, history: len(pane.history),
				options: a.optionsRevision, width: int(rawW), dark: a.look.Dark, darkness: int(a.look.darkness*100 + 0.5), paperDark: a.paperDark,
			}
			if d != nil {
				k.rel = d.rel
				k.dirty = d.hasUnsavedChanges()
				k.saveErr = d.saveErr != nil
				k.conflict = d.conflict
				k.missing = d.missing
			}
			return k
		},
			func(st barState) { a.paneToolbar(s, pane, index, float32(st.width), caption) })
		if d == nil {
			ui.Box().Style(style.Height(1), style.Background(style.Palette.Border.Alpha(0.4)))
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Padding(16), style.Gap(12)).Children(func() {
				ui.Icon(iconSplit).Style(style.FontSize(28), style.TextColor(style.Palette.TextMuted))
				ui.Text(i18n.T("打开另一篇文档")).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted))
				a.button("split-pick-document", i18n.T("选择文档"), sbtnSecondary, false).OnClick(func() {
					a.focusPane(index, false)
					a.openPalette()
					a.palette.pane = pane
				})
			})
		} else {
			a.documentContent(d, ui.Untrack(width)-2)
		}
	})
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if a.split == s && s.active == index {
			p.Border(r, splitFocus(spaceTheme(a.baseTheme(c), a.look)), 2, 10)
		}
	})
}

func (a *App) paneToolbar(s *splitGroup, pane *splitPane, index int, width, caption float32) {
	d := pane.doc
	run := func(fn func()) {
		if a.split == s {
			a.focusPane(index, false)
			fn()
		}
	}

	bar := ui.Row().Key("pane-toolbar").Style(style.Height(36), style.Padding(0, 5+caption, 0, 5), style.Gap(2), style.MinWidth(0), style.Align(style.Center))
	if d != nil && d.loadErr == nil && !d.isPDF() && !d.isBook() && !d.isMDZ() && !d.isDatabase() && !d.isWhiteboard() {
		a.contextMenu(bar, a.customToolbarContextMenu)
	}
	width -= caption
	over := hoverState(bar)
	full := func() bool { a.watchModel(); return s.active == index || over.Get() }
	bar.Children(func() {
		if d != nil && width >= 260 {
			iconButton("back", iconBack, fmt.Sprintf(i18n.T("分屏 %d 后退"), index+1), i18n.T("后退"), pane.at <= 0).Style(style.Width(26), style.Height(26)).OnClick(func() {
				run(func() { a.goHistory(-1) })
			})
			iconButton("forward", iconForward, fmt.Sprintf(i18n.T("分屏 %d 前进"), index+1), i18n.T("前进"), pane.at+1 >= len(pane.history)).Style(style.Width(26), style.Height(26)).OnClick(func() {
				run(func() { a.goHistory(1) })
			})
		}
		address := ui.Row().Key("pane-address").Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(0, 6, 0, 6), style.Gap(6), style.Radius(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(fmt.Sprintf(i18n.T("分屏 %d 文档路径"), index+1))
		address.Style(style.Hover(style.Background(style.Palette.Text.Alpha(0.05))))
		address.Children(func() {
			name := i18n.T("搜索或打开文档…")
			if d != nil {
				name = d.title()
				if width >= 325 {
					fileIcon(d.rel, a.iconTitle(d.space.ID, d.rel), 14)
				}
			}
			ui.Text(name).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.TextColor(style.Palette.TextMuted))
			if d != nil && (d.hasUnsavedChanges() || d.saveErr != nil || d.conflict || d.missing) {
				label := i18n.T("已修改")
				if d.saveErr != nil {
					label = i18n.T("保存失败")
				}
				if d.conflict || d.missing {
					label = i18n.T("文件冲突")
				}
				ui.Text(label).Style(style.FontSize(10), style.TextColor(style.Palette.Danger), style.NoWrap(true))
			}
		})
		address.OnClick(func() {
			run(func() { a.openPalette(); a.palette.pane = pane })
		})
		ui.Show(func() bool {
			return d != nil && full() && width >= 480 && d.loadErr == nil && (!d.source || len(a.activeToolbarItems()) > 0)
		}, func() {
			a.documentCornerWidth(d, width)
		})
		ui.Show(full, func() {
			a.iconMenuButton("options", iconSplit, fmt.Sprintf(i18n.T("分屏 %d 选项"), index+1), i18n.T("分屏选项"), false, func(m *editor.PopupMenu) { a.splitMenu(m, index) }).Style(style.Width(26), style.Height(26))
		})
		iconButton("close", iconX, fmt.Sprintf(i18n.T("关闭分屏 %d"), index+1), a.withKey(i18n.T("关闭此分屏"), "split-close"), false).Style(style.Width(26), style.Height(26)).OnClick(func() {
			a.closePane(index)
		})
	})
}

func (a *App) splitMenu(m *editor.PopupMenu, index int) {
	s := a.split
	if s == nil {
		return
	}
	a.menuKey(menuItem(m, iconPlus, i18n.T("添加分屏")), "split-add").Disabled(len(s.panes) >= splitLimit).OnClick(func() {
		a.focusPane(index, false)
		a.addSplitPane()
	})
	menuItem(m, iconExternalLink, i18n.T("从分屏中分离")).OnClick(func() {
		a.focusPane(index, false)
		a.separateSplit()
	})
	label := i18n.T("切换为上下分屏")
	if s.vertical {
		label = i18n.T("切换为左右分屏")
	}
	menuItem(m, iconColumns2, label).OnClick(func() {
		s.vertical = !s.vertical
		a.modelChanged()
	})
	menuItem(m, iconArrowLeftRight, i18n.T("均分所有分屏")).OnClick(func() {
		a.equalSplit()
	})
	menuItem(m, iconBack, i18n.T("向前移动此分屏")).Disabled(index == 0).OnClick(func() {
		a.movePane(index, index-1)
	})
	menuItem(m, iconForward, i18n.T("向后移动此分屏")).Disabled(index == len(s.panes)-1).OnClick(func() {
		a.movePane(index, index+1)
	})
	m.Separator()
	a.menuKey(menuItem(m, iconX, i18n.T("关闭此分屏")), "split-close").OnClick(func() {
		a.closePane(index)
	})
}

func (a *App) movePane(from, to int) {
	s := a.split
	if s == nil || from < 0 || to < 0 || from >= len(s.panes) || to >= len(s.panes) {
		return
	}
	a.syncSplit()
	active := s.panes[s.active]
	s.panes[from], s.panes[to] = s.panes[to], s.panes[from]
	for i, p := range s.panes {
		if p == active {
			s.active = i
		}
	}
	a.modelChanged()
}

func (a *App) splitDivider(s *splitGroup, index int, rect func() ui.Rect, sizes func() []float32) {
	c := ui.Current()
	t := c.Theme()
	handle := ui.Box().Key(fmt.Sprintf("divider-%d", index)).Style(style.Position(style.Absolute)).Focusable().Role(ui.RoleSplitter).
		Label(fmt.Sprintf(i18n.T("调整分屏 %d 大小"), index+1)).Tooltip(i18n.T("拖动调整大小；双击均分；方向键微调"))
	if s.vertical {
		handle.Style(style.Left(0)).Style(style.Top(func() float32 { r := rect(); return r.Y + r.H - 4 })).Style(style.Width(style.Fill), style.Height(splitGap+8)).Style(style.Cursor(style.CursorResizeNS))
	} else {
		handle.Style(style.Left(func() float32 { r := rect(); return r.X + r.W - 4 })).Style(style.Top(0)).Style(style.Width(splitGap+8), style.Height(style.Fill)).Style(style.Cursor(style.CursorResizeEW))
	}
	move := func(position float32, immediate bool) (snapped bool) {
		lengths := sizes()
		sum := lengths[index] + lengths[index+1]
		minLen := min(splitMinimum, sum/2)
		left := max(minLen, min(sum-minLen, position))
		if math.Abs(float64(left-sum/2)) < float64(splitSnap) {
			left = sum / 2
			snapped = true
		}
		lengths[index], lengths[index+1] = left, sum-left
		total := float32(0)
		for _, n := range lengths {
			total += n
		}
		if total > 0 {
			for i, n := range lengths {
				s.panes[i].factor = n / total
				if immediate {
					s.panes[i].shownFactor = s.panes[i].factor
					s.panes[i].shownReady = true
				}
			}
		}
		return snapped
	}
	held := ui.NewSignal(false)
	var origin ui.Point
	handle.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			lengths := sizes()
			if ev.Clicks == 2 {
				move((lengths[index+1]+lengths[index])/2, false)
				a.modelChanged()
				return
			}
			held.Set(true)
			a.splitResizing = true
			s.dragPane = s.panes[index]
			s.dragOrigin = lengths[index]
			origin = ev.Window
		case ui.PointerMove:
			if !held.Peek() {
				return
			}
			delta := ev.Window.X - origin.X
			if s.vertical {
				delta = ev.Window.Y - origin.Y
			}
			s.dragSnapped = move(s.dragOrigin+delta, true)
			a.modelChanged()
		case ui.PointerRelease, ui.PointerCancel:
			held.Set(false)
			a.splitResizing = false
			s.dragPane = nil
			s.dragSnapped = false
			a.modelChanged()
		}
	})
	for _, key := range []ui.Key{ui.KeyLeft, ui.KeyUp, ui.KeyRight, ui.KeyDown} {
		handle.OnShortcut(0, key, func() {
			by := float32(10)
			if key == ui.KeyUp || key == ui.KeyLeft {
				by = -10
			}
			move(sizes()[index]+by, false)
			a.modelChanged()
		})
	}
	handle.OnShortcut(0, ui.KeyEnter, func() {
		lengths := sizes()
		move((lengths[index+1]+lengths[index])/2, false)
		a.wakeModelAfter(0)
	})
	over := hoverState(handle)
	focus := ui.NewSignal(false)
	handle.OnFocus(focus.Set)
	alpha := ui.AnimateTo(func() float32 { return b2f(held.Get() || over.Get() || focus.Get()) }, ui.Animation{Duration: 120 * time.Millisecond})
	snappedNow := func() bool { return held.Peek() && s.dragSnapped }
	ui.Effect(func() { alpha.Get(); held.Get(); handle.Repaint() })
	handle.Draw(func(p *ui.Painter, r ui.Rect) {
		w, h := float32(4), float32(36)
		if s.vertical {
			w, h = h, w
		}
		gripCol := splitGrip(t).Alpha(alpha.Peek())
		if snappedNow() {
			gripCol = style.Palette.Accent
		}
		p.Fill(ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}, gripCol, 2)
	})
	ui.Show(held.Get, func() {
		pillText := func() string {
			lengths := sizes()
			pct := int(math.Round(float64(lengths[index] * 100 / max(1, lengths[index]+lengths[index+1]))))
			return fmt.Sprintf("%d%% · %d%%", pct, 100-pct)
		}
		hb := handle.Bounds()
		ui.Overlay(func() {
			scrim := a.pageStyle(a.paperDark)
			pill := ui.Box().Key(fmt.Sprintf("split-pill-%d", index)).Style(style.Position(style.Absolute), style.Left(hb.X+hb.W/2-38), style.Top(hb.Y+hb.H/2-12), style.Height(24), style.MinWidth(76), style.Padding(0, 8, 0, 8), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(scrim.Scrim))
			if snappedNow() {
				pill.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.9)))
			}
			pill.Children(func() {
				ui.Text(pillText).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(scrim.OnScrim), style.NoWrap(true))
			})
		})
	})
}

// A document dragged from the sidebar opens at the nearest page edge.
// This is a view operation; the document's file and sidebar position stay put.
func (a *App) splitDropTarget(target ui.Element) { a.splitDropTargetFor(target, -1) }
func (a *App) splitDropTargetFor(target ui.Element, index int) {
	a.trackDragCard(target)
	c := ui.Current()
	apply := func(d dragged, at ui.Point, ok bool) {
		var docRels []string
		for _, p := range a.rawGroupFor(d.space, d.rel) {
			if vault.IsDocument(p) {
				docRels = append(docRels, p)
			}
		}
		if len(docRels) == 0 {
			return
		}
		r := target.Bounds()
		x, y, _ := target.WindowToLocal(at.X, at.Y)
		var targetDoc *document
		if index >= 0 && a.split != nil && index < len(a.split.panes) {
			targetDoc = a.split.panes[index].doc
		} else if a.split == nil {
			targetDoc = a.doc
		}
		if targetDoc != nil && targetDoc.isWhiteboard() && !targetDoc.boardReadOnly &&
			r.W > 180 && r.H > 180 && x > 72 && x < r.W-72 && y > 72 && y < r.H-72 {
			if ok {
				a.dragGrab.consumed = true
				if index >= 0 {
					a.focusPane(index, false)
				}
				for k, rel := range docRels {
					a.boardDropDocCard(targetDoc, x+float32(k*20), y+float32(k*20), d.space, rel)
				}
				if len(docRels) > 1 {
					a.clearPicks("")
				}
				return
			}
			fill, rim := splitDropColors(c.Theme())
			target.DrawOver(func(p *ui.Painter, r ui.Rect) {
				cw, ch := float32(204), float32(66)
				cx := max(r.X+16, min(r.X+r.W-16-cw, r.X+x-cw/2))
				cy := max(r.Y+16, min(r.Y+r.H-16-ch, r.Y+y-ch/2))
				card := ui.Rect{X: cx, Y: cy, W: cw, H: ch}
				p.Fill(card, fill, 10)
				p.StrokeDashed(card, rim, 10, 1.5)
				sp := ui.Span{Text: i18n.T("松手生成文档关联卡"), Style: style.Of(style.FontSize(12.5), style.FontWeight(600), style.Font("system-ui"), style.TextColor(rim))}
				tw, th := textlayout.ShapeRichText([]ui.Span{sp}, style.Of(), cw-16).Size()
				p.RichText(card.X+(card.W-tw)/2, card.Y+(card.H-th)/2, cw-16, sp)
			})
			return
		}
		vertical := min(y, r.H-y) < min(x, r.W-x)
		if a.split != nil {
			vertical = a.split.vertical
		}
		leading := x < r.W/2
		if vertical {
			leading = y < r.H/2
		}
		if ok {
			a.dragGrab.consumed = true
			if index >= 0 {
				a.focusPane(index, false)
			}
			sp := a.state.Get(d.space)
			for _, rel := range docRels {
				if a.split != nil && len(a.split.panes) >= splitLimit {
					break
				}
				a.openSplit(sp, rel, leading, vertical)
			}
			if len(docRels) > 1 {
				a.clearPicks("")
			}
			return
		}
		fill, rim := splitDropColors(c.Theme())
		target.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if vertical {
				r.H /= 2
				if !leading {
					r.Y += r.H
				}
			} else {
				r.W /= 2
				if !leading {
					r.X += r.W
				}
			}
			r.X += 8
			r.Y += 8
			r.W -= 16
			r.H -= 16
			p.Fill(r, fill, 10)
			p.Border(r, rim, 1.5, 10)
		})
	}
	clear := func() { target.DrawOver(nil); target.Repaint() }
	target.OnDragMove(func(d dragged, at ui.Point) { clear(); apply(d, at, false); target.Repaint() }).OnDragOver(func(_ dragged, in bool) {
		if !in {
			clear()
		}
	}).OnDrop(func(d dragged, at ui.Point) { clear(); apply(d, at, true); a.modelChanged() })

}

func (a *App) splitSidebarRow(sp *space.Space, live bool) {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.columnLook(sp))
	s := a.session(sp.ID).split
	if s == nil || len(s.panes) < 2 {
		return
	}
	row := ui.Row().Key("split-row").Style(style.Height(a.sidebarRowHeight()), style.Padding(4), style.Gap(4), style.Radius(a.sidebarRowRadius()), style.Margin(2, 0, 4, 0))
	if a.split == s {
		row.Style(style.Background(glass(t)))
	} else if live {
		row.Style(style.Hover(style.Background(hoverFill(t))))
	}
	row.Children(func() {
		for i, p := range slices.Clone(s.panes) {
			if i > 0 {
				ui.Box().Style(style.Width(1), style.Height(18), style.AlignSelf(style.Center), style.Background(separator(t)))
			}
			name := i18n.T("新分屏")
			if p.doc != nil {
				name = p.doc.title()
			}
			cell := ui.Row().Key(fmt.Sprintf("pane:%p", p)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(0, 4, 0, 4), style.Gap(4), style.Radius(6), style.Align(style.Center)).Focusable().Role(ui.RoleButton).Label(fmt.Sprintf(i18n.T("打开分屏 %d：%s"), i+1, name)).Tooltip(name)
			if live {
				cell.Style(style.Cursor(style.CursorPointer))
			}
			if a.split == s && s.active == i {
				cell.Style(style.Background(hoverFill(t)))
			}
			cell.Children(func() {
				if p.doc != nil {
					fileIcon(p.doc.rel, a.iconTitle(p.doc.space.ID, p.doc.rel), 14)
				} else {
					ui.Icon(iconSplit).Style(style.FontSize(14))
				}
				ui.Text(name).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
			if live {
				a.contextMenu(cell, func(m *editor.PopupMenu) {
					a.holdSidebarMenu()
					if a.split == s {
						a.splitMenu(m, i)
					} else {
						menuItem(m, iconColumns2, i18n.T("打开分屏组")).OnClick(func() { a.restoreSplit(s, i) })
					}
				})
			}
			cell.OnClick(func() {
				if !live {
					return
				}
				if a.split == s {
					a.focusPane(i, true)
				} else {
					a.restoreSplit(s, i)
				}
			})
		}
	})
}
