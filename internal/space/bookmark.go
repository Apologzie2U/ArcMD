package space

import (
	"slices"
	"time"
)

// Bookmark marks a place in a document: one of its top-level blocks. It is
// the reader's, not the document's, so it lives here rather than in the
// file: marking a place neither changes the document nor converts a
// Markdown file.
type Bookmark struct {
	// Space is the ID of the space holding the document, and Path its
	// slash-separated path in the space's folder.
	Space string `json:"space"`
	Path  string `json:"path"`
	// Block is the stable ID of the block marked.
	Block string `json:"block"`
	// Excerpt is the start of the block's text when it was last seen: what
	// lists show for a document that is not open, and what finds the block
	// again in a Markdown file, whose blocks get new IDs each time it is
	// read.
	Excerpt string `json:"excerpt,omitempty"`
	// Label is the name the reader gave the bookmark, shown instead of the
	// excerpt.
	Label string `json:"label,omitempty"`
	// DocHash is the SHA-256 hex digest of the document's normalized disk text
	// when the bookmark was created or last saved, allowing copies made outside
	// ArcMD (e.g. Finder / Explorer) to inherit bookmarks automatically on open.
	DocHash string    `json:"docHash,omitempty"`
	Created time.Time `json:"created"`
}

// Title is what lists call the bookmark: its label, else its excerpt.
func (b Bookmark) Title() string {
	if b.Label != "" {
		return b.Label
	}
	return b.Excerpt
}

// BookmarkIndex is the place of the bookmark on the block of the document,
// or -1.
func (st *State) BookmarkIndex(spaceID, rel, block string) int {
	return slices.IndexFunc(st.Bookmarks, func(b Bookmark) bool {
		return b.Space == spaceID && b.Path == rel && b.Block == block
	})
}

// AddBookmark marks a block, unless it is marked already.
func (st *State) AddBookmark(b Bookmark) {
	if st.BookmarkIndex(b.Space, b.Path, b.Block) < 0 {
		st.Bookmarks = append(st.Bookmarks, b)
	}
}

// RemoveBookmark drops the bookmark on the block of the document and
// reports whether there was one.
func (st *State) RemoveBookmark(spaceID, rel, block string) bool {
	i := st.BookmarkIndex(spaceID, rel, block)
	if i < 0 {
		return false
	}
	st.Bookmarks = slices.Delete(st.Bookmarks, i, i+1)
	return true
}

// BookmarksIn are the bookmarks of the document, oldest first.
func (st *State) BookmarksIn(spaceID, rel string) []Bookmark {
	var out []Bookmark
	for _, b := range st.Bookmarks {
		if b.Space == spaceID && b.Path == rel {
			out = append(out, b)
		}
	}
	return out
}

func bookmarkDocKey(spaceID, rel string) string { return spaceID + "\x00" + rel }

func splitBookmarkDocKey(k string) (spaceID, rel string, ok bool) {
	for i := 0; i < len(k); i++ {
		if k[i] == 0 {
			return k[:i], k[i+1:], true
		}
	}
	return "", "", false
}

// IsBookmarkInheritSuppressed reports whether the user manually cleared all
// bookmarks on (spaceID, rel) for content hash, so reopening an unchanged copy
// will not re-inherit bookmarks from another copy.
func (st *State) IsBookmarkInheritSuppressed(spaceID, rel, hash string) bool {
	if hash == "" || len(st.BookmarkNoInherit) == 0 {
		return false
	}
	return st.BookmarkNoInherit[bookmarkDocKey(spaceID, rel)] == hash
}

// SuppressBookmarkInherit records that (spaceID, rel) with content hash should
// not auto-inherit bookmarks from another copy.
func (st *State) SuppressBookmarkInherit(spaceID, rel, hash string) {
	if spaceID == "" || rel == "" || hash == "" {
		return
	}
	if st.BookmarkNoInherit == nil {
		st.BookmarkNoInherit = map[string]string{}
	}
	st.BookmarkNoInherit[bookmarkDocKey(spaceID, rel)] = hash
}

// ClearBookmarkInheritSuppression removes any suppression record for (spaceID, rel).
func (st *State) ClearBookmarkInheritSuppression(spaceID, rel string) {
	if len(st.BookmarkNoInherit) == 0 {
		return
	}
	delete(st.BookmarkNoInherit, bookmarkDocKey(spaceID, rel))
	if len(st.BookmarkNoInherit) == 0 {
		st.BookmarkNoInherit = nil
	}
}

func (st *State) renameBookmarkNoInherit(spaceID string, re func(string) string) {
	if len(st.BookmarkNoInherit) == 0 {
		return
	}
	next := make(map[string]string, len(st.BookmarkNoInherit))
	for k, h := range st.BookmarkNoInherit {
		spID, rel, ok := splitBookmarkDocKey(k)
		if !ok {
			continue
		}
		if spID == spaceID {
			rel = re(rel)
		}
		next[bookmarkDocKey(spID, rel)] = h
	}
	st.BookmarkNoInherit = next
}

func (st *State) forgetBookmarkNoInherit(spaceID, rel string) {
	if len(st.BookmarkNoInherit) == 0 {
		return
	}
	for k := range st.BookmarkNoInherit {
		spID, p, ok := splitBookmarkDocKey(k)
		if !ok || (spID == spaceID && under(p, rel)) {
			delete(st.BookmarkNoInherit, k)
		}
	}
	if len(st.BookmarkNoInherit) == 0 {
		st.BookmarkNoInherit = nil
	}
}

func (st *State) moveBookmarkNoInherit(fromID, from, toID string, re func(string) string) {
	if len(st.BookmarkNoInherit) == 0 {
		return
	}
	next := make(map[string]string, len(st.BookmarkNoInherit))
	for k, h := range st.BookmarkNoInherit {
		spID, rel, ok := splitBookmarkDocKey(k)
		if !ok {
			continue
		}
		if spID == fromID && under(rel, from) {
			spID, rel = toID, re(rel)
		}
		next[bookmarkDocKey(spID, rel)] = h
	}
	st.BookmarkNoInherit = next
}

func (st *State) removeSpaceBookmarkNoInherit(spaceID string) {
	if len(st.BookmarkNoInherit) == 0 {
		return
	}
	for k := range st.BookmarkNoInherit {
		spID, _, ok := splitBookmarkDocKey(k)
		if !ok || spID == spaceID {
			delete(st.BookmarkNoInherit, k)
		}
	}
	if len(st.BookmarkNoInherit) == 0 {
		st.BookmarkNoInherit = nil
	}
}
