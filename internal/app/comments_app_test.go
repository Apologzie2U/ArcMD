package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestControlDocCommentsEndToEnd(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "评论测试",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Alpha.md", "# Alpha\n\nFirst target sentence.\n\nSecond target sentence.\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(spRoot, "Beta.md", "# Beta\n\nUnique beta phrase.\n"); err != nil {
		t.Fatal(err)
	}

	// 1. Ambiguous quote without line fails without guessing.
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Alpha.md",
		"quote": "target",
		"body":  "ambiguous",
	})

	// 2. Disambiguate with line (1-based leaf index: 1="# Alpha", 2="First target...", 3="Second target...").
	created, _ := mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Alpha.md",
		"quote":          "target",
		"line":           2,
		"body":           "please clarify",
		"author":         "reviewer",
		"idempotencyKey": "req-1",
	})
	thMap, _ := created["thread"].(map[string]any)
	thID, _ := thMap["id"].(string)
	if thID == "" {
		t.Fatalf("expected thread id, got %+v", created)
	}

	// Idempotent replay returns same thread ID.
	replayed, _ := mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Alpha.md",
		"quote":          "target",
		"line":           2,
		"body":           "please clarify",
		"author":         "reviewer",
		"idempotencyKey": "req-1",
	})
	if replayed["thread"].(map[string]any)["id"] != thID {
		t.Fatalf("idempotency key did not deduplicate: %+v", replayed)
	}

	// 3. Create comment on Beta.md, then Space-wide list.
	_, _ = mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Beta.md",
		"quote": "Unique beta",
		"body":  "beta note",
	})

	listed, _ := mustControl(t, cfg, "doc.comments.list", map[string]any{
		"status": "open",
	})
	if int(listed["total"].(float64)) != 2 {
		t.Fatalf("expected 2 open comments across space, got %+v", listed)
	}

	// 4. Reply, edit (verifying Edited flag), resolve, reopen, delete.
	replied, _ := mustControl(t, cfg, "doc.comments.reply", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
		"body":     "updated wording",
	})
	replyID := replied["reply"].(map[string]any)["id"].(string)

	editedRes, _ := mustControl(t, cfg, "doc.comments.edit", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
		"replyId":  replyID,
		"body":     "updated wording v2",
	})
	editedThread := editedRes["thread"].(map[string]any)
	editedReplies := editedThread["replies"].([]any)
	if editedReplies[1].(map[string]any)["edited"] != true {
		t.Fatalf("expected edited=true after doc.comments.edit, got %+v", editedReplies[1])
	}

	resBatch, _ := mustControl(t, cfg, "doc.comments.resolve", map[string]any{
		"path":      "Alpha.md",
		"threadIds": []string{thID, thID, "missing-id"},
	})
	rawRes, _ := json.Marshal(resBatch["results"])
	if !strings.Contains(string(rawRes), `"ok":true`) || !strings.Contains(string(rawRes), `"ok":false`) {
		t.Fatalf("unexpected batch resolve results: %s", string(rawRes))
	}

	// Reopen and read back.
	mustControl(t, cfg, "doc.comments.reopen", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	readRes, _ := mustControl(t, cfg, "doc.comments.read", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	if readRes["thread"].(map[string]any)["status"] != "open" {
		t.Fatalf("expected reopened status open, got %+v", readRes)
	}

	// Delete single reply first, then whole thread.
	mustControl(t, cfg, "doc.comments.delete", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
		"replyId":  replyID,
	})
	afterDelReply, _ := mustControl(t, cfg, "doc.comments.read", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	if len(afterDelReply["thread"].(map[string]any)["replies"].([]any)) != 1 {
		t.Fatalf("expected 1 reply left after single reply delete, got %+v", afterDelReply)
	}

	mustControl(t, cfg, "doc.comments.delete", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
	mustControlErr(t, cfg, "doc.comments.read", map[string]any{
		"path":     "Alpha.md",
		"threadId": thID,
	})
}

func TestCommentsFloatingPopoverAndSidePanelUI(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1320, 840)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Notes.md", "# Notes\n\nParagraph for inline commenting and feedback.\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Notes.md")
	settle(tt)

	// 1. Trigger comment draft when side panel is closed -> opens Plate floating popover.
	leaf := a.doc.ed.Doc.Leaves()[1]
	a.doc.ed.Focus()
	a.doc.ed.SetSelection(leaf.Start, leaf.Start+9)
	tt.Frame()
	if !a.doc.ed.TriggerCommentSelection() {
		t.Fatal("expected TriggerCommentSelection to succeed")
	}
	settle(tt)

	if !a.doc.commentsPopoverOpen || !a.doc.commentsComposing || a.doc.commentsOpen {
		t.Fatalf("expected floating popover composing with side panel closed: pop=%v composing=%v side=%v",
			a.doc.commentsPopoverOpen, a.doc.commentsComposing, a.doc.commentsOpen)
	}
	if !tt.HasText("添加批注") {
		t.Fatal("expected floating draft composer header in UI")
	}

	// Enter draft text and click Send button -> switches popover to created thread.
	a.doc.commentsDraftText = "Popover feedback note"
	a.modelChanged()
	settle(tt)
	if err := tt.Click("发送"); err != nil {
		t.Fatalf("expected Send button clickable in floating popover: %v", err)
	}
	settle(tt)

	if len(a.doc.comments.Threads) != 1 {
		t.Fatalf("expected 1 thread after submit, got %d", len(a.doc.comments.Threads))
	}
	if a.doc.commentsComposing || !a.doc.commentsPopoverOpen || a.doc.commentsPopoverThreadID == "" {
		t.Fatalf("expected popover showing created thread: composing=%v pop=%v tid=%q",
			a.doc.commentsComposing, a.doc.commentsPopoverOpen, a.doc.commentsPopoverThreadID)
	}
	if !tt.HasText("Popover feedback note") || !tt.HasText("在侧栏查看全部") {
		t.Fatal("expected created comment text and '在侧栏查看全部' in floating popover")
	}

	// 2. Click "在侧栏查看全部" -> closes floating popover and opens right-side dock panel.
	if err := tt.Click("在侧栏查看全部"); err != nil {
		t.Fatalf("expected '在侧栏查看全部' clickable: %v", err)
	}
	settle(tt)
	if a.doc.commentsPopoverOpen || !a.doc.commentsOpen {
		t.Fatalf("expected popover closed and side panel open: pop=%v side=%v",
			a.doc.commentsPopoverOpen, a.doc.commentsOpen)
	}
	if !tt.HasText("未解决 (1)") || !tt.HasText("已解决 (0)") {
		t.Fatal("expected segmented Open/Resolved counts in side panel")
	}

	// 3. Mutual exclusion with QA panel + toolbar button toggle.
	a.toggleQA()
	settle(tt)
	if !a.qa.open || a.doc.commentsOpen {
		t.Fatalf("expected QA open and comments panel closed: qa=%v comments=%v", a.qa.open, a.doc.commentsOpen)
	}
	if err := tt.Click("批注"); err != nil {
		t.Fatalf("expected toolbar '批注' button clickable: %v", err)
	}
	settle(tt)
	if !a.doc.commentsOpen || a.qa.open {
		t.Fatalf("expected comments panel reopened and QA closed: qa=%v comments=%v", a.qa.open, a.doc.commentsOpen)
	}

	// 4. Inline edit via Glass Menu ("更多操作" -> "编辑评论" -> "保存").
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("expected thread menu button clickable: %v", err)
	}
	settle(tt)
	if err := tt.Click("编辑评论"); err != nil {
		t.Fatalf("expected '编辑评论' menu item clickable: %v", err)
	}
	settle(tt)
	a.doc.commentsEditingText = "Edited feedback note"
	a.modelChanged()
	settle(tt)
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("expected inline edit '保存' button clickable: %v", err)
	}
	settle(tt)
	if !a.doc.comments.Threads[0].Replies[0].Edited || a.doc.comments.Threads[0].Replies[0].Body != "Edited feedback note" {
		t.Fatalf("expected edited reply updated and flagged Edited=true, got %+v", a.doc.comments.Threads[0].Replies[0])
	}
	if !tt.HasText("(已编辑)") {
		t.Fatal("expected '(已编辑)' indicator rendered")
	}

	// 5. Resolve via "解决" button -> span hidden by default, switches to Resolved tab -> collapsed 1-line summary -> expand -> Reopen.
	if err := tt.Click("解决"); err != nil {
		t.Fatalf("expected Resolve button clickable: %v", err)
	}
	settle(tt)
	if a.doc.comments.Threads[0].Status != comments.StatusResolved {
		t.Fatal("expected thread resolved")
	}
	if spans := a.visibleCommentSpans(a.doc); len(spans) != 0 {
		t.Fatalf("expected resolved comment span hidden on open tab, got %+v", spans)
	}
	if err := tt.Click("已解决"); err != nil {
		t.Fatalf("expected Resolved segmented tab clickable: %v", err)
	}
	settle(tt)
	if spans := a.visibleCommentSpans(a.doc); len(spans) != 1 || !spans[0].Resolved {
		t.Fatalf("expected resolved comment span visible on resolved tab, got %+v", spans)
	}
	// Click collapsed quote summary to expand full card, then reopen.
	if err := tt.Click("Paragraph"); err != nil {
		t.Fatalf("expected collapsed resolved row clickable to expand: %v", err)
	}
	settle(tt)
	if !tt.HasText("Edited feedback note") {
		t.Fatal("expected expanded resolved card showing reply body")
	}
	if err := tt.Click("重新打开"); err != nil {
		t.Fatalf("expected Reopen button clickable: %v", err)
	}
	settle(tt)
	if a.doc.comments.Threads[0].Status != comments.StatusOpen {
		t.Fatal("expected thread reopened back to open")
	}

	// 6. Delete thread via Glass Menu.
	if err := tt.Click("未解决"); err != nil {
		t.Fatalf("expected Open tab clickable: %v", err)
	}
	settle(tt)
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("expected menu button clickable: %v", err)
	}
	settle(tt)
	if err := tt.Click("删除批注"); err != nil {
		t.Fatalf("expected '删除批注' menu item clickable: %v", err)
	}
	settle(tt)
	if len(a.doc.comments.Threads) != 0 {
		t.Fatalf("expected 0 threads after delete, got %d", len(a.doc.comments.Threads))
	}
}

func TestCommentsResolvedTabClickAcrossFrames(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1320, 840)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "ResolvedTab.md", "# ResolvedTab\n\nTarget sentence for resolved comment.\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("ResolvedTab.md")
	settle(tt)

	clickAcrossFrames := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("element %q not found", label)
		}
		p := r.Center()
		tt.PressButton(p, 0, 1)
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		tt.ReleaseButton(p, 0)
		settle(tt)
	}

	// Open side panel, create a comment, and resolve it.
	a.toggleCommentsPanel()
	settle(tt)
	leaf := a.doc.ed.Doc.Leaves()[1]
	a.doc.ed.Focus()
	a.doc.ed.SetSelection(leaf.Start, leaf.Start+6)
	tt.Frame()
	if !a.doc.ed.TriggerCommentSelection() {
		t.Fatal("expected TriggerCommentSelection to succeed")
	}
	settle(tt)
	a.doc.commentsDraftText = "Resolved tab regression note"
	a.modelChanged()
	settle(tt)
	clickAcrossFrames("发送")
	if len(a.doc.comments.Threads) != 1 {
		t.Fatalf("expected 1 thread after submit, got %d", len(a.doc.comments.Threads))
	}

	clickAcrossFrames("解决")
	if a.doc.comments.Threads[0].Status != comments.StatusResolved {
		t.Fatal("expected thread resolved")
	}

	// Issue #363: clicking "已解决" with a frame rendered between PointerDown and
	// PointerUp must still switch tabs (observeWindowInput triggers modelChanged
	// on PointerDown, which must not tear down the segmented tab buttons).
	clickAcrossFrames("已解决")
	if a.doc.commentsFilter != "resolved" {
		t.Fatalf("expected commentsFilter == %q after clicking resolved tab across frames, got %q", "resolved", a.doc.commentsFilter)
	}

	// Expand collapsed resolved row and verify content + reopen across frames.
	clickAcrossFrames("Target")
	if !tt.HasText("Resolved tab regression note") {
		t.Fatal("expected expanded resolved card showing reply body")
	}
	clickAcrossFrames("重新打开")
	if a.doc.comments.Threads[0].Status != comments.StatusOpen {
		t.Fatal("expected thread reopened back to open")
	}
	if !tt.HasText("暂无已解决批注") {
		t.Fatal("expected resolved empty state after reopening last resolved comment")
	}
}

func TestSyncSavePendingAndIncrementalMerge(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Sync.md", "# Sync\n\nOriginal target line.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Sync.md")
	tt.Frame()

	// Edit body (dirty) and create a pending draft comment.
	a.doc.ed.Engine.Edit(func() {
		a.doc.ed.Doc.Blocks[1].Runs[0].Text = "Edited target line."
	})
	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 7, End: 13})
	a.doc.commentsDraftText = "pending across sync save"
	a.submitCommentDraft(a.doc)
	if !a.doc.comments.Threads[0].Pending {
		t.Fatal("expected thread to be Pending while doc is dirty")
	}

	// Synchronous save must persist the pending comment!
	if err := a.doc.save(); err != nil {
		t.Fatalf("sync save failed: %v", err)
	}
	if a.doc.comments.Threads[0].Pending {
		t.Fatal("expected Pending cleared after sync save")
	}

	// External writer adds a second thread directly to disk (simulating MCP).
	if _, err := comments.Update(sp.Root, "Sync.md", 0, func(dc *comments.DocumentComments) error {
		dc.Threads = append(dc.Threads, comments.Thread{
			ID:     "ext-thread",
			Status: comments.StatusOpen,
			Anchor: comments.CommentAnchor{BlockID: leaf.ID, Start: 0, End: 6, Quote: "Edited", Status: comments.AnchorAttached},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// UI replies to first thread: incremental update must NOT overwrite ext-thread!
	buf := a.doc.replyBufFor(a.doc.comments.Threads[0].ID)
	*buf = "UI reply"
	a.replyComment(a.doc, a.doc.comments.Threads[0].ID)

	loaded, err := comments.Load(sp.Root, "Sync.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Threads) != 2 {
		t.Fatalf("expected 2 threads preserved after UI reply merge, got %d", len(loaded.Threads))
	}
}

func TestIMECommitShiftsCommentAnchorWithoutCancel(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "IME.md", "target word\n"); err != nil {
		t.Fatal(err)
	}
	a.open("IME.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[0]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "watch target"
	a.submitCommentDraft(a.doc)

	// Simulate real IME preedit -> UnmarkText commit at offset 0 before "target".
	ls, ok := a.doc.ed.Engine.CaptureLeaf(0, 0)
	if !ok {
		t.Fatal("CaptureLeaf failed")
	}
	if !a.doc.ed.Engine.PreviewLeafReplace(0, 0, "中文") {
		t.Fatal("PreviewLeafReplace failed")
	}
	// CommitLeaf directly with same text ("UnmarkText") without calling RestoreLeaf first.
	if !a.doc.ed.Engine.CommitLeaf(ls, 0, 2, "中文") {
		t.Fatal("CommitLeaf failed")
	}

	got := a.doc.comments.Threads[0].Anchor
	if got.Status != comments.AnchorAttached || got.Start != 2 || got.End != 8 || got.Quote != "target" {
		t.Fatalf("expected anchor shifted to [2,8) after IME commit, got %+v", got)
	}
}

func TestControlDocCommentsExpectedRevZeroAndValidation(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "校验测试",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Check.md", "# Check\n\nAlpha beta.\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(spRoot, "Board.excalidraw.svg", "<svg/>"); err != nil {
		t.Fatal(err)
	}

	// Negative limit, invalid filter, oversized body, and unsupported doc types rejected.
	mustControlErr(t, cfg, "doc.comments.list", map[string]any{"limit": -1})
	mustControlErr(t, cfg, "doc.comments.list", map[string]any{"status": "bogus"})
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Check.md",
		"quote": "Alpha",
		"body":  strings.Repeat("x", maxCommentBodyBytes+1),
	})
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":  "Board.excalidraw.svg",
		"quote": "svg",
		"body":  "nope",
	})

	// expectedRev=0 succeeds on fresh doc, then fails on second create with expectedRev=0.
	mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":        "Check.md",
		"quote":       "Alpha",
		"body":        "first",
		"expectedRev": 0,
	})
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":        "Check.md",
		"quote":       "beta",
		"body":        "second",
		"expectedRev": 0,
	})
}

func TestR1PendingModifiedDuringSaveAndR6RepeatedCharsIMEUndo(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Repeated.md", "哈哈哈哈\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Repeated.md")
	tt.Frame()

	// Comment on second "哈" [1,2) in "哈哈哈哈".
	leaf := a.doc.ed.Doc.Blocks[0]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 1, End: 2})
	a.doc.commentsDraftText = "second ha"
	a.submitCommentDraft(a.doc)

	// R6: IME insert "哈" at offset 0 -> preedit -> CommitLeaf directly without RestoreLeaf.
	ls, ok := a.doc.ed.Engine.CaptureLeaf(0, 0)
	if !ok {
		t.Fatal("CaptureLeaf failed")
	}
	if !a.doc.ed.Engine.PreviewLeafReplace(0, 0, "哈") {
		t.Fatal("PreviewLeafReplace failed")
	}
	if !a.doc.ed.Engine.CommitLeaf(ls, 0, 1, "哈") {
		t.Fatal("CommitLeaf failed")
	}
	if got := a.doc.comments.Threads[0].Anchor; got.Start != 2 || got.End != 3 {
		t.Fatalf("R6 IME repeated char shifted wrong: expected [2,3), got [%d,%d)", got.Start, got.End)
	}

	// R6: Create a comment AFTER the edit, then Undo -> later comment moves back to [1,2).
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 2, End: 3})
	a.doc.commentsDraftText = "created after IME"
	a.submitCommentDraft(a.doc)

	// R1: Capture save snapshot, then reply & resolve the Pending thread before save completes.
	snap := a.doc.captureCommentsSaveSnapshot(a.doc.ed.Committed(), "digest-1")
	pID := a.doc.comments.Threads[1].ID
	*a.doc.replyBufFor(pID) = "reply during save"
	a.replyComment(a.doc, pID)
	a.toggleResolveComment(a.doc, pID)

	a.doc.syncCommentsOnSaveSnapshot(snap)
	loaded, err := comments.Load(sp.Root, "Repeated.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Threads) != 2 {
		t.Fatalf("expected 2 threads persisted, got %d", len(loaded.Threads))
	}
	var savedP comments.Thread
	for _, th := range loaded.Threads {
		if th.ID == pID {
			savedP = th
		}
	}
	if len(savedP.Replies) != 2 || savedP.Status != comments.StatusResolved {
		t.Fatalf("R1 lost reply/resolve added during save: %+v", savedP)
	}

	// Undo the IME insertion -> second thread (not in IME history snapshot) moves back to [1,2).
	a.doc.ed.Engine.Undo()
	if got := a.doc.comments.Threads[1].Anchor; got.Start != 1 || got.End != 2 {
		t.Fatalf("R6 undo uncovered thread shifted wrong: expected [1,2), got [%d,%d)", got.Start, got.End)
	}
}

func TestM12IdempotencyMismatchRejected(t *testing.T) {
	cfg := testControlConfig(t)
	spOut, _ := mustControl(t, cfg, "space.create", map[string]any{
		"name":   "幂等指纹",
		"switch": true,
	})
	spRoot := spOut["root"].(string)
	if err := vault.Write(spRoot, "Idem.md", "# Idem\n\nAlpha beta.\n"); err != nil {
		t.Fatal(err)
	}
	mustControl(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Idem.md",
		"quote":          "Alpha",
		"body":           "first body",
		"idempotencyKey": "k-same",
	})
	// Reusing same key with different body must fail instead of returning stale result.
	mustControlErr(t, cfg, "doc.comments.create", map[string]any{
		"path":           "Idem.md",
		"quote":          "Alpha",
		"body":           "different body",
		"idempotencyKey": "k-same",
	})
}

func TestRestoreTrashPreservesBinItemOnCheckpointFailureAndRetriesCleanly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Note.md", "# Note\n\nTarget text.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Note.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "keep across failed checkpoint"
	a.submitCommentDraft(a.doc)

	// Delete Note.md to trashbin (with comment archive).
	kept, binOK, archID, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Note.md")
	if kErr != nil || !binOK || archID == "" {
		t.Fatalf("keepDeletedChecked failed: binOK=%v archID=%q err=%v", binOK, archID, kErr)
	}
	if err := os.Remove(filepath.Join(sp.Root, "Note.md")); err != nil {
		t.Fatal(err)
	}
	if err := comments.DeleteDocOrDir(sp.Root, "Note.md"); err != nil {
		t.Fatal(err)
	}

	// Create a conflicting "Note.md" so restore numbers it to "Note 2.md",
	// AND make .arcmd/comments/trash read-only so checkpoint write fails!
	if err := vault.Write(sp.Root, "Note.md", "# Conflict\n"); err != nil {
		t.Fatal(err)
	}
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	if err := os.Chmod(trashDir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(trashDir, 0o755) }()

	a.restoreDeleted(kept)
	tt.Frame()

	// Body restored as "Note 2.md", AND trashbin item is preserved with RestoredPath!
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].RestoredPath != "Note 2.md" {
		t.Fatalf("expected trash item preserved with RestoredPath='Note 2.md', got %+v err=%v", items, err)
	}

	// Restore permissions and retry restoring the same trash item -> must NOT create "Note 3.md",
	// restores comments to "Note 2.md", and removes the trash item.
	if err := os.Chmod(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Note 3.md")); !os.IsNotExist(err) {
		t.Fatal("retry restore should not create Note 3.md")
	}
	dc, err := comments.Load(sp.Root, "Note 2.md")
	if err != nil || len(dc.Threads) != 1 || dc.Threads[0].Replies[0].Body != "keep across failed checkpoint" {
		t.Fatalf("expected comments restored to Note 2.md, got dc=%+v err=%v", dc, err)
	}
	if rem, _ := a.bin.List(time.Now()); len(rem) != 0 {
		t.Fatalf("expected trash item removed after comment restore succeeded, got %+v", rem)
	}
}

func TestRestoreTrashRollsBackOnItemJSONWriteFailureAndReRestoresMissingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Doc.md", "# Doc\n\nBody text.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Doc.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 4})
	a.doc.commentsDraftText = "persist me"
	a.submitCommentDraft(a.doc)

	kept, binOK, _, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Doc.md")
	if kErr != nil || !binOK {
		t.Fatalf("keepDeletedChecked failed: binOK=%v err=%v", binOK, kErr)
	}
	if err := os.Remove(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatal(err)
	}
	if err := comments.DeleteDocOrDir(sp.Root, "Doc.md"); err != nil {
		t.Fatal(err)
	}

	// 1. Make trash item directory read-only so item.json atomic write fails ->
	// RestorePreservingItem must roll back newly copied Doc.md and return an error.
	items, _ := a.bin.List(time.Now())
	if len(items) != 1 {
		t.Fatalf("expected 1 trash item, got %d", len(items))
	}
	binItemDir := filepath.Join(a.bin.Dir, items[0].ID)
	if err := os.Chmod(binItemDir, 0o555); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(kept)
	_ = os.Chmod(binItemDir, 0o755)
	if _, err := os.Stat(filepath.Join(sp.Root, "Doc.md")); !os.IsNotExist(err) {
		t.Fatal("expected Doc.md rolled back when item.json write failed")
	}

	// 2. Now make .arcmd/comments/trash read-only so body restores as Doc.md with RestoredPath,
	// then delete Doc.md before retrying -> retry must re-restore Doc.md rather than forgetting backup!
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	if err := os.Chmod(trashDir, 0o555); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(kept)
	_ = os.Chmod(trashDir, 0o755)

	items, _ = a.bin.List(time.Now())
	if len(items) != 1 || items[0].RestoredPath != "Doc.md" {
		t.Fatalf("expected trash item preserved with RestoredPath='Doc.md', got %+v", items)
	}
	// Remove the restored Doc.md before retry!
	if err := os.Remove(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatal(err)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	if _, err := os.Stat(filepath.Join(sp.Root, "Doc.md")); err != nil {
		t.Fatalf("expected Doc.md re-restored when previous target was missing: %v", err)
	}
	dc, err := comments.Load(sp.Root, "Doc.md")
	if err != nil || len(dc.Threads) != 1 {
		t.Fatalf("expected comments restored with Doc.md, got dc=%+v err=%v", dc, err)
	}
}

func TestRestoreTrashRewritesAssetsOnReRestoreAndRetryDoesNotConsumeMissingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 does not block directory writes on Windows")
	}
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Pic.md", "# Pic\n\nTarget caption.\n\n![img](Pic.assets/p.png)\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sp.Root, "Pic.assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.Root, "Pic.assets", "p.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.open("Pic.md")
	tt.Frame()

	leaf := a.doc.ed.Doc.Blocks[1]
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: leaf.ID, Start: 0, End: 6})
	a.doc.commentsDraftText = "pic comment"
	a.submitCommentDraft(a.doc)
	if len(a.doc.comments.Threads) != 1 {
		t.Fatalf("expected 1 comment thread created, got %d", len(a.doc.comments.Threads))
	}

	kept, binOK, _, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Pic.md")
	if kErr != nil || !binOK {
		t.Fatalf("keepDeletedChecked failed: binOK=%v err=%v", binOK, kErr)
	}
	_ = os.Remove(filepath.Join(sp.Root, "Pic.md"))
	_ = os.RemoveAll(filepath.Join(sp.Root, "Pic.assets"))
	_ = comments.DeleteDocOrDir(sp.Root, "Pic.md")

	// Conflict at Pic.md; first restore lands at Pic 2.md + Pic 2.assets while comment restore fails.
	_ = vault.Write(sp.Root, "Pic.md", "# Conflict\n")
	trashDir := filepath.Join(sp.Root, comments.Dir, "trash")
	_ = os.Chmod(trashDir, 0o555)
	a.restoreDeleted(kept)
	_ = os.Chmod(trashDir, 0o755)

	// Delete Pic 2.md (leaving Pic 2.assets) -> command-palette retry must NOT consume archive;
	// then re-restore from trashbin -> lands at Pic 3.md with rewritten Pic 3.assets/p.png + comments!
	_ = os.Remove(filepath.Join(sp.Root, "Pic 2.md"))
	a.retryPendingCommentRestores()
	items, _ := a.bin.List(time.Now())
	if len(items) != 1 {
		t.Fatalf("expected trash item preserved when target missing, got %+v", items)
	}
	a.restoreDeleted(items[0])
	tt.Frame()

	md3, err := vault.Read(sp.Root, "Pic 3.md")
	if err != nil {
		t.Fatalf("expected Pic 3.md restored: %v", err)
	}
	if !strings.Contains(md3, "Pic%203.assets/p.png") && !strings.Contains(md3, "Pic 3.assets/p.png") {
		t.Fatalf("expected asset link rewritten to Pic 3.assets/p.png, got %q", md3)
	}
	dc, err := comments.Load(sp.Root, "Pic 3.md")
	if err != nil || len(dc.Threads) != 1 {
		t.Fatalf("expected comments restored to Pic 3.md, got dc=%+v err=%v", dc, err)
	}
}

func TestCommentsUISnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the Plate-style comments UI")
	sample := "# 需求评审：Plate 风格行内批注\n\n" +
		"选中正文任意片段即可创建一条行内批注。文字下方使用清晰的暖琥珀底纹与 2px 下划线标识，右侧段末显示评论计数徽章。\n\n" +
		"点击正文高亮或右侧计数徽章，可在关闭侧栏时呼出轻量悬浮卡片；打开右侧批注栏后，可按未解决与已解决标签集中处理整篇文档的讨论。\n\n" +
		"```go\nfunc discuss() string {\n    return \"plate-inspired comments\"\n}\n```\n"

	seedComments := func(t *testing.T, a *App, tt interface {
		Frame()
		Advance(time.Duration)
	}) (tid1, tid2, tid3 string) {
		t.Helper()
		openSample(t, a, "Comments.arcmd", sample)
		settle(tt)
		if len(a.doc.ed.Doc.Blocks) < 3 {
			t.Fatalf("unexpected block count: %d", len(a.doc.ed.Doc.Blocks))
		}
		b1 := a.doc.ed.Doc.Blocks[1]
		b2 := a.doc.ed.Doc.Blocks[2]

		// Thread 1 (block 1): open with multi-reply timeline (me + agent + edited).
		a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b1.ID, Start: 12, End: 23})
		a.doc.commentsDraftText = "高亮采用柔和底纹 + 2px 底部下划线，视觉上会更克制。"
		a.submitCommentDraft(a.doc)

		// Thread 2 (block 1, second comment on same block so badge count = 2): open.
		a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b1.ID, Start: 41, End: 47})
		a.doc.commentsDraftText = "段末徽章对齐第一行基线，不遮挡右侧正文。"
		a.submitCommentDraft(a.doc)

		// Thread 3 (block 2): resolved thread.
		a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b2.ID, Start: 20, End: 26})
		a.doc.commentsDraftText = "悬浮卡片已对齐 Plate BlockDiscussion 交互细节。"
		a.submitCommentDraft(a.doc)

		if len(a.doc.comments.Threads) != 3 {
			t.Fatalf("expected 3 threads, got %d", len(a.doc.comments.Threads))
		}
		tid1 = a.doc.comments.Threads[0].ID
		tid2 = a.doc.comments.Threads[1].ID
		tid3 = a.doc.comments.Threads[2].ID

		// Add an AI Agent reply on thread 1 via store + reload so author = "agent" and Edited = true.
		_, err := comments.Update(a.doc.space.Root, a.doc.rel, 0, func(dc *comments.DocumentComments) error {
			for i := range dc.Threads {
				if dc.Threads[i].ID == tid1 {
					now := time.Now().UTC()
					dc.Threads[i].Replies = append(dc.Threads[i].Replies, comments.Reply{
						ID:        comments.NewID(),
						Author:    "agent",
						Body:      "已确认：默认使用单层暖琥珀色条，并在侧栏卡片保留时间线连接线。",
						Edited:    true,
						CreatedAt: now,
						UpdatedAt: now,
					})
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		a.reloadDocCommentsFromDisk(a.doc)
		a.toggleResolveComment(a.doc, tid3)
		return tid1, tid2, tid3
	}

	t.Run("panel-light", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		tt.SetDark(false)
		tid1, _, _ := seedComments(t, a, tt)
		a.doc.commentsOpen = true
		a.setCommentsFilter(a.doc, "open")
		a.selectCommentThread(a.doc, tid1)
		settle(tt)
		savePNG(t, filepath.Join(dir, "comments-panel-light.png"), tt)
	})

	t.Run("panel-dark", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		tt.SetDark(true)
		tid1, _, _ := seedComments(t, a, tt)
		a.doc.commentsOpen = true
		a.setCommentsFilter(a.doc, "open")
		a.selectCommentThread(a.doc, tid1)
		settle(tt)
		savePNG(t, filepath.Join(dir, "comments-panel-dark.png"), tt)
	})

	t.Run("panel-resolved-light", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		tt.SetDark(false)
		_, _, _ = seedComments(t, a, tt)
		a.doc.commentsOpen = true
		a.setCommentsFilter(a.doc, "resolved")
		settle(tt)
		savePNG(t, filepath.Join(dir, "comments-panel-resolved-light.png"), tt)
	})

	t.Run("popover-light", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		tt.SetDark(false)
		tid1, _, _ := seedComments(t, a, tt)
		a.doc.commentsOpen = false
		b1 := a.doc.ed.Doc.Blocks[1]
		anchor, ok := a.doc.ed.CommentAnchorRect(b1.ID, 12, 23)
		if !ok {
			t.Fatal("expected valid CommentAnchorRect for snapshot")
		}
		a.openCommentPopoverForThread(a.doc, tid1, anchor)
		settle(tt)
		savePNG(t, filepath.Join(dir, "comments-popover-light.png"), tt)
	})
}
