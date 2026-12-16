package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

func TestExternalDefaultTemporaryOpenAndPromoteOrClose(t *testing.T) {
	a, tt := newTestApp(t)
	if a.prefs.ExternalRemember || a.prefs.ExternalSiblingFolder {
		t.Fatalf("unexpected defaults: remember=%v sibling=%v", a.prefs.ExternalRemember, a.prefs.ExternalSiblingFolder)
	}
	regular := a.state.ActiveSpace()
	extPath := externalFile(t, "Scratch.md", "# Scratch\n\nOriginal\n")

	if !a.openSystemFile(extPath) {
		t.Fatal("openSystemFile failed")
	}
	settle(tt)

	sp := a.state.Get(space.ExternalID)
	if sp == nil || !sp.TemporarySpace || !sp.IsTemporaryExternal(a.doc.rel) {
		t.Fatalf("expected temporary external space and file, got sp=%+v rel=%q", sp, a.doc.rel)
	}
	if !tt.HasText("保留到外部空间") || !tt.HasText("关闭临时文档") || !tt.HasText("临时") {
		t.Fatalf("expected temporary external controls in UI: %q", tt.Texts())
	}

	// Editing and saving writes back to disk without persisting External Space to spaces.json.
	a.doc.ed.ReplaceText(nil, "Updated ")
	if !a.flush() {
		t.Fatal("flush failed")
	}
	if data, err := os.ReadFile(extPath); err != nil || !strings.Contains(string(data), "Updated") {
		t.Fatalf("disk file not updated: %q err=%v", string(data), err)
	}

	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.state.Get(space.ExternalID) != nil {
		t.Fatalf("temporary external space leaked into spaces.json: %+v", reloaded.state.Get(space.ExternalID))
	}
	if reloaded.state.ActiveSpace() == nil || reloaded.state.ActiveSpace().ID != regular.ID {
		t.Fatalf("reloaded active space = %v, want %q", reloaded.state.ActiveSpace(), regular.ID)
	}

	// Clicking "关闭临时文档" closes the temporary doc and hides temporary-only External Space.
	if err := tt.Click("关闭临时文档"); err != nil {
		t.Fatalf("click close temporary doc: %v", err)
	}
	settle(tt)
	if a.state.Get(space.ExternalID) != nil {
		t.Fatalf("expected temporary-only External Space hidden after close, got %+v", a.state.Get(space.ExternalID))
	}
	if a.state.ActiveSpace() != regular {
		t.Fatalf("expected return to regular space %q, got %v", regular.ID, a.state.ActiveSpace())
	}
	if data, err := os.ReadFile(extPath); err != nil || !strings.Contains(string(data), "Updated") {
		t.Fatalf("disk file damaged after closing temp doc: %q err=%v", string(data), err)
	}

	// Re-open temporarily and promote via "保留到外部空间".
	if !a.openSystemFile(extPath) {
		t.Fatal("re-open failed")
	}
	settle(tt)
	if err := tt.Click("保留到外部空间"); err != nil {
		t.Fatalf("click keep external: %v", err)
	}
	settle(tt)
	sp = a.state.Get(space.ExternalID)
	if sp == nil || sp.TemporarySpace || sp.IsTemporaryExternal(a.doc.rel) {
		t.Fatalf("file was not promoted: sp=%+v temp=%v", sp, sp.IsTemporaryExternal(a.doc.rel))
	}
	reloaded2, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ext2 := reloaded2.state.Get(space.ExternalID); ext2 == nil || ext2.ExternalFiles["Scratch.md"] != extPath {
		t.Fatalf("promoted external file not persisted: %+v", ext2)
	}
}

func TestMixedPermanentAndTemporaryExternalCleanupOnSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	savedPath := externalFile(t, "Saved.md", "# Saved\n")
	tempPath := externalFile(t, "Temp.md", "# Temp\n")

	// Save one permanent file first.
	a.prefs.ExternalRemember = true
	if !a.openSystemFile(savedPath) {
		t.Fatal("open savedPath")
	}
	// Switch back to default temporary open for the next file.
	a.prefs.ExternalRemember = false
	if !a.openSystemFile(tempPath) {
		t.Fatal("open tempPath")
	}
	settle(tt)

	sp := a.state.Get(space.ExternalID)
	if sp.TemporarySpace || sp.IsTemporaryExternal("Saved.md") || !sp.IsTemporaryExternal("Temp.md") {
		t.Fatalf("unexpected mixed state: TemporarySpace=%v tempMap=%v", sp.TemporarySpace, sp.TemporaryExternal)
	}
	// Reload before closing Temp.md: spaces.json must only contain Saved.md.
	reloaded, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	extReloaded := reloaded.state.Get(space.ExternalID)
	if extReloaded == nil || len(extReloaded.ExternalFiles) != 1 || extReloaded.ExternalFiles["Saved.md"] != savedPath {
		t.Fatalf("reloaded external files = %+v, want only Saved.md", extReloaded)
	}

	// Switching back to Saved.md retires Temp.md and drops it immediately.
	a.open("Saved.md")
	settle(tt)
	if _, exists := sp.ExternalFiles["Temp.md"]; exists {
		t.Fatalf("temporary file remained after switching away: %+v", sp.ExternalFiles)
	}
}

func TestTemporaryExternalAutoPromotesOnFavoriteAndPin(t *testing.T) {
	a, _ := newTestApp(t)
	favFile := externalFile(t, "Fav.md", "# Fav\n")
	pinFile := externalFile(t, "Pin.md", "# Pin\n")

	if !a.openSystemFile(favFile) {
		t.Fatal("open favFile")
	}
	sp := a.doc.space
	a.toggleFavorite(sp, a.doc.rel)
	if sp.IsTemporaryExternal(a.doc.rel) || sp.TemporarySpace {
		t.Fatalf("favoriting did not promote temporary external file: %+v", sp)
	}

	if !a.openSystemFile(pinFile) {
		t.Fatal("open pinFile")
	}
	a.togglePin(sp, a.doc.rel)
	if sp.IsTemporaryExternal(a.doc.rel) {
		t.Fatalf("pinning did not promote temporary external file: %+v", sp)
	}
}

func TestSettingsExternalFileToggles(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabSpaces)
	tt.Frame()
	scrollSettingsTo(t, tt, "打开外部文件时自动记入外部空间")
	if err := tt.Click("打开外部文件时自动记入外部空间"); err != nil {
		t.Fatalf("click external-remember toggle: %v", err)
	}
	scrollSettingsTo(t, tt, "打开外部文件时显示同目录文档")
	if err := tt.Click("打开外部文件时显示同目录文档"); err != nil {
		t.Fatalf("click external-sibling-folder toggle: %v", err)
	}
	tt.Frame()

	if !a.prefs.ExternalRemember || !a.prefs.ExternalSiblingFolder {
		t.Fatalf("settings toggles did not update prefs: %+v", a.prefs)
	}
	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || !saved.ExternalRemember || !saved.ExternalSiblingFolder {
		t.Fatalf("settings did not persist: %+v err=%v", saved, err)
	}

	// Opening an external file now remembers it permanently.
	a.settingsOpen = false
	file := externalFile(t, "Persisted.md", "# Persisted\n")
	if !a.openSystemFile(file) {
		t.Fatal("open file")
	}
	sp := a.doc.space
	if sp.TemporarySpace || sp.IsTemporaryExternal(a.doc.rel) {
		t.Fatalf("expected permanent open when ExternalRemember=true: %+v", sp)
	}
}

func TestExternalSiblingFolderSupportedDocsTempBrowseAndSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	dir := t.TempDir()
	subDir := filepath.Join(dir, "docs")
	emptySub := filepath.Join(dir, "only-images")
	hiddenDir := filepath.Join(dir, ".hidden")
	nodeMods := filepath.Join(dir, "node_modules")
	assetsDir := filepath.Join(dir, "assets")
	for _, d := range []string{subDir, emptySub, hiddenDir, nodeMods, assetsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	entryMD := filepath.Join(dir, "README.md")
	sibHTML := filepath.Join(dir, "Spec.html")
	sibDB := filepath.Join(dir, "Tracker.db.md")
	sibBoard := filepath.Join(dir, "Sketch.excalidraw.svg")
	subMD := filepath.Join(subDir, "Guide.md")
	unsupportedTxt := filepath.Join(dir, "notes.txt")
	unsupportedImg := filepath.Join(emptySub, "pic.png")
	hiddenMD := filepath.Join(hiddenDir, "Secret.md")
	nodeMD := filepath.Join(nodeMods, "Pkg.md")
	assetHTML := filepath.Join(assetsDir, "Snippet.html")

	for path, content := range map[string]string{
		entryMD:        "# README\n",
		sibHTML:        "<html><body><h1>Spec</h1></body></html>",
		sibDB:          "# Tracker\n\n```json\n{}\n```\n",
		sibBoard:       `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		subMD:          "# Sub Guide\n\nSiblingSecretToken\n",
		unsupportedTxt: "ignore me",
		unsupportedImg: "not a png",
		hiddenMD:       "# Secret\n",
		nodeMD:         "# Pkg\n",
		assetHTML:      "<p>asset</p>",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Default OFF: opening entryMD must NOT show sibling folder tree.
	if !a.openSystemFile(entryMD) {
		t.Fatal("open entryMD")
	}
	settle(tt)
	if tt.HasText("同目录文档") {
		t.Fatalf("sibling folder tree should be off by default: %q", tt.Texts())
	}

	// 2. Enable sibling folder tree: shows folders first (collapsed) and supported docs only.
	a.prefs.ExternalSiblingFolder = true
	a.applyExternalFolderPreference()
	settle(tt)

	if !tt.HasText("同目录文档") || !tt.HasText("docs") || !tt.HasText("README") || !tt.HasText("Spec") || !tt.HasText("Tracker") || !tt.HasText("Sketch") {
		t.Fatalf("missing expected supported entries in sibling tree: %q", tt.Texts())
	}
	for _, row := range a.externalFolder.rows {
		if strings.Contains(row.rel, `\`) {
			t.Fatalf("externalFolderRow.rel must use forward slashes, got %q", row.rel)
		}
		if filepath.Base(filepath.FromSlash(row.rel)) == "Guide.md" && vault.Title(row.rel) != "Guide" {
			t.Fatalf("vault.Title(%q) = %q, want Guide", row.rel, vault.Title(row.rel))
		}
	}
	for _, hidden := range []string{"notes.txt", "only-images", ".hidden", "node_modules", "assets", "Guide"} {
		if tt.HasText(hidden) {
			t.Fatalf("unexpected entry %q visible (unsupported, empty, hidden, or unexpanded): %q", hidden, tt.Texts())
		}
	}

	// 3. Expand "docs" folder and click "Guide" -> keeps root dir and does not clutter External Space.
	if err := tt.Click("docs"); err != nil {
		t.Fatalf("expand docs folder: %v", err)
	}
	settle(tt)
	if !tt.HasText("Guide") {
		t.Fatalf("Guide not visible after expanding docs: %q", tt.Texts())
	}
	if err := tt.Click("Guide"); err != nil {
		t.Fatalf("click Guide in sibling tree: %v", err)
	}
	settle(tt)

	if a.doc == nil || a.doc.fullPath() != filepath.Clean(mustEvalSymlinks(t, subMD)) {
		t.Fatalf("opened doc = %v, want %q", a.doc, subMD)
	}
	if a.externalFolder == nil || filepath.Clean(a.externalFolder.dir) != filepath.Clean(mustEvalSymlinks(t, dir)) {
		t.Fatalf("root folder changed on subfolder click: %+v", a.externalFolder)
	}
	sp := a.state.Get(space.ExternalID)
	if len(sp.ExternalFiles) != 1 || sp.ExternalFiles["Guide.md"] == "" {
		t.Fatalf("browsing sibling tree cluttered ExternalFiles: %+v", sp.ExternalFiles)
	}
	// Unopened sibling files must not enter search index.
	a.refreshSearch()
	if len(a.textHits("Spec")) != 0 {
		t.Fatalf("unopened sibling leaked into search index")
	}

	// 4. Switch "返回外部空间" <-> "返回临时目录" preserves open doc and folder expansion.
	if err := tt.Click("返回外部空间"); err != nil {
		t.Fatalf("click back to external space: %v", err)
	}
	settle(tt)
	if !tt.HasText("返回临时目录") || tt.HasText("同目录文档") {
		t.Fatalf("did not switch to external collection view: %q", tt.Texts())
	}
	if a.doc == nil || a.doc.rel != "Guide.md" {
		t.Fatalf("switching view lost active doc: %v", a.doc)
	}
	if err := tt.Click("返回临时目录"); err != nil {
		t.Fatalf("click back to temp folder: %v", err)
	}
	settle(tt)
	if !tt.HasText("同目录文档") || !tt.HasText("Guide") {
		t.Fatalf("did not restore expanded folder tree: %q", tt.Texts())
	}

	// 5. Clicking "作为空间打开" opens the new-space draft pointing at dir.
	if err := tt.Click("作为空间打开"); err != nil {
		t.Fatalf("click open as space: %v", err)
	}
	settle(tt)
	if !a.spaceForm.open || !pathsReferToSameDir(a.spaceForm.root, dir) {
		t.Fatalf("open-as-space did not open space draft for %q: open=%v root=%q", dir, a.spaceForm.open, a.spaceForm.root)
	}
}

func mustEvalSymlinks(t testing.TB, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return p
	}
	return r
}

func TestExternalTempAndFolderSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render external temp and folder snapshots")
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"external-temp-folder-light", false},
		{"external-temp-folder-dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			if tc.dark {
				tt.SetDark(true)
			}
			folder := t.TempDir()
			if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			readme := filepath.Join(folder, "README.md")
			_ = os.WriteFile(readme, []byte("# 外部项目说明\n\n这是一个以临时模式打开的外部文件，左侧展示同目录支持的文档。\n"), 0o600)
			_ = os.WriteFile(filepath.Join(folder, "API 文档.md"), []byte("# API\n"), 0o600)
			_ = os.WriteFile(filepath.Join(folder, "设计规范.html"), []byte("<h1>Design</h1>"), 0o600)
			_ = os.WriteFile(filepath.Join(folder, "sub", "Guide.md"), []byte("# Guide\n"), 0o600)

			a.prefs.ExternalSiblingFolder = true
			if !a.openSystemFile(readme) {
				t.Fatal("openSystemFile")
			}
			settle(tt)
			savePNG(t, filepath.Join(dir, tc.name+".png"), tt)
		})
	}
}
