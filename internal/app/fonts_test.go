package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestFontPickerSearchKeyboardAndPersistence(t *testing.T) {
	a, tt := newTestApp(t)
	a.fonts.list = func() []ui.FontFamily {
		return []ui.FontFamily{{Name: "Arial"}, {Name: "Microsoft YaHei"}, {Name: "JetBrains Mono", Monospaced: true}}
	}
	a.openSettings(tabAppearance)
	settle(tt)
	scrollSettingsTo(t, tt, "选择正文字体")
	if err := tt.Click("选择正文字体"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("微软雅黑")
	if !tt.HasText("Microsoft YaHei") || tt.HasText("Arial") {
		t.Fatalf("font search: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.prefs.FontFamily != "Microsoft YaHei" {
		t.Fatalf("keyboard font selection: %q", a.prefs.FontFamily)
	}
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.FontFamily != a.prefs.FontFamily {
		t.Fatalf("font not saved: %+v %v", loaded, err)
	}
	if !a.settingsOpen || tt.HasText("搜索字体…") {
		t.Fatal("choosing a font should close only the picker")
	}
	scrollSettingsTo(t, tt, "选择源码与代码字体")
	if err := tt.Click("选择源码与代码字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("jetbrains")
	tt.Key(0, ui.KeyEnter)
	if a.prefs.CodeFontFamily != "JetBrains Mono" {
		t.Fatalf("code font selection: %q", a.prefs.CodeFontFamily)
	}
	if err := tt.Click("选择源码与代码字体"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsOpen {
		t.Fatal("Escape in the font picker closed settings")
	}
}

func TestFontSettingsSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render font settings")
	for _, name := range []string{"appearance", "appearance@dark", "picker", "picker@dark", "picker@narrow"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			if strings.HasSuffix(name, "@dark") {
				tt.SetDark(true)
			}
			if strings.HasSuffix(name, "@narrow") {
				tt.Resize(880, 640)
			}
			a.fonts.list = func() []ui.FontFamily {
				return []ui.FontFamily{{Name: "Arial"}, {Name: "Calibri"}, {Name: "Georgia"}, {Name: "Microsoft YaHei"},
					{Name: "JetBrains Mono", Monospaced: true}, {Name: "Source Han Serif SC"}}
			}
			for _, data := range [][]byte{goregular.TTF, gomono.TTF} {
				file := filepath.Join(t.TempDir(), "font.ttf")
				if err := os.WriteFile(file, data, 0o600); err != nil {
					t.Fatal(err)
				}
				asset, _, err := a.fontStore().Import(file, a.registerFontAsset)
				if err != nil {
					t.Fatal(err)
				}
				a.fonts.assets = append(a.fonts.assets, asset)
			}
			a.prefs.FontFamily, a.prefs.LatinFontFamily, a.prefs.CodeFontFamily = "Go", "Georgia", "Go Mono"
			a.openSettings(tabAppearance)
			settle(tt)
			if strings.HasPrefix(name, "picker") {
				scrollSettingsTo(t, tt, "选择正文字体")
				if err := tt.Click("选择正文字体"); err != nil {
					t.Fatal(err)
				}
			} else {
				scrollSettingsTo(t, tt, "导入字体…")
			}
			settle(tt)
			file, err := os.Create(filepath.Join(dir, "font-settings-"+name+".png"))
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

func TestLocalFontsImportRestartAndRemoval(t *testing.T) {
	a, tt := newTestApp(t)
	source := filepath.Join(t.TempDir(), "习惯的字体.ttf")
	if err := os.WriteFile(source, goregular.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	a.fonts.pick = func() ([]string, error) { return []string{source}, nil }
	a.fonts.list = func() []ui.FontFamily { return nil }
	a.openSettings(tabAppearance)
	settle(tt)
	scrollSettingsTo(t, tt, "导入字体…")
	if err := tt.Click("导入字体…"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if len(a.fonts.assets) != 1 || a.fonts.assets[0].Faces[0].Family != "Go" {
		t.Fatalf("font import: %+v", a.fonts.assets)
	}
	firstID := a.fonts.assets[0].ID
	a.chooseFontFiles()
	if len(a.fonts.assets) != 1 || a.fonts.assets[0].ID != firstID {
		t.Fatal("duplicate import created a second font")
	}
	scrollSettingsTo(t, tt, "选择正文字体")
	if err := tt.Click("选择正文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Go")
	tt.Key(0, ui.KeyEnter)
	if a.prefs.FontFamily != "Go" {
		t.Fatalf("imported font was not selected: %q", a.prefs.FontFamily)
	}
	assets, err := a.fontStore().Load()
	if err != nil || len(assets) != 1 {
		t.Fatalf("font not persisted: %+v %v", assets, err)
	}
	restarted := &App{cfg: a.cfg, prefs: &prefs.Prefs{FontFamily: "Go"}}
	restarted.loadImportedFonts()
	if len(restarted.fonts.assets) != 1 {
		t.Fatal("imported font was not restored at startup")
	}
	a.prefs.UIFontFamily = "Go"
	a.prefs.LatinFontFamily = "Go"
	a.removeFontAsset(firstID)
	if len(a.fonts.assets) != 0 || a.prefs.FontFamily != "" || a.prefs.LatinFontFamily != "" || a.prefs.UIFontFamily != "" {
		t.Fatal("removing the selected font did not restore the default")
	}
	if data, err := os.ReadFile(source); err != nil || !bytes.Equal(data, goregular.TTF) {
		t.Fatalf("font source changed: %v", err)
	}
}

func TestUIFontPickerUpdatesThemesWithoutChangingBodyFont(t *testing.T) {
	a, tt := newTestApp(t)
	a.fonts.list = func() []ui.FontFamily {
		return []ui.FontFamily{{Name: "Inter"}, {Name: "Microsoft YaHei"}}
	}
	a.openSettings(tabAppearance)
	settle(tt)
	defaultChromeFont := a.chromeTheme.Font

	scrollSettingsTo(t, tt, "选择界面字体")
	if err := tt.Click("选择界面字体"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Inter")
	tt.Key(0, ui.KeyEnter)
	settle(tt)

	if a.prefs.UIFontFamily != "Inter" {
		t.Fatalf("ui font selection: %q", a.prefs.UIFontFamily)
	}
	if a.prefs.FontFamily != "" || a.prefs.BodyFamily() != "" {
		t.Fatalf("ui font changed body font: family=%q body=%q", a.prefs.FontFamily, a.prefs.BodyFamily())
	}
	want := prefs.FontFamilyList("Inter", "system-ui")
	if a.chromeTheme == nil || a.chromeTheme.Font != want {
		t.Fatalf("chrome theme font = %q, want %q", a.chromeTheme.Font, want)
	}
	if got := a.documentTheme(false).Font; got != want {
		t.Fatalf("light document theme font = %q, want %q", got, want)
	}
	if got := a.documentTheme(true).Font; got != want {
		t.Fatalf("dark document theme font = %q, want %q", got, want)
	}
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.UIFontFamily != "Inter" {
		t.Fatalf("ui font not saved: %+v %v", loaded, err)
	}

	if err := tt.Click("选择界面字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("系统")
	tt.Key(0, ui.KeyEnter)
	settle(tt)

	if a.prefs.UIFontFamily != "" {
		t.Fatalf("resetting ui font to system failed: %q", a.prefs.UIFontFamily)
	}
	if a.chromeTheme.Font != defaultChromeFont {
		t.Fatalf("chrome theme font did not reset: %q != %q", a.chromeTheme.Font, defaultChromeFont)
	}
	if got := a.documentTheme(false).Font; got != "system-ui" {
		t.Fatalf("document theme font did not reset: %q", got)
	}
}

func TestFontChoicesIgnoreInternalFontsAndKeepPresets(t *testing.T) {
	a, _ := newTestApp(t)
	a.fonts.families = []ui.FontFamily{{Name: "KaTeX_Main", Registered: true}, {Name: "Arial"}}
	if uiChoices := a.fontChoices("", fontSlotUI); len(uiChoices) != 2 || !uiChoices[0].isPreset || uiChoices[1].family != "Arial" {
		t.Fatalf("ui choices unexpected: %+v", uiChoices)
	}
	if latinChoices := a.fontChoices("", fontSlotBodyLatin); len(latinChoices) != 2 || !latinChoices[0].isPreset || latinChoices[0].label != "跟随正文字体" || latinChoices[1].family != "Arial" {
		t.Fatalf("latin choices unexpected: %+v", latinChoices)
	}
	choices := a.fontChoices("", fontSlotBody)
	if len(choices) != len(prefs.Fonts)+1 {
		t.Fatalf("choices include internal fonts or lost presets: %+v", choices)
	}
	if got := a.fontChoices("no-such-font", fontSlotBody); len(got) != 0 {
		t.Fatalf("unknown font query: %+v", got)
	}
	source := filepath.Join(t.TempDir(), "mono.ttf")
	if err := os.WriteFile(source, gomono.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	asset, _, err := a.fontStore().Import(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.fonts.assets = append(a.fonts.assets, asset)
	if choices := a.fontChoices("Go Mono", fontSlotCode); len(choices) != 1 || !choices[0].monospaced || !choices[0].imported {
		t.Fatalf("imported font metadata: %+v", choices)
	}
}

func TestBodyLatinFontPickerCompositionAndReset(t *testing.T) {
	a, tt := newTestApp(t)
	a.fonts.list = func() []ui.FontFamily {
		return []ui.FontFamily{{Name: "Arial"}, {Name: "Inter"}, {Name: "Microsoft YaHei"}}
	}
	a.openSettings(tabAppearance)
	settle(tt)

	scrollSettingsTo(t, tt, "选择正文字体")
	if err := tt.Click("选择正文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("微软雅黑")
	tt.Key(0, ui.KeyEnter)
	settle(tt)

	scrollSettingsTo(t, tt, "选择正文英文字体")
	if err := tt.Click("选择正文英文字体"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Inter")
	tt.Key(0, ui.KeyEnter)
	settle(tt)

	if a.prefs.LatinFontFamily != "Inter" {
		t.Fatalf("latin font selection: %q", a.prefs.LatinFontFamily)
	}
	if want := `"Inter", "Microsoft YaHei", system-ui`; a.prefs.BodyFamily() != want {
		t.Fatalf("BodyFamily = %q, want %q", a.prefs.BodyFamily(), want)
	}
	loaded, err := a.prefStore.Load()
	if err != nil || loaded.LatinFontFamily != "Inter" || loaded.FontFamily != "Microsoft YaHei" {
		t.Fatalf("fonts not saved: %+v %v", loaded, err)
	}

	if err := tt.Click("选择正文英文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("跟随")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.prefs.LatinFontFamily != "" {
		t.Fatalf("resetting latin font to follow body failed: %q", a.prefs.LatinFontFamily)
	}
	if want := `"Microsoft YaHei", system-ui`; a.prefs.BodyFamily() != want {
		t.Fatalf("BodyFamily after reset = %q, want %q", a.prefs.BodyFamily(), want)
	}

	if err := tt.Click("选择正文英文字体"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Arial")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.prefs.LatinFontFamily != "Arial" {
		t.Fatalf("latin font reselection failed: %q", a.prefs.LatinFontFamily)
	}

	scrollSettingsTo(t, tt, "恢复默认外观")
	if err := tt.Click("恢复默认外观"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.prefs.LatinFontFamily != "" || a.prefs.FontFamily != "" {
		t.Fatalf("reset appearance did not clear body/latin fonts: %q %q", a.prefs.FontFamily, a.prefs.LatinFontFamily)
	}
}
