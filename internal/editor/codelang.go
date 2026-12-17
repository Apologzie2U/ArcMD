package editor

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type codeLanguageEntry struct {
	name    string
	label   string
	aliases []string
}

// codeLanguages are the languages the picker offers, by fence name.
var codeLanguages = []codeLanguageEntry{
	{name: "", label: "纯文本", aliases: []string{"plain", "plaintext", "text", "txt"}},
	{name: "go", label: "Go", aliases: []string{"golang"}},
	{name: "javascript", label: "JavaScript", aliases: []string{"js", "mjs", "cjs", "node"}},
	{name: "jsx", label: "JSX", aliases: []string{"react"}},
	{name: "typescript", label: "TypeScript", aliases: []string{"ts", "mts", "cts"}},
	{name: "tsx", label: "TSX", aliases: []string{"react-ts"}},
	{name: "python", label: "Python", aliases: []string{"py", "python3"}},
	{name: "rust", label: "Rust", aliases: []string{"rs"}},
	{name: "zig", label: "Zig"},
	{name: "java", label: "Java"},
	{name: "verilog", label: "Verilog", aliases: []string{"v", "vh"}},
	{name: "systemverilog", label: "SystemVerilog", aliases: []string{"sv", "svh", "system-verilog"}},
	{name: "uvm", label: "UVM"},
	{name: "c", label: "C", aliases: []string{"h"}},
	{name: "cpp", label: "C++", aliases: []string{"c++", "cc", "cxx", "hpp"}},
	{name: "csharp", label: "C#", aliases: []string{"c#", "cs", "dotnet"}},
	{name: "swift", label: "Swift"},
	{name: "kotlin", label: "Kotlin", aliases: []string{"kt"}},
	{name: "dart", label: "Dart", aliases: []string{"flutter"}},
	{name: "ruby", label: "Ruby", aliases: []string{"rb"}},
	{name: "php", label: "PHP"},
	{name: "lua", label: "Lua"},
	{name: "bash", label: "Shell", aliases: []string{"sh", "zsh", "shell"}},
	{name: "dockerfile", label: "Dockerfile", aliases: []string{"docker"}},
	{name: "sql", label: "SQL"},
	{name: "graphql", label: "GraphQL", aliases: []string{"gql"}},
	{name: "protobuf", label: "Protobuf", aliases: []string{"proto"}},
	{name: "terraform", label: "Terraform", aliases: []string{"tf", "hcl"}},
	{name: "html", label: "HTML", aliases: []string{"htm"}},
	{name: "xml", label: "XML"},
	{name: "svg", label: "SVG"},
	{name: "css", label: "CSS"},
	{name: "scss", label: "SCSS", aliases: []string{"sass"}},
	{name: "less", label: "Less"},
	{name: "json", label: "JSON"},
	{name: "jsonc", label: "JSONC"},
	{name: "yaml", label: "YAML", aliases: []string{"yml"}},
	{name: "toml", label: "TOML"},
	{name: "markdown", label: "Markdown", aliases: []string{"md"}},
	{name: "mermaid", label: "Mermaid", aliases: []string{"diagram", "流程图"}},
	{name: "excalidraw", label: "Excalidraw", aliases: []string{"whiteboard", "白板"}},
}

// languageLabel names a fence language for people.
func languageLabel(name string) string {
	for _, l := range codeLanguages {
		if strings.EqualFold(l.name, name) {
			return i18n.T(l.label)
		}
	}
	return name
}

func codeLanguageMatchRank(l codeLanguageEntry, q string) int {
	candidates := make([]string, 0, 3+len(l.aliases))
	if l.name != "" {
		candidates = append(candidates, strings.ToLower(l.name))
	}
	if lbl := strings.ToLower(l.label); lbl != "" {
		candidates = append(candidates, lbl)
	}
	if tr := strings.ToLower(i18n.T(l.label)); tr != "" {
		candidates = append(candidates, tr)
	}
	for _, a := range l.aliases {
		if a != "" {
			candidates = append(candidates, strings.ToLower(a))
		}
	}

	best := 99
	for _, cand := range candidates {
		switch {
		case cand == q:
			return 0
		case strings.HasPrefix(cand, q):
			best = min(best, 1)
		case strings.Contains(cand, q):
			best = min(best, 2)
		}
	}
	if best < 99 {
		return best
	}
	for _, cand := range candidates[:min(3, len(candidates))] {
		if subseqMatch(cand, q) {
			return 3
		}
	}
	return -1
}

func subseqMatch(text, query string) bool {
	if query == "" {
		return true
	}
	qi := 0
	qr := []rune(query)
	for _, r := range text {
		if r == qr[qi] {
			qi++
			if qi == len(qr) {
				return true
			}
		}
	}
	return false
}

func filterCodeLanguages(query string) []codeLanguageEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		out := make([]codeLanguageEntry, len(codeLanguages))
		copy(out, codeLanguages)
		return out
	}
	var buckets [4][]codeLanguageEntry
	for _, l := range codeLanguages {
		if rank := codeLanguageMatchRank(l, q); rank >= 0 && rank < len(buckets) {
			buckets[rank] = append(buckets[rank], l)
		}
	}
	total := len(buckets[0]) + len(buckets[1]) + len(buckets[2]) + len(buckets[3])
	out := make([]codeLanguageEntry, 0, total)
	for i := range buckets {
		out = append(out, buckets[i]...)
	}
	return out
}

func sanitizeCustomCodeLanguage(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.Trim(s, "`")
	if idx := strings.IndexAny(s, " \t\r\n"); idx >= 0 {
		s = s[:idx]
	}
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("+-_#.", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (e *Editor) openLangPicker(id string, at ui.Rect) {
	if e.ReadOnly || id == "" {
		return
	}
	e.colorOpen = false
	e.langOpen = true
	e.langID = id
	e.langAt = at
	e.invalidate()
}

func (e *Editor) closeLangPicker() {
	if !e.langOpen && e.langID == "" {
		return
	}
	e.langOpen = false
	e.langID = ""
	e.invalidate()
}

func (e *Editor) toggleLangPicker(id string, at ui.Rect) {
	if e.ReadOnly || id == "" {
		return
	}
	if e.langClosedByOutside == id {
		e.langClosedByOutside = ""
		return
	}
	if e.langOpen && e.langID == id {
		e.closeLangPicker()
		return
	}
	e.openLangPicker(id, at)
}

func (e *Editor) applyCodeLanguage(id, lang string) {
	if id == "" {
		return
	}
	e.Engine.SetLanguage(id, lang)
	e.closeLangPicker()
	e.sync()
	e.Focus()
	e.invalidate()
}

type langPickerChoice struct {
	name   string
	label  string
	custom bool
}

func (c langPickerChoice) key() string {
	if c.custom {
		return "custom:" + c.name
	}
	return "lang:" + c.name
}

func codeLanguageChoices(query string) []langPickerChoice {
	matches := filterCodeLanguages(query)
	if len(matches) > 0 {
		out := make([]langPickerChoice, 0, len(matches))
		for _, l := range matches {
			out = append(out, langPickerChoice{
				name:  l.name,
				label: i18n.T(l.label),
			})
		}
		return out
	}
	if custom := sanitizeCustomCodeLanguage(query); custom != "" {
		return []langPickerChoice{{
			name:   custom,
			label:  custom,
			custom: true,
		}}
	}
	return nil
}

func (e *Editor) codeLanguagePopover(surface ui.Element) {
	c := ui.Current()
	if !e.langOpen || e.langID == "" || e.ReadOnly {
		return
	}
	langID := e.langID
	bounds := e.surfaceBounds(surface)
	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	anchor := ui.Rect{
		X: bounds.X + e.langAt.X,
		Y: bounds.Y + e.langAt.Y + e.ownerVisualDY(langID),
		W: e.langAt.W,
		H: e.langAt.H,
	}
	panelW := float32(224)
	x, y, maxH := placeMenu(anchor, panelW, 320, 4, windowW, windowH)
	current := ""
	if b := e.blockByID(langID); b != nil {
		current = b.Language
	}

	query := ui.NewSignal("")
	kbIdx := ui.NewSignal(0)
	choices := ui.NewMemoFunc(func() []langPickerChoice {
		return codeLanguageChoices(query.Get())
	}, slices.Equal)

	themedOverlay(func() {
		t := ui.Current().Theme()
		pal := glassMenuColors(t, e.page)
		panel := ui.Column().Key("code-languages").Style(
			s.Position(s.Absolute),
			s.Left(x),
			s.Top(y),
			s.Width(panelW),
		)
		StyleGlassMenuPanel(panel, t, e.page).Style(s.Overflow(s.Clip))
		panel.Children(func() {
			var inp *ui.TextInputElement
			var list *ui.ListElement[langPickerChoice, string]
			ui.Row().Style(
				s.Height(30),
				s.Padding(0, 8),
				s.Margin(0, 0, 2, 0),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(GlassMenuRowRadius),
				s.Background(pal.text.Alpha(0.05)),
				s.BorderWidth(1),
				s.BorderColor(pal.text.Alpha(0.10)),
			).Children(func() {
				ui.Icon(iconSearch).Style(s.FontSize(13), s.TextColor(pal.muted), s.NoShrink(true))
				inp = uimenu.BoundTextInput(query).Placeholder(i18n.T("搜索语言…"))
				inp.Label(i18n.T("搜索语言"))
				inp.Style(
					s.Grow(1),
					s.MinWidth(0),
					s.FontSize(12.5),
					s.TextColor(pal.text),
					s.Background(s.Transparent),
					s.BorderWidth(0),
					s.Padding(0),
				).AutoFocus()
			})

			inp.OnChange(func() {
				kbIdx.Set(0)
				if list != nil {
					list.ScrollTo(0, s.Start)
				}
			})
			inp.OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEscape && k.Mods == 0:
					e.closeLangPicker()
					e.Focus()
					return true
				case k.Key == ui.KeyDown && k.Mods == 0:
					items := choices.Peek()
					if len(items) > 0 {
						cur := kbIdx.Peek()
						next := 0
						if cur >= 0 {
							next = (cur + 1) % len(items)
						}
						kbIdx.Set(next)
						if list != nil {
							list.Reveal(next, 0, GlassMenuRowHeight)
						}
					}
					return true
				case k.Key == ui.KeyUp && k.Mods == 0:
					items := choices.Peek()
					if len(items) > 0 {
						cur := kbIdx.Peek()
						next := len(items) - 1
						if cur > 0 {
							next = cur - 1
						}
						kbIdx.Set(next)
						if list != nil {
							list.Reveal(next, 0, GlassMenuRowHeight)
						}
					}
					return true
				}
				return false
			})
			inp.OnSubmit(func() {
				items := choices.Peek()
				if len(items) == 0 {
					return
				}
				idx := kbIdx.Peek()
				if idx < 0 || idx >= len(items) {
					idx = 0
				}
				e.applyCodeLanguage(langID, items[idx].name)
			})
			c.After(0, func() {
				if inp != nil && inp.Valid() {
					inp.Focus()
				}
			})

			ui.Box().Style(s.Height(1), s.Margin(1, 4), s.Background(pal.sep), s.NoShrink(true))

			ui.Show(func() bool { return len(choices.Get()) == 0 }, func() {
				ui.Text(i18n.T("未找到匹配的语言")).Style(
					s.FontSize(12.5),
					s.TextColor(pal.muted),
					s.Padding(16, 8),
					s.AlignSelf(s.Center),
				)
			})

			maxListH := min(float32(264), max(float32(80), maxH-54))
			listH := func() float32 {
				n := len(choices.Get())
				if n == 0 {
					return 0
				}
				return min(float32(n)*GlassMenuRowHeight, maxListH)
			}
			list = ui.List(choices.Get, func(ch langPickerChoice) string { return ch.key() }, func(ch langPickerChoice, r ui.ListRow) {
				choice := ch
				rowLabel := i18n.T("代码语言：") + choice.label
				display := choice.label
				if choice.custom {
					rowLabel = i18n.T("使用自定义语言：") + choice.name
					if sFmt := i18n.T("使用自定义语言：%s"); strings.Contains(sFmt, "%s") {
						rowLabel = strings.Replace(sFmt, "%s", choice.name, 1)
					}
					display = rowLabel
				}
				isKB := func() bool { return kbIdx.Get() == r.Index() }
				row := ui.ButtonBase().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(6),
					s.Width(s.Fill),
					s.Height(GlassMenuRowHeight),
					s.Padding(0, 10),
					s.Radius(GlassMenuRowRadius),
					s.Cursor(s.CursorPointer),
					s.TextColor(pal.text),
					s.Hover(s.Background(pal.highlight), s.TextColor(pal.onHighlight)),
					s.When(isKB, s.Background(pal.highlight), s.TextColor(pal.onHighlight)),
				).Label(rowLabel)
				row.Children(func() {
					ui.Text(display).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					if !choice.custom && strings.EqualFold(current, choice.name) {
						ui.Icon(iconCheck).Style(s.FontSize(13.5), s.NoShrink(true))
					}
				})
				row.OnClick(func() {
					e.applyCodeLanguage(langID, choice.name)
				})
			}).RowHeight(GlassMenuRowHeight).Overscan(4)
			list.Key("code-languages-scroll").Style(s.Height(listH), s.Width(s.Fill)).Hidden(func() bool { return len(choices.Get()) == 0 })
			list.OnPointerMove(func(_, _ float32) {
				if kbIdx.Peek() != -1 {
					kbIdx.Set(-1)
				}
			})
		})
		panel.OnPressOutside(func() {
			e.langClosedByOutside = langID
			c.After(0, func() {
				if e.langClosedByOutside == langID {
					e.langClosedByOutside = ""
				}
			})
			e.closeLangPicker()
		})
	})
}
