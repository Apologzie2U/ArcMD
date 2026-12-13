package editor

import (
	"errors"
	"slices"

	"github.com/egoist/mygo/ui"
)

var (
	// ErrReadOnly reports that an edit cannot be applied to a read-only editor.
	ErrReadOnly = errors.New("editor: document is read-only")
	// ErrInvalidEditRange reports an out-of-bounds, inverted, or overlapping edit range.
	ErrInvalidEditRange = errors.New("editor: invalid edit range")
)

// LiteralEdit replaces the half-open UTF-16 plain-text range [Start, End)
// with Text without running Markdown prefix autoformatting.
type LiteralEdit struct {
	Start int
	End   int
	Text  string
}

// ApplyLiteralEdits validates and applies edits in a single undoable Engine
// transaction, sorted from back to front so earlier ranges stay valid.
// It rejects the whole batch without mutating the document when read-only or
// when any range is out of bounds, inverted, or overlaps another range.
func (e *Editor) ApplyLiteralEdits(edits []LiteralEdit) (bool, error) {
	if len(edits) == 0 {
		return false, nil
	}
	if e == nil || e.Buffer == nil || e.Engine == nil {
		return false, ErrInvalidEditRange
	}
	if e.ReadOnly {
		return false, ErrReadOnly
	}
	e.UnmarkText()
	e.sync()
	maxLen := e.Len()
	ordered := slices.Clone(edits)
	for _, ed := range ordered {
		if ed.Start < 0 || ed.End < ed.Start || ed.End > maxLen {
			return false, ErrInvalidEditRange
		}
	}
	slices.SortStableFunc(ordered, func(a, b LiteralEdit) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})
	for i := 1; i < len(ordered); i++ {
		if ordered[i].Start < ordered[i-1].End {
			return false, ErrInvalidEditRange
		}
	}

	defer e.invalidate()
	e.sourcePreview = sourcePreview{}
	e.clearBlocks()
	for _, ed := range ordered {
		r := ui.TextInputRange{Start: ed.Start, End: ed.End}
		e.revealFoldedCodeForEdit(&r)
	}
	beforeVer := e.Engine.Version()
	e.Engine.Edit(func() {
		for i := len(ordered) - 1; i >= 0; i-- {
			ed := ordered[i]
			e.Explicit = false
			e.Engine.ReplaceLiteral(ed.Start, ed.End, ed.Text)
		}
	})
	e.sync()
	changed := e.Engine.Version() != beforeVer
	if changed {
		e.reveal, e.vertical = true, false
		if e.find.open {
			e.refreshMatches()
		}
	}
	return changed, nil
}
