package app

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

type funcPluginInstance struct {
	invoke func(ctx context.Context, req plugin.Request) (*plugin.Response, error)
}

func (f *funcPluginInstance) Invoke(ctx context.Context, req plugin.Request) (*plugin.Response, error) {
	return f.invoke(ctx, req)
}

func (f *funcPluginInstance) Close() error { return nil }

func registerTestPlugin(a *App, man *plugin.Manifest, fn func(context.Context, plugin.Request) (*plugin.Response, error)) *plugin.Installed {
	inst := &plugin.Installed{
		Dir:      "",
		Enabled:  true,
		Manifest: man,
	}
	a.installed = append(a.installed, inst)
	prev := a.pluginsUI.startInstance
	a.pluginsUI.startInstance = func(p *plugin.Installed) (plugin.Instance, error) {
		if p.Manifest.ID == man.ID {
			return &funcPluginInstance{invoke: fn}, nil
		}
		if prev != nil {
			return prev(p)
		}
		return nil, nil
	}
	return inst
}

func TestPluginSelectionTextAndEditsRoundTripAndUndo(t *testing.T) {
	a, tt := newTestApp(t)
	a.pluginsUI.sync = true

	raw := "# Base64 示例\n\n编码我：hello world\n"
	if err := vault.Write(root(a), "Base64.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Base64.md")
	tt.Frame()

	var seen plugin.Request
	p := registerTestPlugin(a, &plugin.Manifest{
		ID:          "dev.arcmd.test-base64",
		Name:        "Base64 工具",
		Version:     "0.1.0",
		Runtime:     plugin.RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []plugin.Permission{plugin.PermDocumentRead, plugin.PermDocumentWrite},
		Contributes: plugin.Contributes{
			Commands: []plugin.Command{
				{ID: "encode-sel", Title: "Base64 编码选区", When: "selection"},
				{ID: "batch-edit", Title: "批量替换测试", When: "document"},
			},
		},
	}, func(_ context.Context, req plugin.Request) (*plugin.Response, error) {
		seen = req
		if req.Command == "encode-sel" {
			enc := base64.StdEncoding.EncodeToString([]byte(req.Document.SelectionText))
			return &plugin.Response{
				Edits: []plugin.Edit{{Range: req.Document.Selection, Text: enc}},
				Toast: "已编码",
			}, nil
		}
		return &plugin.Response{
			Edits: []plugin.Edit{
				{Range: plugin.Range{Start: 0, End: model.Len("Base64")}, Text: "B64"},
				{Range: req.Document.Selection, Text: "DONE"},
			},
			Toast: "已批量替换",
		}, nil
	})

	start := model.Len("Base64 示例\n编码我：")
	end := start + model.Len("hello world")
	if start != 14 || end != 25 {
		t.Fatalf("unexpected test offsets: %d..%d", start, end)
	}

	// Select "hello world" backwards to verify reversed selection normalization.
	a.doc.ed.Focus()
	a.doc.ed.SetSelection(end, start)
	tt.Frame()

	// Command with when="selection" is surfaced in the command palette and executes cleanly.
	var paletteAction *action
	for _, act := range a.actions() {
		if act.title == "Base64 编码选区" {
			actCopy := act
			paletteAction = &actCopy
			break
		}
	}
	if paletteAction == nil {
		t.Fatal("expected selection-scoped plugin command in palette actions")
	}
	paletteAction.run()
	if !slices.Contains(a.notices, "已编码") {
		t.Fatalf("expected plugin toast in notices, got %q", a.notices)
	}
	tt.Frame()

	if seen.Document == nil {
		t.Fatal("plugin did not receive Request.Document")
	}
	if seen.Document.Path != "Base64.md" || seen.Document.Selection != (plugin.Range{Start: 14, End: 25}) || seen.Document.SelectionText != "hello world" {
		t.Fatalf("unexpected DocumentContext: %+v", seen.Document)
	}
	wantEncoded := "# Base64 示例\n\n编码我：aGVsbG8gd29ybGQ=\n"
	if got := a.doc.text(); got != wantEncoded {
		t.Fatalf("after encode-sel:\ngot:  %q\nwant: %q", got, wantEncoded)
	}
	if !a.doc.dirty() {
		t.Fatal("expected document to be dirty after plugin edit")
	}
	if !tt.HasText("已编码") {
		t.Fatal("expected plugin toast to render on screen")
	}

	// Single Cmd+Z restores exact original document.
	a.doc.ed.Focus()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if got := a.doc.text(); got != raw {
		t.Fatalf("after Cmd+Z:\ngot:  %q\nwant: %q", got, raw)
	}

	// Make an unsaved edit first (dirty == true), then run a multi-edit plugin command.
	a.doc.ed.Engine.ReplaceLiteral(end, end, "!")
	tt.Frame()
	if !a.doc.dirty() {
		t.Fatal("expected unsaved local edit to mark doc dirty")
	}
	dirtyBeforePlugin := a.doc.text()
	a.doc.ed.SetSelection(start, end)
	a.runPluginCommand(p, "batch-edit", nil, false)
	tt.Frame()

	wantBatch := "# B64 示例\n\n编码我：DONE!\n"
	if got := a.doc.text(); got != wantBatch {
		t.Fatalf("after batch-edit on dirty doc:\ngot:  %q\nwant: %q", got, wantBatch)
	}
	// Single Undo rolls back both plugin edits together while preserving the prior unsaved edit.
	a.doc.ed.Undo()
	if got := a.doc.text(); got != dirtyBeforePlugin {
		t.Fatalf("after single Undo of batch-edit:\ngot:  %q\nwant: %q", got, dirtyBeforePlugin)
	}

	// Collapsed caret sends empty SelectionText and hides when="selection" command.
	a.doc.ed.SetSelection(3, 3)
	for _, act := range a.actions() {
		if act.title == "Base64 编码选区" {
			t.Fatal("selection-scoped plugin command should be hidden when selection is collapsed")
		}
	}
	seen = plugin.Request{}
	a.runPluginCommand(p, "encode-sel", nil, false)
	if seen.Document == nil || seen.Document.Selection != (plugin.Range{Start: 3, End: 3}) || seen.Document.SelectionText != "" {
		t.Fatalf("collapsed caret DocumentContext = %+v", seen.Document)
	}
}

func TestPluginEditsPermissions(t *testing.T) {
	a, tt := newTestApp(t)
	a.pluginsUI.sync = true

	raw := "hello world\n"
	if err := vault.Write(root(a), "Perms.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Perms.md")
	tt.Frame()

	// 1. Read-only plugin returning Edits must be ignored without mutating the document.
	readOnlyPlugin := registerTestPlugin(a, &plugin.Manifest{
		ID:          "dev.arcmd.test-readonly-plugin",
		Name:        "ReadOnly Plugin",
		Version:     "0.1.0",
		Runtime:     plugin.RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []plugin.Permission{plugin.PermDocumentRead},
	}, func(_ context.Context, _ plugin.Request) (*plugin.Response, error) {
		return &plugin.Response{
			Edits: []plugin.Edit{{Range: plugin.Range{Start: 0, End: 5}, Text: "HACKED"}},
			Toast: "read ok",
		}, nil
	})
	a.runPluginCommand(readOnlyPlugin, "run", nil, false)
	if got := a.doc.text(); got != raw {
		t.Fatalf("edits without document:write mutated doc: got %q", got)
	}
	if !slices.Contains(a.notices, "read ok") {
		t.Fatalf("expected normal toast to still display, notices=%q", a.notices)
	}

	// 2. Write-only plugin (without document:read) gets req.Document == nil yet can still apply Edits.
	var writeOnlyReq plugin.Request
	writeOnlyPlugin := registerTestPlugin(a, &plugin.Manifest{
		ID:          "dev.arcmd.test-writeonly-plugin",
		Name:        "WriteOnly Plugin",
		Version:     "0.1.0",
		Runtime:     plugin.RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []plugin.Permission{plugin.PermDocumentWrite},
	}, func(_ context.Context, req plugin.Request) (*plugin.Response, error) {
		writeOnlyReq = req
		return &plugin.Response{
			Edits: []plugin.Edit{{Range: plugin.Range{Start: 0, End: 0}, Text: "[tag] "}},
		}, nil
	})
	a.runPluginCommand(writeOnlyPlugin, "stamp", nil, false)
	if writeOnlyReq.Document != nil {
		t.Fatalf("write-only plugin should not receive Request.Document: %+v", writeOnlyReq.Document)
	}
	if got := a.doc.ed.Doc.PlainText(); got != "[tag] hello world" {
		t.Fatalf("write-only plugin edit plain text got %q", got)
	}
	if got := a.doc.text(); got != "\\[tag] hello world\n" {
		t.Fatalf("write-only plugin edit markdown got %q", got)
	}
}

func TestPluginEditsAsyncGuards(t *testing.T) {
	a, tt := newTestApp(t)
	a.search.async = true
	a.pluginsUI.sync = false

	posted := make(chan func(), 64)
	a.runAsync = func(fn func()) { posted <- fn }
	var p *plugin.Installed
	drainPluginFinish := func() []string {
		t.Helper()
		for a.pluginRunState(p.Manifest.ID).busy {
			fn := <-posted
			fn()
		}
		gotNotices := slices.Clone(a.notices)
		tt.Frame()
		return gotNotices
	}

	if err := vault.Write(root(a), "DocA.md", "alpha beta\n"); err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "DocB.md", "second doc\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("DocA.md")
	tt.Frame()

	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	p = registerTestPlugin(a, &plugin.Manifest{
		ID:          "dev.arcmd.test-async-edit",
		Name:        "Async Edit",
		Version:     "0.1.0",
		Runtime:     plugin.RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []plugin.Permission{plugin.PermDocumentRead, plugin.PermDocumentWrite},
	}, func(_ context.Context, req plugin.Request) (*plugin.Response, error) {
		started <- struct{}{}
		<-gate
		return &plugin.Response{
			Edits: []plugin.Edit{{Range: req.Document.Selection, Text: "REPLACED"}},
			Toast: "替换完成",
		}, nil
	})

	// 1. Switching document while plugin is running must not touch DocA or DocB.
	a.doc.ed.SetSelection(0, 5)
	a.notices = nil
	a.runPluginCommand(p, "rewrite", nil, false)
	<-started
	a.open("DocB.md")
	tt.Frame()
	gate <- struct{}{}
	notices := drainPluginFinish()

	if got := a.doc.text(); got != "second doc\n" {
		t.Fatalf("DocB was mutated after switching away from DocA: %q", got)
	}
	if slices.Contains(notices, "替换完成") {
		t.Fatalf("misleading success toast shown after switching docs: %q", notices)
	}
	if !slices.Contains(notices, "文档已切换，未应用插件修改。") {
		t.Fatalf("expected switched-doc notice, got %q", notices)
	}
	a.open("DocA.md")
	tt.Frame()
	if got := a.doc.text(); got != "alpha beta\n" {
		t.Fatalf("DocA was mutated after switching away: %q", got)
	}

	// 2. Editing DocA while plugin is running must discard stale edits.
	a.doc.ed.SetSelection(0, 5)
	a.notices = nil
	a.runPluginCommand(p, "rewrite", nil, false)
	<-started
	a.doc.ed.Engine.ReplaceLiteral(0, 0, "user ")
	gate <- struct{}{}
	notices = drainPluginFinish()

	if got := a.doc.text(); got != "user alpha beta\n" {
		t.Fatalf("stale edits overwrote concurrent user edit: %q", got)
	}
	if slices.Contains(notices, "替换完成") {
		t.Fatalf("misleading success toast shown after concurrent edit: %q", notices)
	}
	if !slices.Contains(notices, "文档内容已变更，未应用插件修改。") {
		t.Fatalf("expected concurrent-edit notice, got %q", notices)
	}

	// 3. Moving the caret without mutating content still allows edits to apply.
	a.doc.ed.SetSelection(5, 10) // "alpha"
	a.notices = nil
	a.runPluginCommand(p, "rewrite", nil, false)
	<-started
	a.doc.ed.SetSelection(0, 0)
	gate <- struct{}{}
	notices = drainPluginFinish()

	if got := a.doc.text(); got != "user REPLACED beta\n" {
		t.Fatalf("caret-only move should still apply edits, got %q", got)
	}
	if !slices.Contains(notices, "替换完成") {
		t.Fatalf("expected success toast after caret-only move, notices=%q", notices)
	}

	// Disabling the plugin invalidates a result already queued for the UI.
	a.doc.ed.SetSelection(0, 4)
	a.notices = nil
	a.runPluginCommand(p, "rewrite", nil, false)
	<-started
	p.Enabled = false
	a.closePluginInstance(p.Manifest.ID)
	gate <- struct{}{}
	notices = drainPluginFinish()
	if got := a.doc.text(); got != "user REPLACED beta\n" || slices.Contains(notices, "替换完成") || !slices.Contains(notices, "插件已停用或变更，未应用修改。") {
		t.Fatalf("disabled plugin result applied: %q, notices=%q", got, notices)
	}
}

func TestPluginEditsReadOnlySourceAndInvalidRanges(t *testing.T) {
	a, tt := newTestApp(t)
	a.pluginsUI.sync = true

	raw := "hello world\n"
	if err := vault.Write(root(a), "Guards.md", raw); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Guards.md")
	tt.Frame()

	var respToReturn *plugin.Response
	p := registerTestPlugin(a, &plugin.Manifest{
		ID:          "dev.arcmd.test-guards",
		Name:        "Guards",
		Version:     "0.1.0",
		Runtime:     plugin.RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []plugin.Permission{plugin.PermDocumentRead, plugin.PermDocumentWrite},
		Contributes: plugin.Contributes{
			Commands: []plugin.Command{
				{ID: "sel-cmd", Title: "选区插件命令", When: "selection"},
			},
		},
	}, func(_ context.Context, _ plugin.Request) (*plugin.Response, error) {
		return respToReturn, nil
	})

	// 1. Read-only document rejects edits and reports read-only notice.
	a.doc.ed.SetSelection(0, 5)
	a.doc.ed.SetReadOnly(true)
	a.notices = nil
	respToReturn = &plugin.Response{
		Edits: []plugin.Edit{{Range: plugin.Range{Start: 0, End: 5}, Text: "NOPE"}},
		Toast: "ok",
	}
	a.runPluginCommand(p, "sel-cmd", nil, false)
	if got := a.doc.text(); got != raw {
		t.Fatalf("read-only doc was modified: %q", got)
	}
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "只读") {
		t.Fatalf("expected read-only notice, got %q", a.notices)
	}
	a.doc.ed.SetReadOnly(false)

	// 2. Invalid out-of-bounds range rejects whole batch without mutating doc.
	a.notices = nil
	respToReturn = &plugin.Response{
		Edits: []plugin.Edit{
			{Range: plugin.Range{Start: 0, End: 5}, Text: "OK"},
			{Range: plugin.Range{Start: 0, End: 999}, Text: "BAD"},
		},
		Toast: "ok",
	}
	a.runPluginCommand(p, "sel-cmd", nil, false)
	if got := a.doc.text(); got != raw || a.doc.ed.CanUndo() {
		t.Fatalf("invalid range mutated doc: text=%q canUndo=%v", got, a.doc.ed.CanUndo())
	}
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "无效") {
		t.Fatalf("expected invalid range notice, got %q", a.notices)
	}

	// 3. Source mode hides selection-scoped command and skips rich-text edits safely.
	a.doc.ed.SetSelection(0, 5)
	a.doc.toggleMode()
	tt.Frame()
	if !a.doc.source {
		t.Fatal("failed to enter source mode")
	}
	for _, act := range a.actions() {
		if act.title == "选区插件命令" {
			t.Fatal("selection-scoped plugin command should be hidden in source mode")
		}
	}
	a.notices = nil
	respToReturn = &plugin.Response{
		Edits: []plugin.Edit{{Range: plugin.Range{Start: 0, End: 5}, Text: "NOPE"}},
		Toast: "ok",
	}
	a.runPluginCommand(p, "sel-cmd", nil, false)
	if got := a.doc.text(); got != raw {
		t.Fatalf("source mode doc was modified: %q", got)
	}
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "不支持") {
		t.Fatalf("expected unsupported view notice in source mode, got %q", a.notices)
	}
}
