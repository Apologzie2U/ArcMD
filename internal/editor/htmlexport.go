package editor

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/mermaid"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func isSafeLangClass(lang string) bool {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return false
	}
	for i := 0; i < len(lang); i++ {
		c := lang[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

func hasURLControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func extractURIScheme(s string) (string, bool) {
	if len(s) == 0 {
		return "", false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return "", false
	}
	i := 1
	for i < len(s) {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.' {
			i++
			continue
		}
		if c == ':' {
			return strings.ToLower(s[:i]), true
		}
		return "", false
	}
	return "", false
}

func safeHTMLURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	if hasURLControlChars(trimmed) {
		return false
	}
	if trimmed == "" {
		return true
	}
	scheme, hasScheme := extractURIScheme(trimmed)
	if !hasScheme {
		return true
	}
	switch scheme {
	case "http", "https", "mailto", "tel":
		return true
	}
	return false
}

func safeLinkURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	return trimmed != "" && safeHTMLURL(trimmed)
}

func safeImageURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || hasURLControlChars(trimmed) {
		return false
	}
	scheme, hasScheme := extractURIScheme(trimmed)
	if !hasScheme {
		return true
	}
	return scheme == "http" || scheme == "https"
}

func isWindowsDrivePath(s string) bool {
	if len(s) < 3 {
		return false
	}
	c := s[0]
	if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
		return false
	}
	return s[1] == ':' && (s[2] == '/' || s[2] == '\\')
}

func hasImageFileExt(p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	base := path.Base(p)
	ext := strings.ToLower(path.Ext(base))
	if base == "" || base == "." || base == ".." || len(base) <= len(ext) {
		return false
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".ico", ".tif", ".tiff", ".avif":
		return true
	default:
		return false
	}
}

func isImageFileExt(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if hasImageFileExt(trimmed) {
		return true
	}
	if decoded, err := url.PathUnescape(trimmed); err == nil && hasImageFileExt(decoded) {
		return true
	}
	clean, _, _ := strings.Cut(trimmed, "#")
	clean, _, _ = strings.Cut(clean, "?")
	if hasImageFileExt(clean) {
		return true
	}
	if decoded, err := url.PathUnescape(clean); err == nil && hasImageFileExt(decoded) {
		return true
	}
	return false
}

// isLocalFileImageURL reports whether s is a local file:/// URL with an empty
// host pointing to an image file (rejecting file://host/..., UNC, and non-image
// targets such as file:///etc/passwd).
func isLocalFileImageURL(s string) bool {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 8 || !strings.EqualFold(trimmed[:8], "file:///") || hasURLControlChars(trimmed) {
		return false
	}
	rest := trimmed[7:] // starts with '/'
	if strings.HasPrefix(rest, "//") || strings.HasPrefix(rest, `/\`) {
		return false
	}
	if decoded, err := url.PathUnescape(rest); err == nil {
		if hasURLControlChars(decoded) || strings.HasPrefix(decoded, "//") || strings.HasPrefix(decoded, `\\`) || strings.HasPrefix(decoded, `/\`) {
			return false
		}
	}
	return isImageFileExt(rest)
}

// isWindowsImagePath reports whether s is a Windows drive-letter absolute image
// path (e.g. C:\dir\图-1.png or C:/dir/图-1.png), rejecting NTFS alternate data
// streams and non-image targets.
func isWindowsImagePath(s string) bool {
	trimmed := strings.TrimSpace(s)
	if !isWindowsDrivePath(trimmed) || hasURLControlChars(trimmed) {
		return false
	}
	if strings.Contains(trimmed[2:], ":") {
		return false
	}
	return isImageFileExt(trimmed)
}

// validImportedImageSrc reports whether src may be imported into the document
// model and round-tripped in Markdown as an image URL. HTML/PDF exports still
// apply the stricter safeImageURL / safeLinkURL filters so file:// never leaks.
func validImportedImageSrc(src string) bool {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" || hasURLControlChars(trimmed) {
		return false
	}
	// Reject UNC, device, and leading-backslash paths (//server/..., \\server\...,
	// or CommonMark-unescaped \server\...).
	if strings.HasPrefix(trimmed, `\`) || strings.HasPrefix(trimmed, "//") {
		return false
	}
	if isWindowsImagePath(trimmed) || isLocalFileImageURL(trimmed) {
		return true
	}
	return safeImageURL(trimmed)
}

// ExportHTML supplies semantic clipboard content without depending on a web
// runtime. Escaping also keeps raw Markdown/TeX and untrusted links inert.
// Code blocks keep their text and Mermaid blocks their source: a clipboard
// has no page style sheet to color or place them.
func ExportHTML(doc *document.Document) string { return exportHTML(doc, nil) }

// HTMLStyle is the paper an exported page draws with: the document theme and
// the page's colors beyond it.
type HTMLStyle struct {
	Theme *ui.Theme
	Page  Page
}

// HTMLTheme is the pair of papers an exported page follows: the light one, and
// the dark one a reader whose system prefers dark gets. A missing theme takes
// the default light or dark theme.
type HTMLTheme struct {
	Light, Dark HTMLStyle
}

// ExportHTMLPage renders the body of an exported page in its paper theme:
// code blocks keep the editor's highlighting and Mermaid diagrams are drawn
// as inline SVG, one picture for each system appearance.
func ExportHTMLPage(doc *document.Document, theme HTMLTheme) string {
	if theme.Light.Theme == nil {
		theme.Light.Theme = ui.LightTheme()
	}
	if theme.Dark.Theme == nil {
		theme.Dark.Theme = ui.DarkTheme()
	}
	return exportHTML(doc, &theme)
}

// exportHTML writes a document's blocks; a nil theme is the clipboard's plain
// HTML, which has no page style sheet.
func exportHTML(doc *document.Document, theme *HTMLTheme) string {
	var blocks func([]*document.Block) string
	runs := func(rs []document.Run) string {
		return exportHTMLRuns(rs, false)
	}
	blocks = func(bs []*document.Block) string {
		var out strings.Builder
		for i := 0; i < len(bs); i++ {
			b := bs[i]
			body := runs(b.Runs)
			tag := "p"
			switch b.Kind {
			case "heading":
				tag = fmt.Sprintf("h%d", max(1, min(6, b.Level)))
			case "quote", "callout":
				tag = "blockquote"
			case "blockquote":
				tag, body = "blockquote", blocks(b.Children)
			case "bullet", "numbered", "task":
				var list func(int)
				list = func(depth int) {
					kind := bs[i].Kind
					listTag := "ul"
					startAttr := ""
					if kind == "numbered" {
						listTag = "ol"
						if bs[i].Start > 1 {
							startAttr = fmt.Sprintf(` start="%d"`, bs[i].Start)
						}
					}
					out.WriteString("<" + listTag + startAttr + ">")
					firstAtDepth := true
					for i < len(bs) && bs[i].Indent == depth && bs[i].Kind == kind {
						item := bs[i]
						if !firstAtDepth && kind == "numbered" && item.Start > 0 {
							break
						}
						firstAtDepth = false
						hasChildren := i+1 < len(bs) && bs[i+1].ListNesting() > depth
						if hasChildren && item.Background != "" {
							out.WriteString("<li><div" + blockBgAttrString(item.Background, theme) + ">")
						} else {
							out.WriteString("<li" + blockBgAttrString(item.Background, theme) + ">")
						}
						if item.Kind == "task" {
							if item.Checked {
								out.WriteString("☑ ")
							} else {
								out.WriteString("☐ ")
							}
						}
						out.WriteString(runs(item.Runs))
						if hasChildren && item.Background != "" {
							out.WriteString("</div>")
						}
						i++
						for i < len(bs) && bs[i].ListNesting() > depth {
							if isList(bs[i].Kind) {
								list(bs[i].Indent)
							} else {
								out.WriteString(blocks(bs[i : i+1]))
								i++
							}
						}
						out.WriteString("</li>")
					}
					out.WriteString("</" + listTag + ">")
				}
				list(b.Indent)
				i--
				continue
			case "code":
				if isWhiteboardBlock(b) {
					if scene, err := whiteboard.Decode(b.Text()); err == nil {
						out.WriteString(`<figure class="arcmd-whiteboard">` + whiteboard.ExportSVG(scene, whiteboard.DefaultLightPalette()) + `</figure>`)
						continue
					}
				}
				if theme != nil && normalizeLexLang(b.Language) == langMermaid {
					if svg, ok := mermaidSVG(b.Text(), *theme); ok {
						out.WriteString(`<figure class="arcmd-mermaid">` + svg + `</figure>`)
						continue
					}
				}
				classAttr := ""
				if isSafeLangClass(b.Language) {
					classAttr = ` class="language-` + html.EscapeString(strings.ToLower(strings.TrimSpace(b.Language))) + `"`
				}
				code := html.EscapeString(b.Text())
				if theme != nil {
					code = htmlCode(b.Text(), b.Language)
				}
				out.WriteString("<pre><code" + classAttr + ">" + code + "</code></pre>")
				continue
			case "toggle":
				var inner []*document.Block
				for i+1 < len(bs) && bs[i+1].Indent > b.Indent {
					c := *bs[i+1]
					c.Indent -= b.Indent + 1
					inner = append(inner, &c)
					i++
				}
				open := ""
				if !b.Folded {
					open = " open"
				}
				out.WriteString("<details" + open + "><summary" + blockBgAttrString(b.Background, theme) + ">" + body + "</summary>" + blocks(inner) + "</details>")
				continue
			case "raw":
				if spec, snapMD, ok := ParseDatabaseEmbed(b.Text()); ok {
					out.WriteString(exportDatabaseHTML(spec, snapMD))
					continue
				}
				if isHTMLCommentBlock(b.Text()) {
					continue
				}
				tag = "pre"
				body = html.EscapeString(b.Text())
			case "math":
				tag = "pre"
				body = "$$\n" + html.EscapeString(b.Text()) + "\n$$"
			case "rule":
				out.WriteString("<hr>")
				continue
			case "image":
				if safeImageURL(b.URL) {
					if IsPDFURL(b.URL) {
						h := float32(480)
						out.WriteString(`<figure class="arcmd-pdf"><object data="` + html.EscapeString(b.URL) + `" type="application/pdf" width="100%" height="` + fmt.Sprintf("%.0f", h) + `"><a href="` + html.EscapeString(b.URL) + `">` + html.EscapeString(imageName(b.URL)) + `</a></object></figure>`)
						continue
					}
					if IsBookURL(b.URL) {
						out.WriteString(`<figure class="arcmd-book"><a href="` + html.EscapeString(b.URL) + `">` + html.EscapeString(imageName(b.URL)) + `</a></figure>`)
						continue
					}
					out.WriteString("<img src=\"" + html.EscapeString(b.URL) + "\" alt=\"" + html.EscapeString(b.Text()) + "\"")
					if b.ImageWidth > 0 {
						fmt.Fprintf(&out, " width=\"%.0f\"", b.ImageWidth)
					}
					if b.ImageHeight > 0 {
						fmt.Fprintf(&out, " height=\"%.0f\"", b.ImageHeight)
					}
					if b.Align == "left" || b.Align == "right" {
						out.WriteString(` align="` + b.Align + `"`)
					}
					out.WriteString(">")
				}
				continue
			case "table":
				out.WriteString("<table><tbody>")
				covered := document.CoveredCells(b)
				for i, row := range b.Children {
					out.WriteString("<tr>")
					for _, cell := range row.Children {
						if covered[cell] {
							continue
						}
						tag := "td"
						if i == 0 {
							tag = "th"
						}
						cols, rows := document.Span(cell)
						styleAttr := ""
						var styles []string
						if theme != nil {
							cellAlign := cell.Align
							if cellAlign == "" {
								if i == 0 && theme.Light.Page.TableHeaderAlign != "" {
									cellAlign = theme.Light.Page.TableHeaderAlign
								} else if theme.Light.Page.TableAlign != "" {
									cellAlign = theme.Light.Page.TableAlign
								}
							}
							if cellAlign == "left" || cellAlign == "center" || cellAlign == "right" {
								styles = append(styles, "text-align:"+cellAlign)
							}
							if i == 0 && theme.Light.Page.TableHeaderWeight > 0 {
								styles = append(styles, fmt.Sprintf("font-weight:%d", theme.Light.Page.TableHeaderWeight))
							}
						} else if cell.Align == "left" || cell.Align == "center" || cell.Align == "right" {
							styles = append(styles, "text-align:"+cell.Align)
						}
						if va := normCellVAlign(cell.VAlign); va != "" {
							styles = append(styles, "vertical-align:"+va)
						}
						if len(styles) > 0 {
							styleAttr = ` style="` + strings.Join(styles, ";") + `"`
						}
						fmt.Fprintf(&out, "<%s colspan=\"%d\" rowspan=\"%d\"%s>%s</%s>", tag, cols, rows, styleAttr, runs(cell.Runs), tag)
					}
					out.WriteString("</tr>")
				}
				out.WriteString("</tbody></table>")
				continue
			case "columns":
				ratios := columnRatioStrings(b)
				if len(ratios) == len(b.Children) {
					fmt.Fprintf(&out, `<div class="arcmd-columns" data-widths="%s" style="display:flex;gap:24px">`, strings.Join(ratios, ","))
				} else {
					out.WriteString(`<div class="arcmd-columns" style="display:flex;gap:24px">`)
				}
				for ci, col := range b.Children {
					flexStyle := "flex:1;min-width:0"
					if len(ratios) == len(b.Children) {
						flexStyle = "flex:" + ratios[ci] + ";min-width:0"
					}
					fmt.Fprintf(&out, `<div class="arcmd-column" style="%s">%s</div>`, flexStyle, blocks(col.Children))
				}
				out.WriteString(`</div>`)
				continue
			case "column":
				out.WriteString(blocks(b.Children))
				continue
			case "footnote":
				body = "[" + html.EscapeString(b.NoteLabel) + "] " + body
			}
			var styles []string
			if (b.Align == "center" || b.Align == "right") && tag != "pre" {
				styles = append(styles, "text-align:"+b.Align)
			}
			if b.Kind == "heading" && theme != nil && theme.Light.Page.HeadingWeight > 0 {
				styles = append(styles, fmt.Sprintf("font-weight:%d", theme.Light.Page.HeadingWeight))
			}
			var attrParts []string
			if b.Background != "" && document.AllowsBlockBackground(b.Kind) && cellFillHex[b.Background] != "" {
				if theme != nil {
					attrParts = append(attrParts, `class="arcmd-bg arcmd-bg-`+b.Background+`"`)
				} else if hex := cellFillHex[b.Background]; hex != "" {
					styles = append(styles, "background-color:"+hex)
				}
				attrParts = append(attrParts, `data-bg="`+b.Background+`"`)
			}
			if len(styles) > 0 {
				attrParts = append(attrParts, `style="`+strings.Join(styles, ";")+`"`)
			}
			attrs := ""
			if len(attrParts) > 0 {
				attrs = " " + strings.Join(attrParts, " ")
			}
			if b.Kind == "paragraph" && body == "" {
				body = "<br>"
			}
			out.WriteString("<" + tag + attrs + ">" + body + "</" + tag + ">")
		}
		return out.String()
	}
	return "<html><body><!--StartFragment-->" + blocks(doc.Blocks) + "<!--EndFragment--></body></html>"
}

// htmlLexerPage gives every token kind a color of its own so htmlCode can
// recover the kind from the lexer's spans. These colors never reach the
// page: the exported HTML's CSS colors the classes instead.
var htmlLexerPage = Page{
	CodeText: mygostyle.RGB(0, 0, 0),
	Tokens: CodeTokens{
		Comment:   mygostyle.RGB(1, 0, 0),
		Keyword:   mygostyle.RGB(2, 0, 0),
		String:    mygostyle.RGB(3, 0, 0),
		Number:    mygostyle.RGB(4, 0, 0),
		Type:      mygostyle.RGB(5, 0, 0),
		Function:  mygostyle.RGB(6, 0, 0),
		Constant:  mygostyle.RGB(7, 0, 0),
		Decorator: mygostyle.RGB(8, 0, 0),
		Operator:  mygostyle.RGB(9, 0, 0),
	},
}

// htmlCode renders a code block with its tokens wrapped in the classes the
// exported page's style sheet colors, so a shared file keeps its highlighting
// and follows the reader's light or dark preference.
func htmlCode(text, language string) string {
	var out strings.Builder
	for _, sp := range codeSpansFor("", language, text, htmlLexerPage, nil) {
		class := htmlTokenClass(mygostyle.Resolve(sp.Style).TextColor())
		if class == "" {
			out.WriteString(html.EscapeString(sp.Text))
			continue
		}
		out.WriteString(`<span class="` + class + `">` + html.EscapeString(sp.Text) + `</span>`)
	}
	return out.String()
}

func htmlTokenClass(c mygostyle.Color) string {
	switch c {
	case htmlLexerPage.Tokens.Comment:
		return "arcmd-tok-comment"
	case htmlLexerPage.Tokens.Keyword:
		return "arcmd-tok-keyword"
	case htmlLexerPage.Tokens.String:
		return "arcmd-tok-string"
	case htmlLexerPage.Tokens.Number:
		return "arcmd-tok-number"
	case htmlLexerPage.Tokens.Type:
		return "arcmd-tok-type"
	case htmlLexerPage.Tokens.Function:
		return "arcmd-tok-function"
	case htmlLexerPage.Tokens.Constant:
		return "arcmd-tok-const"
	case htmlLexerPage.Tokens.Decorator:
		return "arcmd-tok-deco"
	case htmlLexerPage.Tokens.Operator:
		return "arcmd-tok-op"
	}
	return ""
}

func blockBgAttrString(bg string, theme *HTMLTheme) string {
	if bg == "" || cellFillHex[bg] == "" {
		return ""
	}
	var parts []string
	if theme != nil {
		parts = append(parts, `class="arcmd-bg arcmd-bg-`+bg+`"`)
	} else if hex := cellFillHex[bg]; hex != "" {
		parts = append(parts, `style="background-color:`+hex+`"`)
	}
	parts = append(parts, `data-bg="`+bg+`"`)
	return " " + strings.Join(parts, " ")
}

// BlockBackgroundCSS writes the CSS rules that color .arcmd-bg-<name> elements
// emitted by ExportHTMLPage, using the paper theme's CellFills palette so
// exported pages follow the reader's light or dark system appearance.
func BlockBackgroundCSS(fills map[string]mygostyle.Color) string {
	var b strings.Builder
	for _, name := range document.TextHighlights {
		if c, ok := fills[name]; ok && c.A > 0 {
			fmt.Fprintf(&b, ".arcmd-bg-%s { background-color: %s; }\n", name, cssColor(c))
		}
	}
	return b.String()
}

// CodeTokenCSS writes the rules that color the token classes htmlCode emits,
// from the page tokens the editor paints with, so an exported page owns no
// colors of its own.
func CodeTokenCSS(tokens CodeTokens) string {
	classes := []struct {
		name  string
		color mygostyle.Color
	}{
		{"comment", tokens.Comment},
		{"keyword", tokens.Keyword},
		{"string", tokens.String},
		{"number", tokens.Number},
		{"type", tokens.Type},
		{"function", tokens.Function},
		{"const", tokOr(tokens.Constant, tokens.Number)},
		{"deco", tokOr(tokens.Decorator, tokens.Keyword)},
		{"op", tokens.Operator},
	}
	var b strings.Builder
	for _, c := range classes {
		if c.color == (mygostyle.Color{}) {
			continue
		}
		fmt.Fprintf(&b, "pre code .arcmd-tok-%s { color: %s; }\n", c.name, cssColor(c.color))
	}
	return b.String()
}

// mermaidSVG lays out a mermaid block with the system font's real metrics and
// draws it as inline SVG, the way the editor and the vector PDF export draw
// it. Both system appearances are written; the page's CSS shows one. A block
// that is not a diagram ArcMD understands keeps its source.
func mermaidSVG(src string, theme HTMLTheme) (string, bool) {
	diagram, err := mermaid.ParseAndLayout(src, exportMermaidMeasure)
	if err != nil || diagram.W <= 0 || diagram.H <= 0 {
		return "", false
	}
	alt := i18n.T("流程图")
	switch diagram.Kind {
	case "sequence":
		alt = i18n.T("时序图")
	case "state":
		alt = i18n.T("状态图")
	case "timeline":
		alt = i18n.T("时间线图")
	}
	light := mermaid.ExportSVG(diagram, exportMermaidPalette(theme.Light), alt)
	dark := mermaid.ExportSVG(diagram, exportMermaidPalette(theme.Dark), alt)
	return `<span class="arcmd-diagram-light">` + light + `</span><span class="arcmd-diagram-dark">` + dark + `</span>`, true
}

// exportMermaidMeasure measures a diagram label with the system font the
// exported page shows, so the SVG's boxes and its text agree; mermaid's
// default estimate narrows wide letters such as W.
func exportMermaidMeasure(text string, size float32, bold bool) (w, h float32) {
	if text == "" {
		return 0, size * 1.3
	}
	weight := 400
	if bold {
		weight = 600
	}
	l := textlayout.ShapeText(text, mygostyle.Of(mygostyle.Font(mermaid.FontFamily), mygostyle.FontSize(size), mygostyle.FontWeight(weight)), 0)
	return l.Size()
}

// exportMermaidPalette colors an exported diagram from the page's own paper
// tokens, matching what mermaidShapeColors paints in the editor. ExportSVG
// paints the paper first, so the translucent tints composite as they do on a
// page.
func exportMermaidPalette(style HTMLStyle) mermaid.Palette {
	t := style.Theme
	pg := pageOf(style.Page, t)
	blue := mermaidBlueCallout(pg)
	yellow := pg.Callouts["yellow"]
	return mermaid.Palette{
		Text:             cssColor(t.Text),
		Caption:          cssColor(pg.Caption),
		Paper:            cssColor(t.Background),
		NodeFill:         cssColor(pg.CodeFill),
		NodeBorder:       cssColor(t.Accent.Alpha(0.45)),
		ContainerFill:    cssColor(pg.CodeFill.Alpha(0.50)),
		ContainerBorder:  cssColor(pg.CodeBorder),
		KeywordFill:      cssColor(pg.CodeHover.Alpha(0.28)),
		KeywordBorder:    cssColor(pg.CodeBorder),
		ActorFill:        cssColor(blue.Fill),
		ActorBorder:      cssColor(blue.Border),
		NoteFill:         cssColor(yellow.Fill),
		NoteBorder:       cssColor(yellow.Border),
		ActivationFill:   cssColor(t.Accent.Alpha(0.18)),
		ActivationBorder: cssColor(t.Accent.Alpha(0.68)),
	}
}

// cssColor writes a color as a CSS value.
func cssColor(c mygostyle.Color) string {
	s := c.SRGB()
	if s.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", s.R, s.G, s.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", s.R, s.G, s.B, float64(s.A)/255)
}
