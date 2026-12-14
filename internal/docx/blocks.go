package docx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

func (e *exporter) renderPageHeader(bw *blockWriter) error {
	if err := e.checkCancelled(); err != nil {
		return err
	}
	maxWidthDIP := float32(bodyWidthDxa) / dxaPerDIP
	if e.doc.Cover != "" && e.opts.LoadCoverPNG != nil {
		if rm, err := e.opts.LoadCoverPNG(e.doc.Cover, e.doc.CoverY); err == nil && rm != nil && len(rm.Data) > 0 {
			var p bytes.Buffer
			p.WriteString(`<w:p>`)
			writePPr(&p, paraProps{
				keepNext:  true,
				hasBefore: true,
				beforeDxa: 0,
				hasAfter:  true,
				afterDxa:  160,
				align:     "center",
			})
			if e.writeInlineDrawing(&p, rm, e.docRels, 0, 0, maxWidthDIP, true, i18n.T("封面")) {
				p.WriteString(`</w:p>`)
				bw.writeParagraph(p.String())
			}
		}
	}
	if icon := strings.TrimSpace(e.doc.Icon); icon != "" {
		var p bytes.Buffer
		p.WriteString(`<w:p>`)
		writePPr(&p, paraProps{
			keepNext:  true,
			hasBefore: true,
			beforeDxa: 40,
			hasAfter:  true,
			afterDxa:  60,
		})
		writeStyledTextRun(&p, icon, runProps{
			szHalfPt: 56, // 28pt crisp page icon
		})
		p.WriteString(`</w:p>`)
		bw.writeParagraph(p.String())
	}
	return nil
}

func (e *exporter) renderBlocks(bw *blockWriter, bs []*document.Block, availWidthDxa int, baseIndentDxa int, rels *relsTable, inFootnote bool) error {
	var activeOrderedNumID [9]int

	for i := 0; i < len(bs); i++ {
		if err := e.checkCancelled(); err != nil {
			return err
		}
		b := bs[i]
		if b == nil {
			continue
		}
		if b.Kind == "footnote" {
			// Referenced footnotes go into word/footnotes.xml; unreferenced ones are rendered at document end.
			continue
		}

		isList := b.Kind == "bullet" || b.Kind == "numbered" || b.Kind == "task"
		if !isList {
			activeOrderedNumID = [9]int{}
		}

		switch b.Kind {
		case "heading":
			bw.writeParagraph(e.renderHeading(b, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "paragraph":
			bw.writeParagraph(e.renderParagraph(b, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "bullet", "numbered", "task":
			lvl := min(8, max(0, b.Indent))
			var numID int
			switch b.Kind {
			case "bullet":
				for k := lvl; k < 9; k++ {
					activeOrderedNumID[k] = 0
				}
				numID = e.numbering.bulletNumID
			case "task":
				for k := lvl; k < 9; k++ {
					activeOrderedNumID[k] = 0
				}
				numID = e.numbering.taskNumID
			case "numbered":
				for k := lvl + 1; k < 9; k++ {
					activeOrderedNumID[k] = 0
				}
				if activeOrderedNumID[lvl] == 0 || b.Start > 0 {
					startVal := 1
					if b.Start > 0 {
						startVal = b.Start
					}
					activeOrderedNumID[lvl] = e.numbering.newOrderedNum(lvl, startVal)
				}
				numID = activeOrderedNumID[lvl]
			}
			bw.writeParagraph(e.renderListItem(b, lvl, numID, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "quote":
			bw.writeParagraph(e.renderQuote(b, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "callout":
			group := []*document.Block{b}
			for i+1 < len(bs) && bs[i+1] != nil && bs[i+1].Kind == "callout" &&
				bs[i+1].Color == b.Color && bs[i+1].Emoji == b.Emoji && bs[i+1].Indent == b.Indent {
				group = append(group, bs[i+1])
				i++
			}
			bw.writeTable(e.renderCallout(group, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "toggle":
			var inner []*document.Block
			for i+1 < len(bs) && bs[i+1] != nil && bs[i+1].Kind != "heading" && bs[i+1].Indent > b.Indent {
				clone := *bs[i+1]
				clone.Indent -= b.Indent + 1
				inner = append(inner, &clone)
				i++
			}
			bw.writeParagraph(e.renderToggleSummary(b, availWidthDxa, baseIndentDxa, rels, inFootnote))
			childIndentDxa := baseIndentDxa + (b.Indent+1)*360
			childAvailDxa := max(1440, availWidthDxa-(b.Indent+1)*360)
			if len(inner) > 0 {
				if err := e.renderBlocks(bw, inner, childAvailDxa, childIndentDxa, rels, inFootnote); err != nil {
					return err
				}
			}

		case "code":
			e.renderCodeBlock(bw, b, availWidthDxa, baseIndentDxa, rels)

		case "math":
			bw.writeParagraph(e.renderMathBlock(b, availWidthDxa, baseIndentDxa, rels))

		case "table":
			bw.writeTable(e.renderTableBlock(b, availWidthDxa, baseIndentDxa, rels, inFootnote))

		case "columns", "blockquote":
			tblXML, err := e.renderLayoutTable(b, availWidthDxa, baseIndentDxa, rels, inFootnote)
			if err != nil {
				return err
			}
			bw.writeTable(tblXML)

		case "column":
			if err := e.renderBlocks(bw, b.Children, availWidthDxa, baseIndentDxa, rels, inFootnote); err != nil {
				return err
			}

		case "image":
			if err := e.renderImageBlock(bw, b, availWidthDxa, baseIndentDxa, rels, inFootnote); err != nil {
				return err
			}

		case "raw":
			e.renderRawBlock(bw, b, availWidthDxa, baseIndentDxa, rels, inFootnote)

		case "rule":
			bw.writeParagraph(e.renderRule(baseIndentDxa))

		default:
			bw.writeParagraph(e.renderParagraph(b, availWidthDxa, baseIndentDxa, rels, inFootnote))
		}
	}
	return nil
}

func (e *exporter) uniqueBookmarkName(visibleHeading string) string {
	slug := truncateBookmarkSlug(headingAnchorSlug(visibleHeading))
	if slug == "" {
		slug = "section"
	}
	base := "bm_" + slug
	n := e.usedBookmarks[base]
	e.usedBookmarks[base] = n + 1
	if n == 0 {
		return base
	}
	return fmt.Sprintf("%s_%d", base, n+1)
}

func (e *exporter) blockFillHex(bg string) string {
	if bg == "" {
		return ""
	}
	if c, ok := e.pal.CellFills[bg]; ok {
		return hexRGB(c)
	}
	return ""
}

func headingHalfPtSize(level int) int {
	switch max(1, min(6, level)) {
	case 1:
		return 36
	case 2:
		return 30
	case 3:
		return 26
	case 4:
		return 24
	case 5:
		return 22
	default:
		return 21
	}
}

func (e *exporter) renderHeading(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	lvl := max(1, min(6, b.Level))
	indLeft := baseIndentDxa + b.Indent*360
	pp := paraProps{
		style:         fmt.Sprintf("Heading%d", lvl),
		keepNext:      true,
		keepLines:     true,
		shdFill:       e.blockFillHex(b.Background),
		hasIndLeft:    indLeft > 0,
		indLeftDxa:    indLeft,
		align:         b.Align,
		hasOutlineLvl: true,
		outlineLvl:    lvl - 1,
	}

	bmID := e.nextBookmarkID
	e.nextBookmarkID++
	bmName := e.uniqueBookmarkName(b.VisibleText())

	defaultCol := ""
	if lvl == 6 {
		defaultCol = hexRGB(e.pal.TextMuted)
	}

	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, pp)
	fmt.Fprintf(&p, `<w:bookmarkStart w:id="%d" w:name="%s"/>`, bmID, xmlAttr(bmName))
	e.renderInlineRuns(&p, b.Runs, inlineContext{
		rels:            rels,
		inFootnote:      inFootnote,
		maxWidthDIP:     float32(max(720, availWidthDxa-indLeft)) / dxaPerDIP,
		defaultBold:     true,
		defaultColorHex: defaultCol,
		defaultSzHalfPt: headingHalfPtSize(lvl),
	})
	fmt.Fprintf(&p, `<w:bookmarkEnd w:id="%d"/>`, bmID)
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderParagraph(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	indLeft := baseIndentDxa + b.Indent*360
	pp := paraProps{
		style:      "Normal",
		shdFill:    e.blockFillHex(b.Background),
		hasIndLeft: indLeft > 0,
		indLeftDxa: indLeft,
		align:      b.Align,
	}
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, pp)
	e.renderInlineRuns(&p, b.Runs, inlineContext{
		rels:        rels,
		inFootnote:  inFootnote,
		maxWidthDIP: float32(max(720, availWidthDxa-indLeft)) / dxaPerDIP,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderListItem(b *document.Block, lvl, numID, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	leftDxa := baseIndentDxa + 360*(lvl+1)
	pp := paraProps{
		style:         "Normal",
		hasNum:        true,
		numID:         numID,
		ilvl:          lvl,
		shdFill:       e.blockFillHex(b.Background),
		hasBefore:     true,
		beforeDxa:     20,
		hasAfter:      true,
		afterDxa:      60,
		lineDxa:       288,
		hasIndLeft:    true,
		indLeftDxa:    leftDxa,
		hasIndHanging: true,
		indHangingDxa: 360,
		align:         b.Align,
	}

	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, pp)

	defaultCol := ""
	if b.Kind == "task" {
		mark := "☐ "
		markCol := hexRGB(e.pal.TextMuted)
		if b.Checked {
			mark = "☑ "
			markCol = hexRGB(e.pal.Accent)
			defaultCol = hexRGB(e.pal.TextMuted)
		}
		writeStyledTextRun(&p, mark, runProps{
			colorHex: markCol,
		})
	}

	e.renderInlineRuns(&p, b.Runs, inlineContext{
		rels:            rels,
		inFootnote:      inFootnote,
		maxWidthDIP:     float32(max(720, availWidthDxa-leftDxa)) / dxaPerDIP,
		defaultColorHex: defaultCol,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderQuote(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	leftDxa := baseIndentDxa + b.Indent*360 + 240
	pp := paraProps{
		style: "Quote",
		bdrLeft: borderSpec{
			val:   "single",
			sz:    18,
			space: 12,
			color: hexRGB(e.pal.QuoteBar),
		},
		shdFill:     e.blockFillHex(b.Background),
		hasBefore:   true,
		beforeDxa:   60,
		hasAfter:    true,
		afterDxa:    80,
		lineDxa:     300,
		hasIndLeft:  true,
		indLeftDxa:  leftDxa,
		hasIndRight: true,
		indRightDxa: 120,
		align:       b.Align,
	}
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, pp)
	e.renderInlineRuns(&p, b.Runs, inlineContext{
		rels:            rels,
		inFootnote:      inFootnote,
		maxWidthDIP:     float32(max(720, availWidthDxa-leftDxa-120)) / dxaPerDIP,
		defaultColorHex: hexRGB(e.pal.TextMuted),
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderCallout(group []*document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	first := group[0]
	indDxa := baseIndentDxa + first.Indent*360
	tblW := max(1440, availWidthDxa-indDxa)
	iconW := min(560, tblW/4)
	bodyW := tblW - iconW

	fillCol, ok := e.pal.CalloutFills[first.Color]
	if !ok {
		fillCol = e.pal.CalloutFills[""]
	}
	barCol, ok := e.pal.CalloutBars[first.Color]
	if !ok {
		barCol = e.pal.CalloutBars[""]
	}
	fillHex := hexRGB(fillCol)
	barHex := hexRGB(barCol)
	paper := [3]uint8{0xFF, 0xFF, 0xFF}
	if e.pal.Dark {
		paper = [3]uint8{0x1F, 0x20, 0x23}
	}
	rimHex := hexRGB(blendRGB(barCol, paper, 0.28))

	emoji := strings.TrimSpace(first.Emoji)
	if emoji == "" {
		emoji = e.pal.CalloutIcons[first.Color]
		if emoji == "" {
			emoji = "ℹ️"
		}
	}

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	writeBorderEdge(&buf, "top", borderSpec{val: "single", sz: 4, space: 0, color: rimHex})
	writeBorderEdge(&buf, "left", borderSpec{val: "single", sz: 24, space: 0, color: barHex})
	writeBorderEdge(&buf, "bottom", borderSpec{val: "single", sz: 4, space: 0, color: rimHex})
	writeBorderEdge(&buf, "right", borderSpec{val: "single", sz: 4, space: 0, color: rimHex})
	writeBorderEdge(&buf, "insideH", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	writeBorderEdge(&buf, "insideV", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`<w:tblCellMar><w:top w:w="140" w:type="dxa"/><w:left w:w="120" w:type="dxa"/><w:bottom w:w="140" w:type="dxa"/><w:right w:w="160" w:type="dxa"/></w:tblCellMar>`)
	buf.WriteString(`</w:tblPr>`)

	fmt.Fprintf(&buf, `<w:tblGrid><w:gridCol w:w="%d"/><w:gridCol w:w="%d"/></w:tblGrid>`, iconW, bodyW)
	buf.WriteString(`<w:tr>`)

	// Icon cell
	buf.WriteString(`<w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, iconW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, fillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="140" w:type="dxa"/><w:left w:w="140" w:type="dxa"/><w:bottom w:w="140" w:type="dxa"/><w:right w:w="40" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`<w:vAlign w:val="top"/>`)
	buf.WriteString(`</w:tcPr>`)
	buf.WriteString(`<w:p>`)
	writePPr(&buf, paraProps{hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 0, lineDxa: 260, align: "center"})
	writeStyledTextRun(&buf, emoji, runProps{colorHex: barHex, szHalfPt: 24})
	buf.WriteString(`</w:p></w:tc>`)

	// Content cell
	buf.WriteString(`<w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, bodyW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, fillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="140" w:type="dxa"/><w:left w:w="80" w:type="dxa"/><w:bottom w:w="140" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`<w:vAlign w:val="top"/>`)
	buf.WriteString(`</w:tcPr>`)

	cellBW := &blockWriter{}
	innerMaxDIP := float32(max(480, bodyW-260)) / dxaPerDIP
	for idx, cb := range group {
		after := 80
		if idx == len(group)-1 {
			after = 0
		}
		var p bytes.Buffer
		p.WriteString(`<w:p>`)
		writePPr(&p, paraProps{
			hasBefore: true,
			beforeDxa: 0,
			hasAfter:  true,
			afterDxa:  after,
			lineDxa:   288,
			align:     cb.Align,
		})
		e.renderInlineRuns(&p, cb.Runs, inlineContext{
			rels:        rels,
			inFootnote:  inFootnote,
			maxWidthDIP: innerMaxDIP,
		})
		p.WriteString(`</w:p>`)
		cellBW.writeParagraph(p.String())
	}
	cellBW.ensureEndsWithParagraph()
	buf.Write(cellBW.buf.Bytes())
	buf.WriteString(`</w:tc></w:tr></w:tbl>`)
	return buf.String()
}

func (e *exporter) renderToggleSummary(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	indLeft := baseIndentDxa + b.Indent*360
	pp := paraProps{
		style:      "Normal",
		keepNext:   true,
		shdFill:    e.blockFillHex(b.Background),
		hasBefore:  true,
		beforeDxa:  60,
		hasAfter:   true,
		afterDxa:   60,
		hasIndLeft: indLeft > 0,
		indLeftDxa: indLeft,
		align:      b.Align,
	}
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, pp)
	writeStyledTextRun(&p, "▾ ", runProps{
		bold:     true,
		colorHex: hexRGB(e.pal.Accent),
	})
	e.renderInlineRuns(&p, b.Runs, inlineContext{
		rels:        rels,
		inFootnote:  inFootnote,
		maxWidthDIP: float32(max(720, availWidthDxa-indLeft)) / dxaPerDIP,
		defaultBold: true,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func isWhiteboardCodeLang(lang string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	return l == "arcmd-whiteboard" || l == "excalidraw" || l == "whiteboard"
}

func isMermaidCodeLang(lang string) bool {
	return strings.EqualFold(strings.TrimSpace(lang), "mermaid")
}

func codeLanguageLabel(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "Plain Text"
	}
	switch strings.ToLower(trimmed) {
	case "plain", "plaintext", "text", "txt":
		return "Plain Text"
	case "go", "golang":
		return "Go"
	case "js", "javascript", "mjs", "cjs":
		return "JavaScript"
	case "jsx":
		return "JSX"
	case "ts", "typescript", "mts", "cts":
		return "TypeScript"
	case "tsx":
		return "TSX"
	case "py", "python":
		return "Python"
	case "rs", "rust":
		return "Rust"
	case "zig":
		return "Zig"
	case "c", "h":
		return "C"
	case "cpp", "c++", "cc", "cxx", "hpp":
		return "C++"
	case "cs", "csharp", "c#":
		return "C#"
	case "java":
		return "Java"
	case "kt", "kotlin":
		return "Kotlin"
	case "swift":
		return "Swift"
	case "dart":
		return "Dart"
	case "rb", "ruby":
		return "Ruby"
	case "php":
		return "PHP"
	case "lua":
		return "Lua"
	case "sh", "bash", "zsh", "shell":
		return "Shell"
	case "json", "jsonc":
		return "JSON"
	case "yaml", "yml":
		return "YAML"
	case "toml":
		return "TOML"
	case "sql":
		return "SQL"
	case "html", "htm":
		return "HTML"
	case "css":
		return "CSS"
	case "md", "markdown":
		return "Markdown"
	case "xml":
		return "XML"
	case "mermaid":
		return "Mermaid"
	default:
		return trimmed
	}
}

func expandTabsToSpaces(line string, startCol int) (string, int) {
	if !strings.ContainsRune(line, '\t') {
		return line, startCol + len(line)
	}
	var sb strings.Builder
	sb.Grow(len(line) + 8)
	col := startCol
	for _, r := range line {
		if r == '\t' {
			spaces := 4 - (col % 4)
			for range spaces {
				sb.WriteByte(' ')
			}
			col += spaces
		} else {
			sb.WriteRune(r)
			col++
		}
	}
	return sb.String(), col
}

func normalizeCodeTokenLines(in [][]CodeToken) [][]CodeToken {
	if len(in) == 0 {
		return nil
	}
	// If LexCode returned multiple line slices where each line's final token has a trailing '\n',
	// strip that single line-ending '\n' first so we don't double-count lines.
	cleaned := make([][]CodeToken, len(in))
	hasInternalNewline := false
	for i, row := range in {
		rowCopy := make([]CodeToken, 0, len(row))
		for j, tok := range row {
			txt := strings.ReplaceAll(tok.Text, "\r", "")
			if len(in) > 1 && j == len(row)-1 && strings.HasSuffix(txt, "\n") {
				txt = txt[:len(txt)-1]
			}
			if strings.ContainsRune(txt, '\n') {
				hasInternalNewline = true
			}
			tok.Text = txt
			rowCopy = append(rowCopy, tok)
		}
		cleaned[i] = rowCopy
	}
	if !hasInternalNewline {
		return cleaned
	}
	var out [][]CodeToken
	for _, row := range cleaned {
		var cur []CodeToken
		for _, tok := range row {
			parts := strings.Split(tok.Text, "\n")
			for pi, part := range parts {
				if pi > 0 {
					out = append(out, cur)
					cur = nil
				}
				if part != "" {
					sub := tok
					sub.Text = part
					cur = append(cur, sub)
				}
			}
		}
		out = append(out, cur)
	}
	return out
}

func (e *exporter) renderCenteredDiagramParagraph(rm *RenderedMedia, availWidthDxa, baseIndentDxa int, rels *relsTable, alt string) (string, bool) {
	maxWidthDIP := float32(max(720, availWidthDxa-baseIndentDxa)) / dxaPerDIP
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		hasBefore:  true,
		beforeDxa:  100,
		hasAfter:   true,
		afterDxa:   120,
		hasIndLeft: baseIndentDxa > 0,
		indLeftDxa: baseIndentDxa,
		align:      "center",
	})
	if !e.writeInlineDrawing(&p, rm, rels, 0, 0, maxWidthDIP, false, alt) {
		return "", false
	}
	p.WriteString(`</w:p>`)
	return p.String(), true
}

func (e *exporter) renderCodeBlock(bw *blockWriter, b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable) {
	src := b.Text()
	indDxa := baseIndentDxa + b.Indent*360

	if isWhiteboardCodeLang(b.Language) {
		if e.opts.RenderWhiteboardPNG != nil {
			if rm, err := e.opts.RenderWhiteboardPNG(src, false); err == nil && rm != nil && len(rm.Data) > 0 {
				if pXML, ok := e.renderCenteredDiagramParagraph(rm, availWidthDxa, indDxa, rels, i18n.T("白板")); ok {
					bw.writeParagraph(pXML)
					return
				}
			}
		}
	}

	if isMermaidCodeLang(b.Language) {
		if e.opts.RenderMermaidPNG != nil {
			if rm, err := e.opts.RenderMermaidPNG(src); err == nil && rm != nil && len(rm.Data) > 0 {
				if pXML, ok := e.renderCenteredDiagramParagraph(rm, availWidthDxa, indDxa, rels, "Mermaid"); ok {
					bw.writeParagraph(pXML)
					return
				}
			}
		}
	}

	tblW := max(1440, availWidthDxa-indDxa)
	bdrHex := hexRGB(e.pal.CodeBorder)
	hdrFillHex := hexRGB(e.pal.CodeHeader)
	bodyFillHex := hexRGB(e.pal.CodeFill)
	mutedHex := hexRGB(e.pal.TextMuted)
	codeTextHex := hexRGB(e.pal.Text)

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	writeBorderEdge(&buf, "top", borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	writeBorderEdge(&buf, "left", borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	writeBorderEdge(&buf, "bottom", borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	writeBorderEdge(&buf, "right", borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	writeBorderEdge(&buf, "insideH", borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	writeBorderEdge(&buf, "insideV", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`</w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblGrid><w:gridCol w:w="%d"/></w:tblGrid>`, tblW)

	// Header row with language label
	label := codeLanguageLabel(b.Language)
	buf.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, tblW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, hdrFillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="80" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="80" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`</w:tcPr><w:p>`)
	writePPr(&buf, paraProps{keepNext: true, hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 0, lineDxa: 240})
	writeStyledTextRun(&buf, label, runProps{
		bold:     true,
		noProof:  true,
		colorHex: mutedHex,
		szHalfPt: 18,
	})
	buf.WriteString(`</w:p></w:tc></w:tr>`)

	// Body row with syntax-highlighted monospace lines
	buf.WriteString(`<w:tr><w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, tblW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, bodyFillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="120" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="120" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`</w:tcPr>`)

	normSrc := strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	var tokLines [][]CodeToken
	if e.opts.LexCode != nil {
		tokLines = normalizeCodeTokenLines(e.opts.LexCode(normSrc, b.Language))
	}
	if len(tokLines) == 0 {
		rawLines := strings.Split(normSrc, "\n")
		tokLines = make([][]CodeToken, len(rawLines))
		for li, rl := range rawLines {
			tokLines[li] = []CodeToken{{Text: rl}}
		}
	}

	cellBW := &blockWriter{}
	for _, lineToks := range tokLines {
		var p bytes.Buffer
		p.WriteString(`<w:p>`)
		writePPr(&p, paraProps{
			hasBefore: true,
			beforeDxa: 0,
			hasAfter:  true,
			afterDxa:  0,
			lineDxa:   240,
		})
		col := 0
		emittedAny := false
		for _, tok := range lineToks {
			expanded, nextCol := expandTabsToSpaces(tok.Text, col)
			col = nextCol
			cleaned := sanitizeXMLText(strings.ReplaceAll(expanded, document.InlineImagePlaceholder, ""), true)
			if cleaned == "" {
				continue
			}
			colHex := codeTextHex
			if tok.HasCol {
				colHex = hexRGB(tok.Color)
			}
			rp := runProps{
				monospace:  true,
				fontFamily: e.opts.CodeFontFamily,
				bold:       tok.Bold,
				italic:     tok.Italic,
				noProof:    true,
				colorHex:   colHex,
				szHalfPt:   19,
			}
			p.WriteString(`<w:r>`)
			writeRPr(&p, rp)
			p.WriteString(`<w:t xml:space="preserve">`)
			p.WriteString(xmlEscape(cleaned))
			p.WriteString(`</w:t></w:r>`)
			emittedAny = true
		}
		if !emittedAny {
			// Preserve exact empty line vertical metrics inside code block
			p.WriteString(`<w:r>`)
			writeRPr(&p, runProps{monospace: true, fontFamily: e.opts.CodeFontFamily, noProof: true, szHalfPt: 19})
			p.WriteString(`<w:t xml:space="preserve"> </w:t></w:r>`)
		}
		p.WriteString(`</w:p>`)
		cellBW.writeParagraph(p.String())
	}
	cellBW.ensureEndsWithParagraph()
	buf.Write(cellBW.buf.Bytes())
	buf.WriteString(`</w:tc></w:tr></w:tbl>`)
	bw.writeTable(buf.String())
}

func (e *exporter) renderMathBlock(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable) string {
	src := strings.TrimSpace(b.Text())
	indDxa := baseIndentDxa + b.Indent*360

	if src != "" && e.opts.MathOMML != nil {
		if rawOMML, err := e.opts.MathOMML(src, true); err == nil {
			if norm, ok := normalizeDisplayOMML(rawOMML); ok {
				var p bytes.Buffer
				p.WriteString(`<w:p>`)
				writePPr(&p, paraProps{
					hasBefore:  true,
					beforeDxa:  120,
					hasAfter:   true,
					afterDxa:   120,
					hasIndLeft: indDxa > 0,
					indLeftDxa: indDxa,
					align:      "center",
				})
				p.WriteString(norm)
				p.WriteString(`</w:p>`)
				return p.String()
			}
		}
	}

	if src != "" && e.opts.RenderMathPNG != nil {
		if rm, err := e.opts.RenderMathPNG(src, true); err == nil && rm != nil && len(rm.Data) > 0 {
			if pXML, ok := e.renderCenteredDiagramParagraph(rm, availWidthDxa, indDxa, rels, src); ok {
				return pXML
			}
		}
	}

	// Fallback monospace centered block
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		shdFill:    hexRGB(e.pal.CodeFill),
		hasBefore:  true,
		beforeDxa:  100,
		hasAfter:   true,
		afterDxa:   100,
		hasIndLeft: indDxa > 0,
		indLeftDxa: indDxa,
		align:      "center",
	})
	writeStyledTextRun(&p, src, runProps{
		monospace: true,
		noProof:   true,
		colorHex:  hexRGB(e.pal.Text),
		szHalfPt:  21,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

// distributeWidthsDxa converts proportional float32 weights (or equal weights
// when widths is empty/mismatched) into positive integer dxa column widths
// summing to EXACTLY totalDxa.
func distributeWidthsDxa(widths []float32, count int, totalDxa int) []int {
	if count <= 0 {
		return nil
	}
	if totalDxa < count {
		totalDxa = count
	}
	out := make([]int, count)
	if count == 1 {
		out[0] = totalDxa
		return out
	}

	minCol := min(180, totalDxa/count)
	var sumW float64
	validWeights := len(widths) == count
	if validWeights {
		for _, w := range widths {
			if !(w > 0) || math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
				validWeights = false
				break
			}
			sumW += float64(w)
		}
		if sumW <= 0 {
			validWeights = false
		}
	}

	assigned := 0
	for i := 0; i < count; i++ {
		var share float64
		if validWeights {
			share = float64(totalDxa) * float64(widths[i]) / sumW
		} else {
			share = float64(totalDxa) / float64(count)
		}
		w := max(minCol, int(math.Floor(share)))
		out[i] = w
		assigned += w
	}

	diff := totalDxa - assigned
	for diff > 0 {
		for i := 0; i < count && diff > 0; i++ {
			out[i]++
			diff--
		}
	}
	for diff < 0 {
		progressed := false
		for i := count - 1; i >= 0 && diff < 0; i-- {
			if out[i] > minCol {
				out[i]--
				diff++
				progressed = true
			}
		}
		if !progressed {
			for i := count - 1; i >= 0 && diff < 0; i-- {
				if out[i] > 1 {
					out[i]--
					diff++
				}
			}
			break
		}
	}
	return out
}

type tableCellPlacementKind uint8

const (
	cellAnchor tableCellPlacementKind = iota
	cellHorizontalOmit
	cellVerticalContinue
)

type tableCellPlacement struct {
	kind      tableCellPlacementKind
	cell      *document.Block
	colSpan   int
	rowSpan   int
	anchorRow int
}

func (e *exporter) renderTableBlock(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) string {
	numRows := len(b.Children)
	numCols := 0
	for _, r := range b.Children {
		if r != nil && len(r.Children) > numCols {
			numCols = len(r.Children)
		}
	}
	if numRows == 0 || numCols == 0 {
		numRows, numCols = 1, 1
	}

	indDxa := baseIndentDxa + b.Indent*360
	tblW := max(numCols*180, availWidthDxa-indDxa)
	colWidths := distributeWidthsDxa(b.Widths, numCols, tblW)

	// Build exact 2D placement matrix honoring document.CoveredCells & document.Span
	grid := make([][]tableCellPlacement, numRows)
	visited := make([][]bool, numRows)
	for r := range numRows {
		grid[r] = make([]tableCellPlacement, numCols)
		visited[r] = make([]bool, numCols)
	}

	for r := 0; r < numRows; r++ {
		var rowBlock *document.Block
		if r < len(b.Children) {
			rowBlock = b.Children[r]
		}
		for c := 0; c < numCols; c++ {
			if visited[r][c] {
				continue
			}
			var cell *document.Block
			if rowBlock != nil && c < len(rowBlock.Children) {
				cell = rowBlock.Children[c]
			}
			cols, rows := 1, 1
			if cell != nil {
				cols, rows = document.Span(cell)
			}
			cols = min(cols, numCols-c)
			for dc := 1; dc < cols; dc++ {
				if visited[r][c+dc] {
					cols = dc
					break
				}
			}
			rows = min(rows, numRows-r)
			for dr := 1; dr < rows; dr++ {
				conflict := false
				for dc := 0; dc < cols; dc++ {
					if visited[r+dr][c+dc] {
						conflict = true
						break
					}
				}
				if conflict {
					rows = dr
					break
				}
			}

			grid[r][c] = tableCellPlacement{
				kind:      cellAnchor,
				cell:      cell,
				colSpan:   cols,
				rowSpan:   rows,
				anchorRow: r,
			}
			for dr := 0; dr < rows; dr++ {
				for dc := 0; dc < cols; dc++ {
					visited[r+dr][c+dc] = true
					if dr == 0 && dc > 0 {
						grid[r][c+dc] = tableCellPlacement{kind: cellHorizontalOmit}
					} else if dr > 0 && dc == 0 {
						grid[r+dr][c] = tableCellPlacement{
							kind:      cellVerticalContinue,
							cell:      cell,
							colSpan:   cols,
							anchorRow: r,
						}
					} else if dr > 0 && dc > 0 {
						grid[r+dr][c+dc] = tableCellPlacement{kind: cellHorizontalOmit}
					}
				}
			}
		}
	}

	bdrHex := hexRGB(e.pal.Border)
	hdrHex := hexRGB(e.pal.TableHeader)

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	for _, edge := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		writeBorderEdge(&buf, edge, borderSpec{val: "single", sz: 4, space: 0, color: bdrHex})
	}
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`<w:tblCellMar><w:top w:w="100" w:type="dxa"/><w:left w:w="140" w:type="dxa"/><w:bottom w:w="100" w:type="dxa"/><w:right w:w="140" w:type="dxa"/></w:tblCellMar>`)
	buf.WriteString(`<w:tblLook w:val="04A0" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/>`)
	buf.WriteString(`</w:tblPr>`)

	buf.WriteString(`<w:tblGrid>`)
	for _, cw := range colWidths {
		fmt.Fprintf(&buf, `<w:gridCol w:w="%d"/>`, cw)
	}
	buf.WriteString(`</w:tblGrid>`)

	for r := 0; r < numRows; r++ {
		buf.WriteString(`<w:tr>`)
		if r == 0 {
			buf.WriteString(`<w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>`)
		} else {
			buf.WriteString(`<w:trPr><w:cantSplit/></w:trPr>`)
		}

		for c := 0; c < numCols; c++ {
			pl := grid[r][c]
			if pl.kind == cellHorizontalOmit {
				continue
			}
			spanW := 0
			for dc := 0; dc < pl.colSpan; dc++ {
				spanW += colWidths[c+dc]
			}

			shdHex := ""
			if pl.cell != nil && pl.cell.Background != "" {
				shdHex = e.blockFillHex(pl.cell.Background)
			} else if pl.anchorRow == 0 {
				shdHex = hdrHex
			}

			buf.WriteString(`<w:tc><w:tcPr>`)
			fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, spanW)
			if pl.colSpan > 1 {
				fmt.Fprintf(&buf, `<w:gridSpan w:val="%d"/>`, pl.colSpan)
			}
			if pl.kind == cellVerticalContinue {
				buf.WriteString(`<w:vMerge/>`)
			} else if pl.rowSpan > 1 {
				buf.WriteString(`<w:vMerge w:val="restart"/>`)
			}
			if shdHex != "" {
				fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, shdHex)
			}
			buf.WriteString(`<w:vAlign w:val="center"/>`)
			buf.WriteString(`</w:tcPr>`)

			if pl.kind == cellVerticalContinue {
				buf.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/></w:pPr></w:p>`)
			} else {
				cellBW := &blockWriter{}
				var p bytes.Buffer
				p.WriteString(`<w:p>`)
				cellAlign := ""
				if pl.cell != nil {
					cellAlign = pl.cell.Align
				}
				writePPr(&p, paraProps{
					hasBefore: true,
					beforeDxa: 0,
					hasAfter:  true,
					afterDxa:  0,
					lineDxa:   260,
					align:     cellAlign,
				})
				if pl.cell != nil {
					e.renderInlineRuns(&p, pl.cell.Runs, inlineContext{
						rels:        rels,
						inFootnote:  inFootnote,
						maxWidthDIP: float32(max(240, spanW-280)) / dxaPerDIP,
						defaultBold: r == 0,
					})
				}
				p.WriteString(`</w:p>`)
				cellBW.writeParagraph(p.String())
				cellBW.ensureEndsWithParagraph()
				buf.Write(cellBW.buf.Bytes())
			}
			buf.WriteString(`</w:tc>`)
		}
		buf.WriteString(`</w:tr>`)
	}
	buf.WriteString(`</w:tbl>`)
	return buf.String()
}

func (e *exporter) renderLayoutTable(b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) (string, error) {
	cols := b.Children
	quoted := b.Kind == "blockquote"
	if quoted {
		// One cell gives all child paragraphs and lists a continuous left border.
		cols = []*document.Block{b}
	}
	n := len(cols)
	if n == 0 {
		return `<w:tbl><w:tblPr><w:tblW w:w="9072" w:type="dxa"/></w:tblPr><w:tblGrid><w:gridCol w:w="9072"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="9072" w:type="dxa"/></w:tcPr><w:p/></w:tc></w:tr></w:tbl>`, nil
	}

	indDxa := baseIndentDxa + b.Indent*360
	tblW := max(n*720, availWidthDxa-indDxa)
	colWidths := distributeWidthsDxa(b.Widths, n, tblW)

	// 24 DIP = 360 dxa total gutter between adjacent columns (180 dxa half-gutter on inner cell edges)
	const halfGutterDxa = 180

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	for _, edge := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		border := borderSpec{val: "none", color: "auto"}
		if quoted && edge == "left" {
			border = borderSpec{val: "single", sz: 18, color: hexRGB(e.pal.QuoteBar)}
		}
		writeBorderEdge(&buf, edge, border)
	}
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`<w:tblCellMar><w:top w:w="60" w:type="dxa"/><w:left w:w="0" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar>`)
	buf.WriteString(`</w:tblPr>`)

	buf.WriteString(`<w:tblGrid>`)
	for _, cw := range colWidths {
		fmt.Fprintf(&buf, `<w:gridCol w:w="%d"/>`, cw)
	}
	buf.WriteString(`</w:tblGrid>`)

	buf.WriteString(`<w:tr>`)
	for ci, col := range cols {
		cw := colWidths[ci]
		leftMar, rightMar := 0, 0
		if quoted {
			leftMar = 240
		} else if n > 1 {
			if ci > 0 {
				leftMar = halfGutterDxa
			}
			if ci < n-1 {
				rightMar = halfGutterDxa
			}
		}
		innerAvailDxa := max(360, cw-leftMar-rightMar)

		buf.WriteString(`<w:tc><w:tcPr>`)
		fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, cw)
		fmt.Fprintf(&buf, `<w:tcMar><w:top w:w="60" w:type="dxa"/><w:left w:w="%d" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:right w:w="%d" w:type="dxa"/></w:tcMar>`,
			leftMar, rightMar)
		buf.WriteString(`<w:vAlign w:val="top"/>`)
		buf.WriteString(`</w:tcPr>`)

		cellBW := &blockWriter{}
		if col != nil && len(col.Children) > 0 {
			if err := e.renderBlocks(cellBW, col.Children, innerAvailDxa, 0, rels, inFootnote); err != nil {
				return "", err
			}
		}
		// Enforce strict OOXML rule: EVERY <w:tc> contains <w:p> and its LAST child is <w:p>!
		cellBW.ensureEndsWithParagraph()
		buf.Write(cellBW.buf.Bytes())
		buf.WriteString(`</w:tc>`)
	}
	buf.WriteString(`</w:tr></w:tbl>`)
	return buf.String(), nil
}

func isWhiteboardFileURL(raw string) bool {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := url.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	return (len(low) > len(".excalidraw.svg") && strings.HasSuffix(low, ".excalidraw.svg")) ||
		(len(low) > len(".excalidraw") && strings.HasSuffix(low, ".excalidraw"))
}

func isPDFFileURL(raw string) bool {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := url.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	return len(low) > len(".pdf") && strings.HasSuffix(low, ".pdf")
}

func isBookOrHTMLURL(raw string) (isEPUB bool, ok bool) {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := url.PathUnescape(clean); err == nil {
		clean = dec
	}
	low := strings.ToLower(path.Base(strings.ReplaceAll(clean, `\`, "/")))
	if len(low) > len(".epub") && strings.HasSuffix(low, ".epub") {
		return true, true
	}
	if (len(low) > len(".html") && strings.HasSuffix(low, ".html")) ||
		(len(low) > len(".htm") && strings.HasSuffix(low, ".htm")) {
		return false, true
	}
	return false, false
}

func (e *exporter) renderImageBlock(bw *blockWriter, b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) error {
	indDxa := baseIndentDxa + b.Indent*360
	align := b.Align
	if align == "" {
		align = "center"
	}
	maxWidthDIP := float32(max(720, availWidthDxa-indDxa)) / dxaPerDIP

	// 1. Note Section Embed: ![[note#sec]]
	if _, _, isSec := wiki.ParseSectionRef(b.URL); isSec {
		return e.renderNoteSectionEmbed(bw, b, availWidthDxa, indDxa, rels, inFootnote)
	}

	// 2. Whiteboard File Embed: .excalidraw.svg / .excalidraw
	if isWhiteboardFileURL(b.URL) {
		if e.opts.RenderWhiteboardPNG != nil {
			if rm, err := e.opts.RenderWhiteboardPNG(b.URL, true); err == nil && rm != nil && len(rm.Data) > 0 {
				if e.emitBlockPictureAndCaption(bw, rm, b, align, indDxa, maxWidthDIP, rels, inFootnote, cleanResourceName(b.URL)) {
					return nil
				}
			}
		}
		bw.writeTable(e.renderInfoCard("🎨", cleanResourceName(b.URL), b.URL, availWidthDxa, indDxa, rels))
		return nil
	}

	// 3. PDF Embed: .pdf
	if isPDFFileURL(b.URL) {
		if e.opts.RenderPDFPreviewPNG != nil {
			if rm, label, err := e.opts.RenderPDFPreviewPNG(b.URL); err == nil && rm != nil && len(rm.Data) > 0 {
				alt := strings.TrimSpace(label)
				if alt == "" {
					alt = cleanResourceName(b.URL)
				}
				if e.emitBlockPicture(bw, rm, b.ImageWidth, b.ImageHeight, align, indDxa, maxWidthDIP, rels, alt) {
					capText := strings.TrimSpace(b.VisibleText())
					if capText != "" {
						bw.writeParagraph(e.renderCaptionRuns(b.Runs, align, indDxa, maxWidthDIP, rels, inFootnote))
					} else if strings.TrimSpace(label) != "" {
						bw.writeParagraph(e.renderCaptionRuns([]document.Run{{Text: label}}, align, indDxa, maxWidthDIP, rels, inFootnote))
					}
					return nil
				}
			} else if strings.TrimSpace(label) != "" {
				bw.writeTable(e.renderInfoCard("📄", label, b.URL, availWidthDxa, indDxa, rels))
				return nil
			}
		}
		title := strings.TrimSpace(b.VisibleText())
		if title == "" {
			title = cleanResourceName(b.URL)
		}
		bw.writeTable(e.renderInfoCard("📄", title, b.URL, availWidthDxa, indDxa, rels))
		return nil
	}

	// 4. Book / HTML Embed: .epub / .html / .htm
	if isEPUB, isBook := isBookOrHTMLURL(b.URL); isBook {
		icon := "🌐"
		if isEPUB {
			icon = "📖"
		}
		title := strings.TrimSpace(b.VisibleText())
		if title == "" {
			title = cleanResourceName(b.URL)
		}
		bw.writeTable(e.renderInfoCard(icon, title, b.URL, availWidthDxa, indDxa, rels))
		return nil
	}

	// 5. Standard Image
	if e.opts.LoadImage != nil {
		if rm, err := e.opts.LoadImage(b.URL); err == nil && rm != nil && len(rm.Data) > 0 {
			if e.emitBlockPictureAndCaption(bw, rm, b, align, indDxa, maxWidthDIP, rels, inFootnote, b.VisibleText()) {
				return nil
			}
		}
	}

	// Fallback if image could not be loaded so caption / alt text is never lost
	fallbackTitle := strings.TrimSpace(b.VisibleText())
	if fallbackTitle == "" {
		fallbackTitle = cleanResourceName(b.URL)
	}
	if fallbackTitle == "" {
		fallbackTitle = i18n.T("图片")
	}
	bw.writeTable(e.renderInfoCard("🖼️", fallbackTitle, b.URL, availWidthDxa, indDxa, rels))
	return nil
}

func (e *exporter) emitBlockPicture(bw *blockWriter, rm *RenderedMedia, reqW, reqH float32, align string, indDxa int, maxWidthDIP float32, rels *relsTable, alt string) bool {
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		hasBefore:  true,
		beforeDxa:  100,
		hasAfter:   true,
		afterDxa:   60,
		hasIndLeft: indDxa > 0,
		indLeftDxa: indDxa,
		align:      align,
	})
	if !e.writeInlineDrawing(&p, rm, rels, reqW, reqH, maxWidthDIP, false, alt) {
		return false
	}
	p.WriteString(`</w:p>`)
	bw.writeParagraph(p.String())
	return true
}

func (e *exporter) emitBlockPictureAndCaption(bw *blockWriter, rm *RenderedMedia, b *document.Block, align string, indDxa int, maxWidthDIP float32, rels *relsTable, inFootnote bool, alt string) bool {
	if !e.emitBlockPicture(bw, rm, b.ImageWidth, b.ImageHeight, align, indDxa, maxWidthDIP, rels, alt) {
		return false
	}
	if strings.TrimSpace(b.VisibleText()) != "" {
		bw.writeParagraph(e.renderCaptionRuns(b.Runs, align, indDxa, maxWidthDIP, rels, inFootnote))
	}
	return true
}

func (e *exporter) renderCaptionRuns(runs []document.Run, align string, indDxa int, maxWidthDIP float32, rels *relsTable, inFootnote bool) string {
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		style:      "Caption",
		hasBefore:  true,
		beforeDxa:  20,
		hasAfter:   true,
		afterDxa:   120,
		lineDxa:    240,
		hasIndLeft: indDxa > 0,
		indLeftDxa: indDxa,
		align:      align,
	})
	e.renderInlineRuns(&p, runs, inlineContext{
		rels:            rels,
		inFootnote:      inFootnote,
		maxWidthDIP:     maxWidthDIP,
		defaultColorHex: hexRGB(e.pal.TextMuted),
		defaultSzHalfPt: 19,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderInfoCard(icon, title, rawURL string, availWidthDxa, indDxa int, rels *relsTable) string {
	tblW := max(1440, availWidthDxa-indDxa)
	bdrHex := hexRGB(e.pal.Border)
	fillHex := hexRGB(e.pal.CodeFill)

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	for _, edge := range []string{"top", "left", "bottom", "right"} {
		writeBorderEdge(&buf, edge, borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	}
	writeBorderEdge(&buf, "insideH", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	writeBorderEdge(&buf, "insideV", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`</w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblGrid><w:gridCol w:w="%d"/></w:tblGrid>`, tblW)

	buf.WriteString(`<w:tr><w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, tblW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, fillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="120" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="120" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`</w:tcPr><w:p>`)
	writePPr(&buf, paraProps{hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 40, lineDxa: 260})
	writeStyledTextRun(&buf, icon+" "+title, runProps{
		bold:     true,
		colorHex: hexRGB(e.pal.Text),
		szHalfPt: 21,
	})
	buf.WriteString(`</w:p>`)

	if trimmed := strings.TrimSpace(rawURL); trimmed != "" && trimmed != title {
		buf.WriteString(`<w:p>`)
		writePPr(&buf, paraProps{hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 0, lineDxa: 240})
		lKind, lTarget := classifyLink(trimmed)
		if lKind == "external" {
			rID := rels.addExternalHyperlink(lTarget)
			fmt.Fprintf(&buf, `<w:hyperlink r:id="%s" w:history="1">`, xmlAttr(rID))
			writeStyledTextRun(&buf, trimmed, runProps{
				colorHex: hexRGB(e.pal.Accent),
				uVal:     "single",
				szHalfPt: 18,
			})
			buf.WriteString(`</w:hyperlink>`)
		} else {
			writeStyledTextRun(&buf, trimmed, runProps{
				colorHex: hexRGB(e.pal.TextMuted),
				szHalfPt: 18,
			})
		}
		buf.WriteString(`</w:p>`)
	}
	buf.WriteString(`</w:tc></w:tr></w:tbl>`)
	return buf.String()
}

func (e *exporter) renderNoteSectionEmbed(bw *blockWriter, b *document.Block, availWidthDxa, indDxa int, rels *relsTable, inFootnote bool) error {
	ref := strings.TrimSpace(b.URL)
	if e.noteDepth >= 8 || e.visitedNotes[ref] {
		bw.writeTable(e.renderInfoCard("📌", ref, i18n.T("章节引用循环或层数过深"), availWidthDxa, indDxa, rels))
		return nil
	}
	if e.opts.LoadNoteSection == nil {
		bw.writeTable(e.renderInfoCard("📌", ref, "", availWidthDxa, indDxa, rels))
		return nil
	}

	secDoc, secTitle, err := e.opts.LoadNoteSection(ref)
	if err != nil || secDoc == nil {
		msg := i18n.T("无法读取引用章节")
		if err != nil {
			msg = err.Error()
		}
		bw.writeTable(e.renderInfoCard("📌", ref, msg, availWidthDxa, indDxa, rels))
		return nil
	}

	headerLabel := strings.TrimSpace(secTitle)
	if headerLabel == "" {
		headerLabel = ref
	}

	tblW := max(1440, availWidthDxa-indDxa)
	bdrHex := hexRGB(e.pal.CodeBorder)
	hdrFillHex := hexRGB(e.pal.CodeHeader)

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	for _, edge := range []string{"top", "left", "bottom", "right", "insideH"} {
		writeBorderEdge(&buf, edge, borderSpec{val: "single", sz: 6, space: 0, color: bdrHex})
	}
	writeBorderEdge(&buf, "insideV", borderSpec{val: "none", sz: 0, space: 0, color: "auto"})
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`</w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblGrid><w:gridCol w:w="%d"/></w:tblGrid>`, tblW)

	// Header row
	buf.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, tblW)
	fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, hdrFillHex)
	buf.WriteString(`<w:tcMar><w:top w:w="80" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="80" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`</w:tcPr><w:p>`)
	writePPr(&buf, paraProps{keepNext: true, hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 0, lineDxa: 240})
	writeStyledTextRun(&buf, "📌 "+headerLabel, runProps{
		bold:     true,
		colorHex: hexRGB(e.pal.TextMuted),
		szHalfPt: 19,
	})
	buf.WriteString(`</w:p></w:tc></w:tr>`)

	// Body row
	buf.WriteString(`<w:tr><w:tc><w:tcPr>`)
	fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, tblW)
	buf.WriteString(`<w:tcMar><w:top w:w="120" w:type="dxa"/><w:left w:w="180" w:type="dxa"/><w:bottom w:w="120" w:type="dxa"/><w:right w:w="180" w:type="dxa"/></w:tcMar>`)
	buf.WriteString(`</w:tcPr>`)

	e.visitedNotes[ref] = true
	e.noteDepth++
	e.collectFootnotes(secDoc.Blocks)
	cellBW := &blockWriter{}
	renderErr := e.renderBlocks(cellBW, secDoc.Blocks, max(720, tblW-360), 0, rels, inFootnote)
	e.noteDepth--
	delete(e.visitedNotes, ref)
	if renderErr != nil {
		return renderErr
	}

	cellBW.ensureEndsWithParagraph()
	buf.Write(cellBW.buf.Bytes())
	buf.WriteString(`</w:tc></w:tr></w:tbl>`)
	bw.writeTable(buf.String())
	return nil
}

type databaseEmbedHeader struct {
	Target string `json:"target"`
	Title  string `json:"title"`
	Name   string `json:"name"`
	View   string `json:"view"`
}

// parseDatabaseRawBlock parses both ArcMD's production <!-- arcmd-db:view ... -->
// and <!-- arcmd-database ... --> amphibious Markdown pipe-table snapshots.
func parseDatabaseRawBlock(raw string) (title string, rows [][][]document.Run, ok bool) {
	norm := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"))
	var prefix string
	switch {
	case strings.HasPrefix(norm, "<!-- arcmd-db:view"):
		prefix = "<!-- arcmd-db:view"
	case strings.HasPrefix(norm, "<!-- arcmd-database"):
		prefix = "<!-- arcmd-database"
	default:
		return "", nil, false
	}
	endOpenRel := strings.Index(norm[len(prefix):], "-->")
	if endOpenRel < 0 {
		return "", nil, false
	}
	openEnd := len(prefix) + endOpenRel + 3
	payload := strings.TrimSpace(norm[len(prefix) : openEnd-3])

	var hdr databaseEmbedHeader
	if payload != "" {
		if strings.HasPrefix(payload, "{") {
			_ = json.Unmarshal([]byte(payload), &hdr)
		} else {
			// Also accept simple key="value" attributes inside <!-- arcmd-database title="..." -->
			for _, field := range strings.Fields(payload) {
				k, v, hasEq := strings.Cut(field, "=")
				if !hasEq {
					continue
				}
				v = strings.Trim(v, `"'`)
				switch strings.ToLower(k) {
				case "title", "name":
					hdr.Title = v
				case "target":
					hdr.Target = v
				}
			}
		}
	}

	body := strings.TrimSpace(norm[openEnd:])
	for _, closeTag := range []string{"<!-- /arcmd-db:view -->", "<!-- /arcmd-database -->"} {
		if strings.HasSuffix(body, closeTag) {
			body = strings.TrimSpace(body[:len(body)-len(closeTag)])
		}
	}

	switch {
	case strings.TrimSpace(hdr.Title) != "":
		title = strings.TrimSpace(hdr.Title)
	case strings.TrimSpace(hdr.Name) != "":
		title = strings.TrimSpace(hdr.Name)
	case strings.TrimSpace(hdr.Target) != "":
		base := path.Base(strings.ReplaceAll(strings.TrimSpace(hdr.Target), `\`, "/"))
		base = strings.TrimSuffix(base, ".db.md")
		base = strings.TrimSuffix(base, ".md")
		if base != "" && base != "." {
			title = base
		}
	}

	for _, line := range strings.Split(body, "\n") {
		tr := strings.TrimSpace(line)
		if !strings.HasPrefix(tr, "|") {
			continue
		}
		trimmed := strings.TrimSuffix(strings.TrimPrefix(tr, "|"), "|")
		cells := splitEscapedPipes(trimmed)
		if len(cells) == 0 || isPipeSeparatorRow(cells) {
			continue
		}
		rowRuns := make([][]document.Run, len(cells))
		for ci, rawCell := range cells {
			rowRuns[ci] = parsePipeCellRuns(rawCell)
		}
		rows = append(rows, rowRuns)
	}
	return title, rows, true
}

func splitEscapedPipes(s string) []string {
	var out []string
	var cur strings.Builder
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '|' {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	out = append(out, cur.String())
	return out
}

func isPipeSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		t := strings.TrimSpace(c)
		if t == "" || strings.Trim(t, "-:") != "" || !strings.Contains(t, "-") {
			return false
		}
	}
	return true
}

func parsePipeCellRuns(raw string) []document.Run {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "<br>", "\n"))
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	if s == "" {
		return nil
	}
	// Parse Markdown inline [label](url) links inside database snapshot cells
	var runs []document.Run
	cursor := 0
	for cursor < len(s) {
		openIdx := strings.IndexByte(s[cursor:], '[')
		if openIdx < 0 {
			runs = append(runs, document.Run{Text: s[cursor:]})
			break
		}
		openAbs := cursor + openIdx
		midRel := strings.Index(s[openAbs:], "](")
		if midRel <= 1 {
			runs = append(runs, document.Run{Text: s[cursor : openAbs+1]})
			cursor = openAbs + 1
			continue
		}
		midAbs := openAbs + midRel
		closeRel := strings.IndexByte(s[midAbs+2:], ')')
		if closeRel < 0 {
			runs = append(runs, document.Run{Text: s[cursor:]})
			break
		}
		closeAbs := midAbs + 2 + closeRel
		if openAbs > cursor {
			runs = append(runs, document.Run{Text: s[cursor:openAbs]})
		}
		label := s[openAbs+1 : midAbs]
		href := strings.TrimSpace(s[midAbs+2 : closeAbs])
		runs = append(runs, document.Run{Text: label, Style: document.Style{Link: href}})
		cursor = closeAbs + 1
	}
	return runs
}

func isStandaloneHTMLComment(s string) bool {
	rest := strings.TrimSpace(s)
	if rest == "" {
		return false
	}
	found := false
	for rest != "" {
		if !strings.HasPrefix(rest, "<!--") {
			return false
		}
		end := strings.Index(rest[4:], "-->")
		if end < 0 {
			return false
		}
		found = true
		rest = strings.TrimSpace(rest[4+end+3:])
	}
	return found
}

func (e *exporter) renderRawBlock(bw *blockWriter, b *document.Block, availWidthDxa, baseIndentDxa int, rels *relsTable, inFootnote bool) {
	raw := b.Text()
	indDxa := baseIndentDxa + b.Indent*360

	if title, rows, ok := parseDatabaseRawBlock(raw); ok {
		if title != "" {
			var p bytes.Buffer
			p.WriteString(`<w:p>`)
			writePPr(&p, paraProps{
				keepNext:   true,
				hasBefore:  true,
				beforeDxa:  120,
				hasAfter:   true,
				afterDxa:   60,
				hasIndLeft: indDxa > 0,
				indLeftDxa: indDxa,
			})
			writeStyledTextRun(&p, "🗃️ "+title, runProps{
				bold:     true,
				colorHex: hexRGB(e.pal.Text),
				szHalfPt: 22,
			})
			p.WriteString(`</w:p>`)
			bw.writeParagraph(p.String())
		}
		bw.writeTable(e.renderDatabaseTable(rows, availWidthDxa, indDxa, rels, inFootnote))
		return
	}

	if isStandaloneHTMLComment(raw) {
		return
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		shdFill:    hexRGB(e.pal.CodeFill),
		hasBefore:  true,
		beforeDxa:  60,
		hasAfter:   true,
		afterDxa:   80,
		hasIndLeft: indDxa > 0,
		indLeftDxa: indDxa,
	})
	writeStyledTextRun(&p, trimmed, runProps{
		monospace: true,
		noProof:   true,
		colorHex:  hexRGB(e.pal.TextMuted),
		szHalfPt:  19,
	})
	p.WriteString(`</w:p>`)
	bw.writeParagraph(p.String())
}

func (e *exporter) renderDatabaseTable(rows [][][]document.Run, availWidthDxa, indDxa int, rels *relsTable, inFootnote bool) string {
	numCols := 0
	for _, r := range rows {
		if len(r) > numCols {
			numCols = len(r)
		}
	}
	if numCols == 0 {
		numCols = 1
	}
	tblW := max(numCols*180, availWidthDxa-indDxa)
	colWidths := distributeWidthsDxa(nil, numCols, tblW)
	bdrHex := hexRGB(e.pal.Border)
	hdrHex := hexRGB(e.pal.TableHeader)

	var buf bytes.Buffer
	buf.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&buf, `<w:tblW w:w="%d" w:type="dxa"/>`, tblW)
	if indDxa > 0 {
		fmt.Fprintf(&buf, `<w:tblInd w:w="%d" w:type="dxa"/>`, indDxa)
	}
	buf.WriteString(`<w:tblBorders>`)
	for _, edge := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		writeBorderEdge(&buf, edge, borderSpec{val: "single", sz: 4, space: 0, color: bdrHex})
	}
	buf.WriteString(`</w:tblBorders>`)
	buf.WriteString(`<w:tblLayout w:type="fixed"/>`)
	buf.WriteString(`<w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:left w:w="120" w:type="dxa"/><w:bottom w:w="90" w:type="dxa"/><w:right w:w="120" w:type="dxa"/></w:tblCellMar>`)
	buf.WriteString(`</w:tblPr>`)

	buf.WriteString(`<w:tblGrid>`)
	for _, cw := range colWidths {
		fmt.Fprintf(&buf, `<w:gridCol w:w="%d"/>`, cw)
	}
	buf.WriteString(`</w:tblGrid>`)

	if len(rows) == 0 {
		buf.WriteString(`<w:tr><w:tc><w:tcPr>`)
		fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, colWidths[0])
		buf.WriteString(`</w:tcPr><w:p>`)
		writeStyledTextRun(&buf, i18n.T("暂无记录"), runProps{colorHex: hexRGB(e.pal.TextMuted), szHalfPt: 19})
		buf.WriteString(`</w:p></w:tc></w:tr></w:tbl>`)
		return buf.String()
	}

	for rIdx, row := range rows {
		buf.WriteString(`<w:tr>`)
		if rIdx == 0 {
			buf.WriteString(`<w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>`)
		} else {
			buf.WriteString(`<w:trPr><w:cantSplit/></w:trPr>`)
		}
		for cIdx := 0; cIdx < numCols; cIdx++ {
			cw := colWidths[cIdx]
			buf.WriteString(`<w:tc><w:tcPr>`)
			fmt.Fprintf(&buf, `<w:tcW w:w="%d" w:type="dxa"/>`, cw)
			if rIdx == 0 {
				fmt.Fprintf(&buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, hdrHex)
			}
			buf.WriteString(`<w:vAlign w:val="center"/>`)
			buf.WriteString(`</w:tcPr><w:p>`)
			writePPr(&buf, paraProps{hasBefore: true, beforeDxa: 0, hasAfter: true, afterDxa: 0, lineDxa: 240})
			if cIdx < len(row) && len(row[cIdx]) > 0 {
				e.renderInlineRuns(&buf, row[cIdx], inlineContext{
					rels:        rels,
					inFootnote:  inFootnote,
					maxWidthDIP: float32(max(240, cw-240)) / dxaPerDIP,
					defaultBold: rIdx == 0,
				})
			}
			buf.WriteString(`</w:p></w:tc>`)
		}
		buf.WriteString(`</w:tr>`)
	}
	buf.WriteString(`</w:tbl>`)
	return buf.String()
}

func (e *exporter) renderRule(baseIndentDxa int) string {
	var p bytes.Buffer
	p.WriteString(`<w:p>`)
	writePPr(&p, paraProps{
		bdrBottom: borderSpec{
			val:   "single",
			sz:    6,
			space: 1,
			color: hexRGB(e.pal.Border),
		},
		hasBefore:  true,
		beforeDxa:  120,
		hasAfter:   true,
		afterDxa:   120,
		hasIndLeft: baseIndentDxa > 0,
		indLeftDxa: baseIndentDxa,
	})
	p.WriteString(`</w:p>`)
	return p.String()
}

func (e *exporter) renderUnreferencedFootnotes(bw *blockWriter) error {
	var unref []*document.Block
	for _, fn := range e.footnoteOrder {
		if !e.footnoteRefSet[fn.NoteLabel] {
			unref = append(unref, fn)
		}
	}
	if len(unref) == 0 {
		return nil
	}
	bw.writeParagraph(e.renderRule(0))
	for _, fn := range unref {
		if err := e.checkCancelled(); err != nil {
			return err
		}
		var p bytes.Buffer
		p.WriteString(`<w:p>`)
		writePPr(&p, paraProps{
			style:     "FootnoteText",
			shdFill:   e.blockFillHex(fn.Background),
			hasBefore: true,
			beforeDxa: 20,
			hasAfter:  true,
			afterDxa:  60,
			lineDxa:   240,
			align:     fn.Align,
		})
		writeStyledTextRun(&p, "["+fn.NoteLabel+"] ", runProps{
			bold:     true,
			colorHex: hexRGB(e.pal.Accent),
			szHalfPt: 18,
		})
		e.renderInlineRuns(&p, fn.Runs, inlineContext{
			rels:            e.docRels,
			inFootnote:      false,
			maxWidthDIP:     float32(bodyWidthDxa) / dxaPerDIP,
			defaultSzHalfPt: 18,
		})
		p.WriteString(`</w:p>`)
		bw.writeParagraph(p.String())
	}
	return nil
}
