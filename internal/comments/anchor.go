package comments

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/Ciao1019/ArcMD/internal/document"
)

const contextUnits = 24

// SliceUTF16 extracts the substring of s covering UTF-16 half-open range [start, end),
// snapping to valid rune boundaries via document.ByteOffset.
func SliceUTF16(s string, start, end int) string {
	total := document.Len(s)
	start = max(0, min(start, total))
	end = max(start, min(end, total))
	b0 := document.ByteOffset(s, start)
	b1 := document.ByteOffset(s, end)
	return s[b0:b1]
}

// ContextAround extracts up to contextUnits of prefix/suffix around [start, end) in s.
func ContextAround(s string, start, end int) (prefix, quote, suffix string) {
	total := document.Len(s)
	start = max(0, min(start, total))
	end = max(start, min(end, total))
	pStart := max(0, start-contextUnits)
	sEnd := min(total, end+contextUnits)
	return SliceUTF16(s, pStart, start), SliceUTF16(s, start, end), SliceUTF16(s, end, sEnd)
}

// BlockExcerpt returns a compact normalized snippet for block-level rebinding.
func BlockExcerpt(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	r := []rune(s)
	if len(r) <= 80 {
		return s
	}
	return string(r[:80])
}

// BuildAnchor constructs a CommentAnchor from a leaf block and UTF-16 range [start, end).
func BuildAnchor(block *document.Block, start, end int) (CommentAnchor, error) {
	if block == nil {
		return CommentAnchor{}, ErrInvalidAnchor
	}
	text := block.Text()
	total := document.Len(text)
	if start < 0 || end > total || start >= end {
		return CommentAnchor{}, ErrInvalidAnchor
	}
	prefix, quote, suffix := ContextAround(text, start, end)
	if quote == "" {
		return CommentAnchor{}, ErrInvalidAnchor
	}
	return CommentAnchor{
		BlockID:      block.ID,
		BlockExcerpt: BlockExcerpt(text),
		Start:        start,
		End:          end,
		Quote:        quote,
		Prefix:       prefix,
		Suffix:       suffix,
		Status:       AnchorAttached,
	}, nil
}

// commonPrefixSuffixU16 computes the shared UTF-16 prefix and suffix lengths
// between before and after without splitting surrogate pairs.
func commonPrefixSuffixU16(before, after string) (pref, suff int) {
	rb := []rune(before)
	ra := []rune(after)
	minLen := min(len(rb), len(ra))
	p := 0
	for p < minLen && rb[p] == ra[p] {
		pref += runeU16Len(rb[p])
		p++
	}
	s := 0
	for p+s < minLen && rb[len(rb)-1-s] == ra[len(ra)-1-s] {
		suff += runeU16Len(rb[len(rb)-1-s])
		s++
	}
	return pref, suff
}

func runeU16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// ShiftAnchorOnLeafEdit updates a single-leaf anchor across a text replacement
// from beforeText to afterText using diff inference when exact edit coordinates
// are unavailable.
func ShiftAnchorOnLeafEdit(a CommentAnchor, beforeText, afterText string) CommentAnchor {
	if a.Status == AnchorDeleted || a.Status == AnchorMissing || a.Status == AnchorAmbiguous {
		return a
	}
	if beforeText == afterText {
		return a
	}
	pref, suff := commonPrefixSuffixU16(beforeText, afterText)
	beforeLen := document.Len(beforeText)
	afterLen := document.Len(afterText)

	editStart := pref
	editEnd := beforeLen - suff
	if editEnd < editStart {
		editEnd = editStart
	}
	insLen := afterLen - pref - suff
	if insLen < 0 {
		insLen = 0
	}
	return ShiftAnchorOnLeafEditRange(a, editStart, editEnd, insLen, afterText)
}

// ShiftAnchorOnLeafEditRange updates a single-leaf anchor using exact UTF-16
// replacement coordinates [editStart, editEnd) -> insLen inside afterText.
// Boundary policy:
//   - Insertions strictly at Start shift [Start, End) right (not included in quote).
//   - Insertions strictly at End leave [Start, End) unchanged (not included in quote).
//   - Edits covering the entire [Start, End) with empty replacement mark AnchorDeleted.
//   - Partial boundary deletions shrink the remaining overlap.
func ShiftAnchorOnLeafEditRange(a CommentAnchor, editStart, editEnd, insLen int, afterText string) CommentAnchor {
	if a.Status == AnchorDeleted || a.Status == AnchorMissing || a.Status == AnchorAmbiguous {
		return a
	}
	afterLen := document.Len(afterText)
	delta := insLen - (editEnd - editStart)
	start, end := a.Start, a.End

	switch {
	case editEnd < start:
		// Strictly before anchor.
		start += delta
		end += delta
	case editEnd == start && editStart == start:
		// Pure insertion right at Start: exclude inserted text from anchor.
		start += insLen
		end += insLen
	case editEnd == start:
		// Deletion ending right at Start.
		start += delta
		end += delta
	case editStart >= end:
		// Strictly after anchor (including pure insertion at End).
	case editStart <= start && editEnd >= end:
		// Entire anchor was replaced/deleted.
		a.Status = AnchorDeleted
		a.Start = 0
		a.End = 0
		return a
	case editStart > start && editEnd < end:
		// Edit strictly inside anchor.
		end += delta
	case editStart <= start && editEnd > start && editEnd < end:
		// Left boundary clipped.
		newStart := editStart + insLen
		newEnd := end + delta
		start, end = newStart, newEnd
	case editStart > start && editStart < end && editEnd >= end:
		// Right boundary clipped.
		end = editStart
	}

	if start >= end || start < 0 || end > afterLen {
		a.Status = AnchorDeleted
		a.Start = 0
		a.End = 0
		return a
	}

	a.Start = start
	a.End = end
	a.BlockExcerpt = BlockExcerpt(afterText)
	a.Prefix, a.Quote, a.Suffix = ContextAround(afterText, start, end)
	a.Status = AnchorAttached
	return a
}

// AnchorCandidate identifies one matching text span inside a document.
type AnchorCandidate struct {
	BlockID      string `json:"blockId"`
	BlockIndex   int    `json:"blockIndex"`
	Line         int    `json:"line"` // 1-based leaf block index
	BlockExcerpt string `json:"blockExcerpt"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	Score        int    `json:"score"`
}

// RebindAnchor attempts to locate a CommentAnchor in doc after reload or structural edits.
// Never guesses when multiple equally strong candidates exist (returns AnchorAmbiguous).
func RebindAnchor(doc *document.Document, a CommentAnchor) CommentAnchor {
	return rebindAnchor(doc, a, nil)
}

// Structural edits can only transfer text to newly created or changed leaves.
func rebindAnchor(doc *document.Document, a CommentAnchor, unchanged map[string]bool) CommentAnchor {
	if doc == nil {
		a.Status = AnchorMissing
		return a
	}
	if a.Status == AnchorDeleted {
		return a
	}
	leaves := doc.Leaves()

	// 1. Fast path: exact BlockID + exact range/quote match.
	for idx, lf := range leaves {
		if lf.Block.ID != a.BlockID || unchanged[lf.Block.ID] {
			continue
		}
		text := lf.Block.Text()
		total := document.Len(text)
		if a.Start >= 0 && a.End <= total && a.Start < a.End && SliceUTF16(text, a.Start, a.End) == a.Quote {
			a.Line = idx + 1
			a.BlockExcerpt = BlockExcerpt(text)
			a.Prefix, _, a.Suffix = ContextAround(text, a.Start, a.End)
			a.Status = AnchorAttached
			return a
		}
	}

	if a.Quote == "" {
		a.Status = AnchorMissing
		return a
	}

	// 2. Context-scored search across all leaf blocks.
	var best []AnchorCandidate
	bestScore := -1
	for idx, lf := range leaves {
		if unchanged[lf.Block.ID] {
			continue
		}
		text := lf.Block.Text()
		if !strings.Contains(text, a.Quote) {
			continue
		}
		excerptMatch := a.BlockExcerpt != "" && BlockExcerpt(text) == a.BlockExcerpt
		sameID := a.BlockID != "" && lf.Block.ID == a.BlockID
		offsets := findAllU16Offsets(text, a.Quote)
		qLen := document.Len(a.Quote)
		for _, off := range offsets {
			score := 0
			if sameID {
				score += 4
			}
			if excerptMatch {
				score += 3
			}
			p, _, s := ContextAround(text, off, off+qLen)
			if a.Prefix != "" && strings.HasSuffix(p, tailU16(a.Prefix, 8)) {
				score += 3
			}
			if a.Suffix != "" && strings.HasPrefix(s, headU16(a.Suffix, 8)) {
				score += 3
			}
			cand := AnchorCandidate{
				BlockID:      lf.Block.ID,
				BlockIndex:   idx,
				Line:         idx + 1,
				BlockExcerpt: BlockExcerpt(text),
				Start:        off,
				End:          off + qLen,
				Score:        score,
			}
			if score > bestScore {
				bestScore = score
				best = []AnchorCandidate{cand}
			} else if score == bestScore {
				best = append(best, cand)
			}
		}
	}

	if len(best) == 0 {
		a.Status = AnchorMissing
		return a
	}
	if len(best) > 1 {
		a.Status = AnchorAmbiguous
		return a
	}

	win := best[0]
	text := leaves[win.BlockIndex].Block.Text()
	a.BlockID = win.BlockID
	a.Line = win.Line
	a.BlockExcerpt = win.BlockExcerpt
	a.Start = win.Start
	a.End = win.End
	a.Prefix, a.Quote, a.Suffix = ContextAround(text, win.Start, win.End)
	a.Status = AnchorAttached
	return a
}

// TextAnchorQuery specifies non-interactive text matching hints (used by MCP).
type TextAnchorQuery struct {
	Quote      string
	BlockID    string
	Line       int // 1-based leaf index; 0 means unspecified
	Prefix     string
	Suffix     string
	Occurrence int // 1-based match index; 0 means must be unique
}

// FindTextAnchor resolves a TextAnchorQuery inside doc without guessing.
// If multiple candidates remain after applying all provided filters, it returns
// ErrAmbiguousAnchor along with the candidate list.
func FindTextAnchor(doc *document.Document, q TextAnchorQuery) (CommentAnchor, []AnchorCandidate, error) {
	if doc == nil || q.Quote == "" {
		return CommentAnchor{}, nil, ErrInvalidAnchor
	}
	leaves := doc.Leaves()
	if q.Line < 0 || q.Line > len(leaves) {
		return CommentAnchor{}, nil, fmt.Errorf("%w: line %d out of range (1..%d)", ErrAnchorNotFound, q.Line, len(leaves))
	}
	if q.Occurrence < 0 {
		return CommentAnchor{}, nil, fmt.Errorf("%w: occurrence must be >= 1", ErrInvalidAnchor)
	}

	var candidates []AnchorCandidate
	qLen := document.Len(q.Quote)
	for idx, lf := range leaves {
		if q.BlockID != "" && lf.Block.ID != q.BlockID {
			continue
		}
		if q.Line > 0 && idx+1 != q.Line {
			continue
		}
		text := lf.Block.Text()
		for _, off := range findAllU16Offsets(text, q.Quote) {
			p, _, s := ContextAround(text, off, off+qLen)
			if q.Prefix != "" && !strings.HasSuffix(p, q.Prefix) && !strings.HasSuffix(SliceUTF16(text, 0, off), q.Prefix) {
				continue
			}
			if q.Suffix != "" && !strings.HasPrefix(s, q.Suffix) && !strings.HasPrefix(SliceUTF16(text, off+qLen, document.Len(text)), q.Suffix) {
				continue
			}
			candidates = append(candidates, AnchorCandidate{
				BlockID:      lf.Block.ID,
				BlockIndex:   idx,
				Line:         idx + 1,
				BlockExcerpt: BlockExcerpt(text),
				Start:        off,
				End:          off + qLen,
			})
		}
	}

	if len(candidates) == 0 {
		return CommentAnchor{}, nil, ErrAnchorNotFound
	}
	if q.Occurrence > 0 {
		if q.Occurrence > len(candidates) {
			return CommentAnchor{}, candidates, fmt.Errorf("%w: occurrence %d exceeds %d matches", ErrAnchorNotFound, q.Occurrence, len(candidates))
		}
		chosen := candidates[q.Occurrence-1]
		anchor, err := BuildAnchor(leaves[chosen.BlockIndex].Block, chosen.Start, chosen.End)
		anchor.Line = chosen.Line
		return anchor, nil, err
	}
	if len(candidates) > 1 {
		return CommentAnchor{}, candidates, fmt.Errorf("%w: %d matches found", ErrAmbiguousAnchor, len(candidates))
	}

	chosen := candidates[0]
	anchor, err := BuildAnchor(leaves[chosen.BlockIndex].Block, chosen.Start, chosen.End)
	anchor.Line = chosen.Line
	return anchor, nil, err
}

func findAllU16Offsets(haystack, needle string) []int {
	if needle == "" || !strings.Contains(haystack, needle) {
		return nil
	}
	var out []int
	searchFrom := 0
	for {
		idx := strings.Index(haystack[searchFrom:], needle)
		if idx < 0 {
			break
		}
		byteOff := searchFrom + idx
		u16Off := document.Len(haystack[:byteOff])
		out = append(out, u16Off)
		// Advance by at least 1 rune to find overlapping matches if any.
		_, size := utf8DecodeRuneLen(haystack[byteOff:])
		searchFrom = byteOff + max(1, size)
	}
	return out
}

func utf8DecodeRuneLen(s string) (rune, int) {
	if len(s) == 0 {
		return 0, 0
	}
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 1
}

func tailU16(s string, maxUnits int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= maxUnits {
		return s
	}
	return string(utf16.Decode(u[len(u)-maxUnits:]))
}

func headU16(s string, maxUnits int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= maxUnits {
		return s
	}
	return string(utf16.Decode(u[:maxUnits]))
}
