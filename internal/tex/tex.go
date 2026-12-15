// Package tex typesets the TeX of math blocks: the common subset of LaTeX
// math people write in notes — letters, numbers and operators, Greek and
// symbols, scripts, fractions, roots, big operators with limits, function
// names, text, accents, \left…\right delimiters, matrices, cases and
// several lines. It lays a formula out into boxes and drawing operations;
// the caller measures text and draws, so the package has no dependency on
// the window.
package tex

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Measure supplies advance and line metrics, plus optional ink bounds.
// Ink may report equal bounds with ok=true for text with no visible ink.
type Measure struct {
	Text func(face Face, text string, size float32, italic, bold bool) (w, ascent, descent float32)
	Ink  func(face Face, text string, size float32, italic, bold bool) (top, bottom float32, ok bool)
	// GlyphRight measures a glyph's right ink edge from its baseline origin.
	GlyphRight func(face Face, glyph rune, size float32, italic, bold bool) (right float32, ok bool)
}

// Face selects a specific family instead of the default math font cascade.
type Face uint8

const (
	FaceDefault Face = iota
	FaceAMS
)

// Op is one thing a formula draws, in DIPs from the origin of its box, the
// left end of its baseline, y growing downwards.
type Op struct {
	// Kind is "text", "rule", "dash-h", "dash-v", "frame", "path" (a stroked polyline), or "outline" (a filled contour).
	Kind string
	// X and Y place text by its baseline's left end, and a rule (solid or
	// dashed), frame or outline by its top left corner.
	X, Y float32
	Text string
	// Unicode overrides a glyph's extracted text when the visible symbol is composed.
	Unicode rune
	Face    Face
	Size    float32
	Italic  bool
	Bold    bool
	// Error marks text TeX did not understand, drawn as a warning.
	Error bool
	// W is a text run's measured advance. W and H give the size of rules,
	// frames, dashes and outlines.
	W, H float32
	// Points are a path's; Width is the stroke width of a path or frame.
	Points [][2]float32
	Width  float32
	// Outline is a filled path in local coordinates relative to X, Y.
	Outline []PathStep
}

// PathVerb is a command in a filled outline.
type PathVerb uint8

const (
	PathMove PathVerb = iota
	PathLine
	PathCurve
	PathClose
)

// PathStep uses P for the end point of a move, line or cubic Bézier.
// C1 and C2 are the cubic's control points.
type PathStep struct {
	Verb      PathVerb
	P, C1, C2 [2]float32
}

// Box is a laid out formula: its width, how far it reaches above and below
// its baseline, and what it draws.
type Box struct {
	W, Ascent, Descent float32
	Ops                []Op
}

// Layout typesets src at size DIPs, as display math. It fails on TeX it
// cannot read, as unbalanced braces; commands it does not know show as
// written, marked as errors.
func Layout(src string, size float32, m Measure) (Box, error) {
	return layoutMode(src, size, m, true)
}

// LayoutWidth typesets src as display math within a column of lineWidth DIPs,
// placing equation tags (\tag, \tag*) flush right while keeping the formula
// centered. When lineWidth <= 0 or no tag is present, the box keeps its
// natural width.
func LayoutWidth(src string, size, lineWidth float32, m Measure) (Box, error) {
	return layoutModeWidth(src, size, lineWidth, m, true)
}

// LayoutInline uses text-style operators and side limits within a sentence.
func LayoutInline(src string, size float32, m Measure) (Box, error) {
	return layoutMode(src, size, m, false)
}

// LayoutInlineWidth typesets inline math within lineWidth DIPs, wrapping long
// equations at top-level relation or binary operators before scaling down.
func LayoutInlineWidth(src string, size, lineWidth float32, m Measure) (Box, error) {
	return layoutModeWidth(src, size, lineWidth, m, false)
}

func layoutMode(src string, size float32, m Measure, display bool) (Box, error) {
	return layoutModeWidth(src, size, 0, m, display)
}

func layoutModeWidth(src string, size, lineWidth float32, m Measure, display bool) (Box, error) {
	p := &parser{src: src}
	lines, err := p.lines(nil, p.list)
	if err != nil {
		return Box{}, err
	}
	if p.pos < len(p.src) {
		return Box{}, fmt.Errorf("tex: unexpected %q", p.src[p.pos:])
	}
	l := &layouter{m: m}
	return l.lines(lines, size, lineWidth, display), nil
}

// node is a parsed piece of a formula.
type node struct {
	kind string // "ord", "op", "bin", "rel", "open", "close", "punct", "text", "space", "group", "bold", "frac", "sqrt", "big", "func", "accent", "delim", "matrix", "error"
	text string
	// italic is a variable's style.
	italic bool
	face   Face
	// args holds the math lists in a command's arguments or a substack's rows.
	args [][]*node
	sup  []*node
	sub  []*node
	// hasSup and hasSub tell an empty script ("x^{}") from none.
	hasSup, hasSub bool
	// limits puts a big operator's scripts above and below it.
	limits bool
	// rows are a matrix's cells and env its environment. rowGaps is extra
	// spacing (in em) after each row of a matrix or substack.
	rows    [][][]*node
	rowGaps []float32
	env     string
	array   *arrayFormat
	// open and close are a delimited list's delimiters; space a space's
	// width in em.
	open, close string
	space       float32
}

type parsedLine struct {
	nodes    []*node
	gapAfter float32
}

const maxNestingDepth = 64

type parser struct {
	src       string
	pos       int
	depth     int
	lastBreak float32
	roman     bool // Latin variables are upright after a scoped \rm declaration.
}

func (p *parser) enter() error {
	if p.depth >= maxNestingDepth {
		return errors.New("tex: expression nested too deeply")
	}
	p.depth++
	return nil
}

func (p *parser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		p.pos++
	}
}

// command reads the name of the command whose backslash is at pos.
func (p *parser) command() string {
	p.pos++ // the backslash
	start := p.pos
	for p.pos < len(p.src) && (p.src[p.pos] >= 'a' && p.src[p.pos] <= 'z' || p.src[p.pos] >= 'A' && p.src[p.pos] <= 'Z') {
		p.pos++
	}
	if p.pos == start && p.pos < len(p.src) {
		_, n := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += n
	}
	return p.src[start:p.pos]
}

// lines reads lists separated by \\ until the end, a closing brace, \right
// or \end, which stop is set to. Ordinary line breaks share declarations
// within the formula. Alignment rows use scopedList to give each row a group.
func (p *parser) lines(stop *string, readLine func() ([]*node, string, error)) ([]parsedLine, error) {
	roman := p.roman
	defer func() { p.roman = roman }()
	var out []parsedLine
	for {
		list, end, err := readLine()
		if err != nil {
			return nil, err
		}
		gap := float32(0)
		if end == `\\` {
			gap = p.lastBreak
		}
		out = append(out, parsedLine{nodes: list, gapAfter: gap})
		if end != `\\` {
			if stop != nil {
				*stop = end
			} else if end != "" {
				return nil, fmt.Errorf("tex: unexpected %s", end)
			}
			return out, nil
		}
	}
}

func (p *parser) lineBreakSpace() float32 {
	p.skipSpace()
	if p.peek() == '*' {
		p.pos++
	}
	bracketSave := p.pos
	p.skipSpace()
	if p.peek() != '[' {
		p.pos = bracketSave
		return 0
	}
	rest := p.src[p.pos+1:]
	end := strings.IndexByte(rest, ']')
	if end < 0 {
		p.pos = bracketSave
		return 0
	}
	inner := rest[:end]
	if strings.ContainsRune(inner, '\n') {
		p.pos = bracketSave
		return 0
	}
	em, ok := parseDimenEm(inner)
	if !ok {
		p.pos = bracketSave
		return 0
	}
	p.pos += 1 + end + 1
	if em < -1.0 {
		em = -1.0
	} else if em > 6.0 {
		em = 6.0
	}
	return em
}

func parseDimenEm(s string) (float32, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := false
	dot := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits = true
			i++
			continue
		}
		if c == '.' && !dot {
			dot = true
			i++
			continue
		}
		break
	}
	if !digits {
		return 0, false
	}
	val, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, false
	}
	unit := strings.ToLower(strings.TrimSpace(s[i:]))
	var scale float64
	switch unit {
	case "em":
		scale = 1
	case "pt":
		scale = 0.1
	case "ex":
		scale = 0.45
	case "px":
		scale = 0.075
	case "bp":
		scale = 0.1
	case "pc":
		scale = 1.2
	case "mm":
		scale = 0.2845
	case "cm":
		scale = 2.845
	case "in":
		scale = 7.227
	case "mu":
		scale = 1.0 / 18.0
	default:
		return 0, false
	}
	return float32(val * scale), true
}

// scopedList keeps font declarations inside a braced group or alignment cell.
func (p *parser) scopedList() ([]*node, string, error) {
	roman := p.roman
	defer func() { p.roman = roman }()
	return p.list()
}

// list reads atoms until the end of the source or a terminator: "}",
// "&", `\\`, `\right`, `\end`, which it returns (consumed but for \right
// and \end, whose arguments the caller reads).
func (p *parser) list() ([]*node, string, error) {
	p.lastBreak = 0
	var out []*node
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return out, "", nil
		}
		switch c := p.peek(); c {
		case '}':
			p.pos++
			return out, "}", nil
		case '&':
			p.pos++
			return out, "&", nil
		case '^', '_', '\'':
			script, err := p.script()
			if err != nil {
				return nil, "", err
			}
			if len(out) == 0 {
				out = append(out, &node{kind: "ord"})
			}
			last := out[len(out)-1]
			if c == '_' {
				last.sub, last.hasSub = script, true
			} else {
				if last.hasSup {
					return nil, "", errors.New("tex: double superscript")
				}
				last.sup, last.hasSup = script, true
			}
			continue
		case '\\':
			save := p.pos
			name := p.command()
			switch name {
			case `\`:
				p.lastBreak = p.lineBreakSpace()
				return out, `\\`, nil
			case "right", "end":
				p.pos = save
				return out, `\` + name, nil
			case "rm":
				p.roman = true
				continue
			case "limits", "nolimits", "displaystyle", "textstyle", "notag", "nonumber":
				if name == "limits" && len(out) > 0 {
					out[len(out)-1].limits = true
				}
				if name == "nolimits" && len(out) > 0 {
					out[len(out)-1].limits = false
				}
				continue
			}
			n, err := p.commandNode(name)
			if err != nil {
				return nil, "", err
			}
			out = append(out, n)
		case '{':
			if err := p.enter(); err != nil {
				return nil, "", err
			}
			p.pos++
			inner, end, err := p.scopedList()
			p.depth--
			if err != nil {
				return nil, "", err
			}
			if end != "}" {
				return nil, "", errors.New("tex: unbalanced braces")
			}
			out = append(out, &node{kind: "group", args: [][]*node{inner}})
		default:
			r, n := utf8.DecodeRuneInString(p.src[p.pos:])
			p.pos += n
			out = append(out, p.charNode(r))
		}
	}
}

// script reads a postfix script. TeX groups successive primes and any
// immediately following ^ argument in a single superscript.
func (p *parser) script() ([]*node, error) {
	if p.peek() != '\'' {
		p.pos++
		return p.argument()
	}
	var primes []*node
	for p.peek() == '\'' {
		p.pos++
		primes = append(primes, p.charNode('\''))
		p.skipSpace()
	}
	if p.peek() == '^' {
		p.pos++
		tail, err := p.argument()
		return append(primes, tail...), err
	}
	return primes, nil
}

// argument reads a command's argument: a group or one atom.
func (p *parser) argument() ([]*node, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, errors.New("tex: missing argument")
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	switch c := p.peek(); c {
	case '{':
		p.pos++
		inner, end, err := p.scopedList()
		if err != nil {
			return nil, err
		}
		if end != "}" {
			return nil, errors.New("tex: unbalanced braces")
		}
		return inner, nil
	case '\\':
		name := p.command()
		n, err := p.commandNode(name)
		if err != nil {
			return nil, err
		}
		return []*node{n}, nil
	case '}', '^', '_', '&':
		return nil, errors.New("tex: missing argument")
	}
	r, n := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += n
	return []*node{p.charNode(r)}, nil
}

// rawArgument reads a group's text as written, for environment names,
// array specs, and as the underlying scanner for textRawArgument.
func (p *parser) rawArgument() (string, error) {
	p.skipSpace()
	if p.peek() != '{' {
		if p.pos >= len(p.src) {
			return "", errors.New("tex: missing argument")
		}
		start := p.pos
		_, n := utf8.DecodeRuneInString(p.src[start:])
		p.pos += n
		return p.src[start:p.pos], nil
	}
	depth, start := 0, p.pos+1
	for i := p.pos; i < len(p.src); i++ {
		switch p.src[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				p.pos = i + 1
				return p.src[start:i], nil
			}
		}
	}
	return "", errors.New("tex: unbalanced braces")
}

// textRawArgument reads a group or a single TeX token, keeping its source bytes.
func (p *parser) textRawArgument() (string, error) {
	p.skipSpace()
	switch p.peek() {
	case '}', '^', '_', '&':
		return "", errors.New("tex: missing argument")
	case '\\':
		start := p.pos
		p.command()
		return p.src[start:p.pos], nil
	}
	return p.rawArgument()
}

func isLiteralTextEscape(cmd string) bool {
	return len(cmd) == 1 && strings.IndexByte("{}#$%&_ ", cmd[0]) >= 0
}

// formatTextArgument decodes literal symbols and spacing commands and maps
// ordinary letters and digits to the requested alphabet. Other control
// sequences and unmapped source bytes are copied verbatim.
func formatTextArgument(raw string, alphabet map[rune]rune) string {
	if alphabet == nil && strings.IndexByte(raw, '\\') < 0 {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	scan := parser{src: raw}
	for scan.pos < len(raw) {
		start := scan.pos
		if scan.peek() == '\\' {
			cmd := scan.command()
			if isLiteralTextEscape(cmd) {
				b.WriteString(cmd)
				continue
			}
			if width, ok := spaces[cmd]; ok {
				b.WriteString(mathSpaceText(width))
				continue
			}
		} else {
			r, n := utf8.DecodeRuneInString(raw[start:])
			scan.pos += n
			if mapped, ok := alphabet[r]; ok {
				b.WriteRune(mapped)
				continue
			}
		}
		b.WriteString(raw[start:scan.pos])
	}
	return b.String()
}

// delimiter reads the delimiter after \left, \right or \big: a character,
// a command naming one, or "." for none.
func (p *parser) delimiter() (string, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return "", errors.New("tex: missing delimiter")
	}
	if p.peek() == '\\' {
		name := p.command()
		s := symbols[name]
		if s.kind == "open" || s.kind == "close" || name == "vert" || name == "Vert" || name == "|" {
			return s.text, nil
		}
		return "", fmt.Errorf("tex: unknown delimiter \\%s", name)
	}
	r, n := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += n
	if r == '.' {
		return "", nil
	}
	return mathChar(r), nil
}

func mathChar(r rune) string {
	switch r {
	case '|':
		return "∣"
	case '‖':
		return "∥"
	}
	return string(r)
}

func (p *parser) charNode(r rune) *node {
	s := mathChar(r)
	switch {
	case unicode.IsLetter(r) && r < 0x2000:
		italic := r < 0x370 || r >= 0x3b1 && r <= 0x3c9
		if p.roman && unicode.Is(unicode.Latin, r) {
			italic = false
		}
		return &node{kind: "ord", text: s, italic: italic}
	case strings.ContainsRune("+−-*±∓×÷·∘", r):
		if r == '-' {
			s = "−"
		}
		if r == '*' {
			s = "∗"
		}
		return &node{kind: "bin", text: s}
	case strings.ContainsRune("=<>≤≥⩽⩾⪯⪰≠≈≡∼∈∉∵∴:", r):
		return &node{kind: "rel", text: s}
	case strings.ContainsRune("([", r):
		return &node{kind: "open", text: s}
	case strings.ContainsRune(")]", r):
		return &node{kind: "close", text: s}
	case strings.ContainsRune(",;", r):
		return &node{kind: "punct", text: s}
	case r == '\'':
		return &node{kind: "ord", text: "′"}
	}
	return &node{kind: "ord", text: s}
}

// commandNode reads what follows a command's name.
func (p *parser) commandNode(name string) (*node, error) {
	if s, ok := symbols[name]; ok {
		n := &node{kind: s.kind, text: s.text, italic: s.italic}
		return n, nil
	}
	if s, ok := bigOps[name]; ok {
		return &node{kind: "big", text: s, limits: !strings.Contains("∫∬∭∮", s)}, nil
	}
	if functions[name] {
		return &node{kind: "func", text: name, limits: limitFunctions[name]}, nil
	}
	if w, ok := spaces[name]; ok {
		return &node{kind: "space", space: w}, nil
	}
	if a, ok := accents[name]; ok {
		base, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: "accent", text: a, args: [][]*node{base}}, nil
	}
	switch name {
	case "boldsymbol":
		body, err := p.argument()
		if err != nil {
			return nil, err
		}
		n := &node{kind: "bold", args: [][]*node{body}}
		if len(body) == 1 && !body[0].hasSup && !body[0].hasSub {
			n.italic = body[0].italic
			n.limits = body[0].limits
		}
		return n, nil
	case "tag":
		return p.tagNode()
	case "boxed", "pmod", "pod":
		body, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: name, args: [][]*node{body}}, nil
	case "mod", "bmod":
		return &node{kind: name}, nil
	case "overbrace", "underbrace", "overbracket", "underbracket":
		body, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: "hbrace", text: name, args: [][]*node{body}}, nil
	case "overset", "underset", "stackrel":
		label, err := p.argument()
		if err != nil {
			return nil, err
		}
		body, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: "stacklabel", text: name, args: [][]*node{body, label}}, nil
	case "substack":
		return p.substack()
	case "frac", "dfrac", "tfrac", "binom", "cfrac":
		num, err := p.argument()
		if err != nil {
			return nil, err
		}
		den, err := p.argument()
		if err != nil {
			return nil, err
		}
		n := &node{kind: "frac", args: [][]*node{num, den}}
		if name == "binom" {
			n.text = "binom"
		}
		return n, nil
	case "sqrt":
		var index []*node
		p.skipSpace()
		if p.peek() == '[' {
			if p.depth >= maxNestingDepth {
				return nil, errors.New("tex: expression nested too deeply")
			}
			p.pos++
			end := strings.IndexByte(p.src[p.pos:], ']')
			if end < 0 {
				return nil, errors.New("tex: unclosed [")
			}
			sub := &parser{src: p.src[p.pos : p.pos+end], depth: p.depth + 1, roman: p.roman}
			var err error
			if index, _, err = sub.list(); err != nil {
				return nil, err
			}
			p.pos += end + 1
		}
		radicand, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: "sqrt", args: [][]*node{radicand, index}}, nil
	case "emptyset", "varnothing":
		return &node{kind: "ord", text: "∅", face: FaceAMS}, nil
	case "mathrm":
		roman := p.roman
		p.roman = true
		body, err := p.argument()
		p.roman = roman
		if err != nil {
			return nil, err
		}
		return &node{kind: "group", args: [][]*node{mergePlainOrd(body)}}, nil
	case "text", "textrm", "operatorname", "textit", "mbox", "mathbf", "textbf", "mathit", "mathsf", "mathtt", "mathcal", "mathbb":
		raw, err := p.textRawArgument()
		if err != nil {
			return nil, err
		}
		n := &node{kind: "text"}
		var alphabet map[rune]rune
		switch name {
		case "operatorname":
			n.kind = "func"
		case "mathit", "textit":
			n.italic = true
		case "mathbb":
			alphabet = blackboard
		case "mathcal":
			alphabet = calligraphic
		}
		n.text = formatTextArgument(raw, alphabet)
		return n, nil
	case "left":
		if err := p.enter(); err != nil {
			return nil, err
		}
		defer func() { p.depth-- }()
		open, err := p.delimiter()
		if err != nil {
			return nil, err
		}
		var stop string
		inner, err := p.lines(&stop, p.list)
		if err != nil {
			return nil, err
		}
		if stop != `\right` {
			return nil, errors.New(`tex: \left without \right`)
		}
		p.command()
		closing, err := p.delimiter()
		if err != nil {
			return nil, err
		}
		n := &node{kind: "delim", open: open, close: closing}
		if len(inner) == 1 {
			n.args = [][]*node{inner[0].nodes}
		} else {
			rows, rowGaps := linesToRows(inner)
			n.args = [][]*node{{&node{kind: "matrix", env: "lines", rows: rows, rowGaps: rowGaps}}}
		}
		return n, nil
	case "not":
		arg, err := p.argument()
		if err != nil {
			return nil, err
		}
		if len(arg) == 1 && !arg[0].hasSup && !arg[0].hasSub {
			if neg, ok := negatedSymbols[arg[0].text]; ok {
				return &node{kind: arg[0].kind, text: neg, italic: false}, nil
			}
		}
		return &node{kind: "not", args: [][]*node{arg}}, nil
	case "xrightarrow", "xleftarrow", "xleftrightarrow":
		below, _, err := p.optionalBracketArg()
		if err != nil {
			return nil, err
		}
		above, err := p.argument()
		if err != nil {
			return nil, err
		}
		return &node{kind: "xarrow", text: name, args: [][]*node{above, below}}, nil
	case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr":
		d, err := p.delimiter()
		if err != nil {
			return nil, err
		}
		return &node{kind: "ord", text: d}, nil
	case "begin":
		if err := p.enter(); err != nil {
			return nil, err
		}
		defer func() { p.depth-- }()
		env, err := p.rawArgument()
		if err != nil {
			return nil, err
		}
		var array *arrayFormat
		if env == "array" {
			spec, err := p.rawArgument()
			if err != nil {
				return nil, err
			}
			array = parseArrayFormat(spec)
		}
		var rows [][][]*node
		var rowGaps []float32
		var row [][]*node
		for {
			if array != nil && len(row) == 0 {
				if rules := p.arrayRowRules(); rules != "" {
					for len(array.horizontal) <= len(rows) {
						array.horizontal = append(array.horizontal, "")
					}
					array.horizontal[len(rows)] = rules
				}
			}
			cell, end, err := p.scopedList()
			if err != nil {
				return nil, err
			}
			row = append(row, cell)
			if end == "&" {
				continue
			}
			rows = append(rows, row)
			row = nil
			if end == `\\` {
				rowGaps = append(rowGaps, p.lastBreak)
				continue
			}
			rowGaps = append(rowGaps, 0)
			if end != `\end` {
				return nil, fmt.Errorf(`tex: \begin{%s} without \end`, env)
			}
			p.command()
			if closing, err := p.rawArgument(); err != nil || closing != env {
				return nil, fmt.Errorf(`tex: \begin{%s} ended by \end{%s}`, env, closing)
			}
			break
		}
		// A trailing \\ leaves an empty last row.
		if last := rows[len(rows)-1]; len(rows) > 1 && len(last) == 1 && len(last[0]) == 0 {
			rows = rows[:len(rows)-1]
			rowGaps = rowGaps[:len(rows)]
		}
		if array != nil && len(array.align) == 0 && len(array.horizontal) == 0 {
			array = nil
		}
		return &node{kind: "matrix", env: env, rows: rows, rowGaps: rowGaps, array: array}, nil
	}
	return &node{kind: "error", text: `\` + name}, nil
}

func (p *parser) substack() (*node, error) {
	p.skipSpace()
	out := &node{kind: "substack"}
	if p.peek() != '{' {
		body, err := p.argument()
		out.args = [][]*node{body}
		return out, err
	}
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	p.pos++
	var stop string
	lines, err := p.lines(&stop, p.scopedList)
	if err != nil {
		return nil, err
	}
	if stop != "}" {
		return nil, errors.New(`tex: expected } after \substack rows`)
	}
	if len(lines) > 1 && len(lines[len(lines)-1].nodes) == 0 {
		lines = lines[:len(lines)-1]
	}
	for _, line := range lines {
		out.args = append(out.args, line.nodes)
		out.rowGaps = append(out.rowGaps, line.gapAfter)
	}
	return out, nil
}

func (p *parser) optionalBracketArg() ([]*node, bool, error) {
	p.skipSpace()
	if p.peek() != '[' {
		return nil, false, nil
	}
	p.pos++
	start := p.pos
	depth, brace := 0, 0
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '\\':
			p.pos++
			if p.pos < len(p.src) {
				_, n := utf8.DecodeRuneInString(p.src[p.pos:])
				p.pos += n
			}
		case '{':
			brace++
			p.pos++
		case '}':
			if brace > 0 {
				brace--
			}
			p.pos++
		case '[':
			if brace == 0 {
				depth++
			}
			p.pos++
		case ']':
			if brace == 0 {
				if depth == 0 {
					if p.depth >= maxNestingDepth {
						return nil, false, errors.New("tex: expression nested too deeply")
					}
					inner := p.src[start:p.pos]
					p.pos++
					sub := &parser{src: inner, depth: p.depth + 1, roman: p.roman}
					nodes, end, err := sub.list()
					if err != nil {
						return nil, false, err
					}
					if end != "" || sub.pos < len(sub.src) {
						return nil, false, fmt.Errorf("tex: unexpected %q", end)
					}
					return nodes, true, nil
				}
				depth--
			}
			p.pos++
		default:
			p.pos++
		}
	}
	return nil, false, errors.New("tex: unclosed [")
}

// mergePlainOrd combines adjacent unscripted upright ordinary runs that share
// the same font face so identifiers like \mathrm{max\_num\_reqs} stay a single
// text run while preserving scripts, operators, and spaces inside \mathrm{...}.
func mergePlainOrd(nodes []*node) []*node {
	if len(nodes) < 2 {
		return nodes
	}
	canMerge := func(n *node) bool {
		return n.kind == "ord" && !n.italic && !n.hasSup && !n.hasSub && n.text != "" && n.text != "∉"
	}
	out := make([]*node, 0, len(nodes))
	for _, n := range nodes {
		if len(out) > 0 {
			prev := out[len(out)-1]
			if canMerge(prev) && canMerge(n) && prev.face == n.face {
				prev.text += n.text
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

func linesToRows(lines []parsedLine) ([][][]*node, []float32) {
	var rows [][][]*node
	var gaps []float32
	for _, l := range lines {
		rows = append(rows, [][]*node{l.nodes})
		gaps = append(gaps, l.gapAfter)
	}
	return rows, gaps
}

// tagNode parses \tag{...} or \tag*{...} in upright text mode (supporting
// spaces, escaped punctuation, text styling commands, and embedded $...$ math).
func (p *parser) tagNode() (*node, error) {
	starred := false
	p.skipSpace()
	if p.peek() == '*' {
		p.pos++
		starred = true
	}
	inner, err := p.textArgument()
	if err != nil {
		return nil, err
	}
	if !starred {
		wrapped := make([]*node, 0, len(inner)+2)
		wrapped = append(wrapped, &node{kind: "text", text: "("})
		wrapped = append(wrapped, inner...)
		wrapped = append(wrapped, &node{kind: "text", text: ")"})
		inner = wrapped
	}
	return &node{kind: "tag", args: [][]*node{inner}}, nil
}

func (p *parser) textArgument() ([]*node, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, errors.New("tex: missing argument")
	}
	switch p.peek() {
	case '{':
		p.pos++
		return p.textGroup()
	case '}', '^', '_', '&':
		return nil, errors.New("tex: missing argument")
	case '\\':
		return p.textEscape()
	default:
		r, n := utf8.DecodeRuneInString(p.src[p.pos:])
		p.pos += n
		return []*node{{kind: "text", text: string(r)}}, nil
	}
}

func (p *parser) textGroup() ([]*node, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer func() { p.depth-- }()
	var out []*node
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, &node{kind: "text", text: buf.String()})
			buf.Reset()
		}
	}
	for {
		if p.pos >= len(p.src) {
			return nil, errors.New("tex: unbalanced braces")
		}
		switch p.peek() {
		case '}':
			p.pos++
			flush()
			return out, nil
		case '{':
			p.pos++
			flush()
			sub, err := p.textGroup()
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		case '$':
			p.pos++
			flush()
			start := p.pos
			closed := false
			for p.pos < len(p.src) {
				if p.src[p.pos] == '\\' && p.pos+1 < len(p.src) {
					p.pos += 2
					continue
				}
				if p.src[p.pos] == '$' {
					closed = true
					break
				}
				p.pos++
			}
			if !closed {
				return nil, errors.New("tex: unclosed $ in text")
			}
			mathSrc := p.src[start:p.pos]
			p.pos++ // closing $
			sub := &parser{src: mathSrc, depth: p.depth}
			mathNodes, end, err := sub.list()
			if err != nil {
				return nil, err
			}
			if end != "" || sub.pos < len(sub.src) {
				return nil, fmt.Errorf("tex: unexpected %q in tag math", end)
			}
			out = append(out, &node{kind: "group", args: [][]*node{mathNodes}})
		case '\\':
			flush()
			esc, err := p.textEscape()
			if err != nil {
				return nil, err
			}
			out = append(out, esc...)
		default:
			r, n := utf8.DecodeRuneInString(p.src[p.pos:])
			p.pos += n
			if r == '\n' || r == '\r' || r == '\t' {
				r = ' '
			}
			buf.WriteRune(r)
		}
	}
}

func (p *parser) textEscape() ([]*node, error) {
	cmd := p.command()
	if isLiteralTextEscape(cmd) {
		return []*node{{kind: "text", text: cmd}}, nil
	}
	switch cmd {
	case "textbf", "mathbf":
		sub, err := p.textArgument()
		if err != nil {
			return nil, err
		}
		return []*node{{kind: "bold", args: [][]*node{sub}}}, nil
	case "textit", "emph", "mathit":
		sub, err := p.textArgument()
		if err != nil {
			return nil, err
		}
		for _, sn := range sub {
			if sn.kind == "text" {
				sn.italic = true
			}
		}
		return sub, nil
	case "text", "textrm", "mathrm", "mbox", "mathsf", "mathtt":
		return p.textArgument()
	default:
		if w, ok := spaces[cmd]; ok {
			return []*node{{kind: "space", space: w}}, nil
		}
		cn, err := p.commandNode(cmd)
		if err != nil {
			return nil, err
		}
		return []*node{cn}, nil
	}
}
