// Package docx exports ArcMD's structured document model to ISO/IEC 29500
// Strict/Transitional Office Open XML (.docx) archives in pure Go without cgo
// or UI toolkit dependencies.
package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
)

// CodeToken represents a syntax-highlighted span within a single line of code.
type CodeToken struct {
	Text   string
	Color  [3]uint8
	HasCol bool
	Bold   bool
	Italic bool
}

// Palette holds RGB design tokens for styling exported Word documents.
type Palette struct {
	Dark         bool
	Text         [3]uint8
	TextMuted    [3]uint8
	Accent       [3]uint8
	Border       [3]uint8
	CodeFill     [3]uint8
	CodeHeader   [3]uint8
	CodeBorder   [3]uint8
	TableHeader  [3]uint8
	QuoteBar     [3]uint8
	TextColors   map[string][3]uint8 // 7 named colors ("gray".."purple")
	Highlights   map[string][3]uint8 // 15 named highlights ("light-gray".."purple")
	CellFills    map[string][3]uint8 // 15 named cell/block fills
	CalloutFills map[string][3]uint8 // "", "green", "purple", "yellow", "red"
	CalloutBars  map[string][3]uint8
	CalloutIcons map[string]string
}

// RenderedMedia holds encoded image bytes and layout dimensions in DIPs.
type RenderedMedia struct {
	Data      []byte // PNG, JPEG, or GIF bytes
	Ext       string // "png", "jpeg", or "gif" (auto-detect from magic bytes if empty)
	WidthDIP  float32
	HeightDIP float32
	Alt       string
}

// Options configures DOCX generation and optional visual/math callbacks.
type Options struct {
	Title           string
	Author          string
	Now             time.Time
	Palette         Palette
	ShowPageNumbers bool
	// EastAsiaLang is the BCP 47 tag Word reads East Asian text as, as
	// "zh-TW"; empty means "zh-CN". It also picks the Chinese font:
	// PingFang TC for Traditional, PingFang SC otherwise.
	EastAsiaLang        string
	FontFamily          string
	LatinFontFamily     string
	CodeFontFamily      string
	Cancelled           func() bool
	MathOMML            func(src string, display bool) (string, error)
	RenderMathPNG       func(src string, display bool) (*RenderedMedia, error)
	RenderMermaidPNG    func(src string) (*RenderedMedia, error)
	RenderWhiteboardPNG func(raw string, isURL bool) (*RenderedMedia, error)
	RenderPDFPreviewPNG func(url string) (*RenderedMedia, string, error)
	LoadImage           func(url string) (*RenderedMedia, error)
	LoadCoverPNG        func(cover string, coverY float64) (*RenderedMedia, error)
	LoadNoteSection     func(ref string) (*document.Document, string, error)
	LexCode             func(code, lang string) [][]CodeToken
}

// ErrCancelled is returned when Options.Cancelled reports true during export.
var ErrCancelled = errors.New("docx: export cancelled")

// Page geometry constants in dxa (twips: 1/20 pt, 1440 dxa = 1 inch = 96 DIP)
// and EMUs (914400 EMU = 1 inch, 9525 EMU = 1 DIP, 635 EMU = 1 dxa).
const (
	pageWidthDxa     = 11906 // A4 width (210mm)
	pageHeightDxa    = 16838 // A4 height (297mm)
	pageMarginTop    = 1440
	pageMarginBottom = 1440
	pageMarginLeft   = 1417 // (11906 - 9072) / 2
	pageMarginRight  = 1417
	bodyWidthDxa     = 9072 // Exact top-level content width
	dxaPerDIP        = 15
	emuPerDIP        = 9525
	emuPerDxa        = 635
)

// DefaultLightPalette returns ArcMD's Feishu-inspired light paper palette.
func DefaultLightPalette() Palette {
	return Palette{
		Dark:        false,
		Text:        [3]uint8{0x1F, 0x23, 0x29},
		TextMuted:   [3]uint8{0x64, 0x6A, 0x73},
		Accent:      [3]uint8{0x33, 0x6D, 0xF4},
		Border:      [3]uint8{0xDE, 0xE0, 0xE3},
		CodeFill:    [3]uint8{0xF8, 0xF9, 0xFB},
		CodeHeader:  [3]uint8{0xF1, 0xF3, 0xF7},
		CodeBorder:  [3]uint8{0xE2, 0xE5, 0xEC},
		TableHeader: [3]uint8{0xF2, 0xF3, 0xF5},
		QuoteBar:    [3]uint8{0xBB, 0xBF, 0xC4},
		TextColors: map[string][3]uint8{
			"gray":   {0x8F, 0x95, 0x9E},
			"red":    {0xD8, 0x39, 0x31},
			"orange": {0xDE, 0x78, 0x02},
			"yellow": {0xDC, 0x9B, 0x04},
			"green":  {0x2E, 0xA1, 0x21},
			"blue":   {0x24, 0x5B, 0xDB},
			"purple": {0x64, 0x25, 0xD0},
		},
		Highlights: map[string][3]uint8{
			"light-gray":   {0xF2, 0xF3, 0xF5},
			"light-red":    {0xFB, 0xBF, 0xBC},
			"light-orange": {0xFE, 0xDD, 0xB6},
			"light-yellow": {0xFF, 0xF8, 0x95},
			"light-green":  {0xC5, 0xF1, 0xC1},
			"light-blue":   {0xCF, 0xDD, 0xFE},
			"light-purple": {0xDC, 0xC9, 0xFC},
			"medium-gray":  {0xE5, 0xE6, 0xE9},
			"gray":         {0xBB, 0xBF, 0xC4},
			"red":          {0xF7, 0x69, 0x64},
			"orange":       {0xFF, 0xA5, 0x3D},
			"yellow":       {0xFF, 0xE9, 0x28},
			"green":        {0x62, 0xD2, 0x56},
			"blue":         {0x9E, 0xBB, 0xFE},
			"purple":       {0xC4, 0xA4, 0xFA},
		},
		CellFills: map[string][3]uint8{
			"light-gray":   {0xF6, 0xF7, 0xF8},
			"light-red":    {0xFE, 0xF1, 0xF1},
			"light-orange": {0xFF, 0xF5, 0xEB},
			"light-yellow": {0xFE, 0xFF, 0xF0},
			"light-green":  {0xF0, 0xFB, 0xEF},
			"light-blue":   {0xF0, 0xF4, 0xFF},
			"light-purple": {0xF6, 0xF1, 0xFE},
			"medium-gray":  {0xF2, 0xF3, 0xF5},
			"gray":         {0xEF, 0xF0, 0xF1},
			"red":          {0xFD, 0xE2, 0xE2},
			"orange":       {0xFE, 0xEA, 0xD2},
			"yellow":       {0xFF, 0xFF, 0xCC},
			"green":        {0xD9, 0xF5, 0xD6},
			"blue":         {0xE1, 0xEA, 0xFF},
			"purple":       {0xEC, 0xE2, 0xFE},
		},
		CalloutFills: map[string][3]uint8{
			"":       {0xF0, 0xF4, 0xFF},
			"green":  {0xF0, 0xFB, 0xEF},
			"purple": {0xF6, 0xF1, 0xFE},
			"yellow": {0xFF, 0xF5, 0xEB},
			"red":    {0xFE, 0xF1, 0xF1},
		},
		CalloutBars: map[string][3]uint8{
			"":       {0x24, 0x5B, 0xDB},
			"green":  {0x2E, 0xA1, 0x21},
			"purple": {0x64, 0x25, 0xD0},
			"yellow": {0xDE, 0x78, 0x02},
			"red":    {0xD8, 0x39, 0x31},
		},
		CalloutIcons: map[string]string{
			"":       "ℹ️",
			"green":  "💡",
			"purple": "📌",
			"yellow": "⚠️",
			"red":    "🛑",
		},
	}
}

func defaultDarkPalette() Palette {
	return Palette{
		Dark:        true,
		Text:        [3]uint8{0xE3, 0xE4, 0xE7},
		TextMuted:   [3]uint8{0xA2, 0xA5, 0xAB},
		Accent:      [3]uint8{0x4C, 0x88, 0xFF},
		Border:      [3]uint8{0x39, 0x3B, 0x40},
		CodeFill:    [3]uint8{0x16, 0x17, 0x1B},
		CodeHeader:  [3]uint8{0x1C, 0x1E, 0x24},
		CodeBorder:  [3]uint8{0x2C, 0x2F, 0x37},
		TableHeader: [3]uint8{0x28, 0x29, 0x2D},
		QuoteBar:    [3]uint8{0x9A, 0x9F, 0xA8},
		TextColors: map[string][3]uint8{
			"gray":   {0x8F, 0x95, 0x9E},
			"red":    {0xF7, 0x69, 0x64},
			"orange": {0xFF, 0x9A, 0x2E},
			"yellow": {0xFF, 0xC6, 0x0A},
			"green":  {0x51, 0xC4, 0x43},
			"blue":   {0x5B, 0x93, 0xFF},
			"purple": {0xA5, 0x7C, 0xF5},
		},
		Highlights: map[string][3]uint8{
			"light-gray":   {0x35, 0x36, 0x39},
			"light-red":    {0x55, 0x32, 0x33},
			"light-orange": {0x57, 0x41, 0x2A},
			"light-yellow": {0x57, 0x52, 0x24},
			"light-green":  {0x30, 0x4C, 0x30},
			"light-blue":   {0x2C, 0x3C, 0x60},
			"light-purple": {0x3F, 0x30, 0x5E},
			"medium-gray":  {0x47, 0x48, 0x4B},
			"gray":         {0x5D, 0x5E, 0x60},
			"red":          {0x8B, 0x45, 0x44},
			"orange":       {0x8F, 0x63, 0x30},
			"yellow":       {0x84, 0x7B, 0x25},
			"green":        {0x41, 0x79, 0x3D},
			"blue":         {0x37, 0x52, 0x91},
			"purple":       {0x59, 0x3D, 0x8D},
		},
		CellFills: map[string][3]uint8{
			"light-gray":   {0x2A, 0x2B, 0x2E},
			"light-red":    {0x3B, 0x25, 0x27},
			"light-orange": {0x3B, 0x2D, 0x21},
			"light-yellow": {0x37, 0x34, 0x1F},
			"light-green":  {0x22, 0x34, 0x2A},
			"light-blue":   {0x22, 0x2D, 0x44},
			"light-purple": {0x2E, 0x26, 0x40},
			"medium-gray":  {0x31, 0x32, 0x35},
			"gray":         {0x3A, 0x3B, 0x3E},
			"red":          {0x57, 0x2B, 0x2C},
			"orange":       {0x57, 0x3D, 0x22},
			"yellow":       {0x54, 0x50, 0x23},
			"green":        {0x26, 0x4D, 0x2D},
			"blue":         {0x25, 0x3D, 0x6B},
			"purple":       {0x3D, 0x2E, 0x63},
		},
		CalloutFills: map[string][3]uint8{
			"":       {0x22, 0x2D, 0x44},
			"green":  {0x22, 0x34, 0x2A},
			"purple": {0x2E, 0x26, 0x40},
			"yellow": {0x3B, 0x2D, 0x21},
			"red":    {0x3B, 0x25, 0x27},
		},
		CalloutBars: map[string][3]uint8{
			"":       {0x5B, 0x93, 0xFF},
			"green":  {0x51, 0xC4, 0x43},
			"purple": {0xA5, 0x7C, 0xF5},
			"yellow": {0xFF, 0x9A, 0x2E},
			"red":    {0xF7, 0x69, 0x64},
		},
		CalloutIcons: map[string]string{
			"":       "ℹ️",
			"green":  "💡",
			"purple": "📌",
			"yellow": "⚠️",
			"red":    "🛑",
		},
	}
}

func normalizePalette(p Palette) Palette {
	base := DefaultLightPalette()
	if p.Dark {
		base = defaultDarkPalette()
	}
	zero := [3]uint8{}
	if p.Text == zero {
		p.Text = base.Text
	}
	if p.TextMuted == zero {
		p.TextMuted = base.TextMuted
	}
	if p.Accent == zero {
		p.Accent = base.Accent
	}
	if p.Border == zero {
		p.Border = base.Border
	}
	if p.CodeFill == zero {
		p.CodeFill = base.CodeFill
	}
	if p.CodeHeader == zero {
		p.CodeHeader = base.CodeHeader
	}
	if p.CodeBorder == zero {
		p.CodeBorder = base.CodeBorder
	}
	if p.TableHeader == zero {
		p.TableHeader = base.TableHeader
	}
	if p.QuoteBar == zero {
		p.QuoteBar = base.QuoteBar
	}
	p.TextColors = mergeColorMap(base.TextColors, p.TextColors)
	p.Highlights = mergeColorMap(base.Highlights, p.Highlights)
	p.CellFills = mergeColorMap(base.CellFills, p.CellFills)
	p.CalloutFills = mergeColorMap(base.CalloutFills, p.CalloutFills)
	p.CalloutBars = mergeColorMap(base.CalloutBars, p.CalloutBars)
	icons := make(map[string]string, len(base.CalloutIcons))
	for k, v := range base.CalloutIcons {
		icons[k] = v
	}
	for k, v := range p.CalloutIcons {
		if v != "" {
			icons[k] = v
		}
	}
	p.CalloutIcons = icons
	return p
}

func mergeColorMap(base, over map[string][3]uint8) map[string][3]uint8 {
	out := make(map[string][3]uint8, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

// Export renders doc into an in-memory .docx ZIP archive.
func Export(doc *document.Document, opts Options) ([]byte, error) {
	var buf bytes.Buffer
	if err := Write(&buf, doc, opts); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Write streams a complete .docx ZIP archive for doc into w.
func Write(w io.Writer, doc *document.Document, opts Options) error {
	if w == nil {
		return errors.New("docx: nil writer")
	}
	if doc == nil {
		doc = document.New()
	}
	if opts.Cancelled != nil && opts.Cancelled() {
		return ErrCancelled
	}

	opts.Palette = normalizePalette(opts.Palette)
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	} else {
		opts.Now = opts.Now.UTC()
	}
	if strings.TrimSpace(opts.Title) == "" && doc.HasPageTitle() {
		opts.Title = strings.TrimSpace(doc.Blocks[0].VisibleText())
	}

	exp := newExporter(doc, opts)
	if err := exp.renderDocument(); err != nil {
		return err
	}
	if err := exp.checkCancelled(); err != nil {
		return err
	}

	return exp.writeArchive(w)
}

type exporter struct {
	doc          *document.Document
	opts         Options
	pal          Palette
	docRels      *relsTable
	footnoteRels *relsTable
	media        *mediaStore
	numbering    *numberingTable

	rIdStyles    string
	rIdSettings  string
	rIdFontTable string
	rIdNumbering string
	rIdFootnotes string
	rIdFooter1   string

	nextDocPrID    int
	nextBookmarkID int
	usedBookmarks  map[string]int

	footnoteDefs   map[string]*document.Block
	footnoteOrder  []*document.Block
	footnoteRefSet map[string]bool
	nextFootnoteID int
	footnotesBuf   bytes.Buffer

	visitedNotes map[string]bool
	noteDepth    int

	bodyBuf bytes.Buffer
}

func newExporter(doc *document.Document, opts Options) *exporter {
	docRels := newRelsTable()
	e := &exporter{
		doc:            doc,
		opts:           opts,
		pal:            opts.Palette,
		docRels:        docRels,
		footnoteRels:   newRelsTable(),
		media:          newMediaStore(),
		numbering:      newNumberingTable(),
		rIdStyles:      docRels.add(relTypeStyles, "styles.xml", ""),
		rIdSettings:    docRels.add(relTypeSettings, "settings.xml", ""),
		rIdFontTable:   docRels.add(relTypeFontTable, "fontTable.xml", ""),
		rIdNumbering:   docRels.add(relTypeNumbering, "numbering.xml", ""),
		usedBookmarks:  make(map[string]int),
		footnoteDefs:   make(map[string]*document.Block),
		footnoteRefSet: make(map[string]bool),
		visitedNotes:   make(map[string]bool),
	}
	e.collectFootnotes(doc.Blocks)
	return e
}

func (e *exporter) checkCancelled() error {
	if e.opts.Cancelled != nil && e.opts.Cancelled() {
		return ErrCancelled
	}
	return nil
}

func (e *exporter) collectFootnotes(blocks []*document.Block) {
	for _, b := range blocks {
		if b == nil {
			continue
		}
		if b.Kind == "footnote" && b.NoteLabel != "" {
			if _, exists := e.footnoteDefs[b.NoteLabel]; !exists {
				e.footnoteDefs[b.NoteLabel] = b
				e.footnoteOrder = append(e.footnoteOrder, b)
			}
			continue
		}
		if len(b.Children) > 0 {
			e.collectFootnotes(b.Children)
		}
	}
}

func (e *exporter) renderDocument() error {
	bw := &blockWriter{}

	if err := e.renderPageHeader(bw); err != nil {
		return err
	}
	if err := e.renderBlocks(bw, e.doc.Blocks, bodyWidthDxa, 0, e.docRels, false); err != nil {
		return err
	}
	if err := e.renderUnreferencedFootnotes(bw); err != nil {
		return err
	}

	bw.ensureEndsWithParagraph()

	hasFootnotes := e.nextFootnoteID > 0
	if hasFootnotes {
		e.rIdFootnotes = e.docRels.add(relTypeFootnotes, "footnotes.xml", "")
	}
	if e.opts.ShowPageNumbers {
		e.rIdFooter1 = e.docRels.add(relTypeFooter, "footer1.xml", "")
	}

	e.bodyBuf.WriteString(xmlHeader)
	e.bodyBuf.WriteString(`<w:document ` + wordNamespaces + `><w:body>`)
	e.bodyBuf.Write(bw.buf.Bytes())
	e.writeSectPr(&e.bodyBuf)
	e.bodyBuf.WriteString(`</w:body></w:document>`)
	return nil
}

func (e *exporter) writeSectPr(buf *bytes.Buffer) {
	buf.WriteString(`<w:sectPr>`)
	if e.rIdFooter1 != "" {
		fmt.Fprintf(buf, `<w:footerReference w:type="default" r:id="%s"/>`, xmlAttr(e.rIdFooter1))
	}
	if e.nextFootnoteID > 0 {
		buf.WriteString(`<w:footnotePr><w:numFmt w:val="decimal"/></w:footnotePr>`)
	}
	fmt.Fprintf(buf, `<w:pgSz w:w="%d" w:h="%d"/>`, pageWidthDxa, pageHeightDxa)
	fmt.Fprintf(buf, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="720" w:footer="720" w:gutter="0"/>`,
		pageMarginTop, pageMarginRight, pageMarginBottom, pageMarginLeft)
	if e.pal.Dark {
		// Keep page paper legible when Dark palette is explicitly chosen.
	}
	buf.WriteString(`</w:sectPr>`)
}

type archiveEntry struct {
	name string
	data []byte
}

func (e *exporter) writeArchive(w io.Writer) error {
	hasFootnotes := e.nextFootnoteID > 0
	hasFooter := e.rIdFooter1 != ""

	usedExts := e.media.usedExtensions()
	var overrides []contentTypeOverride
	overrides = append(overrides,
		contentTypeOverride{"/docProps/core.xml", contentTypeCoreProps},
		contentTypeOverride{"/docProps/app.xml", contentTypeAppProps},
		contentTypeOverride{"/word/document.xml", contentTypeDocument},
		contentTypeOverride{"/word/styles.xml", contentTypeStyles},
		contentTypeOverride{"/word/numbering.xml", contentTypeNumbering},
		contentTypeOverride{"/word/settings.xml", contentTypeSettings},
		contentTypeOverride{"/word/fontTable.xml", contentTypeFontTable},
	)
	if hasFootnotes {
		overrides = append(overrides, contentTypeOverride{"/word/footnotes.xml", contentTypeFootnotes})
	}
	if hasFooter {
		overrides = append(overrides, contentTypeOverride{"/word/footer1.xml", contentTypeFooter})
	}

	var entries []archiveEntry
	entries = append(entries,
		archiveEntry{"[Content_Types].xml", buildContentTypesXML(usedExts, overrides)},
		archiveEntry{"_rels/.rels", buildPackageRelsXML()},
		archiveEntry{"docProps/core.xml", buildCorePropsXML(e.opts.Title, e.opts.Author, e.opts.Now)},
		archiveEntry{"docProps/app.xml", buildAppPropsXML()},
		archiveEntry{"word/document.xml", e.bodyBuf.Bytes()},
		archiveEntry{"word/_rels/document.xml.rels", e.docRels.bytes()},
		archiveEntry{"word/styles.xml", buildStylesXML(e.pal, e.opts.EastAsiaLang, e.opts.FontFamily, e.opts.CodeFontFamily, e.opts.LatinFontFamily)},
		archiveEntry{"word/numbering.xml", e.numbering.bytes(e.pal)},
		archiveEntry{"word/settings.xml", buildSettingsXML(hasFootnotes)},
		archiveEntry{"word/fontTable.xml", buildFontTableXML(e.opts.EastAsiaLang, e.opts.FontFamily, e.opts.CodeFontFamily, e.opts.LatinFontFamily)},
	)
	if hasFootnotes {
		entries = append(entries,
			archiveEntry{"word/footnotes.xml", e.buildFootnotesXML()},
			archiveEntry{"word/_rels/footnotes.xml.rels", e.footnoteRels.bytes()},
		)
	}
	if hasFooter {
		entries = append(entries, archiveEntry{"word/footer1.xml", buildFooterXML(e.pal)})
	}
	mediaItems := append([]mediaItem(nil), e.media.items...)
	sort.Slice(mediaItems, func(i, j int) bool { return mediaItems[i].filename < mediaItems[j].filename })
	for _, m := range mediaItems {
		entries = append(entries, archiveEntry{"word/media/" + m.filename, m.data})
	}

	zw := zip.NewWriter(w)
	modTime := e.opts.Now
	for _, ent := range entries {
		if err := e.checkCancelled(); err != nil {
			_ = zw.Close()
			return err
		}
		hdr := &zip.FileHeader{
			Name:     ent.name,
			Method:   zip.Deflate,
			Modified: modTime,
		}
		// Media files are already compressed PNG/JPEG/GIF; Store avoids wasted DEFLATE work.
		if strings.HasPrefix(ent.name, "word/media/") {
			hdr.Method = zip.Store
		}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return fmt.Errorf("docx: create zip entry %s: %w", ent.name, err)
		}
		if _, err := fw.Write(ent.data); err != nil {
			_ = zw.Close()
			return fmt.Errorf("docx: write zip entry %s: %w", ent.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("docx: close zip archive: %w", err)
	}
	return nil
}
