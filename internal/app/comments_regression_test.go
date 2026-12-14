package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func inlineTestDoc(t *testing.T, text string) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTestApp(t)
	// Keep test documents out of the system Trash. newTestApp uses t.TempDir.
	a.trashFile = os.Remove
	if err := vault.Write(root(a), "Note.md", text); err != nil {
		t.Fatal(err)
	}
	a.open("Note.md")
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Note.md" || a.doc.comments == nil {
		t.Fatal("bad setup")
	}
	return a, tt
}

func addInlineTestNote(t *testing.T, a *App, block, start, end int) {
	t.Helper()
	b := a.doc.ed.Doc.Blocks[block]
	before := len(a.doc.comments.Threads)
	a.startCommentDraft(a.doc, editor.CommentSelection{BlockID: b.ID, Start: start, End: end, Quote: comments.SliceUTF16(b.Text(), start, end)})
	a.doc.commentsDraftText = "review note"
	a.submitCommentDraft(a.doc)
	if len(a.doc.comments.Threads) != before+1 {
		t.Fatal("note missing")
	}
}

func TestInlineCommentMove(t *testing.T) {
	cfg := testControlConfig(t)
	sp, _ := mustControl(t, cfg, "space.create", map[string]any{"name": "From", "switch": true})
	dst, _ := mustControl(t, cfg, "space.create", map[string]any{"name": "To", "switch": false})
	if err := vault.Write(sp["root"].(string), "Note.md", "target text\n"); err != nil {
		t.Fatal(err)
	}
	mustControl(t, cfg, "doc.comments.create", map[string]any{"space": "From", "path": "Note.md", "quote": "target", "body": "review note"})
	mv, _ := mustControl(t, cfg, "doc.organize", map[string]any{"space": "From", "path": "Note.md", "op": "move", "toSpace": "To"})
	if _, err := os.Stat(filepath.Join(dst["root"].(string), mv["to"].(string))); err != nil {
		t.Fatal(err)
	}
	s, _ := mustControl(t, cfg, "doc.comments.list", map[string]any{"space": "From"})
	d, _ := mustControl(t, cfg, "doc.comments.list", map[string]any{"space": "To"})
	if s["total"] != float64(0) || d["total"] != float64(1) {
		t.Errorf("after move %v: src threads=%v dst=%v", mv, s["total"], d["total"])
	}
}

func TestInlineCommentRestore(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	_, err := a.ctlDocDelete([]byte(`{"op":"trash","path":"Note.md"}`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.ctlDocDelete([]byte(`{"op":"restore","path":"Note.md"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root(a), "Note.md")); err != nil {
		t.Fatal(err)
	}
	dc, err := comments.Load(root(a), "Note.md")
	if err != nil {
		t.Fatal(err)
	}
	items, _ := a.bin.List(time.Now())
	if len(dc.Threads) != 1 || len(items) != 0 {
		t.Errorf("restored body=%v, threads=%d, bin entries=%d", res, len(dc.Threads), len(items))
	}
}

func TestInlineCommentRetention(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	_, err := a.ctlDocDelete([]byte(`{"op":"trash","path":"Note.md"}`))
	if err != nil {
		t.Fatal(err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 {
		t.Fatal(err, len(items))
	}
	arch := filepath.Join(root(a), comments.Dir, "trash", items[0].ID+".json")
	raw, err := os.ReadFile(arch)
	if err != nil || !bytes.Contains(raw, []byte("review note")) || !bytes.Contains(raw, []byte("target")) {
		t.Fatalf("expected original comment and quote in backup: %v", err)
	}
	later, err := a.bin.List(time.Now().Add(31 * 24 * time.Hour))
	if err != nil || len(later) != 0 {
		t.Fatal(err, len(later))
	}
	if _, err := os.Stat(arch); !os.IsNotExist(err) {
		t.Errorf("expired archive still exists: %v", err)
	}
}

func TestInlineCommentSaveFailure(t *testing.T) {
	for _, mode := range []string{"manual", "async", "source"} {
		t.Run(mode, func(t *testing.T) {
			a, _ := inlineTestDoc(t, "target text\n")
			d := a.doc
			d.ed.Engine.Replace(6, 6, "!")
			addInlineTestNote(t, a, 0, 0, 6)
			if mode == "source" {
				d.toggleMode()
				d.preview += "extra\n"
			}
			// A directory at the lock path makes only the sidecar unwritable
			// on all platforms, including elevated CI processes.
			blocked := comments.SidecarPath(root(a), d.rel) + ".lock"
			if err := os.MkdirAll(blocked, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := vault.Write(root(a), "Other.md", "other\n"); err != nil {
				t.Fatal(err)
			}
			if mode == "async" {
				d.startAsyncAutosave(func(func()) {})
				d.waitAsyncSave()
				if d.saveErr == nil || !d.comments.HasPending() {
					t.Fatal("async failure was lost")
				}
			}
			a.open("Other.md")
			if a.doc != d || !d.hasUnsavedChanges() || d.dirty() || d.commentsErr == nil || !d.comments.Threads[0].Pending {
				t.Fatalf("expected a clean body and pending comment to block navigation: %v", d.commentsErr)
			}
			writes := d.savedWrites
			a.prefs.NoAutosave = true
			a.open("Other.md")
			if !a.unsaved.open || a.doc != d {
				t.Fatal("missing save prompt")
			}
			a.unsaved = unsavedPrompt{}
			if err := os.Remove(blocked); err != nil {
				t.Fatal(err)
			}
			if err := d.save(); err != nil {
				t.Fatal(err)
			}
			if d.hasUnsavedChanges() || d.saveErr != nil || d.savedWrites != writes {
				t.Fatal("retry should only write comments")
			}
			a.open("Other.md")
			a.open("Note.md")
			if len(a.doc.comments.Threads) != 1 || a.doc.comments.Threads[0].Replies[0].Body != "review note" {
				t.Fatal("reopening lost the comment")
			}
		})
	}
}

func TestInlineCommentDraftShift(t *testing.T) {
	a, tt := inlineTestDoc(t, "target text\n")
	a.toggleCommentsPanel()
	settle(tt)
	d := a.doc
	d.ed.SetSelection(0, 6)
	if !d.ed.TriggerCommentSelection() {
		t.Fatal("selection")
	}
	d.commentsDraftText = "draft"
	d.ed.Engine.Replace(0, 0, "new ")
	a.submitCommentDraft(d)
	if len(d.comments.Threads) != 1 || d.comments.Threads[0].Anchor.Quote != "target" || d.comments.Threads[0].Anchor.Start != 4 {
		t.Errorf("shifted selection: %+v", d.comments.Threads)
	}
}

func TestInlineCommentUndoRedo(t *testing.T) {
	a, _ := inlineTestDoc(t, "rest\n")
	d := a.doc
	d.ed.Engine.Replace(0, 0, "target ")
	addInlineTestNote(t, a, 0, 0, 6)
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	d.ed.Engine.Undo()
	d.ed.Engine.Redo()
	got := d.comments.Threads[0].Anchor
	if got.Status != comments.AnchorAttached || got.Quote != "target" {
		t.Errorf("after redo, text=%q anchor=%+v", d.ed.Doc.Blocks[0].Text(), got)
	}
}

func TestInlineCommentReopen(t *testing.T) {
	a, _ := inlineTestDoc(t, "same line\n\nsame line\n")
	d := a.doc
	addInlineTestNote(t, a, 1, 0, 4)
	next := a.openDoc(d.space, d.rel, d.diskText, false)
	got := next.comments.Threads[0].Anchor
	if got.Status != comments.AnchorAttached || got.BlockID != next.ed.Doc.Blocks[1].ID {
		t.Errorf("reopening unchanged file with duplicate lines: %v", got)
	}
}

func TestInlineCommentCleanRevision(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	d := a.doc
	addInlineTestNote(t, a, 0, 0, 6)
	rev := d.comments.CommentsRevision
	pending := d.comments.HasPending()
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	if pending || d.comments.CommentsRevision != rev {
		t.Errorf("after successful creation: pending=%v, rev %d -> %d on clean save", pending, rev, d.comments.CommentsRevision)
	}
}

func TestInlineCommentIMEAutosave(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	d := a.doc
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	d.ed.Engine.Replace(11, 11, "!")
	d.ed.SetSelection(0, 6)
	d.ed.SetMarkedText(nil, "zhong", ui.TextInputRange{Start: 5, End: 5})
	if !d.ed.Composing() || !d.dirty() {
		t.Fatal("need composition on dirty doc")
	}
	d.startAsyncAutosave(func(func()) {})
	d.waitAsyncSave()
	if d.saveErr != nil || d.conflict {
		t.Fatalf("save failed %v", d.saveErr)
	}
	d.ed.SetMarkedText(nil, "", ui.TextInputRange{})
	if d.ed.Composing() || d.ed.Doc.Blocks[0].Text() != "target text!" {
		t.Fatalf("bad cancel %q", d.ed.Doc.Blocks[0].Text())
	}
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	next := a.openDoc(d.space, d.rel, d.diskText, false)
	got := next.comments.Threads[0].Anchor
	if got.Status != comments.AnchorAttached || got.Quote != "target" {
		t.Errorf("after canceled composition + reopen: text=%q, anchor=%+v", next.ed.Doc.Blocks[0].Text(), got)
	}
}

func TestInlineCommentControlIdempotentDelete(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	req := []byte(`{"path":"Note.md","quote":"target","body":"note","idempotencyKey":"batch-1"}`)
	out, err := a.ctlDocCommentsCreate(req)
	if err != nil {
		t.Fatal(err)
	}
	id := out.(map[string]any)["thread"].(comments.Thread).ID
	a.deleteCommentThread(a.doc, id)
	if len(a.doc.comments.Threads) != 0 {
		t.Fatal("delete failed")
	}
	if _, err := a.ctlDocCommentsCreate(req); !errors.Is(err, comments.ErrReplayDeleted) {
		t.Fatalf("replay error: %v", err)
	}
	dc, err := comments.Load(root(a), "Note.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(dc.Threads) > 0 {
		t.Errorf("same request after user deleted note created a new note; id changed=%v", id != dc.Threads[0].ID)
	}
}

func TestInlineCommentControlBlockID(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n\ntarget text\n")
	out, err := a.ctlDocCommentsCreate([]byte(`{"path":"Note.md","line":2,"quote":"target","body":"note"}`))
	if err != nil {
		t.Fatal(err)
	}
	th := out.(map[string]any)["thread"].(comments.Thread)
	_, err = a.ctlDocCommentsCreate([]byte(`{"path":"Note.md","blockId":"` + th.Anchor.BlockID + `","quote":"text","body":"note 2"}`))
	if err != nil {
		t.Errorf("reuse returned blockId on unchanged Markdown: %v, initial note in editor %s", err, a.doc.comments.Threads[0].Anchor.Status)
	}
}

func TestInlineCommentDeletedBlock(t *testing.T) {
	a, _ := inlineTestDoc(t, "First target.\n\nSecond target.\n")
	d := a.doc
	addInlineTestNote(t, a, 0, 6, 12)
	d.ed.Engine.DeleteBlock(d.ed.Doc.Blocks[0].ID)
	got := d.comments.Threads[0].Anchor
	if got.Status == comments.AnchorAttached {
		t.Errorf("note on deleted block silently moved to %q", got.BlockExcerpt)
	}
}

func TestInlineCommentUIFocus(t *testing.T) {
	for _, mode := range []string{"normal", "focus", "QA"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := inlineTestDoc(t, "target text\n")
			if mode == "focus" {
				a.toggleFocus()
			}
			if mode == "QA" {
				a.toggleQA()
			}
			settle(tt)
			a.doc.ed.Focus()
			a.doc.ed.SetSelection(0, 6)
			tt.Frame()
			if err := tt.Click("添加批注"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !tt.HasText("添加批注…") {
				t.Fatal("missing comment input")
			}
			tt.Type("review note")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			settle(tt)
			if saved, err := vault.Read(root(a), "Note.md"); err != nil || saved != "target text\n" || a.doc.ed.Doc.Blocks[0].Text() != "target text" {
				t.Fatalf("typing altered the document: %q, %v", saved, err)
			}
			if len(a.doc.comments.Threads) != 1 || a.doc.comments.Threads[0].Replies[0].Body != "review note" {
				t.Errorf("typed note not submitted. buf=%q, body=%q", a.doc.commentsDraftText, a.doc.ed.Text())
			}
		})
	}
}

func TestInlineCommentStaleEditor(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	d := a.doc
	th := d.comments.Threads[0]
	a.startEditComment(d, th.ID, th.Replies[0].ID, th.Replies[0].Body)
	d.commentsEditingText = "local unsent changes"
	_, err := a.ctlDocCommentsEdit([]byte(`{"path":"Note.md","threadId":"` + th.ID + `","body":"another save"}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.comments.Threads[0].Replies[0].Body != "another save" || d.comments.Threads[0].Replies[0].EditedSource != "mcp" {
		t.Fatal("expected external version")
	}
	a.saveEditComment(d)
	dc, err := comments.Load(root(a), "Note.md")
	if err != nil {
		t.Fatal(err)
	}
	if dc.Threads[0].Replies[0].Body != "another save" || !errors.Is(d.commentsErr, comments.ErrRevisionConflict) || d.commentsEditingText != "local unsent changes" {
		t.Errorf("editing same entry silently overwrote intervening edit")
	}
}

func TestInlineCommentReusedName(t *testing.T) {
	a, _ := inlineTestDoc(t, "Old project target A.\n")
	addInlineTestNote(t, a, 0, 12, 18)
	if err := os.Remove(filepath.Join(root(a), "Note.md")); err != nil {
		t.Fatal(err)
	}
	a.checkDisk()
	if a.doc != nil && a.doc.rel == "Note.md" {
		t.Fatal("file still open")
	}
	if err := vault.Write(root(a), "Note.md", "New target in another project.\n"); err != nil {
		t.Fatal(err)
	}
	a.open("Note.md")
	if len(a.doc.comments.Threads) > 0 {
		t.Errorf("new file inherited %d old notes, first status %v", len(a.doc.comments.Threads), a.doc.comments.Threads[0].Anchor.Status)
	}
}

func TestInlineCommentSplitHover(t *testing.T) {
	a, tt := splitTestApp(t)
	a.focusPane(0, true)
	settle(tt)
	left := a.doc
	addInlineTestNote(t, a, 1, 0, 4)
	a.focusPane(1, true)
	settle(tt)
	right := a.doc
	r, ok := left.ed.CommentAnchorRect(left.ed.Doc.Blocks[1].ID, 0, 4)
	if !ok || right == left {
		t.Fatal("split setup")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if left.commentsHoverID == "" {
		t.Fatalf("no hover at rect %+v", r)
	}
	if a.doc != right {
		t.Errorf("hover alone changed active pane from %q to %q", right.rel, a.doc.rel)
	}
}

func TestInlineCommentNarrow(t *testing.T) {
	a, tt := inlineTestDoc(t, "# Notes\n\nComments in a small window\n\nAnother line with more text.\n")
	tt.Resize(640, 420)
	settle(tt)
	addInlineTestNote(t, a, 1, 0, 8)
	tid := a.doc.comments.Threads[0].ID
	for _, body := range []string{"More details follow", "Thank you for your feedback!", "Will update today."} {
		*a.doc.replyBufFor(tid) = body
		a.replyComment(a.doc, tid)
	}
	settle(tt)
	r, ok := a.doc.ed.CommentAnchorRect(a.doc.ed.Doc.Blocks[1].ID, 0, 8)
	if !ok {
		t.Fatal("missing anchor")
	}
	a.openCommentPopoverForThread(a.doc, tid, r)
	settle(tt)
	if snap := os.Getenv("ARCMD_SNAPSHOT"); snap != "" {
		savePNG(t, filepath.Join(snap, "comments-narrow.png"), tt)
	}
	btn, found := tt.Find("在侧栏查看全部")
	if !found || btn.Y+btn.H > 420 || btn.Y < 0 {
		t.Errorf("640x420 window, footer found=%v rect=%+v", found, btn)
	}
	tt.Resize(900, 680)
	settle(tt)
	tt.Resize(640, 420)
	settle(tt)
	if btn, ok := tt.Find("在侧栏查看全部"); !ok || btn.Y+btn.H > 420 {
		t.Errorf("resize lost footer: %+v", btn)
	}
}

func TestInlineCommentMarkdownExport(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	a.exportMarkdown()
	raw, err := vault.Read(root(a), "Note Export.md")
	if err != nil {
		t.Fatal(err)
	}
	if raw != "target text\n" {
		t.Errorf("unexpected markdown %q", raw)
	}
}

func TestInlineCommentReselectAfterDeletion(t *testing.T) {
	a, _ := inlineTestDoc(t, "target other\n")
	d := a.doc
	d.ed.SetSelection(0, 6)
	if !d.ed.TriggerCommentSelection() {
		t.Fatal("selection")
	}
	d.commentsDraftText = "draft"
	d.ed.Engine.Replace(0, 7, "")
	a.submitCommentDraft(d)
	if len(d.comments.Threads) != 0 || d.commentsDraftText != "draft" {
		t.Fatal("invalid quote was submitted or lost the draft")
	}
	d.ed.SetSelection(0, 5)
	if !d.ed.TriggerCommentSelection() {
		t.Fatal("reselection")
	}
	a.submitCommentDraft(d)
	if len(d.comments.Threads) != 1 || d.comments.Threads[0].Anchor.Quote != "other" || d.comments.Threads[0].Replies[0].Body != "draft" {
		t.Fatalf("reselection: %+v", d.comments.Threads)
	}
}

func TestInlineCommentReplySourceAndReplay(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	d := a.doc
	th := d.comments.Threads[0]
	if th.Replies[0].Source != "local" || commentAuthorDisplay(th.Replies[0]) != "我" {
		t.Fatal("local identity missing")
	}
	a.startEditComment(d, th.ID, th.Replies[0].ID, th.Replies[0].Body)
	d.commentsEditingText = "local edit"
	req := []byte(`{"path":"Note.md","threadId":"` + th.ID + `","body":"reply","author":"me","idempotencyKey":"reply-1"}`)
	out, err := a.ctlDocCommentsReply(req)
	if err != nil {
		t.Fatal(err)
	}
	reply := out.(map[string]any)["reply"].(comments.Reply)
	if reply.Source != "mcp" || !strings.HasPrefix(commentAuthorDisplay(reply), "Agent") {
		t.Fatalf("incorrect identity: %+v", reply)
	}
	a.saveEditComment(d)
	if d.commentsErr != nil || len(d.comments.Threads[0].Replies) != 2 || d.comments.Threads[0].Replies[0].Body != "local edit" {
		t.Fatal("unrelated reply should not block editing")
	}
	a.deleteCommentReply(d, th.ID, reply.ID)
	rev := d.comments.CommentsRevision
	if _, err := a.ctlDocCommentsReply(req); !errors.Is(err, comments.ErrReplayDeleted) {
		t.Fatalf("replay: %v", err)
	}
	dc, err := comments.Load(root(a), d.rel)
	if err != nil || dc.CommentsRevision != rev || len(dc.Threads[0].Replies) != 1 {
		t.Fatalf("deleted reply restored: %+v, %v", dc, err)
	}
	out, err = a.ctlDocCommentsCreate([]byte(`{"path":"Note.md","quote":"text","author":"我","body":"another"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := out.(map[string]any)["thread"].(comments.Thread).Replies[0]
	if first.Source != "mcp" || commentAuthorDisplay(first) == "我" {
		t.Fatalf("display name overrode source: %+v", first)
	}
}

func TestInlineCommentMoveRollback(t *testing.T) {
	cfg := testControlConfig(t)
	from, _ := mustControl(t, cfg, "space.create", map[string]any{"name": "From", "switch": true})
	to, _ := mustControl(t, cfg, "space.create", map[string]any{"name": "To", "switch": false})
	src, dst := from["root"].(string), to["root"].(string)
	if err := os.MkdirAll(filepath.Join(src, "Folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"Folder/A.md", "Folder/B.md"} {
		if err := vault.Write(src, rel, "target\n"); err != nil {
			t.Fatal(err)
		}
		mustControl(t, cfg, "doc.comments.create", map[string]any{"space": "From", "path": rel, "quote": "target", "body": "note"})
	}
	// Fail on the second sidecar without touching the real workspace.
	if err := os.MkdirAll(comments.SidecarPath(dst, "Folder/B.md")+".lock", 0o755); err != nil {
		t.Fatal(err)
	}
	err := mustControlErr(t, cfg, "doc.organize", map[string]any{"space": "From", "path": "Folder", "op": "move", "toSpace": "To"})
	if !strings.Contains(err.Error(), ".lock") {
		t.Fatalf("unexpected move failure: %v", err)
	}
	for _, rel := range []string{"Folder/A.md", "Folder/B.md"} {
		if _, err := vault.Read(src, rel); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Fatalf("published %q despite failed transfer", rel)
		}
		dc, err := comments.Load(src, rel)
		if err != nil || len(dc.Threads) != 1 {
			t.Fatalf("lost %s: %v", rel, err)
		}
		if _, err := os.Stat(comments.SidecarPath(dst, rel)); !os.IsNotExist(err) {
			t.Fatalf("leaked %q in destination", rel)
		}
	}
}

func TestInlineCommentTrashCleanup(t *testing.T) {
	a, _ := inlineTestDoc(t, "target text\n")
	addInlineTestNote(t, a, 0, 0, 6)
	sp := a.doc.space
	kept, ok, id, err := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, "Note.md")
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err := a.bin.Forget(kept); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(sp.Root, comments.Dir, "trash")
	if _, err := os.Stat(filepath.Join(dir, id+".json")); !os.IsNotExist(err) {
		t.Fatal("manual removal kept comments")
	}
	if err := comments.BackupTrash(sp.Root, "Note.md", "unpaired"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pending.json"), []byte(`{"targetRel":"Note.md","items":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.bin.List(time.Now().Add(31 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "unpaired.json")); !os.IsNotExist(err) {
		t.Fatal("unpaired archive survived expiry")
	}
	if _, err := os.Stat(filepath.Join(dir, "pending.json")); err != nil {
		t.Fatal("pending restore was discarded")
	}
}

func TestInlineCommentFutureSchemaDisablesCreation(t *testing.T) {
	a, tt := inlineTestDoc(t, "target text\n")
	file := comments.SidecarPath(root(a), a.doc.rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	const data = `{"schemaVersion":99,"future":true}`
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	a.reloadDocCommentsFromDisk(a.doc)
	settle(tt)
	a.doc.ed.SetSelection(0, 6)
	if a.doc.ed.TriggerCommentSelection() {
		t.Fatal("future schema accepted a comment")
	}
	a.doc.ed.Engine.Replace(0, 0, "new ")
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != data {
		t.Fatal("body save changed a future sidecar")
	}
}
