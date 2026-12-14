package comments

import (
	"slices"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
)

const maxAnchorHistory = 200

type anchorEntry struct {
	threadID string
	anchor   CommentAnchor
}

type historyPair struct {
	before []anchorEntry
	after  []anchorEntry
}

// SaveSnapshot captures the comment anchors and pending drafts aligned to a
// specific document save version, preventing async save races.
type SaveSnapshot struct {
	Digest        string
	SavedAnchors  map[string]CommentAnchor
	PromotedIDs   map[string]bool
	PendingCopies []Thread
}

// Session manages the in-memory comment threads for an open document,
// separating live-edited anchors from last-persisted anchors and keeping
// anchor position undo independent from thread replies and resolution status.
type Session struct {
	RelPath            string
	BaseDocumentDigest string
	CommentsRevision   uint64
	OverlayGen         uint64
	SaveFailed         bool
	Threads            []Thread
	DeletedIDs         map[string]bool

	// savedAnchors keeps the last persisted anchor per thread ID so replying or
	// resolving on a dirty document never writes unsaved anchor offsets to disk.
	savedAnchors map[string]CommentAnchor

	// previewBackup holds pre-IME anchors while an uncommitted TxPreview is active.
	previewBackup []anchorEntry

	// history maps document HistoryID -> before/after anchor snapshots.
	history      map[uint64]historyPair
	historyOrder []uint64
}

// NewSession constructs an empty or loaded Session.
func NewSession(relPath string, loaded *DocumentComments) *Session {
	s := &Session{
		RelPath:      NormalizeRelPath(relPath),
		savedAnchors: make(map[string]CommentAnchor),
		history:      make(map[uint64]historyPair),
		DeletedIDs:   make(map[string]bool),
		OverlayGen:   1,
	}
	if loaded != nil {
		s.BaseDocumentDigest = loaded.BaseDocumentDigest
		s.CommentsRevision = loaded.CommentsRevision
		s.Threads = make([]Thread, len(loaded.Threads))
		for i, th := range loaded.Threads {
			cp := th.Clone()
			s.Threads[i] = cp
			s.savedAnchors[cp.ID] = cp.Anchor
		}
	}
	return s
}

// BumpOverlay increments OverlayGen so retained UI observers refresh highlights.
func (s *Session) BumpOverlay() {
	s.OverlayGen++
}

// Counts returns open and resolved thread counts in the current session.
func (s *Session) Counts() (open, resolved int) {
	if s == nil {
		return 0, 0
	}
	for _, th := range s.Threads {
		if th.Status == StatusResolved {
			resolved++
		} else {
			open++
		}
	}
	return open, resolved
}

// CreateDraft adds a new comment thread to the session. When docDirty is true,
// the thread is marked Pending until the document save commits.
func (s *Session) CreateDraft(anchor CommentAnchor, author, body string, docDirty bool, now time.Time) Thread {
	id := NewID()
	th := Thread{
		ID:     id,
		Status: StatusOpen,
		Anchor: anchor,
		Replies: []Reply{{
			ID:        NewID(),
			Author:    author,
			Source:    "local",
			Body:      body,
			CreatedAt: now,
			UpdatedAt: now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
		Pending:   docDirty,
	}
	s.Threads = append(s.Threads, th)
	if !docDirty {
		s.savedAnchors[id] = anchor
	}
	s.OverlayGen++
	return th
}

// ApplyTx updates live thread anchors in response to a document.TxEvent.
// It never rolls back replies or thread resolution status on Undo/Redo.
func (s *Session) ApplyTx(ev document.TxEvent) {
	if len(s.Threads) == 0 {
		return
	}
	switch ev.Kind {
	case document.TxPreview:
		if s.previewBackup == nil {
			s.previewBackup = s.captureAllAnchors()
		}
		if ev.LeafID != "" {
			for i := range s.Threads {
				if s.Threads[i].Anchor.BlockID == ev.LeafID {
					if ev.HasEditRange {
						s.Threads[i].Anchor = ShiftAnchorOnLeafEditRange(s.Threads[i].Anchor, ev.EditStart, ev.EditEnd, ev.InsertLen, ev.AfterText)
					} else {
						s.Threads[i].Anchor = ShiftAnchorOnLeafEdit(s.Threads[i].Anchor, ev.BeforeText, ev.AfterText)
					}
				}
			}
			s.OverlayGen++
		}

	case document.TxCancel:
		if s.previewBackup != nil {
			s.restoreAnchors(s.previewBackup, nil)
			s.previewBackup = nil
			s.OverlayGen++
		}

	case document.TxCommit:
		// Restore pre-preview anchors first so the commit diff applies cleanly
		// against the pre-composition baseline (ev.BeforeText).
		if s.previewBackup != nil {
			s.restoreAnchors(s.previewBackup, nil)
			s.previewBackup = nil
		}
		before := s.captureAllAnchors()
		if ev.AfterDoc != nil {
			s.applyStructuralTx(ev.BeforeDoc, ev.AfterDoc, nil)
		} else if ev.LeafID != "" {
			for i := range s.Threads {
				if s.Threads[i].Anchor.BlockID == ev.LeafID {
					if ev.HasEditRange {
						s.Threads[i].Anchor = ShiftAnchorOnLeafEditRange(s.Threads[i].Anchor, ev.EditStart, ev.EditEnd, ev.InsertLen, ev.AfterText)
					} else {
						s.Threads[i].Anchor = ShiftAnchorOnLeafEdit(s.Threads[i].Anchor, ev.BeforeText, ev.AfterText)
					}
				}
			}
		}
		after := s.captureAllAnchors()
		if ev.HistoryID != 0 {
			s.recordHistory(ev.HistoryID, historyPair{before: before, after: after})
		}
		s.OverlayGen++

	case document.TxUndo, document.TxRedo:
		s.previewBackup = nil
		// Threads created after the original edit need both sides of the
		// history entry too. An inverse diff alone cannot revive deleted text.
		pair := s.history[ev.HistoryID]
		target := pair.before
		if ev.Kind == document.TxRedo {
			target = pair.after
		}
		current := s.captureAllAnchors()
		covered := s.restoreAnchors(target, nil)
		if len(covered) < len(s.Threads) {
			s.shiftUncoveredThreads(ev, covered)
			if ev.HistoryID != 0 {
				next := s.captureAllAnchors()
				if ev.Kind == document.TxUndo {
					current, next = next, current
				}
				s.recordHistory(ev.HistoryID, historyPair{before: current, after: next})
			}
		}
		s.OverlayGen++

	case document.TxReplaceDocument:
		s.previewBackup = nil
		if ev.AfterDoc != nil {
			s.rebindAll(ev.AfterDoc)
			s.OverlayGen++
		}
	}
}

func (s *Session) shiftUncoveredThreads(ev document.TxEvent, covered map[string]bool) {
	if ev.AfterDoc != nil {
		s.applyStructuralTx(ev.BeforeDoc, ev.AfterDoc, covered)
		return
	}
	if ev.LeafID != "" {
		for i := range s.Threads {
			if covered != nil && covered[s.Threads[i].ID] {
				continue
			}
			if s.Threads[i].Anchor.BlockID == ev.LeafID {
				if ev.HasEditRange {
					s.Threads[i].Anchor = ShiftAnchorOnLeafEditRange(s.Threads[i].Anchor, ev.EditStart, ev.EditEnd, ev.InsertLen, ev.AfterText)
				} else {
					s.Threads[i].Anchor = ShiftAnchorOnLeafEdit(s.Threads[i].Anchor, ev.BeforeText, ev.AfterText)
				}
			}
		}
	}
}

func (s *Session) applyStructuralTx(beforeDoc, afterDoc *document.Document, skip map[string]bool) {
	if afterDoc == nil {
		return
	}
	beforeByID := make(map[string]string)
	if beforeDoc != nil {
		for _, lf := range beforeDoc.Leaves() {
			beforeByID[lf.Block.ID] = lf.Block.Text()
		}
	}
	unchanged := make(map[string]bool)
	afterByID := make(map[string]string)
	for _, lf := range afterDoc.Leaves() {
		afterByID[lf.Block.ID] = lf.Block.Text()
		if old, ok := beforeByID[lf.Block.ID]; ok && old == afterByID[lf.Block.ID] {
			unchanged[lf.Block.ID] = true
		}
	}

	for i := range s.Threads {
		if skip != nil && skip[s.Threads[i].ID] {
			continue
		}
		a := s.Threads[i].Anchor
		if a.Status == AnchorDeleted || a.Status == AnchorMissing || a.Status == AnchorAmbiguous {
			continue
		}
		afterText, stillExists := afterByID[a.BlockID]
		if stillExists {
			beforeText, hadBefore := beforeByID[a.BlockID]
			if hadBefore && beforeText == afterText {
				continue
			}
			if hadBefore {
				shifted := ShiftAnchorOnLeafEdit(a, beforeText, afterText)
				if shifted.Status == AnchorAttached {
					s.Threads[i].Anchor = shifted
					continue
				}
			}
		}
		rebound := rebindAnchor(afterDoc, a, unchanged)
		if rebound.Status == AnchorMissing {
			rebound.Status = AnchorDeleted
		}
		s.Threads[i].Anchor = rebound
	}
}

func (s *Session) rebindAll(doc *document.Document) {
	for i := range s.Threads {
		s.Threads[i].Anchor = RebindAnchor(doc, s.Threads[i].Anchor)
	}
}

// RebindFromDisk rebinds all anchors against a freshly loaded clean document.
func (s *Session) RebindFromDisk(doc *document.Document) {
	s.rebindAll(doc)
	for i := range s.Threads {
		if !s.Threads[i].Pending {
			s.savedAnchors[s.Threads[i].ID] = s.Threads[i].Anchor
		}
	}
	s.OverlayGen++
}

// MergeFromDisk incrementally merges disk threads into the existing Session,
// preserving undo history, Pending drafts, and unsaved live anchors when docDirty.
func (s *Session) MergeFromDisk(loaded *DocumentComments, liveDoc *document.Document, docDirty bool) {
	if loaded == nil {
		return
	}
	s.BaseDocumentDigest = loaded.BaseDocumentDigest
	s.CommentsRevision = loaded.CommentsRevision

	liveByID := make(map[string]Thread, len(s.Threads))
	for _, th := range s.Threads {
		liveByID[th.ID] = th
	}

	merged := make([]Thread, 0, len(loaded.Threads)+2)
	seen := make(map[string]bool, len(loaded.Threads))
	for _, diskTh := range loaded.Threads {
		if s.DeletedIDs[diskTh.ID] {
			continue
		}
		seen[diskTh.ID] = true
		cp := diskTh.Clone()
		s.savedAnchors[cp.ID] = cp.Anchor
		if existing, ok := liveByID[cp.ID]; ok && (docDirty || s.previewBackup != nil || s.SaveFailed) {
			// Keep the live in-memory anchor when the document has unsaved edits.
			cp.Anchor = existing.Anchor
		} else if liveDoc != nil {
			cp.Anchor = RebindAnchor(liveDoc, cp.Anchor)
			if !docDirty {
				s.savedAnchors[cp.ID] = cp.Anchor
			}
		}
		merged = append(merged, cp)
	}
	for _, th := range s.Threads {
		if th.Pending && !seen[th.ID] {
			merged = append(merged, th)
		}
	}
	s.Threads = merged
	s.OverlayGen++
}

// CaptureSaveSnapshot captures the comment state corresponding to the document
// snapshot currently being saved (without mutating live state).
func (s *Session) CaptureSaveSnapshot(savedDoc *document.Document, digest string) SaveSnapshot {
	snap := SaveSnapshot{
		Digest:       digest,
		SavedAnchors: make(map[string]CommentAnchor, len(s.Threads)),
		PromotedIDs:  make(map[string]bool),
	}
	// Autosave serializes the committed model, never the IME preview.
	committed := make(map[string]CommentAnchor, len(s.previewBackup))
	for _, entry := range s.previewBackup {
		committed[entry.threadID] = entry.anchor
	}
	for _, th := range s.Threads {
		anchor, ok := committed[th.ID]
		if !ok {
			anchor = th.Anchor
		}
		if savedDoc != nil {
			anchor = RebindAnchor(savedDoc, anchor)
		}
		snap.SavedAnchors[th.ID] = anchor
		if th.Pending {
			cp := th.Clone()
			cp.Anchor = anchor
			cp.Pending = false
			snap.PromotedIDs[cp.ID] = true
			snap.PendingCopies = append(snap.PendingCopies, cp)
		}
	}
	return snap
}

// LiveThreadsForSave builds the latest thread copies for PromotedIDs using
// frozen anchors from snap while taking the newest replies/status from live
// memory and skipping threads deleted after snap was captured.
func (s *Session) LiveThreadsForSave(snap SaveSnapshot) []Thread {
	byID := make(map[string]Thread, len(s.Threads))
	for _, th := range s.Threads {
		byID[th.ID] = th
	}
	var out []Thread
	for _, copyTh := range snap.PendingCopies {
		if s.DeletedIDs[copyTh.ID] {
			continue
		}
		if liveTh, ok := byID[copyTh.ID]; ok {
			merged := liveTh.Clone()
			if a, ok := snap.SavedAnchors[copyTh.ID]; ok {
				merged.Anchor = a
			}
			merged.Pending = false
			out = append(out, merged)
		}
	}
	return out
}

// MarkDeleted records a thread tombstone so an in-flight save cannot resurrect it.
func (s *Session) MarkDeleted(threadID string) {
	if s.DeletedIDs == nil {
		s.DeletedIDs = make(map[string]bool)
	}
	s.DeletedIDs[threadID] = true
}

// ClearDeleted removes a thread tombstone once disk deletion is confirmed.
func (s *Session) ClearDeleted(threadID string) {
	delete(s.DeletedIDs, threadID)
}

// AcknowledgeSave updates persisted anchor records after a document save's
// comments.Update succeeds, leaving any newer live edits or later Pending drafts intact.
func (s *Session) AcknowledgeSave(snap SaveSnapshot, newRev uint64) {
	s.BaseDocumentDigest = snap.Digest
	s.CommentsRevision = newRev
	for id, a := range snap.SavedAnchors {
		s.savedAnchors[id] = a
	}
	for i := range s.Threads {
		if snap.PromotedIDs[s.Threads[i].ID] {
			s.Threads[i].Pending = false
		}
	}
	s.SaveFailed = false
	s.OverlayGen++
}

// HasPending returns whether any thread is still waiting for document save.
func (s *Session) HasPending() bool {
	if s.SaveFailed {
		return true
	}
	for _, th := range s.Threads {
		if th.Pending {
			return true
		}
	}
	return false
}

// PersistedAnchor returns the last persisted anchor for threadID, or its current anchor.
func (s *Session) PersistedAnchor(threadID string) (CommentAnchor, bool) {
	a, ok := s.savedAnchors[threadID]
	return a, ok
}

// SetSavedAnchor updates savedAnchors for a thread when a clean save occurs.
func (s *Session) SetSavedAnchor(threadID string, a CommentAnchor) {
	s.savedAnchors[threadID] = a
}

// DiscardPending removes all Pending draft threads created on unsaved edits
// and restores persisted anchors from savedAnchors.
func (s *Session) DiscardPending() {
	kept := s.Threads[:0]
	for _, th := range s.Threads {
		if th.Pending {
			continue
		}
		if saved, ok := s.savedAnchors[th.ID]; ok {
			th.Anchor = saved
		}
		kept = append(kept, th)
	}
	s.Threads = slices.Clip(kept)
	s.SaveFailed = false
	s.OverlayGen++
}

func (s *Session) captureAllAnchors() []anchorEntry {
	out := make([]anchorEntry, len(s.Threads))
	for i := range s.Threads {
		out[i] = anchorEntry{threadID: s.Threads[i].ID, anchor: s.Threads[i].Anchor}
	}
	return out
}

func (s *Session) restoreAnchors(entries []anchorEntry, skip map[string]bool) map[string]bool {
	byID := make(map[string]CommentAnchor, len(entries))
	for _, e := range entries {
		byID[e.threadID] = e.anchor
	}
	covered := make(map[string]bool, len(entries))
	for i := range s.Threads {
		if skip != nil && skip[s.Threads[i].ID] {
			continue
		}
		if a, ok := byID[s.Threads[i].ID]; ok {
			s.Threads[i].Anchor = a
			covered[s.Threads[i].ID] = true
		}
	}
	return covered
}

func (s *Session) recordHistory(histID uint64, pair historyPair) {
	if _, exists := s.history[histID]; !exists {
		s.historyOrder = append(s.historyOrder, histID)
	}
	s.history[histID] = pair
	for len(s.historyOrder) > maxAnchorHistory {
		oldest := s.historyOrder[0]
		s.historyOrder = s.historyOrder[1:]
		delete(s.history, oldest)
	}
}
