package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestWriterVectorStreamImagesAndValidation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for y := range 60 {
		for x := range 40 {
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 40, B: 60, A: 255})
		}
	}
	var out bytes.Buffer
	w := NewWriter(&out, "计划 🚀")
	for i := range 2 {
		before := out.Len()
		vp := w.NewVectorPage(A4Width, A4Height)
		vp.DrawImage(img, 48, 48, 120, 180, 0)
		vp.DrawText(fmt.Sprintf("Page %d 中 🚀", i+1), 48, 260, 200, 14, TextStyle{Family: FontSans}, [4]uint8{0, 0, 0, 255})
		if err := w.FinishVectorPage(vp); err != nil {
			t.Fatal(err)
		}
		if out.Len() <= before {
			t.Fatal("page was buffered until close")
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"%PDF-1.4", "/Count 2", "/MediaBox [0 0 595.28 841.89]", "/DCTDecode", "<FEFF8BA152120020D83DDE80>", "D83DDE80", "%%EOF"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}

	// Verify xref table integrity for every object ID.
	xref := strings.Index(s, "\nxref\n") + 1
	lines := strings.Split(s[xref:], "\n")[2:]
	for i := 1; i < len(w.offsets); i++ {
		var off int
		if _, err := fmtSscan(lines[i], &off); err != nil {
			t.Fatal(err)
		}
		if off <= 0 || !strings.HasPrefix(s[off:], itoa(i)+" 0 obj") {
			t.Errorf("object %d not at %d", i, off)
		}
	}

	// Empty writer and failing writer report errors cleanly.
	var empty bytes.Buffer
	if err := NewWriter(&empty, "").Close(); err == nil {
		t.Error("closed writer with no pages without error")
	}
	fw := NewWriter(failingWriter{}, "fail")
	vp := fw.NewVectorPage(100, 100)
	vp.FillRect(0, 0, 50, 50, 0, [4]uint8{0, 0, 0, 255})
	if err := fw.FinishVectorPage(vp); err == nil {
		t.Fatal("write failure hidden")
	}
}

func fmtSscan(s string, off *int) (int, error) {
	n, err := strconv.Atoi(strings.Fields(s)[0])
	*off = n
	return 1, err
}
func itoa(n int) string { return fmt.Sprint(n) }

type failingWriter struct{}

func TestSelectedFontFacePreservesItalicAndFallback(t *testing.T) {
	regular := &faceEntry{family: FontBody}
	italic := &faceEntry{family: FontBody, italic: true}
	fm := &fontManager{regFaces: []*faceEntry{regular, italic}}
	if got := fm.candidatesFor(TextStyle{Family: FontBody, Italic: true}); len(got) != 2 || got[0] != italic {
		t.Fatalf("italic face lost to regular: %+v", got)
	}
	fm.baseUsed = map[string]int{}
	_, name, _ := fm.base14For(TextStyle{Family: FontCode}, func() int { return 1 })
	if name != "Courier" {
		t.Fatalf("missing code font did not fall back to monospace: %s", name)
	}
}

func (failingWriter) Write([]byte) (int, error) { return 0, fmt.Errorf("disk full") }

func TestVectorPDFOutlinesLinksAndType3(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out, "Vector Spec")
	w.ReservePages(2)
	w.SetOutlines([]OutlineItem{
		{Title: "Introduction", Page: 0, Y: 48, Level: 1},
		{Title: "Details", Page: 1, Y: 72, Level: 2},
	})

	p0 := w.NewVectorPage(A4Width, A4Height)
	p0.FillRect(48, 48, 499, 32, 6, [4]uint8{240, 245, 255, 255})
	p0.StrokeRect(48, 48, 499, 32, 6, 1, [4]uint8{30, 80, 180, 255}, false)
	p0.DrawText("Introduction Title 中文测试", 58, 70, 260, 16, TextStyle{Family: FontSans, Bold: true}, [4]uint8{20, 20, 20, 255})
	p0.AddLinkURI(58, 90, 140, 18, "https://example.com/spec")
	p0.AddLinkDest(58, 120, 120, 18, 1, 72)
	if err := w.FinishVectorPage(p0); err != nil {
		t.Fatal(err)
	}

	p1 := w.NewVectorPage(A4Width, A4Height)
	p1.DrawText("Monospace code := 42", 58, 72, 200, 12, TextStyle{Family: FontMono}, [4]uint8{30, 30, 30, 255})
	p1.DrawCircle(120, 140, 20, [4]uint8{200, 220, 255, 200}, [4]uint8{20, 60, 180, 255}, 1.5)
	if err := w.FinishVectorPage(p1); err != nil {
		t.Fatal(err)
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	s := out.String()
	for _, want := range []string{"/Outlines", "/PageMode /UseOutlines", "/Subtype /Link", "/URI (https://example.com/spec)", "/Dest [", "/Filter /FlateDecode", "/Subtype /Type3", "/ToUnicode"} {
		if !strings.Contains(s, want) {
			t.Errorf("vector PDF missing %q", want)
		}
	}
	if strings.Contains(s, "/DCTDecode") {
		t.Errorf("expected no full-page JPEG raster stream on pure vector PDF pages")
	}

	// Verify xref table integrity for every object ID.
	xref := strings.Index(s, "\nxref\n") + 1
	lines := strings.Split(s[xref:], "\n")[2:]
	for i := 1; i < len(w.offsets); i++ {
		if !strings.HasPrefix(lines[i], "0") {
			t.Fatalf("invalid xref entry %d: %q", i, lines[i])
		}
		var off int
		if _, err := fmtSscan(lines[i], &off); err != nil {
			t.Fatal(err)
		}
		if off <= 0 || !strings.HasPrefix(s[off:], itoa(i)+" 0 obj") {
			t.Errorf("object %d offset %d mismatch: got %q", i, off, s[off:min(len(s), off+24)])
		}
	}
}

func TestItalicMathFallsBackToEmbeddedUprightOutline(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out, "Math fallback")
	w.fm.sysFaces = nil // No installed font may hide a missing embedded outline.
	w.RegisterFontData(FontMath, false, false, goregular.TTF)
	w.RegisterFontData(FontMath, true, false, gobold.TTF)
	for _, bold := range []bool{false, true} {
		upright, ok := w.fm.resolveRune('Ω', 'Ω', TextStyle{Family: FontMath, Bold: bold}, w.allocID)
		if !ok {
			t.Fatal("missing reference glyph")
		}
		italic, ok := w.fm.resolveRune('Ω', 'Ω', TextStyle{Family: FontMathItalic, Bold: bold, Italic: true}, w.allocID)
		if !ok || italic != upright || !bytes.Contains(italic.subset.glyphs[italic.code-1].stream, []byte("h f\n")) {
			t.Errorf("bold=%v: italic math did not embed the matching upright outline", bold)
		}
	}
}

func TestMappedGlyphSharesOutlineButNotUnicode(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out, "Mapped glyph")
	w.fm.sysFaces = nil
	w.RegisterFontData(FontMath, false, false, goregular.TTF)
	p := w.NewVectorPage(A4Width, A4Height)
	style := TextStyle{Family: FontMath}
	ink := [4]uint8{0, 0, 0, 255}
	p.DrawText("A", 50, 100, 0, 16, style, ink)
	p.DrawMappedGlyph('A', '∉', 70, 100, 16, style, ink)
	if len(w.fm.subsets) != 1 {
		t.Fatal("expected a Type 3 font subset")
	}
	glyphs := w.fm.subsets[0].glyphs
	if len(glyphs) != 2 || glyphs[0].unicode != "A" || glyphs[1].unicode != "∉" ||
		glyphs[0].width != glyphs[1].width || !bytes.Equal(glyphs[0].stream, glyphs[1].stream) {
		t.Fatalf("expected two Unicode mappings for the same outline, got %+v", glyphs)
	}
	if err := w.FinishVectorPage(p); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRegisteredBoldFontSelection(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out, "Bold Math")
	w.RegisterFontData(FontMath, false, false, goregular.TTF)
	w.RegisterFontData(FontMath, true, false, gobold.TTF)
	p := w.NewVectorPage(A4Width, A4Height)
	p.DrawText("Z", 50, 100, 0, 16, TextStyle{Family: FontMath, Bold: false}, [4]uint8{0, 0, 0, 255})
	p.DrawText("Z", 80, 100, 0, 16, TextStyle{Family: FontMath, Bold: true}, [4]uint8{0, 0, 0, 255})
	if err := w.FinishVectorPage(p); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(w.fm.subsets) == 0 || len(w.fm.subsets[0].glyphs) != 2 {
		t.Fatalf("expected 2 distinct Type 3 glyphs for regular and bold registered faces, got subsets=%+v", w.fm.subsets)
	}
	g0, g1 := w.fm.subsets[0].glyphs[0], w.fm.subsets[0].glyphs[1]
	if bytes.Equal(g0.stream, g1.stream) {
		t.Fatal("bold glyph reused regular outline stream")
	}
	s := out.String()
	for _, want := range []string{"/g01", "/g02"} {
		if !strings.Contains(s, want) {
			t.Fatalf("vector PDF missing Type 3 glyph %q", want)
		}
	}
}

func TestVectorPDFMathTzGuardrails(t *testing.T) {
	render := func(targetW float64) string {
		var out bytes.Buffer
		w := NewWriter(&out, "Math Tz")
		w.fm.sysFaces = nil
		w.RegisterFontData(FontMath, false, false, goregular.TTF)
		p := w.NewVectorPage(A4Width, A4Height)
		p.DrawText("x", 50, 100, targetW, 16, TextStyle{Family: FontMath}, [4]uint8{0, 0, 0, 255})
		if err := w.FinishVectorPage(p); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	// Extreme target widths should fall back to unscaled 100.00 Tz.
	if s := render(500); !strings.Contains(s, "100.00 Tz") {
		t.Fatalf("expected extreme large math targetW to stay at 100.00 Tz, got stream without it")
	}
	if s := render(0.5); !strings.Contains(s, "100.00 Tz") {
		t.Fatalf("expected extreme small math targetW to stay at 100.00 Tz, got stream without it")
	}
}

func TestBodyLatinFontPrecedesBodyFont(t *testing.T) {
	fm := &fontManager{}
	latin := &faceEntry{family: FontBodyLatin}
	body := &faceEntry{family: FontBody}
	fm.regFaces = append(fm.regFaces, body, latin)
	got := fm.candidatesFor(TextStyle{Family: FontBody})
	if len(got) != 2 || got[0] != latin || got[1] != body {
		t.Fatalf("candidatesFor FontBody order = %+v, want [latin body]", got)
	}

	var withLatin, bodyOnly bytes.Buffer
	w1 := NewWriter(&withLatin, "Latin First")
	w1.fm.sysFaces = nil
	w1.RegisterFontData(FontBody, false, false, goregular.TTF)
	w1.RegisterFontData(FontBodyLatin, false, false, gobold.TTF)
	p1 := w1.NewVectorPage(A4Width, A4Height)
	p1.DrawText("Z", 50, 100, 0, 16, TextStyle{Family: FontBody}, [4]uint8{0, 0, 0, 255})
	if err := w1.FinishVectorPage(p1); err != nil {
		t.Fatal(err)
	}
	if err := w1.Close(); err != nil {
		t.Fatal(err)
	}

	w2 := NewWriter(&bodyOnly, "Body Only")
	w2.fm.sysFaces = nil
	w2.RegisterFontData(FontBody, false, false, goregular.TTF)
	p2 := w2.NewVectorPage(A4Width, A4Height)
	p2.DrawText("Z", 50, 100, 0, 16, TextStyle{Family: FontBody}, [4]uint8{0, 0, 0, 255})
	if err := w2.FinishVectorPage(p2); err != nil {
		t.Fatal(err)
	}
	if err := w2.Close(); err != nil {
		t.Fatal(err)
	}

	if len(w1.fm.subsets) == 0 || len(w2.fm.subsets) == 0 {
		t.Fatalf("expected Type 3 subsets for both PDFs")
	}
	if bytes.Equal(w1.fm.subsets[0].glyphs[0].stream, w2.fm.subsets[0].glyphs[0].stream) {
		t.Fatal("FontBodyLatin did not override FontBody glyph outline")
	}
}
