package editor

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestBlockMovePastTableDoesNotDoubleOffsetCellsAndSyncsBlockSelection(t *testing.T) {
	md := "First paragraph\n\nSecond paragraph\n\n| ColA | ColB |\n| --- | --- |\n| r1a | r1b |\n| r2a | r2b |\n"
	e, tt := newTester(md)
	focus(e, tt)
	tt.Frame()

	firstID := e.Doc.Blocks[0].ID
	secondID := e.Doc.Blocks[1].ID
	tableID := e.Doc.Blocks[2].ID

	// Select the two paragraphs in block-selection mode and move them past the table.
	e.SelectBlocks(firstID, secondID)
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyDown)
	// Advance one animation tick (~16ms) so blocks are mid-slide.
	tt.Advance(16 * time.Millisecond)
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if f, err := os.Create(filepath.Join(dir, "block-move-mid-slide.png")); err == nil {
				_ = png.Encode(f, tt.Image())
				_ = f.Close()
			}
		}
	}

	tableDY := e.ownerVisualDY(tableID)
	if math.Abs(float64(tableDY)) < 5 {
		t.Fatalf("expected table to be sliding mid-animation, got ownerVisualDY=%v", tableDY)
	}
	if e.motion.tableSliding {
		t.Fatal("whole-table shift should not trigger intra-table row sliding")
	}

	// 1. Table border, cell decorations, and cell text rows must share the exact same DY.
	tableDec, ok := e.tableDecoration(tableID)
	if !ok {
		t.Fatal("missing table decoration")
	}
	_, borderDY := e.decorationOffset(tableDec)
	if borderDY != tableDY {
		t.Fatalf("table border DY = %v, want %v", borderDY, tableDY)
	}
	for ri := range e.Doc.Blocks[0].Children {
		if rowDY := e.tableRowVisualDY(tableID, ri); rowDY != 0 {
			t.Fatalf("row %d tableRowVisualDY = %v, want 0 during whole-table shift", ri, rowDY)
		}
	}
	checkedCells := 0
	for i := range e.decorations {
		d := *e.indexedDecoration(i)
		if d.kind == "cell" && d.ownerID == tableID {
			_, cellDY := e.decorationOffset(d)
			if cellDY != borderDY {
				t.Fatalf("cell decoration (row %d, col %d) DY = %v != table border DY = %v", d.rowIdx, d.colIdx, cellDY, borderDY)
			}
			checkedCells++
		}
	}
	if checkedCells == 0 {
		t.Fatal("expected cell decorations for table")
	}
	checkedRows := 0
	for i := range e.rows {
		r := *e.indexedRow(i)
		if r.leaf.Owner == tableID && r.leaf.Block.Kind == "cell" {
			_, textDY := e.visualOffset(r)
			if textDY != borderDY {
				t.Fatalf("cell text row DY = %v != table border DY = %v", textDY, borderDY)
			}
			checkedRows++
		}
	}
	if checkedRows == 0 {
		t.Fatal("expected cell text rows for table")
	}

	// 2. Block selection band must follow the sliding blocks' visual DY.
	selDY := e.ownerVisualDY(firstID)
	if math.Abs(float64(selDY)) < 5 {
		t.Fatalf("expected selected block to be sliding mid-animation, got ownerVisualDY=%v", selDY)
	}
	bounds := ui.Rect{X: 10, Y: 20, W: 800, H: 600}
	selRect, ok := e.blockSelectionRect(bounds)
	if !ok {
		t.Fatal("expected blockSelectionRect to be active")
	}
	firstIdx, lastIdx := e.selectionEnds()
	wantTop := bounds.Y + e.indexedHandle(firstIdx).top - 4 + selDY
	wantHeight := e.contentEnd - e.indexedHandle(firstIdx).top
	if lastIdx+1 < len(e.handles) {
		wantHeight = e.indexedHandle(lastIdx+1).top - e.indexedHandle(firstIdx).top
	}
	if math.Abs(float64(selRect.Y-wantTop)) > 0.01 {
		t.Fatalf("blockSelectionRect.Y = %v, want %v (static top=%v, selDY=%v)", selRect.Y, wantTop, e.indexedHandle(firstIdx).top, selDY)
	}
	if math.Abs(float64(selRect.H-wantHeight)) > 0.01 {
		t.Fatalf("blockSelectionRect.H = %v, want %v", selRect.H, wantHeight)
	}

	// Once animation settles, both table and selection band land at DY == 0.
	tt.Advance(2 * time.Second)
	if dy := e.ownerVisualDY(tableID); dy != 0 {
		t.Fatalf("expected table DY to settle to 0, got %v", dy)
	}
	if dy := e.ownerVisualDY(firstID); dy != 0 {
		t.Fatalf("expected selected block DY to settle to 0, got %v", dy)
	}
	settledRect, ok := e.blockSelectionRect(bounds)
	if !ok {
		t.Fatal("expected blockSelectionRect after settle")
	}
	wantSettledY := bounds.Y + e.indexedHandle(firstIdx).top - 4
	if math.Abs(float64(settledRect.Y-wantSettledY)) > 0.01 {
		t.Fatalf("settled blockSelectionRect.Y = %v, want %v", settledRect.Y, wantSettledY)
	}
}

func TestTableRowSwapStillAnimatesRelativeToTableTop(t *testing.T) {
	md := "| H1 | H2 |\n| --- | --- |\n| r1a | r1b |\n| r2a | r2b |\n"
	e, tt := newTester(md)
	focus(e, tt)
	tt.Frame()

	tableID := e.Doc.Blocks[0].ID
	// Put caret in data row 1 (cell "r1a") and swap it down with data row 2.
	r1CellID := e.Doc.Blocks[0].Children[1].Children[0].ID
	leaf, ok := e.Engine.LeafByID(r1CellID)
	if !ok {
		t.Fatal("missing leaf for row 1 cell")
	}
	e.SetSelection(leaf.Start, leaf.Start)
	tt.Frame()

	tt.Key(ui.Alt, ui.KeyDown)
	tt.Advance(16 * time.Millisecond)

	if dy := e.ownerVisualDY(tableID); dy != 0 {
		t.Fatalf("intra-table row swap should not shift whole table, got ownerVisualDY=%v", dy)
	}
	if !e.motion.tableSliding {
		t.Fatal("expected intra-table row swap to animate table rows")
	}
	r1DY := e.tableRowVisualDY(tableID, 1)
	r2DY := e.tableRowVisualDY(tableID, 2)
	if math.Abs(float64(r1DY)) < 1 || math.Abs(float64(r2DY)) < 1 || r1DY*r2DY >= 0 {
		t.Fatalf("expected opposite non-zero row slide offsets for swapped rows, got row1=%v row2=%v", r1DY, r2DY)
	}
	if hdrDY := e.tableRowVisualDY(tableID, 0); hdrDY != 0 {
		t.Fatalf("header row should remain stationary, got %v", hdrDY)
	}
}

func TestBlockSelectionBandHiddenWhileDraggingSelectedBlocks(t *testing.T) {
	e, tt := newTester("One\n\nTwo\n\nThree\n")
	focus(e, tt)
	tt.Frame()

	e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID)
	tt.Frame()

	bounds := ui.Rect{W: 800, H: 600}
	if _, ok := e.blockSelectionRect(bounds); !ok {
		t.Fatal("expected selection band when not dragging")
	}

	// Simulate active drag of the selected block run.
	e.dragID = e.Doc.Blocks[0].ID
	e.dragStartY = e.indexedHandle(0).top
	e.dragY = e.dragStartY + 24
	e.dragActive = true
	if _, ok := e.blockSelectionRect(bounds); ok {
		t.Fatal("expected static selection band to hide while dragging the selected blocks")
	}
}
