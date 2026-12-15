package editor

import (
	"testing"
	"time"
)

func TestIdleCaretStopsRepaintingAndResumesAfterTextInput(t *testing.T) {
	e, tt := newTester("文档")
	focus(e, tt)
	checkIdle := func() {
		t.Helper()
		tt.Advance(caretIdleSteadyDelay + time.Second)
		before := tt.Stats().Frames
		tt.Advance(3 * time.Second)
		if !e.Focused() || tt.Stats().Frames != before || tt.FrameRequested() {
			t.Fatal("a focused idle caret should be steady without repainting")
		}
	}
	checkBlink := func() {
		t.Helper()
		tt.Advance(300 * time.Millisecond)
		before := tt.Stats().Frames
		tt.Advance(700 * time.Millisecond)
		if tt.Stats().Frames == before {
			t.Fatal("caret blink did not resume after input")
		}
	}
	checkBlink()
	// Still blinking during a normal thinking pause (5s < caretIdleSteadyDelay).
	tt.Advance(5 * time.Second)
	checkBlink()
	checkIdle()
	tt.Compose("中文", 2)
	checkBlink()
	// Still blinking during a normal thinking pause (5s < caretIdleSteadyDelay).
	tt.Advance(5 * time.Second)
	checkBlink()
	checkIdle()
	tt.Type("中文")
	checkBlink()
	// Still blinking during a normal thinking pause (5s < caretIdleSteadyDelay).
	tt.Advance(5 * time.Second)
	checkBlink()
	checkIdle()
	tt.SetWindowActive(false)
	tt.SetWindowActive(true)
	checkBlink()
}
