package app

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/comments"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	commentsPanelWidth   float32 = 320
	commentsPopoverWidth float32 = 356
	commentsPopoverMaxH  float32 = 420
)

func (d *document) supportsComments() bool {
	return d != nil && d.ed != nil && d.space != nil && !d.space.IsExternal() && d.space.Root != "" && d.rel != "" &&
		!d.isWhiteboard() && !d.isDatabase() && !d.isPDF() && !d.isBook() && !d.isMDZ()
}

// Markdown imports generate new in-memory IDs. Scope persistent block IDs to
// the exact saved bytes and leaf number, then verify the quote on rebind.
func markdownCommentBlockID(digest string, line int) string {
	return fmt.Sprintf("md:%s:%d", digest, line)
}

func (d *document) bindCommentIDs(dc *comments.DocumentComments) {
	if d.isArcmd() || len(dc.Threads) == 0 || d.dirty() {
		return
	}
	leaves := d.ed.Committed().Leaves()
	digest := comments.DocumentDigest([]byte(d.diskText))
	for i := range dc.Threads {
		a := &dc.Threads[i].Anchor
		if a.Line > 0 && a.Line <= len(leaves) && a.BlockID == markdownCommentBlockID(digest, a.Line) {
			a.BlockID = leaves[a.Line-1].Block.ID
		}
	}
}

func (d *document) mergeComments(dc *comments.DocumentComments) {
	d.bindCommentIDs(dc)
	d.comments.MergeFromDisk(dc, d.ed.Committed(), d.dirty())
}

func (a *App) initDocComments(d *document) {
	if !d.supportsComments() {
		return
	}
	loaded, err := comments.Load(d.space.Root, d.rel)
	if err != nil {
		d.commentsErr = err
		d.comments = comments.NewSession(d.rel, nil)
	} else {
		d.commentsErr = nil
		d.bindCommentIDs(loaded)
		d.comments = comments.NewSession(d.rel, loaded)
		d.comments.RebindFromDisk(d.ed.Doc)
	}
	d.commentsFilter = "open"
	d.commentsReplyBuf = make(map[string]*string)
	d.commentsExpandedResolved = make(map[string]bool)
	d.commentsUnsub = d.ed.Engine.SubscribeTx(func(ev model.TxEvent) {
		if d.comments != nil {
			if len(d.comments.Threads) == 0 && d.commentsDraftTracker == nil {
				return
			}
			d.comments.ApplyTx(ev)
			if tracker := d.commentsDraftTracker; tracker != nil {
				tracker.ApplyTx(ev)
				d.comments.BumpOverlay()
				anchor := tracker.Threads[0].Anchor
				sel := d.commentsDraftSel
				if anchor.Status == comments.AnchorAttached && anchor.Quote == sel.Quote {
					sel.BlockID, sel.Start, sel.End = anchor.BlockID, anchor.Start, anchor.End
				} else {
					sel.BlockID = ""
				}
			}
			a.modelChanged()
		}
	})
}

func (d *document) closeComments() {
	if d == nil {
		return
	}
	if d.commentsUnsub != nil {
		d.commentsUnsub()
		d.commentsUnsub = nil
	}
}

func (d *document) replyBufFor(threadID string) *string {
	if d.commentsReplyBuf == nil {
		d.commentsReplyBuf = make(map[string]*string)
	}
	if p, ok := d.commentsReplyBuf[threadID]; ok {
		return p
	}
	str := ""
	d.commentsReplyBuf[threadID] = &str
	return &str
}

func (d *document) captureCommentsSaveSnapshot(savedDoc *model.Document, digest string) *comments.SaveSnapshot {
	if d == nil || d.comments == nil || !d.supportsComments() || len(d.comments.Threads) == 0 && !d.comments.HasPending() {
		return nil
	}
	snap := d.comments.CaptureSaveSnapshot(savedDoc, digest)
	return &snap
}

func (d *document) syncCommentsOnSaveSnapshot(snap *comments.SaveSnapshot) error {
	if d == nil || d.comments == nil || snap == nil || !d.supportsComments() {
		return nil
	}
	if !d.comments.HasPending() && d.comments.BaseDocumentDigest == snap.Digest && len(snap.PendingCopies) == 0 {
		return nil
	}
	if len(d.comments.Threads) == 0 && len(d.comments.DeletedIDs) == 0 && !d.comments.HasPending() && len(snap.PendingCopies) == 0 && len(snap.SavedAnchors) == 0 {
		d.comments.BaseDocumentDigest = snap.Digest
		return nil
	}
	if !d.isArcmd() {
		for id, anchor := range snap.SavedAnchors {
			if anchor.Status == comments.AnchorAttached && anchor.Line > 0 {
				anchor.BlockID = markdownCommentBlockID(snap.Digest, anchor.Line)
				snap.SavedAnchors[id] = anchor
			}
		}
	}
	livePending := d.comments.LiveThreadsForSave(*snap)
	updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
		dc.BaseDocumentDigest = snap.Digest
		kept := make([]comments.Thread, 0, len(dc.Threads)+len(livePending))
		existingIDs := make(map[string]bool, len(dc.Threads))
		for i := range dc.Threads {
			id := dc.Threads[i].ID
			if d.comments.DeletedIDs[id] {
				continue
			}
			existingIDs[id] = true
			if a, ok := snap.SavedAnchors[id]; ok {
				dc.Threads[i].Anchor = a
			}
			kept = append(kept, dc.Threads[i])
		}
		for _, pending := range livePending {
			if !existingIDs[pending.ID] {
				kept = append(kept, pending)
			}
		}
		dc.Threads = kept
		return true, nil
	})
	if err != nil {
		d.comments.SaveFailed = true
		d.commentsErr, d.saveErr, d.failedVersion = err, err, d.version
		return err
	}
	d.comments.AcknowledgeSave(*snap, updated.CommentsRevision)
	d.mergeComments(updated)
	d.commentsErr, d.saveErr = nil, nil
	return nil
}

func (d *document) flushPendingCommentsIfClean() error {
	if d == nil || d.comments == nil || !d.supportsComments() || !d.comments.HasPending() {
		return nil
	}
	if d.dirty() {
		return nil
	}
	digest := comments.DocumentDigest([]byte(d.diskText))
	var doc *model.Document
	if d.source {
		doc = editor.ImportMarkdown(d.sourceEffectiveText())
	} else {
		doc = d.ed.Committed()
	}
	snap := d.captureCommentsSaveSnapshot(doc, digest)
	return d.syncCommentsOnSaveSnapshot(snap)
}

func (a *App) reloadDocCommentsFromDisk(d *document) {
	if d == nil || !d.supportsComments() {
		return
	}
	loaded, err := comments.Load(d.space.Root, d.rel)
	if err != nil {
		d.commentsErr = err
		a.modelChanged()
		return
	}
	if d.comments == nil {
		d.bindCommentIDs(loaded)
		d.comments = comments.NewSession(d.rel, loaded)
		d.comments.RebindFromDisk(d.ed.Doc)
	} else {
		d.mergeComments(loaded)
	}
	d.commentsErr = nil
	a.modelChanged()
}

func (a *App) visibleCommentSpans(d *document) []editor.CommentSpan {
	if d == nil || d.comments == nil || d.source {
		return nil
	}
	showResolved := d.commentsFilter == "resolved" || d.commentsShowResolved
	out := make([]editor.CommentSpan, 0, len(d.comments.Threads)+1)
	for _, th := range d.comments.Threads {
		if th.Anchor.Status != comments.AnchorAttached {
			continue
		}
		isPopTarget := d.commentsPopoverOpen && d.commentsPopoverThreadID == th.ID
		if th.Status == comments.StatusResolved && !showResolved && !isPopTarget {
			continue
		}
		out = append(out, editor.CommentSpan{
			ThreadID: th.ID,
			BlockID:  th.Anchor.BlockID,
			Start:    th.Anchor.Start,
			End:      th.Anchor.End,
			Resolved: th.Status == comments.StatusResolved,
			Active:   th.ID == d.commentsActiveID,
			Hover:    th.ID == d.commentsHoverID,
		})
	}
	if d.commentsComposing && d.commentsDraftSel != nil {
		sel := *d.commentsDraftSel
		if sel.End > sel.Start && sel.BlockID != "" {
			out = append(out, editor.CommentSpan{
				BlockID: sel.BlockID,
				Start:   sel.Start,
				End:     sel.End,
				Draft:   true,
			})
		}
	}
	return out
}

func (a *App) canStartComment(d *document) bool {
	return d.supportsComments() && d.comments != nil && !d.source && !a.inWindow(d) &&
		a.dbPeek.doc != d && !a.cfg.Phone && !errors.Is(d.commentsErr, comments.ErrUnsupportedSchema)
}

func (a *App) startCommentDraft(d *document, sel editor.CommentSelection) {
	if !a.canStartComment(d) {
		return
	}
	leaf, ok := d.ed.Engine.LeafByID(sel.BlockID)
	if !ok || d.ed.Composing() {
		return
	}
	anchor, err := comments.BuildAnchor(leaf.Block, sel.Start, sel.End)
	if err != nil || sel.Quote != "" && sel.Quote != anchor.Quote {
		a.notify(i18n.T("原选区已失效，请重新划词评论。"))
		return
	}
	sel.Quote = anchor.Quote
	// Track the unsubmitted selection through the same transactions as a
	// thread without including it in counts, disk saves or MCP results.
	d.commentsDraftTracker = comments.NewSession(d.rel, &comments.DocumentComments{Threads: []comments.Thread{{ID: "draft", Anchor: anchor}}})
	if a.focus || a.qa.open {
		d.commentsOpen = false
	}
	d.commentsComposing = true
	d.commentsDraftFocus = true
	d.commentsDraftSel = &sel
	d.comments.BumpOverlay()
	d.commentsActiveID = ""
	d.commentsEditingThreadID = ""
	d.commentsEditingReplyID = ""
	if d.commentsOpen {
		d.commentsFilter = "open"
		d.commentsPopoverOpen = false
	} else {
		d.commentsPopoverOpen = true
		d.commentsPopoverThreadID = ""
		d.commentsPopoverBlockID = ""
		d.commentsPopoverAnchor = sel.AnchorRect
	}
	a.modelChanged()
}

func (a *App) cancelCommentDraft(d *document) {
	if d == nil {
		return
	}
	wasPopover := d.commentsPopoverOpen && d.commentsComposing
	d.commentsComposing = false
	d.commentsDraftFocus = false
	d.commentsDraftSel, d.commentsDraftTracker = nil, nil
	d.commentsDraftText = ""
	if wasPopover {
		d.commentsPopoverOpen = false
		d.commentsPopoverThreadID = ""
		d.commentsPopoverBlockID = ""
		if d.ed != nil {
			d.ed.Focus()
		}
	}
	a.modelChanged()
}

func (a *App) submitCommentDraft(d *document) {
	if d == nil || d.comments == nil || d.commentsDraftSel == nil {
		return
	}
	body := strings.TrimSpace(d.commentsDraftText)
	if body == "" {
		return
	}
	sel := *d.commentsDraftSel
	leaf, ok := d.ed.Engine.LeafByID(sel.BlockID)
	var anchor comments.CommentAnchor
	if ok && !d.ed.Composing() {
		anchor, _ = comments.BuildAnchor(leaf.Block, sel.Start, sel.End)
	}
	if anchor.Quote == "" || anchor.Quote != sel.Quote {
		// Preserve the typed text for the next selection.
		d.commentsComposing, d.commentsDraftFocus, d.commentsPopoverOpen = false, false, false
		d.commentsDraftSel, d.commentsDraftTracker = nil, nil
		a.notify(i18n.T("原选区已失效，请重新划词评论。"))
		a.modelChanged()
		return
	}
	now := time.Now().UTC()
	dirty := d.dirty()
	th := d.comments.CreateDraft(anchor, "me", body, true, now)
	d.commentsActiveID = th.ID
	d.commentsComposing = false
	d.commentsDraftFocus = false
	d.commentsDraftSel, d.commentsDraftTracker = nil, nil
	d.commentsDraftText = ""
	if d.commentsPopoverOpen {
		d.commentsPopoverThreadID = th.ID
		d.commentsPopoverBlockID = ""
	}
	if !d.commentsOpen {
		d.commentsFilter = "open"
	}

	if !dirty {
		if err := d.flushPendingCommentsIfClean(); err != nil {
			a.notify(i18n.T("保存评论失败：%v"), err)
		}
	}
	a.modelChanged()
}

func (a *App) replyComment(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	buf := d.replyBufFor(threadID)
	body := strings.TrimSpace(*buf)
	if body == "" {
		return
	}
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		reply := comments.Reply{
			ID:        comments.NewID(),
			Author:    "me",
			Source:    "local",
			Body:      body,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if d.comments.Threads[i].Pending {
			d.comments.Threads[i].Replies = append(d.comments.Threads[i].Replies, reply)
			d.comments.Threads[i].UpdatedAt = now
			*buf = ""
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID == threadID {
					dc.Threads[j].Replies = append(dc.Threads[j].Replies, reply)
					dc.Threads[j].UpdatedAt = now
					return true, nil
				}
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			*buf = ""
			d.mergeComments(updated)
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) startEditComment(d *document, threadID, replyID, body string) {
	if d == nil {
		return
	}
	d.commentsEditingThreadID = threadID
	d.commentsEditingReplyID = replyID
	d.commentsEditingOriginal = comments.Reply{Body: body}
	if th, ok := a.findThread(d, threadID); ok {
		for _, reply := range th.Replies {
			if reply.ID == replyID {
				d.commentsEditingOriginal.UpdatedAt = reply.UpdatedAt
				break
			}
		}
	}
	d.commentsEditingText = body
	d.commentsEditingFocus = true
	a.modelChanged()
}

func (a *App) cancelEditComment(d *document) {
	if d == nil {
		return
	}
	d.commentsEditingThreadID = ""
	d.commentsEditingReplyID = ""
	d.commentsEditingText = ""
	d.commentsEditingFocus = false
	a.modelChanged()
}

func (a *App) saveEditComment(d *document) {
	if d == nil || d.comments == nil || d.commentsEditingThreadID == "" || d.commentsEditingReplyID == "" {
		return
	}
	body := strings.TrimSpace(d.commentsEditingText)
	if body == "" {
		return
	}
	threadID := d.commentsEditingThreadID
	replyID := d.commentsEditingReplyID
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		if d.comments.Threads[i].Pending {
			for rIdx := range d.comments.Threads[i].Replies {
				if d.comments.Threads[i].Replies[rIdx].ID == replyID {
					d.comments.Threads[i].Replies[rIdx].Body = body
					d.comments.Threads[i].Replies[rIdx].Edited = true
					d.comments.Threads[i].Replies[rIdx].EditedSource = "local"
					d.comments.Threads[i].Replies[rIdx].UpdatedAt = now
					d.comments.Threads[i].UpdatedAt = now
					break
				}
			}
			a.cancelEditComment(d)
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID != threadID {
					continue
				}
				for rIdx := range dc.Threads[j].Replies {
					if dc.Threads[j].Replies[rIdx].ID == replyID {
						original, current := d.commentsEditingOriginal, dc.Threads[j].Replies[rIdx]
						if current.Body != original.Body || !current.UpdatedAt.Equal(original.UpdatedAt) {
							return false, comments.ErrRevisionConflict
						}
						dc.Threads[j].Replies[rIdx].Body = body
						dc.Threads[j].Replies[rIdx].Edited = true
						dc.Threads[j].Replies[rIdx].EditedSource = "local"
						dc.Threads[j].Replies[rIdx].UpdatedAt = now
						dc.Threads[j].UpdatedAt = now
						return true, nil
					}
				}
				return false, comments.ErrReplyNotFound
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
			a.modelChanged()
			return
		}
		d.mergeComments(updated)
		d.commentsErr = nil
		a.cancelEditComment(d)
		return
	}
}

func (a *App) toggleResolveComment(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		th := &d.comments.Threads[i]
		targetResolved := th.Status != comments.StatusResolved
		if th.Pending {
			if targetResolved {
				th.Status = comments.StatusResolved
				ts := now
				th.ResolvedAt = &ts
				th.ResolvedBy = "me"
				th.ResolvedSource = "local"
				if d.commentsFilter != "resolved" && d.commentsActiveID == threadID {
					d.commentsActiveID = ""
				}
			} else {
				th.Status = comments.StatusOpen
				th.ResolvedAt = nil
				th.ResolvedBy = ""
				th.ResolvedSource = ""
				delete(d.commentsExpandedResolved, threadID)
			}
			th.UpdatedAt = now
			if targetResolved && d.commentsPopoverOpen && d.commentsPopoverThreadID == threadID {
				d.commentsPopoverOpen = false
				d.commentsPopoverThreadID = ""
			}
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID != threadID {
					continue
				}
				if targetResolved {
					dc.Threads[j].Status = comments.StatusResolved
					ts := now
					dc.Threads[j].ResolvedAt = &ts
					dc.Threads[j].ResolvedBy = "me"
					dc.Threads[j].ResolvedSource = "local"
				} else {
					dc.Threads[j].Status = comments.StatusOpen
					dc.Threads[j].ResolvedAt = nil
					dc.Threads[j].ResolvedBy = ""
					dc.Threads[j].ResolvedSource = ""
				}
				dc.Threads[j].UpdatedAt = now
				return true, nil
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			if targetResolved && d.commentsFilter != "resolved" && d.commentsActiveID == threadID {
				d.commentsActiveID = ""
			}
			if !targetResolved {
				delete(d.commentsExpandedResolved, threadID)
			}
			if targetResolved && d.commentsPopoverOpen && d.commentsPopoverThreadID == threadID {
				d.commentsPopoverOpen = false
				d.commentsPopoverThreadID = ""
			}
			d.mergeComments(updated)
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) deleteCommentReply(d *document, threadID, replyID string) {
	if d == nil || d.comments == nil {
		return
	}
	th, ok := a.findThread(d, threadID)
	if !ok {
		return
	}
	if len(th.Replies) <= 1 || (len(th.Replies) > 0 && th.Replies[0].ID == replyID) {
		a.deleteCommentThread(d, threadID)
		return
	}
	now := time.Now().UTC()
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		if d.comments.Threads[i].Pending {
			for j := range d.comments.Threads[i].Replies {
				if d.comments.Threads[i].Replies[j].ID == replyID {
					d.comments.Threads[i].Replies = append(d.comments.Threads[i].Replies[:j], d.comments.Threads[i].Replies[j+1:]...)
					d.comments.Threads[i].UpdatedAt = now
					d.comments.BumpOverlay()
					a.modelChanged()
					return
				}
			}
			return
		}
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID != threadID {
					continue
				}
				for k := range dc.Threads[j].Replies {
					if dc.Threads[j].Replies[k].ID == replyID {
						dc.Threads[j].Replies = append(dc.Threads[j].Replies[:k], dc.Threads[j].Replies[k+1:]...)
						dc.Threads[j].UpdatedAt = now
						return true, nil
					}
				}
				return false, comments.ErrReplyNotFound
			}
			return false, comments.ErrThreadNotFound
		})
		if err != nil {
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			d.mergeComments(updated)
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) deleteCommentThread(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	for i := range d.comments.Threads {
		if d.comments.Threads[i].ID != threadID {
			continue
		}
		cleanup := func() {
			if d.commentsActiveID == threadID {
				d.commentsActiveID = ""
			}
			if d.commentsPopoverThreadID == threadID {
				d.commentsPopoverOpen = false
				d.commentsPopoverThreadID = ""
			}
			if d.commentsEditingThreadID == threadID {
				d.commentsEditingThreadID = ""
				d.commentsEditingReplyID = ""
				d.commentsEditingText = ""
			}
			delete(d.commentsReplyBuf, threadID)
			delete(d.commentsExpandedResolved, threadID)
		}
		if d.comments.Threads[i].Pending {
			d.comments.MarkDeleted(threadID)
			d.comments.Threads = append(d.comments.Threads[:i], d.comments.Threads[i+1:]...)
			cleanup()
			d.comments.BumpOverlay()
			a.modelChanged()
			return
		}
		d.comments.MarkDeleted(threadID)
		updated, err := comments.UpdateWithOptions(d.space.Root, d.rel, comments.UpdateOptions{}, func(dc *comments.DocumentComments) (bool, error) {
			for j := range dc.Threads {
				if dc.Threads[j].ID == threadID {
					dc.Threads = append(dc.Threads[:j], dc.Threads[j+1:]...)
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			d.comments.ClearDeleted(threadID)
			d.commentsErr = err
			a.notify(i18n.T("保存评论失败：%v"), err)
		} else {
			d.comments.ClearDeleted(threadID)
			cleanup()
			d.mergeComments(updated)
			d.commentsErr = nil
		}
		a.modelChanged()
		return
	}
}

func (a *App) selectCommentThread(d *document, threadID string) {
	if d == nil || d.comments == nil {
		return
	}
	d.commentsActiveID = threadID
	for _, th := range d.comments.Threads {
		if th.ID == threadID {
			if th.Status == comments.StatusResolved {
				d.commentsFilter = "resolved"
				if d.commentsExpandedResolved == nil {
					d.commentsExpandedResolved = make(map[string]bool)
				}
				d.commentsExpandedResolved[threadID] = true
			} else {
				d.commentsFilter = "open"
			}
			if th.Anchor.Status == comments.AnchorAttached && !d.source {
				d.ed.ScrollToComment(th.Anchor.BlockID, th.Anchor.Start, th.Anchor.End)
			}
			break
		}
	}
	a.modelChanged()
}

func (a *App) openCommentPopoverForThread(d *document, threadID string, anchor ui.Rect) {
	if d == nil || d.comments == nil {
		return
	}
	d.commentsComposing = false
	d.commentsDraftSel, d.commentsDraftTracker = nil, nil
	d.commentsDraftText = ""
	d.commentsActiveID = threadID
	if d.commentsOpen {
		a.selectCommentThread(d, threadID)
		return
	}
	d.commentsPopoverOpen = true
	d.commentsPopoverThreadID = threadID
	d.commentsPopoverBlockID = ""
	d.commentsPopoverAnchor = anchor
	a.modelChanged()
}

func (a *App) openCommentPopoverForBlock(d *document, blockID string, anchor ui.Rect) {
	if d == nil || d.comments == nil || blockID == "" {
		return
	}
	threads := a.blockThreads(d, blockID)
	if len(threads) == 0 {
		return
	}
	d.commentsComposing = false
	d.commentsDraftSel, d.commentsDraftTracker = nil, nil
	d.commentsDraftText = ""
	d.commentsActiveID = threads[0].ID
	if d.commentsOpen {
		a.selectCommentThread(d, threads[0].ID)
		return
	}
	d.commentsPopoverOpen = true
	d.commentsPopoverThreadID = ""
	d.commentsPopoverBlockID = blockID
	d.commentsPopoverAnchor = anchor
	a.modelChanged()
}

func (a *App) closeCommentPopover(d *document) {
	if d == nil || !d.commentsPopoverOpen {
		return
	}
	d.commentsPopoverOpen = false
	d.commentsPopoverThreadID = ""
	d.commentsPopoverBlockID = ""
	if d.commentsComposing {
		d.commentsComposing = false
		d.commentsDraftFocus = false
		d.commentsDraftSel, d.commentsDraftTracker = nil, nil
		d.commentsDraftText = ""
	}
	d.commentsEditingThreadID = ""
	d.commentsEditingReplyID = ""
	d.commentsEditingText = ""
	if d.ed != nil {
		d.ed.Focus()
	}
	a.modelChanged()
}

func (a *App) toggleCommentsPanel() {
	d := a.doc
	if d == nil || !d.supportsComments() {
		return
	}
	if a.focus || a.library.open {
		a.focus = false
		a.clearLibraryState()
		a.moreMenuOpen = false
		a.peek = false
		a.peekLeave = time.Time{}
		d.commentsOpen = true
	} else {
		d.commentsOpen = !d.commentsOpen
	}
	if d.commentsOpen {
		a.qa.open = false
		d.commentsPopoverOpen = false
		d.commentsPopoverThreadID = ""
		d.commentsPopoverBlockID = ""
		if d.commentsFilter == "" {
			d.commentsFilter = "open"
		}
	}
	a.modelChanged()
}

func (a *App) setCommentsFilter(d *document, filter string) {
	if d == nil || (filter != "open" && filter != "resolved") {
		return
	}
	d.commentsFilter = filter
	d.commentsShowResolved = filter == "resolved"
	if d.comments != nil {
		d.comments.BumpOverlay()
	}
	a.modelChanged()
}

func (a *App) toggleResolvedCardExpand(d *document, threadID string) {
	if d == nil {
		return
	}
	if d.commentsExpandedResolved == nil {
		d.commentsExpandedResolved = make(map[string]bool)
	}
	d.commentsExpandedResolved[threadID] = !d.commentsExpandedResolved[threadID]
	d.commentsActiveID = threadID
	a.modelChanged()
}

func (a *App) commentsOverlayGen(d *document) uint64 {
	if d == nil || d.comments == nil {
		return 0
	}
	return d.comments.OverlayGen
}

func (a *App) commentCounts(d *document) (openCount, resolvedCount int) {
	if d == nil || d.comments == nil {
		return 0, 0
	}
	return d.comments.Counts()
}

func (a *App) visibleThreadIDs(d *document) []string {
	if d == nil || d.comments == nil {
		return nil
	}
	wantResolved := d.commentsFilter == "resolved"
	ids := make([]string, 0, len(d.comments.Threads))
	for _, th := range d.comments.Threads {
		isResolved := th.Status == comments.StatusResolved
		if isResolved != wantResolved {
			continue
		}
		ids = append(ids, th.ID)
	}
	return ids
}

func (a *App) blockThreads(d *document, ownerID string) []comments.Thread {
	if d == nil || d.comments == nil || d.ed == nil || ownerID == "" {
		return nil
	}
	showResolved := d.commentsFilter == "resolved" || d.commentsShowResolved
	var out []comments.Thread
	for _, th := range d.comments.Threads {
		if th.Status == comments.StatusResolved && !showResolved {
			continue
		}
		if th.Anchor.Status != comments.AnchorAttached {
			continue
		}
		lf, ok := d.ed.Engine.LeafByID(th.Anchor.BlockID)
		if !ok {
			continue
		}
		owner := lf.Owner
		if owner == "" {
			owner = lf.Block.ID
		}
		if owner == ownerID {
			out = append(out, th)
		}
	}
	return out
}

func (a *App) findThread(d *document, threadID string) (comments.Thread, bool) {
	if d == nil || d.comments == nil {
		return comments.Thread{}, false
	}
	for _, th := range d.comments.Threads {
		if th.ID == threadID {
			return th, true
		}
	}
	return comments.Thread{}, false
}

func formatCommentTime(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	diff := now.Sub(t)
	if diff < time.Minute {
		return i18n.T("刚刚")
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh", int(diff.Hours()))
	}
	if diff < 48*time.Hour {
		return fmt.Sprintf("%dd", int(diff.Hours()/24))
	}
	return t.Local().Format("01-02")
}

func commentAuthorDisplay(reply comments.Reply) string {
	author := strings.TrimSpace(reply.Author)
	if reply.Source == "mcp" || reply.Source == "cli" {
		prefix := "Agent"
		if reply.Source == "cli" {
			prefix = "CLI"
		}
		if author == "" || author == "agent" {
			return prefix
		}
		return prefix + " · " + author
	}
	switch strings.TrimSpace(author) {
	case "", "me":
		return i18n.T("我")
	case "agent":
		return "Agent"
	default:
		return author
	}
}

func commentAvatarColors(author string, pal commentPalette) (bg, ink styleColorAlias, glyph string) {
	switch strings.TrimSpace(strings.ToLower(author)) {
	case "", "me":
		return pal.avatarMeBg, pal.avatarMeInk, i18n.T("我")
	case "agent", "ai":
		return pal.avatarAgentBg, pal.avatarAgentInk, "AI"
	default:
		r, _ := utf8.DecodeRuneInString(strings.TrimSpace(author))
		g := strings.ToUpper(string(r))
		if g == "" {
			g = "?"
		}
		return pal.avatarOtherBg, pal.avatarOtherInk, g
	}
}

type styleColorAlias = s.Color

func commentAvatar(author string, pal commentPalette) {
	role := strings.TrimSpace(strings.ToLower(author))
	if role == "agent" || role == "ai" {
		if bmp := homeBeaverBitmap(); bmp != nil {
			ui.Box().Style(
				s.Width(20), s.Height(20), s.Radius(10), s.NoShrink(true),
				s.Background(pal.avatarAgentBg), s.BorderWidth(0.5), s.BorderColor(pal.cardBorder),
				s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.End),
			).Children(func() {
				ui.Image(bmp).Style(s.Width(19), s.Height(16))
			})
			return
		}
	}
	bg, ink, glyph := commentAvatarColors(author, pal)
	size := float32(10)
	if len([]rune(glyph)) > 1 {
		size = 8.5
	}
	ui.Box().Style(
		s.Width(20), s.Height(20), s.Radius(10), s.NoShrink(true),
		s.Background(bg), s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Text(glyph).Style(s.FontSize(size), s.FontWeight(600), s.TextColor(ink), s.NoWrap(true))
	})
}

// commentComposerRow renders the Plate CommentCreateForm-style input row:
// 20px avatar on the left + rounded input container with an embedded circular
// ArrowUp send button on the bottom-right.
func (a *App) commentComposerRow(d *document, key, placeholder string, buf *string, autoFocus bool, onSubmit, onCancel func(), pal commentPalette) {
	ui.Row().Key(key).Style(s.Gap(8), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Padding(6, 0, 0, 0), s.NoShrink(true)).Children(func() {
			commentAvatar("me", pal)
		})
		ui.Row().Key(key+":box").Style(
			s.Grow(1), s.MinWidth(0), s.Radius(10),
			s.Background(pal.inputBg), s.BorderWidth(1), s.BorderColor(pal.inputBorder),
			s.Padding(4, 4, 4, 9), s.Gap(6), s.Align(s.End),
		).Children(func() {
			in := a.textArea(buf).Lines(1, 5).Placeholder(placeholder)
			in.Label(placeholder)
			in.Style(
				s.Grow(1), s.MinWidth(0), s.MinHeight(22),
				s.Background(s.Transparent), s.BorderWidth(0),
				s.Padding(2, 0, 2, 0), s.FontSize(12.5), s.TextColor(pal.text),
			)
			if autoFocus {
				in.AutoFocus()
			}
			in.OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEscape && onCancel != nil {
					onCancel()
					return true
				}
				if k.Key == ui.KeyEnter && k.Mods == 0 && !in.Composing() {
					onSubmit()
					return true
				}
				return false
			})

			ui.DynamicOn(func() bool {
				a.watchModel()
				return strings.TrimSpace(*buf) != ""
			}, func(canSend bool) {
				bg := pal.sendMutedBg
				ink := pal.sendMutedInk
				if canSend {
					bg = pal.accent
					ink = pal.onAccent
				}
				btn := ui.ButtonBase().Key(key+":send").Label(i18n.T("发送")).Tooltip(i18n.T("发送 (Enter)")).
					Disabled(!canSend).
					Style(
						s.Width(24), s.Height(24), s.Radius(12), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center), s.Background(bg),
					)
				if canSend {
					btn.Style(s.Cursor(s.CursorPointer))
				}
				btn.OnClick(onSubmit)
				btn.Children(func() {
					ui.Icon(iconArrowUp).Style(s.FontSize(13), s.TextColor(ink))
				})
			})
		})
	})
}

func (a *App) commentDraftCard(d *document, pal commentPalette, inPopover bool) {
	quote := ""
	if d.commentsDraftSel != nil {
		sel := *d.commentsDraftSel
		quote = sel.Quote
		if quote == "" && d.ed != nil && d.ed.Engine != nil {
			if leaf, ok := d.ed.Engine.LeafByID(sel.BlockID); ok {
				quote = comments.SliceUTF16(leaf.Block.Text(), sel.Start, sel.End)
			}
		}
	}
	pad := float32(12)
	if inPopover {
		pad = 14
	}
	card := ui.Column().Key("comment-draft-card").Style(
		s.Padding(pad), s.Gap(10),
	)
	if !inPopover {
		card.Style(
			s.Radius(12), s.Background(pal.cardActiveBg),
			s.BorderWidth(1), s.BorderColor(pal.cardActiveRim),
		)
	}
	card.Children(func() {
		if quote != "" {
			ui.Row().Style(
				s.Padding(1, 0, 1, 8), s.BorderWidth(0, 0, 0, 2), s.BorderColor(pal.quoteBar),
			).Children(func() {
				ui.Text(quote).Style(s.FontSize(12), s.TextColor(pal.quoteText), s.MaxLines(2))
			})
		}
		focusNow := d.commentsDraftFocus
		d.commentsDraftFocus = false
		a.commentComposerRow(
			d,
			"comment-draft",
			i18n.T("添加批注…"),
			&d.commentsDraftText,
			focusNow,
			func() { a.submitCommentDraft(d) },
			func() { a.cancelCommentDraft(d) },
			pal,
		)
	})
}

func (a *App) commentThreadView(d *document, threadID string, inPopover bool, pal commentPalette) {
	c := ui.Current()
	ui.DynamicOn(func() bool {
		a.watchModel()
		th, ok := a.findThread(d, threadID)
		if !ok {
			return false
		}
		return !inPopover && th.Status == comments.StatusResolved && !d.commentsExpandedResolved[threadID]
	}, func(collapsed bool) {
		th, ok := a.findThread(d, threadID)
		if !ok {
			return
		}
		if collapsed {
			row := ui.Row().Key("comment-collapsed:"+threadID).Style(
				s.Padding(9, 10), s.Radius(10), s.Gap(8), s.Align(s.Center),
				s.Background(pal.resolvedBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg)),
			).OnClick(func() {
				a.toggleResolvedCardExpand(d, threadID)
			})
			row.Children(func() {
				ui.Box().Style(
					s.Width(16), s.Height(16), s.Radius(8), s.NoShrink(true),
					s.Background(pal.resolvedBadge), s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Icon(iconCheck).Style(s.FontSize(10), s.TextColor(pal.resolvedInk))
				})
				qText := th.Anchor.Quote
				if qText == "" && len(th.Replies) > 0 {
					qText = th.Replies[0].Body
				}
				ui.Text(qText).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(pal.subtle))
				if len(th.Replies) > 0 {
					ui.Textf("%d", len(th.Replies)).Style(s.FontSize(11), s.TextColor(pal.muted), s.NoWrap(true))
				}
				reopenBtn := ui.ButtonBase().Key("comment-reopen-mini:"+threadID).
					Label(i18n.T("重新打开")).Tooltip(i18n.T("重新打开")).
					Style(
						s.Width(22), s.Height(22), s.Radius(6), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(pal.hoverBg)),
					).OnClick(func() {
					a.toggleResolveComment(d, threadID)
				})
				reopenBtn.Children(func() {
					ui.Icon(iconRotateCcw).Style(s.FontSize(12), s.TextColor(pal.muted))
				})
			})
			return
		}

		card := ui.Column().Key("comment-card:" + threadID).Style(s.Gap(2))
		if inPopover {
			card.Style(s.Padding(12, 14))
		} else {
			card.Style(s.Padding(11, 11, 10, 11), s.Radius(12), s.BorderWidth(1))
			applyCardColors := func(isActive bool) {
				if isActive {
					card.Style(s.Background(pal.cardActiveBg), s.BorderColor(pal.cardActiveRim))
				} else {
					card.Style(s.Background(pal.cardBg), s.BorderColor(pal.cardBorder))
				}
			}
			applyCardColors(d.commentsActiveID == threadID)
			ui.Watch(func() bool { a.watchModel(); return d.commentsActiveID == threadID }, func(isActive, _ bool) {
				applyCardColors(isActive)
			})
			card.OnClick(func() {
				if d.commentsActiveID != threadID {
					a.selectCommentThread(d, threadID)
				}
			})
		}
		card.OnHover(func(in bool) {
			if in {
				if d.commentsHoverID != threadID {
					d.commentsHoverID = threadID
					a.modelChanged()
				}
			} else if d.commentsHoverID == threadID {
				d.commentsHoverID = ""
				a.modelChanged()
			}
		})

		type threadBodyKey struct {
			exists     bool
			status     comments.ThreadStatus
			anchorStat comments.AnchorStatus
			quote      string
			replies    int
			updated    int64
			pending    bool
			editReply  string
			showReply  bool
		}
		buf := d.replyBufFor(threadID)
		card.Children(func() {
			ui.DynamicOn(func() threadBodyKey {
				a.watchModel()
				cur, exists := a.findThread(d, threadID)
				if !exists {
					return threadBodyKey{}
				}
				editReply := ""
				if d.commentsEditingThreadID == cur.ID {
					editReply = d.commentsEditingReplyID
				}
				showReply := cur.Status != comments.StatusResolved && (inPopover || d.commentsActiveID == threadID || strings.TrimSpace(*buf) != "")
				return threadBodyKey{
					exists:     true,
					status:     cur.Status,
					anchorStat: cur.Anchor.Status,
					quote:      cur.Anchor.Quote,
					replies:    len(cur.Replies),
					updated:    cur.UpdatedAt.UnixNano(),
					pending:    cur.Pending,
					editReply:  editReply,
					showReply:  showReply,
				}
			}, func(bk threadBodyKey) {
				if !bk.exists {
					return
				}
				cur, exists := a.findThread(d, threadID)
				if !exists {
					return
				}
				isResolved := cur.Status == comments.StatusResolved
				for idx, r := range cur.Replies {
					reply := r
					isFirst := idx == 0
					isLast := idx == len(cur.Replies)-1
					isEditing := d.commentsEditingThreadID == cur.ID && d.commentsEditingReplyID == reply.ID

					ui.Column().Key("comment-reply:" + reply.ID).Style(s.Gap(0)).Children(func() {
						// Author header row.
						ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinHeight(22)).Children(func() {
							if reply.Source == "mcp" || reply.Source == "cli" {
								commentAvatar("agent", pal)
							} else {
								commentAvatar(reply.Author, pal)
							}
							ui.Text(commentAuthorDisplay(reply)).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(pal.text), s.NoWrap(true))
							ui.Text(formatCommentTime(reply.CreatedAt, c.Now())).Style(s.FontSize(11), s.TextColor(pal.muted), s.NoWrap(true))
							if reply.Edited {
								label := i18n.T("(已编辑)")
								if reply.EditedSource == "mcp" || reply.EditedSource == "cli" {
									label = i18n.T("(由 Agent 编辑)")
								}
								ui.Text(label).Style(s.FontSize(10.5), s.TextColor(pal.muted), s.NoWrap(true))
							}
							if isFirst && isResolved {
								ui.Box().Style(s.Padding(1, 6), s.Radius(4), s.Background(pal.resolvedBadge)).Children(func() {
									ui.Text(i18n.T("已解决")).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(pal.resolvedInk), s.NoWrap(true))
								})
							}
							ui.Spacer()
							if isFirst {
								resTip := i18n.T("解决")
								resIcon := iconCheck
								if isResolved {
									resTip = i18n.T("重新打开")
									resIcon = iconRotateCcw
								}
								ui.ButtonBase().Key("comment-resolve:"+cur.ID).Label(resTip).Tooltip(resTip).Style(
									s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
									s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg)),
								).OnClick(func() {
									a.toggleResolveComment(d, cur.ID)
								}).Children(func() {
									ui.Icon(resIcon).Style(s.FontSize(13), s.TextColor(pal.subtle))
								})
							}
							moreBtn := a.menuButton(func(m *editor.PopupMenu) {
								menuItem(m, iconPencil, i18n.T("编辑评论")).OnClick(func() {
									a.startEditComment(d, cur.ID, reply.ID, reply.Body)
								})
								delLabel := i18n.T("删除评论")
								if len(cur.Replies) <= 1 || isFirst {
									delLabel = i18n.T("删除批注")
								}
								menuDangerItem(m, iconTrash, delLabel).OnClick(func() {
									a.deleteCommentReply(d, cur.ID, reply.ID)
								})
							})
							moreBtn.Key("comment-more:"+reply.ID).Label(i18n.T("更多操作")).Tooltip(i18n.T("更多操作")).Style(
								s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
								s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg)),
							).Children(func() {
								ui.Icon(iconEllipsis).Style(s.FontSize(13), s.TextColor(pal.muted))
							})
						})

						// Body block with Plate's vertical thread connector line aligned under the 20px avatar.
						ui.Row().Style(s.Gap(7), s.Align(s.Stretch)).Children(func() {
							ui.Column().Style(s.Width(20), s.NoShrink(true), s.Align(s.Center)).Children(func() {
								if !isLast || bk.showReply {
									ui.Box().Style(s.Width(1.5), s.Grow(1), s.MinHeight(10), s.Background(pal.threadLine), s.Margin(2, 0, 2, 0))
								}
							})
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(3, 0, 8, 0), s.Gap(5)).Children(func() {
								if isFirst {
									qText := cur.Anchor.Quote
									if qText == "" {
										qText = i18n.T("(无引用)")
									}
									ui.ButtonBase().Key("comment-locate:"+cur.ID).Style(
										s.Justify(s.Start), s.Padding(1, 2, 1, 8),
										s.BorderWidth(0, 0, 0, 2), s.BorderColor(pal.quoteBar),
										s.Cursor(s.CursorPointer),
									).OnClick(func() {
										a.selectCommentThread(d, cur.ID)
									}).Children(func() {
										ui.Text(qText).Style(s.FontSize(11.5), s.TextColor(pal.quoteText), s.MaxLines(2))
									})

									if cur.Anchor.Status != comments.AnchorAttached {
										badge := i18n.T("原文位置待确认")
										switch cur.Anchor.Status {
										case comments.AnchorDeleted:
											badge = i18n.T("原文已删除")
										case comments.AnchorAmbiguous:
											badge = i18n.T("存在多处匹配，位置待确认")
										}
										ui.Box().Style(s.Padding(2, 6), s.Radius(5), s.Background(pal.warnBg)).Children(func() {
											ui.Text(badge).Style(s.FontSize(10.5), s.TextColor(pal.warnText))
										})
									}
									if cur.Pending {
										ui.Text(i18n.T("待文档保存后落盘")).Style(s.FontSize(10.5), s.TextColor(pal.muted))
									}
								}

								if isEditing {
									ui.Column().Key("comment-edit-wrap:" + reply.ID).Style(s.Gap(6)).Children(func() {
										editIn := a.textArea(&d.commentsEditingText).Lines(1, 5).Placeholder(i18n.T("编辑批注…"))
										editIn.Style(
											s.Radius(8), s.Padding(6, 8), s.Background(pal.inputBg),
											s.BorderWidth(1), s.BorderColor(pal.inputFocusRim),
											s.FontSize(12.5), s.TextColor(pal.text),
										)
										if d.commentsEditingFocus {
											d.commentsEditingFocus = false
											editIn.AutoFocus()
										}
										editIn.OnKey(func(k ui.KeyEvent) bool {
											if k.Key == ui.KeyEscape {
												a.cancelEditComment(d)
												return true
											}
											if k.Key == ui.KeyEnter && k.Mods == 0 && !editIn.Composing() {
												a.saveEditComment(d)
												return true
											}
											return false
										})
										ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
											ui.ButtonBase().Key("comment-edit-cancel:"+reply.ID).Label(i18n.T("取消")).
												Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(pal.btnCancelBg), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
												OnClick(func() { a.cancelEditComment(d) }).
												Children(func() { ui.Icon(iconX).Style(s.FontSize(12), s.TextColor(pal.text)) })
											ui.ButtonBase().Key("comment-edit-save:"+reply.ID).Label(i18n.T("保存")).
												Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(pal.btnConfirmBg), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
												OnClick(func() { a.saveEditComment(d) }).
												Children(func() { ui.Icon(iconCheck).Style(s.FontSize(12), s.TextColor(pal.onAccent)) })
										})
									})
								} else {
									ui.Text(reply.Body).Style(s.FontSize(12.5), s.TextColor(pal.text))
								}
							})
						})
					})
				}
			})
			ui.Show(func() bool {
				a.watchModel()
				cur, exists := a.findThread(d, threadID)
				return exists && cur.Status != comments.StatusResolved && (inPopover || d.commentsActiveID == threadID || strings.TrimSpace(*buf) != "")
			}, func() {
				ui.Box().Style(s.Padding(2, 0, 0, 0)).Children(func() {
					a.commentComposerRow(
						d,
						"comment-reply-in:"+threadID,
						i18n.T("回复…"),
						buf,
						false,
						func() { a.replyComment(d, threadID) },
						nil,
						pal,
					)
				})
			})
		})
	})
}

// commentFloatingPopover renders Plate BlockDiscussion-style floating popover
// anchored near the active comment highlight, block badge, or new selection.
func (a *App) commentFloatingPopover(d *document) {
	if d == nil || !d.commentsPopoverOpen || d.commentsOpen {
		return
	}
	c := ui.Current()
	pal := commentColors(a.paperDark, a.look)
	winW, winH := c.Size().Peek().Width, c.Size().Peek().Height
	pw := min(commentsPopoverWidth, max(0, winW-24))

	anchor := d.commentsPopoverAnchor
	if anchor.W <= 0 && anchor.H <= 0 {
		anchor = ui.Rect{X: winW/2 - pw/2, Y: winH / 3, W: 40, H: 20}
	}
	px := max(12, min(winW-pw-12, anchor.X))
	// Prefer below the selection. On short windows use the larger side,
	// keeping the footer fixed and scrolling only the discussion.
	below := max(12, anchor.Y+anchor.H+8)
	above := max(12, winH-anchor.Y+8)
	desired := commentsPopoverMaxH
	if d.commentsComposing {
		desired = 140
	}
	top := below <= above || winH-below-12 >= desired
	offset := above
	if top {
		offset = below
	}
	offset = max(12, min(offset, winH-12-150))
	maxHeight := max(0, min(commentsPopoverMaxH, winH-offset-12))

	ui.Overlay(func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			a.closeCommentPopover(d)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).PassThrough(true).OnPressOutside(func() {
			a.closeCommentPopover(d)
		}).Children(func() {
			pop := ui.Column().Key("comment-floating-popover").Style(
				s.Position(s.Absolute), s.Left(px), s.Width(pw), s.MaxHeight(maxHeight),
				s.Radius(14), s.Background(pal.popoverBg),
				s.BorderWidth(1), s.BorderColor(pal.popoverBorder),
				s.Shadow(s.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: -4, Color: pal.popoverShadow}),
				s.Overflow(s.Clip),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
				s.Enter(s.Opacity(0.88), s.Scale(0.97), s.Y(4)),
			).KeepFocus()
			if top {
				pop.Style(s.Top(offset))
			} else {
				pop.Style(s.Bottom(offset))
			}
			pop.Children(func() {
				if d.commentsComposing {
					a.commentDraftCard(d, pal, true)
					return
				}
				var threadIDs []string
				if d.commentsPopoverThreadID != "" {
					if _, ok := a.findThread(d, d.commentsPopoverThreadID); ok {
						threadIDs = []string{d.commentsPopoverThreadID}
					}
				} else if d.commentsPopoverBlockID != "" {
					for _, th := range a.blockThreads(d, d.commentsPopoverBlockID) {
						threadIDs = append(threadIDs, th.ID)
					}
				}
				if len(threadIDs) == 0 {
					ui.Box().Style(s.Padding(16), s.Align(s.Center)).Children(func() {
						ui.Text(i18n.T("暂无批注")).Style(s.FontSize(12.5), s.TextColor(pal.muted))
					})
					return
				}
				ui.ScrollView().Key("comment-popover-scroll").Style(s.MaxHeight(max(0, maxHeight-38)), s.MinHeight(0)).Children(func() {
					ui.Column().Children(func() {
						for idx, id := range threadIDs {
							if idx > 0 {
								ui.Box().Style(s.Height(1), s.Background(pal.line))
							}
							a.commentThreadView(d, id, true, pal)
						}
					})
				})
				openCnt, resolvedCnt := a.commentCounts(d)
				total := openCnt + resolvedCnt
				ui.Row().Style(
					s.Height(34), s.NoShrink(true), s.Padding(0, 12), s.Align(s.Center),
					s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line),
				).Children(func() {
					ui.Textf(i18n.T("文档共 %d 条批注"), total).Style(s.FontSize(11), s.TextColor(pal.muted), s.Grow(1))
					allBtn := ui.ButtonBase().Key("comment-popover-open-panel").
						Style(s.Padding(3, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.hoverBg))).
						OnClick(func() {
							d.commentsPopoverOpen = false
							d.commentsPopoverThreadID = ""
							d.commentsPopoverBlockID = ""
							a.toggleCommentsPanel()
						})
					allBtn.Children(func() {
						ui.Text(i18n.T("在侧栏查看全部")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.accent))
					})
				})
			})
		})
	})
}

func (a *App) commentsPanelTargetWidth(winW, docked float32) float32 {
	avail := max(0, winW-docked)
	maxW := min(commentsPanelWidth, max(float32(240), avail-qaMinDocWidth))
	if maxW > avail {
		maxW = avail
	}
	return maxW
}

// commentsPanel renders the Arc/Zen right-side dock panel matching qaPanel's
// chrome (46px DragWindow header, rounded 10px card, segmented Open/Resolved tabs).
func (a *App) commentsPanel(d *document, targetW, shown func() float32) {
	c := ui.Current()
	t := c.Theme()
	pal := commentColors(a.paperDark, a.look)
	col := ui.Column().Key("comments-dock").Style(s.NoShrink(true), s.Overflow(s.Clip))
	col.Style(s.Width(shown)).Hidden(func() bool { return shown() < .5 }).Children(func() {
		if d == nil || !d.supportsComments() {
			return
		}
		bar := c.TitleBar().Get()
		caption := func() float32 { a.watchModel(); return a.captionWidth() }

		ui.Column().Key("comments-panel").Style(s.Width(func() float32 {
			a.watchModel()
			if caption() > 0 {
				return shown()
			}
			return targetW()
		}), s.Grow(1), s.MinHeight(0), s.Padding(0, 8, 8, 6)).Children(func() {
			header := ui.Row().Key("comments-head").Style(
				s.Height(max(bar.Height, 46)),
				s.PaddingStart(6),
				s.PaddingEnd(func() float32 { return c.TitleBar().Get().Right + min(shown(), caption()) }),
				s.Gap(6), s.Align(s.Center), s.Overflow(s.Clip),
			).DragWindow()
			header.Children(func() {
				ui.Icon(iconMessageSquareText).Style(s.FontSize(15), s.TextColor(s.Palette.Text.Alpha(0.75))).IgnoreInput(true)
				ui.Text(i18n.T("批注")).Style(s.FontWeight(600), s.NoWrap(true)).IgnoreInput(true)
				ui.Spacer()
				iconButton("comments-close", iconX, i18n.T("关闭批注栏"), i18n.T("关闭批注栏"), false).OnClick(func() {
					d.commentsOpen = false
					a.modelChanged()
				})
			})

			ui.Column().Key("comments-card").Style(
				s.Grow(1), s.MinHeight(0), s.Radius(10),
				s.Background(glass(t)),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.35)),
				s.Overflow(s.Clip),
			).Children(func() {
				// Segmented filter pill bar: 未解决 (N) | 已解决 (M)
				type commentsFilterKey struct {
					filter      string
					openCnt     int
					resolvedCnt int
				}
				ui.DynamicOn(func() commentsFilterKey {
					a.watchModel()
					openCnt, resolvedCnt := a.commentCounts(d)
					curFilter := d.commentsFilter
					if curFilter == "" {
						curFilter = "open"
					}
					return commentsFilterKey{
						filter:      curFilter,
						openCnt:     openCnt,
						resolvedCnt: resolvedCnt,
					}
				}, func(st commentsFilterKey) {
					ui.Box().Style(s.Padding(10, 12, 8, 12), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.line)).Children(func() {
						ui.Row().Style(
							s.Height(30), s.Padding(2.5), s.Gap(2), s.Radius(8.5),
							s.Background(pal.segTrack), s.BorderWidth(1), s.BorderColor(pal.segTrackBorder),
							s.Align(s.Stretch),
						).Children(func() {
							seg := func(id, label string, count int) {
								selected := st.filter == id
								btn := ui.ButtonBase().Key("comments-tab:"+id).Label(label).Style(
									s.Basis(0), s.Grow(1), s.MinWidth(0), s.Radius(6.5),
									s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
								)
								if selected {
									btn.Style(
										s.Background(pal.segActiveBg), s.BorderWidth(1), s.BorderColor(pal.segActiveRim),
										s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Color: pal.segShadow}),
									)
								} else {
									btn.Style(s.Hover(s.Background(pal.hoverBg)))
								}
								btn.OnClick(func() { a.setCommentsFilter(d, id) })
								btn.Children(func() {
									ink := pal.muted
									wt := 500
									if selected {
										ink = pal.text
										wt = 600
									}
									ui.Textf("%s (%d)", label, count).Style(s.FontSize(12), s.FontWeight(wt), s.TextColor(ink), s.NoWrap(true))
								})
							}
							seg("open", i18n.T("未解决"), st.openCnt)
							seg("resolved", i18n.T("已解决"), st.resolvedCnt)
						})
					})
				})

				ui.ScrollView().Key("comments-scroll").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Padding(10, 10, 14, 10), s.Gap(10)).Children(func() {
						ui.DynamicOn(func() *editor.CommentSelection {
							a.watchModel()
							if d.commentsComposing && !d.commentsPopoverOpen {
								return d.commentsDraftSel
							}
							return nil
						}, func(sel *editor.CommentSelection) {
							if sel != nil {
								a.commentDraftCard(d, pal, false)
							}
						})

						ui.Show(func() bool {
							a.watchModel()
							return d.commentsErr != nil
						}, func() {
							ui.Textf(i18n.T("批注同步异常：%v"), d.commentsErr).Style(s.FontSize(11.5), s.TextColor(pal.warnText))
						})

						idsSig := ui.NewMemoFunc(func() []string {
							a.watchModel()
							return append([]string(nil), a.visibleThreadIDs(d)...)
						}, func(a, b []string) bool {
							if len(a) != len(b) {
								return false
							}
							for i := range a {
								if a[i] != b[i] {
									return false
								}
							}
							return true
						})

						ui.For(idsSig, func(id string) string { return id }, func(threadID string) {
							a.commentThreadView(d, threadID, false, pal)
						})

						ui.DynamicOn(func() string {
							a.watchModel()
							if d.commentsComposing || len(a.visibleThreadIDs(d)) != 0 {
								return ""
							}
							if d.commentsFilter == "resolved" {
								return "resolved"
							}
							return "open"
						}, func(emptyKind string) {
							if emptyKind == "" {
								return
							}
							ui.Column().Style(s.Padding(44, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Icon(iconMessageSquareText).Style(s.FontSize(22), s.TextColor(pal.muted.Alpha(0.55)))
								emptyTitle := i18n.T("暂无未解决批注")
								emptyHint := i18n.T("选中正文文字后点击批注按钮即可添加")
								if emptyKind == "resolved" {
									emptyTitle = i18n.T("暂无已解决批注")
									emptyHint = i18n.T("解决批注后会归档在这里")
								}
								ui.Text(emptyTitle).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(pal.subtle))
								ui.Text(emptyHint).Style(s.FontSize(11.5), s.TextColor(pal.muted))
							})
						})
					})
				})
			})
		})
	})
}
