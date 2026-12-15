package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/app"
)

type fakeTUIDataSource struct {
	status    tuiStatusInfo
	spaces    []string
	files     map[string][]string
	folders   map[string][]string
	templates map[string][]string
	tags      map[string][]string
	plugins   []string
}

func (f *fakeTUIDataSource) Status(context.Context) tuiStatusInfo {
	return f.status
}

func (f *fakeTUIDataSource) Spaces(context.Context) []string {
	return slices.Clone(f.spaces)
}

func (f *fakeTUIDataSource) FilesAndFolders(_ context.Context, space string) ([]string, []string) {
	return slices.Clone(f.files[space]), slices.Clone(f.folders[space])
}

func (f *fakeTUIDataSource) Templates(_ context.Context, space string) []string {
	return slices.Clone(f.templates[space])
}

func (f *fakeTUIDataSource) Tags(_ context.Context, space string) []string {
	return slices.Clone(f.tags[space])
}

func (f *fakeTUIDataSource) Plugins(context.Context) []string {
	return slices.Clone(f.plugins)
}

func sampleTUICommands() []CommandSpec {
	return []CommandSpec{
		{
			Name:    "daily:append",
			Summary: "Append content to today's daily note",
			Params: []ParamSpec{
				{Name: "content", ValueHint: "<text>", Description: "Markdown text to append"},
				{Name: "heading", ValueHint: "<heading>", Description: "Insert under heading"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open in desktop window"},
				{Name: "stdin", Description: "Read content from stdin"},
			},
		},
		{
			Name:    "daily:read",
			Summary: "Read today's daily note",
			Flags: []FlagSpec{
				{Name: "lines", Description: "Include line numbers"},
			},
		},
		{
			Name:    "tasks",
			Summary: "List Markdown checkbox tasks",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, Complete: "file", ValueHint: "<path>", Description: "Filter to a single document"},
				{Name: "status", ValueHint: "<char>", Description: "Filter by checkbox status"},
			},
			Flags: []FlagSpec{
				{Name: "daily", Description: "Only today's daily note"},
				{Name: "todo", Description: "Only incomplete tasks"},
				{Name: "done", Description: "Only completed tasks"},
				{Name: "total", Description: "Print count only"},
			},
		},
		{
			Name:    "create",
			Summary: "Create a new document",
			Params: []ParamSpec{
				{Name: "name", ValueHint: "<title>", Description: "Document title"},
				{Name: "path", Aliases: []string{"file"}, Complete: "file", ValueHint: "<path>", Description: "Explicit relative path"},
				{Name: "dir", Complete: "folder", ValueHint: "<dir>", Description: "Target folder"},
				{Name: "template", Complete: "template", ValueHint: "<name>", Description: "Template name"},
			},
			Flags: []FlagSpec{
				{Name: "overwrite", Description: "Overwrite existing file"},
				{Name: "open", Description: "Open in desktop window"},
			},
		},
		{
			Name:    "export",
			Summary: "Export a document to PDF, MDZip, or Markdown",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, Complete: "file", ValueHint: "<path>", Description: "Source document"},
				{Name: "format", Values: []string{"pdf", "mdz", "md", "json"}, ValueHint: "pdf|mdz|md", Description: "Export format"},
				{Name: "out", ValueHint: "<path>", Description: "Output file path"},
			},
		},
		{
			Name:        "spaces",
			Summary:     "List all Spaces",
			NoSpaceHint: true,
		},
	}
}

func TestTUITokenizeShellLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		want    []string
		wantErr bool
	}{
		{
			name: "simple tokens",
			line: "tasks todo total",
			want: []string{"tasks", "todo", "total"},
		},
		{
			name: "key=value with double quoted spaces and ampersand",
			line: `daily:append content="Buy milk & eggs" open`,
			want: []string{"daily:append", "content=Buy milk & eggs", "open"},
		},
		{
			name: "single quotes preserve double quotes and spaces",
			line: `create name='Meeting "Q4" Notes' dir=Meetings`,
			want: []string{"create", `name=Meeting "Q4" Notes`, "dir=Meetings"},
		},
		{
			name: "double quotes preserve newline escape for cli_kv and unescape quotes",
			line: `append file="Notes/架构.md" content="Line 1\n\"Quoted\" \\ end"`,
			want: []string{"append", "file=Notes/架构.md", `content=Line 1\n"Quoted" \ end`},
		},
		{
			name: "backslash space outside quotes",
			line: `read Meeting\ Notes.md`,
			want: []string{"read", "Meeting Notes.md"},
		},
		{
			name: "leading space prefix with quotes",
			line: `space="My Work" files`,
			want: []string{"space=My Work", "files"},
		},
		{
			name:    "unterminated double quote returns error",
			line:    `daily:append content="Buy milk`,
			wantErr: true,
		},
		{
			name:    "unterminated single quote returns error",
			line:    `use 'My Work`,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tokenizeShellLine(tc.line)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got tokens %v", tc.line, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.line, err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("tokenizeShellLine(%q) = %#v, want %#v", tc.line, got, tc.want)
			}
		})
	}
}

func TestTUITokenizeShellSpansUnicode(t *testing.T) {
	line := `read file="架构 设计.md"`
	spans := tokenizeShellSpans(line)
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans, got %d: %#v", len(spans), spans)
	}
	runes := []rune(line)
	if got := string(runes[spans[1].Start:spans[1].End]); got != `file="架构 设计.md"` {
		t.Fatalf("span[1] slice = %q, want %q", got, `file="架构 设计.md"`)
	}
	if spans[1].Value != "file=架构 设计.md" {
		t.Fatalf("span[1].Value = %q", spans[1].Value)
	}
}

func TestTUIAutocomplete(t *testing.T) {
	src := &fakeTUIDataSource{
		status: tuiStatusInfo{Version: "1.0.0", ActiveSpace: "Work"},
		spaces: []string{"Work", "My Personal", "Archive"},
		files: map[string][]string{
			"Work":        {"README.md", "Meetings/Q4 Review.md", "架构.md"},
			"My Personal": {"Journal.md", "Books.md"},
		},
		folders: map[string][]string{
			"Work": {"Meetings", "Specs"},
		},
		templates: map[string][]string{
			"Work": {"Daily Note", "Meeting"},
		},
		tags: map[string][]string{
			"Work": {"urgent", "design"},
		},
	}
	comp := newTUICompleter(sampleTUICommands(), &tuiCache{src: src})

	t.Run("first token completes commands and builtins", func(t *testing.T) {
		rs, re, suggs := comp.Complete("da", 2, "Work")
		if rs != 0 || re != 2 {
			t.Fatalf("span = [%d,%d], want [0,2]", rs, re)
		}
		labels := suggestionLabels(suggs)
		if !slices.Contains(labels, "daily:append") || !slices.Contains(labels, "daily:read") {
			t.Fatalf("expected daily:* commands, got %v", labels)
		}
		for _, sg := range suggs {
			if sg.Description == "" {
				t.Fatalf("expected description on suggestion %q", sg.Label)
			}
		}

		_, _, builtinSuggs := comp.Complete("us", 2, "Work")
		if !slices.Contains(suggestionLabels(builtinSuggs), "use") {
			t.Fatalf("expected builtin 'use', got %v", suggestionLabels(builtinSuggs))
		}
	})

	t.Run("after command completes params and flags skipping already entered", func(t *testing.T) {
		line := "tasks file=README.md todo "
		_, _, suggs := comp.Complete(line, len([]rune(line)), "Work")
		labels := suggestionLabels(suggs)
		if slices.Contains(labels, "file=") {
			t.Fatalf("file= should be skipped once entered, got %v", labels)
		}
		if slices.Contains(labels, "todo") {
			t.Fatalf("todo should be skipped once entered, got %v", labels)
		}
		if !slices.Contains(labels, "status=") || !slices.Contains(labels, "done") || !slices.Contains(labels, "daily") {
			t.Fatalf("expected remaining params/flags, got %v", labels)
		}
	})

	t.Run("dynamic space completion for use and space=", func(t *testing.T) {
		line := "use My"
		_, _, suggs := comp.Complete(line, len([]rune(line)), "Work")
		if len(suggs) != 1 || suggs[0].Label != "My Personal" || suggs[0].InsertText != `"My Personal" ` {
			t.Fatalf("unexpected use completion: %#v", suggs)
		}

		line2 := "space=My"
		_, _, suggs2 := comp.Complete(line2, len([]rune(line2)), "Work")
		if len(suggs2) != 1 || suggs2[0].InsertText != `space="My Personal" ` {
			t.Fatalf("unexpected leading space= completion: %#v", suggs2)
		}
	})

	t.Run("dynamic file completion respects active space and inline override", func(t *testing.T) {
		line := "tasks file=Meet"
		_, _, suggs := comp.Complete(line, len([]rune(line)), "Work")
		if len(suggs) != 1 || suggs[0].InsertText != `file="Meetings/Q4 Review.md" ` {
			t.Fatalf("unexpected file completion: %#v", suggs)
		}

		// Alias path= works too, and respects space="My Personal" on the same line.
		line2 := `tasks space="My Personal" path=Jour`
		_, _, suggs2 := comp.Complete(line2, len([]rune(line2)), "Work")
		if len(suggs2) != 1 || suggs2[0].InsertText != `path=Journal.md ` {
			t.Fatalf("unexpected path completion with space override: %#v", suggs2)
		}
	})

	t.Run("dynamic template and fixed format completion", func(t *testing.T) {
		line := "create template=Dai"
		_, _, suggs := comp.Complete(line, len([]rune(line)), "Work")
		if len(suggs) != 1 || suggs[0].InsertText != `template="Daily Note" ` {
			t.Fatalf("unexpected template completion: %#v", suggs)
		}

		line2 := "export format="
		_, _, suggs2 := comp.Complete(line2, len([]rune(line2)), "Work")
		labels := suggestionLabels(suggs2)
		for _, want := range []string{"json", "pdf", "mdz", "md"} {
			if !slices.Contains(labels, want) {
				t.Fatalf("expected format %q in %v", want, labels)
			}
		}
	})
}

func suggestionLabels(suggs []tuiSuggestion) []string {
	out := make([]string, len(suggs))
	for i, s := range suggs {
		out[i] = s.Label
	}
	return out
}

func TestTUILineEditor(t *testing.T) {
	src := &fakeTUIDataSource{
		spaces: []string{"Work", "Personal"},
		files:  map[string][]string{"Work": {"Alpha.md", "Beta.md"}},
	}
	comp := newTUICompleter(sampleTUICommands(), &tuiCache{src: src})
	ed := newTUIEditor(comp, []string{"spaces", "tasks todo"}, "Work")

	// Type and navigate cursor.
	for _, r := range "hello world" {
		ed.InsertRune(r)
	}
	if ed.Line() != "hello world" || ed.cursor != 11 {
		t.Fatalf("after typing: line=%q cursor=%d", ed.Line(), ed.cursor)
	}

	ed.MoveHome()
	if ed.cursor != 0 {
		t.Fatalf("after Home: cursor=%d", ed.cursor)
	}
	ed.MoveRight()
	ed.Delete() // removes 'e'
	if ed.Line() != "hllo world" {
		t.Fatalf("after Delete: line=%q", ed.Line())
	}
	ed.InsertRune('e')
	ed.MoveEnd()
	ed.DeleteWordBackward() // removes "world"
	if ed.Line() != "hello " {
		t.Fatalf("after Ctrl+W: line=%q", ed.Line())
	}

	for _, r := range "again here" {
		ed.InsertRune(r)
	}
	ed.MoveLeft()
	ed.MoveLeft()
	ed.MoveLeft()
	ed.MoveLeft()
	ed.KillToEnd() // removes "here"
	if ed.Line() != "hello again " {
		t.Fatalf("after Ctrl+K: line=%q", ed.Line())
	}

	ed.KillLine()
	if ed.Line() != "" || ed.cursor != 0 {
		t.Fatalf("after Ctrl+U: line=%q cursor=%d", ed.Line(), ed.cursor)
	}

	// History Up/Down preserves unsent draft.
	for _, r := range "draft" {
		ed.InsertRune(r)
	}
	ed.HistoryPrev()
	if ed.Line() != "tasks todo" {
		t.Fatalf("HistoryPrev #1 = %q, want %q", ed.Line(), "tasks todo")
	}
	ed.HistoryPrev()
	if ed.Line() != "spaces" {
		t.Fatalf("HistoryPrev #2 = %q, want %q", ed.Line(), "spaces")
	}
	ed.HistoryNext()
	if ed.Line() != "tasks todo" {
		t.Fatalf("HistoryNext #1 = %q, want %q", ed.Line(), "tasks todo")
	}
	ed.HistoryNext()
	if ed.Line() != "draft" {
		t.Fatalf("HistoryNext restore draft = %q, want %q", ed.Line(), "draft")
	}

	// Tab autocomplete: shared prefix then cycling & Esc dismiss.
	ed.ResetLine()
	for _, r := range "da" {
		ed.InsertRune(r)
	}
	ed.TabComplete(false) // extends common prefix to "daily:"
	if ed.Line() != "daily:" {
		t.Fatalf("after common-prefix Tab: line=%q, want %q", ed.Line(), "daily:")
	}
	ed.TabComplete(false) // cycles to first candidate ("daily:append ")
	if ed.Line() != "daily:append " {
		t.Fatalf("after cycle Tab #1: line=%q, want %q", ed.Line(), "daily:append ")
	}
	ed.TabComplete(false) // cycles to second candidate ("daily:read ")
	if ed.Line() != "daily:read " {
		t.Fatalf("after cycle Tab #2: line=%q, want %q", ed.Line(), "daily:read ")
	}
	ed.TabComplete(true) // Shift+Tab cycles back to "daily:append "
	if ed.Line() != "daily:append " {
		t.Fatalf("after Shift+Tab: line=%q, want %q", ed.Line(), "daily:append ")
	}
	ed.DismissSuggestions()
	if !ed.suggDismissed || len(ed.suggestions) != 0 {
		t.Fatalf("expected suggestions dismissed on Esc")
	}

	// Unique match Tab auto-accepts and immediately refreshes suggestions.
	ed.ResetLine()
	for _, r := range "tasks file=Al" {
		ed.InsertRune(r)
	}
	ed.TabComplete(false)
	if ed.Line() != "tasks file=Alpha.md " {
		t.Fatalf("unique match Tab = %q, want %q", ed.Line(), "tasks file=Alpha.md ")
	}
}

func TestTUIHistoryPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cli_history")

	ed := newTUIEditor(nil, nil, "")
	ed.AddHistory("spaces")
	ed.AddHistory("spaces") // consecutive duplicate ignored
	ed.AddHistory("  ")     // blank ignored
	ed.AddHistory("files")
	if err := saveTUIHistory(path, ed.history); err != nil {
		t.Fatalf("saveTUIHistory: %v", err)
	}

	loaded := loadTUIHistory(path)
	want := []string{"spaces", "files"}
	if !slices.Equal(loaded, want) {
		t.Fatalf("loadTUIHistory = %#v, want %#v", loaded, want)
	}

	// Verify bounded to tuiMaxHistoryEntries.
	many := make([]string, tuiMaxHistoryEntries+50)
	for i := range many {
		many[i] = "cmd"
	}
	many[len(many)-1] = "last-cmd"
	if err := saveTUIHistory(path, many); err != nil {
		t.Fatalf("saveTUIHistory bounded: %v", err)
	}
	loaded = loadTUIHistory(path)
	if len(loaded) != tuiMaxHistoryEntries || loaded[len(loaded)-1] != "last-cmd" {
		t.Fatalf("bounded history len=%d last=%q", len(loaded), loaded[len(loaded)-1])
	}
}

func TestTUIReadKeyAndDisplayWidth(t *testing.T) {
	input := "\x1b[A\x1b[B\x1b[C\x1b[D\x1b[3~\x1b[Z\x01\x05\x0b\x15\x17\x0c\x03\x04\t\r中"
	r := strings.NewReader(input)
	wantKinds := []tuiKeyKind{
		tuiKeyUp, tuiKeyDown, tuiKeyRight, tuiKeyLeft,
		tuiKeyDelete, tuiKeyShiftTab,
		tuiKeyHome, tuiKeyEnd, tuiKeyCtrlK, tuiKeyCtrlU, tuiKeyCtrlW,
		tuiKeyCtrlL, tuiKeyCtrlC, tuiKeyCtrlD, tuiKeyTab, tuiKeyEnter,
		tuiKeyRune,
	}
	for i, want := range wantKinds {
		got, err := tuiReadKey(r, 0, false)
		if err != nil {
			t.Fatalf("key[%d]: unexpected err: %v", i, err)
		}
		if got.Kind != want {
			t.Fatalf("key[%d]: got kind %v, want %v", i, got.Kind, want)
		}
		if want == tuiKeyRune && got.Rune != '中' {
			t.Fatalf("key[%d]: got rune %q, want '中'", i, got.Rune)
		}
	}

	// "arcmd " (6) + "[" (1) + "工作" (4) + "] › " (4) = 15
	if w := tuiDisplayWidth("arcmd [工作] › "); w != 15 {
		t.Fatalf("tuiDisplayWidth CJK = %d, want 15", w)
	}
}

func TestTUILiveRegistryAutocomplete(t *testing.T) {
	src := &fakeTUIDataSource{
		spaces:    []string{"Work", "Personal"},
		files:     map[string][]string{"Work": {"Roadmap.md", "架构.md"}},
		templates: map[string][]string{"Work": {"Weekly Review"}},
	}
	comp := newTUICompleter(allCommands(), &tuiCache{src: src})

	// Check real registered Obsidian-style commands appear with descriptions.
	for _, prefix := range []string{"daily:append", "tasks", "property:set", "history:diff", "export"} {
		_, _, suggs := comp.Complete(prefix, len([]rune(prefix)), "Work")
		if !slices.Contains(suggestionLabels(suggs), prefix) {
			t.Fatalf("real registry missing command %q in suggestions %v", prefix, suggestionLabels(suggs))
		}
	}

	// Check real `export format=` completes valid formats.
	_, _, fmtSuggs := comp.Complete("export format=", len([]rune("export format=")), "Work")
	fmtLabels := suggestionLabels(fmtSuggs)
	for _, want := range []string{"pdf", "mdz", "md"} {
		if !slices.Contains(fmtLabels, want) {
			t.Fatalf("export format= missing %q in %v", want, fmtLabels)
		}
	}

	// Check real `read file=` completes real files in active space.
	_, _, fileSuggs := comp.Complete("read file=Road", len([]rune("read file=Road")), "Work")
	if len(fileSuggs) != 1 || fileSuggs[0].InsertText != "file=Roadmap.md " {
		t.Fatalf("read file= completion = %#v", fileSuggs)
	}
}

func TestTUIBannerPromptAndSpaceInjection(t *testing.T) {
	var out, errBuf bytes.Buffer
	src := &fakeTUIDataSource{
		status: tuiStatusInfo{Version: "1.2.3", LiveWindow: true, ActiveSpace: "Work"},
		spaces: []string{"Work", "Personal"},
	}
	sess := &tuiSession{
		src:       src,
		cache:     &tuiCache{src: src},
		completer: newTUICompleter(sampleTUICommands(), &tuiCache{src: src}),
		stdout:    &out,
		stderr:    &errBuf,
		isTTY:     true,
		useColor:  false,
	}
	sess.initContext("")
	sess.printBanner()

	banner := out.String()
	if strings.Contains(banner, "\x1b[") {
		t.Fatalf("useColor=false banner must not contain ANSI escapes: %q", banner)
	}
	for _, want := range []string{"ArcMD", "v1.2.3", "live", "Work", "Tab to autocomplete"} {
		if !strings.Contains(banner, want) {
			t.Fatalf("banner missing %q:\n%s", want, banner)
		}
	}

	prompt, width := sess.promptText()
	if prompt != "arcmd [Work] › " || width != len([]rune("arcmd [Work] › ")) {
		t.Fatalf("prompt=%q width=%d", prompt, width)
	}

	// Space injection applies to space-scoped commands, skips global/explicit ones.
	got := sess.injectActiveSpace([]string{"tasks", "todo"})
	if !slices.Equal(got, []string{"space=Work", "tasks", "todo"}) {
		t.Fatalf("injectActiveSpace(tasks todo) = %#v", got)
	}
	gotExplicit := sess.injectActiveSpace([]string{"tasks", "space=Personal", "todo"})
	if !slices.Equal(gotExplicit, []string{"tasks", "space=Personal", "todo"}) {
		t.Fatalf("injectActiveSpace should not duplicate space=: %#v", gotExplicit)
	}
	gotGlobal := sess.injectActiveSpace([]string{"space:create", "name=Lab"})
	if !slices.Equal(gotGlobal, []string{"space:create", "name=Lab"}) {
		t.Fatalf("injectActiveSpace should skip space:create: %#v", gotGlobal)
	}
}

func TestTUINonTTYExecution(t *testing.T) {
	tmp := t.TempDir()
	cfg := app.Config{
		ConfigDir:    filepath.Join(tmp, "config"),
		DocumentsDir: filepath.Join(tmp, "spaces"),
	}
	if err := os.MkdirAll(cfg.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.DocumentsDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Test shell --help flag first.
	var helpOut, helpErr bytes.Buffer
	if code := runTUI([]string{"--help"}, cfg, strings.NewReader(""), &helpOut, &helpErr); code != 0 {
		t.Fatalf("runTUI --help exit=%d stderr=%s", code, helpErr.String())
	}
	if !strings.Contains(helpOut.String(), "use <space>") {
		t.Fatalf("expected shell help text, got: %s", helpOut.String())
	}

	// Run a real multi-command non-TTY piped session against isolated temp dirs.
	script := strings.Join([]string{
		"# comment line is ignored",
		"help",
		"spaces",
		`space:create name="Lab"`,
		`use Lab`,
		`create name="Note One" content="Hello from TUI"`,
		`files`,
		`read file="Note One.md"`,
		"exit",
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := runTUI(nil, cfg, strings.NewReader(script), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("non-TTY runTUI exit=%d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("non-TTY output must not contain ANSI escape codes, got:\n%q", out)
	}
	for _, want := range []string{
		"Shell Built-ins:",
		"Lab",
		`Switched context to space "Lab"`,
		"Note One.md",
		"Hello from TUI",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output, got:\n%s\nstderr:\n%s", want, out, stderr.String())
		}
	}
}
