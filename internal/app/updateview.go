package app

import (
	_ "embed"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/community-qr.jpg
var communityQRBytes []byte

var communityQRBitmap = sync.OnceValue(func() *ui.Bitmap {
	bm, err := ui.DecodeBitmap(communityQRBytes)
	if err != nil {
		panic(err)
	}
	return bm
})

//go:embed assets/sponsor-qr.png
var sponsorQRBytes []byte

var sponsorQRBitmap = sync.OnceValue(func() *ui.Bitmap {
	bm, err := ui.DecodeBitmap(sponsorQRBytes)
	if err != nil {
		panic(err)
	}
	return bm
})

// The update banners, toast and window, ported from Cra's UpdateBanner,
// ShinyToast and UpdaterWindow (MIT) with their measurements of Arc 1.171:
//
//   - Ready ("更新已准备就绪！" / "点击重新启动", or "ArcMD 有新版本"): a 56
//     DIP card above the spaces, title 13 semibold and subtitle 11, a 40×37
//     heart with a download arrow knocked out of it 10 from the right. The
//     arrow lifts, dips and springs back while a heart-shaped ripple grows
//     to 129% and fades (Arc's 2 s timing); it plays when the card appears
//     and loops while it is hovered.
//   - Updated ("ArcMD 已更新！"): a 166 DIP card, title 14 medium with
//     twinkling sparkles, a ✕, and four rows with an icon on a faint tile
//     and a drawn arrow. It pops in with a slight tilt that settles.
//   - The toast says the ready card's news at the top right of the page
//     while the sidebar is hidden, with its button and a ✕.
//   - The update window: the name and version, a status line or the
//     release notes, and one wide button.

const (
	readyCardHeight   = 56
	updatedCardHeight = 166
	// heartCycle is one beat of the heart, Arc's 120 frames at 60 fps.
	heartCycle = 2 * time.Second
	// heartDelay holds the first beat until the card has slid in.
	heartDelay = 250 * time.Millisecond
)

// bannerEnter is the ready card sliding up from under the spaces.
var bannerEnter = ui.Animation{Duration: 350 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.9, 0.3, 1)}

// updateBanner is the banner above the spaces at the foot of the sidebar.
func (a *App) updateBanner() {
	type content struct {
		ready, found, updated string
		dismissed             bool
		dark                  bool
	}
	ui.DynamicOn(func() content {
		a.watchModel()
		u := &a.updates
		return content{u.ready, u.found, u.updatedTo, u.dismissed, a.look.Dark}
	}, func(content) { a.updateBannerContent() })
}
func (a *App) updateBannerContent() {
	u := &a.updates
	n := a.updateNotice()
	kind := ""
	switch {
	case n != nil:
		kind = "ready"
	case u.updatedTo != "":
		kind = "updated"
	}
	if kind != u.shown {
		u.shown, u.shownSince = kind, a.now
	}
	if kind == "" {
		return
	}
	bl := bannerColors(a.look)
	entering := a.now.Sub(u.shownSince) < time.Millisecond
	ui.Column().Key("update-banner").Style(style.Padding(0, 8, 0, 8)).Children(func() {
		if n != nil {
			a.readyCard(*n, bl, entering)
		} else {
			a.updatedCard(bl, entering)
		}
	})
	if entering {
		a.wakeModelAfter(time.Second / 60)
	}
}

// bannerCard is a banner's card: its graded fill, hover and corners.
func bannerCard(key string, height float32, bl bannerLook) ui.Element {
	card := ui.Box().Key(key).Style(style.Height(height), style.Radius(11), style.Overflow(style.Clip))

	// Arc's fill falls 0.15% a DIP across and 0.05% a DIP down from the
	// top-left corner: nearly across, a little down.
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		f := bl.fill
		if p.Hovered() {
			f = bl.hover
		}
		p.FillGradient(r, ui.LinearGradient{From: f[0], To: f[1], Angle: 108}, 11)
	})
	return card
}

// readyCard says a new version is downloaded, or out.
func (a *App) readyCard(n update.Notice, bl bannerLook, entering bool) {
	u := &a.updates
	card := bannerCard("update-ready", readyCardHeight, bl).Style(style.Cursor(style.CursorPointer)).
		Focusable().Role(ui.RoleButton).Label(n.Title() + "，" + n.Subtitle()).Tooltip(n.Subtitle())
	if entering {
		card.Style(style.Enter(style.Y(14)), ui.Animate(&ui.Transition{Animation: bannerEnter, Pose: true}))
	}
	hovered := hoverState(card)
	start := u.shownSince.Add(heartDelay)
	still := a.reduceMotion
	heart := bl.heart
	card.Children(func() {
		ui.Column().Style(style.Position(style.Absolute), style.Left(10), style.Top(11.5), style.Right(56), style.Gap(2)).Children(func() {
			ui.Text(n.Title()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(bl.title), style.SingleLine(true))
			ui.Text(n.Subtitle()).Style(style.FontSize(11), style.TextColor(bl.secondary), style.SingleLine(true))
		})
		ui.Box().Key("heart").Style(style.Position(style.Absolute), style.Right(10), style.Top((readyCardHeight-37)/2)).Style(style.Width(40), style.Height(37)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				t := p.Now().Sub(start)
				if hovered.Peek() && t >= heartCycle {
					t %= heartCycle
				}
				if still || t < 0 || t >= heartCycle {
					if t < 0 && !still {
						p.RepaintAfter(-t)
					}
					t = 0
				} else {
					p.RepaintNext()
				}
				paintUpdateHeart(p, r, heart, float32(t.Seconds()/heartCycle.Seconds()))
			})
		ui.Show(hovered.Get, func() {
			closeX := ui.Box().Key("dismiss").Style(style.Position(style.Absolute), style.Right(4), style.Top(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(style.Width(14), style.Height(14)).
				Role(ui.RoleButton).Label(i18n.T("关闭")).Tooltip(i18n.T("关闭"))
			closeX.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(10), style.TextColor(bl.tertiary))
			})
			closeX.OnClick(func() {
				a.dismissBanner()
				return
			})
		})
	})
	card.OnClick(func() {
		a.actOnNotice(n)
	})
}

// updatedCard says this launch runs the new version.
func (a *App) updatedCard(bl bannerLook, entering bool) {
	u := &a.updates
	card := bannerCard("update-done", updatedCardHeight, bl).Style(style.Origin(0.5, 0.5))
	if entering {
		card.Style(style.Enter(style.Scale(.9), style.Rotate(-2.9)), ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: ui.SpringOptions{Mass: 1, Stiffness: 220, Damping: 16}}, Pose: true}))
	}
	cardHovered := hoverState(card)
	title := i18n.T("ArcMD 已更新！")
	since := u.shownSince
	still := a.reduceMotion
	card.Children(func() {
		ui.Text(title).Style(style.Position(style.Absolute), style.Left(12), style.Top(9.5), style.FontSize(14), style.FontWeight(500), style.TextColor(bl.title), style.SingleLine(true)).
			DrawOver(func(p *ui.Painter, r ui.Rect) { paintSparkles(p, r, bl.accent, since, still, cardHovered.Peek()) })
		closeX := ui.Box().Key("dismiss").Style(style.Position(style.Absolute), style.Right(10), style.Top(12), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(style.Width(14), style.Height(14)).
			Role(ui.RoleButton).Label(i18n.T("关闭")).Tooltip(i18n.T("关闭"))
		closeX.Children(func() {
			ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(bl.tertiary))
		})
		closeX.OnClick(func() {
			a.dismissBanner()
			return
		})
		version := u.updatedTo
		for i, row := range []struct {
			key, label string
			icon       *ui.SVG
			role       ui.AccessRole
			act        func()
		}{
			{"whats-new", i18n.T("新功能"), iconHeart, ui.RoleButton, func() { a.openWhatsNew(version) }},
			{"star", i18n.T("在 GitHub 上点星"), iconStar, ui.RoleLink, func() { a.openUpdatePage(update.Repository) }},
			{"community", i18n.T("进入交流群"), iconUsers, ui.RoleButton, a.openCommunityGroup},
			{"sponsor", i18n.T("请作者喝杯咖啡"), iconCoffee, ui.RoleButton, a.openSponsor},
		} {
			r := ui.Row().Key(row.key).Style(style.Position(style.Absolute), style.Left(4), style.Right(4), style.Top(49.4+float32(i)*31.7-15), style.Height(30), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(row.role).Label(row.label)
			hovered := hoverState(r)
			icon := func() style.Color {
				if hovered.Get() {
					return bl.hoverIcon
				}
				return bl.icon
			}
			ink := func() style.Color {
				if hovered.Get() {
					return bl.title
				}
				return bl.secondary
			}
			r.Children(func() {
				ui.Box().Style(style.Margin(0, 0, 0, 8.6), style.Radius(5), style.Background(bl.tile), style.Align(style.Center), style.Justify(style.Center)).Style(style.Width(21), style.Height(21)).Children(func() {
					ui.Icon(row.icon).Style(style.FontSize(12.75), style.TextColor(icon))
				})
				ui.Text(row.label).Style(style.Margin(0, 0, 0, 8.4), style.FontSize(13), style.FontWeight(500), style.TextColor(ink), style.SingleLine(true))
				ui.Box().Style(style.Margin(0, 0, 0, 5.5)).Style(style.Width(12), style.Height(10.25)).Draw(func(p *ui.Painter, r ui.Rect) {
					paintRowArrow(p, r, ink())
				})
			})
			r.OnClick(func() {
				row.act()
			})
		}
	})
}

// paintRowArrow is the updated card's arrow, larger than the font's →:
// 12 × 10.25 with a 1.5 stroke.
func paintRowArrow(p *ui.Painter, r ui.Rect, c style.Color) {
	const mid, arm = 5.125, 4.375
	path := &ui.Path{} // round caps and joins are the default
	path.MoveTo(r.X+0.75, r.Y+mid).LineTo(r.X+11.25, r.Y+mid)
	path.MoveTo(r.X+11.25-arm, r.Y+mid-arm).LineTo(r.X+11.25, r.Y+mid).LineTo(r.X+11.25-arm, r.Y+mid+arm)
	p.StrokePath(path, 1.5, c)
}

// sparkles are the stars around the updated card's title, as fractions of
// the box from the card's 4 DIP to the big star, their sizes, and when
// each starts to twinkle.
var sparkles = []struct {
	x, y, size float32
	delay      time.Duration
}{
	{1.0, 0.2333, 8, 0},
	{0.06, 0.88, 2.5, 500 * time.Millisecond},
	{0.42, 0.12, 2, 900 * time.Millisecond},
	{0.62, 0.84, 1.8, 1300 * time.Millisecond},
	{0.24, 0.1, 1.6, 250 * time.Millisecond},
}

const sparkleIntro = 3200 * time.Millisecond

// paintSparkles draws the four-point stars that twinkle in turn around the
// title r (Arc's SparklesView): each pulses in scale and opacity on its own
// delay, 1.6 s a pulse. The big one's center sits 6.4 past the title.
func paintSparkles(p *ui.Painter, r ui.Rect, color style.Color, since time.Time, still, hovered bool) {
	box := ui.Rect{X: r.X - 8, Y: r.Y + r.H/2 - 18, W: r.W + 8 + 6.4 + 4, H: 36}
	now := p.Now()
	animating := !still && (hovered || now.Sub(since) < sparkleIntro)
	for _, s := range sparkles {
		k := float32(1)
		if animating {
			t := now.Sub(since) - s.delay
			if t > 0 {
				f := float64(t%(1600*time.Millisecond)) / float64(1600*time.Millisecond)
				// Out and back, eased: 0 at the ends, 1 halfway.
				k = float32(0.5 - 0.5*math.Cos(2*math.Pi*f))
			} else {
				k = 0
			}
		}
		scale, alpha := 0.75+0.25*k, 0.55+0.45*k
		size := s.size * scale
		cx, cy := box.X+box.W*s.x-s.size/2, box.Y+box.H*s.y
		star(p, cx, cy, size, color.Alpha(alpha*float32(color.A)/255))
	}
	if animating {
		p.RepaintNext()
	}
}

// star fills a four-point star with concave sides, size across.
func star(p *ui.Painter, cx, cy, size float32, c style.Color) {
	r := size / 2
	k := r * 0.1
	path := &ui.Path{}
	path.MoveTo(cx, cy-r)
	path.QuadTo(cx+k, cy-k, cx+r, cy)
	path.QuadTo(cx+k, cy+k, cx, cy+r)
	path.QuadTo(cx-k, cy+k, cx-r, cy)
	path.QuadTo(cx-k, cy-k, cx, cy-r)
	path.Close()
	p.FillPath(path, c)
}

// The heart is drawn in Arc's 247 × 229 design box: its top cleft at
// (123.5, 36), its point at (123.5, 229).
var heartBox = [2]float32{247, 229}

// heartSegments are the heart's outline, as cubic segments from its point
// round the left lobe and back: start, two controls, end.
var heartSegments = [][4][2]float32{
	{{123.5, 229}, {62, 184}, {0, 136}, {0, 72}},
	{{0, 72}, {0, 30}, {28, 0}, {66, 0}},
	{{66, 0}, {94, 0}, {114, 16}, {123.5, 36}},
	{{123.5, 36}, {133, 16}, {153, 0}, {181, 0}},
	{{181, 0}, {219, 0}, {247, 30}, {247, 72}},
	{{247, 72}, {247, 136}, {185, 184}, {123.5, 229}},
}

// heartContour adds the heart, through at, to path; reverse runs it the
// other way round, which cuts it out of a shape drawn the first way.
func heartContour(path *ui.Path, at func(x, y float32) (float32, float32), reverse bool) {
	if !reverse {
		path.MoveTo(at(heartSegments[0][0][0], heartSegments[0][0][1]))
		for _, s := range heartSegments {
			c1x, c1y := at(s[1][0], s[1][1])
			c2x, c2y := at(s[2][0], s[2][1])
			x, y := at(s[3][0], s[3][1])
			path.CubeTo(c1x, c1y, c2x, c2y, x, y)
		}
		path.Close()
		return
	}
	last := heartSegments[len(heartSegments)-1]
	path.MoveTo(at(last[3][0], last[3][1]))
	for i := len(heartSegments) - 1; i >= 0; i-- {
		s := heartSegments[i]
		c1x, c1y := at(s[2][0], s[2][1])
		c2x, c2y := at(s[1][0], s[1][1])
		x, y := at(s[0][0], s[0][1])
		path.CubeTo(c1x, c1y, c2x, c2y, x, y)
	}
	path.Close()
}

// arrowOutline is the download arrow knocked out of the heart, dy design
// units below its resting place: a 17-unit stroke, round capped and
// joined, its stem from 73 to the head, its head from (85, 123.5) down to
// the tip at (123.5, 155) and up to (162, 123.5), as Cra measures Arc's.
// The outline runs the other way round from heartSegments, so that filling
// both together leaves the arrow empty.
func arrowOutline(dy float32) [][2]float32 {
	const (
		cx   = 123.5
		half = 8.5
		top  = 73
		tipY = 155
		armY = 123.5
		lx   = 85
		rx   = 162
	)
	// The arms' directions from the tip and their normals.
	l := float32(math.Hypot(rx-cx, tipY-armY))
	ux, uy := (rx-cx)/l, (armY-tipY)/l // up the right arm
	var pts [][2]float32
	add := func(x, y float32) { pts = append(pts, [2]float32{x, y + dy}) }
	arc := func(x, y float32, from, to float64) {
		const steps = 8
		for i := 0; i <= steps; i++ {
			a := from + (to-from)*float64(i)/steps
			add(x+half*float32(math.Cos(a)), y+half*float32(math.Sin(a)))
		}
	}
	// Where the stem's sides meet the arms' inner edges.
	inner := func(side float32) (float32, float32) {
		// The inner edge of the arm on side (+1 right, -1 left) runs from
		// the tip, shifted toward the stem, along the arm.
		nx, ny := -uy*side, ux*side // perpendicular, toward the stem
		if ny > 0 {
			nx, ny = -nx, -ny
		}
		ox, oy := cx+half*nx, tipY+half*ny
		dx, dy := ux*side, uy
		s := (cx + side*half - ox) / dx
		return cx + side*half, oy + dy*s
	}
	rad := func(x, y float32) float64 { return math.Atan2(float64(y), float64(x)) }
	inR, inL := rad(-uy, -ux), rad(uy, -ux) // the arms' inner normals (up, toward the stem)
	outR, outL := rad(uy, ux), rad(-uy, ux) // and outer ones (down)
	if outR < 0 {
		outR += 2 * math.Pi
	}
	// Clockwise on screen: over the stem's cap, down its right side, out
	// along the right arm and round its end, back under it, round the tip,
	// out under the left arm and round its end, back along its top, up the
	// stem's left side.
	arc(cx, top, math.Pi, 2*math.Pi)
	add(inner(1))
	add(rx+half*float32(math.Cos(inR)), armY+half*float32(math.Sin(inR)))
	arc(rx, armY, inR+2*math.Pi, outR+2*math.Pi)
	arc(cx, tipY, outR, outL)
	arc(lx, armY, outL, inL+2*math.Pi)
	add(inner(-1))
	// Reverse: the heart runs the other way.
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
	return pts
}

// heartKeys are the arrow's offsets through a beat: it lifts 10 units by
// frame 15, dips 17.5 below its rest by 45 and is home by 80, each step
// on its own curve (Arc's update-heart-animation).
var heartKeys = []struct {
	at, dy float32
	ease   ui.Easing
}{
	{0, 0, nil},
	{15.0 / 120, -10, ui.CubicBezier(0.333, 0, 0.288, 1)},
	{45.0 / 120, 17.5, ui.CubicBezier(0.522, 0, 0.29, 1)},
	{80.0 / 120, 0, ui.CubicBezier(0.333, 0, 0.066, 1)},
	{1, 0, ui.Linear},
}

var (
	rippleGrow = ui.CubicBezier(0.245, 0, 0.671, 1)
	rippleFade = ui.CubicBezier(0.167, 0, 0.357, 1)
)

// heartPose is the arrow's offset and the ripple's scale and opacity at f,
// from 0 to 1 of a beat.
func heartPose(f float32) (dy, scale, alpha float32) {
	for i := 1; i < len(heartKeys); i++ {
		a, b := heartKeys[i-1], heartKeys[i]
		if f <= b.at {
			k := b.ease((f - a.at) / (b.at - a.at))
			dy = a.dy + (b.dy-a.dy)*k
			break
		}
	}
	// The ripple grows from 100% to 129% and fades from 80% between
	// frames 26 and 107.
	const from, to = 26.0 / 120, 107.0 / 120
	switch {
	case f <= from:
		scale, alpha = 1, 0.8
	case f >= to:
		scale, alpha = 1.29, 0
	default:
		k := (f - from) / (to - from)
		scale, alpha = 1+0.29*rippleGrow(k), 0.8*(1-rippleFade(k))
	}
	if f <= 0 {
		alpha = 0 // at rest, no ripple
	}
	return dy, scale, alpha
}

// paintUpdateHeart draws the heart with its arrow knocked out, and the
// ripple, at f of a beat, fitted into r.
func paintUpdateHeart(p *ui.Painter, r ui.Rect, color style.Color, f float32) {
	s := min(r.W/heartBox[0], r.H/heartBox[1])
	ox, oy := r.X+(r.W-heartBox[0]*s)/2, r.Y+(r.H-heartBox[1]*s)/2
	dy, scale, alpha := heartPose(f)
	if alpha > 0 {
		// The ripple: a band along the heart's edge, the heart less a 75%
		// heart, grown about the heart's middle.
		const mx, my = 123.5, 114.5
		at := func(k float32) func(x, y float32) (float32, float32) {
			return func(x, y float32) (float32, float32) {
				return ox + (mx+(x-mx)*k*scale)*s, oy + (my+(y-my)*k*scale)*s
			}
		}
		band := &ui.Path{}
		heartContour(band, at(1), false)
		heartContour(band, at(0.75), true)
		p.FillPath(band, color.Alpha(alpha*float32(color.A)/255))
	}
	at := func(x, y float32) (float32, float32) { return ox + x*s, oy + y*s }
	heart := &ui.Path{}
	heartContour(heart, at, false)
	for i, pt := range arrowOutline(dy) {
		if i == 0 {
			heart.MoveTo(at(pt[0], pt[1]))
		} else {
			heart.LineTo(at(pt[0], pt[1]))
		}
	}
	heart.Close()
	p.FillPath(heart, color)
}

// toastSpring is the toast springing in from its top, ω = 2π / 0.3 s with
// a damping ratio of 0.67: Arc's 4% overshoot.
var toastSpring = ui.Animation{Spring: ui.SpringOptions{Mass: 1, Stiffness: 440, Damping: 28}}

// updateToast says the banner's news at the top right of the page (Cra's
// update toast), until its ✕ or its button.
func (a *App) updateToast() {
	type toastKey struct {
		show   bool
		notice update.Notice
		dark   bool
		focus  bool
	}
	ui.DynamicOn(func() toastKey {
		a.watchModel()
		n := a.updates.toast
		if n == nil {
			return toastKey{}
		}
		return toastKey{show: true, notice: *n, dark: a.look.Dark, focus: a.focus}
	}, func(k toastKey) {
		if k.show {
			a.updateToastContent(k.notice)
		}
	})
}
func (a *App) updateToastContent(n update.Notice) {
	c := ui.Current()
	u := &a.updates

	tl := toastColors(a.look)
	bl := bannerColors(a.look)
	top := float32(8)
	if !a.focus {
		top += max(c.TitleBar().Get().Height, 46)
	}
	ui.Overlay(func() {
		pill := ui.Row().Key("update-toast").Style(style.Position(style.Absolute), style.Right(8+9), style.Top(top), style.Height(42), style.Radius(10), style.PaddingStart(12), style.PaddingEnd(8), style.Gap(10), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(tl.outline), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: black.Alpha(0.12)})).Style(style.Origin(0.5, 0)).
			Role(ui.RoleStatus).Label(n.ToastTitle())
		pill.Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{From: tl.top, To: tl.bottom, Angle: 180}, 10)
		})
		pill.Style(style.Enter(style.Scale(.4)), ui.Animate(&ui.Transition{Animation: toastSpring, Pose: true}))
		pill.Children(func() {
			heart := bl.heart
			ui.Box().Key("toast-heart").Style(style.Width(18), style.Height(17), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				paintUpdateHeart(p, r, heart, 0)
			})
			ui.Text(n.ToastTitle()).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(tl.text), style.SingleLine(true))
			b := ui.Box().Key("act").Style(style.Height(26), style.Padding(0, 10, 0, 10), style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Role(ui.RoleButton).Label(n.Button())
			b.Style(style.Background(tl.text.Alpha(.1)), style.Hover(style.Background(tl.text.Alpha(.16)))).Children(func() {
				ui.Text(n.Button()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(tl.text), style.NoWrap(true))
			})
			x := ui.Box().Key("close").Style(style.Width(26), style.Height(26)).Style(style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Role(ui.RoleButton).Label(i18n.T("关闭")).Tooltip(i18n.T("关闭"))
			x.Style(style.Hover(style.Background(tl.text.Alpha(0.1))))
			x.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(tl.text))
			})
			b.OnClick(func() {
				a.actOnNotice(n)
			})
			x.OnClick(func() {
				u.toast = nil
				a.modelChanged()
			})
		})
	})
}

// updateWindowView is the update window (Arc's UpdaterWindowController, as
// Cra measures it): ArcMD's name and version, what the updater is doing,
// and one wide button, with "以后再说" under it when there is a choice.
func (a *App) updateWindowView() {
	u := &a.updates
	if !u.window {
		return
	}
	open := u.window
	a.spaceModalWithDismiss("updater", &open, func() { a.closeUpdateWindow() }, func(t *ui.Theme) {
		ui.DynamicOn(func() updatePhase { a.watchModel(); return u.phase }, func(updatePhase) {
			ui.Column().Key("updater-body").Style(style.Width(270), style.Align(style.Center), style.Padding(20, 0, 26, 0)).Children(func() {
				ui.Box().Key("updater-heart").Style(style.Width(84), style.Height(78)).Draw(func(p *ui.Painter, r ui.Rect) {
					paintUpdateHeart(p, ui.Rect{X: r.X + 10, Y: r.Y + 10, W: r.W - 20, H: r.H - 20}, t.Accent, 0)
				})
				title := "ArcMD"
				sub := i18n.T("版本 ") + Version
				if u.release != nil && (u.phase == phaseFound || u.phase == phaseDownloading || u.phase == phaseReady) {
					title = "ArcMD " + u.release.Version()
					sub = i18n.T("当前版本 ") + Version
				}
				ui.Text(title).Style(style.Margin(10, 0, 0, 0), style.FontSize(24), style.FontWeight(700))
				ui.Text(sub).Style(style.FontSize(11), style.TextColor(t.Text.Alpha(0.5)))
				status := func(s string) {
					ui.Text(s).Key("status").Style(style.Width(208), style.Margin(18, 0, 10, 0), style.FontSize(13), style.TextAlign(style.Center), style.TextColor(t.Text.Alpha(0.5)))
				}
				progress := func() {
					ui.Column().Key("progress").Style(style.Width(170), style.Gap(6), style.Margin(18, 0, 10, 0)).Children(func() {
						ui.ProgressBar(func() float64 {
							a.watchModel()
							if u.total <= 0 {
								return -1
							}
							return float64(u.received) / float64(u.total)
						})
						ui.Text(func() string {
							a.watchModel()
							if u.total <= 0 {
								return i18n.T("正在下载…")
							}
							return byteSize(u.received) + " / " + byteSize(u.total)
						}).Style(style.FontSize(11), style.TextColor(t.Text.Alpha(0.5)), style.AlignSelf(style.Center))
					})
				}
				switch u.phase {
				case phaseChecking:
					status(i18n.T("正在检查更新…"))
					updaterButtonView(i18n.T("取消"), false, func() {
						a.closeUpdateWindow()
					})
				case phaseUpToDate:
					status(i18n.T("ArcMD 已是最新版本"))
					updaterButtonView(i18n.T("好"), false, func() {
						a.closeUpdateWindow()
					})
				case phaseFound:
					lines := update.Lines(u.release.Notes())
					if len(lines) > 0 {
						releaseNotes(lines)
					} else {
						status(i18n.T("有新版本可用"))
					}
					updaterButtonView(i18n.T("下载并安装"), false, func() {
						a.downloadUpdate()
					})
					laterButton(i18n.T("以后再说"), func() {
						a.closeUpdateWindow()
					})
				case phaseDownloading:
					progress()
					updaterButtonView(i18n.T("取消"), false, func() {
						a.closeUpdateWindow()
					})
				case phaseReady:
					status(i18n.T("更新已准备就绪，重新启动即可安装"))
					updaterButtonView(i18n.T("安装并重新启动"), false, func() {
						a.installUpdate()
					})
					laterButton(i18n.T("以后再说"), func() {
						a.closeUpdateWindow()
					})
				case phaseFailed:
					status(u.failure)
					updaterButtonView(i18n.T("手动下载"), false, func() {
						a.closeUpdateWindow()
						a.openUpdatePage(update.ReleaseURL(""))
					})
					laterButton(i18n.T("关闭"), func() {
						a.closeUpdateWindow()
					})
				case phaseDisabled:
					status(a.updateDisableReason().WindowMessage())
					updaterButtonView(i18n.T("前往下载页面"), false, func() {
						a.closeUpdateWindow()
						a.openUpdatePage(update.ReleaseURL(""))
					})
					laterButton(i18n.T("关闭"), func() {
						a.closeUpdateWindow()
					})
				}
			})
		})
	})
}

// updaterButtonView is the window's wide button: 170 × 48, radius 6, white
// (black in the dark) with a faint shadow, its label 13 bold.
func updaterButtonView(label string, disabled bool, action func()) {
	c := ui.Current()
	t := c.Theme()
	b := ui.Box().Key("updater-button").Style(style.Margin(19, 0, 0, 0), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(updaterButton(t)), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 10, Spread: 0, Color: black.Alpha(0.1)}), style.Cursor(style.CursorPointer)).Style(style.Width(170), style.Height(48)).
		Focusable().Role(ui.RoleButton).Label(label).Disabled(disabled)
	b.Style(style.Pressed(style.Opacity(0.75)))
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(700), style.TextColor(style.Palette.Text.Alpha(0.94)))
	})
	if !disabled {
		b.OnClick(action)
		ui.Shortcut(0, ui.KeyEnter, action)
	}
}

// laterButton is the plain choice under the wide button.
func laterButton(label string, action func()) {
	b := ui.Box().Key("updater-later").Style(style.Margin(12, 0, 0, 0), style.Padding(0, 8, 0, 8), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(label)
	b.Style(style.TextColor(style.Palette.Text.Alpha(.5)), style.Hover(style.TextColor(style.Palette.Text.Alpha(.75))))
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(13))
	})
	b.OnClick(action)
	ui.Shortcut(0, ui.KeyEscape, action)
}

// releaseNotes are the new version's notes, 230 × 150 on a faint fill.
func releaseNotes(lines []string) {
	ui.ScrollView().Key("release-notes").Style(style.Margin(18, 0, 0, 0), style.Radius(8), style.Background(style.Palette.Text.Alpha(0.05)), style.Padding(10), style.Gap(2)).Style(style.Width(230), style.Height(150)).
		Children(func() {
			for i, l := range lines {
				if l == "" {
					ui.Box().Key(i).Style(style.Height(6))
					continue
				}
				ui.Text(l).Key(i).Style(style.FontSize(12), style.LineHeight(1.6)).Selectable()
			}
		})
}

// communityGroupView displays the community group QR code card opened from
// the post-update banner.
func (a *App) communityGroupView() {
	c := ui.Current()
	u := &a.updates
	if !u.communityOpen {
		return
	}
	const qrW, qrH float32 = 244, 311
	a.spaceModal("community-group", &u.communityOpen, func(mt *ui.Theme) {
		ui.Column().Key("community-body").Style(style.Width(qrW), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Row().Key("community-header").Style(style.AlignSelf(style.Stretch), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(26), style.Height(26))
				ui.Text(i18n.T("ArcMD 交流群")).Style(style.Grow(1), style.TextAlign(style.Center), style.FontSize(16), style.FontWeight(600), style.TextColor(mt.Text))
				closeBtn := ui.Box().Key("community-close").Style(style.Width(26), style.Height(26)).Style(style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
					Label(i18n.T("关闭")).Tooltip(i18n.T("关闭 (Esc)"))
				closeBtn.Style(style.Hover(style.Background(hoverFill(mt))))
				closeBtn.Children(func() {
					ui.Icon(iconX).Style(style.FontSize(14), style.TextColor(mt.Text.Alpha(0.65)))
				})
				closeBtn.OnClick(func() {
					u.communityOpen = false
				})
			})

			ui.Box().Key("community-qr").Style(style.Width(qrW), style.Height(qrH)).Style(style.Radius(12), style.Background(white), style.BorderWidth(1), style.BorderColor(mt.Border), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: cardShadow(mt)}), style.Overflow(style.Clip)).
				Children(func() {
					ui.Image(communityQRBitmap()).Style(style.Width(qrW), style.Height(qrH))
				})

			ui.Column().Key("community-note").Style(style.Width(qrW), style.Padding(10, 12), style.Gap(5), style.Radius(10), style.Background(glass(mt)), style.BorderWidth(1), style.BorderColor(mt.Border.Alpha(0.7)), style.Align(style.Center)).
				Children(func() {
					ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("扫一扫，备注")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(mt.Text))
						badge := ui.Row().Key("community-remark").Style(style.Padding(2, 7), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
							Label("ArcMD").Tooltip(i18n.T("点击复制备注 ArcMD"))
						badge.Style(style.Background(mt.Accent.Alpha(.14)), style.Hover(style.Background(mt.Accent.Alpha(.22)))).Style(style.BorderWidth(1), style.BorderColor(mt.Accent.Alpha(0.28))).Children(func() {
							ui.Text("ArcMD").Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(mt.Accent))
						})
						badge.OnClick(func() {
							c.WriteClipboard("ArcMD")
							c.Toast(i18n.T("已复制备注「ArcMD」"))
						})
					})
					ui.Text(i18n.T("添加之后拉你进群")).Style(style.FontSize(12), style.TextColor(mt.TextMuted), style.TextAlign(style.Center))
				})
		})
	}, func(panel ui.Element) {
		panel.Style(style.Padding(16, 20, 20, 20))
	})
}

// sponsorView displays the WeChat appreciation QR code card opened from the
// post-update banner or Settings → About.
func (a *App) sponsorView() {
	c := ui.Current()
	u := &a.updates
	if !u.sponsorOpen {
		return
	}

	winW := c.Size().Peek().Width
	narrow := winW < 680
	look := a.look
	sl := sponsorColors(c.Theme(), look)

	a.spaceModal("sponsor-coffee", &u.sponsorOpen, func(mt *ui.Theme) {
		card := ui.Box().Key("sponsor-card").Style(style.Overflow(style.Clip))
		if !narrow {
			card.Style(style.Width(652))
			ui.Row().Key("sponsor-layout").Style(style.Padding(22, 42, 22, 30), style.Gap(26), style.Align(style.Center)).Children(func() {
				ui.Column().Key("sponsor-left").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					sponsorEditorialCopy(sl, false)
				})
				sponsorQRTray(sl, 192)
			})
		} else {
			cardW := min(winW-48, float32(360))
			card.Style(style.Width(cardW))
			ui.Column().Key("sponsor-layout-narrow").Style(style.Width(style.Fill), style.Padding(24, 20, 20, 20), style.Gap(16), style.Align(style.Center)).Children(func() {
				sponsorEditorialCopy(sl, true)
				sponsorQRTray(sl, 172)
			})
		}

		closeBtn := ui.Box().Key("sponsor-close").Style(style.Position(style.Absolute), style.Right(10), style.Top(10), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Style(style.Width(24), style.Height(24)).
			Focusable().Role(ui.RoleButton).
			Label(i18n.T("关闭")).Tooltip(i18n.T("关闭 (Esc)"))
		closeBtn.Style(style.Hover(style.Background(sl.closeHover)))
		closeBtn.Children(func() {
			ui.Icon(iconX).Style(style.FontSize(13), style.TextColor(sl.closeInk))
		})
		closeBtn.OnClick(func() {
			u.sponsorOpen = false
		})
	}, func(panel ui.Element) {
		panel.Style(style.Padding(0)).Style(style.Radius(20)).Style(style.BorderWidth(0)).Material(noMaterial{}).Style(style.Overflow(style.Clip)).Draw(func(pt *ui.Painter, r ui.Rect) {
			paintSponsorCardBg(pt, r, look, sl)
		})
	})
}

// whatsNewDocumentView renders the built-in read-only release notes Markdown
// document directly inside the main document card.
func (a *App) whatsNewDocumentView(cardWidth float32) {
	c := ui.Current()
	u := &a.updates
	if !u.whatsNewOpen || u.whatsNewEd == nil {
		return
	}
	u.whatsNewEd.ReadOnly = true
	opts := editor.Options{
		FontSize:        a.prefs.ReadingSize(),
		LineHeight:      a.prefs.ReadingLine(),
		Zoom:            a.pageZoom(),
		OnZoom:          a.setPageZoom,
		FontFamily:      a.prefs.BodyFamily(),
		CodeFontFamily:  a.prefs.CodeFamily(),
		FontRevision:    a.fonts.revision,
		DocTitle:        a.whatsNewTitle(),
		HideFrontmatter: true,
		Column:          a.prefs.Column(),
		FullWidth:       a.prefs.FullWidth(),
		CopyPlainText:   a.prefs.CopyPlainText,
		CodeNoWrap:      a.prefs.CodeNoWrap,
		CodeMaxHeight:   a.prefs.CodeMaxHeight,
		ImageMaxHeight:  a.prefs.ImageMaxHeight,
		Resizing:        a.qa.resizing || a.dockSliding || a.sidebarResize.dragging,
		Width:           cardWidth,
		Theme:           c.Theme(),
		Page:            a.pageStyle(a.paperDark),
		OpenLink:        a.openUpdatePage,
		DirectLinks:     true,
		ReadOnlyNotice:  i18n.T("内置更新日志仅支持阅读，无法编辑"),
		DrawAnnotations: a.prefs.DrawAnnotations,
		Bindings:        a.editorBindings(),
		Outline:         !a.prefs.OutlineClosed,
		SetOutline:      a.setOutline,
		OutlineWidth:    a.prefs.EffectiveOutlineWidth(),
		SetOutlineWidth: a.setOutlineWidth,
		OutlineDensity:  a.prefs.OutlineDensity,
		OutlineRight:    a.prefs.OutlineOnRight(),
		Minimap:         a.prefs.Minimap,
		Reserved:        a.reservedKeys(),
	}
	ui.Column().Key("page").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		editor.View(u.whatsNewEd, opts)
		type whatsNewConfig struct {
			menuAccent style.Color
			options    uint64
			resizing   bool
		}
		ui.Watch(func() whatsNewConfig {
			a.watchModel()
			return whatsNewConfig{accentFill(a.look), a.optionsRevision, a.dockSliding || a.qa.resizing || a.splitResizing || a.sidebarResize.dragging}
		}, func(next, prev whatsNewConfig) {
			if next != prev {
				updated := opts
				updated.FontSize = a.prefs.ReadingSize()
				updated.LineHeight = a.prefs.ReadingLine()
				updated.Zoom = a.pageZoom()
				updated.FontFamily = a.prefs.BodyFamily()
				updated.CodeFontFamily = a.prefs.CodeFamily()
				updated.FontRevision = a.fonts.revision
				updated.Column = a.prefs.Column()
				updated.FullWidth = a.prefs.FullWidth()
				updated.CopyPlainText = a.prefs.CopyPlainText
				updated.CodeNoWrap = a.prefs.CodeNoWrap
				updated.CodeMaxHeight = a.prefs.CodeMaxHeight
				updated.ImageMaxHeight = a.prefs.ImageMaxHeight
				updated.Resizing = next.resizing
				updated.Theme = c.Theme()
				updated.Page = a.pageStyle(a.paperDark)
				updated.DrawAnnotations = a.prefs.DrawAnnotations
				updated.Bindings = a.editorBindings()
				updated.Outline = !a.prefs.OutlineClosed
				updated.OutlineWidth = a.prefs.EffectiveOutlineWidth()
				updated.OutlineDensity = a.prefs.OutlineDensity
				updated.OutlineRight = a.prefs.OutlineOnRight()
				updated.Minimap = a.prefs.Minimap
				updated.Reserved = a.reservedKeys()
				u.whatsNewEd.SetOptions(updated)
			}
		})
	})
}

// whatsNewCorner draws the top-right toolbar controls while viewing the built-in
// read-only release notes document.
func (a *App) whatsNewCorner() {
	c := ui.Current()
	u := &a.updates
	if !u.whatsNewOpen || u.whatsNewEd == nil {
		return
	}
	t := c.Theme()
	ver := u.whatsNewVersion
	if ver == "" {
		ver = Version
	}
	ui.Row().Key("whats-new-corner").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
		if a.pageZoom() != prefs.DefaultPageZoom {
			a.pageZoomButton(nil)
		}
		a.pageWidthButton(nil)
		find := iconButton("whats-new-find", iconSearch, i18n.T("在文档中查找"), i18n.T("在文档中查找")+"  ⌘F", false)
		if _, open := u.whatsNewEd.FindQuery(); open {
			find.Style(style.Background(glass(t)))
		}
		find.OnClick(func() {
			u.whatsNewEd.OpenFind(false)
		})
		ui.Row().Key("whats-new-ro-badge").Style(style.Height(22), style.Padding(0, 7, 0, 7), style.Radius(6), style.Background(style.Palette.Text.Alpha(0.08)), style.Align(style.Center)).Children(func() {
			ui.Text(i18n.T("只读")).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		})
		ghBtn := ui.ButtonBase().Key("whats-new-github").Style(style.Height(28), style.Padding(0, 10, 0, 10), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleLink).Label(i18n.T("在 GitHub 查看")).
			Tooltip(i18n.T("在 GitHub 查看"))
		ghBtn.Style(style.Hover(style.Background(hoverFill(t))))
		if a.split == nil {
			ghBtn.Style(style.Background(glass(t)))
		} else {
			ghBtn.Style(style.Background(style.Palette.Accent.Alpha(.14)))
		}
		ghBtn.Children(func() {
			ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.Icon(iconExternalLink).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text))
				ui.Text(i18n.T("在 GitHub 查看")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.NoWrap(true))
			})
		})
		ghBtn.OnClick(func() {
			a.openUpdatePage(update.ReleaseURL(ver))
		})
		iconButton("whats-new-close", iconX, i18n.T("关闭更新日志"), i18n.T("关闭更新日志"), false).OnClick(func() {
			a.closeWhatsNew()
		})
	})
}

func sponsorEditorialCopy(sl sponsorLook, centered bool) {
	align := style.Start
	textAlign := style.Start
	if centered {
		align = style.Center
		textAlign = style.Center
	}
	ui.Column().Key("sponsor-copy").Style(style.Width(style.Fill), style.Align(align)).Children(func() {
		ui.Row().Key("sponsor-pill").Style(style.Padding(5, 12), style.Gap(6), style.Radius(99), style.Align(style.Center), style.Background(sl.pillBg), style.BorderWidth(1), style.BorderColor(sl.pillRim)).Children(func() {
			ui.Icon(iconCoffee).Style(style.FontSize(13), style.TextColor(sl.pillInk))
			ui.Text(i18n.T("请我喝杯咖啡")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(sl.pillInk), style.SingleLine(true))
		})

		ui.Text(i18n.T("喜欢 ArcMD 吗？")).Style(style.Margin(14, 0, 0, 0), style.FontSize(22), style.FontWeight(700), style.TextColor(sl.title), style.TextAlign(textAlign))

		ui.Box().Key("sponsor-wave").Style(style.Margin(3, 0, 0, 0)).Style(style.Width(142), style.Height(8)).Draw(func(pt *ui.Painter, r ui.Rect) {
			paintSponsorWave(pt, r, sl.wave)
		})

		ui.Text(i18n.T("ArcMD 由个人用心打磨，永久开源免费。\n如果它让你的写作更顺手，欢迎微信扫码赞赏，\n为下一次 120 Hz 的更新添一点灵感与温暖。")).
			Style(style.Margin(14, 0, 0, 0), style.Width(style.Fill), style.FontSize(13), style.LineHeight(1.7), style.TextColor(sl.body), style.TextAlign(textAlign))

		chips := ui.Row().Key("sponsor-chips").Style(style.Margin(20, 0, 0, 0), style.Gap(10), style.Align(style.Center), style.Wrap(true))
		if centered {
			chips.Style(style.Justify(style.Center))
		}
		chips.Children(func() {
			ui.Row().Key("sponsor-wechat-chip").Style(style.Padding(5, 12, 5, 9), style.Gap(6), style.Radius(99), style.Align(style.Center), style.Background(sl.chipBg), style.BorderWidth(1), style.BorderColor(sl.chipRim)).Children(func() {
				ui.Box().Key("sponsor-wechat-icon").Style(style.Width(16), style.Height(16)).Draw(func(pt *ui.Painter, r ui.Rect) {
					paintWeChatBadge(pt, r, sl.wechatBg)
				})
				ui.Text(i18n.T("微信赞赏码")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(sl.wechatInk), style.SingleLine(true))
			})

			ui.Row().Key("sponsor-author-chip").Style(style.Padding(5, 14), style.Radius(99), style.Align(style.Center), style.Background(sl.chipBg), style.BorderWidth(1), style.BorderColor(sl.chipRim)).Children(func() {
				ui.Text("Cizai_").Style(style.Font("monospace"), style.FontSize(11.5), style.FontWeight(500), style.TextColor(sl.chipInk), style.SingleLine(true))
			})
		})
	})
}

func sponsorQRTray(sl sponsorLook, qrSize float32) {
	trayW := qrSize + 22
	tray := ui.Column().Key("sponsor-tray").Style(style.Width(trayW), style.Padding(10, 10, 12, 10), style.Radius(18), style.Background(white), style.BorderWidth(1), style.BorderColor(sl.trayRim), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: sl.trayShadow}), style.Align(style.Center), style.NoShrink(true))
	tray.Children(func() {
		ui.Box().Key("sponsor-qr-wrap").Style(style.Width(qrSize), style.Height(qrSize)).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			paintQRBrackets(pt, r, sl.bracket)
		}).Children(func() {
			ui.Image(sponsorQRBitmap()).Style(style.Width(qrSize), style.Height(qrSize))
		})
		ui.Text(i18n.T("微信扫一扫 · 赞赏作者")).Style(style.Margin(4, 0, 0, 0), style.FontSize(11.5), style.FontWeight(500), style.TextColor(sl.scanHint), style.SingleLine(true))
	})
}

type noMaterial struct{}

func (noMaterial) PaintMaterial(*ui.Painter, ui.Rect, [4]float32) {}

func paintSponsorCardBg(pt *ui.Painter, r ui.Rect, look spaceLook, sl sponsorLook) {
	const radius float32 = 20
	if len(look.stops) >= 2 {
		look.paint(pt, r, radius, false)
	} else {
		pt.Fill(r, sl.fallbackBg, radius)
	}
	pt.Border(r, sl.border, 1, radius)
}

func paintSponsorWave(pt *ui.Painter, r ui.Rect, c style.Color) {
	path := &ui.Path{}
	path.MoveTo(r.X+1, r.Y+4.5)
	path.QuadTo(r.X+24, r.Y+1.5, r.X+48, r.Y+4.2)
	path.QuadTo(r.X+72, r.Y+6.8, r.X+96, r.Y+3.8)
	path.QuadTo(r.X+118, r.Y+1.5, r.X+140, r.Y+4.6)
	pt.StrokePath(path, 2.2, c)
}

func paintWeChatBadge(pt *ui.Painter, r ui.Rect, bg style.Color) {
	pt.Fill(r, bg, r.W/2)
	path := &ui.Path{}
	path.MoveTo(r.X+4.5, r.Y+8.3)
	path.LineTo(r.X+6.9, r.Y+10.7)
	path.LineTo(r.X+11.6, r.Y+5.7)
	pt.StrokePath(path, 1.6, white)
}

func paintQRBrackets(pt *ui.Painter, r ui.Rect, c style.Color) {
	const inset float32 = 2
	const arm float32 = 10
	const rad float32 = 3
	x0, y0 := r.X+inset, r.Y+inset
	x1, y1 := r.X+r.W-inset, r.Y+r.H-inset

	path := &ui.Path{}
	// Top-left
	path.MoveTo(x0, y0+arm).LineTo(x0, y0+rad).QuadTo(x0, y0, x0+rad, y0).LineTo(x0+arm, y0)
	// Top-right
	path.MoveTo(x1-arm, y0).LineTo(x1-rad, y0).QuadTo(x1, y0, x1, y0+rad).LineTo(x1, y0+arm)
	// Bottom-left
	path.MoveTo(x0, y1-arm).LineTo(x0, y1-rad).QuadTo(x0, y1, x0+rad, y1).LineTo(x0+arm, y1)
	// Bottom-right
	path.MoveTo(x1-arm, y1).LineTo(x1-rad, y1).QuadTo(x1, y1, x1, y1-rad).LineTo(x1, y1-arm)
	pt.StrokePath(path, 1.5, c)
}

// byteSize is a size for people: "1.4 MB".
func byteSize(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, suffix := float64(n), []string{"KB", "MB", "GB"}
	i := -1
	for v >= unit && i < len(suffix)-1 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, suffix[i])
}
