package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

const (
	tuiMaxHistoryEntries = 500
	tuiMaxVisibleSuggs   = 6
	tuiControlTimeout    = 2 * time.Second
)

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiReverse = "\x1b[7m"
	ansiCyan    = "\x1b[36m"
	ansiMagenta = "\x1b[35m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiRed     = "\x1b[31m"
)

// runTUI runs the interactive ArcMD TUI shell / REPL.
// When stdin and stdout are both terminals, it enters raw mode with an
// interactive line editor, live autocomplete dropdown, and persistent history.
// Otherwise it runs in clean line-by-line non-TTY REPL mode for scripting/pipes.
func runTUI(args []string, cfg app.Config, stdin io.Reader, stdout, stderr io.Writer) int {
	initialSpace, noColor, showHelp, err := parseTUIArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, "arcmd shell:", err)
		return 2
	}
	if showHelp {
		printTUIShellHelp(stdout)
		return 0
	}

	inFile, inIsFile := stdin.(*os.File)
	outFile, outIsFile := stdout.(*os.File)
	isTTY := inIsFile && outIsFile && tuiIsTerminal(inFile.Fd()) && tuiIsTerminal(outFile.Fd())

	useColor := isTTY && !noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"

	sess := newTUISession(cfg, newTUIControlSource(cfg), stdout, stderr, isTTY, useColor)
	sess.initContext(initialSpace)

	if !isTTY {
		return sess.runNonTTY(stdin)
	}
	return sess.runInteractive(inFile, outFile)
}

func parseTUIArgs(args []string) (space string, noColor bool, showHelp bool, err error) {
	if sp, rest := extractLeadingSpace(args); sp != "" {
		space = sp
		args = rest
	}
	for i := 0; i < len(args); i++ {
		a := strings.TrimSpace(args[i])
		if a == "" {
			continue
		}
		switch a {
		case "-h", "--help", "help":
			return "", false, true, nil
		case "--no-color", "-no-color", "no-color":
			noColor = true
			continue
		case "-space", "--space", "-vault", "--vault":
			if i+1 >= len(args) {
				return "", false, false, fmt.Errorf("missing value for %s", a)
			}
			i++
			space = strings.TrimSpace(args[i])
			continue
		}
		if _, v, ok := splitLeadingSpaceKV(a); ok {
			space = strings.TrimSpace(v)
			continue
		}
		return "", false, false, fmt.Errorf("unexpected argument %q", a)
	}
	return space, noColor, false, nil
}

func printTUIShellHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  arcmd shell [space=\"Name\"] [--no-color]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Interactive TUI / REPL shell for ArcMD with live autocomplete and history.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Built-in Shell Commands:")
	fmt.Fprintln(w, "  use <space>   Switch active Space context for this session")
	fmt.Fprintln(w, "  clear         Clear the terminal screen")
	fmt.Fprintln(w, "  help [cmd]    Show available commands or details for a command")
	fmt.Fprintln(w, "  exit | quit   Leave the interactive shell")
}

// ---------------------------------------------------------------------------
// Data Source & Session Context
// ---------------------------------------------------------------------------

type tuiStatusInfo struct {
	Version     string
	LiveWindow  bool
	ActiveSpace string
}

type tuiDataSource interface {
	Status(ctx context.Context) tuiStatusInfo
	Spaces(ctx context.Context) []string
	FilesAndFolders(ctx context.Context, space string) (files []string, folders []string)
	Templates(ctx context.Context, space string) []string
	Tags(ctx context.Context, space string) []string
	Plugins(ctx context.Context) []string
}

type tuiControlSource struct {
	cfg app.Config
}

func newTUIControlSource(cfg app.Config) *tuiControlSource {
	return &tuiControlSource{cfg: cfg}
}

func (s *tuiControlSource) call(ctx context.Context, action string, params any, dst any) (bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, tuiControlTimeout)
	defer cancel()
	res, live, err := app.ExecuteControl(callCtx, s.cfg, app.ControlRequest{
		Action: action,
		Params: mustJSON(params),
	})
	if err != nil {
		return live, err
	}
	if dst == nil {
		return live, nil
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return live, err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return live, err
	}
	return live, nil
}

func (s *tuiControlSource) Status(ctx context.Context) tuiStatusInfo {
	info := tuiStatusInfo{Version: app.Version}
	var resp struct {
		Version     string `json:"version"`
		LiveWindow  bool   `json:"liveWindow"`
		ActiveSpace *struct {
			Name string `json:"name"`
		} `json:"activeSpace"`
	}
	live, err := s.call(ctx, "status", nil, &resp)
	if err != nil {
		return info
	}
	if resp.Version != "" {
		info.Version = resp.Version
	}
	info.LiveWindow = live || resp.LiveWindow
	if resp.ActiveSpace != nil {
		info.ActiveSpace = resp.ActiveSpace.Name
	}
	return info
}

func (s *tuiControlSource) Spaces(ctx context.Context) []string {
	var resp struct {
		Spaces []struct {
			Name string `json:"name"`
		} `json:"spaces"`
	}
	if _, err := s.call(ctx, "space.list", nil, &resp); err != nil {
		return nil
	}
	out := make([]string, 0, len(resp.Spaces))
	for _, sp := range resp.Spaces {
		if sp.Name != "" {
			out = append(out, sp.Name)
		}
	}
	return out
}

func (s *tuiControlSource) FilesAndFolders(ctx context.Context, space string) ([]string, []string) {
	var params map[string]any
	if space != "" {
		params = map[string]any{"space": space}
	}
	var resp struct {
		Items []struct {
			Path string `json:"path"`
			Dir  bool   `json:"dir"`
		} `json:"items"`
	}
	if _, err := s.call(ctx, "doc.list", params, &resp); err != nil {
		return nil, nil
	}
	var files, folders []string
	for _, item := range resp.Items {
		if item.Path == "" {
			continue
		}
		if item.Dir {
			folders = append(folders, item.Path)
		} else {
			files = append(files, item.Path)
		}
	}
	return files, folders
}

func (s *tuiControlSource) Templates(ctx context.Context, space string) []string {
	var params map[string]any
	if space != "" {
		params = map[string]any{"space": space}
	}
	var resp struct {
		Templates []struct {
			Name string `json:"name"`
		} `json:"templates"`
	}
	if _, err := s.call(ctx, "template.list", params, &resp); err != nil {
		return nil
	}
	out := make([]string, 0, len(resp.Templates))
	for _, t := range resp.Templates {
		if t.Name != "" {
			out = append(out, t.Name)
		}
	}
	return out
}

func (s *tuiControlSource) Tags(ctx context.Context, space string) []string {
	var params map[string]any
	if space != "" {
		params = map[string]any{"space": space}
	}
	var resp struct {
		Tags []struct {
			Name string `json:"name"`
		} `json:"tags"`
	}
	if _, err := s.call(ctx, "tags.list", params, &resp); err != nil {
		return nil
	}
	out := make([]string, 0, len(resp.Tags))
	for _, t := range resp.Tags {
		if t.Name != "" {
			out = append(out, t.Name)
		}
	}
	return out
}

func (s *tuiControlSource) Plugins(ctx context.Context) []string {
	var resp struct {
		Plugins []struct {
			ID string `json:"id"`
		} `json:"plugins"`
	}
	if _, err := s.call(ctx, "plugin.list", nil, &resp); err != nil {
		return nil
	}
	out := make([]string, 0, len(resp.Plugins))
	for _, p := range resp.Plugins {
		if p.ID != "" {
			out = append(out, p.ID)
		}
	}
	return out
}

type tuiCache struct {
	src tuiDataSource

	spacesLoaded bool
	spaces       []string

	filesSpace  string
	filesLoaded bool
	files       []string
	folders     []string

	templatesSpace  string
	templatesLoaded bool
	templates       []string

	tagsSpace  string
	tagsLoaded bool
	tags       []string

	pluginsLoaded bool
	plugins       []string
}

func (c *tuiCache) Spaces() []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.spacesLoaded {
		c.spaces = c.src.Spaces(context.Background())
		c.spacesLoaded = true
	}
	return c.spaces
}

func (c *tuiCache) Files(space string) []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.filesLoaded || c.filesSpace != space {
		c.files, c.folders = c.src.FilesAndFolders(context.Background(), space)
		c.filesSpace = space
		c.filesLoaded = true
	}
	return c.files
}

func (c *tuiCache) Folders(space string) []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.filesLoaded || c.filesSpace != space {
		c.files, c.folders = c.src.FilesAndFolders(context.Background(), space)
		c.filesSpace = space
		c.filesLoaded = true
	}
	return c.folders
}

func (c *tuiCache) Templates(space string) []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.templatesLoaded || c.templatesSpace != space {
		c.templates = c.src.Templates(context.Background(), space)
		c.templatesSpace = space
		c.templatesLoaded = true
	}
	return c.templates
}

func (c *tuiCache) Tags(space string) []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.tagsLoaded || c.tagsSpace != space {
		c.tags = c.src.Tags(context.Background(), space)
		c.tagsSpace = space
		c.tagsLoaded = true
	}
	return c.tags
}

func (c *tuiCache) Plugins() []string {
	if c == nil || c.src == nil {
		return nil
	}
	if !c.pluginsLoaded {
		c.plugins = c.src.Plugins(context.Background())
		c.pluginsLoaded = true
	}
	return c.plugins
}

func (c *tuiCache) InvalidateSpaces() {
	if c == nil {
		return
	}
	c.spacesLoaded = false
	c.spaces = nil
}

func (c *tuiCache) InvalidateFiles() {
	if c == nil {
		return
	}
	c.filesLoaded = false
	c.files = nil
	c.folders = nil
	c.tagsLoaded = false
	c.tags = nil
}

func (c *tuiCache) InvalidateTemplates() {
	if c == nil {
		return
	}
	c.templatesLoaded = false
	c.templates = nil
}

func (c *tuiCache) InvalidatePlugins() {
	if c == nil {
		return
	}
	c.pluginsLoaded = false
	c.plugins = nil
}

func (c *tuiCache) InvalidateAll() {
	c.InvalidateSpaces()
	c.InvalidateFiles()
	c.InvalidateTemplates()
	c.InvalidatePlugins()
}

// ---------------------------------------------------------------------------
// Shell Tokenizer
// ---------------------------------------------------------------------------

type shellToken struct {
	Raw       string
	Value     string
	Start     int // rune index in input
	End       int // rune index in input (exclusive)
	Quoted    bool
	QuoteChar rune
	Closed    bool
}

// tokenizeShellSpans splits a shell command line into tokens while preserving
// exact rune spans for mid-line autocomplete replacement.
func tokenizeShellSpans(line string) []shellToken {
	runes := []rune(line)
	n := len(runes)
	var out []shellToken
	i := 0
	for i < n {
		for i < n && unicode.IsSpace(runes[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i
		var val strings.Builder
		var quote rune
		quoted := false
		closed := true
		for i < n {
			r := runes[i]
			if quote != 0 {
				if r == quote {
					quote = 0
					closed = true
					i++
					continue
				}
				if quote == '"' && r == '\\' && i+1 < n {
					next := runes[i+1]
					if next == '"' || next == '\\' {
						val.WriteRune(next)
						i += 2
						continue
					}
					// Keep other escapes such as \n and \t intact for cli_kv unescaping.
					val.WriteRune(r)
					val.WriteRune(next)
					i += 2
					continue
				}
				val.WriteRune(r)
				i++
				continue
			}
			if unicode.IsSpace(r) {
				break
			}
			if r == '\'' || r == '"' {
				quote = r
				quoted = true
				closed = false
				i++
				continue
			}
			if r == '\\' && i+1 < n {
				val.WriteRune(runes[i+1])
				i += 2
				continue
			}
			val.WriteRune(r)
			i++
		}
		end := i
		out = append(out, shellToken{
			Raw:       string(runes[start:end]),
			Value:     val.String(),
			Start:     start,
			End:       end,
			Quoted:    quoted,
			QuoteChar: quote,
			Closed:    closed,
		})
	}
	return out
}

// tokenizeShellLine parses a command line into arguments, respecting single
// quotes, double quotes, and backslash escapes. Returns an error on unclosed
// quotes.
func tokenizeShellLine(line string) ([]string, error) {
	spans := tokenizeShellSpans(line)
	args := make([]string, 0, len(spans))
	for _, tok := range spans {
		if !tok.Closed {
			return nil, fmt.Errorf("unterminated %c quote", tok.QuoteChar)
		}
		args = append(args, tok.Value)
	}
	return args, nil
}

func tuiQuoteIfNeeded(s string) string {
	if s == "" {
		return `""`
	}
	needs := false
	for _, r := range s {
		if unicode.IsSpace(r) || r == '"' || r == '\'' || r == '\\' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// ---------------------------------------------------------------------------
// Autocomplete Engine
// ---------------------------------------------------------------------------

type tuiSuggestion struct {
	Label       string // displayed primary text
	InsertText  string // exact text replacing [replaceStart:replaceEnd]
	Description string // 1-line hint shown next to label
	Kind        string // "cmd", "builtin", "param", "flag", "value"
}

type tuiBuiltinSpec struct {
	Name        string
	Aliases     []string
	Summary     string
	Description string
}

var tuiBuiltins = []tuiBuiltinSpec{
	{Name: "use", Summary: "Switch active Space context (use <space>)"},
	{Name: "clear", Aliases: []string{"cls"}, Summary: "Clear the terminal screen"},
	{Name: "help", Summary: "Show commands or detailed help (help <command>)"},
	{Name: "exit", Aliases: []string{"quit"}, Summary: "Exit the interactive shell"},
}

type tuiCompleter struct {
	commands []CommandSpec
	cache    *tuiCache
}

func newTUICompleter(commands []CommandSpec, cache *tuiCache) *tuiCompleter {
	return &tuiCompleter{
		commands: commands,
		cache:    cache,
	}
}

func (c *tuiCompleter) findCmd(name string) (*CommandSpec, bool) {
	low := strings.ToLower(strings.TrimSpace(name))
	for i := range c.commands {
		if strings.ToLower(c.commands[i].Name) == low {
			return &c.commands[i], true
		}
		for _, al := range c.commands[i].Aliases {
			if strings.ToLower(al) == low {
				return &c.commands[i], true
			}
		}
	}
	return nil, false
}

// Complete computes completion suggestions for line at rune index cursor.
// replaceStart and replaceEnd are rune indices into line to be replaced by a
// chosen suggestion's InsertText.
func (c *tuiCompleter) Complete(line string, cursor int, activeSpace string) (replaceStart, replaceEnd int, suggestions []tuiSuggestion) {
	runes := []rune(line)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}

	tokens := tokenizeShellSpans(line)
	activeIdx := -1
	for i, tok := range tokens {
		if cursor >= tok.Start && cursor <= tok.End {
			activeIdx = i
			break
		}
	}

	var curTok shellToken
	if activeIdx >= 0 {
		curTok = tokens[activeIdx]
		replaceStart = curTok.Start
		replaceEnd = curTok.End
	} else {
		replaceStart = cursor
		replaceEnd = cursor
		// Determine insertion slot relative to existing tokens.
		activeIdx = len(tokens)
		for i, tok := range tokens {
			if cursor < tok.Start {
				activeIdx = i
				break
			}
		}
	}

	// Check for a leading space=... or vault=... token.
	effectiveSpace := activeSpace
	cmdSlot := 0
	if len(tokens) > 0 && activeIdx != 0 {
		if _, val, ok := splitLeadingSpaceKV(tokens[0].Value); ok {
			if val != "" {
				effectiveSpace = val
			}
			cmdSlot = 1
		}
	}

	// Token 0 itself typing `space=<val>` or `vault=<val>`.
	if activeIdx == 0 {
		if k, v, ok := splitKeyValPrefix(curTok.Value); ok && (strings.EqualFold(k, "space") || strings.EqualFold(k, "vault")) {
			return replaceStart, replaceEnd, c.completeValues(k, v, "space", nil, effectiveSpace)
		}
	}

	// Command-name position.
	if activeIdx == cmdSlot {
		return replaceStart, replaceEnd, c.completeCommands(curTok.Value)
	}

	if cmdSlot >= len(tokens) {
		return replaceStart, replaceEnd, nil
	}
	cmdName := strings.ToLower(tokens[cmdSlot].Value)

	// Built-in `use <space>` or `space <name>` (when 1 arg).
	if cmdName == "use" {
		if activeIdx == cmdSlot+1 {
			return replaceStart, replaceEnd, c.completeBareValues(curTok.Value, c.cache.Spaces(), "Space")
		}
		return replaceStart, replaceEnd, nil
	}
	if cmdName == "help" {
		if activeIdx == cmdSlot+1 {
			return replaceStart, replaceEnd, c.completeCommandNamesBare(curTok.Value)
		}
		return replaceStart, replaceEnd, nil
	}

	spec, ok := c.findCmd(cmdName)
	if !ok {
		return replaceStart, replaceEnd, nil
	}

	// Collect already-used parameter keys and flags from other tokens.
	usedParams := make(map[string]bool)
	usedFlags := make(map[string]bool)
	for i, tok := range tokens {
		if i <= cmdSlot || i == activeIdx {
			continue
		}
		if k, v, hasEq := strings.Cut(tok.Value, "="); hasEq {
			kl := strings.ToLower(strings.TrimLeft(k, "-"))
			if kl == "space" || kl == "vault" {
				usedParams["space"] = true
				if v != "" {
					effectiveSpace = v
				}
				continue
			}
			if p := findParamSpec(spec, kl); p != nil {
				usedParams[strings.ToLower(p.Name)] = true
			} else {
				usedParams[kl] = true
			}
			continue
		}
		fl := strings.ToLower(strings.TrimLeft(tok.Value, "-"))
		if f := findFlagSpec(spec, fl); f != nil {
			usedFlags[strings.ToLower(f.Name)] = true
		} else if fl != "" {
			usedFlags[fl] = true
		}
	}

	// Value completion for `key=<partial>`.
	if rawKey, rawVal, hasEq := splitKeyValPrefix(curTok.Value); hasEq {
		kl := strings.ToLower(strings.TrimLeft(rawKey, "-"))
		if kl == "space" || kl == "vault" || kl == "to-space" {
			return replaceStart, replaceEnd, c.completeValues(rawKey, rawVal, "space", nil, effectiveSpace)
		}
		if p := findParamSpec(spec, kl); p != nil {
			completeKind := p.Complete
			values := p.Values
			if completeKind == "" && len(values) == 0 {
				completeKind, values = inferParamCompletion(kl, spec.Name)
			}
			return replaceStart, replaceEnd, c.completeValues(rawKey, rawVal, completeKind, values, effectiveSpace)
		}
		completeKind, values := inferParamCompletion(kl, spec.Name)
		if completeKind != "" || len(values) > 0 {
			return replaceStart, replaceEnd, c.completeValues(rawKey, rawVal, completeKind, values, effectiveSpace)
		}
		return replaceStart, replaceEnd, nil
	}

	// Parameter key & flag completion for `<partial>`.
	return replaceStart, replaceEnd, c.completeParamsAndFlags(spec, curTok.Value, usedParams, usedFlags)
}

func splitKeyValPrefix(tok string) (key, val string, ok bool) {
	k, v, hasEq := strings.Cut(tok, "=")
	if !hasEq || strings.TrimSpace(k) == "" {
		return "", "", false
	}
	return k, v, true
}

func findParamSpec(spec *CommandSpec, keyLower string) *ParamSpec {
	if spec == nil {
		return nil
	}
	for i := range spec.Params {
		p := &spec.Params[i]
		if strings.ToLower(p.Name) == keyLower {
			return p
		}
		for _, al := range p.Aliases {
			if strings.ToLower(al) == keyLower {
				return p
			}
		}
	}
	return nil
}

func findFlagSpec(spec *CommandSpec, flagLower string) *FlagSpec {
	if spec == nil {
		return nil
	}
	for i := range spec.Flags {
		f := &spec.Flags[i]
		if strings.ToLower(f.Name) == flagLower {
			return f
		}
		for _, al := range f.Aliases {
			if strings.ToLower(al) == flagLower {
				return f
			}
		}
	}
	return nil
}

func inferParamCompletion(keyLower, cmdName string) (kind string, values []string) {
	switch keyLower {
	case "space", "vault", "to-space":
		return "space", nil
	case "file", "path":
		return "file", nil
	case "dir":
		return "folder", nil
	case "template":
		return "template", nil
	case "tag":
		return "tag", nil
	case "format":
		return "", []string{"json", "pdf", "mdz", "md"}
	case "id":
		if strings.HasPrefix(cmdName, "plugin") {
			return "plugin", nil
		}
	}
	return "", nil
}

type scoredSuggestion struct {
	score int
	sugg  tuiSuggestion
}

func matchScore(candidate, query string) (int, bool) {
	if query == "" {
		return 100, true
	}
	cl := strings.ToLower(candidate)
	ql := strings.ToLower(query)
	if cl == ql {
		return 0, true
	}
	if strings.HasPrefix(cl, ql) {
		return 10, true
	}
	// Prefix after colon, e.g. typing "append" matches "daily:append".
	if idx := strings.IndexByte(cl, ':'); idx >= 0 && strings.HasPrefix(cl[idx+1:], ql) {
		return 20, true
	}
	if strings.Contains(cl, ql) {
		return 30, true
	}
	if isSubsequence(cl, ql) {
		return 50, true
	}
	return 0, false
}

func isSubsequence(text, pattern string) bool {
	if pattern == "" {
		return true
	}
	pr := []rune(pattern)
	pi := 0
	for _, r := range text {
		if r == pr[pi] {
			pi++
			if pi == len(pr) {
				return true
			}
		}
	}
	return false
}

func sortScored(items []scoredSuggestion) []tuiSuggestion {
	slices.SortStableFunc(items, func(a, b scoredSuggestion) int {
		if a.score != b.score {
			if a.score < b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.sugg.Label), strings.ToLower(b.sugg.Label))
	})
	out := make([]tuiSuggestion, len(items))
	for i, it := range items {
		out[i] = it.sugg
	}
	return out
}

func (c *tuiCompleter) completeCommands(query string) []tuiSuggestion {
	var scored []scoredSuggestion
	seen := make(map[string]bool)

	for _, b := range tuiBuiltins {
		seen[b.Name] = true
		score, ok := matchScore(b.Name, query)
		if !ok {
			for _, al := range b.Aliases {
				if s, ok2 := matchScore(al, query); ok2 {
					score = s + 5
					ok = true
					break
				}
			}
		}
		if !ok {
			continue
		}
		scored = append(scored, scoredSuggestion{
			score: score,
			sugg: tuiSuggestion{
				Label:       b.Name,
				InsertText:  b.Name + " ",
				Description: b.Summary,
				Kind:        "builtin",
			},
		})
	}

	for _, cmd := range c.commands {
		if seen[cmd.Name] {
			continue
		}
		seen[cmd.Name] = true
		score, ok := matchScore(cmd.Name, query)
		if !ok {
			for _, al := range cmd.Aliases {
				if s, ok2 := matchScore(al, query); ok2 {
					score = s + 5
					ok = true
					break
				}
			}
		}
		if !ok {
			continue
		}
		scored = append(scored, scoredSuggestion{
			score: score,
			sugg: tuiSuggestion{
				Label:       cmd.Name,
				InsertText:  cmd.Name + " ",
				Description: cmd.Summary,
				Kind:        "cmd",
			},
		})
	}

	return sortScored(scored)
}

func (c *tuiCompleter) completeCommandNamesBare(query string) []tuiSuggestion {
	suggs := c.completeCommands(query)
	for i := range suggs {
		suggs[i].InsertText = suggs[i].Label
	}
	return suggs
}

func (c *tuiCompleter) completeParamsAndFlags(spec *CommandSpec, query string, usedParams, usedFlags map[string]bool) []tuiSuggestion {
	q := strings.TrimLeft(query, "-")
	var scored []scoredSuggestion

	hasSpaceParam := false
	for _, p := range spec.Params {
		pl := strings.ToLower(p.Name)
		if pl == "space" {
			hasSpaceParam = true
		}
		if usedParams[pl] {
			continue
		}
		score, ok := matchScore(p.Name, q)
		if !ok {
			for _, al := range p.Aliases {
				if s, ok2 := matchScore(al, q); ok2 {
					score = s + 5
					ok = true
					break
				}
			}
		}
		if !ok {
			continue
		}
		desc := p.Description
		if p.ValueHint != "" {
			if desc != "" {
				desc = p.ValueHint + " — " + desc
			} else {
				desc = p.ValueHint
			}
		}
		scored = append(scored, scoredSuggestion{
			score: score,
			sugg: tuiSuggestion{
				Label:       p.Name + "=",
				InsertText:  p.Name + "=",
				Description: desc,
				Kind:        "param",
			},
		})
	}

	if !spec.NoSpaceHint && !hasSpaceParam && !usedParams["space"] {
		if score, ok := matchScore("space", q); ok {
			scored = append(scored, scoredSuggestion{
				score: score + 15,
				sugg: tuiSuggestion{
					Label:       "space=",
					InsertText:  "space=",
					Description: "<name> — target Space",
					Kind:        "param",
				},
			})
		}
	}

	hasJSONFlag := false
	for _, f := range spec.Flags {
		fl := strings.ToLower(f.Name)
		if fl == "json" {
			hasJSONFlag = true
		}
		if usedFlags[fl] {
			continue
		}
		score, ok := matchScore(f.Name, q)
		if !ok {
			for _, al := range f.Aliases {
				if s, ok2 := matchScore(al, q); ok2 {
					score = s + 5
					ok = true
					break
				}
			}
		}
		if !ok {
			continue
		}
		scored = append(scored, scoredSuggestion{
			score: score + 2,
			sugg: tuiSuggestion{
				Label:       f.Name,
				InsertText:  f.Name + " ",
				Description: f.Description,
				Kind:        "flag",
			},
		})
	}

	if !hasJSONFlag && !usedFlags["json"] && spec.Name != "shell" && spec.Name != "help" && spec.Name != "completion" {
		if score, ok := matchScore("json", q); ok {
			scored = append(scored, scoredSuggestion{
				score: score + 20,
				sugg: tuiSuggestion{
					Label:       "json",
					InsertText:  "json ",
					Description: "output structured JSON",
					Kind:        "flag",
				},
			})
		}
	}

	return sortScored(scored)
}

func (c *tuiCompleter) completeValues(rawKey, rawVal, kind string, fixed []string, space string) []tuiSuggestion {
	candidates := fixed
	desc := ""
	if len(candidates) == 0 {
		switch kind {
		case "space":
			candidates = c.cache.Spaces()
			desc = "Space"
		case "file":
			candidates = c.cache.Files(space)
			desc = "Document"
		case "folder":
			candidates = c.cache.Folders(space)
			desc = "Folder"
		case "template":
			candidates = c.cache.Templates(space)
			desc = "Template"
		case "tag":
			candidates = c.cache.Tags(space)
			desc = "Tag"
		case "plugin":
			candidates = c.cache.Plugins()
			desc = "Plugin"
		case "command":
			for _, cmd := range c.commands {
				candidates = append(candidates, cmd.Name)
			}
			desc = "Command"
		}
	}

	var scored []scoredSuggestion
	for _, cand := range candidates {
		score, ok := matchScore(cand, rawVal)
		if !ok {
			continue
		}
		scored = append(scored, scoredSuggestion{
			score: score,
			sugg: tuiSuggestion{
				Label:       cand,
				InsertText:  rawKey + "=" + tuiQuoteIfNeeded(cand) + " ",
				Description: desc,
				Kind:        "value",
			},
		})
	}
	return sortScored(scored)
}

func (c *tuiCompleter) completeBareValues(query string, candidates []string, desc string) []tuiSuggestion {
	var scored []scoredSuggestion
	for _, cand := range candidates {
		score, ok := matchScore(cand, query)
		if !ok {
			continue
		}
		scored = append(scored, scoredSuggestion{
			score: score,
			sugg: tuiSuggestion{
				Label:       cand,
				InsertText:  tuiQuoteIfNeeded(cand) + " ",
				Description: desc,
				Kind:        "value",
			},
		})
	}
	return sortScored(scored)
}

// ---------------------------------------------------------------------------
// Line Editor State Machine
// ---------------------------------------------------------------------------

type tuiKeyKind int

const (
	tuiKeyNone tuiKeyKind = iota
	tuiKeyRune
	tuiKeyEnter
	tuiKeyTab
	tuiKeyShiftTab
	tuiKeyBackspace
	tuiKeyDelete
	tuiKeyLeft
	tuiKeyRight
	tuiKeyUp
	tuiKeyDown
	tuiKeyHome
	tuiKeyEnd
	tuiKeyWordLeft
	tuiKeyWordRight
	tuiKeyCtrlC
	tuiKeyCtrlD
	tuiKeyCtrlK
	tuiKeyCtrlL
	tuiKeyCtrlU
	tuiKeyCtrlW
	tuiKeyEsc
	tuiKeyEOF
)

type tuiKey struct {
	Kind tuiKeyKind
	Rune rune
}

type tuiEditor struct {
	buf    []rune
	cursor int

	history    []string
	histIdx    int
	savedDraft string

	completer     *tuiCompleter
	activeSpace   string
	suggestions   []tuiSuggestion
	replaceStart  int
	replaceEnd    int
	suggIdx       int
	suggDismissed bool

	// Cycling state preserves the original candidate list across repeated Tabs.
	cycleActive bool
	cycleStart  int
	cycleEnd    int
	cycleSuggs  []tuiSuggestion
}

func newTUIEditor(completer *tuiCompleter, history []string, activeSpace string) *tuiEditor {
	e := &tuiEditor{
		history:     slices.Clone(history),
		histIdx:     len(history),
		completer:   completer,
		activeSpace: activeSpace,
		suggIdx:     -1,
	}
	return e
}

func (e *tuiEditor) Line() string {
	return string(e.buf)
}

func (e *tuiEditor) ResetLine() {
	e.buf = nil
	e.cursor = 0
	e.histIdx = len(e.history)
	e.savedDraft = ""
	e.exitCycle()
	e.suggDismissed = false
	e.suggestions = nil
	e.suggIdx = -1
}

func (e *tuiEditor) AddHistory(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	if len(e.history) > 0 && e.history[len(e.history)-1] == trimmed {
		e.histIdx = len(e.history)
		return
	}
	e.history = append(e.history, trimmed)
	if len(e.history) > tuiMaxHistoryEntries {
		e.history = e.history[len(e.history)-tuiMaxHistoryEntries:]
	}
	e.histIdx = len(e.history)
}

func (e *tuiEditor) exitCycle() {
	e.cycleActive = false
	e.cycleSuggs = nil
	e.suggIdx = -1
}

func (e *tuiEditor) RefreshSuggestions() {
	if e.completer == nil || e.suggDismissed {
		e.suggestions = nil
		e.suggIdx = -1
		return
	}
	if len(e.buf) == 0 {
		e.suggestions = nil
		e.suggIdx = -1
		return
	}
	rs, re, suggs := e.completer.Complete(string(e.buf), e.cursor, e.activeSpace)
	e.replaceStart = rs
	e.replaceEnd = re
	e.suggestions = suggs
	if e.suggIdx >= len(suggs) {
		e.suggIdx = -1
	}
}

func (e *tuiEditor) InsertRune(r rune) {
	e.exitCycle()
	e.suggDismissed = false
	e.buf = slices.Insert(e.buf, e.cursor, r)
	e.cursor++
	e.RefreshSuggestions()
}

func (e *tuiEditor) Backspace() {
	if e.cursor == 0 {
		return
	}
	e.exitCycle()
	e.suggDismissed = false
	e.buf = slices.Delete(e.buf, e.cursor-1, e.cursor)
	e.cursor--
	e.RefreshSuggestions()
}

func (e *tuiEditor) Delete() {
	if e.cursor >= len(e.buf) {
		return
	}
	e.exitCycle()
	e.suggDismissed = false
	e.buf = slices.Delete(e.buf, e.cursor, e.cursor+1)
	e.RefreshSuggestions()
}

func (e *tuiEditor) MoveLeft() {
	if e.cursor > 0 {
		e.exitCycle()
		e.cursor--
		e.RefreshSuggestions()
	}
}

func (e *tuiEditor) MoveRight() {
	if e.cursor < len(e.buf) {
		e.exitCycle()
		e.cursor++
		e.RefreshSuggestions()
	}
}

func (e *tuiEditor) MoveHome() {
	e.exitCycle()
	e.cursor = 0
	e.RefreshSuggestions()
}

func (e *tuiEditor) MoveEnd() {
	e.exitCycle()
	e.cursor = len(e.buf)
	e.RefreshSuggestions()
}

func (e *tuiEditor) MoveWordLeft() {
	if e.cursor == 0 {
		return
	}
	e.exitCycle()
	i := e.cursor
	for i > 0 && unicode.IsSpace(e.buf[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(e.buf[i-1]) {
		i--
	}
	e.cursor = i
	e.RefreshSuggestions()
}

func (e *tuiEditor) MoveWordRight() {
	if e.cursor >= len(e.buf) {
		return
	}
	e.exitCycle()
	i := e.cursor
	for i < len(e.buf) && !unicode.IsSpace(e.buf[i]) {
		i++
	}
	for i < len(e.buf) && unicode.IsSpace(e.buf[i]) {
		i++
	}
	e.cursor = i
	e.RefreshSuggestions()
}

func (e *tuiEditor) KillToEnd() {
	if e.cursor >= len(e.buf) {
		return
	}
	e.exitCycle()
	e.suggDismissed = false
	e.buf = e.buf[:e.cursor]
	e.RefreshSuggestions()
}

func (e *tuiEditor) KillLine() {
	if len(e.buf) == 0 {
		return
	}
	e.exitCycle()
	e.suggDismissed = false
	e.buf = nil
	e.cursor = 0
	e.RefreshSuggestions()
}

func (e *tuiEditor) DeleteWordBackward() {
	if e.cursor == 0 {
		return
	}
	e.exitCycle()
	e.suggDismissed = false
	i := e.cursor
	for i > 0 && unicode.IsSpace(e.buf[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(e.buf[i-1]) {
		i--
	}
	e.buf = slices.Delete(e.buf, i, e.cursor)
	e.cursor = i
	e.RefreshSuggestions()
}

func (e *tuiEditor) HistoryPrev() {
	if e.cycleActive && len(e.cycleSuggs) > 0 {
		e.TabComplete(true)
		return
	}
	if len(e.history) == 0 || e.histIdx == 0 {
		return
	}
	if e.histIdx == len(e.history) {
		e.savedDraft = string(e.buf)
	}
	e.histIdx--
	e.buf = []rune(e.history[e.histIdx])
	e.cursor = len(e.buf)
	e.exitCycle()
	e.suggDismissed = true // don't pop dropdown while browsing history
	e.suggestions = nil
}

func (e *tuiEditor) HistoryNext() {
	if e.cycleActive && len(e.cycleSuggs) > 0 {
		e.TabComplete(false)
		return
	}
	if e.histIdx >= len(e.history) {
		return
	}
	e.histIdx++
	if e.histIdx == len(e.history) {
		e.buf = []rune(e.savedDraft)
	} else {
		e.buf = []rune(e.history[e.histIdx])
	}
	e.cursor = len(e.buf)
	e.exitCycle()
	e.suggDismissed = true
	e.suggestions = nil
}

func (e *tuiEditor) DismissSuggestions() {
	e.exitCycle()
	e.suggDismissed = true
	e.suggestions = nil
}

func (e *tuiEditor) TabComplete(reverse bool) {
	if e.completer == nil {
		return
	}
	// If user pressed Tab on an empty line or after dismissing, compute fresh suggestions.
	if !e.cycleActive {
		e.suggDismissed = false
		rs, re, suggs := e.completer.Complete(string(e.buf), e.cursor, e.activeSpace)
		e.replaceStart = rs
		e.replaceEnd = re
		e.suggestions = suggs
		if len(suggs) == 0 {
			return
		}
		if len(suggs) == 1 {
			e.applyReplacement(rs, re, suggs[0].InsertText)
			e.exitCycle()
			e.RefreshSuggestions()
			return
		}
		// Extend to longest common prefix if strictly longer than current token.
		curSlice := string(e.buf[rs:re])
		lcp := longestCommonPrefix(suggs)
		if len(lcp) > len(curSlice) && strings.HasPrefix(strings.ToLower(lcp), strings.ToLower(curSlice)) {
			e.applyReplacement(rs, re, lcp)
			e.RefreshSuggestions()
			return
		}
		// Begin menu cycling across this suggestion snapshot.
		e.cycleActive = true
		e.cycleSuggs = slices.Clone(suggs)
		e.cycleStart = rs
		e.cycleEnd = re
		if reverse {
			e.suggIdx = len(e.cycleSuggs) - 1
		} else {
			e.suggIdx = 0
		}
		e.applyCycleSelection()
		return
	}

	if len(e.cycleSuggs) == 0 {
		e.exitCycle()
		return
	}
	if reverse {
		e.suggIdx--
		if e.suggIdx < 0 {
			e.suggIdx = len(e.cycleSuggs) - 1
		}
	} else {
		e.suggIdx = (e.suggIdx + 1) % len(e.cycleSuggs)
	}
	e.applyCycleSelection()
}

func (e *tuiEditor) applyCycleSelection() {
	ins := e.cycleSuggs[e.suggIdx].InsertText
	e.applyReplacement(e.cycleStart, e.cycleEnd, ins)
	e.cycleEnd = e.cycleStart + len([]rune(ins))
	e.suggestions = e.cycleSuggs
}

func (e *tuiEditor) applyReplacement(start, end int, text string) {
	if start < 0 {
		start = 0
	}
	if end > len(e.buf) {
		end = len(e.buf)
	}
	if start > end {
		start = end
	}
	ins := []rune(text)
	next := make([]rune, 0, len(e.buf)-(end-start)+len(ins))
	next = append(next, e.buf[:start]...)
	next = append(next, ins...)
	next = append(next, e.buf[end:]...)
	e.buf = next
	e.cursor = start + len(ins)
}

func longestCommonPrefix(suggs []tuiSuggestion) string {
	if len(suggs) == 0 {
		return ""
	}
	first := []rune(strings.TrimRight(suggs[0].InsertText, " "))
	prefixLen := len(first)
	for _, s := range suggs[1:] {
		cand := []rune(strings.TrimRight(s.InsertText, " "))
		if len(cand) < prefixLen {
			prefixLen = len(cand)
		}
		for i := 0; i < prefixLen; i++ {
			if unicode.ToLower(first[i]) != unicode.ToLower(cand[i]) {
				prefixLen = i
				break
			}
		}
		if prefixLen == 0 {
			return ""
		}
	}
	return string(first[:prefixLen])
}

// ---------------------------------------------------------------------------
// History Persistence
// ---------------------------------------------------------------------------

func tuiHistoryPath(cfg app.Config) string {
	if strings.TrimSpace(cfg.ConfigDir) == "" {
		return ""
	}
	return filepath.Join(cfg.ConfigDir, "cli_history")
}

func loadTUIHistory(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	if len(out) > tuiMaxHistoryEntries {
		out = out[len(out)-tuiMaxHistoryEntries:]
	}
	return out
}

func saveTUIHistory(path string, entries []string) error {
	if path == "" {
		return nil
	}
	if len(entries) > tuiMaxHistoryEntries {
		entries = entries[len(entries)-tuiMaxHistoryEntries:]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		e = strings.TrimSpace(strings.ReplaceAll(e, "\n", " "))
		if e == "" {
			continue
		}
		b.WriteString(e)
		b.WriteByte('\n')
	}
	return fsutil.WriteFileAtomic(path, []byte(b.String()), 0o600)
}

// ---------------------------------------------------------------------------
// Terminal Input & Rendering
// ---------------------------------------------------------------------------

func tuiReadKey(r io.Reader, fd uintptr, hasFD bool) (tuiKey, error) {
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return tuiKey{Kind: tuiKeyEOF}, nil
		}
		return tuiKey{}, err
	}
	c := b[0]
	switch c {
	case 0x01:
		return tuiKey{Kind: tuiKeyHome}, nil
	case 0x03:
		return tuiKey{Kind: tuiKeyCtrlC}, nil
	case 0x04:
		return tuiKey{Kind: tuiKeyCtrlD}, nil
	case 0x05:
		return tuiKey{Kind: tuiKeyEnd}, nil
	case 0x08, 0x7f:
		return tuiKey{Kind: tuiKeyBackspace}, nil
	case 0x09:
		return tuiKey{Kind: tuiKeyTab}, nil
	case 0x0a, 0x0d:
		return tuiKey{Kind: tuiKeyEnter}, nil
	case 0x0b:
		return tuiKey{Kind: tuiKeyCtrlK}, nil
	case 0x0c:
		return tuiKey{Kind: tuiKeyCtrlL}, nil
	case 0x15:
		return tuiKey{Kind: tuiKeyCtrlU}, nil
	case 0x17:
		return tuiKey{Kind: tuiKeyCtrlW}, nil
	case 0x1b:
		return tuiReadEscape(r, fd, hasFD)
	}

	if c < 0x20 {
		return tuiKey{Kind: tuiKeyNone}, nil
	}

	// Decode printable ASCII or multi-byte UTF-8 rune.
	if c < 0x80 {
		return tuiKey{Kind: tuiKeyRune, Rune: rune(c)}, nil
	}
	var utfBuf [4]byte
	utfBuf[0] = c
	need := 1
	switch {
	case c&0xe0 == 0xc0:
		need = 2
	case c&0xf0 == 0xe0:
		need = 3
	case c&0xf8 == 0xf0:
		need = 4
	default:
		return tuiKey{Kind: tuiKeyNone}, nil
	}
	if _, err := io.ReadFull(r, utfBuf[1:need]); err != nil {
		return tuiKey{Kind: tuiKeyNone}, nil
	}
	ru, _ := utf8.DecodeRune(utfBuf[:need])
	if ru == utf8.RuneError {
		return tuiKey{Kind: tuiKeyNone}, nil
	}
	return tuiKey{Kind: tuiKeyRune, Rune: ru}, nil
}

func tuiReadEscape(r io.Reader, fd uintptr, hasFD bool) (tuiKey, error) {
	if hasFD && !tuiInputReady(fd, 25) {
		return tuiKey{Kind: tuiKeyEsc}, nil
	}
	var next [1]byte
	if _, err := io.ReadFull(r, next[:]); err != nil {
		return tuiKey{Kind: tuiKeyEsc}, nil
	}
	switch next[0] {
	case '[':
		var seq [8]byte
		n := 0
		for n < len(seq) {
			var ch [1]byte
			if _, err := io.ReadFull(r, ch[:]); err != nil {
				break
			}
			seq[n] = ch[0]
			n++
			if (ch[0] >= 'A' && ch[0] <= 'Z') || (ch[0] >= 'a' && ch[0] <= 'z') || ch[0] == '~' {
				break
			}
		}
		s := string(seq[:n])
		switch s {
		case "A":
			return tuiKey{Kind: tuiKeyUp}, nil
		case "B":
			return tuiKey{Kind: tuiKeyDown}, nil
		case "C":
			return tuiKey{Kind: tuiKeyRight}, nil
		case "D":
			return tuiKey{Kind: tuiKeyLeft}, nil
		case "H", "1~", "7~":
			return tuiKey{Kind: tuiKeyHome}, nil
		case "F", "4~", "8~":
			return tuiKey{Kind: tuiKeyEnd}, nil
		case "3~":
			return tuiKey{Kind: tuiKeyDelete}, nil
		case "Z":
			return tuiKey{Kind: tuiKeyShiftTab}, nil
		case "1;5C", "5C", "1;3C":
			return tuiKey{Kind: tuiKeyWordRight}, nil
		case "1;5D", "5D", "1;3D":
			return tuiKey{Kind: tuiKeyWordLeft}, nil
		}
		return tuiKey{Kind: tuiKeyNone}, nil

	case 'O':
		var ch [1]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return tuiKey{Kind: tuiKeyEsc}, nil
		}
		switch ch[0] {
		case 'A':
			return tuiKey{Kind: tuiKeyUp}, nil
		case 'B':
			return tuiKey{Kind: tuiKeyDown}, nil
		case 'C':
			return tuiKey{Kind: tuiKeyRight}, nil
		case 'D':
			return tuiKey{Kind: tuiKeyLeft}, nil
		case 'H':
			return tuiKey{Kind: tuiKeyHome}, nil
		case 'F':
			return tuiKey{Kind: tuiKeyEnd}, nil
		}
		return tuiKey{Kind: tuiKeyNone}, nil

	case 'b', 'B':
		return tuiKey{Kind: tuiKeyWordLeft}, nil
	case 'f', 'F':
		return tuiKey{Kind: tuiKeyWordRight}, nil
	case 0x7f, 0x08:
		return tuiKey{Kind: tuiKeyCtrlW}, nil
	default:
		return tuiKey{Kind: tuiKeyEsc}, nil
	}
}

func tuiRuneWidth(r rune) int {
	if r < 0x20 || r == 0x7f {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if isEastAsianWide(r) {
		return 2
	}
	return 1
}

func isEastAsianWide(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2600 && r <= 0x27BF) ||
		(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFD)
}

func tuiDisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += tuiRuneWidth(r)
	}
	return w
}

func tuiRunesWidth(rs []rune) int {
	w := 0
	for _, r := range rs {
		w += tuiRuneWidth(r)
	}
	return w
}

func tuiTruncateWidth(s string, maxCols int) string {
	if maxCols <= 0 {
		return ""
	}
	if tuiDisplayWidth(s) <= maxCols {
		return s
	}
	if maxCols == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := tuiRuneWidth(r)
		if w+rw > maxCols-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

// ---------------------------------------------------------------------------
// Session & Execution Loop
// ---------------------------------------------------------------------------

type tuiSession struct {
	cfg         app.Config
	src         tuiDataSource
	cache       *tuiCache
	completer   *tuiCompleter
	stdout      io.Writer
	stderr      io.Writer
	isTTY       bool
	useColor    bool
	version     string
	liveWindow  bool
	activeSpace string
}

func newTUISession(cfg app.Config, src tuiDataSource, stdout, stderr io.Writer, isTTY, useColor bool) *tuiSession {
	cache := &tuiCache{src: src}
	return &tuiSession{
		cfg:       cfg,
		src:       src,
		cache:     cache,
		completer: newTUICompleter(allCommands(), cache),
		stdout:    stdout,
		stderr:    stderr,
		isTTY:     isTTY,
		useColor:  useColor,
		version:   app.Version,
	}
}

func (s *tuiSession) initContext(initialSpace string) {
	if s.src != nil {
		st := s.src.Status(context.Background())
		if st.Version != "" {
			s.version = st.Version
		}
		s.liveWindow = st.LiveWindow
		s.activeSpace = st.ActiveSpace
	}
	if strings.TrimSpace(initialSpace) != "" {
		s.activeSpace = s.resolveSpaceName(initialSpace)
	}
}

func (s *tuiSession) resolveSpaceName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	for _, sp := range s.cache.Spaces() {
		if strings.EqualFold(sp, name) {
			return sp
		}
	}
	return name
}

func (s *tuiSession) style(code, text string) string {
	if !s.useColor {
		return text
	}
	return code + text + ansiReset
}

func (s *tuiSession) printBanner() {
	modeLabel := "offline"
	modeStyle := ansiYellow
	modeDot := "○"
	if s.liveWindow {
		modeLabel = "live"
		modeStyle = ansiGreen
		modeDot = "●"
	}
	spacePart := ""
	if s.activeSpace != "" {
		spacePart = "  " + s.style(ansiDim, "space:") + " " + s.style(ansiMagenta, s.activeSpace)
	}
	fmt.Fprintf(s.stdout, "%s %s  %s%s\n",
		s.style(ansiBold+ansiCyan, "ArcMD"),
		s.style(ansiDim, "v"+s.version),
		s.style(modeStyle, modeDot+" "+modeLabel),
		spacePart,
	)
	fmt.Fprintln(s.stdout, s.style(ansiDim, "Type a command, Tab to autocomplete, 'help' for commands, 'use <space>' to switch context, Ctrl+D or 'exit' to quit"))
}

func (s *tuiSession) promptText() (styled string, plainWidth int) {
	if s.activeSpace != "" {
		plain := fmt.Sprintf("arcmd [%s] › ", s.activeSpace)
		styled = s.style(ansiBold+ansiCyan, "arcmd") + " " +
			s.style(ansiDim, "[") + s.style(ansiMagenta, s.activeSpace) + s.style(ansiDim, "]") + " " +
			s.style(ansiCyan, "›") + " "
		return styled, tuiDisplayWidth(plain)
	}
	plain := "arcmd › "
	styled = s.style(ansiBold+ansiCyan, "arcmd") + " " + s.style(ansiCyan, "›") + " "
	return styled, tuiDisplayWidth(plain)
}

func (s *tuiSession) runNonTTY(stdin io.Reader) int {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lastCode := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		exitNow, code := s.execLine(line)
		lastCode = code
		if exitNow {
			return code
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(s.stderr, "arcmd shell:", err)
		return 1
	}
	return lastCode
}

func (s *tuiSession) runInteractive(inFile, outFile *os.File) int {
	histPath := tuiHistoryPath(s.cfg)
	editor := newTUIEditor(s.completer, loadTUIHistory(histPath), s.activeSpace)

	s.printBanner()

	rawState, err := tuiMakeRaw(inFile.Fd(), outFile.Fd())
	if err != nil {
		return s.runNonTTY(inFile)
	}
	defer func() {
		_ = tuiRestoreTerm(rawState)
		_ = saveTUIHistory(histPath, editor.history)
	}()

	for {
		editor.activeSpace = s.activeSpace
		s.renderEditor(editor, outFile.Fd())

		key, readErr := tuiReadKey(inFile, inFile.Fd(), true)
		if readErr != nil {
			s.clearDropdownAndNewline()
			return 1
		}

		switch key.Kind {
		case tuiKeyEOF:
			s.clearDropdownAndNewline()
			return 0

		case tuiKeyCtrlD:
			if len(editor.buf) == 0 {
				s.clearDropdownAndNewline()
				return 0
			}
			editor.Delete()

		case tuiKeyCtrlC:
			s.clearDropdownAndNewline()
			fmt.Fprint(s.stdout, s.style(ansiDim, "^C")+"\r\n")
			editor.ResetLine()

		case tuiKeyCtrlL:
			fmt.Fprint(s.stdout, "\x1b[2J\x1b[H")

		case tuiKeyEnter:
			line := editor.Line()
			s.clearDropdownAndNewline()
			if strings.TrimSpace(line) != "" {
				editor.AddHistory(line)
				_ = saveTUIHistory(histPath, editor.history)
				// Restore cooked terminal mode while running the command so output
				// formatting and Ctrl+C work natively.
				_ = tuiRestoreTerm(rawState)
				exitNow, code := s.execLine(line)
				if exitNow {
					return code
				}
				if newRaw, rErr := tuiMakeRaw(inFile.Fd(), outFile.Fd()); rErr == nil {
					rawState = newRaw
				}
			}
			editor.ResetLine()

		case tuiKeyTab:
			editor.TabComplete(false)
		case tuiKeyShiftTab:
			editor.TabComplete(true)
		case tuiKeyEsc:
			editor.DismissSuggestions()
		case tuiKeyBackspace:
			editor.Backspace()
		case tuiKeyDelete:
			editor.Delete()
		case tuiKeyLeft:
			editor.MoveLeft()
		case tuiKeyRight:
			editor.MoveRight()
		case tuiKeyHome:
			editor.MoveHome()
		case tuiKeyEnd:
			editor.MoveEnd()
		case tuiKeyWordLeft:
			editor.MoveWordLeft()
		case tuiKeyWordRight:
			editor.MoveWordRight()
		case tuiKeyUp:
			editor.HistoryPrev()
		case tuiKeyDown:
			editor.HistoryNext()
		case tuiKeyCtrlK:
			editor.KillToEnd()
		case tuiKeyCtrlU:
			editor.KillLine()
		case tuiKeyCtrlW:
			editor.DeleteWordBackward()
		case tuiKeyRune:
			editor.InsertRune(key.Rune)
		}
	}
}

func (s *tuiSession) clearDropdownAndNewline() {
	// Erase everything from cursor to end of screen (removes live dropdown) and
	// advance to the next line cleanly.
	fmt.Fprint(s.stdout, "\x1b[J\r\n")
}

func (s *tuiSession) renderEditor(editor *tuiEditor, outFD uintptr) {
	cols, _ := tuiTermSize(outFD)
	if cols < 20 {
		cols = 80
	}

	promptStyled, promptCols := s.promptText()
	avail := max(8, cols-promptCols-1)

	// Horizontally window the input buffer when longer than terminal width so
	// cursor-up ANSI math never drifts due to line wrapping.
	visStart, visEnd, cursorOffsetCols := computeVisibleWindow(editor.buf, editor.cursor, avail)

	var frame strings.Builder
	frame.WriteString("\r\x1b[K\x1b[J")
	frame.WriteString(promptStyled)
	frame.WriteString(string(editor.buf[visStart:visEnd]))

	drawnDropdown := 0
	if !editor.suggDismissed && len(editor.suggestions) > 0 {
		total := len(editor.suggestions)
		show := min(total, tuiMaxVisibleSuggs)
		winStart := 0
		if editor.suggIdx >= show {
			winStart = editor.suggIdx - show + 1
		}
		if winStart+show > total {
			winStart = max(0, total-show)
		}

		// Compute aligned label column width within visible window.
		labelWidth := 0
		for i := winStart; i < winStart+show; i++ {
			if w := tuiDisplayWidth(editor.suggestions[i].Label); w > labelWidth {
				labelWidth = w
			}
		}
		if labelWidth > cols/2 {
			labelWidth = cols / 2
		}

		for i := winStart; i < winStart+show; i++ {
			sg := editor.suggestions[i]
			selected := i == editor.suggIdx
			frame.WriteString("\r\n\x1b[K")
			frame.WriteString(s.formatSuggestionRow(sg, selected, labelWidth, cols))
			drawnDropdown++
		}
	}

	if drawnDropdown > 0 {
		fmt.Fprintf(&frame, "\x1b[%dA", drawnDropdown)
	}
	targetCol := promptCols + cursorOffsetCols
	frame.WriteString("\r")
	if targetCol > 0 {
		fmt.Fprintf(&frame, "\x1b[%dC", targetCol)
	}

	_, _ = io.WriteString(s.stdout, frame.String())
}

func computeVisibleWindow(buf []rune, cursor, availCols int) (start, end, cursorCols int) {
	if len(buf) == 0 {
		return 0, 0, 0
	}
	// Find start so that buf[start:cursor] fits within availCols.
	start = 0
	curW := tuiRunesWidth(buf[:cursor])
	for start < cursor && curW > availCols {
		curW -= tuiRuneWidth(buf[start])
		start++
	}
	// Expand end from start while within availCols.
	end = start
	w := 0
	for end < len(buf) {
		rw := tuiRuneWidth(buf[end])
		if w+rw > availCols {
			break
		}
		w += rw
		end++
	}
	return start, end, tuiRunesWidth(buf[start:cursor])
}

func (s *tuiSession) formatSuggestionRow(sg tuiSuggestion, selected bool, labelWidth, cols int) string {
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	maxRow := max(10, cols-2)
	label := tuiTruncateWidth(sg.Label, labelWidth)
	pad := max(0, labelWidth-tuiDisplayWidth(label))
	descMax := maxRow - tuiDisplayWidth(prefix) - tuiDisplayWidth(label) - pad - 2
	desc := ""
	if descMax > 3 && sg.Description != "" {
		desc = tuiTruncateWidth(sg.Description, descMax)
	}

	if !s.useColor {
		if desc != "" {
			return prefix + label + strings.Repeat(" ", pad+2) + desc
		}
		return prefix + label
	}
	if selected {
		line := prefix + label
		if desc != "" {
			line += strings.Repeat(" ", pad+2) + desc
		}
		return ansiReverse + ansiBold + line + ansiReset
	}
	labelStyle := ansiCyan
	switch sg.Kind {
	case "builtin":
		labelStyle = ansiMagenta
	case "value":
		labelStyle = ansiGreen
	case "flag":
		labelStyle = ansiYellow
	}
	out := prefix + labelStyle + label + ansiReset
	if desc != "" {
		out += strings.Repeat(" ", pad+2) + ansiDim + desc + ansiReset
	}
	return out
}

// execLine parses and runs a single shell input line.
func (s *tuiSession) execLine(line string) (exitShell bool, exitCode int) {
	tokens, err := tokenizeShellLine(line)
	if err != nil {
		fmt.Fprintln(s.stderr, "arcmd shell:", err)
		return false, 2
	}
	if len(tokens) == 0 {
		return false, 0
	}

	cmd := strings.ToLower(tokens[0])

	// Built-in exit / quit
	switch cmd {
	case "exit", "quit", ":q":
		return true, 0
	case "clear", "cls":
		if s.isTTY {
			fmt.Fprint(s.stdout, "\x1b[2J\x1b[H")
		}
		return false, 0
	case "shell", "tui", "repl":
		fmt.Fprintln(s.stdout, "Already in ArcMD interactive shell.")
		return false, 0
	case "use":
		return false, s.execUse(tokens[1:])
	case "space":
		// Support `space <name>` as an ergonomic alias for `use <name>`,
		// while preserving `space list|create|switch|update|remove`.
		if len(tokens) == 2 && !isSpaceSubcommand(tokens[1]) {
			return false, s.execUse(tokens[1:])
		}
	}

	// Built-in `help`: delegate to dispatchCLI and append shell built-ins on bare `help`.
	if cmd == "help" {
		code, _ := dispatchCLI(tokens, s.cfg, strings.NewReader(""), s.stdout, s.stderr)
		if len(tokens) == 1 {
			fmt.Fprintln(s.stdout, "")
			fmt.Fprintln(s.stdout, "Shell Built-ins:")
			fmt.Fprintln(s.stdout, "  use <space>   Switch active Space context for this session")
			fmt.Fprintln(s.stdout, "  clear         Clear the terminal screen")
			fmt.Fprintln(s.stdout, "  exit | quit   Exit the interactive shell")
		}
		return false, code
	}

	execArgs := s.injectActiveSpace(tokens)
	code, handled := dispatchCLI(execArgs, s.cfg, strings.NewReader(""), s.stdout, s.stderr)
	if !handled {
		s.printUnknownCommand(tokens[0])
		return false, 2
	}

	if code == 0 {
		s.invalidateAfterCommand(tokens)
	}
	return false, code
}

func isSpaceSubcommand(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "list", "create", "switch", "update", "remove", "help", "-h", "--help":
		return true
	default:
		return false
	}
}

func (s *tuiSession) execUse(args []string) int {
	if len(args) == 0 {
		if s.activeSpace != "" {
			fmt.Fprintf(s.stdout, "Active space: %s\n", s.activeSpace)
		} else {
			fmt.Fprintln(s.stdout, "Active space: (default)")
		}
		if spaces := s.cache.Spaces(); len(spaces) > 0 {
			fmt.Fprintf(s.stdout, "Available spaces: %s\n", strings.Join(spaces, ", "))
		}
		return 0
	}
	target := strings.TrimSpace(strings.Join(args, " "))
	if target == "-" || target == "default" {
		s.activeSpace = ""
		if s.src != nil {
			st := s.src.Status(context.Background())
			s.activeSpace = st.ActiveSpace
		}
		s.cache.InvalidateFiles()
		s.cache.InvalidateTemplates()
		fmt.Fprintf(s.stdout, "Switched context to default space (%s)\n", s.activeSpace)
		return 0
	}

	s.cache.InvalidateSpaces()
	spaces := s.cache.Spaces()
	matched := ""
	for _, sp := range spaces {
		if strings.EqualFold(sp, target) {
			matched = sp
			break
		}
	}
	if len(spaces) > 0 && matched == "" {
		fmt.Fprintf(s.stderr, "arcmd shell: space %q not found (available: %s)\n", target, strings.Join(spaces, ", "))
		return 1
	}
	if matched != "" {
		target = matched
	}
	s.activeSpace = target
	s.cache.InvalidateFiles()
	s.cache.InvalidateTemplates()
	fmt.Fprintf(s.stdout, "Switched context to space %q\n", s.activeSpace)
	return 0
}

func (s *tuiSession) injectActiveSpace(tokens []string) []string {
	if s.activeSpace == "" || len(tokens) == 0 {
		return tokens
	}
	// Skip if user already specified a leading or inline space/vault parameter.
	for _, tok := range tokens {
		if _, _, ok := splitLeadingSpaceKV(tok); ok {
			return tokens
		}
		low := strings.ToLower(tok)
		if low == "-space" || low == "--space" || low == "-vault" || low == "--vault" {
			return tokens
		}
	}

	cmdName := strings.ToLower(tokens[0])
	// Global or non-space commands should not receive a leading space prefix.
	switch cmdName {
	case "version", "-v", "--version", "help", "-h", "--help", "status",
		"cli", "cli:status", "cli:install", "cli:uninstall",
		"completion", "mcp", "skill", "clipper", "format-guide", "formats",
		"native-host", "spaces", "space", "space:create", "space:switch",
		"space:update", "space:remove", "plugins", "plugin",
		"plugin:enable", "plugin:disable", "plugin:install", "plugin:update", "plugin:uninstall",
		"favorites", "active", "reload", "doc", "docs", "board", "whiteboard",
		"db", "database", "ask":
		return tokens
	}

	if spec, ok := findCommand(cmdName); ok && spec.NoSpaceHint {
		return tokens
	}

	out := make([]string, 0, len(tokens)+1)
	out = append(out, "space="+s.activeSpace)
	out = append(out, tokens...)
	return out
}

func (s *tuiSession) invalidateAfterCommand(tokens []string) {
	if len(tokens) == 0 {
		return
	}
	cmd := strings.ToLower(tokens[0])
	if _, _, ok := splitLeadingSpaceKV(tokens[0]); ok && len(tokens) > 1 {
		cmd = strings.ToLower(tokens[1])
	}

	switch {
	case cmd == "space:create" || cmd == "space:update" || cmd == "space:remove" || cmd == "space:switch" || cmd == "space":
		s.cache.InvalidateSpaces()
		if cmd == "space:switch" || (cmd == "space" && len(tokens) > 1 && strings.EqualFold(tokens[1], "switch")) {
			if s.src != nil {
				st := s.src.Status(context.Background())
				if st.ActiveSpace != "" {
					s.activeSpace = st.ActiveSpace
				}
			}
			s.cache.InvalidateFiles()
			s.cache.InvalidateTemplates()
		}
	case cmd == "create" || cmd == "delete" || cmd == "rename" || cmd == "move" ||
		cmd == "daily" || cmd == "daily:append" || cmd == "daily:prepend" ||
		cmd == "trash:restore" || cmd == "append" || cmd == "prepend" ||
		cmd == "property:set" || cmd == "property:remove" ||
		cmd == "doc" || cmd == "docs" || cmd == "board" || cmd == "db":
		s.cache.InvalidateFiles()
	case strings.HasPrefix(cmd, "plugin"):
		s.cache.InvalidatePlugins()
	case cmd == "reload":
		s.cache.InvalidateAll()
	}
}

func (s *tuiSession) printUnknownCommand(name string) {
	fmt.Fprintf(s.stderr, "Unknown command %q. Type 'help' for available commands.\n", name)
	suggs := s.completer.completeCommands(name)
	if len(suggs) > 0 {
		limit := min(3, len(suggs))
		names := make([]string, limit)
		for i := 0; i < limit; i++ {
			names[i] = suggs[i].Label
		}
		fmt.Fprintf(s.stderr, "Did you mean: %s\n", strings.Join(names, ", "))
	}
}
