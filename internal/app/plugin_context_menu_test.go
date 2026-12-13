package app

import (
	"archive/zip"
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

type menuTestInstance struct {
	invoke func(context.Context, plugin.Request) (*plugin.Response, error)
}

func (m *menuTestInstance) Invoke(ctx context.Context, req plugin.Request) (*plugin.Response, error) {
	return m.invoke(ctx, req)
}

func (m *menuTestInstance) Close() error { return nil }

func TestPluginContextMenuOrderingAndFiltering(t *testing.T) {
	a, _ := newTestApp(t)
	a.installed = []*plugin.Installed{
		{
			Enabled: true,
			Manifest: &plugin.Manifest{
				ID:      "dev.arcmd.first",
				Name:    "First Plugin",
				Version: "0.1.0",
				Runtime: plugin.RuntimeWASM,
				Main:    "plugin.wasm",
				Contributes: plugin.Contributes{
					Commands: []plugin.Command{
						{ID: "decode", Title: "解码选区", When: "selection"},
						{ID: "encode", Title: "编码选区", When: "selection"},
						{ID: "plain", Title: "未分组项"},
						{ID: "files-only", Title: "文件项"},
					},
					Menus: []plugin.MenuItem{
						{Command: "plain", Where: plugin.MenuWhereEditor},
						{Command: "decode", Where: plugin.MenuWhereEditorSelection, Group: "plugin@20"},
						{Command: "encode", Where: plugin.MenuWhereEditorSelection, Group: "plugin@10"},
						{Command: "files-only", Where: "files", Group: "plugin@1"},
					},
				},
			},
		},
		{
			Enabled: true,
			Manifest: &plugin.Manifest{
				ID:      "dev.arcmd.second",
				Name:    "Second Plugin",
				Version: "0.1.0",
				Runtime: plugin.RuntimeWASM,
				Main:    "plugin.wasm",
				Contributes: plugin.Contributes{
					Commands: []plugin.Command{
						{ID: "date", Title: "插入日期"},
						{ID: "unordered", Title: "同组无序项"},
						{ID: "alpha", Title: "Alpha 项"},
					},
					Menus: []plugin.MenuItem{
						{Command: "unordered", Where: plugin.MenuWhereEditor, Group: "plugin"},
						{Command: "date", Where: plugin.MenuWhereEditor, Group: "plugin@15"},
						{Command: "alpha", Where: plugin.MenuWhereEditor, Group: "alpha@5"},
					},
				},
			},
		},
		{
			Enabled: false,
			Manifest: &plugin.Manifest{
				ID:      "dev.arcmd.disabled",
				Name:    "Disabled Plugin",
				Version: "0.1.0",
				Runtime: plugin.RuntimeWASM,
				Main:    "plugin.wasm",
				Contributes: plugin.Contributes{
					Commands: []plugin.Command{{ID: "off", Title: "已停用命令"}},
					Menus:    []plugin.MenuItem{{Command: "off", Where: plugin.MenuWhereEditor, Group: "alpha@1"}},
				},
			},
		},
	}

	noopRun := func(fn func()) { fn() }

	// With selection: sorted by group (alpha < plugin < ""), then order (10 < 15 < 20 < unordered).
	withSel := a.editorPluginMenuItems(true, noopRun)
	var gotLabels, gotGroups []string
	for _, it := range withSel {
		gotLabels = append(gotLabels, it.Label)
		gotGroups = append(gotGroups, it.Group)
	}
	wantLabels := []string{"Alpha 项", "编码选区", "插入日期", "解码选区", "同组无序项", "未分组项"}
	wantGroups := []string{"alpha", "plugin", "plugin", "plugin", "plugin", ""}
	if !slices.Equal(gotLabels, wantLabels) || !slices.Equal(gotGroups, wantGroups) {
		t.Fatalf("withSel = labels:%q groups:%q\nwant labels:%q groups:%q", gotLabels, gotGroups, wantLabels, wantGroups)
	}

	// Without selection: editor/selection items are omitted while editor items remain.
	noSel := a.editorPluginMenuItems(false, noopRun)
	gotLabels = nil
	for _, it := range noSel {
		gotLabels = append(gotLabels, it.Label)
	}
	wantNoSel := []string{"Alpha 项", "插入日期", "同组无序项", "未分组项"}
	if !slices.Equal(gotLabels, wantNoSel) {
		t.Fatalf("noSel labels = %q, want %q", gotLabels, wantNoSel)
	}
}

func TestPluginContextMenuUIInvokeAndSelectionVisibility(t *testing.T) {
	a, tt := newTestApp(t)
	a.pluginsUI.sync = true

	if err := vault.Write(root(a), "MenuDoc.md", "hello world\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("MenuDoc.md")
	tt.Frame()

	var calls []plugin.Request
	p := &plugin.Installed{
		Enabled: true,
		Manifest: &plugin.Manifest{
			ID:          "dev.arcmd.ctxmenu",
			Name:        "Context Plugin",
			Version:     "0.1.0",
			Runtime:     plugin.RuntimeWASM,
			Main:        "plugin.wasm",
			Permissions: []plugin.Permission{plugin.PermDocumentRead},
			Contributes: plugin.Contributes{
				Commands: []plugin.Command{
					{ID: "encode", Title: "Base64 编码选区", When: "selection"},
					{ID: "insert-date", Title: "插入当前日期", When: "document"},
				},
				Menus: []plugin.MenuItem{
					{Command: "encode", Where: plugin.MenuWhereEditorSelection, Group: "plugin@10"},
					{Command: "insert-date", Where: plugin.MenuWhereEditor, Group: "plugin@20"},
				},
			},
		},
	}
	a.installed = append(a.installed, p)
	a.pluginsUI.startInstance = func(inst *plugin.Installed) (plugin.Instance, error) {
		return &menuTestInstance{invoke: func(_ context.Context, req plugin.Request) (*plugin.Response, error) {
			calls = append(calls, req)
			return &plugin.Response{Toast: "executed:" + req.Command}, nil
		}}, nil
	}

	rightClickAt := func(offset int) {
		t.Helper()
		edR, ok := tt.Find("文档")
		if !ok {
			t.Fatal("missing editor surface 文档")
		}
		rect, _, ok := a.doc.ed.BoundsForRange(ui.TextInputRange{Start: offset, End: offset})
		if !ok {
			t.Fatalf("missing bounds at %d", offset)
		}
		tt.RightClickAt(ui.Point{X: edR.X + rect.X + 4, Y: edR.Y + rect.Y + rect.H/2})
		tt.Frame()
	}

	// 1. Collapsed caret: editor item visible, editor/selection item hidden.
	a.doc.ed.SetSelection(0, 0)
	tt.Frame()
	rightClickAt(0)
	if err := tt.Click("插件"); err != nil {
		t.Fatalf("open 插件 submenu on collapsed caret: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed("Base64 编码选区"); ok {
		t.Fatal("editor/selection item should be hidden when selection is empty")
	}
	if err := tt.Click("插入当前日期"); err != nil {
		t.Fatalf("click 插入当前日期: %v", err)
	}
	tt.Frame()
	if len(calls) != 1 || calls[0].Command != "insert-date" || calls[0].Document == nil || calls[0].Document.Path != "MenuDoc.md" {
		t.Fatalf("unexpected calls after insert-date: %+v", calls)
	}
	if !tt.HasText("executed:insert-date") {
		t.Fatal("expected toast from insert-date plugin command")
	}

	// 2. Non-empty selection: both items visible, clicking encode invokes command with selection.
	a.doc.ed.SetSelection(6, 11) // "world"
	tt.Frame()
	rightClickAt(8)
	if err := tt.Click("插件"); err != nil {
		t.Fatalf("open 插件 submenu with selection: %v", err)
	}
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if f, err := os.Create(filepath.Join(dir, "plugin-context-menu.png")); err == nil {
				_ = png.Encode(f, tt.Image())
				_ = f.Close()
			}
		}
	}
	if _, ok := tt.AccessNamed("插入当前日期"); !ok {
		t.Fatal("editor item should remain visible when selection is non-empty")
	}
	if err := tt.Click("Base64 编码选区"); err != nil {
		t.Fatalf("click Base64 编码选区: %v", err)
	}
	tt.Frame()
	if len(calls) != 2 || calls[1].Command != "encode" || calls[1].Document == nil || calls[1].Document.Selection != (plugin.Range{Start: 6, End: 11}) {
		t.Fatalf("unexpected calls after encode: %+v", calls)
	}
	if !tt.HasText("executed:encode") {
		t.Fatal("expected toast from encode plugin command")
	}

	// 3. Disabling the plugin hides the 插件 submenu completely.
	p.Enabled = false
	tt.Frame()
	a.doc.ed.SetSelection(6, 11)
	tt.Frame()
	rightClickAt(8)
	if _, ok := tt.AccessNamed("插件"); ok {
		t.Fatal("expected no 插件 submenu when no enabled plugins contribute menus")
	}
}

func TestPluginContextMenuBusyDedup(t *testing.T) {
	a, tt := newTestApp(t)

	if err := vault.Write(root(a), "BusyDoc.md", "hello\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("BusyDoc.md")
	tt.Frame()

	a.search.async = true
	a.pluginsUI.sync = false
	posted := make(chan func(), 64)
	a.runAsync = func(fn func()) { posted <- fn }

	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	invocations := 0
	p := &plugin.Installed{
		Enabled: true,
		Manifest: &plugin.Manifest{
			ID:      "dev.arcmd.busyctx",
			Name:    "Busy Plugin",
			Version: "0.1.0",
			Runtime: plugin.RuntimeWASM,
			Main:    "plugin.wasm",
			Contributes: plugin.Contributes{
				Commands: []plugin.Command{{ID: "slow", Title: "慢速命令"}},
				Menus:    []plugin.MenuItem{{Command: "slow", Where: plugin.MenuWhereEditor}},
			},
		},
	}
	a.installed = append(a.installed, p)
	a.pluginsUI.startInstance = func(_ *plugin.Installed) (plugin.Instance, error) {
		return &menuTestInstance{invoke: func(_ context.Context, _ plugin.Request) (*plugin.Response, error) {
			invocations++
			started <- struct{}{}
			<-gate
			return &plugin.Response{Toast: "done"}, nil
		}}, nil
	}

	opts := a.editorOptionsFor(800, false, a.doc)
	items := opts.PluginMenuItems(false)
	if len(items) != 1 {
		t.Fatalf("expected 1 menu item, got %d", len(items))
	}
	items[0].Run()
	<-started
	// Second trigger while busy must be deduplicated just like the command palette.
	items[0].Run()
	gate <- struct{}{}
	for a.pluginRunState(p.Manifest.ID).busy {
		fn := <-posted
		fn()
	}
	if invocations != 1 {
		t.Fatalf("expected busy dedup to allow 1 invocation, got %d", invocations)
	}
}

func TestPluginInstallWarnsOnUnknownMenuWhereWithoutBlocking(t *testing.T) {
	a, tt := newTestApp(t)
	a.pluginsUI.sync = true

	manifestJSON := `{
	  "id": "dev.arcmd.futuremenu",
	  "name": "Future Menu Plugin",
	  "version": "0.1.0",
	  "runtime": "wasm",
	  "main": "plugin.wasm",
	  "contributes": {
	    "commands": [
	      {"id": "ping", "title": "Ping 命令"}
	    ],
	    "menus": [
	      {"command": "ping", "where": "editor", "group": "plugin@10"},
	      {"command": "ping", "where": "files", "group": "plugin@20"}
	    ]
	  }
	}`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create(plugin.ManifestFile)
	_, _ = w1.Write([]byte(manifestJSON))
	w2, _ := zw.Create("plugin.wasm")
	_, _ = w2.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	_ = zw.Close()

	zipPath := filepath.Join(t.TempDir(), "futuremenu.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	a.pluginsUI.pickFile = func(done func(string)) { done(zipPath) }

	a.openPlugins()
	settle(tt)
	if err := tt.Click("从本地安装插件…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Future Menu Plugin") {
		t.Fatal("install confirmation dialog did not open")
	}
	if !tt.HasText("注意：将忽略不支持的菜单位置：files") {
		t.Fatal("expected install dialog warning for unknown menu location 'files'")
	}

	if err := tt.Click("安装并启用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	installed := a.findInstalledPlugin("dev.arcmd.futuremenu")
	if installed == nil || !installed.Enabled {
		t.Fatalf("plugin with unknown menu location should still install and enable, got %+v", installed)
	}
	wantToast := "已安装插件「Future Menu Plugin」（已忽略不支持的菜单位置：files）。"
	if !tt.HasText(wantToast) {
		t.Fatalf("expected rendered install toast warning %q", wantToast)
	}

	// Valid "editor" menu item still works while unknown "files" entry is ignored.
	items := a.editorPluginMenuItems(false, func(fn func()) { fn() })
	if len(items) != 1 || items[0].Label != "Ping 命令" {
		t.Fatalf("expected only supported editor menu item, got %+v", items)
	}
}

func TestPluginMenuRequiresUsableSelection(t *testing.T) {
	a, tt := newTestApp(t)
	a.open("Journal/Ideas.md")
	tt.Frame()
	d := a.doc
	a.installed = []*plugin.Installed{{Enabled: true, Manifest: &plugin.Manifest{
		ID: "dev.arcmd.selection", Runtime: plugin.RuntimeWASM, Contributes: plugin.Contributes{
			Commands: []plugin.Command{{ID: "change", Title: "Change", When: "selection"}, {ID: "read", Title: "Read"}},
			Menus:    []plugin.MenuItem{{Command: "change", Where: plugin.MenuWhereEditor}, {Command: "read", Where: " editor/selection "}},
		},
	}}}
	items := a.editorOptionsFor(800, false, d).PluginMenuItems
	if got := items(false); len(got) != 0 {
		t.Fatalf("offered selection commands without a selection: %+v", got)
	}
	d.ed.SetSelection(0, 1)
	got := items(true)
	if len(got) != 2 {
		t.Fatalf("selection commands missing: %+v", got)
	}
	a.pluginsUI.startInstance = func(*plugin.Installed) (plugin.Instance, error) {
		t.Fatal("stale menu started a command")
		return nil, nil
	}
	d.ed.SetSelection(0, 0)
	got[0].Run()
	d.ed.SetSelection(0, 1)
	installed := a.installed
	a.installed = nil
	got[1].Run()
	a.installed = installed
	d.toggleMode()
	tt.Frame()
	if got := a.sourcePreviewOptions(d, 800).PluginMenuItems(true); len(got) != 0 {
		t.Fatalf("offered commands for a source preview that cannot supply a selection: %+v", got)
	}
}

func TestPluginCatalogUpdateWarnsAboutIgnoredMenus(t *testing.T) {
	a, _ := newTestApp(t)
	a.pluginsUI.sync = true
	const manifest = `{"id":"dev.arcmd.menu","name":"Menu","version":"0.1.0","runtime":"wasm","main":"plugin.wasm",
		"contributes":{"commands":[{"id":"run","title":"Run"}],"menus":[{"command":"run","where":"files"}]}}`
	man, archive, sum := buildMockPluginZip(t, manifest)
	if _, err := a.plugins.InstallArchive(archive, plugin.Listing{ID: man.ID, Version: man.Version, SHA256: sum}); err != nil {
		t.Fatal(err)
	}
	a.reloadPlugins()
	for i, version := range []string{"0.2.0", "0.3.0"} {
		update := strings.Replace(manifest, man.Version, version, 1)
		srv := newMockPluginRegistry(t, "", update)
		a.pluginsUI.httpClient = srv.Client()
		a.pluginsUI.registryURL = srv.URL + "/index.json"
		a.notices = nil
		a.prefs.AutoUpdatePlugins = i == 1
		a.fetchPluginRegistry(true)
		if !a.prefs.AutoUpdatePlugins {
			listing, ok := a.availablePluginUpdate(a.findInstalledPlugin(man.ID))
			if !ok {
				t.Fatalf("missing update: %s", a.pluginsUI.registryErr)
			}
			a.applyCatalogPluginUpdate(listing, false)
		}
		if got := a.findInstalledPlugin(man.ID); got == nil || got.Manifest.Version != version {
			t.Fatalf("update to %s failed: %q", version, a.notices)
		}
		if !strings.Contains(strings.Join(a.notices, " "), "已忽略不支持的菜单位置：files") {
			t.Fatalf("missing ignored-menu warning for %s: %q", version, a.notices)
		}
	}
}

func TestPluginMenuEditsStayInOriginatingEditor(t *testing.T) {
	for _, mode := range []string{"window", "record peek"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := newTestApp(t)
			const raw = "hello there\n"
			var target *document
			var view *ui.Tester
			var closeTarget func()
			if mode == "window" {
				if err := vault.Write(root(a), "Window.md", raw); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
				a.newWindow = func(title string, view func(), close func() bool) windowHandle {
					return &fakeWindow{title: title, view: view, close: close}
				}
				a.openInWindow(a.state.ActiveSpace(), "Window.md")
				tt.Frame()
				w := a.windows[0]
				target = w.doc
				view = ui.NewTester(w.win.(*fakeWindow).view, 900, 700)
				closeTarget = func() {
					if !a.closeWindow(w) {
						t.Fatal("could not close document window")
					}
				}
			} else {
				_, dbRel := seedAppDatabase(t, a, "Tasks")
				if err := vault.Write(root(a), "Tasks/spec.md", raw); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
				a.open(dbRel)
				tt.Frame()
				store := a.doc.dbView.Store
				a.openRecordPeek(a.doc, store, a.state.ActiveSpace(), store.RecordByPath("Tasks/spec.md"), dbview.OpenSidePeek)
				view, target, closeTarget = tt, a.dbPeek.doc, a.closeRecordPeek
			}
			main := a.doc
			if target == nil || main == target {
				t.Fatal("missing secondary editor")
			}
			view.Frame()
			p := registerTestPlugin(a, &plugin.Manifest{
				ID: "dev.arcmd.test-menu-edit", Name: "Replace", Version: "0.1.0", Runtime: plugin.RuntimeWASM, Main: "plugin.wasm",
				Permissions: []plugin.Permission{plugin.PermDocumentRead, plugin.PermDocumentWrite},
				Contributes: plugin.Contributes{
					Commands: []plugin.Command{{ID: "replace", Title: "Replace", When: "selection"}},
					Menus:    []plugin.MenuItem{{Command: "replace", Where: plugin.MenuWhereEditorSelection}},
				},
			}, func(_ context.Context, req plugin.Request) (*plugin.Response, error) {
				return &plugin.Response{Edits: []plugin.Edit{{Range: req.Document.Selection, Text: "HELLO"}}}, nil
			})
			a.search.async = true
			a.pluginsUI.sync = false
			posted := make(chan func(), 64)
			a.runAsync = func(fn func()) { posted <- fn }
			invoke := func() {
				t.Helper()
				target.ed.SetSelection(0, 5)
				view.Frame()
				surface, ok := view.Find("文档")
				if !ok {
					t.Fatal("missing editor")
				}
				rect, _, ok := target.ed.BoundsForRange(ui.TextInputRange{Start: 2, End: 2})
				if !ok {
					t.Fatal("missing selection")
				}
				view.RightClickAt(ui.Point{X: surface.X + rect.X + 3, Y: surface.Y + rect.Y + rect.H/2})
				view.Frame()
				for _, label := range []string{"插件", "Replace"} {
					if err := view.Click(label); err != nil {
						t.Fatal(err, view.Texts())
					}
					view.Frame()
				}
				if a.doc != main || !a.pluginRunState(p.Manifest.ID).busy {
					t.Fatal("expected pending edit and restored main document")
				}
			}
			finish := func() {
				for a.pluginRunState(p.Manifest.ID).busy {
					(<-posted)()
				}
			}
			invoke()
			finish()
			if got := target.ed.Text(); got != "HELLO there" || a.doc != main {
				t.Fatalf("secondary edit lost or misdirected: %q, notices=%q", got, a.notices)
			}
			target.ed.Undo()
			view.Frame()
			if got := target.ed.Text(); got != "hello there" {
				t.Fatalf("undo: %q", got)
			}
			invoke()
			closeTarget()
			a.notices = nil
			finish()
			if !slices.Contains(a.notices, "文档已切换，未应用插件修改。") || a.doc != main {
				t.Fatalf("accepted response after closing its editor: %q", a.notices)
			}
		})
	}
}
