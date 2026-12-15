package editor

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSuspendReleasesLayoutsAndRestoresEditingState(t *testing.T) {
	e := New("# Title\n\n" + strings.Repeat("A **paragraph** of text.\n\n", virtualizeLeafThreshold+1))
	shown := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(shown.Get, func() {
			View(e, Options{Width: 800, Theme: ui.Current().Theme()})
		})
	}, 800, 600)
	tt.Frame()
	focus(e, tt)
	original := e.Text()
	e.SetSelection(256, 256)
	tt.Type("新")
	tt.Frame()
	e.SetScrollYImmediate(320)
	tt.Frame()
	edited, caret, y := e.Text(), e.Caret, e.Scroll.Y()
	if edited == original || y == 0 || len(e.cache) == 0 {
		t.Fatal("expected an edited, scrolled page with shaped text")
	}
	e.Suspend()
	if len(e.cache) == 0 {
		t.Fatal("suspended a mounted editor")
	}
	shown.Set(false)
	tt.Frame()
	e.Suspend()
	if len(e.cache) != 0 || e.ready {
		t.Fatal("background editor retained cached text")
	}
	for _, r := range e.rows {
		if r.layout != nil {
			t.Fatal("row retained a text layout")
		}
	}
	shown.Set(true)
	tt.Frame()
	if len(e.cache) == 0 || e.Text() != edited || e.Caret != caret || e.Scroll.Y() != y {
		t.Fatalf("remount lost editing state: cache=%d caret=%d/%d scroll=%v/%v", len(e.cache), e.Caret, caret, e.Scroll.Y(), y)
	}
	focus(e, tt)
	tt.Key(ui.Cmd, ui.KeyZ)
	if e.Text() != original {
		t.Fatal("lost undo history while suspended")
	}
}
