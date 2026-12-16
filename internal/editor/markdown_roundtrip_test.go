package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

func TestLegacyChapterMarkerRoundTrip(t *testing.T) {
	const marker = "<!-- arcmd:chapter {\"id\":\"same\",\"level\":9,\"title\":\"Deep\"} -->"
	const invalid = "<!-- arcmd:chapter {broken} -->"
	const source = marker + "\n\n" + invalid + "\n\n~~~md\n" + marker + "\n~~~\n"
	doc := ImportMarkdown(source)
	if got := doc.Blocks[0]; got.Kind != "heading" || got.Level != 6 || got.Text() != "Deep" {
		t.Fatalf("deep marker: %+v", got)
	}
	want := strings.Replace(source, marker, "###### Deep", 1)
	if got := ExportMarkdown(doc); got != want {
		t.Fatalf("expected only the valid standalone marker to change: %q", got)
	}
	if text, _ := ExtractMarkdownText(source); !strings.HasPrefix(text, "Deep\n") || !strings.Contains(text, marker) {
		t.Fatalf("search text lost the title or the fenced example: %q", text)
	}
}

func TestMarkdownTrailingProseWhitespace(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"line ", "line "},
		{"first  \r\nsecond  \r\n", "first\u2028second  "},
		{"# Heading  \n", "Heading  "},
		{"# Heading ###  \n", "Heading"},
		{"Heading  \n=======  \n", "Heading  "},
		{"- first \t\n- second\n", "first \t\nsecond"},
		{"> **bold**  \n", "bold  "},
	} {
		doc := ImportMarkdown(tc.source)
		if got := doc.PlainText(); got != tc.want {
			t.Errorf("import %q: got %q, want %q", tc.source, got, tc.want)
		}
		if got := ImportMarkdown(ExportMarkdown(doc)).PlainText(); got != tc.want {
			t.Errorf("reopen %q: got %q, want %q", tc.source, got, tc.want)
		}
	}
}

func TestRichMarkdownLosslessRoundTripAllFeatures(t *testing.T) {
	doc := document.New()
	doc.Icon = "🚀"
	doc.Cover = "assets/banner.png"
	doc.CoverY = -0.35
	doc.Goal = 1200
	doc.Frontmatter = "title: Native Markdown\ntags:\n  - design\n  - notes"

	h1 := document.NewBlock("heading", "")
	h1.Level = 1
	h1.Align = "center"
	h1.Runs = []document.Run{
		{Text: "ArcMD ", Style: document.Style{Bold: true}},
		{Text: "Native", Style: document.Style{Bold: true, Color: "blue", Annotation: "wavy", AnnotationColor: "purple"}},
	}

	para := document.NewBlock("paragraph", "")
	para.Runs = []document.Run{
		{Text: "Plain, "},
		{Text: "marked", Style: document.Style{Highlight: "light-yellow"}},
		{Text: ", "},
		{Text: "colored", Style: document.Style{Color: "green", Highlight: "light-green", Italic: true}},
		{Text: ", "},
		{Text: "circled", Style: document.Style{Annotation: "box", AnnotationColor: "orange"}},
		{Text: ", price $100", Style: document.Style{NoMath: true}},
		{Text: " and $E=mc^2$[^n1]."},
	}

	indented := document.NewBlock("paragraph", "Indented right-aligned note")
	indented.Indent = 2
	indented.Align = "right"

	callout := document.NewBlock("callout", "Custom emoji callout")
	callout.Color = "purple"
	callout.Emoji = "🎯"
	callout.Align = "center"

	img := document.NewBlock("image", "Architecture diagram")
	img.URL = "assets/arch.png"
	img.ImageWidth = 420
	img.Align = "center"

	task0 := document.NewBlock("task", "Parent task")
	task1 := document.NewBlock("task", "Nested done task")
	task1.Indent = 1
	task1.Checked = true

	toggle := document.NewBlock("toggle", "")
	toggle.Folded = false
	toggle.Runs = []document.Run{
		{Text: "Expand ", Style: document.Style{Bold: true}},
		{Text: "details", Style: document.Style{Color: "red"}},
	}
	toggleBody := document.NewBlock("paragraph", "Inside toggle")
	toggleBody.Indent = 1

	// Rich table with column widths, colspan, rowspan, cell background and multiline text.
	table := document.Table(3, 3)
	table.Widths = []float32{160, 220, 180}
	c00 := table.Children[0].Children[0]
	c00.Runs = []document.Run{{Text: "Merged Header", Style: document.Style{Bold: true}}}
	c00.ColSpan = 2
	c00.Align = "center"
	c00.Background = "light-blue"
	table.Children[0].Children[2].Runs = []document.Run{{Text: "Status"}}
	table.Children[0].Children[2].Align = "right"

	c10 := table.Children[1].Children[0]
	c10.Runs = []document.Run{{Text: "RowSpan\nLine 2", Style: document.Style{Color: "purple"}}}
	c10.RowSpan = 2
	c10.Background = "light-purple"
	table.Children[1].Children[1].Runs = []document.Run{{Text: "Alpha"}}
	table.Children[1].Children[2].Runs = []document.Run{{Text: "Done", Style: document.Style{Highlight: "light-green"}}}
	table.Children[2].Children[1].Runs = []document.Run{{Text: "Beta"}}
	table.Children[2].Children[2].Runs = []document.Run{{Text: "Todo"}}

	// Multi-column block with one populated column and one empty column.
	cols := document.Columns()
	cols.Children[0].Children = []*document.Block{
		document.NewBlock("paragraph", "Left column paragraph"),
		document.NewBlock("bullet", "Left bullet"),
	}

	fn := document.NewBlock("footnote", "Footnote explanation")
	fn.NoteLabel = "n1"

	doc.Blocks = []*document.Block{
		h1, para, indented, callout, img, task0, task1, toggle, toggleBody, table, cols, fn,
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}

	md := ExportMarkdown(doc)
	if !strings.Contains(md, "<mark>marked</mark>") {
		t.Fatalf("expected semantic <mark> for yellow highlight, got:\n%s", md)
	}

	got := ImportMarkdown(md)
	if err := got.Validate(); err != nil {
		t.Fatalf("re-imported document invalid: %v\nmarkdown:\n%s", err, md)
	}
	if !sameDocumentSemantics(doc, got) {
		for i := 0; i < max(len(doc.Blocks), len(got.Blocks)); i++ {
			if i >= len(doc.Blocks) || i >= len(got.Blocks) {
				t.Fatalf("block count %d vs %d", len(doc.Blocks), len(got.Blocks))
			}
			if !sameBlockSemantics(doc.Blocks[i], got.Blocks[i]) {
				t.Fatalf("block %d (%s vs %s) mismatch:\n doc: %+v\n got: %+v", i, doc.Blocks[i].Kind, got.Blocks[i].Kind, doc.Blocks[i], got.Blocks[i])
			}
		}
		t.Fatalf("doc metadata mismatch: doc=%+v got=%+v", doc, got)
	}
}

func TestAllPaletteColorsAndAnnotationsRoundTrip(t *testing.T) {
	doc := document.New()
	var runs []document.Run
	for _, c := range document.TextColors {
		runs = append(runs, document.Run{Text: c, Style: document.Style{Color: c}}, document.Run{Text: " "})
	}
	for _, h := range document.TextHighlights {
		runs = append(runs, document.Run{Text: h, Style: document.Style{Highlight: h}}, document.Run{Text: " "})
	}
	for i, a := range document.Annotations {
		ac := document.TextColors[i%len(document.TextColors)]
		runs = append(runs, document.Run{Text: a, Style: document.Style{Annotation: a, AnnotationColor: ac}}, document.Run{Text: " "})
	}
	// Intraword CJK + bold + color + annotation without spaces.
	runs = append(runs,
		document.Run{Text: "前缀"},
		document.Run{Text: "高亮重点", Style: document.Style{Bold: true, Italic: true, Color: "red", Highlight: "yellow", Annotation: "underline", AnnotationColor: "blue"}},
		document.Run{Text: "后缀"},
	)
	p := document.NewBlock("paragraph", "")
	p.Runs = document.Compact(runs)
	doc.Blocks = []*document.Block{p}

	md := ExportMarkdown(doc)
	got := ImportMarkdown(md)
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	if !sameDocumentSemantics(doc, got) {
		t.Fatalf("palette/annotation round-trip mismatch:\n%s", md)
	}
}

func TestExternalMarkdownExtensionsImport(t *testing.T) {
	src := "External ==important text== and a == b and ![diagram|280](pic.png)\n\n![solo|360](hero.png)\n"
	doc := ImportMarkdown(src)
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	runs := doc.Blocks[0].Runs
	if len(runs) < 3 || runs[1].Text != "important text" || runs[1].Style.Highlight != "light-yellow" {
		t.Fatalf("expected ==important text== highlight, got %+v", runs)
	}
	if !strings.Contains(doc.Blocks[0].Text(), "a == b") {
		t.Fatalf("equality comparison corrupted: %q", doc.Blocks[0].Text())
	}
	if doc.Blocks[1].Kind != "image" || doc.Blocks[1].ImageWidth != 360 || doc.Blocks[1].Text() != "solo" {
		t.Fatalf("expected Obsidian width 360 on solo image, got %+v", doc.Blocks[1])
	}
}

func TestPartialEditPreservesUneditedAuthorMarkdown(t *testing.T) {
	original := "---\ntitle: Keep Me\n---\n\nSetext Heading\n==============\n\nFirst paragraph to edit.\n\n* asterisk item one\n* asterisk item two\n\nParagraph with _underscore italic_ kept.\n"
	doc := ImportMarkdown(original)
	if got := ExportMarkdown(doc); got != original {
		t.Fatalf("unedited export changed bytes:\n got: %q\nwant: %q", got, original)
	}
	e := document.NewEngine(doc)
	// Edit only the first paragraph ("First paragraph to edit.").
	leaf := e.Doc.Leaves()[1]
	e.Replace(leaf.Start, leaf.End, "Updated first paragraph.")
	exported := ExportMarkdown(e.Doc)
	for _, want := range []string{
		"title: Keep Me",
		"Setext Heading\n==============",
		"Updated first paragraph.",
		"* asterisk item one\n* asterisk item two",
		"Paragraph with _underscore italic_ kept.",
	} {
		if !strings.Contains(exported, want) {
			t.Fatalf("partial edit lost author formatting %q in:\n%s", want, exported)
		}
	}
}

func TestWikilinksTagsAndBracketsRoundTripCleanly(t *testing.T) {
	doc := document.New()
	text := "See [[Ideas]], [[Ideas|my notes]], [[Journal/2026_11_14#Plan|note_1]], [[Ideas]](ref), #work/2026, and [TODO] array[0]."
	doc.Blocks = []*document.Block{document.NewBlock("paragraph", text)}

	md := ExportMarkdown(doc)
	for _, plain := range []string{
		"[[Ideas]]",
		"[[Ideas|my notes]]",
		"[[Journal/2026_11_14#Plan|note_1]]",
		"#work/2026",
	} {
		if !strings.Contains(md, plain) {
			t.Fatalf("expected unescaped %q in exported Markdown:\n%s", plain, md)
		}
	}

	round := ImportMarkdown(md)
	if got := round.Blocks[0].Text(); got != text {
		t.Fatalf("round-trip text mismatch:\n got: %q\nwant: %q\n  md: %q", got, text, md)
	}
}

func TestBlockSemanticHashMatchesSemanticsAndLargeExport(t *testing.T) {
	pairs := [][2]*document.Block{
		{
			{Kind: "paragraph", Runs: []document.Run{{Text: "hello world", Style: document.Style{NoMath: true}}}},
			{Kind: "paragraph", Runs: []document.Run{{Text: "hello "}, {Text: "world"}}},
		},
		{
			{Kind: "paragraph", Runs: []document.Run{{Text: "price $5 + $6", Style: document.Style{NoMath: true}}}},
			{Kind: "paragraph", Runs: []document.Run{{Text: "price "}, {Text: "$", Style: document.Style{NoMath: true}}, {Text: "5 + "}, {Text: "$", Style: document.Style{NoMath: true}}, {Text: "6"}}},
		},
		{
			{Kind: "paragraph", Align: "left", Folded: true, Runs: []document.Run{{Text: "aligned"}}},
			{Kind: "paragraph", Align: "", Folded: false, Runs: []document.Run{{Text: "aligned"}}},
		},
		{
			func() *document.Block {
				b := document.NewBlock("toggle", "toggle title")
				b.Folded = true
				return b
			}(),
			func() *document.Block {
				b := document.NewBlock("toggle", "toggle title")
				b.Folded = true
				return b
			}(),
		},
		{document.Table(2, 2), document.Table(2, 2)},
	}
	for idx, pair := range pairs {
		if !sameBlockSemantics(pair[0], pair[1]) {
			t.Fatalf("pair %d expected sameBlockSemantics == true", idx)
		}
		if blockSemanticHash(pair[0]) != blockSemanticHash(pair[1]) {
			t.Fatalf("pair %d semantic hash mismatch: %x vs %x", idx, blockSemanticHash(pair[0]), blockSemanticHash(pair[1]))
		}
	}

	var b strings.Builder
	b.Grow(280_000)
	for i := 0; i < 2000; i++ {
		b.WriteString("* duplicate author bullet with _underscore_\n\n")
		b.WriteString("Unedited author paragraph _kept verbatim_ across **many** sections.\n\n")
	}
	src := b.String()
	doc := ImportMarkdown(src)
	if len(doc.Blocks) < 4000 {
		t.Fatalf("expected >= 4000 blocks, got %d", len(doc.Blocks))
	}
	doc.Blocks[1].Runs = []document.Run{{Text: "Edited first paragraph cleanly."}}
	mid := len(doc.Blocks) / 2
	doc.Blocks[mid].Runs = []document.Run{{Text: "Edited middle block cleanly."}}

	out := ExportMarkdown(doc)
	if !strings.Contains(out, "Edited first paragraph cleanly.") || !strings.Contains(out, "Edited middle block cleanly.") {
		t.Fatal("ExportMarkdown dropped edited blocks")
	}
	if !strings.Contains(out, "* duplicate author bullet with _underscore_") || !strings.Contains(out, "Unedited author paragraph _kept verbatim_ across **many** sections.") {
		t.Fatal("ExportMarkdown failed to preserve unedited author-formatted chunks")
	}
}

func TestObsidianImageEmbedsImportAndRoundTrip(t *testing.T) {
	src := "# Notes\n\n" +
		"![[Pasted image 20261027110938.png]]\n" +
		"![[Pasted image 20261027111017.png]]\n" +
		"The line chart entitled \"Percentage of households\" shows trends.\n\n" +
		"![[attachments/diagram.png|360]]\n\n" +
		"![[charts/summary.webp|360x240]]\n\n" +
		"![[shots/overview.png|Overview caption|420]]\n\n" +
		"Edited later.\n\n" +
		"See [[Meeting Notes]] and `inline code\n![[literal-not-image.png]]\nstill code`.\n"

	doc := ImportMarkdown(src)
	if err := doc.Validate(); err != nil {
		t.Fatalf("imported Obsidian doc invalid: %v", err)
	}
	if ExportMarkdown(doc) != src {
		t.Fatalf("unedited Obsidian Markdown changed:\n got: %q\nwant: %q", ExportMarkdown(doc), src)
	}

	var imgs []*document.Block
	for _, b := range doc.Blocks {
		if b.Kind == "image" {
			imgs = append(imgs, b)
		}
	}
	if len(imgs) != 5 {
		t.Fatalf("imported %d image blocks, want 5: %+v", len(imgs), doc.Blocks)
	}
	if imgs[0].URL != "Pasted image 20261027110938.png" || imgs[0].ImageWidth != 0 || imgs[0].Text() != "" {
		t.Fatalf("img[0] = %+v", imgs[0])
	}
	if imgs[1].URL != "Pasted image 20261027111017.png" || imgs[2].URL != "attachments/diagram.png" || imgs[2].ImageWidth != 360 {
		t.Fatalf("img[1..2] = %+v, %+v", imgs[1], imgs[2])
	}
	if imgs[3].URL != "charts/summary.webp" || imgs[3].ImageWidth != 360 || imgs[3].Text() != "" {
		t.Fatalf("img[3] = %+v", imgs[3])
	}
	if imgs[4].URL != "shots/overview.png" || imgs[4].ImageWidth != 420 || imgs[4].Text() != "Overview caption" {
		t.Fatalf("img[4] = %+v", imgs[4])
	}

	// Ensure prose immediately after consecutive ![[...]] lines became a normal paragraph.
	if len(doc.Blocks) < 5 || doc.Blocks[3].Kind != "paragraph" || !strings.HasPrefix(doc.Blocks[3].Text(), "The line chart") {
		t.Fatalf("expected paragraph after consecutive Obsidian images, got blocks[3]=%+v", doc.Blocks[3])
	}

	// Ensure multi-line inline code containing ![[...]] remained a paragraph with code runs, not an image block.
	last := doc.Blocks[len(doc.Blocks)-1]
	if last.Kind != "paragraph" || !strings.Contains(last.Text(), "![[literal-not-image.png]]") {
		t.Fatalf("code span embed was unexpectedly split: %+v", last)
	}

	// Editing an unrelated block preserves untouched ![[...]] syntax verbatim.
	e := document.NewEngine(doc)
	for _, leaf := range e.Doc.Leaves() {
		if leaf.Block.Kind == "paragraph" && leaf.Block.Text() == "Edited later." {
			e.Replace(leaf.Start, leaf.End, "Updated separately.")
			break
		}
	}
	partial := ExportMarkdown(e.Doc)
	if !strings.Contains(partial, "![[Pasted image 20261027110938.png]]\n![[Pasted image 20261027111017.png]]") ||
		!strings.Contains(partial, "Updated separately.") {
		t.Fatalf("partial edit lost Obsidian embeds:\n%s", partial)
	}

	// Editing an image block (or its chunk) still exports valid CommonMark with spaces safely wrapped in <...>.
	rework := ImportMarkdown("![[Pasted image 20261027110938.png]]\n\nText\n")
	rework.Blocks[0].Runs = []document.Run{{Text: "Pasted chart"}}
	exported := ExportMarkdown(rework)
	if !strings.Contains(exported, "![Pasted chart](<Pasted image 20261027110938.png>)") {
		t.Fatalf("expected angle-bracketed space URL on re-export, got:\n%s", exported)
	}
	reimported := ImportMarkdown(exported)
	if reimported.Blocks[0].Kind != "image" || reimported.Blocks[0].URL != "Pasted image 20261027110938.png" || reimported.Blocks[0].Text() != "Pasted chart" {
		t.Fatalf("re-import of space URL failed: %+v", reimported.Blocks[0])
	}
}

func TestHTMLTagsKbdCenterHrAndCommentsRoundTrip(t *testing.T) {
	src := strings.Join([]string{
		"Press <kbd>Ctrl</kbd>+<kbd>K</kbd> or <kbd>&lt;</kbd>, read <small>note</small>, <abbr title=\"HyperText\">HTML</abbr>, <var>x</var>, <q>quoted</q>, and inline <!-- hidden --> text.",
		"",
		"<hr>",
		"",
		"<div align=\"center\">",
		"",
		"# Centered Title",
		"",
		"Centered paragraph <!-- inline -->.",
		"",
		"<!-- block comment -->",
		"",
		"</div>",
		"",
		"<center>",
		"",
		"Second centered line",
		"",
		"Tail line",
		"",
		"</center>",
		"",
		"<!-- standalone comment -->",
		"",
		"<div align=\"right\"><img src=\"assets/pic.png\" width=\"240\" alt=\"badge\"></div>",
		"",
	}, "\n")

	doc := ImportMarkdown(src)
	if err := doc.Validate(); err != nil {
		t.Fatalf("imported doc invalid: %v", err)
	}
	if ExportMarkdown(doc) != src {
		t.Fatalf("unedited HTML Markdown changed:\n got:\n%s\nwant:\n%s", ExportMarkdown(doc), src)
	}

	// Verify inline HTML tokens on paragraph 0.
	p0 := doc.Blocks[0]
	if p0.Kind != "paragraph" {
		t.Fatalf("block 0 = %+v", p0)
	}
	foundCtrl, foundLT, foundVar := false, false, false
	for _, r := range p0.Runs {
		if r.Style.Kbd && !r.Style.Code && r.Text == "Ctrl" {
			foundCtrl = true
		}
		if r.Style.Kbd && r.Text == "<" {
			foundLT = true
		}
		if r.Style.Italic && r.Text == "x" {
			foundVar = true
		}
	}
	if !foundCtrl || !foundLT || !foundVar {
		t.Fatalf("missing expected inline HTML styles in %+v", p0.Runs)
	}
	txt0 := p0.Text()
	for _, want := range []string{"note", "HTML", "“quoted”", "inline  text."} {
		if !strings.Contains(txt0, want) {
			t.Fatalf("expected %q in %q", want, txt0)
		}
	}
	if strings.Contains(txt0, "hidden") || strings.Contains(txt0, "<!--") {
		t.Fatalf("inline comment leaked into text: %q", txt0)
	}

	// Verify <hr> became a native rule block.
	if doc.Blocks[1].Kind != "rule" {
		t.Fatalf("expected rule block for <hr>, got %+v", doc.Blocks[1])
	}

	// Verify multi-block <div align="center"> and <center> applied alignment and kept block comment.
	if doc.Blocks[2].Kind != "heading" || doc.Blocks[2].Align != "center" || doc.Blocks[2].Text() != "Centered Title" {
		t.Fatalf("expected centered heading, got %+v", doc.Blocks[2])
	}
	if doc.Blocks[3].Kind != "paragraph" || doc.Blocks[3].Align != "center" || strings.Contains(doc.Blocks[3].Text(), "<!--") {
		t.Fatalf("expected centered paragraph without inline comment, got %+v", doc.Blocks[3])
	}
	if doc.Blocks[4].Kind != "raw" || !isHTMLCommentBlock(doc.Blocks[4].Text()) {
		t.Fatalf("expected inner comment raw block, got %+v", doc.Blocks[4])
	}
	if doc.Blocks[5].Kind != "paragraph" || doc.Blocks[5].Align != "center" || doc.Blocks[5].Text() != "Second centered line" {
		t.Fatalf("expected centered line from <center>, got %+v", doc.Blocks[5])
	}
	if doc.Blocks[6].Kind != "paragraph" || doc.Blocks[6].Align != "center" || doc.Blocks[6].Text() != "Tail line" {
		t.Fatalf("expected second centered line from <center>, got %+v", doc.Blocks[6])
	}
	if doc.Blocks[7].Kind != "raw" || !isHTMLCommentBlock(doc.Blocks[7].Text()) {
		t.Fatalf("expected standalone comment block, got %+v", doc.Blocks[7])
	}
	if doc.Blocks[8].Kind != "image" || doc.Blocks[8].Align != "right" || doc.Blocks[8].ImageWidth != 240 || doc.Blocks[8].URL != "assets/pic.png" {
		t.Fatalf("expected right-aligned single-block div image, got %+v", doc.Blocks[8])
	}

	// ExportHTML omits comment blocks and emits <kbd>.
	exportedHTML := ExportHTML(doc)
	if !strings.Contains(exportedHTML, "<kbd>Ctrl</kbd>") || !strings.Contains(exportedHTML, "<kbd>&lt;</kbd>") {
		t.Fatalf("ExportHTML missing <kbd>: %s", exportedHTML)
	}
	if strings.Contains(exportedHTML, "block comment") || strings.Contains(exportedHTML, "standalone comment") {
		t.Fatalf("ExportHTML should omit HTML comment blocks: %s", exportedHTML)
	}

	// Partial edit inside <div align="center"> exports individual aligned blocks while keeping <center> verbatim.
	e := document.NewEngine(doc)
	e.Replace(e.Doc.Leaves()[3].Start, e.Doc.Leaves()[3].End, "Edited centered paragraph.")
	partial := ExportMarkdown(e.Doc)
	if !strings.Contains(partial, `<h1 align="center">Centered Title</h1>`) ||
		!strings.Contains(partial, `<p align="center">Edited centered paragraph.</p>`) ||
		!strings.Contains(partial, "<center>\n\nSecond centered line\n\nTail line\n\n</center>") {
		t.Fatalf("unexpected partial export:\n%s", partial)
	}

	// Round-trip freshly created <kbd> without ImportSource (including nested bold and '<').
	fresh := document.New()
	fresh.Blocks = []*document.Block{{
		ID:   document.NewID(),
		Kind: "paragraph",
		Runs: []document.Run{
			{Text: "Hit "},
			{Text: "Cmd", Style: document.Style{Kbd: true, Bold: true}},
			{Text: "+"},
			{Text: "<", Style: document.Style{Kbd: true}},
		},
	}}
	md := ExportMarkdown(fresh)
	if !strings.Contains(md, "<kbd>**Cmd**</kbd>+<kbd>&lt;</kbd>") {
		t.Fatalf("unexpected fresh <kbd> markdown: %q", md)
	}
	reloaded := ImportMarkdown(md)
	if !sameDocumentSemantics(fresh, reloaded) {
		t.Fatalf("fresh <kbd> round-trip mismatch:\n md=%s\n got=%+v", md, reloaded.Blocks[0].Runs)
	}
}

func TestIssue383LeadingBracketAndBlockSyntaxRoundTrip(t *testing.T) {
	t.Run("literal-leading-brackets-and-block-prefixes-roundtrip", func(t *testing.T) {
		nestedBullet1 := document.NewBlock("bullet", "父项")
		nestedBullet2 := document.NewBlock("bullet", "[子项] 二层")
		nestedBullet2.Indent = 1
		nestedBullet3 := document.NewBlock("bullet", "[孙项] 三层")
		nestedBullet3.Indent = 2

		styledQuote := document.NewBlock("quote", "[高亮引用] 内容")
		styledQuote.Background = "light-yellow"

		quotedList := &document.Block{
			ID:   document.NewID(),
			Kind: "blockquote",
			Children: []*document.Block{
				document.NewBlock("bullet", "引用父项"),
				func() *document.Block { b := document.NewBlock("bullet", "引用二层"); b.Indent = 1; return b }(),
				func() *document.Block {
					b := document.NewBlock("bullet", "[引用三层] 文本")
					b.Indent = 2
					return b
				}(),
			},
		}

		cases := []struct {
			name   string
			blocks []*document.Block
		}{
			{
				name: "paragraph-leading-bracket-followed-by-prose",
				blocks: []*document.Block{
					document.NewBlock("paragraph", "[重要] 会议纪要"),
					document.NewBlock("paragraph", "后续正文不能被公式块吞掉"),
				},
			},
			{
				name: "paragraph-literal-link-footnote-and-backslash-bracket",
				blocks: []*document.Block{
					document.NewBlock("paragraph", "[not a link](/foo/bar)"),
					document.NewBlock("paragraph", "[^1]: literal footnote"),
					document.NewBlock("paragraph", `[x\]`),
					document.NewBlock("paragraph", "第一行\u2028[第二行] 软换行"),
				},
			},
			{
				name: "task-and-list-leading-brackets",
				blocks: []*document.Block{
					document.NewBlock("task", "[] 同类任务"),
					document.NewBlock("bullet", "[a] b"),
					document.NewBlock("bullet", "[ ] 非任务项"),
					document.NewBlock("bullet", "[x] 非已完成任务"),
					nestedBullet1,
					nestedBullet2,
					nestedBullet3,
				},
			},
			{
				name: "quote-literal-alert-and-nested-quoted-list",
				blocks: []*document.Block{
					document.NewBlock("quote", "[!NOTE]"),
					document.NewBlock("quote", "> 同类引用"),
					document.NewBlock("quote", "> 第一行\u2028> 第二行"),
					styledQuote,
					quotedList,
					document.NewBlock("callout", "==="),
					document.NewBlock("callout", "--"),
				},
			},
			{
				name: "literal-block-prefixes-in-lists-and-paragraphs",
				blocks: []*document.Block{
					document.NewBlock("bullet", "- 同类列表"),
					document.NewBlock("bullet", "+ 加号项"),
					document.NewBlock("bullet", "1. 数字项"),
					document.NewBlock("bullet", "> 引用文本"),
					document.NewBlock("bullet", "## 标题文本"),
					document.NewBlock("task", "- 任务里的横杠"),
					document.NewBlock("numbered", "2. 编号里的数字"),
					document.NewBlock("paragraph", "    【】 保持正文"),
					document.NewBlock("paragraph", "\t制表符开头"),
					document.NewBlock("paragraph", "    - 四格横杠"),
					document.NewBlock("paragraph", "    [重要] 四格方括号"),
					document.NewBlock("paragraph", "- 普通段落横杠"),
					document.NewBlock("paragraph", "+ 普通段落加号"),
					document.NewBlock("paragraph", "> 普通段落大于号"),
					document.NewBlock("paragraph", "# 普通段落井号"),
					document.NewBlock("paragraph", "1. 普通段落编号"),
					document.NewBlock("paragraph", "2) 普通段落右括号编号"),
					document.NewBlock("paragraph", "---"),
					document.NewBlock("paragraph", "~~~"),
					{ID: document.NewID(), Kind: "paragraph", Runs: []document.Run{{Text: "$$", Style: document.Style{NoMath: true}}}},
					document.NewBlock("paragraph", "标题行\u2028---"),
					document.NewBlock("paragraph", "标题行\u2028==="),
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				doc := document.New()
				doc.Blocks = tc.blocks
				if err := doc.Validate(); err != nil {
					t.Fatalf("fixture invalid: %v", err)
				}
				md1 := ExportMarkdown(doc)
				reloaded1 := ImportMarkdown(md1)
				if err := reloaded1.Validate(); err != nil {
					t.Fatalf("reloaded1 invalid: %v\nmd:\n%s", err, md1)
				}
				if !sameBlockSliceSemantics(doc.Blocks, reloaded1.Blocks) {
					for i := 0; i < max(len(doc.Blocks), len(reloaded1.Blocks)); i++ {
						if i >= len(doc.Blocks) || i >= len(reloaded1.Blocks) || !sameBlockSemantics(doc.Blocks[i], reloaded1.Blocks[i]) {
							var wb, gb any
							if i < len(doc.Blocks) {
								wb = *doc.Blocks[i]
							}
							if i < len(reloaded1.Blocks) {
								gb = *reloaded1.Blocks[i]
							}
							t.Errorf("block %d mismatch:\n  want: %+v\n  got:  %+v", i, wb, gb)
						}
					}
					t.Fatalf("first round-trip mismatch:\nmd:\n%s", md1)
				}
				// Clear ImportSource and verify a second full export/import cycle stays identical.
				reloaded1.ImportSource = ""
				md2 := ExportMarkdown(reloaded1)
				reloaded2 := ImportMarkdown(md2)
				if !sameBlockSliceSemantics(doc.Blocks, reloaded2.Blocks) {
					t.Fatalf("second round-trip mismatch:\nmd2:\n%s\nwant: %+v\ngot:  %+v", md2, doc.Blocks, reloaded2.Blocks)
				}
			})
		}
	})

	t.Run("valid-latex-bracket-math-and-code-blocks-preserved", func(t *testing.T) {
		const mixed = "\\[重要] 会议纪要\n\n\\[\nx + y\n\\]\n\n\\[a^2 + b^2 = c^2\\]\n\n> \\[\n> \\alpha + \\beta\n> \\]\n\n```\n\\[\nnot math\n```\n\n    \\[indented code]\n\n后续正文\n"
		doc := ImportMarkdown(mixed)
		if err := doc.Validate(); err != nil {
			t.Fatalf("ImportMarkdown(mixed) invalid: %v", err)
		}
		if len(doc.Blocks) != 7 {
			t.Fatalf("expected 7 blocks, got %d: %+v", len(doc.Blocks), doc.Blocks)
		}
		if b := doc.Blocks[0]; b.Kind != "paragraph" || b.Text() != "[重要] 会议纪要" {
			t.Fatalf("block 0 = (%q, %q), want paragraph [重要] 会议纪要", b.Kind, b.Text())
		}
		if b := doc.Blocks[1]; b.Kind != "math" || b.Text() != "x + y" {
			t.Fatalf("block 1 = (%q, %q), want math x + y", b.Kind, b.Text())
		}
		if b := doc.Blocks[2]; b.Kind != "math" || b.Text() != "a^2 + b^2 = c^2" {
			t.Fatalf("block 2 = (%q, %q), want single-line math", b.Kind, b.Text())
		}
		if b := doc.Blocks[3]; b.Kind != "math" || b.Text() != `\alpha + \beta` {
			t.Fatalf("block 3 = %+v, want quoted math", b)
		}
		if b := doc.Blocks[4]; b.Kind != "code" || b.Text() != "\\[\nnot math" {
			t.Fatalf("block 4 = (%q, %q), want untouched fenced code", b.Kind, b.Text())
		}
		if b := doc.Blocks[5]; b.Kind != "code" || b.Text() != `\[indented code]` {
			t.Fatalf("block 5 = (%q, %q), want untouched indented code", b.Kind, b.Text())
		}
		if b := doc.Blocks[6]; b.Kind != "paragraph" || b.Text() != "后续正文" {
			t.Fatalf("block 6 = (%q, %q), want trailing paragraph", b.Kind, b.Text())
		}

		// SourceMap and partial edit preserve original ImportSource spans accurately.
		sm := BuildMarkdownSourceMap(mixed)
		tailOff := len([]rune(mixed[:strings.Index(mixed, "后续正文")]))
		tailAnchor, _, _ := sm.AnchorAtRuneOffset(doc, tailOff)
		if tailAnchor.BlockID != doc.Blocks[6].ID || sm.SourceOffset(doc, tailAnchor) != tailOff {
			t.Fatalf("SourceMap anchor for trailing paragraph = %+v (srcOff=%d, want %d), want block %s",
				tailAnchor, sm.SourceOffset(doc, tailAnchor), tailOff, doc.Blocks[6].ID)
		}
		eng := document.NewEngine(doc)
		lastLeaf := eng.Doc.Leaves()[len(eng.Doc.Leaves())-1]
		eng.Replace(lastLeaf.Start, lastLeaf.End, "已修改尾段")
		exported := ExportMarkdown(eng.Doc)
		if !strings.HasPrefix(exported, "\\[重要] 会议纪要\n\n") || !strings.HasSuffix(exported, "已修改尾段\n") {
			t.Fatalf("partial edit corrupted unedited leading bracket span:\n%s", exported)
		}
	})

	t.Run("no-spurious-escapes-on-headings-tags-and-signed-numbers", func(t *testing.T) {
		doc := document.New()
		h1 := document.NewBlock("heading", "1. 引言")
		h1.Level = 1
		h2 := document.NewBlock("heading", "- 副标题")
		h2.Level = 2
		doc.Blocks = []*document.Block{
			h1,
			h2,
			document.NewBlock("paragraph", "#标签 正常"),
			document.NewBlock("paragraph", "-5°C 到 +10°C"),
		}
		got := ExportMarkdown(doc)
		want := "# 1. 引言\n\n## - 副标题\n\n#标签 正常\n\n-5°C 到 +10°C\n"
		if got != want {
			t.Fatalf("unexpected escaping:\ngot:\n%q\nwant:\n%q", got, want)
		}

		// Plain "$$" paragraph without NoMath still stays a paragraph after save/reload.
		plainDollar := document.New()
		plainDollar.Blocks = []*document.Block{document.NewBlock("paragraph", "$$")}
		reloadedDollar := ImportMarkdown(ExportMarkdown(plainDollar))
		if len(reloadedDollar.Blocks) != 1 || reloadedDollar.Blocks[0].Kind != "paragraph" || reloadedDollar.Blocks[0].Text() != "$$" {
			t.Fatalf("plain $$ paragraph degraded on round-trip: %+v", reloadedDollar.Blocks)
		}
	})
}

// Leading "~~~" and "$$" are escaped so they cannot open a code fence or a
// display formula, but the escape must not swallow a strikethrough that
// follows literal tildes or leave a second "$" free to pair as inline math.
func TestLeadingTildeAndDollarEscapesKeepInlineMarks(t *testing.T) {
	strike := document.Style{Strike: true}
	para := func(runs ...document.Run) *document.Block {
		return &document.Block{ID: document.NewID(), Kind: "paragraph", Runs: runs}
	}
	for _, tc := range []struct {
		name  string
		block *document.Block
		want  string
		// textOnly compares the reloaded text instead of the runs: a leading
		// "$$" without NoMath comes back as escaped literal dollars.
		textOnly bool
	}{
		{"literal-tilde-then-strike", para(document.Run{Text: "~"}, document.Run{Text: "approx", Style: strike}), `\~~~approx~~`, false},
		{"two-literal-tildes-then-strike", para(document.Run{Text: "~~"}, document.Run{Text: "approx", Style: strike}), `\~\~~~approx~~`, false},
		{"literal-tildes-with-trailing-pair", para(document.Run{Text: "~~~a~~"}), `\~\~\~a~~`, false},
		{"strike-text-starting-with-tilde", para(document.Run{Text: "~approx", Style: strike}), `<del>~approx</del>`, false},
		{"strike-after-soft-break", para(document.Run{Text: "x ~"}, document.Run{Text: "approx", Style: strike}), "x  \n" + `\~~~approx~~`, false},
		{"callout-tilde-then-strike", &document.Block{ID: document.NewID(), Kind: "callout", Runs: []document.Run{{Text: "~"}, {Text: "approx", Style: strike}}}, `\~~~approx~~`, false},
		{"leading-double-dollar", para(document.Run{Text: "$$100 and $200$"}), `\$\$100 and $200$`, true},
		{"leading-double-dollar-literal", para(document.Run{Text: "$$100 and $200$", Style: document.Style{NoMath: true}}), `\$\$100 and \$200\$`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := document.New()
			doc.Blocks = []*document.Block{tc.block}
			if err := doc.Validate(); err != nil {
				t.Fatalf("fixture invalid: %v", err)
			}
			md := ExportMarkdown(doc)
			if !strings.Contains(md, tc.want) {
				t.Fatalf("export %q does not contain %q", md, tc.want)
			}
			reloaded := ImportMarkdown(md)
			if len(reloaded.Blocks) != 1 || reloaded.Blocks[0].Kind != tc.block.Kind || reloaded.Blocks[0].Text() != tc.block.Text() ||
				!tc.textOnly && !sameBlockSemantics(tc.block, reloaded.Blocks[0]) {
				t.Fatalf("round-trip changed the block\nmd: %q\nwant: %+v\ngot:  %+v", md, *tc.block, reloaded.Blocks)
			}
			if again := ExportMarkdown(reloaded); again != md {
				t.Fatalf("second export differs:\nfirst:  %q\nsecond: %q", md, again)
			}
		})
	}
}
