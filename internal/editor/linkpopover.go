package editor

import (
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type linkSpan struct {
	url        string
	start, end int
}

func linkSpansInLeaf(leaf document.Leaf) []linkSpan {
	if leaf.Block == nil || literalBlock(leaf.Block.Kind) {
		return nil
	}
	var out []linkSpan
	at := leaf.Start
	for _, run := range leaf.Block.Runs {
		n := document.Len(run.Text)
		if link := run.Style.Link; link != "" && n > 0 {
			if k := len(out) - 1; k >= 0 && out[k].end == at && out[k].url == link {
				out[k].end = at + n
			} else {
				out = append(out, linkSpan{url: link, start: at, end: at + n})
			}
		}
		at += n
	}
	return out
}

func (e *Editor) linkSpanAt(at int) (linkSpan, bool) {
	leaf := e.Engine.LeafAt(at)
	for _, s := range linkSpansInLeaf(leaf) {
		if s.start < at && at < s.end || (s.end-s.start == 1 && at == s.start) {
			return s, true
		}
	}
	return linkSpan{}, false
}

func (e *Editor) isLinkedInlineImagePoint(x, y float32) bool {
	obj, _, ok := e.inlineImageAtPoint(x, y)
	return ok && obj.imageLink != ""
}

func (e *Editor) inlineImageAtPoint(x, y float32) (inlineObject, row, bool) {
	var candidates []int
	for i := range e.rowSpace.between(y-2, y+2) {
		candidates = append(candidates, i)
	}
	for _, i := range candidates {
		r := e.ensureRow(i)
		if r.layout == nil || len(r.layout.objects) == 0 {
			continue
		}
		px, py := x-r.x, y-r.y
		if _, _, _, _, scrollX, noWrap := e.codeScrollFor(*r); noWrap {
			px += scrollX
		}
		for _, o := range r.layout.objects {
			if !o.hasImage {
				continue
			}
			if px >= o.rect.X && px <= o.rect.X+o.rect.W && py >= o.rect.Y && py <= o.rect.Y+o.rect.H {
				return o, *r, true
			}
		}
	}
	return inlineObject{}, row{}, false
}

func (e *Editor) pointInTextRange(x, y float32, start, end int) bool {
	return e.pointInTextRangePad(x, y, start, end, 0)
}

func (e *Editor) pointInTextRangePad(x, y float32, start, end int, padX float32) bool {
	if start >= end {
		return false
	}
	r := e.rowAt(start)
	if r == nil || r.leaf.Block == nil || r.layout == nil || start < r.leaf.Start || end > r.leaf.End {
		return false
	}
	px, py := x-r.x, y-r.y
	if _, _, _, _, scrollX, noWrap := e.codeScrollFor(*r); noWrap {
		px += scrollX
	}
	localA, localZ := start-r.leaf.Start, end-r.leaf.Start
	for _, o := range r.layout.objects {
		if o.hasImage && o.start >= localA && o.end <= localZ {
			if px >= o.rect.X-padX && px <= o.rect.X+o.rect.W+padX && py >= o.rect.Y && py <= o.rect.Y+o.rect.H {
				return true
			}
		}
	}
	for _, rect := range r.layout.SelectionRects(ui.TextInputRange{Start: localA, End: localZ}) {
		if px >= rect.X-padX && px <= rect.X+rect.W+padX && py >= rect.Y && py <= rect.Y+rect.H {
			return true
		}
	}
	return false
}

func (e *Editor) linkAtPoint(x, y float32, strictInterior bool) (linkSpan, bool) {
	if obj, r, ok := e.inlineImageAtPoint(x, y); ok && obj.imageLink != "" {
		start := r.leaf.Start + obj.start
		for _, s := range linkSpansInLeaf(r.leaf) {
			if start >= s.start && start < s.end {
				return s, true
			}
		}
		return linkSpan{url: obj.imageLink, start: start, end: r.leaf.Start + obj.end}, true
	}
	at, ok := e.IndexForPoint(ui.Point{X: x, Y: y})
	if !ok {
		return linkSpan{}, false
	}
	leaf := e.Engine.LeafAt(at)
	for _, s := range linkSpansInLeaf(leaf) {
		if !e.pointInTextRange(x, y, s.start, s.end) {
			continue
		}
		if strictInterior && s.end-s.start >= 2 && (at <= s.start || at >= s.end) {
			continue
		}
		return s, true
	}
	return linkSpan{}, false
}

func (e *Editor) singleInlineImageInRange(r ui.TextInputRange) (document.InlineImage, int, bool) {
	if r.End-r.Start != 1 {
		return document.InlineImage{}, 0, false
	}
	leaf := e.Engine.LeafAt(r.Start)
	if leaf.Block == nil || r.Start < leaf.Start || r.End > leaf.End {
		return document.InlineImage{}, 0, false
	}
	runs := document.SliceRuns(leaf.Block.Runs, r.Start-leaf.Start, r.End-leaf.Start)
	if len(runs) == 1 && runs[0].IsImage() {
		return runs[0].Image, r.Start, true
	}
	return document.InlineImage{}, 0, false
}

func (e *Editor) openLinkSpan(span linkSpan) {
	if e.ReadOnly || span.url == "" {
		return
	}
	e.UnmarkText()
	e.sync()
	r := ui.TextInputRange{Start: span.start, End: span.end}
	e.linkRange = r
	e.SetSelection(r.Start, r.End)
	if img, at, ok := e.singleInlineImageInRange(r); ok {
		e.linkImage, e.linkImageAt = true, at
		e.linkHasInlineImage = false
		e.linkText = img.Alt
	} else {
		e.linkImage, e.linkImageAt = false, 0
		orig := e.slice(r.Start, r.End)
		e.linkHasInlineImage = strings.Contains(orig, document.InlineImagePlaceholder)
		if e.linkHasInlineImage {
			e.linkText = ""
		} else {
			e.linkText = orig
		}
	}
	e.linkURL = span.url
	e.linkOpen, e.linkOpened = true, false
	e.linkRevision = e.Revision()
}

func (e *Editor) EditLink() {
	if e.ReadOnly {
		return
	}
	e.UnmarkText()
	e.sync()
	r := e.Selection().Range
	if r.Start == r.End {
		if span, ok := e.linkSpanAt(r.Start); ok {
			e.openLinkSpan(span)
			return
		}
	}
	e.linkRange = r
	e.SetSelection(r.Start, r.End)
	if img, at, ok := e.singleInlineImageInRange(r); ok {
		e.linkImage, e.linkImageAt = true, at
		e.linkHasInlineImage = false
		e.linkText = img.Alt
	} else {
		e.linkImage, e.linkImageAt = false, 0
		orig := e.slice(r.Start, r.End)
		e.linkHasInlineImage = strings.Contains(orig, document.InlineImagePlaceholder)
		if e.linkHasInlineImage {
			e.linkText = ""
		} else {
			e.linkText = orig
		}
	}
	e.linkURL = e.CurrentStyle().Link
	e.linkOpen, e.linkOpened = true, false
	e.linkRevision = e.Revision()
}

func (e *Editor) applyLink(remove bool) {
	if e.ReadOnly || e.Revision() != e.linkRevision {
		e.linkOpen = false
		return
	}
	r := e.linkRange
	label := e.linkText
	address := strings.TrimSpace(e.linkURL)
	if !e.linkImage && !e.linkHasInlineImage && label == "" {
		label = address
	}
	if !remove && !safeHTMLURL(address) {
		return
	}
	e.Engine.Edit(func() {
		if e.linkImage {
			if !remove {
				e.Engine.SetInlineImageAlt(e.linkImageAt, label)
			}
			e.SetSelection(r.Start, r.End)
		} else {
			e.SetSelection(r.Start, r.End)
			orig := e.slice(r.Start, r.End)
			if !remove && !e.linkHasInlineImage && label != orig && !strings.Contains(orig, document.InlineImagePlaceholder) {
				e.Engine.Replace(r.Start, r.End, label)
				e.SetSelection(r.Start, r.Start+document.Len(label))
			}
		}
		if remove {
			address = ""
		}
		e.Engine.SetLink(address)
	})
	e.sync()
	e.linkOpen = false
	e.Focus()
}

func (e *Editor) linkPopover(surface ui.Element) {
	c := ui.Current()
	if !e.linkOpen {
		return
	}
	ui.Shortcut(0, ui.KeyEscape, func() { e.linkOpen = false; e.Focus(); e.invalidate() })
	if e.Revision() != e.linkRevision {
		e.linkOpen = false
		e.Focus()
		return
	}
	r, _, ok := e.BoundsForRange(e.linkRange)
	if !ok {
		e.linkOpen = false
		return
	}
	b := surface.Bounds()

	w, h := c.Size().Peek().Width, c.Size().Peek().Height
	pw := min(float32(340), w-24)
	x := max(float32(12), min(w-pw-12, b.X+r.X))
	y := b.Y + r.Y + r.H + 8
	if y+205 > h-12 {
		y = max(float32(12), b.Y+r.Y-213)
	}
	themedOverlay(func() {
		back := ui.ButtonBase().Key("link-outside").Style(style.Position(style.Absolute), style.Left(0), style.Top(0)).Style(style.Width(w), style.Height(h)).KeepFocus().Label(i18n.T("关闭链接编辑"))
		back.OnClick(func() {
			e.linkOpen = false
			e.Focus()
		})
		ui.Column().Key("edit-link").Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(pw), style.Padding(12), style.Gap(8), style.Radius(10), style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(e.page.MathBorder), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: e.page.MathShadow})).Style(popoverTransition).Children(func() {
			ui.Text(i18n.T("编辑链接")).Style(style.FontSize(13), style.FontWeight(600))
			apply := func() {
				if safeHTMLURL(e.linkURL) {
					e.applyLink(false)
					e.invalidate()
				}
			}
			if !e.linkHasInlineImage {
				labelTitle := i18n.T("链接文字")
				if e.linkImage {
					labelTitle = i18n.T("图片说明")
				}
				label := e.textInput(&e.linkText).Placeholder(labelTitle)
				label.Label(labelTitle)
				label.OnSubmit(apply)
			}
			url := ui.NewSignal(e.linkURL)
			address := uimenu.BoundTextInput(url).Placeholder("https://")
			address.Label(i18n.T("链接地址"))
			address.OnChange(func() { e.linkURL = url.Peek() })
			address.OnSubmit(apply)
			if !e.linkOpened {
				address.Focus()
				e.linkOpened = true
			}
			ui.Text(i18n.T("请输入有效的链接地址")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger)).Hidden(func() bool { return safeHTMLURL(url.Get()) })
			ui.Row().Style(style.Gap(6)).Children(func() {
				ui.Button(i18n.T("打开链接")).Disabled(func() bool { return !safeLinkURL(url.Get()) }).OnClick(func() {
					if e.openLink != nil {
						// Where the link leads must not stay covered by the popover.
						e.linkOpen = false
						e.invalidate()
						e.openLink(strings.TrimSpace(e.linkURL))
					}
				})
				ui.Button(i18n.T("移除链接")).OnClick(func() {
					e.applyLink(true)
				})
				ui.PrimaryButton(i18n.T("应用链接")).Disabled(func() bool { return !safeHTMLURL(url.Get()) }).OnClick(apply)
			})
		})
	})
}

// WikiPreview is a local note excerpt supplied by the host after the hover
// delay. Missing notes have a visible empty state and never cause a write.
type WikiPreview struct {
	Title, Location, Text string
	Missing               bool
}
type wikiHoverState struct {
	left       time.Time
	name       string
	since      time.Time
	open, over bool
	scroll     float32
	at         ui.Rect
	preview    WikiPreview
}

func (e *Editor) watchWikiPreview(load func(string) WikiPreview) {
	c := ui.Current()
	hover := &e.wikiHover
	scrollY := ui.Untrack(func() float32 { return e.Scroll.Y() })
	if load == nil || e.dragging || e.dragID != "" || e.linkOpen || e.printing || hover.scroll != scrollY {
		*hover = wikiHoverState{scroll: scrollY}
		return
	}

	name := ""
	if e.pointerInside {
		name = e.wikiAtPoint(e.pointer.X, e.pointer.Y)
	}
	if name == "" && hover.open {
		if hover.over {
			hover.left = time.Time{}
			name = hover.name
		} else {
			if hover.left.IsZero() {
				hover.left = c.Now()
			}
			if c.Now().Sub(hover.left) < 140*time.Millisecond {
				name = hover.name
				e.updateAfter(140*time.Millisecond - c.Now().Sub(hover.left))
			}
		}
	} else {
		hover.left = time.Time{}
	}
	if name != hover.name {
		*hover = wikiHoverState{name: name, since: c.Now(), scroll: scrollY}
	}
	if name == "" {
		return
	}
	if !hover.open {
		if c.Now().Sub(hover.since) < 450*time.Millisecond {
			e.updateAfter(450*time.Millisecond - c.Now().Sub(hover.since))
			return
		}
		hover.preview = load(name)
		at, _ := e.IndexForPoint(e.pointer)
		hover.at, _, _ = e.BoundsForRange(ui.TextInputRange{Start: at, End: at})
		hover.open = true
	}
}

type wikiPreviewPanel struct {
	name        string
	preview     WikiPreview
	x, y, width float32
	canOpen     bool
}

func (e *Editor) wikiPreviewPanel(surface ui.Element) wikiPreviewPanel {
	hover := &e.wikiHover
	if !hover.open {
		return wikiPreviewPanel{}
	}
	size := ui.Current().Size().Get()
	pw := min(float32(320), size.Width-24)
	b := surface.Bounds()
	return wikiPreviewPanel{
		name:    hover.name,
		preview: hover.preview,
		x:       max(float32(12), min(size.Width-pw-12, b.X+hover.at.X)),
		y:       max(float32(12), min(size.Height-240, b.Y+hover.at.Y+hover.at.H+4)),
		width:   pw,
		canOpen: !hover.preview.Missing && e.openWiki != nil,
	}
}

func (e *Editor) wikiPreview(state wikiPreviewPanel) {
	if state.name == "" {
		return
	}
	hover := &e.wikiHover
	ui.Shortcut(0, ui.KeyEscape, func() { *hover = wikiHoverState{scroll: e.Scroll.Y()}; e.invalidate() })
	themedOverlay(func() {
		panel := ui.Column().Key("wiki-preview").Style(
			style.Position(style.Absolute), style.Left(state.x), style.Top(state.y), style.Width(state.width),
			style.MaxHeight(230), style.Padding(14), style.Gap(8), style.Radius(10),
			style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(e.page.MathBorder),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: e.page.MathShadow}),
		).Style(popoverTransition).KeepFocus()
		panel.OnHover(func(in bool) { hover.over = in; e.updateAfter(0) })
		panel.Children(func() {
			p := state.preview
			ui.Text(p.Title).Style(style.FontSize(15), style.FontWeight(600), style.MaxLines(1))
			ui.Text(p.Location).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.MaxLines(1))
			text := p.Text
			if p.Missing {
				text = i18n.T("尚未创建这篇笔记")
			}
			if text == "" {
				text = i18n.T("这篇笔记还是空的")
			}
			ui.Text(text).Style(style.FontSize(13), style.MaxLines(6))
			if state.canOpen {
				ui.Button(i18n.T("打开笔记")).OnClick(func() {
					e.openWiki(state.name)
					*hover = wikiHoverState{scroll: e.Scroll.Y()}
					e.invalidate()
				})
			}
		})
	})
}

func (e *Editor) inlineClick(x, y float32) bool {
	// A footnote's return target stays 26 DIP high even with small fonts;
	// include its overhang before applying the original exact hit tests.
	var candidates []int
	for i := range e.rowSpace.between(y-26, y+26) {
		candidates = append(candidates, i)
	}
	for _, i := range candidates {
		r := e.ensureRow(i)
		if r.leaf.Block.Kind == "footnote" && x >= r.rect.X && x < r.x && y >= r.y && y < r.y+max(float32(26), 26*e.zoomFactor()) {
			return e.ReturnFootnote()
		}
		for _, o := range r.layout.objects {
			if o.note == "" {
				continue
			}
			p := o.rect
			p.X += r.x
			p.Y += r.y
			if x >= p.X && x <= p.X+p.W && y >= p.Y && y <= p.Y+p.H {
				e.SetSelection(r.leaf.Start+o.start, r.leaf.Start+o.start)
				return e.FollowFootnote()
			}
		}
	}
	return false
}
