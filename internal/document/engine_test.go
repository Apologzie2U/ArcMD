package document

import (
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"testing"
)

func textEngine(text string) *Engine {
	d := New()
	d.Blocks[0].Runs = []Run{{Text: text}}
	return NewEngine(d)
}

func TestRichTransactionsAndRoundTrip(t *testing.T) {
	e := textEngine("Hello 世界😀")
	e.SetSelection(6, 10)
	e.Toggle("bold")
	e.Toggle("underline")
	e.SetLink("https://example.com")
	if e.Doc.PlainText() != "Hello 世界😀" {
		t.Fatal("formatting inserted markup")
	}
	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e.Doc, loaded) {
		t.Fatal("native round trip changed the model")
	}
	e.Undo()
	if e.CurrentStyle().Link != "" {
		t.Fatal("undo link")
	}
	e.Redo()
	if e.CurrentStyle().Link == "" {
		t.Fatal("redo link")
	}
}

func TestSplitJoinPreservesRuns(t *testing.T) {
	e := textEngine("hello world")
	e.SetSelection(0, 5)
	e.Toggle("bold")
	e.SetSelection(5, 5)
	e.Enter(false)
	if len(e.Doc.Blocks) != 2 || e.Doc.PlainText() != "hello\n world" {
		t.Fatal(e.Doc.PlainText())
	}
	if !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal("lost marks")
	}
	e.Replace(5, 6, "")
	if len(e.Doc.Blocks) != 1 || e.Doc.PlainText() != "hello world" {
		t.Fatal("join", e.Doc.PlainText())
	}
	e.Undo()
	e.Undo()
	if e.Doc.PlainText() != "hello world" || !e.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatal("undo structural edit")
	}
}

func TestNestedTransactionsAndContainers(t *testing.T) {
	e := textEngine("")
	before := e.Doc.Clone()
	e.Edit(func() { e.Replace(0, 0, "A"); e.Insert(Table(2, 3)); e.Insert(Columns()) })
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	e.Undo()
	if !reflect.DeepEqual(e.Doc, before) {
		t.Fatal("nested changes did not share one undo")
	}
	e.Redo()
	if len(e.Doc.Blocks) != 3 {
		t.Fatal("redo blocks")
	}
	id := e.Doc.Blocks[1].ID
	e.FocusBlock(id)
	e.ResizeTable(true, 1)
	e.ResizeTable(false, 1)
	if len(e.Doc.Blocks[1].Children) != 3 || len(e.Doc.Blocks[1].Children[0].Children) != 4 {
		t.Fatal("table resize")
	}
	e.Duplicate(id)
	if err := e.Doc.Validate(); err != nil {
		t.Fatal("duplicate IDs", err)
	}
	e.MoveBlock(id, 0)
	if e.Doc.Blocks[0].ID != id {
		t.Fatal("move failed")
	}
	e.DeleteBlock(id)
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRejectUnsupportedOrCorruptFormat(t *testing.T) {
	for _, text := range []string{fmt.Sprintf(`{"format":"arcmd","version":%d,"blocks":[{"id":"a","kind":"paragraph"}]}`, CurrentVersion+1), `{"format":"arcmd","version":4,"icon":"🚀","blocks":[{"id":"a","kind":"paragraph"}]}`, `{"format":"arcmd","version":5,"cover":"../x.png","blocks":[{"id":"a","kind":"paragraph"}]}`, `{"format":"arcmd","version":5,"cover":"gradient:nope","blocks":[{"id":"a","kind":"paragraph"}]}`, `{"format":"arcmd","version":1,"blocks":[]}`, `{"format":"arcmd","version":1,"blocks":[{"id":"a","kind":"future"}]}`, `{"format":"arcmd","version":1,"blocks":[{"id":"a","kind":"paragraph","future":true}]}`, `{"format":"arcmd","version":1,"blocks":[{"id":"a","kind":"paragraph"},{"id":"a","kind":"paragraph"}]}`} {
		if _, err := Decode(text); err == nil {
			t.Fatal("accepted unsupported document", text)
		}
	}
}

func TestRandomEditsKeepValidDocument(t *testing.T) {
	e := textEngine("Start")
	rng := rand.New(rand.NewSource(17))
	for range 450 {
		n := Len(e.Doc.PlainText())
		a, z := rng.Intn(n+1), rng.Intn(n+1)
		e.SetSelection(a, z)
		if rng.Intn(3) == 0 {
			e.SetSelection(a, a)
		}
		switch rng.Intn(16) {
		case 15:
			leaf := e.LeafAt(a)
			if leaf.Block.Kind == "paragraph" && leaf.Start < leaf.End {
				e.SetSelection(leaf.Start, leaf.Start)
				e.SetKind("heading", 1+rng.Intn(6))
				e.Enter(false)
			}
		case 0, 1, 2:
			e.Replace(min(e.Anchor, e.Caret), max(e.Anchor, e.Caret), []string{"文", "😀", "a\nb", ""}[rng.Intn(4)])
		case 3:
			if rng.Intn(2) == 0 {
				e.Toggle("bold")
				if leaf := e.LeafAt(e.Caret); leaf.Block.Kind == "paragraph" && rng.Intn(3) == 0 {
					e.SetSelection(leaf.End, leaf.End)
					e.SetKind("heading", 1+rng.Intn(6))
					e.Enter(false)
					if e.CurrentStyle().Bold {
						t.Fatal("new paragraph inherited bold from a heading")
					}
				}
			} else {
				c, h := TextColors[rng.Intn(len(TextColors))], TextHighlights[rng.Intn(len(TextHighlights))]
				e.SetTextColor(&c, &h)
			}
		case 4:
			e.Insert(Table(2, 2))
		case 5:
			e.Insert(Columns())
		case 6:
			e.Undo()
		case 7:
			e.Redo()
		case 14:
			fragment := New()
			fragment.Blocks = []*Block{NewBlock("paragraph", "粘贴"), NewBlock("paragraph", "末尾😀")}
			e.Paste(fragment)
		case 12:
			for _, b := range e.Doc.Blocks {
				if b.Kind == "table" {
					r0, c0 := rng.Intn(len(b.Children)), rng.Intn(len(b.Children[0].Children))
					e.MergeCells(b.ID, CellRange{r0, c0, min(r0+rng.Intn(2), len(b.Children)-1), min(c0+rng.Intn(2), len(b.Children[0].Children)-1)})
					break
				}
			}
		case 13:
			if len(e.Doc.Blocks) > 0 {
				b := e.Doc.Blocks[rng.Intn(len(e.Doc.Blocks))]
				e.ToggleFold(b.ID)
			}
		case 10, 11:
			for _, b := range e.Doc.Blocks {
				if b.Kind == "table" {
					if rng.Intn(2) == 0 {
						e.TableInsert(b.ID, rng.Intn(2) == 0, rng.Intn(4))
					} else {
						e.TableDelete(b.ID, rng.Intn(2) == 0, rng.Intn(3))
					}
					break
				}
			}
		case 8, 9:
			if !e.Join(rng.Intn(2) == 0) {
				e.Replace(max(0, e.Caret-1), e.Caret, "")
			}
		}
		if err := e.Doc.Validate(); err != nil {
			t.Fatal(err)
		}
		length := Len(e.Doc.PlainText())
		assertLeafOffsets(t, e)
		if e.Anchor < 0 || e.Caret < 0 || e.Anchor > length || e.Caret > length {
			t.Fatalf("invalid selection %d %d / %d", e.Anchor, e.Caret, length)
		}
	}
}

func TestParagraphAutoformatAndSoftBreak(t *testing.T) {
	e := textEngine("")
	e.Replace(0, 0, "##")
	e.Replace(2, 2, " ")
	if e.Doc.Blocks[0].Kind != "heading" || e.Doc.Blocks[0].Level != 2 || e.Doc.PlainText() != "" {
		t.Fatal("heading input rule")
	}
	e.Replace(0, 0, "Title")
	e.Enter(false)
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Kind != "paragraph" {
		t.Fatal("heading Enter")
	}
	e.Replace(e.Caret, e.Caret, "One")
	e.Enter(true)
	e.Replace(e.Caret, e.Caret, "Two")
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Text() != "One\u2028Two" {
		t.Fatal("soft break")
	}
}

func TestEnterAtHeadingStartInFoldedColumnSection(t *testing.T) {
	cols := Columns()
	previous := NewBlock("heading", "Previous section")
	previous.Level, previous.Folded = 4, true
	heading := NewBlock("heading", "Next section")
	heading.Level, heading.Folded, heading.Indent = 4, true, 1
	cols.Children[1].Children = []*Block{previous, heading, NewBlock("paragraph", "Section body")}
	doc := New()
	doc.Blocks = []*Block{cols}
	e := NewEngine(doc)
	e.FocusBlock(heading.ID)
	e.Enter(false)

	blocks := e.Doc.Blocks[0].Children[1].Children
	if len(blocks) != 4 || blocks[1].Kind != "paragraph" || blocks[1].Indent != heading.Indent || !SameBlock(blocks[2], heading) {
		t.Fatalf("inserting before a nested heading: %+v", blocks)
	}
	if e.LeafAt(e.Caret).Block.ID != blocks[1].ID || e.Doc.HiddenBlocks()[blocks[1].ID] != "" {
		t.Fatal("new paragraph must be visible at the caret")
	}
}

func TestEnterFromBoldHeading(t *testing.T) {
	for _, tc := range []struct {
		name, tail string
		tailBold   bool
	}{
		{name: "empty paragraph"},
		{name: "regular suffix", tail: "后半段"},
		{name: "bold suffix", tail: "后半段", tailBold: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewBlock("heading", "标题")
			h.Level = 2
			h.Runs[0].Style.Bold = true
			if tc.tail != "" {
				h.Runs = append(h.Runs, Run{Text: tc.tail, Style: Style{Bold: tc.tailBold}})
			}
			e := blocks(h)
			e.SetSelection(2, 2)
			e.Enter(false)
			if b := e.Doc.Blocks[1]; b.Kind != "paragraph" || b.Text() != tc.tail || e.CurrentStyle().Bold != tc.tailBold {
				t.Fatalf("after Enter: block = %+v, typing = %+v", b, e.CurrentStyle())
			}
			e.Undo()
			if len(e.Doc.Blocks) != 1 || e.Caret != 2 || !e.CurrentStyle().Bold {
				t.Fatal("undo did not restore the bold heading at the split")
			}
			e.Redo()
			e.Replace(e.Caret, e.Caret, "正文")
			if runs := e.Doc.Blocks[1].Runs; len(runs) != 1 || runs[0].Text != "正文"+tc.tail || runs[0].Style.Bold != tc.tailBold {
				t.Fatalf("body after redo and typing = %+v", runs)
			}
		})
	}
}

func TestVersionOneMigratesAndColorsValidate(t *testing.T) {
	d, err := Decode(`{"format":"arcmd","version":1,"blocks":[{"id":"a","kind":"callout","runs":[{"text":"x"}]}]}`)
	if err != nil || d.Version != CurrentVersion {
		t.Fatal("migrate", err)
	}
	for _, text := range []string{
		`{"format":"arcmd","version":1,"blocks":[{"id":"a","kind":"callout","color":"red"}]}`,
		`{"format":"arcmd","version":2,"blocks":[{"id":"a","kind":"callout","color":"pink"}]}`,
		`{"format":"arcmd","version":2,"blocks":[{"id":"a","kind":"paragraph","color":"red"}]}`,
	} {
		if _, err := Decode(text); err == nil {
			t.Fatal("accepted", text)
		}
	}
	d, err = Decode(`{"format":"arcmd","version":2,"blocks":[{"id":"a","kind":"callout","color":"yellow"}]}`)
	if err != nil || d.Blocks[0].Color != "yellow" {
		t.Fatal("color", err)
	}
	encoded, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Decode(encoded)
	if err != nil || again.Blocks[0].Color != "yellow" {
		t.Fatal("round trip", err)
	}
}

func TestCalloutColorUndoAndKindChange(t *testing.T) {
	d := New()
	d.Blocks[0] = NewBlock("callout", "note")
	e := NewEngine(d)
	e.SetColor("", "red")
	if e.Doc.Blocks[0].Color != "red" {
		t.Fatal("color")
	}
	e.SetColor("", "pink")
	if e.Doc.Blocks[0].Color != "red" {
		t.Fatal("unknown color accepted")
	}
	e.Undo()
	if e.Doc.Blocks[0].Color != "" {
		t.Fatal("undo color")
	}
	e.Redo()
	e.SetKind("paragraph", 0)
	if e.Doc.Blocks[0].Color != "" || e.Doc.Validate() != nil {
		t.Fatal("kind change kept color", e.Doc.Validate())
	}
}

// blocks builds a document of top-level blocks for structural tests.
func blocks(bs ...*Block) *Engine {
	d := New()
	d.Blocks = bs
	return NewEngine(d)
}

func kinds(e *Engine) []string {
	var out []string
	for _, b := range e.Doc.Blocks {
		out = append(out, b.Kind+":"+b.Text())
	}
	return out
}

func TestBackspaceRemovesEmptyStructures(t *testing.T) {
	// Backspace in an emptied table removes the table, caret above it.
	e := blocks(NewBlock("paragraph", "Intro"), Table(2, 2), NewBlock("paragraph", "After"))
	e.SetSelection(6, 6) // the first cell
	if !e.Join(true) {
		t.Fatal("join not handled")
	}
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:Intro", "paragraph:After"}) {
		t.Fatal(got)
	}
	if e.Caret != 5 {
		t.Fatal("caret", e.Caret)
	}
	e.Undo()
	if e.Doc.Blocks[1].Kind != "table" {
		t.Fatal("undo table removal")
	}

	// An emptied column layout as the only block leaves a paragraph.
	e = blocks(Columns())
	e.SetSelection(1, 1)
	e.Join(true)
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:"}) || e.Doc.Validate() != nil {
		t.Fatal(got)
	}

	// A table with content is never merged: Backspace in a cell steps over.
	e = blocks(Table(1, 2))
	e.Doc.Blocks[0].Children[0].Children[0].Runs = []Run{{Text: "A"}}
	e.SetSelection(2, 2)
	e.Join(true)
	if len(e.Doc.Blocks[0].Children[0].Children) != 2 || e.Caret != 1 {
		t.Fatal("cells merged or caret stayed", e.Caret)
	}

	// An empty paragraph after a table goes; one with text stays put.
	e = blocks(Table(1, 1), NewBlock("paragraph", ""))
	e.Doc.Blocks[0].Children[0].Children[0].Runs = []Run{{Text: "A"}}
	e.SetSelection(2, 2)
	e.Join(true)
	if len(e.Doc.Blocks) != 1 || e.Caret != 1 {
		t.Fatal("empty paragraph after table", kinds(e))
	}
	e = blocks(Table(1, 1), NewBlock("paragraph", "B"))
	e.Doc.Blocks[0].Children[0].Children[0].Runs = []Run{{Text: "A"}}
	e.SetSelection(2, 2)
	e.Join(true)
	if got := kinds(e); len(got) != 2 || got[1] != "paragraph:B" || e.Caret != 1 {
		t.Fatal(got)
	}
}

func TestBackspaceUnstylesThenJoins(t *testing.T) {
	callout := NewBlock("callout", "")
	callout.Color = "red"
	e := blocks(NewBlock("paragraph", "Intro"), callout)
	e.SetSelection(6, 6)
	e.Join(true)
	if b := e.Doc.Blocks[1]; b.Kind != "paragraph" || b.Color != "" {
		t.Fatal("callout kept its style", b.Kind, b.Color)
	}
	if e.Join(true) {
		t.Fatal("a plain paragraph should join as text")
	}
	e.Replace(5, 6, "")
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:Intro"}) {
		t.Fatal(got)
	}

	// A rule goes with Backspace from the paragraph after it.
	e = blocks(NewBlock("paragraph", "A"), NewBlock("rule", ""), NewBlock("paragraph", "B"))
	e.SetSelection(3, 3)
	e.Join(true)
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:A", "paragraph:B"}) || e.Caret != 2 {
		t.Fatal(got, e.Caret)
	}

	// Code with text is stepped over, not merged into a paragraph.
	e = blocks(NewBlock("paragraph", "A"), NewBlock("code", "x\ny"), NewBlock("paragraph", "B"))
	e.SetSelection(1, 1)
	e.Join(false)
	if len(e.Doc.Blocks) != 3 || e.Caret != 2 {
		t.Fatal("forward delete merged code", kinds(e), e.Caret)
	}
}

func TestSelectionDeleteRemovesCoveredStructures(t *testing.T) {
	e := blocks(NewBlock("paragraph", "Intro"), Table(2, 2), Columns(), NewBlock("paragraph", "After"))
	end := Len(e.Doc.PlainText())
	e.Replace(2, end-2, "")
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:Iner"}) || e.Caret != 2 {
		t.Fatal(got, e.Caret)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}

	// A selection across cells of one row clears them without merging.
	e = blocks(Table(1, 3))
	for i, text := range []string{"ab", "cd", "ef"} {
		e.Doc.Blocks[0].Children[0].Children[i].Runs = []Run{{Text: text}}
	}
	e.Replace(1, 7, "X")
	row := e.Doc.Blocks[0].Children[0].Children
	if len(row) != 3 || row[0].Text() != "aX" || row[1].Text() != "" || row[2].Text() != "f" {
		t.Fatal("row changed shape", row[0].Text(), row[1].Text(), row[2].Text())
	}

	// A selection that is exactly a whole table replaces it with the text.
	e = blocks(NewBlock("paragraph", "A"), Table(1, 2), NewBlock("paragraph", "B"))
	e.Replace(1, 4, "")
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:AB"}) {
		t.Fatal(got)
	}
}

func TestTableInsertAndDeleteLines(t *testing.T) {
	table := Table(2, 2)
	table.Widths = []float32{1, 3}
	e := blocks(NewBlock("paragraph", "A"), table)
	id := table.ID
	e.TableInsert(id, false, 1)
	tb := e.Doc.Blocks[1]
	if len(tb.Children[0].Children) != 3 || len(tb.Widths) != 3 || tb.Widths[1] != 2 {
		t.Fatal("insert column", len(tb.Children[0].Children), tb.Widths)
	}
	if leaf := e.LeafAt(e.Caret); leaf.Block != tb.Children[0].Children[1] {
		t.Fatal("caret not in the new column")
	}
	e.TableInsert(id, true, 0)
	if len(tb.Children) != 3 || e.LeafAt(e.Caret).Block != tb.Children[0].Children[0] {
		t.Fatal("insert row")
	}
	e.TableDelete(id, false, 0)
	if len(tb.Children[0].Children) != 2 || len(tb.Widths) != 2 || tb.Widths[0] != 2 {
		t.Fatal("delete column", tb.Widths)
	}
	e.TableDelete(id, true, 2)
	if len(tb.Children) != 2 {
		t.Fatal("delete row")
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	// Deleting the only row removes the table.
	e = blocks(NewBlock("paragraph", "A"), Table(1, 2))
	e.TableDelete(e.Doc.Blocks[1].ID, true, 0)
	if len(e.Doc.Blocks) != 1 || e.Caret != 1 {
		t.Fatal("last row", kinds(e), e.Caret)
	}
	e.Undo()
	if e.Doc.Blocks[1].Kind != "table" {
		t.Fatal("undo")
	}
}

func TestTextColorsMigrateValidateAndUndo(t *testing.T) {
	// Versions 1 and 2 migrate; neither may carry text colors.
	for _, v := range []string{"1", "2"} {
		d, err := Decode(`{"format":"arcmd","version":` + v + `,"blocks":[{"id":"a","kind":"paragraph","runs":[{"text":"x"}]}]}`)
		if err != nil || d.Version != CurrentVersion {
			t.Fatal("migrate", v, err)
		}
		if _, err := Decode(`{"format":"arcmd","version":` + v + `,"blocks":[{"id":"a","kind":"paragraph","runs":[{"text":"x","style":{"color":"red"}}]}]}`); err == nil {
			t.Fatal("version", v, "accepted a text color")
		}
	}
	for _, style := range []string{`{"color":"pink"}`, `{"highlight":"light-pink"}`} {
		if _, err := Decode(`{"format":"arcmd","version":3,"blocks":[{"id":"a","kind":"paragraph","runs":[{"text":"x","style":` + style + `}]}]}`); err == nil {
			t.Fatal("accepted", style)
		}
	}
	e := textEngine("Hello world")
	e.SetSelection(6, 11)
	red, marker := "red", "light-yellow"
	e.SetTextColor(&red, &marker)
	runs := e.Doc.Blocks[0].Runs
	if len(runs) != 2 || runs[1].Style.Color != "red" || runs[1].Style.Highlight != "light-yellow" || runs[0].Style.Color != "" {
		t.Fatal("color", runs)
	}
	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Decode(encoded)
	if err != nil || !reflect.DeepEqual(again, e.Doc) {
		t.Fatal("round trip", err)
	}
	none := ""
	e.SetTextColor(&none, nil)
	if r := e.Doc.Blocks[0].Runs[1]; r.Style.Color != "" || r.Style.Highlight != "light-yellow" {
		t.Fatal("clear color only", r.Style)
	}
	e.Undo()
	if e.Doc.Blocks[0].Runs[1].Style.Color != "red" {
		t.Fatal("undo")
	}
	// A collapsed caret colors what is typed next.
	e.SetSelection(11, 11)
	blue := "blue"
	e.SetTextColor(&blue, &none)
	e.Replace(11, 11, "!")
	if last := e.Doc.Blocks[0].Runs[len(e.Doc.Blocks[0].Runs)-1]; last.Text != "!" || last.Style.Color != "blue" || last.Style.Highlight != "" {
		t.Fatal("typing color", last)
	}
}

func TestFoldHeadingsAndListsOutsideHistory(t *testing.T) {
	h1, p1, h2, p2, h1b := NewBlock("heading", "A"), NewBlock("paragraph", "a"), NewBlock("heading", "B"), NewBlock("paragraph", "b"), NewBlock("heading", "C")
	h1.Level, h2.Level, h1b.Level = 1, 2, 1
	item, child, next := NewBlock("bullet", "x"), NewBlock("bullet", "y"), NewBlock("bullet", "z")
	child.Indent = 1
	e := blocks(h1, p1, h2, p2, h1b, item, child, next)
	if !e.Doc.CanFold(h1.ID) || !e.Doc.CanFold(item.ID) || e.Doc.CanFold(next.ID) || e.Doc.CanFold(p1.ID) {
		t.Fatal("can fold")
	}
	e.ToggleFold(h1.ID)
	e.ToggleFold(item.ID)
	hidden := e.Doc.HiddenBlocks()
	for _, b := range []*Block{p1, h2, p2, child} {
		if hidden[b.ID] == "" {
			t.Fatal("not hidden", b.Text())
		}
	}
	if hidden[h1b.ID] != "" || hidden[next.ID] != "" {
		t.Fatal("hid too much")
	}
	// Folds are saved, but undo neither folds nor unfolds.
	e.SetSelection(0, 0)
	e.Replace(0, 0, "!")
	e.ToggleFold(item.ID)
	e.Undo()
	if !e.Doc.Blocks[0].Folded || e.Doc.Blocks[5].Folded {
		t.Fatal("undo changed folds")
	}
	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Decode(encoded); !again.Blocks[0].Folded {
		t.Fatal("fold not saved")
	}
	// Reveal opens what hides a block, as the caret moving in does.
	if !e.Reveal(p2.ID) || e.Doc.Blocks[0].Folded {
		t.Fatal("reveal")
	}
	// Turning a folded heading into a paragraph drops the fold.
	e.ToggleFold(h1.ID)
	e.SetSelection(1, 1)
	e.SetKind("paragraph", 0)
	if e.Doc.Blocks[0].Folded {
		t.Fatal("stray fold")
	}
}

func TestMergeSplitAndCellBackground(t *testing.T) {
	table := Table(3, 3)
	for r, row := range table.Children {
		for c, cell := range row.Children {
			cell.Runs = []Run{{Text: string(rune('a' + r*3 + c))}}
		}
	}
	e := blocks(table)
	id := table.ID
	e.MergeCells(id, CellRange{0, 0, 1, 1})
	tb := e.Doc.Blocks[0]
	anchor := tb.Children[0].Children[0]
	if anchor.ColSpan != 2 || anchor.RowSpan != 2 || anchor.Text() != "a\nb\nd\ne" {
		t.Fatal("merge", anchor.ColSpan, anchor.RowSpan, anchor.Text())
	}
	if e.Doc.PlainText() != "a\nb\nd\ne\nc\nf\ng\nh\ni" {
		t.Fatalf("covered cells left the text: %q", e.Doc.PlainText())
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatal(err)
	}
	// A range crossing the merge grows over it.
	if got := Expand(tb, CellRange{1, 1, 2, 1}); got != (CellRange{0, 0, 2, 1}) {
		t.Fatal("expand", got)
	}
	// Inserting a column through the merge widens it; deleting its
	// anchor's row hands the merge down.
	e.TableInsert(id, false, 1)
	if anchor.ColSpan != 3 || e.Doc.Validate() != nil {
		t.Fatal("insert through", anchor.ColSpan)
	}
	e.TableDelete(id, true, 0)
	moved := tb.Children[0].Children[0]
	if moved.RowSpan != 0 || moved.ColSpan != 3 || moved.Text() != "a\nb\nd\ne" || e.Doc.Validate() != nil {
		t.Fatal("delete anchor row", moved.ColSpan, moved.RowSpan, moved.Text())
	}
	e.SplitCell(moved.ID)
	if moved.ColSpan != 0 || len(e.Doc.Leaves()) != 8 {
		t.Fatal("split", len(e.Doc.Leaves()))
	}
	e.SetCellBackground(id, CellRange{0, 0, 1, 0}, "light-blue")
	if tb.Children[1].Children[0].Background != "light-blue" || tb.Children[0].Children[1].Background != "" {
		t.Fatal("background")
	}
	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(encoded); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"format":"arcmd","version":4,"blocks":[{"id":"t","kind":"table","children":[{"id":"r","kind":"row","children":[{"id":"a","kind":"cell","colspan":2},{"id":"b","kind":"cell","runs":[{"text":"x"}]}]}]}]}`,
		`{"format":"arcmd","version":4,"blocks":[{"id":"t","kind":"table","children":[{"id":"r","kind":"row","children":[{"id":"a","kind":"cell","colspan":3},{"id":"b","kind":"cell"}]}]}]}`,
		`{"format":"arcmd","version":4,"blocks":[{"id":"a","kind":"paragraph","background":"red"}]}`,
		`{"format":"arcmd","version":4,"blocks":[{"id":"a","kind":"paragraph","folded":true}]}`,
		`{"format":"arcmd","version":3,"blocks":[{"id":"a","kind":"callout","emoji":"💡"}]}`,
	} {
		if _, err := Decode(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	callout := NewBlock("callout", "x")
	e = blocks(callout)
	e.SetEmoji(callout.ID, "💡")
	if e.Doc.Blocks[0].Emoji != "💡" {
		t.Fatal("emoji")
	}
	e.Undo()
	if e.Doc.Blocks[0].Emoji != "" {
		t.Fatal("undo emoji")
	}
}

func TestDecodeTurnsFileBlocksIntoLinks(t *testing.T) {
	source := `{"format":"arcmd","version":4,"blocks":[{"id":"a","kind":"file","runs":[{"text":"report.pdf"}],"url":"assets/report.pdf"},{"id":"b","kind":"file","url":"assets/x.zip"}]}`
	d, err := Decode(source)
	if err != nil {
		t.Fatal(err)
	}
	first, second := d.Blocks[0], d.Blocks[1]
	if first.Kind != "paragraph" || first.URL != "" || len(first.Runs) != 1 || first.Runs[0].Text != "report.pdf" || first.Runs[0].Style.Link != "assets/report.pdf" {
		t.Fatalf("%+v", first)
	}
	if second.Text() != "assets/x.zip" || second.Runs[0].Style.Link != "assets/x.zip" {
		t.Fatalf("%+v", second)
	}
	if _, err := Decode(mustEncode(t, d)); err != nil {
		t.Fatal(err)
	}
}

func mustEncode(t *testing.T, d *Document) string {
	t.Helper()
	text, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestInsertAt(t *testing.T) {
	kinds := func(e *Engine) []string {
		var out []string
		for _, b := range e.Doc.Blocks {
			out = append(out, b.Kind+":"+b.Text())
		}
		return out
	}
	// An empty document's paragraph gives way.
	e := NewEngine(New())
	e.InsertAt(0, NewBlock("image", "a"))
	if got := kinds(e); !reflect.DeepEqual(got, []string{"image:a"}) {
		t.Fatalf("empty document: %v", got)
	}
	e = textEngine("one")
	e.InsertAt(0, NewBlock("image", "a"), NewBlock("image", "b"))
	e.InsertAt(99, NewBlock("image", "c"))
	if got := kinds(e); !reflect.DeepEqual(got, []string{"image:a", "image:b", "paragraph:one", "image:c"}) {
		t.Fatalf("blocks = %v", got)
	}
	if leaf := e.LeafAt(e.Caret); leaf.Block.Text() != "c" {
		t.Errorf("caret on %q, want the last inserted", leaf.Block.Text())
	}
	e.Undo()
	e.Undo()
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:one"}) {
		t.Errorf("undo: %v", got)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Error(err)
	}
}

func TestPrependMarkdownPrefixPreservesExistingContent(t *testing.T) {
	prepend := func(e *Engine, prefix string) {
		for _, r := range prefix {
			e.Replace(e.Caret, e.Caret, string(r))
		}
	}
	roundTrip := func(t *testing.T, e *Engine) {
		t.Helper()
		encoded := mustEncode(t, e.Doc)
		decoded, err := Decode(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(e.Doc, decoded) {
			t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", decoded.Blocks, e.Doc.Blocks)
		}
	}

	// Heading "## " before styled text preserves inline runs and undoes/redoes cleanly.
	e := textEngine("我要变二级标题")
	e.SetSelection(3, 7)
	e.Toggle("bold")
	e.SetSelection(0, 0)
	prepend(e, "## ")
	b := e.Doc.Blocks[0]
	if b.Kind != "heading" || b.Level != 2 || b.Text() != "我要变二级标题" || e.Caret != 0 {
		t.Fatalf("prepend ## failed: kind=%s level=%d text=%q caret=%d", b.Kind, b.Level, b.Text(), e.Caret)
	}
	if len(b.Runs) != 2 || b.Runs[0].Text != "我要变" || !b.Runs[1].Style.Bold || b.Runs[1].Text != "二级标题" {
		t.Fatalf("prepend ## lost inline runs: %+v", b.Runs)
	}
	roundTrip(t, e)
	e.Undo()
	if e.Doc.Blocks[0].Kind != "paragraph" || e.Doc.Blocks[0].Text() != "##我要变二级标题" {
		t.Fatalf("undo heading autoformat: %+v", e.Doc.Blocks[0])
	}
	e.Redo()
	if e.Doc.Blocks[0].Kind != "heading" || e.Doc.Blocks[0].Level != 2 || e.Doc.Blocks[0].Text() != "我要变二级标题" {
		t.Fatalf("redo heading autoformat: %+v", e.Doc.Blocks[0])
	}

	// Quote with 1-3 CommonMark leading spaces.
	q := textEngine("我要变引用")
	q.SetSelection(0, 0)
	prepend(q, " > ")
	if q.Doc.Blocks[0].Kind != "quote" || q.Doc.Blocks[0].Text() != "我要变引用" {
		t.Fatalf("prepend leading-space > failed: %+v", q.Doc.Blocks[0])
	}
	roundTrip(t, q)

	// Bullet "- " then "[ ] " into unchecked task, and "- [x] " into checked task.
	task := textEngine("待办事项")
	task.SetSelection(0, 0)
	prepend(task, "- ")
	if task.Doc.Blocks[0].Kind != "bullet" || task.Doc.Blocks[0].Text() != "待办事项" {
		t.Fatalf("prepend - failed: %+v", task.Doc.Blocks[0])
	}
	prepend(task, "[ ] ")
	if task.Doc.Blocks[0].Kind != "task" || task.Doc.Blocks[0].Checked || task.Doc.Blocks[0].Text() != "待办事项" {
		t.Fatalf("prepend [ ] in bullet failed: %+v", task.Doc.Blocks[0])
	}
	roundTrip(t, task)

	doneTask := textEngine("已完成")
	doneTask.SetSelection(0, 0)
	prepend(doneTask, "- [x] ")
	if doneTask.Doc.Blocks[0].Kind != "task" || !doneTask.Doc.Blocks[0].Checked || doneTask.Doc.Blocks[0].Text() != "已完成" {
		t.Fatalf("prepend - [x] failed: %+v", doneTask.Doc.Blocks[0])
	}
	roundTrip(t, doneTask)

	// Ordered list with non-1 number "2. ".
	ord := textEngine("第二条")
	ord.SetSelection(0, 0)
	prepend(ord, "2. ")
	if ord.Doc.Blocks[0].Kind != "numbered" || ord.Doc.Blocks[0].Text() != "第二条" {
		t.Fatalf("prepend 2. failed: %+v", ord.Doc.Blocks[0])
	}
	roundTrip(t, ord)

	// Verbatim code "``` " and math "$$ " strip inline marks from trailing text.
	code := textEngine("fmt.Println(1)")
	code.SetSelection(0, 3)
	code.Toggle("bold")
	code.SetSelection(0, 0)
	prepend(code, "``` ")
	cb := code.Doc.Blocks[0]
	if cb.Kind != "code" || cb.Text() != "fmt.Println(1)" || len(cb.Runs) != 1 || cb.Runs[0].Style != (Style{}) {
		t.Fatalf("prepend ``` failed: %+v", cb)
	}
	roundTrip(t, code)

	math := textEngine("a_x=b_y")
	math.SetSelection(0, 3)
	math.Toggle("italic")
	math.SetSelection(0, 0)
	prepend(math, "$$ ")
	mb := math.Doc.Blocks[0]
	if mb.Kind != "math" || mb.Text() != "a_x=b_y" || len(mb.Runs) != 1 || mb.Runs[0].Style != (Style{}) {
		t.Fatalf("prepend $$ failed: %+v", mb)
	}
	roundTrip(t, math)

	// 4 leading spaces must NOT autoformat.
	indented := textEngine("保持正文")
	indented.SetSelection(0, 0)
	prepend(indented, "    ## ")
	if indented.Doc.Blocks[0].Kind != "paragraph" || indented.Doc.Blocks[0].Text() != "    ## 保持正文" {
		t.Fatalf("4 leading spaces should not autoformat: %+v", indented.Doc.Blocks[0])
	}
}

func TestAutoformatChineseTaskAndBlockSwitching(t *testing.T) {
	prepend := func(e *Engine, prefix string) {
		for _, r := range prefix {
			e.Replace(e.Caret, e.Caret, string(r))
		}
	}
	mustValidRoundTrip := func(t *testing.T, e *Engine) {
		t.Helper()
		encoded := mustEncode(t, e.Doc)
		decoded, err := Decode(encoded)
		if err != nil {
			t.Fatalf("Decode after autoformat: %v", err)
		}
		if !reflect.DeepEqual(e.Doc, decoded) {
			t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", decoded.Blocks, e.Doc.Blocks)
		}
	}

	t.Run("fullwidth-brackets-task-prefixes", func(t *testing.T) {
		cases := []struct {
			prefix  string
			checked bool
		}{
			{prefix: "【】 ", checked: false},
			{prefix: "【 】 ", checked: false},
			{prefix: "  【】 ", checked: false},
			{prefix: "【x】 ", checked: true},
			{prefix: "【X】 ", checked: true},
			{prefix: "   【x】 ", checked: true},
		}
		for _, tc := range cases {
			e := textEngine("整理文档")
			e.SetSelection(0, 0)
			prepend(e, tc.prefix)
			b := e.Doc.Blocks[0]
			if b.Kind != "task" || b.Checked != tc.checked || b.Text() != "整理文档" || e.Caret != 0 {
				t.Fatalf("prefix %q -> kind=%q checked=%v text=%q caret=%d", tc.prefix, b.Kind, b.Checked, b.Text(), e.Caret)
			}
			mustValidRoundTrip(t, e)
		}

		// 4 leading spaces before fullwidth brackets must stay literal.
		indented := textEngine("保持正文")
		indented.SetSelection(0, 0)
		prepend(indented, "    【】 ")
		if b := indented.Doc.Blocks[0]; b.Kind != "paragraph" || b.Text() != "    【】 保持正文" {
			t.Fatalf("4 leading spaces before 【】 autoformatted unexpectedly: %+v", b)
		}
	})

	t.Run("cross-kind-switching-matrix", func(t *testing.T) {
		type tc struct {
			name        string
			startKind   string
			startLevel  int
			startCheck  bool
			startNum    int
			startIndent int
			prefix      string
			wantKind    string
			wantLevel   int
			wantCheck   bool
			wantStart   int
			wantText    string
		}
		cases := []tc{
			// Issue #379 core: task -> bullet, numbered, quote, heading, code, math, checked toggle.
			{name: "task-to-bullet-dash", startKind: "task", startCheck: true, startIndent: 1, prefix: "- ", wantKind: "bullet", wantText: "正文"},
			{name: "task-to-bullet-star", startKind: "task", prefix: "* ", wantKind: "bullet", wantText: "正文"},
			{name: "task-to-bullet-plus", startKind: "task", prefix: "+ ", wantKind: "bullet", wantText: "正文"},
			{name: "task-to-numbered", startKind: "task", startCheck: true, startIndent: 1, prefix: "3. ", wantKind: "numbered", wantStart: 3, wantText: "正文"},
			{name: "task-to-quote", startKind: "task", startCheck: true, prefix: "> ", wantKind: "quote", wantText: "正文"},
			{name: "task-to-heading", startKind: "task", startCheck: true, prefix: "## ", wantKind: "heading", wantLevel: 2, wantText: "正文"},
			{name: "task-to-code", startKind: "task", prefix: "``` ", wantKind: "code", wantText: "正文"},
			{name: "task-to-math", startKind: "task", prefix: "$$ ", wantKind: "math", wantText: "正文"},
			{name: "task-unchecked-to-checked", startKind: "task", startCheck: false, prefix: "【x】 ", wantKind: "task", wantCheck: true, wantText: "正文"},
			{name: "task-checked-to-unchecked", startKind: "task", startCheck: true, prefix: "【】 ", wantKind: "task", wantCheck: false, wantText: "正文"},
			{name: "task-same-unchecked-stays-literal", startKind: "task", startCheck: false, prefix: "[] ", wantKind: "task", wantCheck: false, wantText: "[] 正文"},

			// Bullet -> task (ASCII & CJK), numbered, quote, heading, code, math; same stays literal.
			{name: "bullet-to-task-cjk", startKind: "bullet", startIndent: 2, prefix: "【】 ", wantKind: "task", wantText: "正文"},
			{name: "bullet-to-numbered", startKind: "bullet", startIndent: 1, prefix: "1. ", wantKind: "numbered", wantText: "正文"},
			{name: "bullet-to-quote", startKind: "bullet", prefix: "> ", wantKind: "quote", wantText: "正文"},
			{name: "bullet-to-heading", startKind: "bullet", prefix: "### ", wantKind: "heading", wantLevel: 3, wantText: "正文"},
			{name: "bullet-to-code", startKind: "bullet", prefix: "``` ", wantKind: "code", wantText: "正文"},
			{name: "bullet-to-math", startKind: "bullet", prefix: "$$ ", wantKind: "math", wantText: "正文"},
			{name: "bullet-same-stays-literal", startKind: "bullet", prefix: "- ", wantKind: "bullet", wantText: "- 正文"},

			// Numbered -> bullet, task, quote, heading, code, math; same stays literal.
			{name: "numbered-to-bullet", startKind: "numbered", startNum: 5, startIndent: 1, prefix: "- ", wantKind: "bullet", wantText: "正文"},
			{name: "numbered-to-task", startKind: "numbered", startNum: 5, startIndent: 1, prefix: "【】 ", wantKind: "task", wantText: "正文"},
			{name: "numbered-to-quote", startKind: "numbered", startNum: 5, prefix: "> ", wantKind: "quote", wantText: "正文"},
			{name: "numbered-to-heading", startKind: "numbered", startNum: 5, prefix: "# ", wantKind: "heading", wantLevel: 1, wantText: "正文"},
			{name: "numbered-to-code", startKind: "numbered", startNum: 5, prefix: "``` ", wantKind: "code", wantText: "正文"},
			{name: "numbered-to-math", startKind: "numbered", startNum: 5, prefix: "$$ ", wantKind: "math", wantText: "正文"},
			{name: "numbered-same-stays-literal", startKind: "numbered", startNum: 5, prefix: "2. ", wantKind: "numbered", wantStart: 5, wantText: "2. 正文"},

			// Quote -> bullet, numbered, task, heading, code, math; same stays literal.
			{name: "quote-to-bullet", startKind: "quote", prefix: "- ", wantKind: "bullet", wantText: "正文"},
			{name: "quote-to-numbered", startKind: "quote", prefix: "2. ", wantKind: "numbered", wantStart: 2, wantText: "正文"},
			{name: "quote-to-task", startKind: "quote", prefix: "【x】 ", wantKind: "task", wantCheck: true, wantText: "正文"},
			{name: "quote-to-heading", startKind: "quote", prefix: "## ", wantKind: "heading", wantLevel: 2, wantText: "正文"},
			{name: "quote-to-code", startKind: "quote", prefix: "``` ", wantKind: "code", wantText: "正文"},
			{name: "quote-to-math", startKind: "quote", prefix: "$$ ", wantKind: "math", wantText: "正文"},
			{name: "quote-same-stays-literal", startKind: "quote", prefix: "> ", wantKind: "quote", wantText: "> 正文"},

			// Heading -> other levels, bullet, task, quote, code, math; numbered title stays literal.
			{name: "heading-to-heading", startKind: "heading", startLevel: 1, prefix: "## ", wantKind: "heading", wantLevel: 2, wantText: "正文"},
			{name: "heading-to-bullet", startKind: "heading", startLevel: 2, prefix: "- ", wantKind: "bullet", wantText: "正文"},
			{name: "heading-to-task", startKind: "heading", startLevel: 2, prefix: "【】 ", wantKind: "task", wantText: "正文"},
			{name: "heading-to-quote", startKind: "heading", startLevel: 2, prefix: "> ", wantKind: "quote", wantText: "正文"},
			{name: "heading-to-code", startKind: "heading", startLevel: 2, prefix: "``` ", wantKind: "code", wantText: "正文"},
			{name: "heading-to-math", startKind: "heading", startLevel: 2, prefix: "$$ ", wantKind: "math", wantText: "正文"},
			{name: "heading-numbered-title-stays-literal", startKind: "heading", startLevel: 1, prefix: "1. ", wantKind: "heading", wantLevel: 1, wantText: "1. 正文"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := New()
				b := NewBlock(tc.startKind, "正文")
				b.Level = tc.startLevel
				b.Checked = tc.startCheck
				b.Start = tc.startNum
				b.Indent = tc.startIndent
				d.Blocks = []*Block{b}
				e := NewEngine(d)
				e.SetSelection(0, 0)

				prepend(e, tc.prefix)
				got := e.Doc.Blocks[0]
				if got.Kind != tc.wantKind || got.Level != tc.wantLevel || got.Checked != tc.wantCheck || got.Start != tc.wantStart || got.Indent != tc.startIndent || got.Text() != tc.wantText {
					t.Fatalf("got kind=%q level=%d checked=%v start=%d indent=%d text=%q; want kind=%q level=%d checked=%v start=%d indent=%d text=%q",
						got.Kind, got.Level, got.Checked, got.Start, got.Indent, got.Text(),
						tc.wantKind, tc.wantLevel, tc.wantCheck, tc.wantStart, tc.startIndent, tc.wantText)
				}
				mustValidRoundTrip(t, e)
			})
		}
	})

	t.Run("invariants-background-fold-and-protected-blocks", func(t *testing.T) {
		// Background tint on a task clears cleanly when switching to code/math.
		for _, tc := range []struct {
			prefix   string
			wantKind string
		}{
			{prefix: "``` ", wantKind: "code"},
			{prefix: "$$ ", wantKind: "math"},
		} {
			d := New()
			b := NewBlock("task", "x + y")
			b.Background = "light-yellow"
			b.Folded = true
			d.Blocks = []*Block{b}
			e := NewEngine(d)
			e.SetSelection(0, 0)
			prepend(e, tc.prefix)
			got := e.Doc.Blocks[0]
			if got.Kind != tc.wantKind || got.Background != "" || got.Folded {
				t.Fatalf("%q on styled folded task -> kind=%q bg=%q folded=%v", tc.prefix, got.Kind, got.Background, got.Folded)
			}
			mustValidRoundTrip(t, e)
		}

		// Folded bullet preserves fold across list kinds, clears fold when switching to quote.
		d := New()
		parent := NewBlock("bullet", "父项")
		parent.Folded = true
		child := NewBlock("bullet", "子项")
		child.Indent = 1
		d.Blocks = []*Block{parent, child}
		e := NewEngine(d)
		e.SetSelection(0, 0)
		prepend(e, "[] ")
		if b := e.Doc.Blocks[0]; b.Kind != "task" || !b.Folded {
			t.Fatalf("folded bullet -> task: kind=%q folded=%v", b.Kind, b.Folded)
		}
		mustValidRoundTrip(t, e)

		prepend(e, "> ")
		if b := e.Doc.Blocks[0]; b.Kind != "quote" || b.Folded {
			t.Fatalf("folded task -> quote: kind=%q folded=%v", b.Kind, b.Folded)
		}
		mustValidRoundTrip(t, e)

		// Verbatim blocks and callouts must never autoformat.
		for _, kind := range []string{"code", "math", "callout"} {
			doc := New()
			doc.Blocks = []*Block{NewBlock(kind, "keep")}
			eng := NewEngine(doc)
			eng.SetSelection(0, 0)
			prepend(eng, "- ")
			if b := eng.Doc.Blocks[0]; b.Kind != kind || b.Text() != "- keep" {
				t.Fatalf("%s unexpectedly autoformatted: %+v", kind, b)
			}
		}

		// IME CommitLeaf fast-path must fall back to structural autoformat on task/quote/numbered.
		imeDoc := New()
		imeDoc.Blocks = []*Block{NewBlock("task", "- 待办")}
		imeEng := NewEngine(imeDoc)
		ls, ok := imeEng.CaptureLeaf(1, 1)
		if !ok {
			t.Fatal("CaptureLeaf failed on task block")
		}
		if imeEng.CommitLeaf(ls, 1, 1, " ") {
			t.Fatal("CommitLeaf should return false so space after '-' in task triggers autoformat")
		}
		lsHeading, ok := imeEng.CaptureLeaf(0, 0)
		if !ok {
			t.Fatal("CaptureLeaf failed at start of task block")
		}
		if imeEng.CommitLeaf(lsHeading, 0, 0, "## 标题") {
			t.Fatal("CommitLeaf should return false so leading heading prefix in task triggers autoformat")
		}
	})
}

func TestTypingAndEnterAfterLinkDoNotExtendLink(t *testing.T) {
	url := "https://github.com/Ciao1019/ArcMD/issues/20"
	d := New()
	d.Blocks = []*Block{{
		ID:   NewID(),
		Kind: "bullet",
		Runs: []Run{{Text: url, Style: Style{Link: url}}},
	}}
	e := NewEngine(d)

	// Collapsed caret at trailing edge of link types plain unlinked text.
	n := Len(url)
	e.SetSelection(n, n)
	if e.CurrentStyle().Link != "" {
		t.Fatalf("expected non-inclusive link at trailing boundary, got %q", e.CurrentStyle().Link)
	}
	e.Replace(n, n, " 已完成")
	runs := e.Doc.Blocks[0].Runs
	if len(runs) != 2 || runs[0].Style.Link != url || runs[1].Text != " 已完成" || runs[1].Style.Link != "" {
		t.Fatalf("typing after link extended link: %+v", runs)
	}

	// Undo back to pure link bullet, then press Enter at trailing edge: next bullet must be unlinked.
	e.Undo()
	e.SetSelection(n, n)
	e.Enter(false)
	e.Replace(e.Caret, e.Caret, "下一条")
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Runs[0].Style.Link != "" {
		t.Fatalf("Enter after link leaked link onto next block: %+v", e.Doc.Blocks)
	}

	// Typing strictly inside the link preserves Style.Link.
	e.SetSelection(8, 8)
	if e.CurrentStyle().Link != url {
		t.Fatalf("expected interior caret to keep link, got %q", e.CurrentStyle().Link)
	}
}

func TestRemoveBlockWhiteboardAndColumns(t *testing.T) {
	// Top-level backward removal moves caret to end of previous block; forward focuses next.
	wb := NewBlock("image", "手绘白板")
	wb.URL = "assets/sketch.excalidraw.svg"
	wb.ImageWidth = 420
	e := blocks(NewBlock("paragraph", "Before"), wb, NewBlock("paragraph", "After"))
	e.RemoveBlock(wb.ID, true)
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:Before", "paragraph:After"}) {
		t.Fatalf("backward RemoveBlock: got %v", got)
	}
	if e.Caret != 6 {
		t.Fatalf("backward RemoveBlock caret = %d; want 6", e.Caret)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after backward RemoveBlock: %v", err)
	}

	e.Undo()
	e.RemoveBlock(wb.ID, false)
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:Before", "paragraph:After"}) {
		t.Fatalf("forward RemoveBlock: got %v", got)
	}
	if e.Caret != 7 {
		t.Fatalf("forward RemoveBlock caret = %d; want 7", e.Caret)
	}

	// Sole block removal leaves one empty paragraph.
	sole := NewBlock("image", "手绘白板")
	sole.URL = "assets/sole.excalidraw.svg"
	e = blocks(sole)
	e.RemoveBlock(sole.ID, true)
	if got := kinds(e); !reflect.DeepEqual(got, []string{"paragraph:"}) {
		t.Fatalf("sole RemoveBlock: got %v", got)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after sole RemoveBlock: %v", err)
	}

	// Removing a block inside a column preserves valid column content.
	cols := Columns()
	colBoard := NewBlock("image", "手绘白板")
	colBoard.URL = "assets/col.excalidraw.svg"
	cols.Children[0].Children = []*Block{colBoard}
	e = blocks(cols)
	e.RemoveBlock(colBoard.ID, true)
	gotCols := e.Doc.Blocks[0]
	if len(gotCols.Children[0].Children) != 1 || gotCols.Children[0].Children[0].Kind != "paragraph" || gotCols.Children[0].Children[0].Text() != "" {
		t.Fatalf("column RemoveBlock left unexpected children: %+v", gotCols.Children[0].Children)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after column RemoveBlock: %v", err)
	}

	// Structural table rows, cells, and columns are refused by RemoveBlock.
	tbl := Table(2, 2)
	e = blocks(tbl, cols)
	gotTbl := e.Doc.Blocks[0]
	gotCols = e.Doc.Blocks[1]
	rowID := gotTbl.Children[0].ID
	cellID := gotTbl.Children[0].Children[0].ID
	colID := gotCols.Children[0].ID
	e.RemoveBlock(rowID, true)
	e.RemoveBlock(cellID, true)
	e.RemoveBlock(colID, true)
	if len(gotTbl.Children) != 2 || len(gotTbl.Children[0].Children) != 2 || len(gotCols.Children) != 2 {
		t.Fatalf("RemoveBlock mutated structural container")
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after structural guard: %v", err)
	}

	// Enter on an inline excalidraw code block inserts a paragraph below instead of splitting JSON.
	inlineBoard := NewBlock("code", `{"type":"excalidraw","version":2,"elements":[]}`)
	inlineBoard.Language = "excalidraw"
	e = blocks(inlineBoard)
	e.SetSelection(4, 4)
	e.Enter(false)
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[0].Kind != "code" || e.Doc.Blocks[0].Text() != `{"type":"excalidraw","version":2,"elements":[]}` || e.Doc.Blocks[1].Kind != "paragraph" {
		t.Fatalf("Enter on excalidraw block corrupted blocks: %+v", e.Doc.Blocks)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after Enter on excalidraw: %v", err)
	}

	// Multi-block Replace starting at an excalidraw code block or image clears metadata cleanly.
	e = blocks(inlineBoard.Clone(), NewBlock("paragraph", "After"))
	leaf0 := e.Doc.Leaves()[0]
	leaf1 := e.Doc.Leaves()[1]
	e.Replace(leaf0.Start, leaf1.Start+2, "")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "paragraph" || e.Doc.Blocks[0].Language != "" || e.Doc.Blocks[0].Text() != "ter" {
		t.Fatalf("multi-block Replace from excalidraw leaked JSON/language: %+v", e.Doc.Blocks)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after multi-block Replace from excalidraw: %v", err)
	}

	img := NewBlock("image", "手绘白板")
	img.URL = "assets/w.excalidraw.svg"
	img.ImageWidth = 360
	e = blocks(img, NewBlock("paragraph", "After"))
	leaf0 = e.Doc.Leaves()[0]
	leaf1 = e.Doc.Leaves()[1]
	e.Replace(leaf0.Start, leaf1.Start+2, "")
	if len(e.Doc.Blocks) != 1 || e.Doc.Blocks[0].Kind != "paragraph" || e.Doc.Blocks[0].URL != "" || e.Doc.Blocks[0].ImageWidth != 0 || e.Doc.Blocks[0].Text() != "ter" {
		t.Fatalf("multi-block Replace from image leaked URL/ImageWidth: %+v", e.Doc.Blocks)
	}
	if err := e.Doc.Validate(); err != nil {
		t.Fatalf("Validate after multi-block Replace from image: %v", err)
	}
}

func TestListNumbersAcrossMathIndentEdits(t *testing.T) {
	first, next := NewBlock("numbered", "first"), NewBlock("numbered", "next")
	first.Indent, next.Indent, first.Start = 2, 2, 7
	e := blocks(first, NewBlock("math", "x"), next)
	pos := e.Doc.Leaves()[1].End
	e.SetSelection(pos, pos)
	rng := rand.New(rand.NewSource(223))
	for range 32 {
		depth := rng.Intn(6)
		e.Indent(depth - e.Doc.Blocks[1].Indent)
		want := 1
		if depth > first.Indent {
			want = 8
		}
		prev, adjacent := PreviousListNumber(e.Doc.Blocks, 2)
		if got := ListNumbers(e.Doc.Blocks)[2]; got != want || prev != 7 || adjacent != (want == 8) {
			t.Fatalf("math at depth %d: next = %d, previous = %d, adjacent = %t", depth, got, prev, adjacent)
		}
	}
}

func TestOrderedListStartAndNumbering(t *testing.T) {
	if CurrentVersion < 10 {
		t.Fatalf("CurrentVersion = %d, want >= 10", CurrentVersion)
	}

	bValid := NewBlock("numbered", "five")
	bValid.Start = 5
	doc := New()
	doc.Blocks = []*Block{bValid}
	if err := doc.Validate(); err != nil {
		t.Fatalf("valid Start rejected: %v", err)
	}
	encoded, err := doc.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if decoded.Blocks[0].Start != 5 {
		t.Fatalf("decoded Start = %d, want 5", decoded.Blocks[0].Start)
	}

	for _, bad := range []struct {
		name string
		blk  *Block
	}{
		{"negative start", func() *Block { b := NewBlock("numbered", "x"); b.Start = -1; return b }()},
		{"over max start", func() *Block { b := NewBlock("numbered", "x"); b.Start = 1000000; return b }()},
		{"non-numbered paragraph", func() *Block { b := NewBlock("paragraph", "x"); b.Start = 3; return b }()},
		{"non-numbered bullet", func() *Block { b := NewBlock("bullet", "x"); b.Start = 2; return b }()},
	} {
		d := New()
		d.Blocks = []*Block{bad.blk}
		if err := d.Validate(); err == nil {
			t.Fatalf("%s: expected Validate error, got nil", bad.name)
		}
	}

	v9WithStart := `{"format":"arcmd","version":9,"blocks":[{"id":"1","kind":"numbered","start":3,"runs":[{"text":"hi"}]}]}`
	if _, err := Decode(v9WithStart); err == nil {
		t.Fatalf("expected v9 document with block start to be rejected")
	}

	n1 := NewBlock("numbered", "a")
	n1.Start = 3
	n2 := NewBlock("numbered", "b")
	n3 := NewBlock("numbered", "c")
	n3.Indent = 1
	n4 := NewBlock("numbered", "d")
	n4.Indent = 1
	n5 := NewBlock("numbered", "e")
	p := NewBlock("paragraph", "gap")
	n6 := NewBlock("numbered", "f")
	n7 := NewBlock("numbered", "g")
	n7.Start = 10
	slice := []*Block{n1, n2, n3, n4, n5, p, n6, n7}
	wantNums := []int{3, 4, 1, 2, 5, 0, 1, 10}
	if got := ListNumbers(slice); !reflect.DeepEqual(got, wantNums) {
		t.Fatalf("ListNumbers = %v, want %v", got, wantNums)
	}
	if prev, adj := PreviousListNumber(slice, 1); prev != 3 || !adj {
		t.Fatalf("PreviousListNumber(1) = (%d, %v), want (3, true)", prev, adj)
	}
	if prev, adj := PreviousListNumber(slice, 4); prev != 4 || !adj {
		t.Fatalf("PreviousListNumber(4) = (%d, %v), want (4, true)", prev, adj)
	}
	if prev, adj := PreviousListNumber(slice, 6); prev != 5 || adj {
		t.Fatalf("PreviousListNumber(6) = (%d, %v), want (5, false)", prev, adj)
	}

	// Sub-item scoping: an intervening indent-0 block breaks preceding indent-1 history.
	s0 := NewBlock("numbered", "p1")
	s1 := NewBlock("numbered", "c1")
	s1.Indent = 1
	s2 := NewBlock("bullet", "p2")
	s3 := NewBlock("numbered", "c2")
	s3.Indent = 1
	if prev, adj := PreviousListNumber([]*Block{s0, s1, s2, s3}, 3); prev != 0 || adj {
		t.Fatalf("PreviousListNumber scoped child = (%d, %v), want (0, false)", prev, adj)
	}

	// SetListStart / ContinueListNumbering / Undo / Redo / ReadOnly.
	e := blocks(
		NewBlock("numbered", "one"),
		NewBlock("numbered", "two"),
		NewBlock("paragraph", "mid"),
		NewBlock("numbered", "three"),
		NewBlock("numbered", "four"),
	)
	secondID := e.Doc.Blocks[1].ID
	thirdID := e.Doc.Blocks[3].ID

	e.SetListStart(thirdID, 8)
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 2, 0, 8, 9}) {
		t.Fatalf("after SetListStart(8): %v", got)
	}
	e.Undo()
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 2, 0, 1, 2}) {
		t.Fatalf("after Undo: %v", got)
	}
	e.Redo()
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 2, 0, 8, 9}) {
		t.Fatalf("after Redo: %v", got)
	}
	e.ContinueListNumbering(thirdID)
	if e.Doc.Blocks[3].Start != 3 {
		t.Fatalf("ContinueListNumbering across gap Start = %d, want 3", e.Doc.Blocks[3].Start)
	}
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 2, 0, 3, 4}) {
		t.Fatalf("after ContinueListNumbering across gap: %v", got)
	}

	e.SetListStart(secondID, 1)
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 1, 0, 3, 4}) {
		t.Fatalf("mid-list restart: %v", got)
	}
	e.ContinueListNumbering(secondID)
	if e.Doc.Blocks[1].Start != 0 {
		t.Fatalf("ContinueListNumbering adjacent did not clear Start: %d", e.Doc.Blocks[1].Start)
	}
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{1, 2, 0, 3, 4}) {
		t.Fatalf("after restoring dynamic continuation: %v", got)
	}

	e.ReadOnly = true
	e.SetListStart(thirdID, 42)
	e.ContinueListNumbering(thirdID)
	if e.Doc.Blocks[3].Start != 3 {
		t.Fatalf("ReadOnly mutated Start = %d", e.Doc.Blocks[3].Start)
	}
	e.ReadOnly = false

	// Typing "5. " autoformats to numbered with Start=5; Enter clears Start on new item.
	e = textEngine("5.")
	e.Replace(2, 2, " ")
	if e.Doc.Blocks[0].Kind != "numbered" || e.Doc.Blocks[0].Start != 5 {
		t.Fatalf("autoformat 5.: %+v", e.Doc.Blocks[0])
	}
	e.Replace(0, 0, "first")
	e.Enter(false)
	if len(e.Doc.Blocks) != 2 || e.Doc.Blocks[1].Kind != "numbered" || e.Doc.Blocks[1].Start != 0 {
		t.Fatalf("Enter after Start=5 block: %+v", e.Doc.Blocks)
	}
	if got := ListNumbers(e.Doc.Blocks); !reflect.DeepEqual(got, []int{5, 6}) {
		t.Fatalf("numbers after 5. + Enter: %v", got)
	}

	// Typing "6. " after item #5 stays dynamic (Start=0); typing "1. " immediately after sets Start=1.
	b5 := NewBlock("numbered", "five")
	b5.Start = 5
	e = blocks(b5, NewBlock("paragraph", "6."))
	leaf1 := e.Doc.Leaves()[1]
	e.Replace(leaf1.End, leaf1.End, " ")
	if e.Doc.Blocks[1].Kind != "numbered" || e.Doc.Blocks[1].Start != 0 {
		t.Fatalf("autoformat 6. after 5.: Start=%d kind=%s", e.Doc.Blocks[1].Start, e.Doc.Blocks[1].Kind)
	}
	b1 := NewBlock("numbered", "one")
	e = blocks(b1, NewBlock("paragraph", "1."))
	leaf1 = e.Doc.Leaves()[1]
	e.Replace(leaf1.End, leaf1.End, " ")
	if e.Doc.Blocks[1].Kind != "numbered" || e.Doc.Blocks[1].Start != 1 {
		t.Fatalf("autoformat 1. after 1.: Start=%d kind=%s", e.Doc.Blocks[1].Start, e.Doc.Blocks[1].Kind)
	}

	// Leaving numbered kind via SetKind or SetBlocksKind clears Start.
	e.FocusBlock(e.Doc.Blocks[1].ID)
	e.SetKind("paragraph", 0)
	if e.Doc.Blocks[1].Kind != "paragraph" || e.Doc.Blocks[1].Start != 0 {
		t.Fatalf("SetKind did not clear Start: %+v", e.Doc.Blocks[1])
	}
	bStart := NewBlock("numbered", "custom")
	bStart.Start = 9
	e = blocks(bStart)
	e.SetBlocksKind([]string{bStart.ID}, "bullet", 0)
	if e.Doc.Blocks[0].Kind != "bullet" || e.Doc.Blocks[0].Start != 0 {
		t.Fatalf("SetBlocksKind did not clear Start: %+v", e.Doc.Blocks[0])
	}
}

func TestCurrentStyleMixedSelectionAndToggleBold(t *testing.T) {
	// Single-block mixed bold/regular selections (including supplementary-plane emoji).
	cases := []struct {
		name string
		runs []Run
	}{
		{
			name: "bold emoji then plain",
			runs: []Run{{Text: "🪵", Style: Style{Bold: true}}, {Text: "水阀"}},
		},
		{
			name: "bold emoji space then plain",
			runs: []Run{{Text: "🪵 ", Style: Style{Bold: true}}, {Text: "水阀"}},
		},
		{
			name: "plain emoji space then bold",
			runs: []Run{{Text: "🪵 ", Style: Style{Bold: false}}, {Text: "水阀", Style: Style{Bold: true}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBlock("paragraph", "")
			b.Runs = slices.Clone(tc.runs)
			e := blocks(b)
			end := e.Doc.Leaves()[0].End
			e.SetSelection(0, end)
			if e.CurrentStyle().Bold {
				t.Fatalf("mixed selection reported Bold=true: %+v", e.CurrentStyle())
			}
			e.Toggle("bold")
			if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || !runs[0].Style.Bold {
				t.Fatalf("first Toggle(bold) did not bold all runs: %+v", runs)
			}
			if !e.CurrentStyle().Bold {
				t.Fatalf("CurrentStyle().Bold should be true after bolding all runs")
			}
			e.Toggle("bold")
			if runs := e.Doc.Blocks[0].Runs; len(runs) != 1 || runs[0].Style.Bold {
				t.Fatalf("second Toggle(bold) did not clear bold: %+v", runs)
			}
		})
	}

	// Mixed non-boolean and annotation marks keep only attributes shared across all selected runs.
	mixed := NewBlock("paragraph", "")
	mixed.Runs = []Run{
		{Text: "a", Style: Style{Italic: true, Color: "red", Highlight: "yellow", Link: "https://a.test", Script: "sup", Annotation: "wavy", AnnotationColor: "blue"}},
		{Text: "b", Style: Style{Italic: true, Color: "red", Highlight: "green", Link: "https://b.test", Script: "sup", Annotation: "wavy", AnnotationColor: "purple"}},
	}
	me := blocks(mixed)
	me.SetSelection(0, 2)
	got := me.CurrentStyle()
	want := Style{Italic: true, Color: "red", Script: "sup", Annotation: "wavy"}
	if got != want {
		t.Fatalf("mixed non-boolean CurrentStyle() = %+v, want %+v", got, want)
	}

	// Differing Annotation clears both Annotation and AnnotationColor.
	diffAnn := NewBlock("paragraph", "")
	diffAnn.Runs = []Run{
		{Text: "a", Style: Style{Annotation: "wavy", AnnotationColor: "blue"}},
		{Text: "b", Style: Style{Annotation: "circle", AnnotationColor: "blue"}},
	}
	da := blocks(diffAnn)
	da.SetSelection(0, 2)
	if st := da.CurrentStyle(); st != (Style{}) {
		t.Fatalf("differing annotation CurrentStyle() = %+v, want zero Style", st)
	}

	// Multi-block selection: bold block + plain block -> Bold=false; first Toggle bolds both, second unbolds both.
	b0 := NewBlock("paragraph", "first")
	b0.Runs[0].Style.Bold = true
	b1 := NewBlock("paragraph", "second")
	multi := blocks(b0, b1)
	leaves := multi.Doc.Leaves()
	multi.SetSelection(leaves[0].Start, leaves[1].End)
	if multi.CurrentStyle().Bold {
		t.Fatalf("multi-block mixed selection reported Bold=true")
	}
	multi.Toggle("bold")
	if !multi.Doc.Blocks[0].Runs[0].Style.Bold || !multi.Doc.Blocks[1].Runs[0].Style.Bold {
		t.Fatalf("first Toggle(bold) on multi-block failed: %+v / %+v", multi.Doc.Blocks[0].Runs, multi.Doc.Blocks[1].Runs)
	}
	if !multi.CurrentStyle().Bold {
		t.Fatalf("multi-block CurrentStyle().Bold = false after bolding both")
	}
	multi.Toggle("bold")
	if multi.Doc.Blocks[0].Runs[0].Style.Bold || multi.Doc.Blocks[1].Runs[0].Style.Bold {
		t.Fatalf("second Toggle(bold) on multi-block failed: %+v / %+v", multi.Doc.Blocks[0].Runs, multi.Doc.Blocks[1].Runs)
	}

	// Multi-block selection across an empty middle paragraph skips empty blocks.
	ba := NewBlock("paragraph", "alpha")
	ba.Runs[0].Style.Bold = true
	be := NewBlock("paragraph", "")
	bz := NewBlock("paragraph", "omega")
	bz.Runs[0].Style.Bold = true
	skipEmpty := blocks(ba, be, bz)
	sLeaves := skipEmpty.Doc.Leaves()
	skipEmpty.SetSelection(sLeaves[0].Start, sLeaves[2].End)
	if !skipEmpty.CurrentStyle().Bold {
		t.Fatalf("bold + empty + bold selection should report Bold=true")
	}
	skipEmpty.Toggle("bold")
	if skipEmpty.Doc.Blocks[0].Runs[0].Style.Bold || skipEmpty.Doc.Blocks[2].Runs[0].Style.Bold {
		t.Fatalf("Toggle(bold) across empty paragraph did not unbold both: %+v / %+v", skipEmpty.Doc.Blocks[0].Runs, skipEmpty.Doc.Blocks[2].Runs)
	}

	// Replace over a mixed-style selection retains the start-of-range style consistently across fast and full paths.
	rbFast := NewBlock("paragraph", "")
	rbFast.Runs = []Run{{Text: "🪵", Style: Style{Bold: true}}, {Text: "水阀"}}
	fastEng := blocks(rbFast)
	fullEng := blocks(rbFast.Clone())
	end := fastEng.Doc.Leaves()[0].End
	fastEng.SetSelection(0, end)
	fullEng.SetSelection(0, end)
	fastEng.Replace(0, end, "X")
	fullEng.Edit(func() { fullEng.replace(0, end, "X") })
	if !reflect.DeepEqual(fastEng.Doc, fullEng.Doc) || !fastEng.Doc.Blocks[0].Runs[0].Style.Bold {
		t.Fatalf("Replace over mixed selection diverged or lost start style: fast=%+v full=%+v", fastEng.Doc.Blocks[0].Runs, fullEng.Doc.Blocks[0].Runs)
	}
}

func TestToggleHighlightSelectionAndTyping(t *testing.T) {
	b := NewBlock("paragraph", "hello world")
	e := blocks(b)
	e.SetSelection(0, 5)
	e.Toggle("highlight")
	if got := e.CurrentStyle().Highlight; got != "light-yellow" {
		t.Fatalf("after first Toggle(highlight), CurrentStyle().Highlight = %q, want light-yellow", got)
	}
	if runs := e.Doc.Blocks[0].Runs; len(runs) != 2 || runs[0].Text != "hello" || runs[0].Style.Highlight != "light-yellow" || runs[1].Style.Highlight != "" {
		t.Fatalf("unexpected runs after Toggle(highlight): %+v", runs)
	}
	e.Toggle("highlight")
	if got := e.CurrentStyle().Highlight; got != "" {
		t.Fatalf("after second Toggle(highlight), CurrentStyle().Highlight = %q, want empty", got)
	}
	e.Undo()
	if got := e.CurrentStyle().Highlight; got != "light-yellow" {
		t.Fatalf("after Undo, CurrentStyle().Highlight = %q, want light-yellow", got)
	}

	// Any existing highlight color (e.g., light-blue) toggles off on Toggle("highlight").
	blue := "light-blue"
	e.SetTextColor(nil, &blue)
	e.Toggle("highlight")
	if got := e.CurrentStyle().Highlight; got != "" {
		t.Fatalf("Toggle(highlight) on light-blue left %q", got)
	}

	// Collapsed caret toggles explicit typing highlight.
	e.SetSelection(e.Doc.Leaves()[0].End, e.Doc.Leaves()[0].End)
	e.Toggle("highlight")
	if !e.Explicit || e.Typing.Highlight != "light-yellow" {
		t.Fatalf("collapsed Toggle(highlight) typing=%+v explicit=%v", e.Typing, e.Explicit)
	}
	e.Replace(e.Caret, e.Caret, "!")
	last := e.Doc.Blocks[0].Runs[len(e.Doc.Blocks[0].Runs)-1]
	if last.Text != "!" || last.Style.Highlight != "light-yellow" {
		t.Fatalf("typed text after collapsed Toggle(highlight) = %+v", last)
	}
	e.Toggle("highlight")
	if e.Typing.Highlight != "" {
		t.Fatalf("second collapsed Toggle(highlight) did not clear typing highlight: %+v", e.Typing)
	}
}
