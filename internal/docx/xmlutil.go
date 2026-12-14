package docx

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/imagecodec"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

const (
	xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

	nsW   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsR   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsWP  = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
	nsA   = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsPic = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	nsM   = "http://schemas.openxmlformats.org/officeDocument/2006/math"

	wordNamespaces = `xmlns:w="` + nsW + `" ` +
		`xmlns:r="` + nsR + `" ` +
		`xmlns:wp="` + nsWP + `" ` +
		`xmlns:a="` + nsA + `" ` +
		`xmlns:pic="` + nsPic + `" ` +
		`xmlns:m="` + nsM + `"`

	relTypeOfficeDoc = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	relTypeCoreProps = "http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties"
	relTypeAppProps  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties"
	relTypeStyles    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles"
	relTypeSettings  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings"
	relTypeFontTable = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/fontTable"
	relTypeNumbering = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering"
	relTypeFootnotes = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes"
	relTypeFooter    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer"
	relTypeImage     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image"
	relTypeHyperlink = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink"
)

func hexRGB(c [3]uint8) string {
	return fmt.Sprintf("%02X%02X%02X", c[0], c[1], c[2])
}

func blendRGB(fg, bg [3]uint8, alpha float64) [3]uint8 {
	a := min(max(alpha, 0), 1)
	return [3]uint8{
		uint8(math.Round(float64(fg[0])*a + float64(bg[0])*(1-a))),
		uint8(math.Round(float64(fg[1])*a + float64(bg[1])*(1-a))),
		uint8(math.Round(float64(fg[2])*a + float64(bg[2])*(1-a))),
	}
}

// sanitizeXMLText strips XML 1.0 illegal control characters (<0x20 except
// \t, \n, \r, plus 0xFFFE/0xFFFF, surrogates, invalid UTF-8 bytes, and
// InlineImagePlaceholder \ufffc when stripObjPlaceholder is true).
func sanitizeXMLText(s string, stripObjPlaceholder bool) string {
	if s == "" {
		return ""
	}
	clean := true
	for i := 0; i < len(s); {
		r, width := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && width == 1 {
			clean = false
			break
		}
		if isIllegalXMLRune(r) || (stripObjPlaceholder && r == '\ufffc') {
			clean = false
			break
		}
		i += width
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, width := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && width == 1 {
			i++
			continue
		}
		i += width
		if isIllegalXMLRune(r) || (stripObjPlaceholder && r == '\ufffc') {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isIllegalXMLRune(r rune) bool {
	if r < 0x20 {
		return r != '\t' && r != '\n' && r != '\r'
	}
	if r >= 0xD800 && r <= 0xDFFF {
		return true
	}
	return r == 0xFFFE || r == 0xFFFF || r > 0x10FFFF
}

func xmlEscape(s string) string {
	s = sanitizeXMLText(s, true)
	if !strings.ContainsAny(s, `&<>"'`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func xmlAttr(s string) string {
	return xmlEscape(s)
}

func needsPreserveSpace(s string) bool {
	if len(s) == 0 {
		return false
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' {
		return true
	}
	return strings.Contains(s, "  ") || strings.ContainsRune(s, '\u00a0')
}

func writeWT(buf *bytes.Buffer, s string) {
	s = strings.ReplaceAll(s, document.InlineImagePlaceholder, "")
	s = sanitizeXMLText(s, true)
	if needsPreserveSpace(s) {
		buf.WriteString(`<w:t xml:space="preserve">`)
	} else {
		buf.WriteString(`<w:t>`)
	}
	buf.WriteString(xmlEscape(s))
	buf.WriteString(`</w:t>`)
}

// blockWriter emits block-level elements (<w:p> and <w:tbl>) into a container
// (<w:body> or <w:tc>), preventing adjacent <w:tbl> auto-merging in Word and
// guaranteeing the OOXML rule that every <w:tc> contains <w:p> and ends with <w:p>.
type blockWriter struct {
	buf     bytes.Buffer
	count   int
	lastTag string // "p" or "tbl"
}

func (bw *blockWriter) writeParagraph(xmlStr string) {
	bw.buf.WriteString(xmlStr)
	bw.count++
	bw.lastTag = "p"
}

func (bw *blockWriter) writeTable(xmlStr string) {
	if bw.lastTag == "tbl" {
		bw.writeCompactSpacer()
	}
	bw.buf.WriteString(xmlStr)
	bw.count++
	bw.lastTag = "tbl"
}

func (bw *blockWriter) writeCompactSpacer() {
	bw.buf.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="60" w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/><w:szCs w:val="2"/></w:rPr></w:pPr></w:p>`)
	bw.count++
	bw.lastTag = "p"
}

func (bw *blockWriter) ensureEndsWithParagraph() {
	if bw.count == 0 || bw.lastTag != "p" {
		bw.buf.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/><w:szCs w:val="2"/></w:rPr></w:pPr></w:p>`)
		bw.count++
		bw.lastTag = "p"
	}
}

// borderSpec describes a single OOXML border edge.
type borderSpec struct {
	val   string // "single", "none", "thick", etc.
	sz    int    // eighths of a point
	space int    // points
	color string // 6-digit hex or "auto"
}

func writeBorderEdge(buf *bytes.Buffer, tag string, b borderSpec) {
	if b.val == "" {
		return
	}
	col := b.color
	if col == "" {
		col = "auto"
	}
	fmt.Fprintf(buf, `<w:%s w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`,
		tag, xmlAttr(b.val), b.sz, b.space, xmlAttr(col))
}

// paraProps serializes <w:pPr> in strict ISO/IEC 29500 CT_PPr XSD sequence order:
// pStyle -> keepNext -> keepLines -> widowControl -> numPr -> pBdr -> shd -> spacing -> ind -> jc -> outlineLvl -> rPr.
type paraProps struct {
	style         string
	keepNext      bool
	keepLines     bool
	numID         int
	ilvl          int
	hasNum        bool
	bdrTop        borderSpec
	bdrLeft       borderSpec
	bdrBottom     borderSpec
	bdrRight      borderSpec
	shdFill       string
	hasBefore     bool
	beforeDxa     int
	hasAfter      bool
	afterDxa      int
	lineDxa       int
	lineRule      string // "auto" or "exact"
	hasIndLeft    bool
	indLeftDxa    int
	hasIndRight   bool
	indRightDxa   int
	hasIndHanging bool
	indHangingDxa int
	align         string // "left", "center", "right", "both"
	hasOutlineLvl bool
	outlineLvl    int
}

func writePPr(buf *bytes.Buffer, p paraProps) {
	hasBdr := p.bdrTop.val != "" || p.bdrLeft.val != "" || p.bdrBottom.val != "" || p.bdrRight.val != ""
	hasSpacing := p.hasBefore || p.hasAfter || p.lineDxa > 0
	hasInd := p.hasIndLeft || p.hasIndRight || p.hasIndHanging
	if p.style == "" && !p.keepNext && !p.keepLines && !p.hasNum && !hasBdr &&
		p.shdFill == "" && !hasSpacing && !hasInd && p.align == "" && !p.hasOutlineLvl {
		return
	}
	buf.WriteString(`<w:pPr>`)
	if p.style != "" {
		fmt.Fprintf(buf, `<w:pStyle w:val="%s"/>`, xmlAttr(p.style))
	}
	if p.keepNext {
		buf.WriteString(`<w:keepNext/>`)
	}
	if p.keepLines {
		buf.WriteString(`<w:keepLines/>`)
	}
	if p.hasNum && p.numID > 0 {
		fmt.Fprintf(buf, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, p.ilvl, p.numID)
	}
	if hasBdr {
		buf.WriteString(`<w:pBdr>`)
		writeBorderEdge(buf, "top", p.bdrTop)
		writeBorderEdge(buf, "left", p.bdrLeft)
		writeBorderEdge(buf, "bottom", p.bdrBottom)
		writeBorderEdge(buf, "right", p.bdrRight)
		buf.WriteString(`</w:pBdr>`)
	}
	if p.shdFill != "" {
		fmt.Fprintf(buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, xmlAttr(p.shdFill))
	}
	if hasSpacing {
		buf.WriteString(`<w:spacing`)
		if p.hasBefore {
			fmt.Fprintf(buf, ` w:before="%d"`, p.beforeDxa)
		}
		if p.hasAfter {
			fmt.Fprintf(buf, ` w:after="%d"`, p.afterDxa)
		}
		if p.lineDxa > 0 {
			rule := p.lineRule
			if rule == "" {
				rule = "auto"
			}
			fmt.Fprintf(buf, ` w:line="%d" w:lineRule="%s"`, p.lineDxa, xmlAttr(rule))
		}
		buf.WriteString(`/>`)
	}
	if hasInd {
		buf.WriteString(`<w:ind`)
		if p.hasIndLeft {
			fmt.Fprintf(buf, ` w:left="%d"`, p.indLeftDxa)
		}
		if p.hasIndRight {
			fmt.Fprintf(buf, ` w:right="%d"`, p.indRightDxa)
		}
		if p.hasIndHanging {
			fmt.Fprintf(buf, ` w:hanging="%d"`, p.indHangingDxa)
		}
		buf.WriteString(`/>`)
	}
	if p.align == "left" || p.align == "center" || p.align == "right" || p.align == "both" {
		fmt.Fprintf(buf, `<w:jc w:val="%s"/>`, p.align)
	}
	if p.hasOutlineLvl {
		fmt.Fprintf(buf, `<w:outlineLvl w:val="%d"/>`, p.outlineLvl)
	}
	buf.WriteString(`</w:pPr>`)
}

// runProps serializes <w:rPr> in strict ISO/IEC 29500 EG_RPrBase XSD sequence order:
// rStyle -> rFonts -> b -> bCs -> i -> iCs -> strike / dstrike -> noProof ->
// color -> sz -> szCs -> u -> bdr -> shd -> vertAlign -> em.
type runProps struct {
	style      string
	fontFamily string
	monospace  bool
	bold       bool
	italic     bool
	strike     bool
	dstrike    bool
	noProof    bool
	colorHex   string
	szHalfPt   int
	uVal       string // "single", "double", "dotted", "thick", "wave", "dashLongHeavy"
	uColorHex  string
	bdr        borderSpec
	shdFill    string
	vertAlign  string // "superscript" or "subscript"
	emVal      string // "circle", "dot", etc.
}

func writeRPr(buf *bytes.Buffer, r runProps) {
	if r.style == "" && !r.monospace && !r.bold && !r.italic && !r.strike && !r.dstrike &&
		!r.noProof && r.colorHex == "" && r.szHalfPt <= 0 && r.uVal == "" &&
		r.bdr.val == "" && r.shdFill == "" && r.vertAlign == "" && r.emVal == "" {
		return
	}
	buf.WriteString(`<w:rPr>`)
	if r.style != "" {
		fmt.Fprintf(buf, `<w:rStyle w:val="%s"/>`, xmlAttr(r.style))
	}
	if r.monospace {
		writeCodeFonts(buf, r.fontFamily)
	}
	if r.bold {
		buf.WriteString(`<w:b/><w:bCs/>`)
	}
	if r.italic {
		buf.WriteString(`<w:i/><w:iCs/>`)
	}
	if r.dstrike {
		buf.WriteString(`<w:dstrike/>`)
	} else if r.strike {
		buf.WriteString(`<w:strike/>`)
	}
	if r.noProof {
		buf.WriteString(`<w:noProof/>`)
	}
	if r.colorHex != "" {
		fmt.Fprintf(buf, `<w:color w:val="%s"/>`, xmlAttr(r.colorHex))
	}
	if r.szHalfPt > 0 {
		fmt.Fprintf(buf, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, r.szHalfPt, r.szHalfPt)
	}
	if r.uVal != "" {
		if r.uColorHex != "" {
			fmt.Fprintf(buf, `<w:u w:val="%s" w:color="%s"/>`, xmlAttr(r.uVal), xmlAttr(r.uColorHex))
		} else {
			fmt.Fprintf(buf, `<w:u w:val="%s"/>`, xmlAttr(r.uVal))
		}
	}
	if r.bdr.val != "" {
		col := r.bdr.color
		if col == "" {
			col = "auto"
		}
		fmt.Fprintf(buf, `<w:bdr w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`,
			xmlAttr(r.bdr.val), r.bdr.sz, r.bdr.space, xmlAttr(col))
	}
	if r.shdFill != "" {
		fmt.Fprintf(buf, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, xmlAttr(r.shdFill))
	}
	if r.vertAlign != "" {
		fmt.Fprintf(buf, `<w:vertAlign w:val="%s"/>`, xmlAttr(r.vertAlign))
	}
	if r.emVal != "" {
		fmt.Fprintf(buf, `<w:em w:val="%s"/>`, xmlAttr(r.emVal))
	}
	buf.WriteString(`</w:rPr>`)
}

func writeCodeFonts(buf *bytes.Buffer, family string) {
	if family == "" {
		buf.WriteString(`<w:rFonts w:ascii="Menlo" w:hAnsi="Menlo" w:cs="Consolas"/>`)
		return
	}
	name := xmlAttr(family)
	fmt.Fprintf(buf, `<w:rFonts w:ascii="%s" w:hAnsi="%s" w:eastAsia="%s" w:cs="%s"/>`, name, name, name, name)
}

// relEntry represents one OPC <Relationship>.
type relEntry struct {
	id         string
	relType    string
	target     string
	targetMode string
}

type relsTable struct {
	entries []relEntry
	byKey   map[string]string
}

func newRelsTable() *relsTable {
	return &relsTable{
		byKey: make(map[string]string),
	}
}

func (rt *relsTable) add(relType, target, targetMode string) string {
	key := relType + "\x00" + target + "\x00" + targetMode
	if id, ok := rt.byKey[key]; ok {
		return id
	}
	id := fmt.Sprintf("rId%d", len(rt.entries)+1)
	rt.entries = append(rt.entries, relEntry{
		id:         id,
		relType:    relType,
		target:     target,
		targetMode: targetMode,
	})
	rt.byKey[key] = id
	return id
}

func (rt *relsTable) addExternalHyperlink(url string) string {
	return rt.add(relTypeHyperlink, sanitizeXMLText(strings.TrimSpace(url), true), "External")
}

func (rt *relsTable) addImage(mediaFilename string) string {
	return rt.add(relTypeImage, "media/"+mediaFilename, "")
}

func (rt *relsTable) bytes() []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	buf.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, e := range rt.entries {
		if e.targetMode != "" {
			fmt.Fprintf(&buf, `<Relationship Id="%s" Type="%s" Target="%s" TargetMode="%s"/>`,
				xmlAttr(e.id), xmlAttr(e.relType), xmlAttr(e.target), xmlAttr(e.targetMode))
		} else {
			fmt.Fprintf(&buf, `<Relationship Id="%s" Type="%s" Target="%s"/>`,
				xmlAttr(e.id), xmlAttr(e.relType), xmlAttr(e.target))
		}
	}
	buf.WriteString(`</Relationships>`)
	return buf.Bytes()
}

type mediaItem struct {
	filename string
	ext      string // "png", "jpeg", or "gif"
	data     []byte
	pxW      int
	pxH      int
}

type mediaStore struct {
	items  []mediaItem
	byHash map[[32]byte]int
}

func newMediaStore() *mediaStore {
	return &mediaStore{
		byHash: make(map[[32]byte]int),
	}
}

func detectImageFormat(data []byte, hintExt string) (normData []byte, ext string, pxW, pxH int, ok bool) {
	if len(data) == 0 {
		return nil, "", 0, 0, false
	}
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		ext = "png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		ext = "jpeg"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		ext = "gif"
	}
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data))
	if cfgErr == nil {
		pxW, pxH = cfg.Width, cfg.Height
	}
	if ext != "" {
		return data, ext, pxW, pxH, true
	}
	// Transcode WebP / BMP / TIFF into lossless PNG so Word/Pages/WPS/LibreOffice render natively.
	if img, _, err := imagecodec.Decode(bytes.NewReader(data)); err == nil {
		var out bytes.Buffer
		if err := png.Encode(&out, img); err == nil {
			b := img.Bounds()
			return out.Bytes(), "png", b.Dx(), b.Dy(), true
		}
	}
	// Honor explicit valid hint when caller provides synthetic bytes in unit tests.
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(hintExt), ".")) {
	case "png":
		return data, "png", pxW, pxH, true
	case "jpg", "jpeg":
		return data, "jpeg", pxW, pxH, true
	case "gif":
		return data, "gif", pxW, pxH, true
	}
	return nil, "", 0, 0, false
}

func (ms *mediaStore) add(rm *RenderedMedia) (mediaItem, bool) {
	if rm == nil || len(rm.Data) == 0 {
		return mediaItem{}, false
	}
	normData, ext, pxW, pxH, ok := detectImageFormat(rm.Data, rm.Ext)
	if !ok {
		return mediaItem{}, false
	}
	sum := sha256.Sum256(normData)
	if idx, exists := ms.byHash[sum]; exists {
		return ms.items[idx], true
	}
	idx := len(ms.items)
	item := mediaItem{
		filename: fmt.Sprintf("image%d.%s", idx+1, ext),
		ext:      ext,
		data:     normData,
		pxW:      pxW,
		pxH:      pxH,
	}
	ms.items = append(ms.items, item)
	ms.byHash[sum] = idx
	return item, true
}

func (ms *mediaStore) usedExtensions() []string {
	seen := make(map[string]bool)
	var out []string
	for _, ext := range []string{"png", "jpeg", "gif"} {
		for _, it := range ms.items {
			if it.ext == ext && !seen[ext] {
				seen[ext] = true
				out = append(out, ext)
			}
		}
	}
	return out
}

func computeImageSizeEMU(rm *RenderedMedia, item mediaItem, reqW, reqH, maxWidthDIP float32, stretchFullWidth bool) (cx, cy int64) {
	natW, natH := rm.WidthDIP, rm.HeightDIP
	if natW <= 0 || natH <= 0 {
		if item.pxW > 0 && item.pxH > 0 {
			natW, natH = float32(item.pxW), float32(item.pxH)
		} else {
			natW, natH = 240, 160
		}
	}
	var wDIP, hDIP float32
	switch {
	case stretchFullWidth && maxWidthDIP > 0:
		wDIP = maxWidthDIP
		hDIP = wDIP * natH / max(1, natW)
	case reqW > 0 && reqH > 0:
		wDIP, hDIP = reqW, reqH
	case reqW > 0:
		wDIP = reqW
		hDIP = wDIP * natH / max(1, natW)
	case reqH > 0:
		hDIP = reqH
		wDIP = hDIP * natW / max(1, natH)
	default:
		wDIP, hDIP = natW, natH
	}
	if maxWidthDIP > 0 && wDIP > maxWidthDIP {
		scale := maxWidthDIP / wDIP
		wDIP = maxWidthDIP
		hDIP *= scale
	}
	wDIP = max(1, wDIP)
	hDIP = max(1, hDIP)
	cx = max(emuPerDIP, int64(math.Round(float64(wDIP)*emuPerDIP)))
	cy = max(emuPerDIP, int64(math.Round(float64(hDIP)*emuPerDIP)))
	return cx, cy
}

func (e *exporter) writeInlineDrawing(buf *bytes.Buffer, rm *RenderedMedia, rels *relsTable, reqW, reqH, maxWidthDIP float32, stretchFullWidth bool, altOverride string) bool {
	item, ok := e.media.add(rm)
	if !ok {
		return false
	}
	rID := rels.addImage(item.filename)
	cx, cy := computeImageSizeEMU(rm, item, reqW, reqH, maxWidthDIP, stretchFullWidth)
	e.nextDocPrID++
	docPrID := e.nextDocPrID

	alt := strings.TrimSpace(altOverride)
	if alt == "" {
		alt = strings.TrimSpace(rm.Alt)
	}
	alt = sanitizeXMLText(alt, true)
	name := fmt.Sprintf("Picture %d", docPrID)

	buf.WriteString(`<w:r><w:rPr><w:noProof/></w:rPr><w:drawing>`)
	fmt.Fprintf(buf, `<wp:inline distT="0" distB="0" distL="0" distR="0">`)
	fmt.Fprintf(buf, `<wp:extent cx="%d" cy="%d"/>`, cx, cy)
	buf.WriteString(`<wp:effectExtent l="0" t="0" r="0" b="0"/>`)
	fmt.Fprintf(buf, `<wp:docPr id="%d" name="%s" descr="%s"/>`, docPrID, xmlAttr(name), xmlAttr(alt))
	buf.WriteString(`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>`)
	fmt.Fprintf(buf, `<a:graphic><a:graphicData uri="%s">`, nsPic)
	buf.WriteString(`<pic:pic>`)
	buf.WriteString(`<pic:nvPicPr>`)
	fmt.Fprintf(buf, `<pic:cNvPr id="%d" name="%s" descr="%s"/>`, docPrID, xmlAttr(item.filename), xmlAttr(alt))
	buf.WriteString(`<pic:cNvPicPr><a:picLocks noChangeAspect="1" noChangeArrowheads="1"/></pic:cNvPicPr>`)
	buf.WriteString(`</pic:nvPicPr>`)
	fmt.Fprintf(buf, `<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`, xmlAttr(rID))
	buf.WriteString(`<pic:spPr bwMode="auto">`)
	fmt.Fprintf(buf, `<a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, cx, cy)
	buf.WriteString(`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln><a:noFill/></a:ln>`)
	buf.WriteString(`</pic:spPr>`)
	buf.WriteString(`</pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`)
	return true
}

// validateOMMLFragment ensures a raw OMML string supplied by Options.MathOMML
// is well-formed XML when bound to the document's namespaces before injection.
func validateOMMLFragment(omml string) bool {
	wrapped := `<root ` + wordNamespaces + `>` + omml + `</root>`
	dec := xml.NewDecoder(strings.NewReader(wrapped))
	for {
		if _, err := dec.Token(); err != nil {
			return err == io.EOF
		}
	}
}

func normalizeInlineOMML(raw string) (string, bool) {
	s := strings.TrimSpace(sanitizeXMLText(raw, true))
	if s == "" {
		return "", false
	}
	if strings.HasPrefix(s, "<m:oMathPara>") && strings.HasSuffix(s, "</m:oMathPara>") {
		inner := strings.TrimSpace(s[len("<m:oMathPara>") : len(s)-len("</m:oMathPara>")])
		if strings.HasPrefix(inner, "<m:oMath") {
			s = inner
		}
	}
	if !strings.HasPrefix(s, "<m:oMath") {
		s = "<m:oMath>" + s + "</m:oMath>"
	}
	if !validateOMMLFragment(s) {
		return "", false
	}
	return s, true
}

func normalizeDisplayOMML(raw string) (string, bool) {
	s := strings.TrimSpace(sanitizeXMLText(raw, true))
	if s == "" {
		return "", false
	}
	if !strings.HasPrefix(s, "<m:oMathPara") {
		if strings.HasPrefix(s, "<m:oMath") {
			s = "<m:oMathPara>" + s + "</m:oMathPara>"
		} else {
			s = "<m:oMathPara><m:oMath>" + s + "</m:oMath></m:oMathPara>"
		}
	}
	if !validateOMMLFragment(s) {
		return "", false
	}
	return s, true
}
