package app

import (
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fontlib"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdf"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pdfExport struct {
	source                                      *document
	outputRoot, outputDir                       string
	title                                       string
	ed                                          *editor.Editor
	opts                                        editor.Options
	tops                                        []float32
	file                                        *os.File
	writer                                      *pdf.Writer
	page                                        int
	open, printing, busy, cancelled             bool
	fontsReady                                  bool
	fontFamily, latinFontFamily, codeFontFamily string
	bodyFamily, codeFamily                      string
	fontSize, lineHeight                        float32
}

func (a *App) exportPDF() { a.startPDF(false) }
func (a *App) printDoc()  { a.startPDF(true) }

func (a *App) startPDF(printing bool) {
	d := a.doc
	if d == nil || d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || a.pdfExport != nil {
		return
	}
	if d.isWhiteboard() {
		a.exportWhiteboardPDF(d, printing)
		return
	}
	d.ed.UnmarkText()
	d.ed.FlushNoteSection()
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.UnmarkText()
		d.sourcePreviewEd.FlushNoteSection()
	}
	d.flushSourcePreviewEdits(false)
	root, outDir, source, err := exportSourceDoc(d)
	if err != nil {
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	_, rel, err := fileLocation(source.space, source.rel)
	if err != nil {
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	full, err := vault.Resolve(root, rel)
	if err != nil {
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	dir := filepath.Dir(full)
	if printing {
		dir = filepath.Join(os.TempDir(), i18n.T("ArcMD 打印"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			a.notify("准备打印失败。%v", err)
			return
		}
	}
	file, err := os.CreateTemp(dir, ".arcmd-export-*.pdf")
	if err != nil {
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	w := pdf.NewWriter(file, d.title())
	editor.RegisterMathPDFFonts(w)
	a.pdfExport = &pdfExport{source: source, outputRoot: root, outputDir: outDir, title: d.title(),
		ed: editor.FromDocument(d.committedForRead()), file: file, writer: w,
		open: true, printing: printing, fontFamily: a.prefs.FontFamily, latinFontFamily: a.prefs.LatinFontFamily, codeFontFamily: a.prefs.CodeFontFamily,
		bodyFamily: a.prefs.BodyFamily(), codeFamily: a.prefs.CodeFamily(),
		fontSize: a.prefs.ReadingSize(), lineHeight: a.prefs.ReadingLine()}
	a.modelChanged()
}

func (a *App) cancelPDF() {
	defer a.modelChanged()
	job := a.pdfExport
	if job == nil {
		return
	}
	job.open, job.cancelled = false, true
	if !job.busy {
		a.discardPDF(job)
	}
}

func (a *App) discardPDF(job *pdfExport) {
	_ = job.file.Close()
	_ = os.Remove(job.file.Name())
	if a.pdfExport == job {
		a.pdfExport = nil
	}
}

func (a *App) pdfExportView() {
	c := ui.Current()
	ui.DynamicOn(func() *pdfExport {
		a.watchModel()
		if a.pdfExport != nil && a.pdfExport.open {
			return a.pdfExport
		}
		return nil
	}, func(job *pdfExport) {
		if job == nil {
			return
		}
		a.spaceModalWithDismiss("pdf-export", &job.open, a.cancelPDF, func(*ui.Theme) {
			ui.Column().Style(s.Width(300), s.Gap(12)).Children(func() {
				ui.Text(i18n.T("正在导出 PDF")).Style(s.FontSize(18), s.FontWeight(600))
				ui.Text(job.title).Style(s.SingleLine(true), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
				ui.DynamicOn(a.watchModel, func(uint64) {
					status := i18n.T("正在准备页面…")
					if job.tops != nil {
						status = fmt.Sprintf(i18n.T("已完成 %d / %d 页"), job.page, len(job.tops))
					}
					ui.Text(status).Label(i18n.T("导出进度"))
				})

				a.button("cancel-pdf", i18n.T("取消导出"), sbtnSecondary, false).OnClick(a.cancelPDF)
			})
		})

		ui.OnCleanup(c.After(time.Millisecond, func() { a.advancePDF(c, job) }))
	})
}

func (a *App) advancePDF(c *ui.Context, job *pdfExport) {
	if a.pdfExport != job || !job.open {
		return
	}
	defer a.modelChanged()
	if job.busy {
		return
	}
	if !job.fontsReady {
		job.busy = true
		assets := slices.Clone(a.fonts.assets)
		latin, body, code := job.latinFontFamily, job.fontFamily, job.codeFontFamily
		if latin == body {
			latin = ""
		}
		var families []string
		seen := map[string]struct{}{}
		for _, name := range []string{latin, body, code} {
			if name == "" {
				continue
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			imported := false
			for _, asset := range assets {
				for _, family := range asset.Families() {
					imported = imported || family == name
				}
			}
			if !imported {
				families = append(families, name)
			}
		}
		cacheDir := filepath.Join(a.cfg.ConfigDir, "font-cache")
		a.fontTask(func() func() {
			faces, err := fontlib.FindSystemFaces(families, cacheDir)
			return func() {
				job.busy, job.fontsReady = false, true
				if job.cancelled || a.pdfExport != job {
					a.discardPDF(job)
					return
				}
				if err != nil {
					a.notify("PDF 字体读取失败，将使用默认字体。%v", err)
				}
				for _, selected := range []struct {
					name string
					kind pdf.FontFamily
				}{{latin, pdf.FontBodyLatin}, {body, pdf.FontBody}, {code, pdf.FontCode}} {
					if selected.name == "" {
						continue
					}
					for _, asset := range assets {
						for _, face := range asset.Faces {
							if face.Family == selected.name {
								job.writer.RegisterFontFace(selected.kind, face.Bold, face.Italic, asset.Data, face.Index)
							}
						}
					}
					for _, face := range faces {
						if face.Family == selected.name {
							job.writer.RegisterFontFile(selected.kind, face.Bold, face.Italic, face.File, face.Index)
						}
					}
				}
				c.After(time.Millisecond, func() { a.advancePDF(c, job) })
			}
		})
		return
	}

	if job.tops == nil {
		job.opts = editor.Options{
			Width:           paperWidth,
			Theme:           documentTheme(false),
			Page:            pageStyle(false),
			FontSize:        job.fontSize,
			LineHeight:      job.lineHeight,
			FontFamily:      job.bodyFamily,
			CodeFontFamily:  job.codeFamily,
			PDFBodyFont:     job.latinFontFamily != "" || job.fontFamily != "",
			PDFCodeFont:     job.codeFontFamily != "",
			LoadImage:       func(url string) editor.ImageResource { return a.pdfImageResource(job.source, url) },
			LoadRawImage:    func(url string) image.Image { return a.pdfRawImage(job.source, url) },
			LoadNoteSection: func(ref string) (editor.NoteSection, error) { return a.loadNoteSectionForPDF(job.source, ref) },
			LoadWhiteboard:  func(url string) (*whiteboard.Scene, uint64, error) { return a.loadWhiteboardFor(job.source, url) },
			LoadPDF:         func(url string) (*pdfdoc.Document, uint64, error) { return a.loadPDFFor(job.source, url) },
			LoadBook:        func(url string) (*bookdoc.Document, uint64, error) { return a.loadBookFor(job.source, url) },
			LoadDatabase: func(target string) (*database.Store, dbview.Options, uint64, error) {
				return a.loadDatabaseFor(job.source, target)
			},
			DatabaseSnapshot: func(target, viewID string) string { return a.databaseSnapshotFor(job.source, target, viewID) },
		}
		ui.Render(func() { job.tops = job.ed.Paginate(job.opts, paperHeight-2*paperMargin) }, 1, 1, 1)
		job.writer.ReservePages(len(job.tops))
		job.writer.SetOutlines(job.ed.ExportOutlines(job.tops, paperHeight, paperMargin, pdf.A4Height))
		c.After(time.Millisecond, func() { a.advancePDF(c, job) })
		return
	}
	if job.page >= len(job.tops) {
		a.finishPDF(job)
		return
	}
	vp := job.buildVectorPage()
	// Vector drawing stays on the UI thread for font/layout reads; zlib
	// stream compression and disk IO run between frames.
	job.busy = true
	done := func(err error) {
		defer a.modelChanged()
		job.busy = false
		if job.cancelled {
			a.discardPDF(job)
			return
		}
		if err != nil {
			a.discardPDF(job)
			a.notify("导出 PDF 失败。%v", err)
			return
		}
		job.page++
		c.After(time.Millisecond, func() { a.advancePDF(c, job) })
	}
	if a.win == nil {
		done(job.writer.FinishVectorPage(vp))
	} else {
		go func() { err := job.writer.FinishVectorPage(vp); a.win.Update(func() { done(err) }) }()
	}
}

func (job *pdfExport) buildVectorPage() *pdf.VectorPage {
	top := job.tops[job.page]
	body := float32(paperHeight - 2*paperMargin)
	bottom := top + body
	if job.page+1 < len(job.tops) {
		bottom = job.tops[job.page+1]
	}
	vp := job.writer.NewVectorPage(pdf.A4Width, pdf.A4Height)
	job.ed.ExportVectorPage(vp, job.opts, top, bottom, job.page, len(job.tops), job.tops, paperWidth, paperHeight, paperMargin)
	return vp
}

func (a *App) finishPDF(job *pdfExport) {
	err := job.writer.Close()
	if err == nil {
		err = job.file.Sync()
	}
	if closeErr := job.file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		a.discardPDF(job)
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	if job.printing {
		a.pdfExport = nil
		if a.printFile != nil {
			a.printFile(job.file.Name())
		} else {
			err = mygo.Shell.OpenPath(job.file.Name())
		}
		if err != nil {
			_ = os.Remove(job.file.Name())
			a.notify("准备打印失败。%v", err)
		} else {
			a.notify("已在系统预览中打开，可从那里打印。")
		}
		return
	}
	var rel, full string
	stem := sanitizeName(job.title)
	for i := 1; i < 1000; i++ {
		name := stem
		if i > 1 {
			name = fmt.Sprintf("%s %d", stem, i)
		}
		rel = path.Join(job.outputDir, name+".pdf")
		full, err = vault.Resolve(job.outputRoot, rel)
		if err != nil {
			break
		}
		err = os.Link(job.file.Name(), full)
		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	a.discardPDF(job)
	if err != nil {
		a.notify("导出 PDF 失败。%v", err)
		return
	}
	a.notify("已导出 %s（%d 页）", rel, len(job.tops))
	if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && sp.Root != "" {
		if job.source.space.ID == sp.ID || isInsideDir(sp.Root, full) {
			a.refreshTree()
		}
	}
	if a.win != nil {
		mygo.Shell.ShowItemInFolder(full)
	}
}

func (a *App) pdfImageResource(d *document, url string) editor.ImageResource {
	if isRemoteImageURL(url) {
		if cachePath := a.remoteImageCachePath(url); cachePath != "" {
			if info, err := os.Stat(cachePath); err == nil && info.Mode().IsRegular() {
				res := decodeLocalImageSync(cachePath)
				res.Local = false
				return res
			}
		}
		return editor.ImageResource{Problem: editor.ImageRemote}
	}
	return d.imageResource(url)
}

func (a *App) pdfRawImage(d *document, url string) image.Image {
	if isRemoteImageURL(url) {
		if cachePath := a.remoteImageCachePath(url); cachePath != "" {
			return decodeRawImageFile(cachePath)
		}
		return nil
	}
	return d.rawImage(url)
}

func isInsideDir(root, full string) bool {
	if r, err := filepath.Rel(root, full); err == nil && filepath.IsLocal(r) {
		return true
	}
	rRoot, err1 := filepath.EvalSymlinks(root)
	rFull, err2 := filepath.EvalSymlinks(full)
	if err1 == nil && err2 == nil {
		if r, err := filepath.Rel(rRoot, rFull); err == nil && filepath.IsLocal(r) {
			return true
		}
	}
	return false
}
