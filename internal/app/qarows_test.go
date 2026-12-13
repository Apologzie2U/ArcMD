package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestQAActivityPrecedesToolHistory(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Advance(slide)
	s := a.qaSession(a.state.ActiveSpace().ID)
	turn := &qaTurn{question: "阅读这份说明", running: true, steps: []*qaStep{
		{call: agent.ToolCall{ID: "read", Name: agent.ToolRead, Args: `{"path":"Fastfetch 使用说明.md","start_line":1,"end_line":80}`}, done: true},
	}}
	s.turns = []*qaTurn{turn}
	s.cancel = func() {}
	for _, label := range []string{"正在查找…", "思考中…"} {
		turn.thinking = label == "思考中…"
		a.modelChanged()
		tt.Frame()
		status, hasStatus := tt.Find(label)
		steps, hasSteps := tt.Find("查找过程")
		if !hasStatus || !hasSteps || status.Y+status.H > steps.Y {
			t.Fatalf("activity must precede its tools: status=%+v (%v), steps=%+v (%v)", status, hasStatus, steps, hasSteps)
		}
	}
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "这份说明介绍了 Fastfetch。"})
	a.modelChanged()
	tt.Frame()
	qaAdvance(tt, 700*time.Millisecond)
	if tt.HasText("思考中…") || tt.HasText("正在查找…") || !tt.HasText("这份说明介绍了 Fastfetch。") {
		t.Fatal("streamed answer did not replace activity")
	}
	a.finishQA(s, turn, nil, context.Canceled)
	tt.Frame()
	answer, _ := tt.Find("这份说明介绍了 Fastfetch。")
	stopped, ok := tt.Find("已停止")
	if !ok || stopped.Y < answer.Y+answer.H {
		t.Fatal("cancellation should remain below the partial answer")
	}
}

func TestQALongAnswerScrollAndStreaming(t *testing.T) {
	a, tt := newTestApp(t)
	var text strings.Builder
	for i := range 240 {
		fmt.Fprintf(&text, "Paragraph %03d: a separate block of the answer.\n\n", i)
	}
	turn := &qaTurn{question: "A long answer", answer: text.String(), running: true}
	s := a.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{turn}
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	first, last := s.list.Visible()
	if first < 200 || last-first > 40 || tt.HasText("Paragraph 000: a separate block of the answer.") {
		t.Fatalf("long answer was not virtualized at its end: %d..%d", first, last)
	}
	blocks := &turn.view.blocks[0]
	rows := &s.rows[0]
	// Scrolling up hands the reading position to the user, even while the
	// answer keeps arriving. Compare the actual text's position as well as
	// the logical row: the same row jumping a screen is also a regression.
	tt.Scroll(ui.Point{X: 1050, Y: 350}, 0, -600)
	first, _ = s.list.Visible()
	label := s.rows[first+1].turn.view.blocks[s.rows[first+1].index].text
	before, ok := tt.Find(label)
	if !ok {
		t.Fatalf("visible paragraph missing: %q", label)
	}
	if blocks != &turn.view.blocks[0] || rows != &s.rows[0] {
		t.Fatal("scrolling reparsed the answer or rebuilt its row index")
	}
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "A new streamed paragraph.\n\n"})
	a.modelChanged()
	tt.Frame()
	after, ok := tt.Find(label)
	if !ok || after.Y != before.Y || tt.HasText("A new streamed paragraph.") {
		t.Fatalf("streaming moved the reading anchor: %+v -> %+v, found=%v", before, after, ok)
	}
	// Closing and reopening retains the same conversation's reading anchor.
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	if got, ok := tt.Find(label); !ok || got.Y != before.Y {
		t.Fatalf("reopening moved the reading anchor: %+v -> %+v", before, got)
	}
	// Scrolling back to the end resumes following, including when the last
	// paragraph grows rather than adding another row.
	tt.Scroll(ui.Point{X: 1050, Y: 350}, 0, 1000000)
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "The newest paragraph"})
	a.modelChanged()
	tt.Frame()
	qaAdvance(tt, 700*time.Millisecond)
	if !tt.HasText("The newest paragraph") {
		t.Fatal("scrolling back to the end did not resume following")
	}
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: " continues."})
	a.modelChanged()
	tt.Frame()
	qaAdvance(tt, 700*time.Millisecond)
	if !tt.HasText("The newest paragraph continues.") {
		t.Fatal("growing the final paragraph stopped following")
	}
	// A panel closed while following restores the end, not the row that
	// happened to be at the top before more text arrived in the background.
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: strings.Repeat("\n\nMore while hidden.", 24) + "\n\nBack at the latest."})
	a.modelChanged()
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	qaAdvance(tt, 2*time.Second)
	if !s.list.AtEnd() || !tt.HasText("Back at the latest.") {
		t.Fatal("reopening a following conversation restored a stale reading position")
	}
	a.clearQA()
	tt.Frame()
	if !tt.HasText("向「Personal」提问") {
		t.Fatal("new conversation kept the old rows or scroll position")
	}
}

func TestQARowsRefreshAfterStreamReset(t *testing.T) {
	turn := &qaTurn{answer: "# Title\n\n> Quote\n\n- **Item** [A.md#L2]\n\n---\n\n```go\nfirst\n", running: true}
	s := &qaSession{turns: []*qaTurn{turn}}
	s.visibleRows()
	if len(turn.view.blocks) != 5 || turn.view.blocks[4].text != "first\n" || len(turn.view.refs) != 1 {
		t.Fatalf("Markdown blocks: %+v; refs: %+v", turn.view.blocks, turn.view.refs)
	}
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "second\n```\n\nDone [A.md#L2]"})
	s.visibleRows()
	if len(turn.view.blocks) != 6 || turn.view.blocks[4].text != "first\nsecond" || len(turn.view.refs) != 1 {
		t.Fatalf("closed streamed code or deduplicated citations: %+v", turn.view)
	}
	turn.running, turn.revealing = false, false
	rows := s.visibleRows()
	if rows[len(rows)-1].kind != qaSourcesRow {
		t.Fatal("finishing did not append sources")
	}
	// Pre-tool text is archived into narratives while cached answer blocks and
	// references reset for the upcoming step, including same-length replacements.
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{Calls: []agent.ToolCall{{Name: agent.ToolRead}}}})
	rows = s.visibleRows()
	if len(turn.view.blocks) != 0 || len(turn.view.refs) != 0 {
		t.Fatal("stream reset retained the previous answer blocks")
	}
	if len(turn.narratives) != 1 || !strings.Contains(turn.narratives[0].text, "Done [A.md#L2]") {
		t.Fatalf("pre-tool narrative missing: %+v", turn.narratives)
	}
	if len(rows) < 2 || rows[1].kind != qaNarrativeRow || rows[1].index != 0 {
		t.Fatalf("expected narrative row right after question: %+v", rows)
	}
	turn.answer = "[B.md#L3]"
	s.visibleRows()
	turn.answer = "[C.md#L4]"
	s.visibleRows()
	if turn.view.refs[0].cite.Path != "C.md" {
		t.Fatal("same-length answer replacement kept stale citations")
	}
}

func TestQAMultiStepNarrativesPreserveOrderAndStepsOpen(t *testing.T) {
	turn := &qaTurn{question: "为什么延期？", running: true}
	s := &qaSession{turns: []*qaTurn{turn}}

	// Step 1: stream preamble, then issue first tool call.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "我先搜索一下空间里的笔记。"})
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{
		Calls: []agent.ToolCall{{ID: "c1", Name: agent.ToolSearch, Args: `{"query":"延期"}`}},
	}})
	turn.apply(agent.Event{Kind: agent.ToolStart, Call: agent.ToolCall{ID: "c1", Name: agent.ToolSearch, Args: `{"query":"延期"}`}})
	turn.apply(agent.Event{Kind: agent.ToolDone, Call: agent.ToolCall{ID: "c1", Name: agent.ToolSearch}, Result: "1 relevant passages"})

	if len(turn.narratives) != 1 || turn.narratives[0].text != "我先搜索一下空间里的笔记。" || turn.narratives[0].stepIndex != 0 {
		t.Fatalf("step 1 narrative mismatch: %+v", turn.narratives)
	}
	rows := s.visibleRows()
	wantKinds := []qaRowKind{qaQuestionRow, qaNarrativeRow, qaStepsRow}
	if len(rows) != len(wantKinds) {
		t.Fatalf("step 1 rows = %+v, want %v", rows, wantKinds)
	}
	for i, k := range wantKinds {
		if rows[i].kind != k {
			t.Fatalf("step 1 row[%d] = %v, want %v", i, rows[i].kind, k)
		}
	}
	if !turn.stepsOpen() {
		t.Fatal("steps should stay open during active multi-step run")
	}

	// Step 2: stream another preamble while running — steps card must NOT
	// collapse and bounce open again on the next tool call.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "找到相关文档，我来阅读一下。"})
	if !turn.stepsOpen() {
		t.Fatal("streaming pre-tool text prematurely collapsed the steps card")
	}
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{
		Calls: []agent.ToolCall{{ID: "c2", Name: agent.ToolRead, Args: `{"path":"计划.md"}`}},
	}})
	turn.apply(agent.Event{Kind: agent.ToolStart, Call: agent.ToolCall{ID: "c2", Name: agent.ToolRead, Args: `{"path":"计划.md"}`}})
	turn.apply(agent.Event{Kind: agent.ToolDone, Call: agent.ToolCall{ID: "c2", Name: agent.ToolRead}, Result: "1→延期原因"})

	if len(turn.narratives) != 2 || turn.narratives[1].text != "找到相关文档，我来阅读一下。" || turn.narratives[1].stepIndex != 1 {
		t.Fatalf("step 2 narrative mismatch: %+v", turn.narratives)
	}
	if !turn.stepsOpen() {
		t.Fatal("steps should remain open after step 2 tool call")
	}

	// Whitespace-only preamble before a tool call must not add an empty narrative.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "  \n\t "})
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{
		Calls: []agent.ToolCall{{ID: "c3", Name: agent.ToolOutline, Args: `{"path":"计划.md"}`}},
	}})
	if len(turn.narratives) != 2 {
		t.Fatalf("whitespace preamble created empty narrative: %+v", turn.narratives)
	}

	// Step 3: final answer without tool calls; once finished, steps fold cleanly.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "最终结论：因为支付联调延期。"})
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{Text: "最终结论：因为支付联调延期。"}})
	turn.running = false
	turn.revealing = false

	if turn.stepsOpen() {
		t.Fatal("steps should fold once the run completes")
	}
	// Respect explicit user toggle after completion.
	turn.userToggled, turn.expanded = true, true
	if !turn.stepsOpen() {
		t.Fatal("stepsOpen ignored user toggle")
	}

	rows = s.visibleRows()
	wantFinal := []qaRowKind{qaQuestionRow, qaNarrativeRow, qaStepsRow, qaNarrativeRow, qaAnswerRow}
	if len(rows) != len(wantFinal) {
		t.Fatalf("final rows = %+v, want %v", rows, wantFinal)
	}
	for i, k := range wantFinal {
		if rows[i].kind != k {
			t.Fatalf("final row[%d] = %v, want %v", i, rows[i].kind, k)
		}
	}
	if rows[1].index != 0 || rows[3].index != 1 {
		t.Fatalf("narrative indices out of order: %+v", rows)
	}
}

func TestQANarrativeRowRendersText(t *testing.T) {
	a, _ := newTestApp(t)
	turn := &qaTurn{
		narratives: []qaNarrative{
			{text: "我先搜一下空间里的相关笔记。", stepIndex: 0},
		},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.Root().Style(style.Background(white))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12)).Children(func() {
			a.qaNarrativeRow(turn, 0)
		})
	}, 360, 120)
	tt.Frame()
	if !tt.HasText("我先搜一下空间里的相关笔记。") {
		t.Fatalf("narrative row did not render text: %q", tt.Texts())
	}
}

func TestQAMultiStepNarrativesStayVisibleInPanel(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	a.toggleQA()
	tt.Frame()
	tt.Advance(slide)
	sp := a.state.ActiveSpace().ID
	s := a.qaSession(sp)
	turn := &qaTurn{question: "帮我查一下延期原因", running: true}
	s.turns = []*qaTurn{turn}
	s.cancel = func() {}
	a.modelChanged()
	tt.Frame()

	// Step 1: stream preamble, then complete step with tool call.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "我先搜索空间里的笔记。"})
	a.modelChanged()
	tt.Frame()
	qaAdvance(tt, 400*time.Millisecond)
	if !tt.HasText("我先搜索空间里的笔记。") {
		t.Fatalf("step 1 preamble not visible while streaming: %q", tt.Texts())
	}
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{
		Calls: []agent.ToolCall{{ID: "c1", Name: agent.ToolSearch, Args: `{"query":"延期"}`}},
	}})
	turn.apply(agent.Event{Kind: agent.ToolStart, Call: agent.ToolCall{ID: "c1", Name: agent.ToolSearch, Args: `{"query":"延期"}`}})
	turn.apply(agent.Event{Kind: agent.ToolDone, Call: agent.ToolCall{ID: "c1", Name: agent.ToolSearch}, Result: "1 relevant passages"})
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("我先搜索空间里的笔记。") {
		t.Fatalf("step 1 preamble disappeared after StepDone: %q", tt.Texts())
	}

	// Step 2: stream second preamble, then second tool call.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "找到相关记录，我来阅读详情。"})
	a.modelChanged()
	tt.Frame()
	qaAdvance(tt, 400*time.Millisecond)
	if !turn.stepsOpen() {
		t.Fatal("steps card collapsed during step 2 preamble")
	}
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{
		Calls: []agent.ToolCall{{ID: "c2", Name: agent.ToolRead, Args: `{"path":"计划.md"}`}},
	}})
	turn.apply(agent.Event{Kind: agent.ToolStart, Call: agent.ToolCall{ID: "c2", Name: agent.ToolRead, Args: `{"path":"计划.md"}`}})
	turn.apply(agent.Event{Kind: agent.ToolDone, Call: agent.ToolCall{ID: "c2", Name: agent.ToolRead}, Result: "1→支付联调未完成"})
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("我先搜索空间里的笔记。") || !tt.HasText("找到相关记录，我来阅读详情。") {
		t.Fatalf("narratives disappeared after step 2 StepDone: %q", tt.Texts())
	}

	// Step 3: final answer.
	turn.apply(agent.Event{Kind: agent.TextDelta, Text: "延期原因是支付联调尚未完成。"})
	turn.apply(agent.Event{Kind: agent.StepDone, Message: agent.Message{Text: "延期原因是支付联调尚未完成。"}})
	a.finishQA(s, turn, nil, nil)
	qaSettle(t, tt, turn)

	n1, ok1 := tt.Find("我先搜索空间里的笔记。")
	n2, ok2 := tt.Find("找到相关记录，我来阅读详情。")
	ans, ok3 := tt.Find("延期原因是支付联调尚未完成。")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing texts after finish: ok=(%v,%v,%v) texts=%q", ok1, ok2, ok3, tt.Texts())
	}
	if !(n1.Y < n2.Y && n2.Y < ans.Y) {
		t.Fatalf("timeline vertical order broken: n1=%v n2=%v ans=%v", n1.Y, n2.Y, ans.Y)
	}
}

func TestQAAnimationUsesResizeLayoutUntilSettled(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduced=%v", reduced), func(t *testing.T) {
			a, tt := newTestApp(t)
			a.doc.ed = editor.New(strings.Repeat("A paragraph with enough text to wrap as the question panel opens.\n\n", 100))
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			for _, open := range []bool{true, false} {
				a.toggleQA()
				tt.Frame()
				tt.Advance(40 * time.Millisecond)
				if !reduced && (!a.qa.resizing || a.qa.shown <= 0 || a.qa.shown >= qaWidth) {
					t.Fatalf("moving panel did not defer offscreen layout: %+v", a.qa)
				}
				tt.Advance(slide)
				want := float32(0)
				if open {
					want = qaWidth
				}
				if a.qa.resizing || a.qa.shown != want {
					t.Fatal("settled panel kept approximate document layout")
				}
			}
		})
	}
}
