package app

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/editor"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestQACodeCardHeaderSyntaxFoldAndCopy(t *testing.T) {
	code := "package main\n\nfunc greet(name string) string {\n\treturn \"Hello, \" + name\n}"
	model := &scripted{steps: []func(agent.Request) agent.Message{
		reply("示例代码如下：\n\n```golang\n" + code + "\n```"),
	}}
	a, tt := qaApp(t, model)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.toggleQA()
	tt.Frame()
	tt.Type("展示一段 Go 代码")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	// Canonical language label ("golang" -> "Go") and unfolded code body.
	if !tt.HasText("Go") || !tt.HasText("复制") {
		t.Fatalf("expected ray.so header language label 'Go' and '复制' pill, got texts: %q", tt.Texts())
	}
	if !tt.HasText("package") || !tt.HasText("\"Hello, \"") {
		t.Fatalf("expected highlighted Go code spans in Q&A card, got texts: %q", tt.Texts())
	}

	// Verify syntax spans produced for the Q&A palette have multiple distinct token colors.
	pg := qaCodePage(ui.LightTheme())
	spans := editor.CodeSpansFor("golang", code, pg)
	colors := map[s.Color]bool{}
	var joined strings.Builder
	for _, sp := range spans {
		colors[s.Resolve(sp.Style).TextColor()] = true
		joined.WriteString(sp.Text)
	}
	if joined.String() != code || len(colors) < 4 {
		t.Fatalf("expected >=4 syntax token colors and exact text parity, got %d colors", len(colors))
	}

	// Fold the Q&A code card via the header fold button.
	if err := tt.Click("折叠代码"); err != nil {
		t.Fatalf("click fold button: %v", err)
	}
	tt.Frame()
	if !tt.HasText("5 行") || !tt.HasText("package main") {
		t.Fatalf("expected folded '5 行' badge and single-line preview 'package main', got: %q", tt.Texts())
	}
	if tt.HasText("\"Hello, \"") {
		t.Fatalf("expected body lines hidden while folded, got: %q", tt.Texts())
	}

	// Clicking the folded preview row unfolds the code card back.
	if err := tt.Click("package main"); err != nil {
		t.Fatalf("click folded preview row: %v", err)
	}
	tt.Frame()
	if !tt.HasText("\"Hello, \"") || tt.HasText("5 行") {
		t.Fatalf("expected code card unfolded after clicking preview, got: %q", tt.Texts())
	}

	// Copy button writes full code to clipboard and transitions to "已复制", then resets after 1.5s.
	if err := tt.Click("复制"); err != nil {
		t.Fatalf("click copy button: %v", err)
	}
	tt.Frame()
	if tt.Clipboard() != code {
		t.Fatalf("clipboard = %q, want %q", tt.Clipboard(), code)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("expected '已复制' feedback state after copying, got: %q", tt.Texts())
	}
	tt.Advance(1600 * time.Millisecond)
	tt.Frame()
	if tt.HasText("已复制") || !tt.HasText("复制") {
		t.Fatalf("expected copy button to return to '复制' after 1.5s, got: %q", tt.Texts())
	}
}

func TestQACodeCardEmptyAndPlainLanguageFallback(t *testing.T) {
	blk := &qaBlock{
		kind:     qaCodeBlock,
		language: "",
		text:     "   \n\t  ",
		fade:     &qaFade{},
	}
	dark := true
	tt := ui.NewTester(func() {
		c := ui.Current()
		base := ui.LightTheme()
		if dark {
			base = ui.DarkTheme()
		}
		c.SetTheme(base)
		ui.Column().Style(s.Width(340), s.Padding(12)).Children(func() {
			qaMarkdownCode(blk, qaReadingStyle{scale: 1})
		})
	}, 380, 240)
	tt.Frame()

	if !tt.HasText("Plain Text") {
		t.Fatalf("expected 'Plain Text' fallback label for empty language, got: %q", tt.Texts())
	}
	if err := tt.Click("折叠代码"); err != nil {
		t.Fatalf("fold empty code card: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2 行") || !tt.HasText("空代码块") {
		t.Fatalf("expected '2 行' badge and '空代码块' placeholder when folded empty, got: %q", tt.Texts())
	}
	// Clicking the "2 行" badge also unfolds.
	if err := tt.Click("2 行"); err != nil {
		t.Fatalf("click line count badge: %v", err)
	}
	tt.Frame()
	if tt.HasText("空代码块") {
		t.Fatalf("expected unfolded state after clicking line count badge, got: %q", tt.Texts())
	}

	// Switch to light theme and verify clean re-render.
	dark = false
	tt.Frame()
	if !tt.HasText("Plain Text") {
		t.Fatalf("expected clean render in light theme, got: %q", tt.Texts())
	}
}

// A visual wrap must not insert a glyph that looks like part of the source.
func TestQACodeSoftWrapDoesNotRenderHyphen(t *testing.T) {
	const word = "HelloWorld"
	const source = word + word
	width := ui.ShapeText(word, s.Of(s.Font("monospace"), s.FontSize(25)), 0).Width
	render := func(text string) *ui.Tester {
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Width(width + 29)).Children(func() {
				qaCodeText([]ui.Span{{Text: text}}, qaReadingStyle{scale: 2})
			})
		}, 320, 160)
		t.Cleanup(tt.Close)
		tt.Frame()
		return tt
	}
	wrapped := render(source)
	manual := render(word + "\n" + word)
	if !bytes.Equal(wrapped.Image().Pix, manual.Image().Pix) {
		t.Fatal("soft-wrapped code should paint the bare graphemes, without an extra hyphen")
	}

	// Keep the selectable text exact too, not just the card's Copy button.
	r := qaTextBounds(t, wrapped, source)
	wrapped.ClickAt(ui.Point{X: r.X + 18, Y: r.Y + 25})
	wrapped.Key(ui.Cmd, ui.KeyA)
	wrapped.Key(ui.Cmd, ui.KeyC)
	if got := wrapped.Clipboard(); got != source {
		t.Fatalf("selected code copied as %q, want %q", got, source)
	}
}
