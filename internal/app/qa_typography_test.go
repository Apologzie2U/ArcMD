package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func qaTextBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("no visible bounds for %q: %+v, text: %q", label, r, tt.Texts())
	}
	return r
}

func TestAssistantTextSizeAppearanceAndRestart(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1250, 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setPageZoom(1.8)
	a.toggleQA()
	s := a.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{question: "问题", answer: "A [A.md#L1]"}}
	settle(tt)
	chip := qaTextBounds(t, tt, "来源：A")
	a.openSettings(tabAppearance)
	scrollSettingsTo(t, tt, "增大助手字号")
	if err := tt.Click("增大助手字号"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.prefs.AssistantReadingSize(); got != prefs.DefaultAssistantFontSize+1 {
		t.Fatal("assistant stepper", got)
	}
	reopened, err := New(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.closePlugins)
	if reopened.prefs.AssistantReadingSize() != 15 || reopened.pageZoom() != 1.8 || reopened.prefs.ReadingSize() != 16 {
		t.Fatal("settings did not round-trip independently", reopened.prefs.AssistantReadingSize(), reopened.pageZoom(), reopened.prefs.ReadingSize())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	grown := qaTextBounds(t, tt, "来源：A")
	if grown.H <= chip.H || grown.W <= chip.W || a.qaSession(a.state.ActiveSpace().ID) != s {
		t.Fatalf("current conversation did not reflow: old=%+v updated=%+v", chip, grown)
	}
	a.setPageZoom(.8)
	settle(tt)
	afterDocumentZoom := qaTextBounds(t, tt, "来源：A")
	if afterDocumentZoom.H != grown.H || afterDocumentZoom.W != grown.W {
		t.Fatalf("document zoom changed assistant type: %+v to %+v", grown, afterDocumentZoom)
	}
	a.prefs.AssistantScrollMode = prefs.AssistantScrollManual
	a.savePrefs()
	a.openSettings(tabAppearance)
	scrollSettingsTo(t, tt, "恢复默认外观")
	if err := tt.Click("恢复默认外观"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.prefs.AssistantReadingSize(); got != prefs.DefaultAssistantFontSize {
		t.Fatal("restore default assistant size", got)
	}
	if got := a.prefs.AssistantFollowMode(); got != prefs.AssistantScrollManual {
		t.Fatalf("resetting appearance should not reset scroll behavior: got %q", got)
	}
}

func TestAssistantTextSizeReflowsNarrowConversation(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(950, 1300)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setQAPrefsWidth(qaMinWidth)
	a.toggleQA()
	s := a.qaSession(a.state.ActiveSpace().ID)
	const question = "字号测试"
	const paragraph = "用于核对窄栏自动换行的长段落，变更字号不应该改变已经发送的文字。"
	const cell = "测试单元格"
	const code = "start " + "a really long line with some long words repeated twice to test wrapping in a narrow sidebar"
	s.turns = []*qaTurn{{question: question, answer: paragraph + "\n\n| 列一 | 列二 |\n| --- | --- |\n| " + cell + " | [A.md#L1] |\n\n```text\n" + code + "\n```"}}
	settle(tt)
	before := make(map[string]ui.Rect)
	for _, txt := range []string{question, paragraph, cell, code, "来源：A"} {
		before[txt] = qaTextBounds(t, tt, txt)
	}
	a.prefs.AssistantFontSize = prefs.MaxAssistantFontSize
	a.savePrefs()
	settle(tt)
	panel := qaTextBounds(t, tt, "助手对话")
	for _, txt := range []string{question, paragraph, cell, code, "来源：A"} {
		got := qaTextBounds(t, tt, txt)
		if got.H <= before[txt].H || got.X < panel.X-1 || got.X+got.W > panel.X+panel.W+1 {
			t.Errorf("200%%, %q: old=%+v new=%+v outside panel=%+v or did not grow", txt, before[txt], got, panel)
		}
	}
	// Citations use damped scaling so metadata stays compact relative to 200% prose.
	if chipGot := qaTextBounds(t, tt, "来源：A"); chipGot.H >= before["来源：A"].H*1.6 {
		t.Errorf("citation chip scaled too aggressively at 200%%: old=%.1f new=%.1f", before["来源：A"].H, chipGot.H)
	}
	if err := tt.Click("复制代码"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != code {
		t.Fatal("soft wrapping modified copied source", tt.Clipboard())
	}
	wrapped := qaTextBounds(t, tt, code)
	a.prefs.CodeNoWrap = true
	a.savePrefs()
	settle(tt)
	if got := qaTextBounds(t, tt, code); got.H >= wrapped.H {
		t.Errorf("explicit horizontal-scroll preference was ignored: wrapped H=%v, unwrapped H=%v", wrapped.H, got.H)
	}
}

func TestAssistantTypographySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render assistant typography snapshots")
	savePNG := func(name string, tt *ui.Tester) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	a, tt := qaApp(t, &scripted{})
	tt.Resize(1120, 820)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.prefs.AssistantFontSize = prefs.MaxAssistantFontSize
	a.qa.open = true
	a.qa.width = 360
	s := a.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{
		question: "请汇总关键架构与配置项",
		answer:   "助手字号独立于正文缩放，表格与代码行自动换行且不插入伪字符 [Alpha.md#L1-L5] [Beta.md#L2-L8] [Gamma.md#L3-L9]。\n\n| 模块 | 说明 |\n| --- | --- |\n| 助手字号 | 12–28 DIP 独立调节 |\n\n```go\nfunc wrapWithoutPhantomGlyphs(line string) string { return line }\n```",
	}}
	a.modelChanged()
	settle(tt)
	savePNG("qa-200pct-pure.png", tt)

	if err := tt.Click("3 个来源"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	savePNG("qa-200pct-sources-open.png", tt)
}
