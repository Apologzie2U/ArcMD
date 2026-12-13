package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBodyContextMenuPluginSubmenu(t *testing.T) {
	ed := New("hello world\n")
	var clicked []string
	var lastHasSel bool
	var itemsFn func(hasSelection bool) []PluginMenuItem

	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(ed, Options{
			Width: w,
			Theme: c.Theme(),
			PluginMenuItems: func(hasSelection bool) []PluginMenuItem {
				lastHasSel = hasSelection
				if itemsFn == nil {
					return nil
				}
				return itemsFn(hasSelection)
			},
		})
	}, 800, 500)
	tt.Frame()

	rightClickAtRange := func(start int) {
		t.Helper()
		edR, ok := tt.Find("文档")
		if !ok {
			t.Fatal("missing editor surface 文档")
		}
		rect, _, ok := ed.BoundsForRange(ui.TextInputRange{Start: start, End: start})
		if !ok {
			t.Fatalf("missing bounds at %d", start)
		}
		tt.RightClickAt(ui.Point{X: edR.X + rect.X + 4, Y: edR.Y + rect.Y + rect.H/2})
		tt.Frame()
	}

	// 1. No contributed items -> no 插件 submenu.
	ed.SetSelection(0, 0)
	tt.Frame()
	rightClickAtRange(0)
	if lastHasSel {
		t.Fatal("expected hasSelection=false on collapsed caret")
	}
	if _, ok := tt.AccessNamed("插件"); ok {
		t.Fatal("expected no 插件 submenu when no plugin items match")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Selection-only item hidden on collapsed caret, visible when selected.
	itemsFn = func(hasSelection bool) []PluginMenuItem {
		out := []PluginMenuItem{{
			Label: "插入时间",
			Group: "tools",
			Run:   func() { clicked = append(clicked, "stamp") },
		}}
		if hasSelection {
			out = append([]PluginMenuItem{{
				Label: "Base64 编码选区",
				Group: "encode",
				Run:   func() { clicked = append(clicked, "encode") },
			}}, out...)
		}
		return out
	}

	ed.SetSelection(0, 0)
	tt.Frame()
	rightClickAtRange(0)
	if err := tt.Click("插件"); err != nil {
		t.Fatalf("open 插件 submenu without selection: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed("Base64 编码选区"); ok {
		t.Fatal("selection-only item should not show when selection is collapsed")
	}
	if err := tt.Click("插入时间"); err != nil {
		t.Fatalf("click 插入时间: %v", err)
	}
	tt.Frame()
	if len(clicked) != 1 || clicked[0] != "stamp" {
		t.Fatalf("clicked = %q, want [stamp]", clicked)
	}

	// 3. With text selection -> both items appear and clicking runs callback.
	ed.SetSelection(0, 5)
	tt.Frame()
	rightClickAtRange(2)
	if !lastHasSel {
		t.Fatal("expected hasSelection=true with non-empty text selection")
	}
	if err := tt.Click("插件"); err != nil {
		t.Fatalf("open 插件 submenu with selection: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed("插入时间"); !ok {
		t.Fatal("editor-wide item should remain visible with selection")
	}
	if err := tt.Click("Base64 编码选区"); err != nil {
		t.Fatalf("click Base64 编码选区: %v", err)
	}
	tt.Frame()
	if len(clicked) != 2 || clicked[1] != "encode" {
		t.Fatalf("clicked = %q, want [stamp encode]", clicked)
	}
}
