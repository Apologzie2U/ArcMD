package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHighlightLiveCompileAndRollback(t *testing.T) {
	// 1. Typing ==重要内容== compiles live and exits highlight for subsequent text.
	e, tt := newTester("")
	focus(e, tt)
	typeKeys(tt, "前缀 ==重要内容== 后缀")
	runs := e.Doc.Blocks[0].Runs
	if len(runs) != 3 ||
		runs[0].Text != "前缀 " || runs[0].Style.Highlight != "" ||
		runs[1].Text != "重要内容" || runs[1].Style.Highlight != "light-yellow" ||
		runs[2].Text != " 后缀" || runs[2].Style.Highlight != "" {
		t.Fatalf("live ==highlight== runs = %+v", runs)
	}
	if e.CurrentStyle().Highlight != "" {
		t.Fatalf("typing style leaked Highlight=%q after closing ==", e.CurrentStyle().Highlight)
	}

	// 2. Immediate Backspace after live compile rolls back to literal ==重点==
	// and survives Markdown export/re-import without re-compiling into highlight.
	e, tt = newTester("")
	focus(e, tt)
	typeKeys(tt, "==重点==")
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || runs[0].Text != "重点" || runs[0].Style.Highlight != "light-yellow" {
		t.Fatalf("expected live highlighted run before rollback, got %+v", runs)
	}
	tt.Key(0, ui.KeyBackspace)
	if got := e.Text(); got != "==重点==" {
		t.Fatalf("Backspace rollback text = %q, want ==重点==", got)
	}
	if got := e.Doc.Blocks[0].Runs[0].Style.Highlight; got != "" {
		t.Fatalf("Backspace rollback kept highlight %q", got)
	}
	rolledMD := ExportMarkdown(e.Doc)
	reimported := ImportMarkdown(rolledMD)
	if runs := reimported.Blocks[0].Runs; len(runs) != 1 || runs[0].Text != "==重点==" || runs[0].Style.Highlight != "" {
		t.Fatalf("rolled-back ==重点== did not stay literal after Markdown round-trip (md=%q): %+v", rolledMD, runs)
	}

	// 3. Forward compile: typing opening == before existing 重点== compiles live.
	e, tt = newTester("重点==")
	focus(e, tt)
	e.SetSelection(0, 0)
	typeKeys(tt, "==")
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || runs[0].Text != "重点" || runs[0].Style.Highlight != "light-yellow" {
		t.Fatalf("forward == compile runs = %+v", runs)
	}

	// 4. Anti-misfire cases stay literal without highlight.
	for _, src := range []string{
		"a == b == c",
		"a === b",
		"====",
		"===foo==",
		"\\==escaped==",
		"`==code==`",
		"https://example.com/?a==b==c",
	} {
		ed, ett := newTester("")
		focus(ed, ett)
		typeKeys(ett, src)
		for _, r := range ed.Doc.Blocks[0].Runs {
			if r.Style.Highlight != "" {
				t.Fatalf("input %q misfired highlight: %+v", src, ed.Doc.Blocks[0].Runs)
			}
		}
	}
}

func TestHighlightMarkdownImportNestedAndRoundTrip(t *testing.T) {
	// Nested formatting inside ==...== imports with both styles preserved.
	doc := ImportMarkdown("普通 ==高亮==、==**粗体高亮**==、==*斜体高亮*==、==前 **中** 后==、==**A**== 与 ==**B**==。")
	runs := doc.Blocks[0].Runs
	want := []struct {
		text      string
		bold      bool
		italic    bool
		highlight string
	}{
		{"普通 ", false, false, ""},
		{"高亮", false, false, "light-yellow"},
		{"、", false, false, ""},
		{"粗体高亮", true, false, "light-yellow"},
		{"、", false, false, ""},
		{"斜体高亮", false, true, "light-yellow"},
		{"、", false, false, ""},
		{"前 ", false, false, "light-yellow"},
		{"中", true, false, "light-yellow"},
		{" 后", false, false, "light-yellow"},
		{"、", false, false, ""},
		{"A", true, false, "light-yellow"},
		{" 与 ", false, false, ""},
		{"B", true, false, "light-yellow"},
		{"。", false, false, ""},
	}
	if len(runs) != len(want) {
		t.Fatalf("nested ==...== runs len = %d, want %d:\n%+v", len(runs), len(want), runs)
	}
	for i, w := range want {
		r := runs[i]
		if r.Text != w.text || r.Style.Bold != w.bold || r.Style.Italic != w.italic || r.Style.Highlight != w.highlight {
			t.Fatalf("run[%d] = {Text:%q Bold:%v Italic:%v Highlight:%q}, want %+v",
				i, r.Text, r.Style.Bold, r.Style.Italic, r.Style.Highlight, w)
		}
	}

	// Unclosed, escaped, or space-padded equality comparisons must NOT highlight.
	for _, src := range []string{
		"a == **b**",
		"a == b == c",
		"a === b",
		"==**unclosed**",
		`\==重点\==`,
		`prefix \==重点\== suffix`,
		`&#61;=重点==`,
		`\==**粗体**\==`,
		`==**粗体**\==`,
		`==**粗体**==`[2:], // **粗体**==
	} {
		d := ImportMarkdown(src)
		for _, r := range d.Blocks[0].Runs {
			if r.Style.Highlight != "" {
				t.Fatalf("ImportMarkdown(%q) misfired highlight: %+v", src, d.Blocks[0].Runs)
			}
		}
	}

	// Escaped backslash before == highlights as literal "\" + highlighted span,
	// while mixed highlighted + escaped == keeps each span accurate.
	if d := ImportMarkdown(`\\==重点==`); len(d.Blocks[0].Runs) != 2 ||
		d.Blocks[0].Runs[0].Text != `\` || d.Blocks[0].Runs[0].Style.Highlight != "" ||
		d.Blocks[0].Runs[1].Text != "重点" || d.Blocks[0].Runs[1].Style.Highlight != "light-yellow" {
		t.Fatalf(`ImportMarkdown(\\==重点==) = %+v`, d.Blocks[0].Runs)
	}
	if d := ImportMarkdown(`==真高亮== 与 \==字面量\==`); len(d.Blocks[0].Runs) != 2 ||
		d.Blocks[0].Runs[0].Text != "真高亮" || d.Blocks[0].Runs[0].Style.Highlight != "light-yellow" ||
		d.Blocks[0].Runs[1].Text != " 与 ==字面量==" || d.Blocks[0].Runs[1].Style.Highlight != "" {
		t.Fatalf(`mixed highlight + escaped == = %+v`, d.Blocks[0].Runs)
	}
	// Table cell with escaped pipe \| and escaped \== stays literal.
	if d := ImportMarkdown("| Col |\n| --- |\n| a \\| \\==重点\\== |"); len(d.Blocks) != 1 || d.Blocks[0].Kind != "table" {
		t.Fatalf("expected table block, got %+v", d.Blocks)
	} else {
		cellRuns := d.Blocks[0].Children[1].Children[0].Runs
		if len(cellRuns) != 1 || cellRuns[0].Text != "a | ==重点==" || cellRuns[0].Style.Highlight != "" {
			t.Fatalf("table cell escaped == runs = %+v", cellRuns)
		}
	}

	// Literal == spans (single run, backslash-prefixed, around inline math, and
	// across styled sibling runs) must round-trip without turning into highlight,
	// while ordinary equality comparisons export without extra backslashes.
	literalDocs := []struct {
		name  string
		runs  []document.Run
		clean string // if non-empty, exported markdown must equal this
	}{
		{name: "standalone literal", runs: []document.Run{{Text: "==undoable=="}}},
		{name: "backslash literal", runs: []document.Run{{Text: `\==literal==`}}},
		{name: "around inline math", runs: []document.Run{{Text: "==$x+1$=="}}},
		{name: "across bold run", runs: []document.Run{{Text: "=="}, {Text: "bold", Style: document.Style{Bold: true}}, {Text: "=="}}},
		{name: "equality comparison", runs: []document.Run{{Text: "a == b == c"}}, clean: "a == b == c\n"},
		{name: "triple equals", runs: []document.Run{{Text: "a === b"}}, clean: "a === b\n"},
	}
	for _, tc := range literalDocs {
		doc := document.New()
		doc.Blocks[0].Runs = tc.runs
		md := ExportMarkdown(doc)
		if tc.clean != "" && md != tc.clean {
			t.Fatalf("%s: ExportMarkdown = %q, want %q", tc.name, md, tc.clean)
		}
		re := ImportMarkdown(md)
		if !sameDocumentSemantics(doc, re) {
			t.Fatalf("%s: round-trip mismatch (md=%q):\n got: %+v\nwant: %+v", tc.name, md, re.Blocks[0].Runs, tc.runs)
		}
	}

	// Export modified highlighted text emits <mark> and round-trips losslessly.
	d := ImportMarkdown("hello")
	eng := document.NewEngine(d)
	eng.SetSelection(0, 5)
	eng.Toggle("highlight")
	md := ExportMarkdown(eng.Doc)
	if !strings.Contains(md, "<mark>hello</mark>") {
		t.Fatalf("ExportMarkdown(highlighted) = %q, want <mark>hello</mark>", md)
	}
	re := ImportMarkdown(md)
	if got := re.Blocks[0].Runs; len(got) != 1 || got[0].Text != "hello" || got[0].Style.Highlight != "light-yellow" {
		t.Fatalf("round-trip runs = %+v", got)
	}
}

func TestSourceHighlightMarkSyntax(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())
	pg.Tokens.String = mygostyle.Hex("#032F62")
	var cache SourceHighlightCache

	ranges := cache.VisibleRanges("前缀 ==重点== 后缀", pg, 0, 0)
	found := false
	for _, r := range ranges {
		if r.Start == 3 && r.End == 9 && r.Color == pg.Tokens.String {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected ==重点== range [3,9) colored as String, got %+v", ranges)
	}

	// Equality comparisons and triple equals must not be highlighted.
	for _, src := range []string{"a == b == c", "a === b", "===="} {
		if got := cache.VisibleRanges(src, pg, 0, 0); len(got) != 0 {
			t.Fatalf("VisibleRanges(%q) = %+v, want empty", src, got)
		}
	}
	// Escaped \== may color the backslash escape, never the span as String highlight.
	for _, r := range cache.VisibleRanges(`\==literal\==`, pg, 0, 0) {
		if r.Color == pg.Tokens.String {
			t.Fatalf(`VisibleRanges(\==literal\==) mistakenly colored highlight: %+v`, r)
		}
	}
	// Escaped backslash \\ before ==...== must still color the highlight span.
	foundAfterEscapedBackslash := false
	for _, r := range cache.VisibleRanges(`\\==重点==`, pg, 0, 0) {
		if r.Start == 2 && r.End == 8 && r.Color == pg.Tokens.String {
			foundAfterEscapedBackslash = true
			break
		}
	}
	if !foundAfterEscapedBackslash {
		t.Fatalf(`VisibleRanges(\\==重点==) did not color [2,8) as String: %+v`, cache.VisibleRanges(`\\==重点==`, pg, 0, 0))
	}
}

func TestHighlightMenusAndShortcut(t *testing.T) {
	e, tt := newTester("选择这段高亮测试文本")
	focus(e, tt)

	// 1. Floating selection bar "高亮" button toggles highlight on and off.
	e.SetSelection(2, 6)
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "selection-bar-highlight.png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("click 高亮 on selection bar: %v", err)
	}
	tt.Frame()
	if got := e.CurrentStyle().Highlight; got != "light-yellow" {
		t.Fatalf("after selection bar click, Highlight = %q, want light-yellow", got)
	}
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("second click 高亮 on selection bar: %v", err)
	}
	tt.Frame()
	if got := e.CurrentStyle().Highlight; got != "" {
		t.Fatalf("after second selection bar click, Highlight = %q, want empty", got)
	}

	// 2. Keyboard shortcut Cmd+Shift+Y toggles highlight on and off.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	tt.Frame()
	if got := e.CurrentStyle().Highlight; got != "light-yellow" {
		t.Fatalf("Cmd+Shift+Y did not enable highlight: %q", got)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	tt.Frame()
	if got := e.CurrentStyle().Highlight; got != "" {
		t.Fatalf("second Cmd+Shift+Y did not clear highlight: %q", got)
	}

	// 3. Right-click context menu quick strip includes "高亮".
	r, _, ok := e.BoundsForRange(ui.TextInputRange{Start: 2, End: 6})
	if !ok {
		t.Fatal("missing selection bounds")
	}
	e.SetSelection(2, 6)
	tt.Frame()
	tt.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "context-menu-highlight.png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("click 高亮 in context menu: %v", err)
	}
	tt.Frame()
	if got := e.CurrentStyle().Highlight; got != "light-yellow" {
		t.Fatalf("context menu 高亮 click left Highlight = %q, want light-yellow", got)
	}
}

func TestHighlightSyntaxDoesNotCrossInlineHTMLBoundaries(t *testing.T) {
	// 1. Overlapping == and <u> must not leak highlight onto trailing text.
	doc := ImportMarkdown("==a<u>b==</u> c")
	runs := doc.Blocks[0].Runs
	if got := doc.Blocks[0].Text(); got != "==ab== c" {
		t.Fatalf("overlapping ==/<u> plain = %q, want %q", got, "==ab== c")
	}
	for _, r := range runs {
		if r.Style.Highlight != "" {
			t.Fatalf("overlapping ==/<u> leaked highlight %q on run %q", r.Style.Highlight, r.Text)
		}
	}

	// 2. <mark> containing == must not cross </mark> or leak blue highlight onto trailing text.
	doc2 := ImportMarkdown(`<mark data-bg="light-blue">==a</mark>b== c`)
	if got := doc2.Blocks[0].Text(); got != "==ab== c" {
		t.Fatalf("mark+== plain = %q, want %q", got, "==ab== c")
	}
	for _, r := range doc2.Blocks[0].Runs {
		if strings.Contains(r.Text, "c") && r.Style.Highlight != "" {
			t.Fatalf("mark+== leaked highlight %q onto trailing run %q", r.Style.Highlight, r.Text)
		}
	}

	// 3. <u>==a</u>b== must keep literal == and not highlight.
	doc3 := ImportMarkdown("<u>==a</u>b==")
	if got := doc3.Blocks[0].Text(); got != "==ab==" {
		t.Fatalf("<u>==a</u>b== plain = %q, want %q", got, "==ab==")
	}
	for _, r := range doc3.Blocks[0].Runs {
		if r.Style.Highlight != "" {
			t.Fatalf("<u>==a</u>b== unexpectedly highlighted run %q", r.Text)
		}
	}

	// 4. Properly nested ==<u>a</u>== highlights the underlined span cleanly.
	doc4 := ImportMarkdown("==<u>a</u>== tail")
	if got := doc4.Blocks[0].Text(); got != "a tail" {
		t.Fatalf("==<u>a</u>== plain = %q, want %q", got, "a tail")
	}
	if len(doc4.Blocks[0].Runs) < 2 || doc4.Blocks[0].Runs[0].Style.Highlight != "light-yellow" || !doc4.Blocks[0].Runs[0].Style.Underline {
		t.Fatalf("==<u>a</u>== first run = %+v, want underlined light-yellow", doc4.Blocks[0].Runs)
	}
	if doc4.Blocks[0].Runs[1].Style.Highlight != "" {
		t.Fatalf("==<u>a</u>== leaked highlight onto tail: %+v", doc4.Blocks[0].Runs)
	}

	// 5. Round-trip literal == across inline HTML boundaries without data loss.
	orig := document.New()
	orig.Blocks[0].Runs = []document.Run{
		{Text: "==a", Style: document.Style{Underline: true}},
		{Text: "b=="},
	}
	md := ExportMarkdown(orig)
	rt := ImportMarkdown(md)
	if got := rt.Blocks[0].Text(); got != "==ab==" {
		t.Fatalf("round-trip underline literal == lost text: md=%q plain=%q", md, got)
	}
	for _, r := range rt.Blocks[0].Runs {
		if r.Style.Highlight != "" {
			t.Fatalf("round-trip underline literal == introduced highlight: md=%q runs=%+v", md, rt.Blocks[0].Runs)
		}
	}
}
