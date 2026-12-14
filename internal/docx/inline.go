package docx

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/wiki"
)

var defaultAnnotationColorName = map[string]string{
	"wavy":      "purple",
	"circle":    "blue",
	"highlight": "yellow",
	"underline": "purple",
	"line":      "gray",
	"dotted":    "gray",
	"double":    "green",
	"strike":    "red",
	"cross":     "red",
	"arrow":     "blue",
	"bracket":   "gray",
	"box":       "orange",
}

type inlineContext struct {
	rels            *relsTable
	inFootnote      bool
	maxWidthDIP     float32
	defaultBold     bool
	defaultColorHex string
	defaultSzHalfPt int
}

type inlineTokenKind uint8

const (
	tokMath inlineTokenKind = iota + 1
	tokFootnote
)

type scannedToken struct {
	start, end int // byte offsets in fullText
	kind       inlineTokenKind
	value      string // math expression or footnote label
}

func runDisallowsInlineSyntax(r document.Run) bool {
	return r.IsImage() || r.Style.Code || r.Style.Kbd || r.Style.Link != "" || r.Style.NoMath
}

func isInlineLineBreakAt(s string, i int) bool {
	return s[i] == '\n' || s[i] == '\r' || strings.HasPrefix(s[i:], "\u2028")
}

// scanBlockInlineTokens scans concatenated run text for inline $math$ and [^footnote]
// tokens across run boundaries, skipping disallowed runs (Code, Kbd, Link, NoMath, Image).
func (e *exporter) scanBlockInlineTokens(runs []document.Run, inFootnote bool) (string, []scannedToken) {
	if len(runs) == 0 {
		return "", nil
	}
	var sb strings.Builder
	var forbid [][2]int
	off := 0
	for _, r := range runs {
		txt := r.Text
		if r.IsImage() && txt == "" {
			txt = document.InlineImagePlaceholder
		}
		n := len(txt)
		if n > 0 && runDisallowsInlineSyntax(r) {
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
	if !strings.ContainsAny(s, "$[") {
		return s, nil
	}

	isForbidden := func(pos int) bool {
		if len(forbid) == 0 {
			return false
		}
		idx := sort.Search(len(forbid), func(i int) bool { return forbid[i][1] > pos })
		return idx < len(forbid) && pos >= forbid[idx][0]
	}

	var out []scannedToken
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
		// Inline footnote reference [^label]
		if !inFootnote && strings.HasPrefix(s[i:], "[^") {
			if closeRel := strings.IndexByte(s[i+2:], ']'); closeRel > 0 {
				z := i + 2 + closeRel + 1
				label := s[i+2 : z-1]
				if !strings.ContainsAny(label, " \t\r\n[]") && e.footnoteDefs[label] != nil {
					blocked := false
					for k := i; k < z; k++ {
						if isForbidden(k) {
							blocked = true
							break
						}
					}
					if !blocked {
						out = append(out, scannedToken{start: i, end: z, kind: tokFootnote, value: label})
						i = z
						continue
					}
				}
			}
		}
		// Inline math $expr$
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
		for z < len(s) && !isInlineLineBreakAt(s, z) {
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
		out = append(out, scannedToken{start: i, end: z + 1, kind: tokMath, value: s[i+1 : z]})
		i = z + 1
	}
	return s, out
}

type segKind uint8

const (
	segText segKind = iota
	segImage
	segMath
	segFootnote
)

type inlineSeg struct {
	kind       segKind
	text       string
	style      document.Style
	image      document.InlineImage
	isWikiLink bool
}

func cleanWikiDisplayLabel(rawInner string, link wiki.Link) string {
	_, alias, hasAlias := strings.Cut(rawInner, "|")
	if hasAlias && strings.TrimSpace(alias) != "" {
		return strings.TrimSpace(alias)
	}
	target := strings.TrimSpace(link.Target)
	if strings.Contains(target, "/") || strings.Contains(target, `\`) {
		target = path.Base(strings.ReplaceAll(target, `\`, "/"))
	}
	lower := strings.ToLower(target)
	if strings.HasSuffix(lower, ".md") && len(target) > 3 {
		target = target[:len(target)-3]
	}
	if target != "" {
		return target
	}
	return link.Label
}

func expandWikiLinksInSegment(text string, st document.Style) []inlineSeg {
	if st.Code || st.Kbd || st.Link != "" || !strings.Contains(text, "[[") {
		return []inlineSeg{{kind: segText, text: text, style: st}}
	}
	links := wiki.Links(text)
	if len(links) == 0 {
		return []inlineSeg{{kind: segText, text: text, style: st}}
	}
	var out []inlineSeg
	last := 0
	for _, l := range links {
		if l.Start > last {
			out = append(out, inlineSeg{kind: segText, text: text[last:l.Start], style: st})
		}
		inner := ""
		if l.End-l.Start >= 4 {
			inner = text[l.Start+2 : l.End-2]
		}
		label := cleanWikiDisplayLabel(inner, l)
		if label != "" {
			out = append(out, inlineSeg{kind: segText, text: label, style: st, isWikiLink: true})
		}
		last = l.End
	}
	if last < len(text) {
		out = append(out, inlineSeg{kind: segText, text: text[last:], style: st})
	}
	return out
}

func (e *exporter) buildInlineSegments(runs []document.Run, inFootnote bool) []inlineSeg {
	if len(runs) == 0 {
		return nil
	}
	_, tokens := e.scanBlockInlineTokens(runs, inFootnote)

	type runSpan struct {
		start, end int
		run        document.Run
	}
	spans := make([]runSpan, 0, len(runs))
	off := 0
	for _, r := range runs {
		txt := r.Text
		if r.IsImage() && txt == "" {
			txt = document.InlineImagePlaceholder
		}
		spans = append(spans, runSpan{start: off, end: off + len(txt), run: r})
		off += len(txt)
	}
	totalBytes := off

	styleAtByte := func(pos int) document.Style {
		for _, sp := range spans {
			if pos >= sp.start && pos < sp.end {
				return sp.run.Style
			}
		}
		return document.Style{}
	}

	appendPlainRange := func(dst []inlineSeg, a, z int) []inlineSeg {
		if a >= z {
			return dst
		}
		for _, sp := range spans {
			if sp.end <= a || sp.start >= z {
				continue
			}
			if sp.run.IsImage() {
				dst = append(dst, inlineSeg{
					kind:  segImage,
					style: sp.run.Style,
					image: sp.run.Image,
				})
				continue
			}
			lo := max(a, sp.start) - sp.start
			hi := min(z, sp.end) - sp.start
			if hi <= lo || hi > len(sp.run.Text) {
				continue
			}
			piece := strings.ReplaceAll(sp.run.Text[lo:hi], document.InlineImagePlaceholder, "")
			if piece == "" {
				continue
			}
			dst = append(dst, expandWikiLinksInSegment(piece, sp.run.Style)...)
		}
		return dst
	}

	var segs []inlineSeg
	cursor := 0
	for _, tok := range tokens {
		if tok.start > cursor {
			segs = appendPlainRange(segs, cursor, tok.start)
		}
		st := styleAtByte(tok.start)
		switch tok.kind {
		case tokMath:
			segs = append(segs, inlineSeg{kind: segMath, text: tok.value, style: st})
		case tokFootnote:
			segs = append(segs, inlineSeg{kind: segFootnote, text: tok.value, style: st})
		}
		cursor = tok.end
	}
	if cursor < totalBytes {
		segs = appendPlainRange(segs, cursor, totalBytes)
	}
	return segs
}

func (e *exporter) annotationRGB(variant, colorName string) [3]uint8 {
	name := colorName
	if name == "" {
		name = defaultAnnotationColorName[variant]
	}
	if c, ok := e.pal.TextColors[name]; ok {
		return c
	}
	return e.pal.Accent
}

func (e *exporter) annotationHighlightHex(colorName string) string {
	if colorName == "" {
		if c, ok := e.pal.Highlights["light-yellow"]; ok {
			return hexRGB(c)
		}
	}
	if c, ok := e.pal.Highlights["light-"+colorName]; ok {
		return hexRGB(c)
	}
	paper := [3]uint8{0xFF, 0xFF, 0xFF}
	if e.pal.Dark {
		paper = [3]uint8{0x1F, 0x20, 0x23}
	}
	ink := e.annotationRGB("highlight", colorName)
	return hexRGB(blendRGB(ink, paper, 0.36))
}

func (e *exporter) styleToRunProps(st document.Style, isWikiLink, inHyperlink bool, ctx inlineContext) runProps {
	rp := runProps{
		bold:     st.Bold || ctx.defaultBold,
		italic:   st.Italic,
		strike:   st.Strike,
		colorHex: ctx.defaultColorHex,
		szHalfPt: ctx.defaultSzHalfPt,
	}

	if st.Script == "sup" {
		rp.vertAlign = "superscript"
	} else if st.Script == "sub" {
		rp.vertAlign = "subscript"
	}

	if st.Underline {
		rp.uVal = "single"
	}

	if inHyperlink || isWikiLink {
		rp.colorHex = hexRGB(e.pal.Accent)
		if rp.uVal == "" {
			rp.uVal = "single"
		}
	}

	if st.Color != "" {
		if c, ok := e.pal.TextColors[st.Color]; ok {
			rp.colorHex = hexRGB(c)
		}
	}

	if st.Code {
		rp.monospace = true
		rp.fontFamily = e.opts.CodeFontFamily
		rp.noProof = true
		if rp.szHalfPt > 4 {
			rp.szHalfPt = max(16, rp.szHalfPt-2)
		} else {
			rp.szHalfPt = 20
		}
		rp.shdFill = hexRGB(e.pal.CodeFill)
	}

	if st.Kbd {
		rp.monospace = true
		rp.noProof = true
		if rp.szHalfPt > 4 {
			rp.szHalfPt = max(16, rp.szHalfPt-2)
		} else {
			rp.szHalfPt = 19
		}
		rp.bdr = borderSpec{
			val:   "single",
			sz:    6,
			space: 2,
			color: hexRGB(e.pal.CodeBorder),
		}
		rp.shdFill = hexRGB(e.pal.CodeHeader)
	}

	if st.Highlight != "" {
		if c, ok := e.pal.Highlights[st.Highlight]; ok {
			rp.shdFill = hexRGB(c)
		}
	}

	// Apply all 12 hand-drawn Annotation marks respecting AnnotationColor
	if st.Annotation != "" {
		annotHex := hexRGB(e.annotationRGB(st.Annotation, st.AnnotationColor))
		switch st.Annotation {
		case "wavy":
			rp.uVal = "wave"
			rp.uColorHex = annotHex
		case "double":
			rp.uVal = "double"
			rp.uColorHex = annotHex
		case "dotted":
			rp.uVal = "dotted"
			rp.uColorHex = annotHex
		case "underline", "line":
			rp.uVal = "thick"
			rp.uColorHex = annotHex
		case "strike":
			rp.strike = true
			if st.Color == "" && st.AnnotationColor != "" {
				rp.colorHex = annotHex
			}
		case "cross":
			rp.dstrike = true
			rp.strike = false
			if st.Color == "" && st.AnnotationColor != "" {
				rp.colorHex = annotHex
			}
		case "highlight":
			if st.Highlight == "" {
				rp.shdFill = e.annotationHighlightHex(st.AnnotationColor)
			}
		case "box":
			rp.bdr = borderSpec{val: "single", sz: 6, space: 2, color: annotHex}
		case "circle":
			rp.bdr = borderSpec{val: "single", sz: 6, space: 2, color: annotHex}
			rp.emVal = "circle"
		case "arrow":
			rp.uVal = "dashLongHeavy"
			rp.uColorHex = annotHex
		case "bracket":
			// Wrapper 【...】 runs are emitted at the stretch boundaries; keep text styled cleanly.
		}
	}

	return rp
}

func writeStyledTextRun(buf *bytes.Buffer, text string, rp runProps) {
	text = strings.ReplaceAll(text, document.InlineImagePlaceholder, "")
	text = sanitizeXMLText(text, true)
	if text == "" {
		return
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\u2028", "\n")

	var body bytes.Buffer
	lines := strings.Split(text, "\n")
	for li, line := range lines {
		if li > 0 {
			body.WriteString(`<w:br/>`)
		}
		parts := strings.Split(line, "\t")
		for ti, part := range parts {
			if ti > 0 {
				body.WriteString(`<w:tab/>`)
			}
			if part != "" {
				writeWT(&body, part)
			}
		}
	}
	if body.Len() == 0 {
		return
	}
	buf.WriteString(`<w:r>`)
	writeRPr(buf, rp)
	buf.Write(body.Bytes())
	buf.WriteString(`</w:r>`)
}

func extractScheme(s string) (string, bool) {
	if len(s) == 0 {
		return "", false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.' {
			continue
		}
		if c == ':' {
			return strings.ToLower(s[:i]), true
		}
		return "", false
	}
	return "", false
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7F {
			return true
		}
	}
	return false
}

func classifyLink(raw string) (kind string, target string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasControlChars(trimmed) {
		return "", ""
	}
	if strings.HasPrefix(trimmed, "#") {
		frag := trimmed[1:]
		if dec, err := url.PathUnescape(frag); err == nil {
			frag = dec
		}
		slug := headingAnchorSlug(frag)
		if slug == "" {
			return "", ""
		}
		return "anchor", "bm_" + truncateBookmarkSlug(slug)
	}
	scheme, ok := extractScheme(trimmed)
	if !ok {
		return "", ""
	}
	switch scheme {
	case "http", "https", "mailto", "tel":
		return "external", trimmed
	default:
		return "", ""
	}
}

func headingAnchorSlug(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
			prevDash = false
		} else if unicode.IsSpace(r) || r == '-' || unicode.IsPunct(r) {
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func truncateBookmarkSlug(slug string) string {
	const maxRunes = 34
	if utf8.RuneCountInString(slug) <= maxRunes {
		return slug
	}
	var b strings.Builder
	n := 0
	for _, r := range slug {
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimRight(b.String(), "-")
}

func sameAnnotationStretch(a, b inlineSeg, variant string) bool {
	return a.style.Annotation == variant && b.style.Annotation == variant &&
		a.style.AnnotationColor == b.style.AnnotationColor
}

func (e *exporter) renderInlineRuns(buf *bytes.Buffer, runs []document.Run, ctx inlineContext) {
	segs := e.buildInlineSegments(runs, ctx.inFootnote)
	if len(segs) == 0 {
		return
	}

	var activeLinkRaw string
	var linkBuf bytes.Buffer
	inLink := false

	closeLink := func() {
		if !inLink {
			return
		}
		if linkBuf.Len() > 0 {
			lKind, lTarget := classifyLink(activeLinkRaw)
			switch lKind {
			case "external":
				rID := ctx.rels.addExternalHyperlink(lTarget)
				fmt.Fprintf(buf, `<w:hyperlink r:id="%s" w:history="1">`, xmlAttr(rID))
				buf.Write(linkBuf.Bytes())
				buf.WriteString(`</w:hyperlink>`)
			case "anchor":
				fmt.Fprintf(buf, `<w:hyperlink w:anchor="%s" w:history="1">`, xmlAttr(lTarget))
				buf.Write(linkBuf.Bytes())
				buf.WriteString(`</w:hyperlink>`)
			default:
				buf.Write(linkBuf.Bytes())
			}
		}
		linkBuf.Reset()
		activeLinkRaw = ""
		inLink = false
	}

	targetBuf := func(linkRaw string) (*bytes.Buffer, bool) {
		trimmed := strings.TrimSpace(linkRaw)
		lKind, _ := classifyLink(trimmed)
		if lKind == "" {
			closeLink()
			return buf, false
		}
		if !inLink || activeLinkRaw != trimmed {
			closeLink()
			activeLinkRaw = trimmed
			inLink = true
		}
		return &linkBuf, true
	}

	for i, seg := range segs {
		switch seg.kind {
		case segMath:
			closeLink()
			e.emitInlineMath(buf, seg.text, seg.style, ctx)
			continue

		case segFootnote:
			closeLink()
			e.emitFootnoteReference(buf, seg.text)
			continue

		case segImage:
			out, linked := targetBuf(seg.style.Link)
			_ = linked
			e.emitInlineImage(out, seg.image, ctx)
			continue

		case segText:
			out, linked := targetBuf(seg.style.Link)

			// Opening 【 wrapper run at start of contiguous "bracket" annotation stretch
			if seg.style.Annotation == "bracket" && (i == 0 || !sameAnnotationStretch(segs[i-1], seg, "bracket") || segs[i-1].style.Link != seg.style.Link) {
				bHex := hexRGB(e.annotationRGB("bracket", seg.style.AnnotationColor))
				writeStyledTextRun(out, "【", runProps{
					bold:     true,
					colorHex: bHex,
					szHalfPt: ctx.defaultSzHalfPt,
				})
			}

			rp := e.styleToRunProps(seg.style, seg.isWikiLink, linked, ctx)
			writeStyledTextRun(out, seg.text, rp)

			// Closing 】 wrapper run at end of contiguous "bracket" annotation stretch
			if seg.style.Annotation == "bracket" && (i+1 >= len(segs) || !sameAnnotationStretch(seg, segs[i+1], "bracket") || segs[i+1].style.Link != seg.style.Link) {
				bHex := hexRGB(e.annotationRGB("bracket", seg.style.AnnotationColor))
				writeStyledTextRun(out, "】", runProps{
					bold:     true,
					colorHex: bHex,
					szHalfPt: ctx.defaultSzHalfPt,
				})
			}

			// Trailing → accent run at end of contiguous "arrow" annotation stretch
			if seg.style.Annotation == "arrow" && (i+1 >= len(segs) || !sameAnnotationStretch(seg, segs[i+1], "arrow") || segs[i+1].style.Link != seg.style.Link) {
				aHex := hexRGB(e.annotationRGB("arrow", seg.style.AnnotationColor))
				writeStyledTextRun(out, "→", runProps{
					bold:     true,
					colorHex: aHex,
					szHalfPt: ctx.defaultSzHalfPt,
				})
			}
		}
	}

	closeLink()
}

func (e *exporter) emitInlineMath(buf *bytes.Buffer, expr string, st document.Style, ctx inlineContext) {
	if e.opts.MathOMML != nil {
		if rawOMML, err := e.opts.MathOMML(expr, false); err == nil {
			if norm, ok := normalizeInlineOMML(rawOMML); ok {
				buf.WriteString(norm)
				return
			}
		}
	}
	if e.opts.RenderMathPNG != nil {
		if rm, err := e.opts.RenderMathPNG(expr, false); err == nil && rm != nil && len(rm.Data) > 0 {
			if e.writeInlineDrawing(buf, rm, ctx.rels, 0, 0, ctx.maxWidthDIP, false, expr) {
				return
			}
		}
	}
	// Monospace fallback: $expr$
	rp := e.styleToRunProps(st, false, false, ctx)
	rp.monospace = true
	rp.noProof = true
	if rp.shdFill == "" {
		rp.shdFill = hexRGB(e.pal.CodeFill)
	}
	writeStyledTextRun(buf, "$"+expr+"$", rp)
}

func (e *exporter) emitInlineImage(buf *bytes.Buffer, img document.InlineImage, ctx inlineContext) {
	if e.opts.LoadImage != nil {
		if rm, err := e.opts.LoadImage(img.URL); err == nil && rm != nil && len(rm.Data) > 0 {
			if e.writeInlineDrawing(buf, rm, ctx.rels, img.Width, img.Height, ctx.maxWidthDIP, false, img.Alt) {
				return
			}
		}
	}
	alt := strings.TrimSpace(img.Alt)
	if alt == "" {
		alt = cleanResourceName(img.URL)
	}
	if alt == "" {
		alt = i18n.T("图片")
	}
	writeStyledTextRun(buf, "["+alt+"]", runProps{
		colorHex: hexRGB(e.pal.TextMuted),
		szHalfPt: ctx.defaultSzHalfPt,
		shdFill:  hexRGB(e.pal.CodeFill),
	})
}

func (e *exporter) emitFootnoteReference(buf *bytes.Buffer, label string) {
	fnBlock := e.footnoteDefs[label]
	if fnBlock == nil {
		return
	}
	e.footnoteRefSet[label] = true
	e.nextFootnoteID++
	fnID := e.nextFootnoteID

	fmt.Fprintf(buf, `<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteReference w:id="%d"/></w:r>`, fnID)

	var fnPara bytes.Buffer
	fmt.Fprintf(&fnPara, `<w:footnote w:id="%d"><w:p>`, fnID)
	pp := paraProps{
		style:    "FootnoteText",
		hasAfter: true,
		afterDxa: 60,
		lineDxa:  240,
	}
	if fnBlock.Background != "" {
		if fill, ok := e.pal.CellFills[fnBlock.Background]; ok {
			pp.shdFill = hexRGB(fill)
		}
	}
	writePPr(&fnPara, pp)
	fnPara.WriteString(`<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r>`)
	fnPara.WriteString(`<w:r><w:rPr><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr><w:t xml:space="preserve"> </w:t></w:r>`)
	e.renderInlineRuns(&fnPara, fnBlock.Runs, inlineContext{
		rels:            e.footnoteRels,
		inFootnote:      true,
		maxWidthDIP:     float32(bodyWidthDxa) / dxaPerDIP,
		defaultSzHalfPt: 18,
	})
	fnPara.WriteString(`</w:p></w:footnote>`)
	e.footnotesBuf.Write(fnPara.Bytes())
}

func cleanResourceName(raw string) string {
	clean, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	clean, _, _ = strings.Cut(clean, "?")
	if dec, err := url.PathUnescape(clean); err == nil {
		clean = dec
	}
	base := path.Base(strings.ReplaceAll(clean, `\`, "/"))
	if base == "." || base == "/" || base == "" {
		return ""
	}
	return base
}
