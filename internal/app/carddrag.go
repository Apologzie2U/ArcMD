package app

import (
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The cards of the library's Spaces page reorder the spaces, as Arc's: the
// grip at a card's foot drags it. The card leaves the row and follows the
// pointer above the others, lifted a little; an empty slot opens where it
// would land and the cards between slide aside (listAnim). Let go, it
// glides into the slot and the spaces take that order, the switcher's
// too. Escape gives up and it glides back. The grip's ← and → move it
// one place by keyboard.

// cardSettle is how long a card let go takes to glide into its slot.
const cardSettle = 220 * time.Millisecond

// cardMove is the card the pointer drags, or one gliding into its slot.
type cardMove struct {
	id   string
	from int     // its index as the drag began
	dx   float32 // how far the pointer moved since
	// canceled is a drag Escape gave up, waiting for the press to end.
	canceled bool
	// settling is the card let go, gliding from x into slot since at.
	settling bool
	x        float32
	slot     int
	at       time.Time
}

// cardStride is the distance between two cards' left edges.
const cardStride = libraryCardW + libraryCardGap

// cardSlotX is where the card in slot i starts in the row.
func cardSlotX(i int) float32 { return libraryCardLead + float32(i)*cardStride }

// cardTarget is the slot the dragged card would land in.
func (m *cardMove) cardTarget(n int) int {
	if m.canceled {
		return m.from
	}
	step := m.dx / cardStride
	if step < 0 {
		step -= 0.5
	} else {
		step += 0.5
	}
	return min(max(m.from+int(step), 0), n-1)
}

// cardOrder is the spaces in the order the row shows them: the dragged one
// left out, its slot at the index returned (-1 without a drag). It is a
// copy: a grip moving a space as the row builds changes the next frame's.
func (a *App) cardOrder() ([]*space.Space, int) {
	m := a.library.move
	if m == nil {
		return slices.Clone(a.state.Spaces), -1
	}
	i := slices.IndexFunc(a.state.Spaces, func(s *space.Space) bool { return s.ID == m.id })
	if i < 0 {
		a.library.move = nil
		return slices.Clone(a.state.Spaces), -1
	}
	rest := slices.Delete(slices.Clone(a.state.Spaces), i, i+1)
	if m.settling {
		return rest, m.slot
	}
	return rest, m.cardTarget(len(a.state.Spaces))
}

// movedCardX is where the card dragged or gliding shows in the row, and
// whether it is still on its way.
func (a *App) movedCardX(now time.Time) (float32, bool) {
	m := a.library.move
	if !m.settling {
		return cardSlotX(m.from) + m.dx, true
	}
	to := cardSlotX(m.slot)
	p := float32(now.Sub(m.at)) / float32(cardSettle)
	if a.reduceMotion || p >= 1 {
		return to, false
	}
	return m.x + (to-m.x)*listAnim.Ease(max(p, 0)), true
}

// cardGrip is the handle at a card's foot that drags it: pressed and
// moved, the card follows; ← and → move it one place.
func (a *App) cardGrip(s *space.Space, cardTheme *ui.Signal[*ui.Theme]) ui.Element {
	l := &a.library
	grip := ui.Box().Key("grip").Style(style.Width(28), style.Height(28)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorGrab)).Focusable().
		Role(ui.RoleButton).Label(i18n.T("移动空间 ") + s.Name).Tooltip(i18n.T("拖动以调整空间顺序"))
	over := hoverState(grip)
	pressed := ui.NewSignal(false)
	grip.OnPress(pressed.Set)
	grip.Style(
		style.Background(func() style.Color {
			if over.Get() || pressed.Get() {
				return hoverFill(cardTheme.Get())
			}
			return style.Transparent
		}),
		style.Pressed(style.Cursor(style.CursorGrabbing)),
	)
	grip.Children(func() { ui.Icon(iconMove).Style(style.FontSize(16), style.TextColor(style.Palette.Text.Alpha(.72))) })
	var origin float32
	var index int
	grip.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			origin = ev.Window.X
			index = slices.Index(a.state.Spaces, s)
		case ui.PointerMove:
			dx := ev.Window.X - origin
			if dx != 0 && (l.move == nil || l.move.settling) {
				l.move = &cardMove{id: s.ID, from: index}
			}
			if m := l.move; m != nil && m.id == s.ID && !m.settling {
				m.dx = dx
				a.modelChanged()
			}
		case ui.PointerRelease, ui.PointerCancel:
			if m := l.move; m != nil && m.id == s.ID && !m.settling {
				if ev.Kind == ui.PointerCancel {
					l.move = nil
				} else {
					a.dropCard()
				}
				a.modelChanged()
			}
		}
	})
	grip.OnShortcut(0, ui.KeyLeft, func() {
		index := slices.Index(a.state.Spaces, s)
		if index > 0 {
			a.moveSpaceTo(s.ID, index-1)
		}
	})
	grip.OnShortcut(0, ui.KeyRight, func() {
		index := slices.Index(a.state.Spaces, s)
		if index+1 < len(a.state.Spaces) {
			a.moveSpaceTo(s.ID, index+1)
		}
	})
	return grip
}

// dropCard lets the dragged card go: the spaces take the order shown, and
// it glides from where it is into its slot.
func (a *App) dropCard() {
	c := ui.Current()
	m := a.library.move
	slot := m.cardTarget(len(a.state.Spaces))
	m.x, _ = a.movedCardX(c.Now())
	m.settling, m.slot, m.at = true, slot, c.Now()
	if slot != m.from {
		a.moveSpaceTo(m.id, slot)
	}

	a.wakeModelAfter(time.Second / 60)
}

// moveSpaceTo puts the space with the ID at index to and keeps the order.
func (a *App) moveSpaceTo(id string, to int) {
	if a.state.Move(id, to) == nil {
		a.saveState()
	}
}

// cardSlot is the empty slot the dragged card would land in: a faint
// dashed outline where it goes.
func cardSlot() {
	c := ui.Current()
	t := c.Theme()
	ui.Box().Key("card-slot").Style(style.Width(libraryCardW), style.NoShrink(true), style.Radius(14), ui.Animate(&ui.Transition{Animation: listAnim, Position: true})).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, libraryInk(t).Alpha(0.04), 14)
			p.StrokeDashed(ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}, libraryInk(t).Alpha(0.18), 14, 1)
		})
}
