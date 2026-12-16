package editor

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEvalCalcBefore(t *testing.T) {
	cases := []struct {
		name      string
		before    string
		wantOK    bool
		wantExpr  string
		wantRes   string
		wantHasEq bool
	}{
		// Issue #332 canonical example & core arithmetic
		{name: "issue example", before: "3.14*2.5+(144)^0.5", wantOK: true, wantExpr: "3.14*2.5+(144)^0.5", wantRes: "19.85"},
		{name: "issue example with equals", before: "3.14*2.5+(144)^0.5=", wantOK: true, wantExpr: "3.14*2.5+(144)^0.5", wantRes: "19.85", wantHasEq: true},
		{name: "issue example with spaced equals", before: "3.14*2.5+(144)^0.5 = ", wantOK: true, wantExpr: "3.14*2.5+(144)^0.5", wantRes: "19.85", wantHasEq: true},
		{name: "float precision cleanup", before: "0.1 + 0.2", wantOK: true, wantExpr: "0.1 + 0.2", wantRes: "0.3"},
		{name: "right associative power", before: "2^3^2", wantOK: true, wantExpr: "2^3^2", wantRes: "512"},
		{name: "double star power", before: "2**10", wantOK: true, wantExpr: "2**10", wantRes: "1024"},
		{name: "negative exponent", before: "2^-3", wantOK: true, wantExpr: "2^-3", wantRes: "0.125"},
		{name: "unary minus before power", before: "-2^2", wantOK: true, wantExpr: "-2^2", wantRes: "-4"},
		{name: "sqrt symbol", before: "√144 + 8", wantOK: true, wantExpr: "√144 + 8", wantRes: "20"},
		{name: "sqrt func", before: "sqrt(144) * 2", wantOK: true, wantExpr: "sqrt(144) * 2", wantRes: "24"},
		{name: "implicit multiplication", before: "2(3+4)", wantOK: true, wantExpr: "2(3+4)", wantRes: "14"},
		{name: "percent suffix", before: "200 * 15%", wantOK: true, wantExpr: "200 * 15%", wantRes: "30"},
		{name: "percent plus number", before: "50% + 10", wantOK: true, wantExpr: "50% + 10", wantRes: "10.5"},
		{name: "percent minus percent", before: "100% - 25%", wantOK: true, wantExpr: "100% - 25%", wantRes: "0.75"},
		{name: "percent plus percent", before: "20% + 30%", wantOK: true, wantExpr: "20% + 30%", wantRes: "0.5"},
		{name: "standalone percent with equals", before: "50%=", wantOK: true, wantExpr: "50%", wantRes: "0.5", wantHasEq: true},
		{name: "modulo binary", before: "10 % 3", wantOK: true, wantExpr: "10 % 3", wantRes: "1"},
		{name: "modulo negative paren", before: "10 % (-3)", wantOK: true, wantExpr: "10 % (-3)", wantRes: "1"},
		{name: "factorial", before: "5!", wantOK: true, wantExpr: "5!", wantRes: "120"},
		{name: "thousands separator", before: "1,200 * 3", wantOK: true, wantExpr: "1,200 * 3", wantRes: "3600"},
		{name: "multi-arg no-space 3 digits max", before: "max(1,234)", wantOK: true, wantExpr: "max(1,234)", wantRes: "234"},
		{name: "multi-arg no-space 3 digits min", before: "min(5,100)", wantOK: true, wantExpr: "min(5,100)", wantRes: "5"},
		{name: "multi-arg grouped thousands", before: "max((1,200+300),234)", wantOK: true, wantExpr: "max((1,200+300),234)", wantRes: "1500"},
		{name: "fullwidth symbols", before: "（12＋8）×3÷4＝", wantOK: true, wantExpr: "（12＋8）×3÷4", wantRes: "15", wantHasEq: true},
		{name: "embedded in Chinese prose", before: "本月预算合计：128*3+45", wantOK: true, wantExpr: "128*3+45", wantRes: "429"},
		{name: "embedded directly after CJK", before: "共3*4", wantOK: true, wantExpr: "3*4", wantRes: "12"},
		{name: "embedded in English prose", before: "total 10 + 25", wantOK: true, wantExpr: "10 + 25", wantRes: "35"},
		{name: "multi-arg function", before: "max(3, 9, 4) + min(2, 5)", wantOK: true, wantExpr: "max(3, 9, 4) + min(2, 5)", wantRes: "11"},
		{name: "pi constant", before: "round(2*pi)", wantOK: true, wantExpr: "round(2*pi)", wantRes: "6"},
		{name: "date with explicit equals still calculates", before: "2026-04-16=", wantOK: true, wantExpr: "2026-04-16", wantRes: "2006", wantHasEq: true},

		// False-positive guards
		{name: "plain number", before: "42", wantOK: false},
		{name: "standalone percent without equals", before: "50%", wantOK: false},
		{name: "negative number alone", before: "-42", wantOK: false},
		{name: "trailing space without equals", before: "1+2 ", wantOK: false},
		{name: "iso date dash", before: "2026-04-16", wantOK: false},
		{name: "iso date slash", before: "2026/04/16", wantOK: false},
		{name: "year month", before: "2026-04", wantOK: false},
		{name: "comparison equals", before: "1+2==", wantOK: false},
		{name: "not equals", before: "1+2!=", wantOK: false},
		{name: "timestamp tail", before: "12:30-14", wantOK: false},
		{name: "identifier glued", before: "v1+2", wantOK: false},
		{name: "url path tail", before: "https://example.com/1+2", wantOK: false},
		{name: "unbalanced paren", before: "(1+2", wantOK: false},
		{name: "division by zero", before: "10/0", wantOK: false},
		{name: "sqrt negative", before: "sqrt(-4)", wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := evalCalcBefore(tc.before)
			if ok != tc.wantOK {
				t.Fatalf("evalCalcBefore(%q) ok = %v, want %v (got=%+v)", tc.before, ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got.expr != tc.wantExpr || got.result != tc.wantRes || got.hasEquals != tc.wantHasEq {
				t.Fatalf("evalCalcBefore(%q) = {expr:%q, result:%q, hasEquals:%v}, want {expr:%q, result:%q, hasEquals:%v}",
					tc.before, got.expr, got.result, got.hasEquals, tc.wantExpr, tc.wantRes, tc.wantHasEq)
			}
		})
	}
}

func calcTester(markdown string) (*Editor, *ui.Tester) {
	e := New(markdown)
	tt := ui.NewTester(func() {
		c := ui.Current()
		w := c.Size().Get().Width
		View(e, Options{Width: w, Theme: c.Theme()})
	}, 900, 650)
	tt.Frame()
	return e, tt
}

func TestInlineCalcFlow(t *testing.T) {
	t.Run("equals mode accepts Enter and Tab", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("3.14*2.5+(144)^0.5=")
		tt.Frame()
		if !e.calc.open || e.calc.result != "19.85" || !e.calc.hasEquals {
			t.Fatalf("expected calc pill open with 19.85, got %+v", e.calc)
		}
		if !tt.HasText("19.85") || !tt.HasText("↵") {
			t.Fatalf("expected pill text 19.85 and ↵")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if e.Text() != "3.14*2.5+(144)^0.5=19.85" {
			t.Fatalf("after Enter got %q", e.Text())
		}
		if e.calc.open {
			t.Fatalf("pill should close after accepting")
		}
		// Undo restores the expression cleanly.
		tt.Key(ui.Cmd, ui.KeyZ)
		tt.Frame()
		if e.Text() != "3.14*2.5+(144)^0.5=" {
			t.Fatalf("after Cmd+Z got %q", e.Text())
		}
	})

	t.Run("spaced equals keeps spacing", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("12 + 34 =")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if e.Text() != "12 + 34 = 46" {
			t.Fatalf("got %q", e.Text())
		}
	})

	t.Run("without equals Tab appends and Enter still inserts newline", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("预算 120*8")
		tt.Frame()
		if !e.calc.open || e.calc.result != "960" || e.calc.hasEquals {
			t.Fatalf("expected non-equals calc preview 960, got %+v", e.calc)
		}
		if !tt.HasText("Tab") {
			t.Fatalf("expected Tab hint when '=' is absent")
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if e.Text() != "预算 120*8 = 960" {
			t.Fatalf("after Tab got %q", e.Text())
		}

		// Now type another expression without '=' and press Enter: should insert a newline, not mutate text.
		tt.Key(0, ui.KeyEnter)
		tt.Type("3*4")
		tt.Frame()
		if !e.calc.open {
			t.Fatalf("expected calc pill open for 3*4")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if !strings.Contains(e.Text(), "3*4\n") {
			t.Fatalf("Enter without '=' should insert newline, got %q", e.Text())
		}
	})

	t.Run("Shift+Tab replaces expression with result", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("合计 50*4+25=")
		tt.Frame()
		if !e.calc.open || e.calc.result != "225" {
			t.Fatalf("expected 225, got %+v", e.calc)
		}
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
		if e.Text() != "合计 225" {
			t.Fatalf("after Shift+Tab got %q", e.Text())
		}
	})

	t.Run("Escape dismisses pill until expression changes", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("6*7")
		tt.Frame()
		if !e.calc.open {
			t.Fatalf("expected pill open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if e.calc.open {
			t.Fatalf("expected pill dismissed after Escape")
		}
		// Typing another operator re-opens it.
		tt.Type("+8")
		tt.Frame()
		if !e.calc.open || e.calc.result != "50" {
			t.Fatalf("expected pill re-opened with 50, got %+v", e.calc)
		}
	})

	t.Run("disabled inside code block and inline math", func(t *testing.T) {
		e, tt := calcTester("```go\n1+2=\n```")
		focus(e, tt)
		// Move caret into the code block after "1+2=".
		e.SetSelection(4, 4)
		tt.Frame()
		if e.calc.open {
			t.Fatalf("calc pill must not open inside code block")
		}
	})

	t.Run("click copy button writes clipboard and resets check icon", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("2^10=")
		tt.Frame()
		if !e.calc.open || e.calc.result != "1024" {
			t.Fatalf("expected 1024, got %+v", e.calc)
		}
		e.copyCalc()
		tt.Frame()
		if e.calc.copiedAt.IsZero() {
			t.Fatalf("expected copiedAt set")
		}
		tt.Advance(1300 * time.Millisecond)
		tt.Frame()
		if !e.calc.copiedAt.IsZero() {
			t.Fatalf("expected copiedAt cleared after feedback duration")
		}
	})

	t.Run("table cell Tab advances cells without hijacking non-equals expressions", func(t *testing.T) {
		e, tt := calcTester("| A | B |\n| --- | --- |\n|  |  |")
		focus(e, tt)
		tbl := e.Doc.Blocks[0]
		cell0, _ := e.Engine.LeafByID(tbl.Children[1].Children[0].ID)
		e.SetSelection(cell0.Start, cell0.Start)
		tt.Frame()

		tt.Type("10-20")
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		tt.Frame()

		if got := tbl.Children[1].Children[0].Text(); got != "10-20" {
			t.Fatalf("cell(1,0) text = %q, want 10-20 untouched", got)
		}
		if cur := e.Engine.LeafAt(e.Caret).Block.ID; cur != tbl.Children[1].Children[1].ID {
			t.Fatalf("expected Tab to advance caret into cell(1,1), got block %s", cur)
		}

		// With explicit '=', Enter commits the calculation inside the cell.
		tt.Type("12+34=")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got := tbl.Children[1].Children[1].Text(); got != "12+34=46" {
			t.Fatalf("cell(1,1) text = %q, want 12+34=46", got)
		}
	})

	t.Run("auto-pair Tab steps out instead of inserting non-equals result", func(t *testing.T) {
		e, tt := calcTester("")
		focus(e, tt)
		tt.Type("[")
		tt.Type("1+2")
		tt.Frame()
		if e.Text() != "[1+2]" {
			t.Fatalf("expected auto-paired [1+2], got %q", e.Text())
		}
		if !e.calc.open {
			t.Fatalf("expected calc preview open inside brackets")
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if e.Text() != "[1+2]" || e.Caret != e.Len() {
			t.Fatalf("expected Tab to step out of pair cleanly, got text=%q caret=%d len=%d", e.Text(), e.Caret, e.Len())
		}
	})
}

func TestInlineCalcSnapshot(t *testing.T) {
	dir := os.Getenv("ARCMD_CALC_SHOT")
	if dir == "" {
		t.Skip("set ARCMD_CALC_SHOT to write visual inspection PNGs")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	} {
		e := New("# 随手计算\n\n本月差旅费用合计：")
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme := ui.LightTheme()
			if tc.dark {
				theme = ui.DarkTheme()
			}
			bg := s.RGB(255, 255, 255)
			if tc.dark {
				bg = s.RGB(31, 32, 35)
			}
			ui.Themed(theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() {
				View(e, Options{Width: c.Size().Get().Width, Theme: theme})
			})
		}, 720, 320)
		tt.Frame()
		focus(e, tt)
		e.SetSelection(e.Len(), e.Len())
		tt.Type("3.14*2.5+(144)^0.5 =")
		tt.Frame()
		if !e.calc.open {
			t.Fatalf("%s: expected calc pill open", tc.name)
		}
		f, err := os.Create(filepath.Join(dir, "calc-"+tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
