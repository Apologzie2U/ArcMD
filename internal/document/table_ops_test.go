package document

import (
	"fmt"
	"strings"
	"testing"
)

func TestCellVAlignAndVersionValidation(t *testing.T) {
	tbl := Table(2, 2)
	tbl.Children[0].Children[0].Runs = []Run{{Text: "A"}}
	doc := &Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{tbl}}
	e := NewEngine(doc)
	tbl = e.Doc.Blocks[0]

	e.SetCellVAlign(tbl.ID, CellRange{Row0: 0, Col0: 0, Row1: 0, Col1: 1}, "middle")
	if got := tbl.Children[0].Children[0].VAlign; got != "middle" {
		t.Fatalf("cell(0,0) VAlign = %q, want middle", got)
	}
	if got := tbl.Children[0].Children[1].VAlign; got != "middle" {
		t.Fatalf("cell(0,1) VAlign = %q, want middle", got)
	}

	e.SetCellVAlign(tbl.ID, CellRange{Row0: 0, Col0: 0, Row1: 0, Col1: 0}, "top")
	if got := tbl.Children[0].Children[0].VAlign; got != "" {
		t.Fatalf("cell(0,0) VAlign after top = %q, want empty", got)
	}

	encoded, err := e.Doc.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got := decoded.Blocks[0].Children[0].Children[1].VAlign; got != "middle" {
		t.Fatalf("round-trip VAlign = %q, want middle", got)
	}

	v14 := strings.Replace(encoded, fmt.Sprintf(`"version": %d`, CurrentVersion), `"version": 14`, 1)
	if _, err := Decode(v14); err == nil {
		t.Fatalf("v14 document with cell valign should fail to decode")
	}
}

func TestToggleCellsRectangularRangeDoesNotAffectMiddleColumn(t *testing.T) {
	tbl := Table(3, 3)
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			tbl.Children[r].Children[c].Runs = []Run{{Text: fmt.Sprintf("R%dC%d", r, c)}}
		}
	}
	e := NewEngine(&Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{tbl}})
	tbl = e.Doc.Blocks[0]

	// Only select column 2, rows 0..2.
	col2 := CellRange{Row0: 0, Col0: 2, Row1: 2, Col1: 2}
	e.ToggleCells(tbl.ID, col2, "bold")
	for r := 0; r < 3; r++ {
		if !tbl.Children[r].Children[2].Runs[0].Style.Bold {
			t.Fatalf("row %d col 2 should be bold", r)
		}
		if tbl.Children[r].Children[0].Runs[0].Style.Bold || tbl.Children[r].Children[1].Runs[0].Style.Bold {
			t.Fatalf("row %d cols 0..1 should remain unbolded", r)
		}
	}

	// Toggling again turns bold off across the range.
	e.ToggleCells(tbl.ID, col2, "bold")
	for r := 0; r < 3; r++ {
		if tbl.Children[r].Children[2].Runs[0].Style.Bold {
			t.Fatalf("row %d col 2 should be unbolded after second toggle", r)
		}
	}

	// ClearCellsFormatting strips formatting only inside the range.
	e.ToggleCells(tbl.ID, CellRange{Row0: 0, Col0: 0, Row1: 0, Col1: 2}, "italic")
	e.ClearCellsFormatting(tbl.ID, CellRange{Row0: 0, Col0: 1, Row1: 0, Col1: 2})
	if !tbl.Children[0].Children[0].Runs[0].Style.Italic {
		t.Fatalf("cell(0,0) outside cleared range should stay italic")
	}
	if tbl.Children[0].Children[1].Runs[0].Style.Italic || tbl.Children[0].Children[2].Runs[0].Style.Italic {
		t.Fatalf("cells(0,1..2) should have formatting cleared")
	}
}

func TestCopyAndPasteMultipleTableCellsPreservesStructureAndFormatting(t *testing.T) {
	src := Table(3, 3)
	src.Children[0].Children[0].Runs = []Run{{Text: "H1", Style: Style{Bold: true}}}
	src.Children[0].Children[1].Runs = []Run{{Text: "H2"}}
	src.Children[0].Children[2].Runs = []Run{{Text: "H3"}}
	src.Children[1].Children[0].Runs = []Run{{Text: "A1", Style: Style{Italic: true}}}
	src.Children[1].Children[0].Align = "center"
	src.Children[1].Children[0].VAlign = "middle"
	src.Children[1].Children[0].Background = "light-blue"
	src.Children[1].Children[1].Runs = []Run{{Text: "B1"}}
	src.Children[1].Children[2].Runs = []Run{{Text: "C1"}}
	src.Children[2].Children[0].Runs = []Run{{Text: "A2"}}
	src.Children[2].Children[1].Runs = []Run{{Text: "B2", Style: Style{Bold: true}}}
	src.Children[2].Children[2].Runs = []Run{{Text: "C2"}}

	dst := Table(2, 2)
	dst.Children[0].Children[0].Runs = []Run{{Text: "D00"}}
	dst.Children[0].Children[1].Runs = []Run{{Text: "D01"}}
	dst.Children[1].Children[0].Runs = []Run{{Text: "D10"}}
	dst.Children[1].Children[1].Runs = []Run{{Text: "D11"}}

	e := NewEngine(&Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{src, dst}})
	src, dst = e.Doc.Blocks[0], e.Doc.Blocks[1]

	// Select a 2x2 sub-rectangle in src: rows 1..2, cols 0..1.
	lStart, ok := e.LeafByID(src.Children[1].Children[0].ID)
	if !ok {
		t.Fatalf("missing start leaf")
	}
	lEnd, ok := e.LeafByID(src.Children[2].Children[1].ID)
	if !ok {
		t.Fatalf("missing end leaf")
	}
	e.Anchor, e.Caret = lStart.Start, lEnd.End

	frag := e.Fragment()
	if len(frag.Blocks) != 1 || frag.Blocks[0].Kind != "table" {
		t.Fatalf("Fragment blocks = %d (%v), want 1 table", len(frag.Blocks), frag.Blocks)
	}
	if len(frag.Blocks[0].Children) != 2 || len(frag.Blocks[0].Children[0].Children) != 2 {
		t.Fatalf("Fragment table shape = %dx%d, want 2x2", len(frag.Blocks[0].Children), len(frag.Blocks[0].Children[0].Children))
	}

	// Paste into dst cell(1,1) — should auto-expand dst to 3x3 and preserve formatting.
	dstLeaf, ok := e.LeafByID(dst.Children[1].Children[1].ID)
	if !ok {
		t.Fatalf("missing dst leaf")
	}
	e.Anchor, e.Caret = dstLeaf.Start, dstLeaf.Start
	e.Paste(frag)

	if len(dst.Children) != 3 || len(dst.Children[0].Children) != 3 {
		t.Fatalf("dst table shape after paste = %dx%d, want 3x3", len(dst.Children), len(dst.Children[0].Children))
	}
	c11 := dst.Children[1].Children[1]
	if c11.Text() != "A1" || !c11.Runs[0].Style.Italic || c11.Align != "center" || c11.VAlign != "middle" || c11.Background != "light-blue" {
		t.Fatalf("dst(1,1) = %+v, want A1 italic center middle light-blue", c11)
	}
	if dst.Children[1].Children[2].Text() != "B1" {
		t.Fatalf("dst(1,2) = %q, want B1", dst.Children[1].Children[2].Text())
	}
	if dst.Children[2].Children[1].Text() != "A2" {
		t.Fatalf("dst(2,1) = %q, want A2", dst.Children[2].Children[1].Text())
	}
	c22 := dst.Children[2].Children[2]
	if c22.Text() != "B2" || !c22.Runs[0].Style.Bold {
		t.Fatalf("dst(2,2) = %+v, want bold B2", c22)
	}
}

func TestFragmentFromCellWithVAlignClearsVAlign(t *testing.T) {
	tbl := Table(2, 2)
	tbl.Children[0].Children[0].Runs = []Run{{Text: "MiddleCell"}}
	tbl.Children[0].Children[0].VAlign = "middle"
	tbl.Children[1].Children[1].Runs = []Run{{Text: "BottomCell"}}
	tbl.Children[1].Children[1].VAlign = "bottom"
	tail := NewBlock("paragraph", "Outside")

	e := NewEngine(&Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{tbl, tail}})
	tbl, tail = e.Doc.Blocks[0], e.Doc.Blocks[1]

	// Single cell selection -> converted to paragraph fragment, must validate & encode.
	c00, _ := e.LeafByID(tbl.Children[0].Children[0].ID)
	e.Anchor, e.Caret = c00.Start, c00.End
	fragSingle := e.Fragment()
	if _, err := fragSingle.Encode(); err != nil {
		t.Fatalf("single-cell Fragment().Encode() failed: %v", err)
	}

	// Selection spanning from VAlign cell into outside paragraph -> paste must keep Doc valid.
	c11, _ := e.LeafByID(tbl.Children[1].Children[1].ID)
	tailLeaf, _ := e.LeafByID(tail.ID)
	e.Anchor, e.Caret = c11.Start, tailLeaf.End
	fragCross := e.Fragment()
	if _, err := fragCross.Encode(); err != nil {
		t.Fatalf("cross-block Fragment().Encode() failed: %v", err)
	}
	e.Anchor, e.Caret = tailLeaf.End, tailLeaf.End
	e.Paste(fragCross)
	if _, err := e.Doc.Encode(); err != nil {
		t.Fatalf("Doc.Encode() after pasting cross-block fragment failed: %v", err)
	}
}

func TestResizeTableAndTableInsertInheritRowAlignment(t *testing.T) {
	tbl := Table(3, 3)
	// Row 0: default / center / right.
	tbl.Children[0].Children[1].Align = "center"
	tbl.Children[0].Children[2].Align = "right"
	// Row 1: left (""), center+middle+bg, right+bottom.
	tbl.Children[1].Children[1].Align = "center"
	tbl.Children[1].Children[1].VAlign = "middle"
	tbl.Children[1].Children[1].Background = "light-blue"
	tbl.Children[1].Children[2].Align = "right"
	tbl.Children[1].Children[2].VAlign = "bottom"
	// Row 2: merged horizontally across col 0..1 with center/middle/bg, and right/top in col 2.
	tbl.Children[2].Children[0].Runs = []Run{{Text: "Merged"}}
	tbl.Children[2].Children[0].Align = "center"
	tbl.Children[2].Children[0].VAlign = "middle"
	tbl.Children[2].Children[0].Background = "light-green"
	tbl.Children[2].Children[0].ColSpan = 2
	tbl.Children[2].Children[2].Runs = []Run{{Text: "End"}}
	tbl.Children[2].Children[2].Align = "right"

	e := NewEngine(&Document{Format: "arcmd", Version: CurrentVersion, Blocks: []*Block{tbl}})
	tbl = e.Doc.Blocks[0]

	// 1. ResizeTable appends a row inheriting from the last row (including merged anchor cell), without copying Background.
	leaf, _ := e.LeafByID(tbl.Children[2].Children[2].ID)
	e.Anchor, e.Caret = leaf.End, leaf.End
	e.ResizeTable(true, 1)
	if len(tbl.Children) != 4 {
		t.Fatalf("rows after ResizeTable = %d, want 4", len(tbl.Children))
	}
	added := tbl.Children[3]
	for ci, want := range []struct{ align, valign string }{
		{"center", "middle"},
		{"center", "middle"},
		{"right", ""},
	} {
		got := added.Children[ci]
		if got.Align != want.align || got.VAlign != want.valign || got.Background != "" {
			t.Fatalf("ResizeTable col %d = (align=%q valign=%q bg=%q), want (%q %q \"\")",
				ci, got.Align, got.VAlign, got.Background, want.align, want.valign)
		}
	}

	// 2. TableInsert in the middle (at=2) inherits from row 1, without copying Background.
	e.TableInsert(tbl.ID, true, 2)
	if len(tbl.Children) != 5 {
		t.Fatalf("rows after mid TableInsert = %d, want 5", len(tbl.Children))
	}
	mid := tbl.Children[2]
	for ci, want := range []struct{ align, valign string }{
		{"", ""},
		{"center", "middle"},
		{"right", "bottom"},
	} {
		got := mid.Children[ci]
		if got.Align != want.align || got.VAlign != want.valign || got.Background != "" {
			t.Fatalf("mid TableInsert col %d = (align=%q valign=%q bg=%q), want (%q %q \"\")",
				ci, got.Align, got.VAlign, got.Background, want.align, want.valign)
		}
	}

	// 3. TableInsert at top (at=0) inherits from row 0.
	e.TableInsert(tbl.ID, true, 0)
	if len(tbl.Children) != 6 {
		t.Fatalf("rows after top TableInsert = %d, want 6", len(tbl.Children))
	}
	top := tbl.Children[0]
	for ci, want := range []string{"", "center", "right"} {
		if top.Children[ci].Align != want {
			t.Fatalf("top TableInsert col %d align = %q, want %q", ci, top.Children[ci].Align, want)
		}
	}

	// 4. TableInsert at bottom (at=len) inherits from the last row.
	e.TableInsert(tbl.ID, true, len(tbl.Children))
	if len(tbl.Children) != 7 {
		t.Fatalf("rows after bottom TableInsert = %d, want 7", len(tbl.Children))
	}
	bot := tbl.Children[6]
	for ci, want := range []struct{ align, valign string }{
		{"center", "middle"},
		{"center", "middle"},
		{"right", ""},
	} {
		got := bot.Children[ci]
		if got.Align != want.align || got.VAlign != want.valign {
			t.Fatalf("bottom TableInsert col %d = (align=%q valign=%q), want (%q %q)",
				ci, got.Align, got.VAlign, want.align, want.valign)
		}
	}
}
