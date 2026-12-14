package editor

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMoveLineShortcutRichTextAndUndo(t *testing.T) {
	e, tt := newTester("alpha\n\nbeta\n\ngamma")
	focus(e, tt)

	// Place caret inside "beta" at offset 2.
	b1 := e.Engine.LeafAtIndex(1)
	e.SetSelection(b1.Start+2, b1.Start+2)
	tt.Frame()

	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if got := []string{e.Doc.Blocks[0].Text(), e.Doc.Blocks[1].Text(), e.Doc.Blocks[2].Text()}; !slices.Equal(got, []string{"beta", "alpha", "gamma"}) {
		t.Fatalf("after Alt+Up = %q, want [beta alpha gamma]", got)
	}
	if leaf := e.Engine.LeafAt(e.Caret); leaf.Block.Text() != "beta" || e.Caret-leaf.Start != 2 {
		t.Fatalf("caret after Alt+Up = %q+%d, want beta+2", leaf.Block.Text(), e.Caret-leaf.Start)
	}

	// Pressing Alt+Up again at top boundary is a no-op and does NOT move caret.
	caretAtTop := e.Caret
	verAtTop := e.Version()
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if e.Caret != caretAtTop || e.Version() != verAtTop {
		t.Fatalf("top boundary Alt+Up moved caret or version: caret %d->%d ver %d->%d", caretAtTop, e.Caret, verAtTop, e.Version())
	}

	// Move down twice, then undo with Cmd+Z.
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if got := []string{e.Doc.Blocks[0].Text(), e.Doc.Blocks[1].Text(), e.Doc.Blocks[2].Text()}; !slices.Equal(got, []string{"alpha", "gamma", "beta"}) {
		t.Fatalf("after 2x Alt+Down = %q, want [alpha gamma beta]", got)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := []string{e.Doc.Blocks[0].Text(), e.Doc.Blocks[1].Text(), e.Doc.Blocks[2].Text()}; !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("after Cmd+Z = %q, want [alpha beta gamma]", got)
	}
}

func TestMoveLineShortcutCodeMathTableAndBlockSelection(t *testing.T) {
	// 1. Multi-line code block moves lines inside the block.
	e, tt := newTester("before\n\n```go\nfirst\nsecond\nthird\n```\n\nafter")
	focus(e, tt)
	codeLeaf := e.Engine.LeafAtIndex(1)
	if codeLeaf.Block.Kind != "code" {
		t.Fatalf("leaf 1 kind = %q, want code", codeLeaf.Block.Kind)
	}
	e.SetSelection(codeLeaf.Start+len("first\n")+3, codeLeaf.Start+len("first\n")+3)
	tt.Frame()

	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if got := codeLeaf.Block.Text(); got != "second\nfirst\nthird" {
		t.Fatalf("code text after Alt+Up = %q, want %q", got, "second\nfirst\nthird")
	}
	if e.Caret != codeLeaf.Start+3 {
		t.Fatalf("caret after code Alt+Up = %d, want %d", e.Caret, codeLeaf.Start+3)
	}

	// 2. Display math: collapsed preview moves whole block; expanded source moves lines inside math.
	em, tm := newTester("intro\n\n$$\na = 1\nb = 2\n$$\n\noutro")
	focus(em, tm)
	mathLeaf := em.Engine.LeafAtIndex(1)
	if mathLeaf.Block.Kind != "math" {
		t.Fatalf("leaf 1 kind = %q, want math", mathLeaf.Block.Kind)
	}
	// Collapsed preview selected (single-click state): Alt+Up moves the whole math card above "intro".
	em.sourcePreview = sourcePreview{id: mathLeaf.Block.ID, selected: true}
	em.SetSelection(mathLeaf.End, mathLeaf.End)
	tm.Frame()
	tm.Key(ui.Alt, ui.KeyUp)
	tm.Frame()
	if em.Doc.Blocks[0].ID != mathLeaf.Block.ID || em.sourcePreview.id != mathLeaf.Block.ID {
		t.Fatalf("collapsed math did not move as whole card or lost preview selection: blocks[0]=%q preview=%+v", em.Doc.Blocks[0].Kind, em.sourcePreview)
	}
	// Expanded source: Alt+Down on line 1 swaps lines inside the math formula.
	em.sourcePreview = sourcePreview{}
	mlNow, _ := em.Engine.LeafByID(mathLeaf.Block.ID)
	em.SetSelection(mlNow.Start+1, mlNow.Start+1)
	tm.Frame()
	tm.Key(ui.Alt, ui.KeyDown)
	tm.Frame()
	if got := mlNow.Block.Text(); got != "b = 2\na = 1" {
		t.Fatalf("expanded math text after Alt+Down = %q, want %q", got, "b = 2\na = 1")
	}

	// 3. Table rows move without displacing the header row.
	et, ttTbl := newTester("| H1 | H2 |\n| --- | --- |\n| A1 | A2 |\n| B1 | B2 |")
	focus(et, ttTbl)
	tbl := et.Doc.Blocks[0]
	b1Leaf, _ := et.Engine.LeafByID(tbl.Children[2].Children[0].ID)
	et.SetSelection(b1Leaf.Start+1, b1Leaf.Start+1)
	ttTbl.Frame()
	ttTbl.Key(ui.Alt, ui.KeyUp)
	ttTbl.Frame()
	if tbl.Children[1].Children[0].Text() != "B1" || tbl.Children[2].Children[0].Text() != "A1" {
		t.Fatalf("table rows after Alt+Up: r1=%q r2=%q", tbl.Children[1].Children[0].Text(), tbl.Children[2].Children[0].Text())
	}
	// Another Alt+Up does not displace header row 0.
	ttTbl.Key(ui.Alt, ui.KeyUp)
	ttTbl.Frame()
	if tbl.Children[0].Children[0].Text() != "H1" {
		t.Fatalf("header row displaced: %q", tbl.Children[0].Children[0].Text())
	}

	// 4. Block-selection mode also honors Alt+Up / Alt+Down.
	eb, tb := newTester("one\n\ntwo\n\nthree")
	focus(eb, tb)
	eb.SelectBlocks(eb.Doc.Blocks[1].ID, eb.Doc.Blocks[2].ID)
	tb.Frame()
	tb.Key(ui.Alt, ui.KeyUp)
	tb.Frame()
	if got := []string{eb.Doc.Blocks[0].Text(), eb.Doc.Blocks[1].Text(), eb.Doc.Blocks[2].Text()}; !slices.Equal(got, []string{"two", "three", "one"}) {
		t.Fatalf("block selection Alt+Up = %q, want [two three one]", got)
	}
}

func TestMoveLineShortcutReadOnlyAndRebinding(t *testing.T) {
	e := New("first\n\nsecond")
	custom := map[string]Combo{
		"move-line-up":   {Mods: ui.Ctrl | ui.Shift, Key: ui.KeyUp},
		"move-line-down": {Mods: ui.Ctrl | ui.Shift, Key: ui.KeyDown},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: c.Size().Get().Width, Theme: c.Theme(), Bindings: custom})
	}, 900, 650)
	tt.Frame()
	focus(e, tt)

	// Rebound: default Alt+Up no longer moves "second", custom Ctrl+Shift+Up does.
	l1 := e.Engine.LeafAtIndex(1)
	e.SetSelection(l1.Start, l1.Start)
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if e.Doc.Blocks[0].Text() != "first" {
		t.Fatalf("old Alt+Up still fired after rebinding: blocks[0]=%q", e.Doc.Blocks[0].Text())
	}
	// Reset caret to "second" (unbound Alt+Up fell back to normal Up navigation on macOS).
	e.SetSelection(l1.Start, l1.Start)
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyUp)
	tt.Frame()
	if e.Doc.Blocks[0].Text() != "second" {
		t.Fatalf("rebound Ctrl+Shift+Up did not move block: blocks[0]=%q", e.Doc.Blocks[0].Text())
	}

	// ReadOnly refuses MoveLines and records refusedAt notice.
	e.SetReadOnly(true)
	e.refused = false
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyDown)
	tt.Frame()
	if e.Doc.Blocks[0].Text() != "second" || e.refusedAt.IsZero() {
		t.Fatalf("ReadOnly did not refuse move-line-down: blocks[0]=%q refusedAt=%v", e.Doc.Blocks[0].Text(), e.refusedAt)
	}

	// Verify DefaultBindings and labels.
	defs := DefaultBindings()
	if defs["move-line-up"] != (Combo{ui.Alt, ui.KeyUp}) || defs["move-line-down"] != (Combo{ui.Alt, ui.KeyDown}) {
		t.Fatalf("unexpected move-line defaults: %+v %+v", defs["move-line-up"], defs["move-line-down"])
	}
	if got := defs["move-line-up"].label(true); got != "⌥↑" {
		t.Fatalf("darwin label = %q, want ⌥↑", got)
	}
	if got := defs["move-line-down"].label(false); got != "Alt+Down" {
		t.Fatalf("non-darwin label = %q, want Alt+Down", got)
	}
}

func TestMoveLineShortcutTargetsSelectedTableRow(t *testing.T) {
	e, tt := newTester("intro\n\n| H | V |\n| --- | --- |\n| A | 1 |\n| B | 2 |\n| C | 3 |\n\ntail")
	focus(e, tt)
	tbl := e.Doc.Blocks[1]
	e.SetSelection(0, 0)
	e.SelectTableLine(tbl.ID, true, 1)
	tt.Frame()
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if e.Doc.Blocks[1] != tbl || tbl.Children[2].Children[0].Text() != "A" {
		t.Fatal("moving a selected table row acted on the previous caret instead")
	}
	if !e.tableSel.ok || e.tableSel.index != 2 {
		t.Fatalf("row selection did not follow the move: %+v", e.tableSel)
	}
	tt.Key(ui.Alt, ui.KeyDown)
	tt.Frame()
	if tbl.Children[3].Children[0].Text() != "A" || e.tableSel.index != 3 {
		t.Fatal("second shortcut did not move the same row")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if e.Doc.Blocks[1].Children[2].Children[0].Text() != "A" {
		t.Fatal("undo should reverse one row move")
	}
}

func TestMoveLineShortcutProtectsTableHeaderAndColumnSelection(t *testing.T) {
	e, tt := newTester("intro\n\n| H | V |\n| --- | --- |\n| A | 1 |\n| B | 2 |\n\ntail")
	focus(e, tt)
	for _, rows := range []bool{true, false} {
		e.SetSelection(0, 0)
		e.SelectTableLine(e.Doc.Blocks[1].ID, rows, 0)
		tt.Frame()
		version, sel := e.Version(), e.tableSel
		tt.Key(ui.Alt, ui.KeyDown)
		tt.Frame()
		if e.Version() != version || e.tableSel != sel {
			t.Fatalf("moving a header or column should be a no-op: rows=%v", rows)
		}
	}
}

func TestMoveLinesBlockSelectionBoundaryReturnsFalse(t *testing.T) {
	e, tt := newTester("first\n\nsecond")
	focus(e, tt)
	firstID := e.Doc.Blocks[0].ID
	e.SelectBlocks(firstID, firstID)
	tt.Frame()
	e.reveal = false
	if e.MoveLines(-1) {
		t.Fatal("MoveLines(-1) at top boundary should return false")
	}
	if e.reveal {
		t.Fatal("MoveLines(-1) at top boundary should not trigger reveal")
	}

	lastID := e.Doc.Blocks[len(e.Doc.Blocks)-1].ID
	e.SelectBlocks(lastID, lastID)
	tt.Frame()
	e.reveal = false
	if e.MoveLines(1) {
		t.Fatal("MoveLines(1) at bottom boundary should return false")
	}
	if e.reveal {
		t.Fatal("MoveLines(1) at bottom boundary should not trigger reveal")
	}
}
