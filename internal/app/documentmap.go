package app

import (
	"bytes"
	"image/png"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func toggleDocumentMap(d *document) {
	d.mapInitialized = true
	if d.mindMap == nil {
		d.mindMap = &editor.MindMap{}
	} else {
		d.mindMap = nil
	}
}

func (a *App) toggleDocumentMap(d *document) {
	toggleDocumentMap(d)
	if d.mindMap != nil {
		a.telemetryInc(telemetry.FeatMindMap)
	}
	a.prefs.MindMapOpen = d.mindMap != nil
	a.savePrefs()
}

func (a *App) toggleActiveDocumentMap() {
	if a.doc == nil || a.doc.loadErr != nil || a.doc.isWhiteboard() || a.doc.isPDF() || a.doc.isBook() || a.doc.isMDZ() || a.doc.isDatabase() || a.doc.source {
		return
	}
	if a.focus {
		a.focus = false
	}
	a.clearLibraryState()
	a.toggleDocumentMap(a.doc)
}

func mapBranchPalette(d *document, dark bool) []s.Color {
	look := space.ThemeOf(d.space).Look(dark)
	base := s.Hex(look.Accent)
	colors := []s.Color{base}
	for _, hex := range look.Colors {
		col := s.Hex(hex)
		if !slices.Contains(colors, col) {
			colors = append(colors, col)
		}
	}
	// The same swatches as ArcMD's sidebar document icons, gently
	// harmonized with this space instead of repeating a single hue.
	for _, i := range []int{2, 10, 7, 4, 0, 8, 9, 6} {
		colors = append(colors, docPalette[i].MixOklab(base, .18))
	}
	return colors
}

func snapMapFraction(f, total float32) float32 {
	if total <= 0 {
		return f
	}
	for _, target := range []float32{.42, .50} {
		if math.Abs(float64((f-target)*total)) <= 5 {
			return target
		}
	}
	return f
}

// Use the document's normal surface and full width while the dock is closed.
func (a *App) documentMapWorkspace(d *document, width float32) {
	if !d.mapInitialized {
		d.mapInitialized = true
		if a.prefs.MindMapOpen && !(a.split != nil && len(a.split.panes) > 1) {
			d.mindMap = &editor.MindMap{}
		}
	}
	if d.mindMap == nil {
		if store, _, _, _ := a.owningDatabaseFor(d); store != nil {
			ui.Column().Key(d.viewKey()+":propswrap").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				a.pagePropertiesHeader(d)
				a.documentEditor(d, width, false)
			})
			return
		}
		a.documentEditor(d, width, false)
		return
	}
	if d.mapFraction == 0 {
		d.mapFraction = .42
	}
	if d.mapVFraction == 0 {
		d.mapVFraction = .44
	}
	host := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	size := host.Size()
	measured := func() float32 {
		if w := size.Get().Width; w > 0 {
			return w
		}
		return width
	}
	host.Children(func() {
		ui.DynamicOn(func() bool { return measured() < 580 }, func(vertical bool) {
			a.documentMapPanes(d, measured, vertical)
		})
	})
}
func (a *App) documentMapPanes(d *document, measured func() float32, vertical bool) {
	width := ui.Untrack(measured)
	onClose := func() { a.toggleDocumentMap(d) }
	closeTip := a.withKey(i18n.T("关闭思维导图"), "mindmap")
	setBoth := func(both bool) {
		a.prefs.MindMapBothSides = both
		a.savePrefs()
	}

	if vertical {
		opts := a.editorOptionsFor(width, false, d)
		colors := mapBranchPalette(d, opts.Theme.Dark)
		d.mindMap.SetActions(a.mindMapActions(d, opts, colors, a.prefs.MindMapBothSides))
		ws := ui.Column().Key("document-workspace").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip))
		fraction := ui.NewSignal(d.mapVFraction)
		ws.Children(func() {
			ui.Column().Key("document-body").Style(s.Height(func() s.Length { return s.Percent((1 - fraction.Get()) * 100) }), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
				a.pagePropertiesHeader(d)
				a.documentEditor(d, opts.Width, false)
			})
			divider := ui.Box().Key("map-divider").Style(s.Height(7), s.Width(s.Percent(100)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorResizeNS)).Focusable().Role(ui.RoleSplitter).
				Label(i18n.T("调整思维导图高度")).Tooltip(i18n.T("调整思维导图高度"))
			adjustV := func(dy float32) {
				denom := max(float32(200), ws.LayoutBounds().H)
				next := min(float32(.68), max(float32(.28), d.mapVFraction-dy/denom))
				d.mapVFraction = snapMapFraction(next, denom)
				fraction.Set(d.mapVFraction)
			}
			splitter(divider, true, adjustV, func() { d.mapVFraction = .44; fraction.Set(d.mapVFraction) })
			ui.Column().Key("map-bottom").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
				d.mindMap.View(d.ed, opts, width, colors, a.prefs.MindMapBothSides, setBoth, closeTip, onClose)
			})
		})
		return
	}

	fraction := ui.NewSignal(d.mapFraction)
	sideWidth := func() float32 {
		width := measured()
		maxSide := max(float32(240), width-300)
		minSide := min(maxSide, max(float32(240), width*.22))
		return min(maxSide, max(minSide, width*fraction.Get()))
	}
	side := ui.Untrack(sideWidth)
	opts := a.editorOptionsFor(width-side, false, d)
	colors := mapBranchPalette(d, opts.Theme.Dark)
	d.mindMap.SetActions(a.mindMapActions(d, opts, colors, a.prefs.MindMapBothSides))
	ui.Row().Key("document-workspace").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Key("document-body").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			a.pagePropertiesHeader(d)
			a.documentEditor(d, opts.Width, false)
		})
		divider := ui.Box().Key("map-divider").Style(s.Width(7), s.Height(s.Percent(100)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorResizeEW)).Focusable().Role(ui.RoleSplitter).
			Label(i18n.T("调整思维导图宽度")).Tooltip(i18n.T("调整思维导图宽度"))
		adjust := func(dx float32) {
			width := measured()
			next := min(float32(.76), max(float32(.22), d.mapFraction-dx/max(1, width)))
			d.mapFraction = snapMapFraction(next, width)
			fraction.Set(d.mapFraction)
		}
		splitter(divider, false, adjust, func() { d.mapFraction = .42; fraction.Set(d.mapFraction) })
		ui.Box().Style(s.Width(func() s.Length { return s.Px(max(1, sideWidth()-7)) }), s.Height(s.Fill)).Children(func() {
			d.mindMap.View(d.ed, opts, max(1, side-7), colors, a.prefs.MindMapBothSides, setBoth, closeTip, onClose)
		})
	})
}

func (a *App) mindMapActions(d *document, opts editor.Options, colors []s.Color, bothSides bool) editor.MapActions {
	return editor.MapActions{
		ExtractBranch: func(title, markdown string) (string, bool) {
			return a.extractMindMapBranch(d, title, markdown)
		},
		CopyPNG: func(branchID string) {
			a.copyMindMapPNG(d, opts, colors, bothSides, branchID)
		},
		ExportPNG: func(branchID string) {
			a.exportMindMapPNG(d, opts, colors, bothSides, branchID)
		},
		ExportSVG: func(branchID string) {
			a.exportMindMapSVG(d, opts, colors, bothSides, branchID)
		},
		Notify: func(msg string) {
			a.notify("%s", msg)
		},
	}
}

func (a *App) extractMindMapBranch(d *document, title, markdown string) (string, bool) {
	if d == nil || d.space == nil || d.loadErr != nil {
		return "", false
	}
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		a.notify("提取失败。%v", err)
		return "", false
	}
	dir := path.Dir(nameOnDisk)
	if dir == "." {
		dir = ""
	}
	stem := strings.TrimSpace(title)
	if stem == "" {
		stem = d.title()
	}
	body := strings.TrimRight(markdown, "\n") + "\n"
	rel, err := createNumbered(root, dir, stem, ".md", []byte(body))
	if err != nil {
		a.notify("提取失败。%v", err)
		return "", false
	}
	a.refreshTree()
	a.refreshSearch()
	a.notify("已提取为新文档 %s", rel)
	linkTarget := strings.TrimSuffix(path.Base(rel), ".md")
	return linkTarget, true
}

func (a *App) renderMindMapPNG(d *document, opts editor.Options, colors []s.Color, bothSides bool, branchID string) ([]byte, string, error) {
	var w, h float32
	var title string
	ui.Render(func() {
		w, h, title = d.mindMap.RenderExportView(d.ed, opts, colors, bothSides, branchID)
	}, 1, 1, 1)
	rw := max(1, min(4096, int(math.Ceil(float64(w)))))
	rh := max(1, min(4096, int(math.Ceil(float64(h)))))
	scale := float32(2)
	if rw > 2048 || rh > 2048 {
		scale = 1
	}
	img := ui.Render(func() {
		d.mindMap.RenderExportView(d.ed, opts, colors, bothSides, branchID)
	}, rw, rh, scale)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, title, err
	}
	return buf.Bytes(), title, nil
}

func (a *App) copyMindMapPNG(d *document, opts editor.Options, colors []s.Color, bothSides bool, branchID string) {
	if d == nil || d.mindMap == nil {
		return
	}
	data, _, err := a.renderMindMapPNG(d, opts, colors, bothSides, branchID)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	if err := mygo.Clipboard.WriteImage(data); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	a.notify("已复制导图图片")
}

func (a *App) exportMindMapPNG(d *document, opts editor.Options, colors []s.Color, bothSides bool, branchID string) {
	if d == nil || d.mindMap == nil {
		return
	}
	data, title, err := a.renderMindMapPNG(d, opts, colors, bothSides, branchID)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	a.writeMindMapExport(d, title, ".png", data)
}

func (a *App) exportMindMapSVG(d *document, opts editor.Options, colors []s.Color, bothSides bool, branchID string) {
	if d == nil || d.mindMap == nil {
		return
	}
	var svg, title string
	ui.Render(func() {
		svg, title = d.mindMap.ExportSVG(d.ed, opts, colors, bothSides, branchID)
	}, 1, 1, 1)
	a.writeMindMapExport(d, title, ".svg", []byte(svg))
}

func (a *App) writeMindMapExport(d *document, title, ext string, data []byte) {
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	dir := path.Dir(nameOnDisk)
	if dir == "." {
		dir = ""
	}
	stem := strings.TrimSpace(title)
	if stem == "" {
		stem = d.title()
	}
	rel, err := createNumbered(root, dir, stem, ext, data)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	a.notify("已导出 %s", rel)
	a.refreshTree()
	if a.win != nil {
		if full, err := vault.Resolve(root, rel); err == nil {
			mygo.Shell.ShowItemInFolder(full)
		}
	}
}
