package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestSourceModeEditAutosaveAndRoundTrip(t *testing.T) {
	a, tt := newTestApp(t)
	// Raw Markdown with broken/incompatible syntax and no trailing newline.
	raw := "# Raw Title\n\n| A | B |\n| ---\n| 1 | 2 |"
	if err := vault.Write(root(a), "Broken.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Broken.md")
	tt.Frame()

	// Entering source mode shows exact raw disk bytes without marking dirty.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if !a.doc.source {
		t.Fatal("⇧⌘M did not enter source mode")
	}
	if a.doc.preview != raw {
		t.Fatalf("source buffer altered untouched file:\ngot:  %q\nwant: %q", a.doc.preview, raw)
	}
	if a.doc.dirty() {
		t.Fatal("entering source mode marked untouched file dirty")
	}

	// Fix the broken table separator directly in source mode.
	fixed := "# Raw Title\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n<!-- keep comment -->\n"
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.SetClipboard(fixed)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if !a.doc.dirty() || !tt.HasText("已修改") {
		t.Fatalf("editing in source mode did not mark document dirty: dirty=%v texts=%q", a.doc.dirty(), tt.Texts())
	}

	// Autosave writes the exact raw Markdown to disk.
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("document stayed dirty after autosave in source mode")
	}
	onDisk, err := vault.Read(root(a), "Broken.md")
	if err != nil {
		t.Fatal(err)
	}
	if onDisk != fixed {
		t.Fatalf("saved disk text mismatch:\ngot:  %q\nwant: %q", onDisk, fixed)
	}

	// Returning to rich mode parses the fixed table and stays clean.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if a.doc.source {
		t.Fatal("⇧⌘M did not return to rich mode")
	}
	if a.doc.dirty() {
		t.Fatal("returning to rich mode after source autosave became spuriously dirty")
	}
	hasTable := false
	for _, b := range a.doc.ed.Doc.Blocks {
		if b.Kind == "table" {
			hasTable = true
			break
		}
	}
	if !hasTable {
		t.Fatalf("fixed table syntax did not parse into table block: %+v", a.doc.ed.Doc.Blocks)
	}

	// One Cmd+Z in rich mode undoes the entire source-mode edit cleanly.
	a.doc.ed.Undo()
	tt.Frame()
	if !a.doc.dirty() {
		t.Fatal("undoing source edit in rich mode did not mark document dirty")
	}
	if a.doc.ed.Doc.ImportSource != raw {
		t.Fatalf("undo did not restore original ImportSource:\ngot:  %q\nwant: %q", a.doc.ed.Doc.ImportSource, raw)
	}
}

func TestSourceModeFormattingOnlyEditPreserved(t *testing.T) {
	a, tt := newTestApp(t)
	orig := "* alpha\n* beta\n"
	if err := vault.Write(root(a), "List.md", orig); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("List.md")
	tt.Frame()

	a.toggleSource()
	tt.Frame()
	a.doc.preview = "- alpha\n- beta\n"
	tt.Frame()

	// Switch back to rich mode BEFORE autosave fires: formatting-only change must remain dirty and save!
	a.toggleSource()
	tt.Frame()
	if !a.doc.dirty() {
		t.Fatal("formatting-only edit in source mode was lost when returning to rich mode")
	}
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	got, err := vault.Read(root(a), "List.md")
	if err != nil {
		t.Fatal(err)
	}
	if got != "- alpha\n- beta\n" {
		t.Fatalf("saved formatting-only change mismatch:\ngot:  %q\nwant: %q", got, "- alpha\n- beta\n")
	}
}

func TestSourceModeUndoAfterAutosaveAndNoAutosave(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "UndoSource.md", "# Alpha\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("UndoSource.md")
	tt.Frame()

	// Edit in source mode, let autosave write, then undo inside source mode.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	tt.Type("Extra ")
	tt.Frame()
	edited := a.doc.preview
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("expected clean after source autosave")
	}
	if got, _ := vault.Read(root(a), "UndoSource.md"); got != edited {
		t.Fatalf("disk did not get edited text: %q", got)
	}

	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if a.doc.preview != "# Alpha\n" {
		t.Fatalf("Cmd+Z inside source mode did not revert preview: %q", a.doc.preview)
	}
	if !a.doc.dirty() {
		t.Fatal("undoing back to pre-edit text after autosave did not mark document dirty against newer disk")
	}
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	if got, _ := vault.Read(root(a), "UndoSource.md"); got != "# Alpha\n" || a.doc.dirty() {
		t.Fatalf("reverted text did not re-save: dirty=%v disk=%q", a.doc.dirty(), got)
	}

	// With autosave off: edit -> save -> undo in source -> exit to rich must stay dirty.
	a.prefs.NoAutosave = true
	tt.Type("Again ")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("Cmd+S in source mode did not clear dirty")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if !a.doc.dirty() {
		t.Fatal("undo after Cmd+S did not mark dirty")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if a.doc.source || !a.doc.dirty() {
		t.Fatalf("exiting source mode with unsaved undo must remain dirty: source=%v dirty=%v", a.doc.source, a.doc.dirty())
	}
}

func TestSourceModeReadOnlyLock(t *testing.T) {
	a, tt := newTestApp(t)
	a.doc.ed.SetReadOnly(true)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	before := a.doc.preview
	if !tt.HasText("只读") {
		t.Fatal("read-only badge missing in source mode")
	}
	tt.Type("blocked")
	tt.Frame()
	if a.doc.preview != before {
		t.Fatalf("read-only source editor accepted edits: %q", a.doc.preview)
	}

	// Unlock right from the source header bar.
	if err := tt.Click("解除只读"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.ed.ReadOnly {
		t.Fatal("clicking unlock did not clear ReadOnly")
	}
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Type("ok")
	tt.Frame()
	if a.doc.preview == before {
		t.Fatal("unlocked source editor did not accept typing")
	}
}

func TestSourceModeUnsavedPromptAndDiskConflict(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.NoAutosave = true
	if err := vault.Write(root(a), "Manual.md", "# Original\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Manual.md")
	tt.Frame()

	a.toggleSource()
	tt.Frame()
	a.doc.preview = "# Edited In Source\n"
	tt.Frame()

	// Navigating away with autosave off prompts to save.
	a.open("Journal/Ideas.md")
	tt.Frame()
	if !a.unsaved.open {
		t.Fatal("expected unsaved prompt when leaving source-edited document with autosave off")
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.rel != "Journal/Ideas.md" {
		t.Fatalf("did not navigate after saving source edits: %q", a.doc.rel)
	}
	if got, _ := vault.Read(root(a), "Manual.md"); got != "# Edited In Source\n" {
		t.Fatalf("unsaved prompt Save did not persist source edits: %q", got)
	}

	// Re-open Manual.md in source mode, edit, then simulate external disk change.
	a.open("Manual.md")
	a.toggleSource()
	tt.Frame()
	a.doc.preview = "# Local Source Edit\n"
	tt.Frame()
	if err := vault.Write(root(a), "Manual.md", "# External Disk Edit\n"); err != nil {
		t.Fatal(err)
	}
	a.checkDisk()
	tt.Frame()
	if !a.doc.conflict || !tt.HasText("保留我的修改") {
		t.Fatalf("conflict bar not shown in source mode: conflict=%v texts=%q", a.doc.conflict, tt.Texts())
	}
	if err := tt.Click("保留我的修改"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.conflict {
		t.Fatal("conflict not cleared after keeping mine")
	}
	if got, _ := vault.Read(root(a), "Manual.md"); got != "# Local Source Edit\n" {
		t.Fatalf("keep mine did not write source edits: %q", got)
	}
}

func TestSourceModeFindReplaceAndTabIndent(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Syntax.md", "foo one\nfoo two\nfoo three\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Syntax.md")
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// Tab indents, Shift+Tab unindents, both undoable.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !strings.HasPrefix(a.doc.preview, "  foo one") {
		t.Fatalf("Tab did not insert 2-space indent: %q", a.doc.preview)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if !strings.HasPrefix(a.doc.preview, "foo one") {
		t.Fatalf("Shift+Tab did not unindent line: %q", a.doc.preview)
	}

	// Open inline find & replace via Cmd+Shift+H.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	tt.Frame()
	if !a.doc.sourceFind.open || !a.doc.sourceFind.replace {
		t.Fatalf("⇧⌘H did not open source find+replace bar: %+v", a.doc.sourceFind)
	}
	tt.Type("foo")
	tt.Frame()
	if len(a.doc.sourceFind.matches) != 3 || !tt.HasText("1 / 3") {
		t.Fatalf("expected 3 matches with '1 / 3', got %d texts=%q", len(a.doc.sourceFind.matches), tt.Texts())
	}

	if err := tt.Click("替换为"); err != nil {
		t.Fatal(err)
	}
	tt.Type("bar")
	tt.Frame()
	if err := tt.Click("替换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.preview != "bar one\nfoo two\nfoo three\n" {
		t.Fatalf("single replace mismatch: %q", a.doc.preview)
	}
	if err := tt.Click("全部替换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.preview != "bar one\nbar two\nbar three\n" {
		t.Fatalf("replace all mismatch: %q", a.doc.preview)
	}

	// Esc closes find bar and refocuses source editor.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.doc.sourceFind.open {
		t.Fatal("Escape did not close source find bar")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.doc.preview != "bar one\nfoo two\nfoo three\n" {
		t.Fatalf("one undo should restore the batch: %q", a.doc.preview)
	}
}

func TestSourceFindReplaceWithEmptyText(t *testing.T) {
	a, tt := newTestApp(t)
	if err := vault.Write(root(a), "Single.md", "待删"); err != nil {
		t.Fatal(err)
	}
	a.open("Single.md")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("待删")
	if err := tt.Click("展开替换"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("替换为") {
		t.Fatal("expanding after a source search should focus the replacement")
	}
	if err := tt.Click("查找"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if len(a.doc.sourceFind.matches) != 0 {
		t.Fatal("clearing the query left stale matches")
	}
	tt.Type("待删")
	if err := tt.Click("全部替换"); err != nil {
		t.Fatal(err)
	}
	if a.doc.preview != "" || len(a.doc.sourceFind.matches) != 0 || !tt.HasExactText("无匹配") {
		t.Fatalf("deleting the last match left source %q, matches %v", a.doc.preview, a.doc.sourceFind.matches)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.doc.preview != "待删" {
		t.Fatalf("undo did not restore source text: %q", a.doc.preview)
	}
}

func TestDocumentReplaceMenuAndPalette(t *testing.T) {
	for _, mode := range []string{"rich text", "source"} {
		t.Run(mode, func(t *testing.T) {
			_, tt := newTestApp(t)
			if mode == "source" {
				tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
			}
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("查找和替换"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("查找") || !tt.HasExactText("全部替换") {
				t.Fatal("document menu did not open replace in the visible editor")
			}
			if err := tt.Click("替换为"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
			if !tt.Focused("查找") {
				t.Fatal("reopening replace should return focus to the query")
			}
			tt.Key(0, ui.KeyEscape)

			tt.Key(ui.Cmd, ui.KeyK)
			tt.Type("查找和替换")
			if err := tt.Click("查找和替换"); err != nil {
				t.Fatal(err)
			}
			if !tt.Focused("查找") || !tt.HasExactText("全部替换") {
				t.Fatal("command palette did not open replace in the visible editor")
			}
		})
	}
}

func TestSourceModeFocusWindowSearchQAAndArcmd(t *testing.T) {
	a, tt := newTestApp(t)
	a.toggleSource()
	tt.Frame()
	a.doc.preview = "# UniqueSourceHeading\n\nLiveSourceToken99\n"
	tt.Frame()

	// Live search and QA space immediately observe unsaved source edits.
	if !strings.Contains(a.doc.plainText(), "LiveSourceToken99") {
		t.Fatalf("plainText missed unsaved source edit: %q", a.doc.plainText())
	}
	if hits := a.liveIndex().Search("LiveSourceToken99", nil, 5); len(hits) == 0 {
		t.Fatal("liveIndex did not find unsaved source edit")
	}
	fs := a.qaSpace(a.state.ActiveSpace().ID)
	page, err := fs.Page(a.doc.rel)
	if err != nil || !strings.Contains(strings.Join(page.Lines, "\n"), "LiveSourceToken99") {
		t.Fatalf("qaSpace live page missed unsaved source edit: err=%v page=%+v", err, page)
	}

	// Focus mode renders the editable source view instead of blocking it.
	a.toggleFocus()
	tt.Frame()
	if tt.HasText("专注模式下没有可编辑的文档。") || !tt.HasText("Markdown 源码") {
		t.Fatalf("focus mode did not show editable source view: %q", tt.Texts())
	}
	a.toggleFocus()
	tt.Frame()

	// Standalone window supports toggling source mode.
	var made []*fakeWindow
	a.newWindow = func(title string, view func(), close func() bool) windowHandle {
		w := &fakeWindow{title: title, view: view, close: close}
		made = append(made, w)
		return w
	}
	a.openInWindow(a.state.ActiveSpace(), "Journal/Ideas.md")
	if len(made) != 1 {
		t.Fatalf("expected 1 standalone window, got %d", len(made))
	}
	wt := ui.NewTester(made[0].view, 900, 700)
	wt.Frame()
	wt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	wt.Frame()
	if !wt.HasText("Markdown 源码") {
		t.Fatalf("standalone window did not open source mode: %q", wt.Texts())
	}

	// Legacy .arcmd file also supports bidirectional source editing & save.
	legacyDoc := model.New()
	legacyDoc.Blocks = []*model.Block{model.NewBlock("heading", "Legacy"), model.NewBlock("paragraph", "Before")}
	legacyDoc.Blocks[0].Level = 1
	encoded, err := legacyDoc.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root(a), "Legacy.arcmd"), []byte(encoded), 0o644); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Legacy.arcmd")
	tt.Frame()
	a.toggleSource()
	tt.Frame()
	a.doc.preview = "# Legacy\n\nAfterSourceEdit\n"
	tt.Frame()
	if !a.doc.dirty() {
		t.Fatal(".arcmd edited in source mode was not marked dirty")
	}
	if err := a.doc.save(); err != nil {
		t.Fatal(err)
	}
	if a.doc.dirty() {
		t.Fatal(".arcmd remained dirty after saving source edit")
	}
	savedJSON, err := vault.Read(root(a), "Legacy.arcmd")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := model.Decode(savedJSON)
	if err != nil || !strings.Contains(decoded.PlainText(), "AfterSourceEdit") {
		t.Fatalf("re-decoded .arcmd missing source edit: err=%v doc=%+v", err, decoded)
	}
}

func TestSourceModeSplitPreviewLiveSyncAndSwap(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 820)
	if err := vault.Write(root(a), "SplitDoc.md", "# Split Title\n\nInitial body.\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("SplitDoc.md")
	tt.Frame()

	// Default entering source mode is single-pane pure source (no split preview, no swap button).
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if !a.doc.source || a.doc.sourceSplit {
		t.Fatalf("expected pure source mode by default: source=%v split=%v", a.doc.source, a.doc.sourceSplit)
	}
	if _, ok := tt.Find("对调左右"); ok {
		t.Fatal("swap button should stay hidden when split preview is closed")
	}

	// Click "分栏预览" -> left editable rendered pane, right source editor.
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.doc.sourceSplit || a.doc.sourcePreviewEd == nil {
		t.Fatalf("split preview did not open: split=%v ed=%v", a.doc.sourceSplit, a.doc.sourcePreviewEd)
	}
	if a.doc.sourcePreviewEd.ReadOnly {
		t.Fatal("rendered split pane should be editable when document is unlocked")
	}
	// Locking document read-only locks both panes; unlocking restores editability.
	if err := tt.Click("锁定文档（只读）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.doc.sourcePreviewEd.ReadOnly {
		t.Fatal("rendered split pane should respect document read-only lock")
	}
	if err := tt.Click("解除只读"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.sourcePreviewEd.ReadOnly {
		t.Fatal("rendered split pane did not unlock with document")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("rendered preview surface missing in split mode")
	}
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("source editor surface missing in split mode")
	}
	if prevRect.X >= srcRect.X {
		t.Fatalf("expected left rendered preview and right source editor by default: preview=%+v source=%+v", prevRect, srcRect)
	}

	// Edit source -> rendered preview refreshes after the 120ms debounce.
	updated := "# Split Title\n\n| ColA | ColB |\n| --- | --- |\n| 1 | 2 |\n"
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.SetClipboard(updated)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Advance(sourcePreviewDebounce + 30*time.Millisecond)
	tt.Frame()
	hasTable := false
	for _, b := range a.doc.sourcePreviewEd.Doc.Blocks {
		if b.Kind == "table" {
			hasTable = true
			break
		}
	}
	if !hasTable {
		t.Fatalf("live preview did not refresh table after editing source: %+v", a.doc.sourcePreviewEd.Doc.Blocks)
	}

	// One-click swap left/right -> left source editor, right rendered preview, persisted in prefs.
	if err := tt.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.prefs.SourceSplitSwapped {
		t.Fatal("swap left/right did not update prefs.SourceSplitSwapped")
	}
	prevRect2, ok := tt.Find("文档")
	if !ok {
		t.Fatal("rendered preview surface missing after swap")
	}
	srcRect2, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("source editor surface missing after swap")
	}
	if srcRect2.X >= prevRect2.X {
		t.Fatalf("expected left source editor and right rendered preview after swap: source=%+v preview=%+v", srcRect2, prevRect2)
	}

	// Narrow window stacks vertically cleanly without losing either pane.
	tt.Resize(520, 720)
	tt.Frame()
	prevNarrow, ok1 := tt.Find("文档")
	srcNarrow, ok2 := tt.Find("Markdown 源码视口")
	if !ok1 || !ok2 {
		t.Fatalf("narrow split missing panes: preview=%v source=%v", ok1, ok2)
	}
	if srcNarrow.Y >= prevNarrow.Y {
		t.Fatalf("expected swapped narrow split to stack source above preview: source=%+v preview=%+v", srcNarrow, prevNarrow)
	}

	// Restore wide window, close split preview -> releases preview editor.
	tt.Resize(1240, 820)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.doc.sourceSplit || a.doc.sourcePreviewEd != nil {
		t.Fatalf("closing split preview did not release preview editor: split=%v ed=%v", a.doc.sourceSplit, a.doc.sourcePreviewEd)
	}

	// Command palette exposes split & swap actions while in source mode.
	a.openPalette()
	tt.Frame()
	a.palette.query = "分栏预览"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("源码模式：开启分栏预览") {
		t.Fatalf("palette missing source split command: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
}

func TestSourceSplitPreservesAuthoredDetailsOpen(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1240, 820)
	const name = "Details.md"
	const closed = "<details>\n<summary>More</summary>\n\nBody\n\n</details>\n"
	open := strings.Replace(closed, "<details>", "<details open>", 1)
	if err := vault.Write(root(a), name, closed); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open(name)
	a.toggleSource()
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	for _, next := range []string{open, closed} {
		before := a.doc.preview
		ed := a.doc.sourcePreviewEd
		ed.SetSelection(0, 0)
		ed.ToggleFoldAtCaret()
		tt.Frame()
		if a.doc.dirty() || a.doc.preview != before {
			t.Fatalf("toggling the preview changed the source: got %q, want %q", a.doc.preview, before)
		}
		if err := tt.Click("Markdown 源码编辑器"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.SetClipboard(next)
		tt.Key(ui.Cmd, ui.KeyV)
		tt.Frame()
		tt.Advance(sourcePreviewDebounce + time.Millisecond)
		tt.Frame()
		b := ed.Doc.Blocks[0]
		if b.Kind != "toggle" || ed.IsFolded(b) != (next == closed) {
			t.Fatalf("source edit did not update the preview: kind=%s folded=%v for %q", b.Kind, ed.IsFolded(b), next)
		}
		tt.Advance(autosaveDelay + time.Millisecond)
		tt.Frame()
		got, err := vault.Read(root(a), name)
		if err != nil || got != next {
			t.Fatalf("autosaved source = %q, %v; want %q", got, err, next)
		}
	}
}

func TestSourceModeSplitSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render source split snapshots")
	sample := strings.Join([]string{
		"---",
		"title: 源码分栏对照",
		"tags: [markdown, preview]",
		"---",
		"",
		"# 源码分栏对照",
		"",
		"左侧实时渲染结果，右侧直接微调原始 Markdown 与不兼容语法。",
		"",
		"> [!TIP] 实时预览",
		"> 支持 **加粗**、`行内代码`、公式 $E = mc^2$ 与表格。",
		"",
		"| 语法 | 状态 |",
		"| --- | --- |",
		"| GFM 表格 | 已支持 |",
		"| 数学公式 | 已支持 |",
		"",
		"```go",
		"func greet(name string) string {",
		"    return \"Hello, \" + name",
		"}",
		"```",
	}, "\n")
	for _, tc := range []struct {
		name    string
		dark    bool
		swapped bool
	}{
		{"source-split-light", false, false},
		{"source-split-dark", true, false},
		{"source-split-swapped", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1360, 860)
			tt.SetDark(tc.dark)
			if err := vault.Write(root(a), "SplitDemo.md", sample); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.open("SplitDemo.md")
			a.toggleSource()
			a.toggleSourceSplit(a.doc)
			a.prefs.SourceSplitSwapped = tc.swapped
			for range 4 {
				tt.Frame()
			}
			writePNG(t, filepath.Join(dir, tc.name+".png"), tt.Image())
		})
	}

	// Render mutual click-to-flash snapshots in both panes for visual inspection.
	t.Run("source-split-flash-preview", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		if err := vault.Write(root(a), "SplitFlash.md", sample); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("SplitFlash.md")
		a.toggleSource()
		a.toggleSourceSplit(a.doc)
		a.prefs.SourceSplitSwapped = true
		for range 4 {
			tt.Frame()
		}
		// Click on the callout line in source -> flashes rendered callout on the right.
		srcRect, ok := tt.Find("Markdown 源码视口")
		if !ok {
			t.Fatal("missing source editor")
		}
		calloutLine := strings.Count(sample[:strings.Index(sample, "> [!TIP]")], "\n")
		y := srcRect.Y + 14 + a.doc.sourceLines.Top(calloutLine) + 8
		tt.ClickAt(ui.Point{X: srcRect.X + 60, Y: y})
		for range 3 {
			tt.Frame()
		}
		writePNG(t, filepath.Join(dir, "source-split-flash-preview.png"), tt.Image())
	})

	t.Run("source-split-flash-code", func(t *testing.T) {
		a, tt := newTestApp(t)
		tt.Resize(1360, 860)
		if err := vault.Write(root(a), "SplitFlashCode.md", sample); err != nil {
			t.Fatal(err)
		}
		a.refreshTree()
		a.open("SplitFlashCode.md")
		a.toggleSource()
		a.toggleSourceSplit(a.doc)
		a.prefs.SourceSplitSwapped = true
		for range 4 {
			tt.Frame()
		}
		// Click on the rendered callout on the right -> flashes the 2 callout lines in source on the left.
		prevRect, ok := tt.Find("文档")
		if !ok {
			t.Fatal("missing rendered editor")
		}
		var calloutLeafStart int
		for _, b := range a.doc.sourcePreviewEd.Doc.Blocks {
			if b.Kind == "callout" {
				if lf, ok := a.doc.sourcePreviewEd.Engine.LeafByID(b.ID); ok {
					calloutLeafStart = lf.Start
				}
				break
			}
		}
		cr, _, ok := a.doc.sourcePreviewEd.BoundsForRange(ui.TextInputRange{Start: calloutLeafStart, End: calloutLeafStart})
		if !ok {
			t.Fatal("missing callout bounds")
		}
		tt.ClickAt(ui.Point{X: prevRect.X + cr.X + 24, Y: prevRect.Y + cr.Y - a.doc.sourcePreviewEd.Scroll.Y() + 8})
		for range 3 {
			tt.Frame()
		}
		writePNG(t, filepath.Join(dir, "source-split-flash-code.png"), tt.Image())
	})
}

func TestSourceModeToggleLocatesCurrentLineAcrossTriggers(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntitle: Long Non-Canonical\n---\n\n")
	b.WriteString("# Heading After Frontmatter ##\n\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "* star bullet %02d with _italic_ text\n", i)
	}
	b.WriteString("\n|ColA|ColB|\n|---|---|\n|Row1|Val1|\n|RowTarget|ValTarget|\n\n")
	b.WriteString("~~~go\nfunc lineOne() {\n    targetCodeLine()\n}\n~~~\n\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&b, "Paragraph %02d with __bold__ text.\n\n", i)
	}
	b.WriteString("```broken\nunclosed line 1\nunclosed target line\n")
	raw := b.String()

	lineOf := func(needle string) int {
		idx := strings.Index(raw, needle)
		if idx < 0 {
			t.Fatalf("missing %q", needle)
		}
		return 1 + strings.Count(raw[:idx], "\n")
	}
	wantTableLine := lineOf("|RowTarget|ValTarget|")
	wantCodeLine := lineOf("targetCodeLine()")
	wantBrokenLine := lineOf("unclosed target line")
	wantFirstHeadingLine := lineOf("# Heading After Frontmatter ##")

	a, tt := newTestApp(t)
	tt.Resize(1240, 760)
	if err := vault.Write(root(a), "Locate.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Locate.md")
	tt.Frame()

	// 1. Block 0 after YAML frontmatter via ⇧⌘M must jump to the heading line, not line 1.
	focusDocument(a, tt)
	leaf0, _ := a.doc.ed.Engine.LeafByID(a.doc.ed.Doc.Blocks[0].ID)
	a.doc.ed.SetSelection(leaf0.Start, leaf0.Start)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 4 {
		tt.Frame()
	}
	if !a.doc.source {
		t.Fatal("⇧⌘M did not enter source mode")
	}
	if line, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret); line != wantFirstHeadingLine {
		t.Fatalf("block 0 after frontmatter landed on line %d, want %d", line, wantFirstHeadingLine)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// 2. Compact table row 2 cell 2 via ⇧⌘M: caret lands on exact table row, scrolls into view, and accepts typing there!
	var tblBlk *model.Block
	for _, blk := range a.doc.ed.Doc.Blocks {
		if blk.Kind == "table" {
			tblBlk = blk
			break
		}
	}
	if tblBlk == nil {
		t.Fatal("missing table block")
	}
	cell := tblBlk.Children[2].Children[1]
	cellLeaf, ok := a.doc.ed.Engine.LeafByID(cell.ID)
	if !ok {
		t.Fatal("missing table cell leaf")
	}
	a.doc.ed.RevealBlock(tblBlk.ID)
	tt.Frame()
	a.doc.ed.SetSelection(cellLeaf.Start, cellLeaf.Start)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 4 {
		tt.Frame()
	}
	gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret)
	if gotLine != wantTableLine {
		t.Fatalf("compact table caret landed on line %d, want %d", gotLine, wantTableLine)
	}
	if a.doc.previewScroll.Y() <= 0 {
		t.Fatalf("source editor did not scroll down to table line %d: scrollY=%v", wantTableLine, a.doc.previewScroll.Y())
	}
	// Target line should sit comfortably in the upper portion of the viewport (not pinned to line 1 or clipped off-screen).
	if lineTop := a.doc.sourceLines.Top(wantTableLine - 1); lineTop < a.doc.previewScroll.Y() || lineTop > a.doc.previewScroll.Y()+420 {
		t.Fatalf("table line %d top=%v not positioned near upper viewport (scrollY=%v)", wantTableLine, lineTop, a.doc.previewScroll.Y())
	}
	// Verify live keyboard typing inserts at the exact target line (focus + live TextArea caret).
	tt.Type("X")
	tt.Frame()
	lines := strings.Split(a.doc.preview, "\n")
	if !strings.Contains(lines[wantTableLine-1], "X") {
		t.Fatalf("typing after ⇧⌘M did not land on line %d: got %q", wantTableLine, lines[wantTableLine-1])
	}
	// Undo the marker edit and verify split preview syncs directly to the compact table block.
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	a.toggleSourceSplit(a.doc)
	for range 3 {
		tt.Frame()
	}
	if a.doc.sourcePreviewEd == nil || a.doc.sourcePreviewEd.Scroll.Y() <= 0 {
		t.Fatalf("split preview did not scroll to compact table block: ed=%v scrollY=%v", a.doc.sourcePreviewEd, func() float32 {
			if a.doc.sourcePreviewEd == nil {
				return -1
			}
			return a.doc.sourcePreviewEd.Scroll.Y()
		}())
	}
	a.toggleSourceSplit(a.doc)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// 3. Tilde code block line 2 via "⋯" more menu -> "源码".
	var codeBlk *model.Block
	for _, blk := range a.doc.ed.Doc.Blocks {
		if blk.Kind == "code" && strings.Contains(blk.Text(), "targetCodeLine") {
			codeBlk = blk
			break
		}
	}
	if codeBlk == nil {
		t.Fatal("missing tilde code block")
	}
	codeLeaf, _ := a.doc.ed.Engine.LeafByID(codeBlk.ID)
	codePos := strings.Index(codeBlk.Text(), "targetCodeLine")
	a.doc.ed.RevealBlock(codeBlk.ID)
	tt.Frame()
	a.doc.ed.SetSelection(codeLeaf.Start+model.Len(codeBlk.Text()[:codePos]), codeLeaf.Start+model.Len(codeBlk.Text()[:codePos]))
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("click 更多: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Markdown 源码模式"); err != nil {
		t.Fatalf("click Markdown 源码模式 in more menu: %v", err)
	}
	for range 4 {
		tt.Frame()
	}
	if !a.doc.source {
		t.Fatal("more menu did not enter source mode")
	}
	if gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret); gotLine != wantCodeLine {
		t.Fatalf("more menu -> tilde code line landed on line %d, want %d", gotLine, wantCodeLine)
	}
	// Verify header status bar reports the target line and live typing works immediately.
	if !tt.HasText(fmt.Sprintf("第 %d 行", wantCodeLine)) {
		t.Fatalf("header status bar does not report 第 %d 行; texts=%q", wantCodeLine, tt.Texts())
	}
	tt.Type("Y")
	tt.Frame()
	lines = strings.Split(a.doc.preview, "\n")
	if !strings.Contains(lines[wantCodeLine-1], "Y") {
		t.Fatalf("typing after more-menu source switch did not land on line %d: got %q", wantCodeLine, lines[wantCodeLine-1])
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// 4. Unclosed broken code fence at bottom via toolbar button "源码模式" (when enabled) / palette.
	var brokenBlk *model.Block
	for _, blk := range a.doc.ed.Doc.Blocks {
		if blk.Kind == "code" && strings.Contains(blk.Text(), "unclosed target line") {
			brokenBlk = blk
			break
		}
	}
	if brokenBlk == nil {
		t.Fatal("missing broken unclosed code block")
	}
	brokenLeaf, _ := a.doc.ed.Engine.LeafByID(brokenBlk.ID)
	brokenPos := strings.Index(brokenBlk.Text(), "unclosed target line")
	a.doc.ed.RevealBlock(brokenBlk.ID)
	tt.Frame()
	a.doc.ed.SetSelection(brokenLeaf.Start+model.Len(brokenBlk.Text()[:brokenPos]), brokenLeaf.Start+model.Len(brokenBlk.Text()[:brokenPos]))
	tt.Frame()
	// Open command palette and run "Markdown 源码模式".
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("Markdown 源码模式")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	for range 4 {
		tt.Frame()
	}
	if !a.doc.source {
		t.Fatal("command palette did not enter source mode")
	}
	if gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret); gotLine != wantBrokenLine {
		t.Fatalf("palette -> unclosed broken code line landed on line %d, want %d", gotLine, wantBrokenLine)
	}
	tt.Type("Z")
	tt.Frame()
	lines = strings.Split(a.doc.preview, "\n")
	if !strings.Contains(lines[wantBrokenLine-1], "Z") {
		t.Fatalf("typing after palette source switch did not land on line %d: got %q", wantBrokenLine, lines[wantBrokenLine-1])
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// 5. Custom toolbar "源码模式" button preserves current caret line after mouse click.
	a.setToolbarItems([]string{"source"})
	tt.Frame()
	a.doc.ed.RevealBlock(codeBlk.ID)
	tt.Frame()
	a.doc.ed.SetSelection(codeLeaf.Start+model.Len(codeBlk.Text()[:codePos]), codeLeaf.Start+model.Len(codeBlk.Text()[:codePos]))
	tt.Frame()
	if err := tt.Click("源码模式"); err != nil {
		t.Fatalf("click 源码模式 toolbar button: %v", err)
	}
	for range 4 {
		tt.Frame()
	}
	if !a.doc.source {
		t.Fatal("toolbar 源码模式 button did not enter source mode")
	}
	if gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret); gotLine != wantCodeLine {
		t.Fatalf("toolbar button -> code line landed on line %d, want %d", gotLine, wantCodeLine)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()

	// 6. Scrolled-down viewport with caret left at top (read-only browsing): lands on visible block, not line 1.
	a.doc.ed.SetSelection(0, 0)
	a.doc.ed.ScrollToBlock(brokenBlk.ID)
	for range 3 {
		tt.Frame()
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	for range 4 {
		tt.Frame()
	}
	if gotLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret); gotLine < wantCodeLine {
		t.Fatalf("scrolled viewport without moving caret landed on line %d, expected visible block >= %d", gotLine, wantCodeLine)
	}
}

func TestSourceModeSplitBidirectionalEditUndoAndSave(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1280, 820)
	// Include non-canonical '* ' bullet so we verify unedited raw chunks stay intact.
	orig := "# BiEdit Title\n\n* keep star bullet\n\nEditable paragraph.\n"
	if err := vault.Write(root(a), "BiEdit.md", orig); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("BiEdit.md")
	tt.Frame()

	// Enter source mode and open split view.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}

	// 1. Click into the live rendered pane and type text directly!
	ed := a.doc.sourcePreviewEd
	if ed == nil || ed.ReadOnly {
		t.Fatalf("expected editable split rendered editor, got %+v", ed)
	}
	var paraID string
	for _, b := range ed.Doc.Blocks {
		if b.Kind == "paragraph" && strings.Contains(b.Text(), "Editable paragraph.") {
			paraID = b.ID
			break
		}
	}
	if paraID == "" {
		t.Fatal("missing target paragraph in split rendered editor")
	}
	leaf, ok := ed.Engine.LeafByID(paraID)
	if !ok {
		t.Fatal("missing paragraph leaf")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing rendered surface")
	}
	tt.ClickAt(ui.Point{X: prevRect.X + 80, Y: prevRect.Y + 40})
	tt.Frame()
	ed.SetSelection(leaf.End, leaf.End)
	tt.Frame()
	tt.Type(" RichAdded")
	for range 3 {
		tt.Frame()
	}
	if !strings.Contains(a.doc.preview, "Editable paragraph. RichAdded") {
		t.Fatalf("editing rendered pane did not sync back to source buffer:\n%q", a.doc.preview)
	}
	if !strings.Contains(a.doc.preview, "* keep star bullet") {
		t.Fatalf("editing rendered pane lost unedited raw formatting:\n%q", a.doc.preview)
	}
	if !a.doc.dirty() || !tt.HasText("已修改") {
		t.Fatalf("rendered-pane edit did not mark document dirty: dirty=%v", a.doc.dirty())
	}

	// Undo & Redo inside rendered pane sync immediately to source buffer.
	ed.Undo()
	for range 2 {
		tt.Frame()
	}
	if strings.Contains(a.doc.preview, "RichAdded") {
		t.Fatalf("undo in rendered pane did not revert source buffer: %q", a.doc.preview)
	}
	ed.Redo()
	for range 2 {
		tt.Frame()
	}
	if !strings.Contains(a.doc.preview, "Editable paragraph. RichAdded") {
		t.Fatalf("redo in rendered pane did not restore source buffer: %q", a.doc.preview)
	}

	// 2. Now click over to the source pane, append a new section, and verify rendered pane updates.
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Type("\n## FromSourcePane\n")
	tt.Frame()
	tt.Advance(sourcePreviewDebounce + 30*time.Millisecond)
	tt.Frame()
	foundHeading := false
	for _, b := range a.doc.sourcePreviewEd.Doc.Blocks {
		if b.Kind == "heading" && b.Text() == "FromSourcePane" {
			foundHeading = true
			break
		}
	}
	if !foundHeading {
		t.Fatalf("source edit after rich edit did not sync to rendered pane: %+v", a.doc.sourcePreviewEd.Doc.Blocks)
	}

	// 3. Autosave writes combined edits to disk and returning to rich mode supports single-step Undo.
	tt.Advance(autosaveDelay + 50*time.Millisecond)
	tt.Frame()
	if a.doc.dirty() {
		t.Fatal("document remained dirty after autosave")
	}
	saved, err := vault.Read(root(a), "BiEdit.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved, "Editable paragraph. RichAdded") || !strings.Contains(saved, "## FromSourcePane") {
		t.Fatalf("autosaved disk content missing edits:\n%q", saved)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if a.doc.source || a.doc.dirty() {
		t.Fatalf("returning to rich mode failed or became dirty: source=%v dirty=%v", a.doc.source, a.doc.dirty())
	}
	a.doc.ed.Undo()
	tt.Frame()
	if !a.doc.dirty() || strings.Contains(a.doc.ed.Doc.PlainText(), "RichAdded") {
		t.Fatalf("single Undo in rich mode did not revert split-mode edits: %q", a.doc.ed.Doc.PlainText())
	}
}

func TestSourceModeSplitBidirectionalLocateAndClickFlash(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Top Heading\n\n")
	for i := 1; i <= 28; i++ {
		fmt.Fprintf(&sb, "- Item %02d in list\n", i)
	}
	sb.WriteString("\n**Hermes 侧要求**: 无需安装召回插件，\n兼容接口即可。\n\n---\n\n## 1. 预算感知设计\n\n尾部说明段落。\n")
	raw := sb.String()

	a, tt := newTestApp(t)
	tt.Resize(1320, 800)
	if err := vault.Write(root(a), "BiLocate.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("BiLocate.md")
	tt.Frame()

	// Enter source mode, open split preview, and swap so source is left & rendered is right.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}

	ed := a.doc.sourcePreviewEd
	var hermesBlk, budgetBlk *model.Block
	for _, b := range ed.Doc.Blocks {
		if b.Kind == "paragraph" && strings.Contains(b.Text(), "Hermes 侧要求") {
			hermesBlk = b
		}
		if b.Kind == "heading" && strings.Contains(b.Text(), "预算感知设计") {
			budgetBlk = b
		}
	}
	if hermesBlk == nil || budgetBlk == nil {
		t.Fatalf("missing target blocks: hermes=%v budget=%v", hermesBlk, budgetBlk)
	}

	// 1. Move caret in Source via keyboard (not click) down to Hermes line -> scrolls rendered pane WITHOUT flashing.
	hermesByte := strings.Index(raw, "**Hermes 侧要求**")
	hermesRune := len([]rune(raw[:hermesByte]))
	hermesLine := 1 + strings.Count(raw[:hermesByte], "\n")
	a.doc.sourceActiveSide = sourceSideCode
	a.doc.previewCaret = hermesRune
	a.doc.previewCaretPending = true
	a.doc.previewScrollCenterPending = true
	a.modelChanged()
	for range 4 {
		tt.Frame()
	}
	if ed.Scroll.Y() <= 0 {
		t.Fatalf("moving source caret to off-screen line %d did not scroll rendered pane: scrollY=%v", hermesLine, ed.Scroll.Y())
	}
	if got := ed.FlashingBlock(); got != "" {
		t.Fatalf("non-click caret move unexpectedly flashed block %q", got)
	}

	// 2. Click on the Hermes line in Source -> flashes hermesBlk in Rendered pane without jerking scroll, then fades out.
	scrollBeforeClick := ed.Scroll.Y()
	srcRect, ok := tt.Find("Markdown 源码视口")
	if !ok {
		t.Fatal("missing source editor")
	}
	clickSrcY := srcRect.Y + 14 + a.doc.sourceLines.Top(hermesLine-1) - a.doc.previewScroll.Y() + 6
	tt.ClickAt(ui.Point{X: srcRect.X + 50, Y: clickSrcY})
	for range 3 {
		tt.Frame()
	}
	if got := ed.FlashingBlock(); got != hermesBlk.ID {
		t.Fatalf("clicking source line %d flashed %q, want %q", hermesLine, got, hermesBlk.ID)
	}
	if abs32Doc(ed.Scroll.Y()-scrollBeforeClick) > 2 {
		t.Fatalf("clicking already-visible block jerked rendered scroll: %v -> %v", scrollBeforeClick, ed.Scroll.Y())
	}
	tt.Advance(editor.FlashHold + editor.FlashFade + 50*time.Millisecond)
	tt.Frame()
	if got := ed.FlashingBlock(); got != "" {
		t.Fatalf("rendered block flash did not fade out: %q", got)
	}

	// 3. Scroll source back to top (line 1), then click budgetBlk in Rendered pane -> scrolls Source down to budget line AND flashes its exact line!
	a.doc.previewScroll.SetY(0)
	tt.Frame()
	budgetByte := strings.Index(raw, "## 1. 预算感知设计")
	wantBudgetLine := 1 + strings.Count(raw[:budgetByte], "\n")

	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing rendered editor")
	}
	budgetLeaf, ok := ed.Engine.LeafByID(budgetBlk.ID)
	if !ok {
		t.Fatal("missing budget heading leaf")
	}
	caretRect, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: budgetLeaf.Start, End: budgetLeaf.Start})
	if !ok {
		t.Fatal("BoundsForRange failed for budget heading")
	}
	tt.ClickAt(ui.Point{X: prevRect.X + caretRect.X + 24, Y: prevRect.Y + caretRect.Y + 8})
	for range 4 {
		tt.Frame()
	}
	gotSrcLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret)
	if gotSrcLine != wantBudgetLine {
		t.Fatalf("clicking rendered heading landed source caret on line %d, want %d", gotSrcLine, wantBudgetLine)
	}
	if a.doc.previewScroll.Y() <= 0 {
		t.Fatalf("clicking rendered heading did not scroll off-screen source pane: scrollY=%v", a.doc.previewScroll.Y())
	}
	if !a.doc.sourceFlash.active || a.doc.sourceFlash.startLine != wantBudgetLine-1 || a.doc.sourceFlash.endLine != wantBudgetLine-1 {
		t.Fatalf("clicking rendered heading did not flash source line %d: %+v", wantBudgetLine, a.doc.sourceFlash)
	}

	// Fade out source flash, then verify arrow-key movement in Rendered moves source caret WITHOUT flashing.
	tt.Advance(sourceFlashHold + sourceFlashFade + 50*time.Millisecond)
	tt.Frame()
	if a.doc.sourceFlash.active {
		t.Fatal("source flash did not fade out after duration")
	}
	tt.Key(0, ui.KeyDown)
	for range 3 {
		tt.Frame()
	}
	if a.doc.sourceFlash.active {
		t.Fatal("keyboard arrow in rendered pane unexpectedly triggered source flash")
	}
	afterArrowLine, _ := lineColAtRune(a.doc.preview, a.doc.sourceCaret)
	if afterArrowLine <= wantBudgetLine {
		t.Fatalf("arrow Down in rendered pane did not advance source caret past line %d: got %d", wantBudgetLine, afterArrowLine)
	}
}

func TestCachedSourceCaretLineHitsAndInvalidates(t *testing.T) {
	d := &document{
		preview:       "line 1\nline 2\nline 3\nline 4",
		sourceVersion: 1,
		sourceCaret:   7,
	}
	if got := d.cachedSourceCaretLine(); got != 2 {
		t.Fatalf("initial cachedSourceCaretLine = %d, want 2", got)
	}
	if !d.sourceCaretLineOK || d.sourceCaretLineVer != 1 || d.sourceCaretLinePos != 7 || d.sourceCaretLine != 2 {
		t.Fatalf("cache fields not populated: ok=%v ver=%d pos=%d line=%d", d.sourceCaretLineOK, d.sourceCaretLineVer, d.sourceCaretLinePos, d.sourceCaretLine)
	}

	// Mutating preview without bumping sourceVersion or moving sourceCaret proves cache hit returns stored value.
	d.preview = "a\nb\nc\nd\ne\nf"
	if got := d.cachedSourceCaretLine(); got != 2 {
		t.Fatalf("cache hit returned %d, want 2", got)
	}

	// Moving sourceCaret invalidates and recomputes.
	d.sourceCaret = 4
	if got := d.cachedSourceCaretLine(); got != 3 || d.sourceCaretLinePos != 4 {
		t.Fatalf("after caret move got=%d pos=%d, want line 3 pos 4", got, d.sourceCaretLinePos)
	}

	// Bumping sourceVersion invalidates and recomputes at the same rune offset.
	d.preview = "single line without breaks"
	d.sourceVersion++
	if got := d.cachedSourceCaretLine(); got != 1 || d.sourceCaretLineVer != 2 {
		t.Fatalf("after sourceVersion bump got=%d ver=%d, want line 1 ver 2", got, d.sourceCaretLineVer)
	}
}

func TestSourceModeRemembersSplitAndSwapAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")}
	startApp := func() (*App, *ui.Tester) {
		t.Helper()
		a, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		a.tour = tour{}
		a.tourSeen()
		if sp := a.state.ActiveSpace(); sp != nil && sp.Theme != nil {
			sp.Theme.TimeGradient = false
			sp.Theme.Noise = 0
		}
		if a.prefs != nil {
			a.prefs.PetHidden = true
		}
		t.Cleanup(a.closePlugins)
		tt := ui.NewTester(a.View, 1240, 820)
		tt.SetLocale("zh-Hans")
		tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
		return a, tt
	}

	// Session 1: default enters pure source; enable split preview and swap left/right.
	a1, tt1 := startApp()
	if err := vault.Write(root(a1), "One.md", "# One\n\nFirst doc.\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a1), "Two.md", "# Two\n\nSecond doc.\n"); err != nil {
		t.Fatal(err)
	}
	a1.refreshTree()
	a1.open("One.md")
	tt1.Frame()

	tt1.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt1.Frame()
	if !a1.doc.source || a1.doc.sourceSplit {
		t.Fatalf("expected pure source by default: source=%v split=%v", a1.doc.source, a1.doc.sourceSplit)
	}
	if err := tt1.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	tt1.Frame()
	if err := tt1.Click("对调左右"); err != nil {
		t.Fatal(err)
	}
	tt1.Frame()
	if !a1.prefs.SourceSplit || !a1.prefs.SourceSplitSwapped {
		t.Fatalf("expected split and swap persisted in prefs: split=%v swapped=%v", a1.prefs.SourceSplit, a1.prefs.SourceSplitSwapped)
	}

	// Opening another document and entering source mode inherits split preview.
	a1.open("Two.md")
	tt1.Frame()
	tt1.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt1.Frame()
	if !a1.doc.source || !a1.doc.sourceSplit || a1.doc.sourcePreviewEd == nil {
		t.Fatalf("second doc did not inherit split preview: source=%v split=%v ed=%v", a1.doc.source, a1.doc.sourceSplit, a1.doc.sourcePreviewEd)
	}

	// Session 2 (restart): entering source mode restores split preview + swapped layout.
	a2, tt2 := startApp()
	a2.open("One.md")
	tt2.Frame()
	tt2.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt2.Frame()
	if !a2.doc.source || !a2.doc.sourceSplit || a2.doc.sourcePreviewEd == nil {
		t.Fatalf("restarted app did not restore split preview: source=%v split=%v ed=%v", a2.doc.source, a2.doc.sourceSplit, a2.doc.sourcePreviewEd)
	}
	if !a2.prefs.SourceSplitSwapped {
		t.Fatal("restarted app did not restore SourceSplitSwapped")
	}
	prevRect, ok1 := tt2.Find("文档")
	srcRect, ok2 := tt2.Find("Markdown 源码视口")
	if !ok1 || !ok2 {
		t.Fatalf("split panes missing after restart: preview=%v source=%v", ok1, ok2)
	}
	if srcRect.X >= prevRect.X {
		t.Fatalf("expected swapped layout (source left, preview right) after restart: source=%+v preview=%+v", srcRect, prevRect)
	}

	// Reloading while in source mode also keeps split preview active.
	a2.reload()
	tt2.Frame()
	if !a2.doc.source || !a2.doc.sourceSplit || a2.doc.sourcePreviewEd == nil {
		t.Fatalf("reload in source mode did not keep split preview: source=%v split=%v ed=%v", a2.doc.source, a2.doc.sourceSplit, a2.doc.sourcePreviewEd)
	}

	// Turn off split preview and verify restart restores pure source mode.
	if err := tt2.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if a2.doc.sourceSplit || a2.prefs.SourceSplit {
		t.Fatalf("disabling split preview did not persist false: doc=%v pref=%v", a2.doc.sourceSplit, a2.prefs.SourceSplit)
	}

	a3, tt3 := startApp()
	a3.open("One.md")
	tt3.Frame()
	tt3.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt3.Frame()
	if !a3.doc.source || a3.doc.sourceSplit {
		t.Fatalf("restarted app should open pure source after disabling split: source=%v split=%v", a3.doc.source, a3.doc.sourceSplit)
	}
}

func TestIssue386SplitRichContinuousEditsSyncToSourceTextArea(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1280, 780)
	if err := vault.Write(root(a), "SplitContinuous.md", "# Title\n\nSeed line.\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("SplitContinuous.md")
	tt.Frame()

	// Enter source mode and open split view.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	tt.Frame()
	if err := tt.Click("分栏预览"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}

	ed := a.doc.sourcePreviewEd
	if ed == nil || ed.ReadOnly {
		t.Fatalf("expected editable split rendered editor, got %+v", ed)
	}
	var paraID string
	for _, b := range ed.Doc.Blocks {
		if b.Kind == "paragraph" && strings.Contains(b.Text(), "Seed line.") {
			paraID = b.ID
			break
		}
	}
	if paraID == "" {
		t.Fatal("missing target paragraph in split rendered editor")
	}
	leaf, ok := ed.Engine.LeafByID(paraID)
	if !ok {
		t.Fatal("missing paragraph leaf")
	}
	prevRect, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing rendered surface")
	}
	tt.ClickAt(ui.Point{X: prevRect.X + 80, Y: prevRect.Y + 40})
	tt.Frame()
	ed.SetSelection(leaf.End, leaf.End)
	tt.Frame()

	// Step 1: initial rich edit (triggers sourceRichReplacePending -> sourceInRichStreak=true).
	tt.Type(" First")
	for range 3 {
		tt.Frame()
	}
	// Step 2: continuous rich edits across multiple frames while sourceInRichStreak==true.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("Second line added")
	for range 3 {
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("Third paragraph")
	for range 3 {
		tt.Frame()
	}

	for _, want := range []string{"Seed line. First", "Second line added", "Third paragraph"} {
		if !strings.Contains(a.doc.preview, want) {
			t.Fatalf("rich edits missing %q in d.preview:\n%q", want, a.doc.preview)
		}
	}

	// Click into the source TextArea and type a tail marker: if the TextArea's
	// internal buffer/draft lagged behind d.preview, typing in source would
	// overwrite d.preview with stale text and wipe out Second/Third paragraphs.
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Type("\nTAIL")
	for range 3 {
		tt.Frame()
	}
	for _, want := range []string{"Seed line. First", "Second line added", "Third paragraph", "TAIL"} {
		if !strings.Contains(a.doc.preview, want) {
			t.Fatalf("source TextArea lacked synced rich edits (lost %q after typing in source):\n%q", want, a.doc.preview)
		}
	}

	// Now return to rich pane, make two edits, Undo + Redo during sourceInRichStreak,
	// then verify source TextArea holds the exact synced state.
	tt.ClickAt(ui.Point{X: prevRect.X + 80, Y: prevRect.Y + 40})
	tt.Frame()
	lastLeaf := ed.Doc.Leaves()[len(ed.Doc.Leaves())-1]
	ed.SetSelection(lastLeaf.End, lastLeaf.End)
	tt.Frame()
	tt.Type(" A")
	for range 2 {
		tt.Frame()
	}
	tt.Type(" B")
	for range 2 {
		tt.Frame()
	}
	ed.Undo()
	for range 2 {
		tt.Frame()
	}
	ed.Redo()
	for range 2 {
		tt.Frame()
	}
	ed.Undo()
	for range 2 {
		tt.Frame()
	}
	if err := tt.Click("Markdown 源码编辑器"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyDown)
	tt.Type("\nAFTER_UNDO")
	for range 3 {
		tt.Frame()
	}
	if !strings.Contains(a.doc.preview, "TAIL A") || strings.Contains(a.doc.preview, "TAIL A B") || !strings.Contains(a.doc.preview, "AFTER_UNDO") {
		t.Fatalf("source TextArea lost Undo state after continuous rich edits:\n%q", a.doc.preview)
	}
}
