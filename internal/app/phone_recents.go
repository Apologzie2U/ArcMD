package app

import (
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep the current page first, then recent visits and each Space's last
// document. Two spaces can have different documents with the same name.
func (p *phoneUI) recentDocuments() []place {
	var out []place
	seen := map[place]bool{}
	add := func(at place) {
		sp := p.state.Get(at.space)
		if len(out) >= 8 || seen[at] || sp == nil || !vault.IsDocument(at.rel) {
			return
		}
		seen[at] = true
		nodes, err := p.treeOf(sp)
		if err == nil && vault.Find(nodes, at.rel) != nil {
			out = append(out, at)
		}
	}
	if p.doc != nil {
		add(place{p.doc.space.ID, p.doc.rel})
	}
	for _, at := range p.recentPlaces(7) {
		add(at)
	}
	for _, sp := range p.state.Spaces {
		add(place{sp.ID, sp.LastOpen})
	}
	return out
}

func (p *phoneUI) recentView() {
	closeView := func() { p.recent.Set(false) }
	ui.Shortcut(0, ui.KeyEscape, closeView)
	ui.Shortcut(0, ui.KeyBack, closeView)
	ui.Row().Style(s.Padding(0, 16, 0, 24), s.Height(74), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		phoneTitle(i18n.T("继续写作"), 24)
		ui.Spacer()
		phoneIcon("close-recent", "关闭", iconX, closeView).Style(s.Background(s.Palette.Text.Alpha(.08)))
	})
	type listing struct {
		size ui.Size
		rev  uint64
	}
	c := ui.Current()
	modelView(p.App, func() listing { return listing{c.Size().Get(), p.sidebarRevision} }, func() {
		docs := p.recentDocuments()
		if len(docs) == 0 {
			libraryEmpty(iconLayers, i18n.T("这里还没有文档"), "")
			return
		}
		size := c.Size().Peek()
		viewport := min(740, size.Width)
		width := min(float32(390), viewport*.76)
		height := max(float32(124), min(size.Height-240, width*1.72))
		margin := (viewport - width) / 2
		const gap = 14
		track := ui.NewScrollState()
		move := func(by int) {
			i := int(ui.Untrack(track.X)/(width+gap) + .5)
			track.ScrollTo(float32(min(len(docs)-1, max(0, i+by)))*(width+gap), 0, ui.Smooth)
		}
		ui.Shortcut(0, ui.KeyLeft, func() { move(-1) })
		ui.Shortcut(0, ui.KeyRight, func() { move(1) })
		strip := ui.ScrollView().Key("phone-recents").TrackScroll(track).ScrollSnap(s.SnapMandatory).
			Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Padding(0, margin), s.Gap(gap))
		strip.Children(func() {
			for i, at := range docs {
				amount := func() float32 { return min(1, abs32(track.X()/(width+gap)-float32(i))) }
				phoneButton(ui.Column(), "resume:"+at.space+"/"+at.rel, vault.Title(at.rel), func() { p.showDocument(at) }).
					OnLongPress(func() { p.actions(at) }).
					Style(s.Width(width), s.Height(height+46), s.Align(s.Stretch), s.Gap(10), s.NoShrink(true), s.SnapAlign(s.Center),
						s.Scale(func() float32 {
							if p.reduceMotion {
								return 1
							}
							return 1 - .064*amount()
						}),
						s.Opacity(func() float32 { return 1 - .26*amount() })).Children(func() {
					p.resumeCard(at, width, height)
				})
			}
		})
		ui.Row().Style(s.Padding(0, 24, 18, 24), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Gap(12)).Children(func() {
			phoneIcon("recent-prev", "上一个文档", iconChevronLeft, func() { move(-1) }).Disabled(func() bool { return track.X() <= .5 })
			phoneButton(ui.Row(), "phone-recent-new", i18n.T("新建文档"), func() { p.createDocument("") }).Style(s.Gap(9), s.Padding(0, 20), s.Radius(25), s.Background(s.Palette.Text.Alpha(.09))).Children(func() {
				ui.Icon(iconPlus).Style(s.FontSize(19), s.TextColor(s.Palette.Text))
				phoneTitle(i18n.T("新建文档"), 15)
			})
			phoneIcon("recent-next", "下一个文档", iconChevronRight, func() { move(1) }).Disabled(func() bool { return track.X() >= track.MaxX()-.5 })
		})
	})
}

func (p *phoneUI) resumeCard(at place, width, height float32) {
	sp := p.state.Get(at.space)
	title := vault.Title(at.rel)
	t := spaceTheme(p.docTheme, lookOf(space.ThemeOf(sp), p.docTheme.Dark))
	dt := documentTheme(t.Dark)
	ui.Row().Style(s.Align(s.Center), s.Padding(0, 6), s.Height(36), s.Gap(10)).Children(func() {
		fileIcon(at.rel, title, 18)
		ui.Text(docName(title)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text))
		phoneCaption(sp.Name)
	})
	ui.Column().Style(s.Height(height), s.Radius(22), s.Overflow(s.Clip), s.Background(dt.Background),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 20, Color: cardShadow(t)})).Children(func() {
		var d *document
		if phoneTextDocument(at.rel) {
			d = p.thumbOf(sp, at.rel)
		}
		if d == nil || d.ed == nil || d.loadErr != nil {
			ui.Box().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Icon(fileIconGlyph(at.rel)).Style(s.FontSize(56), s.TextColor(dt.TextMuted)) })
			return
		}
		// A bounded read-only clone never owns the live document's caret.
		scale := min(float32(.92), width/394)
		ui.Themed(dt).IgnoreInput(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(width/scale), s.Height(height/scale),
			s.Origin(0, 0), s.Scale(scale)).Children(func() {
			editor.View(d.ed, editor.Options{
				Width: width / scale, CompactMargins: true, Theme: dt, Page: pageStyle(dt.Dark),
				LoadImage:           d.thumbImageResource,
				ProbeImage:          func(url string) editor.ImageResource { return p.probeImageResourceFor(d, url) },
				StaticPreviewHeight: height / scale,
			})
		})
	})
}
