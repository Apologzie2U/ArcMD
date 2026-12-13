package editor

import (
	"slices"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
)

func dragBlockTexts(e *Editor) []string {
	out := make([]string, len(e.Doc.Blocks))
	for i, b := range e.Doc.Blocks {
		out[i] = b.Text()
	}
	return out
}

func dragHandleToY(t *testing.T, e *Editor, handleIdx int, targetY float32, checkWhileDragging func()) {
	t.Helper()
	h := *e.indexedHandle(handleIdx)
	x := h.rect.X + h.rect.W/2
	startY := h.rect.Y + h.rect.H/2
	if !e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: x, Y: startY, Button: 0}) {
		t.Fatalf("PointerDown on handle %d did not start drag", handleIdx)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: x, Y: targetY})
	if checkWhileDragging != nil {
		checkWhileDragging()
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: x, Y: targetY, Button: 0})
}

func TestMultiBlockDragDownMatchesSlotAndReachesEnd(t *testing.T) {
	t.Run("down-by-one-block", func(t *testing.T) {
		e, tt := newTester("Alpha\n\nBeta\n\nGamma\n\nDelta\n")
		focus(e, tt)
		tt.Frame()

		e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID)
		tt.Frame()

		gammaH := *e.indexedHandle(2)
		var slotY float32
		dragHandleToY(t, e, 0, gammaH.top+6, func() {
			plan := e.currentDragPlan()
			if !plan.active {
				t.Fatal("expected active dragPlan while dragging down")
			}
			slotY = plan.slotY
			wantSlotY := e.blockBottom(2) - plan.slotH
			if slotY != wantSlotY {
				t.Fatalf("slotY = %v, want %v (below Gamma)", slotY, wantSlotY)
			}
		})
		tt.Frame()

		want := []string{"Gamma", "Alpha", "Beta", "Delta"}
		if got := dragBlockTexts(e); !slices.Equal(got, want) {
			t.Fatalf("after dragging [Alpha,Beta] past Gamma: got %q, want %q", got, want)
		}
	})

	t.Run("down-to-last-block-and-beyond", func(t *testing.T) {
		for _, extraY := range []float32{6, 120} {
			e, tt := newTester("Alpha\n\nBeta\n\nGamma\n\nDelta\n")
			focus(e, tt)
			tt.Frame()

			e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID)
			tt.Frame()

			deltaH := *e.indexedHandle(3)
			dragHandleToY(t, e, 0, deltaH.top+extraY, func() {
				plan := e.currentDragPlan()
				if !plan.active {
					t.Fatal("expected active dragPlan while dragging to bottom")
				}
				wantSlotY := e.blockBottom(3) - plan.slotH
				if plan.slotY != wantSlotY {
					t.Fatalf("slotY = %v, want %v (below Delta)", plan.slotY, wantSlotY)
				}
			})
			tt.Frame()

			want := []string{"Gamma", "Delta", "Alpha", "Beta"}
			if got := dragBlockTexts(e); !slices.Equal(got, want) {
				t.Fatalf("extraY=%v: after dragging [Alpha,Beta] to end: got %q, want %q", extraY, got, want)
			}
		}
	})

	t.Run("up-to-top", func(t *testing.T) {
		e, tt := newTester("Alpha\n\nBeta\n\nGamma\n\nDelta\n")
		focus(e, tt)
		tt.Frame()

		e.SelectBlocks(e.Doc.Blocks[2].ID, e.Doc.Blocks[3].ID)
		tt.Frame()

		alphaH := *e.indexedHandle(0)
		dragHandleToY(t, e, 2, alphaH.top+2, func() {
			plan := e.currentDragPlan()
			if !plan.active || plan.slotY != alphaH.top {
				t.Fatalf("unexpected upward dragPlan: %+v, want slotY=%v", plan, alphaH.top)
			}
		})
		tt.Frame()

		want := []string{"Gamma", "Delta", "Alpha", "Beta"}
		if got := dragBlockTexts(e); !slices.Equal(got, want) {
			t.Fatalf("after dragging [Gamma,Delta] to top: got %q, want %q", got, want)
		}
	})

	t.Run("drop-inside-selection-is-noop", func(t *testing.T) {
		e, tt := newTester("Alpha\n\nBeta\n\nGamma\n")
		focus(e, tt)
		tt.Frame()

		e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID)
		tt.Frame()

		betaH := *e.indexedHandle(1)
		dragHandleToY(t, e, 0, betaH.top+6, nil)
		tt.Frame()

		want := []string{"Alpha", "Beta", "Gamma"}
		if got := dragBlockTexts(e); !slices.Equal(got, want) {
			t.Fatalf("drop inside selection changed order: got %q, want %q", got, want)
		}
		if e.CanUndo() {
			t.Fatal("drop inside selection should not create an undo entry")
		}
	})

	t.Run("down-past-folded-section", func(t *testing.T) {
		e, tt := newTester("Alpha\n\nBeta\n\n# Folded\n\nHidden\n\n# Next\n")
		focus(e, tt)
		e.Engine.ToggleFold(e.Doc.Blocks[2].ID)
		tt.Frame()

		if len(e.handles) != 4 {
			t.Fatalf("expected 4 visible handles with folded child, got %d", len(e.handles))
		}
		e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID)
		tt.Frame()

		foldedH := *e.indexedHandle(2)
		dragHandleToY(t, e, 0, foldedH.top+6, nil)
		tt.Frame()

		want := []string{"Folded", "Hidden", "Alpha", "Beta", "Next"}
		if got := dragBlockTexts(e); !slices.Equal(got, want) {
			t.Fatalf("after dragging [Alpha,Beta] past folded section: got %q, want %q", got, want)
		}
	})

	t.Run("single-block-down-to-end-unchanged", func(t *testing.T) {
		e, tt := newTester("Alpha\n\nBeta\n\nGamma\n\nDelta\n")
		focus(e, tt)
		tt.Frame()

		deltaH := *e.indexedHandle(3)
		dragHandleToY(t, e, 0, deltaH.top+6, nil)
		tt.Frame()

		want := []string{"Beta", "Gamma", "Delta", "Alpha"}
		if got := dragBlockTexts(e); !slices.Equal(got, want) {
			t.Fatalf("single-block drag to end: got %q, want %q", got, want)
		}
	})
}

func TestDragOneHandleKeepsFoldedSectionsTogether(t *testing.T) {
	for _, tc := range []struct {
		name, md       string
		fold, from, to int
		want           []string
	}{
		{"move folded section", "# Folded\n\nHidden\n\n# Next\n\nTail\n", 0, 0, 2, []string{"Next", "Tail", "Folded", "Hidden"}},
		{"move past folded section", "Alpha\n\n# Folded\n\nHidden\n\n# Next\n", 1, 0, 1, []string{"Folded", "Hidden", "Alpha", "Next"}},
		{"move up after hidden block", "# Folded\n\nHidden\n\n# Next\n\nAlpha\n\nBeta\n", 0, 3, 2, []string{"Folded", "Hidden", "Next", "Beta", "Alpha"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester(tc.md)
			focus(e, tt)
			e.Engine.ToggleFold(e.Doc.Blocks[tc.fold].ID)
			tt.Frame()
			before := dragBlockTexts(e)
			dragHandleToY(t, e, tc.from, e.indexedHandle(tc.to).top+6, nil)
			tt.Frame()
			if got := dragBlockTexts(e); !slices.Equal(got, tc.want) {
				t.Fatalf("after drop: got %q, want %q", got, tc.want)
			}
			e.Undo()
			tt.Frame()
			if got := dragBlockTexts(e); !slices.Equal(got, before) || e.CanUndo() {
				t.Fatalf("after undo: got %q, want %q", got, before)
			}
		})
	}
}
