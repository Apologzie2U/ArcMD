package editor

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var _ ui.TextInputClient = (*Editor)(nil)

func newTester(markdown string) (*Editor, *ui.Tester) {
	e := New(markdown)
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme()})
	}, 900, 650)
	tt.Frame()
	return e, tt
}

// changeOptions drives the same retained view update used by the settings panel.
func changeOptions(e *Editor, update func(*Options)) {
	options := e.mount.options
	update(&options)
	e.SetOptions(options)
}

func focus(e *Editor, tt *ui.Tester) { e.Focus(); tt.Frame() }

func TestRealRichTypingAndNativeClipboard(t *testing.T) {
	e, tt := newTester("Hello **world**")
	if e.Text() != "Hello world" {
		t.Fatal(e.Text())
	}
	focus(e, tt)
	e.SetSelection(6, 11)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyU)
	if !e.Doc.Blocks[0].Runs[1].Style.Underline {
		t.Fatal("underline is not structural")
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "<u>**world**</u>" {
		t.Fatal("native copy", tt.Clipboard())
	}
	tt.Type("世界😀")
	if e.Text() != "Hello 世界😀" {
		t.Fatal(e.Text())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != "Hello world" {
		t.Fatal("undo text")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyX)
	if e.Text() != "" {
		t.Fatal("cut")
	}
	tt.Key(ui.Cmd, ui.KeyV)
	if e.Text() != "Hello world" {
		t.Fatal("paste")
	}
}
func TestIMEIsOneRichTransaction(t *testing.T) {
	e, tt := newTester("A😀 **cafe**")
	focus(e, tt)
	e.SetSelection(4, 8)
	tt.Frame()
	before := e.Doc.Clone()
	tt.Compose("中文", 2)
	if e.Text() != "A😀 cafe" || e.Version() != 0 {
		t.Fatal("preedit committed")
	}
	if e.Doc.PlainText() != "A😀 中文" {
		t.Fatal("preedit missing")
	}
	tt.Type("中文")
	if e.Text() != "A😀 中文" || !e.Doc.Blocks[0].Runs[1].Style.Bold {
		t.Fatal("composition marks lost")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !reflect.DeepEqual(e.Doc, before) {
		t.Fatal("undo preedit")
	}
	tt.Compose("候选", 2)
	tt.Key(0, ui.KeyEscape)
	tt.Compose("", 0)
	if !reflect.DeepEqual(e.Doc, before) || e.Composing() {
		t.Fatal("cancel changed rich content")
	}
}
func TestGraphemeDeletion(t *testing.T) {
	for _, glyph := range []string{"😀", "e\u0301", "👨‍👩‍👧‍👦", "🇨🇳"} {
		e, tt := newTester("a" + glyph)
		focus(e, tt)
		e.SetSelection(e.Len(), e.Len())
		tt.Frame()
		tt.Key(0, ui.KeyBackspace)
		if e.Text() != "a" {
			t.Fatal("split grapheme", glyph, e.Text())
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		if e.Text() != "a"+glyph {
			t.Fatal("undo")
		}
	}
}
func TestSlashInsertionAndSingleUndo(t *testing.T) {
	e, tt := newTester("")
	focus(e, tt)
	tt.Type("/table")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "table" {
		t.Fatal("slash did not insert table")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != "/table" {
		t.Fatal("slash undo", e.Text())
	}
	tt.Key(0, ui.KeyEscape)
	if e.Text() != "/table" {
		t.Fatal("escape removed query")
	}
}
func TestTableCellInputAndNavigation(t *testing.T) {
	e, tt := newTester("| A | B |\n|---|---|\n| 1 | 2 |")
	focus(e, tt)
	leaves := e.Doc.Leaves()
	e.SetSelection(leaves[2].Start, leaves[2].End)
	tt.Frame()
	tt.Type("中文")
	tt.Key(0, ui.KeyTab)
	tt.Type("x")
	table := e.Doc.Blocks[0]
	if table.Children[1].Children[0].Text() != "中文" || table.Children[1].Children[1].Text() != "x2" {
		t.Fatal("table edit")
	}
	tt.Key(0, ui.KeyTab)
	if len(e.Doc.Blocks[0].Children) != 3 {
		t.Fatal("Tab at end did not add row")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks[0].Children) != 2 {
		t.Fatal("row undo")
	}
}
func TestLayoutCachesUnchangedBlocks(t *testing.T) {
	e, tt := newTester("# Title\n\nFirst\n\nSecond\n\nThird")
	old := e.rows[0].layout
	focus(e, tt)
	e.SetSelection(e.Len(), e.Len())
	tt.Frame()
	tt.Type("!")
	if e.rows[0].layout != old {
		t.Fatal("typing reshaped an unchanged heading")
	}
	for _, size := range [][2]int{{390, 650}, {1200, 800}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		tt.Frame()
		for _, r := range e.rows {
			if r.rect.W <= 0 {
				t.Fatal("invalid width")
			}
		}
	}
}
func TestMarkdownInterchangePreservesOpaqueContent(t *testing.T) {
	source := "---\nkey: value\n---\n\n# Title\n\nHello **bold and *italic*** [link](https://example.com).\n\n<div>custom</div>\n\n$$\nx^2\n$$\n"
	d := ImportMarkdown(source)
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if d.ImportSource != source {
		t.Fatal("lost import source")
	}
	out := ExportMarkdown(d)
	for _, value := range []string{"key: value", "Title", "italic", "https://example.com", "<div>custom</div>", "x^2"} {
		if !strings.Contains(out, value) {
			t.Fatalf("export missing %q", value)
		}
	}
	encoded, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := document.Decode(encoded)
	if err != nil || !reflect.DeepEqual(d, loaded) {
		t.Fatal("native round trip", err)
	}
}
func TestBoldFormatsWithoutMarkdownMarkers(t *testing.T) {
	e, tt := newTester("Hello")
	focus(e, tt)
	e.SetSelection(0, 5)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyB)
	if e.Text() != "Hello" || !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal("⌘B did not format text")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal("undo bold")
	}
}
func TestCaretScrollsAndColumnsPersist(t *testing.T) {
	e, tt := newTester(strings.Repeat("Words to write.\n\n", 90))
	focus(e, tt)
	e.SetSelection(e.Len(), e.Len())
	tt.Frame()
	tt.Type("End")
	tt.Frame()
	tt.Frame()
	if e.Scroll.Y() == 0 {
		t.Fatal("caret did not scroll")
	}
	e.Engine.Insert(document.Columns())
	tt.Frame()
	e.ReplaceText(nil, "Left")
	tt.Frame()
	d := e.Doc.Blocks[len(e.Doc.Blocks)-1]
	if d.Kind != "columns" || d.Children[0].Children[0].Text() != "Left" {
		t.Fatal("column content")
	}
	tt.Advance(time.Second)
}

func TestRichClipboardAndStructurePaste(t *testing.T) {
	e, tt := newTester("**Bold** and *italic*")
	focus(e, tt)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	original := e.Doc.PlainText()
	tt.Key(0, ui.KeyRight)
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyV)
	last := e.Doc.Blocks[len(e.Doc.Blocks)-1]
	if last.Text() != original || !last.Runs[0].Style.Bold || !last.Runs[len(last.Runs)-1].Style.Italic {
		t.Fatal("rich paste lost marks")
	}
	e.Engine.Insert(document.Table(2, 2))
	e.sync()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Key(ui.Cmd, ui.KeyX)
	tt.Key(ui.Cmd, ui.KeyV)
	if err := e.Doc.Validate(); err != nil {
		t.Fatal("invalid clipboard structure", err)
	}
	found := false
	for _, b := range e.Doc.Blocks {
		found = found || b.Kind == "table"
	}
	if !found {
		t.Fatal("clipboard lost table")
	}
}
func TestCodeDecorationKeepsEveryCharacter(t *testing.T) {
	source := "func main() {\n  value := \"hello 世界\" // comment\n  return 42\n}"
	spans := codeSpans(source, pageOf(Page{}, ui.LightTheme()))
	var out strings.Builder
	for _, span := range spans {
		out.WriteString(span.Text)
	}
	if out.String() != source {
		t.Fatal("highlight changed source")
	}
}
func TestBlockDragAndColumnResize(t *testing.T) {
	e, tt := newTester("First\n\nSecond\n\n| A | B |\n|---|---|\n| 1 | 2 |")
	bounds, _ := tt.Find("文档")
	first, second := e.handles[0], e.handles[1]
	tt.Press(ui.Point{X: bounds.X + first.rect.X + 10, Y: bounds.Y + first.rect.Y + 10}, 0)
	tt.MoveTo(ui.Point{X: bounds.X + second.rect.X + 10, Y: bounds.Y + second.rect.Y + 10})
	tt.Release(ui.Point{X: bounds.X + second.rect.X + 10, Y: bounds.Y + second.rect.Y + 10})
	if e.Doc.Blocks[1].Text() != "First" {
		t.Fatal("block drag failed")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Text() != "First" {
		t.Fatal("drag undo failed")
	}
	tt.Frame()
	bounds, _ = tt.Find("文档")
	handle := e.resizers[0]
	tt.Press(ui.Point{X: bounds.X + handle.x, Y: bounds.Y + handle.y + 12}, 0)
	tt.MoveTo(ui.Point{X: bounds.X + handle.x + 35, Y: bounds.Y + handle.y + 12})
	tt.Release(ui.Point{X: bounds.X + handle.x + 35, Y: bounds.Y + handle.y + 12})
	table := e.Doc.Blocks[2]
	if len(table.Widths) != 2 || table.Widths[0] <= table.Widths[1] {
		t.Fatal("column resize failed")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks[2].Widths) != 0 {
		t.Fatal("resize undo failed")
	}
}

func TestNativeReplacementOutsideMarkedText(t *testing.T) {
	e, _ := newTester("abc")
	e.SetSelection(3, 3)
	e.SetMarkedText(nil, "中文", ui.TextInputRange{Start: 2, End: 2})
	r := ui.TextInputRange{Start: 0, End: 1}
	e.ReplaceText(&r, "A")
	if e.Text() != "Abc中文" {
		t.Fatal("native replacement lost committed preedit", e.Text())
	}
	e.Undo()
	if e.Text() != "abc" {
		t.Fatal("native replacement split composition history")
	}
}

func TestNumberedListsCountByIndent(t *testing.T) {
	e, tt := newTester("1. a\n2. b\n   - c\n3. d\n\npara\n\n1. e")
	tt.Frame()
	var got []int
	for _, r := range e.rows {
		if r.leaf.Block.Kind == "numbered" {
			got = append(got, r.number)
		}
	}
	if fmt.Sprint(got) != "[1 2 3 1]" {
		t.Fatal("numbers", got)
	}
}

func TestAddButtonInsertsAnUndoableEmptyParagraph(t *testing.T) {
	e, tt := newTester("First\n\nSecond")
	bounds, _ := tt.Find("文档")
	p := e.handles[0].plus()
	tt.MoveTo(ui.Point{X: bounds.X + p.X + 10, Y: bounds.Y + p.Y + 10})
	tt.ClickAt(ui.Point{X: bounds.X + p.X + 10, Y: bounds.Y + p.Y + 10})
	tt.Frame()
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].Text() != "" || e.slashOpen {
		t.Fatal("add button", e.Text(), e.slashOpen)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 2 || e.Text() != "First\nSecond" {
		t.Fatal("add undo", e.Text())
	}
}

func outlineDoc() *Editor {
	var md strings.Builder
	md.WriteString("# Title\n\n")
	for _, h := range []string{"Alpha", "Beta", "Gamma"} {
		md.WriteString("## " + h + "\n\n" + strings.Repeat("text\n\n", 30))
	}
	return New(md.String())
}

func TestOutlineJumpsToHeading(t *testing.T) {
	e := outlineDoc()
	open := true
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: open, SetOutline: func(o bool) { open = o }})
	}, 1400, 650)
	tt.Frame()
	if len(e.outline) != 4 || !tt.HasText("Gamma") || !e.OutlineOpen() {
		t.Fatal("outline", e.outline)
	}
	if err := tt.Click("跳到 Gamma"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(jumpDuration)
	tt.Frame()
	tt.Frame()
	if e.Scroll.Y() < e.outline[3].y-100 {
		t.Fatal("outline did not scroll", e.Scroll.Y(), e.outline[3].y)
	}
}

// A long outline builds only the rows near what it shows, keeping the
// others' room so that it scrolls as far as before.
func TestLongOutlineBuildsRowsInView(t *testing.T) {
	var md strings.Builder
	md.WriteString("# Title\n\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&md, "## Heading %d\n\ntext\n\n", i)
	}
	e := New(md.String())
	open := true
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: open, SetOutline: func(o bool) { open = o }})
	}, 1400, 650)
	tt.Frame()
	if !tt.HasText("Heading 1") || tt.HasText("Heading 300") {
		t.Fatal("rows out of view were built")
	}
	if e.outlineState.list.MaxY() < 300*outlineRow-650 {
		t.Fatal("outline lost the room of the rows out of view", e.outlineState.list.MaxY())
	}
	e.outlineState.list.SetY(math.MaxFloat32)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Heading 300") || tt.HasText("Heading 1") {
		t.Fatal("scrolled outline does not show its end", e.outlineState.list.Y())
	}
	if err := tt.Click("跳到 Heading 300"); err != nil {
		t.Fatal(err)
	}
}

func TestOutlineCollapses(t *testing.T) {
	e := outlineDoc()
	open := true
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: open, SetOutline: func(o bool) { open = o }})
	}, 1200, 650)
	tt.Frame()
	pad := e.padding
	closeAt, ok := tt.Find("收起目录")
	if !ok {
		t.Fatal("no collapse button")
	}
	if err := tt.Click("收起目录"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(outlineSlide)
	tt.Frame()
	tt.Frame()
	if open || e.OutlineOpen() || tt.HasText("跳到 Gamma") {
		t.Fatal("outline stayed open")
	}
	if e.padding <= pad {
		t.Fatal("page did not take the outline's room back", pad, e.padding)
	}
	// Collapsing leaves the pointer on the button that opens it again.
	if openAt, ok := tt.Find("展开目录"); !ok || openAt != closeAt {
		t.Fatal("open and collapse buttons apart", openAt, closeAt)
	}
	if err := tt.Click("展开目录"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(outlineSlide)
	tt.Frame()
	tt.Frame()
	if !open || e.padding != pad {
		t.Fatal("outline did not open", open, e.padding, pad)
	}
}

func TestOutlineFloatsOverNarrowPage(t *testing.T) {
	e := outlineDoc()
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: true, SetOutline: func(bool) { t.Fatal("narrow outline is not a lasting choice") }})
	}, 700, 650)
	tt.Frame()
	if e.OutlineOpen() || e.outlineState.mode != outlineFloating {
		t.Fatal("narrow page opened the outline beside it")
	}
	if err := tt.Click("展开目录"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !e.OutlineOpen() || !tt.HasText("Beta") {
		t.Fatal("outline did not float open")
	}
	if err := tt.Click("收起目录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if e.OutlineOpen() {
		t.Fatal("outline stayed open")
	}
}

func TestNoOutlineWithoutHeadings(t *testing.T) {
	e := New("# Title\n\ntext\n")
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme(), Outline: true, SetOutline: func(bool) {}})
	}, 1200, 650)
	tt.Frame()
	if e.outlineState.mode != outlineOff || tt.Click("展开目录") == nil {
		t.Fatal("outline without headings")
	}
}

func TestCountWords(t *testing.T) {
	if n := countWords("写作 is simple, 2026 年。"); n != 6 {
		t.Fatal("words", n)
	}
}

func TestSelectionBarFormatsSelection(t *testing.T) {
	e, tt := newTester("Intro\n\nhello world")
	focus(e, tt)
	leaf := e.Doc.Leaves()[1]
	e.SetSelection(leaf.Start, leaf.Start+5)
	tt.Frame()
	if err := tt.Click("加粗"); err != nil {
		t.Fatal(err)
	}
	if run := e.Doc.Blocks[1].Runs[0]; run.Text != "hello" || !run.Style.Bold {
		t.Fatal("selection bar bold", e.Doc.Blocks[1].Runs)
	}
	e.SetSelection(leaf.Start, leaf.Start)
	tt.Frame()
	if tt.HasText("加粗") {
		t.Fatal("selection bar stays without a selection")
	}
}

func TestCodeCopyAndTableBars(t *testing.T) {
	e, tt := newTester("```go\nfmt.Println(1)\n```\n\n| A | B |\n|---|---|\n| 1 | 2 |")
	bounds, _ := tt.Find("文档")
	find := func(kind string) decoration {
		for _, d := range e.decorations {
			if d.kind == kind {
				return d
			}
		}
		t.Fatal("no", kind)
		return decoration{}
	}
	code := find("code")
	b := copyButton(code)
	tt.MoveTo(ui.Point{X: bounds.X + b.X + 10, Y: bounds.Y + b.Y + 10})
	tt.ClickAt(ui.Point{X: bounds.X + b.X + 10, Y: bounds.Y + b.Y + 10})
	if tt.Clipboard() != "fmt.Println(1)" || e.copiedID == "" {
		t.Fatal("copy", tt.Clipboard())
	}
	at := func(r ui.Rect) (float32, float32) { return bounds.X + r.X + r.W/2, bounds.Y + r.Y + r.H/2 }
	click := func(r ui.Rect) {
		x, y := at(r)
		tt.MoveTo(ui.Point{X: x, Y: y})
		tt.Frame()
		tt.ClickAt(ui.Point{X: x, Y: y})
		tt.Frame()
	}
	// The pin at the table's right edge appends a column.
	table := find("table")
	click(pin(table, true, 2))
	if cols := len(e.Doc.Blocks[1].Children[0].Children); cols != 3 {
		t.Fatal("pin column", cols)
	}
	// The row bar selects the second row; its toolbar inserts above it.
	table = find("table")
	click(rowBar(table, 1))
	if !e.tableSel.ok || !e.tableSel.rows || e.tableSel.index != 1 {
		t.Fatal("row bar", e.tableSel)
	}
	if err := tt.Click("在上方插入行"); err != nil {
		t.Fatal(err)
	}
	if rows := len(e.Doc.Blocks[1].Children); rows != 3 || e.Doc.Blocks[1].Children[2].Children[0].Text() != "1" {
		t.Fatal("insert row above", rows)
	}
	// Selecting the first column, then Backspace, deletes it.
	focus(e, tt)
	table = find("table")
	click(columnBar(table, 0))
	tt.Key(0, ui.KeyBackspace)
	if cols := len(e.Doc.Blocks[1].Children[0].Children); cols != 2 || e.Doc.Blocks[1].Children[0].Children[0].Text() != "B" {
		t.Fatal("delete column", cols)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if cols := len(e.Doc.Blocks[1].Children[0].Children); cols != 3 {
		t.Fatal("undo column", cols)
	}
}

func TestCalloutAlertsRoundTrip(t *testing.T) {
	for md, color := range map[string]string{"> [!NOTE]\n> a": "", "> [!TIP]\n> a": "green", "> [!IMPORTANT]\n> a": "purple", "> [!WARNING]\n> a": "yellow", "> [!CAUTION]\n> a": "red"} {
		d := ImportMarkdown(md)
		if len(d.Blocks) != 1 || d.Blocks[0].Kind != "callout" || d.Blocks[0].Color != color || d.Blocks[0].Text() != "a" {
			t.Fatalf("import %q: %+v %q", md, d.Blocks[0], d.Blocks[0].Text())
		}
		if out := strings.TrimSpace(ExportMarkdown(d)); out != md {
			t.Fatalf("export %q: %q", md, out)
		}
	}
}

func TestCalloutIconPicksColor(t *testing.T) {
	e, tt := newTester("> [!NOTE]\n> remember")
	bounds, _ := tt.Find("文档")
	var callout decoration
	for _, d := range e.decorations {
		if d.kind == "callout" {
			callout = d
		}
	}
	icon := calloutIconRect(callout)
	tt.ClickAt(ui.Point{X: bounds.X + icon.X + 10, Y: bounds.Y + icon.Y + 10})
	tt.Frame()
	if !e.colorOpen || !tt.HasText("高亮块颜色") {
		t.Fatal("picker did not open")
	}
	if err := tt.Click("高亮块颜色：" + CalloutName("yellow")); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[0].Color != "yellow" || e.colorOpen {
		t.Fatal("pick", e.Doc.Blocks[0].Color, e.colorOpen)
	}
	if out := ExportMarkdown(e.Doc); !strings.HasPrefix(out, "> [!WARNING]") {
		t.Fatal("export", out)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Color != "" {
		t.Fatal("undo color")
	}
}

func TestBackspaceRemovesEmptiedTable(t *testing.T) {
	e, tt := newTester("Intro\n\n| A | B |\n| --- | --- |\n| C | D |\n\nAfter")
	focus(e, tt)
	// Select the table's text and delete it: the table keeps its shape.
	e.SetSelection(6, 13)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	if e.Doc.Blocks[1].Kind != "table" || !document.Empty(e.Doc.Blocks[1]) {
		t.Fatal("table after clearing", e.Text())
	}
	// Backspace in the emptied table now removes it.
	tt.Key(0, ui.KeyBackspace)
	if len(e.Doc.Blocks) != 2 || e.Text() != "Intro\nAfter" {
		t.Fatalf("table not removed: %q", e.Text())
	}
	tt.Type("!")
	if e.Text() != "Intro!\nAfter" {
		t.Fatalf("caret not above the table: %q", e.Text())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[1].Kind != "table" {
		t.Fatal("undo did not restore the table")
	}
}

func TestCodeLanguagePicker(t *testing.T) {
	e, tt := newTester("```go\nfmt.Println(1)\n```")
	bounds, _ := tt.Find("文档")
	var code decoration
	for _, d := range e.decorations {
		if d.kind == "code" {
			code = d
		}
	}
	b := languageButton(code)
	tt.ClickAt(ui.Point{X: bounds.X + b.X + 10, Y: bounds.Y + b.Y + 10})
	if !e.langOpen {
		t.Fatal("language picker did not open")
	}
	tt.Click("代码语言：Python")
	if e.Doc.Blocks[0].Language != "python" || e.langOpen {
		t.Fatal("language", e.Doc.Blocks[0].Language)
	}
	if md := ExportMarkdown(e.Doc); !strings.HasPrefix(md, "```python") {
		t.Fatal("export", md)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Doc.Blocks[0].Language != "go" {
		t.Fatal("undo language", e.Doc.Blocks[0].Language)
	}
}

func TestListNumbersByDepth(t *testing.T) {
	for _, c := range []struct {
		n, indent int
		want      string
	}{{3, 0, "3"}, {1, 1, "a"}, {27, 1, "aa"}, {4, 2, "iv"}, {9, 5, "ix"}, {2, 3, "2"}} {
		if got := listNumber(c.n, c.indent); got != c.want {
			t.Fatalf("listNumber(%d, %d) = %q, want %q", c.n, c.indent, got, c.want)
		}
	}
}

func TestSlashMenuGridAndSearch(t *testing.T) {
	e, tt := newTester("Intro")
	focus(e, tt)
	e.SetSelection(5, 5)
	tt.Key(0, ui.KeyEnter)
	tt.Type("/")
	if !e.slashOpen {
		t.Fatal("slash menu did not open")
	}
	entries := e.slashEntries()
	if !entries[0].grid || entries[0].item.name != "一级标题" {
		t.Fatal("grid first", entries[0].item.name)
	}
	if err := tt.Click("二级标题"); err != nil {
		t.Fatal(err)
	}
	if b := e.Doc.Blocks[1]; b.Kind != "heading" || b.Level != 2 || b.Text() != "" {
		t.Fatal("grid cell", b.Kind, b.Level, b.Text())
	}
	tt.Type("Plan")
	tt.Key(0, ui.KeyEnter)
	tt.Type("/zzz")
	if len(e.slashEntries()) != 0 || !tt.HasText("未能找到相关结果") {
		t.Fatal("empty result")
	}
	for range 3 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("bg")
	if got := e.slashEntries(); len(got) == 0 || got[0].item.name != "表格" || got[0].grid {
		t.Fatal("search ranking", got)
	}
	tt.Key(0, ui.KeyEnter)
	if e.Doc.Blocks[2].Kind != "table" {
		t.Fatal("enter did not insert the table", e.Doc.Blocks[2].Kind)
	}
}

func TestBlockMenuMovesFoldedSectionsTogether(t *testing.T) {
	for _, action := range []string{"下移", "上移", "shortcut"} {
		t.Run(action, func(t *testing.T) {
			e, tt := newTester("# A\n\nBody A\n\n# B\n\nBody B\n")
			focus(e, tt)
			a, b := e.Doc.Blocks[0].ID, e.Doc.Blocks[2].ID
			e.Engine.ToggleFold(a)
			e.Engine.ToggleFold(b)
			e.SetSelection(0, 0)
			tt.Frame()
			if len(e.handles) != 2 {
				t.Fatal("expected two collapsed headings")
			}
			before := dragBlockTexts(e)
			if action == "shortcut" {
				tt.Key(ui.Alt, ui.KeyDown)
			} else {
				id := a
				if action == "上移" {
					id = b
				}
				e.OpenBlockMenu(id, "")
				tt.Frame()
				tt.Advance(150 * time.Millisecond)
				if err := tt.Click(action); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			if got := dragBlockTexts(e); !reflect.DeepEqual(got, []string{"B", "Body B", "A", "Body A"}) {
				t.Fatalf("moving a heading split the section: %q", got)
			}
			e.Engine.Undo()
			if got := dragBlockTexts(e); !reflect.DeepEqual(got, before) {
				t.Fatalf("one undo did not restore both sections: %q", got)
			}
		})
	}
}

func TestBlockMenuTurnsIndentsAndDeletes(t *testing.T) {
	e, tt := newTester("First\n\nSecond")
	focus(e, tt)
	first := e.Doc.Blocks[0].ID
	e.OpenBlockMenu(first, "")
	tt.Frame()
	if err := tt.Click("一级标题"); err != nil {
		t.Fatal(err)
	}
	if b := e.Doc.Blocks[0]; b.Kind != "heading" || b.Level != 1 || e.menuOpen {
		t.Fatal("turn into", b.Kind, b.Level, e.menuOpen)
	}
	e.OpenBlockMenu(e.Doc.Blocks[1].ID, "")
	tt.Frame()
	r, ok := tt.Find("缩进和对齐")
	if !ok {
		t.Fatal("indent row missing")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if e.menuSub != "indent" {
		t.Fatal("side panel did not open", e.menuSub)
	}
	if err := tt.Click("增加缩进"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[1].Indent != 1 || e.menuOpen {
		t.Fatal("indent", e.Doc.Blocks[1].Indent)
	}
	e.OpenBlockMenu(e.Doc.Blocks[1].ID, "")
	tt.Frame()
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if len(e.Doc.Blocks) != 1 {
		t.Fatal("delete", e.Text())
	}
	e.OpenBlockMenu(e.Doc.Blocks[0].ID, "")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if e.menuOpen {
		t.Fatal("escape did not close the menu")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 2 {
		t.Fatal("undo delete", e.Text())
	}
}

func TestTextColorsAndExport(t *testing.T) {
	e, tt := newTester("Hello world")
	focus(e, tt)
	// The selection bar has no color button: hand-drawn marks stand in for
	// it, and colors stay in the command bar.
	e.SetSelection(6, 11)
	tt.Frame()
	if tt.Click("文字颜色") == nil || tt.Click("应用颜色") == nil {
		t.Fatal("selection bar still has a color button")
	}
	red, blue := "red", "light-blue"
	e.Engine.SetTextColor(&red, &blue)
	r := e.Doc.Blocks[0].Runs[1]
	if r.Text != "world" || r.Style.Color != "red" || r.Style.Highlight != "light-blue" {
		t.Fatal("colors", e.Doc.Blocks[0].Runs)
	}
	// Colors preserve rich styles in Markdown without splitting outer marks.
	e.SetSelection(0, 11)
	tt.Key(ui.Cmd, ui.KeyB)
	md := ExportMarkdown(e.Doc)
	if !strings.HasPrefix(md, "**Hello <span ") || !strings.HasSuffix(md, ">world</span>**\n") {
		t.Fatalf("export %q", md)
	}
	round := ImportMarkdown(md)
	if len(round.Blocks[0].Runs) != 2 || !round.Blocks[0].Runs[0].Style.Bold ||
		!round.Blocks[0].Runs[1].Style.Bold || round.Blocks[0].Runs[1].Style.Color != "red" ||
		round.Blocks[0].Runs[1].Style.Highlight != "light-blue" {
		t.Fatalf("roundtrip %+v", round.Blocks[0].Runs)
	}
	none := ""
	e.Engine.SetTextColor(&none, &none)
	for _, r := range e.Doc.Blocks[0].Runs {
		if r.Style.Color != "" || r.Style.Highlight != "" {
			t.Fatal("reset", r.Style)
		}
	}
}

func TestFindAndReplace(t *testing.T) {
	e, tt := newTester("Apple pie\n\napple tart\n\n| apple | x |\n|---|---|\n| y | z |")
	focus(e, tt)
	tt.Key(ui.Cmd, ui.KeyF)
	if !e.find.open {
		t.Fatal("⌘F did not open find")
	}
	tt.Type("APPLE")
	tt.Frame()
	if len(e.find.matches) != 3 || !tt.HasText("1/3") {
		t.Fatal("matches", len(e.find.matches))
	}
	tt.Key(0, ui.KeyEnter)
	if e.find.current != 1 || !tt.HasText("2/3") {
		t.Fatal("next", e.find.current)
	}
	if err := tt.Click("展开替换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("替换为") {
		t.Fatal("expanding after a search should focus the replacement")
	}
	tt.Type("Pear")
	if err := tt.Click("全部替换"); err != nil {
		t.Fatal(err)
	}
	if e.Text() != "Pear pie\nPear tart\nPear\nx\ny\nz" {
		t.Fatalf("replace all %q", e.Text())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if e.find.open {
		t.Fatal("escape")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !strings.HasPrefix(e.Text(), "Apple pie\napple tart\napple") {
		t.Fatalf("replace all is one undo step %q", e.Text())
	}
	if got := findIn("aAa😀aa", "aa"); fmt.Sprint(got) != "[[0 2] [5 7]]" {
		t.Fatal("findIn", got)
	}
}

func TestReplaceCurrentSkipsInsertedMatches(t *testing.T) {
	e, tt := newTester("🐈 cat and **CAT**")
	focus(e, tt)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("cat")
	if err := tt.Click("替换为"); err != nil {
		t.Fatal(err)
	}
	tt.Type("🐈cat")
	tt.Key(0, ui.KeyEnter)
	if e.Text() != "🐈 🐈cat and CAT" || !tt.HasExactText("2/2") {
		t.Fatalf("did not advance past the inserted match: %q, match %d", e.Text(), e.find.current)
	}
	if err := tt.Click("替换"); err != nil {
		t.Fatal(err)
	}
	if got := ExportMarkdown(e.Doc); got != "🐈 🐈cat and **🐈cat**\n" || !tt.HasExactText("1/2") {
		t.Fatalf("second replacement or wraparound failed: %q, match %d", got, e.find.current)
	}
}

func TestReplaceAllUsesLiteralTextAndEachMatchStyle(t *testing.T) {
	e, tt := newTester("cat one\n\n**cat** two\n\n[cat](https://example.com)")
	original := e.Doc.Clone()
	focus(e, tt)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Type("cat")
	if err := tt.Click("替换为"); err != nil {
		t.Fatal(err)
	}
	tt.Type("# ")
	if err := tt.Click("全部替换"); err != nil {
		t.Fatal(err)
	}
	blocks := e.Doc.Blocks
	if e.Text() != "#  one\n#  two\n# " || blocks[0].Kind != "paragraph" ||
		blocks[0].Runs[0].Style != (document.Style{}) || !blocks[1].Runs[0].Style.Bold ||
		blocks[2].Runs[0].Style.Link != "https://example.com" {
		t.Fatalf("replacement changed formatting: %s", ExportMarkdown(e.Doc))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyZ)
	if !reflect.DeepEqual(e.Doc, original) {
		t.Fatal("one undo should restore all text and formatting")
	}
}

func TestFindReplaceFitsNarrowPaneAndTracksLock(t *testing.T) {
	e, tt := newTester("word")
	focus(e, tt)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Resize(320, 500)
	tt.Frame()
	for _, name := range []string{"查找", "展开替换", "关闭查找 (Esc)"} {
		r, ok := tt.Find(name)
		if !ok || r.X < 0 || r.W < 18 || r.X+r.W > 320 {
			t.Fatalf("%q outside the find bar: %+v", name, r)
		}
	}
	e.SetReadOnly(true)
	tt.Frame()
	if tt.HasExactText("展开替换") || !tt.HasExactText("查找") {
		t.Fatal("locking an open find bar should leave only search available")
	}
	e.SetReadOnly(false)
	tt.Frame()
	if err := tt.Click("展开替换"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("收起替换"); err != nil {
		t.Fatal(err)
	}
	if tt.HasExactText("替换为") {
		t.Fatal("collapsing replace should hide the replacement field")
	}
}

func TestFoldHidesSectionAndRevealsCaret(t *testing.T) {
	e, tt := newTester("# Title\n\n## Part\n\nhidden text\n\n## Next\n\nshown")
	focus(e, tt)
	part := e.Doc.Blocks[1].ID
	var button foldButton
	for _, f := range e.foldButtons {
		if f.id == part {
			button = f
		}
	}
	bounds, _ := tt.Find("文档")
	tt.MoveTo(ui.Point{X: bounds.X + button.rect.X + 8, Y: bounds.Y + button.rect.Y + 8})
	tt.Frame()
	tt.ClickAt(ui.Point{X: bounds.X + button.rect.X + 8, Y: bounds.Y + button.rect.Y + 8})
	tt.Frame()
	if !e.Doc.Blocks[1].Folded {
		t.Fatal("fold button")
	}
	for _, r := range e.rows {
		if r.leaf.Block.Text() == "hidden text" {
			t.Fatal("folded block still laid out")
		}
	}
	// The caret moving into the folded section opens it.
	leaf := e.Doc.Leaves()[2]
	e.SetSelection(leaf.Start+2, leaf.Start+2)
	tt.Frame()
	if e.Doc.Blocks[1].Folded {
		t.Fatal("caret did not reveal")
	}
	// Undo does not refold.
	e.ToggleFoldAtCaret()
	tt.Frame()
	if e.Doc.Blocks[1].Folded {
		t.Fatal("paragraphs do not fold")
	}
}

func TestMergeCellsFromSelection(t *testing.T) {
	e, tt := newTester("| a | b |\n|---|---|\n| c | d |")
	focus(e, tt)
	leaves := e.Doc.Leaves()
	e.SetSelection(leaves[0].Start, leaves[3].End)
	tt.Frame()
	if err := tt.Click("合并单元格"); err != nil {
		t.Fatal(err)
	}
	cell := e.Doc.Blocks[0].Children[0].Children[0]
	if cell.ColSpan != 2 || cell.RowSpan != 2 || len(e.Doc.Leaves()) != 1 {
		t.Fatal("merge", cell.ColSpan, cell.RowSpan)
	}
	tt.Frame()
	var rect ui.Rect
	for _, r := range e.rows {
		if r.leaf.Block == cell {
			rect = r.rect
		}
	}
	table := e.decorations[len(e.decorations)-1]
	if rect.W != table.rect.W || rect.H != table.rect.H {
		t.Fatal("merged cell does not fill the table", rect, table.rect)
	}
	e.SplitCaretCell()
	if len(e.Doc.Leaves()) != 4 {
		t.Fatal("split")
	}
	leaves = e.Doc.Leaves()
	e.SetSelection(leaves[0].Start, leaves[1].End)
	tt.Frame()
	tt.Click("单元格背景颜色")
	if err := tt.Click("单元格背景：浅蓝"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[0].Children[0].Children[1].Background != "light-blue" {
		t.Fatal("cell background")
	}
}

func TestCalloutEmoji(t *testing.T) {
	e, tt := newTester("> [!TIP]\n> Keep going")
	e.OpenColorPicker(e.Doc.Blocks[0].ID)
	tt.Frame()
	if err := tt.Click("图标：🎉"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[0].Emoji != "🎉" {
		t.Fatal("emoji", e.Doc.Blocks[0].Emoji)
	}
	e.OpenColorPicker(e.Doc.Blocks[0].ID)
	tt.Frame()
	tt.Click("使用颜色图标")
	if e.Doc.Blocks[0].Emoji != "" || e.Doc.Blocks[0].Color != "green" {
		t.Fatal("back to color icon")
	}
}

func TestEnterBeforeHeadingUnderImage(t *testing.T) {
	e, tt := newTester("![](photo.png)\n\n#### **四级标题**")
	before := e.Doc.Clone()
	heading := e.Doc.Leaves()[1]
	bounds, _ := tt.Find("文档")
	caret, _, ok := e.BoundsForRange(ui.TextInputRange{Start: heading.Start, End: heading.Start})
	if !ok {
		t.Fatal("missing heading caret")
	}
	tt.ClickAt(ui.Point{X: bounds.X + caret.X + 1, Y: bounds.Y + caret.Y + caret.H/2})
	tt.Key(0, ui.KeyEnter)
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[1].Kind != "paragraph" || e.Doc.Blocks[1].Text() != "" ||
		!document.SameBlock(e.Doc.Blocks[0], before.Blocks[0]) || !document.SameBlock(e.Doc.Blocks[2], before.Blocks[1]) {
		t.Fatalf("Enter at the start of the heading: %v", blockKindsAndTexts(e.Doc.Blocks))
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !document.SameDocument(e.Doc, before) || e.Caret != heading.Start || e.Anchor != heading.Start {
		t.Fatal("undo did not restore the heading and its caret")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	tt.Type("图片说明")
	p := e.Doc.Blocks[1]
	if p.Text() != "图片说明" || p.Runs[0].Style != (document.Style{}) {
		t.Fatalf("typing in the inserted paragraph: %+v", p)
	}
	saved := ExportMarkdown(e.Doc)
	if got := ImportMarkdown(saved).Blocks; len(got) != 3 || got[0].Kind != "image" || got[1].Text() != "图片说明" ||
		got[1].Kind != "paragraph" || got[2].Kind != "heading" || got[2].Level != 4 || got[2].Text() != "四级标题" {
		t.Fatalf("Markdown round trip after typing: %q", saved)
	}
}

func TestClickingBetweenBlocksDoesNotInsertParagraph(t *testing.T) {
	const code = "```go\nvar x = 1\n```"
	const formula = "$$\nx^2\n$$"
	for _, tc := range []struct{ name, first, second string }{
		{"code-code", code, code},
		{"math-math", formula, formula},
		{"code-math", code, formula},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester("# Title\n\n" + tc.first + "\n\n" + tc.second)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			focus(e, tt)
			bounds, ok := tt.Find("文档")
			if !ok || len(e.handles) != 3 {
				t.Fatal("expected an editor with a title and two consecutive blocks")
			}
			// The old insertion strip was centered 4 DIP above the next block.
			x := bounds.X + e.padding + e.bodyWidth()/2
			y := bounds.Y + e.indexedHandle(2).top - 4
			tt.MoveTo(ui.Point{X: x, Y: y})
			tt.Frame()
			if got := tt.Cursor(); got == s.CursorPointer {
				t.Error("hovering between blocks shows a clickable insertion target")
			}
			before := e.Revision()
			tt.ClickAt(ui.Point{X: x, Y: y})
			if e.Revision() != before || len(e.Doc.Blocks) != 3 {
				t.Fatal("clicking between blocks edited the document")
			}
		})
	}
}

func TestClickingDocumentEndAddsAnUndoableParagraph(t *testing.T) {
	e, tt := newTester("# Title\n\n```go\nx\n```")
	focus(e, tt)
	bounds, _ := tt.Find("文档")
	end, ok := e.endParagraphRect()
	if !ok {
		t.Fatal("expected an insertion target after the final code block")
	}
	x, y := bounds.X+end.X+40, bounds.Y+end.Y+end.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	if _, ok := e.hoveredEndParagraph(); !ok || tt.Cursor() != s.CursorPointer {
		t.Fatalf("document-end insertion target is not active: cursor=%v", tt.Cursor())
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[2].Kind != "paragraph" || e.Doc.Blocks[2].Text() != "" {
		t.Fatalf("click at the end did not append an empty paragraph: %q", e.Text())
	}
	if _, ok := e.endParagraphRect(); ok {
		t.Fatal("a trailing paragraph needs no insertion target")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 2 {
		t.Fatal("appending a paragraph is not its own undo step")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Type("after")
	if len(e.Doc.Blocks) != 3 || e.Doc.Blocks[2].Text() != "after" || e.Doc.Blocks[1].Text() != "x" {
		t.Fatalf("click at the end did not focus the new paragraph: %q", e.Text())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(e.Doc.Blocks) != 2 {
		t.Fatal("expected the final code block after undoing the insertion and typing")
	}
	e.SetReadOnly(true)
	tt.Frame()
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.ClickAt(ui.Point{X: x, Y: y})
	if _, ok := e.endParagraphRect(); ok || len(e.Doc.Blocks) != 2 {
		t.Fatal("a read-only page offers an insertion target")
	}
}

func TestBlockMenuFitsShortViewport(t *testing.T) {
	var paras []string
	for i := 1; i <= 24; i++ {
		paras = append(paras, fmt.Sprintf("Paragraph %d with enough text to scroll.", i))
	}
	e := New(strings.Join(paras, "\n\n"))
	marks := map[string]string{}
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width:          w,
			Theme:          c.Theme(),
			Bookmarks:      marks,
			ToggleBookmark: func(string) {},
			BookmarkKey:    "⌘D",
		})
	}, 900, 650)
	tt.Frame()
	focus(e, tt)

	assertWithin := func(label string, minH, w, h float32) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		if r.W <= 0 || r.H < minH || r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
			t.Fatalf("%q rect %+v overflows or clips in viewport %gx%g (want H>=%g)", label, r, w, h, minH)
		}
		return r
	}

	// Single-frame scroll putting the last block near the bottom edge of a 640x620 viewport:
	// menu flips above immediately without 1-frame lag, and every item including bookmark and
	// add-below stays completely visible without clipping or inner scrolling.
	tt.Resize(640, 620)
	tt.Frame()
	lastBlock := e.Doc.Blocks[len(e.Doc.Blocks)-1]
	lastID := lastBlock.ID
	lastEnd := e.Len()
	lastCaret, _, ok := e.BoundsForRange(ui.TextInputRange{Start: lastEnd, End: lastEnd})
	if !ok {
		t.Fatal("missing bounds for last block")
	}
	e.Scroll.SetY(max(0, lastCaret.Y-(620-44)))
	beforeCount := len(e.Doc.Blocks)
	e.OpenBlockMenu(lastID, "")
	tt.Frame()
	for _, label := range []string{"一级标题", "缩进和对齐", "剪切", "复制", "创建副本", "删除", "上移", "下移", "添加书签", "在下方添加"} {
		minH := float32(32)
		if label == "一级标题" {
			minH = 24
		}
		assertWithin(label, minH*0.95, 640, 620)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	for _, label := range []string{"一级标题", "缩进和对齐", "剪切", "复制", "创建副本", "删除", "上移", "下移", "添加书签", "在下方添加"} {
		minH := float32(32)
		if label == "一级标题" {
			minH = 24
		}
		assertWithin(label, minH, 640, 620)
	}
	if err := tt.Click("创建副本"); err != nil {
		t.Fatal(err)
	}
	if len(e.Doc.Blocks) != beforeCount+1 || e.menuOpen {
		t.Fatalf("duplicate from flipped menu failed: len=%d menuOpen=%v", len(e.Doc.Blocks), e.menuOpen)
	}

	// Scrolled all the way to the bottom (pageBottom leaves ~434px above):
	// menu still flips above immediately on a single frame without overlapping the handle,
	// and inner scroll reaches the bottom item.
	e.Scroll.SetY(1e6)
	lastID = e.Doc.Blocks[len(e.Doc.Blocks)-1].ID
	e.OpenBlockMenu(lastID, "")
	tt.Frame()
	assertWithin("一级标题", 24*0.95, 640, 620)
	tt.Advance(150 * time.Millisecond)
	e.menuScroll.SetY(1e6)
	tt.Frame()
	assertWithin("在下方添加", 32, 640, 620)
	tt.Key(0, ui.KeyEscape)

	// Open with the indent side submenu at the bottom of a narrow and short viewport,
	// and verify every submenu item including 减少缩进 is reachable and clickable.
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	tt.Resize(500, 620)
	tt.Frame()
	e.Scroll.SetY(1e6)
	lastID = e.Doc.Blocks[len(e.Doc.Blocks)-1].ID
	e.Engine.FocusBlock(lastID)
	e.Engine.Indent(1)
	e.sync()
	e.OpenBlockMenu(lastID, "indent")
	tt.Frame()
	for _, label := range []string{"左对齐", "居中对齐", "右对齐", "增加缩进", "减少缩进"} {
		assertWithin(label, 32*0.95, 500, 620)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	for _, label := range []string{"左对齐", "居中对齐", "右对齐", "增加缩进", "减少缩进"} {
		assertWithin(label, 32, 500, 620)
	}
	if err := tt.Click("减少缩进"); err != nil {
		t.Fatal(err)
	}
	if e.Doc.Blocks[len(e.Doc.Blocks)-1].Indent != 0 || e.menuOpen {
		t.Fatalf("outdent from side menu failed: indent=%d menuOpen=%v", e.Doc.Blocks[len(e.Doc.Blocks)-1].Indent, e.menuOpen)
	}

	// Medium-height viewport (720px) with the handle near the vertical middle:
	// neither side fits the full 446px menu, so the menu stays strictly on the
	// larger side without overlapping the handle, and scrolls internally.
	tt.Resize(640, 720)
	tt.Frame()
	midHandle := e.handles[len(e.handles)/2]
	e.Scroll.SetY(midHandle.rect.Y - 350)
	tt.Frame()
	bounds, _ := tt.Find("文档")
	handleWin := ui.Rect{
		X: bounds.X + midHandle.rect.X,
		Y: bounds.Y + midHandle.rect.Y,
		W: midHandle.rect.W,
		H: midHandle.rect.H,
	}
	e.OpenBlockMenu(midHandle.id, "")
	tt.Frame()
	topCell := assertWithin("一级标题", 24*0.95, 640, 720)
	if !(topCell.Y+topCell.H <= handleWin.Y || topCell.Y >= handleWin.Y+handleWin.H) {
		t.Fatalf("menu overlaps handle rect %+v: top cell at %+v", handleWin, topCell)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	topCell = assertWithin("一级标题", 24, 640, 720)
	if !(topCell.Y+topCell.H <= handleWin.Y || topCell.Y >= handleWin.Y+handleWin.H) {
		t.Fatalf("settled menu overlaps handle rect %+v: top cell at %+v", handleWin, topCell)
	}
	e.menuScroll.SetY(1e6)
	tt.Frame()
	addRow := assertWithin("在下方添加", 32, 640, 720)
	if !(addRow.Y+addRow.H <= handleWin.Y || addRow.Y >= handleWin.Y+handleWin.H) {
		t.Fatalf("scrolled menu overlaps handle rect %+v: bottom row at %+v", handleWin, addRow)
	}
	if err := tt.Click("在下方添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !e.slashOpen {
		t.Fatal("expected slash menu after clicking 在下方添加 in medium viewport")
	}
	tt.Key(0, ui.KeyEscape)

	// Ultra-short viewport shorter than the menu itself: scrolling reaches bottom items.
	tt.Resize(640, 300)
	tt.Frame()
	e.Scroll.SetY(1e6)
	lastID = e.Doc.Blocks[len(e.Doc.Blocks)-1].ID
	e.OpenBlockMenu(lastID, "")
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	e.menuScroll.SetY(1e6)
	tt.Frame()
	assertWithin("在下方添加", 32, 640, 300)
	if err := tt.Click("在下方添加"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	if !e.slashOpen {
		t.Fatal("expected slash menu after clicking 在下方添加")
	}
	assertWithin("一级标题", 24, 640, 300)
	tt.Key(0, ui.KeyEscape)

	// Multi-block selection menu at the bottom of a short viewport.
	tt.Resize(640, 620)
	tt.Frame()
	e.Scroll.SetY(1e6)
	n := len(e.Doc.Blocks)
	e.SelectBlocks(e.Doc.Blocks[n-2].ID, e.Doc.Blocks[n-1].ID)
	e.OpenBlockMenu(e.Doc.Blocks[n-2].ID, "")
	tt.Frame()
	assertWithin("下移", 32*0.95, 640, 620)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	assertWithin("下移", 32, 640, 620)
	if err := tt.Click("下移"); err != nil {
		t.Fatal(err)
	}
	if e.menuOpen {
		t.Fatal("expected multi-block menu to close after clicking 下移")
	}
}

func TestSlashAndCompletionMenusFollowArrowKeys(t *testing.T) {
	e := New("")
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width:  w,
			Theme:  c.Theme(),
			Attach: func() {},
			WikiSuggest: func(string) []WikiItem {
				var out []WikiItem
				for i := 1; i <= 8; i++ {
					out = append(out, WikiItem{Name: fmt.Sprintf("Doc %d", i), Hint: "Space"})
				}
				return out
			},
			EmojiSuggest: func(string) []EmojiItem {
				var out []EmojiItem
				for i := 1; i <= 8; i++ {
					out = append(out, EmojiItem{Emoji: "😀", Name: fmt.Sprintf("sm%d", i)})
				}
				return out
			},
		})
	}, 900, 650)
	tt.Frame()
	focus(e, tt)

	assertRowVisible := func(label string, minH, winW, winH float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		if r.W <= 0 || r.H < minH || r.X < 0 || r.Y < 0 || r.X+r.W > winW || r.Y+r.H > winH {
			t.Fatalf("%q rect %+v not fully visible in %gx%g (want H>=%g)", label, r, winW, winH, minH)
		}
	}

	// 1. Slash menu: compact default layout fits all top-level entries cleanly on 900x650
	// without scrolling; in a constrained short viewport, arrowing down/up scrolls items
	// into full view and manual scroll stays put.
	tt.Type("/")
	tt.Advance(150 * time.Millisecond)
	if !e.slashOpen {
		t.Fatal("slash menu did not open")
	}
	assertRowVisible("一级标题", 24, 900, 650)
	assertRowVisible("表格", 30, 900, 650)
	assertRowVisible("折叠块", 30, 900, 650)
	assertRowVisible("分栏", 30, 900, 650)
	assertRowVisible("公式", 30, 900, 650)
	assertRowVisible("链接到文档", 30, 900, 650)
	assertRowVisible("图表与白板", 30, 900, 650)
	if e.slashScroll.Y() != 0 {
		t.Fatalf("expected compact slash menu without scroll on 900x650, got scroll.Y=%v", e.slashScroll.Y())
	}

	// Constrain viewport height so slash menu scrolls via inner Scroll container.
	tt.Resize(900, 210)
	tt.Advance(150 * time.Millisecond)
	entries := e.slashEntries()
	for i := 0; i < len(entries)-1; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	if e.slashScroll.Y() <= 0 {
		t.Fatalf("expected constrained slash menu to scroll down, got scroll.Y=%v", e.slashScroll.Y())
	}
	assertRowVisible("图表与白板", 30, 900, 210)

	for i := 0; i < len(entries)-1; i++ {
		tt.Key(0, ui.KeyUp)
	}
	tt.Frame()
	if e.slashIndex != 0 {
		t.Fatalf("expected slashIndex 0 after arrowing back up, got %d", e.slashIndex)
	}
	if e.slashScroll.Y() != 0 {
		t.Fatalf("expected slashScroll.Y=0 at top, got %v", e.slashScroll.Y())
	}
	assertRowVisible("一级标题", 24, 900, 210)

	e.slashScroll.SetY(40)
	tt.Frame()
	if e.slashScroll.Y() <= 0 {
		t.Fatalf("expected manual slash scroll to persist, got %v", e.slashScroll.Y())
	}

	tt.Resize(900, 650)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyBackspace)

	// 2. Wiki completion menu: 9 items (8 suggestions + 新建文档) inside an 8-row scroll area.
	tt.Type("[[new")
	tt.Advance(150 * time.Millisecond)
	if !e.wiki.open || len(e.wiki.items) != 9 {
		t.Fatalf("expected 9 wiki items, open=%v len=%d", e.wiki.open, len(e.wiki.items))
	}
	for range 8 {
		tt.Key(0, ui.KeyDown)
	}
	if e.wiki.scroll.Y() <= 0 {
		t.Fatalf("expected wiki menu to scroll down, got %v", e.wiki.scroll.Y())
	}
	assertRowVisible("链接到 new", 36, 900, 650)

	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)

	// 3. Emoji/mention completion menu in a short viewport (640x220).
	tt.Resize(640, 220)
	tt.Frame()
	tt.Type(":sm")
	tt.Advance(150 * time.Millisecond)
	if !e.complete.open || len(e.complete.items) != 8 {
		t.Fatalf("expected 8 emoji items, open=%v len=%d", e.complete.open, len(e.complete.items))
	}
	for range 7 {
		tt.Key(0, ui.KeyDown)
	}
	if e.complete.scroll.Y() <= 0 {
		t.Fatalf("expected complete menu to scroll down, got %v", e.complete.scroll.Y())
	}
	assertRowVisible(":sm8:", 34, 640, 220)
}

func TestLeftPlusHandleNeverClipped(t *testing.T) {
	md := "# Foldable Heading\n\nParagraph text\n\n- Parent item\n  - Nested child item\n\n" +
		"| Column One Extended Header | Column Two Extended Header | Column Three Extended Header | Column Four Extended Header |\n" +
		"| --- | --- | --- | --- |\n" +
		"| alpha-wide-cell-value | beta-wide-cell-value | gamma-wide-cell-value | delta-wide-cell-value |\n"

	cases := []struct {
		name    string
		width   int
		opts    Options
		wantMin float32
	}{
		{name: "narrow-420", width: 420, wantMin: 4},
		{name: "narrow-560", width: 560, wantMin: 4},
		{name: "narrow-640", width: 640, wantMin: 4},
		{name: "narrow-760", width: 760, wantMin: 4},
		{name: "wide-column-960", width: 960, opts: Options{Column: 1040}, wantMin: 4},
		{name: "full-width-1500", width: 1500, opts: Options{FullWidth: true}, wantMin: 4},
		{name: "full-width-outline-1500", width: 1500, opts: Options{FullWidth: true, Outline: true}, wantMin: 4},
		{name: "outline-open-1100", width: 1100, opts: Options{Outline: true}, wantMin: 4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := New(md)
			tt := ui.NewTester(func() {
				c := ui.Current()

				w := c.Size().Get().Width
				o := tc.opts
				o.Width = w
				o.Theme = c.Theme()
				View(e, o)
			}, float32(tc.width), 700)
			tt.Frame()
			if len(e.handles) < 4 {
				t.Fatalf("expected >=4 handles, got %d", len(e.handles))
			}
			for _, h := range e.handles {
				p := h.plus()
				kind := e.Doc.Blocks[h.index].Kind
				if p.X < tc.wantMin {
					t.Fatalf("%s block %q clipped left edge: plus=%+v padding=%v", tc.name, kind, p, e.padding)
				}
				if p.X+p.W > h.rect.X {
					t.Fatalf("%s block %q plus overlaps grip: plus=%+v grip=%+v", tc.name, kind, p, h.rect)
				}
			}
		})
	}
}

func TestLeftPlusClickOnFoldableHeadingAndTable(t *testing.T) {
	md := "# Foldable Heading\n\nBody paragraph\n\n" +
		"| Column Alpha Long Header | Column Beta Long Header | Column Gamma Long Header | Column Delta Long Header |\n" +
		"| --- | --- | --- | --- |\n" +
		"| one-long-cell | two-long-cell | three-long-cell | four-long-cell |\n"

	for _, width := range []int{560, 1200} {
		for _, kind := range []string{"heading", "table"} {
			t.Run(fmt.Sprintf("%d-%s", width, kind), func(t *testing.T) {
				e := New(md)
				tt := ui.NewTester(func() {
					c := ui.Current()

					w := c.Size().Get().Width
					View(e, Options{Width: w, Theme: c.Theme()})
				}, float32(width), 700)
				tt.Frame()
				before := len(e.Doc.Blocks)
				var target blockHandle
				found := false
				for _, h := range e.handles {
					if e.Doc.Blocks[h.index].Kind == kind {
						target = h
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("missing %s handle", kind)
				}
				bounds, ok := tt.Find("文档")
				if !ok {
					t.Fatal("missing editor bounds")
				}
				p := target.plus()
				cx, cy := bounds.X+p.X+p.W/2, bounds.Y+p.Y+p.H/2
				tt.MoveTo(ui.Point{X: cx, Y: cy})
				tt.ClickAt(ui.Point{X: cx, Y: cy})
				tt.Frame()
				if len(e.BlockSelection()) != 0 {
					t.Fatalf("plus click at %+v hijacked by block selection: %v", p, e.BlockSelection())
				}
				if len(e.Doc.Blocks) != before+1 || e.slashOpen {
					t.Fatalf("plus click on %s should insert without opening a menu: blocks %d->%d slashOpen=%v", kind, before, len(e.Doc.Blocks), e.slashOpen)
				}
				paragraph := e.Doc.Blocks[target.index+1]
				if paragraph.Kind != "paragraph" || paragraph.Text() != "" || e.LeafAt(e.Caret).Block.ID != paragraph.ID {
					t.Fatalf("plus click did not focus an empty paragraph directly below %s", kind)
				}
				tt.Type("/")
				tt.Frame()
				if !e.slashOpen || paragraph.Text() != "/" {
					t.Fatal("typing / in the new paragraph did not open the insertion menu")
				}
			})
		}
	}
}

func TestFullWidthLayoutAndOutline(t *testing.T) {
	md := "# Title\n\n## Section One\n\nParagraph text spanning across the full editor viewport.\n"
	e := New(md)
	var column float32
	full := false
	outline := false
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width:      w,
			Theme:      c.Theme(),
			Column:     column,
			FullWidth:  full,
			Outline:    outline,
			SetOutline: func(v bool) { outline = v },
		})
	}, 1500, 700)

	tt.Frame()
	stdBody, stdPad := e.BodyWidth(), e.Padding()

	column = 1040
	changeOptions(e, func(o *Options) { o.Column = column })
	tt.Frame()
	wideBody, widePad := e.BodyWidth(), e.Padding()
	if wideBody <= stdBody || widePad >= stdPad {
		t.Fatalf("wide should widen body and shrink padding: std=(%v,%v) wide=(%v,%v)", stdBody, stdPad, wideBody, widePad)
	}

	column, full = 0, true
	changeOptions(e, func(o *Options) { o.Column, o.FullWidth = column, full })
	tt.Frame()
	fullBody, fullPad := e.BodyWidth(), e.Padding()
	if fullPad != 80 {
		t.Fatalf("full width left padding = %v; want 80", fullPad)
	}
	if fullBody <= wideBody {
		t.Fatalf("full width should exceed wide column at 1500: wide=%v full=%v", wideBody, fullBody)
	}
	if e.outlineState.buttonTop != 12 {
		t.Fatalf("collapsed outline toggle should sit above title in full width: buttonTop=%v", e.outlineState.buttonTop)
	}

	outline = true
	changeOptions(e, func(o *Options) { o.Outline = outline })
	tt.Frame()
	if e.BodyWidth() >= fullBody {
		t.Fatalf("opening outline beside full-width page should narrow body: before=%v after=%v", fullBody, e.BodyWidth())
	}
	if e.Padding() != 80 {
		t.Fatalf("full width with outline left padding = %v; want 80", e.Padding())
	}
}

func TestPageWidthSwitchResetsTableMotion(t *testing.T) {
	md := "# Title\n\n" +
		"A long paragraph that wraps differently between full width and narrow mode so blocks below it shift vertically.\n\n" +
		"## Wide Table\n\n" +
		"| Alpha | Beta | Gamma | Delta |\n" +
		"| --- | --- | --- | --- |\n" +
		"| one-long-cell-value | two-long-cell-value | three-long-cell-value | four-long-cell-value |\n" +
		"| second-row-alpha | second-row-beta | second-row-gamma | second-row-delta |\n"
	e := New(md)
	var column float32
	full := true
	tt := ui.NewTester(func() {
		c := ui.Current()

		w := c.Size().Get().Width
		View(e, Options{
			Width:     w,
			Theme:     c.Theme(),
			Column:    column,
			FullWidth: full,
		})
	}, 2000, 900)

	tt.Frame()
	// Switch from full width directly to narrow without changing the window width.
	full = false
	column = 680
	tt.Frame()

	if e.motion.moving {
		t.Fatal("switching page width should snap layout immediately instead of gliding blocks/table cells out of alignment")
	}
	for id, b := range e.motion.blocks {
		if b.dx != 0 || b.dy != 0 {
			t.Fatalf("block %q retained motion offset (%v,%v) after page width switch", id, b.dx, b.dy)
		}
	}
	for id, r := range e.motion.tableRows {
		if r.dx != 0 || r.dy != 0 {
			t.Fatalf("table row %q retained motion offset (%v,%v) after page width switch", id, r.dx, r.dy)
		}
	}
	for id, col := range e.motion.tableCols {
		if col.dx != 0 || col.dy != 0 {
			t.Fatalf("table col %q retained motion offset (%v,%v) after page width switch", id, col.dx, col.dy)
		}
	}
}

func TestSlashMenuPasteAndEmptyResultsDoNotBlockArrows(t *testing.T) {
	t.Run("paste-after-slash-dismisses-menu", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/")
		if !e.slashOpen {
			t.Fatal("expected slash menu after typing /")
		}
		tt.SetClipboard("hello world")
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		if e.slashOpen {
			t.Fatal("expected paste after / to dismiss slash menu")
		}
		if e.Text() != "/hello world" {
			t.Fatalf("unexpected text after paste: %q", e.Text())
		}
		end := e.Caret
		tt.Key(0, ui.KeyLeft)
		if e.Caret != end-1 {
			t.Fatalf("KeyLeft did not move caret: got %d want %d", e.Caret, end-1)
		}
		tt.Key(0, ui.KeyRight)
		if e.Caret != end {
			t.Fatalf("KeyRight did not move caret: got %d want %d", e.Caret, end)
		}
		tt.Key(0, ui.KeyEnter)
		if len(e.Doc.Blocks) != 2 {
			t.Fatalf("KeyEnter did not insert block: %d", len(e.Doc.Blocks))
		}
	})

	t.Run("empty-slash-results-allow-arrows-and-enter", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/zzz")
		if !e.slashOpen || len(e.slashEntries()) != 0 || !tt.HasText("未能找到相关结果") {
			t.Fatalf("expected empty slash menu, open=%v len=%d", e.slashOpen, len(e.slashEntries()))
		}
		end := e.Caret
		tt.Key(0, ui.KeyLeft)
		if e.Caret != end-1 {
			t.Fatalf("KeyLeft swallowed on empty slash results: got %d want %d", e.Caret, end-1)
		}
		tt.Key(0, ui.KeyRight)
		if e.Caret != end {
			t.Fatalf("KeyRight swallowed on empty slash results: got %d want %d", e.Caret, end)
		}
		tt.Key(0, ui.KeyEnter)
		if len(e.Doc.Blocks) != 2 || e.slashOpen {
			t.Fatalf("KeyEnter swallowed on empty slash results: blocks=%d open=%v", len(e.Doc.Blocks), e.slashOpen)
		}
	})

	t.Run("filtered-slash-list-allows-horizontal-caret-move", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/bg")
		entries := e.slashEntries()
		if !e.slashOpen || len(entries) == 0 || entries[0].grid {
			t.Fatalf("expected filtered non-grid slash list, open=%v len=%d", e.slashOpen, len(entries))
		}
		end := e.Caret
		tt.Key(0, ui.KeyLeft)
		if e.Caret != end-1 || !e.slashOpen {
			t.Fatalf("KeyLeft inside filtered query: caret=%d want=%d open=%v", e.Caret, end-1, e.slashOpen)
		}
		tt.Key(0, ui.KeyLeft)
		tt.Key(0, ui.KeyLeft) // now at 0, before '/'
		tt.Frame()
		if e.Caret != 0 || e.slashOpen {
			t.Fatalf("moving before / should close slash menu: caret=%d open=%v", e.Caret, e.slashOpen)
		}
	})

	t.Run("empty-slash-query-keeps-grid-horizontal-arrows", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/")
		if !e.slashOpen || e.slashIndex != 0 || !e.slashEntries()[0].grid {
			t.Fatalf("expected grid slash menu at index 0, open=%v idx=%d", e.slashOpen, e.slashIndex)
		}
		tt.Key(0, ui.KeyRight)
		if e.slashIndex != 1 {
			t.Fatalf("expected KeyRight in icon grid to move slashIndex to 1, got %d", e.slashIndex)
		}
	})

	t.Run("paste-methods-and-multiline-arrows-after-slash", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			run  func(tt *ui.Tester)
		}{
			{"cmd-v", func(tt *ui.Tester) { tt.Key(ui.Cmd, ui.KeyV) }},
			{"menu-command", func(tt *ui.Tester) { tt.Command("paste") }},
			{"paste-plain", func(tt *ui.Tester) { tt.Key(ui.Cmd|ui.Shift, ui.KeyV) }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e, tt := newTester("first line")
				focus(e, tt)
				e.SetSelection(e.Len(), e.Len())
				tt.Key(0, ui.KeyEnter)
				tt.Type("/")
				if !e.slashOpen {
					t.Fatal("expected slash menu after typing /")
				}
				tt.SetClipboard("code")
				tc.run(tt)
				tt.Frame()
				if e.slashOpen {
					t.Fatalf("%s did not dismiss slash menu", tc.name)
				}
				if got := e.Doc.Blocks[1].Text(); got != "/code" {
					t.Fatalf("line 2 = %q, want /code", got)
				}
				// Typing more characters into the dismissed /code line must not reopen slash menu.
				tt.Type("x")
				tt.Frame()
				if e.slashOpen {
					t.Fatal("typing after paste resurrected slash menu")
				}
				line2End := e.Caret
				tt.Key(0, ui.KeyLeft)
				if e.Caret != line2End-1 {
					t.Fatalf("KeyLeft blocked: caret=%d want=%d", e.Caret, line2End-1)
				}
				tt.Key(0, ui.KeyRight)
				if e.Caret != line2End {
					t.Fatalf("KeyRight blocked: caret=%d want=%d", e.Caret, line2End)
				}
				tt.Key(0, ui.KeyUp)
				if e.Engine.LeafAt(e.Caret).Block.ID != e.Doc.Blocks[0].ID {
					t.Fatalf("KeyUp did not move caret to block 0 (caret=%d)", e.Caret)
				}
				tt.Key(0, ui.KeyDown)
				if e.Engine.LeafAt(e.Caret).Block.ID != e.Doc.Blocks[1].ID {
					t.Fatalf("KeyDown did not move caret back to block 1 (caret=%d)", e.Caret)
				}
			})
		}
	})

	t.Run("deleting-slash-allows-reopening-slash-menu", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/")
		tt.SetClipboard("text")
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		if e.slashOpen {
			t.Fatal("expected slash menu dismissed on paste")
		}
		for range len("/text") {
			tt.Key(0, ui.KeyBackspace)
		}
		tt.Frame()
		tt.Type("/")
		if !e.slashOpen {
			t.Fatal("expected slash menu to open again after deleting /text and retyping /")
		}
	})

	t.Run("multiline-paste-with-leading-slashes-stays-dismissed", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/")
		tt.SetClipboard("alpha\n/etc/hosts")
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		if e.slashOpen || len(e.Doc.Blocks) != 2 {
			t.Fatalf("unexpected state after multiline paste: open=%v blocks=%d", e.slashOpen, len(e.Doc.Blocks))
		}
		tt.Type(" ")
		tt.Frame()
		if e.slashOpen {
			t.Fatal("editing pasted second line opened slash menu")
		}
		tt.Key(0, ui.KeyUp)
		if e.Engine.LeafAt(e.Caret).Block.ID != e.Doc.Blocks[0].ID {
			t.Fatalf("KeyUp failed to move to block 0 (caret=%d)", e.Caret)
		}
		tt.Type("!")
		tt.Frame()
		if e.slashOpen {
			t.Fatal("typing on pasted first line resurrected slash menu")
		}
	})

	t.Run("escape-keeps-slash-dismissed-within-block-only", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/")
		if !e.slashOpen {
			t.Fatal("expected slash menu open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Type("usr/local")
		tt.Frame()
		if e.slashOpen {
			t.Fatal("typing after Escape in same block reopened slash menu")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Type("/")
		if !e.slashOpen {
			t.Fatal("expected slash menu to open on a new block")
		}
	})

	t.Run("modified-arrows-not-swallowed-when-slash-open", func(t *testing.T) {
		e, tt := newTester("")
		focus(e, tt)
		tt.Type("/co")
		if !e.slashOpen || e.Caret != 3 {
			t.Fatalf("expected /co with caret=3, open=%v caret=%d", e.slashOpen, e.Caret)
		}
		tt.Key(ui.Shift, ui.KeyLeft)
		if e.Anchor != 3 || e.Caret != 2 {
			t.Fatalf("Shift+Left swallowed by slash menu: anchor=%d caret=%d", e.Anchor, e.Caret)
		}
		// Return to collapsed caret so slash menu is open again, then verify Cmd+Left jumps to line start.
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if !e.slashOpen || e.Anchor != 3 || e.Caret != 3 {
			t.Fatalf("expected reopened slash menu at caret=3, open=%v anchor=%d caret=%d", e.slashOpen, e.Anchor, e.Caret)
		}
		tt.Key(ui.Cmd, ui.KeyLeft)
		tt.Frame()
		if e.Anchor != 0 || e.Caret != 0 || e.slashOpen {
			t.Fatalf("Cmd+Left swallowed: anchor=%d caret=%d open=%v", e.Anchor, e.Caret, e.slashOpen)
		}
	})

	t.Run("paste-dismisses-wiki-complete-and-paste-as-table", func(t *testing.T) {
		e, tt := emojiTester("top line", false)
		focus(e, tt)
		e.SetSelection(e.Len(), e.Len())
		tt.Key(0, ui.KeyEnter)
		tt.Type("[[")
		tt.Frame()
		if !e.wiki.open {
			t.Fatal("expected wiki menu open after [[")
		}
		tt.SetClipboard("周")
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		if e.wiki.open {
			t.Fatal("expected paste to dismiss wiki menu")
		}
		tt.Key(0, ui.KeyUp)
		if e.Engine.LeafAt(e.Caret).Block.ID != e.Doc.Blocks[0].ID {
			t.Fatalf("KeyUp blocked after wiki paste: caret=%d", e.Caret)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Type("@")
		tt.Frame()
		if !e.complete.open {
			t.Fatal("expected completion menu open after @")
		}
		tt.SetClipboard("今")
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		if e.complete.open {
			t.Fatal("expected paste to dismiss completion menu")
		}
		tt.Key(0, ui.KeyUp)
		if e.Engine.LeafAt(e.Caret).Block.ID != e.Doc.Blocks[1].ID {
			t.Fatalf("KeyUp blocked after completion paste: caret=%d", e.Caret)
		}

		// PasteAsTable after "/" also dismisses the slash menu.
		e.SetSelection(e.Len(), e.Len())
		tt.Key(0, ui.KeyEnter)
		tt.Type("/")
		if !e.slashOpen {
			t.Fatal("expected slash menu open before PasteAsTable")
		}
		tt.SetClipboard("col1\tcol2\n1\t2")
		if !e.PasteAsTable() {
			t.Fatal("PasteAsTable returned false")
		}
		tt.Frame()
		if e.slashOpen {
			t.Fatal("expected PasteAsTable to dismiss slash menu")
		}
	})
}

func TestVerticalArrowNavigation(t *testing.T) {
	t.Run("headings-and-paragraphs", func(t *testing.T) {
		md := "# asdas\n\n## dasd\n\nasdas\n\n## asdad\n\nasdasd\n\nasda"
		e, tt := newTester(md)
		focus(e, tt)

		// Put caret in the middle of the second H2 ("asdad", block 3).
		h2Leaf, ok := e.Engine.LeafByID(e.Doc.Blocks[3].ID)
		if !ok {
			t.Fatal("missing second H2 block")
		}
		e.SetSelection(h2Leaf.Start+3, h2Leaf.Start+3)
		tt.Frame()

		// Walk up block-by-block from block 3 -> 2 -> 1 -> 0.
		for want := 2; want >= 0; want-- {
			tt.Key(0, ui.KeyUp)
			got := e.Engine.LeafAt(e.Caret).Block.ID
			if got != e.Doc.Blocks[want].ID {
				t.Fatalf("KeyUp from block %d: got block %q want %q (caret=%d)", want+1, got, e.Doc.Blocks[want].ID, e.Caret)
			}
		}

		// Pressing KeyUp on the first block stays in block 0.
		before := e.Caret
		tt.Key(0, ui.KeyUp)
		if e.Caret != before {
			t.Fatalf("KeyUp on first block moved caret from %d to %d", before, e.Caret)
		}

		// Walk all the way down from block 0 -> 5.
		for want := 1; want < len(e.Doc.Blocks); want++ {
			tt.Key(0, ui.KeyDown)
			got := e.Engine.LeafAt(e.Caret).Block.ID
			if got != e.Doc.Blocks[want].ID {
				t.Fatalf("KeyDown to block %d: got block %q want %q (caret=%d)", want, got, e.Doc.Blocks[want].ID, e.Caret)
			}
		}
	})

	t.Run("code-block-and-callout", func(t *testing.T) {
		md := "before\n\n```go\nline1\nline2\n```\n\n> [!NOTE]\n> callout text\n\nafter"
		e, tt := newTester(md)
		focus(e, tt)

		// Start in "before" (block 0), step down into code line 1 -> code line 2 -> callout -> after.
		b0, _ := e.Engine.LeafByID(e.Doc.Blocks[0].ID)
		e.SetSelection(b0.Start+2, b0.Start+2)
		tt.Frame()

		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[1].ID {
			t.Fatalf("KeyDown into code block failed: got %q want %q", got, e.Doc.Blocks[1].ID)
		}
		codeLine1 := e.Caret

		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[1].ID || e.Caret <= codeLine1 {
			t.Fatalf("KeyDown within code block failed: caret=%d prev=%d block=%q", e.Caret, codeLine1, got)
		}

		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[2].ID {
			t.Fatalf("KeyDown out of code block into callout failed: got %q want %q", got, e.Doc.Blocks[2].ID)
		}

		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[3].ID {
			t.Fatalf("KeyDown out of callout failed: got %q want %q", got, e.Doc.Blocks[3].ID)
		}

		// Now walk back up: after -> callout -> code line 2 -> code line 1 -> before.
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[2].ID {
			t.Fatalf("KeyUp into callout failed: got %q want %q", got, e.Doc.Blocks[2].ID)
		}
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[1].ID {
			t.Fatalf("KeyUp into code block failed: got %q want %q", got, e.Doc.Blocks[1].ID)
		}
		codeLine2 := e.Caret
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[1].ID || e.Caret >= codeLine2 {
			t.Fatalf("KeyUp within code block failed: caret=%d prev=%d block=%q", e.Caret, codeLine2, got)
		}
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[0].ID {
			t.Fatalf("KeyUp out of code block failed: got %q want %q", got, e.Doc.Blocks[0].ID)
		}
	})

	t.Run("table-columns", func(t *testing.T) {
		md := "above\n\n| A1 | B1 |\n| --- | --- |\n| A2 | B2 |\n\nbelow"
		e, tt := newTester(md)
		focus(e, tt)

		table := e.Doc.Blocks[1]
		b2 := table.Children[1].Children[1]
		b1 := table.Children[0].Children[1]
		b2Leaf, _ := e.Engine.LeafByID(b2.ID)
		e.SetSelection(b2Leaf.Start+1, b2Leaf.Start+1)
		tt.Frame()

		// B2 -> B1 -> above.
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != b1.ID {
			t.Fatalf("KeyUp from B2: got %q want B1 (%q)", got, b1.ID)
		}
		tt.Key(0, ui.KeyUp)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[0].ID {
			t.Fatalf("KeyUp from B1: got %q want above (%q)", got, e.Doc.Blocks[0].ID)
		}

		// Back down from B1 -> B2 -> below.
		b1Leaf, _ := e.Engine.LeafByID(b1.ID)
		e.SetSelection(b1Leaf.Start+1, b1Leaf.Start+1)
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != b2.ID {
			t.Fatalf("KeyDown from B1: got %q want B2 (%q)", got, b2.ID)
		}
		tt.Key(0, ui.KeyDown)
		if got := e.Engine.LeafAt(e.Caret).Block.ID; got != e.Doc.Blocks[2].ID {
			t.Fatalf("KeyDown from B2: got %q want below (%q)", got, e.Doc.Blocks[2].ID)
		}
	})
}

func TestEditorMultiMountCleanupKeepsPrimaryAlive(t *testing.T) {
	e := New("Primary paragraph")
	showSecond := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			View(e, Options{Width: 420, Theme: c.Theme()})
			ui.Show(showSecond.Get, func() {
				View(e, Options{Width: 420, Theme: c.Theme()})
			})
		})
	}, 900, 620)
	tt.Frame()

	// Unmount the secondary view and ensure primary mount stays registered and reactive.
	showSecond.Set(false)
	tt.Frame()
	if len(e.mounts) != 1 || e.mount == nil {
		t.Fatalf("expected 1 remaining mount after secondary cleanup, got mounts=%d mount=%v", len(e.mounts), e.mount)
	}
	e.SetReadOnly(true)
	tt.Frame()
	if !e.ReadOnly {
		t.Fatal("expected primary mount to reflect SetReadOnly after secondary unmount")
	}
}

func TestBufferBoundaryFastPathMatchesShapeText(t *testing.T) {
	cases := []string{
		"Hello, world!",
		"你好世界",
		"abc中文def",
		"cafe\u0301",
		"hi a\u0301 end",
		"👨‍👩‍👧‍👦",
		"a👨‍👩‍👧‍👦b",
		"🇨🇳🇺🇸",
		"1\ufe0f\u20e32",
		"line1\r\nline2",
	}
	for _, tc := range cases {
		doc := &document.Document{Blocks: []*document.Block{{ID: "b1", Kind: "paragraph", Runs: []document.Run{{Text: tc}}}}}
		buf := newBuffer(doc)
		total := buf.Len()
		for at := 0; at <= total; at++ {
			if off := at - buf.Engine.LeafAt(at).Start; !validUTF16Cursor(tc, off) {
				continue
			}
			for _, dir := range []int{-1, 1} {
				got := buf.boundary(at, dir)
				a, z := buf.lineRange(at)
				var want int
				if dir < 0 && at <= a {
					if a >= 2 && buf.slice(a-2, a) == "\r\n" {
						want = a - 2
					} else {
						want = max(0, a-1)
					}
				} else if dir > 0 && at >= z {
					if z+2 <= buf.Len() && buf.slice(z, z+2) == "\r\n" {
						want = z + 2
					} else {
						want = min(buf.Len(), z+1)
					}
				} else {
					line := textlayout.ShapeText(buf.slice(a, z), s.FontSize(16), 0)
					if dir < 0 {
						want = a + line.PreviousBoundary(at-a)
					} else {
						want = a + line.NextBoundary(at-a)
					}
				}
				if got != want {
					t.Fatalf("case %q at=%d dir=%d: boundary=%d, want=%d", tc, at, dir, got, want)
				}
			}
		}
	}
}

func validUTF16Cursor(text string, target int) bool {
	pos := 0
	for _, r := range text {
		if pos == target {
			return true
		}
		if r > 0xffff {
			pos += 2
		} else {
			pos++
		}
	}
	return pos == target
}
