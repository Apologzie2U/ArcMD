package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/egoist/mygo/ui"
)

func TestFolderSortByNameAndTime(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	dir := filepath.Join(root(a), "Journal")
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"b.md", "a.md", "c.md"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("# x\n"), 0o644)
		at := base.Add(time.Duration(i) * time.Minute)
		os.Chtimes(p, at, at)
	}
	idea := filepath.Join(dir, "Ideas.md")
	os.Chtimes(idea, base.Add(-time.Hour), base.Add(-time.Hour))
	a.refreshTree()
	settle(tt)
	names := func() string {
		out := ""
		for _, n := range a.childrenOf("Journal") {
			out += n.Title() + ","
		}
		return out
	}
	sp := a.state.ActiveSpace()
	if err := tt.RightClick("Journal"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "排序方式", "按修改时间（新→旧）"); err != nil {
		t.Fatal(err, uitest.Menu(tt))
	}
	tt.Frame()
	if names() != "c,a,b,Ideas," {
		t.Fatal("newest first", names())
	}
	a.setSort(sp, "Journal", "name")
	if names() != "a,b,c,Ideas," {
		t.Fatal("by name", names())
	}
	if sp.SortOf("Journal") != "name" {
		t.Fatal("kept")
	}
}

func TestFolderSortByNameNatural(t *testing.T) {
	a, tt := newTestApp(t)
	for _, name := range []string{"第10章", "第2章"} {
		if err := os.Mkdir(filepath.Join(root(a), "Journal", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, title := range []string{"2026-12", "2026-1", "2026-9"} {
		writeElsewhere(t, a, "Journal/"+title+".md", "# "+title)
	}
	a.refreshTree()
	settle(tt)
	if err := tt.RightClick("Journal"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "排序方式", "按名称"); err != nil {
		t.Fatal(err, uitest.Menu(tt))
	}
	check := func(want ...string) {
		t.Helper()
		settle(tt)
		var lastY float32
		for _, title := range want {
			row, ok := tt.AccessByRole(ui.RoleTreeItem, title)
			if !ok || row.Bounds.Y <= lastY {
				t.Fatalf("missing or misplaced row %q, want %v", title, want)
			}
			lastY = row.Bounds.Y
		}
	}
	check("第2章", "第10章", "2026-1", "2026-9", "2026-12", "Ideas")

	// Autosave renames a new note in place without re-reading the tree.
	a.newDoc("Journal")
	tt.Frame()
	tt.Type("2026-10")
	saveSettle(tt)
	check("第2章", "第10章", "2026-1", "2026-9", "2026-10", "2026-12", "Ideas")
}

func TestPaletteRecentCommandsAndConfirm(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	a.openPalette()
	a.palette.query = "开启打字机滚动"
	a.modelChanged()
	tt.Frame()
	a.runPaletteAction(a.results()[0])
	if !a.prefs.Typewriter || len(a.prefs.RecentCommands) != 1 || a.prefs.RecentCommands[0] != "开启打字机滚动" {
		t.Fatal("remembered", a.prefs.RecentCommands)
	}
	a.prefs.Typewriter = false
	a.openPalette()
	tt.Frame()
	idle := a.idleResults()
	first := -1
	for i, act := range idle {
		if act.kind == "命令" {
			first = i
			break
		}
	}
	if first < 0 || idle[first].title != "开启打字机滚动" {
		t.Fatal("the command used last comes first", idle)
	}
	// A dangerous command asks twice.
	ran := 0
	act := action{kind: "命令", title: "放弃修改并关闭", danger: true, run: func() { ran++ }}
	a.runPaletteAction(act)
	if ran != 0 || a.palette.confirm != act.title || !a.palette.open {
		t.Fatal("the first Enter asks")
	}
	a.runPaletteAction(act)
	if ran != 1 {
		t.Fatal("the second runs it")
	}
}

// Modified sort keeps folders above documents, matching name sort's grouping (#228).
func TestFolderSortModifiedFoldersFirst(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	sp := a.state.ActiveSpace()
	dir := filepath.Join(root(a), "Journal")
	for _, name := range []string{"Archive", "Projects"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "Draft.md"), []byte("# Draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Oldest to newest. Within each group, newest-first reverses name order.
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"Draft.md", "Archive", "Projects", "Ideas.md"} {
		at := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	a.setSort(sp, "Journal", "modified")
	settle(tt)
	var names []string
	for _, n := range a.childrenOf("Journal") {
		names = append(names, n.Name)
	}
	want := []string{"Projects", "Archive", "Ideas.md", "Draft.md"}
	if !slices.Equal(names, want) {
		t.Fatalf("modified folders-first: got %v want %v", names, want)
	}
	// Name sort still folders first, then by title.
	a.setSort(sp, "Journal", "name")
	var byName []string
	for _, n := range a.childrenOf("Journal") {
		byName = append(byName, n.Name)
	}
	wantName := []string{"Archive", "Projects", "Draft.md", "Ideas.md"}
	if !slices.Equal(byName, wantName) {
		t.Fatalf("name folders-first: got %v want %v", byName, wantName)
	}
}
