package editor

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lexLang uint8

const (
	langPlain lexLang = iota
	langGeneric
	langGo
	langRust
	langZig
	langCStyle
	langJS
	langPython
	langRuby
	langPHP
	langLua
	langShell
	langJSON
	langJSONC
	langYAML
	langTOML
	langHCL
	langGraphQL
	langProto
	langSQL
	langHTML
	langCSS
	langMarkdown
	langMermaid
	langVerilog
	langSystemVerilog
)

type lexState uint8

const (
	lexNormal lexState = iota
	lexBlockComment
	lexBacktick
	lexTripleDouble
	lexTripleSingle
	lexHTMLComment
	lexLuaBlockComment
)

type lexedLine struct {
	raw      string
	inState  lexState
	outState lexState
	spans    []ui.Span
}

type codeLexCache struct {
	lang     lexLang
	baseText style.Color
	tokens   CodeTokens
	lines    []lexedLine
}

func tokOr(c, fallback style.Color) style.Color {
	if c == (style.Color{}) {
		return fallback
	}
	return c
}

// CodeSpansFor returns syntax-highlighted spans for text in language using pg's
// CodeTokens palette. Concatenated span text always equals text byte-for-byte.
func CodeSpansFor(language, text string, pg Page) []ui.Span {
	return codeSpansFor("", language, text, pg, nil)
}

// CodeLanguageLabel returns the canonical display label for a fence language
// identifier, defaulting to "Plain Text" when name is empty.
func CodeLanguageLabel(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "Plain Text"
	}
	switch strings.ToLower(trimmed) {
	case "plain", "plaintext", "text", "txt":
		return "Plain Text"
	case "go", "golang":
		return "Go"
	case "js", "javascript", "mjs", "cjs":
		return "JavaScript"
	case "jsx":
		return "JSX"
	case "ts", "typescript", "mts", "cts":
		return "TypeScript"
	case "tsx":
		return "TSX"
	case "py", "python":
		return "Python"
	case "rs", "rust":
		return "Rust"
	case "zig":
		return "Zig"
	case "c", "h":
		return "C"
	case "cpp", "c++", "cc", "cxx", "hpp":
		return "C++"
	case "cs", "csharp", "c#":
		return "C#"
	case "java":
		return "Java"
	case "kt", "kotlin":
		return "Kotlin"
	case "swift":
		return "Swift"
	case "dart":
		return "Dart"
	case "rb", "ruby":
		return "Ruby"
	case "php":
		return "PHP"
	case "lua":
		return "Lua"
	case "sh", "bash", "zsh", "shell":
		return "Shell"
	case "dockerfile", "docker":
		return "Dockerfile"
	case "sql":
		return "SQL"
	case "graphql", "gql":
		return "GraphQL"
	case "proto", "protobuf":
		return "Protobuf"
	case "hcl", "terraform", "tf":
		return "Terraform"
	case "html", "htm":
		return "HTML"
	case "xml":
		return "XML"
	case "svg":
		return "SVG"
	case "css":
		return "CSS"
	case "scss":
		return "SCSS"
	case "less":
		return "Less"
	case "json":
		return "JSON"
	case "jsonc":
		return "JSONC"
	case "yaml", "yml":
		return "YAML"
	case "toml":
		return "TOML"
	case "md", "markdown":
		return "Markdown"
	case "mermaid":
		return "Mermaid"
	case "verilog", "v", "vh":
		return "Verilog"
	case "systemverilog", "system-verilog", "sv", "svh":
		return "SystemVerilog"
	case "uvm":
		return "UVM"
	case "excalidraw", "whiteboard":
		return "Excalidraw"
	default:
		if lbl := languageLabel(trimmed); lbl != "" {
			return lbl
		}
		return trimmed
	}
}

// Code spans change only paint. Their text and font metrics match the buffer.
func codeSpans(text string, pg Page) []ui.Span {
	return codeSpansFor("", "go", text, pg, nil)
}

func codeSpansFor(id, language, text string, pg Page, cache map[string]*codeLexCache) []ui.Span {
	if text == "" {
		return []ui.Span{{Text: "", Style: style.TextColor(pg.CodeText)}}
	}
	lang := normalizeLexLang(language)
	if lang == langPlain {
		return []ui.Span{{Text: text, Style: style.TextColor(pg.CodeText)}}
	}

	var prev *codeLexCache
	if cache != nil && id != "" {
		if c := cache[id]; c != nil && c.lang == lang && c.baseText == pg.CodeText && c.tokens == pg.Tokens {
			prev = c
		}
	}

	lineCount := 1 + strings.Count(text, "\n")
	lines := make([]lexedLine, 0, lineCount)
	totalSpans := 0
	state := lexNormal
	pos := 0
	for lineIdx := 0; pos < len(text) || lineIdx == 0; lineIdx++ {
		nl := strings.IndexByte(text[pos:], '\n')
		var line string
		if nl < 0 {
			line = text[pos:]
			pos = len(text)
		} else {
			line = text[pos : pos+nl+1]
			pos += nl + 1
		}
		if prev != nil && lineIdx < len(prev.lines) && prev.lines[lineIdx].raw == line && prev.lines[lineIdx].inState == state {
			cached := prev.lines[lineIdx]
			lines = append(lines, cached)
			state = cached.outState
			totalSpans += len(cached.spans)
		} else {
			spans, nextState := lexLine(lang, line, state, pg)
			lines = append(lines, lexedLine{raw: line, inState: state, outState: nextState, spans: spans})
			state = nextState
			totalSpans += len(spans)
		}
		if pos >= len(text) {
			break
		}
	}

	if cache != nil && id != "" {
		cache[id] = &codeLexCache{lang: lang, baseText: pg.CodeText, tokens: pg.Tokens, lines: lines}
	}

	out := make([]ui.Span, 0, totalSpans)
	for _, ln := range lines {
		for _, sp := range ln.spans {
			if sp.Text == "" {
				continue
			}
			if len(out) > 0 && style.Resolve(out[len(out)-1].Style).TextColor() == style.Resolve(sp.Style).TextColor() {
				out[len(out)-1].Text += sp.Text
			} else {
				out = append(out, sp)
			}
		}
	}
	if len(out) == 0 {
		return []ui.Span{{Text: text, Style: style.TextColor(pg.CodeText)}}
	}
	return out
}

func normalizeLexLang(language string) lexLang {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "", "plain", "plaintext", "text", "txt":
		return langPlain
	case "go", "golang":
		return langGo
	case "rust", "rs":
		return langRust
	case "zig":
		return langZig
	case "c", "cpp", "c++", "cc", "cxx", "h", "hpp", "java", "csharp", "cs", "c#", "swift", "kotlin", "kt", "dart":
		return langCStyle
	case "javascript", "js", "jsx", "mjs", "cjs", "typescript", "ts", "tsx", "mts", "cts":
		return langJS
	case "python", "py":
		return langPython
	case "ruby", "rb":
		return langRuby
	case "php":
		return langPHP
	case "lua":
		return langLua
	case "bash", "sh", "zsh", "shell", "dockerfile", "docker":
		return langShell
	case "json":
		return langJSON
	case "jsonc":
		return langJSONC
	case "yaml", "yml":
		return langYAML
	case "toml":
		return langTOML
	case "hcl", "terraform", "tf":
		return langHCL
	case "graphql", "gql":
		return langGraphQL
	case "proto", "protobuf":
		return langProto
	case "sql":
		return langSQL
	case "html", "htm", "xml", "svg":
		return langHTML
	case "css", "scss", "less":
		return langCSS
	case "markdown", "md":
		return langMarkdown
	case "mermaid":
		return langMermaid
	case "verilog", "v", "vh":
		return langVerilog
	case "systemverilog", "system-verilog", "sv", "svh", "uvm":
		return langSystemVerilog
	default:
		return langGeneric
	}
}

func lexLine(lang lexLang, line string, state lexState, pg Page) ([]ui.Span, lexState) {
	var spans []ui.Span
	emit := func(text string, color style.Color) {
		if text == "" {
			return
		}
		if len(spans) > 0 && style.Resolve(spans[len(spans)-1].Style).TextColor() == color {
			spans[len(spans)-1].Text += text
		} else {
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(color)})
		}
	}

	switch lang {
	case langMarkdown:
		return lexMarkdownLine(line, pg), lexNormal
	case langMermaid:
		return lexMermaidLine(line, pg), lexNormal
	case langHTML:
		return lexHTMLLine(line, state, pg)
	case langYAML, langTOML:
		return lexConfigLine(lang, line, pg), lexNormal
	}

	constCol := tokOr(pg.Tokens.Constant, pg.Tokens.Number)
	decoCol := tokOr(pg.Tokens.Decorator, pg.Tokens.Keyword)
	opCol := tokOr(pg.Tokens.Operator, pg.CodeText)

	n := len(line)
	hdl := lang == langVerilog || lang == langSystemVerilog
	i := 0

	// Resume multi-line states at line start.
	switch state {
	case lexBlockComment:
		if end := strings.Index(line, "*/"); end >= 0 {
			emit(line[:end+2], pg.Tokens.Comment)
			i = end + 2
			state = lexNormal
		} else {
			emit(line, pg.Tokens.Comment)
			return spans, lexBlockComment
		}
	case lexLuaBlockComment:
		if end := strings.Index(line, "]]"); end >= 0 {
			emit(line[:end+2], pg.Tokens.Comment)
			i = end + 2
			state = lexNormal
		} else {
			emit(line, pg.Tokens.Comment)
			return spans, lexLuaBlockComment
		}
	case lexBacktick:
		end := scanStringUnescaped(line, '`')
		if end >= 0 {
			emit(line[:end+1], pg.Tokens.String)
			i = end + 1
			state = lexNormal
		} else {
			emit(line, pg.Tokens.String)
			return spans, lexBacktick
		}
	case lexTripleDouble:
		end := scanTripleQuote(line, `"""`)
		if end >= 0 {
			emit(line[:end+3], pg.Tokens.String)
			i = end + 3
			state = lexNormal
		} else {
			emit(line, pg.Tokens.String)
			return spans, lexTripleDouble
		}
	case lexTripleSingle:
		end := scanTripleQuote(line, `'''`)
		if end >= 0 {
			emit(line[:end+3], pg.Tokens.String)
			i = end + 3
			state = lexNormal
		} else {
			emit(line, pg.Tokens.String)
			return spans, lexTripleSingle
		}
	}

	// C/C++/C# preprocessor directive lines (#include, #define, etc.).
	if i == 0 && lang == langCStyle {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "#") {
			ws := len(line) - len(trimmed)
			emit(line[:ws], pg.CodeText)
			j := ws + 1
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			for j < n && isIdentCont(line[j]) {
				j++
			}
			emit(line[ws:j], decoCol)
			i = j
		}
	}

	var (
		prevNonWSByte  byte
		prevWord       string
		expectFuncName bool
		inGoReceiver   int
		hadGoReceiver  bool
	)

	for i < n {
		c := line[i]

		// Whitespace: emit as CodeText without disturbing prevNonWSByte/prevWord.
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			j := i + 1
			for j < n && (line[j] == ' ' || line[j] == '\t' || line[j] == '\r' || line[j] == '\n') {
				j++
			}
			emit(line[i:j], pg.CodeText)
			i = j
			continue
		}

		// Line comments.
		if hasSlashSlashComment(lang) && i+1 < n && c == '/' && line[i+1] == '/' {
			emit(line[i:], pg.Tokens.Comment)
			return spans, lexNormal
		}
		if (lang == langSQL || lang == langLua) && i+1 < n && c == '-' && line[i+1] == '-' {
			if lang == langLua && strings.HasPrefix(line[i:], "--[[") {
				if end := strings.Index(line[i+4:], "]]"); end >= 0 {
					emit(line[i:i+4+end+2], pg.Tokens.Comment)
					i += 4 + end + 2
					continue
				}
				emit(line[i:], pg.Tokens.Comment)
				return spans, lexLuaBlockComment
			}
			emit(line[i:], pg.Tokens.Comment)
			return spans, lexNormal
		}

		// Rust / PHP 8 attributes (#[...] / #![...]) before '#' comment check.
		if (lang == langRust || lang == langPHP) && c == '#' && (i+1 < n && (line[i+1] == '[' || (line[i+1] == '!' && i+2 < n && line[i+2] == '['))) {
			if closeIdx := scanBalancedBracket(line[i:], '[', ']'); closeIdx > 0 {
				emit(line[i:i+closeIdx], decoCol)
				i += closeIdx
				prevNonWSByte = ']'
				prevWord = ""
				continue
			}
			emit(line[i:], decoCol)
			return spans, lexNormal
		}

		if hasHashComment(lang) && c == '#' {
			emit(line[i:], pg.Tokens.Comment)
			return spans, lexNormal
		}

		// Block comments /* ... */.
		if hasBlockComment(lang) && i+1 < n && c == '/' && line[i+1] == '*' {
			if end := strings.Index(line[i+2:], "*/"); end >= 0 {
				emit(line[i:i+2+end+2], pg.Tokens.Comment)
				i += 2 + end + 2
				continue
			}
			emit(line[i:], pg.Tokens.Comment)
			return spans, lexBlockComment
		}

		// JS / TS single-line regex literals (/pattern/gimsuy).
		if lang == langJS && c == '/' && i+1 < n && line[i+1] != '/' && line[i+1] != '*' && isRegexPrefix(prevNonWSByte, prevWord) {
			if end := scanJSRegex(line[i:]); end > 0 {
				emit(line[i:i+end], pg.Tokens.String)
				i += end
				prevNonWSByte = '/'
				prevWord = ""
				continue
			}
		}

		// CSS hex colors (#RGB, #RRGGBB, #RRGGBBAA) vs CSS class selectors (.card).
		if lang == langCSS && c == '#' && i+1 < n {
			j := i + 1
			allHex := true
			for j < n && (isIdentCont(line[j]) || line[j] == '-') {
				if !isHexDigit(line[j]) {
					allHex = false
				}
				j++
			}
			hexLen := j - (i + 1)
			if allHex && (hexLen == 3 || hexLen == 4 || hexLen == 6 || hexLen == 8) && prevNonWSByte == ':' {
				emit(line[i:j], pg.Tokens.Number)
			} else if allHex && (hexLen == 3 || hexLen == 4 || hexLen == 6 || hexLen == 8) && strings.IndexByte(line[j:], '{') < 0 {
				emit(line[i:j], pg.Tokens.Number)
			} else {
				emit(line[i:j], pg.Tokens.Function)
			}
			i = j
			prevNonWSByte = line[i-1]
			prevWord = ""
			continue
		}
		if lang == langCSS && c == '.' && i+1 < n && isIdentStart(line[i+1]) {
			j := i + 1
			for j < n && (isIdentCont(line[j]) || line[j] == '-') {
				j++
			}
			emit(line[i:j], pg.Tokens.Function)
			i = j
			prevNonWSByte = line[i-1]
			prevWord = ""
			continue
		}
		if lang == langCSS && strings.HasPrefix(line[i:], "!important") && (i+10 == n || !isIdentCont(line[i+10])) {
			emit("!important", decoCol)
			i += 10
			prevNonWSByte = 't'
			prevWord = ""
			continue
		}

		// @decorators / @annotations / @builtins / CSS @rules.
		if c == '@' && hasAtAnnotation(lang) && i+1 < n && isIdentStart(line[i+1]) {
			j := i + 1
			for j < n && (isIdentCont(line[j]) || line[j] == '-' || (lang == langPython && line[j] == '.')) {
				j++
			}
			col := decoCol
			if lang == langCSS {
				col = pg.Tokens.Keyword
			}
			emit(line[i:j], col)
			i = j
			prevNonWSByte = line[i-1]
			prevWord = ""
			continue
		}

		// Shell / PHP / GraphQL variables ($VAR, ${VAR}).
		if (lang == langShell || lang == langPHP || lang == langGraphQL) && c == '$' && i+1 < n {
			if line[i+1] == '{' {
				if closeIdx := strings.IndexByte(line[i+2:], '}'); closeIdx >= 0 {
					emit(line[i:i+2+closeIdx+1], pg.Tokens.Type)
					i += 2 + closeIdx + 1
					prevNonWSByte = '}'
					prevWord = ""
					continue
				}
			} else if isIdentStart(line[i+1]) || (lang == langShell && line[i+1] >= '0' && line[i+1] <= '9') {
				j := i + 1
				for j < n && isIdentCont(line[j]) {
					j++
				}
				emit(line[i:j], pg.Tokens.Type)
				i = j
				prevNonWSByte = line[i-1]
				prevWord = ""
				continue
			}
		}

		// Python triple-quoted strings.
		if lang == langPython && i+2 < n && (line[i:i+3] == `"""` || line[i:i+3] == `'''`) {
			delim := line[i : i+3]
			if end := scanTripleQuote(line[i+3:], delim); end >= 0 {
				emit(line[i:i+3+end+3], pg.Tokens.String)
				i += 3 + end + 3
				prevNonWSByte = delim[0]
				prevWord = ""
				continue
			}
			emit(line[i:], pg.Tokens.String)
			if delim == `"""` {
				return spans, lexTripleDouble
			}
			return spans, lexTripleSingle
		}

		// Rust raw strings r#"..."# / r"..." / b"...".
		if lang == langRust && (c == 'r' || c == 'b') && i+1 < n && (line[i+1] == '"' || line[i+1] == '#' || (c == 'b' && line[i+1] == 'r')) {
			if end, ok := scanRustRawString(line[i:]); ok {
				emit(line[i:i+end], pg.Tokens.String)
				i += end
				prevNonWSByte = '"'
				prevWord = ""
				continue
			}
		}

		// Rust lifetimes ('a, 'static, '_) vs character literals ('x', '\n').
		if lang == langRust && c == '\'' {
			if i+1 < n && isIdentStart(line[i+1]) && !(i+2 < n && line[i+2] == '\'') {
				j := i + 1
				for j < n && isIdentCont(line[j]) {
					j++
				}
				if j < n && line[j] == '\'' {
					emit(line[i:j+1], pg.Tokens.String)
					i = j + 1
					prevNonWSByte = '\''
				} else {
					emit(line[i:j], decoCol)
					i = j
					prevNonWSByte = line[i-1]
				}
				prevWord = ""
				continue
			}
		}

		// Backtick raw/template strings in Go and JS/TS.
		if c == '`' && (lang == langGo || lang == langJS) {
			if end := scanStringUnescaped(line[i+1:], '`'); end >= 0 {
				emit(line[i:i+1+end+1], pg.Tokens.String)
				i += 1 + end + 1
				prevNonWSByte = '`'
				prevWord = ""
				continue
			}
			emit(line[i:], pg.Tokens.String)
			return spans, lexBacktick
		}

		if hdl {
			if length, color := scanHDLToken(lang, line[i:], pg, decoCol); length > 0 {
				emit(line[i:i+length], color)
				i += length
				prevNonWSByte = line[i-1]
				prevWord = ""
				continue
			}
		}

		// Quoted strings "..." or '...'.
		if c == '"' || (c == '\'' && !hdl && lang != langJSON && lang != langJSONC) {
			quote := c
			j := i + 1
			for j < n && line[j] != '\n' {
				if line[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == quote {
					j++
					break
				}
				j++
			}
			col := pg.Tokens.String
			if (lang == langJSON || lang == langJSONC) && quote == '"' {
				rest := strings.TrimLeft(line[j:], " \t")
				if strings.HasPrefix(rest, ":") {
					col = pg.Tokens.Type
				}
			}
			emit(line[i:j], col)
			i = j
			prevNonWSByte = quote
			prevWord = ""
			continue
		}

		// Numbers (hex, binary, octal, decimal, float, scientific exponent, CSS units).
		if c >= '0' && c <= '9' {
			j := scanNumberLiteral(lang, line, i)
			emit(line[i:j], pg.Tokens.Number)
			i = j
			prevNonWSByte = line[i-1]
			prevWord = ""
			continue
		}

		// Identifiers / Keywords / Constants / Types / Function declarations & calls.
		if isIdentStart(c) {
			j := i + 1
			for j < n && (isIdentCont(line[j]) || (hdl && line[j] == '$') || (lang == langCSS && line[j] == '-') || (lang == langRuby && j > i+1 && (line[j] == '?' || line[j] == '!'))) {
				j++
				if lang == langRuby && (line[j-1] == '?' || line[j-1] == '!') {
					break
				}
			}
			tok := line[i:j]

			// CSS property name before ':'.
			if lang == langCSS {
				rest := strings.TrimLeft(line[j:], " \t")
				if strings.HasPrefix(rest, ":") && !strings.HasPrefix(rest, "::") {
					emit(tok, pg.Tokens.Type)
					i = j
					prevNonWSByte = tok[len(tok)-1]
					prevWord = tok
					continue
				}
			}
			// HCL / Proto / GraphQL key/field name before '=' or ':'.
			if lang == langHCL {
				rest := strings.TrimLeft(line[j:], " \t")
				if strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==") {
					emit(tok, pg.Tokens.Type)
					i = j
					prevNonWSByte = tok[len(tok)-1]
					prevWord = tok
					continue
				}
			}
			// Python string prefixes f"...", r"...", b"...", f"""...""".
			if lang == langPython && j < n && (line[j] == '"' || line[j] == '\'') && isPythonStringPrefix(tok) {
				emit(tok, decoCol)
				i = j
				prevNonWSByte = tok[len(tok)-1]
				prevWord = tok
				continue
			}

			var col style.Color
			if expectFuncName && inGoReceiver == 0 {
				trimmedAfter := strings.TrimLeft(line[j:], " \t")
				isMethodAfterRecv := !hadGoReceiver || (len(trimmedAfter) > 0 && (trimmedAfter[0] == '(' || trimmedAfter[0] == '['))
				expectFuncName = false
				hadGoReceiver = false
				if isMethodAfterRecv && !keywordForLang(lang, tok) && !builtinTypeForLang(lang, tok) {
					col = pg.Tokens.Function
				} else {
					col = classifyToken(lang, tok, line[j:], prevNonWSByte, prevWord, pg, constCol)
				}
			} else {
				col = classifyToken(lang, tok, line[j:], prevNonWSByte, prevWord, pg, constCol)
				if isFuncDeclKeyword(lang, tok) {
					expectFuncName = true
					hadGoReceiver = false
				}
			}
			emit(tok, col)
			i = j
			prevNonWSByte = tok[len(tok)-1]
			prevWord = tok
			continue
		}

		// Track Go method receiver parentheses right after `func (...) MethodName`.
		if expectFuncName && lang == langGo {
			if c == '(' {
				inGoReceiver++
				hadGoReceiver = true
			} else if c == ')' && inGoReceiver > 0 {
				inGoReceiver--
				if inGoReceiver == 0 {
					emit(")", pg.CodeText)
					i++
					prevNonWSByte = ')'
					continue
				}
			}
		} else if expectFuncName && c != '<' && c != '>' {
			expectFuncName = false
			hadGoReceiver = false
		}

		// Multi-dot range/spread operators (.. / ... / ..= / ..<) vs single dot member access.
		if c == '.' {
			if i+1 < n && line[i+1] == '.' {
				j := i + 2
				if j < n && (line[j] == '.' || line[j] == '=' || line[j] == '<') {
					j++
				}
				emit(line[i:j], opCol)
				i = j
				prevNonWSByte = '.'
				prevWord = ""
				continue
			}
			emit(".", pg.CodeText)
			i++
			prevNonWSByte = '.'
			continue
		}

		// Symbolic operators vs structural punctuation.
		if isSymbolicOperator(lang, c) {
			j := i + 1
			for j < n && isSymbolicOperator(lang, line[j]) && !startsCommentOrSpecial(lang, line, j) {
				j++
			}
			op := line[i:j]
			emit(op, opCol)
			i = j
			prevNonWSByte = line[i-1]
			prevWord = op
			continue
		}

		// Structural delimiters: ( ) [ ] { } , ; etc.
		emit(line[i:i+1], pg.CodeText)
		prevNonWSByte = c
		if c != ')' && c != ']' {
			prevWord = ""
		}
		i++
	}

	return spans, state
}

func scanNumberLiteral(lang lexLang, line string, i int) int {
	n := len(line)
	j := i + 1
	if line[i] == '0' && j < n && (line[j] == 'x' || line[j] == 'X' || line[j] == 'b' || line[j] == 'B' || line[j] == 'o' || line[j] == 'O') {
		j++
		for j < n && (isHexDigit(line[j]) || line[j] == '_') {
			j++
		}
		return j
	}
	for j < n && ((line[j] >= '0' && line[j] <= '9') || line[j] == '_') {
		j++
	}
	if j < n && line[j] == '.' && j+1 < n && line[j+1] >= '0' && line[j+1] <= '9' {
		j++
		for j < n && ((line[j] >= '0' && line[j] <= '9') || line[j] == '_') {
			j++
		}
	}
	if j < n && (line[j] == 'e' || line[j] == 'E') {
		k := j + 1
		if k < n && (line[k] == '+' || line[k] == '-') {
			k++
		}
		if k < n && line[k] >= '0' && line[k] <= '9' {
			j = k + 1
			for j < n && ((line[j] >= '0' && line[j] <= '9') || line[j] == '_') {
				j++
			}
		}
	}
	for j < n && isIdentCont(line[j]) {
		j++
	}
	if lang == langCSS && j < n && line[j] == '%' {
		j++
	}
	return j
}

func scanBalancedBracket(s string, openB, closeB byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\'':
			q := s[i]
			i++
			for i < len(s) && s[i] != q {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				i++
			}
		case openB:
			depth++
		case closeB:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func isRegexPrefix(prevByte byte, prevWord string) bool {
	if prevByte == 0 {
		return true
	}
	switch prevByte {
	case '(', '[', '{', '=', ':', ',', ';', '!', '&', '|', '?', '+', '-', '~', '^', '%':
		return true
	}
	switch prevWord {
	case "=>", "return", "case", "throw", "typeof", "in", "of", "yield", "await", "delete", "void":
		return true
	}
	return false
}

func scanJSRegex(s string) int {
	// s[0] == '/' and s[1] is neither '/' nor '*'.
	if len(s) < 2 || s[1] == ' ' || s[1] == '\t' || s[1] == '=' {
		return -1
	}
	inClass := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\n' || c == '\r' {
			return -1
		}
		if c == '\\' {
			i++
			continue
		}
		if c == '[' {
			inClass = true
			continue
		}
		if c == ']' && inClass {
			inClass = false
			continue
		}
		if c == '<' && !inClass && !(i >= 2 && s[i-1] == '?') {
			return -1
		}
		if c == '/' && !inClass {
			j := i + 1
			for j < len(s) && isIdentStart(s[j]) {
				j++
			}
			return j
		}
	}
	return -1
}

func isFuncDeclKeyword(lang lexLang, tok string) bool {
	switch lang {
	case langGo:
		return tok == "func"
	case langRust, langZig:
		return tok == "fn"
	case langPython, langRuby:
		return tok == "def"
	case langJS, langPHP, langLua:
		return tok == "function"
	}
	return false
}

func isSymbolicOperator(lang lexLang, b byte) bool {
	if lang == langJSON || lang == langJSONC {
		return false
	}
	if (lang == langVerilog || lang == langSystemVerilog) && (b == '#' || b == '@' || b == '\'') {
		return true
	}
	switch b {
	case '+', '-', '*', '/', '%', '=', '!', '<', '>', '&', '|', '^', '~', '?', ':':
		return true
	}
	return false
}

func startsCommentOrSpecial(lang lexLang, line string, i int) bool {
	n := len(line)
	c := line[i]
	if c == '\'' && (lang == langVerilog || lang == langSystemVerilog) {
		return true // The apostrophe may start a numeric literal.
	}
	if c == '/' && i+1 < n && (line[i+1] == '/' || line[i+1] == '*') {
		return hasSlashSlashComment(lang) || hasBlockComment(lang)
	}
	if c == '-' && i+1 < n && line[i+1] == '-' && (lang == langSQL || lang == langLua) {
		return true
	}
	return false
}

func hasSlashSlashComment(lang lexLang) bool {
	switch lang {
	case langGo, langRust, langZig, langCStyle, langJS, langPHP, langJSONC, langHCL, langProto, langGeneric, langVerilog, langSystemVerilog:
		return true
	}
	return false
}

func hasHashComment(lang lexLang) bool {
	switch lang {
	case langPython, langRuby, langPHP, langShell, langHCL, langGraphQL, langGeneric:
		return true
	}
	return false
}

func hasBlockComment(lang lexLang) bool {
	switch lang {
	case langGo, langRust, langCStyle, langJS, langPHP, langJSONC, langSQL, langCSS, langHCL, langProto, langGeneric, langVerilog, langSystemVerilog:
		return true
	}
	return false
}

func hasAtAnnotation(lang lexLang) bool {
	switch lang {
	case langCSS, langPython, langCStyle, langJS, langZig, langGraphQL, langProto:
		return true
	}
	return false
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentCont(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isPythonStringPrefix(s string) bool {
	switch strings.ToLower(s) {
	case "f", "r", "b", "u", "fr", "rf", "br", "rb":
		return true
	}
	return false
}

func scanStringUnescaped(s string, quote byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == quote {
			return i
		}
	}
	return -1
}

func scanTripleQuote(s, delim string) int {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i:i+3] == delim {
			return i
		}
	}
	return -1
}

func scanRustRawString(s string) (int, bool) {
	i := 0
	if s[i] == 'b' {
		i++
	}
	if i >= len(s) || s[i] != 'r' {
		return 0, false
	}
	i++
	hashes := 0
	for i < len(s) && s[i] == '#' {
		hashes++
		i++
	}
	if i >= len(s) || s[i] != '"' {
		return 0, false
	}
	i++
	for i < len(s) {
		if s[i] == '"' {
			ok := true
			if i+1+hashes <= len(s) {
				for h := 0; h < hashes; h++ {
					if s[i+1+h] != '#' {
						ok = false
						break
					}
				}
				if ok {
					return i + 1 + hashes, true
				}
			}
		}
		i++
	}
	return 0, false
}

func classifyToken(lang lexLang, tok, rest string, prevByte byte, prevWord string, pg Page, constCol style.Color) style.Color {
	if lang == langVerilog || lang == langSystemVerilog {
		return classifyHDLWord(lang, tok, rest, pg, constCol)
	}
	trimmedRest := strings.TrimLeft(rest, " \t")
	switch lang {
	case langJSON, langJSONC:
		if tok == "true" || tok == "false" || tok == "null" {
			return constCol
		}
		return pg.CodeText
	case langCSS:
		if len(trimmedRest) > 0 && trimmedRest[0] == '(' {
			return pg.Tokens.Function
		}
		if cssKeywords[strings.ToLower(tok)] {
			return constCol
		}
		return pg.CodeText
	case langSQL:
		up := strings.ToUpper(tok)
		if up == "TRUE" || up == "FALSE" || up == "NULL" {
			return constCol
		}
		if sqlTypes[up] {
			return pg.Tokens.Type
		}
		if sqlKeywords[up] {
			return pg.Tokens.Keyword
		}
		if len(trimmedRest) > 0 && trimmedRest[0] == '(' {
			return pg.Tokens.Function
		}
		return pg.CodeText
	}

	if constantForLang(lang, tok) {
		return constCol
	}
	if keywordForLang(lang, tok) {
		return pg.Tokens.Keyword
	}
	if builtinTypeForLang(lang, tok) {
		return pg.Tokens.Type
	}

	isCall := len(trimmedRest) > 0 && (trimmedRest[0] == '(' || (lang == langRust && strings.HasPrefix(trimmedRest, "!")))
	if !isCall && hasGenericCallSuffix(lang, trimmedRest) {
		isCall = true
	}

	if isCall && prevWord != "new" && prevWord != "struct" && prevWord != "class" && prevWord != "type" {
		if prevByte == '.' || !(tok[0] >= 'A' && tok[0] <= 'Z') || lang == langGo {
			return pg.Tokens.Function
		}
	}

	if len(tok) >= 2 && isAllUpper(tok) {
		return constCol
	}
	if len(tok) > 0 && tok[0] >= 'A' && tok[0] <= 'Z' {
		return pg.Tokens.Type
	}
	if isCall {
		return pg.Tokens.Function
	}
	return pg.CodeText
}

func hasGenericCallSuffix(lang lexLang, rest string) bool {
	if len(rest) < 3 {
		return false
	}
	var openB, closeB byte
	switch {
	case rest[0] == '<' && (lang == langRust || lang == langJS || lang == langCStyle):
		openB, closeB = '<', '>'
	case rest[0] == '[' && lang == langGo:
		openB, closeB = '[', ']'
	default:
		return false
	}
	end := scanBalancedBracket(rest, openB, closeB)
	if end <= 0 || end >= len(rest) {
		return false
	}
	after := strings.TrimLeft(rest[end:], " \t")
	return len(after) > 0 && after[0] == '('
}

func isAllUpper(s string) bool {
	hasLetter := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			return false
		}
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasLetter = true
		}
	}
	return hasLetter
}

func constantForLang(lang lexLang, tok string) bool {
	switch lang {
	case langGo:
		return tok == "true" || tok == "false" || tok == "nil" || tok == "iota"
	case langRust:
		return tok == "true" || tok == "false" || tok == "self" || tok == "None" || tok == "Some" || tok == "Ok" || tok == "Err"
	case langZig:
		return tok == "true" || tok == "false" || tok == "null" || tok == "undefined"
	case langCStyle:
		return tok == "true" || tok == "false" || tok == "null" || tok == "nil" || tok == "nullptr" || tok == "this" || tok == "self" || tok == "super"
	case langJS:
		return tok == "true" || tok == "false" || tok == "null" || tok == "undefined" || tok == "NaN" || tok == "Infinity" || tok == "this" || tok == "super"
	case langPython:
		return tok == "True" || tok == "False" || tok == "None" || tok == "self" || tok == "cls"
	case langRuby:
		return tok == "true" || tok == "false" || tok == "nil" || tok == "self" || tok == "super"
	case langPHP:
		low := strings.ToLower(tok)
		return low == "true" || low == "false" || low == "null"
	case langLua:
		return tok == "true" || tok == "false" || tok == "nil" || tok == "self"
	case langShell:
		return tok == "true" || tok == "false"
	case langHCL, langGraphQL, langProto:
		return tok == "true" || tok == "false" || tok == "null"
	default:
		return tok == "true" || tok == "false" || tok == "nil" || tok == "null" || tok == "None" || tok == "True" || tok == "False" || tok == "undefined"
	}
}

func keywordForLang(lang lexLang, tok string) bool {
	switch lang {
	case langGo:
		return goKeywords[tok]
	case langRust:
		return rustKeywords[tok]
	case langZig:
		return zigKeywords[tok]
	case langCStyle:
		return cStyleKeywords[tok]
	case langJS:
		return jsKeywords[tok]
	case langPython:
		return pythonKeywords[tok]
	case langRuby:
		return rubyKeywords[tok]
	case langPHP:
		return phpKeywords[tok]
	case langLua:
		return luaKeywords[tok]
	case langShell:
		return shellKeywords[tok] || dockerfileKeywords[tok]
	case langHCL:
		return hclKeywords[tok]
	case langGraphQL:
		return graphqlKeywords[tok]
	case langProto:
		return protoKeywords[tok]
	default:
		return genericKeywords[tok]
	}
}

func builtinTypeForLang(lang lexLang, tok string) bool {
	switch lang {
	case langGo:
		return goTypes[tok]
	case langRust:
		return rustTypes[tok]
	case langZig:
		return zigTypes[tok]
	case langCStyle:
		return cStyleTypes[tok]
	case langJS:
		return jsTypes[tok]
	case langPython:
		return pythonTypes[tok]
	case langGraphQL:
		return graphqlTypes[tok]
	case langProto:
		return protoTypes[tok]
	case langHCL:
		return hclTypes[tok]
	}
	return false
}

func wordSet(words string) map[string]bool {
	fields := strings.Fields(words)
	m := make(map[string]bool, len(fields))
	for _, w := range fields {
		m[w] = true
	}
	return m
}

var (
	goKeywords = wordSet("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var")
	goTypes    = wordSet("any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr")

	rustKeywords = wordSet("as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return static struct super trait type unsafe use where while")
	rustTypes    = wordSet("Self bool char f32 f64 i8 i16 i32 i64 i128 isize str u8 u16 u32 u64 u128 usize String Vec Option Result Box Arc Rc Cow HashMap HashSet BTreeMap")

	zigKeywords = wordSet("addrspace align allowzero and anyframe asm async await break catch comptime const continue defer else enum errdefer error export extern fn for if inline noalias nosuspend orelse or packed pub resume return linksection struct suspend switch test threadlocal try union unreachable usingnamespace var volatile while")
	zigTypes    = wordSet("anyerror anyopaque anytype bool c_int c_long c_short c_uint c_ulong c_void comptime_float comptime_int f16 f32 f64 f80 f128 i8 i16 i32 i64 i128 isize noreturn type u8 u16 u32 u64 u128 usize void")

	cStyleKeywords = wordSet("abstract as assert async await break case catch class companion const constexpr continue covariat default defer delegate do dynamic else enum export extends extension external factory final finally for foreach from func function fun get goto guard if implements import in init inline inout interface internal is late let mutating namespace new noexcept operator open out override package private protected protocol public rethrow return sealed set sizeof some static struct subscript throws try type typealias typedef typename throws using val var virtual void volatile where while yield")
	cStyleTypes    = wordSet("auto bool boolean byte char char16_t char32_t double dynamic float int int8_t int16_t int32_t int64_t long rune short signed size_t ssize_t string uint uint8_t uint16_t uint32_t uint64_t uintptr_t unsigned wchar_t Int Double Float Bool String List Map Set Array Optional Future Stream Widget")

	jsKeywords = wordSet("as async await break case catch class const continue debugger default declare delete do else enum export extends finally for from function get if implements import in infer instanceof interface is keyof let module namespace new of override package private protected public readonly return satisfies set static switch throw try type typeof using var void while with yield")
	jsTypes    = wordSet("any bigint boolean never number object string symbol unknown Array ReadonlyArray Promise Record Partial Required Pick Omit Exclude Extract Map Set WeakMap WeakSet Date Error RegExp URL Response Request")

	pythonKeywords = wordSet("and as assert async await break class continue def del elif else except finally for from global if import in is lambda match case nonlocal not or pass raise return try type while with yield")
	pythonTypes    = wordSet("bool bytes bytearray complex dict float frozenset int list memoryview object range set slice str tuple Exception BaseException ValueError TypeError KeyError RuntimeError Any Callable Optional Sequence Mapping Iterable")

	rubyKeywords       = wordSet("BEGIN END alias and begin break case class def defined? do else elsif end ensure for if in module next not or redo rescue retry return then undef unless until when while yield")
	phpKeywords        = wordSet("abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile enum eval exit extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new or print private protected public readonly require require_once return static switch throw trait try unset use var while xor yield")
	luaKeywords        = wordSet("and break do else elseif end for function goto if in local not or repeat return then until while")
	shellKeywords      = wordSet("if then else elif fi case esac for while until do done in function select time coproc export local readonly declare typeset unset return exit break continue trap source eval exec shift set alias unalias")
	dockerfileKeywords = wordSet("FROM AS RUN CMD LABEL MAINTAINER EXPOSE ENV ADD COPY ENTRYPOINT VOLUME USER WORKDIR ARG ONBUILD STOPSIGNAL HEALTHCHECK SHELL")

	hclKeywords     = wordSet("resource data variable output locals module provider terraform moved import check for in if dynamic content")
	hclTypes        = wordSet("string number bool list set map object tuple any")
	graphqlKeywords = wordSet("query mutation subscription fragment on type interface union enum input extend scalar schema directive implements repeatable")
	graphqlTypes    = wordSet("Int Float String Boolean ID")
	protoKeywords   = wordSet("syntax edition import weak public package option inf message oneof map extensions to max reserved enum service rpc stream returns optional required repeated group")
	protoTypes      = wordSet("double float int32 int64 uint32 uint64 sint32 sint64 fixed32 fixed64 sfixed32 sfixed64 bool string bytes")

	cssKeywords = wordSet("auto none inherit initial unset revert solid dashed dotted transparent currentcolor flex grid block inline hidden visible relative absolute fixed sticky center start end stretch space-between pointer bold normal italic nowrap")

	sqlKeywords = wordSet("ADD ALL ALTER AND ANY AS ASC AUTHORIZATION BACKUP BEGIN BETWEEN BREAK BROWSE BULK BY CASCADE CASE CHECK CHECKPOINT CLOSE CLUSTERED COALESCE COLLATE COLUMN COMMIT COMPUTE CONSTRAINT CONTAINS CONTINUE CONVERT CREATE CROSS CURRENT CURRENT_DATE CURRENT_TIME CURRENT_TIMESTAMP CURRENT_USER CURSOR DATABASE DBCC DEALLOCATE DECLARE DEFAULT DELETE DENY DESC DISK DISTINCT DISTRIBUTED DROP DUMP ELSE END ERRLVL ESCAPE EXCEPT EXEC EXECUTE EXISTS EXIT EXTERNAL FETCH FILE FILLFACTOR FOR FOREIGN FREETEXT FROM FULL FUNCTION GOTO GRANT GROUP HAVING HOLDLOCK IDENTITY IF IN INDEX INNER INSERT INTERSECT INTO IS JOIN KEY KILL LEFT LIKE LIMIT LINENO LOAD MERGE NATIONAL NOCHECK NONCLUSTERED NOT NULLIF OF OFF OFFSETS ON OPEN OPENDATASOURCE OPENQUERY OPENROWSET OPENXML OPTION OR ORDER OUTER OVER PERCENT PIVOT PLAN PRECISION PRIMARY PRINT PROC PROCEDURE PUBLIC RAISERROR READ READTEXT RECONFIGURE REFERENCES REPLICATION RESTORE RESTRICT RETURN REVERT REVOKE RIGHT ROLLBACK ROWCOUNT ROWGUIDCOL RULE SAVE SCHEMA SECURITYAUDIT SELECT SEMANTICKEYPHRASETABLE SEMANTICSIMILARITYDETAILSTABLE SEMANTICSIMILARITYTABLE SESSION_USER SET SETUSER SHUTDOWN SOME STATISTICS SYSTEM_USER TABLE TABLESAMPLE TEXTSIZE THEN TO TOP TRAN TRANSACTION TRIGGER TRUNCATE TRY_CONVERT UNION UNIQUE UNPIVOT UPDATE UPDATETEXT USE USER VALUES VARYING VIEW WAITFOR WHEN WHERE WHILE WITH WITHIN WRITETEXT")
	sqlTypes    = wordSet("BIGINT BINARY BIT BLOB BOOLEAN BYTEA CHAR CHARACTER CLOB DATE DATETIME DEC DECIMAL DOUBLE FLOAT INT INTEGER INTERVAL JSON JSONB NUMERIC NVARCHAR REAL SERIAL SMALLINT SMALLSERIAL TEXT TIME TIMESTAMP TIMESTAMPTZ TINYINT UUID VARBINARY VARCHAR XML")

	genericKeywords = wordSet("func function return if else for while range break continue switch case default type struct interface var const let import from package def class public private static fn pub impl enum use match async await try catch throw new select go defer")
)

func startsHTMLTag(text string) bool {
	if len(text) < 2 || text[0] != '<' {
		return false
	}
	return isIdentStart(text[1]) || text[1] == '/' || text[1] == '!'
}

func lexHTMLLine(line string, state lexState, pg Page) ([]ui.Span, lexState) {
	var spans []ui.Span
	emit := func(text string, color style.Color) {
		if text == "" {
			return
		}
		if len(spans) > 0 && style.Resolve(spans[len(spans)-1].Style).TextColor() == color {
			spans[len(spans)-1].Text += text
		} else {
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(color)})
		}
	}
	decoCol := tokOr(pg.Tokens.Decorator, pg.Tokens.Type)
	opCol := tokOr(pg.Tokens.Operator, pg.CodeText)

	n := len(line)
	i := 0
	if state == lexHTMLComment {
		if end := strings.Index(line, "-->"); end >= 0 {
			emit(line[:end+3], pg.Tokens.Comment)
			i = end + 3
			state = lexNormal
		} else {
			emit(line, pg.Tokens.Comment)
			return spans, lexHTMLComment
		}
	}
	for i < n {
		if strings.HasPrefix(line[i:], "<!--") {
			if end := strings.Index(line[i+4:], "-->"); end >= 0 {
				emit(line[i:i+4+end+3], pg.Tokens.Comment)
				i += 4 + end + 3
				continue
			}
			emit(line[i:], pg.Tokens.Comment)
			return spans, lexHTMLComment
		}
		if startsHTMLTag(line[i:]) {
			bEnd := i + 1
			isBang := line[bEnd] == '!'
			if line[bEnd] == '/' || isBang {
				bEnd++
			}
			emit(line[i:bEnd], opCol)
			j := bEnd
			for j < n && (isIdentCont(line[j]) || line[j] == '-' || line[j] == ':') {
				j++
			}
			tagCol := pg.Tokens.Type
			if isBang {
				tagCol = pg.Tokens.Keyword
			}
			emit(line[bEnd:j], tagCol)
			i = j
			for i < n && line[i] != '>' {
				c := line[i]
				if c == '/' && i+1 < n && line[i+1] == '>' {
					emit("/>", opCol)
					i += 2
					goto nextHTMLToken
				}
				if c == '"' || c == '\'' {
					k := i + 1
					for k < n && line[k] != '\n' && line[k] != c {
						k++
					}
					if k < n && line[k] == c {
						k++
					}
					emit(line[i:k], pg.Tokens.String)
					i = k
					continue
				}
				if isIdentStart(c) {
					k := i + 1
					for k < n && (isIdentCont(line[k]) || line[k] == '-' || line[k] == ':') {
						k++
					}
					emit(line[i:k], decoCol)
					i = k
					continue
				}
				if c == '=' {
					emit("=", opCol)
					i++
					continue
				}
				emit(line[i:i+1], pg.CodeText)
				i++
			}
			if i < n && line[i] == '>' {
				emit(">", opCol)
				i++
			}
		nextHTMLToken:
			continue
		}
		// Keep literal less-than signs in the text run up to the next tag.
		start := i
		i++
		for i < n && !startsHTMLTag(line[i:]) {
			i++
		}
		emit(line[start:i], pg.CodeText)
	}
	return spans, state
}

func lexConfigLine(lang lexLang, line string, pg Page) []ui.Span {
	var spans []ui.Span
	emit := func(text string, color style.Color) {
		if text == "" {
			return
		}
		if len(spans) > 0 && style.Resolve(spans[len(spans)-1].Style).TextColor() == color {
			spans[len(spans)-1].Text += text
		} else {
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(color)})
		}
	}
	constCol := tokOr(pg.Tokens.Constant, pg.Tokens.Keyword)
	opCol := tokOr(pg.Tokens.Operator, pg.CodeText)

	n := len(line)
	i := 0
	for i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i > 0 {
		emit(line[:i], pg.CodeText)
	}
	if i >= n {
		return spans
	}
	if line[i] == '#' {
		emit(line[i:], pg.Tokens.Comment)
		return spans
	}
	if lang == langTOML && line[i] == '[' {
		if end := strings.LastIndexByte(line[i:], ']'); end >= 0 {
			emit(line[i:i+end+1], pg.Tokens.Function)
			i += end + 1
		}
	}
	if lang == langYAML && strings.HasPrefix(line[i:], "- ") {
		emit("- ", pg.Tokens.Keyword)
		i += 2
	}
	// Highlight key before ':' (YAML) or '=' (TOML) as pg.Tokens.Type.
	sep := byte(':')
	if lang == langTOML {
		sep = '='
	}
	if idx := strings.IndexByte(line[i:], sep); idx > 0 {
		keyPart := line[i : i+idx]
		afterSep := i + idx + 1
		validYAMLColon := lang != langYAML || afterSep >= n || line[afterSep] == ' ' || line[afterSep] == '\t' || line[afterSep] == '\r' || line[afterSep] == '\n'
		if validYAMLColon && !strings.ContainsAny(keyPart, "#\"'") {
			trimmedRight := strings.TrimRight(keyPart, " \t")
			emit(trimmedRight, pg.Tokens.Type)
			if len(trimmedRight) < len(keyPart) {
				emit(keyPart[len(trimmedRight):], pg.CodeText)
			}
			emit(line[i+idx:afterSep], opCol)
			i = afterSep
		}
	}
	for i < n {
		c := line[i]
		if c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			emit(line[i:], pg.Tokens.Comment)
			break
		}
		if c == '"' || c == '\'' {
			j := i + 1
			for j < n && line[j] != '\n' {
				if line[j] == '\\' && c == '"' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == c {
					j++
					break
				}
				j++
			}
			emit(line[i:j], pg.Tokens.String)
			i = j
			continue
		}
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < n && (isIdentCont(line[j]) || line[j] == '.' || line[j] == '-' || line[j] == ':') {
				j++
			}
			emit(line[i:j], pg.Tokens.Number)
			i = j
			continue
		}
		if isIdentStart(c) {
			j := i + 1
			for j < n && (isIdentCont(line[j]) || line[j] == '-') {
				j++
			}
			tok := line[i:j]
			switch tok {
			case "true", "false", "null", "nil", "yes", "no":
				emit(tok, constCol)
			default:
				emit(tok, pg.CodeText)
			}
			i = j
			continue
		}
		emit(line[i:i+1], pg.CodeText)
		i++
	}
	return spans
}

func lexMarkdownLine(line string, pg Page) []ui.Span {
	trimmed := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmed, "#") {
		return []ui.Span{{Text: line, Style: style.TextColor(pg.Tokens.Keyword)}}
	}
	if strings.HasPrefix(trimmed, ">") {
		return []ui.Span{{Text: line, Style: style.TextColor(pg.Tokens.Comment)}}
	}
	var spans []ui.Span
	emit := func(text string, color style.Color) {
		if text == "" {
			return
		}
		if len(spans) > 0 && style.Resolve(spans[len(spans)-1].Style).TextColor() == color {
			spans[len(spans)-1].Text += text
		} else {
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(color)})
		}
	}
	for i := 0; i < len(line); {
		if line[i] == '`' {
			if end := strings.IndexByte(line[i+1:], '`'); end >= 0 {
				emit(line[i:i+1+end+1], pg.Tokens.String)
				i += 1 + end + 1
				continue
			}
		}
		if strings.HasPrefix(line[i:], "**") {
			if end := strings.Index(line[i+2:], "**"); end >= 0 {
				emit(line[i:i+2+end+2], pg.Tokens.Type)
				i += 2 + end + 2
				continue
			}
		}
		if line[i] == '[' {
			if closeBr := strings.IndexByte(line[i+1:], ']'); closeBr >= 0 {
				after := i + 1 + closeBr + 1
				if after < len(line) && line[after] == '(' {
					if closePar := strings.IndexByte(line[after+1:], ')'); closePar >= 0 {
						emit(line[i:after+1+closePar+1], pg.Tokens.Function)
						i = after + 1 + closePar + 1
						continue
					}
				}
			}
		}
		emit(line[i:i+1], pg.CodeText)
		i++
	}
	return spans
}

var mermaidKeywords = wordSet("flowchart graph sequenceDiagram stateDiagram timeline title section accTitle accDescr state subgraph end direction participant actor autonumber activate deactivate loop alt else opt par and rect Note note left right of over as choice fork join hide empty description TD TB LR RL BT")

func lexMermaidLine(line string, pg Page) []ui.Span {
	var spans []ui.Span
	emit := func(text string, color style.Color) {
		if text == "" {
			return
		}
		if len(spans) > 0 && style.Resolve(spans[len(spans)-1].Style).TextColor() == color {
			spans[len(spans)-1].Text += text
		} else {
			spans = append(spans, ui.Span{Text: text, Style: style.TextColor(color)})
		}
	}
	n := len(line)
	for i := 0; i < n; {
		if i+1 < n && line[i] == '%' && line[i+1] == '%' {
			emit(line[i:], pg.Tokens.Comment)
			break
		}
		if line[i] == '"' {
			j := i + 1
			for j < n && line[j] != '\n' {
				if line[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == '"' {
					j++
					break
				}
				j++
			}
			emit(line[i:j], pg.Tokens.String)
			i = j
			continue
		}
		if strings.HasPrefix(line[i:], "stateDiagram-v2") && (i+15 == n || !isIdentCont(line[i+15])) {
			emit("stateDiagram-v2", pg.Tokens.Keyword)
			i += 15
			continue
		}
		if strings.HasPrefix(line[i:], "[*]") {
			emit("[*]", pg.Tokens.Keyword)
			i += 3
			continue
		}
		if isIdentStart(line[i]) {
			j := i + 1
			for j < n && isIdentCont(line[j]) {
				j++
			}
			tok := line[i:j]
			if mermaidKeywords[tok] {
				emit(tok, pg.Tokens.Keyword)
			} else {
				emit(tok, pg.CodeText)
			}
			i = j
			continue
		}
		if strings.HasPrefix(line[i:], "-->") || strings.HasPrefix(line[i:], "->") || strings.HasPrefix(line[i:], "-.->") || strings.HasPrefix(line[i:], "==>") ||
			strings.HasPrefix(line[i:], "->>") || strings.HasPrefix(line[i:], "-->>") || strings.HasPrefix(line[i:], "<-->") ||
			strings.HasPrefix(line[i:], "---") {
			j := i
			for j < n && (line[j] == '-' || line[j] == '.' || line[j] == '=' || line[j] == '>' || line[j] == '<' || line[j] == 'x' || line[j] == 'o') {
				j++
			}
			emit(line[i:j], pg.Tokens.Function)
			i = j
			continue
		}
		emit(line[i:i+1], pg.CodeText)
		i++
	}
	return spans
}
