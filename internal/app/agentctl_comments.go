package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

const (
	maxCommentBodyBytes = 16 * 1024
	maxBatchThreadIDs   = 200
)

func normalizeControlCommentSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "cli":
		return "cli"
	default:
		return "mcp"
	}
}

func ensureCommentDocSupported(sp *space.Space, rel string) error {
	if sp == nil || sp.Root == "" {
		return errors.New("no active space")
	}
	if sp.IsExternal() {
		return errors.New("comments are not supported in External space")
	}
	if rel != "" {
		if !vault.IsDocument(rel) || vault.IsWhiteboard(rel) || vault.IsDatabase(rel) ||
			vault.IsPDF(rel) || vault.IsBook(rel) || vault.IsMDZ(rel) {
			return fmt.Errorf("comments are not supported for document type %q", rel)
		}
	}
	return nil
}

func (a *App) syncResidentComments(sp *space.Space, rel string) {
	if res := a.residentDocument(sp.ID, rel); res != nil {
		a.reloadDocCommentsFromDisk(res)
	}
}

// loadDiskDocModel parses the persisted document bytes directly from disk so the
// returned model always matches the computed BaseDocumentDigest (even when a
// resident document just saved in source mode before syncing back to d.ed).
func (a *App) loadDiskDocModel(sp *space.Space, rel string) (*model.Document, string, error) {
	full, err := vault.Resolve(sp.Root, rel)
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, "", err
	}
	digest := comments.DocumentDigest(raw)
	if strings.HasSuffix(strings.ToLower(rel), ".arcmd") {
		doc, decErr := model.Decode(string(raw))
		if decErr != nil {
			return nil, "", decErr
		}
		return doc, digest, nil
	}
	doc := editor.ImportMarkdown(string(raw))
	for i, leaf := range doc.Leaves() {
		leaf.Block.ID = markdownCommentBlockID(digest, i+1)
	}
	return doc, digest, nil
}

func (a *App) ctlDocCommentsList(raw []byte) (any, error) {
	var p struct {
		Space        string `json:"space"`
		Path         string `json:"path"`
		File         string `json:"file"`
		Status       string `json:"status"`
		AnchorStatus string `json:"anchorStatus"`
		Author       string `json:"author"`
		Limit        int    `json:"limit"`
		Offset       int    `json:"offset"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Limit < 0 || p.Offset < 0 {
		return nil, errors.New("limit and offset must be non-negative")
	}
	sp, err := a.resolveTargetSpace(p.Space)
	if err != nil {
		return nil, err
	}
	var rel string
	if strings.TrimSpace(p.Path) != "" || strings.TrimSpace(p.File) != "" {
		sp, rel, err = a.resolveDocForControl(p.Space, p.Path, p.File, false)
		if err != nil {
			return nil, err
		}
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	var st comments.ThreadStatus
	switch strings.ToLower(strings.TrimSpace(p.Status)) {
	case "", "all":
	case "open":
		st = comments.StatusOpen
	case "resolved":
		st = comments.StatusResolved
	default:
		return nil, fmt.Errorf("invalid status %q (use all, open, resolved)", p.Status)
	}
	var ast comments.AnchorStatus
	switch strings.ToLower(strings.TrimSpace(p.AnchorStatus)) {
	case "", "all":
	case "attached", "ambiguous", "missing", "deleted":
		ast = comments.AnchorStatus(strings.ToLower(strings.TrimSpace(p.AnchorStatus)))
	default:
		return nil, fmt.Errorf("invalid anchorStatus %q", p.AnchorStatus)
	}

	items, total, partialErrs, err := comments.ListSpaceWithErrors(sp.Root, comments.ListOptions{
		RelPath:      rel,
		Status:       st,
		AnchorStatus: ast,
		Author:       strings.TrimSpace(p.Author),
		Limit:        p.Limit,
		Offset:       p.Offset,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []comments.Summary{}
	}
	res := map[string]any{
		"space": sp.Name,
		"path":  rel,
		"total": total,
		"items": items,
	}
	if len(partialErrs) > 0 {
		res["errors"] = partialErrs
	}
	return res, nil
}

func (a *App) ctlDocCommentsRead(raw []byte) (any, error) {
	var p struct {
		Space    string `json:"space"`
		Path     string `json:"path"`
		File     string `json:"file"`
		ThreadID string `json:"threadId"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, errors.New("threadId is required")
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	dc, err := comments.Load(sp.Root, rel)
	if err != nil {
		return nil, err
	}
	for _, th := range dc.Threads {
		if th.ID == p.ThreadID {
			return map[string]any{
				"space":            sp.Name,
				"path":             rel,
				"commentsRevision": dc.CommentsRevision,
				"thread":           th,
			}, nil
		}
	}
	return nil, comments.ErrThreadNotFound
}

func (a *App) ctlDocCommentsCreate(raw []byte) (any, error) {
	var p struct {
		Space          string  `json:"space"`
		Path           string  `json:"path"`
		File           string  `json:"file"`
		Quote          string  `json:"quote"`
		Line           int     `json:"line"`
		BlockID        string  `json:"blockId"`
		Prefix         string  `json:"prefix"`
		Suffix         string  `json:"suffix"`
		Occurrence     int     `json:"occurrence"`
		Body           string  `json:"body"`
		Author         string  `json:"author"`
		Source         string  `json:"source"`
		ExpectedRev    *uint64 `json:"expectedRev"`
		IdempotencyKey string  `json:"idempotencyKey"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(p.Body)
	if body == "" {
		return nil, errors.New("body is required")
	}
	if len(body) > maxCommentBodyBytes {
		return nil, fmt.Errorf("body exceeds %d bytes limit", maxCommentBodyBytes)
	}
	if p.Quote == "" {
		return nil, errors.New("quote is required")
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}

	author := strings.TrimSpace(p.Author)
	if author == "" {
		author = "agent"
	}
	source := normalizeControlCommentSource(p.Source)
	fpRaw, _ := json.Marshal(struct {
		Quote      string `json:"quote"`
		Line       int    `json:"line"`
		BlockID    string `json:"blockId"`
		Prefix     string `json:"prefix"`
		Suffix     string `json:"suffix"`
		Occurrence int    `json:"occurrence"`
		Body       string `json:"body"`
		Author     string `json:"author"`
	}{p.Quote, p.Line, strings.TrimSpace(p.BlockID), p.Prefix, p.Suffix, p.Occurrence, body, author})
	reqFP := comments.DocumentDigest(fpRaw)

	// Fast-path idempotency check before checking dirty or re-matching quote,
	// so retries after document edits still return the original created thread.
	if p.IdempotencyKey != "" {
		existingDC, err := comments.Load(sp.Root, rel)
		if err != nil {
			return nil, err
		}
		id, found := existingDC.IdempotencyKeys[p.IdempotencyKey]
		if rec, ok := existingDC.IdempotencyRecords[p.IdempotencyKey]; ok {
			if rec.Op != "create" || rec.Fingerprint != reqFP {
				return nil, fmt.Errorf("%w: key %q", comments.ErrIdempotencyMismatch, p.IdempotencyKey)
			}
			id, found = rec.ResultID, true
		}
		if found {
			for _, th := range existingDC.Threads {
				if th.ID == id {
					return map[string]any{"space": sp.Name, "path": rel, "commentsRevision": existingDC.CommentsRevision, "thread": th}, nil
				}
			}
			return nil, comments.ErrReplayDeleted
		}
	}

	if res := a.residentDocument(sp.ID, rel); res != nil && res.dirty() {
		return nil, errors.New("document_dirty: document has unsaved edits; save before creating a comment via MCP")
	}
	doc, digest, err := a.loadDiskDocModel(sp, rel)
	if err != nil {
		return nil, err
	}
	anchor, cands, err := comments.FindTextAnchor(doc, comments.TextAnchorQuery{
		Quote:      p.Quote,
		BlockID:    strings.TrimSpace(p.BlockID),
		Line:       p.Line,
		Prefix:     p.Prefix,
		Suffix:     p.Suffix,
		Occurrence: p.Occurrence,
	})
	if err != nil {
		if len(cands) > 0 {
			candJSON, _ := json.Marshal(cands)
			return nil, fmt.Errorf("%w: candidates=%s", err, string(candJSON))
		}
		return nil, err
	}
	now := time.Now().UTC()
	var created comments.Thread
	dc, err := comments.UpdateIdempotentTyped(
		sp.Root, rel, p.ExpectedRev, p.IdempotencyKey, "create", reqFP,
		func(dc *comments.DocumentComments, existingID string) (bool, error) {
			for _, th := range dc.Threads {
				if th.ID == existingID {
					created = th
					return true, nil
				}
			}
			return false, comments.ErrReplayDeleted
		},
		func(dc *comments.DocumentComments) error {
			dc.BaseDocumentDigest = digest
			created = comments.Thread{
				ID:     comments.NewID(),
				Status: comments.StatusOpen,
				Anchor: anchor,
				Replies: []comments.Reply{{
					ID:        comments.NewID(),
					Author:    author,
					Source:    source,
					Body:      body,
					CreatedAt: now,
					UpdatedAt: now,
				}},
				CreatedAt: now,
				UpdatedAt: now,
			}
			dc.Threads = append(dc.Threads, created)
			comments.RecordIdempotencyTyped(dc, p.IdempotencyKey, "create", reqFP, created.ID)
			return nil
		},
	)
	if err != nil {
		return nil, err
	}
	a.syncResidentComments(sp, rel)
	return map[string]any{
		"space":            sp.Name,
		"path":             rel,
		"commentsRevision": dc.CommentsRevision,
		"thread":           created,
	}, nil
}

func (a *App) ctlDocCommentsReply(raw []byte) (any, error) {
	var p struct {
		Space          string  `json:"space"`
		Path           string  `json:"path"`
		File           string  `json:"file"`
		ThreadID       string  `json:"threadId"`
		Body           string  `json:"body"`
		Author         string  `json:"author"`
		Source         string  `json:"source"`
		ExpectedRev    *uint64 `json:"expectedRev"`
		IdempotencyKey string  `json:"idempotencyKey"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, errors.New("threadId is required")
	}
	body := strings.TrimSpace(p.Body)
	if body == "" {
		return nil, errors.New("body is required")
	}
	if len(body) > maxCommentBodyBytes {
		return nil, fmt.Errorf("body exceeds %d bytes limit", maxCommentBodyBytes)
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	author := strings.TrimSpace(p.Author)
	if author == "" {
		author = "agent"
	}
	source := normalizeControlCommentSource(p.Source)
	now := time.Now().UTC()
	replyFPRaw, _ := json.Marshal(struct {
		ThreadID string `json:"threadId"`
		Body     string `json:"body"`
		Author   string `json:"author"`
	}{p.ThreadID, body, author})
	replyFP := comments.DocumentDigest(replyFPRaw)
	var outThread comments.Thread
	var outReply comments.Reply
	dc, err := comments.UpdateIdempotentTyped(
		sp.Root, rel, p.ExpectedRev, p.IdempotencyKey, "reply", replyFP,
		func(dc *comments.DocumentComments, existingID string) (bool, error) {
			for _, th := range dc.Threads {
				if th.ID != p.ThreadID {
					continue
				}
				for _, r := range th.Replies {
					if r.ID == existingID {
						outReply = r
						outThread = th
						return true, nil
					}
				}
			}
			return false, comments.ErrReplayDeleted
		},
		func(dc *comments.DocumentComments) error {
			for i := range dc.Threads {
				if dc.Threads[i].ID != p.ThreadID {
					continue
				}
				outReply = comments.Reply{
					ID:        comments.NewID(),
					Author:    author,
					Source:    source,
					Body:      body,
					CreatedAt: now,
					UpdatedAt: now,
				}
				dc.Threads[i].Replies = append(dc.Threads[i].Replies, outReply)
				dc.Threads[i].UpdatedAt = now
				outThread = dc.Threads[i]
				comments.RecordIdempotencyTyped(dc, p.IdempotencyKey, "reply", replyFP, outReply.ID)
				return nil
			}
			return comments.ErrThreadNotFound
		},
	)
	if err != nil {
		return nil, err
	}
	a.syncResidentComments(sp, rel)
	return map[string]any{
		"space":            sp.Name,
		"path":             rel,
		"commentsRevision": dc.CommentsRevision,
		"thread":           outThread,
		"reply":            outReply,
	}, nil
}

func (a *App) ctlDocCommentsEdit(raw []byte) (any, error) {
	var p struct {
		Space       string  `json:"space"`
		Path        string  `json:"path"`
		File        string  `json:"file"`
		ThreadID    string  `json:"threadId"`
		ReplyID     string  `json:"replyId"`
		Body        string  `json:"body"`
		Source      string  `json:"source"`
		ExpectedRev *uint64 `json:"expectedRev"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, errors.New("threadId is required")
	}
	body := strings.TrimSpace(p.Body)
	if body == "" {
		return nil, errors.New("body is required")
	}
	if len(body) > maxCommentBodyBytes {
		return nil, fmt.Errorf("body exceeds %d bytes limit", maxCommentBodyBytes)
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var outThread comments.Thread
	dc, err := comments.UpdateWithOptions(sp.Root, rel, comments.UpdateOptions{ExpectedRev: p.ExpectedRev}, func(dc *comments.DocumentComments) (bool, error) {
		for i := range dc.Threads {
			if dc.Threads[i].ID != p.ThreadID {
				continue
			}
			if len(dc.Threads[i].Replies) == 0 {
				return false, comments.ErrReplyNotFound
			}
			targetIdx := -1
			if strings.TrimSpace(p.ReplyID) == "" {
				targetIdx = 0
			} else {
				for j := range dc.Threads[i].Replies {
					if dc.Threads[i].Replies[j].ID == p.ReplyID {
						targetIdx = j
						break
					}
				}
			}
			if targetIdx < 0 {
				return false, comments.ErrReplyNotFound
			}
			dc.Threads[i].Replies[targetIdx].Body = body
			dc.Threads[i].Replies[targetIdx].Edited = true
			dc.Threads[i].Replies[targetIdx].EditedSource = normalizeControlCommentSource(p.Source)
			dc.Threads[i].Replies[targetIdx].UpdatedAt = now
			dc.Threads[i].UpdatedAt = now
			outThread = dc.Threads[i]
			return true, nil
		}
		return false, comments.ErrThreadNotFound
	})
	if err != nil {
		return nil, err
	}
	a.syncResidentComments(sp, rel)
	return map[string]any{
		"space":            sp.Name,
		"path":             rel,
		"commentsRevision": dc.CommentsRevision,
		"thread":           outThread,
	}, nil
}

func (a *App) ctlDocCommentsResolve(raw []byte, reopen bool) (any, error) {
	var p struct {
		Space       string   `json:"space"`
		Path        string   `json:"path"`
		File        string   `json:"file"`
		ThreadID    string   `json:"threadId"`
		ThreadIDs   []string `json:"threadIds"`
		Author      string   `json:"author"`
		ExpectedRev *uint64  `json:"expectedRev"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	ids := append([]string(nil), p.ThreadIDs...)
	if strings.TrimSpace(p.ThreadID) != "" {
		ids = append(ids, strings.TrimSpace(p.ThreadID))
	}
	if len(ids) == 0 {
		return nil, errors.New("threadId or threadIds is required")
	}
	if len(ids) > maxBatchThreadIDs {
		return nil, fmt.Errorf("threadIds exceeds %d items limit", maxBatchThreadIDs)
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	actor := strings.TrimSpace(p.Author)
	if actor == "" {
		actor = "agent"
	}
	results, rev, err := comments.BatchResolve(sp.Root, rel, ids, reopen, actor, time.Now().UTC(), p.ExpectedRev)
	if err != nil {
		return nil, err
	}
	a.syncResidentComments(sp, rel)
	return map[string]any{
		"space":            sp.Name,
		"path":             rel,
		"commentsRevision": rev,
		"reopen":           reopen,
		"results":          results,
	}, nil
}

func (a *App) ctlDocCommentsDelete(raw []byte) (any, error) {
	var p struct {
		Space       string  `json:"space"`
		Path        string  `json:"path"`
		File        string  `json:"file"`
		ThreadID    string  `json:"threadId"`
		ReplyID     string  `json:"replyId"`
		ExpectedRev *uint64 `json:"expectedRev"`
	}
	if err := decodeParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, errors.New("threadId is required")
	}
	sp, rel, err := a.resolveDocForControl(p.Space, p.Path, p.File, true)
	if err != nil {
		return nil, err
	}
	if err := ensureCommentDocSupported(sp, rel); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	dc, err := comments.UpdateWithOptions(sp.Root, rel, comments.UpdateOptions{ExpectedRev: p.ExpectedRev}, func(dc *comments.DocumentComments) (bool, error) {
		for i := range dc.Threads {
			if dc.Threads[i].ID != p.ThreadID {
				continue
			}
			if strings.TrimSpace(p.ReplyID) == "" {
				dc.Threads = append(dc.Threads[:i], dc.Threads[i+1:]...)
				return true, nil
			}
			for j := range dc.Threads[i].Replies {
				if dc.Threads[i].Replies[j].ID == p.ReplyID {
					dc.Threads[i].Replies = append(dc.Threads[i].Replies[:j], dc.Threads[i].Replies[j+1:]...)
					if len(dc.Threads[i].Replies) == 0 {
						dc.Threads = append(dc.Threads[:i], dc.Threads[i+1:]...)
					} else {
						dc.Threads[i].UpdatedAt = now
					}
					return true, nil
				}
			}
			return false, comments.ErrReplyNotFound
		}
		return false, comments.ErrThreadNotFound
	})
	if err != nil {
		return nil, err
	}
	a.syncResidentComments(sp, rel)
	return map[string]any{
		"space":            sp.Name,
		"path":             rel,
		"commentsRevision": dc.CommentsRevision,
		"deleted":          true,
	}, nil
}
