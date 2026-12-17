package editor

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHDLMatrix(t *testing.T) {
	type sample struct {
		name, code, token, role string
	}
	for _, tag := range []string{"verilog", "sv", "uvm"} {
		for _, dark := range []bool{false, true} {
			themeName, theme := "light", ui.LightTheme()
			if dark {
				themeName, theme = "dark", ui.DarkTheme()
			}
			pg := pageOf(Page{}, theme)
			declaration := sample{"dialect", "logic signal;", "logic", "type"}
			extra := sample{"extension", "import uvm_pkg::*;", "uvm_pkg", "type"}
			if tag == "verilog" {
				declaration.role = "plain"
				extra = sample{"extension", "tri0 data;", "tri0", "type"}
			}
			if tag == "uvm" {
				extra = sample{"extension", "\x60uvm_warning(\"TAG\", \"msg\")", "\x60uvm_warning", "macro"}
			}
			samples := []sample{
				{"keyword", "module demo;\nendmodule", "endmodule", "keyword"},
				{"case", "wire MODULE;", "MODULE", "plain"},
				{"line-comment", "reg a; // 例 module \" not a string", "module", "comment"},
				{"block-comment", "/* class\n 第二行 8'h07 */\n assign a = 0;", "第二行 8'h07 */", "comment"},
				{"string", "initial $display(\"a\\\" // literal\");", "// literal", "string"},
				{"directive", "\x60include \"definitions.vh\"", "\x60include", "macro"},
				{"system-task", "initial $finish;", "$finish", "function"},
				{"based-hex", "localparam n = 32 'sH ff_00_E1;", "32 'sH ff_00_E1", "number"},
				{"based-four-state", "reg [3:0] data = 'B0xZ?;", "'B0xZ?", "number"},
				{"scientific", "real ns_per_tick = 12.5e-3;", "12.5e-3", "number"},
				{"escaped", "wire \\foo//bar ; // actual comment", "\\foo//bar", "plain"},
				{"long-line", "localparam STR = \"" + strings.Repeat("01234", 103) + "\"; assign tail = 2;", "assign", "keyword"},
				{"long-block", "/* top\n" + strings.Repeat(" module à 中 😀\n", 4100) + "TAIL */\nwire result = 12'o573;", "12'o573", "number"},
				declaration, extra,
				{"incremental-edit", "/* OPEN\nwire old;\n*/\nassign tail = 9;", "assign", "keyword"},
			}
			for _, ex := range samples {
				t.Run(tag+"/"+themeName+"/"+ex.name, func(t *testing.T) {
					color := map[string]s.Color{
						"keyword": pg.Tokens.Keyword, "type": pg.Tokens.Type, "function": pg.Tokens.Function,
						"number": pg.Tokens.Number, "comment": pg.Tokens.Comment, "string": pg.Tokens.String,
						"plain": pg.CodeText, "macro": tokOr(pg.Tokens.Decorator, pg.Tokens.Keyword),
					}[ex.role]
					got := CodeSpansFor(tag, ex.code, pg)
					var buf strings.Builder
					offset := strings.Index(ex.code, ex.token)
					for _, piece := range got {
						start := buf.Len()
						buf.WriteString(piece.Text)
						if start < offset+len(ex.token) && buf.Len() > offset && s.Resolve(piece.Style).TextColor() != color {
							t.Errorf("%s token %q colored incorrectly in %q", ex.role, ex.token, piece.Text)
						}
					}
					if offset < 0 || buf.String() != ex.code {
						t.Fatal("token absent or highlighting changed the code")
					}
					if ex.name == "incremental-edit" {
						cache := make(map[string]*codeLexCache)
						codeSpansFor("a", tag, ex.code, pg, cache)
						edited := strings.Replace(ex.code, "/* OPEN", "// OPEN", 1)
						warm := codeSpansFor("a", tag, edited, pg, cache)
						cold := CodeSpansFor(tag, edited, pg)
						type span struct {
							text  string
							color s.Color
						}
						projection := func(spans []ui.Span) []span {
							result := make([]span, 0, len(spans))
							for _, x := range spans {
								result = append(result, span{x.Text, s.Resolve(x.Style).TextColor()})
							}
							return result
						}
						if !reflect.DeepEqual(projection(warm), projection(cold)) {
							t.Fatal("incremental highlighter diverged from cold lexing after changed comment state")
						}
						fenced := "\x60\x60\x60" + tag + "\n" + edited + "\n\x60\x60\x60"
						var source SourceHighlightCache
						runes := []rune(fenced)
						found := false
						for _, r := range source.VisibleRanges(fenced, pg, 2, 5) {
							if string(runes[r.Start:r.End]) == ex.token && r.Color == color {
								found = true
							}
						}
						if !found {
							t.Fatal(fmt.Sprintf("did not find %q in source mode", ex.token))
						}
					}
				})
			}
		}
	}
}
