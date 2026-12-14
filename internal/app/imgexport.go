package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"maps"
	"math"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	longImgAuto  = ""
	longImgLight = "light"
	longImgDark  = "dark"

	longImgPNG  = "png"
	longImgJPEG = "jpeg"

	longImgWidthCompact  = 480
	longImgWidthStandard = 820
	longImgWidthWide     = 1080

	longImgJPEGQuality = 92
	defaultExportBandH = 1024
)

type imgExport struct {
	open    bool
	running bool
	busy    bool

	doc             *document
	source          *document
	root            string
	dir             string
	title           string
	hideFrontmatter bool

	appearance string  // "", "light", "dark"
	format     string  // "png", "jpeg"
	widthDIP   int     // 480, 820, 1080
	scale      float32 // 2 or 1

	dark         bool
	ed           *editor.Editor
	plan         *editor.LongImagePlan
	alignedBandH int
	partIdx      int
	bandIdx      int
	doneBands    int
	partImg      *image.RGBA
	cancelled    bool

	writtenRels  []string
	writtenFulls []string
}

func (a *App) paperDarkForDoc(d *document) bool {
	if a.docTheme != nil {
		return a.paperDark
	}
	if d != nil && d.space != nil {
		return space.ThemeOf(d.space).Look(false).Dark
	}
	return a.paperDark
}

func exportSourceDoc(d *document) (root, dir string, source *document, err error) {
	if d == nil || d.space == nil {
		return "", "", nil, errors.New("no open document")
	}
	root, nameOnDisk, err := fileLocation(d.space, d.rel)
	if err != nil {
		return "", "", nil, err
	}
	dir = path.Dir(nameOnDisk)
	if dir == "." {
		dir = ""
	}
	spCopy := &space.Space{
		ID:              d.space.ID,
		Root:            root,
		AttachmentsDir:  d.space.AttachmentsDir,
		PerDocAssets:    d.space.PerDocAssets,
		DocSubdirAssets: d.space.DocSubdirAssets,
		AssetsDirName:   d.space.AssetsDirName,
	}
	relCopy := nameOnDisk
	if d.space.IsExternal() {
		spCopy = &space.Space{
			ID:            d.space.ID,
			Root:          d.space.Root,
			ExternalFiles: maps.Clone(d.space.ExternalFiles),
		}
		relCopy = d.rel
	}
	return root, dir, &document{space: spCopy, rel: relCopy}, nil
}

func (a *App) writeClipboardImage(data []byte) error {
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return err
	}
	if a.writeImageClip != nil {
		return a.writeImageClip(data)
	}
	if a.win == nil {
		a.services.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
		return nil
	}
	return mygo.Clipboard.WriteImage(data)
}

func alignedLongImageBandH(bandHeight int, scale float32) int {
	if bandHeight <= 0 {
		bandHeight = defaultExportBandH
	}
	for step := 0; step < 64; step++ {
		cand := bandHeight + step
		px := float64(float32(cand) * scale)
		if math.Abs(px-math.Round(px)) < 1e-4 {
			return cand
		}
	}
	return bandHeight
}

func (a *App) exportBookExternalImage(d *document, bookURL, imgSrc string) editor.ImageResource {
	if isRemoteImageURL(imgSrc) {
		return a.pdfImageResource(d, imgSrc)
	}
	if d == nil || d.space == nil {
		return editor.ImageResource{Problem: editor.ImageInvalid}
	}
	cleanBook, _, _ := editor.ParseBookURLRef(bookURL)
	bookFull, err := resolveSpaceImage(d.space, d.rel, cleanBook)
	if err != nil {
		return editor.ImageResource{Problem: editor.ImageInvalid}
	}
	decoded, err := neturl.PathUnescape(strings.TrimSpace(imgSrc))
	if err != nil || decoded == "" || strings.ContainsAny(decoded, ":\\\x00") || path.IsAbs(decoded) || filepath.IsAbs(decoded) {
		return editor.ImageResource{Problem: editor.ImageInvalid}
	}
	imgFull := filepath.Join(filepath.Dir(bookFull), filepath.FromSlash(decoded))
	return d.imageResourceFrom(imgFull, cleanBook+"|"+imgSrc, nil)
}

func (a *App) longImageEditorOptions(source *document, title string, hideFM bool, widthDIP int, dark bool) editor.Options {
	th := documentTheme(dark)
	pg := pageStyle(dark)
	return editor.Options{
		Width:           float32(widthDIP),
		FontSize:        a.prefs.ReadingSize(),
		LineHeight:      a.prefs.ReadingLine(),
		FontFamily:      a.prefs.BodyFamily(),
		CodeFontFamily:  a.prefs.CodeFamily(),
		FontRevision:    a.fonts.revision,
		DocTitle:        title,
		HideFrontmatter: hideFM,
		CodeNoWrap:      a.prefs.CodeNoWrap,
		Theme:           th,
		Page:            pg,
		LoadImage:       func(url string) editor.ImageResource { return a.pdfImageResource(source, url) },
		LoadRawImage:    func(url string) image.Image { return a.pdfRawImage(source, url) },
		LoadNoteSection: func(ref string) (editor.NoteSection, error) { return a.loadNoteSectionForPDF(source, ref) },
		LoadWhiteboard:  func(url string) (*whiteboard.Scene, uint64, error) { return a.loadWhiteboardFor(source, url) },
		LoadPDF:         func(url string) (*pdfdoc.Document, uint64, error) { return a.loadPDFFor(source, url) },
		LoadBook:        func(url string) (*bookdoc.Document, uint64, error) { return a.loadBookFor(source, url) },
		LoadBookExternalImg: func(bookURL, imgSrc string) editor.ImageResource {
			return a.exportBookExternalImage(source, bookURL, imgSrc)
		},
		LoadDatabase: func(target string) (*database.Store, dbview.Options, uint64, error) {
			return a.loadDatabaseFor(source, target)
		},
		DatabaseSnapshot: func(target, viewID string) string { return a.databaseSnapshotFor(source, target, viewID) },
	}
}

func canExportMarkdownDoc(d *document) bool {
	return d != nil && d.loadErr == nil && !d.isWhiteboard() && !d.isPDF() && !d.isBook() && !d.isMDZ() && !d.isDatabase()
}

// openLongImageExport opens the quiet Arc/Zen modal for exporting the open
// Markdown document as a high-resolution long image (PNG or JPEG).
func (a *App) openLongImageExport() {
	d := a.doc
	if !canExportMarkdownDoc(d) {
		return
	}
	if a.imgExport != nil && a.imgExport.running {
		return
	}
	a.imgExport = &imgExport{
		open:       true,
		doc:        d,
		title:      d.title(),
		appearance: longImgAuto,
		format:     longImgPNG,
		widthDIP:   longImgWidthStandard,
		scale:      2,
	}
	a.modelChanged()
}

// copyLongImage renders the open Markdown document as a 2x long PNG image using
// its current paper appearance and copies it directly to the clipboard.
func (a *App) copyLongImage() {
	d := a.doc
	if !canExportMarkdownDoc(d) {
		return
	}
	a.copyLongImageWith(d, a.paperDarkForDoc(d), longImgWidthStandard, 2)
}

func (a *App) resolveLongImageDark(d *document, appearance string) bool {
	switch appearance {
	case longImgLight:
		return false
	case longImgDark:
		return true
	default:
		return a.paperDarkForDoc(d)
	}
}

func (a *App) copyLongImageWith(d *document, dark bool, widthDIP int, scale float32) {
	if !canExportMarkdownDoc(d) {
		return
	}
	d.ed.UnmarkText()
	d.ed.FlushNoteSection()
	doc := a.documentForExport(d)
	_, _, source, err := exportSourceDoc(d)
	if err != nil {
		source = d
	}
	store, _, _, _ := a.owningDatabaseFor(d)
	eo := a.longImageEditorOptions(source, d.title(), store != nil, widthDIP, dark)
	ed := editor.FromDocument(doc)
	plan := editor.PlanLongImage(ed, editor.LongImageOptions{
		Editor:     eo,
		Scale:      scale,
		BandHeight: a.longImageBandHeight,
		MaxPartPx:  a.longImageMaxPartPx,
	})
	if len(plan.Parts) == 0 {
		a.notify("复制图片失败。%v", errors.New("empty image plan"))
		return
	}
	rgba := plan.RenderPart(0)
	if rgba == nil {
		a.notify("复制图片失败。%v", errors.New("render returned nil image"))
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	if err := a.writeClipboardImage(buf.Bytes()); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	a.notify("已复制长图片")
}

func (a *App) startLongImageRender(job *imgExport) {
	defer a.modelChanged()
	d := job.doc
	if !canExportMarkdownDoc(d) {
		d = a.doc
	}
	if !canExportMarkdownDoc(d) {
		a.imgExport = nil
		return
	}
	d.ed.UnmarkText()
	d.ed.FlushNoteSection()
	doc := a.documentForExport(d)
	root, dir, source, err := exportSourceDoc(d)
	if err != nil {
		a.imgExport = nil
		a.notify("导出失败。%v", err)
		return
	}
	store, _, _, _ := a.owningDatabaseFor(d)
	job.doc = d
	job.source = source
	job.root = root
	job.dir = dir
	job.title = d.title()
	job.hideFrontmatter = store != nil
	job.dark = a.resolveLongImageDark(d, job.appearance)
	job.ed = editor.FromDocument(doc)
	job.plan = nil
	job.partIdx = 0
	job.bandIdx = 0
	job.doneBands = 0
	job.partImg = nil
	job.writtenRels = nil
	job.writtenFulls = nil
	job.cancelled = false
	job.running = true
}

func (a *App) cancelLongImage() {
	defer a.modelChanged()
	job := a.imgExport
	if job == nil {
		return
	}
	job.open = false
	job.cancelled = true
	job.partImg = nil
	if !job.busy {
		a.cleanupCancelledLongImage(job)
	}
}

func (a *App) cleanupCancelledLongImage(job *imgExport) {
	for _, full := range job.writtenFulls {
		_ = removeCreatedExportFile(full)
	}
	job.writtenFulls = nil
	job.writtenRels = nil
	if a.imgExport == job {
		a.imgExport = nil
	}
}

func (a *App) finishLongImage(job *imgExport) {
	if a.imgExport == job {
		a.imgExport = nil
	}
	if len(job.writtenRels) == 0 {
		return
	}
	if len(job.writtenRels) == 1 {
		a.notify("已导出 %s", job.writtenRels[0])
	} else {
		a.notify("已导出 %s 等 %d 张图片", job.writtenRels[0], len(job.writtenRels))
	}
	if len(job.writtenFulls) > 0 {
		firstFull := job.writtenFulls[0]
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && sp.Root != "" {
			if job.source.space.ID == sp.ID || isInsideDir(sp.Root, firstFull) {
				a.refreshTree()
			}
		}
		a.revealExportedFile(firstFull)
	}
}

func (a *App) revealExportedFile(full string) {
	if full == "" {
		return
	}
	if a.revealFile != nil {
		a.revealFile(full)
	} else if a.win != nil {
		mygo.Shell.ShowItemInFolder(full)
	}
}

func (a *App) imageExportView() {
	c := ui.Current()
	ui.DynamicOn(func() *imgExport {
		a.watchModel()
		if j := a.imgExport; j != nil && !j.running && j.open {
			return j
		}
		return nil
	}, func(job *imgExport) {
		if job != nil {
			a.longImageOptionsModal(job)
		}
	})
	ui.DynamicOn(func() *imgExport {
		a.watchModel()
		if a.imgExport != nil && a.imgExport.open && a.imgExport.running {
			return a.imgExport
		}
		return nil
	}, func(job *imgExport) {
		if job == nil {
			return
		}
		a.spaceModalWithDismiss("img-export-progress", &job.open, a.cancelLongImage, func(t *ui.Theme) {
			ui.Column().Key("img-export-progress-body").Style(s.Width(320), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32)).Style(s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(t.Accent.Alpha(0.14))).Children(func() {
						ui.Icon(iconImage).Style(s.FontSize(16), s.TextColor(t.Accent))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(i18n.T("正在导出长图片")).Style(s.FontSize(17), s.FontWeight(600))
						ui.Text(docName(job.title)).Style(s.FontSize(12.5), s.SingleLine(true), s.MinWidth(0), s.TextColor(t.TextMuted))
					})
				})
				ui.DynamicOn(a.watchModel, func(uint64) {
					status := i18n.T("正在准备页面…")
					if job.plan != nil {
						status = fmt.Sprintf(i18n.T("已完成 %d / %d 段"), job.doneBands, max(1, job.plan.TotalBands))
					}
					ui.Text(status).Style(s.FontSize(13))
					if job.plan != nil && len(job.plan.Parts) > 1 {
						curPart := min(job.partIdx+1, len(job.plan.Parts))
						ui.Textf(i18n.T("第 %d / %d 张图片"), curPart, len(job.plan.Parts)).
							Style(s.FontSize(12), s.TextColor(t.TextMuted))
					}

				})
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					a.button("cancel-img-export", i18n.T("取消导出"), sbtnSecondary, false).OnClick(a.cancelLongImage)
				})
			})
		})

		ui.OnCleanup(c.After(time.Millisecond, func() { a.advanceLongImage(c, job) }))
	})
}

func (a *App) advanceLongImage(c *ui.Context, job *imgExport) {
	if a.imgExport != job || !job.open {
		return
	}
	defer a.modelChanged()
	if job.busy {
		return
	}

	if job.plan == nil {
		eo := a.longImageEditorOptions(job.source, job.title, job.hideFrontmatter, job.widthDIP, job.dark)
		job.plan = editor.PlanLongImage(job.ed, editor.LongImageOptions{
			Editor:     eo,
			Scale:      job.scale,
			BandHeight: a.longImageBandHeight,
			MaxPartPx:  a.longImageMaxPartPx,
		})
		job.alignedBandH = alignedLongImageBandH(a.longImageBandHeight, job.plan.Scale)
		c.After(time.Millisecond, func() { a.advanceLongImage(c, job) })
		return
	}

	if job.partIdx >= len(job.plan.Parts) {
		a.finishLongImage(job)
		return
	}

	part := job.plan.Parts[job.partIdx]
	bandImg := job.plan.RenderBand(job.partIdx, job.bandIdx)
	if part.BandCount <= 1 {
		job.partImg = bandImg
	} else {
		if job.partImg == nil {
			job.partImg = image.NewRGBA(image.Rect(0, 0, part.WidthPx, part.HeightPx))
		}
		if bandImg != nil {
			yPx := int(math.Round(float64(float32(job.bandIdx*job.alignedBandH) * job.plan.Scale)))
			b := bandImg.Bounds()
			bw := min(part.WidthPx, b.Dx())
			bh := min(part.HeightPx-yPx, b.Dy())
			rowBytes := bw * 4
			for ry := 0; ry < bh; ry++ {
				srcOff := (b.Min.Y+ry)*bandImg.Stride + b.Min.X*4
				dstOff := (yPx + ry) * job.partImg.Stride
				copy(job.partImg.Pix[dstOff:dstOff+rowBytes], bandImg.Pix[srcOff:srcOff+rowBytes])
			}
		}
	}

	job.bandIdx++
	job.doneBands++
	if job.bandIdx < part.BandCount {
		c.After(time.Millisecond, func() { a.advanceLongImage(c, job) })
		return
	}

	completedImg := job.partImg
	job.partImg = nil
	partIndex := job.partIdx
	totalParts := len(job.plan.Parts)
	format := job.format
	rootDir := job.root
	subDir := job.dir
	docTitle := job.title

	encodeAndPublish := func() (string, string, error) {
		if completedImg == nil {
			return "", "", errors.New("empty rendered image")
		}
		var buf bytes.Buffer
		ext := ".png"
		if format == longImgJPEG {
			ext = ".jpg"
			if err := jpeg.Encode(&buf, completedImg, &jpeg.Options{Quality: longImgJPEGQuality}); err != nil {
				return "", "", err
			}
		} else {
			if err := png.Encode(&buf, completedImg); err != nil {
				return "", "", err
			}
		}
		stem := docTitle
		if totalParts > 1 {
			stem = fmt.Sprintf("%s - %d", sanitizeName(docTitle), partIndex+1)
		}
		rel, err := createNumbered(rootDir, subDir, stem, ext, buf.Bytes())
		if err != nil {
			return "", "", err
		}
		full, err := vault.Resolve(rootDir, rel)
		if err != nil {
			return rel, "", nil
		}
		return rel, full, nil
	}

	job.busy = true
	done := func(rel, full string, err error) {
		defer a.modelChanged()
		job.busy = false
		if job.cancelled {
			if full != "" {
				_ = removeCreatedExportFile(full)
			}
			a.cleanupCancelledLongImage(job)
			return
		}
		if err != nil {
			a.cleanupCancelledLongImage(job)
			a.notify("导出失败。%v", err)
			return
		}
		job.writtenRels = append(job.writtenRels, rel)
		if full != "" {
			job.writtenFulls = append(job.writtenFulls, full)
		}
		job.partIdx++
		job.bandIdx = 0
		if job.partIdx >= totalParts {
			a.finishLongImage(job)
		} else {
			c.After(time.Millisecond, func() { a.advanceLongImage(c, job) })
		}
	}

	if a.win == nil {
		rel, full, err := encodeAndPublish()
		done(rel, full, err)
	} else {
		win := a.win
		go func() {
			rel, full, err := encodeAndPublish()
			win.Update(func() { done(rel, full, err) })
		}()
	}
}

func (a *App) longImageOptionsModal(job *imgExport) {
	a.spaceModalWithDismiss("img-export", &job.open, a.cancelLongImage, func(t *ui.Theme) {
		ui.Column().Key("img-export-body").Style(s.Width(404), s.Gap(14)).Children(func() {
			// Header
			ui.Row().Style(s.Gap(11), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(36), s.Height(36)).Style(s.NoShrink(true), s.Radius(9.5), s.Align(s.Center), s.Justify(s.Center), s.Background(t.Accent.Alpha(0.14))).Children(func() {
					ui.Icon(iconImage).Style(s.FontSize(18), s.TextColor(t.Accent))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(i18n.T("导出长图片")).Style(s.FontSize(17), s.FontWeight(600))
					ui.Text(docName(job.title)).Style(s.FontSize(12.5), s.SingleLine(true), s.MinWidth(0), s.TextColor(t.TextMuted))
				})
			})

			ui.Box().Style(s.Height(1), s.Background(separator(t)))

			// 1. Appearance
			longImageOptionGroup(t, "img-opt-appearance", i18n.T("纸面外观"), []longImgChoice[string]{
				{key: "auto", label: i18n.T("跟随当前"), value: longImgAuto},
				{key: "light", label: i18n.T("浅色"), value: longImgLight},
				{key: "dark", label: i18n.T("深色"), value: longImgDark},
			}, &job.appearance)

			// 2. Format
			longImageOptionGroup(t, "img-opt-format", i18n.T("图片格式"), []longImgChoice[string]{
				{key: "png", label: "PNG", value: longImgPNG},
				{key: "jpeg", label: "JPEG", value: longImgJPEG},
			}, &job.format)

			// 3. Page Width
			longImageOptionGroup(t, "img-opt-width", i18n.T("页面宽度"), []longImgChoice[int]{
				{key: "compact", label: i18n.T("紧凑"), value: longImgWidthCompact},
				{key: "standard", label: i18n.T("标准"), value: longImgWidthStandard},
				{key: "wide", label: i18n.T("宽幅"), value: longImgWidthWide},
			}, &job.widthDIP)

			// 4. Scale
			longImageOptionGroup(t, "img-opt-scale", i18n.T("清晰度"), []longImgChoice[float32]{
				{key: "2x", label: i18n.T("高清 2×"), value: 2},
				{key: "1x", label: i18n.T("标准 1×"), value: 1},
			}, &job.scale)

			ui.Box().Style(s.Height(1), s.Background(separator(t)))

			// Footer actions
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				a.button("img-export-copy", i18n.T("复制到剪贴板"), sbtnSecondary, false).OnClick(func() {
					d := job.doc
					if !canExportMarkdownDoc(d) {
						d = a.doc
					}
					dark := a.resolveLongImageDark(d, job.appearance)
					widthDIP := job.widthDIP
					scale := job.scale
					job.open = false
					a.imgExport = nil
					a.copyLongImageWith(d, dark, widthDIP, scale)
					a.modelChanged()
				})
				ui.Spacer()
				a.button("img-export-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
					a.cancelLongImage()
				})
				a.button("img-export-submit", i18n.T("导出图片"), sbtnPrimary, false).OnClick(func() {
					a.startLongImageRender(job)
				})
			})
		})
	})

}

type longImgChoice[T comparable] struct {
	key   string
	label string
	value T
}

func longImageOptionGroup[T comparable](t *ui.Theme, groupKey, title string, choices []longImgChoice[T], current *T) {
	ui.Column().Key(groupKey).Style(s.Gap(6)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(t.TextMuted))
		ui.Row().Key(groupKey+":track").Style(s.Height(32), s.Padding(3), s.Gap(3), s.Radius(8.5), s.Background(librarySearch(t)), s.BorderWidth(1), s.BorderColor(t.Border), s.Align(s.Stretch)).
			Role(ui.RoleRadioGroup).Label(title).Children(func() {
			selectedValue := ui.NewSignal(*current)
			for _, ch := range choices {
				val := ch.value
				ui.DynamicOn(func() bool { return selectedValue.Get() == val }, func(selected bool) {
					seg := ui.Box().Key(groupKey+":"+ch.key).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Focusable().Role(ui.RoleRadio).Checked(selected).Label(ch.label)
					txtCol := t.TextMuted
					switch {
					case selected:
						seg.Style(s.Background(glass(t))).Style(s.BorderWidth(1), s.BorderColor(t.Border)).Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: cardShadow(t)}))
						txtCol = t.Text
					default:
						seg.Style(s.Hover(s.Background(hoverFill(t))))
					}
					seg.Children(func() {
						lbl := ui.Text(ch.label).Style(s.FontSize(12.5), s.TextColor(txtCol), s.SingleLine(true))
						if selected {
							lbl.Style(s.FontWeight(s.Weight(600)))
						} else {
							lbl.Style(s.FontWeight(s.Weight(500)))
						}
					})
					seg.OnClick(func() {
						*current = val
						selectedValue.Set(val)
					})
				})
			}
		})
	})
}

func removeCreatedExportFile(full string) error {
	if full == "" {
		return nil
	}
	return os.Remove(full)
}

// exportWhiteboardPNG renders the open Excalidraw whiteboard as a 2x light PNG
// image beside its .excalidraw.svg file without overwriting existing files.
func (a *App) exportWhiteboardPNG(d *document) {
	if d == nil || !d.isWhiteboard() || d.loadErr != nil {
		return
	}
	data, _, _, err := editor.RenderWhiteboardPNG(d.board.SceneSnapshot(), 0, documentTheme(false), pageStyle(false), 2)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	root, dir, source, err := exportSourceDoc(d)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	rel, err := createNumbered(root, dir, d.title(), ".png", data)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	a.notify("已导出 %s", rel)
	if full, rErr := vault.Resolve(root, rel); rErr == nil {
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && sp.Root != "" {
			if source.space.ID == sp.ID || isInsideDir(sp.Root, full) {
				a.refreshTree()
			}
		}
		a.revealExportedFile(full)
	}
}

// copyWhiteboardPNG renders the open Excalidraw whiteboard as a 2x light PNG
// image and copies it to the clipboard.
func (a *App) copyWhiteboardPNG(d *document) {
	if d == nil || !d.isWhiteboard() || d.loadErr != nil {
		return
	}
	data, _, _, err := editor.RenderWhiteboardPNG(d.board.SceneSnapshot(), 0, documentTheme(false), pageStyle(false), 2)
	if err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	if err := a.writeClipboardImage(data); err != nil {
		a.notify("复制图片失败。%v", err)
		return
	}
	a.notify("已复制白板图片")
}
