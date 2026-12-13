package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/egoist/mygo/ui"
)

type qaScrollReply []string

func (parts qaScrollReply) Complete(_ context.Context, _ agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	for _, part := range parts {
		delta(agent.Delta{Text: part})
	}
	return agent.Response{Message: agent.Message{Role: agent.Assistant, Text: strings.Join(parts, "")}}, nil
}

func TestQASendRespectsReadingPosition(t *testing.T) {
	const question, firstUpdate, end = "Follow-up", "First batch ends here.", "Last line of the new reply."
	for _, tc := range []struct {
		name     string
		scrollUp bool
		expanded bool
	}{
		{name: "at end"},
		{name: "reading history", scrollUp: true},
		{name: "reading with exploration expanded", scrollUp: true, expanded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			chunks := qaScrollReply{strings.Repeat("A line.\n\n", 3) + firstUpdate, "\n\n" + strings.Repeat("More incoming text.\n\n", 24) + end}
			a.qa.provider = func(agent.Settings) agent.Provider { return chunks }
			// Release GUI callbacks in batches to inspect the real composer after
			// sending, before any reply, and between two provider deltas.
			var queued []func()
			a.qa.deliver = func(fn func()) { queued = append(queued, fn) }
			var history strings.Builder
			for i := range 80 {
				fmt.Fprintf(&history, "History paragraph %02d.\n\n", i)
			}
			s := a.qaSession(a.state.ActiveSpace().ID)
			s.turns = []*qaTurn{{question: "First question", answer: history.String(), expanded: tc.expanded,
				steps: []*qaStep{{call: agent.ToolCall{Name: agent.ToolRead}, done: true}}}}
			tt.Key(ui.Cmd, ui.KeyJ)
			tt.Advance(slide)
			view, ok := tt.Find("助手对话")
			if !ok {
				t.Fatal("conversation did not mount")
			}
			if !s.list.AtEnd() {
				tt.Scroll(view.Center(), 0, 100000)
			}
			if tc.scrollUp {
				tt.Scroll(view.Center(), 0, -480)
			}
			if tc.scrollUp == s.list.AtEnd() {
				t.Fatal("could not establish the pre-send position")
			}
			visible := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok || r.Y < view.Y-0.5 || r.Y+r.H > view.Y+view.H+0.5 {
					t.Fatalf("%q outside conversation viewport: rect=%+v, found=%v, viewport=%+v", label, r, ok, view)
				}
				return r
			}
			first, last := s.list.Visible()
			if first < 0 || first+1 >= last || s.rows[first+1].kind != qaAnswerRow {
				t.Fatal("expected a visible history paragraph")
			}
			r := s.rows[first+1]
			label := r.turn.view.blocks[r.index].text
			before := visible(label)
			assertAnchor := func(phase string) {
				t.Helper()
				if after := visible(label); math.Abs(float64(after.Y-before.Y)) > 0.5 || s.list.AtEnd() {
					t.Fatalf("%s moved %q from %.1f to %.1f", phase, label, before.Y, after.Y)
				}
			}
			tt.Type(question)
			if tc.scrollUp {
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click("发送 (Enter)"); err != nil {
				t.Fatal(err)
			}
			if len(s.turns) != 2 || s.turns[1].question != question || len(queued) == 0 {
				t.Fatal("the composer did not submit the follow-up")
			}
			qaAdvance(tt, 500*time.Millisecond)
			var questionY float32
			if tc.scrollUp {
				assertAnchor("send")
			} else {
				questionY = visible(question).Y
			}
			turn := s.turns[1]
			for len(queued) > 0 && turn.answer == "" {
				queued[0]()
				queued = queued[1:]
			}
			if turn.answer != chunks[0] || !turn.running {
				t.Fatal("expected just the first provider delta")
			}
			qaAdvance(tt, time.Second)
			if tc.scrollUp {
				assertAnchor("partial reply")
			} else {
				visible(firstUpdate)
				if y := visible(question).Y; y >= questionY || !s.list.AtEnd() {
					t.Fatalf("expected the question to move up as the reply grew: %.1f -> %.1f", questionY, y)
				}
			}
			for _, fn := range queued {
				fn()
			}
			qaSettle(t, tt, turn)
			tt.Advance(time.Second)
			if tc.scrollUp {
				assertAnchor("completed reply")
				if err := tt.Click("回到最新"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			visible(end)
			if !s.list.AtEnd() {
				t.Fatal("the list did not follow the completed reply")
			}
		})
	}
}
