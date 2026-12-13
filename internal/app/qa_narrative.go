package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// qaNarrativeRow renders pre-tool text archived on StepDone in a quiet
// secondary style so intermediate explanations stay visible in timeline order.
func (a *App) qaNarrativeRow(turn *qaTurn, index int) {
	if turn == nil || index < 0 || index >= len(turn.narratives) {
		return
	}
	text := strings.TrimSpace(turn.narratives[index].text)
	if text == "" {
		return
	}

	ui.Row().Key("narrative").Style(s.Gap(8), s.Padding(1, 2, 1, 2), s.Align(s.Stretch)).Children(func() {
		ui.Box().Key("rail").Style(s.Width(2), s.Radius(1), s.Margin(3, 0, 3, 0), s.Background(s.Palette.Border.Alpha(0.65)), s.NoShrink(true))
		ui.Text(text).Key("text").Style(s.FontSize(13*a.qaReadingStyle().scale), s.LineHeight(1.6), s.TextColor(s.Palette.TextMuted), s.Shrink(1), s.MinWidth(0)).Selectable()
	})
}
