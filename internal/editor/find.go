package editor

// Find and replace: ⌘F opens a box at the page's top right that finds text
// case-insensitively in every block, folded ones included; ⇧⌘H opens it
// with replace. Enter steps to the next match, ⇧Enter to the one before.

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// finder is the state of the find box.
type finder struct {
	open, replace, external bool
	query, with             string
	// matches are in document order, as UTF-16 ranges of the plain text;
	// current indexes them.
	matches []ui.TextInputRange
	current int
	// key is what matches were found for.
	key      string
	queryKey string
	revision uint64
	doc      *document.Document
	matcher  textMatcher
	// focus asks the query field for the keyboard.
	focus bool
	// pulsePending and pulseAt briefly accent the active match after stepping.
	pulsePending bool
	pulseAt      time.Time
}

// findIn finds query in text case-insensitively, without overlaps; the
// ranges are UTF-16 offsets into text.
func findIn(text, query string) [][2]int { m := newTextMatcher(query); return m.find(text) }

// KMP folds one rune at a time and keeps only a pattern-sized ring of UTF-16
// starts. Repeated-prefix queries stay linear and do not allocate per text rune.
type textMatcher struct {
	pattern         []rune
	failure, starts []int
}

func newTextMatcher(query string) textMatcher {
	q := []rune(strings.Map(unicode.ToLower, query))
	m := textMatcher{q, make([]int, len(q)), make([]int, len(q))}
	for i, j := 1, 0; i < len(q); i++ {
		for j > 0 && q[i] != q[j] {
			j = m.failure[j-1]
		}
		if q[i] == q[j] {
			j++
		}
		m.failure[i] = j
	}
	return m
}
func (m *textMatcher) find(text string) [][2]int {
	q := m.pattern
	if len(q) == 0 || len(text) < len(q) {
		return nil
	}
	var out [][2]int
	units, index, matched := 0, 0, 0
	for _, r := range text {
		m.starts[index%len(q)] = units
		units += runeUnits(r)
		r = unicode.ToLower(r)
		for matched > 0 && r != q[matched] {
			matched = m.failure[matched-1]
		}
		if r == q[matched] {
			matched++
		}
		if matched == len(q) {
			out = append(out, [2]int{m.starts[(index-len(q)+1)%len(q)], units})
			matched = 0 // the existing find contract excludes overlapping matches
		}
		index++
	}
	return out
}

// OpenFind opens the find box, with replace when replace is set. A
// selection within one line seeds the query, as a browser's find bar does.
func (e *Editor) OpenFind(replace bool) {
	if e.ReadOnly {
		replace = false
		e.find.replace = false
	}
	r := e.Selection().Range
	if r.Start != r.End {
		if text, _ := e.TextForRange(r); !strings.ContainsAny(text, "\n ") {
			e.find.query = text
		}
	}
	e.selTurnOpen, e.selAlignOpen = false, false
	e.find.open, e.find.replace, e.find.focus = true, replace || e.find.replace && e.find.open, true
	e.find.key = ""
	e.invalidate()
}

// FindText opens the find box on query and scrolls to its first match, as
// the command bar does when it opens a document at text it found there.
// The box takes the keyboard, so Enter steps on through the matches and
// Escape returns to the page.
func (e *Editor) FindText(query string) {
	f := &e.find
	f.query, f.open, f.replace, f.focus = query, true, false, true
	f.key, f.current = "", 0
	e.refreshMatches()
	e.showMatch()
	e.invalidate()
}

// FindTextWithFallback searches for query literally first and falls back to
// fallback when the document matches multi-keyword terms rather than the literal phrase.
func (e *Editor) FindTextWithFallback(query, fallback string) {
	e.FindText(query)
	if len(e.find.matches) == 0 && fallback != "" && fallback != query {
		e.FindText(fallback)
	}
}

// FindQuery is the find box's query while it is open.
func (e *Editor) FindQuery() (string, bool) { return e.find.query, e.find.open }

// SetExternalSearch configures read-only external find highlighting (used by
// BookView) without opening the editor's own find box.
func (e *Editor) SetExternalSearch(query string, activeIdx int, scroll bool) {
	f := &e.find
	if strings.TrimSpace(query) == "" {
		f.external = false
		f.query = ""
		f.matches = nil
		f.key = ""
		f.current = 0
		e.invalidate()
		return
	}
	f.external = true
	f.open = false
	f.replace = false
	f.query = query
	e.refreshMatches()
	if len(f.matches) > 0 {
		if activeIdx < 0 {
			activeIdx = 0
		} else if activeIdx >= len(f.matches) {
			activeIdx = len(f.matches) - 1
		}
		f.current = activeIdx
		if scroll {
			e.showMatch()
		}
	} else {
		f.current = 0
	}
	e.invalidate()
}

// closeFind puts the find box away and gives the page the keyboard back.
func (e *Editor) closeFind() {
	e.find.open = false
	e.Focus()
}

// refreshMatches finds the query again when it or the document changed.
func (e *Editor) refreshMatches() {
	f := &e.find
	key := fmt.Sprint(e.Revision(), "\x00", f.query)
	if key == f.key {
		return
	}
	sameQuery := f.queryKey == f.query
	if !sameQuery {
		f.matcher = newTextMatcher(f.query)
	}
	if change, ok := e.TextChangeSince(f.revision); ok && sameQuery && f.doc == e.Doc && f.key != "" {
		first := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].Start >= change.Start })
		last := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].Start > change.BeforeEnd })
		delta := change.AfterEnd - change.BeforeEnd
		for i := last; i < len(f.matches); i++ {
			f.matches[i].Start += delta
			f.matches[i].End += delta
		}
		var updated []ui.TextInputRange
		for _, m := range f.matcher.find(change.After) {
			updated = append(updated, ui.TextInputRange{Start: change.Start + m[0], End: change.Start + m[1]})
		}
		f.matches = slices.Replace(f.matches, first, last, updated...)
	} else {
		f.matches = f.matches[:0]
		if f.query != "" {
			for _, leaf := range e.Doc.Leaves() {
				for _, m := range f.matcher.find(leaf.Block.Text()) {
					f.matches = append(f.matches, ui.TextInputRange{Start: leaf.Start + m[0], End: leaf.Start + m[1]})
				}
			}
		}
	}
	f.key, f.queryKey, f.revision, f.doc = key, f.query, e.Revision(), e.Doc
	f.current = max(0, min(f.current, len(f.matches)-1))
}

// stepMatch moves to the next (1) or previous (-1) match and shows it,
// unfolding a section that hides it.
func (e *Editor) stepMatch(delta int) {
	f := &e.find
	if len(f.matches) == 0 {
		return
	}
	f.current = (f.current + delta + len(f.matches)) % len(f.matches)
	e.showMatch()
}

// showMatch scrolls the current match into view.
func (e *Editor) showMatch() {
	f := &e.find
	if f.current >= len(f.matches) {
		return
	}
	m := f.matches[f.current]
	leaf := e.Engine.LeafAt(m.Start)
	if e.Engine.Reveal(leaf.Owner) || e.Engine.Reveal(leaf.Block.ID) {
		e.sync()
	}
	e.revealAt = &m
	f.pulsePending = true
	f.pulseAt = time.Time{}
}

// replaceCurrent replaces the current match and moves on to the next.
func (e *Editor) replaceCurrent() {
	e.UnmarkText()
	e.refreshMatches()
	f := &e.find
	if e.ReadOnly || f.current >= len(f.matches) {
		return
	}
	e.replaceMatch(f.matches[f.current])
	e.sync()
	e.refreshMatches()
	if len(f.matches) > 0 {
		// Resume after the inserted text, even when it contains the query.
		next := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].Start >= e.Caret })
		f.current = next % len(f.matches)
		e.showMatch()
	}
}

// Each replacement takes the formatting of its own match. Literal replacement
// also keeps Markdown prefixes in the replacement field from changing block types.
func (e *Editor) replaceMatch(m ui.TextInputRange) {
	e.Explicit = false
	e.Engine.ReplaceLiteral(m.Start, m.End, e.find.with)
}

// replaceAll replaces every match as one step of the undo history.
func (e *Editor) replaceAll() {
	e.UnmarkText()
	e.refreshMatches()
	f := &e.find
	if e.ReadOnly || len(f.matches) == 0 {
		return
	}
	matches := slices.Clone(f.matches)
	e.Engine.Edit(func() {
		for i := len(matches) - 1; i >= 0; i-- {
			e.replaceMatch(matches[i])
		}
	})
	e.sync()
	e.refreshMatches()
}

// findShortcuts opens and steers the find box from anywhere in the window.
func (e *Editor) findShortcuts() {
	{
		b := e.binding("find")
		ui.Shortcut(b.Mods, b.Key, func() {
			defer e.invalidate()
			e.OpenFind(false)
		})
	}
	{
		b := e.binding("replace")
		ui.Shortcut(b.Mods, b.Key, func() {
			defer e.invalidate()
			e.OpenFind(true)
		})
	}
	if !e.find.open {
		return
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		e.closeFind()
		e.invalidate()
	})
	ui.Shortcut(ui.Shift, ui.KeyEnter, func() {
		e.stepMatch(-1)
		e.invalidate()
	})
	ui.Shortcut(ui.Cmd, ui.KeyG, func() {
		e.stepMatch(1)
		e.invalidate()
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyG, func() {
		e.stepMatch(-1)
		e.invalidate()
	})
}

// FindReplaceToggle is the disclosure shared by the rich-text and source find bars.
func FindReplaceToggle(expanded bool, shortcut string, pg Page) ui.Element {
	label := i18n.T("展开替换")
	angle := float32(0)
	if expanded {
		label = i18n.T("收起替换")
		angle = 90
	}
	tip := label
	if !expanded && shortcut != "" {
		tip += " (" + shortcut + ")"
	}
	toggle := ui.ButtonBase().Key("find-toggle").Label(label).Tooltip(tip).KeepFocus().
		Style(s.Height(26), s.Padding(0, 5), s.Gap(2), s.Radius(5), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.Background(pg.Hover)))
	toggle.Children(func() {
		ui.Icon(iconChevronRight).Style(s.FontSize(12), s.TextColor(pg.CodeText), s.Rotate(angle), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Snappy}))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(pg.CodeText), s.NoWrap(true))
	})
	return toggle
}

// findBox is the find (and replace) box at the page's top right.
func (e *Editor) findBox(paneWidth func() float32) {
	f := &e.find
	if !f.open {
		return
	}
	e.refreshMatches()

	pg := e.page
	focusWith := f.replace && !f.focus && f.query != ""
	button := func(key, label string, icon *ui.SVG, on bool) ui.Element {
		b := ui.ButtonBase().Key(key).Style(s.Width(24), s.Height(24)).Style(s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(label).Tooltip(label).KeepFocus()
		b.Style(s.Hover(s.Background(pg.Hover)))
		if on {
			b.Style(s.Background(pg.Hover))
		}
		b.Children(func() {
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(pg.CodeText))
		})
		return b
	}
	field := func(key, placeholder string, value *string, focus bool) *ui.TextInputElement {
		in := e.textInput(value).Placeholder(placeholder)
		in.Key(key).Label(placeholder).Style(s.FontSize(14), s.Padding(5, 8), s.Grow(1), s.MinWidth(0))
		if focus {
			in.Focus()
		}
		return in
	}
	// Not e.popover: its fields must take the keyboard.
	box := ui.Column().Key("find-box").Style(s.Position(s.Absolute), s.Top(12), s.Padding(8), s.Gap(8), s.Background(pg.Popover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: s.Palette.Text.Alpha(.12)})).
		Style(s.Dynamic(func() s.Attr {
			right := e.findBoxRight()
			return s.Of(s.Right(right), s.Width(min(404, max(0, paneWidth()-right-8))))
		})).
		Style(s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Opacity: true, Pose: true}), s.Enter(s.Opacity(0), s.Scale(0.98), s.Y(-3))))
	box.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			query := field("find-query", i18n.T("查找"), &f.query, false)
			query.OnChange(func() { e.refreshMatches(); e.invalidate() })
			query.OnSubmit(func() { e.stepMatch(1); e.invalidate() })
			ui.Effect(func() {
				e.mount.revision.Get()
				if f.focus {
					f.focus = false
					query.ReplaceText(0, math.MaxInt, f.query)
					query.Focus()
				}
			})
			count := func() string {
				e.mount.revision.Get()
				e.refreshMatches()
				count := i18n.T("无结果")
				if len(f.matches) > 0 {
					count = fmt.Sprintf("%d/%d", f.current+1, len(f.matches))
				}
				if f.query == "" {
					count = ""
				}
				return count
			}
			ui.Text(count).Style(s.FontSize(12), s.TextColor(pg.Caption), s.NoWrap(true), s.MinWidth(44))
			button("find-prev", i18n.T("上一个 (⇧Enter)"), iconArrowUp, false).OnClick(func() {
				e.stepMatch(-1)
				e.invalidate()
			})
			button("find-next", i18n.T("下一个 (Enter)"), iconArrowDown, false).OnClick(func() {
				e.stepMatch(1)
				e.invalidate()
			})
			if !e.ReadOnly {
				FindReplaceToggle(f.replace, e.binding("replace").Label(), pg).OnClick(func() {
					f.replace = !f.replace
					f.focus = !f.replace || f.query == ""
					e.invalidate()
				})
			}
			button("find-close", i18n.T("关闭查找 (Esc)"), iconClose, false).OnClick(func() {
				e.closeFind()
				e.invalidate()
			})
		})
		if !f.replace {
			return
		}
		ui.Row().Key("replace-row").Style(s.Gap(6), s.Align(s.Center)).
			Style(s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), s.Enter(s.Opacity(0), s.Y(-3)))).Children(func() {
			with := field("find-with", i18n.T("替换为"), &f.with, focusWith)
			with.OnSubmit(func() { e.replaceCurrent(); e.invalidate() })
			for _, b := range []struct {
				label string
				run   func()
			}{{i18n.T("替换"), e.replaceCurrent}, {i18n.T("全部替换"), e.replaceAll}} {
				el := ui.ButtonBase().Key("find:"+b.label).Style(s.Height(28), s.Width(80), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(b.label).KeepFocus()
				el.Disabled(func() bool { e.mount.revision.Get(); return len(f.matches) == 0 }).Style(s.Disabled(s.Opacity(.4)), s.Hover(s.Background(pg.Hover)))
				el.Children(func() { ui.Text(b.label).Style(s.FontSize(13), s.TextColor(s.Palette.Text)) })
				el.OnClick(func() {
					b.run()
				})
			}
		})
	})
}

// paintMatches marks the matches on the page, the current one stronger.
func (e *Editor) paintMatches(p *ui.Painter, bounds ui.Rect) {
	f := &e.find
	if (!f.open && !f.external) || len(f.matches) == 0 {
		return
	}
	pulseU := float32(-1)
	if f.pulsePending {
		f.pulsePending = false
		if !e.printing && !e.reduceMotion {
			f.pulseAt = p.Now()
		}
	}
	if !e.printing && !e.reduceMotion && !f.pulseAt.IsZero() {
		const pulseDur = 160 * time.Millisecond
		if elapsed := p.Now().Sub(f.pulseAt); elapsed >= 0 && elapsed < pulseDur {
			pulseU = float32(elapsed) / float32(pulseDur)
			p.AnimationFrame()
		} else {
			f.pulseAt = time.Time{}
		}
	}
	for ri := range e.visibleRows(40) {
		r := *e.indexedRow(ri)
		if r.layout == nil || r.rect.Y+r.rect.H < e.Scroll.Y() || r.rect.Y > e.Scroll.Y()+e.viewport+40 {
			continue
		}
		dx, dy := e.visualOffset(r)
		_, hClipBox, _, _, scrollX, noWrap := e.codeScrollFor(r)
		_, vClipBox, _, _, scrollY, compact := e.codeVScrollFor(r)
		paintRowMatches := func(sx, sy float32) {
			start := sort.Search(len(f.matches), func(i int) bool { return f.matches[i].End > r.leaf.Start })
			for i := start; i < len(f.matches) && f.matches[i].Start < r.leaf.End+1; i++ {
				m := f.matches[i]
				local := ui.TextInputRange{Start: max(0, m.Start-r.leaf.Start), End: min(r.leaf.End, m.End) - r.leaf.Start}
				color := e.page.FindMatch
				isCurrent := i == f.current
				if isCurrent {
					color = e.page.FindCurrent
				}
				for _, rect := range r.layout.HighlightRects(local) {
					rect.X += bounds.X + r.x + dx - sx
					rect.Y += bounds.Y + r.y + dy - sy
					p.Fill(rect, color, 2.5)
					if isCurrent && pulseU >= 0 {
						pad := 1.5 + 4*(1-(1-pulseU)*(1-pulseU))
						ring := ui.Rect{X: rect.X - pad, Y: rect.Y - pad*0.7, W: rect.W + 2*pad, H: rect.H + 1.4*pad}
						p.Border(ring, p.Theme().Accent.Alpha(0.75*(1-pulseU)), 1.5, 4)
					}
				}
			}
		}
		if noWrap || compact {
			var clip ui.Rect
			switch {
			case noWrap && compact:
				clip = intersectRect(hClipBox, vClipBox)
			case noWrap:
				clip = hClipBox
			default:
				clip = vClipBox
			}
			clip.X += bounds.X + dx
			clip.Y += bounds.Y + dy
			p.Clip(clip, 0, func() {
				paintRowMatches(scrollX, scrollY)
			})
		} else {
			paintRowMatches(0, 0)
		}
	}
}
