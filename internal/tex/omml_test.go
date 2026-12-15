package tex

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

const ommlNS = "http://schemas.openxmlformats.org/officeDocument/2006/math"

type xmlElem struct {
	Name     xml.Name
	Attrs    []xml.Attr
	Children []*xmlElem
	Text     string
}

func (e *xmlElem) attr(local string) (string, bool) {
	for _, a := range e.Attrs {
		if a.Name.Local == local {
			return a.Value, true
		}
	}
	return "", false
}

func (e *xmlElem) findAll(local string) []*xmlElem {
	var out []*xmlElem
	var walk func(n *xmlElem)
	walk = func(n *xmlElem) {
		if n.Name.Space == ommlNS && n.Name.Local == local {
			out = append(out, n)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(e)
	return out
}

func (e *xmlElem) allText() string {
	var b strings.Builder
	var walk func(n *xmlElem)
	walk = func(n *xmlElem) {
		if n.Name.Space == ommlNS && n.Name.Local == "t" {
			b.WriteString(n.Text)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(e)
	return b.String()
}

// parseAndValidateOMML parses raw OMML wrapped in a root element binding xmlns:m and xmlns:xml,
// checking XML 1.0 well-formedness and structural OOXML Math invariants.
func parseAndValidateOMML(t *testing.T, src, omml string, display bool) *xmlElem {
	t.Helper()
	for i := 0; i < len(omml); {
		r, w := utf8.DecodeRuneInString(omml[i:])
		if r == utf8.RuneError && w == 1 {
			t.Fatalf("%q produced invalid UTF-8 at byte %d: %q", src, i, omml)
		}
		if !isValidXML10Rune(r) {
			t.Fatalf("%q leaked illegal XML 1.0 rune U+%04X in output: %q", src, r, omml)
		}
		i += w
	}

	wrapped := `<root xmlns:m="` + ommlNS + `" xmlns:xml="http://www.w3.org/XML/1998/namespace">` + omml + `</root>`
	dec := xml.NewDecoder(strings.NewReader(wrapped))
	dec.Strict = true

	var stack []*xmlElem
	var root *xmlElem
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("%q produced ill-formed XML: %v\nomml: %s", src, err, omml)
		}
		switch tk := tok.(type) {
		case xml.StartElement:
			el := &xmlElem{Name: tk.Name, Attrs: append([]xml.Attr(nil), tk.Attr...)}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, el)
			} else {
				root = el
			}
			stack = append(stack, el)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(tk)
			}
		}
	}
	if root == nil || len(root.Children) != 1 {
		t.Fatalf("%q expected exactly 1 top-level OMML element, got %+v\nomml: %s", src, root, omml)
	}
	top := root.Children[0]
	if display {
		if top.Name.Space != ommlNS || top.Name.Local != "oMathPara" {
			t.Fatalf("%q display=true expected <m:oMathPara>, got <%s>\nomml: %s", src, top.Name.Local, omml)
		}
		if len(top.Children) != 1 || top.Children[0].Name.Local != "oMath" || top.Children[0].Name.Space != ommlNS {
			t.Fatalf("%q display=true expected single <m:oMath> inside <m:oMathPara>\nomml: %s", src, omml)
		}
	} else {
		if top.Name.Space != ommlNS || top.Name.Local != "oMath" {
			t.Fatalf("%q display=false expected <m:oMath>, got <%s>\nomml: %s", src, top.Name.Local, omml)
		}
	}

	validateOMMLInvariants(t, src, omml, top)
	return top
}

func validateOMMLInvariants(t *testing.T, src, omml string, root *xmlElem) {
	t.Helper()
	// 1. Validate <m:nary> child order and single-rune <m:chr>.
	for _, nary := range root.findAll("nary") {
		names := childLocals(nary)
		want := "naryPr,sub,sup,e"
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("%q <m:nary> children = %q, want %q\nomml: %s", src, got, want, omml)
		}
		naryPr := nary.Children[0]
		for _, c := range naryPr.Children {
			if c.Name.Local == "chr" {
				val, _ := c.attr("val")
				if utf8.RuneCountInString(val) != 1 {
					t.Fatalf("%q <m:naryPr><m:chr> must be 1 rune, got %q\nomml: %s", src, val, omml)
				}
			}
		}
		eElem := nary.Children[3]
		if len(eElem.Children) == 0 {
			t.Fatalf("%q <m:nary><m:e> must never be empty (Word drops operator)\nomml: %s", src, omml)
		}
	}

	// 2. Validate <m:acc> and <m:groupChr> single-rune <m:chr>.
	for _, acc := range root.findAll("accPr") {
		for _, c := range acc.Children {
			if c.Name.Local == "chr" {
				val, _ := c.attr("val")
				if utf8.RuneCountInString(val) != 1 {
					t.Fatalf("%q <m:accPr><m:chr> must be 1 rune, got %q", src, val)
				}
			}
		}
	}
	for _, gc := range root.findAll("groupChrPr") {
		for _, c := range gc.Children {
			if c.Name.Local == "chr" {
				val, _ := c.attr("val")
				if utf8.RuneCountInString(val) != 1 {
					t.Fatalf("%q <m:groupChrPr><m:chr> must be 1 rune, got %q", src, val)
				}
			}
		}
	}

	// 3. Validate <m:dPr> delimiters are <= 1 rune.
	for _, dpr := range root.findAll("dPr") {
		for _, c := range dpr.Children {
			if c.Name.Local == "begChr" || c.Name.Local == "endChr" {
				val, _ := c.attr("val")
				if utf8.RuneCountInString(val) > 1 {
					t.Fatalf("%q <m:%s> must be <= 1 rune, got %q", src, c.Name.Local, val)
				}
			}
		}
	}

	// 4. Validate <m:rad> child order.
	for _, rad := range root.findAll("rad") {
		got := strings.Join(childLocals(rad), ",")
		if got != "radPr,deg,e" && got != "deg,e" {
			t.Fatalf("%q <m:rad> children = %q\nomml: %s", src, got, omml)
		}
	}

	// 5. Validate <m:sSubSup> child order (e, sub, sup).
	for _, sss := range root.findAll("sSubSup") {
		if got := strings.Join(childLocals(sss), ","); got != "e,sub,sup" {
			t.Fatalf("%q <m:sSubSup> children = %q, want e,sub,sup", src, got)
		}
	}

	// 6. Validate <m:m> uniform column count across all <m:mr>.
	for _, m := range root.findAll("m") {
		var rowCols []int
		for _, c := range m.Children {
			if c.Name.Local == "mr" {
				cols := 0
				for _, cell := range c.Children {
					if cell.Name.Local != "e" {
						t.Fatalf("%q unexpected child <%s> in <m:mr>", src, cell.Name.Local)
					}
					cols++
				}
				if cols == 0 {
					t.Fatalf("%q empty <m:mr> in <m:m>", src)
				}
				rowCols = append(rowCols, cols)
			}
		}
		if len(rowCols) == 0 {
			t.Fatalf("%q <m:m> has no <m:mr> rows", src)
		}
		for idx, c := range rowCols {
			if c != rowCols[0] {
				t.Fatalf("%q ragged <m:m>: row 0 has %d cols, row %d has %d cols\nomml: %s", src, rowCols[0], idx, c, omml)
			}
		}
	}

	// 7. Validate <m:rPr> sequence order (nor < sty < aln).
	orderRank := map[string]int{"lit": 1, "nor": 2, "scr": 3, "sty": 4, "brk": 5, "aln": 6}
	for _, rpr := range root.findAll("rPr") {
		prev := 0
		for _, c := range rpr.Children {
			rk := orderRank[c.Name.Local]
			if rk == 0 || rk <= prev {
				t.Fatalf("%q invalid <m:rPr> sequence %v\nomml: %s", src, childLocals(rpr), omml)
			}
			prev = rk
		}
	}
}

func childLocals(el *xmlElem) []string {
	out := make([]string, len(el.Children))
	for i, c := range el.Children {
		out[i] = c.Name.Local
	}
	return out
}

func mustOMML(t *testing.T, src string, display bool) (string, *xmlElem) {
	t.Helper()
	got, err := ToOMML(src, display)
	if err != nil {
		t.Fatalf("ToOMML(%q, %v) failed: %v", src, display, err)
	}
	dom := parseAndValidateOMML(t, src, got, display)
	return got, dom
}

func TestDisplayAndInlineWrappers(t *testing.T) {
	disp, _ := mustOMML(t, `E = mc^2`, true)
	if !strings.HasPrefix(disp, "<m:oMathPara><m:oMath>") || !strings.HasSuffix(disp, "</m:oMath></m:oMathPara>") {
		t.Fatalf("unexpected display wrapper: %s", disp)
	}
	inl, _ := mustOMML(t, `E = mc^2`, false)
	if !strings.HasPrefix(inl, "<m:oMath>") || !strings.HasSuffix(inl, "</m:oMath>") || strings.Contains(inl, "oMathPara") {
		t.Fatalf("unexpected inline wrapper: %s", inl)
	}
}

func TestRunsStylesBoldAndText(t *testing.T) {
	// Italic variables have no forced sty="p", while upright Greek/symbols get sty="p".
	omml, dom := mustOMML(t, `x + \alpha + \Gamma + \partial + \hbar + 42`, false)
	if !strings.Contains(omml, `<m:r><m:t>x</m:t></m:r>`) {
		t.Errorf("expected default italic math run for x, got %s", omml)
	}
	if !strings.Contains(omml, `<m:r><m:t>α</m:t></m:r>`) {
		t.Errorf("expected default italic math run for alpha, got %s", omml)
	}
	for _, uprightSym := range []string{"Γ", "∂", "ℏ"} {
		want := `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>` + uprightSym + `</m:t></m:r>`
		if !strings.Contains(omml, want) {
			t.Errorf("expected upright style for %s: want %s in %s", uprightSym, want, omml)
		}
	}
	if got := dom.allText(); got != "x+α+Γ+∂+ℏ+42" {
		t.Errorf("allText = %q", got)
	}

	order, orderDOM := mustOMML(t, `{\rm A}\preceq\mathcal I\succeq I`, false)
	if got := orderDOM.allText(); got != "A⪯ℐ⪰I" {
		t.Errorf("matrix order text = %q", got)
	}
	if !strings.Contains(order, `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>A</m:t></m:r>`) ||
		!strings.Contains(order, `<m:r><m:t>I</m:t></m:r>`) {
		t.Errorf("expected upright A within the group and default italic I afterwards: %s", order)
	}

	// Bold italic vs bold upright scoping.
	boldOMML, _ := mustOMML(t, `\boldsymbol{x + \Gamma + 1}_i + y`, false)
	if !strings.Contains(boldOMML, `<m:r><m:rPr><m:sty m:val="bi"/></m:rPr><m:t>x</m:t></m:r>`) {
		t.Errorf("expected bold-italic x: %s", boldOMML)
	}
	if !strings.Contains(boldOMML, `<m:r><m:rPr><m:sty m:val="b"/></m:rPr><m:t>Γ</m:t></m:r>`) {
		t.Errorf("expected bold-upright Gamma: %s", boldOMML)
	}
	if !strings.Contains(boldOMML, `<m:r><m:rPr><m:sty m:val="b"/></m:rPr><m:t>1</m:t></m:r>`) {
		t.Errorf("expected bold-upright 1: %s", boldOMML)
	}
	if !strings.Contains(boldOMML, `<m:sub><m:r><m:t>i</m:t></m:r></m:sub>`) {
		t.Errorf("outer subscript should not be bold: %s", boldOMML)
	}

	// \text, \textit, \mathbb, \mathcal
	txtOMML, txtDOM := mustOMML(t, `\text{ if and only if } + \textit{note} + \mathbb{R} + \mathcal{L}`, false)
	if !strings.Contains(txtOMML, `<m:r><m:rPr><m:nor/></m:rPr><m:t xml:space="preserve"> if and only if </m:t></m:r>`) {
		t.Errorf("expected <m:nor/> with preserved spaces: %s", txtOMML)
	}
	if !strings.Contains(txtOMML, `<m:r><m:rPr><m:nor/><m:sty m:val="i"/></m:rPr><m:t xml:space="preserve">note</m:t></m:r>`) {
		t.Errorf("expected italic normal text run: %s", txtOMML)
	}
	if got := txtDOM.allText(); got != " if and only if +note+ℝ+ℒ" {
		t.Errorf("text allText = %q", got)
	}
}

func TestSpaces(t *testing.T) {
	cases := []struct {
		tex  string
		want string
	}{
		{`a \, b`, "\u2009"},
		{`a \thinspace b`, "\u2009"},
		{`a \: b`, "\u2005"},
		{`a \> b`, "\u2005"},
		{`a \; b`, "\u2004"},
		{`a \  b`, "\u2004"},
		{`a \enspace b`, "\u2004"},
		{`a \quad b`, "\u2003"},
		{`a \qquad b`, "\u2003\u2003"},
	}
	for _, tc := range cases {
		omml, dom := mustOMML(t, tc.tex, false)
		wantRun := `<m:r><m:rPr><m:nor/></m:rPr><m:t xml:space="preserve">` + tc.want + `</m:t></m:r>`
		if !strings.Contains(omml, wantRun) {
			t.Errorf("%s: missing %q in %s", tc.tex, wantRun, omml)
		}
		if got := dom.allText(); got != "a"+tc.want+"b" {
			t.Errorf("%s: allText = %q, want %q", tc.tex, got, "a"+tc.want+"b")
		}
	}

	// Negative space \! must be ignored cleanly.
	negOMML, negDOM := mustOMML(t, `x \! y`, false)
	if negDOM.allText() != "xy" || strings.Contains(negOMML, "xml:space") {
		t.Errorf("negative space should be ignored, got %s", negOMML)
	}
}

func TestFractionsBinomialsAndRoots(t *testing.T) {
	// Standard fractions (\frac, \dfrac, \tfrac, \cfrac)
	for _, cmd := range []string{`\frac`, `\dfrac`, `\tfrac`, `\cfrac`} {
		omml, dom := mustOMML(t, cmd+`{a+1}{b-1}`, true)
		if len(dom.findAll("f")) != 1 || len(dom.findAll("fPr")) != 0 {
			t.Errorf("%s: expected plain <m:f>, got %s", cmd, omml)
		}
	}

	// Binomial (\binom): noBar fraction inside () delimiter
	binomOMML, binomDOM := mustOMML(t, `\binom{n}{k}`, true)
	if !strings.Contains(binomOMML, `<m:fPr><m:type m:val="noBar"/></m:fPr>`) {
		t.Fatalf("expected noBar fraction for \\binom: %s", binomOMML)
	}
	if len(binomDOM.findAll("d")) != 1 {
		t.Fatalf("expected outer () <m:d> around \\binom: %s", binomOMML)
	}

	// Square root without degree vs nth root with degree
	sqrtOMML, sqrtDOM := mustOMML(t, `\sqrt{x^2 + 1}`, true)
	if !strings.Contains(sqrtOMML, `<m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e>`) {
		t.Fatalf("\\sqrt{x} missing degHide=1 + empty deg: %s", sqrtOMML)
	}
	if len(sqrtDOM.findAll("rad")) != 1 {
		t.Fatalf("expected 1 <m:rad>")
	}

	cubeOMML, _ := mustOMML(t, `\sqrt[3]{x}`, true)
	if strings.Contains(cubeOMML, "degHide") || !strings.Contains(cubeOMML, `<m:rad><m:deg><m:r><m:t>3</m:t></m:r></m:deg><m:e><m:r><m:t>x</m:t></m:r></m:e></m:rad>`) {
		t.Fatalf("\\sqrt[3]{x} unexpected OMML: %s", cubeOMML)
	}

	// Scripted root and empty script edge cases
	mustOMML(t, `\sqrt{x}^2 + x^{} + x_{} + {}_1^2 X + ^3`, false)
}

func TestPrimeShorthandOMML(t *testing.T) {
	got, _ := mustOMML(t, `P_i''`, false)
	want, _ := mustOMML(t, `P_i^{\prime\prime}`, false)
	if got != want {
		t.Fatalf("expected two primes and a subscript on P, got %s", got)
	}
}

func TestNaryOperatorsAndOperandConsumption(t *testing.T) {
	// 1. Display \sum_{i=1}^n x_i = S: undOvr, consumes x_i into <m:e>, leaves = S outside <m:nary>.
	sumDisp, sumDOM := mustOMML(t, `\sum_{i=1}^n x_i = S`, true)
	if !strings.Contains(sumDisp, `<m:chr m:val="∑"/><m:limLoc m:val="undOvr"/>`) {
		t.Fatalf("expected undOvr in display mode: %s", sumDisp)
	}
	if strings.Contains(sumDisp, "subHide") || strings.Contains(sumDisp, "supHide") {
		t.Fatalf("both limits present, should not hide sub or sup: %s", sumDisp)
	}
	naries := sumDOM.findAll("nary")
	if len(naries) != 1 {
		t.Fatalf("expected 1 <m:nary>, got %d", len(naries))
	}
	if gotE := naries[0].Children[3].allText(); gotE != "xi" {
		t.Fatalf("expected <m:nary><m:e> to consume operand x_i (got %q) and stop before '= S': %s", gotE, sumDisp)
	}
	if gotAll := sumDOM.allText(); gotAll != "i=1nxi=S" {
		t.Fatalf("unexpected total text %q", gotAll)
	}

	// 2. Inline \sum_{i=1}^n x_i uses subSup.
	sumInl, _ := mustOMML(t, `\sum_{i=1}^n x_i`, false)
	if !strings.Contains(sumInl, `<m:limLoc m:val="subSup"/>`) {
		t.Fatalf("expected subSup in inline mode: %s", sumInl)
	}

	// 3. Integral defaults to subSup even in display mode, unless \limits is given; consumes integrand up to dx.
	intDisp, intDOM := mustOMML(t, `\int_0^\infty x^2 e^{-x} \, dx = 2`, true)
	if !strings.Contains(intDisp, `<m:chr m:val="∫"/><m:limLoc m:val="subSup"/>`) {
		t.Fatalf("expected integral subSup default: %s", intDisp)
	}
	intE := intDOM.findAll("nary")[0].Children[3].allText()
	if intE != "x2e−x\u2009dx" {
		t.Fatalf("integral operand <m:e> = %q, want %q", intE, "x2e−x\u2009dx")
	}

	intLim, _ := mustOMML(t, `\int\limits_0^1 f(x) dx`, true)
	if !strings.Contains(intLim, `<m:limLoc m:val="undOvr"/>`) {
		t.Fatalf("expected undOvr for \\int\\limits in display mode: %s", intLim)
	}

	// 4. Partial / missing limits set subHide / supHide, and standalone operator gets zero-width placeholder in <m:e>.
	standalone, stDOM := mustOMML(t, `\sum_{i=1}`, true)
	if !strings.Contains(standalone, `<m:supHide m:val="1"/>`) || strings.Contains(standalone, `subHide`) {
		t.Fatalf("expected supHide=1 only: %s", standalone)
	}
	if eTxt := stDOM.findAll("nary")[0].Children[3].allText(); eTxt != "\u200b" {
		t.Fatalf("expected zero-width placeholder in standalone <m:nary><m:e>, got %q: %s", eTxt, standalone)
	}

	noLim, _ := mustOMML(t, `\prod a_i`, true)
	if !strings.Contains(noLim, `<m:subHide m:val="1"/><m:supHide m:val="1"/>`) {
		t.Fatalf("expected both subHide and supHide: %s", noLim)
	}

	// 5. All big operators and bold combinations validate cleanly.
	mustOMML(t, `\coprod_i A_i + \iint_D f + \iiint_V g + \oint_C \omega + \bigcup_n S_n + \bigcap_n T_n + \bigoplus V_i + \bigotimes W_i + \bigvee p_i + \bigwedge q_i`, true)
	mustOMML(t, `\boldsymbol{\sum}_{i=1}^n x_i + \boldsymbol{\sum_{i=1}^n} y_i + \boldsymbol{\sum_i}^n z_i`, true)
}

func TestOMMLOperandBoundaryWithStackedLabels(t *testing.T) {
	for _, tc := range []struct {
		name, source, operand, text string
	}{
		{"stackrel", `\sum_i x \stackrel{\text{def}}{=} y`, "x", "ix=defy"},
		{"overset relation", `\sum_i x \overset{\text{def}}{=} y`, "x", "ix=defy"},
		{"underset relation", `\sum_i x \underset{\text{def}}{=} y`, "x", "ix=defy"},
		{"ordinary annotation", `\sum_i \overset{*}{x}`, "x∗", "ix∗"},
		{"parenthesized relation", `\sum_i (x \overset{!}{=} y)`, "(x=!y)", "i(x=!y)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			omml, dom := mustOMML(t, tc.source, true)
			naries := dom.findAll("nary")
			if len(naries) != 1 {
				t.Fatalf("expected one n-ary operator: %s", omml)
			}
			if got := naries[0].Children[3].allText(); got != tc.operand {
				t.Fatalf("operand = %q, want %q: %s", got, tc.operand, omml)
			}
			if got := dom.allText(); got != tc.text {
				t.Fatalf("formula text = %q, want %q: %s", got, tc.text, omml)
			}
		})
	}
}

func TestMultiLetterFunctionsAndLimits(t *testing.T) {
	// 1. Standalone \lim_{x \to 0}: MUST emit <m:limLow> and ZERO <m:nary>!
	limStandalone, limDOM := mustOMML(t, `\lim_{x \to 0}`, true)
	if len(limDOM.findAll("nary")) != 0 {
		t.Fatalf("\\lim MUST NOT emit <m:nary>: %s", limStandalone)
	}
	if len(limDOM.findAll("limLow")) != 1 {
		t.Fatalf("expected <m:limLow> for \\lim_{x \\to 0}: %s", limStandalone)
	}

	// 2. \lim_{x \to 0} \frac{\sin x}{x} = 1: <m:func> with <m:limLow> in <m:fName> and fraction in <m:e>.
	limExpr, limExprDOM := mustOMML(t, `\lim_{x \to 0} \frac{\sin x}{x} = 1`, true)
	if len(limExprDOM.findAll("nary")) != 0 {
		t.Fatalf("multi-char operator emitted <m:nary>: %s", limExpr)
	}
	funcs := limExprDOM.findAll("func")
	if len(funcs) != 2 { // outer \lim and inner \sin
		t.Fatalf("expected 2 <m:func> elements (\\lim and \\sin), got %d: %s", len(funcs), limExpr)
	}

	// 3. Multi-letter operators with both sub and sup, \nolimits, \sin^2 x \cos^2 x, \operatorname.
	for _, src := range []string{
		`\limsup_{n \to \infty} a_n`,
		`\liminf_{n \to \infty} a_n`,
		`\max_{1 \le i \le n}^2 x_i`,
		`\min_{x \in S} f(x)`,
		`\sup_{x > 0} g(x)`,
		`\inf_{x > 0} g(x)`,
		`\det A = \gcd(a, b)`,
		`\lim\nolimits_{x \to 0} f(x)`,
		`\sin^2 \theta + \cos^2 \theta = 1`,
		`\sin x \cos y`,
		`\log_2(n) + \ln x`,
		`\operatorname{argmin}\limits_{x \in \mathbb{R}^n} \|Ax - b\|_2`,
		`\operatorname{Tr}(A) + \operatorname{id}`,
		`\boldsymbol{\lim}_{x \to 0} f(x)`,
	} {
		omml, dom := mustOMML(t, src, true)
		if len(dom.findAll("nary")) != 0 {
			t.Fatalf("%q unexpectedly emitted <m:nary>: %s", src, omml)
		}
	}
}

func TestAccentsBarsGroupBracesBoxedNotAndXArrows(t *testing.T) {
	// \overline / \underline -> <m:bar>
	barOMML, barDOM := mustOMML(t, `\overline{AB} + \underline{x + y}`, false)
	bars := barDOM.findAll("bar")
	if len(bars) != 2 || !strings.Contains(barOMML, `<m:pos m:val="top"/>`) || !strings.Contains(barOMML, `<m:pos m:val="bot"/>`) {
		t.Fatalf("expected top and bot <m:bar>: %s", barOMML)
	}

	// Combining accents -> <m:acc>
	accOMML, accDOM := mustOMML(t, `\hat{x} + \widehat{ab} + \tilde{y} + \widetilde{cd} + \vec{v} + \overrightarrow{PQ} + \dot{y}_3 + \ddot{y}_3 + \acute{a} + \grave{b} + \check{c} + \breve{d}`, false)
	if got := len(accDOM.findAll("acc")); got != 12 {
		t.Fatalf("expected 12 <m:acc> elements, got %d: %s", got, accOMML)
	}

	// \overbrace / \underbrace -> <m:groupChr> (+ <m:limUpp> / <m:limLow>)
	braceOMML, braceDOM := mustOMML(t, `\overbrace{a + b}^{k} = \underbrace{c + d}_{m}`, true)
	if len(braceDOM.findAll("groupChr")) != 2 || len(braceDOM.findAll("limUpp")) != 1 || len(braceDOM.findAll("limLow")) != 1 {
		t.Fatalf("expected 2 <m:groupChr> with limUpp and limLow: %s", braceOMML)
	}

	// \boxed, \not, \xrightarrow, \xleftarrow, \xleftrightarrow
	extOMML, extDOM := mustOMML(t, `\boxed{E = mc^2}^2 + \boxed{} + A \not\Rightarrow B + \not\alpha + X \xrightarrow{f} Y \xleftarrow[\text{sub}]{\text{sup}} Z \xleftrightarrow[a]{b} W`, true)
	if len(extDOM.findAll("borderBox")) != 3 {
		t.Fatalf("expected 3 <m:borderBox> (2 boxed + 1 slash \\not\\alpha): %s", extOMML)
	}
	if !strings.Contains(extOMML, `<m:strikeBLTR m:val="1"/>`) {
		t.Fatalf("expected strikeBLTR on \\not\\alpha: %s", extOMML)
	}
}

func TestDelimitersMatricesAndRaggedPadding(t *testing.T) {
	// \left ... \right including empty '.' delimiter and XML-escaped angle brackets
	delOMML, delDOM := mustOMML(t, `\left( \frac{1}{2} \right) + \left. \frac{dy}{dx} \right|_{x=0} + \left\{ x \right. + \left< u, v \right>`, true)
	if len(delDOM.findAll("d")) != 4 {
		t.Fatalf("expected 4 <m:d> elements: %s", delOMML)
	}
	if !strings.Contains(delOMML, `<m:begChr m:val=""/><m:endChr m:val="|"/>`) {
		t.Fatalf("expected empty begChr for \\left.: %s", delOMML)
	}
	if !strings.Contains(delOMML, `<m:begChr m:val="{"/><m:endChr m:val=""/>`) {
		t.Fatalf("expected empty endChr for \\right.: %s", delOMML)
	}
	if !strings.Contains(delOMML, `<m:begChr m:val="&lt;"/><m:endChr m:val="&gt;"/>`) {
		t.Fatalf("expected XML-escaped angle delimiters: %s", delOMML)
	}

	// All matrix environments and delimiters
	envCases := []struct {
		env      string
		beg, end string
		hasDelim bool
	}{
		{"matrix", "", "", false},
		{"array", "", "", false},
		{"pmatrix", "(", ")", true},
		{"bmatrix", "[", "]", true},
		{"Bmatrix", "{", "}", true},
		{"vmatrix", "|", "|", true},
		{"Vmatrix", "‖", "‖", true},
		{"cases", "{", "", true},
	}
	for _, tc := range envCases {
		argSpec := ""
		if tc.env == "array" {
			argSpec = "{cc}"
		}
		src := `\begin{` + tc.env + `}` + argSpec + ` 1 & 2 \\ 3 & 4 \end{` + tc.env + `}`
		omml, dom := mustOMML(t, src, true)
		if len(dom.findAll("m")) != 1 {
			t.Fatalf("%s: expected 1 <m:m>, got %s", tc.env, omml)
		}
		ds := dom.findAll("d")
		if tc.hasDelim {
			if len(ds) != 1 {
				t.Fatalf("%s: expected 1 <m:d>, got %d: %s", tc.env, len(ds), omml)
			}
			wantDPr := `<m:begChr m:val="` + tc.beg + `"/><m:endChr m:val="` + tc.end + `"/>`
			if !strings.Contains(omml, wantDPr) {
				t.Fatalf("%s: missing %s in %s", tc.env, wantDPr, omml)
			}
		} else if len(ds) != 0 {
			t.Fatalf("%s: expected bare <m:m> without <m:d>, got %s", tc.env, omml)
		}
	}

	// Ragged matrix rows MUST be padded with <m:e/> to uniform column count!
	raggedOMML, raggedDOM := mustOMML(t, `\begin{pmatrix} 1 & 2 & 3 \\ 4 \\ 5 & 6 \end{pmatrix}`, true)
	mrs := raggedDOM.findAll("mr")
	if len(mrs) != 3 {
		t.Fatalf("expected 3 matrix rows, got %d", len(mrs))
	}
	for idx, mr := range mrs {
		if len(mr.Children) != 3 {
			t.Fatalf("row %d has %d columns, want 3: %s", idx, len(mr.Children), raggedOMML)
		}
	}
	if strings.Count(raggedOMML, "<m:e/>") != 3 {
		t.Fatalf("expected 3 padded <m:e/> cells across ragged rows, got %s", raggedOMML)
	}
}

func TestMultiLineEquationsAndTags(t *testing.T) {
	// 1. Top-level multi-line with \\ and \\[8pt]
	mlOMML, mlDOM := mustOMML(t, `a = b + \rm c \\[8pt] d = e + f`, true)
	eqArrs := mlDOM.findAll("eqArr")
	if len(eqArrs) != 1 || len(eqArrs[0].Children) != 2 {
		t.Fatalf("expected <m:eqArr> with 2 rows: %s", mlOMML)
	}
	if strings.Contains(mlDOM.allText(), "8pt") {
		t.Fatalf("line break spacing leaked into text: %s", mlOMML)
	}
	if !strings.Contains(mlOMML, `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>d</m:t></m:r>`) {
		t.Errorf("the second line should inherit the upright font: %s", mlOMML)
	}

	// 2. Single-line \tag and \tag*
	tagOMML, tagDOM := mustOMML(t, `E = mc^2 \tag{1.2a}`, true)
	if len(tagDOM.findAll("eqArr")) != 1 || !strings.Contains(tagDOM.allText(), "(1.2a)") {
		t.Fatalf("expected <m:eqArr> preserving (1.2a): %s", tagOMML)
	}

	starOMML, starDOM := mustOMML(t, `a + b = c \tag*{[eq. A-1]}`, true)
	if len(starDOM.findAll("eqArr")) != 1 || !strings.Contains(starDOM.allText(), "[eq. A-1]") {
		t.Fatalf("expected <m:eqArr> preserving [eq. A-1]: %s", starOMML)
	}

	// 3. Multi-row align with & alignment points, per-row \tag, and \notag
	alignOMML, alignDOM := mustOMML(t, `\begin{align} x + y &= 1 \tag{1} \\ x - y &= 3 \notag \\ 2x &= 4 \tag{2} \end{align}`, true)
	arr := alignDOM.findAll("eqArr")
	if len(arr) != 1 || len(arr[0].Children) != 3 {
		t.Fatalf("expected 3-row <m:eqArr> for align: %s", alignOMML)
	}
	if len(alignDOM.findAll("aln")) != 3 {
		t.Fatalf("expected 3 <m:aln/> alignment markers in align: %s", alignOMML)
	}
	txt := alignDOM.allText()
	if !strings.Contains(txt, "(1)") || !strings.Contains(txt, "(2)") {
		t.Fatalf("missing row tags in align text %q: %s", txt, alignOMML)
	}

	// 4. Multi-line inside \left( ... \\ ... \right)
	mustOMML(t, `\left( a + b \\ c + d \right)`, true)
}

func TestXMLEscapingAndIllegalControlChars(t *testing.T) {
	// XML special chars < > & " '
	escOMML, escDOM := mustOMML(t, `x < y \land y > z \text{ a & b < "c" > 'd' }`, false)
	if !strings.Contains(escOMML, "&lt;") || !strings.Contains(escOMML, "&gt;") || !strings.Contains(escOMML, "&amp;") {
		t.Fatalf("expected XML entity escaping in %s", escOMML)
	}
	if got := escDOM.allText(); got != `x<y∧y>z a & b < "c" > 'd' ` {
		t.Fatalf("decoded XML text mismatch: %q", got)
	}

	// Illegal XML 1.0 control chars (<0x20 except \t\n\r, plus U+FFFE / U+FFFF) stripped cleanly, while \t is preserved
	dirty := "x\x00 + \x01y\x07\x0b\x0c\x1f + \ufffe\uffff + \\text{hi\x02\ufffeworld\t!}"
	cleanOMML, cleanDOM := mustOMML(t, dirty, false)
	if got := cleanDOM.allText(); got != "x+y++hiworld\t!" {
		t.Fatalf("sanitized text = %q, want %q\nomml: %s", got, "x+y++hiworld\t!", cleanOMML)
	}

	// Control char used as delimiter, standalone control-char formula, and invalid UTF-8 bytes
	mustOMML(t, "\\left\x01 x \\right)", false)
	mustOMML(t, "x\x00", false)
	mustOMML(t, "\x00", false)
	mustOMML(t, "\\text{bad\xff\xfebytes}", false)
}

func TestComplexRealWorldFormulas(t *testing.T) {
	formulas := []string{
		`f(z_0) = \frac{1}{2\pi i} \oint_\gamma \frac{f(z)}{z - z_0} \, dz`,
		`i\hbar \frac{\partial}{\partial t} \Psi(\boldsymbol{r}, t) = \left[ -\frac{\hbar^2}{2m}\nabla^2 + V(\boldsymbol{r}, t) \right] \Psi(\boldsymbol{r}, t)`,
		`\sum_{n=0}^{\infty} \frac{f^{(n)}(a)}{n!} (x - a)^n = \sum_{k=0}^n \binom{n}{k} a^k b^{n-k}`,
		`\left( \sum_{k=1}^n a_k b_k \right)^2 \le \left( \sum_{k=1}^n a_k^2 \right) \left( \sum_{k=1}^n b_k^2 \right)`,
		`\det \begin{bmatrix} a_{11} - \lambda & a_{12} & \cdots & a_{1n} \\ a_{21} & a_{22} - \lambda & \cdots & a_{2n} \\ \vdots & \vdots & \ddots & \vdots \\ a_{n1} & a_{n2} & \cdots & a_{nn} - \lambda \end{bmatrix} = 0`,
		`|x| = \begin{cases} x & \text{if } x \ge 0 \\ -x & \text{if } x < 0 \end{cases}`,
		`\begin{aligned} \nabla \cdot \boldsymbol{E} &= \frac{\rho}{\varepsilon_0} \\ \nabla \cdot \boldsymbol{B} &= 0 \\ \nabla \times \boldsymbol{E} &= -\frac{\partial \boldsymbol{B}}{\partial t} \\ \nabla \times \boldsymbol{B} &= \mu_0 \boldsymbol{J} + \mu_0 \varepsilon_0 \frac{\partial \boldsymbol{E}}{\partial t} \end{aligned}`,
		`\lim_{n \to \infty} \left( 1 + \frac{1}{n} \right)^n = e \tag{Euler}`,
		`\sqrt[3]{\frac{-q}{2} + \sqrt{\frac{q^2}{4} + \frac{p^3}{27}}} + \sqrt[3]{\frac{-q}{2} - \sqrt{\frac{q^2}{4} + \frac{p^3}{27}}}`,
	}
	for _, f := range formulas {
		mustOMML(t, f, true)
		mustOMML(t, f, false)
	}
}

func TestUnknownCommandsAndSyntaxErrors(t *testing.T) {
	// Unknown commands produce error nodes -> rendered in upright <m:r>, NOT returning an error!
	unkOMML, unkDOM := mustOMML(t, `\unknowncmd + \customop_1^2`, false)
	if !strings.Contains(unkOMML, `<m:r><m:rPr><m:sty m:val="p"/></m:rPr><m:t>\unknowncmd</m:t></m:r>`) {
		t.Fatalf("expected upright <m:r> for unknown command: %s", unkOMML)
	}
	if got := unkDOM.allText(); got != `\unknowncmd+\customop12` {
		t.Fatalf("unknown command allText = %q", got)
	}

	// Empty inputs and syntax errors MUST return non-nil error.
	badInputs := []string{
		"",
		"   ",
		"\n\t\r ",
		`{a`,
		`a}`,
		`\frac{a}`,
		`\frac{a}{b`,
		`\boxed`,
		`\boxed{x`,
		`\left( x`,
		`\right)`,
		`\begin{pmatrix} 1 & 2`,
		`\begin{pmatrix} 1 \end{bmatrix}`,
		`\end{pmatrix}`,
		`x^`,
		`x_`,
		`\sqrt[2`,
		`x = 1 \tag`,
		`x = 1 \tag{1`,
		`x = 1 \tag*`,
		`a & b`,
		strings.Repeat("{", 100) + "x" + strings.Repeat("}", 100),
	}
	for _, bad := range badInputs {
		if got, err := ToOMML(bad, true); err == nil {
			t.Errorf("ToOMML(%q) succeeded with %q, expected error", bad, got)
		}
		if got, err := ToOMML(bad, false); err == nil {
			t.Errorf("ToOMML(%q, false) succeeded with %q, expected error", bad, got)
		}
	}
}

func TestOMMLStackedAnnotationsSubstackModuloAndArrows(t *testing.T) {
	omml, dom := mustOMML(t, `\overbracket{a+b}^{k} + \underbracket{c+d}_{m}^{n} + a\overset{!}{=}b + a\underset{i}{\to}b + a\stackrel{\text{def}}{=}b`, true)
	if len(dom.findAll("groupChr")) != 2 || len(dom.findAll("limUpp")) != 3 || len(dom.findAll("limLow")) != 2 || len(dom.findAll("sSup")) != 1 {
		t.Fatalf("unexpected OMML structure for brackets and stack labels: %s", omml)
	}

	subOMML, subDOM := mustOMML(t, `\prod_{\substack{p\le A\\ p\mid x}} p`, true)
	if len(subDOM.findAll("nary")) != 1 || len(subDOM.findAll("m")) != 1 || len(subDOM.findAll("mr")) != 2 {
		t.Fatalf("expected <m:m> with 2 rows for \\substack: %s", subOMML)
	}

	modOMML, modDOM := mustOMML(t, `a\equiv b\pmod{5} + a\equiv b\mod 6 + a\equiv b\pod{7} + a\bmod 8`, false)
	modText := modDOM.allText()
	for _, want := range []string{"mod", "5", "6", "7", "8"} {
		if !strings.Contains(modText, want) {
			t.Fatalf("modulo OMML text %q missing %q: %s", modText, want, modOMML)
		}
	}
	if len(modDOM.findAll("d")) != 2 {
		t.Fatalf("expected 2 parenthesized <m:d> for \\pmod and \\pod: %s", modOMML)
	}

	arrOMML, arrDOM := mustOMML(t, `\overleftarrow{AB} + \overleftrightarrow{CD} + \underleftarrow{EF} + \underrightarrow{GH} + \underleftrightarrow{IJ}`, false)
	if len(arrDOM.findAll("acc")) != 2 || len(arrDOM.findAll("groupChr")) != 3 {
		t.Fatalf("expected 2 <m:acc> and 3 <m:groupChr> for stretchable arrows: %s", arrOMML)
	}
	if !strings.Contains(arrOMML, "\u20d6") || !strings.Contains(arrOMML, "\u20e1") {
		t.Fatalf("expected left/left-right combining arrow accents: %s", arrOMML)
	}

	normOMML, _ := mustOMML(t, `\left\| x \right\|`, false)
	if !strings.Contains(normOMML, `<m:begChr m:val="‖"/><m:endChr m:val="‖"/>`) {
		t.Fatalf("expected OMML double-bar delimiter ‖: %s", normOMML)
	}
}

func TestOMMLTextCommandEscapes(t *testing.T) {
	omml, dom := mustOMML(t, `\mathrm{max\_num\_reqs} \times \mathrm{attn\_dp\_size}`, false)
	if got := dom.allText(); got != "max_num_reqs×attn_dp_size" {
		t.Fatalf("issue #190 OMML text = %q, want %q\nomml: %s", got, "max_num_reqs×attn_dp_size", omml)
	}
	if strings.Contains(omml, `\`) {
		t.Fatalf("unexpected literal backslash in OMML: %s", omml)
	}

	opOMML, opDOM := mustOMML(t, `\operatorname{max\_val}(x)`, false)
	if got := opDOM.allText(); got != "max_val(x)" {
		t.Fatalf("operatorname OMML text = %q, want %q\nomml: %s", got, "max_val(x)", opOMML)
	}

	escOMML, escDOM := mustOMML(t, `\text{50\% \& \$10 \{a\}}`, false)
	if got := escDOM.allText(); got != "50% & $10 {a}" {
		t.Fatalf("text escape OMML text = %q, want %q\nomml: %s", got, "50% & $10 {a}", escOMML)
	}
	if !strings.Contains(escOMML, "&amp;") {
		t.Fatalf("expected XML-escaped ampersand in OMML: %s", escOMML)
	}

	unitOMML, unitDOM := mustOMML(t, `\mathrm{m/s^2}`, false)
	if got := unitDOM.allText(); got != "m/s2" {
		t.Fatalf("issue #359 OMML text = %q, want %q\nomml: %s", got, "m/s2", unitOMML)
	}
	if !strings.Contains(unitOMML, "<m:sSup>") {
		t.Fatalf("expected superscript in OMML for \\mathrm{m/s^2}: %s", unitOMML)
	}
}

func TestOMMLTextArgumentInvalidUTF8(t *testing.T) {
	for _, cmd := range []struct{ name, letter string }{
		{"text", "R"},
		{"mathcal", "ℛ"},
		{"mathbb", "ℝ"},
	} {
		prefix := `\` + cmd.name
		for _, tc := range []struct{ name, src, want string }{
			{"braced", prefix + "{R\\_\xff\xfe:\uFFFD}", cmd.letter + "_:\uFFFD"},
			{"unbraced", prefix + "\xff+" + prefix + "\uFFFD+" + prefix + `\_`, "+\uFFFD+_"},
		} {
			t.Run(cmd.name+"/"+tc.name, func(t *testing.T) {
				_, dom := mustOMML(t, tc.src, false)
				if got := dom.allText(); got != tc.want {
					t.Fatalf("%q OMML text = %q, want %q", tc.src, got, tc.want)
				}
			})
		}
	}
}
