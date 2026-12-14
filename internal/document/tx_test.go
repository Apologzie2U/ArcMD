package document

import (
	"slices"
	"testing"
)

func TestEngineSubscribeTxLifecycle(t *testing.T) {
	doc := New()
	doc.Blocks[0].Runs = []Run{{Text: "hello world"}}
	e := NewEngine(doc)
	leafID := e.Doc.Blocks[0].ID

	var events []TxEvent
	unsub := e.SubscribeTx(func(ev TxEvent) {
		events = append(events, ev)
	})

	// 1. Single-leaf fast-path commit + undo/redo share HistoryID.
	if !e.replaceText(6, 11, "arcmd") {
		t.Fatal("expected single-leaf replaceText to succeed")
	}
	if len(events) != 1 || events[0].Kind != TxCommit || events[0].HistoryID == 0 || events[0].LeafID != leafID {
		t.Fatalf("unexpected commit event: %+v", events)
	}
	if events[0].BeforeText != "hello world" || events[0].AfterText != "hello arcmd" {
		t.Fatalf("unexpected text diff: %+v", events[0])
	}
	commitHistID := events[0].HistoryID

	e.Undo()
	if len(events) != 2 || events[1].Kind != TxUndo || events[1].HistoryID != commitHistID || events[1].AfterText != "hello world" {
		t.Fatalf("unexpected undo event: %+v", events)
	}
	e.Redo()
	if len(events) != 3 || events[2].Kind != TxRedo || events[2].HistoryID != commitHistID || events[2].AfterText != "hello arcmd" {
		t.Fatalf("unexpected redo event: %+v", events)
	}

	// 2. IME preview -> cancel -> commit.
	ls, ok := e.CaptureLeaf(0, 0)
	if !ok {
		t.Fatal("CaptureLeaf failed")
	}
	if !e.PreviewLeafReplace(0, 0, "ni") {
		t.Fatal("PreviewLeafReplace failed")
	}
	if events[len(events)-1].Kind != TxPreview {
		t.Fatalf("expected TxPreview, got %+v", events[len(events)-1])
	}
	if !e.RestoreLeaf(ls) {
		t.Fatal("RestoreLeaf failed")
	}
	if events[len(events)-1].Kind != TxCancel {
		t.Fatalf("expected TxCancel, got %+v", events[len(events)-1])
	}
	if !e.CommitLeaf(ls, 0, 0, "你好 ") {
		t.Fatal("CommitLeaf failed")
	}
	if events[len(events)-1].Kind != TxCommit || events[len(events)-1].AfterText != "你好 hello arcmd" {
		t.Fatalf("unexpected CommitLeaf event: %+v", events[len(events)-1])
	}

	// 3. Structural Edit -> Undo -> ReplaceDocument.
	e.Edit(func() {
		e.Doc.Blocks = append(e.Doc.Blocks, NewBlock("paragraph", "second"))
	})
	last := events[len(events)-1]
	if last.Kind != TxCommit || last.HistoryID == 0 || last.BeforeDoc == nil || last.AfterDoc == nil {
		t.Fatalf("expected structural TxCommit with snapshots, got %+v", last)
	}
	if len(last.BeforeDoc.Blocks) != 1 || len(last.AfterDoc.Blocks) != 2 {
		t.Fatalf("unexpected block counts in snapshots: %d -> %d", len(last.BeforeDoc.Blocks), len(last.AfterDoc.Blocks))
	}

	e.Undo()
	last = events[len(events)-1]
	if last.Kind != TxUndo || last.BeforeDoc == nil || len(last.AfterDoc.Blocks) != 1 {
		t.Fatalf("expected structural TxUndo, got %+v", last)
	}

	fresh := New()
	fresh.Blocks[0].Runs = []Run{{Text: "reloaded"}}
	e.Restore(Snapshot{Doc: fresh})
	last = events[len(events)-1]
	if last.Kind != TxReplaceDocument || last.AfterDoc == nil || last.AfterDoc.Blocks[0].Text() != "reloaded" {
		t.Fatalf("expected TxReplaceDocument, got %+v", last)
	}

	// 4. Unsubscribe stops further delivery.
	count := len(events)
	unsub()
	e.ReplaceBlockRuns(e.Doc.Blocks[0].ID, slices.Clone([]Run{{Text: "changed"}}), 0, 0, Style{}, false)
	if len(events) != count {
		t.Fatalf("expected no events after unsubscribe, got %d -> %d", count, len(events))
	}
}
