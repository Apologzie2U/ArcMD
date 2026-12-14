package textlayout

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEditorOffsets(t *testing.T) {
	l := ShapeText("😀e\u0301中\nB", style.FontSize(18), 0)
	lines := l.Lines()
	if len(lines) != 2 || lines[0].Start != 0 || lines[0].End != 5 || lines[1].Start != 6 || lines[1].End != 7 {
		t.Fatalf("UTF-16 lines: %+v", lines)
	}
	for _, pair := range [][2]int{{0, 2}, {2, 4}, {4, 5}, {5, 6}, {6, 7}} {
		a, b := pair[0], pair[1]
		if l.NextBoundary(a) != b || l.PreviousBoundary(b) != a {
			t.Fatalf("grapheme across %d..%d", a, b)
		}
	}
	if l.Caret(1) != l.Caret(0) || l.Caret(3) != l.Caret(2) {
		t.Fatal("caret split a surrogate pair or combining sequence")
	}
	if got := l.PreviousBoundary(1); got != 0 {
		t.Fatalf("PreviousBoundary(1) from inside surrogate pair = %d; want 0", got)
	}
	if got := l.PreviousBoundary(3); got != 2 {
		t.Fatalf("PreviousBoundary(3) from inside combining sequence = %d; want 2", got)
	}
	rects := l.SelectionRects(ui.TextInputRange{Start: 4, End: 2})
	if len(rects) != 1 || rects[0].W <= 0 || rects[0].H <= 0 {
		t.Fatalf("reversed selection: %+v", rects)
	}
	caret := l.Caret(4)
	if got := l.IndexAt(ui.Point{X: caret.X, Y: caret.Y + caret.H/2}); got != 4 {
		t.Fatalf("hit-test got %d, want 4", got)
	}
}

func TestInlineObjectAfterEmoji(t *testing.T) {
	l := ShapeRichText([]ui.Span{{Text: "😀"}, {Text: "\uFFFC", ObjectWidth: 24, ObjectHeight: 14, ObjectDescent: 3, Style: style.BaselineShift(2)}}, style.FontSize(16), 0)
	objects := l.Objects()
	if len(objects) != 1 {
		t.Fatalf("objects: %+v", objects)
	}
	o := objects[0]
	if o.Index != 2 || o.Rect.W != 24 || o.Rect.H != 17 || o.Rect.Y != l.Lines()[0].Baseline-16 {
		t.Fatalf("inline object: %+v", o)
	}
}

func TestSplitDrawMatchesDraw(t *testing.T) {
	spans := []ui.Span{
		{Text: "Intro "},
		{Text: "plss-nlp-draft", Style: style.Of(
			style.Font("monospace"),
			style.FontSize(14),
			style.Background(style.Hex("#F2F3F5")),
			style.Radius(4),
			style.TextColor(style.Hex("#2B2F36")),
		)},
		{Text: " "},
		{Text: "highlighted", Style: style.Of(
			style.Background(style.Hex("#FFE928")),
			style.Radius(2),
		)},
		{Text: " "},
		{Text: "#tag", Style: style.Of(
			style.FontSize(13.5),
			style.TextColor(style.Hex("#245BDB")),
			style.Background(style.Hex("#E1EAFF")),
			style.Radius(5),
			style.PaddingLeft(5),
			style.PaddingRight(5),
			style.PaddingTop(1.5),
			style.PaddingBottom(1.5),
		)},
		{Text: " "},
		{Text: "plain-bg", Style: style.Of(
			style.Background(style.Hex("#D9F5D6")),
			style.TextBackground(style.Hex("#FEEAD2")),
		)},
		{Text: " "},
		{Text: "shifted", Style: style.Of(
			style.FontSize(12),
			style.BaselineShift(4),
			style.Background(style.Hex("#ECE2FE")),
			style.Radius(3),
			style.Opacity(0.8),
		)},
		{Text: " trailing text that wraps onto a second line with "},
		{Text: "wrapped_inline_code_span", Style: style.Of(
			style.Font("monospace"),
			style.FontSize(14),
			style.Background(style.Hex("#F2F3F5")),
			style.Radius(4),
			style.TextColor(style.Hex("#2B2F36")),
		)},
	}
	font := style.Of(style.Font("system-ui"), style.FontSize(16), style.LineHeight(1.6))
	layoutA := ShapeRichText(spans, font, 260)
	layoutB := ShapeRichText(spans, font, 260)
	ink := style.Hex("#1F2329")
	paper := style.RGB(255, 255, 255)

	render := func(fn func(p *ui.Painter, r ui.Rect)) []byte {
		tt := ui.NewTester(func() {
			ui.Box().Style(style.Width(320), style.Height(160), style.Background(paper)).Draw(fn)
		}, 320, 160)
		tt.Frame()
		return bytes.Clone(tt.Image().Pix)
	}

	combined := render(func(p *ui.Painter, r ui.Rect) {
		layoutA.Draw(p, r.X+16, r.Y+16, ink)
	})
	split := render(func(p *ui.Painter, r ui.Rect) {
		layoutB.DrawBackgrounds(p, r.X+16, r.Y+16)
		layoutB.DrawForeground(p, r.X+16, r.Y+16, ink)
	})

	if !bytes.Equal(combined, split) {
		t.Fatal("DrawBackgrounds + DrawForeground pixels differ from Draw")
	}
}

func TestSplitDrawAllowsSelectionBetweenBackgroundAndGlyphs(t *testing.T) {
	pill := style.Hex("#F2F3F5")
	sel := style.Hex("#1456F02E")
	spans := []ui.Span{
		{Text: "   ", Style: style.Of(
			style.Font("monospace"),
			style.FontSize(16),
			style.Background(pill),
			style.Radius(4),
			style.TextColor(style.Hex("#2B2F36")),
		)},
	}
	layout := ShapeRichText(spans, style.Of(style.Font("system-ui"), style.FontSize(16)), 0)
	rects := layout.SelectionRects(ui.TextInputRange{Start: 0, End: 3})
	if len(rects) != 1 {
		t.Fatalf("expected 1 selection rect, got %d", len(rects))
	}

	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(120), style.Height(60), style.Background(style.RGB(255, 255, 255))).Draw(func(p *ui.Painter, r ui.Rect) {
			ox, oy := r.X+20, r.Y+16
			layout.DrawBackgrounds(p, ox, oy)
			sr := rects[0]
			sr.X += ox
			sr.Y += oy
			p.Fill(sr, sel, 3.5)
			layout.DrawForeground(p, ox, oy, style.Hex("#1F2329"))
		})
	}, 120, 60)
	tt.Frame()

	img := tt.Image()
	cx := int(20 + rects[0].X + rects[0].W/2)
	cy := int(16 + rects[0].Y + rects[0].H/2)
	got := img.RGBAAt(cx, cy)
	if got.R == pill.R && got.G == pill.G && got.B == pill.B {
		t.Fatalf("selection was occluded by opaque span background: got %+v", got)
	}
	if got.B <= got.R+20 {
		t.Fatalf("expected blue-tinted selection over inline background, got %+v", got)
	}
}

func TestHighlightRectsBridgesPaddedSpans(t *testing.T) {
	const padX = float32(5.5)
	tagStyle := style.Of(
		style.FontSize(14),
		style.Background(style.Hex("#E1EAFF")),
		style.Radius(5),
		style.PaddingLeft(padX),
		style.PaddingRight(padX),
		style.PaddingTop(1.5),
		style.PaddingBottom(1.5),
	)
	spans := []ui.Span{
		{Text: "Tags: "},
		{Text: "#work", Style: tagStyle},
		{Text: " "},
		{Text: "#backend", Style: tagStyle},
		{Text: " done"},
	}
	l := ShapeRichText(spans, style.Of(style.Font("system-ui"), style.FontSize(16)), 0)
	fullLen := len("Tags: #work #backend done")

	// Confirm raw SelectionRects splits across padded spans, while HighlightRects
	// bridges the reserved padding into one continuous line rect.
	if raw := l.SelectionRects(ui.TextInputRange{Start: 0, End: fullLen}); len(raw) <= 1 {
		t.Fatalf("expected raw SelectionRects to split at padded spans, got %d rect(s)", len(raw))
	}
	full := l.HighlightRects(ui.TextInputRange{Start: 0, End: fullLen})
	if len(full) != 1 {
		t.Fatalf("expected 1 continuous HighlightRect across padded spans, got %d: %+v", len(full), full)
	}

	// Standalone padded span selection covers both left and right padding.
	tagStart := len("Tags: ")
	tagEnd := tagStart + len("#work")
	rawTag := l.SelectionRects(ui.TextInputRange{Start: tagStart, End: tagEnd})
	hiTag := l.HighlightRects(ui.TextInputRange{Start: tagStart, End: tagEnd})
	if len(rawTag) != 1 || len(hiTag) != 1 {
		t.Fatalf("standalone tag rects: raw=%+v hi=%+v", rawTag, hiTag)
	}
	if diffL := (rawTag[0].X - hiTag[0].X) - padX; diffL < -0.5 || diffL > 0.5 {
		t.Fatalf("standalone tag left expansion = %v, want %v", rawTag[0].X-hiTag[0].X, padX)
	}
	if diffW := (hiTag[0].W - rawTag[0].W) - 2*padX; diffW < -0.5 || diffW > 0.5 {
		t.Fatalf("standalone tag width expansion = %v, want %v", hiTag[0].W-rawTag[0].W, 2*padX)
	}

	// Crossing into a padded span from the left bridges left padding without
	// extending right padding past the selection end.
	crossIn := l.HighlightRects(ui.TextInputRange{Start: 0, End: tagStart + 3})
	rawCrossIn := l.SelectionRects(ui.TextInputRange{Start: 0, End: tagStart + 3})
	if len(crossIn) != 1 {
		t.Fatalf("cross-in HighlightRects = %+v, want 1 continuous rect", crossIn)
	}
	rawRight := rawCrossIn[len(rawCrossIn)-1].X + rawCrossIn[len(rawCrossIn)-1].W
	if diffR := (crossIn[0].X + crossIn[0].W) - rawRight; diffR < -0.5 || diffR > 0.5 {
		t.Fatalf("cross-in right edge shifted by %v, want 0", diffR)
	}

	// Stopping before a padded span or selecting strictly inside it adds no padding.
	before := l.HighlightRects(ui.TextInputRange{Start: 0, End: tagStart})
	rawBefore := l.SelectionRects(ui.TextInputRange{Start: 0, End: tagStart})
	if len(before) != len(rawBefore) || before[0] != rawBefore[0] {
		t.Fatalf("before-tag HighlightRects = %+v, want raw %+v", before, rawBefore)
	}
	inner := l.HighlightRects(ui.TextInputRange{Start: tagStart + 1, End: tagEnd})
	rawInner := l.SelectionRects(ui.TextInputRange{Start: tagStart + 1, End: tagEnd})
	if len(inner) != len(rawInner) || inner[0] != rawInner[0] {
		t.Fatalf("inner-tag HighlightRects = %+v, want raw %+v", inner, rawInner)
	}

	// Out-of-order disjoint ranges on the same line must remain separate rects.
	disjoint := l.HighlightRects(
		ui.TextInputRange{Start: fullLen - 4, End: fullLen},
		ui.TextInputRange{Start: 0, End: 4},
	)
	if len(disjoint) != 2 {
		t.Fatalf("disjoint out-of-order HighlightRects = %+v, want 2 separate rects", disjoint)
	}
}
