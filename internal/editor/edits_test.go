package editor

import (
	"errors"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
)

func TestApplyLiteralEditsSingleAndUndo(t *testing.T) {
	md := "# Base64 示例\n\n编码我：hello world\n"
	ed := New(md)
	plain := ed.Engine.Doc.PlainText()
	start := document.Len("Base64 示例\n编码我：")
	end := start + document.Len("hello world")
	if got := ed.Engine.TextRange(start, end); got != "hello world" {
		t.Fatalf("TextRange(%d, %d) = %q, plain=%q", start, end, got, plain)
	}
	ed.SetSelection(start, end)

	changed, err := ed.ApplyLiteralEdits([]LiteralEdit{
		{Start: start, End: end, Text: "aGVsbG8gd29ybGQ="},
	})
	if err != nil || !changed {
		t.Fatalf("ApplyLiteralEdits = (%v, %v), want (true, nil)", changed, err)
	}
	wantMD := "# Base64 示例\n\n编码我：aGVsbG8gd29ybGQ=\n"
	if got := ExportMarkdown(ed.Committed()); got != wantMD {
		t.Fatalf("after edit:\ngot:  %q\nwant: %q", got, wantMD)
	}

	ed.Undo()
	if got := ExportMarkdown(ed.Committed()); got != md {
		t.Fatalf("after Undo:\ngot:  %q\nwant: %q", got, md)
	}
	if a, z := ed.Positions(); a != start || z != end {
		t.Fatalf("after Undo selection = (%d, %d), want (%d, %d)", a, z, start, end)
	}
}

func TestApplyLiteralEditsMultipleOutOfOrderSingleUndoAndLiteralPrefix(t *testing.T) {
	ed := New("alpha beta gamma\n\n🌍 tail\n")
	// Replace in unsorted order, including a literal "# " prefix that must not
	// autoformat the paragraph into a heading, and a surrogate-pair emoji range.
	betaStart := document.Len("alpha ")
	betaEnd := betaStart + document.Len("beta")
	tailStart := document.Len("alpha beta gamma\n🌍 ")
	tailEnd := tailStart + document.Len("tail")

	changed, err := ed.ApplyLiteralEdits([]LiteralEdit{
		{Start: 0, End: document.Len("alpha"), Text: "# literal"},
		{Start: tailStart, End: tailEnd, Text: "END"},
		{Start: betaStart, End: betaEnd, Text: "BETA"},
	})
	if err != nil || !changed {
		t.Fatalf("ApplyLiteralEdits = (%v, %v), want (true, nil)", changed, err)
	}
	if ed.Doc.Blocks[0].Kind != "paragraph" {
		t.Fatalf("block 0 kind = %q, want paragraph (no Markdown autoformat)", ed.Doc.Blocks[0].Kind)
	}
	if got := ed.Doc.PlainText(); got != "# literal BETA gamma\n🌍 END" {
		t.Fatalf("plain text = %q", got)
	}

	// All three replacements must undo in a single step.
	ed.Undo()
	if got := ed.Doc.PlainText(); got != "alpha beta gamma\n🌍 tail" {
		t.Fatalf("after single Undo plain text = %q", got)
	}
	if ed.CanUndo() {
		t.Fatal("expected single undo step for batch edits")
	}
}

func TestApplyLiteralEditsAdjacentAndSamePointInserts(t *testing.T) {
	ed := New("abcd\n")
	changed, err := ed.ApplyLiteralEdits([]LiteralEdit{
		{Start: 2, End: 2, Text: "["},
		{Start: 2, End: 2, Text: "X"},
		{Start: 2, End: 4, Text: "CD]"},
	})
	if err != nil || !changed {
		t.Fatalf("ApplyLiteralEdits = (%v, %v), want (true, nil)", changed, err)
	}
	if got := ed.Doc.PlainText(); got != "ab[XCD]" {
		t.Fatalf("plain text = %q, want %q", got, "ab[XCD]")
	}
	ed.Undo()
	if got := ed.Doc.PlainText(); got != "abcd" {
		t.Fatalf("after Undo = %q, want %q", got, "abcd")
	}
}

func TestApplyLiteralEditsValidationAndReadOnly(t *testing.T) {
	ed := New("hello world\n")
	before := ed.Doc.PlainText()

	invalidCases := []struct {
		name  string
		edits []LiteralEdit
	}{
		{"negative start", []LiteralEdit{{Start: -1, End: 2, Text: "x"}}},
		{"inverted range", []LiteralEdit{{Start: 5, End: 3, Text: "x"}}},
		{"end past length", []LiteralEdit{{Start: 0, End: 100, Text: "x"}}},
		{"overlapping ranges", []LiteralEdit{
			{Start: 0, End: 5, Text: "A"},
			{Start: 4, End: 8, Text: "B"},
		}},
		{"identical non-empty ranges", []LiteralEdit{
			{Start: 1, End: 3, Text: "A"},
			{Start: 1, End: 3, Text: "B"},
		}},
	}
	for _, tc := range invalidCases {
		changed, err := ed.ApplyLiteralEdits(tc.edits)
		if !errors.Is(err, ErrInvalidEditRange) || changed {
			t.Fatalf("%s: ApplyLiteralEdits = (%v, %v), want (false, ErrInvalidEditRange)", tc.name, changed, err)
		}
		if ed.Doc.PlainText() != before || ed.CanUndo() {
			t.Fatalf("%s: document mutated on rejected edits", tc.name)
		}
	}

	// No-op replacement succeeds with changed=false and no undo entry.
	changed, err := ed.ApplyLiteralEdits([]LiteralEdit{{Start: 0, End: 5, Text: "hello"}})
	if err != nil || changed || ed.CanUndo() {
		t.Fatalf("no-op edit = (%v, %v, canUndo=%v), want (false, nil, false)", changed, err, ed.CanUndo())
	}

	// Read-only editor rejects edits cleanly.
	ed.SetReadOnly(true)
	changed, err = ed.ApplyLiteralEdits([]LiteralEdit{{Start: 0, End: 5, Text: "HI"}})
	if !errors.Is(err, ErrReadOnly) || changed || ed.Doc.PlainText() != before {
		t.Fatalf("read-only edit = (%v, %v, text=%q), want ErrReadOnly", changed, err, ed.Doc.PlainText())
	}
}

func TestLiteralEditsPreserveUnchangedRichContent(t *testing.T) {
	e := New("**bold** and [a link](https://example.org)\n\n| A | B |\n| --- | --- |\n| a | b |\n")
	before := ExportMarkdown(e.Doc)
	end := e.Len()
	e.SetSelection(end, 0)
	version := e.Version()
	identity := LiteralEdit{Start: 0, End: end, Text: e.Text()}
	changed, err := e.ApplyLiteralEdits([]LiteralEdit{identity})
	if err != nil || changed || e.CanUndo() || e.Version() != version || e.Anchor != end || e.Caret != 0 || ExportMarkdown(e.Doc) != before {
		t.Fatalf("identity edit changed formatting or selection: changed=%v err=%v selection=%d..%d markdown=%q", changed, err, e.Anchor, e.Caret, ExportMarkdown(e.Doc))
	}

	// An unchanged range still counts when checking for overlap.
	if _, err := e.ApplyLiteralEdits([]LiteralEdit{identity, {Start: 1, End: 2, Text: "X"}}); !errors.Is(err, ErrInvalidEditRange) {
		t.Fatalf("overlap with an unchanged range: %v", err)
	}

	// An unchanged range in a real batch must not rebuild the table or links.
	changed, err = e.ApplyLiteralEdits([]LiteralEdit{identity, {Start: 0, End: 0, Text: "!"}})
	if err != nil || !changed || e.Doc.Blocks[1].Kind != "table" || e.Text() != "!"+identity.Text {
		t.Fatalf("mixed edits: changed=%v err=%v markdown=%q", changed, err, ExportMarkdown(e.Doc))
	}
	e.Undo()
	if got := ExportMarkdown(e.Doc); got != before || e.CanUndo() {
		t.Fatalf("undo mixed edits: %q", got)
	}
}

func TestLiteralEditsLeaveCompositionPending(t *testing.T) {
	e, tt := newTester("abc")
	focus(e, tt)
	e.SetSelection(0, 1)
	tt.Compose("候选", 2)
	changed, err := e.ApplyLiteralEdits([]LiteralEdit{{Start: 0, End: 1, Text: "A"}})
	if changed || err == nil || !e.Composing() || e.CanUndo() || e.Text() != "abc" || e.Doc.PlainText() != "候选bc" {
		t.Fatalf("plugin disturbed composition: changed=%v err=%v display=%q committed=%q", changed, err, e.Doc.PlainText(), e.Text())
	}
	tt.Type("选")
	if got := e.Text(); got != "选bc" {
		t.Fatalf("commit after rejected plugin edit: %q", got)
	}
}

func TestLiteralEditsRejectSplitSurrogatePairs(t *testing.T) {
	e := New("a🌞b\n")
	e.SetSelection(1, 3)
	for _, invalid := range []LiteralEdit{
		{Start: 1, End: 2, Text: "x"},
		{Start: 2, End: 3, Text: "x"},
		{Start: 2, End: 2, Text: "!"},
	} {
		changed, err := e.ApplyLiteralEdits([]LiteralEdit{{Start: 3, End: 4, Text: "B"}, invalid})
		if !errors.Is(err, ErrInvalidEditRange) || changed || e.Text() != "a🌞b" || e.CanUndo() || e.Anchor != 1 || e.Caret != 3 {
			t.Fatalf("split surrogate %+v: changed=%v err=%v text=%q", invalid, changed, err, e.Text())
		}
	}
	if changed, err := e.ApplyLiteralEdits([]LiteralEdit{{Start: 1, End: 3, Text: "月"}}); !changed || err != nil || e.Text() != "a月b" {
		t.Fatalf("valid replacement: changed=%v err=%v text=%q", changed, err, e.Text())
	}
}
