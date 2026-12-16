package editor

import (
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/egoist/mygo/ui"
)

// TestTableToolbarRowBeyondColumnCount selects rows of a table that has more
// rows than columns. The line toolbar used to index the column edges with the
// selected row number, so selecting any row past the column count panicked
// with "index out of range" and took the whole app down.
func TestTableToolbarRowBeyondColumnCount(t *testing.T) {
	e, tt := newTester("| A | B | C |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |\n| 7 | 8 | 9 |\n|  |  |  |\n\ntail")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]
	if tbl.Kind != "table" {
		t.Fatalf("want a table, got %q", tbl.Kind)
	}
	if len(tbl.Children) != 5 {
		t.Fatalf("want 5 rows (header, 3 data, blank), got %d", len(tbl.Children))
	}
	for i := 0; i < len(tbl.Children); i++ {
		e.SelectTableLine(tbl.ID, true, i)
		tt.Frame()
		if !e.tableSel.ok {
			t.Fatalf("row %d: selection dropped", i)
		}
	}
	for i := 0; i < len(tbl.Children[0].Children); i++ {
		e.SelectTableLine(tbl.ID, false, i)
		tt.Frame()
		if !e.tableSel.ok {
			t.Fatalf("column %d: selection dropped", i)
		}
	}
}

// TestExportRichHTMLTableHeaderRowSpanKeepsSingleTBody verifies that a merged
// cell spanning from the header row into body rows does not split across
// <thead> and <tbody>, which browsers truncate per the HTML spec.
func TestExportRichHTMLTableHeaderRowSpanKeepsSingleTBody(t *testing.T) {
	e, _ := newTester("| 行列 | 列1 | 列2 |\n| --- | --- | --- |\n|  | 列1.1 | 列2.1 |\n| 行 | 列1.2 | 列2.2 |")
	tbl := e.Doc.Blocks[0]
	e.Engine.MergeCells(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 1, Col1: 0})
	e.sync()

	md := ExportMarkdown(e.Doc)
	if strings.Contains(md, "<thead>") {
		t.Fatalf("header rowspan into body must not split <thead>/<tbody>:\n%s", md)
	}
	if !strings.Contains(md, `<th rowspan="2">行列</th>`) {
		t.Fatalf("expected <th rowspan=\"2\">行列</th> in export:\n%s", md)
	}

	reimported := ImportMarkdown(md)
	if len(reimported.Blocks) != 1 || reimported.Blocks[0].Kind != "table" {
		t.Fatalf("reimported blocks = %d, want 1 table", len(reimported.Blocks))
	}
	cell00 := reimported.Blocks[0].Children[0].Children[0]
	if cell00.RowSpan != 2 || cell00.Text() != "行列" {
		t.Fatalf("reimported cell(0,0) = %q rowspan=%d, want 行列 rowspan=2", cell00.Text(), cell00.RowSpan)
	}
}

// TestTableCellVerticalAlignExportImportAndLayout checks that vertical
// alignment persists through HTML table Markdown export/import and shifts
// cell text vertically inside taller merged cells.
func TestTableCellVerticalAlignExportImportAndLayout(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n|  | B1 |\n|  | B2 |")
	tbl := e.Doc.Blocks[0]
	e.Engine.MergeCells(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 2, Col1: 0})
	e.sync()
	tt.Frame()

	rowY := func() float32 {
		for _, r := range e.rows {
			if r.leaf.Block != nil && r.leaf.Block.ID == tbl.Children[0].Children[0].ID {
				return r.y
			}
		}
		t.Fatalf("merged cell row not found")
		return 0
	}
	yTop := rowY()

	e.Engine.SetCellVAlign(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 0, Col1: 0}, "middle")
	e.sync()
	tt.Frame()
	yMiddle := rowY()

	e.Engine.SetCellVAlign(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 0, Col1: 0}, "bottom")
	e.sync()
	tt.Frame()
	yBottom := rowY()

	if !(yTop < yMiddle && yMiddle < yBottom) {
		t.Fatalf("expected yTop < yMiddle < yBottom, got %v, %v, %v", yTop, yMiddle, yBottom)
	}

	md := ExportMarkdown(e.Doc)
	if !strings.Contains(md, `valign="bottom"`) || !strings.Contains(md, `vertical-align:bottom`) {
		t.Fatalf("expected valign and vertical-align in export:\n%s", md)
	}
	reimported := ImportMarkdown(md)
	if got := reimported.Blocks[0].Children[0].Children[0].VAlign; got != "bottom" {
		t.Fatalf("reimported VAlign = %q, want bottom", got)
	}
}

// TestMergedCellToolbarAllowsDirectUnmerge verifies that placing the caret
// inside a single merged cell surfaces the unmerge button and splits it on click.
func TestMergedCellToolbarAllowsDirectUnmerge(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n| 1 | 2 |")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]
	e.Engine.MergeCells(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 1, Col1: 0})
	e.sync()
	e.invalidate()
	tt.Frame()

	if tbl.Children[0].Children[0].RowSpan != 2 {
		t.Fatalf("expected merged cell rowspan=2, got %d", tbl.Children[0].Children[0].RowSpan)
	}
	if err := tt.Click("取消合并单元格"); err != nil {
		t.Fatalf("click unmerge button: %v (focused=%v anchor=%d caret=%d)", err, e.focused, e.Anchor, e.Caret)
	}
	tt.Frame()
	if tbl.Children[0].Children[0].RowSpan != 0 {
		t.Fatalf("expected cell to be unmerged after clicking button, got rowspan=%d", tbl.Children[0].Children[0].RowSpan)
	}
}

// TestBatchCellSelectionWrapFormatsOnlySelectedRectangle verifies that bolding
// a rectangular multi-cell selection via Wrap formats only the selected cells.
func TestBatchCellSelectionWrapFormatsOnlySelectedRectangle(t *testing.T) {
	e, tt := newTester("| A | B | C |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n| 4 | 5 | 6 |")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]
	l0, _ := e.Engine.LeafByID(tbl.Children[1].Children[2].ID)
	l1, _ := e.Engine.LeafByID(tbl.Children[2].Children[2].ID)
	e.SetSelection(l0.Start, l1.End)
	tt.Frame()

	e.Wrap("**")
	tt.Frame()

	if !tbl.Children[1].Children[2].Runs[0].Style.Bold || !tbl.Children[2].Children[2].Runs[0].Style.Bold {
		t.Fatalf("selected column 2 cells should be bold")
	}
	if tbl.Children[2].Children[0].Runs[0].Style.Bold || tbl.Children[2].Children[1].Runs[0].Style.Bold {
		t.Fatalf("unselected columns 0..1 must not be bolded")
	}
}

func TestSelectedTableLineAcceptsFormattingShortcuts(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n| 1 | 2 |\n| 3 | 4 |")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]

	// Select column 1 and press Cmd+B then Cmd+I: formatting applies to column 1
	// across all rows while keeping the column selection active.
	e.SelectTableLine(tbl.ID, false, 1)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if !e.tableSel.ok {
		t.Fatalf("expected table column selection preserved after Cmd+B")
	}
	for r := 0; r < 3; r++ {
		if !tbl.Children[r].Children[1].Runs[0].Style.Bold {
			t.Fatalf("row %d col 1 should be bold", r)
		}
	}
	if tbl.Children[1].Children[0].Runs[0].Style.Bold {
		t.Fatalf("col 0 body cell must not be bolded")
	}

	tt.Key(ui.Cmd, ui.KeyI)
	tt.Frame()
	for r := 0; r < 3; r++ {
		if !tbl.Children[r].Children[1].Runs[0].Style.Italic {
			t.Fatalf("row %d col 1 should be italic", r)
		}
	}
}

func TestTableAlignDropdownSurvivesEditorInvalidation(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n| 1 | 2 |")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]
	e.SelectTableLine(tbl.ID, false, 0)
	tt.Frame()

	if err := tt.Click("水平对齐"); err != nil {
		t.Fatalf("open align menu: %v", err)
	}
	tt.Frame()
	if !e.cellAlignOpen || !tt.HasText("居中对齐") {
		t.Fatalf("expected align menu open")
	}

	// Simulate pointer hover / scroll invalidating the editor while menu is open.
	e.invalidate()
	tt.Frame()
	if !e.cellAlignOpen || !tt.HasText("居中对齐") {
		t.Fatalf("align menu closed unexpectedly after editor invalidation")
	}

	if err := tt.Click("居中对齐"); err != nil {
		t.Fatalf("click center align: %v", err)
	}
	tt.Frame()
	if got := tbl.Children[0].Children[0].Align; got != "center" {
		t.Fatalf("cell(0,0) Align = %q, want center", got)
	}
}

func TestMergedCellToolbarHidesWhileCompetingPopupOpen(t *testing.T) {
	e, tt := newTester("| A | B |\n| --- | --- |\n| 1 | 2 |")
	focus(e, tt)
	tbl := e.Doc.Blocks[0]
	e.Engine.MergeCells(tbl.ID, document.CellRange{Row0: 0, Col0: 0, Row1: 1, Col1: 0})
	e.sync()
	e.invalidate()
	tt.Frame()

	if e.tableToolbarState().mode != tableToolbarMergedCaret {
		t.Fatalf("expected merged cell toolbar active")
	}
	tt.Type("1+2=")
	tt.Frame()
	if !e.calc.open {
		t.Fatalf("expected inline calc popup open")
	}
	if e.tableToolbarState().mode != tableToolbarNone {
		t.Fatalf("merged cell toolbar should hide while inline calc popup is open")
	}
}

func TestWideTablePreservesAutoExpandedWidthAfterColumnResizeAndResets(t *testing.T) {
	md := "| Col One Long Header | Col Two Long Header | Col Three Long Header | Col Four Long Header | Col Five Long Header |\n" +
		"| --- | --- | --- | --- | --- |\n" +
		"| long content column one | long content column two | long content column three | long content column four | long content column five |"
	e := New(md)
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme()})
	}, 1400, 700)
	tt.Frame()
	focus(e, tt)

	tbl := e.Doc.Blocks[0]
	decBefore, ok := e.tableDecoration(tbl.ID)
	if !ok {
		t.Fatal("missing table decoration")
	}
	if decBefore.rect.W <= 820 {
		t.Fatalf("expected 5-column table to expand past 820px body width, got %v", decBefore.rect.W)
	}
	if len(e.resizers) < 1 {
		t.Fatalf("expected table column resizers, got %d", len(e.resizers))
	}

	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	handle := e.resizers[0]
	tt.Press(ui.Point{X: bounds.X + handle.x, Y: bounds.Y + handle.y + 12}, 0)
	tt.MoveTo(ui.Point{X: bounds.X + handle.x + 24, Y: bounds.Y + handle.y + 12})
	tt.Release(ui.Point{X: bounds.X + handle.x + 24, Y: bounds.Y + handle.y + 12})
	tt.Frame()

	if len(tbl.Widths) != 5 {
		t.Fatalf("expected 5 custom widths after resize, got %v", tbl.Widths)
	}
	decAfter, ok := e.tableDecoration(tbl.ID)
	if !ok {
		t.Fatal("missing table decoration after resize")
	}
	if abs32(decAfter.rect.W-decBefore.rect.W) > 1 {
		t.Fatalf("resized 5-column table width collapsed/changed: before=%v after=%v", decBefore.rect.W, decAfter.rect.W)
	}

	// Select a column line and verify the "恢复自动列宽" toolbar button clears custom widths.
	e.SelectTableLine(tbl.ID, false, 0)
	e.invalidate()
	tt.Frame()
	if err := tt.Click("恢复自动列宽"); err != nil {
		t.Fatalf("click reset auto column widths: %v", err)
	}
	tt.Frame()
	if len(tbl.Widths) != 0 {
		t.Fatalf("expected tbl.Widths cleared after reset, got %v", tbl.Widths)
	}
	if exported := ExportMarkdown(e.Doc); strings.Contains(exported, "<colgroup>") {
		t.Fatalf("expected clean Markdown pipe table after reset, got:\n%s", exported)
	}

	// Button should disappear when table has no custom widths.
	e.SelectTableLine(tbl.ID, false, 0)
	e.invalidate()
	tt.Frame()
	if _, ok := tt.Find("恢复自动列宽"); ok {
		t.Fatal("reset auto column widths button should hide when widths are already auto")
	}

	// A 3-column table with custom Widths summing > 820 must still fit standard 820px body width.
	e3 := New("| A | B | C |\n| --- | --- | --- |\n| 1 | 2 | 3 |")
	e3.Engine.SetWidths(e3.Doc.Blocks[0].ID, []float32{400, 400, 400})
	tt3 := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e3, Options{Width: w, Theme: c.Theme()})
	}, 1400, 700)
	tt3.Frame()
	dec3, ok := e3.tableDecoration(e3.Doc.Blocks[0].ID)
	if !ok {
		t.Fatal("missing 3-col table decoration")
	}
	if abs32(dec3.rect.W-820) > 1 {
		t.Fatalf("3-column resized table width = %v, want 820", dec3.rect.W)
	}
}
