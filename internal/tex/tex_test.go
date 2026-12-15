package tex

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// fixed measures every rune half its size wide, reaching 0.8 of it up and
// 0.2 down, as a monospace font would.
var fixed = Measure{Text: func(_ Face, s string, size float32, italic, bold bool) (float32, float32, float32) {
	return float32(utf8.RuneCountInString(s)) * size * 0.5, size * 0.8, size * 0.2
}}

func texts(b Box) []string {
	var out []string
	for _, op := range b.Ops {
		if op.Kind == "text" {
			out = append(out, op.Text)
		}
	}
	return out
}

func kinds(b Box, kind string) int {
	n := 0
	for _, op := range b.Ops {
		if op.Kind == kind {
			n++
		}
	}
	return n
}

func layout(t *testing.T, src string) Box {
	t.Helper()
	b, err := Layout(src, 20, fixed)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	if b.W <= 0 || b.Ascent <= 0 {
		t.Fatalf("%s: empty box %+v", src, b)
	}
	return b
}

func TestSymbolsAndScripts(t *testing.T) {
	b := layout(t, `E = mc^2 + \alpha_i^{n} - \infty`)
	got := strings.Join(texts(b), " ")
	if got != "E = m c 2 + α n i − ∞" {
		t.Errorf("texts %q", got)
	}
	var sup, base Op
	for _, op := range b.Ops {
		switch op.Text {
		case "2":
			sup = op
		case "c":
			base = op
		}
	}
	if sup.Size >= base.Size || sup.Y >= base.Y || sup.X <= base.X {
		t.Errorf("superscript %+v beside %+v", sup, base)
	}
	// Variables are italic, numbers and operators not.
	for _, op := range b.Ops {
		if want := op.Text == "E" || op.Text == "m" || op.Text == "c" || op.Text == "α" || op.Text == "n" || op.Text == "i"; op.Italic != want {
			t.Errorf("%q italic %v", op.Text, op.Italic)
		}
	}
}

func TestPrimeShorthand(t *testing.T) {
	for _, tc := range []struct{ shorthand, explicit string }{
		{`P'`, `P^{\prime}`},
		{`x', y'`, `x^{\prime}, y^{\prime}`},
		{`f'''(x)`, `f^{\prime\prime\prime}(x)`},
		{`x_i'`, `x_i^{\prime}`},
		{`x'_i`, `x_i^{\prime}`},
		{`x' '^2`, `x^{\prime\prime 2}`},
		{`(x+y)'^{n+1}`, `(x+y)^{\prime n+1}`},
		{`P' = K \begin{bmatrix}R & T\end{bmatrix} P_w`, `P^{\prime} = K \begin{bmatrix}R & T\end{bmatrix} P_w`},
	} {
		t.Run(tc.shorthand, func(t *testing.T) {
			for _, render := range []func(string, float32, Measure) (Box, error){LayoutInline, Layout} {
				got, err := render(tc.shorthand, 20, fixed)
				if err != nil {
					t.Fatal(err)
				}
				want, err := render(tc.explicit, 20, fixed)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%q and %q differ in layout", tc.shorthand, tc.explicit)
				}
			}
		})
	}
	b := layout(t, `\text{don't} \prime`)
	if len(b.Ops) != 2 || b.Ops[0].Text != "don't" || b.Ops[1].Text != "′" || b.Ops[1].Y != b.Ops[0].Y {
		t.Fatalf("literal text and a standalone prime should stay on the baseline: %+v", b.Ops)
	}
}

func TestRomanDeclarationScope(t *testing.T) {
	for _, tc := range []struct{ src, upright, italic string }{
		{`\rm a \\ b`, "ab", ""},
		{`\left(\rm a \\ b\right)c`, "ab", "c"},
		{`\substack{\rm a \\ b}c`, "a", "bc"},
		{`x^{a,\rm rel}y`, "rel", "xay"},
		{`{\rm A_i{b}\mathit{z}\frac c d}w`, "Aibcd", "zw"},
		{`{\rm\sqrt[n]{x}\xrightarrow[k]{m}}t`, "nxkm", "t"},
		{`\begin{matrix}\rm a & b \\ c & \rm d\end{matrix}e`, "ad", "bce"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			for _, render := range []func(string, float32, Measure) (Box, error){LayoutInline, Layout} {
				b, err := render(tc.src, 20, fixed)
				if err != nil {
					t.Fatal(err)
				}
				var seen strings.Builder
				for _, op := range b.Ops {
					if op.Error {
						t.Fatalf("unexpected error marker %q", op.Text)
					}
					if op.Kind != "text" || !strings.Contains(tc.upright+tc.italic, op.Text) {
						continue
					}
					seen.WriteString(op.Text)
					if want := strings.Contains(tc.italic, op.Text); op.Italic != want {
						t.Errorf("%q italic = %v, want %v", op.Text, op.Italic, want)
					}
				}
				for _, r := range tc.upright + tc.italic {
					if !strings.ContainsRune(seen.String(), r) {
						t.Errorf("missing letter %c", r)
					}
				}
			}
		})
	}
}

func TestCalligraphicCapitals(t *testing.T) {
	const latin = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const script = "𝒜ℬ𝒞𝒟ℰℱ𝒢ℋℐ𝒥𝒦ℒℳ𝒩𝒪𝒫𝒬ℛ𝒮𝒯𝒰𝒱𝒲𝒳𝒴𝒵"
	for i, glyph := range []rune(script) {
		letter := string(latin[i])
		for _, src := range []string{`\mathcal ` + letter + "+" + letter, `\mathcal{` + letter + "}+" + letter} {
			for _, render := range []func(string, float32, Measure) (Box, error){LayoutInline, Layout} {
				b, err := render(src, 20, fixed)
				if err != nil {
					t.Fatal(err)
				}
				if got, want := strings.Join(texts(b), ""), string(glyph)+"+"+letter; got != want {
					t.Errorf("%s produced %q, want %q", src, got, want)
				}
			}
		}
	}
	_, dom := mustOMML(t, `\mathcal{`+latin+"}", false)
	if got := dom.allText(); got != script {
		t.Errorf("calligraphic alphabet in Office Math = %q, want %q", got, script)
	}
}

func TestRelationSymbols(t *testing.T) {
	for _, tc := range []struct{ command, glyph string }{
		{`\leqslant`, "⩽"},
		{`\geqslant`, "⩾"},
		{`\preceq`, "⪯"},
		{`\succeq`, "⪰"},
		{`\because`, "∵"},
		{`\therefore`, "∴"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			relation := layout(t, "a=b")
			for _, in := range []string{tc.command + " ", tc.glyph} {
				b := layout(t, "a"+in+"b")
				if len(b.Ops) != 3 || b.Ops[1].Text != tc.glyph || b.Ops[1].Error || b.Ops[1].Italic {
					t.Fatalf("expected an upright %s glyph: %+v", tc.glyph, b.Ops)
				}
				if b.W != relation.W || b.Ops[1].X != relation.Ops[1].X || b.Ops[2].X != relation.Ops[2].X {
					t.Fatalf("%s does not use relation spacing: %+v", in, b.Ops)
				}
			}
		})
	}
}

func TestStructures(t *testing.T) {
	frac := layout(t, `\frac{a+b}{2}`)
	if kinds(frac, "rule") != 1 {
		t.Error("fraction without its bar")
	}
	var num, den Op
	for _, op := range frac.Ops {
		if op.Text == "a" {
			num = op
		}
		if op.Text == "2" {
			den = op
		}
	}
	if num.Y >= den.Y {
		t.Errorf("numerator %v not above denominator %v", num.Y, den.Y)
	}
	if kinds(layout(t, `\sqrt[3]{x}`), "path") != 1 {
		t.Error("root without its sign")
	}
	sum := layout(t, `\sum_{i=1}^{n} i`)
	var op, lower Op
	for _, o := range sum.Ops {
		if o.Text == "∑" {
			op = o
		}
		if o.Text == "1" {
			lower = o
		}
	}
	if op.Size <= 20 || lower.Y <= op.Y {
		t.Errorf("sum %+v, lower limit %+v", op, lower)
	}
	m := layout(t, `\begin{pmatrix} 1 & 2 \\ 3 & 4 \end{pmatrix}`)
	if strings.Join(texts(m), "") != "1234" || kinds(m, "outline") != 2 {
		t.Errorf("matrix %q, %d outlines", texts(m), kinds(m, "outline"))
	}
	cases := layout(t, `f(x) = \begin{cases} 1 & x > 0 \\ 0 & \text{otherwise} \end{cases}`)
	if !strings.Contains(strings.Join(texts(cases), ""), "otherwise") {
		t.Errorf("cases %q", texts(cases))
	}
	left := layout(t, `\left( \frac{1}{2} \right)`)
	if kinds(left, "outline") != 2 {
		t.Errorf("tall delimiters drawn as %d outlines", kinds(left, "outline"))
	}
	lines := layout(t, `a = b \\ c = d`)
	if lines.Descent < 20 {
		t.Errorf("second line not below: %+v", lines)
	}
	layout(t, `\lim_{x \to 0} \frac{\sin x}{x} = 1, \hat{x}, \vec{v}, \overline{AB}, \mathbb{R}, \binom{n}{k}, \int_0^1 x\,dx`)
}

func TestFractionBarClearsNumeratorAndDenominator(t *testing.T) {
	for _, tc := range []struct {
		source   string
		numIndex int
	}{
		{`b=\frac{1}{\sqrt3}`, 2},
		{`\frac{k}{\theta}`, 0},
		{`\frac{g}{\theta}`, 0},
	} {
		t.Run(tc.source, func(t *testing.T) {
			for _, display := range []bool{false, true} {
				b, err := layoutMode(tc.source, 20, fixed, display)
				if err != nil {
					t.Fatal(err)
				}
				bar := b.Ops[len(b.Ops)-1]
				num := b.Ops[tc.numIndex]
				if bar.Kind != "rule" || bar.Y+bar.H/2 != -20*axisHeight || num.Kind != "text" || bar.Y-(num.Y+num.Size*.2) < 1 {
					t.Fatalf("display=%v: fraction bar %+v too close to numerator %+v", display, bar, num)
				}
				for _, op := range b.Ops[tc.numIndex+1 : len(b.Ops)-1] {
					lowerEdge := bar.Y + bar.H
					switch op.Kind {
					case "text":
						if op.Y-op.Size*.8-lowerEdge < 1 {
							t.Fatalf("display=%v: fraction bar %+v too close to denominator %+v", display, bar, op)
						}
					case "path":
						for _, p := range op.Points {
							if p[1]-op.Width/2-lowerEdge < 1 {
								t.Fatalf("display=%v: fraction bar %+v too close to radical %+v", display, bar, op)
							}
						}
					}
				}
			}
		})
	}
}

func TestVerticalInkUsesVisibleBounds(t *testing.T) {
	m := fixed
	m.Ink = func(_ Face, s string, _ float32, _, _ bool) (float32, float32, bool) {
		switch s {
		case "=":
			return -7, -4, true
		case " ":
			return 0, 0, true
		default:
			return 0, 0, false
		}
	}
	l := layouter{m: m}
	for _, tc := range []struct {
		name        string
		ops         []Op
		top, bottom float32
	}{
		{"above baseline", []Op{{Kind: "text", Text: "=", Y: -2}}, -9, -6},
		{"below baseline", []Op{{Kind: "rule", Y: 3, H: 2}}, 3, 5},
		{"visible ops only", []Op{{Kind: "text", Text: " ", Y: -30}, {Kind: "rule", Y: 3, H: 2}, {Kind: "path", Points: [][2]float32{{0, 7}, {3, 9}}, Width: 2}}, 3, 10},
		{"blank text", []Op{{Kind: "text", Text: " ", Size: 20}}, -16, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			top, bottom := l.verticalInk(Box{Ascent: 16, Descent: 4, Ops: tc.ops})
			if top != tc.top || bottom != tc.bottom {
				t.Errorf("vertical ink = (%g, %g), want (%g, %g)", top, bottom, tc.top, tc.bottom)
			}
		})
	}

	b, err := Layout(`\overset{=}{x}`, 20, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Ops) != 2 || b.Ops[1].Text != "=" {
		t.Fatalf("missing overset label: %+v", b.Ops)
	}
	if gap := -16 - (b.Ops[1].Y - 4); math.Abs(float64(gap-20*0.14)) > 0.01 {
		t.Errorf("overset gap to the bottom of the label ink = %g", gap)
	}

	b, err = Layout(`\overline{\text{ }}`, 20, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Ops) != 2 || b.Ops[1].Kind != "rule" || b.Ops[1].Y+b.Ops[1].H >= -16 {
		t.Errorf("overline should clear the blank text box: %+v", b.Ops)
	}
}

func TestRadicalBarClearsNestedAccents(t *testing.T) {
	b := layout(t, `\sqrt{\overline{\vec{F}}}`)
	radical, overline := b.Ops[0], b.Ops[len(b.Ops)-1]
	if radical.Kind != "path" || len(radical.Points) < 2 || overline.Kind != "rule" {
		t.Fatalf("missing radical or overline: %+v", b.Ops)
	}
	barStart, barEnd := radical.Points[len(radical.Points)-2], radical.Points[len(radical.Points)-1]
	if barStart[1] != barEnd[1] || overline.Y-(barEnd[1]+radical.Width/2) < 1 || barStart[0] > overline.X || barEnd[0] < overline.X+overline.W {
		t.Fatalf("radical bar does not clear and cover the overline: %+v, %+v", radical, overline)
	}
}

func TestAboveAccentsClearTheirBase(t *testing.T) {
	for _, tc := range []struct {
		source, base string
		marks        int
	}{
		{`\vec{F}`, "F", 2},
		{`\hat\theta`, "θ", 1},
		{`\overline{\vec{F}}`, "F", 3},
	} {
		t.Run(tc.source, func(t *testing.T) {
			b := layout(t, tc.source)
			if len(b.Ops) != tc.marks+1 || b.Ops[0].Text != tc.base || b.Ops[0].Y != 0 {
				t.Fatalf("unexpected base or accents: %+v", b.Ops)
			}
			top := -b.Ops[0].Size * .8
			for _, op := range b.Ops[1:] {
				switch op.Kind {
				case "path":
					for _, p := range op.Points {
						if p[1]+op.Width/2 >= top || p[1]-op.Width/2 < -b.Ascent-.001 || p[0]-op.Width/2 < -.001 || p[0]+op.Width/2 > b.W+.001 {
							t.Fatalf("accent stroke overlaps the base or exceeds its box: %+v", op)
						}
					}
				case "text":
					if op.Y+op.Size*.2 >= top || op.Y-op.Size*.8 < -b.Ascent-.001 || op.X < 0 {
						t.Fatalf("accent glyph overlaps the base or exceeds its box: %+v", op)
					}
				case "rule":
					for _, arrow := range b.Ops[1:3] {
						for _, p := range arrow.Points {
							if op.Y+op.H >= p[1]-arrow.Width/2 {
								t.Fatalf("overline overlaps the arrow: %+v", op)
							}
						}
					}
				}
			}
		})
	}
}

func TestGlyphAccentClearanceScalesWithScriptSize(t *testing.T) {
	const size = 20
	for _, tc := range []struct {
		src      string
		base     string
		wantSize float32
	}{
		{`\hat{x}`, "x", size},
		{`e^{\hat{x}}`, "x", size * scriptScale},
		{`a_{b_{\dot{y}}}`, "y", size * scriptScale * scriptScale},
		{`a_{b_{c_{d_{\hat{x}}}}}`, "x", minSize},
	} {
		t.Run(tc.src, func(t *testing.T) {
			b := layout(t, tc.src)
			if len(b.Ops) < 2 {
				t.Fatalf("missing accent or base: %+v", b.Ops)
			}
			base, mark := b.Ops[len(b.Ops)-2], b.Ops[len(b.Ops)-1]
			if base.Text != tc.base || mark.Kind != "text" || math.Abs(float64(base.Size-tc.wantSize)) > .001 {
				t.Fatalf("expected a glyph accent on %s at %g DIP: %+v", tc.base, tc.wantSize, b.Ops)
			}
			gap := (base.Y - base.Size*.8) - (mark.Y + mark.Size*.2)
			if want := 3 * base.Size / size; math.Abs(float64(gap-want)) > .001 {
				t.Fatalf("at %g DIP: accent gap = %g, want %g", base.Size, gap, want)
			}
		})
	}
}

func TestBoxed(t *testing.T) {
	const src = `\frac{x}{2}`
	const inset = 7
	inner := layout(t, src)
	framed, err := LayoutInline(`\boxed{`+src+`}`, 20, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if framed.W != inner.W+2*inset || framed.Ascent != inner.Ascent+inset || framed.Descent != inner.Descent+inset {
		t.Fatalf("frame does not enclose the display-style fraction with padding: %+v", framed)
	}
	if len(framed.Ops) != len(inner.Ops)+1 || kinds(framed, "rule") != 1 {
		t.Fatalf("expected a frame and a fraction bar, got %+v", framed.Ops)
	}
	if outline := framed.Ops[len(inner.Ops)]; outline.Kind != "frame" || outline.X != 0 || outline.Y != -framed.Ascent || outline.W != framed.W || outline.H != framed.Ascent+framed.Descent || outline.Width != 1 {
		t.Fatalf("frame does not match the box bounds: %+v", outline)
	}
	for index, op := range inner.Ops {
		got := framed.Ops[index]
		if got.Kind != op.Kind || got.Text != op.Text || got.X != op.X+inset || got.Y != op.Y || got.Size != op.Size || got.Error {
			t.Fatalf("boxed content moved off its baseline or changed style: got %+v, inner %+v", got, op)
		}
	}
	nested := layout(t, `\boxed{\boxed{x}}^2`)
	if kinds(nested, "frame") != 2 || strings.Join(texts(nested), "") != "x2" {
		t.Fatalf("expected two frames and a superscript, got %+v", nested.Ops)
	}
	if got := nested.Ops[len(nested.Ops)-1]; got.X < layout(t, `\boxed{\boxed{x}}`).W || got.Y >= 0 {
		t.Fatalf("superscript is not placed above and outside the frame: %+v", got)
	}
}

func TestErrors(t *testing.T) {
	for _, src := range []string{`\frac{a}`, `\boxed`, `\boxed{x`, `{a`, `a}`, `\left( x`, `\begin{matrix} a`, `x^`, `x'^`, `x^2'`, `\sqrt[2`} {
		if _, err := Layout(src, 20, fixed); err == nil {
			t.Errorf("%q laid out", src)
		}
	}
	b := layout(t, `\unknown + 1`)
	if b.Ops[0].Text != `\unknown` || !b.Ops[0].Error {
		t.Errorf("unknown command %+v", b.Ops[0])
	}
}

func TestMaxNestingDepthGuard(t *testing.T) {
	// Reasonable nested \boxed expressions continue to lay out cleanly.
	okSrc := strings.Repeat(`\boxed{`, 8) + "x" + strings.Repeat("}", 8)
	if box, err := Layout(okSrc, 20, fixed); err != nil || kinds(box, "frame") != 8 {
		t.Fatalf("8-deep boxed failed: err=%v frames=%d", err, kinds(box, "frame"))
	}

	// Pathological nesting must fail fast without stack overflow or O(N^2) op blowup.
	cases := []string{
		strings.Repeat(`\boxed{`, 200) + "x" + strings.Repeat("}", 200),
		strings.Repeat(`\boxed`, 200) + " x",
		strings.Repeat("{", 200) + "x" + strings.Repeat("}", 200),
		strings.Repeat(`\left(`, 120) + "x" + strings.Repeat(`\right)`, 120),
		strings.Repeat(`\frac{1}{`, 120) + "x" + strings.Repeat("}", 120),
	}
	for _, src := range cases {
		if _, err := Layout(src, 20, fixed); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
			t.Fatalf("expected nesting depth error, got err=%v", err)
		}
	}
}

func TestIntegralLimitsClearUpperHook(t *testing.T) {
	b := layout(t, `\int_0^\infty x^2 e^{-x} dx = 2`)
	var upper, lower Op
	for _, op := range b.Ops {
		if op.Error {
			t.Fatalf("unrecognized token %q", op.Text)
		}
		if op.Text == "∞" {
			upper = op
		}
		if op.Text == "0" {
			lower = op
		}
	}
	if upper.X <= lower.X || upper.Y >= lower.Y {
		t.Fatal("integral limits do not follow its slant")
	}
}

func TestEquationTags(t *testing.T) {
	// 1. \tag{1.2a} wraps in upright parentheses and centers formula in LayoutWidth.
	b, err := LayoutWidth(`E = mc^2 \tag{1.2a}`, 20, 600, fixed)
	if err != nil {
		t.Fatalf("LayoutWidth tag failed: %v", err)
	}
	if b.W != 600 {
		t.Fatalf("expected full line width 600, got %v", b.W)
	}
	for _, op := range b.Ops {
		if op.Error {
			t.Fatalf("unexpected error token in tagged formula: %+v", op)
		}
	}
	got := strings.Join(texts(b), "")
	if got != "E=mc2(1.2a)" {
		t.Fatalf("tagged texts = %q, want %q", got, "E=mc2(1.2a)")
	}
	var eOp, closeParen Op
	for _, op := range b.Ops {
		switch op.Text {
		case "E":
			eOp = op
		case ")":
			closeParen = op
		case "1.2a":
			if op.Italic {
				t.Fatalf("tag label %q should be upright, got Italic=true", op.Text)
			}
		}
	}
	// Formula centered around 300, closing paren flush right at 600.
	if eOp.X < 200 || eOp.X > 300 {
		t.Fatalf("expected centered formula start around ~250, got E.X=%v", eOp.X)
	}
	if closeParen.X < 585 {
		t.Fatalf("expected flush-right tag near 600, got ').X=%v", closeParen.X)
	}

	// 2. \tag*{[A-1]} omits outer parentheses and preserves spaces/hyphens.
	starred := layout(t, `a + b = c \tag*{[eq. A-1]}`)
	if s := strings.Join(texts(starred), ""); s != "a+b=c[eq. A-1]" {
		t.Fatalf("starred tag = %q, want %q", s, "a+b=c[eq. A-1]")
	}

	// 3. Multi-row align with per-row \tag and \notag.
	aligned, err := LayoutWidth(`\begin{align} x + y &= 1 \tag{1} \\ x - y &= 3 \notag \\ 2x &= 4 \tag{2} \end{align}`, 20, 600, fixed)
	if err != nil {
		t.Fatalf("aligned tags failed: %v", err)
	}
	var tag1Y, tag2Y float32
	var saw1, saw2 bool
	for _, op := range aligned.Ops {
		if op.Error {
			t.Fatalf("unexpected error in aligned tags: %+v", op)
		}
		if op.Text == "1" && op.X > 500 {
			saw1, tag1Y = true, op.Y
		}
		if op.Text == "2" && op.X > 500 {
			saw2, tag2Y = true, op.Y
		}
	}
	if !saw1 || !saw2 || tag2Y <= tag1Y+20 {
		t.Fatalf("expected per-row right-aligned tags (1) above (2): saw1=%v y1=%v saw2=%v y2=%v", saw1, tag1Y, saw2, tag2Y)
	}

	// 4. Malformed \tag reports parse error.
	for _, bad := range []string{`x = 1 \tag`, `x = 1 \tag{1`, `x = 1 \tag*`} {
		if _, err := Layout(bad, 20, fixed); err == nil {
			t.Errorf("expected parse error for %q", bad)
		}
	}
}

func TestLongEquationWrapsBeforeShrinking(t *testing.T) {
	const eq = `y_3^{(3)} = -0.2y_3 - 0.6\dot{y}_3 - 0.9\ddot{y}_3 + a_3 u_3`
	single, err := LayoutInline(eq, 16, fixed)
	if err != nil {
		t.Fatal(err)
	}
	narrowW := single.W * 0.62
	wrapped, err := LayoutInlineWidth(eq, 16, narrowW, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.W > narrowW+0.5 {
		t.Fatalf("wrapped width %v exceeds target %v (single=%v)", wrapped.W, narrowW, single.W)
	}
	if wrapped.Descent <= single.Descent+10 {
		t.Fatalf("expected multi-line descent > %v, got %v", single.Descent, wrapped.Descent)
	}
	// Plenty of width leaves the equation on one line unchanged.
	wide, err := LayoutInlineWidth(eq, 16, single.W+20, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if wide.W != single.W || wide.Descent != single.Descent {
		t.Fatalf("wide LayoutInlineWidth changed single-line geometry: got %+v, want %+v", wide, single)
	}
}

func TestLineBreakSpacing(t *testing.T) {
	// 1. \\[8pt], \\[0.5em], \\*[6pt], \\[-2pt] do not render dimension text and adjust row spacing.
	for _, tc := range []struct {
		name string
		base string
		gap  string
	}{
		{"cases", `\begin{cases} 1 & x > 0 \\ 0 & x \le 0 \end{cases}`, `\begin{cases} 1 & x > 0 \\[8pt] 0 & x \le 0 \end{cases}`},
		{"aligned", `\begin{aligned} a &= b \\ c &= d \end{aligned}`, `\begin{aligned} a &= b \\[0.5em] c &= d \end{aligned}`},
		{"pmatrix", `\begin{pmatrix} 1 & 2 \\ 3 & 4 \end{pmatrix}`, `\begin{pmatrix} 1 & 2 \\*[6pt] 3 & 4 \end{pmatrix}`},
		{"lines", `a = b \\ c = d`, `a = b \\[8pt] c = d`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b0 := layout(t, tc.base)
			b1 := layout(t, tc.gap)
			joined := strings.Join(texts(b1), "")
			if strings.Contains(joined, "8pt") || strings.Contains(joined, "0.5em") || strings.Contains(joined, "6pt") || strings.Contains(joined, "[") || strings.Contains(joined, "]") {
				t.Fatalf("dimension parameter leaked into text %q", joined)
			}
			h0 := b0.Ascent + b0.Descent
			h1 := b1.Ascent + b1.Descent
			if h1 <= h0+5 {
				t.Fatalf("expected extra row spacing to increase height: base=%v gap=%v", h0, h1)
			}
		})
	}

	// Negative dimension shrinks spacing without leaking text or inverting rows.
	neg := layout(t, `a = b \\[-2pt] c = d`)
	if got := strings.Join(texts(neg), ""); got != "a=bc=d" {
		t.Fatalf("negative dimen leaked text: %q", got)
	}

	// Non-dimension bracket after \\ must be preserved on the next line.
	interval := layout(t, `a \\ [b, c]`)
	if got := strings.Join(texts(interval), ""); got != "a[b,c]" {
		t.Fatalf("non-dimension bracket after \\\\ lost: %q", got)
	}
}

func TestStandaloneVertDelimiters(t *testing.T) {
	for _, src := range []string{
		`\dfrac{\lvert A \rvert}{\lambda}`,
		`\lVert x \rVert`,
		`\vert x \vert`,
		`\Vert x \Vert`,
		`\left\lVert x \right\rVert`,
	} {
		b := layout(t, src)
		for _, op := range b.Ops {
			if op.Error {
				t.Fatalf("%s had error op: %+v", src, op)
			}
		}
	}

	// \lvert A \rvert emits single vertical bars; \lVert x \rVert emits double bars.
	if got := strings.Join(texts(layout(t, `\lvert A \rvert`)), ""); got != "∣A∣" {
		t.Fatalf("\\lvert A \\rvert texts = %q, want %q", got, "∣A∣")
	}
	if got := strings.Join(texts(layout(t, `\lVert x \rVert`)), ""); got != "∥x∥" {
		t.Fatalf("\\lVert x \\rVert texts = %q, want %q", got, "∥x∥")
	}

	// Inside \lvert -x \rvert, '-' acts as unary sign (tighter than binary operator).
	unary := layout(t, `\lvert -x \rvert`)
	binary := layout(t, `a - x`)
	var ux, ul float32
	for _, op := range unary.Ops {
		if op.Text == "−" {
			ux = op.X
		}
		if op.Text == "∣" && ul == 0 {
			ul = op.X
		}
	}
	var bx, ba float32
	for _, op := range binary.Ops {
		if op.Text == "−" {
			bx = op.X
		}
		if op.Text == "a" {
			ba = op.X
		}
	}
	if ux-ul >= bx-ba {
		t.Fatalf("expected unary minus after \\lvert to have less leading space than binary minus: unary=%v binary=%v", ux-ul, bx-ba)
	}
}

func TestNamedSquareBrackets(t *testing.T) {
	for _, tc := range []struct{ named, literal string }{
		{`\lbrack -x\rbrack + y`, `[-x] + y`},
		{`t \in \left\lbrack {2, {2.1}}\right\rbrack`, `t \in \left[ {2, {2.1}}\right]`},
		{`\left\lbrack\frac{a}{b}\right\rbrack`, `\left[\frac{a}{b}\right]`},
		{`\bigl\lbrack x\bigr\rbrack`, `\bigl[ x\bigr]`},
	} {
		t.Run(tc.named, func(t *testing.T) {
			if !reflect.DeepEqual(layout(t, tc.named), layout(t, tc.literal)) {
				t.Errorf("%s differs from %s", tc.named, tc.literal)
			}
		})
	}
}

func TestExplicitMathSpaceAddsToAtomSpacing(t *testing.T) {
	for _, tc := range []struct {
		plain, spaced string
		mu            int
	}{
		{"ab", `a\;b`, 5},
		{"a=b", `a\;=b`, 5},
		{"a+b", `a\;+\;b`, 10},
		{"(-x)", `(\;-x)`, 5},
		{"x+", `x+\;`, 5},
		{"a=b", `a=\!b`, -3},
	} {
		t.Run(tc.spaced, func(t *testing.T) {
			plain, spaced := layout(t, tc.plain), layout(t, tc.spaced)
			if !reflect.DeepEqual(texts(plain), texts(spaced)) {
				t.Fatalf("spacing changed the rendered glyphs: %v", texts(spaced))
			}
			want := float64(tc.mu) * 20 / 18
			if diff := float64(spaced.W - plain.W); math.Abs(diff-want) > .001 {
				t.Errorf("added width = %g, want %g", diff, want)
			}
		})
	}
	const src = `a\;=\;b\;=\;c`
	plain := layout(t, "a=b=c")
	wrapped, err := LayoutInlineWidth(src, 20, plain.W+10, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Ascent+wrapped.Descent <= plain.Ascent+plain.Descent {
		t.Fatalf("explicit spaces should wrap the equation: %+v", wrapped)
	}
}

func TestVerticalDelimitersUseMathGlyphs(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`|x|`, "∣x∣"},
		{`\vert x\vert`, "∣x∣"},
		{`\left|x\right|`, "∣x∣"},
		{`‖x‖`, "∥x∥"},
		{`\|x\|`, "∥x∥"},
		{`\Vert x\Vert`, "∥x∥"},
		{`\left\|x\right\|`, "∥x∥"},
		{`\left\lVert x \right\rVert`, "∥x∥"},
		{`\big|x\big|`, "∣x∣"},
		{`\text{|x| ‖x‖}`, "|x| ‖x‖"},
	} {
		if got := strings.Join(texts(layout(t, tc.src)), ""); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestEmptySetCommandsUseSameAMSFace(t *testing.T) {
	var textFaces, inkFaces []Face
	m := Measure{
		Text: func(face Face, text string, size float32, italic, bold bool) (float32, float32, float32) {
			textFaces = append(textFaces, face)
			return fixed.Text(face, text, size, italic, bold)
		},
		Ink: func(face Face, text string, size float32, italic, bold bool) (float32, float32, bool) {
			inkFaces = append(inkFaces, face)
			return -size / 2, 0, true
		},
	}
	b, err := Layout(`\overline{\emptyset}\quad\overline{\varnothing}`, 20, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Ops) != 4 || b.Ops[0].Text != "∅" || b.Ops[2].Text != "∅" {
		t.Fatalf("expected two empty-set glyphs and their overlines: %+v", b.Ops)
	}
	for _, op := range []Op{b.Ops[0], b.Ops[2]} {
		if op.Face != FaceAMS || op.Error {
			t.Fatalf("expected an AMS empty-set glyph: %+v", op)
		}
	}
	for i, faces := range [][]Face{textFaces, inkFaces} {
		if len(faces) != 2 || faces[0] != FaceAMS || faces[1] != FaceAMS {
			t.Errorf("measurement %d did not use the drawn glyph faces: %v", i, faces)
		}
	}
}

func TestNotInOverlaysMembership(t *testing.T) {
	m := fixed
	m.Text = func(face Face, text string, size float32, italic, bold bool) (float32, float32, float32) {
		if strings.ContainsRune(text, '∉') {
			t.Fatal("notin should not request a glyph for ∉")
		}
		return fixed.Text(face, text, size, italic, bold)
	}
	for _, bold := range []bool{false, true} {
		parse := func(symbol string) Box {
			t.Helper()
			if bold {
				symbol = `\boldsymbol{` + symbol + `}`
			}
			b, err := LayoutInline("x "+symbol+" A", 20, m)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		plain := parse(`\in`)
		for _, variant := range []string{`\notin`, `\not\in`, "∉"} {
			got := parse(variant)
			if got.W != plain.W || len(got.Ops) != 4 || got.Ops[3].X != plain.Ops[2].X {
				t.Fatalf("%s (bold=%v) changed the width or spacing: %+v", variant, bold, got)
			}
			base, slash := got.Ops[1], got.Ops[2]
			if base.Text != "∈" || base.Unicode != '∉' || base.X != plain.Ops[1].X || base.Y != plain.Ops[1].Y || base.Bold != bold || base.Italic {
				t.Fatalf("%s (bold=%v) did not reuse the membership glyph: %+v", variant, bold, base)
			}
			if slash.Kind != "path" || len(slash.Points) != 2 || slash.Width <= 0 || slash.Points[0][0] >= slash.Points[1][0] || slash.Points[0][1] <= slash.Points[1][1] {
				t.Fatalf("%s (bold=%v) did not draw a slash: %+v", variant, bold, slash)
			}
		}
	}
}

func TestNegatedSymbolsAndExtensibleArrows(t *testing.T) {
	for _, src := range []string{
		`A \nRightarrow B`,
		`A \not\Rightarrow B`,
		`a \not= b`,
		`x \not\in S`,
		`A \not\subset B`,
		`p \not\mid q`,
		`a \not\approx b`,
		`\not\alpha`,
	} {
		b := layout(t, src)
		for _, op := range b.Ops {
			if op.Error {
				t.Fatalf("%s had error op: %+v", src, op)
			}
		}
	}

	if got := strings.Join(texts(layout(t, `A \nRightarrow B`)), ""); got != "A⇏B" {
		t.Fatalf("\\nRightarrow = %q, want %q", got, "A⇏B")
	}
	if got := strings.Join(texts(layout(t, `A \not\Rightarrow B`)), ""); got != "A⇏B" {
		t.Fatalf("\\not\\Rightarrow = %q, want %q", got, "A⇏B")
	}
	if kinds(layout(t, `\not\alpha`), "path") != 1 {
		t.Fatal("expected fallback slash path for \\not\\alpha")
	}

	// Extensible arrows: above, below, empty, bidirectional.
	short := layout(t, `A \xrightarrow{} B`)
	long := layout(t, `A \xrightarrow{r_1 \leftrightarrow r_2} B`)
	if kinds(short, "path") < 2 || kinds(long, "path") < 2 {
		t.Fatalf("expected shaft + head paths for xrightarrow, got short=%d long=%d", kinds(short, "path"), kinds(long, "path"))
	}
	if long.W <= short.W {
		t.Fatalf("expected labeled xrightarrow to stretch wider: short=%v long=%v", short.W, long.W)
	}
	for _, op := range long.Ops {
		if op.Error {
			t.Fatalf("xrightarrow error op: %+v", op)
		}
	}

	both := layout(t, `A \xleftarrow[\text{below}]{\text{above}} B`)
	if kinds(both, "path") < 2 {
		t.Fatalf("expected shaft + head paths for xleftarrow, got %d", kinds(both, "path"))
	}
	var aboveY, belowY, shaftY float32
	for _, op := range both.Ops {
		if op.Error {
			t.Fatalf("xleftarrow error op: %+v", op)
		}
		if op.Text == "above" {
			aboveY = op.Y
		}
		if op.Text == "below" {
			belowY = op.Y
		}
		if op.Kind == "path" && len(op.Points) == 2 {
			shaftY = op.Points[0][1]
		}
	}
	if aboveY >= shaftY || belowY <= shaftY {
		t.Fatalf("expected aboveY (%v) < shaftY (%v) < belowY (%v)", aboveY, shaftY, belowY)
	}

	bi := layout(t, `X \xleftrightarrow[a]{b} Y`)
	if kinds(bi, "path") < 3 {
		t.Fatalf("expected shaft + 2 heads for xleftrightarrow, got %d paths", kinds(bi, "path"))
	}
}

func TestTagNestingDepthLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"nested textbf", `x \tag{` + strings.Repeat(`\textbf{`, 80) + "a" + strings.Repeat("}", 81)},
		{"braceless textbf", `x \tag{` + strings.Repeat(`\textbf `, 80) + "a}"},
		{"nested braces", `x \tag{` + strings.Repeat("{", 80) + "a" + strings.Repeat("}", 81)},
		{"inline math in deep tag", `x \tag{` + strings.Repeat("{", 30) + `$` + strings.Repeat("{", 40) + `y` + strings.Repeat("}", 40) + `$` + strings.Repeat("}", 31)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Layout(tc.src, 20, fixed); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
				t.Fatalf("expected nesting depth error, got %v", err)
			}
		})
	}
}

func TestTextCommandEscapes(t *testing.T) {
	repro := layout(t, `\mathrm{max\_num\_reqs} \times \mathrm{attn\_dp\_size}`)
	for _, op := range repro.Ops {
		if op.Error {
			t.Fatalf("unexpected error op in issue #190 repro: %+v", op)
		}
	}
	if got := texts(repro); strings.Join(got, "|") != "max_num_reqs|×|attn_dp_size" {
		t.Fatalf("issue #190 repro ops = %q, want [max_num_reqs × attn_dp_size]", got)
	}

	for _, tc := range []struct {
		src  string
		want string
	}{
		{`\text{a\_b}`, "a_b"},
		{`\textrm{a\_b}`, "a_b"},
		{`\mathrm{a\_b}`, "a_b"},
		{`\text{a\;b}`, "a\u2004b"},
		{`\text{a\\;b}`, `a\\;b`},
		{`\operatorname{max\_val}`, "max_val"},
		{`\textit{a\_b}`, "a_b"},
		{`\mbox{a\_b}`, "a_b"},
		{`\mathbf{a\_b}`, "a_b"},
		{`\textbf{a\_b}`, "a_b"},
		{`\mathit{a\_b}`, "a_b"},
		{`\mathsf{a\_b}`, "a_b"},
		{`\mathtt{a\_b}`, "a_b"},
		{`\mathbb{R\_1}`, "ℝ_𝟙"},
		{`\mathcal{M\_k}`, "ℳ_k"},
		{`\mathcal\Foo`, `\Foo`},
		{`\mathbb{R\_\Real1}`, `ℝ_\Real𝟙`},
		{`\mathcal{\\F\\\Foo}`, `\\ℱ\\\Foo`},
		{`\text{\{a\} \#1 \$2 50\% x\&y a\ b}`, "{a} #1 $2 50% x&y a b"},
		{`\text{a\\_b}`, `a\\_b`},
		{`\text{a\\\_b}`, `a\\_b`},
		{`\text{a\\}`, `a\\`},
		{`\text{a\foo}`, `a\foo`},
		{`\mathrm\_`, "_"},
		{`\mathrm\_x`, "_x"},
		{`\text\%`, "%"},
		{`a\_b`, "a_b"},
		{`\text{a & b}`, "a & b"},
		{`\text{cost 5$}`, "cost 5$"},
	} {
		b := layout(t, tc.src)
		for _, op := range b.Ops {
			if op.Error {
				t.Fatalf("%s produced error op: %+v", tc.src, op)
			}
		}
		if got := strings.Join(texts(b), ""); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.src, got, tc.want)
		}
	}

	for _, cmd := range []string{`\textit{a\_b}`, `\mathit{a\_b}`} {
		b := layout(t, cmd)
		if len(b.Ops) != 1 || !b.Ops[0].Italic {
			t.Fatalf("%s: expected single italic op, got %+v", cmd, b.Ops)
		}
	}

	if _, err := Layout(`\text{a\}`, 20, fixed); err == nil || !strings.Contains(err.Error(), "unbalanced braces") {
		t.Fatalf("expected unbalanced braces error, got %v", err)
	}
	for _, src := range []string{`\mathrm`, `{\mathrm}`, `\text ^2`, `\text _n`, `\begin{aligned}a+\text &b\end{aligned}`} {
		if _, err := Layout(src, 20, fixed); err == nil || !strings.Contains(err.Error(), "missing argument") {
			t.Errorf("%s: expected missing argument error, got %v", src, err)
		}
	}
}

func TestMathrmMathMode(t *testing.T) {
	// Issue #359: \mathrm{m/s^2} must parse math scripts in upright mode.
	for _, render := range []func(string, float32, Measure) (Box, error){LayoutInline, Layout} {
		b, err := render(`\mathrm{m/s^2}`, 20, fixed)
		if err != nil {
			t.Fatalf("layout failed: %v", err)
		}
		if got := strings.Join(texts(b), ""); got != "m/s2" {
			t.Fatalf("texts = %q, want %q", got, "m/s2")
		}
		var base, sup Op
		for _, op := range b.Ops {
			if op.Error {
				t.Fatalf("unexpected error op: %+v", op)
			}
			if op.Kind == "text" && op.Italic {
				t.Fatalf("expected upright op inside \\mathrm: %+v", op)
			}
			switch op.Text {
			case "s":
				base = op
			case "2":
				sup = op
			}
		}
		if base.Text != "s" || sup.Text != "2" {
			t.Fatalf("missing s or superscript 2: %+v", b.Ops)
		}
		if sup.Size >= base.Size || sup.Y >= base.Y || sup.X <= base.X {
			t.Fatalf("superscript 2 not placed above and right of s: sup=%+v base=%+v", sup, base)
		}
	}

	// Chemical formula and compound unit with binary dot and negative exponent.
	chem := layout(t, `\mathrm{H_2O}`)
	if got := strings.Join(texts(chem), ""); got != "H2O" {
		t.Fatalf("\\mathrm{H_2O} texts = %q, want %q", got, "H2O")
	}
	var hOp, sub2 Op
	for _, op := range chem.Ops {
		if op.Kind == "text" && op.Italic {
			t.Fatalf("expected upright op in \\mathrm{H_2O}: %+v", op)
		}
		if op.Text == "H" {
			hOp = op
		}
		if op.Text == "2" {
			sub2 = op
		}
	}
	if sub2.Size >= hOp.Size || sub2.Y <= hOp.Y {
		t.Fatalf("subscript 2 not placed below H: sub=%+v base=%+v", sub2, hOp)
	}

	unit := layout(t, `\mathrm{m\cdot s^{-2}}`)
	if got := strings.Join(texts(unit), ""); got != "m·s−2" {
		t.Fatalf("\\mathrm{m\\cdot s^{-2}} texts = %q, want %q", got, "m·s−2")
	}

	// Scope of \mathrm does not leak to following variables.
	diff := layout(t, `\mathrm{d}x`)
	if len(diff.Ops) != 2 || diff.Ops[0].Text != "d" || diff.Ops[0].Italic || diff.Ops[1].Text != "x" || !diff.Ops[1].Italic {
		t.Fatalf("\\mathrm{d}x ops = %+v", diff.Ops)
	}

	// Explicit math spacing inside \mathrm adds width instead of literal text.
	tight := layout(t, `\mathrm{ab}`)
	spaced := layout(t, `\mathrm{a\;b}`)
	if want := 5.0 * 20 / 18; math.Abs(float64(spaced.W-tight.W)-want) > 0.01 {
		t.Fatalf("\\mathrm{a\\;b} added width = %g, want %g", spaced.W-tight.W, want)
	}

	// Empty argument and unknown command inside \mathrm behave like math mode.
	if _, err := Layout(`\mathrm{}`, 20, fixed); err != nil {
		t.Fatalf("\\mathrm{} failed: %v", err)
	}
	unk := layout(t, `\mathrm\foo`)
	if len(unk.Ops) != 1 || unk.Ops[0].Text != `\foo` || !unk.Ops[0].Error {
		t.Fatalf("\\mathrm\\foo ops = %+v", unk.Ops)
	}
}
