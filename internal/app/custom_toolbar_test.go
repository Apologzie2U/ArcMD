package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestCustomToolbarCatalogCoversAllValidItemsAndTranslations(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	if len(toolbarItemDefs) != len(prefs.ValidToolbarItems) {
		t.Fatalf("toolbarItemDefs len = %d; want %d", len(toolbarItemDefs), len(prefs.ValidToolbarItems))
	}
	for _, id := range prefs.ValidToolbarItems {
		def, ok := toolbarItemByID[id]
		if !ok {
			t.Fatalf("missing toolbarItemDef for %q", id)
		}
		if def.icon == nil && id != prefs.ToolbarSeparator || def.label == "" || def.group == "" {
			t.Fatalf("incomplete toolbarItemDef for %q: %+v", id, def)
		}
	}

	i18n.SetLanguage("en")
	for _, s := range []string{
		"自定义工具栏",
		"自定义工具栏…",
		"常用写作工具",
		"工具栏预览",
		"工具栏分隔符",
		"更多快捷工具",
		"新建文档默认使用一级标题",
		"打开样式配置文件",
		"重新载入样式配置",
		"Typora 标题键",
	} {
		got := i18n.T(s)
		if got == s || got == "" {
			t.Fatalf("missing English translation for %q (got %q)", s, got)
		}
	}
	for _, def := range toolbarItemDefs {
		if got := i18n.T(def.label); got == "" {
			t.Fatalf("empty English label for %q", def.id)
		}
	}
}

func TestCustomToolbarModalPresetReorderRemoveAndPersistence(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	if len(a.activeToolbarItems()) != 0 {
		t.Fatalf("default toolbar items = %v; want empty", a.activeToolbarItems())
	}

	// Open from Settings -> Appearance -> 自定义工具栏…
	a.openSettings(tabAppearance)
	scrollSettingsTo(t, tt, "自定义工具栏…")
	if err := tt.Click("自定义工具栏…"); err != nil {
		t.Fatalf("click 自定义工具栏… in Appearance settings: %v", err)
	}
	tt.Frame()
	if a.settingsOpen || !a.toolbarModal.open {
		t.Fatalf("expected settings closed and toolbar modal open: settings=%v modal=%v", a.settingsOpen, a.toolbarModal.open)
	}

	// Apply 常用写作工具 preset.
	if err := tt.Click("常用写作工具"); err != nil {
		t.Fatalf("click 常用写作工具: %v", err)
	}
	tt.Frame()
	if !slices.Equal(a.activeToolbarItems(), toolbarCommonPreset) {
		t.Fatalf("after preset: got %v; want %v", a.activeToolbarItems(), toolbarCommonPreset)
	}
	saved, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.ToolbarItems, toolbarCommonPreset) {
		t.Fatalf("persisted toolbarItems = %v; want %v", saved.ToolbarItems, toolbarCommonPreset)
	}

	// Move across the midpoint of a neighbor in either direction.
	dragToolbarTool(t, tt, "表格（工具栏预览）", "代码块（工具栏预览）", .85)
	if got := a.activeToolbarItems(); got[0] != "code-block" || got[1] != "table" {
		t.Fatalf("after drag to the right: %v", got)
	}
	dragToolbarTool(t, tt, "表格（工具栏预览）", "代码块（工具栏预览）", .15)
	if !slices.Equal(a.activeToolbarItems(), toolbarCommonPreset) {
		t.Fatalf("after drag to the left: %v", a.activeToolbarItems())
	}

	dragToolbarTool(t, tt, "高亮块（工具栏预览）", "高亮块", .5)
	if slices.Contains(a.activeToolbarItems(), "callout") {
		t.Fatalf("callout still active after dropping on the catalog: %v", a.activeToolbarItems())
	}

	// Close with 完成 button.
	if err := tt.Click("完成"); err != nil {
		t.Fatalf("click 完成: %v", err)
	}
	tt.Frame()
	if a.toolbarModal.open {
		t.Fatal("modal still open after 完成")
	}

	// Reopen via Command Palette (⌘K) and clear all, then close with Esc.
	a.openPalette()
	a.palette.query = "自定义工具栏"
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.toolbarModal.open {
		t.Fatal("expected modal open from command palette")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatalf("click 清空: %v", err)
	}
	tt.Frame()
	if len(a.activeToolbarItems()) != 0 {
		t.Fatalf("expected empty after 清空, got %v", a.activeToolbarItems())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.toolbarModal.open {
		t.Fatal("modal still open after Escape")
	}

	// Also verify editor Options.OnCustomizeToolbar wires to openCustomToolbar.
	opts := a.editorOptionsFor(800, false, a.doc)
	if opts.OnCustomizeToolbar == nil {
		t.Fatal("editorOptionsFor.OnCustomizeToolbar is nil")
	}
	opts.OnCustomizeToolbar()
	if !a.toolbarModal.open {
		t.Fatal("OnCustomizeToolbar did not open custom toolbar modal")
	}
	a.toolbarModal.open = false
}

func TestCustomToolbarActionsReadOnlySourceAndNarrowHide(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Test.md", "# Title\n\nHello world\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Test.md")
	a.setToolbarItems([]string{"table", "code-block", "math", "callout", "bold", "source"})
	focusDocument(a, tt)

	// Narrow window (<520 cardWidth) hides custom toolbar items cleanly.
	tt.Resize(480, 640)
	tt.Frame()
	if _, ok := tt.Find("表格"); ok {
		t.Fatal("expected custom toolbar items hidden when cardWidth < 520")
	}

	// Restore wide window: custom toolbar buttons appear.
	tt.Resize(1240, 800)
	tt.Frame()
	if _, ok := tt.Find("表格"); !ok {
		t.Fatal("expected 表格 button visible in wide window")
	}

	// Place caret on "Hello world" and click 表格 quick button.
	leaves := a.doc.ed.Doc.Leaves()
	a.doc.ed.SetSelection(leaves[1].Start, leaves[1].End)
	tt.Frame()
	if err := tt.Click("粗体"); err != nil {
		t.Fatalf("click 粗体: %v", err)
	}
	tt.Frame()
	if !a.doc.ed.Doc.Blocks[1].Runs[0].Style.Bold {
		t.Fatalf("expected paragraph text bolded, runs=%+v", a.doc.ed.Doc.Blocks[1].Runs)
	}

	// Insert table via quick toolbar button.
	beforeBlocks := len(a.doc.ed.Doc.Blocks)
	if err := tt.Click("表格"); err != nil {
		t.Fatalf("click 表格: %v", err)
	}
	tt.Frame()
	hasTable := false
	for _, b := range a.doc.ed.Doc.Blocks {
		if b.Kind == "table" {
			hasTable = true
			break
		}
	}
	if !hasTable || len(a.doc.ed.Doc.Blocks) <= beforeBlocks {
		t.Fatalf("expected table inserted, blocks=%v", kindsOf(a))
	}

	// Read-only mode disables mutating toolbar actions while keeping 源码模式 active.
	a.doc.ed.SetReadOnly(true)
	tt.Frame()
	revBefore := a.doc.ed.Revision()
	a.runToolbarItem(a.doc, "code-block")
	if a.doc.ed.Revision() != revBefore {
		t.Fatal("expected code-block toolbar action to no-op in ReadOnly mode")
	}

	// Clicking 源码模式 switches to source mode and stays clickable to switch back.
	if err := tt.Click("源码模式"); err != nil {
		t.Fatalf("click 源码模式: %v", err)
	}
	tt.Frame()
	if !a.doc.source {
		t.Fatal("expected document in source mode")
	}
	if err := tt.Click("源码模式"); err != nil {
		t.Fatalf("click 源码模式 in source mode: %v", err)
	}
	tt.Frame()
	if a.doc.source {
		t.Fatal("expected document back in rich text mode")
	}
	a.doc.ed.SetReadOnly(false)

	// Exercise remaining quick-action handlers directly to ensure all 23 wire cleanly.
	picked := false
	a.pickFiles = func(done func([]string)) { picked = true }
	for _, id := range []string{
		"code-block", "math", "inline-math", "callout", "task", "bullet",
		"numbered", "quote", "toggle", "rule", "columns", "mermaid",
		"italic", "underline", "strike", "highlight", "inline-code", "annotate", "link", "image",
	} {
		a.runToolbarItem(a.doc, id)
	}
	if !picked {
		t.Fatal("expected image toolbar action to invoke pickImages")
	}
}

func TestHighlightToolbarPaletteMoreMenuAndI18n(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	// 1. Custom toolbar "highlight" toggles highlight on selection.
	a.setToolbarItems([]string{"highlight"})
	tt.Frame()
	if a.doc == nil || a.doc.ed == nil {
		t.Fatal("expected active rich editor")
	}
	a.doc.ed.Focus()
	leaf := a.doc.ed.Doc.Leaves()[0]
	a.doc.ed.SetSelection(leaf.Start, min(leaf.End, leaf.Start+4))
	tt.Frame()
	if a.toolbarItemActive(a.doc, "highlight") {
		t.Fatal("expected highlight toolbar item inactive initially")
	}
	a.runToolbarItem(a.doc, "highlight")
	tt.Frame()
	if !a.toolbarItemActive(a.doc, "highlight") || a.doc.ed.CurrentStyle().Highlight != "light-yellow" {
		t.Fatalf("toolbar highlight did not activate: active=%v hl=%q", a.toolbarItemActive(a.doc, "highlight"), a.doc.ed.CurrentStyle().Highlight)
	}

	// 2. Command palette "高亮" toggles highlight off.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("高亮")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.doc.ed.CurrentStyle().Highlight != "" {
		t.Fatalf("palette 高亮 did not toggle highlight off: %q", a.doc.ed.CurrentStyle().Highlight)
	}

	// 3. Top "更多格式" -> "文字" -> "高亮" toggles highlight on.
	if err := tt.Click("更多格式"); err != nil {
		t.Fatalf("click 更多格式: %v", err)
	}
	tt.Frame()
	if err := tt.Click("文字"); err != nil {
		t.Fatalf("click 文字 submenu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("高亮"); err != nil {
		t.Fatalf("click 高亮 in 更多格式->文字: %v", err)
	}
	tt.Frame()
	if a.doc.ed.CurrentStyle().Highlight != "light-yellow" {
		t.Fatalf("更多格式->文字->高亮 did not enable highlight: %q", a.doc.ed.CurrentStyle().Highlight)
	}

	// 4. i18n coverage for en and zh-Hant.
	prev := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	i18n.SetLanguage("en")
	for _, k := range []string{"高亮", "文字高亮", "Markdown：==文本=="} {
		if got := i18n.T(k); got == k || got == "" {
			t.Errorf("missing en translation for %q (got %q)", k, got)
		}
	}
	i18n.SetLanguage("zh-Hant")
	for _, k := range []string{"高亮", "文字高亮", "Markdown：==文本=="} {
		if got := i18n.T(k); got == "" {
			t.Errorf("empty zh-Hant translation for %q", k)
		}
	}
}

func TestSettingsNoDefaultTitleToggleAndPaletteHeadingLabels(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Frame()

	// Toggle 新建文档默认使用一级标题 in Settings -> General -> Writing.
	a.openSettings(tabGeneral)
	tt.Frame()
	if a.prefs.NoDefaultTitle {
		t.Fatal("expected NoDefaultTitle false by default")
	}
	if err := tt.Click("新建文档默认使用一级标题"); err != nil {
		t.Fatalf("click 新建文档默认使用一级标题: %v", err)
	}
	tt.Frame()
	if !a.prefs.NoDefaultTitle {
		t.Fatal("expected NoDefaultTitle true after clicking toggle")
	}
	saved, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.NoDefaultTitle {
		t.Fatal("expected noDefaultTitle persisted in prefs.json")
	}
	a.settingsOpen = false
	tt.Frame()

	// Verify palette heading commands display dynamic keyLabel("heading-1".."heading-6").
	a.applyTyporaHeadings()
	a.openPalette()
	a.palette.query = "转换为二级标题"
	a.modelChanged()
	tt.Frame()
	wantHint := a.keyLabel("heading-2")
	if wantHint == "" || !tt.HasText(wantHint) {
		t.Fatalf("expected palette to display dynamic heading-2 shortcut %q, texts=%v", wantHint, tt.Texts())
	}
}

func TestIssue92ToolbarAndHeadingSnapshots(t *testing.T) {
	toolbarOut := os.Getenv("ARCMD_TOOLBAR_PNG")
	h2Out := os.Getenv("ARCMD_HEADING_H2_PNG")
	if toolbarOut == "" && h2Out == "" {
		dir := snapshotDir(t, "set ARCMD_SNAPSHOT, ARCMD_TOOLBAR_PNG, or ARCMD_HEADING_H2_PNG to render snapshots")
		toolbarOut = filepath.Join(dir, "toolbar.png")
		h2Out = filepath.Join(dir, "heading-h2.png")
	}

	if toolbarOut != "" {
		a, tt := newTestApp(t)
		tt.Resize(1040, 764)
		tt.SetScale(2)
		if err := vault.Write(root(a), "写作笔记.md", "# 写作笔记\n"); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("写作笔记.md")
		a.setToolbarItems([]string{"source", "columns", "whiteboard", prefs.ToolbarSeparator, "table", "inline-code", prefs.ToolbarSeparator, "numbered"})
		a.openCustomToolbar()
		settle(tt)
		if err := os.MkdirAll(filepath.Dir(toolbarOut), 0o755); err != nil {
			t.Fatal(err)
		}
		savePNG(t, toolbarOut, tt)
	}

	if h2Out != "" {
		a, tt := newTestApp(t)
		tt.Resize(1240, 820)
		md := strings.Join([]string{
			"## 美剧观察笔记",
			"",
			"不用强制一级标题，文档首行可以直接从 **二级标题** 自然开始，自动命名文件并同步左侧目录。",
			"",
			"### 近期在看",
			"",
			"- **人生切割术（Severance）** — 冷峻克制的空间叙事与双线悬念",
			"- **熊家餐馆（The Bear）** — 高密度剪辑下的厨房群像与成长",
			"",
			"### 剧集评分记录",
			"",
			"| 剧名 | 季数 | 印象 |",
			"| --- | --- | --- |",
			"| Severance | S2 | 构图极简，节奏精准 |",
			"| The Bear | S3 | 情绪真挚，配乐出色 |",
			"",
		}, "\n")
		if err := vault.Write(root(a), "美剧观察笔记.md", md); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("美剧观察笔记.md")
		for range 4 {
			tt.Frame()
		}
		if err := os.MkdirAll(filepath.Dir(h2Out), 0o755); err != nil {
			t.Fatal(err)
		}
		savePNG(t, h2Out, tt)
	}
}

// dragToolbarTool uses window coordinates because a drop on either half of a
// tool selects a different gap, including the two sides of a narrow divider.
func dragToolbarTool(t *testing.T, tt *ui.Tester, from, to string, fraction float32) {
	t.Helper()
	// Start a separate gesture at the settled controls. The hover tests
	// exercise the positions in motion before a drop or cancellation.
	tt.Advance(listAnim.Duration)
	source, ok := tt.Find(from)
	if !ok {
		t.Fatalf("drag source %q missing", from)
	}
	target, ok := tt.Find(to)
	if !ok {
		t.Fatalf("drop target %q missing", to)
	}
	tt.Press(source.Center(), 0)
	end := ui.Point{X: target.X + fraction*target.W, Y: target.Center().Y}
	tt.MoveTo(end)
	tt.Frame()
	tt.Release(end)
	tt.Frame()
}

func TestCustomToolbarDragsFromCatalogAndMovesIndividualDividers(t *testing.T) {
	a, tt := newTestApp(t)
	a.openCustomToolbar()
	tt.Frame()
	revision := a.doc.ed.Revision()
	check := func(want ...string) {
		t.Helper()
		if got := a.activeToolbarItems(); !slices.Equal(got, want) {
			t.Fatalf("toolbar = %v, want %v", got, want)
		}
		saved, err := a.prefStore.Load()
		if err != nil || !slices.Equal(saved.ToolbarItems, want) {
			t.Fatalf("persisted toolbar = %v, want %v (err %v)", saved, want, err)
		}
	}
	if err := tt.Click("表格"); err != nil {
		t.Fatal(err)
	}
	check()
	dragToolbarTool(t, tt, "表格", "将工具或分隔符拖到这里", .5)
	check("table")
	dragToolbarTool(t, tt, "工具栏分隔符", "表格（工具栏预览）", .85)
	dragToolbarTool(t, tt, "代码块", "工具栏分隔符 1（工具栏预览）", .85)
	dragToolbarTool(t, tt, "工具栏分隔符", "代码块（工具栏预览）", .85)
	dragToolbarTool(t, tt, "链接", "工具栏分隔符 2（工具栏预览）", .85)
	check("table", "separator", "code-block", "separator", "link")
	dragToolbarTool(t, tt, "工具栏分隔符 2（工具栏预览）", "表格（工具栏预览）", .15)
	check("separator", "table", "separator", "code-block", "link")
	dragToolbarTool(t, tt, "工具栏分隔符 1（工具栏预览）", "工具栏分隔符", .5)
	check("table", "separator", "code-block", "link")

	if err := tt.Click("表格（工具栏预览）"); err != nil {
		t.Fatal(err)
	}
	dragToolbarTool(t, tt, "表格（工具栏预览）", "完成", .5)
	check("table", "separator", "code-block", "link")
	if a.doc.ed.Revision() != revision {
		t.Fatal("arranging the toolbar edited the document")
	}

	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	divider, ok := tt.AccessByRole(ui.RoleSeparator, "工具栏分隔符")
	if !ok {
		t.Fatal("missing passive separator in the document toolbar")
	}
	table, tableOK := tt.Find("表格")
	code, codeOK := tt.Find("代码块")
	if !tableOK || !codeOK || !(table.X+table.W <= divider.Bounds.X && divider.Bounds.X+divider.Bounds.W <= code.X) {
		t.Fatalf("incorrect order in live toolbar: table %v, divider %v, code %v", table, divider.Bounds, code)
	}
	tt.ClickAt(divider.Bounds.Center())
	if a.doc.ed.Revision() != revision {
		t.Fatal("clicking a divider edited the document")
	}
}

func TestCustomToolbarKeyboardAndNarrowDialog(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(420, 660)
	a.openCustomToolbar()
	tt.Frame()
	if err := tt.Focus("工具栏分隔符"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.Focused("工具栏分隔符 1（工具栏预览）") {
		t.Fatal("keyboard add did not focus the new preview item")
	}
	if err := tt.Focus("表格"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !slices.Equal(a.activeToolbarItems(), []string{"table", "separator"}) || !tt.Focused("表格（工具栏预览）") {
		t.Fatalf("keyboard reorder lost focus or moved the wrong item: %v", a.activeToolbarItems())
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if !tt.Focused("工具栏分隔符 1（工具栏预览）") {
		t.Fatal("removing a tool lost keyboard focus")
	}
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if !tt.Focused("工具栏分隔符") || len(a.activeToolbarItems()) != 0 {
		t.Fatal("removing the last item did not return focus to the catalog")
	}
}

func TestCustomToolbarInlineWidthIncludesNarrowDividers(t *testing.T) {
	items := []string{"source", "separator", "table", "link", "separator", "math", "image"}
	if n := toolbarInlineCount(items, minToolbarCardWidth); n != len(items) {
		t.Fatalf("only %d of %d fitting items are inline", n, len(items))
	}
	if n := toolbarInlineCount(append(items, "code-block"), minToolbarCardWidth); n != 6 {
		t.Fatalf("overflow should reserve one button, got %d inline", n)
	}
}

func TestCustomToolbarDragIntoScrolledPreviewAndCancel(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(440, 680)
	a.setToolbarItems(prefs.ValidToolbarItems)
	a.openCustomToolbar()
	settle(tt)
	strip, ok := tt.AccessByRole(ui.RoleToolbar, "工具栏预览")
	if !ok {
		t.Fatal("missing preview")
	}
	tt.Scroll(strip.Bounds.Center(), 1200, 0)
	settle(tt)
	target, ok := tt.Find("源码模式（工具栏预览）")
	if !ok || !strip.Bounds.Contains(target.Center()) {
		t.Fatalf("right end did not scroll into view: target %v, strip %v", target, strip.Bounds)
	}
	from, ok := tt.Find("工具栏分隔符")
	if !ok {
		t.Fatal("missing divider tile")
	}
	end := ui.Point{X: target.X + target.W/4, Y: target.Center().Y}
	before := slices.Clone(a.activeToolbarItems())
	tt.Press(from.Center(), 0)
	tt.MoveTo(end)
	tt.Frame()
	if !slices.Equal(before, a.activeToolbarItems()) {
		t.Fatal("hover committed before release")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(end)
	tt.Frame()
	if !a.toolbarModal.open || !slices.Equal(before, a.activeToolbarItems()) {
		t.Fatal("Escape did not cancel just the drag")
	}
	dragToolbarTool(t, tt, "工具栏分隔符", "源码模式（工具栏预览）", .25)
	want := slices.Insert(before, slices.Index(before, "source"), prefs.ToolbarSeparator)
	if got := a.activeToolbarItems(); !slices.Equal(got, want) {
		t.Fatalf("scrolled drop: got %v, want %v", got, want)
	}
}

func TestCustomToolbarOverflowGroupsOnlyActions(t *testing.T) {
	a, _ := newTestApp(t)
	a.setToolbarItems([]string{"source", "table", "code-block", "columns", "whiteboard", "separator", "image", "separator", "link", "separator", "separator", "bold", "separator"})
	tt := ui.NewTester(func() { a.customToolbarCorner(a.doc, minToolbarCardWidth) }, 640, 480)
	tt.Frame()
	if err := tt.Click("更多快捷工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := uitest.Menu(tt), []string{"图片", "链接", "粗体", "自定义工具栏…"}; !slices.Equal(got, want) {
		t.Fatalf("overflow menu = %v, want %v", got, want)
	}
	separators := 0
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleSeparator && item.Name == "" {
			separators++
		}
	}
	if separators != 3 {
		t.Fatalf("two tool groups and Customize should be separated exactly once at each boundary: found %d dividers", separators)
	}
}

func TestCustomToolbarNarrowDarkSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the narrow toolbar picker")
	a, tt := newTestApp(t)
	a.state.ActiveSpace().SetTheme(space.Theme{Colors: []string{"#7394B5"}, Appearance: space.AppearanceDark, Intensity: .6})
	tt.SetDark(true)
	tt.Resize(420, 660)
	a.setToolbarItems([]string{"table", "link", prefs.ToolbarSeparator, "source"})
	a.openCustomToolbar()
	settle(tt)
	savePNG(t, filepath.Join(dir, "toolbar-narrow-dark.png"), tt)
}

func TestCustomToolbarOpenDialogResizesWithItsWindow(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(420, 660)
	a.openCustomToolbar()
	settle(tt)
	for _, width := range []float32{420, 1040, 420} {
		tt.Resize(width, 740)
		settle(tt)
		strip, ok := tt.AccessByRole(ui.RoleToolbar, "工具栏预览")
		if !ok || strip.Bounds.X < 0 || strip.Bounds.X+strip.Bounds.W > width || (width == 1040 && strip.Bounds.W < 500) {
			t.Fatalf("preview did not fit window %.0f: %v", width, strip.Bounds)
		}
		for _, item := range tt.AccessAll() {
			if item.Role == ui.RoleDialog && (strip.Bounds.X < item.Bounds.X || strip.Bounds.X+strip.Bounds.W > item.Bounds.X+item.Bounds.W) {
				t.Fatalf("preview %v escaped the dialog %v after resize to %.0f", strip.Bounds, item.Bounds, width)
			}
		}
		table, ok1 := tt.Find("表格")
		link, ok2 := tt.Find("链接")
		if !ok1 || !ok2 || (link.Y == table.Y) != (width == 1040) {
			t.Fatalf("catalog did not reflow at width %.0f: table %v link %v", width, table, link)
		}
	}
}
