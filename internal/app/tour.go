package app

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The tour introduces the window the first time ArcMD runs with it, on a
// new installation or after an update: a scrim over the
// window with a hole round what a step is about, and a card beside it
// with a small moving picture, a few lines and the way on. The hole and
// the card glide from one step's place to the next. Nothing behind the
// scrim acts while it shows; the tour only points, it changes no space
// and no document: the theme card its step on themes opens is put away
// as it was.

// tour is the tour's state.
type tour struct {
	open bool
	step int
	// dir is the way the step was reached, which its text slides in from.
	dir int
	// since is when the step began, the clock of its picture.
	since time.Time
	// leaving fades the tour away before it closes.
	leaving bool
	// hole is the target shared by the highlight and the card.
	hole  ui.Rect
	holed bool
	// themeHeld is whether the tour holds the theme card open for its
	// step, and themeBase the colors the card opened with, which the step
	// turns round the wheel to show the window following them.
	themeHeld bool
	themeBase []string
}

// tourStep is a step: id names its picture and what it points at.
type tourStep struct {
	id, label, title string
	body             func(a *App) string
	// keys are shown as key caps under the text.
	keys func(a *App) []string
}

var tourSteps = []tourStep{
	{id: "welcome", label: "新手教程", title: "欢迎来到 ArcMD",
		body: func(*App) string {
			return i18n.T("用一分钟认识 ArcMD：空间、主题配色、左右滑动、书签、置顶和收藏。看完就可以开始写作。")
		},
		keys: func(*App) []string { return []string{i18n.T("→ 下一步"), i18n.T("Esc 跳过")} }},
	{id: "spaces", label: "空间", title: "用空间分开不同的事",
		body: func(*App) string {
			return i18n.T("每个空间是一个文件夹，有自己的文档、置顶和配色，比如「工作」和「生活」。点这里右侧的「+」新建空间，给它起名、选图标和存放位置。")
		},
		keys: func(a *App) []string { return []string{a.tourKey("palette") + i18n.T(" 新建空间…")} }},
	{id: "theme", label: "主题配色", title: "给每个空间一身颜色",
		body: func(*App) string {
			return i18n.T("这就是主题画板：把指针移到空间名称上，点右侧的「•••」选择「编辑主题颜色…」打开它。拖动圆点选 1–3 种颜色，再调强度和颗粒，整个窗口像现在这样实时预览。")
		},
		keys: func(*App) []string {
			return []string{i18n.T("跟随系统"), i18n.T("浅色"), i18n.T("深色"), i18n.T("− / + 颜色数")}
		}},
	{id: "swipe", label: "左右滑动", title: "左右轻扫，切换空间",
		body: func(*App) string {
			return i18n.T("在侧边栏上双指左右轻扫，像翻页一样换到相邻的空间，窗口的颜色跟着渐变。用键盘也可以。")
		},
		keys: func(a *App) []string {
			return []string{a.tourKey("prev-space"), a.tourKey("next-space"), "⌃1 … ⌃9"}
		}},
	{id: "bookmarks", label: "书签", title: "用书签记住读到哪儿",
		body: func(*App) string {
			return i18n.T("指针移到任意一段上，点正文右侧页边的书签图标，这一段就有了书签。目录底部列出本文档的书签，点一下跳回去；书签列表里是所有文档的书签。")
		},
		keys: func(a *App) []string {
			return []string{a.tourKey("bookmark") + i18n.T(" 添加书签"), a.tourKey("bookmarks") + i18n.T(" 书签列表"), a.tourKey("prev-bookmark") + " " + a.tourKey("next-bookmark") + i18n.T(" 跳转")}
		}},
	{id: "pins", label: "置顶", title: "把常用的文档置顶",
		body: func(*App) string {
			return i18n.T("右键文档或文件夹选择「置顶」，或者直接把它拖过分隔线。置顶的文档一直保持打开，再点回来时光标和滚动位置都还在。")
		},
		keys: func(*App) []string { return []string{i18n.T("右键 › 置顶"), i18n.T("拖过分隔线")} }},
	{id: "favorites", label: "收藏", title: "收藏，在每个空间都看得到",
		body: func(*App) string {
			return i18n.T("把文档拖到侧边栏顶部，或右键选择「添加到收藏」。收藏是全局的：无论在哪个空间，点一下磁贴就能打开它。")
		},
		keys: func(*App) []string { return []string{i18n.T("右键 › 添加到收藏"), i18n.T("拖到顶部")} }},
	{id: "done", label: "完成", title: "准备好了，开始写吧",
		body: func(*App) string {
			return i18n.T("所有功能都能在命令栏里找到。想再看一遍，在命令栏输入「新手教程」，或打开 设置 › 关于。")
		},
		keys: func(a *App) []string {
			return []string{a.tourKey("palette") + i18n.T(" 命令栏"), a.tourKey("new-doc") + i18n.T(" 新建文档")}
		}},
}

// tourKey is the command's first shortcut, as the user has it.
func (a *App) tourKey(id string) string {
	if k := a.keyLabel(id); k != "" {
		return strings.Split(k, " / ")[0]
	}
	return i18n.T("命令栏")
}

const (
	tourCardWidth = 360
	tourArtHeight = 172
	// tourHolePad is the room the hole leaves round what it shows, and
	// tourHoleRadius its corners.
	tourHolePad    = 6
	tourHoleRadius = 14
	tourGap        = 18 // between the hole and the card
	tourMargin     = 16 // between the card and the window's edges
)

var (
	// tourGlide moves the hole and the card: a spring that settles in
	// about 0.4 s with the faintest overshoot.
	tourGlide = ui.Animation{Spring: ui.SpringOptions{Mass: 1, Stiffness: 240, Damping: 29}}
	tourFade  = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}
	tourEnter = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.EaseOut}
)

// startTour shows the tour from its first step, over the sidebar as it
// is at rest: docked, with nothing else open.
func (a *App) startTour() {
	defer a.modelChanged()
	a.finishSpaceEdit()
	a.closeLibrary()
	a.palette = palette{}
	a.settingsOpen = false
	a.revealSidebar()
	a.tour = tour{open: true}
}

// endTour fades the tour away, finished or skipped; it does not show by
// itself again.
func (a *App) endTour() {
	defer a.modelChanged()
	t := &a.tour
	if !t.open || t.leaving {
		return
	}
	t.leaving = true
	if t.themeHeld {
		a.cancelSpaceForm()
		t.themeHeld = false
	}
	a.tourSeen()
	a.onTourFinishedTelemetry()
}

// tourSeen remembers that the tour was shown, which keeps it from
// showing by itself again.
func (a *App) tourSeen() {
	if !a.prefs.TourSeen {
		a.prefs.TourSeen = true
		if !a.prefsBroken {
			a.savePrefs()
		}
	}
}

// tourGo steps the tour on or back; past the last step it ends.
func (a *App) tourGo(by int) {
	defer a.modelChanged()
	t := &a.tour
	if !t.open || t.leaving {
		return
	}
	next := t.step + by
	switch {
	case next < 0:
		return
	case next >= len(tourSteps):
		a.endTour()
		return
	}
	t.step, t.dir, t.since = next, by, a.now
}

// tourTheme keeps the theme card open through the tour's step on themes,
// its colors turning slowly round the wheel so the window shows how it
// follows them, and puts it away, nothing kept, as the step is left.
func (a *App) tourTheme() {
	t := &a.tour
	sp := a.state.ActiveSpace()
	if !t.open || t.leaving || tourSteps[t.step].id != "theme" || sp == nil || a.focus {
		if t.themeHeld {
			t.themeHeld, t.themeBase = false, nil
			a.cancelSpaceForm()
		}
		return
	}
	f := &a.spaceForm
	if !t.themeHeld || !f.open || f.id != sp.ID || f.edit != "theme" {
		th := space.ThemeOf(sp)
		a.spaceForm = spaceForm{open: true, id: sp.ID, edit: "theme", name: sp.Name, icon: sp.Icon, symbol: sp.Symbol, root: sp.Root, theme: th, knob: -1}
		f.page = max(0, space.PageOf(th.Colors))
		t.themeHeld, t.themeBase = true, slices.Clone(th.Colors)
	}
	f.cardOpen = true
	if a.reduceMotion || len(t.themeBase) == 0 || len(f.theme.Colors) == 0 {
		return
	}
	// Out 50 degrees one way and the other, 7 s a turn, from where it was.
	turn := 50 * math.Sin(a.now.Sub(t.since).Seconds()/7*2*math.Pi) * math.Pi / 180
	x, y := knobAt(t.themeBase[0])
	sin, cos := float32(math.Sin(turn)), float32(math.Cos(turn))
	placeKnob(&f.theme, 0, x*cos-y*sin, x*sin+y*cos)
	a.wakeModelAfter(time.Second / 30)
}

// tourThemePreview keeps the real board beside the tour card. If neither
// side of the board has room, slide the preview to the left, scaling it
// down only when the two panels together are wider than the window.
func tourThemePreview(anchor ui.Element, place ui.Placement, build func(ui.Element)) {
	win := ui.Current().Size()
	place.EdgeMargin = tourHolePad + 4
	ui.AttachTo(anchor, place, func(card ui.Element) {
		build(card)
		card.IgnoreInput(true).AccessHidden(true).Style(style.Origin(0, .5), style.Dynamic(func() style.Attr {
			const room = tourCardWidth + tourMargin + tourGap + tourHolePad
			limit := win.Get().Width - room
			left := anchor.LayoutBounds().X + anchor.Size().Get().Width + place.Offset
			if left >= room || left+editorCardW <= limit {
				return style.Of(style.X(0), style.Scale(1))
			}
			scale := min(1, max(0, limit-tourMargin-tourHolePad)/editorCardW)
			return style.Of(style.X(limit-left-editorCardW*scale), style.Scale(scale))
		}))
	})
}

// tourMark notes where e, the part of the window called id, shows, for
// the step that points at it.
func (a *App) tourMark(id string, e ui.Element) {
	if a.tourAnchors == nil {
		a.tourAnchors = make(map[string]ui.Element)
	}
	a.tourAnchors[id] = e
	// An overlay such as the theme board can mount after the step has
	// changed. Read its bounds on the next frame even with motion off.
	if a.tour.open {
		a.modelChanged()
	}
	ui.OnCleanup(func() {
		if a.tourAnchors[id] == e {
			delete(a.tourAnchors, id)
			if a.tour.open {
				a.modelChanged()
			}
		}
	})
}

// tourTarget is what the step called id points at, in a window w by h:
// a little more than the part itself, kept inside the window. A part
// that does not show, as the sidebar's in focus mode, has none, and the
// step's card then stands alone in the middle.
func (a *App) tourTarget(id string, w, h float32) (ui.Rect, bool) {
	anchor := func(name string) ui.Rect {
		el := a.tourAnchors[name]
		if !el.Valid() {
			return ui.Rect{}
		}
		el.Size().Get() // read the bounds again after this anchor is laid out
		return el.Bounds()
	}
	var r ui.Rect
	switch id {
	case "theme":
		if r = anchor("theme-card"); r.H < 8 {
			r = anchor("theme")
		}
	case "pins":
		// With no pins in view the first visible row stands for what to pin.
		r = tourVisibleRow(a.tourAnchors["pinned"])
		if r.H < 8 {
			for _, row := range a.rows {
				if r = tourVisibleRow(row.el); r.H >= 8 {
					break
				}
			}
		}
		if r.H < 8 {
			r = anchor("swipe")
		}
	default:
		r = anchor(id)
	}
	if r.W < 8 || r.H < 8 {
		return ui.Rect{}, false
	}
	x0, y0 := max(r.X-tourHolePad, 4), max(r.Y-tourHolePad, 4)
	x1, y1 := min(r.X+r.W+tourHolePad, w-4), min(r.Y+r.H+tourHolePad, h-4)
	if x1-x0 < 8 || y1-y0 < 8 {
		return ui.Rect{}, false
	}
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// tourVisibleRow excludes the portions of the list scrolled out of view.
func tourVisibleRow(el ui.Element) ui.Rect {
	if !el.Valid() {
		return ui.Rect{}
	}
	el.Size().Get()
	r := el.Shown()
	b := el.LayoutBounds()
	r.X += b.X
	r.Y += b.Y
	return r
}

// tourPlace is where the card, cw by ch, goes in a window w by h: beside
// the target, on the first side with room for it (right, left, below,
// above), else in the target's bottom right corner; alone, in the
// middle of the window.
func tourPlace(target ui.Rect, has bool, cw, ch, w, h float32) (x, y float32) {
	clampX := func(v float32) float32 { return max(min(v, w-cw-tourMargin), tourMargin) }
	clampY := func(v float32) float32 { return max(min(v, h-ch-tourMargin), tourMargin) }
	if !has {
		return clampX((w - cw) / 2), clampY((h - ch) / 2)
	}
	midX, midY := target.X+target.W/2-cw/2, target.Y+target.H/2-ch/2
	right, bottom := target.X+target.W, target.Y+target.H
	switch {
	case right+tourGap+cw <= w-tourMargin:
		return right + tourGap, clampY(midY)
	case target.X-tourGap-cw >= tourMargin:
		return target.X - tourGap - cw, clampY(midY)
	case bottom+tourGap+ch <= h-tourMargin:
		return clampX(midX), bottom + tourGap
	case target.Y-tourGap-ch >= tourMargin:
		return clampX(midX), target.Y - tourGap - ch
	}
	return clampX(right - cw - 24), clampY(bottom - ch - 24)
}

// The scrim fills the window. Measure the card after its contents have
// wrapped, so both the very first frame and resizes use its actual height.
type tourLayout struct {
	card ui.Element
	tour *tour
}

func (*tourLayout) ContentSize() (float32, float32) { return 0, 0 }

func (l *tourLayout) Place(w, h float32) {
	cw := min(tourCardWidth, max(0, w-2*tourMargin))
	_, ch := l.card.MeasureWithin(cw, 1e30)
	ch = min(ch, max(0, h-2*tourMargin))
	x, y := tourPlace(l.tour.hole, l.tour.holed, cw, ch, w, h)
	l.card.Place(x, y, cw, ch)
}

// tourView builds the tour above everything else.
func (a *App) tourView() {
	t := &a.tour
	if !t.open {
		return
	}
	if t.since.IsZero() {
		t.since = a.now
	}

	ui.Overlay(func() {
		scrim := ui.Box().Key("tour").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).Modal().
			Role(ui.RoleDialog).Label(i18n.T("新手教程"))
		fade := ui.NewAnimated(0, tourFade)
		ui.Effect(func() { a.watchModel(); fade.Set(b2f(!t.leaving)) })
		ui.Effect(func() {
			if fade.Settled() && fade.Get() == 0 && t.leaving {
				*t = tour{}
				a.modelChanged()
			}
		})
		layout := &tourLayout{tour: t}
		scrim.Placer(layout)
		size := scrim.Size()
		x, y := ui.NewAnimated(0, tourGlide), ui.NewAnimated(0, tourGlide)
		width, height := ui.NewAnimated(0, tourGlide), ui.NewAnimated(0, tourGlide)
		holeOpen := ui.NewAnimated(0, tourFade)
		ui.Effect(func() {
			a.watchModel()
			// Size changes after layout, once even a same-sized anchor
			// (such as the space bar at the bottom) has moved.
			sz := size.Get()
			r, has := a.tourTarget(tourSteps[t.step].id, sz.Width, sz.Height)
			if has {
				if !t.holed {
					x.Jump(r.X)
					y.Jump(r.Y)
					width.Jump(r.W)
					height.Jump(r.H)
				} else {
					x.Set(r.X)
					y.Set(r.Y)
					width.Set(r.W)
					height.Set(r.H)
				}
			}
			if r != t.hole {
				t.hole, t.holed = r, has
				scrim.Relayout()
			}
			holeOpen.Set(b2f(has))
		})
		tl := tourColors(a.look)
		ui.Effect(func() {
			x.Get()
			y.Get()
			width.Get()
			height.Get()
			holeOpen.Get()
			fade.Get()
			scrim.Repaint()
		})
		scrim.Draw(func(p *ui.Painter, r ui.Rect) {
			paintTourScrim(p, r, ui.Rect{X: x.Peek(), Y: y.Peek(), W: width.Peek(), H: height.Peek()}, holeOpen.Peek(), fade.Peek(), tl, t.since, a.reduceMotion)
		})
		scrim.Children(func() {
			th := documentTheme(a.paperDark)
			card := ui.Themed(th).Key("tour-card").Role(ui.RoleGroup).
				Style(style.Radius(18), style.Background(th.Background), style.BorderWidth(1), style.BorderColor(th.Border.Alpha(0.7)),
					style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 48, Color: black.Alpha(0.3)}), style.Overflow(style.Clip),
					style.Origin(.5, .5), style.Enter(style.Y(14), style.Scale(.96)), ui.Animate(&ui.Transition{Animation: tourGlide, Pose: true, Position: true}))
			layout.card = card
			card.Children(func() {
				ui.DynamicOn(func() int { a.watchModel(); return t.step }, func(idx int) {
					step := tourSteps[idx]
					card.Label(i18n.T(step.title))
					a.tourCard(step, tl, th)
					scrim.Relayout()
				})
			})
		})
		scrim.OverlayShortcut(0, ui.KeyEscape, a.endTour).OverlayShortcut(0, ui.KeyRight, func() { a.tourGo(1) }).OverlayShortcut(0, ui.KeyLeft, func() { a.tourGo(-1) })
	})
}

// paintTourScrim dims the window r but for the hole, open of the way
// open, with a ring round it and a second ring spreading from it now and
// then; in fades the whole.
func paintTourScrim(p *ui.Painter, r, hole ui.Rect, open, in float32, tl tourLook, since time.Time, still bool) {
	dim := tl.scrimAlpha * in
	if hole.W < 1 || hole.H < 1 || open < 0.004 {
		p.Fill(r, tl.scrim.Alpha(dim), 0)
		return
	}
	path := &ui.Path{}
	path.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(r.X, r.Y+r.H).Close()
	holeContour(path, hole, tourHoleRadius)
	p.FillPath(path, tl.scrim.Alpha(dim))
	if open < 1 {
		p.Fill(hole, tl.scrim.Alpha(dim*(1-open)), tourHoleRadius)
	}
	p.Border(hole, tl.ring.Alpha(0.85*in*open), 1.5, tourHoleRadius)
	if still {
		return
	}
	// The second ring leaves every 2.2 s, spreading 12 DIPs as it fades.
	const period = 2200 * time.Millisecond
	f := float32(p.Now().Sub(since)%period) / float32(period)
	if f < 0.6 {
		k := f / 0.6
		g := 12 * (1 - (1-k)*(1-k))
		p.Border(ui.Rect{X: hole.X - g, Y: hole.Y - g, W: hole.W + 2*g, H: hole.H + 2*g},
			tl.ring.Alpha(0.45*(1-k)*in*open), 1.5, tourHoleRadius+g)
	}
	p.RepaintNext()
}

// holeContour adds the rounded rectangle r to path the other way round
// from the rectangle about it, which cuts it out.
func holeContour(path *ui.Path, r ui.Rect, radius float32) {
	rad := min(radius, r.W/2, r.H/2)
	k := rad * 0.4477 // the control points of a quarter circle, from its corner
	x0, y0, x1, y1 := r.X, r.Y, r.X+r.W, r.Y+r.H
	path.MoveTo(x0+rad, y0)
	path.CubeTo(x0+k, y0, x0, y0+k, x0, y0+rad)
	path.LineTo(x0, y1-rad)
	path.CubeTo(x0, y1-k, x0+k, y1, x0+rad, y1)
	path.LineTo(x1-rad, y1)
	path.CubeTo(x1-k, y1, x1, y1-k, x1, y1-rad)
	path.LineTo(x1, y0+rad)
	path.CubeTo(x1, y0+k, x1-k, y0, x1-rad, y0)
	path.Close()
}

// tourCard is the step's card: its picture over the space's tint, what
// the step is, its text and key caps, and the dots and buttons.
func (a *App) tourCard(step tourStep, tl tourLook, th *ui.Theme) {
	t := &a.tour
	enter := func(e ui.Element, by float32) {
		if t.step != 0 {
			e.Style(style.Enter(style.X(by*float32(t.dir)), style.Opacity(0)), ui.Animate(&ui.Transition{Animation: tourEnter, Pose: true, Opacity: true}))
		}
	}
	last := len(tourSteps) - 1
	look, since, still := a.look, t.since, a.reduceMotion
	// Let the picture give up height before the copy. In a very short
	// window the text can scroll while the controls stay in reach.
	const minArt = 46
	const footerHeight = 18 + 34 + 20
	win := ui.Current().Size()
	art := ui.Box().Key("art").Style(style.Height(tourArtHeight), style.MinHeight(minArt), style.Overflow(style.Clip))
	art.Draw(func(p *ui.Painter, r ui.Rect) { look.paint(p, r, 0, false) })
	art.Children(func() {
		pic := ui.Box().Key("art-"+step.id).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0))
		enter(pic, 10)
		id := step.id
		pic.Draw(func(p *ui.Painter, r ui.Rect) { paintTourArt(p, r, id, tl, since, still) })
		if t.step < last {
			x := ui.Box().Key("tour-skip").Style(style.Position(style.Absolute), style.Right(10), style.Top(10), style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(style.Width(26), style.Height(26)).
				Focusable().Role(ui.RoleButton).Label(i18n.T("跳过教程")).Tooltip(i18n.T("跳过教程 (Esc)"))
			x.Style(style.Background(tl.ink.Alpha(.1)), style.Hover(style.Background(tl.ink.Alpha(.2)))).Children(func() {
				ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(tl.ink.Alpha(0.8)))
			})
			x.OnClick(func() {
				a.endTour()
			})
		}
	})
	text := ui.Column().Key("text-"+step.id).Style(style.Padding(18, 22, 0, 22), style.Gap(8), style.NoShrink(true), style.Overflow(style.Scroll),
		style.MaxHeight(func() float32 { return max(0, win.Get().Height-2*tourMargin-2-minArt-footerHeight) }))
	enter(text, 18)
	text.Children(func() {
		label := i18n.T(step.label)
		if t.step > 0 && t.step < last {
			label = fmt.Sprintf("%s · %d / %d", i18n.T(step.label), t.step, last-1)
		}
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(th.Accent))
		ui.Text(i18n.T(step.title)).Style(style.FontSize(20), style.FontWeight(650))
		ui.Text(step.body(a)).Style(style.FontSize(13.5), style.LineHeight(1.65), style.TextColor(th.TextMuted))
		if step.keys != nil {
			ui.Row().Key("keys").Style(style.Gap(6), style.Padding(4, 0, 0, 0), style.Wrap(true)).Children(func() {
				for _, k := range step.keys(a) {
					ui.Box().Key(k).Style(style.Height(24), style.Padding(0, 8, 0, 8), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(th.Surface), style.BorderWidth(1), style.BorderColor(th.Border.Alpha(0.8))).Children(func() {
						ui.Text(k).Style(style.FontSize(11.5), style.TextColor(th.Text.Alpha(0.72)), style.NoWrap(true))
					})
				}
			})
		}
		if (step.id == "welcome" || step.id == "done") && a.telemetry.rec != nil && !a.telemetry.rec.FirstLaunchSent() && !telemetry.EnvDisabled() {
			on := a.telemetryEnabled()
			row := ui.Row().Key("tour-telemetry-toggle").Style(
				style.Padding(8, 10, 8, 10),
				style.Radius(10),
				style.Gap(8),
				style.Align(style.Center),
				style.Background(th.Surface.Alpha(0.75)),
				style.BorderWidth(1),
				style.BorderColor(th.Border.Alpha(0.7)),
				style.Cursor(style.CursorPointer),
			).Focusable().Role(ui.RoleCheckBox).Label(i18n.T("发送匿名使用统计"))
			row.OnClick(func() {
				a.setTelemetryEnabled(!a.telemetryEnabled())
			})
			row.Children(func() {
				boxBg := style.Transparent
				boxBorder := th.Text.Alpha(0.32)
				if on {
					boxBg = th.Accent
					boxBorder = th.Accent
				}
				ui.Box().Style(
					style.Width(16),
					style.Height(16),
					style.Radius(4.5),
					style.Background(boxBg),
					style.BorderWidth(1.5),
					style.BorderColor(boxBorder),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.NoShrink(true),
				).Children(func() {
					if on {
						ui.Icon(iconCheck).Style(style.FontSize(10.5), style.TextColor(th.AccentText))
					}
				})
				ui.Text(i18n.T("发送匿名使用统计以帮助改进 ArcMD（不含文档内容与个人信息，随时可在设置关闭）")).
					Style(style.FontSize(11.5), style.LineHeight(1.45), style.TextColor(th.TextMuted), style.Grow(1), style.MinWidth(0))
			})
		}
	})
	ui.Row().Key("foot").Style(style.NoShrink(true), style.Padding(18, 22, 20, 22), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Row().Key("dots").Style(style.Gap(5), style.Align(style.Center)).Children(func() {
			for i, s := range tourSteps {
				on := i == t.step
				dot := ui.Box().Key(i).Style(style.Height(6), style.Radius(3), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("第 ") + fmt.Sprint(i+1) + i18n.T(" 步：") + i18n.T(s.label)).
					Tooltip(i18n.T(s.label))
				width, ink := float32(6), th.Text.Alpha(0.16)
				if on {
					width, ink = 18, th.Accent
				}
				dot.Style(style.Width(width), style.Background(ink), ui.Animate(&ui.Transition{Animation: tourGlide, Size: true, Colors: true}))
				dot.OnClick(func() {
					if !on {
						a.tourGo(i - t.step)
					}
				})
			}
		})
		ui.Spacer()
		if t.step == 0 {
			tourButton("tour-back", i18n.T("跳过"), false).OnClick(func() {
				a.endTour()
			})
		} else {
			tourButton("tour-back", i18n.T("上一步"), false).OnClick(func() { a.tourGo(-1) })
		}
		next := i18n.T("下一步")
		switch t.step {
		case 0:
			next = i18n.T("开始导览")
		case last:
			next = i18n.T("开始写作")
		}
		tourButton("tour-next", next, true).AutoFocus().OnClick(func() {
			a.tourGo(1)
		})
	})
}

// tourButton is one of the card's buttons: the way on filled with the
// accent, the other quiet.
func tourButton(key, label string, primary bool) ui.Element {
	b := ui.Box().Key(key).Style(style.Height(34), style.Padding(0, 16, 0, 16), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
		Focusable().Role(ui.RoleButton).Label(label)
	ink := style.Palette.Text.Alpha(0.72)
	if primary {
		b.Style(style.Background(style.Palette.Accent), style.Hover(style.Background(style.Palette.AccentHover)), style.Pressed(style.Background(style.Palette.AccentPressed)))
	} else {
		b.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.06))))
	}
	if primary {
		ink = style.Palette.AccentText
	}
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.NoWrap(true))
	})
	return b
}
