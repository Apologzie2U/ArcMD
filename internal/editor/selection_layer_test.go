package editor

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/document"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func selectionTestPageAndTheme(dark bool) (Page, *ui.Theme) {
	if dark {
		th := ui.DarkTheme()
		th.Background = s.Hex("#1F2023")
		th.Text = s.Hex("#E3E4E7")
		th.Accent = s.Hex("#4C88FF")
		th.Selection = s.Hex("#4C88FF4D")
		pg := Page{
			InlineFill:  s.Hex("#303136"),
			InlineText:  s.Hex("#D5D7DB"),
			FindMatch:   s.Hex("#FFE92859"),
			FindCurrent: s.Hex("#C9761E"),
			Highlights: map[string]s.Color{
				"yellow": s.Hex("#FFE928"),
			},
		}
		for i := range pg.Tags {
			pg.Tags[i] = TagBadge{Fill: s.Hex("#2B3447"), HoverFill: s.Hex("#33415C"), Text: s.Hex("#79ACFF"), Dot: s.Hex("#79ACFF")}
		}
		return pg, th
	}
	th := ui.LightTheme()
	th.Background = s.Hex("#FFFFFF")
	th.Text = s.Hex("#1F2329")
	th.Accent = s.Hex("#336DF4")
	th.Selection = s.Hex("#1456F02E")
	pg := Page{
		InlineFill:  s.Hex("#F2F3F5"),
		InlineText:  s.Hex("#2B2F36"),
		FindMatch:   s.Hex("#FFF67ACC"),
		FindCurrent: s.Hex("#FFA53D"),
		Highlights: map[string]s.Color{
			"yellow": s.Hex("#FFE928"),
		},
	}
	for i := range pg.Tags {
		pg.Tags[i] = TagBadge{Fill: s.Hex("#E1EAFF"), HoverFill: s.Hex("#D2E0FF"), Text: s.Hex("#245BDB"), Dot: s.Hex("#245BDB")}
	}
	return pg, th
}

func newStyledEditorTester(doc *document.Document, dark bool) (*Editor, *ui.Tester, Page, *ui.Theme) {
	pg, th := selectionTestPageAndTheme(dark)
	e := FromDocument(doc)
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(th.Background)).Children(func() {
			View(e, Options{Width: w, Theme: th, Page: pg})
		})
	}, 900, 360)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	return e, tt, pg, th
}

func rowSubstrRect(t *testing.T, e *Editor, tt *ui.Tester, rowIdx int, substr string) ui.Rect {
	t.Helper()
	bounds, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing writing surface")
	}
	r := e.rows[rowIdx]
	text := r.leaf.Block.Text()
	byteOff := strings.Index(text, substr)
	if byteOff < 0 {
		t.Fatalf("row %d text %q does not contain %q", rowIdx, text, substr)
	}
	start := document.Len(text[:byteOff])
	end := start + document.Len(substr)
	rects := r.layout.SelectionRects(ui.TextInputRange{Start: start, End: end})
	if len(rects) == 0 {
		t.Fatalf("no layout rects for %q in row %d", substr, rowIdx)
	}
	rc := rects[0]
	rc.X += bounds.X + r.x
	rc.Y += bounds.Y + r.y
	return rc
}

func closeColor(a color.RGBA, b s.Color, tol int) bool {
	diff := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return diff(a.R, b.R) <= tol && diff(a.G, b.G) <= tol && diff(a.B, b.B) <= tol
}

// blendOver composites translucent src over opaque dst, matching MyGo's sRGB
// alpha blending.
func blendOver(dst, src s.Color) s.Color {
	a := float32(src.A) / 255
	mix := func(d, f uint8) uint8 {
		return uint8(float32(f)*a + float32(d)*(1-a) + 0.5)
	}
	return s.RGB(mix(dst.R, src.R), mix(dst.G, src.G), mix(dst.B, src.B))
}

func countMatchingPixels(img *image.RGBA, rc ui.Rect, target s.Color, tol int) int {
	x0 := max(img.Bounds().Min.X, int(rc.X)+2)
	x1 := min(img.Bounds().Max.X, int(rc.X+rc.W)-2)
	y0 := max(img.Bounds().Min.Y, int(rc.Y)+2)
	y1 := min(img.Bounds().Max.Y, int(rc.Y+rc.H)-2)
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if closeColor(img.RGBAAt(x, y), target, tol) {
				n++
			}
		}
	}
	return n
}

func TestInlineSelectionLayersOverInlineCodeHighlightTagAndAnnotation(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := New("5. `plss-nlp-draft` (大模型接入服务)\n\n- 端口 `8870` 与标签 #work 还有高亮和荧光笔").Doc
			// Add an opaque yellow text highlight and a fluorescent highlighter annotation
			// on the bullet item so all inline background layers are verified together.
			bullet := doc.Blocks[1]
			bullet.Runs = []document.Run{
				{Text: "端口 "},
				{Text: "8870", Style: document.Style{Code: true}},
				{Text: " 标签 #work 高亮 "},
				{Text: "   marked   ", Style: document.Style{Highlight: "yellow"}},
				{Text: " 批注 "},
				{Text: "   noted   ", Style: document.Style{Annotation: "highlight", AnnotationColor: "yellow"}},
			}

			e, tt, pg, th := newStyledEditorTester(doc, tc.dark)
			focus(e, tt)
			before := image.NewRGBA(tt.Image().Bounds())
			copy(before.Pix, tt.Image().Pix)

			e.SetSelection(0, e.Len())
			tt.Frame()
			after := tt.Image()

			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err == nil {
					if f, err := os.Create(filepath.Join(dir, "inline-selection-"+tc.name+".png")); err == nil {
						_ = png.Encode(f, after)
						_ = f.Close()
					}
				}
			}

			checks := []struct {
				label  string
				rowIdx int
				substr string
				baseBg s.Color
			}{
				{"inline code heading", 0, "plss-nlp-draft", pg.InlineFill},
				{"inline code bullet", 1, "8870", pg.InlineFill},
				{"inline tag badge", 1, "#work", pg.Tags[0].Fill},
				{"opaque highlight", 1, "   marked   ", pg.Highlights["yellow"]},
			}
			for _, ck := range checks {
				rc := rowSubstrRect(t, e, tt, ck.rowIdx, ck.substr)
				wantSel := blendOver(ck.baseBg, th.Selection)
				beforeRaw := countMatchingPixels(before, rc, ck.baseBg, 4)
				if beforeRaw == 0 {
					t.Fatalf("%s: expected raw background %+v before selection in rect %+v", ck.label, ck.baseBg, rc)
				}
				afterRaw := countMatchingPixels(after, rc, ck.baseBg, 4)
				afterSel := countMatchingPixels(after, rc, wantSel, 5)
				if afterSel == 0 {
					t.Fatalf("%s: expected selection-blended pixels %+v after selecting, got 0 (raw=%d)", ck.label, wantSel, afterRaw)
				}
				if afterRaw > beforeRaw/10 {
					t.Fatalf("%s: opaque background occluded selection (before raw=%d, after raw=%d, after blended=%d)", ck.label, beforeRaw, afterRaw, afterSel)
				}
			}

			// Verify fluorescent highlighter annotation sits below selection too:
			// pixels inside "   noted   " should change toward blue when selected.
			notedRect := rowSubstrRect(t, e, tt, 1, "   noted   ")
			changed := 0
			x0, x1 := int(notedRect.X)+4, int(notedRect.X+notedRect.W)-4
			y0, y1 := int(notedRect.Y)+4, int(notedRect.Y+notedRect.H)-4
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					bPix := before.RGBAAt(x, y)
					aPix := after.RGBAAt(x, y)
					if aPix != bPix && aPix.B > bPix.B {
						changed++
					}
				}
			}
			if changed == 0 {
				t.Fatalf("fluorescent highlight annotation in %+v was not tinted by selection", notedRect)
			}
		})
	}
}

func TestBlockSelectionLayersOverInlineCode(t *testing.T) {
	doc := New("Service `plss-nlp-draft` online").Doc
	e, tt, pg, th := newStyledEditorTester(doc, false)
	focus(e, tt)

	e.SelectBlocks(doc.Blocks[0].ID, doc.Blocks[0].ID)
	tt.Frame()

	rc := rowSubstrRect(t, e, tt, 0, "plss-nlp-draft")
	wantSel := blendOver(pg.InlineFill, th.Selection)
	if n := countMatchingPixels(tt.Image(), rc, wantSel, 5); n == 0 {
		t.Fatalf("block selection did not tint inline code pill: expected blended pixels %+v in %+v", wantSel, rc)
	}
}

func TestFindMatchLayersOverInlineCode(t *testing.T) {
	doc := New("Listen on `8870` now").Doc
	e, tt, pg, _ := newStyledEditorTester(doc, false)
	focus(e, tt)

	e.FindText("8870")
	tt.Frame()

	rc := rowSubstrRect(t, e, tt, 0, "8870")
	if n := countMatchingPixels(tt.Image(), rc, pg.FindCurrent, 6); n == 0 {
		t.Fatalf("find current match %+v was occluded by inline code pill in %+v", pg.FindCurrent, rc)
	}
}

func TestOpenRevealOrderPreservedAcrossUnderAndOverAnnotations(t *testing.T) {
	doc := New("one two three").Doc
	doc.Blocks[0].Runs = []document.Run{
		{Text: "one", Style: document.Style{Annotation: "circle"}},
		{Text: " "},
		{Text: "two", Style: document.Style{Annotation: "highlight"}},
		{Text: " "},
		{Text: "three", Style: document.Style{Annotation: "wavy"}},
	}
	e := FromDocument(doc)
	tt := ui.NewTester(func() {
		c := ui.Current()
		View(e, Options{Width: 800, Theme: c.Theme(), DrawAnnotations: true})
	}, 800, 400)
	tt.Frame()
	tt.Frame()

	if len(e.openReveal.order) != 3 {
		t.Fatalf("openReveal.order = %v, want 3 entries", e.openReveal.order)
	}
	if e.openReveal.order[0] != 0 || e.openReveal.order[4] != 1 || e.openReveal.order[8] != 2 {
		t.Fatalf("openReveal.order = %v, want page order 0->0, 4->1, 8->2", e.openReveal.order)
	}
}

func TestTagBadgeSelectionHasNoUnpaintedEdgeSlits(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := New("- 标签徽标：#work #backend #issue325 选中时应完整受蓝色选区覆盖。\n\n| 标签 |\n| --- |\n| #backend |\n").Doc
			e, tt, pg, th := newStyledEditorTester(doc, tc.dark)
			focus(e, tt)

			e.SetSelection(0, e.Len())
			tt.Frame()
			img := tt.Image()

			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err == nil {
					if f, err := os.Create(filepath.Join(dir, "tags-selection-"+tc.name+".png")); err == nil {
						_ = png.Encode(f, img)
						_ = f.Close()
					}
				}
			}

			wantTagSel := blendOver(pg.Tags[0].Fill, th.Selection)
			wantPaperSel := blendOver(th.Background, th.Selection)

			checkTagEdges := func(label string, rowIdx int, substr string) {
				t.Helper()
				rc := rowSubstrRect(t, e, tt, rowIdx, substr)
				midY := int(rc.Y + rc.H/2)
				// Sample inside the left and right inlineTagPadX (5.5px) pill padding zones,
				// where SelectionVisual previously left 2-3px unpainted slits.
				leftX := int(rc.X - inlineTagPadX/2)
				rightX := int(rc.X + rc.W + inlineTagPadX/2)
				for _, pt := range []struct {
					side string
					x    int
				}{{"left", leftX}, {"right", rightX}} {
					got := img.RGBAAt(pt.x, midY)
					if !closeColor(got, wantTagSel, 6) {
						t.Fatalf("%s (%s edge at %d,%d): got %+v, want blended tag selection %+v (raw tag fill %+v)",
							label, pt.side, pt.x, midY, got, wantTagSel, pg.Tags[0].Fill)
					}
				}
			}

			for _, tag := range []string{"#work", "#backend", "#issue325"} {
				checkTagEdges("bullet "+tag, 0, tag)
			}

			// Verify the gap between #work and #backend is also continuously selected.
			rWork := rowSubstrRect(t, e, tt, 0, "#work")
			rBack := rowSubstrRect(t, e, tt, 0, "#backend")
			midGapX := int((rWork.X + rWork.W + rBack.X) / 2)
			midY := int(rWork.Y + rWork.H/2)
			if got := img.RGBAAt(midGapX, midY); !closeColor(got, wantPaperSel, 6) {
				t.Fatalf("gap between #work and #backend at (%d,%d): got %+v, want continuous paper selection %+v",
					midGapX, midY, got, wantPaperSel)
			}

			// Verify standalone #backend inside a table cell has no uncovered edge lips.
			tableTagRow := -1
			for i, r := range e.rows {
				if r.leaf.Block != nil && r.leaf.Block.Kind == "cell" && r.leaf.Block.Text() == "#backend" {
					tableTagRow = i
					break
				}
			}
			if tableTagRow < 0 {
				t.Fatal("missing table cell containing #backend")
			}
			checkTagEdges("table #backend", tableTagRow, "#backend")
		})
	}
}

func TestTableCellRangeSelectionDoesNotHighlightUnselectedCells(t *testing.T) {
	md := "| H0 | H1 |\n| --- | --- |\n| L1 | R1 |\n| L   2 | R   2 |\n"
	pg, th := selectionTestPageAndTheme(false)
	pg.CellSelected = s.Hex("#336DF41F")
	e := FromDocument(New(md).Doc)
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(th.Background)).Children(func() {
			View(e, Options{Width: w, Theme: th, Page: pg})
		})
	}, 900, 360)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	focus(e, tt)

	rowByText := func(text string) int {
		for i, r := range e.rows {
			if r.leaf.Block != nil && r.leaf.Block.Kind == "cell" && r.leaf.Block.Text() == text {
				return i
			}
		}
		t.Fatalf("missing cell %q", text)
		return -1
	}

	rH1 := rowByText("H1")
	rL2 := rowByText("L   2")
	rR2 := rowByText("R   2")

	// Select across right column only: (0,1) -> (2,1).
	// Linearly, (2,0) "L   2" sits between H1 and R   2, so it must NOT get text selection highlight.
	e.SetSelection(e.rows[rH1].leaf.Start, e.rows[rR2].leaf.End)
	tt.Frame()

	_, cr, ok := e.cellRange()
	if !ok || cr != (document.CellRange{Row0: 0, Col0: 1, Row1: 2, Col1: 1}) {
		t.Fatalf("cellRange() = (%+v, %v), want Row0:0 Col0:1 Row1:2 Col1:1", cr, ok)
	}

	img := tt.Image()
	wantPaper := th.Background
	wantCellSel := blendOver(th.Background, pg.CellSelected)
	wantTextSel := blendOver(th.Background, th.Selection)

	// Sample inside unselected left cell L2's whitespace gap: must be plain paper, no text selection.
	rcL2 := rowSubstrRect(t, e, tt, rL2, "   ")
	if got := img.RGBAAt(int(rcL2.X+rcL2.W/2), int(rcL2.Y+rcL2.H/2)); !closeColor(got, wantPaper, 6) {
		t.Fatalf("unselected left cell L2 has unexpected highlight: got %+v, want paper %+v (text sel would be %+v)", got, wantPaper, wantTextSel)
	}

	// Sample inside selected right cell R2's whitespace gap: should have cell selection fill only, not double-blended text selection.
	rcR2 := rowSubstrRect(t, e, tt, rR2, "   ")
	if got := img.RGBAAt(int(rcR2.X+rcR2.W/2), int(rcR2.Y+rcR2.H/2)); !closeColor(got, wantCellSel, 6) {
		t.Fatalf("selected right cell R2: got %+v, want cell selection %+v", got, wantCellSel)
	}

	// Single-cell text selection must still render text highlight normally.
	e.SetSelection(e.rows[rL2].leaf.Start, e.rows[rL2].leaf.End)
	tt.Frame()
	img = tt.Image()
	if got := img.RGBAAt(int(rcL2.X+rcL2.W/2), int(rcL2.Y+rcL2.H/2)); !closeColor(got, wantTextSel, 6) {
		t.Fatalf("single-cell selection in L2: got %+v, want text selection %+v", got, wantTextSel)
	}
}
