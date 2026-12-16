package app

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sourcePreviewDebounce      = 120 * time.Millisecond
	sourceRichSyncImmediateMax = 32 * 1024
	sourceFlashHold            = editor.FlashHold
	sourceFlashFade            = editor.FlashFade
)

type sourceActiveSide uint8

const (
	sourceSideCode sourceActiveSide = iota
	sourceSidePreview
)

type sourceFlashState struct {
	active    bool
	startLine int
	endLine   int
	at        time.Time
}

func (f *sourceFlashState) trigger(now time.Time, startLine, endLine int) {
	if startLine > endLine {
		startLine, endLine = endLine, startLine
	}
	f.active = true
	f.startLine = max(0, startLine)
	f.endLine = max(f.startLine, endLine)
	f.at = now
}

func (f *sourceFlashState) progress(now time.Time) (k float32, active bool) {
	if !f.active {
		return 0, false
	}
	if f.at.IsZero() {
		f.at = now
	}
	since := now.Sub(f.at)
	if since < 0 {
		return 1, true
	}
	if since >= sourceFlashHold+sourceFlashFade {
		f.active = false
		return 0, false
	}
	if since <= sourceFlashHold {
		return 1, true
	}
	return 1 - float32(since-sourceFlashHold)/float32(sourceFlashFade), true
}

// sourceFindState holds the inline find & replace state of Markdown source mode.
type sourceFindState struct {
	open        bool
	replace     bool
	query       string
	with        string
	matches     [][2]int // rune offsets [start, end) into d.preview
	current     int
	cacheText   string
	cacheQuery  string
	focusQuery  bool
	jumpPending bool
	replaceOne  bool
	replaceAll  bool
}

func (f *sourceFindState) refresh(text string) {
	if f.cacheText == text && f.cacheQuery == f.query {
		return
	}
	f.cacheText = text
	f.cacheQuery = f.query
	f.matches = findSourceMatches(text, f.query)
	if len(f.matches) == 0 {
		f.current = 0
		return
	}
	if f.current < 0 || f.current >= len(f.matches) {
		f.current = 0
	}
}

func (f *sourceFindState) step(delta int) {
	if len(f.matches) == 0 {
		return
	}
	n := len(f.matches)
	f.current = (f.current + delta%n + n) % n
	f.jumpPending = true
}

func findSourceMatches(text, query string) [][2]int {
	if query == "" || text == "" {
		return nil
	}
	q := []rune(strings.Map(unicode.ToLower, query))
	if len(q) == 0 {
		return nil
	}
	// KMP over lowercased runes so repeated prefixes stay O(n).
	fail := make([]int, len(q))
	for i, j := 1, 0; i < len(q); i++ {
		for j > 0 && q[i] != q[j] {
			j = fail[j-1]
		}
		if q[i] == q[j] {
			j++
		}
		fail[i] = j
	}
	var out [][2]int
	matched := 0
	runeIdx := 0
	for _, r := range text {
		lr := unicode.ToLower(r)
		for matched > 0 && lr != q[matched] {
			matched = fail[matched-1]
		}
		if lr == q[matched] {
			matched++
		}
		if matched == len(q) {
			out = append(out, [2]int{runeIdx - len(q) + 1, runeIdx + 1})
			matched = 0
		}
		runeIdx++
	}
	return out
}

// openDocumentFind sends menu commands to the note's visible editing mode.
func (a *App) openDocumentFind(d *document, replace bool) {
	if d.source {
		a.openSourceFind(d, replace)
		a.modelChanged()
		return
	}
	d.ed.OpenFind(replace)
}

func (a *App) openSourceFind(d *document, replace bool) {
	if d == nil {
		return
	}
	f := &d.sourceFind
	if d.ed != nil && d.ed.ReadOnly {
		replace = false
		f.replace = false
	}
	if sel := runeSlice(d.preview, d.sourceSelStart, d.sourceSelEnd); sel != "" && !strings.ContainsAny(sel, "\n\r") && utf8.RuneCountInString(sel) <= 80 {
		f.query = sel
	}
	f.open, f.replace = true, replace || (f.replace && f.open)
	f.focusQuery = true
	d.sourceActiveSide = sourceSideCode
	f.refresh(d.preview)
	if len(f.matches) > 0 {
		// Jump to first match at or after caret.
		f.current = 0
		for i, m := range f.matches {
			if m[0] >= d.sourceCaret {
				f.current = i
				break
			}
		}
		f.jumpPending = true
	}
}

func (a *App) closeSourceFind(d *document) {
	if d == nil {
		return
	}
	d.sourceFind.open = false
	d.sourceActiveSide = sourceSideCode
	d.sourceFocusPending = true
}

func (a *App) toggleSourceSplit(d *document) {
	if d == nil || !d.source {
		return
	}
	d.sourceSplit = !d.sourceSplit
	if d.previewScroll.native != nil {
		// Reflow keeps a zero offset valid at either pane width.
		d.previewScroll.native.Set(d.previewScroll.Y() <= 0.5)
	}
	if a.prefs != nil {
		a.prefs.SourceSplit = d.sourceSplit
		a.savePrefs()
	} else {
		a.modelChanged()
	}
	if !d.sourceSplit {
		d.flushSourcePreviewEdits(true)
		d.releaseSourcePreview()
	} else {
		d.sourcePreviewLine = 0
		d.sourcePreviewCaret = -1
		d.sourcePreviewBlock = ""
		d.sourceActiveSide = sourceSideCode
		d.sourceClickPending = false
		d.previewClickPending = false
	}
}

func (a *App) swapSourceSplit() {
	if a.prefs == nil {
		return
	}
	a.prefs.SourceSplitSwapped = !a.prefs.SourceSplitSwapped
	a.savePrefs()
}

func (a *App) sourceSplitSwapped() bool {
	return a.prefs != nil && a.prefs.SourceSplitSwapped
}

func snapSourceSplitFraction(f, total float32) float32 {
	if total <= 0 {
		return f
	}
	if math.Abs(float64((f-0.50)*total)) <= 5 {
		return 0.50
	}
	return f
}

// sourceView renders the editable Markdown source editor for d: conflict bars,
// quiet header strip, optional inline find/replace bar, and either the single
// source pane (default) or a resizable side-by-side rendered preview + source split.
func (a *App) sourceView(d *document, cardWidth float32) ui.Element {
	c := ui.Current()
	d.ensureSourceInit()
	t := c.Theme()
	pg := a.pageStyle(t.Dark)
	ui.DynamicOn(a.shortcutGeneration, func(uint64) {
		for id, replace := range map[string]bool{"find": false, "replace": true} {
			a.commandShortcut(id, func() {
				if (d == a.doc || a.inWindow(d)) && !a.modalBlocksSidebarKeys() {
					a.openSourceFind(d, replace)
				}
			})
		}
	})
	box := ui.Column().Key("source-page:"+d.viewKey()).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	size := box.Size()
	width := func() float32 {
		if w := size.Get().Width; w > 0 {
			return w
		}
		return cardWidth
	}
	box.Children(func() {
		a.documentConflictBars(d)
		ui.DynamicOn(func() [4]bool {
			a.watchModel()
			return [4]bool{d.sourceSplit, d.sourceFind.open, d.ed.ReadOnly, width() < 680}
		}, func([4]bool) { a.sourceHeaderBar(d, pg, width()) })
		ui.DynamicOn(func() [3]bool {
			a.watchModel()
			return [3]bool{d.sourceFind.open, d.sourceFind.replace, d.ed.ReadOnly}
		}, func(state [3]bool) {
			if state[0] {
				a.sourceFindBar(d, pg)
			}
		})
		a.sourceWorkspace(d, pg, width)
	})
	return box
}

func (a *App) sourceHeaderBar(d *document, pg editor.Page, cardWidth float32) {
	stats := func() string {
		a.watchModel()
		srcText := d.sourceEffectiveText()
		line, col := lineColAtRune(srcText, d.sourceCaret)
		return fmt.Sprintf(i18n.T("第 %d 行 · 第 %d 列 · %d 行 · %d 字"), line, col, 1+strings.Count(srcText, "\n"), utf8.RuneCountInString(srcText))
	}
	compact := cardWidth > 0 && cardWidth < 680

	ui.Row().Key("source-header").Style(s.Height(40), s.Padding(0, 14, 0, 16), s.Gap(6), s.Align(s.Center), s.BorderColor(s.Palette.Border.Alpha(0.55)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(iconCode).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(i18n.T("Markdown 源码")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.NoWrap(true))
		if d.ed.ReadOnly {
			ui.Box().Style(s.Padding(2, 6), s.Radius(4), s.Background(s.Palette.Text.Alpha(0.06))).Children(func() {
				ui.Text(i18n.T("只读")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
		}
		if !compact {
			ui.Box().Style(s.Width(4))

			ui.Text(stats).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		}
		ui.Spacer()

		splitTip := i18n.T("开启分栏预览")
		if d.sourceSplit {
			splitTip = i18n.T("关闭分栏预览")
		}
		sourceBarToggleBtn("source-split-btn", iconColumns2, i18n.T("分栏预览"), splitTip, d.sourceSplit, compact, pg).OnClick(func() {
			a.activateDocument(d)
			a.toggleSourceSplit(d)
		})
		if d.sourceSplit {
			sourceBarToggleBtn("source-swap-btn", iconArrowLeftRight, i18n.T("对调左右"), i18n.T("对调左右分栏"), false, compact, pg).OnClick(func() {
				a.activateDocument(d)
				a.swapSourceSplit()
			})
		}

		findBtn := sourceBarIconBtn("source-find-btn", iconSearch, i18n.T("查找和替换"), a.withKey(i18n.T("查找"), "find"), d.sourceFind.open, pg)
		findBtn.OnClick(func() {
			a.activateDocument(d)
			if d.sourceFind.open {
				a.closeSourceFind(d)
			} else {
				a.openSourceFind(d, false)
			}
		})

		lockIcon := iconUnlock
		lockLabel := i18n.T("锁定文档（只读）")
		if d.ed.ReadOnly {
			lockIcon = iconLock
			lockLabel = i18n.T("解除只读")
		}
		lockBtn := sourceBarIconBtn("source-lock-btn", lockIcon, lockLabel, lockLabel, d.ed.ReadOnly, pg)
		lockBtn.OnClick(func() {
			a.activateDocument(d)
			d.ed.SetReadOnly(!d.ed.ReadOnly)
			if d.sourcePreviewEd != nil {
				d.sourcePreviewEd.SetReadOnly(d.ed.ReadOnly)
			}
			if d.ed.ReadOnly {
				d.sourceFind.replace = false
			}
		})

		sourceBarTextBtn("source-export-btn", i18n.T("导出 Markdown 文件"), "", false, pg).OnClick(func() {
			a.activateDocument(d)
			a.exportMarkdown()
		})
		sourceBarTextBtn("source-return-btn", i18n.T("返回富文本"), a.withKey(i18n.T("返回富文本编辑"), "source"), true, pg).OnClick(func() {
			a.activateDocument(d)
			d.toggleMode()
		})
	})
}

func (a *App) ensureSourcePreviewEditor(d *document) bool {
	if !d.sourceSplit {
		return false
	}
	if d.sourcePreviewEd == nil {
		raw := d.sourceEffectiveText()
		doc := editor.ImportMarkdown(raw)
		ed := editor.FromOwnedDocument(doc)
		ed.SetReadOnly(d.ed.ReadOnly)
		d.sourcePreviewEd = ed
		d.sourcePreviewText = raw
		d.sourcePreviewRawBase = raw
		d.sourcePreviewSyncedVer = ed.Version()
		d.sourcePreviewMap = editor.BuildMarkdownSourceMap(raw)
		d.sourcePreviewDirty = false
		d.sourcePreviewAt = time.Time{}
		d.sourcePreviewRichDirty = false
		d.sourcePreviewRichAt = time.Time{}
		d.sourcePreviewCaret = ed.Caret
		d.sourcePreviewBlock = ed.CaretSourceAnchor().BlockID
		d.sourcePreviewClickSeq = 0
		return true
	}
	d.sourcePreviewEd.SetReadOnly(d.ed.ReadOnly)
	return false
}

func (a *App) flushPendingCodeToPreview(d *document) {
	if d.sourcePreviewEd == nil || d.sourcePreviewEd.Composing() || d.sourceRichReplacePending || d.preview == d.sourcePreviewText {
		return
	}
	prevScroll := d.sourcePreviewEd.Scroll
	nextDoc := editor.ImportMarkdown(d.preview)
	wasRO := d.sourcePreviewEd.ReadOnly
	d.sourcePreviewEd.SetReadOnly(false)
	d.sourcePreviewEd.Engine.ReplaceDocument(nextDoc)
	d.sourcePreviewEd.SetReadOnly(wasRO)
	d.sourcePreviewEd.Scroll = prevScroll
	d.sourcePreviewText = d.preview
	d.sourcePreviewRawBase = d.preview
	d.sourcePreviewSyncedVer = d.sourcePreviewEd.Version()
	d.sourcePreviewMap = editor.BuildMarkdownSourceMap(d.preview)
	d.sourcePreviewDirty = false
	d.sourcePreviewAt = time.Time{}
	d.sourcePreviewCaret = d.sourcePreviewEd.Caret
	d.sourcePreviewBlock = d.sourcePreviewEd.CaretSourceAnchor().BlockID
}

func (a *App) syncPreviewToCode(d *document) {
	c := ui.Current()
	if !d.sourceSplit || d.sourcePreviewEd == nil {
		return
	}
	// If the user typed in source and immediately clicked over to the rendered
	// pane before the 120ms debounce elapsed (without making a rich edit yet),
	// flush the pending source text into the rendered editor first.
	if (d.previewClickPending || d.sourceActiveSide == sourceSidePreview) &&
		d.sourcePreviewDirty && !d.sourceRichReplacePending && d.preview != d.sourcePreviewText &&
		d.sourcePreviewEd.Version() == d.sourcePreviewSyncedVer {
		a.flushPendingCodeToPreview(d)
	}

	richEdited := false
	if !d.sourcePreviewEd.Composing() && d.sourcePreviewEd.Version() != d.sourcePreviewSyncedVer {
		now := c.Now()
		immediate := len(d.preview) <= sourceRichSyncImmediateMax || d.previewClickPending
		if !immediate {
			if !d.sourcePreviewRichDirty {
				d.sourcePreviewRichDirty = true
				d.sourcePreviewRichAt = now
			}
			if wait := sourcePreviewDebounce - now.Sub(d.sourcePreviewRichAt); wait > 0 {
				c.After(wait, a.modelChanged)
			} else {
				immediate = true
			}
		}
		if immediate {
			richEdited = d.flushSourcePreviewEdits(false)
		}
	}

	clicked := d.previewClickPending
	d.previewClickPending = false
	curCaret := d.sourcePreviewEd.Caret
	curAnchor := d.sourcePreviewEd.CaretSourceAnchor()
	caretMoved := d.sourceActiveSide == sourceSidePreview &&
		(curCaret != d.sourcePreviewCaret || curAnchor.BlockID != d.sourcePreviewBlock)
	d.sourcePreviewCaret = curCaret
	d.sourcePreviewBlock = curAnchor.BlockID

	if !clicked && !richEdited && !caretMoved {
		return
	}

	anchor := curAnchor
	if clicked {
		anchor = d.sourcePreviewEd.ResolveClickAnchor(&d.sourcePreviewClickSeq)
	} else {
		_ = d.sourcePreviewEd.ResolveClickAnchor(&d.sourcePreviewClickSeq)
	}
	activeSrc := d.sourceEffectiveText()
	if d.sourcePreviewMap == nil || d.sourcePreviewText != activeSrc {
		d.sourcePreviewMap = editor.BuildMarkdownSourceMap(activeSrc)
	}
	committed := d.sourcePreviewEd.Committed()
	targetOff := 0
	if anchor.BlockID != "" {
		targetOff = d.sourcePreviewMap.SourceOffset(committed, anchor)
	}
	d.previewCaret = targetOff
	d.previewCaretPending = true
	d.sourceCaret = targetOff
	d.sourceSelStart, d.sourceSelEnd = targetOff, targetOff
	d.sourceCaretMoved = true
	curLine, column := lineColAtRune(activeSrc, targetOff)
	d.sourcePreviewLine = curLine
	d.sourceScrollLeader = sourceScrollNone
	aligned := false
	if d.sourceLines.Count() > 0 && curLine >= 1 {
		rowTop, _ := sourceCaretRow(d.sourceLines, curLine, column)
		prevScrollY, _, prevVP, _, _ := d.sourcePreviewEd.ScrollMetrics()
		anchorY, ok := d.sourcePreviewEd.AnchorContentY(anchor)
		if ok && prevVP > 96 {
			anchorScreenY := anchorY - prevScrollY
			if anchorScreenY >= -8 && anchorScreenY <= prevVP-16 {
				maxTargetY := prevVP - 32
				if srcVP := a.sourceViewportHeightFor(d); srcVP > 96 {
					maxTargetY = min(maxTargetY, srcVP-32)
				}
				targetY := min(max(anchorScreenY, 12), maxTargetY)
				wantSrcY := max(0, sourcePadTop+rowTop-targetY)
				if maxSrc := a.sourceMaxScrollY(d); maxSrc >= 0 {
					wantSrcY = min(wantSrcY, maxSrc)
				}
				if abs32Doc(d.previewScroll.Y()-wantSrcY) > 1.5 {
					d.sourceScrollSuppress = sourceScrollCode
					d.sourceScrollSuppressY = wantSrcY
					d.previewScroll.SetY(wantSrcY)
				}
				d.previewScrollCenterPending = false
				aligned = true
			}
		}
	}
	if !aligned {
		if d.sourceLines.Count() > 0 {
			lineIdx := max(0, min(curLine-1, d.sourceLines.Count()-1))
			lineTop := d.sourceLines.Top(lineIdx)
			lineBot := d.sourceLines.Top(lineIdx + 1)
			if lineTop < d.previewScroll.Y()+16 || (d.sourceViewHeight > 0 && lineBot > d.previewScroll.Y()+d.sourceViewHeight-16) {
				d.previewScrollCenterPending = true
			}
		} else if targetOff > 0 {
			d.previewScrollCenterPending = true
		}
	}
	if clicked {
		if sLine, eLine, ok := d.sourcePreviewMap.SourceLineSpan(committed, anchor); ok {
			d.sourceFlash.trigger(c.Now(), sLine, eLine)
		}
	}
	c.After(0, a.modelChanged)
}

func (a *App) syncCodeToPreview(d *document, created bool) {
	c := ui.Current()
	if !d.sourceSplit || d.sourcePreviewEd == nil {
		return
	}
	if !created && d.sourceActiveSide != sourceSideCode && !d.sourceClickPending {
		return
	}
	clicked := d.sourceClickPending
	d.sourceClickPending = false
	now := c.Now()
	updated := created
	if !created && !d.sourceRichReplacePending && d.preview != d.sourcePreviewText {
		if !d.sourcePreviewEd.Composing() {
			if !d.sourcePreviewDirty {
				d.sourcePreviewDirty = true
				d.sourcePreviewAt = now
			}
			wait := sourcePreviewDebounce - now.Sub(d.sourcePreviewAt)
			if !clicked && wait > 0 {
				c.After(wait, a.modelChanged)
			} else {
				a.flushPendingCodeToPreview(d)
				updated = true
			}
		}
	} else if d.preview == d.sourcePreviewText {
		d.sourcePreviewDirty = false
	}

	curLine, column := lineColAtRune(d.preview, d.sourceCaret)
	if clicked || updated || (d.sourceActiveSide == sourceSideCode && curLine != d.sourcePreviewLine) {
		d.sourcePreviewLine = curLine
		d.sourceScrollLeader = sourceScrollNone
		if d.sourcePreviewMap == nil {
			d.sourcePreviewMap = editor.BuildMarkdownSourceMap(d.sourcePreviewText)
		}

		// Compute the caret line's screen Y inside the source viewport so the
		// rendered pane aligns the corresponding block to the exact same eye-line.
		hasTargetY := false
		var targetViewportY float32
		vpH := a.sourceViewportHeightFor(d)
		srcScrollY := d.previewScroll.Y()
		if d.sourceLines.Count() > 0 && curLine >= 1 && vpH > 96 {
			rowTop, _ := sourceCaretRow(d.sourceLines, curLine, column)
			srcScreenY := sourcePadTop + rowTop - srcScrollY
			if srcScreenY >= -8 && srcScreenY <= vpH-16 {
				targetViewportY = min(max(srcScreenY, 12), vpH-32)
				hasTargetY = true
			}
		}

		if created && !hasTargetY && srcScrollY > 1 && d.sourceLines.Count() > 0 {
			// Split preview opened while scrolled away from the caret: align
			// directly to the visible top line of the source viewport.
			visLine := max(0, min(d.sourceLines.At(max(0, srcScrollY-sourcePadTop)), d.sourceLines.Count()-1))
			visOff := runeOffsetAtLine(d.sourcePreviewText, visLine)
			anchor, first, frac := d.sourcePreviewMap.AnchorAtRuneOffset(d.sourcePreviewEd.Doc, visOff)
			visScreenY := max(float32(0), sourcePadTop+d.sourceLines.Top(visLine)-srcScrollY)
			if first && d.sourcePreviewEd.Doc.Frontmatter != "" {
				d.sourcePreviewEd.LocateFrontmatter(false)
			} else if anchor.BlockID != "" {
				d.sourcePreviewEd.LocateAnchorAt(anchor, frac, visScreenY, false)
			}
		} else if !clicked && !created && (d.sourceCaret <= 0 || curLine <= 1) && srcScrollY <= 1 {
			d.sourcePreviewEd.SetScrollYImmediate(0)
		} else {
			anchor, first, frac := d.sourcePreviewMap.AnchorAtRuneOffset(d.sourcePreviewEd.Doc, d.sourceCaret)
			if first && d.sourcePreviewEd.Doc.Frontmatter != "" {
				d.sourcePreviewEd.LocateFrontmatter(clicked)
			} else if anchor.BlockID != "" {
				if hasTargetY {
					d.sourcePreviewEd.LocateAnchorAt(anchor, frac, targetViewportY, clicked)
				} else {
					d.sourcePreviewEd.LocateBlock(anchor.BlockID, frac, clicked)
				}
			}
		}
		if clicked {
			c.After(0, a.modelChanged)
		}
	}
}

func (a *App) sourcePreviewOptions(d *document, width float32) editor.Options {
	opts := a.editorOptionsFor(width, false, d)
	opts.Width = width
	opts.Outline = false
	opts.SetOutline = nil
	opts.Minimap = false
	opts.Footer = nil
	opts.Typewriter = false
	opts.DisableFind = true
	opts.ShowWordBadge = false
	opts.HideReadOnlyNotice = true
	opts.Bookmarks = nil
	opts.ToggleBookmark = nil
	opts.LabelBookmark = nil
	return opts
}

// Keep the text area mounted while either pane changes size or position. Its
// native undo stack, selection and IME session belong to that element.
func (a *App) sourceWorkspace(d *document, pg editor.Page, width func() float32) {
	stacked := func() bool { return width() < 560 }
	swapped := func() bool { a.watchModel(); return a.sourceSplitSwapped() }
	ws := ui.Row().Key("source-split-workspace").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip),
		s.Direction(func() s.Axis {
			if stacked() {
				return s.Vertical
			}
			return s.Horizontal
		}), s.Reverse(swapped))
	size := ws.Size()
	ui.Watch(size.Get, func(cur, old ui.Size) {
		if old.Width > 0 && (abs32Doc(cur.Width-old.Width) > 0.5 || abs32Doc(cur.Height-old.Height) > 0.5) {
			d.sourceScrollLeader = sourceScrollNone
		}
	})
	ws.Children(func() {
		ui.Show(func() bool { a.watchModel(); return d.sourceSplit }, func() {
			created := a.ensureSourcePreviewEditor(d)
			a.syncCodeToPreview(d, created)
			if d.sourceSplitFrac == 0 {
				d.sourceSplitFrac = .5
			}
			if d.sourceSplitVFrac == 0 {
				d.sourceSplitVFrac = .5
			}
			horiz, vert := ui.NewSignal(d.sourceSplitFrac), ui.NewSignal(d.sourceSplitVFrac)
			extent := func(vertical bool) float32 {
				total, fraction := size.Get().Width, horiz.Get()
				if vertical {
					total, fraction = size.Get().Height, vert.Get()
				}
				if total <= 0 && !vertical {
					total = width()
				}
				if swapped() {
					fraction = 1 - fraction
				}
				return max(0, total-7) * fraction
			}
			pane := ui.Column().Key("source-preview-pane:"+d.viewKey()).Style(s.NoShrink(true), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip),
				s.Width(func() s.Length {
					if stacked() {
						return s.Fill
					}
					return s.Px(extent(false))
				}),
				s.Height(func() s.Length {
					if stacked() {
						return s.Px(extent(true))
					}
					return s.Fill
				}))
			pane.OnScroll(func(ui.ScrollEvent) bool {
				d.sourceScrollLeader = sourceScrollPreview
				d.sourceScrollSuppress = sourceScrollNone
				return false
			})
			pane.ObserveInput(func(ev ui.InputEvent) {
				switch ev.Kind {
				case ui.InputPointerDown:
					if ev.Button == 0 {
						if ev.X >= pane.LayoutBounds().W-sourceScrollbarHitW {
							d.sourceScrollLeader = sourceScrollPreview
							d.sourceScrollSuppress = sourceScrollNone
						} else if ev.X < pane.LayoutBounds().W-14 {
							d.sourceActiveSide = sourceSidePreview
							d.previewClickPending = true
							d.sourceScrollLeader = sourceScrollNone
						}
					}
				case ui.InputKeyDown:
					d.sourceActiveSide = sourceSidePreview
					if ev.Key == ui.KeyPageUp || ev.Key == ui.KeyPageDown || (ev.Key == ui.KeySpace && d.ed.ReadOnly) {
						d.sourceScrollLeader = sourceScrollPreview
						d.sourceScrollSuppress = sourceScrollNone
					}
				case ui.InputText, ui.InputCommand:
					d.sourceActiveSide = sourceSidePreview
				}
			})

			ui.Watch(func() float32 { return d.sourcePreviewEd.Scroll.Track().Y() }, func(prevY, oldY float32) {
				if !d.sourceSplit || d.sourcePreviewEd == nil {
					return
				}
				if d.sourceScrollSuppress == sourceScrollPreview {
					if abs32Doc(prevY-d.sourceScrollSuppressY) <= 1.5 {
						d.sourceScrollSuppress = sourceScrollNone
					}
					return
				}
				if d.sourceScrollLeader != sourceScrollPreview || abs32Doc(prevY-oldY) <= 0.25 {
					return
				}
				if targetSrcY, ok := a.mapPreviewScrollToSource(d, prevY); ok {
					if abs32Doc(d.previewScroll.Y()-targetSrcY) > 0.5 {
						d.sourceScrollSuppress = sourceScrollCode
						d.sourceScrollSuppressY = targetSrcY
						d.previewScroll.SetY(targetSrcY)
					}
				}
			})
			ui.Watch(func() float32 { return d.previewScroll.Track().Y() }, func(srcY, oldY float32) {
				if !d.sourceSplit || d.sourcePreviewEd == nil {
					return
				}
				if d.sourceScrollSuppress == sourceScrollCode {
					if abs32Doc(srcY-d.sourceScrollSuppressY) <= 1.5 {
						d.sourceScrollSuppress = sourceScrollNone
					}
					return
				}
				if d.sourceScrollLeader != sourceScrollCode || abs32Doc(srcY-oldY) <= 0.25 {
					return
				}
				if targetPrevY, ok := a.mapSourceScrollToPreview(d, srcY); ok {
					if abs32Doc(d.sourcePreviewEd.Scroll.Y()-targetPrevY) > 0.5 {
						d.sourceScrollSuppress = sourceScrollPreview
						d.sourceScrollSuppressY = targetPrevY
						d.sourcePreviewEd.SetScrollYImmediate(targetPrevY)
					}
				}
			})
			lastReflowText := d.preview
			ui.Watch(func() [2]float32 {
				return [2]float32{d.sourcePreviewEd.Scroll.Track().MaxY(), d.previewScroll.Track().MaxY()}
			}, func(cur, old [2]float32) {
				sameText := d.preview == lastReflowText
				lastReflowText = d.preview
				if !sameText || !d.source || !d.sourceSplit || d.sourcePreviewEd == nil {
					return
				}
				if d.previewScrollCenterPending || d.sourceScrollLeader != sourceScrollNone || d.sourceClickPending || d.previewClickPending {
					return
				}
				// Re-align after a layout-width or window reflow (detached window,
				// resize, splitter drag, side-by-side <-> stacked), while leaving
				// a freshly opened split preview (oldPrevMax == 0) untouched.
				reflowed := (old[0] > 0.5 && abs32Doc(cur[0]-old[0]) > 1.5) || (old[1] > 0.5 && cur[0] > 0.5 && abs32Doc(cur[1]-old[1]) > 1.5)
				if !reflowed {
					return
				}
				prevY, prevMax, prevVP, _, _ := d.sourcePreviewEd.ScrollMetrics()
				if prevVP <= 0 || prevY <= 0.5 || prevMax <= 0.5 {
					return
				}
				if targetSrcY, ok := a.mapPreviewScrollToSource(d, prevY); ok {
					if abs32Doc(d.previewScroll.Y()-targetSrcY) > 1.5 {
						d.sourceScrollSuppress = sourceScrollCode
						d.sourceScrollSuppressY = targetSrcY
						d.previewScroll.SetY(targetSrcY)
					}
				}
			})

			pane.Children(func() {
				editor.View(d.sourcePreviewEd, a.sourcePreviewOptions(d, max(1, width())))
			})
			ui.DynamicOn(stacked, func(vertical bool) {
				divider := ui.Box().Key("source-split-divider").Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).
					Focusable().Role(ui.RoleSplitter).Label(i18n.T("调整分栏大小")).Tooltip(i18n.T("拖动调整大小；双击均分；方向键微调"))
				value, sig := &d.sourceSplitFrac, horiz
				if vertical {
					value, sig = &d.sourceSplitVFrac, vert
					divider.Style(s.Height(7), s.Cursor(s.CursorResizeNS))
				} else {
					divider.Style(s.Width(7), s.Cursor(s.CursorResizeEW))
				}
				splitter(divider, vertical, func(delta float32) {
					d.sourceScrollLeader = sourceScrollNone
					total := size.Get().Width
					if vertical {
						total = size.Get().Height
					}
					total = max(1, total-7)
					*value = snapSourceSplitFraction(min(float32(.75), max(float32(.25), *value+delta/total)), total)
					sig.Set(*value)
				}, func() {
					d.sourceScrollLeader = sourceScrollNone
					*value = .5
					sig.Set(.5)
				})
			})
		})
		editorPane := ui.Column().Key("source-editor-pane:"+d.viewKey()).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
		editorPane.OnScroll(func(ui.ScrollEvent) bool {
			d.sourceScrollLeader = sourceScrollCode
			d.sourceScrollSuppress = sourceScrollNone
			return false
		})
		editorPane.Children(func() { a.sourceEditorBody(d, pg) })
	})
}

func sourceButtonColors(b ui.Element, active bool, pg editor.Page) func() s.Color {
	hover := ui.NewSignal(false)
	b.OnHover(hover.Set)
	if active {
		b.Style(s.Background(s.Palette.Accent.Alpha(.14)), s.Hover(s.Background(s.Palette.Accent.Alpha(.20))))
	} else {
		b.Style(s.Hover(s.Background(pg.Hover)))
	}
	return func() s.Color {
		if active {
			return s.Palette.Accent
		}
		if hover.Get() {
			return s.Palette.Text
		}
		return s.Palette.TextMuted
	}
}

func sourceBarIconBtn(key string, icon *ui.SVG, label, tip string, active bool, pg editor.Page) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Width(26), s.Height(26)).Style(s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).KeepFocus().Label(label).Tooltip(tip)
	ink := sourceButtonColors(b, active, pg)
	b.Children(func() { ui.Icon(icon).Style(s.FontSize(14), s.TextColor(ink)) })
	return b
}

func sourceBarToggleBtn(key string, icon *ui.SVG, label, tip string, active, compact bool, pg editor.Page) ui.Element {
	if compact {
		return sourceBarIconBtn(key, icon, label, tip, active, pg)
	}

	b := ui.ButtonBase().Key(key).Style(s.Height(26), s.Padding(0, 8, 0, 8), s.Gap(5), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer)).KeepFocus().Label(label).Tooltip(tip)
	ink := sourceButtonColors(b, active, pg)
	b.Children(func() {
		ui.Icon(icon).Style(s.FontSize(13.5), s.TextColor(ink))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(ink), s.NoWrap(true))
	})
	return b
}

func sourceBarTextBtn(key, label, tip string, accent bool, pg editor.Page) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Height(26), s.Padding(0, 9, 0, 9), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).KeepFocus().Label(label)
	if tip != "" {
		b.Tooltip(tip)
	}
	ink := sourceButtonColors(b, accent, pg)
	b.Children(func() { ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(ink), s.NoWrap(true)) })
	return b
}

func (a *App) sourceFindBar(d *document, pg editor.Page) {
	f := &d.sourceFind
	f.refresh(d.preview)
	focusWith := f.replace && !f.focusQuery && f.query != ""

	ui.Column().Key("source-find-bar").Style(s.Padding(8, 14), s.Gap(6), s.Background(s.Palette.Text.Alpha(0.025)), s.BorderColor(s.Palette.Border.Alpha(0.55)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			in := a.textInput(&f.query).Placeholder(i18n.T("在源码中查找…"))
			in.Style(s.Width(240), s.MinWidth(0), s.Shrink(1), s.Height(28), s.FontSize(12.5)).Label(i18n.T("查找"))
			ui.Effect(func() {
				a.watchModel()
				if f.focusQuery {
					f.focusQuery = false
					in.Focus()
				}
			})
			in.OnChange(func() {
				f.refresh(d.preview)
				if len(f.matches) > 0 {
					f.current = 0
					f.jumpPending = true
				}
				a.modelChanged()
			})
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == ui.Shift {
					f.step(-1)
					a.modelChanged()
					return true
				}
				return false
			})
			in.OnSubmit(func() { f.step(1); a.modelChanged() })
			in.OnShortcut(0, ui.KeyEscape, func() {
				a.closeSourceFind(d)
			})

			ui.Text(func() string {
				a.watchModel()
				if f.query == "" {
					return ""
				}
				if len(f.matches) == 0 {
					return i18n.T("无匹配")
				}
				return fmt.Sprintf("%d / %d", f.current+1, len(f.matches))
			}).Style(s.FontSize(12), s.TextColor(func() s.Color {
				a.watchModel()
				if len(f.matches) == 0 {
					return s.Palette.Danger
				}
				return s.Palette.TextMuted
			}), s.NoWrap(true))
			sourceBarIconBtn("source-find-prev", iconChevronUp, i18n.T("上一个 (⇧Enter)"), i18n.T("上一个 (⇧Enter)"), false, pg).OnClick(func() {
				f.step(-1)
			})
			sourceBarIconBtn("source-find-next", iconChevronDown, i18n.T("下一个 (Enter)"), i18n.T("下一个 (Enter)"), false, pg).OnClick(func() {
				f.step(1)
			})
			ui.Spacer()
			if !d.ed.ReadOnly {
				editor.FindReplaceToggle(f.replace, a.keyLabel("replace"), pg).OnClick(func() {
					f.replace = !f.replace
					f.focusQuery = !f.replace || f.query == ""
					a.modelChanged()
				})
			}
			sourceBarIconBtn("source-find-close", iconX, i18n.T("关闭查找"), i18n.T("关闭查找"), false, pg).OnClick(func() {
				a.closeSourceFind(d)
			})
		})
		if f.replace && !d.ed.ReadOnly {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				rin := a.textInput(&f.with).Placeholder(i18n.T("替换为…"))
				rin.Style(s.Width(240), s.MinWidth(0), s.Shrink(1), s.Height(28), s.FontSize(12.5)).Label(i18n.T("替换为"))
				if focusWith {
					rin.Focus()
				}
				rin.OnSubmit(func() {
					if len(f.matches) > 0 {
						f.replaceOne = true
						a.modelChanged()
					}
				})
				rin.OnShortcut(0, ui.KeyEscape, func() {
					a.closeSourceFind(d)
				})
				sourceBarTextBtn("source-replace-one", i18n.T("替换"), "", false, pg).Disabled(func() bool { a.watchModel(); return len(f.matches) == 0 }).OnClick(func() {
					f.replaceOne = true
				})
				sourceBarTextBtn("source-replace-all", i18n.T("全部替换"), "", false, pg).Disabled(func() bool { a.watchModel(); return len(f.matches) == 0 }).OnClick(func() {
					f.replaceAll = true
				})
			})
		}
	})
}

func (a *App) sourceEditorBody(d *document, pg editor.Page) {
	c := ui.Current()
	fontSize := max(float32(12), a.prefs.ReadingSize()-2)
	fontFamily := a.prefs.CodeFamily()
	const (
		lineHeightMult = float32(1.65)
		padTop         = sourcePadTop
		padRight       = sourcePadRight
		padBottom      = sourcePadBottom
		padLeft        = sourcePadLeft
	)
	totalLines := max(1, 1+strings.Count(d.preview, "\n"))
	digits := max(2, len(strconv.Itoa(totalLines)))
	gutterW := float32(digits)*8.5 + 22
	body := ui.Row().Key("source-body").Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip))
	size := body.Size()
	type gutterNumKey struct {
		line   int
		size   float32
		weight int
	}
	gutterNumCache := make(map[gutterNumKey]*textlayout.TextLayout, 64)
	body.Children(func() {
		// Synchronized line-number gutter painted directly from d.sourceLines & d.previewScroll.
		gutter := ui.Box().Key("source-gutter").Style(s.Width(gutterW), s.NoShrink(true), s.BorderColor(s.Palette.Border.Alpha(0.45)), s.Overflow(s.Clip), s.BorderWidth(0, 1, 0, 0))
		gutter.Draw(func(p *ui.Painter, b ui.Rect) {
			lines := &d.sourceLines
			count := lines.Count()
			if count <= 0 {
				count = totalLines
			}
			scrollY := d.previewScroll.Y()
			first := max(0, lines.At(max(0, scrollY-padTop))-1)
			last := min(count-1, lines.At(max(0, scrollY-padTop+b.H))+1)
			numSize := max(float32(11), fontSize-1.5)
			numFont := textlayout.Font{Family: fontFamily, Size: numSize, LineHeight: lineHeightMult}
			activeFont := textlayout.Font{Family: fontFamily, Size: numSize, Weight: 500, LineHeight: lineHeightMult}
			lineH := fontSize * lineHeightMult
			yOffset := (lineH - numSize*lineHeightMult) * 0.5
			mutedColor := s.Palette.TextMuted.Alpha(0.6)
			activeColor := s.Palette.Text
			flashK, flashing := d.sourceFlash.progress(p.Now())
			currentLine := d.cachedSourceCaretLine()
			for i := first; i <= last; i++ {
				y := b.Y + padTop + lines.Top(i) - scrollY
				if y+lineH < b.Y || y > b.Y+b.H {
					continue
				}
				fnt := numFont
				col := mutedColor
				if i+1 == currentLine {
					fnt = activeFont
					col = activeColor
				} else if flashing && i >= d.sourceFlash.startLine && i <= d.sourceFlash.endLine {
					fnt = activeFont
					col = s.Palette.Accent.Alpha(0.55 + 0.45*flashK)
				}

				key := gutterNumKey{line: i + 1, size: fnt.Size, weight: fnt.Weight}
				tl, ok := gutterNumCache[key]
				if !ok {
					if len(gutterNumCache) >= 512 {
						clear(gutterNumCache)
					}
					tl = textlayout.ShapeText(strconv.Itoa(i+1), fnt.Style(), 0)
					gutterNumCache[key] = tl
				}
				tw, _ := tl.Size()
				x := b.X + b.W - 11 - float32(math.Ceil(float64(tw)))
				tl.Draw(p, x, y+yOffset, col)
			}
		})

		// The viewport owns scrolling so the gutter, reading position and split
		// preview can all seek the same pixel offset. TrackScroll on a text
		// area itself only measures the enclosing widget's overflow.
		d.sourceScrollLeader = sourceScrollNone
		d.sourceScrollSuppress = sourceScrollNone
		restoreY := d.previewScroll.Y()
		pendingRestore := !d.previewScrollCenterPending && (restoreY > 0.5 || (d.sourceSplit && d.sourcePreviewEd != nil && d.sourcePreviewEd.Scroll.Y() > 0.5))
		viewport := ui.ScrollView().Key("source-scroll").Role(ui.RoleGroup).Label(i18n.T("Markdown 源码视口")).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).TrackScroll(d.previewScroll.Track())
		viewport.ObserveInput(func(ev ui.InputEvent) {
			switch ev.Kind {
			case ui.InputPointerDown:
				pendingRestore = false
				if ev.Button == 0 && ev.X >= viewport.LayoutBounds().W-sourceScrollbarHitW {
					d.sourceScrollLeader = sourceScrollCode
					d.sourceScrollSuppress = sourceScrollNone
				}
			case ui.InputKeyDown:
				pendingRestore = false
				if ev.Key == ui.KeyPageUp || ev.Key == ui.KeyPageDown {
					d.sourceScrollLeader = sourceScrollCode
					d.sourceScrollSuppress = sourceScrollNone
				}
			}
		})
		viewport.Children(func() {
			draft := ui.NewSignal(d.preview)
			ta := ui.TextAreaBase(draft)
			if !d.previewCaretPending && (d.sourceSelStart > 0 || d.sourceSelEnd > 0 || d.sourceCaret > 0) {
				maxR := utf8.RuneCountInString(d.preview)
				selA := min(max(d.sourceSelStart, 0), maxR)
				selB := min(max(d.sourceSelEnd, 0), maxR)
				if selA == 0 && selB == 0 && d.sourceCaret > 0 {
					selA = min(d.sourceCaret, maxR)
					selB = selA
				}
				if selA < selB && d.sourceCaret == selA {
					selA, selB = selB, selA
				}
				ta.SetTextSelection(selA, selB)
			}
			lines := ta.TrackLines()
			scroll := a.bindSourceTextViewport(d, ta, size, lines, pendingRestore)
			ta.ReadOnly(func() bool { a.watchModel(); return d.ed.ReadOnly }).Key("source-editor:"+d.viewKey()).
				Style(s.Font(fontFamily), s.FontSize(fontSize), s.LineHeight(lineHeightMult), s.TextColor(pg.CodeText), s.Background(s.Transparent), s.BorderWidth(0)).FocusRing(false).Label(i18n.T("Markdown 源码编辑器"))
			a.glassInput(ta.Element)
			lastLinesH := d.sourceLines.Height()
			lastLinesText := d.preview
			alignSourceToPreview := func() bool {
				if !d.source || !d.sourceSplit || d.sourcePreviewEd == nil || d.previewScrollCenterPending ||
					d.sourceScrollLeader != sourceScrollNone || d.sourceClickPending || d.previewClickPending {
					return false
				}
				if d.sourceLines.Count() <= 0 || d.sourceViewportH <= 0 {
					return false
				}
				prevY, prevMax, prevVP, _, _ := d.sourcePreviewEd.ScrollMetrics()
				if prevVP <= 0 || prevY <= 0.5 || prevMax <= 0.5 {
					return false
				}
				targetSrcY, ok := a.mapPreviewScrollToSource(d, prevY)
				if !ok {
					return false
				}
				if abs32Doc(d.previewScroll.Y()-targetSrcY) > 1.5 {
					d.sourceScrollSuppress = sourceScrollCode
					d.sourceScrollSuppressY = targetSrcY
					d.previewScroll.SetY(targetSrcY)
				}
				return true
			}
			applyInitialRestore := func() {
				if !d.source || d.previewScrollCenterPending || d.sourceScrollLeader != sourceScrollNone || d.sourceClickPending || d.previewClickPending {
					return
				}
				if d.sourceLines.Count() <= 0 || d.sourceViewportH <= 0 {
					return
				}
				if alignSourceToPreview() {
					return
				}
				if restoreY > 0.5 {
					target := restoreY
					if maxSrc := a.sourceMaxScrollY(d); maxSrc > 0 {
						target = min(target, maxSrc)
					}
					if abs32Doc(d.previewScroll.Y()-target) > 1.5 {
						if d.sourceSplit {
							d.sourceScrollSuppress = sourceScrollCode
							d.sourceScrollSuppressY = target
						}
						d.previewScroll.SetY(target)
					}
				}
			}
			tryRestoreScroll := func() {
				if !pendingRestore {
					return
				}
				if d.previewScrollCenterPending || d.sourceScrollLeader != sourceScrollNone || d.sourceClickPending || d.previewClickPending {
					pendingRestore = false
					return
				}
				if lines.Peek().Count() <= 0 || size.Peek().Height <= 0 {
					return
				}
				pendingRestore = false
				applyInitialRestore()
				if d.sourceSplit {
					// Re-check once on the next frame in case the paired
					// rendered preview finished reflowing to a new window size
					// after this text area's initial layout pass.
					c.After(0, func() { _ = alignSourceToPreview() })
				}
			}
			ui.Watch(lines.Get, func(l, _ ui.TextLines) {
				if l.Count() > 0 {
					d.sourceLines = l
				}
				gutter.Repaint()
				heightChanged := l.Count() > 0 && abs32Doc(l.Height()-lastLinesH) > 1.5
				sameText := d.preview == lastLinesText
				if l.Count() > 0 {
					lastLinesH = l.Height()
					lastLinesText = d.preview
				}
				if pendingRestore {
					tryRestoreScroll()
				} else if heightChanged && sameText && d.sourceSplit {
					// Pane width changed (window resize or splitter drag) and
					// re-wrapped source lines: keep source aligned with preview.
					_ = alignSourceToPreview()
				}
				if d.previewScrollCenterPending {
					a.modelChanged()
				}
			})
			ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
				d.sourceViewportH = max(0, h)
				d.sourceViewHeight = max(0, h-padTop-padBottom)
				tryRestoreScroll()
				if d.previewScrollCenterPending {
					a.modelChanged()
				}
			})
			ui.Effect(func() { d.previewScroll.Track().Y(); gutter.Repaint() })
			ui.Watch(draft.Get, func(text, _ string) {
				if d.preview != text {
					d.preview = text
					d.noteSourceText()
					a.modelChanged()
				}
			})
			resumeOnClick := false
			ta.ObserveInput(func(ev ui.InputEvent) {
				switch ev.Kind {
				case ui.InputPointerDown:
					if ev.Button == 0 && ev.X < ta.LayoutBounds().W-14 {
						resumeOnClick = !scroll.native.Peek()
						d.sourceActiveSide = sourceSideCode
						d.sourceClickPending = true
						d.sourceScrollLeader = sourceScrollNone
					}
				case ui.InputText:
					d.sourceActiveSide = sourceSideCode
					if !d.ed.ReadOnly && ev.Text != "" {
						a.petOnActivity(editor.ActivityType)
					}
				case ui.InputKeyDown:
					d.sourceActiveSide = sourceSideCode
					if !d.ed.ReadOnly {
						switch ev.Key {
						case ui.KeyEnter:
							a.petOnActivity(editor.ActivityEnter)
						case ui.KeyBackspace, ui.KeyDelete:
							a.petOnActivity(editor.ActivityDelete)
						}
					}
				case ui.InputCommand:
					d.sourceActiveSide = sourceSideCode
				}
			})
			ta.DrawOver(func(p *ui.Painter, b ui.Rect) {
				scroll.finishReveal(c)
				flashK, ok := d.sourceFlash.progress(p.Now())
				if !ok {
					return
				}
				count := d.sourceLines.Count()
				if count <= 0 {
					return
				}
				sLine := max(0, min(d.sourceFlash.startLine, count-1))
				eLine := max(sLine, min(d.sourceFlash.endLine, count-1))
				y0 := b.Y + padTop + d.sourceLines.Top(sLine) - d.sourceLines.ScrollY - 2
				y1 := b.Y + padTop + d.sourceLines.Top(eLine+1) - d.sourceLines.ScrollY + 2
				cy0 := max(b.Y, y0)
				cy1 := min(b.Y+b.H, y1)
				if cy1 > cy0 {
					col := pg.FindMatch
					alpha := float32(col.A) / 255 * flashK * 0.7
					rx := b.X + padLeft - 8
					rw := max(float32(0), b.W-padLeft-padRight+16)
					p.Fill(ui.Rect{X: rx, Y: cy0, W: rw, H: cy1 - cy0}, col.Alpha(alpha), 6)
				}
				p.RepaintNext()
			})

			// TextSelection reports sorted offsets. A move changes both ends,
			// so remember the active end until the viewport catches up.
			movedCaret := -1
			ta.OnTextKey(func(k ui.TextKey) bool {
				if d.ed.ReadOnly {
					return false
				}
				if k.Key == ui.KeyTab && (k.Mods == 0 || k.Mods == ui.Shift) {
					if k.Mods == ui.Shift {
						d.sourceTabOp = -1
					} else {
						d.sourceTabOp = 1
					}
					return true
				}
				if k.Key == ui.KeyEscape && k.Mods == 0 && d.sourceFind.open {
					d.sourceFind.open = false
					return true
				}
				if delta := a.sourceMoveLineDelta(k); delta != 0 {
					start, end := ta.TextSelection()
					if editStart, editEnd, rep, newStart, newEnd, ok := applySourceMoveLines(k.Text(), start, end, delta); ok {
						if start < end && (movedCaret == start || movedCaret < 0 && d.sourceCaret == start) {
							newStart, newEnd = newEnd, newStart
						}
						ta.ReplaceText(editStart, editEnd, rep)
						d.preview = draft.Peek()
						d.noteSourceText()
						movedCaret = newEnd
						ta.SetTextSelection(newStart, newEnd)
						a.modelChanged()
					}
					return true
				}
				return false
			})

			ui.Watch(a.watchModel, func(uint64, uint64) {
				if d.sourceSplit {
					if d.sourceActiveSide == sourceSidePreview || d.sourceScrollLeader == sourceScrollPreview {
						scroll.native.Set(false)
					}
					a.syncPreviewToCode(d)
				}
				if d.sourceTabOp != 0 && !d.ed.ReadOnly {
					op := d.sourceTabOp
					d.sourceTabOp = 0
					start, end := ta.TextSelection()
					editStart, editEnd, rep, newStart, newEnd, ok := applySourceIndent(d.preview, start, end, op > 0)
					if ok {
						ta.ReplaceText(editStart, editEnd, rep)
						d.preview = draft.Peek()
						ta.SetTextSelection(newStart, newEnd)
					}
				}

				draftSynced := false
				if d.sourceRichReplacePending {
					rep := d.sourceRichReplaceText
					d.sourceRichReplacePending = false
					d.sourceRichReplaceText = ""
					ta.ReplaceText(0, utf8.RuneCountInString(draft.Peek()), rep)
					d.preview = draft.Peek()
					d.sourcePreviewText = d.preview
				} else if draft.Peek() != d.preview {
					draft.Set(d.preview)
					draftSynced = true
					c.After(0, a.modelChanged)
				}

				f := &d.sourceFind
				if f.open {
					f.refresh(d.preview)
					if f.replaceOne && !d.ed.ReadOnly {
						f.replaceOne = false
						d.sourceActiveSide = sourceSideCode
						if len(f.matches) > 0 && f.current >= 0 && f.current < len(f.matches) {
							m := f.matches[f.current]
							ta.ReplaceText(m[0], m[1], f.with)
							d.preview = draft.Peek()
							f.refresh(d.preview)
							if len(f.matches) > 0 {
								nextStart := m[0] + utf8.RuneCountInString(f.with)
								f.current = 0
								for i, nm := range f.matches {
									if nm[0] >= nextStart {
										f.current = i
										break
									}
								}
								f.jumpPending = true
							}
						}
					}
					if f.replaceAll && !d.ed.ReadOnly {
						f.replaceAll = false
						d.sourceActiveSide = sourceSideCode
						if replaced, n := replaceFold(d.preview, f.query, f.with); n > 0 {
							ta.ReplaceText(0, utf8.RuneCountInString(d.preview), replaced)
							d.preview = draft.Peek()
							f.refresh(d.preview)
						}
					}
					if f.jumpPending {
						f.jumpPending = false
						d.sourceActiveSide = sourceSideCode
						if len(f.matches) > 0 && f.current >= 0 && f.current < len(f.matches) {
							m := f.matches[f.current]
							ta.SetTextSelection(m[0], m[1])
						}
					}
				}

				if d.sourceSplit && d.preview != d.sourcePreviewText {
					d.sourceInRichStreak = false
				}
				d.sourceComposing = ta.Composing()
				d.noteSourceText()

				if !draftSynced {
					if d.previewCaretPending {
						d.previewCaretPending = false
						ta.SetTextSelection(d.previewCaret, d.previewCaret)
					}
					if d.previewScrollCenterPending && d.sourceViewHeight > 0 && d.sourceLines.Count() > 0 {
						d.previewScrollCenterPending = false
						line, column := lineColAtRune(d.preview, d.previewCaret)
						i := max(0, min(line-1, d.sourceLines.Count()-1))
						if d.sourceLines.Top(i+1)-d.sourceLines.Top(i) <= d.sourceViewHeight*.65 {
							target := min(max(0, d.sourceLines.Top(i)-d.sourceViewHeight*.3), a.sourceMaxScrollY(d))
							_, bottom := sourceCaretRow(d.sourceLines, line, column)
							scroll.revealAt(d, ta, d.previewCaret, bottom, target)
							d.previewScroll.ScrollPosition.SetY(target)
						}
						d.previewEnteredY = d.previewScroll.Y()
					} else if !d.previewScrollCenterPending && d.previewEnteredY < 0 {
						d.previewEnteredY = d.previewScroll.Y()
					}
					if d.sourceFocusPending && !d.sourceFind.open {
						d.sourceFocusPending = false
						ta.Focus()
					}

					selA, selB := ta.TextSelection()
					caret := selB
					if movedCaret == selA || movedCaret == selB {
						caret = movedCaret
					} else if selA != selB && (selB == d.sourceSelEnd && selA != d.sourceSelStart || selA == d.sourceSelStart && selB == d.sourceSelEnd && d.sourceCaret == selA) {
						caret = selA
					}
					movedCaret = -1
					if resumeOnClick {
						resumeOnClick = false
						if selA == selB {
							line, column := lineColAtRune(d.preview, caret)
							_, bottom := sourceCaretRow(d.sourceLines, line, column)
							scroll.revealAt(d, ta, caret, bottom, d.previewScroll.Y())
						}
					}
					// The source viewport is shared with the line gutter. Reveal a
					// keyboard move or edit that takes the caret beyond either edge.
					if !scroll.native.Peek() && caret != d.sourceCaret && d.sourceActiveSide == sourceSideCode && !d.previewScrollCenterPending && d.sourceViewHeight > 0 && d.sourceLines.Count() > 0 {
						line, column := lineColAtRune(d.preview, caret)
						top, bottom := sourceCaretRow(d.sourceLines, line, column)
						y := d.previewScroll.Y()
						if top < y {
							d.previewScroll.SetY(top)
						} else if bottom > y+d.sourceViewHeight {
							d.previewScroll.SetY(bottom - d.sourceViewHeight)
						}
					}
					if d.previewEnteredY >= 0 && caret != d.sourceCaret {
						d.sourceCaretMoved = true
					}
					d.sourceCaret = caret
					d.sourceSelStart, d.sourceSelEnd = selA, selB
				} else {
					movedCaret = -1
				}
				if d.sourceSplit {
					a.syncCodeToPreview(d, false)
				}

				if d.sourceFlash.active {
					ta.Repaint()
				}
				gutter.Repaint()
			})
			if d.sourceHighlight == nil {
				d.sourceHighlight = &editor.SourceHighlightCache{}
			}
			// Keep a small buffer of styled lines around the viewport so pixel
			// scrolling inside it does not reinstall ranges on the native field.
			window := ui.NewMemo(func() [2]int {
				l := lines.Get()
				top := max(float32(0), d.previewScroll.Y()-padTop)
				const group = 32
				first, last := l.At(top), l.At(top+size.Get().Height)
				return [2]int{max(0, first/group*group-1), (last/group + 1) * group}
			})
			ta.TextRanges(ui.NewMemoFunc(func() []ui.TextRange {
				visible := window.Get()
				return d.sourceHighlight.VisibleRanges(draft.Get(), pg, visible[0], visible[1])
			}, slices.Equal))
			type findSelection struct {
				text, query string
				current     int
			}
			find := ui.NewMemo(func() findSelection {
				a.watchModel()
				f := &d.sourceFind
				if !f.open || len(f.matches) == 0 {
					return findSelection{}
				}
				return findSelection{f.cacheText, f.cacheQuery, f.current}
			})
			ta.TextRanges(ui.NewMemoFunc(func() []ui.TextRange {
				sel := find.Get()
				if sel.query == "" {
					return nil
				}
				visible := window.Get()
				f := &d.sourceFind
				start := runeOffsetAtLine(sel.text, visible[0])
				end := runeOffsetAtLine(sel.text, visible[1]+1)
				first := sort.Search(len(f.matches), func(i int) bool { return f.matches[i][1] > start })
				var matches []ui.TextRange
				for i := first; i < len(f.matches) && f.matches[i][0] < end; i++ {
					m := f.matches[i]
					weight := s.Weight(600)
					if i == sel.current {
						weight = 700
					}
					matches = append(matches, ui.TextRange{Start: m[0], End: m[1], Color: s.Palette.Accent, Weight: weight})
				}
				return matches
			}, slices.Equal))
		})
	})
}

func applySourceIndent(text string, start, end int, indent bool) (editStart, editEnd int, rep string, newStart, newEnd int, ok bool) {
	runes := []rune(text)
	n := len(runes)
	start = max(0, min(start, n))
	end = max(0, min(end, n))
	if start > end {
		start, end = end, start
	}
	if indent && start == end {
		return start, end, "  ", start + 2, end + 2, true
	}

	lineStart := start
	for lineStart > 0 && runes[lineStart-1] != '\n' {
		lineStart--
	}
	// If selection ends right at column 0 of a subsequent line, don't include that trailing line.
	endAnchor := end
	if endAnchor > start && endAnchor > 0 && runes[endAnchor-1] == '\n' {
		endAnchor--
	}
	lineEnd := endAnchor
	for lineEnd < n && runes[lineEnd] != '\n' {
		lineEnd++
	}

	segment := string(runes[lineStart:lineEnd])
	lines := strings.Split(segment, "\n")
	changed := false
	firstDelta := 0
	totalDelta := 0
	for i, ln := range lines {
		if indent {
			lines[i] = "  " + ln
			changed = true
			if i == 0 {
				firstDelta = 2
			}
			totalDelta += 2
		} else {
			removed := 0
			switch {
			case strings.HasPrefix(ln, "\t"):
				lines[i] = ln[1:]
				removed = 1
			case strings.HasPrefix(ln, "  "):
				lines[i] = ln[2:]
				removed = 2
			case strings.HasPrefix(ln, " "):
				lines[i] = ln[1:]
				removed = 1
			}
			if removed > 0 {
				changed = true
				if i == 0 {
					firstDelta = -removed
				}
				totalDelta -= removed
			}
		}
	}
	if !changed {
		return 0, 0, "", start, end, false
	}
	rep = strings.Join(lines, "\n")
	newStart = max(lineStart, start+firstDelta)
	newEnd = max(newStart, end+totalDelta)
	return lineStart, lineEnd, rep, newStart, newEnd, true
}

func (a *App) sourceMoveLineDelta(k ui.TextKey) int {
	got := editor.Combo{Mods: k.Mods, Key: k.Key}
	for _, c := range a.combos("move-line-up") {
		if c == got {
			return -1
		}
	}
	for _, c := range a.combos("move-line-down") {
		if c == got {
			return 1
		}
	}
	return 0
}

func applySourceMoveLines(text string, start, end, delta int) (editStart, editEnd int, rep string, newStart, newEnd int, ok bool) {
	if delta == 0 {
		return 0, 0, "", start, end, false
	}
	runes := []rune(text)
	n := len(runes)
	start = max(0, min(start, n))
	end = max(0, min(end, n))
	if start > end {
		start, end = end, start
	}
	lineStart := start
	for lineStart > 0 && runes[lineStart-1] != '\n' {
		lineStart--
	}
	endAnchor := end
	if endAnchor > start && endAnchor > 0 && runes[endAnchor-1] == '\n' {
		endAnchor--
	}
	lineEnd := endAnchor
	for lineEnd < n && runes[lineEnd] != '\n' {
		lineEnd++
	}
	if delta < 0 {
		if lineStart == 0 {
			return 0, 0, "", start, end, false
		}
		prevStart := lineStart - 1
		for prevStart > 0 && runes[prevStart-1] != '\n' {
			prevStart--
		}
		shift := -(lineStart - prevStart)
		rep = string(runes[lineStart:lineEnd]) + "\n" + string(runes[prevStart:lineStart-1])
		return prevStart, lineEnd, rep, start + shift, end + shift, true
	}
	if lineEnd >= n {
		return 0, 0, "", start, end, false
	}
	nextEnd := lineEnd + 1
	for nextEnd < n && runes[nextEnd] != '\n' {
		nextEnd++
	}
	shift := nextEnd - lineEnd
	rep = string(runes[lineEnd+1:nextEnd]) + "\n" + string(runes[lineStart:lineEnd])
	return lineStart, nextEnd, rep, start + shift, min(n, end+shift), true
}

func lineColAtRune(text string, runeOff int) (line, col int) {
	line, col = 1, 1
	if runeOff <= 0 {
		return line, col
	}
	i := 0
	for _, r := range text {
		if i >= runeOff {
			break
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		i++
	}
	return line, col
}

func runeSlice(text string, start, end int) string {
	if start >= end || text == "" {
		return ""
	}
	if start < 0 {
		start = 0
	}
	var bStart, bEnd int
	seen := 0
	foundStart := false
	for idx := range text {
		if seen == start {
			bStart = idx
			foundStart = true
		}
		if seen == end {
			bEnd = idx
			return text[bStart:bEnd]
		}
		seen++
	}
	if !foundStart {
		return ""
	}
	return text[bStart:]
}
