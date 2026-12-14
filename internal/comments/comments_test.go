package comments

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
)

func TestAnchorUTF16EmojiAndBoundaryShift(t *testing.T) {
	doc := document.New()
	// "😀 hello world" -> "😀" is 2 UTF-16 units, space at 2, "hello" is [3, 8).
	doc.Blocks[0].Runs = []document.Run{{Text: "😀 hello world"}}
	a, err := BuildAnchor(doc.Blocks[0], 3, 8)
	if err != nil {
		t.Fatalf("BuildAnchor failed: %v", err)
	}
	if a.Quote != "hello" {
		t.Fatalf("expected quote 'hello', got %q", a.Quote)
	}

	// Insert right at Start (offset 3): excluded from quote, shifts [3, 8) -> [7, 12).
	a1 := ShiftAnchorOnLeafEdit(a, "😀 hello world", "😀 big hello world")
	if a1.Status != AnchorAttached || a1.Start != 7 || a1.End != 12 || a1.Quote != "hello" {
		t.Fatalf("insertion at Start shifted wrong: %+v", a1)
	}

	// Insert right at End (offset 12): excluded from quote, stays [7, 12).
	a2 := ShiftAnchorOnLeafEdit(a1, "😀 big hello world", "😀 big hello! world")
	if a2.Status != AnchorAttached || a2.Start != 7 || a2.End != 12 || a2.Quote != "hello" {
		t.Fatalf("insertion at End shifted wrong: %+v", a2)
	}

	// Delete entire quoted span -> AnchorDeleted.
	a3 := ShiftAnchorOnLeafEdit(a2, "😀 big hello! world", "😀 big ! world")
	if a3.Status != AnchorDeleted {
		t.Fatalf("expected AnchorDeleted, got %+v", a3)
	}
}

func TestSessionTxUndoPreservesRepliesAndResolve(t *testing.T) {
	doc := document.New()
	doc.Blocks[0].Runs = []document.Run{{Text: "alpha beta gamma"}}
	eng := document.NewEngine(doc)
	sess := NewSession("Notes.md", nil)
	unsub := eng.SubscribeTx(sess.ApplyTx)
	defer unsub()

	anchor, err := BuildAnchor(eng.Doc.Blocks[0], 6, 10)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0).UTC()
	th := sess.CreateDraft(anchor, "alice", "check beta", false, now)

	// Delete "beta " via structural Edit -> anchor becomes AnchorDeleted.
	eng.Edit(func() {
		eng.Doc.Blocks[0].Runs = []document.Run{{Text: "alpha gamma"}}
	})
	if sess.Threads[0].Anchor.Status != AnchorDeleted {
		t.Fatalf("expected AnchorDeleted after edit, got %+v", sess.Threads[0].Anchor)
	}

	// User adds a reply and resolves while text is deleted.
	sess.Threads[0].Replies = append(sess.Threads[0].Replies, Reply{
		ID: NewID(), Author: "bob", Body: "done", CreatedAt: now, UpdatedAt: now,
	})
	sess.Threads[0].Status = StatusResolved

	// Undo the document edit -> anchor position restores, replies & resolved stay!
	eng.Undo()
	if sess.Threads[0].Anchor.Status != AnchorAttached || sess.Threads[0].Anchor.Start != 6 || sess.Threads[0].Anchor.End != 10 {
		t.Fatalf("expected anchor restored on Undo, got %+v", sess.Threads[0].Anchor)
	}
	if sess.Threads[0].Status != StatusResolved || len(sess.Threads[0].Replies) != 2 {
		t.Fatalf("Undo should not revert thread status/replies: status=%s replies=%d", sess.Threads[0].Status, len(sess.Threads[0].Replies))
	}

	// Redo -> AnchorDeleted again, still resolved with 2 replies.
	eng.Redo()
	if sess.Threads[0].Anchor.Status != AnchorDeleted || sess.Threads[0].Status != StatusResolved {
		t.Fatalf("expected AnchorDeleted on Redo, got %+v", sess.Threads[0])
	}
	_ = th
}

func TestSessionDirtySaveIsolation(t *testing.T) {
	doc := document.New()
	doc.Blocks[0].Runs = []document.Run{{Text: "saved line"}}
	eng := document.NewEngine(doc)
	sess := NewSession("Doc.md", nil)
	sess.BaseDocumentDigest = DocumentDigest([]byte("saved line"))
	unsub := eng.SubscribeTx(sess.ApplyTx)
	defer unsub()

	now := time.Unix(1700000000, 0).UTC()
	a1, _ := BuildAnchor(eng.Doc.Blocks[0], 0, 5)
	sess.CreateDraft(a1, "alice", "first", false, now)

	// Capture V1 save snapshot on V1 doc, then edit to V2 and create a V2 pending draft.
	v1Snap := sess.CaptureSaveSnapshot(doc, DocumentDigest([]byte("saved line")))

	eng.Edit(func() {
		eng.Doc.Blocks[0].Runs = []document.Run{{Text: "prefix saved line and extra"}}
	})
	a2, _ := BuildAnchor(eng.Doc.Blocks[0], 22, 27)
	sess.CreateDraft(a2, "alice", "pending on V2", true, now)

	if v1Snap.SavedAnchors[sess.Threads[0].ID].Start != 0 || len(v1Snap.PromotedIDs) != 0 {
		t.Fatalf("V1 snapshot leaked V2 state: %+v", v1Snap)
	}

	sess.AcknowledgeSave(v1Snap, 2)
	if !sess.HasPending() || !sess.Threads[1].Pending || sess.Threads[0].Anchor.Start != 7 {
		t.Fatalf("AcknowledgeSave(V1) clobbered V2 state: pending=%v t1Pending=%v t0Start=%d",
			sess.HasPending(), sess.Threads[1].Pending, sess.Threads[0].Anchor.Start)
	}
}

func TestFindTextAnchorAndAmbiguity(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{
		document.NewBlock("paragraph", "repeat target here"),
		document.NewBlock("paragraph", "and repeat target there"),
	}

	_, cands, err := FindTextAnchor(doc, TextAnchorQuery{Quote: "target"})
	if !errors.Is(err, ErrAmbiguousAnchor) || len(cands) != 2 {
		t.Fatalf("expected ErrAmbiguousAnchor with 2 candidates, got err=%v len=%d", err, len(cands))
	}

	a, _, err := FindTextAnchor(doc, TextAnchorQuery{Quote: "target", Line: 2})
	if err != nil {
		t.Fatalf("expected line-disambiguated match, got %v", err)
	}
	if a.BlockID != doc.Blocks[1].ID || a.Start != 11 || a.End != 17 {
		t.Fatalf("unexpected anchor: %+v", a)
	}

	rebound := RebindAnchor(doc, CommentAnchor{BlockID: "stale", Quote: "target"})
	if rebound.Status != AnchorAmbiguous {
		t.Fatalf("expected AnchorAmbiguous, got %+v", rebound)
	}
}

func TestStoreLockingCorruptBackupRenameCopyAndBatch(t *testing.T) {
	root := t.TempDir()
	now := time.Unix(1700000000, 0).UTC()

	dc, err := Update(root, "Notes/Alpha.md", 0, func(dc *DocumentComments) error {
		dc.Threads = append(dc.Threads,
			Thread{
				ID:        "t1",
				Status:    StatusOpen,
				Anchor:    CommentAnchor{BlockID: "b1", Start: 0, End: 3, Quote: "foo", Status: AnchorAttached},
				Replies:   []Reply{{ID: "r1", Author: "alice", Body: "hi", CreatedAt: now, UpdatedAt: now}},
				CreatedAt: now,
				UpdatedAt: now,
			},
			Thread{
				ID:        "t2",
				Status:    StatusOpen,
				Anchor:    CommentAnchor{BlockID: "b2", Start: 0, End: 3, Quote: "bar", Status: AnchorAttached},
				Replies:   []Reply{{ID: "r2", Author: "bob", Body: "yo", CreatedAt: now.Add(time.Minute), UpdatedAt: now.Add(time.Minute)}},
				CreatedAt: now.Add(time.Minute),
				UpdatedAt: now.Add(time.Minute),
			},
		)
		return nil
	})
	if err != nil || dc.CommentsRevision != 1 {
		t.Fatalf("Update failed: dc=%+v err=%v", dc, err)
	}

	_, err = Update(root, "Notes/Alpha.md", 99, func(dc *DocumentComments) error { return nil })
	if !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected ErrRevisionConflict, got %v", err)
	}

	res, _, err := BatchResolve(root, "Notes/Alpha.md", []string{"t1", "t1", "missing"}, false, "alice", now, nil)
	if err != nil || len(res) != 2 || !res[0].OK || !res[0].Changed || res[1].OK {
		t.Fatalf("unexpected BatchResolve result: %+v err=%v", res, err)
	}

	items, total, err := ListSpace(root, ListOptions{Status: StatusOpen})
	if err != nil || total != 1 || len(items) != 1 || items[0].ThreadID != "t2" {
		t.Fatalf("unexpected ListSpace: items=%+v total=%d err=%v", items, total, err)
	}

	if err := CopyDoc(root, "Notes/Alpha.md", root, "Notes/Copy.md"); err != nil {
		t.Fatalf("CopyDoc failed: %v", err)
	}
	copied, err := Load(root, "Notes/Copy.md")
	if err != nil || len(copied.Threads) != 2 || copied.Threads[0].ID == "t1" {
		t.Fatalf("unexpected copied threads: %+v err=%v", copied, err)
	}

	if err := RenameDoc(root, "Notes/Alpha.md", root, "Notes/Beta.md"); err != nil {
		t.Fatalf("RenameDoc failed: %v", err)
	}
	if err := RenameDoc(root, "Notes/Alpha.md", root, "Notes/Beta.md"); err != nil {
		t.Fatalf("repeated RenameDoc failed: %v", err)
	}
	if _, err := os.Stat(SidecarPath(root, "Notes/Alpha.md")); !os.IsNotExist(err) {
		t.Fatal("expected old sidecar removed after RenameDoc")
	}
	beta, err := Load(root, "Notes/Beta.md")
	if err != nil || beta.RelPath != "Notes/Beta.md" || len(beta.Threads) != 2 {
		t.Fatalf("unexpected beta after rename: %+v err=%v", beta, err)
	}

	if err := MoveDir(root, "Notes", root, "Archive/Notes"); err != nil {
		t.Fatalf("MoveDir failed: %v", err)
	}
	moved, err := Load(root, "Archive/Notes/Beta.md")
	if err != nil || len(moved.Threads) != 2 || moved.RelPath != "Archive/Notes/Beta.md" {
		t.Fatalf("unexpected moved dir sidecar: %+v err=%v", moved, err)
	}

	if err := BackupTrash(root, "Archive/Notes", "item-dir"); err != nil {
		t.Fatalf("BackupTrash failed: %v", err)
	}
	if stillThere, _ := Load(root, "Archive/Notes/Beta.md"); len(stillThere.Threads) != 2 {
		t.Fatalf("expected source sidecar untouched during BackupTrash, got %+v", stillThere)
	}
	if err := DeleteDocOrDir(root, "Archive/Notes"); err != nil {
		t.Fatalf("DeleteDocOrDir failed: %v", err)
	}
	if emptyAfterTrash, _ := Load(root, "Archive/Notes/Beta.md"); len(emptyAfterTrash.Threads) != 0 {
		t.Fatalf("expected empty sidecar after DeleteDocOrDir, got %+v", emptyAfterTrash)
	}
	if err := RestoreTrash(root, "item-dir", "Archive/Notes", "Restored"); err != nil {
		t.Fatalf("RestoreTrash failed: %v", err)
	}
	restored, err := Load(root, "Restored/Beta.md")
	if err != nil || len(restored.Threads) != 2 || restored.RelPath != "Restored/Beta.md" {
		t.Fatalf("unexpected restored dir sidecar: %+v err=%v", restored, err)
	}

	p := SidecarPath(root, "Restored/Beta.md")
	if err := os.WriteFile(p, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "Restored/Beta.md"); !errors.Is(err, ErrCorruptSidecar) {
		t.Fatalf("expected ErrCorruptSidecar, got %v", err)
	}
	if _, err := Load(root, "Restored/Beta.md"); !errors.Is(err, ErrCorruptSidecar) {
		t.Fatalf("expected ErrCorruptSidecar on second load, got %v", err)
	}
	matches, _ := filepath.Glob(p + ".corrupt.*")
	if len(matches) != 1 {
		t.Fatalf("expected 1 deduplicated corrupt backup file, got %v", matches)
	}
}

func TestExactEditRangeOnRepeatedCharsAndIdempotentReplay(t *testing.T) {
	a := CommentAnchor{BlockID: "b1", Start: 1, End: 2, Quote: "a", Status: AnchorAttached}
	shifted := ShiftAnchorOnLeafEditRange(a, 0, 0, 1, "aaaaa")
	if shifted.Start != 2 || shifted.End != 3 {
		t.Fatalf("expected [2,3) on exact start insertion, got [%d,%d)", shifted.Start, shifted.End)
	}

	root := t.TempDir()
	rev0 := uint64(0)
	_, err := UpdateIdempotent(root, "Doc.md", &rev0, "k1", nil, func(dc *DocumentComments) error {
		dc.Threads = append(dc.Threads, Thread{ID: "t-k1", Status: StatusOpen})
		RecordIdempotency(dc, "k1", "t-k1")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	replayed := false
	dc2, err := UpdateIdempotent(root, "Doc.md", &rev0, "k1", func(dc *DocumentComments, existingID string) (bool, error) {
		replayed = existingID == "t-k1"
		return true, nil
	}, func(dc *DocumentComments) error {
		t.Fatal("mutate should not run on idempotent replay")
		return nil
	})
	if err != nil || !replayed || dc2.CommentsRevision != 1 {
		t.Fatalf("unexpected idempotent replay: err=%v replayed=%v rev=%d", err, replayed, dc2.CommentsRevision)
	}
}

func TestLegacyAndInvalidTrashArchiveFormats(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, Dir, "trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}

	legacyPath := filepath.Join(trashDir, "legacy-1.json")
	legacyJSON := `{"schemaVersion":1,"relPath":"Legacy.md","commentsRevision":3,"threads":[{"id":"t-leg","status":"open","anchor":{"blockId":"b1","start":0,"end":3,"quote":"foo","status":"attached"},"replies":[]}]}`
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreTrash(root, "legacy-1", "Legacy.md", "RestoredLegacy.md"); err != nil {
		t.Fatalf("legacy RestoreTrash failed: %v", err)
	}
	dc, err := Load(root, "RestoredLegacy.md")
	if err != nil || len(dc.Threads) != 1 || dc.Threads[0].ID != "t-leg" {
		t.Fatalf("expected legacy thread restored, got dc=%+v err=%v", dc, err)
	}

	unknownPath := filepath.Join(trashDir, "unknown-1.json")
	if err := os.WriteFile(unknownPath, []byte(`{"foo":"bar"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreTrash(root, "unknown-1", "X.md", "X.md"); !errors.Is(err, ErrCorruptSidecar) {
		t.Fatalf("expected ErrCorruptSidecar on unrecognized format, got %v", err)
	}
	if _, err := os.Stat(unknownPath); err != nil {
		t.Fatalf("expected unrecognized archive preserved, got stat err=%v", err)
	}
}

func TestRestoreTrashCheckpointAndRetryMerge(t *testing.T) {
	root := t.TempDir()
	trashDir := filepath.Join(root, Dir, "trash")
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0).UTC()
	arch := trashArchive{
		OrigRel:   "Dir",
		TargetRel: "RestoredDir",
		Items: []DocumentComments{{
			SchemaVersion: SchemaVersion,
			RelPath:       "Dir/A.md",
			Threads: []Thread{{
				ID:        "th-old",
				Status:    StatusOpen,
				Anchor:    CommentAnchor{BlockID: "b1", Start: 0, End: 3, Quote: "old", Status: AnchorAttached},
				CreatedAt: now,
				UpdatedAt: now,
			}},
		}},
	}
	raw, _ := json.MarshalIndent(arch, "", "  ")
	archPath := filepath.Join(trashDir, "retry-1.json")
	if err := os.WriteFile(archPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Update(root, "RestoredDir/A.md", 0, func(dc *DocumentComments) error {
		dc.Threads = append(dc.Threads, Thread{
			ID:        "th-new",
			Status:    StatusOpen,
			Anchor:    CommentAnchor{BlockID: "b2", Start: 0, End: 3, Quote: "new", Status: AnchorAttached},
			CreatedAt: now,
			UpdatedAt: now,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "RestoredDir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RetryPendingTrashRestores(root); err != nil {
		t.Fatalf("RetryPendingTrashRestores failed: %v", err)
	}
	dc, err := Load(root, "RestoredDir/A.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(dc.Threads) != 2 {
		t.Fatalf("expected both new and restored threads preserved, got %+v", dc.Threads)
	}
	if _, err := os.Stat(archPath); !os.IsNotExist(err) {
		t.Fatal("expected archive cleaned up after retry succeeded")
	}
}

func TestUnknownSchemasRemainIntact(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, Dir, "trash")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const future = `{"schemaVersion":99,"relPath":"Note.md","threads":[{"id":"1"}],"futureData":true}`
	p := SidecarPath(root, "Note.md")
	if err := os.WriteFile(p, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(root, "Note.md", 0, func(*DocumentComments) error { t.Fatal("mutated unsupported schema"); return nil }); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("version error: %v", err)
	}
	if raw, err := os.ReadFile(p); err != nil || string(raw) != future {
		t.Fatalf("sidecar changed: %s", raw)
	}
	for _, archive := range []string{future, `{"schemaVersion":99,"items":[]}`, `{"items":[` + future + `]}`} {
		file := filepath.Join(dir, "backup.json")
		if err := os.WriteFile(file, []byte(archive), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RestoreTrash(root, "backup", "Note.md", "Restored.md"); !errors.Is(err, ErrUnsupportedSchema) {
			t.Fatalf("restore error: %v", err)
		}
		if raw, err := os.ReadFile(file); err != nil || string(raw) != archive {
			t.Fatal("archive changed before version check")
		}
	}
}

func TestCrossDeviceCommentTransferPreservesIDs(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	_, err := Update(src, "A.md", 0, func(dc *DocumentComments) error {
		dc.Threads = []Thread{{ID: "thread", Replies: []Reply{{ID: "reply"}}}}
		RecordIdempotencyTyped(dc, "request", "create", "fingerprint", "thread")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := TransferDoc(src, "A.md", dst, "B.md", true)
	if !created || err != nil {
		t.Fatal(created, err)
	}
	for root, rel := range map[string]string{src: "A.md", dst: "B.md"} {
		dc, err := Load(root, rel)
		if err != nil || len(dc.Threads) != 1 || dc.Threads[0].ID != "thread" || dc.Threads[0].Replies[0].ID != "reply" || dc.IdempotencyRecords["request"].ResultID != "thread" {
			t.Fatalf("transfer lost IDs: %+v, %v", dc, err)
		}
	}
}

func TestSplitAndJoinKeepAnchorOnMovedText(t *testing.T) {
	doc := document.New()
	doc.Blocks = []*document.Block{document.NewBlock("paragraph", "One target"), document.NewBlock("paragraph", "target")}
	eng := document.NewEngine(doc)
	sess := NewSession("Note.md", nil)
	defer eng.SubscribeTx(sess.ApplyTx)()
	anchor, err := BuildAnchor(eng.Doc.Blocks[0], 4, 10)
	if err != nil {
		t.Fatal(err)
	}
	sess.CreateDraft(anchor, "me", "note", false, time.Now())
	eng.Anchor, eng.Caret = 4, 4
	eng.Enter(false)
	if got := sess.Threads[0].Anchor; got.Status != AnchorAttached || got.BlockID != eng.Doc.Blocks[1].ID || got.Start != 0 {
		t.Fatalf("split bound to unrelated duplicate: %+v", got)
	}
	// Ordinary paragraphs join by deleting the newline at the caret.
	eng.Replace(eng.Caret-1, eng.Caret, "")
	if len(eng.Doc.Blocks) != 2 || eng.Doc.Blocks[0].Text() != "One target" {
		t.Fatal("join failed")
	}
	if got := sess.Threads[0].Anchor; got.Status != AnchorAttached || got.BlockID != eng.Doc.Blocks[0].ID || got.Start != 4 {
		t.Fatalf("lost joined text: %+v", got)
	}
}
