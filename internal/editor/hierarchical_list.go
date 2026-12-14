package editor

import (
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/document"
)

type hierarchicalListNumber struct {
	prefix  string
	ordinal int
}

func (n hierarchicalListNumber) label(ordinal int) string {
	if n.prefix == "" {
		return strconv.Itoa(ordinal) + "."
	}
	return n.prefix + strconv.Itoa(ordinal)
}

// hierarchicalListNumbers reads all list items, including folded and offscreen
// blocks. Separate block containers have independent lists.
func hierarchicalListNumbers(doc *document.Document) map[string]hierarchicalListNumber {
	if !doc.ListNumbering {
		return nil
	}
	numbers := make(map[string]hierarchicalListNumber)
	var walk func([]*document.Block)
	walk = func(blocks []*document.Block) {
		var counters []int
		for _, b := range blocks {
			if b == nil {
				continue
			}
			var ordinal int
			counters, ordinal = document.AdvanceListCounters(b, counters)
			if ordinal > 0 {
				number := hierarchicalListNumber{ordinal: ordinal}
				ancestors := counters[:len(counters)-1]
				// A gap in the counter path is a non-ordered ancestor. Keep
				// the contiguous ordered ancestors immediately above this item.
				start := 0
				for i, n := range ancestors {
					if n == 0 {
						start = i + 1
					}
				}
				var prefix strings.Builder
				for _, n := range ancestors[start:] {
					prefix.WriteString(strconv.Itoa(n))
					prefix.WriteByte('.')
				}
				number.prefix = prefix.String()
				numbers[b.ID] = number
			}
			if len(b.Children) > 0 {
				walk(b.Children)
			}
		}
	}
	walk(doc.Blocks)
	return numbers
}

// SetListNumbering changes the current document's ordered list marker style.
func (e *Editor) SetListNumbering(enabled bool) {
	if !e.ReadOnly {
		e.Engine.SetListNumbering(enabled)
		e.sync()
		e.invalidate()
	}
}
