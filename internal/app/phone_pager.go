package app

import (
	"fmt"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A touch can stop halfway indefinitely. Only trackpad scroll events need
// pagerTick's lift timer. Both share the sidebar's spring and edge resistance.
func (p *phoneUI) attachPager(el ui.Element) {
	c := ui.Current()
	g := &p.pager
	var down, dragging bool
	var last float32
	ui.Watch(func() float32 { return el.Size().Get().Width }, func(w, _ float32) {
		if w > 0 {
			g.width = w
		}
	})
	el.OnScroll(func(ev ui.ScrollEvent) bool {
		if dragging || !p.pagerScroll(ev, c.Now()) {
			return false
		}
		// A precise scroll can stop without a final momentum event. Start
		// the frame that paints the displacement and schedules swipeLift.
		p.modelChanged()
		return true
	})
	el.DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
		x, at := ev.Window.X, c.Now()
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || len(p.state.Spaces) < 2 {
				return
			}
			last, down = x, true
		case ui.PointerMove:
			if !down {
				return
			}
			if !dragging {
				if abs32(x-last) < swipeDecide {
					return
				}
				dragging = true
				g.travel = float32((p.pagerShown(at) - float64(p.activeIndex())) * g.pageWidth())
				g.spring, g.velocity, g.samples, g.axis = nil, 0, g.samples[:0], axisNone
			}
			p.trackSwipe(last-x, at)
			last = x
		case ui.PointerRelease, ui.PointerCancel:
			down = false
			if !dragging {
				return
			}
			dragging = false
			if ev.Kind == ui.PointerCancel {
				from := p.pagerShown(at)
				g.swipe = 0
				p.pagerSettle(p.activeIndex(), from)
			} else {
				p.trackSwipe(last-x, at)
				g.axis = axisHorizontal
				p.endSwipe()
			}
		}
		p.modelChanged()
	})
	ui.OnCleanup(func() {
		if dragging {
			g.swipe, g.axis = 0, axisNone
		}
	})
}

func (p *phoneUI) position() float32 {
	p.watchModel()
	return float32(p.pagerShown(p.now))
}

func (p *phoneUI) homeView() {
	ui.Shortcut(ui.Ctrl, ui.KeyK, func() { p.present("search") })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { p.present("search") })
	ui.Shortcut(ui.Alt, ui.KeyLeft, func() { p.stepSpace(-1) })
	ui.Shortcut(ui.Alt, ui.KeyRight, func() { p.stepSpace(1) })
	viewport := ui.Box().Key("phone-pages").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.Clip))
	p.attachPager(viewport)
	viewport.Children(func() {
		modelView(p.App, func() int { return len(p.state.Spaces) }, func() {
			for i, sp := range p.state.Spaces {
				// Keep the active page mounted while dragging. Intermediate pages
				// on long jumps are visible only as the spring crosses them.
				distance := func() float32 { return float32(i) - p.position() }
				ui.Show(func() bool { return abs32(distance()) < 1 || sp == p.state.ActiveSpace() }, func() {
					inactive := func() bool { p.watchModel(); return sp != p.state.ActiveSpace() }
					ui.Column().Key("phone-page:"+sp.ID).IgnoreInput(inactive).AccessHidden(inactive).
						Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill),
							s.X(func() float32 { return distance() * float32(p.pager.pageWidth()) }),
							s.Opacity(func() float32 { return 1 - .42*min(1, abs32(distance())) })).
						Children(func() { p.spacePage(sp) })
				})
			}
		})
	})
	p.homeBar()
}

// The active glyph grows and brightens continuously with the same position
// as the pages and the background. Wide collections scroll horizontally.
func (p *phoneUI) spaceBar() {
	type state struct {
		revision uint64
		width    float32
	}
	modelView(p.App, func() state { return state{p.sidebarRevision, ui.Current().Size().Get().Width} }, func() {
		w := min(float32(740), ui.Current().Size().Peek().Width) - 128
		gap := float32(12)
		if w < float32(len(p.state.Spaces))*60-12 {
			gap = 3
		}
		bar := ui.ScrollView().Key("phone-space-bar").Role(ui.RoleTabList).Label(i18n.T("切换空间")).
			Style(s.Grow(1), s.MinWidth(0), s.Height(54), s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Align(s.Center), s.Gap(gap))
		if float32(len(p.state.Spaces))*(48+gap)-gap <= w {
			bar.Style(s.Justify(s.Center))
		}
		bar.Children(func() {
			for i, sp := range p.state.Spaces {
				on := func() bool { p.watchModel(); return p.state.ActiveSpace() == sp }
				weight := func() float32 { return max(0, 1-abs32(p.position()-float32(i))) }
				b := phoneButton(ui.Box(), "phone-switch:"+sp.ID, fmt.Sprintf(i18n.T("切换到 %s"), sp.Name), func() {
					if p.state.ActiveSpace() == sp {
						p.present("spaces")
					} else {
						p.switchSpace(sp.ID)
					}
				}).Role(ui.RoleTab).AccessSelected(on).OnLongPress(func() {
					p.hapticMedium()
					if sp != p.state.ActiveSpace() {
						p.switchSpace(sp.ID)
					}
					if sp == p.state.ActiveSpace() {
						p.editIcon()
					}
				}).Style(s.Width(48), s.Height(48), s.Radius(24), s.NoShrink(true), s.Justify(s.Center))
				b.Children(func() {
					ui.Box().Style(s.Width(42), s.Height(42), s.Radius(21), s.Justify(s.Center), s.Align(s.Center),
						s.Scale(func() float32 { return .78 + .22*weight() }),
						s.Opacity(func() float32 { return .47 + .53*weight() }),
						s.Background(func() s.Color { return glass(p.dockTheme()).Alpha(.44 * weight()) })).
						Children(func() { spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 25, s.Palette.Text) })
				})
				ui.Watch(func() bool { return weight() > .5 }, func(here, _ bool) {
					if here {
						b.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
					}
				})
			}
		})
	})
}
