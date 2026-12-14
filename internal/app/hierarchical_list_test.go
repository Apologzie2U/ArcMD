package app

import (
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestHierarchicalListCommandPreservesMarkdown(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	const metadata = "---\narcmd-heading-numbering: true\ncategory: 'Research' # keep\n"
	const body = "---\n\n# Title\n\n1) First\n2) Second\n   1) Child\n"
	const rel = "List.md"
	if err := vault.Write(root(a), rel, metadata+body); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open(rel)
	settle(tt)

	toggle := func(label, want string) {
		t.Helper()
		a.openPalette()
		tt.Frame()
		tt.Type("多级列表编号")
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		tt.Advance(autosaveDelay + time.Millisecond)
		got, err := vault.Read(root(a), rel)
		if err != nil || got != want {
			t.Fatalf("saved Markdown = %q, err = %v, want %q", got, err, want)
		}
	}
	toggle("开启多级列表编号", metadata+"arcmd-list-numbering: true\n"+body)
	toggle("关闭多级列表编号", metadata+body)
}
