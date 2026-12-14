package app

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Q&A inline source chips, supporting claim highlights, gliding preview card
// and collapsible stacked-monogram sources list, ported from Kokonut UI's
// ai-citations component (MIT).

const (
	qaPreviewOpenDelay  = 120 * time.Millisecond
	qaPreviewCloseDelay = 90 * time.Millisecond
	qaPreviewWarmWindow = 400 * time.Millisecond
	qaPreviewGlideDur   = 220 * time.Millisecond
	qaPreviewCardWidth  = float32(288)
	qaPreviewCardGuess  = float32(140)
	qaChipMaxRunes      = 12
	qaChipMonoSize      = float32(16)
	qaChipCompactPadX   = float32(6)
	qaChipObjHeight     = float32(15.5)
	qaChipObjDescent    = float32(4.5)
)

type qaPreviewPlace uint8

const (
	qaPlaceLeft qaPreviewPlace = iota
	qaPlaceBelow
	qaPlaceAbove
)

var qaCiteEase = ui.CubicBezier(0.23, 1, 0.32, 1)

// citeRef is a cited range, numbered in the order the answer first cites it,
// enriched with its document title, folder breadcrumb, enclosing section and
// recalled plain-text excerpt.
type citeRef struct {
	n       int
	cite    agent.Citation
	title   string
	folder  string
	section string
	excerpt string
}

func citeKey(c agent.Citation) string { return fmt.Sprintf("%s#%d-%d", c.Path, c.From, c.To) }

type qaChipObservation struct {
	turn      *qaTurn
	part      int
	nums      []int
	anchor    ui.Rect
	immediate bool
}

type qaPreviewState struct {
	// The currently hovered or keyboard-focused citation.
	observed  *qaChipObservation
	panelRect ui.Rect

	// Pending timers (driven by c.Now and c.After).
	pendingTurn *qaTurn
	pendingPart int
	openAt      time.Time
	closeAt     time.Time
	lastClosed  time.Time

	// Active preview card state.
	open   bool
	warm   bool
	turn   *qaTurn
	part   int
	nums   []int
	anchor ui.Rect
	place  qaPreviewPlace
	cardW  float32
	cardH  float32

	// Dismissed target (via Escape) stays suppressed until pointer/focus leaves it.
	dismissedTurn *qaTurn
	dismissedPart int

	// Smooth glide state when moving directly between chips while open.
	glideInit            bool
	glideAt              time.Time
	fromX, fromY         float32
	curX, curY           float32
	targetX, targetY     float32
	renderedX, renderedY float32
}

// beginCitationFrame resets per-frame hover observations before the QA list builds.
func (s *qaSession) beginCitationFrame() {
	p := &s.preview
	if p.observed != nil && !slices.Contains(s.turns, p.observed.turn) {
		p.observed = nil
	}
	if p.turn != nil && !slices.Contains(s.turns, p.turn) {
		*p = qaPreviewState{}
	}
	if p.pendingTurn != nil && !slices.Contains(s.turns, p.pendingTurn) {
		p.pendingTurn, p.pendingPart, p.openAt = nil, 0, time.Time{}
	}
	if p.dismissedTurn != nil && !slices.Contains(s.turns, p.dismissedTurn) {
		p.dismissedTurn, p.dismissedPart = nil, 0
	}
}

func (s *qaSession) citationShortcut() {
	c := ui.Current()
	p := &s.preview
	ui.Shortcut(0, ui.KeyEscape, func() {
		if p.open || !p.openAt.IsZero() {
			if p.open {
				p.dismissedTurn, p.dismissedPart = p.turn, p.part
			} else {
				p.dismissedTurn, p.dismissedPart = p.pendingTurn, p.pendingPart
			}
			p.closeNow(c.Now())
		}
	})
}

func (p *qaPreviewState) observeChip(turn *qaTurn, part int, nums []int, anchor ui.Rect, immediate bool) {
	if anchor.W <= 0 || len(nums) == 0 {
		return
	}
	// Prefer a freshly hovered/focused chip over anything already recorded.
	if p.observed == nil || immediate {
		p.observed = &qaChipObservation{
			turn:      turn,
			part:      part,
			nums:      nums,
			anchor:    anchor,
			immediate: immediate,
		}
	}
}

func (p *qaPreviewState) closeNow(now time.Time) {
	if p.open {
		p.lastClosed = now
	}
	p.open = false
	p.warm = false
	p.turn = nil
	p.part = 0
	p.nums = nil
	p.pendingTurn = nil
	p.pendingPart = 0
	p.openAt = time.Time{}
	p.closeAt = time.Time{}
	p.glideInit = false
	p.glideAt = time.Time{}
}

func (p *qaPreviewState) placeTarget(anchor ui.Rect) (x, y, cardW float32, place qaPreviewPlace) {
	c := ui.Current()

	winW, winH := c.Size().Peek().Width, c.Size().Peek().Height
	panelW := p.panelRect.W
	if panelW <= 0 {
		panelW = min(qaWidth-8, winW)
	}
	panelLeft := p.panelRect.X
	if p.panelRect.W <= 0 {
		panelLeft = max(0, winW-qaWidth)
	}

	estH := p.cardH
	if estH <= 0 {
		estH = qaPreviewCardGuess
	}
	topLimit := max(p.panelRect.Y, 46)

	// Prefer floating immediately to the left of the Q&A card so the preview
	// never covers the highlighted claim or neighboring lines in the answer.
	leftRoom := panelLeft - 8 - 12
	if leftRoom >= 236 {
		cardW = min(qaPreviewCardWidth, leftRoom)
		x = panelLeft - 8 - cardW
		midY := anchor.Y + anchor.H/2
		maxY := max(topLimit, winH-estH-18)
		y = min(max(midY-estH/2, topLimit), maxY)
		return x, y, cardW, qaPlaceLeft
	}

	// Ultra-narrow window fallback: open below the chip first so the
	// preceding highlighted claim remains readable above it.
	cardW = min(qaPreviewCardWidth, max(panelW-16, 200))
	cardW = min(cardW, max(winW-24, 160))

	minX := max(float32(12), panelLeft+8)
	maxX := min(winW-cardW-12, panelLeft+panelW-cardW-8)
	if maxX < minX {
		minX = max(12, winW-cardW-12)
		maxX = minX
	}
	x = min(max(anchor.X+anchor.W/2-cardW/2, minX), maxX)
	if anchor.Y+anchor.H+8+estH <= winH-16 {
		return x, anchor.Y + anchor.H + 8, cardW, qaPlaceBelow
	}
	return x, anchor.Y - 8, cardW, qaPlaceAbove
}

// finishCitationFrame advances the open/close/glide state machine after the
// answer list has reported pointer hover and focus state for every chip.
func (s *qaSession) finishCitationFrame(wake func(time.Duration)) {
	c := ui.Current()
	now := c.Now()
	p := &s.preview
	reduce := c.Preferences().ReduceMotion
	prevOpen, prevTurn, prevPart := p.open, p.turn, p.part

	if obs := p.observed; obs != nil {
		if p.dismissedTurn == obs.turn && p.dismissedPart == obs.part {
			return
		}
		p.dismissedTurn, p.dismissedPart = nil, 0
		p.closeAt = time.Time{}
		isWarm := p.open || (!p.lastClosed.IsZero() && now.Sub(p.lastClosed) < qaPreviewWarmWindow)
		if !p.open && !obs.immediate && !isWarm {
			if p.pendingTurn != obs.turn || p.pendingPart != obs.part || p.openAt.IsZero() {
				p.pendingTurn = obs.turn
				p.pendingPart = obs.part
				p.openAt = now.Add(qaPreviewOpenDelay)
			}
			if rem := p.openAt.Sub(now); rem > 0 {
				wake(rem)
				return
			}
		}

		// Open or update the active preview.
		wasOpen := p.open
		changedPart := !wasOpen || p.turn != obs.turn || p.part != obs.part
		prevPlace := p.place

		p.pendingTurn, p.pendingPart, p.openAt = nil, 0, time.Time{}
		p.open = true
		p.warm = wasOpen
		p.turn = obs.turn
		p.part = obs.part
		p.nums = obs.nums
		p.anchor = obs.anchor

		tx, ty, cardW, place := p.placeTarget(obs.anchor)
		p.cardW = cardW
		p.place = place

		if !p.glideInit || !wasOpen || reduce {
			p.glideInit = true
			p.fromX, p.fromY = tx, ty
			p.curX, p.curY = tx, ty
			p.targetX, p.targetY = tx, ty
			p.glideAt = time.Time{}
		} else if changedPart {
			startY := p.curY
			if (prevPlace == qaPlaceAbove) != (place == qaPlaceAbove) {
				h := p.cardH
				if h <= 0 {
					h = qaPreviewCardGuess
				}
				if place == qaPlaceAbove {
					startY += h
				} else {
					startY -= h
				}
			}
			p.fromX, p.fromY = p.curX, startY
			p.targetX, p.targetY = tx, ty
			p.glideAt = now
		} else {
			p.targetX, p.targetY = tx, ty
			if p.glideAt.IsZero() {
				p.curX, p.curY = tx, ty
			}
		}
	} else {
		p.dismissedTurn, p.dismissedPart = nil, 0
		p.pendingTurn, p.pendingPart, p.openAt = nil, 0, time.Time{}
		if p.open {
			if p.closeAt.IsZero() {
				p.closeAt = now.Add(qaPreviewCloseDelay)
			}
			if rem := p.closeAt.Sub(now); rem > 0 {
				wake(rem)
			} else {
				p.closeNow(now)
			}
		}
	}

	if p.open && !p.glideAt.IsZero() && !reduce {
		elapsed := now.Sub(p.glideAt)
		if elapsed < qaPreviewGlideDur {
			t := qaCiteEase(float32(elapsed) / float32(qaPreviewGlideDur))
			p.curX = p.fromX + (p.targetX-p.fromX)*t
			p.curY = p.fromY + (p.targetY-p.fromY)*t
			wake(time.Second / 60)
		} else {
			p.curX, p.curY = p.targetX, p.targetY
			p.glideAt = time.Time{}
		}
	}
	if p.open {
		p.renderedX, p.renderedY = p.curX, p.curY
	}
	if p.open != prevOpen || p.turn != prevTurn || p.part != prevPart {
		wake(time.Millisecond)
	}
}

func (s *qaSession) isChipLit(turn *qaTurn, partID int, nums []int) bool {
	if s == nil || turn == nil {
		return false
	}
	if s.preview.open && s.preview.turn == turn && s.preview.part == partID {
		return true
	}
	if turn.hoverSource > 0 && slices.Contains(nums, turn.hoverSource) {
		return true
	}
	return false
}

func (s *qaSession) isClaimLit(turn *qaTurn, claimID int) bool {
	if s == nil || turn == nil || claimID <= 0 {
		return false
	}
	if s.preview.open && s.preview.turn == turn && s.preview.part == claimID {
		return true
	}
	if turn.hoverSource <= 0 {
		return false
	}
	for i := range turn.view.blocks {
		b := &turn.view.blocks[i]
		if claimID < b.partBase || claimID >= b.partBase+b.partCount {
			continue
		}
		if runsContainClaimSource(b.runs, claimID, turn.hoverSource, turn.view.numbers) {
			return true
		}
		for ci := range b.cells {
			if runsContainClaimSource(b.cells[ci].runs, claimID, turn.hoverSource, turn.view.numbers) {
				return true
			}
		}
	}
	return false
}

func runsContainClaimSource(runs []qaRun, claimID, sourceNum int, numbers map[string]int) bool {
	for _, r := range runs {
		if r.partID != claimID || len(r.cites) == 0 {
			continue
		}
		for _, ci := range r.cites {
			if numbers[citeKey(ci)] == sourceNum {
				return true
			}
		}
	}
	return false
}

func qaChipName(title string) string {
	name := strings.TrimSpace(docName(title))
	if name == "" {
		return strings.TrimSpace(title)
	}
	return name
}

func qaChipTextStyle(scale float32) style.Attr {
	return style.Of(style.FontSize(11*scale), style.FontWeight(500))
}

func measureSpan(span ui.Span) (float32, float32) {
	return textlayout.ShapeText(span.Text, span.Style, 0).Size()
}

func qaChipTextWidth(turn *qaTurn, s string, scale float32) float32 {
	if s == "" {
		return 0
	}
	if turn != nil {
		if turn.view.chipScale != scale {
			clear(turn.view.chipWidths)
			turn.view.chipScale = scale
		}
		if w, ok := turn.view.chipWidths[s]; ok {
			return w
		}
	}
	w, _ := textlayout.ShapeText(s, qaChipTextStyle(scale), 0).Size()
	w = float32(math.Ceil(float64(w)))
	if turn != nil {
		if turn.view.chipWidths == nil {
			turn.view.chipWidths = make(map[string]float32, 8)
		}
		turn.view.chipWidths[s] = w
	}
	return w
}

type qaDrawnChip struct {
	scale     float32
	leftPad   float32
	rightPad  float32
	compact   bool
	monogram  string
	isEmoji   bool
	label     string
	extra     string
	bg, ink   style.Color
	monoBg    style.Color
	monoInk   style.Color
	focusRing bool
}

type qaChipLayout struct {
	label   string
	extra   string
	compact bool
	width   float32
}

func qaChipWidth(measure func(string) float32, label, extra string, leftPad, rightPad float32, compact bool, scale float32) float32 {
	w := leftPad + rightPad + measure(label)
	if compact {
		w += 2 * qaChipCompactPadX * scale
	} else {
		w += (2 + qaChipMonoSize + 4 + 6) * scale
	}
	if extra != "" {
		w += 4*scale + measure(extra)
	}
	return w
}

func qaFitChip(turn *qaTurn, title, extra string, num int, leftPad, rightPad, maxWidth, scale float32) qaChipLayout {
	return qaFitChipWith(func(s string) float32 {
		return qaChipTextWidth(turn, s, scale)
	}, title, extra, num, leftPad, rightPad, maxWidth, scale)
}

func qaFitChipWith(measure func(string) float32, title, extra string, num int, leftPad, rightPad, maxWidth, scale float32) qaChipLayout {
	name := qaChipName(title)
	rs := []rune(name)
	if len(rs) <= qaChipMaxRunes {
		w := qaChipWidth(measure, name, extra, leftPad, rightPad, false, scale)
		if maxWidth < 0 || w <= maxWidth {
			return qaChipLayout{label: name, extra: extra, width: w}
		}
	}

	// Keep a rune for the ellipsis. Ask the text engine where each earlier
	// grapheme starts so a shorter label never shows only part of a character.
	prefix := rs[:min(len(rs), qaChipMaxRunes)]
	layout := ui.ShapeText(string(prefix), qaChipTextStyle(scale), 0)
	for end := layout.PreviousBoundary(len(prefix)); end > 0; end = layout.PreviousBoundary(end) {
		label := strings.TrimSpace(string(prefix[:end])) + "…"
		if w := qaChipWidth(measure, label, extra, leftPad, rightPad, false, scale); maxWidth < 0 || w <= maxWidth {
			return qaChipLayout{label: label, extra: extra, width: w}
		}
	}

	numLabel := docInitial(title)
	if num > 0 {
		numLabel = strconv.Itoa(num)
	}
	if extra != "" {
		if cw := qaChipWidth(measure, numLabel, extra, leftPad, rightPad, true, scale); maxWidth < 0 || cw <= maxWidth {
			return qaChipLayout{label: numLabel, extra: extra, compact: true, width: cw}
		}
	}
	// MyGo only treats spans with ObjectWidth > 0 as inline objects (0 renders U+FFFC),
	// so keep a positive floor when clamping an ultra-narrow cell.
	cw := qaChipWidth(measure, numLabel, "", leftPad, rightPad, true, scale)
	if maxWidth >= 0 {
		cw = max(1, min(cw, maxWidth))
	}
	return qaChipLayout{label: numLabel, compact: true, width: cw}
}

func paintQAChipObject(p *ui.Painter, ch qaDrawnChip, r ui.Rect) {
	pill := ui.Rect{
		X: r.X + ch.leftPad,
		Y: r.Y,
		W: max(0, r.W-ch.leftPad-ch.rightPad),
		H: r.H,
	}
	if pill.W <= 0 || pill.H <= 0 {
		return
	}
	rad := pill.H / 2
	p.Fill(pill, ch.bg, rad)
	if ch.focusRing {
		p.FocusRing(pill, rad)
	}

	scale := ch.scale
	fontStyle := qaChipTextStyle(scale)
	label := textlayout.ShapeText(ch.label, fontStyle, 0)
	lw, lh := label.Size()
	x := pill.X + qaChipCompactPadX*scale
	if ch.compact {
		if ch.extra == "" {
			x = pill.X + (pill.W-lw)/2
		}
	} else {
		monoSize := qaChipMonoSize * scale
		mono := ui.Rect{X: pill.X + 2*scale, Y: pill.Y + (pill.H-monoSize)/2, W: monoSize, H: monoSize}
		font, ink := style.FontSize(10.5*scale), ch.ink
		if !ch.isEmoji {
			p.Fill(mono, ch.monoBg, monoSize/2)
			font, ink = style.Of(style.FontSize(9.5*scale), style.FontWeight(600)), ch.monoInk
		}
		glyph := textlayout.ShapeText(ch.monogram, font, 0)
		mw, mh := glyph.Size()
		glyph.Draw(p, mono.X+(mono.W-mw)/2, mono.Y+(mono.H-mh)/2, ink)
		x = mono.X + mono.W + 4*scale
	}

	draw := func() {
		label.Draw(p, x, pill.Y+(pill.H-lh)/2, ch.ink)
		if ch.extra != "" {
			extra := textlayout.ShapeText(ch.extra, fontStyle, 0)
			_, eh := extra.Size()
			extra.Draw(p, x+float32(math.Ceil(float64(lw)))+4*scale, pill.Y+(pill.H-eh)/2, scaleAlpha(ch.ink, 0.60))
		}
	}
	if ch.compact && ch.extra == "" && pill.W < 2*qaChipCompactPadX*scale+float32(math.Ceil(float64(lw))) {
		p.Clip(pill, rad, draw)
	} else {
		draw()
	}
}

func qaMonogramGlyph(title string) (glyph string, isEmoji bool) {
	if e := leadingEmoji(title); e != "" {
		return e, true
	}
	return docInitial(title), false
}

func qaMonogram(title string, size, radius float32, cols qaCitationLook) ui.Element {
	glyph, isEmoji := qaMonogramGlyph(title)
	if isEmoji {
		return ui.Box().Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(glyph).Style(style.FontSize(size*0.72), style.NoWrap(true))
		})
	}
	return ui.Box().Style(style.Width(size), style.Height(size)).Style(style.Radius(radius), style.Background(cols.monoFill), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Text(glyph).Style(style.FontSize(max(9, size*0.56)), style.FontWeight(600), style.TextColor(cols.monoInk), style.NoWrap(true))
	})
}

// qaCitationScale applies gentle damped scaling to citation chrome (inline
// source chips, collapsed/expanded sources list, and hover preview cards) so
// metadata stays legible at larger assistant text sizes without overwhelming
// the main answer prose.
func qaCitationScale(scale float32) float32 {
	if scale <= 0 {
		return 1
	}
	return 1 + (scale-1)*0.36
}

// qaCitationPreview renders Kokonut UI's warm-gliding floating preview card
// above (or below) the active inline source chip.
func (a *App) qaCitationPreview(s *qaSession) {
	scale := qaCitationScale(a.qaReadingStyle().scale)
	c := ui.Current()
	p := &s.preview
	if !p.open || p.turn == nil || len(p.nums) == 0 {
		return
	}
	var refs []citeRef
	for _, n := range p.nums {
		if r, ok := p.turn.view.byNum[n]; ok {
			refs = append(refs, r)
		}
	}
	if len(refs) == 0 {
		return
	}
	t := c.Theme()
	cols := qaCitationColors(t)

	winH := c.Size().Peek().Height
	cardW := p.cardW
	if cardW <= 0 {
		cardW = qaPreviewCardWidth
	}

	ui.Overlay(func() {
		card := ui.Column().Key("qa-cite-preview").Style(style.Position(style.Absolute), style.Left(p.renderedX), style.Width(cardW), style.Padding(4), style.Radius(12), style.Background(cols.cardFill), style.BorderWidth(1), style.BorderColor(cols.cardBorder), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -4, Color: cols.cardShadow})).
			IgnoreInput(true).Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond, Ease: qaCiteEase}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Scale(0.97), style.Opacity(0)), style.Exit(style.Scale(0.97), style.Opacity(0))))
		switch p.place {
		case qaPlaceLeft:
			card.Style(style.Top(p.renderedY)).Style(style.Origin(1, 0.5))
		case qaPlaceBelow:
			card.Style(style.Top(min(p.renderedY, max(winH-120, 8)))).Style(style.Origin(0.5, 0))
		default:
			card.Style(style.Bottom(max(winH-p.renderedY, 8))).Style(style.Origin(0.5, 1))
		}
		card.Draw(func(_ *ui.Painter, r ui.Rect) {
			p.cardH = r.H
		})
		card.Children(func() {
			ui.Column().Key("body").Children(func() {
				for _, ref := range refs {
					ui.Column().Key(fmt.Sprintf("src-%d", ref.n)).Style(style.Padding(10), style.Radius(8), style.Gap(5)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							qaMonogram(ref.title, 16*scale, 4*scale, cols)
							ui.Text(qaPreviewOrigin(ref)).Style(style.FontSize(11.5*scale), style.TextColor(cols.cardMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
							ui.Spacer()
							ui.Text(strconv.Itoa(ref.n)).Style(style.FontSize(11.5*scale), style.FontFeatures("tnum"), style.TextColor(cols.cardMuted), style.NoWrap(true), style.NoShrink(true))
						})
						ui.Text(qaPreviewHeading(ref)).Style(style.FontSize(13.5*scale), style.FontWeight(550), style.LineHeight(1.35), style.TextColor(cols.cardTitle), style.MaxLines(2))
						if ref.excerpt != "" {
							ui.Text(ref.excerpt).Style(style.FontSize(12*scale), style.LineHeight(1.5), style.TextColor(cols.cardMuted), style.MaxLines(3))
						}
					})
				}
			})
		})
	})
}

func qaPreviewOrigin(ref citeRef) string {
	title := docName(ref.title)
	if title == "" {
		title = vault.Title(ref.cite.Path)
	}
	loc := humanLines(ref.cite.From, ref.cite.To)
	if ref.folder != "" {
		return ref.folder + " / " + title + " · " + loc
	}
	return title + " · " + loc
}

func qaPreviewHeading(ref citeRef) string {
	if ref.section != "" {
		return ref.section
	}
	title := docName(ref.title)
	if title == "" {
		return vault.Title(ref.cite.Path)
	}
	return title
}

func qaSourcesCountLabel(n int) string {
	if n == 1 {
		return i18n.T("1 个来源")
	}
	return fmt.Sprintf(i18n.T("%d 个来源"), n)
}

func qaSourceRowTitle(ref citeRef) string {
	title := docName(ref.title)
	if title == "" {
		title = vault.Title(ref.cite.Path)
	}
	if ref.section != "" {
		return title + " · " + ref.section
	}
	return title
}

func qaSourceShortFolder(folder string) string {
	if folder == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(folder, " / ", "/"))
}

// qaSources renders Kokonut UI's stacked-monogram toggle pill and collapsible
// numbered sources list at the bottom of a finished answer.
func (a *App) qaSources(spaceID string, turn *qaTurn) {
	c := ui.Current()
	refs := turn.view.refs
	if len(refs) == 0 {
		return
	}
	t := c.Theme()
	cols := qaCitationColors(t)
	countLabel := qaSourcesCountLabel(len(refs))
	scale := qaCitationScale(a.qaReadingStyle().scale)

	ui.Column().Key("sources").Style(style.Padding(4, 0, 0, 0)).Children(func() {
		ui.Row().Children(func() {
			btn := ui.Row().Key("sources-toggle").Style(style.Padding(4, 10, 4, 4), style.Gap(8), style.Radius(999), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
				Role(ui.RoleButton).Label(countLabel)
			btn.Style(style.Hover(style.Background(cols.toggleHover)))
			btn.Children(func() {
				k := min(len(refs), 4)
				circleD := 20 * scale
				stepX := 16 * scale
				ringPad := 2 * scale
				stackW := circleD + float32(max(0, k-1))*stepX
				ui.Box().Key("stack").Style(style.Width(stackW), style.Height(circleD)).Style(style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
					for i := range k {
						cx := r.X + float32(i)*stepX
						p.Fill(ui.Rect{X: cx - ringPad, Y: r.Y - ringPad, W: circleD + 2*ringPad, H: circleD + 2*ringPad}, cols.stackRing, circleD/2+ringPad)
						circle := ui.Rect{X: cx, Y: r.Y, W: circleD, H: circleD}
						glyph, isEmoji := qaMonogramGlyph(refs[i].title)
						if isEmoji {
							p.Fill(circle, cols.monoFill, circleD/2)
							sp := ui.Span{Text: glyph, Style: style.Of(style.FontSize(11*scale), style.TextColor(cols.monoInk))}
							mw, mh := measureSpan(sp)
							p.RichText(circle.X+(circle.W-mw)/2, circle.Y+(circle.H-mh)/2, 0, sp)
						} else {
							p.Fill(circle, cols.monoFill, circleD/2)
							sp := ui.Span{Text: glyph, Style: style.Of(style.FontSize(9.5*scale), style.FontWeight(600), style.TextColor(cols.monoInk))}
							mw, mh := measureSpan(sp)
							p.RichText(circle.X+(circle.W-mw)/2, circle.Y+(circle.H-mh)/2, 0, sp)
						}
					}
				})
				ui.Text(countLabel).Style(style.FontSize(12*scale), style.FontWeight(500), style.TextColor(cols.toggleInk), style.NoWrap(true))
				rot := func() style.Transform {
					a.watchModel()
					if turn.sourcesOpen {
						return style.Transform{Rotate: 180}
					}
					return style.Transform{}
				}
				chevD := 14 * scale
				ui.Box().Key("chev").Style(style.Width(chevD), style.Height(chevD)).Style(style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
					Style(style.Pose(rot), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: qaCiteEase}, Pose: true})).
					Children(func() {
						ui.Icon(iconChevronDown).Style(style.FontSize(13.5*scale), style.TextColor(cols.chevInk))
					})
			})
			btn.OnClick(func() {
				turn.sourcesOpen = !turn.sourcesOpen
				a.modelChanged()
			})
		})

		ui.Show(func() bool { a.watchModel(); return turn.sourcesOpen }, func() {

			ui.Column().Key("sources-list").Style(style.Padding(6, 0, 0, 0), style.Gap(2), style.Overflow(style.Clip)).
				Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: qaCiteEase}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Collapse(true), style.Opacity(0)), style.Exit(style.Collapse(true), style.Opacity(0)))).Children(func() {
				for _, ref := range refs {
					title := qaSourceRowTitle(ref)
					lines := humanLines(ref.cite.From, ref.cite.To)
					row := ui.Row().Key(fmt.Sprintf("src-%d", ref.n)).Style(style.Padding(6, 8), style.Radius(8), style.Gap(9), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
						Role(ui.RoleLink).Label(fmt.Sprintf("%d %s %s", ref.n, title, lines))
					hover := ui.NewSignal(false)
					row.OnHover(hover.Set)
					active := func() bool { return hover.Get() || (row.Focused() && row.FocusVisible()) }
					row.Style(style.Hover(style.Background(cols.rowHover)), style.FocusVisible(style.Background(cols.rowHover)))
					ui.Watch(active, func(on, was bool) {
						if on {
							turn.hoverSource = ref.n
						} else if was && turn.hoverSource == ref.n {
							turn.hoverSource = 0
						} else {
							return
						}
						a.modelChanged()
					})
					row.Children(func() {
						ui.Text(strconv.Itoa(ref.n)).Style(style.MinWidth(14*scale), style.TextAlign(style.End), style.FontSize(12*scale), style.FontFeatures("tnum"), style.TextColor(cols.rowMeta), style.NoWrap(true), style.NoShrink(true))
						qaMonogram(ref.title, 16*scale, 4*scale, cols)
						// Keep the title and location readable even at 200% in a narrow
						// panel. Let the location move to its own line when necessary.
						ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Wrap(true), style.GapX(6), style.GapY(2), style.Align(style.Center)).Children(func() {
							ui.Text(title).Style(style.FontSize(13*scale), style.TextColor(cols.rowTitle), style.Grow(1), style.Shrink(1), style.MinWidth(0))
							location := lines
							if sf := qaSourceShortFolder(ref.folder); sf != "" {
								location = sf + " · " + lines
							}
							ui.Text(location).Style(style.FontSize(11.5*scale), style.TextColor(cols.rowMeta), style.Shrink(1), style.MinWidth(0))
						})
						arrowCol := func() style.Color {
							if active() {
								return cols.arrowHover
							}
							return cols.arrowInk
						}
						ui.Icon(iconArrowUpRight).Style(style.FontSize(13.5*scale), style.TextColor(arrowCol), style.NoShrink(true))
					})
					row.OnClick(func() {
						a.openCitation(spaceID, ref.cite)
					})
				}
			})
		})
	})
}
