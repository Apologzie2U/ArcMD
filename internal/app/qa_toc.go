package app

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Floating conversation outline (TOC) for the active Assistant thread,
// modeled on Petrichor's FloatingToc / QaThreadToc: quiet right-edge tick
// lines at rest that expand into a translucent card on hover or keyboard
// focus, highlighting the current message and jumping on click.

const (
	qaTOCClickLockDuration = 900 * time.Millisecond
	qaTOCExpandedWidth     = float32(196)
	qaTOCMaxHeight         = float32(340)
	qaTOCExpandedRowEstH   = float32(30)
	qaTOCQuestionBarW      = float32(14)
	qaTOCQuestionActiveW   = float32(22)
	qaTOCAnswerBarW        = float32(10)
	qaTOCAnswerActiveW     = float32(18)
)

var (
	qaTOCImgRe     = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	qaTOCLinkRe    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	qaTOCHeadingRe = regexp.MustCompile(`^#{1,6}[ \t]+(.+)$`)
)

// qaTOCItem is one entry in the active conversation outline.
type qaTOCItem struct {
	id       string
	label    string
	isAnswer bool
	turnIdx  int
	rowIdx   int
}

type qaTOCState struct {
	activeID   string
	lastReveal string
	lockUntil  time.Time
	hovered    bool
	scroll     uistate.ScrollPosition
}

var (
	qaTOCMu     sync.Mutex
	qaTOCStates = map[*qaSession]*qaTOCState{}
)

func qaTOCStateFor(s *qaSession) *qaTOCState {
	if s == nil {
		return &qaTOCState{}
	}
	qaTOCMu.Lock()
	defer qaTOCMu.Unlock()
	if st, ok := qaTOCStates[s]; ok {
		return st
	}
	st := &qaTOCState{}
	qaTOCStates[s] = st
	return st
}

// clearQATOCState drops the cached outline state for a retired session.
func clearQATOCState(s *qaSession) {
	if s == nil {
		return
	}
	qaTOCMu.Lock()
	delete(qaTOCStates, s)
	qaTOCMu.Unlock()
}

// buildQATOCItems derives outline entries from the session's turns and
// flattens their target indices into rows for s.list.ScrollTo.
func buildQATOCItems(s *qaSession, rows []qaRow) []qaTOCItem {
	if s == nil || len(s.turns) == 0 {
		return nil
	}
	qRows := make(map[*qaTurn]int, len(s.turns))
	aRows := make(map[*qaTurn]int, len(s.turns))
	for i, r := range rows {
		if r.turn == nil {
			continue
		}
		switch r.kind {
		case qaQuestionRow:
			if _, ok := qRows[r.turn]; !ok {
				qRows[r.turn] = i
			}
		case qaAnswerRow:
			if _, ok := aRows[r.turn]; !ok {
				aRows[r.turn] = i
			}
		}
	}

	items := make([]qaTOCItem, 0, len(s.turns)*2)
	for ti, turn := range s.turns {
		if turn == nil {
			continue
		}
		qIdx, ok := qRows[turn]
		if !ok {
			qIdx = -1
		}
		items = append(items, qaTOCItem{
			id:       fmt.Sprintf("q-%d", ti),
			label:    deriveQATOCLabel(false, turn.question),
			isAnswer: false,
			turnIdx:  ti,
			rowIdx:   qIdx,
		})

		display := turn.displayAnswer()
		hasAnswer := strings.TrimSpace(display) != "" ||
			len(turn.view.blocks) > 0 ||
			(!turn.running && strings.TrimSpace(turn.answer) != "")
		if !hasAnswer {
			continue
		}
		rawAns := display
		if strings.TrimSpace(rawAns) == "" && !turn.running {
			rawAns = turn.answer
		}
		aIdx, hasARow := aRows[turn]
		if !hasARow {
			aIdx = qIdx
		}
		items = append(items, qaTOCItem{
			id:       fmt.Sprintf("a-%d", ti),
			label:    deriveQATOCLabel(true, rawAns),
			isAnswer: true,
			turnIdx:  ti,
			rowIdx:   aIdx,
		})
	}
	return items
}

// deriveQATOCLabel produces a concise single-line title for a question or reply.
// Assistant replies prefer the first Markdown heading outside fenced code
// blocks, falling back to the first non-empty non-fence line.
func deriveQATOCLabel(isAnswer bool, raw string) string {
	fallback := i18n.T("（空消息）")
	if isAnswer {
		fallback = i18n.T("AI 回答")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	if !isAnswer {
		if cleaned := stripQATOCInlineMarkdown(trimmed); cleaned != "" {
			return cleaned
		}
		return fallback
	}

	lines := strings.Split(trimmed, "\n")
	inFence := false
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := qaTOCHeadingRe.FindStringSubmatch(line); len(m) == 2 {
			if cleaned := stripQATOCInlineMarkdown(m[1]); cleaned != "" {
				return cleaned
			}
		}
	}
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			continue
		}
		if cleaned := stripQATOCInlineMarkdown(line); cleaned != "" {
			return cleaned
		}
	}
	return fallback
}

func stripQATOCInlineMarkdown(s string) string {
	s = qaTOCImgRe.ReplaceAllString(s, "$1")
	s = qaTOCLinkRe.ReplaceAllString(s, "$1")
	var b strings.Builder
	b.Grow(len(s))
	inSpace := true
	for _, r := range s {
		switch r {
		case '*', '_', '~', '`', '#', '>':
			continue
		}
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		b.WriteRune(r)
		inSpace = false
	}
	return strings.TrimSpace(b.String())
}

func qaTOCHasID(items []qaTOCItem, id string) bool {
	for _, item := range items {
		if item.id == id {
			return true
		}
	}
	return false
}

// resolveQATOCActiveID determines which outline entry should be highlighted:
//   - within the click debounce window, keeps the clicked entry if still present;
//   - at the end of the conversation list, highlights the final entry;
//   - otherwise highlights the last entry whose rowIdx <= firstVisible.
func resolveQATOCActiveID(items []qaTOCItem, st *qaTOCState, now time.Time, atEnd bool, firstVisible int) string {
	if len(items) == 0 {
		return ""
	}
	if st != nil && st.activeID != "" && now.Before(st.lockUntil) && qaTOCHasID(items, st.activeID) {
		return st.activeID
	}
	if atEnd {
		return items[len(items)-1].id
	}
	if firstVisible < 0 {
		if st != nil && st.activeID != "" && qaTOCHasID(items, st.activeID) {
			return st.activeID
		}
		return items[0].id
	}
	active := items[0].id
	for _, item := range items {
		if item.rowIdx >= 0 && item.rowIdx <= firstVisible {
			active = item.id
		}
	}
	return active
}

// qaThreadTOC renders the right-edge floating conversation outline inside
// qa-list-wrap without pushing or reflowing the conversation list.
func (a *App) qaThreadTOC(spaceID string, s *qaSession, rows []qaRow) {
	if s == nil || s.list == nil {
		return
	}
	c := ui.Current()
	items := buildQATOCItems(s, rows)
	if len(items) == 0 {
		return
	}

	st := qaTOCStateFor(s)
	panelH := s.preview.panelRect.H
	panelW := s.preview.panelRect.W
	maxH := qaTOCMaxHeight
	topOffset := float32(16)
	if panelH > 0 {
		maxH = min(qaTOCMaxHeight, max(float32(96), panelH*0.55))
		topOffset = max(float32(12), min(panelH*0.18, panelH-maxH-44))
	}
	expW := qaTOCExpandedWidth
	if panelW > 0 {
		expW = min(qaTOCExpandedWidth, max(float32(120), panelW-24))
	}

	// The active entry follows the conversation as it scrolls: the memo reads
	// the list's scroll position, and the model clock that ends a click lock.
	picked := ui.NewSignal(0)
	activeID := ui.NewMemo(func() string {
		a.watchModel()
		picked.Get()
		if s.scroll != nil {
			s.scroll.Y()
		}
		if s.list == nil {
			return resolveQATOCActiveID(items, st, c.Now(), false, -1)
		}
		firstVis, _ := s.list.Visible()
		return resolveQATOCActiveID(items, st, c.Now(), s.list.AtEnd(), firstVis)
	})
	isActive := func(id string) func() bool {
		return func() bool { return activeID.Get() == id }
	}
	// Keep the active entry centered in the TOC scroll container when the
	// active message changes (outside the click debounce lock).
	ui.Watch(activeID.Get, func(id, _ string) {
		st.activeID = id
		if id == "" || id == st.lastReveal || c.Now().Before(st.lockUntil) {
			return
		}
		st.lastReveal = id
		revealQATOCItem(c, st, items, id, maxH)
	})
	selectItem := func(item qaTOCItem) {
		a.selectQATOCItem(s, st, item, len(rows))
		revealQATOCItem(c, st, items, item.id, maxH)
		picked.Update(func(n int) int { return n + 1 })
	}

	t := c.Theme()
	col := previewColors(t, a.look)
	nav := ui.Column().Key("qa-toc-"+spaceID).Style(style.Position(style.Absolute), style.Right(2), style.Top(topOffset)).
		Role(ui.RoleGroup).Label(i18n.T("对话大纲"))

	// One tree for both looks, as Petrichor's .ftoc: hover or keyboard focus
	// grows the labels and fades the card in while the ticks shrink away,
	// all transitioned rather than swapped.
	over := ui.NewSignal(st.hovered)
	nav.OnHover(func(in bool) { st.hovered = in; over.Set(in) })
	var rowEls []ui.Element
	expanded := ui.NewMemo(func() bool {
		if over.Get() {
			return true
		}
		for _, el := range rowEls {
			if el.FocusVisible() {
				return true
			}
		}
		return false
	})
	reduce := c.Preferences().ReduceMotion
	ease := ui.CubicBezier(0.4, 0, 0.2, 1)
	animate := func(el ui.Element, d time.Duration) {
		if !reduce {
			el.Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: d, Ease: ease}, Colors: true, Shadow: true})))
		}
	}
	// Sizes follow one animated progress through layout, as CSS max-width
	// does, so the right-anchored outline grows leftward frame by frame.
	open := ui.AnimateTo(func() float32 {
		if expanded.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 400 * time.Millisecond, Ease: ease})
	on := func(opened, closed float32) func() float32 {
		return func() float32 { return closed + (opened-closed)*open.Get() }
	}
	cardShadow := []style.BoxShadow{{X: 0, Y: 8, Blur: 32, Spread: 0, Color: col.shadow}}
	noShadow := []style.BoxShadow{{X: 0, Y: 8, Blur: 32, Spread: 0, Color: col.shadow.Alpha(0)}}
	fill, line := col.fill.Alpha(0.95), col.hairline
	textW := expW - 18

	nav.Children(func() {
		body := ui.Column().Key("qa-toc-card").Style(style.Padding(8), style.Radius(12), style.BorderWidth(1), style.Overflow(style.Clip)).
			Style(style.Background(func() style.Color {
				if expanded.Get() {
					return fill
				}
				return fill.Alpha(0)
			}), style.BorderColor(func() style.Color {
				if expanded.Get() {
					return line
				}
				return line.Alpha(0)
			}), style.Shadow(func() []style.BoxShadow {
				if expanded.Get() {
					return cardShadow
				}
				return noShadow
			}))
		animate(body, 400*time.Millisecond)
		body.Children(func() {
			scroll := ui.ScrollView().Key("qa-toc-scroll-"+spaceID).
				TrackScroll(st.scroll.Track()).ScrollbarAxes(false, true).
				Style(style.MaxHeight(maxH), style.MinHeight(0), style.Width(on(textW, qaTOCQuestionActiveW)))
			scroll.Children(func() {
				ui.Column().Key("qa-toc-list").Style(style.Gap(6)).Children(func() {
					for _, item := range items {
						active := isActive(item.id)
						lineW, activeW, indent := qaTOCQuestionBarW, qaTOCQuestionActiveW, float32(8)
						ink, hot := style.Palette.Text.Alpha(.70), style.Palette.Text.Alpha(.90)
						if item.isAnswer {
							lineW, activeW, indent = qaTOCAnswerBarW, qaTOCAnswerActiveW, 20
							ink, hot = style.Palette.Text.Alpha(.48), style.Palette.Text.Alpha(.76)
						}
						row := ui.Row().Key(item.id).Style(style.Height(24), style.Padding(4, 0), style.Align(style.Center), style.Justify(style.End), style.Radius(6), style.Cursor(style.CursorPointer)).
							Focusable().Role(ui.RoleButton).AccessSelected(active).Label(func() string {
							if expanded.Get() {
								return item.label
							}
							return ""
						})
						rowEls = append(rowEls, row)
						overRow := hoverState(row)
						hoverFillC := hoverFill(t)
						row.Style(style.Background(func() style.Color {
							if expanded.Get() && (active() || overRow.Get()) {
								return hoverFillC
							}
							return hoverFillC.Alpha(0)
						}))
						if !reduce {
							row.Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 250 * time.Millisecond, Ease: ease}, Colors: true})))
						}
						markColor := style.Palette.Text.Alpha(0.78)
						ui.Effect(func() {
							expanded.Get()
							active()
							row.Repaint()
						})
						row.DrawOver(func(p *ui.Painter, r ui.Rect) {
							if !ui.Untrack(func() bool { return expanded.Get() && active() }) {
								return
							}
							if h := max(float32(0), r.H-8); h > 0 {
								p.Fill(ui.Rect{X: r.X, Y: r.Y + 4, W: 2, H: h}, markColor, 1)
							}
						})
						activeInk := style.Palette.Text.Alpha(.90)
						lineC, lineHot, lineActive := style.Palette.Text.Alpha(.20), style.Palette.Text.Alpha(.48), style.Palette.Text.Alpha(.80)
						row.Children(func() {
							ui.Box().Key("indent").Style(style.Width(on(indent, 0)), style.NoShrink(true))
							// Labels exist only while the card is opening or open, so the
							// collapsed ticks carry no hidden text.
							ui.Show(func() bool { return open.Get() > 0 }, func() {
								label := ui.Text(item.label).Key("label").Style(style.FontSize(12), style.SingleLine(true), style.NoShrink(true)).
									Style(style.Width(on(textW-indent-6, 0)), style.Opacity(on(1, 0)), style.FontWeight(func() style.Weight {
										if active() {
											return 500
										}
										return 400
									}), style.TextColor(func() style.Color {
										if active() {
											return activeInk
										}
										return hoverValue(overRow, ink, hot)()
									}))
								animate(label, 400*time.Millisecond)
							})
							barW := ui.AnimateTo(func() float32 {
								if active() {
									return activeW
								}
								return lineW
							}, ui.Animation{Duration: 350 * time.Millisecond, Ease: ease})
							bar := ui.Box().Key("bar").Style(style.Height(2), style.Radius(1), style.NoShrink(true)).
								Style(style.Width(func() float32 { return barW.Get() * (1 - open.Get()) }), style.Opacity(on(0, 1)), style.Background(func() style.Color {
									if active() {
										return lineActive
									}
									return hoverValue(overRow, lineC, lineHot)()
								}))
							animate(bar, 350*time.Millisecond)
						})
						row.OnClick(func() { selectItem(item) })
					}
				})
			})
		})
	})
}

func (a *App) selectQATOCItem(s *qaSession, st *qaTOCState, item qaTOCItem, rowCount int) {
	c := ui.Current()
	st.activeID = item.id
	st.lastReveal = item.id
	st.lockUntil = c.Now().Add(qaTOCClickLockDuration)
	if s.list != nil && item.rowIdx >= 0 && item.rowIdx < rowCount {
		s.cancelWheel()
		s.list.HoldPlace()
		s.list.ScrollTo(item.rowIdx, style.Start, ui.Smooth)
	}
	a.wakeModelAfter(qaTOCClickLockDuration)
}

// revealQATOCItem glides the outline's own scroll so the entry sits in the
// middle of the card, as Petrichor's FloatingToc revealItem does.
func revealQATOCItem(c *ui.Context, st *qaTOCState, items []qaTOCItem, id string, maxH float32) {
	if st.scroll.MaxY() <= 0 {
		return
	}
	for i, item := range items {
		if item.id != id {
			continue
		}
		target := float32(i)*qaTOCExpandedRowEstH - maxH/2 + qaTOCExpandedRowEstH/2
		target = max(0, min(target, st.scroll.MaxY()))
		if c.Preferences().ReduceMotion {
			st.scroll.ScrollTo(st.scroll.X(), target)
		} else {
			st.scroll.ScrollTo(st.scroll.X(), target, ui.Smooth)
		}
		return
	}
}
