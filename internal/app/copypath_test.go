package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestCopyPathHelpers(t *testing.T) {
	rootDir := t.TempDir()
	if err := vault.Write(rootDir, "notes/2026/周报.md", "# 周报\n"); err != nil {
		t.Fatal(err)
	}
	sp := &space.Space{ID: "work", Name: "Work", Root: rootDir}

	for _, tc := range []struct {
		rel  string
		want string
		ok   bool
	}{
		{"notes/2026/周报.md", "notes/2026/周报.md", true},
		{"./notes/2026/周报.md", "notes/2026/周报.md", true},
		{"notes/2026", "notes/2026", true},
		{"notes/2026/", "notes/2026", true},
		{"./notes/2026/", "notes/2026", true},
		{"", "", false},
		{".", "", false},
		{"./", "", false},
		{"..", "", false},
		{"../secret.md", "", false},
		{"notes/../secret.md", "", false},
		{"/abs/path.md", "", false},
	} {
		got, ok := relativeCopyPath(sp, tc.rel)
		if ok != tc.ok || got != tc.want {
			t.Errorf("relativeCopyPath(%q) = (%q, %v), want (%q, %v)", tc.rel, got, ok, tc.want, tc.ok)
		}
	}

	gotFile, ok := absoluteCopyPath(sp, "notes/2026/周报.md")
	wantFile := filepath.Join(rootDir, "notes", "2026", "周报.md")
	if !ok || gotFile != wantFile {
		t.Fatalf("absoluteCopyPath(file) = (%q, %v), want (%q, true)", gotFile, ok, wantFile)
	}

	gotDir, ok := absoluteCopyPath(sp, "notes/2026/")
	wantDir := filepath.Join(rootDir, "notes", "2026")
	if !ok || gotDir != wantDir {
		t.Fatalf("absoluteCopyPath(dir) = (%q, %v), want (%q, true)", gotDir, ok, wantDir)
	}

	// Deduplication preserves order and skips invalid entries.
	gotList := formatEntryPaths(sp, []string{"notes/2026", "../escape.md", "notes/2026/", "notes/2026/周报.md"}, false)
	wantList := []string{"notes/2026", "notes/2026/周报.md"}
	if !slices.Equal(gotList, wantList) {
		t.Fatalf("formatEntryPaths = %q, want %q", gotList, wantList)
	}

	// Built-in external space has no shared root folder for relative paths,
	// while absoluteCopyPath returns the registered real disk path even if missing.
	extDir := t.TempDir()
	extFile := filepath.Join(extDir, "standalone.md")
	extSp := &space.Space{
		ID:            space.ExternalID,
		Name:          "外部空间",
		Root:          filepath.Join(t.TempDir(), "meta"),
		ExternalFiles: map[string]string{"standalone.md": extFile},
	}
	if p, ok := relativeCopyPath(extSp, "standalone.md"); ok || p != "" {
		t.Fatalf("relativeCopyPath(external) = (%q, %v), want (\"\", false)", p, ok)
	}
	if p, ok := absoluteCopyPath(extSp, "standalone.md"); !ok || p != filepath.Clean(extFile) {
		t.Fatalf("absoluteCopyPath(external missing) = (%q, %v), want (%q, true)", p, ok, filepath.Clean(extFile))
	}
}

func TestSidebarCopyPathDocumentAndFolder(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "notes/2026/周报.md", "# 周报\n"); err != nil {
		t.Fatal(err)
	}
	sp.SetExpanded("notes", true)
	sp.SetExpanded("notes/2026", true)
	a.refreshTree()
	settle(tt)

	// Document: Copy Relative Path.
	if err := tt.RightClick("周报"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(uitest.Menu(tt), "复制相对路径") || !slices.Contains(uitest.Menu(tt), "复制绝对路径") {
		t.Fatalf("expected copy path items in doc menu: %q", uitest.Menu(tt))
	}
	if err := uitest.ChooseMenuItem(tt, "复制相对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := tt.Clipboard(); got != "notes/2026/周报.md" {
		t.Fatalf("relative doc clipboard = %q, want %q", got, "notes/2026/周报.md")
	}
	if !tt.HasText("已复制相对路径") {
		t.Fatalf("expected relative path toast; texts=%q", tt.Texts())
	}
	if len(a.copied) != 0 {
		t.Fatalf("copying path should not alter internal sidebar clipboard: %+v", a.copied)
	}

	// Document: Copy Absolute Path.
	if err := tt.RightClick("周报"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	wantDocAbs := filepath.Join(sp.Root, "notes", "2026", "周报.md")
	if got := tt.Clipboard(); got != wantDocAbs {
		t.Fatalf("absolute doc clipboard = %q, want %q", got, wantDocAbs)
	}
	if !tt.HasText("已复制绝对路径") {
		t.Fatalf("expected absolute path toast; texts=%q", tt.Texts())
	}

	// Folder: Copy Relative Path (no trailing slash).
	if err := tt.RightClick("2026"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制相对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := tt.Clipboard(); got != "notes/2026" {
		t.Fatalf("relative folder clipboard = %q, want %q", got, "notes/2026")
	}

	// Folder: Copy Absolute Path.
	if err := tt.RightClick("2026"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	wantDirAbs := filepath.Join(sp.Root, "notes", "2026")
	if got := tt.Clipboard(); got != wantDirAbs {
		t.Fatalf("absolute folder clipboard = %q, want %q", got, wantDirAbs)
	}
}

func TestSidebarCopyPathMultiSelectDisplayOrder(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	if err := vault.Write(sp.Root, "Alpha.md", "# Alpha\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(sp.Root, "Journal/Ideas.md", "# Ideas\n"); err != nil {
		t.Fatal(err)
	}
	// Pin Journal/Ideas.md so it renders in the pinned section above the tree.
	sp.Pin("Journal/Ideas.md", 0)
	sp.SetExpanded("Journal", true)
	a.refreshTree()
	settle(tt)

	// Open Welcome.md, then Cmd-click Alpha, Journal, and pinned Ideas.
	a.open("Welcome.md")
	settle(tt)
	if err := clickWith(tt, ui.Cmd, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := clickWith(tt, ui.Cmd, "Journal"); err != nil {
		t.Fatal(err)
	}
	if err := clickWith(tt, ui.Cmd, "Ideas"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	wantRelOrder := a.rawGroupFor(sp.ID, "Alpha.md")
	if len(wantRelOrder) != 4 || wantRelOrder[0] != "Journal/Ideas.md" {
		t.Fatalf("unexpected sidebar display order for picks: %q", wantRelOrder)
	}

	if err := tt.RightClick("Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制相对路径"); err != nil {
		t.Fatalf("multi-select copy relative path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	wantRelText := strings.Join(wantRelOrder, "\n")
	if got := tt.Clipboard(); got != wantRelText {
		t.Fatalf("multi-select relative clipboard =\n%s\nwant:\n%s", got, wantRelText)
	}
	if !tt.HasText("已复制 4 个相对路径") {
		t.Fatalf("expected multi-select relative toast; texts=%q", tt.Texts())
	}

	if err := tt.RightClick("Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatalf("multi-select copy absolute path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	wantAbs := make([]string, len(wantRelOrder))
	for i, rel := range wantRelOrder {
		wantAbs[i] = filepath.Join(sp.Root, filepath.FromSlash(rel))
	}
	wantAbsText := strings.Join(wantAbs, "\n")
	if got := tt.Clipboard(); got != wantAbsText {
		t.Fatalf("multi-select absolute clipboard =\n%s\nwant:\n%s", got, wantAbsText)
	}
	if !tt.HasText("已复制 4 个绝对路径") {
		t.Fatalf("expected multi-select absolute toast; texts=%q", tt.Texts())
	}
}

func TestSidebarCopyPathExternalAndCustomFolderSpace(t *testing.T) {
	a, tt := newTestApp(t)
	a.state.Favorites = nil

	// 1. Custom folder-backed space located in a separate external directory.
	extSpaceRoot := t.TempDir()
	if err := vault.Write(extSpaceRoot, "docs/spec.md", "# Spec\n"); err != nil {
		t.Fatal(err)
	}
	extFolderSpace := a.state.Add("ExternalDir", extSpaceRoot)
	extFolderSpace.SetExpanded("docs", true)
	a.switchSpace(extFolderSpace.ID)
	settle(tt)

	if err := tt.RightClick("spec"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制相对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := tt.Clipboard(); got != "docs/spec.md" {
		t.Fatalf("custom folder space relative clipboard = %q, want %q", got, "docs/spec.md")
	}

	if err := tt.RightClick("spec"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	wantExtFolderAbs := filepath.Join(extSpaceRoot, "docs", "spec.md")
	if got := tt.Clipboard(); got != wantExtFolderAbs {
		t.Fatalf("custom folder space absolute clipboard = %q, want %q", got, wantExtFolderAbs)
	}

	// 2. Built-in external files space (sp.IsExternal() == true):
	// single & multi-select expose Copy Absolute Path pointing to real files.
	a.prefs.ExternalRemember = true
	dirA := t.TempDir()
	dirB := t.TempDir()
	fileA := filepath.Join(dirA, "AlphaExt.md")
	fileB := filepath.Join(dirB, "BetaExt.md")
	if err := os.WriteFile(fileA, []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("# Beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.openSystemFile(fileA) || !a.openSystemFile(fileB) {
		t.Fatal("openSystemFile failed")
	}
	wantFileA := filepath.Clean(fileA)
	if resolved, err := filepath.EvalSymlinks(fileA); err == nil {
		wantFileA = filepath.Clean(resolved)
	}
	wantFileB := filepath.Clean(fileB)
	if resolved, err := filepath.EvalSymlinks(fileB); err == nil {
		wantFileB = filepath.Clean(resolved)
	}
	settle(tt)

	if err := tt.RightClick("AlphaExt"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(uitest.Menu(tt), "复制相对路径") {
		t.Fatalf("built-in external space should not offer Copy Relative Path: %q", uitest.Menu(tt))
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatalf("external single Copy Absolute Path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	if got := tt.Clipboard(); got != wantFileA {
		t.Fatalf("external single clipboard = %q, want %q", got, wantFileA)
	}

	// Multi-select both external files.
	if err := clickWith(tt, ui.Cmd, "AlphaExt"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.RightClick("AlphaExt"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(uitest.Menu(tt), "复制相对路径") {
		t.Fatalf("built-in external multi-select should not offer Copy Relative Path: %q", uitest.Menu(tt))
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatalf("external multi-select Copy Absolute Path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	wantExtMulti := wantFileA + "\n" + wantFileB
	if got := tt.Clipboard(); got != wantExtMulti {
		t.Fatalf("external multi-select clipboard =\n%s\nwant:\n%s", got, wantExtMulti)
	}
	if !tt.HasText("已复制 2 个绝对路径") {
		t.Fatalf("expected external multi-select toast; texts=%q", tt.Texts())
	}
}

func TestSidebarCopyPathFavoriteCrossSpace(t *testing.T) {
	a, tt := newTestApp(t)
	spaceA := a.state.ActiveSpace()
	a.state.Favorites = nil
	a.state.ToggleFavorite(spaceA.ID, "Journal/Ideas.md")

	spaceBRoot := t.TempDir()
	if err := vault.Write(spaceBRoot, "Other.md", "# Other\n"); err != nil {
		t.Fatal(err)
	}
	spaceB := a.state.Add("Second", spaceBRoot)
	a.switchSpace(spaceB.ID)
	settle(tt)

	// Right-click Space A's favorite tile while viewing Space B.
	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制相对路径"); err != nil {
		t.Fatalf("favorite Copy Relative Path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	if got := tt.Clipboard(); got != "Journal/Ideas.md" {
		t.Fatalf("favorite relative clipboard = %q, want %q", got, "Journal/Ideas.md")
	}

	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "复制绝对路径"); err != nil {
		t.Fatalf("favorite Copy Absolute Path failed: %v; menu=%q", err, uitest.Menu(tt))
	}
	settle(tt)
	wantAbs := filepath.Join(spaceA.Root, "Journal", "Ideas.md")
	if got := tt.Clipboard(); got != wantAbs {
		t.Fatalf("favorite absolute clipboard = %q, want %q", got, wantAbs)
	}
}

func TestSidebarCopyPathEnglishI18n(t *testing.T) {
	a, tt := newTestApp(t)
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })

	a.state.Favorites = nil
	sp := a.state.ActiveSpace()
	sp.SetExpanded("Journal", true)
	a.refreshTree()
	settle(tt)

	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(uitest.Menu(tt), "Copy Relative Path") || !slices.Contains(uitest.Menu(tt), "Copy Absolute Path") {
		t.Fatalf("expected English copy path items in menu: %q", uitest.Menu(tt))
	}
	if err := uitest.ChooseMenuItem(tt, "Copy Relative Path"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := tt.Clipboard(); got != "Journal/Ideas.md" {
		t.Fatalf("English relative clipboard = %q, want %q", got, "Journal/Ideas.md")
	}
	if !tt.HasText("Copied relative path") {
		t.Fatalf("expected English relative toast; texts=%q", tt.Texts())
	}

	if err := tt.RightClick("Ideas"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, "Copy Absolute Path"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Copied absolute path") {
		t.Fatalf("expected English absolute toast; texts=%q", tt.Texts())
	}
}
