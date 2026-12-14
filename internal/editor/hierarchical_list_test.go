package editor

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHierarchicalListMarkers(t *testing.T) {
	const body = "1. First\n2. Second\n\n   An explanation.\n\n   1. Child\n   2. Another\n      1. Grandchild\n3. Third\n\nA new paragraph.\n\n9. New list\n   1. New child\n"
	const metadata = "---\narcmd-list-numbering: true\n---\n\n"
	for _, tc := range []struct {
		name, prefix string
		want         []string
	}{
		{"traditional", "", []string{"1.", "2.", "a.", "b.", "i.", "3.", "9.", "a."}},
		{"hierarchical", metadata, []string{"1.", "2.", "2.1", "2.2", "2.2.1", "3.", "9.", "9.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, tt := newTester(tc.prefix + body)
			tt.Frame()
			var labels []string
			for _, r := range e.rows {
				if r.leaf.Block.Kind == "numbered" {
					labels = append(labels, e.numberedMarkerLabel(r))
				}
			}
			if !slices.Equal(labels, tc.want) {
				t.Fatalf("markers = %q, want %q", labels, tc.want)
			}
			if got := ExportMarkdown(e.Doc); got != tc.prefix+body {
				t.Fatalf("display markers changed the Markdown: %q", got)
			}
		})
	}
}

func TestHierarchicalListMarkersFollowIndentEdits(t *testing.T) {
	e, tt := newTester("---\narcmd-list-numbering: true\n---\n\n1. First\n2. Second\n")
	e.SetSelection(e.Len(), e.Len())
	e.Focus()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyTab)
	tt.Type("Child")
	tt.Frame()
	b := e.Doc.Blocks[2]
	if b.Kind != "numbered" || b.Indent != 1 {
		t.Fatalf("Enter and Tab created %q with indent %d", b.Kind, b.Indent)
	}
	if got := e.numberedMarkerLabel(*e.indexedRow(e.rowIDs[b.ID])); got != "2.1" {
		t.Fatalf("typed child = %q, want 2.1", got)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if got := e.numberedMarkerLabel(*e.indexedRow(e.rowIDs[b.ID])); got != "3." {
		t.Fatalf("outdented child = %q, want 3.", got)
	}
}
