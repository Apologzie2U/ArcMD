package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFontChangesRebuildBodyAndCodeWithoutEditingDocument(t *testing.T) {
	e, tt := newTester("Body words\n\n```go\nfmt.Println(123)\n```\n")
	original, version := ExportMarkdown(e.Doc), e.Version()
	changeOptions(e, func(o *Options) {
		o.FontFamily = "serif"
		o.CodeFontFamily = "sans-serif"
	})
	tt.Frame()
	if ExportMarkdown(e.Doc) != original || e.Version() != version {
		t.Fatal("changing fonts edited the document")
	}
	body, code := false, false
	for _, r := range e.rows {
		if r.leaf.Block == nil {
			continue
		}
		switch r.leaf.Block.Kind {
		case "paragraph":
			body = e.cache[r.leaf.Block.ID].key.font.Family == "serif"
		case "code":
			code = e.cache[r.leaf.Block.ID].key.font.Family == "sans-serif"
		}
	}
	if !body || !code {
		t.Fatalf("font options did not reach layout: body=%v code=%v", body, code)
	}
	focus(e, tt)
	e.SetSelection(0, 0)
	tt.Type("New ")
	tt.Key(ui.Cmd, ui.KeyZ)
	if ExportMarkdown(e.Doc) != original {
		t.Fatal("font change disrupted undo")
	}
}
