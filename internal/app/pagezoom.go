package app

import (
	"fmt"
	"math"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var pageZoomPresets = []float32{0.75, 1.00, 1.25, 1.50, 2.00}

func (a *App) defaultPageZoom() float32 {
	if a == nil || a.prefs == nil {
		return prefs.DefaultPageZoom
	}
	return a.prefs.Zoom()
}

// pageZoomFor returns the effective zoom factor for document d. Documents with
// a saved per-file zoom keep their own zoom independently across split panes
// and standalone windows; open documents without a saved zoom keep the default
// zoom active when they were opened so zooming another document does not
// silently rescale them.
func (a *App) pageZoomFor(d *document) float32 {
	if d != nil {
		if d.hasDocZoom {
			return prefs.NormalizePageZoom(d.docZoom)
		}
		if d.baseZoom > 0 {
			return prefs.NormalizePageZoom(d.baseZoom)
		}
	}
	return a.defaultPageZoom()
}

func (a *App) pageZoom() float32 {
	if a != nil && !a.updates.whatsNewOpen && a.doc != nil && a.canZoomPage(a.doc) {
		return a.pageZoomFor(a.doc)
	}
	return a.defaultPageZoom()
}

func pageZoomPercent(z float32) int {
	return int(math.Round(float64(prefs.NormalizePageZoom(z)) * 100))
}

func (a *App) canZoomPage(d *document) bool {
	if !a.canAdjustPageWidth(d) {
		return false
	}
	if d.isMDZ() {
		if ed := d.mdz.activeEditor(); ed != nil && ed.HasZoomModal() {
			return false
		}
		return true
	}
	if !d.isBook() && d.ed != nil && d.ed.HasZoomModal() {
		return false
	}
	return true
}

func (a *App) overlayBlocksZoom() bool {
	return a.modalBlocksSidebarKeys() || a.gitChanges.open || a.mergeUI.open || a.dbPeek.open
}

func (a *App) setPageZoomFor(d *document, zoom float32) {
	if a == nil || a.prefs == nil {
		return
	}
	next := prefs.NormalizePageZoom(zoom)
	docChanged := false
	if d != nil && a.canZoomPage(d) {
		prev := a.pageZoomFor(d)
		if !d.hasDocZoom || math.Abs(float64(d.docZoom-next)) >= 0.002 {
			d.hasDocZoom = true
			d.docZoom = next
			a.rememberReadingPosition(d)
			docChanged = math.Abs(float64(prev-next)) >= 0.002
		}
	}
	if next != a.prefs.Zoom() {
		if next == prefs.DefaultPageZoom {
			a.prefs.PageZoom = 0
		} else {
			a.prefs.PageZoom = next
		}
		a.savePrefs()
	} else if docChanged {
		a.optionsRevision++
		a.modelChanged()
	}
}

func (a *App) stepPageZoomFor(d *document, delta int) {
	a.setPageZoomFor(d, prefs.StepPageZoom(a.pageZoomFor(d), delta))
}

func (a *App) resetPageZoomFor(d *document) {
	a.setPageZoomFor(d, prefs.DefaultPageZoom)
}

func (a *App) setPageZoom(zoom float32) {
	if a != nil && a.updates.whatsNewOpen {
		a.setPageZoomFor(nil, zoom)
		return
	}
	a.setPageZoomFor(a.doc, zoom)
}

func (a *App) stepPageZoom(delta int) {
	a.setPageZoom(prefs.StepPageZoom(a.pageZoom(), delta))
}

func (a *App) resetPageZoom() {
	a.setPageZoom(prefs.DefaultPageZoom)
}

func (a *App) pageZoomMenu(m *editor.PopupMenu) {
	if a != nil && a.updates.whatsNewOpen {
		a.pageZoomMenuFor(nil, m)
		return
	}
	a.pageZoomMenuFor(a.doc, m)
}

func (a *App) pageZoomMenuFor(d *document, m *editor.PopupMenu) {
	z := a.pageZoomFor(d)
	a.menuKey(m.Item(i18n.T("放大页面")), "zoom-in").Disabled(z >= prefs.MaxPageZoom).OnClick(func() {
		a.stepPageZoomFor(d, 1)
	})
	a.menuKey(m.Item(i18n.T("缩小页面")), "zoom-out").Disabled(z <= prefs.MinPageZoom).OnClick(func() {
		a.stepPageZoomFor(d, -1)
	})
	a.menuKey(m.Item(i18n.T("重置为 100%")), "zoom-reset").Disabled(z == prefs.DefaultPageZoom).OnClick(func() {
		a.resetPageZoomFor(d)
	})
	m.Separator()
	curPct := pageZoomPercent(z)
	for _, preset := range pageZoomPresets {
		pct := pageZoomPercent(preset)
		val := preset
		menuChoiceItem(m, fmt.Sprintf("%d%%", pct), curPct == pct).OnClick(func() {
			a.setPageZoomFor(d, val)
		})
	}
}

func (a *App) showPageZoomButton(d *document) bool {
	return a.canZoomPage(d) && a.pageZoomFor(d) != prefs.DefaultPageZoom
}

// pageZoomButton draws a subtle percentage pill in the top-right corner when
// page zoom differs from 100%, staying hidden at 100% to keep the bar calm.
func (a *App) pageZoomButton(d *document) ui.Element {
	c := ui.Current()
	pct := pageZoomPercent(a.pageZoomFor(d))
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	tip := a.withKey(fmt.Sprintf(i18n.T("页面缩放：%d%%"), pct), "zoom-reset")
	b := a.menuButton(func(m *editor.PopupMenu) { a.pageZoomMenuFor(d, m) })
	b.Key("page-zoom").Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
		Label(i18n.T("页面缩放")).Tooltip(tip)
	b.Style(s.Hover(s.Background(hoverFill(t))))
	if !a.inWindow(d) && a.split == nil {
		b.Style(s.Background(glass(t)))
	} else {
		b.Style(s.Background(s.Palette.Accent.Alpha(.14)))
	}
	b.Children(func() {
		ui.Textf("%d%%", pct).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text), s.NoWrap(true))
	})
	return b
}
