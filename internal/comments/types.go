// Package comments owns ArcMD's sidecar comment threads, anchor tracking across
// document transactions, cross-process file locking, and text-anchor matching.
// It has no dependency on the window or UI toolkit.
package comments

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	SchemaVersion = 1
	Dir           = ".arcmd/comments"
)

type ThreadStatus string

const (
	StatusOpen     ThreadStatus = "open"
	StatusResolved ThreadStatus = "resolved"
)

type AnchorStatus string

const (
	AnchorAttached  AnchorStatus = "attached"
	AnchorAmbiguous AnchorStatus = "ambiguous"
	AnchorMissing   AnchorStatus = "missing"
	AnchorDeleted   AnchorStatus = "deleted"
)

var (
	ErrUnsupportedSchema   = errors.New("comments: unsupported schema version")
	ErrReplayDeleted       = errors.New("comments: original idempotent result was deleted")
	ErrCorruptSidecar      = errors.New("comments: corrupt sidecar file")
	ErrRevisionConflict    = errors.New("comments: revision conflict")
	ErrThreadNotFound      = errors.New("comments: thread not found")
	ErrReplyNotFound       = errors.New("comments: reply not found")
	ErrAmbiguousAnchor     = errors.New("comments: ambiguous text anchor")
	ErrAnchorNotFound      = errors.New("comments: anchor text not found")
	ErrInvalidAnchor       = errors.New("comments: invalid anchor range")
	ErrIdempotencyMismatch = errors.New("comments: idempotency key reused with different request")
)

// CommentAnchor binds a comment thread to a half-open UTF-16 range [Start, End)
// inside a single leaf block of a document.
type CommentAnchor struct {
	BlockID      string       `json:"blockId"`
	Line         int          `json:"line,omitempty"` // 1-based leaf index in the saved snapshot
	BlockExcerpt string       `json:"blockExcerpt,omitempty"`
	Start        int          `json:"start"`
	End          int          `json:"end"`
	Quote        string       `json:"quote"`
	Prefix       string       `json:"prefix,omitempty"`
	Suffix       string       `json:"suffix,omitempty"`
	Status       AnchorStatus `json:"status"`
}

// Reply represents one message inside a comment thread.
type Reply struct {
	Source       string    `json:"source,omitempty"` // "local" or "mcp", independent of the display name
	ID           string    `json:"id"`
	Author       string    `json:"author,omitempty"`
	Body         string    `json:"body"`
	Edited       bool      `json:"edited,omitempty"`
	EditedSource string    `json:"editedSource,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Thread represents a single discussion anchored to a document span.
type Thread struct {
	ID             string        `json:"id"`
	Status         ThreadStatus  `json:"status"`
	Anchor         CommentAnchor `json:"anchor"`
	Replies        []Reply       `json:"replies"`
	CreatedAt      time.Time     `json:"createdAt"`
	UpdatedAt      time.Time     `json:"updatedAt"`
	ResolvedAt     *time.Time    `json:"resolvedAt,omitempty"`
	ResolvedBy     string        `json:"resolvedBy,omitempty"`
	ResolvedSource string        `json:"resolvedSource,omitempty"`

	// Pending marks a draft thread created on an unsaved document revision;
	// it is held in memory until the document save commits.
	Pending bool `json:"-"`
}

// IdempotencyRecord binds a client idempotency key to the operation,
// request fingerprint, and created/replied ID.
type IdempotencyRecord struct {
	Op          string `json:"op"`
	Fingerprint string `json:"fingerprint"`
	ResultID    string `json:"resultId"`
}

// DocumentComments is the persisted sidecar payload for one document.
type DocumentComments struct {
	SchemaVersion      int                          `json:"schemaVersion"`
	RelPath            string                       `json:"relPath"`
	BaseDocumentDigest string                       `json:"baseDocumentDigest,omitempty"`
	CommentsRevision   uint64                       `json:"commentsRevision"`
	IdempotencyKeys    map[string]string            `json:"idempotencyKeys,omitempty"`
	IdempotencyRecords map[string]IdempotencyRecord `json:"idempotencyRecords,omitempty"`
	Threads            []Thread                     `json:"threads"`
}

// Summary is a compact projection returned by Space-wide batch list queries.
type Summary struct {
	ThreadID        string       `json:"threadId"`
	RelPath         string       `json:"relPath"`
	Status          ThreadStatus `json:"status"`
	AnchorStatus    AnchorStatus `json:"anchorStatus"`
	Quote           string       `json:"quote"`
	ReplyCount      int          `json:"replyCount"`
	Author          string       `json:"author,omitempty"`
	Source          string       `json:"source,omitempty"`
	LastBodyPreview string       `json:"lastBodyPreview"`
	CreatedAt       time.Time    `json:"createdAt"`
	UpdatedAt       time.Time    `json:"updatedAt"`
}

// BatchItemResult reports the per-thread outcome of a batch resolve/reopen call.
type BatchItemResult struct {
	ThreadID string `json:"threadId"`
	OK       bool   `json:"ok"`
	Changed  bool   `json:"changed,omitempty"`
	Error    string `json:"error,omitempty"`
}

var (
	idMu   sync.Mutex
	idPool [4080]byte
	idUsed = len(idPool)
)

// NewID generates a 24-character random hex identifier.
func NewID() string {
	var raw [12]byte
	idMu.Lock()
	if idUsed+len(raw) > len(idPool) {
		if _, err := rand.Read(idPool[:]); err != nil {
			idMu.Unlock()
			panic(err)
		}
		idUsed = 0
	}
	copy(raw[:], idPool[idUsed:idUsed+len(raw)])
	idUsed += len(raw)
	idMu.Unlock()
	var encoded [24]byte
	hex.Encode(encoded[:], raw[:])
	return string(encoded[:])
}

// DocumentDigest returns the canonical SHA-256 hex digest of persisted document bytes.
func DocumentDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// NormalizeRelPath converts a Space-relative document path to a canonical slash form.
func NormalizeRelPath(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	rel = strings.TrimPrefix(rel, "./")
	return strings.TrimPrefix(rel, "/")
}

func truncatePreview(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func (t Thread) Clone() Thread {
	out := t
	out.Replies = append([]Reply(nil), t.Replies...)
	if t.ResolvedAt != nil {
		ts := *t.ResolvedAt
		out.ResolvedAt = &ts
	}
	return out
}

func (dc *DocumentComments) Clone() *DocumentComments {
	if dc == nil {
		return nil
	}
	out := &DocumentComments{
		SchemaVersion:      dc.SchemaVersion,
		RelPath:            dc.RelPath,
		BaseDocumentDigest: dc.BaseDocumentDigest,
		CommentsRevision:   dc.CommentsRevision,
		Threads:            make([]Thread, len(dc.Threads)),
	}
	for i := range dc.Threads {
		out.Threads[i] = dc.Threads[i].Clone()
	}
	if len(dc.IdempotencyKeys) > 0 {
		out.IdempotencyKeys = make(map[string]string, len(dc.IdempotencyKeys))
		for k, v := range dc.IdempotencyKeys {
			out.IdempotencyKeys[k] = v
		}
	}
	if len(dc.IdempotencyRecords) > 0 {
		out.IdempotencyRecords = make(map[string]IdempotencyRecord, len(dc.IdempotencyRecords))
		for k, v := range dc.IdempotencyRecords {
			out.IdempotencyRecords[k] = v
		}
	}
	return out
}
