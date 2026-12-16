package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/docx"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/tex"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

const (
	docxDiagramWidthDIP = float32(680)
	docxCoverWidthDIP   = float32(760)
	docxCoverHeightDIP  = float32(180)
	docxMathMaxWidthDIP = float32(600)
	docxRenderScale     = float32(2)
)

type docxTaskKind uint8

const (
	docxTaskCover docxTaskKind = iota + 1
	docxTaskMermaid
	docxTaskWhiteboardInline
	docxTaskWhiteboardURL
	docxTaskPDFPreview
	docxTaskImage
	docxTaskMathDisplay
	docxTaskMathInline
)

type docxRenderTask struct {
	kind   docxTaskKind
	key    string
	coverY float64
	source *document
}

type preloadedNoteSection struct {
	doc   *model.Document
	title string
	err   error
}

type preloadedPDFPreview struct {
	media *docx.RenderedMedia
	label string
	err   error
}

type preloadedMediaResult struct {
	media *docx.RenderedMedia
	err   error
}

type docxExport struct {
	open      bool
	planned   bool
	busy      bool
	cancelled atomic.Bool

	source                                      *document
	root                                        string
	dir                                         string
	title                                       string
	now                                         time.Time
	doc                                         *model.Document
	theme                                       *ui.Theme
	page                                        editor.Page
	palette                                     docx.Palette
	fontFamily, latinFontFamily, codeFontFamily string

	tasks   []docxRenderTask
	taskIdx int

	coverMedia        preloadedMediaResult
	mermaids          map[string]preloadedMediaResult
	whiteboardsInline map[string]preloadedMediaResult
	whiteboardsURL    map[string]preloadedMediaResult
	pdfPreviews       map[string]preloadedPDFPreview
	images            map[string]preloadedMediaResult
	mathDisplay       map[string]preloadedMediaResult
	mathInline        map[string]preloadedMediaResult
	noteSections      map[string]preloadedNoteSection
}

func colorToDOCXRGB(c, paper style.Color) [3]uint8 {
	if c.A < 255 {
		c = c.Over(paper)
	}
	s := c.SRGB()
	return [3]uint8{s.R, s.G, s.B}
}

func docxLightPalette() docx.Palette {
	th := documentTheme(false)
	pg := pageStyle(false)
	paper := th.Background
	if paper.A < 255 {
		paper = style.RGB(255, 255, 255)
	}

	textColors := make(map[string][3]uint8, len(pg.TextColors))
	for k, v := range pg.TextColors {
		textColors[k] = colorToDOCXRGB(v, paper)
	}
	highlights := make(map[string][3]uint8, len(pg.Highlights))
	for k, v := range pg.Highlights {
		highlights[k] = colorToDOCXRGB(v, paper)
	}
	cellFills := make(map[string][3]uint8, len(pg.CellFills))
	for k, v := range pg.CellFills {
		cellFills[k] = colorToDOCXRGB(v, paper)
	}
	calloutFills := make(map[string][3]uint8, len(pg.Callouts))
	calloutBars := make(map[string][3]uint8, len(pg.Callouts))
	for k, co := range pg.Callouts {
		calloutFills[k] = colorToDOCXRGB(co.Fill, paper)
		calloutBars[k] = colorToDOCXRGB(co.Icon, paper)
	}

	return docx.Palette{
		Dark:         false,
		Text:         colorToDOCXRGB(th.Text, paper),
		TextMuted:    colorToDOCXRGB(th.TextMuted, paper),
		Accent:       colorToDOCXRGB(th.Accent, paper),
		Border:       colorToDOCXRGB(th.Border, paper),
		CodeFill:     colorToDOCXRGB(pg.CodeFill, paper),
		CodeHeader:   colorToDOCXRGB(pg.CodeCard.HeaderFill, paper),
		CodeBorder:   colorToDOCXRGB(pg.CodeBorder, paper),
		TableHeader:  colorToDOCXRGB(pg.TableHeader, paper),
		QuoteBar:     colorToDOCXRGB(pg.QuoteBar, paper),
		TextColors:   textColors,
		Highlights:   highlights,
		CellFills:    cellFills,
		CalloutFills: calloutFills,
		CalloutBars:  calloutBars,
		CalloutIcons: map[string]string{
			"":       "ℹ️",
			"green":  "💡",
			"purple": "📌",
			"yellow": "⚠️",
			"red":    "🛑",
		},
	}
}

// exportDOCX starts a frame-driven, cancellable Word (.docx) export of the
// open Markdown document.
func (a *App) exportDOCX() {
	d := a.doc
	if !canExportMarkdownDoc(d) || a.docxExport != nil {
		return
	}
	d.ed.UnmarkText()
	d.ed.FlushNoteSection()
	doc := a.documentForExport(d)
	if doc == nil {
		doc = model.New()
	} else {
		doc = doc.Clone()
	}
	root, dir, source, err := exportSourceDoc(d)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	now := a.now
	if now.IsZero() {
		now = time.Now()
	}
	a.docxExport = &docxExport{
		open: true,

		source:            source,
		root:              root,
		dir:               dir,
		title:             d.title(),
		now:               now,
		doc:               doc,
		theme:             documentTheme(false),
		page:              pageStyle(false),
		palette:           docxLightPalette(),
		fontFamily:        a.prefs.FontFamily,
		latinFontFamily:   a.prefs.LatinFontFamily,
		codeFontFamily:    a.prefs.CodeFontFamily,
		mermaids:          make(map[string]preloadedMediaResult),
		whiteboardsInline: make(map[string]preloadedMediaResult),
		whiteboardsURL:    make(map[string]preloadedMediaResult),
		pdfPreviews:       make(map[string]preloadedPDFPreview),
		images:            make(map[string]preloadedMediaResult),
		mathDisplay:       make(map[string]preloadedMediaResult),
		mathInline:        make(map[string]preloadedMediaResult),
		noteSections:      make(map[string]preloadedNoteSection),
	}
	a.modelChanged()
}

func (a *App) cancelDOCX() {
	defer a.modelChanged()
	job := a.docxExport
	if job == nil {
		return
	}
	job.open = false
	job.cancelled.Store(true)
	if !job.busy && a.docxExport == job {
		a.docxExport = nil
	}
}

func (a *App) docxExportView() {
	c := ui.Current()
	ui.DynamicOn(func() *docxExport {
		a.watchModel()
		if a.docxExport != nil && a.docxExport.open {
			return a.docxExport
		}
		return nil
	}, func(job *docxExport) {
		if job == nil {
			return
		}
		a.spaceModalWithDismiss("docx-export", &job.open, a.cancelDOCX, func(t *ui.Theme) {
			ui.Column().Key("docx-export-body").Style(style.Width(320), style.Gap(12)).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(32), style.Height(32)).Style(style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(t.Accent.Alpha(0.14))).Children(func() {
						ui.Icon(iconFileType).Style(style.FontSize(16), style.TextColor(t.Accent))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(i18n.T("正在导出 Word 文档")).Style(style.FontSize(17), style.FontWeight(600))
						ui.Text(docName(job.title)).Style(style.FontSize(12.5), style.SingleLine(true), style.MinWidth(0), style.TextColor(t.TextMuted))
					})
				})
				ui.DynamicOn(a.watchModel, func(uint64) {
					status := i18n.T("正在准备文档内容…")
					switch {
					case job.busy:
						status = i18n.T("正在生成 .docx 文件…")
					case job.planned && len(job.tasks) > 0:
						status = fmt.Sprintf(i18n.T("正在渲染图表与媒体 (%d / %d)…"), job.taskIdx, len(job.tasks))
					}
					ui.Text(status).Style(style.FontSize(13))
				})

				ui.Row().Style(style.Justify(style.End)).Children(func() {
					a.button("cancel-docx", i18n.T("取消导出"), sbtnSecondary, false).OnClick(a.cancelDOCX)
				})
			})
		})

		ui.OnCleanup(c.After(time.Millisecond, func() { a.advanceDOCX(c, job) }))
	})
}

func (a *App) advanceDOCX(c *ui.Context, job *docxExport) {
	if a.docxExport != job || !job.open {
		return
	}
	defer a.modelChanged()
	if job.busy {
		return
	}

	if !job.planned {
		a.planDOCXTasks(job)
		job.planned = true
		c.After(time.Millisecond, func() { a.advanceDOCX(c, job) })
		return
	}

	if job.taskIdx < len(job.tasks) {
		a.runDOCXTask(job, job.tasks[job.taskIdx])
		job.taskIdx++
		c.After(time.Millisecond, func() { a.advanceDOCX(c, job) })
		return
	}

	opts := job.buildDOCXOptions()
	rootDir := job.root
	subDir := job.dir
	docTitle := job.title
	docClone := job.doc

	work := func() (string, string, error) {
		data, err := docx.Export(docClone, opts)
		if err != nil {
			return "", "", err
		}
		if job.cancelled.Load() {
			return "", "", docx.ErrCancelled
		}
		rel, err := createNumbered(rootDir, subDir, docTitle, ".docx", data)
		if err != nil {
			return "", "", err
		}
		full, _ := vault.Resolve(rootDir, rel)
		if job.cancelled.Load() {
			if full != "" {
				_ = os.Remove(full)
			}
			return "", "", docx.ErrCancelled
		}
		return rel, full, nil
	}

	job.busy = true
	done := func(rel, full string, err error) {
		defer a.modelChanged()
		job.busy = false
		if a.docxExport == job {
			a.docxExport = nil
		}
		if job.cancelled.Load() || errors.Is(err, docx.ErrCancelled) {
			if full != "" {
				_ = os.Remove(full)
			}
			return
		}
		if err != nil {
			a.notify("导出失败。%v", err)
			return
		}
		a.notify("已导出 %s", rel)
		if full != "" {
			if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && sp.Root != "" {
				if job.source.space.ID == sp.ID || isInsideDir(sp.Root, full) {
					a.refreshTree()
				}
			}
			a.revealExportedFile(full)
		}
	}

	if a.win == nil {
		rel, full, err := work()
		done(rel, full, err)
	} else {
		win := a.win
		go func() {
			rel, full, err := work()
			win.Update(func() { done(rel, full, err) })
		}()
	}
}

func (job *docxExport) buildDOCXOptions() docx.Options {
	pg := job.page
	return docx.Options{
		Title:           docName(job.title),
		Author:          "ArcMD",
		Now:             job.now,
		Palette:         job.palette,
		ShowPageNumbers: true,
		EastAsiaLang:    docxEastAsiaLang(),
		FontFamily:      job.fontFamily,
		LatinFontFamily: job.latinFontFamily,
		CodeFontFamily:  job.codeFontFamily,
		Cancelled:       func() bool { return job.cancelled.Load() },
		MathOMML:        tex.ToOMML,
		RenderMathPNG: func(src string, display bool) (*docx.RenderedMedia, error) {
			trimmed := strings.TrimSpace(src)
			if display {
				if res, ok := job.mathDisplay[trimmed]; ok {
					return res.media, res.err
				}
			} else {
				if res, ok := job.mathInline[trimmed]; ok {
					return res.media, res.err
				}
			}
			return nil, errors.New("math fallback not pre-rendered")
		},
		RenderMermaidPNG: func(src string) (*docx.RenderedMedia, error) {
			if res, ok := job.mermaids[src]; ok {
				return res.media, res.err
			}
			return nil, errors.New("mermaid diagram not pre-rendered")
		},
		RenderWhiteboardPNG: func(raw string, isURL bool) (*docx.RenderedMedia, error) {
			if isURL {
				if res, ok := job.whiteboardsURL[raw]; ok {
					return res.media, res.err
				}
				return nil, errors.New("whiteboard file not pre-rendered")
			}
			if res, ok := job.whiteboardsInline[raw]; ok {
				return res.media, res.err
			}
			return nil, errors.New("inline whiteboard not pre-rendered")
		},
		RenderPDFPreviewPNG: func(url string) (*docx.RenderedMedia, string, error) {
			if res, ok := job.pdfPreviews[url]; ok {
				return res.media, res.label, res.err
			}
			return nil, "", errors.New("PDF preview not pre-rendered")
		},
		LoadImage: func(url string) (*docx.RenderedMedia, error) {
			if res, ok := job.images[url]; ok {
				return res.media, res.err
			}
			return nil, errors.New("image not pre-loaded")
		},
		LoadCoverPNG: func(cover string, _ float64) (*docx.RenderedMedia, error) {
			if strings.TrimSpace(cover) == "" {
				return nil, errors.New("empty cover")
			}
			return job.coverMedia.media, job.coverMedia.err
		},
		LoadNoteSection: func(ref string) (*model.Document, string, error) {
			if sec, ok := job.noteSections[strings.TrimSpace(ref)]; ok {
				return sec.doc, sec.title, sec.err
			}
			return nil, "", errors.New("note section not found")
		},
		LexCode: func(code, lang string) [][]docx.CodeToken {
			lines := editor.LexCodeForDOCX(code, lang, pg)
			out := make([][]docx.CodeToken, len(lines))
			for i, row := range lines {
				dst := make([]docx.CodeToken, len(row))
				for j, tok := range row {
					dst[j] = docx.CodeToken{
						Text:   tok.Text,
						Color:  tok.Color,
						HasCol: tok.HasCol,
						Bold:   tok.Bold,
						Italic: tok.Italic,
					}
				}
				out[i] = dst
			}
			return out
		},
	}
}

func isDOCXWhiteboardLang(lang string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return l == "arcmd-whiteboard" || l == "excalidraw" || l == "whiteboard"
}

func isDOCXMermaidLang(lang string) bool {
	return strings.EqualFold(strings.TrimSpace(lang), "mermaid")
}

func isDOCXWhiteboardURL(raw string) bool {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := neturl.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	return (len(low) > len(".excalidraw.svg") && strings.HasSuffix(low, ".excalidraw.svg")) ||
		(len(low) > len(".excalidraw") && strings.HasSuffix(low, ".excalidraw"))
}

func isDOCXPDFURL(raw string) bool {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := neturl.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	return len(low) > len(".pdf") && strings.HasSuffix(low, ".pdf")
}

func isDOCXBookOrHTMLURL(raw string) bool {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := neturl.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	return (len(low) > len(".epub") && strings.HasSuffix(low, ".epub")) ||
		(len(low) > len(".html") && strings.HasSuffix(low, ".html")) ||
		(len(low) > len(".htm") && strings.HasSuffix(low, ".htm"))
}

func (a *App) planDOCXTasks(job *docxExport) {
	seenMermaid := make(map[string]bool)
	seenWBInline := make(map[string]bool)
	seenWBURL := make(map[string]bool)
	seenPDF := make(map[string]bool)
	seenImage := make(map[string]bool)
	seenMathDisp := make(map[string]bool)
	seenMathInl := make(map[string]bool)
	visitedNotes := make(map[string]bool)

	if strings.TrimSpace(job.doc.Cover) != "" {
		job.tasks = append(job.tasks, docxRenderTask{
			kind:   docxTaskCover,
			key:    job.doc.Cover,
			coverY: job.doc.CoverY,
			source: job.source,
		})
	}

	enqueueImage := func(url string, src *document) {
		if url == "" || seenImage[url] {
			return
		}
		seenImage[url] = true
		job.tasks = append(job.tasks, docxRenderTask{
			kind:   docxTaskImage,
			key:    url,
			source: src,
		})
	}

	enqueueInlineRuns := func(runs []model.Run, src *document) {
		for _, r := range runs {
			if r.IsImage() && r.Image.URL != "" {
				enqueueImage(r.Image.URL, src)
			}
		}
		for _, expr := range scanInlineMathExprs(runs) {
			trimmed := strings.TrimSpace(expr)
			if trimmed == "" || seenMathInl[trimmed] {
				continue
			}
			if _, err := tex.ToOMML(trimmed, false); err != nil {
				seenMathInl[trimmed] = true
				job.tasks = append(job.tasks, docxRenderTask{
					kind: docxTaskMathInline,
					key:  trimmed,
				})
			}
		}
	}

	var walkBlocks func(blocks []*model.Block, curSource *document, depth int)
	walkBlocks = func(blocks []*model.Block, curSource *document, depth int) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			switch b.Kind {
			case "code":
				codeSrc := b.Text()
				if isDOCXWhiteboardLang(b.Language) {
					if !seenWBInline[codeSrc] {
						seenWBInline[codeSrc] = true
						job.tasks = append(job.tasks, docxRenderTask{
							kind: docxTaskWhiteboardInline,
							key:  codeSrc,
						})
					}
				} else if isDOCXMermaidLang(b.Language) {
					if !seenMermaid[codeSrc] {
						seenMermaid[codeSrc] = true
						job.tasks = append(job.tasks, docxRenderTask{
							kind: docxTaskMermaid,
							key:  codeSrc,
						})
					}
				}
			case "math":
				trimmed := strings.TrimSpace(b.Text())
				if trimmed != "" && !seenMathDisp[trimmed] {
					if _, err := tex.ToOMML(trimmed, true); err != nil {
						seenMathDisp[trimmed] = true
						job.tasks = append(job.tasks, docxRenderTask{
							kind: docxTaskMathDisplay,
							key:  trimmed,
						})
					}
				}
			case "image":
				enqueueInlineRuns(b.Runs, curSource)
				rawURL := b.URL
				if _, _, isSec := wiki.ParseSectionRef(rawURL); isSec {
					ref := strings.TrimSpace(rawURL)
					if depth < 8 && !visitedNotes[ref] {
						if _, loaded := job.noteSections[ref]; !loaded {
							sp, rel, heading, resErr := a.resolveNoteSection(curSource, ref)
							if resErr != nil {
								job.noteSections[ref] = preloadedNoteSection{err: resErr}
							} else if sec, loadErr := a.loadNoteSectionForPDF(curSource, ref); loadErr != nil || sec.Document == nil {
								if loadErr == nil {
									loadErr = errors.New("empty note section")
								}
								job.noteSections[ref] = preloadedNoteSection{err: loadErr}
							} else {
								clonedSec := sec.Document.Clone()
								secTitle := heading
								if docTitle := vault.Title(rel); docTitle != "" {
									secTitle = docTitle + " › " + heading
								}
								job.noteSections[ref] = preloadedNoteSection{
									doc:   clonedSec,
									title: secTitle,
								}
								secSource := curSource
								if sp != nil {
									secSource = &document{
										space: &space.Space{
											ID:              sp.ID,
											Root:            sp.Root,
											AttachmentsDir:  sp.AttachmentsDir,
											PerDocAssets:    sp.PerDocAssets,
											DocSubdirAssets: sp.DocSubdirAssets,
											AssetsDirName:   sp.AssetsDirName,
											ExternalFiles:   sp.ExternalFiles,
										},
										rel: rel,
									}
								}
								visitedNotes[ref] = true
								walkBlocks(clonedSec.Blocks, secSource, depth+1)
								delete(visitedNotes, ref)
							}
						}
					}
				} else if isDOCXWhiteboardURL(rawURL) {
					if !seenWBURL[rawURL] {
						seenWBURL[rawURL] = true
						job.tasks = append(job.tasks, docxRenderTask{
							kind:   docxTaskWhiteboardURL,
							key:    rawURL,
							source: curSource,
						})
					}
				} else if isDOCXPDFURL(rawURL) {
					if !seenPDF[rawURL] {
						seenPDF[rawURL] = true
						job.tasks = append(job.tasks, docxRenderTask{
							kind:   docxTaskPDFPreview,
							key:    rawURL,
							source: curSource,
						})
					}
				} else if !isDOCXBookOrHTMLURL(rawURL) {
					enqueueImage(rawURL, curSource)
				}
			default:
				enqueueInlineRuns(b.Runs, curSource)
			}
			if len(b.Children) > 0 {
				walkBlocks(b.Children, curSource, depth)
			}
		}
	}

	walkBlocks(job.doc.Blocks, job.source, 0)
}

func scanInlineMathExprs(runs []model.Run) []string {
	if len(runs) == 0 {
		return nil
	}
	var sb strings.Builder
	var forbid [][2]int
	off := 0
	for _, r := range runs {
		txt := r.Text
		if r.IsImage() && txt == "" {
			txt = model.InlineImagePlaceholder
		}
		n := len(txt)
		if n > 0 && (r.IsImage() || r.Style.Code || r.Style.Kbd || r.Style.Link != "" || r.Style.NoMath) {
			if len(forbid) > 0 && forbid[len(forbid)-1][1] == off {
				forbid[len(forbid)-1][1] = off + n
			} else {
				forbid = append(forbid, [2]int{off, off + n})
			}
		}
		sb.WriteString(txt)
		off += n
	}
	s := sb.String()
	if strings.IndexByte(s, '$') < 0 {
		return nil
	}
	isForbidden := func(pos int) bool {
		if len(forbid) == 0 {
			return false
		}
		idx := sort.Search(len(forbid), func(i int) bool { return forbid[i][1] > pos })
		return idx < len(forbid) && pos >= forbid[idx][0]
	}

	var exprs []string
	for i := 0; i < len(s); {
		if isForbidden(i) {
			i++
			continue
		}
		if s[i] == '\\' {
			if i+1 < len(s) {
				_, rn := utf8.DecodeRuneInString(s[i+1:])
				i += 1 + rn
			} else {
				i++
			}
			continue
		}
		if s[i] != '$' || i+1 >= len(s) || s[i+1] == '$' || (i > 0 && s[i-1] == '$') {
			i++
			continue
		}
		first, _ := utf8.DecodeRuneInString(s[i+1:])
		if unicode.IsSpace(first) {
			i++
			continue
		}
		z := i + 1
		blocked := false
		for z < len(s) && s[z] != '\n' && s[z] != '\r' && !strings.HasPrefix(s[z:], "\u2028") {
			if isForbidden(z) {
				blocked = true
				break
			}
			if s[z] == '\\' {
				if z+1 < len(s) {
					_, rn := utf8.DecodeRuneInString(s[z+1:])
					z += 1 + rn
				} else {
					z++
				}
				continue
			}
			if s[z] == '$' {
				break
			}
			z++
		}
		if blocked || z >= len(s) || s[z] != '$' {
			i++
			continue
		}
		last, _ := utf8.DecodeLastRuneInString(s[i+1 : z])
		if z == i+1 || unicode.IsSpace(last) || (z+1 < len(s) && ((s[z+1] >= '0' && s[z+1] <= '9') || s[z+1] == '$')) {
			i++
			continue
		}
		exprs = append(exprs, s[i+1:z])
		i = z + 1
	}
	return exprs
}

func (a *App) runDOCXTask(job *docxExport, task docxRenderTask) {
	switch task.kind {
	case docxTaskCover:
		job.coverMedia = a.renderDOCXCover(job, task.source, task.key, task.coverY)
	case docxTaskMermaid:
		data, w, h, err := editor.RenderMermaidPNG(task.key, docxDiagramWidthDIP, job.theme, job.page, docxRenderScale)
		if err != nil {
			job.mermaids[task.key] = preloadedMediaResult{err: err}
		} else {
			job.mermaids[task.key] = preloadedMediaResult{
				media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h, Alt: "Mermaid"},
			}
		}
	case docxTaskWhiteboardInline:
		scene, err := whiteboard.Decode(task.key)
		if err != nil {
			job.whiteboardsInline[task.key] = preloadedMediaResult{err: err}
			return
		}
		data, w, h, err := editor.RenderWhiteboardPNG(scene, docxDiagramWidthDIP, job.theme, job.page, docxRenderScale)
		if err != nil {
			job.whiteboardsInline[task.key] = preloadedMediaResult{err: err}
		} else {
			job.whiteboardsInline[task.key] = preloadedMediaResult{
				media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h, Alt: i18n.T("白板")},
			}
		}
	case docxTaskWhiteboardURL:
		scene, _, err := a.loadWhiteboardFor(task.source, task.key)
		if err != nil {
			job.whiteboardsURL[task.key] = preloadedMediaResult{err: err}
			return
		}
		data, w, h, err := editor.RenderWhiteboardPNG(scene, docxDiagramWidthDIP, job.theme, job.page, docxRenderScale)
		if err != nil {
			job.whiteboardsURL[task.key] = preloadedMediaResult{err: err}
		} else {
			job.whiteboardsURL[task.key] = preloadedMediaResult{
				media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h},
			}
		}
	case docxTaskPDFPreview:
		job.pdfPreviews[task.key] = a.renderDOCXPDFPreview(task.source, task.key)
	case docxTaskImage:
		rm, err := a.loadDOCXImage(job.theme, task.source, task.key)
		job.images[task.key] = preloadedMediaResult{media: rm, err: err}
	case docxTaskMathDisplay:
		data, w, h, err := editor.RenderMathPNG(task.key, true, 0, docxMathMaxWidthDIP, job.theme, job.page, docxRenderScale)
		if err != nil {
			job.mathDisplay[task.key] = preloadedMediaResult{err: err}
		} else {
			job.mathDisplay[task.key] = preloadedMediaResult{
				media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h, Alt: task.key},
			}
		}
	case docxTaskMathInline:
		data, w, h, err := editor.RenderMathPNG(task.key, false, 0, docxMathMaxWidthDIP, job.theme, job.page, docxRenderScale)
		if err != nil {
			job.mathInline[task.key] = preloadedMediaResult{err: err}
		} else {
			job.mathInline[task.key] = preloadedMediaResult{
				media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h, Alt: task.key},
			}
		}
	}
}

func (a *App) renderDOCXCover(job *docxExport, source *document, cover string, coverY float64) preloadedMediaResult {
	trimmed := strings.TrimSpace(cover)
	var rawImg image.Image
	if !strings.HasPrefix(trimmed, "gradient:") {
		if full, err := a.resolveSafeDOCXImagePath(source, trimmed); err == nil {
			rawImg = decodeRawDOCXCoverImage(full)
		}
	}
	data, w, h, err := editor.RenderCoverPNG(trimmed, coverY, rawImg, docxCoverWidthDIP, docxCoverHeightDIP, job.page, docxRenderScale)
	if err != nil {
		return preloadedMediaResult{err: err}
	}
	return preloadedMediaResult{
		media: &docx.RenderedMedia{Data: data, Ext: "png", WidthDIP: w, HeightDIP: h, Alt: i18n.T("封面")},
	}
}

func decodeRawDOCXCoverImage(full string) image.Image {
	data, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok {
		return nil
	}
	if img, _, err := imagecodec.Decode(bytes.NewReader(data)); err == nil {
		if orient := jpegOrientation(data); orient >= 2 {
			return applyEXIFOrientation(img, orient)
		}
		return img
	}
	if looksLikeSVG(data) {
		if svg, err := ui.ParseSVG(data); err == nil {
			res := editor.SVGImageResource(svg, true)
			if res.HasValidSVG() {
				w := max(1, min(2048, res.Width*2))
				h := max(1, min(2048, res.Height*2))
				return res.SVGFor(false).Image(w, h, color.NRGBA{R: 31, G: 35, B: 41, A: 255})
			}
		}
	}
	return nil
}

func (a *App) renderDOCXPDFPreview(source *document, rawURL string) preloadedPDFPreview {
	cleanURL, page1Based := editor.ParsePDFURLPage(rawURL)
	baseName := path.Base(strings.ReplaceAll(unescapeImagePath(cleanURL), `\`, "/"))
	pdfDoc, _, err := a.loadPDFFor(source, rawURL)
	if err != nil || pdfDoc == nil || pdfDoc.PageCount() <= 0 {
		if err == nil {
			err = errors.New("empty PDF document")
		}
		return preloadedPDFPreview{label: baseName, err: err}
	}
	pageIdx := 0
	if page1Based >= 1 {
		pageIdx = min(pdfDoc.PageCount()-1, page1Based-1)
	}
	label := baseName
	if pdfDoc.PageCount() > 1 {
		if page1Based >= 1 {
			label = fmt.Sprintf(i18n.T("%s · 第 %d / %d 页"), baseName, pageIdx+1, pdfDoc.PageCount())
		} else {
			label = fmt.Sprintf(i18n.T("%s · 共 %d 页"), baseName, pdfDoc.PageCount())
		}
	}
	rgba, rErr := pdfDoc.RenderPage(pageIdx, 1360, 0)
	if rErr != nil || rgba == nil || rgba.Bounds().Dx() <= 0 || rgba.Bounds().Dy() <= 0 {
		if rErr == nil {
			rErr = errors.New("PDF rasterization produced empty image")
		}
		return preloadedPDFPreview{label: label, err: rErr}
	}
	var buf bytes.Buffer
	if encErr := png.Encode(&buf, rgba); encErr != nil {
		return preloadedPDFPreview{label: label, err: encErr}
	}
	info := pdfDoc.PageInfo(pageIdx)
	wDIP := float32(info.Width * 96.0 / 72.0)
	if !(wDIP > 0) || math.IsNaN(float64(wDIP)) || math.IsInf(float64(wDIP), 0) {
		wDIP = 540
	}
	wDIP = min(560, max(160, wDIP))
	hDIP := wDIP * float32(rgba.Bounds().Dy()) / float32(rgba.Bounds().Dx())
	return preloadedPDFPreview{
		media: &docx.RenderedMedia{
			Data:      buf.Bytes(),
			Ext:       "png",
			WidthDIP:  wDIP,
			HeightDIP: hDIP,
			Alt:       label,
		},
		label: label,
	}
}

func isSafeDOCXRelativeImageRef(raw string) bool {
	if raw == "" || hasControlByte(raw) {
		return false
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `\\`) {
		return false
	}
	if strings.ContainsAny(raw, ":\\\x00") {
		return false
	}
	decoded, err := neturl.PathUnescape(raw)
	if err != nil {
		decoded = raw
	}
	if hasControlByte(decoded) || strings.HasPrefix(decoded, "/") || strings.HasPrefix(decoded, `\`) || strings.ContainsAny(decoded, ":\\\x00") {
		return false
	}
	return !path.IsAbs(decoded) && !filepath.IsAbs(decoded)
}

func (a *App) resolveSafeDOCXImagePath(source *document, rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || hasControlByte(trimmed) {
		return "", errors.New("empty or invalid image reference")
	}
	if isRemoteImageURL(trimmed) {
		cachePath := a.remoteImageCachePath(trimmed)
		if cachePath == "" {
			return "", errors.New("remote image not cached")
		}
		info, err := os.Stat(cachePath)
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("remote image cache missing")
		}
		return cachePath, nil
	}
	if source == nil || source.space == nil {
		return "", errors.New("missing document space")
	}

	candidates := []string{trimmed}
	stripped, _, hasFrag := strings.Cut(trimmed, "#")
	stripped, _, hasQuery := strings.Cut(stripped, "?")
	if (hasFrag || hasQuery) && stripped != "" && stripped != trimmed {
		candidates = append(candidates, stripped)
	}

	for _, cand := range candidates {
		if !isSafeDOCXRelativeImageRef(cand) {
			continue
		}
		full, err := resolveSpaceImage(source.space, source.rel, cand)
		if err != nil || full == "" {
			continue
		}
		if !isVaultScopedImagePath(source, full) {
			continue
		}
		if info, stErr := os.Stat(full); stErr == nil && info.Mode().IsRegular() {
			return full, nil
		}
	}
	return "", errors.New("safe vault image not found")
}

func isVaultScopedImagePath(source *document, full string) bool {
	if source == nil || source.space == nil || full == "" {
		return false
	}
	if !source.space.IsExternal() {
		return source.space.Root != "" && isInsideDir(source.space.Root, full)
	}
	docFull, err := resolveFile(source.space, source.rel)
	if err != nil {
		return false
	}
	return isInsideDir(filepath.Dir(docFull), full) && isDisplayImageExt(full)
}

func (a *App) loadDOCXImage(th *ui.Theme, source *document, rawURL string) (*docx.RenderedMedia, error) {
	full, err := a.resolveSafeDOCXImagePath(source, rawURL)
	if err != nil {
		return nil, err
	}
	data, _, ok := readRegularImageFile(full, maxLocalImageBytes)
	if !ok || len(data) == 0 {
		return nil, errors.New("unreadable image file")
	}
	return decodeDOCXMediaBytes(data, th)
}

func decodeDOCXMediaBytes(data []byte, th *ui.Theme) (*docx.RenderedMedia, error) {
	// 1. Native PNG: embed lossless original bytes directly.
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return &docx.RenderedMedia{
				Data:      data,
				Ext:       "png",
				WidthDIP:  float32(cfg.Width),
				HeightDIP: float32(cfg.Height),
			}, nil
		}
	}

	// 2. Native JPEG: embed directly unless EXIF orientation requires rotation.
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			orient := jpegOrientation(data)
			if orient <= 1 {
				return &docx.RenderedMedia{
					Data:      data,
					Ext:       "jpeg",
					WidthDIP:  float32(cfg.Width),
					HeightDIP: float32(cfg.Height),
				}, nil
			}
			if img, decErr := jpeg.Decode(bytes.NewReader(data)); decErr == nil {
				upright := applyEXIFOrientation(img, orient)
				return encodeRasterImageToDOCXPNG(upright)
			}
		}
	}

	// 3. Native GIF: embed directly.
	if len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a") {
		if cfg, err := gif.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return &docx.RenderedMedia{
				Data:      data,
				Ext:       "gif",
				WidthDIP:  float32(cfg.Width),
				HeightDIP: float32(cfg.Height),
			}, nil
		}
	}

	// 4. SVG: rasterize at up to 2x Retina to PNG while preserving 1x DIP dimensions.
	if looksLikeSVG(data) {
		if svg, err := ui.ParseSVG(data); err == nil {
			res := editor.SVGImageResource(svg, true)
			if res.HasValidSVG() && res.Width > 0 && res.Height > 0 {
				wDIP := float32(res.Width)
				hDIP := float32(res.Height)
				scale := min(2.0, 4096.0/max(float64(wDIP), float64(hDIP)))
				pw := max(1, min(4096, int(math.Ceil(float64(wDIP)*scale))))
				ph := max(1, min(4096, int(math.Ceil(float64(hDIP)*scale))))
				ink := color.NRGBA{R: 31, G: 35, B: 41, A: 255}
				if th != nil {
					s := th.Text.SRGB()
					ink = color.NRGBA{R: s.R, G: s.G, B: s.B, A: s.A}
				}
				img := res.SVGFor(false).Image(pw, ph, ink)
				if img != nil {
					var buf bytes.Buffer
					if encErr := png.Encode(&buf, img); encErr == nil {
						return &docx.RenderedMedia{
							Data:      buf.Bytes(),
							Ext:       "png",
							WidthDIP:  wDIP,
							HeightDIP: hDIP,
						}, nil
					}
				}
			}
		}
	}

	// 5. WebP / BMP / TIFF / other Go-decodable raster formats -> PNG.
	if img, _, err := imagecodec.Decode(bytes.NewReader(data)); err == nil {
		return encodeRasterImageToDOCXPNG(img)
	}

	// 6. Platform/UI bitmap fallback (e.g. ICO / AVIF) -> PNG on UI thread.
	if bmp, err := ui.DecodeBitmap(data); err == nil {
		bw, bh := bmp.Size()
		if bw > 0 && bh > 0 {
			cw := max(1, min(4096, bw))
			ch := max(1, min(4096, bh))
			t := th
			if t == nil {
				t = ui.LightTheme()
			}
			rgba := ui.Render(func() {
				c := ui.Current()
				c.SetTheme(t)
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
					p.Image(bmp, r, ui.Contain)
				})
			}, cw, ch, 1)
			var buf bytes.Buffer
			if encErr := png.Encode(&buf, rgba); encErr == nil {
				return &docx.RenderedMedia{
					Data:      buf.Bytes(),
					Ext:       "png",
					WidthDIP:  float32(bw),
					HeightDIP: float32(bh),
				}, nil
			}
		}
	}

	return nil, errors.New("unsupported image format")
}

func encodeRasterImageToDOCXPNG(img image.Image) (*docx.RenderedMedia, error) {
	if img == nil {
		return nil, errors.New("nil raster image")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("empty raster image")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &docx.RenderedMedia{
		Data:      buf.Bytes(),
		Ext:       "png",
		WidthDIP:  float32(w),
		HeightDIP: float32(h),
	}, nil
}

func applyEXIFOrientation(src image.Image, orient int) image.Image {
	if orient <= 1 || orient > 8 || src == nil {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstW, dstH := w, h
	if orient >= 5 {
		dstW, dstH = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch orient {
			case 2:
				dst.Set(w-1-x, y, c)
			case 3:
				dst.Set(w-1-x, h-1-y, c)
			case 4:
				dst.Set(x, h-1-y, c)
			case 5:
				dst.Set(y, x, c)
			case 6:
				dst.Set(h-1-y, x, c)
			case 7:
				dst.Set(h-1-y, w-1-x, c)
			case 8:
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}
