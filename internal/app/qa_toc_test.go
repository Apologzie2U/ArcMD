package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDeriveQATOCLabel(t *testing.T) {
	cases := []struct {
		name     string
		isAnswer bool
		raw      string
		want     string
	}{
		{"empty user", false, "", "（空消息）"},
		{"whitespace user", false, "   \n\t  ", "（空消息）"},
		{"symbols only user", false, "***", "（空消息）"},
		{"user link and inline markdown", false, "**延期**是因为[支付联调](https://example.com)和`证书`", "延期是因为支付联调和证书"},
		{"user image and multiline", false, "![架构图](a.png)\n\n第一行   第二行", "架构图 第一行 第二行"},
		{"empty answer", true, "", "AI 回答"},
		{"symbols only answer", true, "***", "AI 回答"},
		{"answer prefers first markdown heading", true, "前置说明\n\n## **核心结论**\n细节", "核心结论"},
		{"answer ignores heading inside code fence", true, "```bash\n# shell comment\necho ok\n```\n### 真正标题", "真正标题"},
		{"answer skips code fence opener", true, "```ts\nconst x = 1\n```\n普通首行", "const x = 1"},
		{"answer plain first line", true, "\n> **摘要**：已完成检查\n第二行", "摘要：已完成检查"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveQATOCLabel(tc.isAnswer, tc.raw); got != tc.want {
				t.Fatalf("deriveQATOCLabel(%v, %q) = %q, want %q", tc.isAnswer, tc.raw, got, tc.want)
			}
		})
	}
}

func TestBuildQATOCItems(t *testing.T) {
	if got := buildQATOCItems(nil, nil); len(got) != 0 {
		t.Fatalf("nil session produced %d items", len(got))
	}
	empty := &qaSession{spaceID: "sp1"}
	if got := buildQATOCItems(empty, empty.visibleRows()); len(got) != 0 {
		t.Fatalf("empty session produced %d items", len(got))
	}

	// Single turn still running with no answer text yet: only question entry.
	runningOnly := &qaSession{
		spaceID: "sp1",
		turns: []*qaTurn{
			{question: "正在检索的问题", running: true, steps: []*qaStep{{call: agent.ToolCall{Name: agent.ToolSearch}}}},
		},
	}
	rRows := runningOnly.visibleRows()
	rItems := buildQATOCItems(runningOnly, rRows)
	if len(rItems) != 1 {
		t.Fatalf("running turn without answer got %d items, want 1: %+v", len(rItems), rItems)
	}
	if rItems[0].id != "q-0" || rItems[0].isAnswer || rItems[0].label != "正在检索的问题" || rItems[0].rowIdx != 0 {
		t.Fatalf("unexpected running item: %+v", rItems[0])
	}

	// Multi-turn with steps, headings, and fallback rowIdx.
	s := &qaSession{
		spaceID: "sp1",
		turns: []*qaTurn{
			{
				question: "第一轮 **提问**",
				steps:    []*qaStep{{call: agent.ToolCall{Name: agent.ToolRead}, done: true}},
				answer:   "导语\n## 第一轮标题\n正文段落",
			},
			{
				question: "第二轮提问",
				answer:   "第二轮纯文本回复\n补充说明",
			},
		},
	}
	rows := s.visibleRows()
	items := buildQATOCItems(s, rows)
	if len(items) != 4 {
		t.Fatalf("got %d items, want 4: %+v", len(items), items)
	}
	if items[0].id != "q-0" || items[0].isAnswer || items[0].label != "第一轮 提问" || rows[items[0].rowIdx].kind != qaQuestionRow || rows[items[0].rowIdx].turn != s.turns[0] {
		t.Fatalf("item[0] mismatch: %+v (row=%+v)", items[0], rows[items[0].rowIdx])
	}
	if items[1].id != "a-0" || !items[1].isAnswer || items[1].label != "第一轮标题" || rows[items[1].rowIdx].kind != qaAnswerRow || rows[items[1].rowIdx].turn != s.turns[0] {
		t.Fatalf("item[1] mismatch: %+v (row=%+v)", items[1], rows[items[1].rowIdx])
	}
	if items[2].id != "q-1" || items[2].isAnswer || items[2].label != "第二轮提问" || rows[items[2].rowIdx].kind != qaQuestionRow || rows[items[2].rowIdx].turn != s.turns[1] {
		t.Fatalf("item[2] mismatch: %+v (row=%+v)", items[2], rows[items[2].rowIdx])
	}
	if items[3].id != "a-1" || !items[3].isAnswer || items[3].label != "第二轮纯文本回复" || rows[items[3].rowIdx].kind != qaAnswerRow || rows[items[3].rowIdx].turn != s.turns[1] {
		t.Fatalf("item[3] mismatch: %+v (row=%+v)", items[3], rows[items[3].rowIdx])
	}

	// Answer row missing from rows falls back to question row index.
	onlyQuestions := []qaRow{{turn: s.turns[0], kind: qaQuestionRow}}
	fallbackItems := buildQATOCItems(&qaSession{turns: []*qaTurn{s.turns[0]}}, onlyQuestions)
	if len(fallbackItems) != 2 || fallbackItems[1].rowIdx != 0 {
		t.Fatalf("expected answer fallback rowIdx 0, got %+v", fallbackItems)
	}
}

func TestResolveQATOCActiveID(t *testing.T) {
	items := []qaTOCItem{
		{id: "q-0", rowIdx: 0},
		{id: "a-0", isAnswer: true, rowIdx: 2},
		{id: "q-1", rowIdx: 5},
		{id: "a-1", isAnswer: true, rowIdx: 7},
	}
	t0 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	if got := resolveQATOCActiveID(nil, nil, t0, true, 0); got != "" {
		t.Fatalf("empty items active = %q, want empty", got)
	}

	// AtEnd always activates the last item when unlocked.
	st := &qaTOCState{}
	if got := resolveQATOCActiveID(items, st, t0, true, 1); got != "a-1" {
		t.Fatalf("atEnd active = %q, want a-1", got)
	}

	// Mid-scroll selects last item with rowIdx <= firstVisible.
	if got := resolveQATOCActiveID(items, st, t0, false, 3); got != "a-0" {
		t.Fatalf("firstVisible=3 active = %q, want a-0", got)
	}
	if got := resolveQATOCActiveID(items, st, t0, false, 5); got != "q-1" {
		t.Fatalf("firstVisible=5 active = %q, want q-1", got)
	}
	if got := resolveQATOCActiveID(items, st, t0, false, 0); got != "q-0" {
		t.Fatalf("firstVisible=0 active = %q, want q-0", got)
	}

	// Click debounce lock holds activeID for 900ms regardless of atEnd / firstVisible.
	st.activeID = "q-0"
	st.lockUntil = t0.Add(qaTOCClickLockDuration)
	if got := resolveQATOCActiveID(items, st, t0.Add(500*time.Millisecond), true, 7); got != "q-0" {
		t.Fatalf("locked active = %q, want q-0", got)
	}
	// After 900ms lock expires, scroll tracking resumes.
	if got := resolveQATOCActiveID(items, st, t0.Add(qaTOCClickLockDuration), true, 7); got != "a-1" {
		t.Fatalf("unlocked active = %q, want a-1", got)
	}

	// If locked ID no longer exists in items, recomputes cleanly.
	st.activeID = "removed-id"
	st.lockUntil = t0.Add(qaTOCClickLockDuration)
	if got := resolveQATOCActiveID(items, st, t0.Add(100*time.Millisecond), false, 6); got != "q-1" {
		t.Fatalf("missing locked id active = %q, want q-1", got)
	}
}

func TestQAThreadTOCHoverExpandAndClickScrolls(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	s := a.qaSession(sp.ID)
	t.Cleanup(func() { clearQATOCState(s) })

	// 1. Empty session does not render the outline.
	render := func() {
		a.bindWindowModel(ui.Current(), false)
		rows := func() []qaRow { a.watchModel(); return s.visibleRows() }
		wrap := ui.Column().Key("qa-list-wrap").Style(style.Width(style.Fill), style.Height(style.Fill))
		wrap.Draw(func(_ *ui.Painter, r ui.Rect) {
			s.preview.panelRect = r
		})
		wrap.Children(func() {
			s.list = ui.List(rows, func(r qaRow) qaRow { return r }, func(r qaRow, row ui.ListRow) {
				label := "empty"
				if r.turn != nil {
					if r.kind == qaQuestionRow {
						label = r.turn.question
					} else {
						label = fmt.Sprintf("block-%d", r.index)
					}
				}
				ui.Column().Key("row").Style(style.Height(96)).Children(func() {
					ui.Text(label)
				})
			})
			s.list.Key("qa-scroll-"+sp.ID).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(14))
			ui.DynamicOn(func() int { return len(rows()) }, func(int) { a.qaThreadTOC(sp.ID, s, s.rows) })
		})
	}

	tt := ui.NewTester(render, 420, 360)
	tt.Frame()
	if _, ok := tt.Find("对话大纲"); ok {
		t.Fatal("empty session should not render 对话大纲")
	}

	// 2. Populate a multi-turn conversation tall enough to overflow the viewport.
	for i := 0; i < 8; i++ {
		s.turns = append(s.turns, &qaTurn{
			question: fmt.Sprintf("第 %d 轮问题", i+1),
			answer:   fmt.Sprintf("## 第 %d 轮回答标题\n\n%s", i+1, strings.Repeat("详细内容 ", 10)),
		})
	}
	a.modelChanged()
	tt.Frame()
	if s.list != nil {
		s.list.FollowEnd()
		s.list.ScrollToEnd()
	}
	tt.Frame()
	tt.Frame()

	tocRect, ok := tt.Find("对话大纲")
	if !ok {
		t.Fatal("populated session did not render 对话大纲")
	}
	st := qaTOCStateFor(s)
	if st.hovered {
		t.Fatal("TOC should start collapsed before pointer hover")
	}
	if tocRect.W >= 60 {
		t.Fatalf("collapsed TOC width = %.1f, want narrow tick strip (< 60)", tocRect.W)
	}
	if st.activeID != "a-7" {
		t.Fatalf("scrolled-to-end activeID = %q, want a-7", st.activeID)
	}

	// 3. Hovering over the right-edge ticks expands the floating card with labels.
	tt.MoveTo(ui.Point{X: tocRect.X + tocRect.W/2, Y: tocRect.Y + tocRect.H/2})
	tt.Frame()
	if !st.hovered {
		t.Fatal("moving pointer over TOC did not set hovered=true")
	}
	if mid, _ := tt.Find("对话大纲"); mid.W >= 180 {
		t.Fatalf("TOC snapped open (W=%.1f), want a width transition", mid.W)
	}
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	expandedRect, ok := tt.Find("对话大纲")
	if !ok || expandedRect.W < 180 {
		t.Fatalf("expanded TOC rect = %+v (ok=%v), want width >= 180", expandedRect, ok)
	}
	if !tt.HasText("第 1 轮问题") || !tt.HasText("第 1 轮回答标题") {
		t.Fatalf("expanded TOC missing labels; texts=%q", tt.Texts())
	}

	// 4. Clicking the first question glides s.list to row 0 and sets the 900ms lock.
	// The outline sits centered on the last entry, so scroll it to its top first.
	st.scroll.SetY(0)
	tt.Frame()
	if err := tt.Click("第 1 轮问题"); err != nil {
		t.Fatalf("click first TOC item: %v", err)
	}
	tt.Frame()
	if st.activeID != "q-0" {
		t.Fatalf("activeID after click = %q, want q-0", st.activeID)
	}
	if firstVis, _ := s.list.Visible(); firstVis == 0 {
		t.Fatal("TOC click jumped to row 0 at once, want a smooth glide")
	}
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if st.activeID != "q-0" {
		t.Fatalf("activeID during click lock = %q, want q-0", st.activeID)
	}
	firstVis, _ := s.list.Visible()
	if firstVis != 0 {
		t.Fatalf("s.list firstVisible after TOC click = %d, want 0", firstVis)
	}
	if s.list.AtEnd() {
		t.Fatal("s.list should no longer be at end after jumping to row 0")
	}

	// 5. Moving the pointer out collapses the card (clicking must not lock it open).
	tt.MoveTo(ui.Point{X: 12, Y: 12})
	tt.Frame()
	if st.hovered {
		t.Fatal("TOC stayed hovered after pointer moved away")
	}
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	collapsedAgain, ok := tt.Find("对话大纲")
	if !ok || collapsedAgain.W >= 60 {
		t.Fatalf("TOC did not collapse after pointer left: rect=%+v (ok=%v)", collapsedAgain, ok)
	}

	// 6. Advancing past the 900ms click lock and rendering in dark look stays stable.
	a.look.Dark = true
	tt.Advance(qaTOCClickLockDuration + 50*time.Millisecond)
	tt.Frame()
	if st.activeID != "q-0" {
		t.Fatalf("activeID at top after lock expired = %q, want q-0", st.activeID)
	}

	// 7. Scrolling the conversation by hand moves the active entry with it.
	s.list.ScrollToEnd()
	tt.Frame()
	tt.Frame()
	if st.activeID != "a-7" {
		t.Fatalf("activeID after scrolling to the end = %q, want a-7", st.activeID)
	}
	s.list.ScrollTo(6, style.Start)
	tt.Frame()
	tt.Frame()
	if st.activeID == "a-7" || st.activeID == "q-0" {
		t.Fatalf("activeID after scrolling to the middle = %q, want a middle entry", st.activeID)
	}
}
