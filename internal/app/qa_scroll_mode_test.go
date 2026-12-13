package app

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/egoist/mygo/ui"
)

func setQAScrollChoice(t *testing.T, a *App, tt *ui.Tester, current, next string) {
	t.Helper()
	a.openSettings(tabAppearance)
	scrollSettingsTo(t, tt, current)
	if err := tt.Click(current); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(next); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	settle(tt)
}

func qaScrollModeFixture(a *App, tt *ui.Tester) *qaSession {
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Resize(1200, 880)
	s := a.qaSession(a.state.ActiveSpace().ID)
	var history strings.Builder
	for i := range 110 {
		fmt.Fprintf(&history, "Earlier paragraph %03d.\n\n", i)
	}
	s.turns = []*qaTurn{{question: "Earlier question", answer: history.String()}}
	tt.Key(ui.Cmd, ui.KeyJ)
	settle(tt)
	return s
}

func qaScrollModeAnchor(t *testing.T, tt *ui.Tester, s *qaSession) func(string) {
	t.Helper()
	view := qaTextBounds(t, tt, "助手对话")
	first, last := s.list.Visible()
	for i := first; i >= 0 && i < last; i++ {
		r := s.rows[i]
		if r.kind != qaAnswerRow {
			continue
		}
		text := r.turn.view.blocks[r.index].text
		before, ok := tt.Find(text)
		if !ok || before.Y < view.Y || before.Y+before.H > view.Y+view.H {
			continue
		}
		return func(phase string) {
			t.Helper()
			after, ok := tt.Find(text)
			if !ok || math.Abs(float64(after.Y-before.Y)) > 0.5 {
				t.Fatalf("%s moved %q from %.1f to %.1f (visible=%v)", phase, text, before.Y, after.Y, ok)
			}
		}
	}
	t.Fatalf("not enough visible history to check the anchor (rows %d..%d)", first, last)
	return nil
}

func TestQAScrollModeSettingsAndStreaming(t *testing.T) {
	for _, tc := range []struct {
		mode  prefs.AssistantScrollMode
		label string
	}{
		{prefs.AssistantScrollAlways, "发送后总是跟随"},
		{prefs.AssistantScrollManual, "只手动滚动"},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			const question, first, second, third = "New question", "First stream marker.", "Second stream marker.", "Last stream marker."
			parts := qaScrollReply{
				strings.Repeat("First batch line.\n\n", 3) + first,
				"\n\n" + strings.Repeat("Second batch line.\n\n", 28) + second,
				"\n\n" + strings.Repeat("Last batch line.\n\n", 20) + third,
			}
			a.qa.provider = func(agent.Settings) agent.Provider { return parts }
			var queued []func()
			a.qa.deliver = func(fn func()) { queued = append(queued, fn) }
			s := qaScrollModeFixture(a, tt)
			view := qaTextBounds(t, tt, "助手对话")
			tt.Scroll(view.Center(), 0, -480)
			if s.list.AtEnd() {
				t.Fatal("fixture did not scroll up")
			}
			hold := qaScrollModeAnchor(t, tt, s)
			beforeList := s.list
			setQAScrollChoice(t, a, tt, "智能跟随", tc.label)
			hold("changing the setting")
			if (s.list != beforeList) != (tc.mode == prefs.AssistantScrollManual) {
				t.Fatal("the list should remount only when crossing the manual boundary")
			}
			if len(queued) != 0 || a.prefs.AssistantFollowMode() != tc.mode {
				t.Fatal("the settings change unexpectedly sent a question or did not take effect")
			}
			reloaded, err := New(a.cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(reloaded.closePlugins)
			if got := reloaded.prefs.AssistantFollowMode(); got != tc.mode {
				t.Fatalf("the setting did not survive a restart: got %q, want %q", got, tc.mode)
			}

			if err := tt.Click("问题"); err != nil {
				t.Fatal(err)
			}
			tt.Type(question)
			send := func() {
				t.Helper()
				if err := tt.Click("发送 (Enter)"); err != nil {
					t.Fatal(err)
				}
				qaAdvance(tt, 250*time.Millisecond)
			}
			send()
			if len(s.turns) != 2 || s.turns[1].question != question {
				t.Fatal("the native composer did not submit the new question")
			}
			visible := func(text string) bool {
				r, ok := tt.Find(text)
				return ok && r.Y >= view.Y-0.5 && r.Y+r.H <= view.Y+view.H+0.5
			}
			release := func(text string) {
				t.Helper()
				turn := s.turns[1]
				for len(queued) != 0 && !strings.HasSuffix(turn.answer, text) {
					queued[0]()
					queued = queued[1:]
				}
				qaAdvance(tt, time.Second)
				if !strings.HasSuffix(turn.displayAnswer(), text) || !turn.running {
					t.Fatalf("expected %q as a displayed partial reply", text)
				}
			}
			if tc.mode == prefs.AssistantScrollAlways {
				if !visible(question) || !s.list.AtEnd() {
					t.Fatal("always mode did not reach the new question from history")
				}
				release(first)
				if !visible(first) {
					t.Fatal("always mode failed to follow the first reply batch")
				}
				tt.Scroll(view.Center(), 0, -480)
				hold = qaScrollModeAnchor(t, tt, s)
			} else {
				hold("sending in manual mode")
				release(first)
				hold("first reply batch in manual mode")
				if err := tt.Click("回到最新"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !s.list.AtEnd() || !visible(first) {
					t.Fatal("the explicit jump did not work in manual mode")
				}
				hold = qaScrollModeAnchor(t, tt, s)
			}
			release(second)
			hold("next batch after manually choosing a position")
			if visible(second) {
				t.Fatal("the next batch should not chase a manually controlled viewport")
			}
			if err := tt.Click("回到最新"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !visible(second) {
				t.Fatal("the explicit jump did not show the second batch")
			}
			release(third)
			if visible(third) != (tc.mode == prefs.AssistantScrollAlways) {
				t.Fatal("only automatic modes should resume following after an explicit jump")
			}
			for _, f := range queued {
				f()
			}
			qaSettle(t, tt, s.turns[1])
		})
	}
}

func TestQAScrollModeSwitchPreservesDraftAndRestoresSmartAtEnd(t *testing.T) {
	const draft, answer = "An unsent draft", "A new visible reply."
	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply(answer)}})
	s := qaScrollModeFixture(a, tt)
	view := qaTextBounds(t, tt, "助手对话")
	if !s.list.AtEnd() {
		t.Fatal("fixture did not start at the bottom")
	}
	tt.Type(draft)
	setQAScrollChoice(t, a, tt, "智能跟随", "只手动滚动")
	if !s.list.AtEnd() || a.qa.input != draft || len(s.turns) != 1 {
		t.Fatal("switching to manual changed the position or submitted the draft")
	}
	setQAScrollChoice(t, a, tt, "只手动滚动", "智能跟随")
	if !s.list.AtEnd() || a.qa.input != draft || len(s.turns) != 1 {
		t.Fatal("switching back to smart changed the position or submitted the draft")
	}
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if len(s.turns) != 2 || s.turns[1].question != draft {
		t.Fatal("the preserved draft could not be sent")
	}
	qaSettle(t, tt, s.turns[1])
	r, ok := tt.Find(answer)
	if !ok || !s.list.AtEnd() || r.Y+r.H > view.Y+view.H+0.5 {
		t.Fatal("smart mode did not follow after being restored at the bottom")
	}

	// A fresh session still displays its first question under manual mode.
	a.clearQA()
	settle(tt)
	setQAScrollChoice(t, a, tt, "智能跟随", "只手动滚动")
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type("First in a fresh thread")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if _, ok := tt.Find("First in a fresh thread"); !ok {
		t.Fatal("manual mode failed to display the new conversation")
	}
}

func TestQAScrollModeRemountPreservesIMEComposition(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	s := qaScrollModeFixture(a, tt)
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("zhao", 4)
	client := tt.TextInputState().Client
	if client == nil {
		t.Fatal("the composer did not register an input client")
	}
	before, marked := client.MarkedRange()
	if !marked || before.Start >= before.End {
		t.Fatal("the native input did not enter IME composition")
	}
	oldList := s.list
	// Apply the preference while the composer has focus. The settings
	// dialog itself takes focus, independently of the list remount.
	a.prefs.AssistantScrollMode = prefs.AssistantScrollManual
	a.savePrefs()
	tt.Frame()
	if oldList == s.list || !tt.Focused("问题") {
		t.Fatal("remount did not occur or stole focus from the composer")
	}
	if current := tt.TextInputState().Client; current == nil {
		t.Fatal("the remount dropped the active input client")
	}
	after, marked := tt.TextInputState().Client.MarkedRange()
	if !marked || after != before {
		t.Fatal("remount discarded the text currently composed by the IME")
	}
	tt.Type("朝")
	if a.qa.input != "朝" || len(s.turns) != 1 {
		t.Fatal("the focused input did not commit normally after remount")
	}
}

func TestQAScrollModeCloseAtBottomSwitchToManualReopen(t *testing.T) {
	const followUp, replyEnd = "Manual follow-up", "Manual reply tail."
	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
		reply(strings.Repeat("Manual reply paragraph.\n\n", 24) + replyEnd),
	}})
	s := qaScrollModeFixture(a, tt)
	if !s.list.AtEnd() {
		t.Fatal("fixture did not start at the bottom")
	}
	a.toggleQA()
	settle(tt)
	setQAScrollChoice(t, a, tt, "智能跟随", "只手动滚动")
	a.toggleQA()
	settle(tt)
	if !s.list.AtEnd() || tt.HasText("Earlier paragraph 000.") {
		t.Fatalf("reopening in manual mode lost the bottom reading anchor: atEnd=%v", s.list.AtEnd())
	}
	hold := qaScrollModeAnchor(t, tt, s)
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type(followUp)
	tt.Key(0, ui.KeyEnter)
	qaSettle(t, tt, s.turns[1])
	hold("subsequent manual-mode reply after bottom reopen")
	if s.list.AtEnd() || tt.HasText(replyEnd) {
		t.Fatal("manual mode auto-followed after restoring the bottom position")
	}
}

func TestQAScrollModeAnimatedStreamingAndInterrupt(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Resize(1200, 880)
	// Keep ReduceMotion = false to exercise smooth follow gliding and reveal animation.
	const question, first, second, third = "Animated question", "Animated batch 1.", "Animated batch 2.", "Animated batch 3."
	parts := qaScrollReply{
		strings.Repeat("Animated one.\n\n", 4) + first,
		"\n\n" + strings.Repeat("Animated two.\n\n", 26) + second,
		"\n\n" + strings.Repeat("Animated three.\n\n", 18) + third,
	}
	a.qa.provider = func(agent.Settings) agent.Provider { return parts }
	var queued []func()
	a.qa.deliver = func(fn func()) { queued = append(queued, fn) }

	s := a.qaSession(a.state.ActiveSpace().ID)
	var history strings.Builder
	for i := range 90 {
		fmt.Fprintf(&history, "Earlier animated paragraph %03d.\n\n", i)
	}
	s.turns = []*qaTurn{{question: "Initial", answer: history.String()}}
	a.prefs.AssistantScrollMode = prefs.AssistantScrollAlways
	a.savePrefs()
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Advance(slide)
	qaAdvance(tt, 200*time.Millisecond)

	view := qaTextBounds(t, tt, "助手对话")
	tt.Scroll(view.Center(), 0, -600)
	qaAdvance(tt, 100*time.Millisecond)
	if s.list.AtEnd() {
		t.Fatal("could not scroll away from end")
	}
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type(question)
	if err := tt.Click("发送 (Enter)"); err != nil {
		t.Fatal(err)
	}
	qaAdvance(tt, 600*time.Millisecond)
	if !s.list.AtEnd() || !tt.HasText(question) {
		t.Fatal("always mode with animations did not jump to the sent question")
	}
	turn := s.turns[1]
	release := func(marker string) {
		t.Helper()
		for len(queued) > 0 && !strings.HasSuffix(turn.answer, marker) {
			queued[0]()
			queued = queued[1:]
		}
		qaAdvance(tt, 1500*time.Millisecond)
	}
	release(first)
	if !s.list.AtEnd() || !tt.HasText(first) {
		t.Fatal("always mode with animations did not follow batch 1")
	}
	tt.Scroll(view.Center(), 0, -500)
	qaAdvance(tt, 100*time.Millisecond)
	hold := qaScrollModeAnchor(t, tt, s)
	release(second)
	hold("scrolling up during animated stream")
	if err := tt.Click("回到最新"); err != nil {
		t.Fatal(err)
	}
	qaAdvance(tt, 300*time.Millisecond)
	for _, fn := range queued {
		fn()
	}
	qaSettle(t, tt, turn)
	qaAdvance(tt, 500*time.Millisecond)
	if !s.list.AtEnd() || !tt.HasText(third) {
		t.Fatal("jumping to latest did not resume animated following")
	}
}

func TestQAScrollModeNotchedWheelDuringStreaming(t *testing.T) {
	for _, mode := range []prefs.AssistantScrollMode{
		prefs.AssistantScrollSmart,
		prefs.AssistantScrollAlways,
		prefs.AssistantScrollManual,
	} {
		t.Run(string(mode), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			tt.Resize(1200, 880)
			// Keep ReduceMotion = false and use large assistant font to exercise
			// real Windows notched mouse wheel scrolling while rows stream and resize.
			a.prefs.AssistantFontSize = 24
			a.prefs.AssistantWidth = 319
			a.prefs.AssistantScrollMode = mode
			a.savePrefs()

			chunks := make(qaScrollReply, 25)
			for i := range chunks {
				chunks[i] = fmt.Sprintf("Streamed reply paragraph %02d with enough text to wrap.\n\n", i)
			}
			a.qa.provider = func(agent.Settings) agent.Provider { return chunks }
			var queued []func()
			a.qa.deliver = func(fn func()) { queued = append(queued, fn) }

			s := a.qaSession(a.state.ActiveSpace().ID)
			var hist strings.Builder
			for i := range 40 {
				fmt.Fprintf(&hist, "History paragraph %02d.\n\n", i)
			}
			s.turns = []*qaTurn{{question: "Initial Q", answer: hist.String()}}
			tt.Key(ui.Cmd, ui.KeyJ)
			tt.Advance(slide)
			qaAdvance(tt, 200*time.Millisecond)

			view := qaTextBounds(t, tt, "助手对话")
			if mode == prefs.AssistantScrollManual {
				// Scroll through history so earlier rows are measured before streaming.
				tt.MoveTo(view.Center())
				tt.Scroll(view.Center(), 0, -600)
				qaAdvance(tt, 100*time.Millisecond)
			}

			if err := tt.Click("问题"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Notched wheel question")
			tt.Key(0, ui.KeyEnter)
			qaAdvance(tt, 200*time.Millisecond)

			for range 6 {
				if len(queued) > 0 {
					queued[0]()
					queued = queued[1:]
				}
				qaAdvance(tt, 50*time.Millisecond)
			}
			firstBefore, _ := s.list.Visible()
			tt.MoveTo(view.Center())
			// Real Windows mouse wheel notch: Precise=false, dy=-120 DIPs upward.
			tt.Wheel(view.Center(), 0, -120, false, 0)
			for len(queued) > 0 {
				queued[0]()
				queued = queued[1:]
				qaAdvance(tt, 33*time.Millisecond)
			}
			qaSettle(t, tt, s.turns[1])
			qaAdvance(tt, 400*time.Millisecond)

			firstAfter, _ := s.list.Visible()
			if s.list.AtEnd() {
				t.Fatalf("%s: notched wheel up during streaming was pulled back to bottom (first %d -> %d)", mode, firstBefore, firstAfter)
			}
			if firstAfter > firstBefore {
				t.Fatalf("%s: notched wheel up jumped downward (first %d -> %d)", mode, firstBefore, firstAfter)
			}
			if tt.HasText("Streamed reply paragraph 24") {
				t.Fatalf("%s: tail of reply should stay offscreen after scrolling up", mode)
			}

			if mode == prefs.AssistantScrollAlways {
				// Sending another question in always mode still jumps to latest and follows.
				if err := tt.Click("问题"); err != nil {
					t.Fatal(err)
				}
				tt.Type("Follow-up after wheel pause")
				tt.Key(0, ui.KeyEnter)
				for len(queued) > 0 {
					queued[0]()
					queued = queued[1:]
					qaAdvance(tt, 33*time.Millisecond)
				}
				qaSettle(t, tt, s.turns[2])
				qaAdvance(tt, 400*time.Millisecond)
				if !s.list.AtEnd() || !tt.HasText("Streamed reply paragraph 24") {
					t.Fatal("always mode did not resume following on the next send after wheel pause")
				}
			}
		})
	}
}

func TestQAScrollModeManualOpensAtLatestAndSwitchesCleanlyToSmart(t *testing.T) {
	const replyTail = "Manual-to-smart tail marker."
	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
		reply(strings.Repeat("Manual reply paragraph.\n\n", 18) + "Manual turn end."),
		reply(strings.Repeat("Smart reply paragraph.\n\n", 18) + replyTail),
	}})
	tt.Resize(1200, 880)
	a.prefs.AssistantFontSize = 24
	a.prefs.AssistantWidth = 319
	a.prefs.AssistantScrollMode = prefs.AssistantScrollManual
	a.savePrefs()

	s := a.qaSession(a.state.ActiveSpace().ID)
	var hist strings.Builder
	for i := range 50 {
		fmt.Fprintf(&hist, "Stored history paragraph %02d.\n\n", i)
	}
	s.turns = []*qaTurn{{question: "Stored Q", answer: hist.String()}}
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Advance(slide)
	qaAdvance(tt, 200*time.Millisecond)

	if !s.list.AtEnd() || !tt.HasText("Stored history paragraph 49.") {
		t.Fatalf("manual mode opened existing conversation away from latest: atEnd=%v", s.list.AtEnd())
	}

	// Sending in manual mode keeps the viewport anchored without following.
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Manual send")
	tt.Key(0, ui.KeyEnter)
	qaSettle(t, tt, s.turns[1])
	qaAdvance(tt, 200*time.Millisecond)
	if s.list.AtEnd() || tt.HasText("Manual turn end.") {
		t.Fatal("manual mode auto-followed after initial open at latest")
	}

	// Jump to latest, switch manual -> smart at the bottom, then send: smart must follow.
	if err := tt.Click("回到最新"); err != nil {
		t.Fatal(err)
	}
	qaAdvance(tt, 200*time.Millisecond)
	if !s.list.AtEnd() {
		t.Fatal("回到最新 did not reach bottom")
	}
	setQAScrollChoice(t, a, tt, "只手动滚动", "智能跟随")
	if !s.list.AtEnd() {
		t.Fatal("switching manual -> smart at bottom lost the bottom anchor")
	}
	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Smart send after switch")
	tt.Key(0, ui.KeyEnter)
	qaSettle(t, tt, s.turns[2])
	qaAdvance(tt, 400*time.Millisecond)
	if !s.list.AtEnd() || !tt.HasText(replyTail) {
		t.Fatal("smart mode failed to follow after switching from manual at the bottom")
	}
}

func TestQAScrollModeTOCClickPausesAnimatedFollow(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Resize(1200, 880)
	parts := qaScrollReply{
		strings.Repeat("TOC stream batch 1.\n\n", 15) + "TOC_B1",
		"\n\n" + strings.Repeat("TOC stream batch 2.\n\n", 20) + "TOC_B2",
	}
	a.qa.provider = func(agent.Settings) agent.Provider { return parts }
	var queued []func()
	a.qa.deliver = func(fn func()) { queued = append(queued, fn) }

	s := a.qaSession(a.state.ActiveSpace().ID)
	var hist strings.Builder
	for i := range 60 {
		fmt.Fprintf(&hist, "Earlier TOC paragraph %02d.\n\n", i)
	}
	s.turns = []*qaTurn{{question: "Very First Question", answer: hist.String()}}
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Advance(slide)
	qaAdvance(tt, 200*time.Millisecond)

	if err := tt.Click("问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Second Question")
	tt.Key(0, ui.KeyEnter)
	qaAdvance(tt, 200*time.Millisecond)
	turn := s.turns[1]
	for len(queued) > 0 && !strings.HasSuffix(turn.answer, "TOC_B1") {
		queued[0]()
		queued = queued[1:]
	}
	qaAdvance(tt, 80*time.Millisecond)

	tocRect, ok := tt.Find("对话大纲")
	if !ok {
		t.Fatal("conversation TOC did not mount")
	}
	tt.MoveTo(tocRect.Center())
	tt.Frame()
	if err := tt.Click("Very First Question"); err != nil {
		t.Fatalf("clicking TOC entry failed: %v", err)
	}
	qaAdvance(tt, 200*time.Millisecond)
	for _, fn := range queued {
		fn()
	}
	qaSettle(t, tt, turn)
	qaAdvance(tt, 400*time.Millisecond)

	firstVis, _ := s.list.Visible()
	if s.list.AtEnd() || firstVis != 0 || !tt.HasText("Very First Question") || tt.HasText("TOC_B2") {
		t.Fatalf("clicking TOC during animated streaming was pulled back to bottom: firstVis=%d atEnd=%v", firstVis, s.list.AtEnd())
	}
}

func TestQAScrollWheelDistanceAndDirection(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		for _, precise := range []bool{false, true} {
			t.Run(fmt.Sprintf("reduce=%v/precise=%v", reduce, precise), func(t *testing.T) {
				a, tt := qaApp(t, &scripted{})
				s := qaScrollModeFixture(a, tt)
				tt.SetPreferences(ui.Preferences{ReduceMotion: reduce})
				p := qaTextBounds(t, tt, "助手对话").Center()
				for _, d := range []struct {
					x, y float32
					mods ui.Modifiers
				}{{-120, 0, 0}, {0, -120, ui.Shift}, {-120, -4, 0}} {
					tt.Wheel(p, d.x, d.y, precise, d.mods)
					if !s.list.AtEnd() || s.wheel.active {
						t.Fatalf("horizontal gesture %+v interrupted follow", d)
					}
				}
				const label = "Earlier paragraph 102."
				y := func() float32 { return qaTextBounds(t, tt, label).Y }
				start := y()
				tt.Wheel(p, 3, -120, precise, 0)
				// Wheel presents a frame, so part of the glide can already have run.
				travel := y() - start
				if s.wheel.active != (!precise && !reduce) || travel <= 0 || travel > 120.5 ||
					math.Abs(float64(travel-s.wheel.remaining-120)) > 0.5 {
					t.Fatalf("initial upward travel = %.2f, wheel = %+v", travel, s.wheel)
				}
				qaAdvance(tt, 450*time.Millisecond)
				if got := y() - start; s.wheel.active || math.Abs(float64(got-120)) > 0.5 {
					t.Fatalf("settled travel = %.2f, wheel = %+v", got, s.wheel)
				}
				tt.Wheel(p, 0, 240, precise, 0)
				qaAdvance(tt, 450*time.Millisecond)
				if !s.list.AtEnd() || s.wheel.active || math.Abs(float64(y()-start)) > 0.5 {
					t.Fatal("downward scroll did not clamp at the bottom")
				}
			})
		}
	}
}

func TestQAScrollManualSwitchHistory(t *testing.T) {
	const tail = "Stored reply tail."
	var history strings.Builder
	for i := range 60 {
		fmt.Fprintf(&history, "Stored paragraph %02d.\n\n", i)
	}
	a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{
		reply(history.String() + tail),
		reply(strings.Repeat("Another paragraph.\n\n", 30) + "Another tail."),
	}})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.prefs.AssistantScrollMode = prefs.AssistantScrollManual
	id := a.state.ActiveSpace().ID
	a.ask(id, "Stored question")
	stored := a.qaSession(id).id
	a.newQASession(id)
	a.toggleQA()
	settle(tt)
	if !a.switchQASession(id, stored) {
		t.Fatal("could not load stored conversation")
	}
	settle(tt)
	s := a.qaSession(id)
	if s.list == nil || !s.list.AtEnd() || !tt.HasText(tail) {
		t.Fatal("manual mode did not open history at the latest answer")
	}
	hold := qaScrollModeAnchor(t, tt, s)
	a.ask(id, "Next question")
	settle(tt)
	hold("reply after switching history")
	if s.list.AtEnd() || tt.HasText("Another tail.") {
		t.Fatal("history switch armed follow in manual mode")
	}
}

func TestQAScrollWheelInterruptedByCloseOrManual(t *testing.T) {
	for _, closePanel := range []bool{true, false} {
		t.Run(fmt.Sprintf("close=%v", closePanel), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			s := qaScrollModeFixture(a, tt)
			tt.SetPreferences(ui.Preferences{})
			tt.Wheel(qaTextBounds(t, tt, "助手对话").Center(), 0, -120, false, 0)
			if !s.wheel.active {
				t.Fatal("missing pending wheel movement")
			}
			hold := qaScrollModeAnchor(t, tt, s)
			if closePanel {
				a.toggleQA()
			} else {
				a.prefs.AssistantScrollMode = prefs.AssistantScrollManual
				a.modelChanged()
			}
			tt.Frame()
			if s.wheel.active {
				t.Fatal("pending wheel survived interruption")
			}
			qaAdvance(tt, 400*time.Millisecond)
			if closePanel {
				if s.list != nil {
					t.Fatal("closed panel retained the list")
				}
				a.toggleQA()
				tt.Frame()
				qaAdvance(tt, 400*time.Millisecond)
			}
			hold("interrupting wheel movement")
		})
	}
}

func TestQAScrollWheelInterruptedByPreferencesOrSession(t *testing.T) {
	for _, changeSession := range []bool{false, true} {
		t.Run(fmt.Sprintf("changeSession=%v", changeSession), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			s := qaScrollModeFixture(a, tt)
			tt.SetPreferences(ui.Preferences{})
			tt.Wheel(qaTextBounds(t, tt, "助手对话").Center(), 0, -120, false, 0)
			if !s.wheel.active || s.wheel.cancel == nil {
				t.Fatal("missing wheel timer")
			}
			if changeSession {
				a.newQASession(a.state.ActiveSpace().ID)
			} else {
				tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			}
			tt.Frame()
			if s.wheel.active || s.wheel.cancel != nil {
				t.Fatal("pending movement survived the interruption")
			}
			qaAdvance(tt, 400*time.Millisecond)
			if changeSession && s.list != nil {
				t.Fatal("old session retained its list")
			}
		})
	}
}

func TestQAScrollLinkOnlyParagraph(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.prefs.AssistantFontSize = 24
	s := a.qaSession(a.state.ActiveSpace().ID)
	s.turns = []*qaTurn{{question: "Question", answer: "[Read this guide](https://example.com/guide)"}}
	a.toggleQA()
	settle(tt)
	r, ok := tt.Find("Read this guide")
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("link-only answer has no visible text: %v", r)
	}
	tt.ClickAt(ui.Point{X: r.X + 12, Y: r.Center().Y})
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/guide" {
		t.Fatalf("click opened %v", got)
	}
}

func TestQAScrollPressStopsGlideOverSelectableAnswer(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	s := qaScrollModeFixture(a, tt)
	tt.SetPreferences(ui.Preferences{})
	tt.Wheel(qaTextBounds(t, tt, "助手对话").Center(), 0, -120, false, 0)
	if !s.wheel.active {
		t.Fatal("missing pending wheel movement")
	}
	p := qaTextBounds(t, tt, "Earlier paragraph 102.").Center()
	tt.PressButton(p, 0, 1)
	defer tt.ReleaseButton(p, 0)
	if s.wheel.active || s.wheel.cancel != nil {
		t.Fatal("answer selection did not interrupt wheel movement")
	}
	hold := qaScrollModeAnchor(t, tt, s)
	qaAdvance(tt, 400*time.Millisecond)
	hold("holding down the pointer on an answer")
}

func TestQAScrollWheelUpTallRowsAndStreaming(t *testing.T) {
	modes := []prefs.AssistantScrollMode{
		prefs.AssistantScrollManual,
		prefs.AssistantScrollSmart,
		prefs.AssistantScrollAlways,
	}
	for _, mode := range modes {
		for _, kind := range []string{"wrapped_large_font", "tall_code_block", "single_long_paragraph"} {
			t.Run(fmt.Sprintf("%s/%s", mode, kind), func(t *testing.T) {
				a, tt := qaApp(t, &scripted{})
				tt.SetPreferences(ui.Preferences{ReduceMotion: false})
				tt.Resize(1200, 880)
				a.prefs.AssistantScrollMode = mode
				a.prefs.AssistantFontSize = 24
				a.prefs.AssistantWidth = 331

				var body strings.Builder
				switch kind {
				case "wrapped_large_font":
					for i := range 80 {
						fmt.Fprintf(&body, "Paragraph %03d with multi-line wrapping text at large reading font size.\n\n", i)
					}
				case "tall_code_block":
					body.WriteString("Intro.\n\n```go\n")
					for i := range 120 {
						fmt.Fprintf(&body, "fmt.Println(\"tall code line %03d\")\n", i)
					}
					body.WriteString("```\n\nTail.\n")
				case "single_long_paragraph":
					for i := range 260 {
						fmt.Fprintf(&body, "Sentence %03d inside one single tall markdown paragraph. ", i)
					}
				}
				sp := a.state.ActiveSpace()
				s := a.qaSession(sp.ID)
				s.turns = []*qaTurn{{question: "Tall content", answer: body.String()}}
				a.toggleQA()
				qaAdvance(tt, 400*time.Millisecond)

				view := qaTextBounds(t, tt, "助手对话")
				if !s.list.AtEnd() {
					t.Fatalf("expected initial position at end, y=%.1f/%.1f", s.scroll.Y(), s.scroll.MaxY())
				}
				startY := s.scroll.Y()
				p := view.Center()
				tt.Wheel(p, 0, -99, false, 0)
				qaAdvance(tt, 300*time.Millisecond)
				afterOne := s.scroll.Y()
				if s.list.AtEnd() || afterOne >= startY-80 {
					t.Fatalf("first upward wheel notch snapped back: startY=%.1f afterOne=%.1f atEnd=%v", startY, afterOne, s.list.AtEnd())
				}
				for range 5 {
					tt.Wheel(p, 0, -99, false, 0)
					qaAdvance(tt, 30*time.Millisecond)
				}
				qaAdvance(tt, 400*time.Millisecond)
				afterSix := s.scroll.Y()
				if s.list.AtEnd() || afterSix >= afterOne-350 {
					t.Fatalf("subsequent upward wheel notches snapped back: afterOne=%.1f afterSix=%.1f atEnd=%v", afterOne, afterSix, s.list.AtEnd())
				}
			})
		}
	}

	// Also verify upward notched wheel scrolling over tall content while new
	// streamed paragraphs are actively arriving and appending rows.
	for _, mode := range modes {
		t.Run("streaming/"+string(mode), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{})
			tt.SetPreferences(ui.Preferences{ReduceMotion: false})
			tt.Resize(1200, 880)
			a.prefs.AssistantScrollMode = mode
			a.prefs.AssistantFontSize = 24
			a.prefs.AssistantWidth = 331

			var parts qaScrollReply
			for i := range 24 {
				parts = append(parts, fmt.Sprintf("Streamed paragraph %02d with enough text to wrap cleanly in a narrow sidebar.\n\n", i))
			}
			a.qa.provider = func(agent.Settings) agent.Provider { return parts }
			var queued []func()
			a.qa.deliver = func(fn func()) { queued = append(queued, fn) }

			sp := a.state.ActiveSpace()
			s := a.qaSession(sp.ID)
			var hist strings.Builder
			hist.WriteString("```go\n")
			for i := range 70 {
				fmt.Fprintf(&hist, "fmt.Println(\"history line %03d\")\n", i)
			}
			hist.WriteString("```\n\n")
			for i := range 20 {
				fmt.Fprintf(&hist, "History paragraph %02d for large font scroll check.\n\n", i)
			}
			s.turns = []*qaTurn{{question: "Initial", answer: hist.String()}}
			a.toggleQA()
			qaAdvance(tt, 400*time.Millisecond)

			view := qaTextBounds(t, tt, "助手对话")
			a.ask(sp.ID, "Stream follow-up")
			qaAdvance(tt, 100*time.Millisecond)
			if mode == prefs.AssistantScrollManual && !s.list.AtEnd() {
				s.list.ScrollToEnd()
				tt.Frame()
			}
			for range 5 {
				if len(queued) > 0 {
					queued[0]()
					queued = queued[1:]
				}
				qaAdvance(tt, 25*time.Millisecond)
			}
			startY := s.scroll.Y()
			p := view.Center()
			for range 8 {
				tt.Wheel(p, 0, -99, false, 0)
				if len(queued) > 0 {
					queued[0]()
					queued = queued[1:]
				}
				qaAdvance(tt, 30*time.Millisecond)
			}
			for len(queued) > 0 {
				queued[0]()
				queued = queued[1:]
				qaAdvance(tt, 20*time.Millisecond)
			}
			qaAdvance(tt, 500*time.Millisecond)
			if s.list.AtEnd() || s.scroll.Y() >= startY-250 {
				t.Fatalf("upward wheel during streaming failed: startY=%.1f endY=%.1f/%.1f atEnd=%v", startY, s.scroll.Y(), s.scroll.MaxY(), s.list.AtEnd())
			}
		})
	}
}

func TestQAMultilineSendRespectsReadingPosition(t *testing.T) {
	for _, mode := range []prefs.AssistantScrollMode{prefs.AssistantScrollSmart, prefs.AssistantScrollManual, prefs.AssistantScrollAlways} {
		t.Run(string(mode), func(t *testing.T) {
			a, tt := qaApp(t, &scripted{steps: []func(agent.Request) agent.Message{reply(strings.Repeat("Reply.\n\n", 12))}})
			a.prefs.AssistantScrollMode = mode
			a.prefs.AI.SendShortcut = prefs.AISendCmdEnter
			s := qaScrollModeFixture(a, tt)
			view := qaTextBounds(t, tt, "助手对话")
			tt.Scroll(view.Center(), 0, -635)
			if s.list.AtEnd() {
				t.Fatal("expected to be reading earlier replies")
			}
			hold := qaScrollModeAnchor(t, tt, s)
			if err := tt.Click("问题"); err != nil {
				t.Fatal(err)
			}
			// Growing and then clearing the composer changes the conversation height twice.
			draft := strings.Repeat("第一行。\n", 6) + "末行。"
			tt.Type(draft)
			tt.Frame()
			hold("growing the composer")
			tt.Key(ui.Cmd, ui.KeyEnter)
			settleQAReveal(t, tt, s)
			settle(tt)
			if len(s.turns) != 2 || s.turns[1].question != draft {
				t.Fatal("incomplete multiline question")
			}
			if mode == prefs.AssistantScrollAlways {
				if !s.list.AtEnd() {
					t.Error("new reply did not come into view")
				}
			} else {
				hold("sending a multiline question")
			}
		})
	}
}
