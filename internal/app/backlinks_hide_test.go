package app

import (
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func TestHideBottomBacklinks(t *testing.T) {
	a, tt := newTestApp(t)
	writePage(t, a, "Target.md", "# Target\n\nBody #mytag")
	writePage(t, a, "Source.md", "# Source\n\nLink to [[Target]]")
	writePage(t, a, "Plain.md", "# Plain\n\nNo tags here")
	a.refreshSearch()
	a.open("Target.md")
	settle(tt)

	if !tt.HasText("mytag") || !tt.HasText("反向链接 · 1") || !tt.HasText("Source") {
		t.Fatalf("expected tag and backlink initially: %q", tt.Texts())
	}

	// 1. Click the quick hide button in the backlinks header.
	if err := tt.Click("隐藏底部反向链接"); err != nil {
		t.Fatalf("click hide backlinks button: %v", err)
	}
	settle(tt)

	if !a.prefs.HideBacklinks {
		t.Fatal("HideBacklinks should be true after clicking hide button")
	}
	saved, err := (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || !saved.HideBacklinks {
		t.Fatalf("HideBacklinks was not persisted: %v %v", saved.HideBacklinks, err)
	}
	if len(a.doc.footer.hits) != 0 || tt.HasText("反向链接 ·") || tt.HasText("打开 Source") || tt.HasText("还没有文档链接到这里") {
		t.Fatalf("backlinks still visible after hiding: hits=%v texts=%q", a.doc.footer.hits, tt.Texts())
	}
	if !tt.HasText("mytag") {
		t.Fatalf("bottom tag disappeared when hiding backlinks: %q", tt.Texts())
	}
	if !tt.HasText("已隐藏底部反向链接，可在「外观设置」或命令栏中重新开启。") {
		t.Fatalf("expected hide-backlinks notice toast, got %q", tt.Texts())
	}

	// 2. A document with no tags and hidden backlinks renders no backlinks footer.
	a.open("Plain.md")
	settle(tt)
	if !a.doc.footer.withoutBacklinks || len(a.doc.footer.hits) != 0 {
		t.Fatalf("expected withoutBacklinks cache without hits, got %+v", a.doc.footer)
	}
	if _, ok := tt.Find("隐藏底部反向链接"); ok || tt.HasText("反向链接 ·") || tt.HasText("还没有文档链接到这里") {
		t.Fatalf("plain doc unexpectedly rendered backlinks footer: %q", tt.Texts())
	}

	// 3. Re-enable via Command Palette.
	a.open("Target.md")
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	a.palette.query = "显示底部反向链接"
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	settle(tt)

	if a.prefs.HideBacklinks {
		t.Fatal("command palette did not show backlinks again")
	}
	if !tt.HasText("反向链接 · 1") || !tt.HasText("Source") {
		t.Fatalf("backlinks did not reappear after command palette toggle: %q", tt.Texts())
	}

	// 4. Toggle via Settings -> Appearance and reset via "恢复默认外观".
	a.openSettings(tabAppearance)
	tt.Frame()
	scrollSettingsTo(t, tt, "底部反向链接")
	if err := tt.Click("底部反向链接"); err != nil {
		t.Fatalf("click backlinks toggle in settings: %v", err)
	}
	tt.Frame()
	if !a.prefs.HideBacklinks {
		t.Fatal("settings toggle did not hide backlinks")
	}
	saved, err = (prefs.Store{Path: a.prefStore.Path}).Load()
	if err != nil || !saved.HideBacklinks {
		t.Fatalf("settings HideBacklinks was not saved: %v %v", saved.HideBacklinks, err)
	}

	scrollSettingsTo(t, tt, "恢复默认外观")
	if err := tt.Click("恢复默认外观"); err != nil {
		t.Fatalf("click reset appearance: %v", err)
	}
	if a.prefs.HideBacklinks {
		t.Fatal("reset appearance did not restore HideBacklinks=false")
	}
}
