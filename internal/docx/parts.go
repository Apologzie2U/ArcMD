package docx

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

const (
	contentTypeDocument  = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
	contentTypeStyles    = "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"
	contentTypeNumbering = "application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"
	contentTypeSettings  = "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"
	contentTypeFontTable = "application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"
	contentTypeFootnotes = "application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"
	contentTypeFooter    = "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"
	contentTypeCoreProps = "application/vnd.openxmlformats-package.core-properties+xml"
	contentTypeAppProps  = "application/vnd.openxmlformats-officedocument.extended-properties+xml"
)

type contentTypeOverride struct {
	partName    string
	contentType string
}

func buildContentTypesXML(mediaExts []string, overrides []contentTypeOverride) []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	buf.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	buf.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	buf.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	for _, ext := range mediaExts {
		mime := "image/" + ext
		fmt.Fprintf(&buf, `<Default Extension="%s" ContentType="%s"/>`, xmlAttr(ext), xmlAttr(mime))
	}
	for _, ov := range overrides {
		fmt.Fprintf(&buf, `<Override PartName="%s" ContentType="%s"/>`, xmlAttr(ov.partName), xmlAttr(ov.contentType))
	}
	buf.WriteString(`</Types>`)
	return buf.Bytes()
}

func buildPackageRelsXML() []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	buf.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	fmt.Fprintf(&buf, `<Relationship Id="rId1" Type="%s" Target="word/document.xml"/>`, relTypeOfficeDoc)
	fmt.Fprintf(&buf, `<Relationship Id="rId2" Type="%s" Target="docProps/core.xml"/>`, relTypeCoreProps)
	fmt.Fprintf(&buf, `<Relationship Id="rId3" Type="%s" Target="docProps/app.xml"/>`, relTypeAppProps)
	buf.WriteString(`</Relationships>`)
	return buf.Bytes()
}

func buildCorePropsXML(title, author string, now time.Time) []byte {
	ts := now.UTC().Format("2006-01-02T15:04:05Z")
	creator := strings.TrimSpace(author)
	if creator == "" {
		creator = "ArcMD"
	}
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	buf.WriteString(`<cp:coreProperties ` +
		`xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:dcterms="http://purl.org/dc/terms/" ` +
		`xmlns:dcmitype="http://purl.org/dc/dcmitype/" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	fmt.Fprintf(&buf, `<dc:title>%s</dc:title>`, xmlEscape(title))
	fmt.Fprintf(&buf, `<dc:creator>%s</dc:creator>`, xmlEscape(creator))
	fmt.Fprintf(&buf, `<cp:lastModifiedBy>%s</cp:lastModifiedBy>`, xmlEscape(creator))
	buf.WriteString(`<cp:revision>1</cp:revision>`)
	fmt.Fprintf(&buf, `<dcterms:created xsi:type="dcterms:W3CDTF">%s</dcterms:created>`, ts)
	fmt.Fprintf(&buf, `<dcterms:modified xsi:type="dcterms:W3CDTF">%s</dcterms:modified>`, ts)
	buf.WriteString(`</cp:coreProperties>`)
	return buf.Bytes()
}

func buildAppPropsXML() []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	buf.WriteString(`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" ` +
		`xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">`)
	buf.WriteString(`<Application>ArcMD</Application>`)
	buf.WriteString(`<AppVersion>16.0000</AppVersion>`)
	buf.WriteString(`</Properties>`)
	return buf.Bytes()
}

func buildStylesXML(pal Palette, eastAsia string, fonts ...string) []byte {
	textHex := hexRGB(pal.Text)
	mutedHex := hexRGB(pal.TextMuted)
	accentHex := hexRGB(pal.Accent)
	quoteBarHex := hexRGB(pal.QuoteBar)
	codeFillHex := hexRGB(pal.CodeFill)

	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:styles xmlns:w="%s">`, nsW)

	var body, codeFamily, latin string
	if len(fonts) > 0 {
		body = fonts[0]
	}
	if len(fonts) > 1 {
		codeFamily = fonts[1]
	}
	if len(fonts) > 2 {
		latin = fonts[2]
	}

	// Document defaults: CJK + Latin font pairing (Calibri + PingFang SC or
	// TC). Styles and runs that set other fonts leave eastAsia out, so
	// Chinese text everywhere takes this one.
	buf.WriteString(`<w:docDefaults>`)
	buf.WriteString(`<w:rPrDefault><w:rPr>`)
	asciiFont := "Calibri"
	eastAsiaFont := cjkFontFor(eastAsia).name
	if body != "" {
		asciiFont, eastAsiaFont = body, body
	}
	if latin != "" {
		asciiFont = latin
	}
	asciiAttr := xmlAttr(asciiFont)
	eastAsiaAttr := xmlAttr(eastAsiaFont)
	fmt.Fprintf(&buf, `<w:rFonts w:ascii="%s" w:hAnsi="%s" w:eastAsia="%s" w:cs="%s"/>`, asciiAttr, asciiAttr, eastAsiaAttr, asciiAttr)
	fmt.Fprintf(&buf, `<w:color w:val="%s"/>`, textHex)
	buf.WriteString(`<w:sz w:val="22"/><w:szCs w:val="22"/>`)
	if eastAsia == "" {
		eastAsia = "zh-CN"
	}
	fmt.Fprintf(&buf, `<w:lang w:val="en-US" w:eastAsia="%s" w:bidi="ar-SA"/>`, xmlAttr(eastAsia))
	buf.WriteString(`</w:rPr></w:rPrDefault>`)
	buf.WriteString(`<w:pPrDefault><w:pPr>`)
	buf.WriteString(`<w:widowControl/>`)
	buf.WriteString(`<w:spacing w:before="0" w:after="120" w:line="300" w:lineRule="auto"/>`)
	buf.WriteString(`</w:pPr></w:pPrDefault>`)
	buf.WriteString(`</w:docDefaults>`)

	// Normal paragraph style
	buf.WriteString(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal">`)
	buf.WriteString(`<w:name w:val="Normal"/><w:qFormat/>`)
	buf.WriteString(`</w:style>`)

	// Default character style
	buf.WriteString(`<w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont">`)
	buf.WriteString(`<w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/><w:unhideWhenUsed/>`)
	buf.WriteString(`</w:style>`)

	// Default table style
	buf.WriteString(`<w:style w:type="table" w:default="1" w:styleId="TableNormal">`)
	buf.WriteString(`<w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/>`)
	buf.WriteString(`<w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar>` +
		`<w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/>` +
		`<w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/>` +
		`</w:tblCellMar></w:tblPr>`)
	buf.WriteString(`</w:style>`)

	// Title style
	buf.WriteString(`<w:style w:type="paragraph" w:styleId="Title">`)
	buf.WriteString(`<w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="10"/><w:qFormat/>`)
	buf.WriteString(`<w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="120" w:after="200" w:line="288" w:lineRule="auto"/></w:pPr>`)
	fmt.Fprintf(&buf, `<w:rPr><w:b/><w:bCs/><w:color w:val="%s"/><w:sz w:val="44"/><w:szCs w:val="44"/></w:rPr>`, textHex)
	buf.WriteString(`</w:style>`)

	// Heading1 .. Heading6 with native outlineLvl 0..5 and keepNext for Navigation Pane & TOC
	headingSpecs := [6]struct {
		szHalfPt int
		before   int
		after    int
		muted    bool
	}{
		{36, 280, 120, false}, // H1: 18pt
		{30, 240, 100, false}, // H2: 15pt
		{26, 200, 80, false},  // H3: 13pt
		{24, 160, 60, false},  // H4: 12pt
		{22, 140, 60, false},  // H5: 11pt
		{21, 120, 60, true},   // H6: 10.5pt muted
	}
	for i, hs := range headingSpecs {
		lvl := i + 1
		col := textHex
		if hs.muted {
			col = mutedHex
		}
		fmt.Fprintf(&buf, `<w:style w:type="paragraph" w:styleId="Heading%d">`, lvl)
		fmt.Fprintf(&buf, `<w:name w:val="heading %d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="9"/><w:qFormat/>`, lvl)
		fmt.Fprintf(&buf, `<w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="%d" w:after="%d" w:line="276" w:lineRule="auto"/><w:outlineLvl w:val="%d"/></w:pPr>`,
			hs.before, hs.after, i)
		fmt.Fprintf(&buf, `<w:rPr><w:b/><w:bCs/><w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr>`,
			col, hs.szHalfPt, hs.szHalfPt)
		buf.WriteString(`</w:style>`)
	}

	// Quote paragraph style
	buf.WriteString(`<w:style w:type="paragraph" w:styleId="Quote">`)
	buf.WriteString(`<w:name w:val="Quote"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/>`)
	fmt.Fprintf(&buf, `<w:pPr><w:pBdr><w:left w:val="single" w:sz="18" w:space="12" w:color="%s"/></w:pBdr>`+
		`<w:spacing w:before="80" w:after="100" w:line="300" w:lineRule="auto"/><w:ind w:left="240" w:right="120"/></w:pPr>`, quoteBarHex)
	fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/></w:rPr>`, mutedHex)
	buf.WriteString(`</w:style>`)

	// Caption paragraph style
	buf.WriteString(`<w:style w:type="paragraph" w:styleId="Caption">`)
	buf.WriteString(`<w:name w:val="caption"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/>`)
	buf.WriteString(`<w:pPr><w:spacing w:before="40" w:after="140" w:line="240" w:lineRule="auto"/><w:jc w:val="center"/></w:pPr>`)
	fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/><w:sz w:val="19"/><w:szCs w:val="19"/></w:rPr>`, mutedHex)
	buf.WriteString(`</w:style>`)

	// FootnoteText paragraph style
	buf.WriteString(`<w:style w:type="paragraph" w:styleId="FootnoteText">`)
	buf.WriteString(`<w:name w:val="footnote text"/><w:basedOn w:val="Normal"/><w:semiHidden/><w:unhideWhenUsed/>`)
	buf.WriteString(`<w:pPr><w:spacing w:before="0" w:after="60" w:line="240" w:lineRule="auto"/></w:pPr>`)
	buf.WriteString(`<w:rPr><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr>`)
	buf.WriteString(`</w:style>`)

	// Footer paragraph style
	buf.WriteString(`<w:style w:type="paragraph" w:styleId="Footer">`)
	buf.WriteString(`<w:name w:val="footer"/><w:basedOn w:val="Normal"/><w:semiHidden/><w:unhideWhenUsed/>`)
	buf.WriteString(`<w:pPr><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/><w:jc w:val="center"/></w:pPr>`)
	fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr>`, mutedHex)
	buf.WriteString(`</w:style>`)

	// Hyperlink character style
	buf.WriteString(`<w:style w:type="character" w:styleId="Hyperlink">`)
	buf.WriteString(`<w:name w:val="Hyperlink"/><w:basedOn w:val="DefaultParagraphFont"/><w:unhideWhenUsed/>`)
	fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/><w:u w:val="single"/></w:rPr>`, accentHex)
	buf.WriteString(`</w:style>`)

	// FootnoteReference character style
	buf.WriteString(`<w:style w:type="character" w:styleId="FootnoteReference">`)
	buf.WriteString(`<w:name w:val="footnote reference"/><w:basedOn w:val="DefaultParagraphFont"/><w:semiHidden/><w:unhideWhenUsed/>`)
	fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/><w:vertAlign w:val="superscript"/></w:rPr>`, accentHex)
	buf.WriteString(`</w:style>`)

	// InlineCode character style
	buf.WriteString(`<w:style w:type="character" w:styleId="InlineCode">`)
	buf.WriteString(`<w:name w:val="Inline Code"/><w:basedOn w:val="DefaultParagraphFont"/>`)
	buf.WriteString(`<w:rPr>`)
	writeCodeFonts(&buf, codeFamily)
	fmt.Fprintf(&buf, `<w:sz w:val="20"/><w:szCs w:val="20"/><w:shd w:val="clear" w:color="auto" w:fill="%s"/></w:rPr>`, codeFillHex)
	buf.WriteString(`</w:style>`)

	buf.WriteString(`</w:styles>`)
	return buf.Bytes()
}

// cjkFont is the Chinese font of a document: its name, the font Windows
// uses in its place, and that font's charset (hex, as fontTable writes
// it: 86 for GB2312, 88 for Big5).
type cjkFont struct{ name, alt, charset string }

// cjkFontFor picks the Chinese font for the East Asian language lang:
// PingFang TC for Traditional Chinese (a Hant script, or with no script
// Taiwan, Hong Kong or Macau), PingFang SC otherwise.
func cjkFontFor(lang string) cjkFont {
	if traditionalTag(lang) {
		return cjkFont{"PingFang TC", "Microsoft JhengHei", "88"}
	}
	return cjkFont{"PingFang SC", "Microsoft YaHei", "86"}
}

// traditionalTag reports whether the Chinese tag lang is written in
// Traditional characters; the script wins over the region.
func traditionalTag(lang string) bool {
	parts := strings.FieldsFunc(strings.ToLower(lang), func(r rune) bool { return r == '-' || r == '_' })
	if len(parts) == 0 || parts[0] != "zh" {
		return false
	}
	for _, p := range parts[1:] {
		switch p {
		case "hant":
			return true
		case "hans":
			return false
		}
	}
	for _, p := range parts[1:] {
		if p == "tw" || p == "hk" || p == "mo" {
			return true
		}
	}
	return false
}

func buildFontTableXML(eastAsia string, fonts ...string) []byte {
	cjk := cjkFontFor(eastAsia)
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:fonts xmlns:w="%s">`, nsW)
	buf.WriteString(`<w:font w:name="Calibri"><w:charset w:val="00"/><w:family w:val="swiss"/><w:pitch w:val="variable"/></w:font>`)
	fmt.Fprintf(&buf, `<w:font w:name="%s"><w:altName w:val="%s"/><w:charset w:val="%s"/><w:family w:val="auto"/><w:pitch w:val="variable"/></w:font>`, cjk.name, cjk.alt, cjk.charset)
	fmt.Fprintf(&buf, `<w:font w:name="%s"><w:charset w:val="%s"/><w:family w:val="auto"/><w:pitch w:val="variable"/></w:font>`, cjk.alt, cjk.charset)
	buf.WriteString(`<w:font w:name="Menlo"><w:altName w:val="Consolas"/><w:charset w:val="00"/><w:family w:val="modern"/><w:pitch w:val="fixed"/></w:font>`)
	buf.WriteString(`<w:font w:name="Consolas"><w:charset w:val="00"/><w:family w:val="modern"/><w:pitch w:val="fixed"/></w:font>`)
	buf.WriteString(`<w:font w:name="Cambria Math"><w:charset w:val="00"/><w:family w:val="roman"/><w:pitch w:val="variable"/></w:font>`)
	seen := map[string]bool{"Calibri": true, "Menlo": true, "Consolas": true, "Cambria Math": true, cjk.name: true, cjk.alt: true}
	for _, name := range fonts {
		if name != "" && !seen[name] {
			fmt.Fprintf(&buf, `<w:font w:name="%s"><w:family w:val="auto"/></w:font>`, xmlAttr(name))
			seen[name] = true
		}
	}
	buf.WriteString(`</w:fonts>`)
	return buf.Bytes()
}

func buildSettingsXML(hasFootnotes bool) []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:settings xmlns:w="%s" xmlns:m="%s">`, nsW, nsM)
	buf.WriteString(`<w:zoom w:percent="100"/>`)
	buf.WriteString(`<w:bordersDoNotSurroundHeader/>`)
	buf.WriteString(`<w:bordersDoNotSurroundFooter/>`)
	if hasFootnotes {
		buf.WriteString(`<w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr>`)
	}
	buf.WriteString(`<w:compat>`)
	buf.WriteString(`<w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/>`)
	buf.WriteString(`</w:compat>`)
	buf.WriteString(`<m:mathPr>`)
	buf.WriteString(`<m:mathFont m:val="Cambria Math"/>`)
	buf.WriteString(`<m:brkBin m:val="before"/>`)
	buf.WriteString(`<m:brkBinSub m:val="--"/>`)
	buf.WriteString(`<m:smallFrac m:val="0"/>`)
	buf.WriteString(`<m:dispDef/>`)
	buf.WriteString(`<m:lMargin m:val="0"/>`)
	buf.WriteString(`<m:rMargin m:val="0"/>`)
	buf.WriteString(`<m:defJc m:val="centerGroup"/>`)
	buf.WriteString(`<m:wrapIndent m:val="1440"/>`)
	buf.WriteString(`<m:intLim m:val="subSup"/>`)
	buf.WriteString(`<m:naryLim m:val="undOvr"/>`)
	buf.WriteString(`</m:mathPr>`)
	buf.WriteString(`</w:settings>`)
	return buf.Bytes()
}

func buildFooterXML(pal Palette) []byte {
	mutedHex := hexRGB(pal.TextMuted)
	rPr := fmt.Sprintf(`<w:rPr><w:color w:val="%s"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr>`, mutedHex)

	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:ftr %s>`, wordNamespaces)
	buf.WriteString(`<w:p>`)
	buf.WriteString(`<w:pPr><w:pStyle w:val="Footer"/><w:jc w:val="center"/></w:pPr>`)
	// PAGE field
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="begin"/></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:instrText xml:space="preserve"> PAGE </w:instrText></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="separate"/></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:t>1</w:t></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="end"/></w:r>`)
	// Separator
	buf.WriteString(`<w:r>` + rPr + `<w:t xml:space="preserve"> / </w:t></w:r>`)
	// NUMPAGES field
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="begin"/></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:instrText xml:space="preserve"> NUMPAGES </w:instrText></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="separate"/></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:t>1</w:t></w:r>`)
	buf.WriteString(`<w:r>` + rPr + `<w:fldChar w:fldCharType="end"/></w:r>`)
	buf.WriteString(`</w:p>`)
	buf.WriteString(`</w:ftr>`)
	return buf.Bytes()
}

type orderedNumInstance struct {
	numID         int
	abstractNumID int
	ilvl          int
	startOverride int
}

// numberingTable owns abstractNumId 0 (bullet), 1 (ordered), 2 (task) and
// dynamically allocates <w:num> instances with <w:lvlOverride><w:startOverride>
// whenever an ordered list starts or specifies Start > 0.
type numberingTable struct {
	bulletNumID int
	taskNumID   int
	nextNumID   int
	orderedNums []orderedNumInstance
}

func newNumberingTable() *numberingTable {
	return &numberingTable{
		bulletNumID: 1,
		taskNumID:   2,
		nextNumID:   3,
	}
}

func (nt *numberingTable) newOrderedNum(ilvl, start int) int {
	if start <= 0 {
		start = 1
	}
	id := nt.nextNumID
	nt.nextNumID++
	nt.orderedNums = append(nt.orderedNums, orderedNumInstance{
		numID:         id,
		abstractNumID: 1,
		ilvl:          min(8, max(0, ilvl)),
		startOverride: start,
	})
	return id
}

func (nt *numberingTable) bytes(pal Palette) []byte {
	accentHex := hexRGB(pal.Accent)
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:numbering xmlns:w="%s">`, nsW)

	// abstractNum 0: Multi-level bullets (ilvl 0..8)
	buf.WriteString(`<w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="hybridMultilevel"/>`)
	bullets := [3]string{"•", "◦", "▪"}
	for lvl := 0; lvl <= 8; lvl++ {
		left := 360 * (lvl + 1)
		fmt.Fprintf(&buf, `<w:lvl w:ilvl="%d">`, lvl)
		buf.WriteString(`<w:start w:val="1"/>`)
		buf.WriteString(`<w:numFmt w:val="bullet"/>`)
		fmt.Fprintf(&buf, `<w:lvlText w:val="%s"/>`, bullets[lvl%3])
		buf.WriteString(`<w:lvlJc w:val="left"/>`)
		fmt.Fprintf(&buf, `<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>`, left)
		fmt.Fprintf(&buf, `<w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:hint="default"/><w:color w:val="%s"/></w:rPr>`, accentHex)
		buf.WriteString(`</w:lvl>`)
	}
	buf.WriteString(`</w:abstractNum>`)

	// abstractNum 1: Multi-level ordered lists (ilvl 0..8)
	buf.WriteString(`<w:abstractNum w:abstractNumId="1"><w:multiLevelType w:val="hybridMultilevel"/>`)
	orderedFmts := [3]string{"decimal", "lowerLetter", "lowerRoman"}
	for lvl := 0; lvl <= 8; lvl++ {
		left := 360 * (lvl + 1)
		fmt.Fprintf(&buf, `<w:lvl w:ilvl="%d">`, lvl)
		buf.WriteString(`<w:start w:val="1"/>`)
		fmt.Fprintf(&buf, `<w:numFmt w:val="%s"/>`, orderedFmts[lvl%3])
		fmt.Fprintf(&buf, `<w:lvlText w:val="%%%d."/>`, lvl+1)
		buf.WriteString(`<w:lvlJc w:val="left"/>`)
		fmt.Fprintf(&buf, `<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>`, left)
		fmt.Fprintf(&buf, `<w:rPr><w:color w:val="%s"/></w:rPr>`, accentHex)
		buf.WriteString(`</w:lvl>`)
	}
	buf.WriteString(`</w:abstractNum>`)

	// abstractNum 2: Task lists (ilvl 0..8, hanging indent with explicit ☑/☐ run in text)
	buf.WriteString(`<w:abstractNum w:abstractNumId="2"><w:multiLevelType w:val="hybridMultilevel"/>`)
	for lvl := 0; lvl <= 8; lvl++ {
		left := 360 * (lvl + 1)
		fmt.Fprintf(&buf, `<w:lvl w:ilvl="%d">`, lvl)
		buf.WriteString(`<w:start w:val="1"/>`)
		buf.WriteString(`<w:numFmt w:val="none"/>`)
		buf.WriteString(`<w:suff w:val="nothing"/>`)
		buf.WriteString(`<w:lvlText w:val=""/>`)
		buf.WriteString(`<w:lvlJc w:val="left"/>`)
		fmt.Fprintf(&buf, `<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>`, left)
		buf.WriteString(`</w:lvl>`)
	}
	buf.WriteString(`</w:abstractNum>`)

	// Fixed numId 1 -> bullet, numId 2 -> task
	fmt.Fprintf(&buf, `<w:num w:numId="%d"><w:abstractNumId w:val="0"/></w:num>`, nt.bulletNumID)
	fmt.Fprintf(&buf, `<w:num w:numId="%d"><w:abstractNumId w:val="2"/></w:num>`, nt.taskNumID)

	// Dynamic ordered list instances with lvlOverride + startOverride
	for _, ord := range nt.orderedNums {
		fmt.Fprintf(&buf, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, ord.numID, ord.abstractNumID)
		fmt.Fprintf(&buf, `<w:lvlOverride w:ilvl="%d"><w:startOverride w:val="%d"/></w:lvlOverride>`, ord.ilvl, ord.startOverride)
		buf.WriteString(`</w:num>`)
	}

	buf.WriteString(`</w:numbering>`)
	return buf.Bytes()
}

func (e *exporter) buildFootnotesXML() []byte {
	var buf bytes.Buffer
	buf.WriteString(xmlHeader)
	fmt.Fprintf(&buf, `<w:footnotes %s>`, wordNamespaces)
	// Required OOXML separator (-1) and continuationSeparator (0)
	buf.WriteString(`<w:footnote w:type="separator" w:id="-1"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:separator/></w:r></w:p></w:footnote>`)
	buf.WriteString(`<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>`)
	buf.Write(e.footnotesBuf.Bytes())
	buf.WriteString(`</w:footnotes>`)
	return buf.Bytes()
}
