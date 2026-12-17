package editor

import (
	"strings"

	"github.com/egoist/mygo/style"
)

// The two dialects share syntax, but SystemVerilog reserves additional words
// that can still be identifiers in Verilog.
var verilogKeywords = wordSet("always and assign automatic begin buf bufif0 bufif1 case casex casez cell cmos config deassign default defparam design disable edge else end endcase endconfig endfunction endgenerate endmodule endprimitive endspecify endtable endtask event for force forever fork function generate genvar highz0 highz1 if ifnone incdir include initial inout input instance join large liblist library localparam macromodule medium module nand negedge nmos nor noshowcancelled not notif0 notif1 or output parameter pmos posedge primitive pull0 pull1 pulldown pullup pulsestyle_ondetect pulsestyle_onevent rcmos release repeat rnmos rpmos rtran rtranif0 rtranif1 scalared showcancelled signed small specify specparam strong0 strong1 table task tran tranif0 tranif1 unsigned use vectored wait weak0 weak1 while xnor xor")
var verilogTypes = wordSet("integer real realtime reg supply0 supply1 time tri tri0 tri1 triand trior trireg uwire wand wire wor")
var systemVerilogKeywords = wordSet("accept_on alias always_comb always_ff always_latch assert assume before bind bins binsof break inside checker class clocking const constraint context continue cover covergroup coverpoint cross dist do endchecker endclass endclocking endgroup endinterface endpackage endprogram endproperty endsequence enum eventually expect export extends extern final first_match foreach forkjoin global iff ignore_bins illegal_bins implements implies import interconnect interface intersect join_any join_none let local matches modport new nexttime null package packed priority program property protected pure rand randc randcase randsequence ref reject_on restrict return s_always s_eventually s_nexttime s_until s_until_with sequence solve soft static struct super sync_accept_on sync_reject_on tagged this throughout timeprecision timeunit type typedef union unique unique0 until until_with untyped var virtual wait_order wildcard with within")
var systemVerilogTypes = wordSet("bit byte chandle int logic longint nettype shortint shortreal string void")

func classifyHDLWord(lang lexLang, word, rest string, pg Page, constCol style.Color) style.Color {
	if verilogKeywords[word] || (lang == langSystemVerilog && systemVerilogKeywords[word]) {
		return pg.Tokens.Keyword
	}
	if verilogTypes[word] || (lang == langSystemVerilog && systemVerilogTypes[word]) {
		return pg.Tokens.Type
	}
	if lang == langSystemVerilog {
		// UVM has an extensible API. Its conventional prefixes cover package
		// types and constants without maintaining a version-specific list.
		switch {
		case strings.HasPrefix(word, "UVM_") && isAllUpper(word):
			return constCol
		case strings.HasPrefix(word, "uvm_") && len(word) > len("uvm_"):
			return pg.Tokens.Type
		}
	}
	if strings.HasPrefix(strings.TrimLeft(rest, " \t"), "(") {
		return pg.Tokens.Function
	}
	return pg.CodeText
}

func scanHDLToken(lang lexLang, src string, pg Page, macroColor style.Color) (int, style.Color) {
	switch src[0] {
	case '`', '$': // Backtick macros/directives and system tasks/functions.
		if len(src) > 1 && isIdentStart(src[1]) {
			i := 2
			for i < len(src) && (isIdentCont(src[i]) || src[i] == '$') {
				i++
			}
			if src[0] == '$' {
				return i, pg.Tokens.Function
			}
			return i, macroColor
		}
	case '\\':
		// Escaped identifiers end at whitespace, even if they contain slashes,
		// apostrophes or the name of a keyword.
		i := 1
		for i < len(src) && !strings.ContainsRune(" \t\r\n\f\v", rune(src[i])) {
			i++
		}
		return i, pg.CodeText
	case '\'':
		if i := scanHDLBasedNumber(src, lang == langSystemVerilog); i > 0 {
			return i, pg.Tokens.Number
		}
	default:
		if decimalDigit(src[0]) {
			return scanHDLNumber(src, lang == langSystemVerilog), pg.Tokens.Number
		}
	}
	return 0, pg.CodeText
}

func decimalDigit(b byte) bool { return '0' <= b && b <= '9' }

func scanHDLNumber(src string, sv bool) int {
	i := 1
	for i < len(src) && (decimalDigit(src[i]) || src[i] == '_') {
		i++
	}
	base := i
	for base < len(src) && (src[base] == ' ' || src[base] == '\t') {
		base++
	}
	if base < len(src) && src[base] == '\'' {
		if n := scanHDLBasedNumber(src[base:], false); n > 0 {
			return base + n
		}
	}
	if i+1 < len(src) && src[i] == '.' && decimalDigit(src[i+1]) {
		i += 2
		for i < len(src) && (decimalDigit(src[i]) || src[i] == '_') {
			i++
		}
	}
	if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
		end := i + 1
		if end < len(src) && (src[end] == '+' || src[end] == '-') {
			end++
		}
		if end < len(src) && decimalDigit(src[end]) {
			i = end + 1
			for i < len(src) && (decimalDigit(src[i]) || src[i] == '_') {
				i++
			}
		}
	}
	if sv {
		for _, unit := range [...]string{"ms", "us", "ns", "ps", "fs", "s"} {
			if strings.HasPrefix(src[i:], unit) {
				end := i + len(unit)
				if end == len(src) || (!isIdentCont(src[end]) && src[end] != '$') {
					return end
				}
			}
		}
	}
	return i
}

// src starts with an apostrophe. A cast (int'(x)) or an assignment pattern
// ('{...}) must not consume the rest of the line as a string.
func scanHDLBasedNumber(src string, allowUnbased bool) int {
	if len(src) < 2 {
		return 0
	}
	if allowUnbased && strings.ContainsRune("01xXzZ", rune(src[1])) &&
		(len(src) == 2 || (!isIdentCont(src[2]) && src[2] != '$')) {
		return 2
	}
	i := 1
	if src[i] == 's' || src[i] == 'S' {
		i++
	}
	if i == len(src) || !strings.ContainsRune("bBoOdDhH", rune(src[i])) {
		return 0
	}
	base := src[i] | 0x20
	i++
	for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
		i++
	}
	start := i
	for i < len(src) {
		b := src[i]
		if strings.ContainsRune("xXzZ?", rune(b)) || (i > start && b == '_') ||
			(base == 'b' && (b == '0' || b == '1')) ||
			(base == 'o' && '0' <= b && b <= '7') ||
			(base == 'd' && decimalDigit(b)) || (base == 'h' && isHexDigit(b)) {
			i++
			continue
		}
		break
	}
	if i == start {
		return 0
	}
	return i
}
