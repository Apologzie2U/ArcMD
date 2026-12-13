package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const qaTableCellPad = float32(8)

// Lobe's chat variant: 14px / 1.72, .02em tracking, 600 strong text,
// compact heading scale and a 4px quotation rule. Colors use ArcMD tokens.
func (a *App) qaAnswerBlock(spaceID string, s *qaSession, turn *qaTurn, b *qaBlock) {
	c := ui.Current()
	t := c.Theme()

	reading := a.qaReadingStyle()
	index := 0
	text := func(key string, runs []qaRun, ink style.Color, fontSize float32) ui.Element {
		render := func(limit func() float32) ui.Element {
			return a.qaMarkdownText(key, spaceID, s, turn, runs, b.fade, &index, ink, fontSize, limit)
		}
		if !slices.ContainsFunc(runs, func(r qaRun) bool { return len(r.cites) > 0 }) {
			return render(nil)
		}
		// Fit an inline source to the space left beside a list marker or quote
		// rail, not the preferred width of the whole sidebar.
		box := ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
		var el ui.Element
		box.Children(func() { el = render(func() float32 { return box.Size().Get().Width }) })
		return el
	}
	switch b.kind {
	case qaRule:
		ui.Box().Style(style.Height(1), style.Background(separator(t)), style.Padding(7, 0, 7, 0))
	case qaCodeBlock:
		ui.Column().Style(style.Opacity(qaFadeAlpha(c.Now(), b.fade.blockBirth))).Children(func() {
			if isQAMermaidLang(b.language) {
				a.qaMermaidCard(turn, b)
			} else {
				qaMarkdownCode(b, reading)
			}
		})
	case qaHeading:
		text("text", b.runs, style.Palette.Text, b.size).Style(style.FontWeight(style.Weight(700))).Style(style.LineHeight(1.38)).Style(style.Padding(7, 0, 7, 0))
	case qaQuote:
		ui.Row().Style(style.Gap(14)).Children(func() {
			ui.Box().Style(style.Width(4), style.Radius(2), style.AlignSelf(style.Stretch), style.Background(style.Palette.Accent.Alpha(0.35)))
			text("text", b.runs, style.Palette.TextMuted, 14).Style(style.Shrink(1)).Style(style.MinWidth(0))
		})
	case qaListItem:
		ui.Row().Style(style.Gap(8), style.Align(style.Start), style.Padding(0, 0, 0, float32(max(0, b.indent-1))*20)).Children(func() {
			ui.Text(b.marker).Style(style.FontSize(14*reading.scale), style.LineHeight(1.72), style.TextColor(style.Palette.TextMuted), style.MinWidth(20*reading.scale), style.TextAlign(style.End), style.NoShrink(true))
			text("text", b.runs, style.Palette.Text, 14).Style(style.Shrink(1)).Style(style.MinWidth(0))
		})
	case qaTableRow:
		row := ui.Row().Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.5)))
		if b.header {
			row.Style(style.Background(style.Palette.Text.Alpha(0.04))).Style(style.FontWeight(style.Weight(600)))
		}
		row.Children(func() {
			for i, cell := range b.cells {
				box := ui.Box().Key(i).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(qaTableCellPad), style.Overflow(style.Clip))
				box.Children(func() {
					cellWidth := func() float32 { return max(0, box.Size().Get().Width-2*qaTableCellPad) }
					e := a.qaMarkdownText("cell", spaceID, s, turn, cell.runs, b.fade, &index, style.Palette.Text, 14, cellWidth)
					switch cell.align {
					case parser.AlignCenter:
						e.Style(style.TextAlign(style.Center))
					case parser.AlignRight:
						e.Style(style.TextAlign(style.End))
					}
				})
			}
		})
	default:
		text("text", b.runs, style.Palette.Text, 14)
	}
}

func (a *App) qaMarkdownText(key, spaceID string, s *qaSession, turn *qaTurn, runs []qaRun, fade *qaFade, index *int, ink style.Color, fontSize float32, maxChipWidth func() float32) ui.Element {
	c := ui.Current()
	t := c.Theme()
	scale := a.qaReadingStyle().scale
	cols := qaCitationColors(t)
	now := ui.NewSignal(c.Now())
	if fade.active(now.Peek()) {
		ui.OnFrame(func(f ui.Frame) bool { now.Set(f.Now); return fade.active(f.Now) })
	}
	runePos := 0
	para := ui.RichText(func() {
		for i, run := range runs {
			if len(run.cites) > 0 {
				start := *index
				*index++

				nums := make([]int, 0, len(run.cites))
				titles := make([]string, 0, len(run.cites))
				for _, ci := range run.cites {
					n := turn.view.numbers[citeKey(ci)]
					if n > 0 {
						nums = append(nums, n)
					}
					title := vault.Title(ci.Path)
					if ref, ok := turn.view.byNum[n]; ok && ref.title != "" {
						title = ref.title
					}
					titles = append(titles, docName(title))
				}

				first := run.cites[0]
				firstTitle := vault.Title(first.Path)
				firstNum := turn.view.numbers[citeKey(first)]
				if ref, ok := turn.view.byNum[firstNum]; ok && ref.title != "" {
					firstTitle = ref.title
				}
				extra := ""
				if len(run.cites) > 1 {
					extra = fmt.Sprintf("+%d", len(run.cites)-1)
				}
				leftPad := float32(0)
				if runePos > 0 {
					sep := "\u00a0"
					if maxChipWidth != nil {
						sep = " "
					}
					ui.RichText(func() { ui.Text(sep) }).Key(fmt.Sprintf("sp-%d", i))
					runePos++
				}
				citeScale := qaCitationScale(scale)
				rightPad := float32(2) * citeScale
				fit := ui.NewMemo(func() qaChipLayout {
					limit := float32(-1)
					if maxChipWidth != nil {
						limit = maxChipWidth()
					}
					return qaFitChip(turn, firstTitle, extra, firstNum, leftPad, rightPad, limit, citeScale)
				})
				chipH := qaChipObjHeight * citeScale
				targetCenter := (qaChipObjHeight/2 - qaChipObjDescent + max(0, (fontSize-14)*0.3)) * scale
				shift := targetCenter - chipH/2

				chip := ui.Box().Key(i).Style(style.Width(func() float32 { return fit.Get().width }), style.Height(chipH), style.BaselineShift(shift)).
					Style(style.Cursor(style.CursorPointer)).Focusable().FocusRing(false).Role(ui.RoleButton).
					Label(fmt.Sprintf(i18n.T("来源：%s"), strings.Join(titles, ", ")))

				hover := ui.NewSignal(false)
				chip.OnHover(hover.Set)
				ui.Watch(func() bool { return hover.Get() || chip.Focused() && chip.FocusVisible() }, func(active, was bool) {
					if s == nil {
						return
					}
					if active {
						s.preview.observed = nil
						s.preview.observeChip(turn, run.partID, nums, chip.Bounds(), chip.Focused() && chip.FocusVisible())
					} else if obs := s.preview.observed; obs != nil && obs.turn == turn && obs.part == run.partID {
						s.preview.observed = nil
					} else {
						return
					}
					a.modelChanged()
				})
				ui.OnCleanup(func() {
					if s != nil && s.preview.observed != nil && s.preview.observed.turn == turn && s.preview.observed.part == run.partID {
						s.preview.observed = nil
						a.modelChanged()
					}
				})
				glyph, isEmoji := qaMonogramGlyph(firstTitle)
				ui.Effect(func() { a.watchModel(); now.Get(); fit.Get(); chip.Repaint() })
				chip.Draw(func(p *ui.Painter, r ui.Rect) {
					bg, fg := cols.chipFill, cols.chipInk
					if s.isChipLit(turn, run.partID, nums) {
						bg, fg = cols.chipActiveFill, cols.chipActiveInk
					} else if p.Hovered() {
						bg = cols.chipHoverFill
					}
					alpha := fade.alpha(p.Now(), start)
					layout := fit.Peek()
					paintQAChipObject(p, qaDrawnChip{
						leftPad: leftPad, rightPad: rightPad, compact: layout.compact, scale: citeScale,
						monogram: glyph, isEmoji: isEmoji, label: layout.label, extra: layout.extra,
						bg: bg.Alpha(alpha), ink: fg.Alpha(alpha),
						monoBg: cols.monoFill.Alpha(alpha), monoInk: cols.monoInk.Alpha(alpha),
						focusRing: chip.Focused() && chip.FocusVisible(),
					}, r)
				})
				runePos++

				chip.OnClick(func() {
					a.openCitation(spaceID, first)
				})
				continue
			}

			start := *index
			*index += qaRunChars(run)
			styledSpans := func() []ui.Span {
				idx := start
				at := now.Get()
				base := ui.Span{Text: run.text, Style: style.Of(style.FontWeight(style.Weight(run.weight)), style.Italic(run.italic), style.Strikethrough(run.strike), style.TextColor(ink))}
				if run.strike {
					base.Style = style.Of(base.Style, style.TextColor(style.Palette.TextMuted))
				}
				if run.url != "" {
					base.Style = style.Of(base.Style, style.TextColor(style.Palette.Accent))
				}
				if run.code {
					base.Style = style.Of(base.Style, style.Font("monospace"), style.FontSize(12.25*scale), style.Background(style.Palette.Text.Alpha(0.07)), style.Radius(4))
				}
				if run.claimID > 0 {
					a.watchModel()
					lit := s.isClaimLit(turn, run.claimID)
					targetLine := cols.claimLine.Alpha(0)
					if lit {
						targetLine = cols.claimLine
					}
					lineCol := targetLine
					if lineCol.A > 0 {
						base.Style = style.Of(base.Style, style.Underline(true))
						base.Style = style.Of(base.Style, style.DecorationColor(lineCol))
						base.Style = style.Of(base.Style, style.DecorationThickness(1))
					}
					targetFill := cols.claimFill.Alpha(0)
					if lit {
						targetFill = cols.claimFill
					}
					fillCol := targetFill
					if fillCol.A > 0 {
						if run.code {
							if cols.claimFill.A > 0 {
								base.Style = style.Of(base.Style, style.Background(style.Resolve(base.Style).Background().Mix(cols.claimFill, float32(fillCol.A)/float32(cols.claimFill.A))))
							}
						} else {
							base.Style = style.Of(base.Style, style.Background(fillCol))
							base.Style = style.Of(base.Style, style.Radius(3))
						}
					}
				}

				var spans []ui.Span
				if !fade.blockBirth.IsZero() && fade.active(at) {
					a := fade.alpha(at, idx)
					base.Style = style.Of(base.Style, style.TextColor(qaFadeInk(style.Resolve(base.Style).TextColor(), a)))
					if style.Resolve(base.Style).Background().A > 0 {
						base.Style = style.Of(base.Style, style.Background(style.Resolve(base.Style).Background().Alpha(a)))
					}
					if style.Resolve(base.Style).DecorationColor().A > 0 {
						base.Style = style.Of(base.Style, style.DecorationColor(style.Resolve(base.Style).DecorationColor().Alpha(a)))
					}
					spans = []ui.Span{base}
					idx += qaRunChars(run)
				} else if !run.code && fade.active(at) {
					// Colors do not participate in MyGo's shape cache. The span
					// boundaries stay fixed while fading, so glyphs never reflow.
					prefix := 0
					for prefix < len(run.text) && idx < fade.settled {
						_, n := utf8.DecodeRuneInString(run.text[prefix:])
						prefix += n
						idx++
					}
					spans = make([]ui.Span, 0, 1+utf8.RuneCountInString(run.text[prefix:]))
					if prefix > 0 {
						s := base
						s.Text = run.text[:prefix]
						spans = append(spans, s)
					}
					for _, ch := range run.text[prefix:] {
						s := base
						s.Text = string(ch)
						s.Style = style.Of(s.Style, style.TextColor(qaFadeInk(style.Resolve(base.Style).TextColor(), fade.alpha(at, idx))))
						idx++
						spans = append(spans, s)
					}
				} else {
					spans = []ui.Span{base}
					idx += qaRunChars(run)
				}
				return spans
			}
			if run.url != "" && !run.pending && qaWebLink(run.url) {
				// MyGo composes the run itself, not children of a Link.
				// Keep the styled glyphs and the activation on the same run.
				ui.Spans(styledSpans).Key(i).Role(ui.RoleLink).Label(run.text).Tooltip(run.url).OnClick(func() {
					c.OpenURL(run.url)
				})
			} else {
				ui.Spans(styledSpans).Key(i)
			}
			runePos += utf8.RuneCountInString(run.text)
		}
	}).Key(key).Style(style.FontSize(fontSize*scale), style.LineHeight(1.72), style.LetterSpacing(0.28*scale), style.TextColor(ink)).Selectable()
	return para
}

func qaWebLink(url string) bool {
	lower := strings.ToLower(url)
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "mailto:")
}

type qaCodeCardState struct {
	folded     bool
	showSource bool
	canvasW    float32
	copiedAt   time.Time
}

var (
	qaCodeStateMu sync.Mutex
	qaCodeByFade  = map[*qaFade]*qaCodeCardState{}
	qaCodeByBlock = map[*qaBlock]*qaCodeCardState{}
)

func qaCodeStateFor(b *qaBlock) *qaCodeCardState {
	qaCodeStateMu.Lock()
	defer qaCodeStateMu.Unlock()
	if b.fade != nil {
		if st, ok := qaCodeByFade[b.fade]; ok {
			return st
		}
		if len(qaCodeByFade) >= 256 {
			clear(qaCodeByFade)
		}
		st := &qaCodeCardState{}
		qaCodeByFade[b.fade] = st
		return st
	}
	if st, ok := qaCodeByBlock[b]; ok {
		return st
	}
	if len(qaCodeByBlock) >= 256 {
		clear(qaCodeByBlock)
	}
	st := &qaCodeCardState{}
	qaCodeByBlock[b] = st
	return st
}

func qaCodeLineCount(text string) int {
	if text == "" {
		return 1
	}
	return 1 + strings.Count(text, "\n")
}

func qaCodePreviewLine(text string, maxRunes int) (string, bool) {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		line = strings.Join(strings.Fields(line), " ")
		if utf8.RuneCountInString(line) > maxRunes {
			runes := []rune(line)
			line = string(runes[:maxRunes]) + "…"
		}
		return line, false
	}
	return "", true
}

// Wrap only the visual layout; copied text always comes from the original fence.
func qaCodeText(spans []ui.Span, reading qaReadingStyle) {
	body := func() {
		// With prose wrapping, some system text engines paint a hyphen
		// that was never in the code. Break only at grapheme boundaries.
		ui.Spans(spans).Key("code").Style(
			style.MinWidth(0), style.Font("monospace"), style.FontSize(12.5*reading.scale), style.LineHeight(1.62),
			style.NoWrap(reading.codeNoWrap), style.BreakAll(!reading.codeNoWrap), style.Padding(10, 14, 12, 14),
		).Selectable()
	}
	if reading.codeNoWrap {
		ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Key("scroll").Children(body)
	} else {
		body()
	}
}

func qaMarkdownCode(b *qaBlock, reading qaReadingStyle) {
	c := ui.Current()
	t := c.Theme()
	pg := qaCodePage(t)
	state := qaCodeStateFor(b)
	anim := ui.Animation{Duration: 150 * time.Millisecond, Ease: qaCiteEase}

	card := ui.Column().Key("code-card").Style(style.Radius(12), style.Background(pg.CodeFill), style.Shadow(style.BoxShadow{X: 0, Y: 1.5, Blur: 4, Spread: 0, Color: pg.CodeCard.Shadow}), style.Overflow(style.Clip))
	card.Style(style.BorderWidth(1), style.BorderColor(pg.CodeBorder), style.Hover(style.BorderColor(pg.CodeCard.BorderHover)), ui.Animate(&ui.Transition{Animation: anim, Colors: true}))
	hover := ui.NewSignal(false)
	card.OnHover(hover.Set)
	dot := func(color style.Color) func() style.Color {
		return func() style.Color {
			if hover.Get() {
				return color
			}
			return pg.CodeCard.DotRest
		}
	}
	lineCount := qaCodeLineCount(b.text)
	changed := ui.NewSignal(0)
	refresh := func() { changed.Set(changed.Peek() + 1) }
	card.Children(func() {
		ui.DynamicOn(changed.Get, func(int) {
			const copyFeedbackDur = 1500 * time.Millisecond
			wait := state.copiedAt.Add(copyFeedbackDur).Sub(c.Now())
			copied := !state.copiedAt.IsZero() && wait > 0
			if copied {
				ui.OnCleanup(c.After(wait, refresh))
			}
			folded := state.folded

			ui.Row().Key("head").Style(style.Height(34), style.Padding(0, 8, 0, 11), style.Gap(6), style.Align(style.Center), style.Background(pg.CodeCard.HeaderFill)).Children(func() {
				ui.Row().Key("dots").Style(style.Gap(6), style.Align(style.Center), style.Padding(0, 2, 0, 0)).Children(func() {
					ui.Box().Key("d1").Style(style.Width(9), style.Height(9)).Style(style.Radius(4.5), style.Background(dot(pg.CodeCard.DotClose)), style.BorderWidth(1), style.BorderColor(pg.CodeCard.DotRim))
					ui.Box().Key("d2").Style(style.Width(9), style.Height(9)).Style(style.Radius(4.5), style.Background(dot(pg.CodeCard.DotMinimize)), style.BorderWidth(1), style.BorderColor(pg.CodeCard.DotRim))
					ui.Box().Key("d3").Style(style.Width(9), style.Height(9)).Style(style.Radius(4.5), style.Background(dot(pg.CodeCard.DotExpand)), style.BorderWidth(1), style.BorderColor(pg.CodeCard.DotRim))
				})

				foldLabel := i18n.T("折叠代码")
				foldIcon := iconChevronDown
				if folded {
					foldLabel = i18n.T("展开代码")
					foldIcon = iconChevronRight
				}
				foldBtn := ui.Box().Key("fold").Style(style.Width(22), style.Height(22)).Style(style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().
					Role(ui.RoleButton).Label(foldLabel).Tooltip(foldLabel)
				foldInk := pg.CodeCard.HeaderMuted
				foldBtn.Style(style.TextColor(foldInk), style.Hover(style.Background(pg.CodeCard.PillHover), style.TextColor(pg.CodeCard.HeaderInk)))
				foldBtn.Children(func() {
					ui.Icon(foldIcon).Style(style.FontSize(13))
				})
				foldBtn.OnClick(func() {
					state.folded = !state.folded
					refresh()
				})

				ui.Text(editor.CodeLanguageLabel(b.language)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pg.CodeCard.HeaderInk), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))

				headSpace := ui.Box().Key("head-space").Style(style.Grow(1), style.AlignSelf(style.Stretch))
				headSpace.OnPointer(func(ev ui.PointerEvent) {
					if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
						state.folded = !state.folded
						refresh()
					}
				})

				if folded {
					badge := ui.Row().Key("lines").Style(style.Radius(999), style.Padding(2, 8), style.Align(style.Center), style.Background(pg.CodeCard.BadgeFill), style.Cursor(style.CursorPointer)).Role(ui.RoleButton)
					badge.Style(style.Hover(style.Background(pg.CodeCard.PillHover)))
					badge.Children(func() {
						ui.Textf(i18n.T("%d 行"), lineCount).Style(style.FontSize(11), style.TextColor(pg.CodeCard.HeaderMuted), style.NoWrap(true))
					})
					badge.OnClick(func() {
						state.folded = false
						refresh()
					})
				}

				copyBtn := ui.Row().Key("copy").Style(style.Radius(6), style.Padding(4, 8), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("复制代码")).Tooltip(i18n.T("复制代码"))
				if copied {
					copyBtn.Style(style.Background(pg.CodeCard.CopiedFill))
					copyBtn.Children(func() {
						ui.Icon(iconCheck).Style(style.FontSize(12), style.TextColor(pg.CodeCard.CopiedInk))
						ui.Text(i18n.T("已复制")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pg.CodeCard.CopiedInk), style.NoWrap(true))
					})
				} else {
					pillBg := pg.CodeCard.PillFill
					copyBtn.Style(style.Hover(style.Background(pg.CodeCard.PillHover)))
					copyBtn.Style(style.Background(pillBg))
					copyBtn.Children(func() {
						ui.Icon(iconCopy).Style(style.FontSize(12), style.TextColor(pg.CodeCard.HeaderInk))
						ui.Text(i18n.T("复制")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pg.CodeCard.HeaderInk), style.NoWrap(true))
					})
				}
				copyBtn.OnClick(func() {
					c.WriteClipboard(b.text)
					state.copiedAt = c.Now()
					refresh()
				})
			})

			ui.Box().Key("div").Style(style.Height(1), style.Background(pg.CodeCard.HeaderDivider))

			if folded {
				previewLine, empty := qaCodePreviewLine(b.text, 72)
				preview := ui.Row().Key("preview").Style(style.MinHeight(30), style.Padding(0, 12), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("展开代码"))
				preview.Style(style.Hover(style.Background(pg.CodeCard.PreviewHover)))
				preview.Children(func() {
					if empty {
						ui.Text(i18n.T("空代码块")).Style(style.FontSize(12*reading.scale), style.TextColor(pg.Placeholder), style.SingleLine(true))
					} else {
						ui.Text(previewLine).Style(style.Font("monospace"), style.MinWidth(0), style.Shrink(1), style.FontSize(12*reading.scale), style.TextColor(pg.CodeCard.HeaderMuted), style.SingleLine(true))
					}
				})
				preview.OnClick(func() {
					state.folded = false
					refresh()
				})
				return
			}

			spans := editor.CodeSpansFor(b.language, b.text, pg)
			qaCodeText(spans, reading)
		})
	})
}
