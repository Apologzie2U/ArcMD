package editor

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHDLCodeFenceLanguages(t *testing.T) {
	for _, tc := range []struct{ tag, name, label string }{
		{"verilog", "verilog", "Verilog"},
		{"vh", "verilog", "Verilog"},
		{"systemverilog", "systemverilog", "SystemVerilog"},
		{"system-verilog", "systemverilog", "SystemVerilog"},
		{"sv", "systemverilog", "SystemVerilog"},
		{"uvm", "uvm", "UVM"},
	} {
		if label := CodeLanguageLabel(tc.tag); label != tc.label {
			t.Errorf("CodeLanguageLabel(%q) = %q, want %q", tc.tag, label, tc.label)
		}
		if pick := filterCodeLanguages(tc.tag); len(pick) == 0 || pick[0].name != tc.name {
			t.Errorf("filterCodeLanguages(%q) = %+v, want %q first", tc.tag, pick, tc.name)
		}
		md := "\x60\x60\x60" + tc.tag + "\nmodule m;\nendmodule\n\x60\x60\x60\n"
		doc := ImportMarkdown(md)
		if len(doc.Blocks) != 1 || !strings.Contains(ExportMarkdown(doc), "\x60\x60\x60"+tc.tag+"\n") {
			t.Errorf("fence tag did not survive Markdown round trip: %q", ExportMarkdown(doc))
		}
	}
}

func TestHDLSyntaxSpans(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())
	pg.Tokens = CodeTokens{
		Keyword: s.RGB(1, 0, 0), Type: s.RGB(2, 0, 0), String: s.RGB(3, 0, 0),
		Number: s.RGB(4, 0, 0), Comment: s.RGB(5, 0, 0), Function: s.RGB(6, 0, 0),
		Constant: s.RGB(7, 0, 0), Decorator: s.RGB(8, 0, 0), Operator: s.RGB(9, 0, 0),
	}
	v := "\x60timescale 1ns/1ps\r\nmodule example;\r\nreg [7:0] value = 8 'sH f_F;\r\n" +
		"wire a = 'b0xz?;\r\n/* 注释\nstill a comment */ assign out = a;\n" +
		"initial #10 $display(\"/* not comment */\"); // done\nwire \\module ;\nwire logic;\nendmodule"
	sv := "class monitor extends uvm_monitor;\nlogic [7:0] data = '0;\n" +
		"localparam int n = int'(3); localparam int a[2] = '{1, 2};\n" +
		"always_ff @(posedge clk) data<='1;\n" +
		"assert property (@(posedge clk) req |-> ##1 ack);\n" +
		"uvm_pkg::uvm_config_db#(int)::set(null, \"*\", \"id\", 5);\n" +
		"\x60uvm_info(\"TAG\", \"message\", UVM_LOW)\n#1.25ns $finish;\nendclass"
	type token struct {
		text  string
		color s.Color
	}
	for _, tc := range []struct {
		lang, text string
		want       []token
	}{
		{"verilog", v, []token{
			{"\x60timescale", pg.Tokens.Decorator}, {"module", pg.Tokens.Keyword}, {"reg", pg.Tokens.Type},
			{"8 'sH f_F", pg.Tokens.Number}, {"'b0xz?", pg.Tokens.Number}, {"still a comment */", pg.Tokens.Comment},
			{"assign", pg.Tokens.Keyword}, {"$display", pg.Tokens.Function}, {"\"/* not comment */\"", pg.Tokens.String},
			{"// done", pg.Tokens.Comment}, {"\\module", pg.CodeText}, {"logic", pg.CodeText},
		}},
		{"sv", sv, []token{
			{"class", pg.Tokens.Keyword}, {"uvm_monitor", pg.Tokens.Type}, {"logic", pg.Tokens.Type},
			{"'0", pg.Tokens.Number}, {"always_ff", pg.Tokens.Keyword},
			{"'1", pg.Tokens.Number}, {"|->", pg.Tokens.Operator}, {"uvm_config_db", pg.Tokens.Type},
			{"\x60uvm_info", pg.Tokens.Decorator}, {"UVM_LOW", pg.Tokens.Constant}, {"1.25ns", pg.Tokens.Number},
		}},
		{"uvm", sv, []token{
			{"extends", pg.Tokens.Keyword}, {"\x60uvm_info", pg.Tokens.Decorator}, {"UVM_LOW", pg.Tokens.Constant},
			{"3", pg.Tokens.Number},
		}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			spans := CodeSpansFor(tc.lang, tc.text, pg)
			var joined strings.Builder
			for _, span := range spans {
				joined.WriteString(span.Text)
			}
			if got := joined.String(); got != tc.text {
				t.Fatalf("highlighting changed text: %q", got)
			}
			for _, want := range tc.want {
				offset := strings.Index(tc.text, want.text)
				if offset < 0 {
					t.Fatalf("bad test fixture, missing %q", want.text)
				}
				pos := 0
				for _, span := range spans {
					end := pos + len(span.Text)
					if end > offset && pos < offset+len(want.text) && s.Resolve(span.Style).TextColor() != want.color {
						t.Errorf("token %q did not have the requested color in span %q", want.text, span.Text)
					}
					pos = end
				}
			}
		})
	}
}

func TestHDLMarkdownSourceHighlightsFenceContent(t *testing.T) {
	pg := pageOf(Page{}, ui.LightTheme())
	pg.Tokens.Decorator = s.RGB(1, 0, 0)
	pg.Tokens.Number = s.RGB(2, 0, 0)
	pg.Tokens.Comment = s.RGB(3, 0, 0)
	src := "# 例\n\x60\x60\x60uvm\n/* 注\n续 */ \x60uvm_info(\"TAG\", \"消息\", UVM_LOW)\nlogic x = '1;\n\x60\x60\x60"
	var cache SourceHighlightCache
	want := map[string]s.Color{"续 */": pg.Tokens.Comment, "\x60uvm_info": pg.Tokens.Decorator, "'1": pg.Tokens.Number}
	runes := []rune(src)
	for _, r := range cache.VisibleRanges(src, pg, 3, 4) {
		text := string(runes[r.Start:r.End])
		if color, ok := want[text]; ok && r.Color == color {
			delete(want, text)
		}
	}
	if len(want) > 0 {
		t.Fatalf("missing source fence coloring: %v", want)
	}
}
