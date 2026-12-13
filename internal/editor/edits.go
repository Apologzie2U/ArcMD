package editor

import (
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

var (
	// ErrReadOnly reports that an edit cannot be applied to a read-only editor.
	ErrReadOnly = errors.New("editor: document is read-only")
	// ErrInvalidEditRange reports a range that cannot be applied exactly.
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
// when any range is out of bounds, inverted, splits a surrogate pair, or
// overlaps another range. The plugin sees only committed text.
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
	if e.Composing() {
		return false, ErrInvalidEditRange
	}
	ordered := slices.Clone(edits)
	for i, ed := range ordered {
		// Native input rounds malformed offsets to a rune boundary. A plugin
		// must never silently replace a different range from the one it sent.
		r := ui.TextInputRange{Start: ed.Start, End: ed.End}
		if e.validRange(r) != r {
			return false, ErrInvalidEditRange
		}
		ordered[i].Text = strings.ReplaceAll(ed.Text, "\r\n", "\n")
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

	// Rebuilding identical plain text would discard marks and block structure.
	// Validate overlaps first, even when one of the edits is a no-op.
	ordered = slices.DeleteFunc(ordered, func(ed LiteralEdit) bool {
		return e.Engine.TextRange(ed.Start, ed.End) == ed.Text
	})
	if len(ordered) == 0 {
		return false, nil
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
