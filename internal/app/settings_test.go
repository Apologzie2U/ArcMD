package app

import (
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestMouseWheelLeavesSettingsEdges(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabGeneral)
	settle(tt)

	// Follow a row's position to measure scrolling in the settings body.
	row := func() ui.Rect {
		r, ok := tt.Find("新空间的默认位置")
		if !ok {
			t.Fatal("missing default location row")
		}
		return r
	}
	r := row()
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	for _, inward := range []float32{80, -80} {
		tt.Scroll(at, 0, -inward*100)
		before := row().Y
		tt.Wheel(at, 0, inward, false, 0)
		if after := row().Y; (before-after)*inward <= 0 {
			t.Fatalf("wheel %v at edge: row moved from %v to %v on the first frame", inward, before, after)
		}
		tt.Advance(time.Second)
		if got := before - row().Y; math.Abs(float64(got-inward)) > 1 {
			t.Fatalf("wheel %v at edge scrolled the settings by %v", inward, got)
		}
	}
}

func TestMoreMenuAndSettings(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("设置…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != tabGeneral || !tt.HasText("新空间的默认位置") {
		t.Fatalf("settings: open %v, tab %q", a.settingsOpen, a.settingsTab)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("命令栏") || !tt.HasText(a.keyLabel("replace")) || !tt.HasText(a.keyLabel("back")) {
		t.Errorf("shortcuts tab: %q", tt.Texts())
	}
	if err := tt.Click("空间"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Personal") {
		t.Errorf("spaces tab: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("Escape kept the settings open")
	}

	// ⌘, opens them too; About remains available inside settings.
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !a.settingsOpen {
		t.Fatal("⌘, did not open the settings")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Click("更多")
	tt.Frame()
	if err := tt.Click("设置…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("关于"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsTab != tabAbout || !tt.HasText("版本 "+Version) {
		t.Errorf("about: tab %q", a.settingsTab)
	}
	if err := tt.Click("GitHub 开源仓库"); err != nil {
		t.Fatal(err)
	}
	wantURL := "https://github.com/Ciao1019/ArcMD"
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{wantURL}) {
		t.Fatalf("repository link: %q", got)
	}
	tt.Key(0, ui.KeyEnter)
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{wantURL, wantURL}) {
		t.Fatalf("repository link from keyboard: %q", got)
	}
}

// Export is one menu entry, with both formats reachable by pointer or keyboard.
func TestMoreMenuExport(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		t.Run(fmt.Sprintf("keyboard=%v", keyboard), func(t *testing.T) {
			a, tt := newTestApp(t)
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			if tt.HasText("导出 Markdown 文件") || tt.HasText("导出 PDF") {
				t.Fatal("export formats should only appear in the submenu")
			}
			if keyboard {
				tt.Key(0, ui.KeyHome)
				for range 5 {
					tt.Key(0, ui.KeyDown)
				}
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("导出"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("导出 Markdown 文件") || !tt.HasText("导出 PDF") {
				t.Fatal("export submenu did not show both formats")
			}
			if keyboard {
				for range 5 {
					tt.Key(0, ui.KeyDown)
				}
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("导出 Markdown 文件"); err != nil {
				t.Fatal(err)
			}
			got, err := vault.Read(root(a), "Welcome Export.md")
			if err != nil || got != a.doc.text() {
				t.Fatalf("exported Markdown differs from the document: %v", err)
			}
		})
	}
}

func TestMoreMenuWithoutUsableDocument(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("load-error=%v", failed), func(t *testing.T) {
			a, tt := newTestApp(t)
			if failed {
				a.doc.loadErr = errors.New("unreadable document")
			} else {
				a.doc = nil
			}
			tt.Frame()
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("导出"); err != nil {
				t.Fatal(err)
			}
			if tt.HasText("导出 Markdown 文件") || tt.HasText("导出 PDF") {
				t.Fatal("export opened without a usable document")
			}
			if err := tt.Click("设置…"); err != nil {
				t.Fatal(err)
			}
			if !a.settingsOpen {
				t.Fatal("settings should remain reachable without a usable document")
			}
		})
	}
}

func TestDecodePastedURLsSetting(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabGeneral)
	settle(tt)
	const label = "粘贴时解码链接文字"
	row, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing link decoding setting")
	}
	tt.Scroll(ui.Point{X: row.X + 8, Y: 340}, 0, row.Y-340)
	settle(tt)
	for _, want := range []bool{true, false} {
		tt.Click(label)
		settle(tt)
		loaded, err := a.prefStore.Load()
		if err != nil || loaded.DecodePastedURLs != want {
			t.Fatalf("saved DecodePastedURLs = %v, want %v, err = %v", loaded.DecodePastedURLs, want, err)
		}
		if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" && want {
			saveSnapshotPNG(t, filepath.Join(dir, "settings-decode-urls.png"), tt)
		}
	}
}

// TestSettingsSnapshot renders the ⋯ menu and each settings tab, for review.
func TestSettingsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the settings")
	for _, name := range []string{"more-menu", "more-menu@dark", "more-menu@narrow", "export-menu", tabGeneral, "general@dark", tabAppearance, "appearance@dark", tabSpaces, "spaces-external", tabShortcuts, "shortcuts@dark", tabAbout, "about@dark", "about@narrow"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1240, 760)
			tab, variant, _ := strings.Cut(name, "@")
			if variant == "dark" {
				tt.SetDark(true)
			}
			if variant == "narrow" {
				tt.Resize(640, 500)
			}
			settle(tt)
			if tab == "more-menu" || tab == "export-menu" {
				tt.Click("更多")
				if tab == "export-menu" {
					tt.Click("导出")
				}
			} else if tab == "spaces-external" {
				a.openSystemFile(externalFile(t, "Snapshot.md", "# Snapshot\n"))
				settle(tt)
				a.openSettings(tabSpaces)
			} else {
				a.openSettings(tab)
			}
			for range 4 {
				tt.Frame()
			}
			file, err := os.Create(filepath.Join(dir, fmt.Sprintf("settings-%s.png", name)))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The word count and the format menu sit in the toolbar, beside the
// address, and leave with the editor in the export preview.
func TestToolbarCorner(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	r, ok := tt.Find("更多格式")
	if !ok || r.Y > 46 {
		t.Fatalf("format menu at %v, found %v", r, ok)
	}
	if _, ok := tt.Find("Markdown 源码模式 (⇧⌘M)"); ok {
		t.Fatal("the source toggle is still in the toolbar")
	}
	if err := tt.Click("更多格式"); err != nil {
		t.Fatal(err)
	}
	if menu := uitest.Menu(tt); !slices.Contains(menu, "文字") || !slices.Contains(menu, "段落") || !slices.Contains(menu, "插入") || slices.Contains(menu, "撤销") {
		t.Fatalf("format menu: %q", uitest.Menu(tt))
	}
	uitest.CloseMenu(tt)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if !a.doc.source {
		t.Fatal("⇧⌘M did not open the export preview")
	}
	if _, ok := tt.Find("更多格式"); ok {
		t.Fatal("format menu shown over the export preview")
	}
}

func TestCompactBlockMaxHeightSettings(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	// Create a document containing a 30-line code block before changing settings.
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line_%02d()", i))
	}
	if err := vault.Write(root(a), "LongCode.md", "# Code\n\n```go\n"+strings.Join(lines, "\n")+"\n```\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("LongCode.md")
	tt.Frame()
	codeBlockID := a.doc.ed.Doc.Blocks[1].ID
	if a.doc.ed.IsCodeCompact(codeBlockID) {
		t.Fatal("expected code block not compact before configuring CodeMaxHeight")
	}

	// Open Settings -> General and pick preset heights.
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("设置…"); err != nil {
		t.Fatal(err)
	}
	scrollSettingsTo(t, tt, "图片最大高度")
	if err := tt.Click("300"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("320"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "settings-general-compact.png")); err == nil {
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}
	if a.prefs.CodeMaxHeight != 300 || a.prefs.ImageMaxHeight != 320 {
		t.Fatalf("unexpected presets saved: code=%v image=%v", a.prefs.CodeMaxHeight, a.prefs.ImageMaxHeight)
	}

	// Type custom code block max height into its numeric px field and submit.
	if err := tt.Click("代码块最大高度 (px)"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("220")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.prefs.CodeMaxHeight != 220 {
		t.Fatalf("expected custom CodeMaxHeight 220 after Enter, got %v", a.prefs.CodeMaxHeight)
	}

	// Verify persistence on disk and live effect in editor.
	reloaded, err := a.prefStore.Load()
	if err != nil || reloaded.CodeMaxHeight != 220 || reloaded.ImageMaxHeight != 320 {
		t.Fatalf("reloaded prefs mismatch: %+v err=%v", reloaded, err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.doc.ed.IsCodeCompact(codeBlockID) {
		t.Fatal("expected live editor code block to compact after setting CodeMaxHeight=220")
	}
}

func TestMoreMenuHoverDoesNotLeakToEditor(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()
	bookmarkDoc(t, a, tt, "MenuHover.arcmd", "# Heading\n\nLine 1\n\nLine 2\n\nLine 3\n\nLine 4\n\nLine 5\n\nLine 6")

	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	item, ok := tt.Find("添加分屏")
	if !ok {
		t.Fatal("expected 添加分屏 item in more menu")
	}
	tt.MoveTo(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
	tt.Frame()
	if _, leaked := tt.Find("添加书签"); leaked {
		t.Fatal("hovering over more menu leaked to underlying editor block")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.moreMenuOpen {
		t.Fatal("Escape did not close more menu")
	}
	docRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing editor surface")
	}
	tt.MoveTo(ui.Point{X: docRect.X + docRect.W/2, Y: item.Y + item.H/2})
	tt.Frame()
	if _, ok := tt.Find("添加书签"); !ok {
		t.Fatal("expected editor hover to resume after closing more menu")
	}
}

func TestMoreMenuQuickControlsAndRowAlignment(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1120, 760)
	settle(tt)

	// Open the outline so "目录" is active inside the More quick-control popover.
	if !a.outlineOpen() {
		a.toggleOutline()
		settle(tt)
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	// Top quick view tiles align on a single horizontal strip with proper checkbox state.
	focusTile, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "专注模式")
	if !ok || focusTile.Checked {
		t.Fatalf("专注模式 tile = %+v, ok=%v; want unchecked RoleMenuItemCheckBox", focusTile, ok)
	}
	outlineTile, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "目录")
	if !ok || !outlineTile.Checked {
		t.Fatalf("目录 tile = %+v, ok=%v; want checked RoleMenuItemCheckBox", outlineTile, ok)
	}
	if d := focusTile.Bounds.Y - outlineTile.Bounds.Y; d < -2 || d > 2 {
		t.Fatalf("quick tiles not on same row: focusY=%.1f outlineY=%.1f", focusTile.Bounds.Y, outlineTile.Bounds.Y)
	}

	// Inline page width radio segments switch live without closing the popover.
	if err := tt.Click("较宽"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.prefs.Page != "wide" || !a.moreMenuOpen {
		t.Fatalf("inline page width failed: page=%q open=%v", a.prefs.Page, a.moreMenuOpen)
	}

	// Compare the horizontal offset of the first dark icon pixel inside a main
	// More menu action row ("添加分屏") against the "导出" submenu row ("导出 Markdown 文件"):
	// they must align closely without any extra 24-DIP left checkmark gutter.
	if err := tt.Click("导出"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	mainRow, ok := tt.Find("添加分屏")
	if !ok {
		t.Fatal("missing 添加分屏 row")
	}
	subRow, ok := tt.Find("导出 Markdown 文件")
	if !ok {
		t.Fatal("missing 导出 Markdown 文件 submenu row")
	}
	img := tt.Image()
	firstInkOffset := func(r ui.Rect) int {
		b := img.Bounds()
		y0 := max(b.Min.Y, int(r.Y)+4)
		y1 := min(b.Max.Y, int(r.Y+r.H)-4)
		x0 := max(b.Min.X, int(r.X)+2)
		x1 := min(b.Max.X, int(r.X)+48)
		for x := x0; x < x1; x++ {
			for y := y0; y < y1; y++ {
				px := img.RGBAAt(x, y)
				if px.R < 200 && px.G < 200 && px.B < 200 {
					return x - int(r.X)
				}
			}
		}
		return -1
	}
	mainOff := firstInkOffset(mainRow)
	subOff := firstInkOffset(subRow)
	if mainOff < 0 || subOff < 0 {
		t.Fatalf("failed to find icon pixels: mainOff=%d subOff=%d", mainOff, subOff)
	}
	if d := mainOff - subOff; d < -3 || d > 3 {
		t.Fatalf("more menu icon left offset=%d differs from submenu offset=%d (diff=%d)", mainOff, subOff, d)
	}
}

func TestSettingsCloseButtonAndShortcutSearch(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1200, 760)
	settle(tt)

	a.openSettings(tabShortcuts)
	settle(tt)

	// Search filters both customizable and fixed shortcuts live.
	if err := tt.Click("搜索快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Type("导出 PDF")
	settle(tt)
	if !tt.HasText("导出 PDF") {
		t.Fatalf("expected matching shortcut 导出 PDF; texts=%q", tt.Texts())
	}
	if tt.HasText("今日笔记") {
		t.Fatalf("unrelated shortcut 今日笔记 should be filtered out; texts=%q", tt.Texts())
	}

	// Clearing search restores full grouped list.
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("今日笔记") || !tt.HasText("文档与导航") {
		t.Fatalf("clearing search did not restore grouped shortcuts; texts=%q", tt.Texts())
	}

	// Floating close button closes Settings cleanly.
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.settingsOpen {
		t.Fatal("settings close button did not close settings modal")
	}
}

func TestSettingsDefaultSpacesDirChangeAndReset(t *testing.T) {
	a, tt := newTestApp(t)
	origPersonalRoot := a.state.ActiveSpace().Root
	a.openSettings(tabGeneral)
	tt.Frame()

	if !tt.HasText("新空间的默认位置") || !tt.HasText("更改…") {
		t.Fatalf("expected default spaces row with Change button: %q", tt.Texts())
	}
	if tt.HasText("恢复默认") {
		t.Fatalf("Reset button should be hidden when using default location: %q", tt.Texts())
	}

	// Setting an invalid path leaves the setting unchanged and notifies.
	notDir := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.setDefaultSpacesDir(notDir)
	tt.Frame()
	if a.prefs.SpacesDir != "" || !tt.HasText("所选路径不是有效文件夹。") {
		t.Fatalf("invalid folder should be rejected, SpacesDir=%q texts=%q", a.prefs.SpacesDir, tt.Texts())
	}

	// Setting a valid custom folder persists to prefs.json, shows Reset, and applies to new spaces only.
	customDir := filepath.Join(t.TempDir(), "CloudSpaces")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a.setDefaultSpacesDir(customDir)
	tt.Frame()
	if got := a.defaultSpacesDir(); got != customDir {
		t.Fatalf("defaultSpacesDir = %q, want %q", got, customDir)
	}
	if got := a.defaultRoot("Work"); got != filepath.Join(customDir, "Work") {
		t.Fatalf("defaultRoot(Work) = %q, want %q", got, filepath.Join(customDir, "Work"))
	}
	if !tt.HasText("恢复默认") || !tt.HasText(shortPath(customDir)) {
		t.Fatalf("expected Reset button and custom path in general settings: %q", tt.Texts())
	}
	loadedPrefs, err := a.prefStore.Load()
	if err != nil || loadedPrefs.SpacesDir != customDir {
		t.Fatalf("persisted SpacesDir = %q, err = %v", loadedPrefs.SpacesDir, err)
	}

	// Creating a new space uses the custom default directory without moving existing spaces.
	a.settingsOpen = false
	a.newSpaceForm()
	a.spaceForm.name = "Work"
	a.submitSpace()
	tt.Frame()
	if sp := a.state.ActiveSpace(); sp.Name != "Work" || sp.Root != filepath.Join(customDir, "Work") {
		t.Fatalf("new space = %+v, want root %q", sp, filepath.Join(customDir, "Work"))
	}
	if a.state.Spaces[0].Root != origPersonalRoot {
		t.Fatalf("existing Personal space root changed: %q -> %q", origPersonalRoot, a.state.Spaces[0].Root)
	}

	// Clicking Reset in General settings restores cfg.DocumentsDir.
	a.openSettings(tabGeneral)
	tt.Frame()
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.SpacesDir != "" || a.defaultSpacesDir() != a.cfg.DocumentsDir {
		t.Fatalf("reset failed: prefs=%q effective=%q", a.prefs.SpacesDir, a.defaultSpacesDir())
	}
	if tt.HasText("恢复默认") {
		t.Fatalf("Reset button should hide after resetting: %q", tt.Texts())
	}

	// Explicitly choosing the built-in default keeps SpacesDir empty.
	if err := os.MkdirAll(a.cfg.DocumentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a.setDefaultSpacesDir(a.cfg.DocumentsDir)
	if a.prefs.SpacesDir != "" {
		t.Fatalf("picking built-in default should clear override, got %q", a.prefs.SpacesDir)
	}
}

func TestSettingsCodeAutoFormatToggle(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	if a.prefs.NoCodeAutoFormat {
		t.Fatal("expected NoCodeAutoFormat false by default")
	}

	if err := vault.Write(root(a), "AutoFmt.md", "```json\n```\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("AutoFmt.md")
	tt.Frame()

	// Default on: pasting compact JSON formats it automatically.
	a.doc.ed.Focus()
	tt.Frame()
	leaf := a.doc.ed.Doc.Leaves()[0]
	a.doc.ed.SetSelection(leaf.Start, leaf.End)
	tt.SetClipboard(`{"b":1,"a":[2,3]}`)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	wantFormatted := "{\n  \"b\": 1,\n  \"a\": [\n    2,\n    3\n  ]\n}"
	if got := a.doc.ed.Doc.Blocks[0].Text(); got != wantFormatted {
		t.Fatalf("default auto-format paste = %q, want %q", got, wantFormatted)
	}

	// Open Settings -> General and disable auto-format.
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("设置…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollSettingsTo(t, tt, "粘贴代码时自动格式化")
	if err := tt.Click("粘贴代码时自动格式化"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.prefs.NoCodeAutoFormat {
		t.Fatal("expected NoCodeAutoFormat true after toggling off")
	}
	reloaded, err := a.prefStore.Load()
	if err != nil || !reloaded.NoCodeAutoFormat {
		t.Fatalf("persisted NoCodeAutoFormat = %v, err = %v", reloaded.NoCodeAutoFormat, err)
	}

	// Close settings and verify live editor now keeps raw pasted JSON.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.doc.ed.Focus()
	tt.Frame()
	leaf = a.doc.ed.Doc.Leaves()[0]
	a.doc.ed.SetSelection(leaf.Start, leaf.End)
	tt.SetClipboard(`{"x":1,"y":2}`)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if got := a.doc.ed.Doc.Blocks[0].Text(); got != `{"x":1,"y":2}` {
		t.Fatalf("with setting off, paste = %q, want raw JSON", got)
	}
}
