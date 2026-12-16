package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Ciao1019/ArcMD/internal/cliinstall"
)

// normalizeMap converts any control-layer response (typed struct in headless
// mode or map[string]any over IPC) into a plain map[string]any so formatters
// behave identically in live and offline modes.
func normalizeMap(v any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	if m, ok := v.(map[string]any); ok {
		// Round-trip if nested values might be typed Go structs (e.g. []spaceSummary).
		raw, err := json.Marshal(m)
		if err != nil {
			return m
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			return m
		}
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func intVal(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	default:
		return 0
	}
}

func boolVal(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func mapVal(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	sub, _ := m[key].(map[string]any)
	return sub
}

func sliceVal(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	sl, _ := m[key].([]any)
	return sl
}

func strSliceVal(m map[string]any, key string) []string {
	sl := sliceVal(m, key)
	if len(sl) == 0 {
		return nil
	}
	out := make([]string, 0, len(sl))
	for _, it := range sl {
		out = append(out, fmt.Sprint(it))
	}
	return out
}

func formatAnyValue(v any) string {
	if v == nil {
		return ""
	}
	switch tv := v.(type) {
	case string:
		return tv
	case bool:
		if tv {
			return "true"
		}
		return "false"
	case float64:
		if tv == float64(int64(tv)) {
			return fmt.Sprintf("%d", int64(tv))
		}
		return fmt.Sprintf("%g", tv)
	case []any:
		parts := make([]string, 0, len(tv))
		for _, item := range tv {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, ", ")
	default:
		return fmt.Sprint(tv)
	}
}

func formatByteSize(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func writeTable(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if len(headers) > 0 {
		fmt.Fprintln(tw, strings.Join(headers, "\t"))
	}
	for _, row := range rows {
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	_ = tw.Flush()
}

func formatHelpOverview(w io.Writer) {
	fmt.Fprintln(w, "ArcMD CLI — Native rich-document workspace & knowledge base")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  arcmd [space=\"Name\"] <command> [key=value ...]    Run a CLI command (live IPC or offline)")
	fmt.Fprintln(w, "  arcmd open <file.md> [mode=rich|source|split]     Open a document in the desktop window in a view mode")
	fmt.Fprintln(w, "  arcmd shell                                       Launch interactive TUI shell (aliases: tui, -i)")
	fmt.Fprintln(w, "  arcmd schema [command]                            Print JSON schema for AI agents & tooling")
	fmt.Fprintln(w)

	cmds := allCommands()
	byCat := make(map[string][]CommandSpec)
	for _, cmd := range cmds {
		byCat[cmd.Category] = append(byCat[cmd.Category], cmd)
	}
	for _, cat := range commandCategories() {
		list := byCat[cat]
		if len(list) == 0 {
			continue
		}
		fmt.Fprintf(w, "%s:\n", cat)
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		for _, cmd := range list {
			fmt.Fprintf(tw, "  %s\t%s\n", cmd.Name, cmd.Summary)
		}
		_ = tw.Flush()
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "Tips:")
	fmt.Fprintln(w, "  • Pass `json` or `format=json` (or `--json`) to any command for structured JSON output.")
	fmt.Fprintln(w, "  • Pass `--dry-run` (or `dry-run`) to preview mutating commands without modifying files.")
	fmt.Fprintln(w, "  • Use `space=\"Name\"` before or after a command to target a specific Space.")
	fmt.Fprintln(w, "  • Run `arcmd help <command>` or `arcmd schema <command>` for detailed parameters.")
	fmt.Fprintln(w, "  • Launch flags (`--mode=rich|source|split`, `--source`, `--split`) belong to the ArcMD desktop app")
	fmt.Fprintln(w, "    executable (e.g. `ArcMD --mode=source a.md`); the `arcmd` CLI uses `arcmd open` instead.")
}

func formatCommandHelp(w io.Writer, spec *CommandSpec) {
	fmt.Fprintf(w, "arcmd %s — %s\n", spec.Name, spec.Summary)
	if len(spec.Aliases) > 0 {
		fmt.Fprintf(w, "Aliases: %s\n", strings.Join(spec.Aliases, ", "))
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Usage:\n  arcmd %s\n", spec.Usage)
	if len(spec.Params) > 0 {
		fmt.Fprintln(w, "\nParameters (key=value):")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		for _, p := range spec.Params {
			label := p.Name
			if p.ValueHint != "" {
				label += "=" + p.ValueHint
			} else {
				label += "=<value>"
			}
			desc := p.Description
			if p.Required {
				desc += " (required)"
			}
			if len(p.Aliases) > 0 {
				desc += fmt.Sprintf(" [aliases: %s]", strings.Join(p.Aliases, ", "))
			}
			fmt.Fprintf(tw, "  %s\t%s\n", label, desc)
		}
		_ = tw.Flush()
	}
	if len(spec.Flags) > 0 {
		fmt.Fprintln(w, "\nFlags (bare or --flag):")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		for _, f := range spec.Flags {
			desc := f.Description
			if len(f.Aliases) > 0 {
				desc += fmt.Sprintf(" [aliases: %s]", strings.Join(f.Aliases, ", "))
			}
			fmt.Fprintf(tw, "  %s\t%s\n", f.Name, desc)
		}
		_ = tw.Flush()
	}
	if len(spec.Examples) > 0 {
		fmt.Fprintln(w, "\nExamples:")
		for _, ex := range spec.Examples {
			fmt.Fprintf(w, "  %s\n", ex)
		}
	}
}

func formatStatusOutput(w io.Writer, res any, live bool) {
	m := normalizeMap(res)
	mode := "offline (headless)"
	if live || boolVal(m, "liveWindow") {
		mode = "live (desktop window synced)"
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "Version:\t%s\n", strVal(m, "version"))
	fmt.Fprintf(tw, "Mode:\t%s\n", mode)
	if sp := mapVal(m, "activeSpace"); sp != nil {
		label := strVal(sp, "name")
		if icon := strVal(sp, "icon"); icon != "" {
			label = icon + " " + label
		}
		fmt.Fprintf(tw, "Active Space:\t%s (%d docs)\n", label, intVal(sp, "docCount"))
	} else {
		fmt.Fprintf(tw, "Active Space:\t(none)\n")
	}
	if doc := mapVal(m, "openDocument"); doc != nil {
		dirty := ""
		if boolVal(doc, "dirty") {
			dirty = " [unsaved]"
		}
		fmt.Fprintf(tw, "Open Document:\t%s (%s)%s\n", strVal(doc, "path"), strVal(doc, "space"), dirty)
	} else {
		fmt.Fprintf(tw, "Open Document:\t(none)\n")
	}
	fmt.Fprintf(tw, "Spaces:\t%d\n", intVal(m, "spaceCount"))
	if cfgDir := strVal(m, "configDir"); cfgDir != "" {
		fmt.Fprintf(tw, "Config Dir:\t%s\n", cfgDir)
	}
	_ = tw.Flush()
}

func formatVersionOutput(w io.Writer, res any, live bool) {
	m := normalizeMap(res)
	ver := strVal(m, "version")
	osName := strVal(m, "os")
	arch := strVal(m, "arch")
	goVer := strVal(m, "goVersion")
	commit := strVal(m, "commit")
	header := fmt.Sprintf("ArcMD %s", ver)
	if osName != "" && arch != "" {
		header += fmt.Sprintf(" (%s/%s", osName, arch)
		if goVer != "" {
			header += ", " + goVer
		}
		header += ")"
	}
	fmt.Fprintln(w, header)
	if commit != "" {
		fmt.Fprintf(w, "commit: %s\n", commit)
	}
	mode := "offline"
	if live || boolVal(m, "liveWindow") {
		mode = "live"
	}
	fmt.Fprintf(w, "mode:   %s\n", mode)
	if cfgDir := strVal(m, "configDir"); cfgDir != "" {
		fmt.Fprintf(w, "config: %s\n", cfgDir)
	}
}

func formatCLIInstallOutput(w io.Writer, info cliinstall.StatusInfo) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	state := "not installed"
	if info.Installed {
		if info.InPATH {
			state = "installed (in PATH)"
		} else {
			state = "installed (not yet in current PATH)"
		}
	}
	fmt.Fprintf(tw, "Status:\t%s\n", state)
	if info.LinkPath != "" {
		fmt.Fprintf(tw, "Link:\t%s\n", info.LinkPath)
	}
	if info.TargetPath != "" {
		fmt.Fprintf(tw, "Target:\t%s\n", info.TargetPath)
	}
	if len(info.ShellProfiles) > 0 {
		fmt.Fprintf(tw, "Profiles:\t%s\n", strings.Join(info.ShellProfiles, ", "))
	}
	if info.Message != "" {
		fmt.Fprintf(tw, "Detail:\t%s\n", info.Message)
	}
	_ = tw.Flush()
	if info.NeedsRestart {
		fmt.Fprintln(w, "Note: Restart your terminal or source your shell profile to pick up the updated PATH.")
	}
}

func formatSpacesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "spaces")
	if totalOnly {
		fmt.Fprintln(w, len(items))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no spaces)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		sp, _ := raw.(map[string]any)
		if sp == nil {
			continue
		}
		mark := " "
		if boolVal(sp, "active") {
			mark = "*"
		}
		name := strVal(sp, "name")
		if icon := strVal(sp, "icon"); icon != "" {
			name = icon + " " + name
		}
		appearance := ""
		if th := mapVal(sp, "theme"); th != nil {
			appearance = strVal(th, "appearance")
		}
		if appearance == "" {
			appearance = "auto"
		}
		rows = append(rows, []string{
			mark,
			name,
			fmt.Sprintf("%d", intVal(sp, "docCount")),
			appearance,
			strVal(sp, "root"),
		})
	}
	writeTable(w, []string{"", "SPACE", "DOCS", "THEME", "ROOT"}, rows)
}

func formatFilesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "items")
	var files []map[string]any
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it == nil || boolVal(it, "dir") {
			continue
		}
		files = append(files, it)
	}
	if totalOnly {
		fmt.Fprintln(w, len(files))
		return
	}
	if len(files) == 0 {
		fmt.Fprintln(w, "(no files)")
		return
	}
	rows := make([][]string, 0, len(files))
	for _, it := range files {
		var badges []string
		if boolVal(it, "favorite") {
			badges = append(badges, "fav")
		}
		if boolVal(it, "pinned") {
			badges = append(badges, "pin")
		}
		if boolVal(it, "open") {
			if boolVal(it, "dirty") {
				badges = append(badges, "open*")
			} else {
				badges = append(badges, "open")
			}
		}
		rows = append(rows, []string{
			strVal(it, "path"),
			strVal(it, "kind"),
			strings.Join(badges, ","),
		})
	}
	writeTable(w, []string{"PATH", "KIND", "FLAGS"}, rows)
}

func formatFoldersOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	folders := sliceVal(m, "folders")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(folders) == 0 {
		fmt.Fprintln(w, "(no folders)")
		return
	}
	rows := make([][]string, 0, len(folders))
	for _, raw := range folders {
		f, _ := raw.(map[string]any)
		if f == nil {
			continue
		}
		rows = append(rows, []string{
			strVal(f, "path"),
			fmt.Sprintf("%d", intVal(f, "docCount")),
		})
	}
	writeTable(w, []string{"FOLDER", "DOCS"}, rows)
}

func formatActiveOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	if !boolVal(m, "hasActive") {
		fmt.Fprintf(w, "No active document (Space: %s)\n", strVal(m, "space"))
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "Space:\t%s\n", strVal(m, "space"))
	fmt.Fprintf(tw, "Path:\t%s\n", strVal(m, "path"))
	if title := strVal(m, "title"); title != "" {
		fmt.Fprintf(tw, "Title:\t%s\n", title)
	}
	if kind := strVal(m, "kind"); kind != "" {
		fmt.Fprintf(tw, "Kind:\t%s\n", kind)
	}
	if wc := intVal(m, "wordCount"); wc > 0 {
		fmt.Fprintf(tw, "Words:\t%d\n", wc)
	}
	if boolVal(m, "dirty") {
		fmt.Fprintf(tw, "State:\tunsaved changes\n")
	} else if boolVal(m, "fromLastOpen") {
		fmt.Fprintf(tw, "State:\tlast open (offline)\n")
	}
	_ = tw.Flush()
}

func formatReadOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	printedBody := false
	if c, ok := m["content"].(string); ok {
		fmt.Fprint(w, c)
		if c != "" && !strings.HasSuffix(c, "\n") {
			fmt.Fprintln(w)
		}
		printedBody = true
	} else if s, ok := m["snapshot"].(string); ok && s != "" {
		fmt.Fprint(w, s)
		if !strings.HasSuffix(s, "\n") {
			fmt.Fprintln(w)
		}
		printedBody = true
	} else if s, ok := m["summary"].(string); ok && s != "" {
		fmt.Fprintln(w, s)
		printedBody = true
	}
	if ol := strVal(m, "outline"); ol != "" {
		if printedBody {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "--- Outline ---")
		fmt.Fprintln(w, strings.TrimSpace(ol))
		printedBody = true
	}
	if lk := strVal(m, "links"); lk != "" {
		if printedBody {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "--- Links ---")
		fmt.Fprintln(w, strings.TrimSpace(lk))
		printedBody = true
	}
	if !printedBody {
		writeJSON(w, res)
	}
}

func formatOutlineOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	headings := sliceVal(m, "headings")
	if len(headings) == 0 {
		fmt.Fprintln(w, "(no headings)")
		return
	}
	for _, raw := range headings {
		h, _ := raw.(map[string]any)
		if h == nil {
			continue
		}
		lvl := max(1, intVal(h, "level"))
		indent := strings.Repeat("  ", lvl-1)
		hashes := strings.Repeat("#", lvl)
		line := intVal(h, "line")
		if line > 0 {
			fmt.Fprintf(w, "%s%s %s  (L%d)\n", indent, hashes, strVal(h, "text"), line)
		} else {
			fmt.Fprintf(w, "%s%s %s\n", indent, hashes, strVal(h, "text"))
		}
	}
}

func formatTasksOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	tasks := sliceVal(m, "tasks")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(tasks) == 0 {
		fmt.Fprintln(w, "(no tasks)")
		return
	}
	rows := make([][]string, 0, len(tasks))
	for _, raw := range tasks {
		t, _ := raw.(map[string]any)
		if t == nil {
			continue
		}
		st := strVal(t, "status")
		if st == "" {
			if boolVal(t, "done") {
				st = "x"
			} else {
				st = " "
			}
		}
		loc := fmt.Sprintf("%s:%d", strVal(t, "path"), intVal(t, "line"))
		text := strVal(t, "text")
		if heading := strVal(t, "heading"); heading != "" {
			text += "  [" + heading + "]"
		}
		rows = append(rows, []string{
			fmt.Sprintf("[%s]", st),
			loc,
			text,
		})
	}
	writeTable(w, nil, rows)
}

func formatTagsOutput(w io.Writer, res any, withCounts, totalOnly bool) {
	m := normalizeMap(res)
	tags := sliceVal(m, "tags")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(tags) == 0 {
		fmt.Fprintln(w, "(no tags)")
		return
	}
	if !withCounts {
		for _, raw := range tags {
			t, _ := raw.(map[string]any)
			if t == nil {
				continue
			}
			fmt.Fprintln(w, ensureHashPrefix(strVal(t, "name")))
		}
		return
	}
	rows := make([][]string, 0, len(tags))
	for _, raw := range tags {
		t, _ := raw.(map[string]any)
		if t == nil {
			continue
		}
		rows = append(rows, []string{
			ensureHashPrefix(strVal(t, "name")),
			fmt.Sprintf("%d", intVal(t, "count")),
		})
	}
	writeTable(w, []string{"TAG", "COUNT"}, rows)
}

func formatTagFilesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	tags := sliceVal(m, "tags")
	var files []string
	for _, raw := range tags {
		t, _ := raw.(map[string]any)
		if t == nil {
			continue
		}
		files = append(files, strSliceVal(t, "files")...)
	}
	if totalOnly {
		fmt.Fprintln(w, len(files))
		return
	}
	if len(files) == 0 {
		fmt.Fprintln(w, "(no matching files)")
		return
	}
	for _, f := range files {
		fmt.Fprintln(w, f)
	}
}

func ensureHashPrefix(tag string) string {
	if tag == "" || strings.HasPrefix(tag, "#") {
		return tag
	}
	return "#" + tag
}

func formatLinksOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	links := sliceVal(m, "links")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(links) == 0 {
		fmt.Fprintln(w, "(no outgoing links)")
		return
	}
	rows := make([][]string, 0, len(links))
	for _, raw := range links {
		l, _ := raw.(map[string]any)
		if l == nil {
			continue
		}
		target := strVal(l, "target")
		if h := strVal(l, "heading"); h != "" {
			target += "#" + h
		}
		kind := "link"
		if boolVal(l, "embed") {
			kind = "embed"
		}
		resolved := strVal(l, "resolved")
		if !boolVal(l, "exists") {
			resolved = "(unresolved)"
		}
		line := ""
		if ln := intVal(l, "line"); ln > 0 {
			line = fmt.Sprintf("L%d", ln)
		}
		rows = append(rows, []string{line, kind, target, resolved})
	}
	writeTable(w, []string{"LINE", "TYPE", "TARGET", "RESOLVED"}, rows)
}

func formatBacklinksOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	links := sliceVal(m, "backlinks")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(links) == 0 {
		fmt.Fprintln(w, "(no backlinks)")
		return
	}
	rows := make([][]string, 0, len(links))
	for _, raw := range links {
		l, _ := raw.(map[string]any)
		if l == nil {
			continue
		}
		loc := strVal(l, "path")
		if ln := intVal(l, "line"); ln > 0 {
			loc = fmt.Sprintf("%s:%d", loc, ln)
		}
		rows = append(rows, []string{loc, strVal(l, "snippet")})
	}
	writeTable(w, []string{"SOURCE", "CONTEXT"}, rows)
}

func formatUnresolvedOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "unresolved")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no unresolved links)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it == nil {
			continue
		}
		files := strSliceVal(it, "files")
		rows = append(rows, []string{
			strVal(it, "target"),
			fmt.Sprintf("%d", intVal(it, "count")),
			strings.Join(files, ", "),
		})
	}
	writeTable(w, []string{"TARGET", "COUNT", "REFERENCED IN"}, rows)
}

func formatSimpleFilesList(w io.Writer, res any, emptyMsg string, totalOnly bool) {
	m := normalizeMap(res)
	files := strSliceVal(m, "files")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(files) == 0 {
		fmt.Fprintln(w, emptyMsg)
		return
	}
	for _, f := range files {
		fmt.Fprintln(w, f)
	}
}

func formatPropertiesOutput(w io.Writer, res any, withCounts, totalOnly bool) {
	m := normalizeMap(res)
	props := sliceVal(m, "properties")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(props) == 0 {
		fmt.Fprintln(w, "(no properties)")
		return
	}
	isSingleFile := strVal(m, "path") != ""
	if isSingleFile {
		rows := make([][]string, 0, len(props))
		for _, raw := range props {
			p, _ := raw.(map[string]any)
			if p == nil {
				continue
			}
			rows = append(rows, []string{
				strVal(p, "name"),
				strVal(p, "type"),
				formatAnyValue(p["value"]),
			})
		}
		writeTable(w, []string{"PROPERTY", "TYPE", "VALUE"}, rows)
		return
	}
	if withCounts {
		rows := make([][]string, 0, len(props))
		for _, raw := range props {
			p, _ := raw.(map[string]any)
			if p == nil {
				continue
			}
			rows = append(rows, []string{
				strVal(p, "name"),
				strVal(p, "type"),
				fmt.Sprintf("%d", intVal(p, "count")),
			})
		}
		writeTable(w, []string{"PROPERTY", "TYPE", "COUNT"}, rows)
		return
	}
	rows := make([][]string, 0, len(props))
	for _, raw := range props {
		p, _ := raw.(map[string]any)
		if p == nil {
			continue
		}
		rows = append(rows, []string{
			strVal(p, "name"),
			strVal(p, "type"),
		})
	}
	writeTable(w, []string{"PROPERTY", "TYPE"}, rows)
}

func formatAliasesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "aliases")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no aliases)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		a, _ := raw.(map[string]any)
		if a == nil {
			continue
		}
		rows = append(rows, []string{
			strVal(a, "alias"),
			strVal(a, "path"),
		})
	}
	writeTable(w, []string{"ALIAS", "FILE"}, rows)
}

func formatTemplatesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "templates")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no templates in .arcmd/templates)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		t, _ := raw.(map[string]any)
		if t == nil {
			continue
		}
		rows = append(rows, []string{
			strVal(t, "name"),
			strVal(t, "path"),
		})
	}
	writeTable(w, []string{"TEMPLATE", "PATH"}, rows)
}

func formatHistoryListOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	versions := sliceVal(m, "versions")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(versions) == 0 {
		fmt.Fprintln(w, "(no saved history versions)")
		return
	}
	rows := make([][]string, 0, len(versions))
	for _, raw := range versions {
		v, _ := raw.(map[string]any)
		if v == nil {
			continue
		}
		label := strVal(v, "label")
		if label == "" && boolVal(v, "kept") {
			label = "(milestone)"
		}
		rows = append(rows, []string{
			fmt.Sprintf("#%d", intVal(v, "index")),
			strVal(v, "id"),
			strVal(v, "timestamp"),
			formatByteSize(intVal(v, "size")),
			label,
		})
	}
	writeTable(w, []string{"#", "ID", "TIMESTAMP", "SIZE", "LABEL"}, rows)
}

func formatHistoryDiffOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	diff := strVal(m, "diff")
	if strings.TrimSpace(diff) == "" {
		fmt.Fprintf(w, "No differences (%s -> %s)\n", strVal(m, "from"), strVal(m, "to"))
		return
	}
	fmt.Fprintf(w, "Diff %s (%s -> %s, +%d -%d)\n",
		strVal(m, "path"), strVal(m, "from"), strVal(m, "to"),
		intVal(m, "added"), intVal(m, "removed"))
	fmt.Fprint(w, diff)
	if !strings.HasSuffix(diff, "\n") {
		fmt.Fprintln(w)
	}
}

func formatExportOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	extra := formatByteSize(intVal(m, "bytes"))
	if pages := intVal(m, "pages"); pages > 0 {
		extra = fmt.Sprintf("%d pages, %s", pages, extra)
	}
	fmt.Fprintf(w, "Exported %s -> %s (%s, %s)\n",
		strVal(m, "path"), strVal(m, "out"), strings.ToUpper(strVal(m, "format")), extra)
	if missing := strSliceVal(m, "missingAssets"); len(missing) > 0 {
		fmt.Fprintf(w, "Warning: missing assets: %s\n", strings.Join(missing, ", "))
	}
}

func formatPluginsOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "plugins")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no plugins installed)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		p, _ := raw.(map[string]any)
		if p == nil {
			continue
		}
		state := "disabled"
		if boolVal(p, "enabled") {
			state = "enabled"
		}
		rows = append(rows, []string{
			strVal(p, "id"),
			strVal(p, "name"),
			strVal(p, "version"),
			state,
			strVal(p, "description"),
		})
	}
	writeTable(w, []string{"ID", "NAME", "VERSION", "STATUS", "DESCRIPTION"}, rows)
}

func formatPluginInfoOutput(w io.Writer, res any) {
	m := normalizeMap(res)
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "ID:\t%s\n", strVal(m, "id"))
	fmt.Fprintf(tw, "Name:\t%s\n", strVal(m, "name"))
	fmt.Fprintf(tw, "Version:\t%s\n", strVal(m, "version"))
	state := "disabled"
	if boolVal(m, "enabled") {
		state = "enabled"
	}
	fmt.Fprintf(tw, "Status:\t%s\n", state)
	if v := strVal(m, "description"); v != "" {
		fmt.Fprintf(tw, "Description:\t%s\n", v)
	}
	if v := strVal(m, "author"); v != "" {
		fmt.Fprintf(tw, "Author:\t%s\n", v)
	}
	if v := strVal(m, "runtime"); v != "" {
		fmt.Fprintf(tw, "Runtime:\t%s\n", v)
	}
	if v := strVal(m, "homepage"); v != "" {
		fmt.Fprintf(tw, "Homepage:\t%s\n", v)
	}
	if perms := strSliceVal(m, "permissions"); len(perms) > 0 {
		fmt.Fprintf(tw, "Permissions:\t%s\n", strings.Join(perms, ", "))
	}
	if v := strVal(m, "dir"); v != "" {
		fmt.Fprintf(tw, "Directory:\t%s\n", v)
	}
	_ = tw.Flush()
	if cmds := sliceVal(m, "commands"); len(cmds) > 0 {
		fmt.Fprintln(w, "\nCommands:")
		rows := make([][]string, 0, len(cmds))
		for _, raw := range cmds {
			c, _ := raw.(map[string]any)
			if c == nil {
				continue
			}
			rows = append(rows, []string{strVal(c, "id"), strVal(c, "title")})
		}
		writeTable(w, nil, rows)
	}
}

func formatPluginUpdateOutput(w io.Writer, m map[string]any) {
	items := sliceVal(m, "plugins")
	if len(items) == 0 {
		fmt.Fprintln(w, "(no plugins installed)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		p, _ := raw.(map[string]any)
		if p == nil {
			continue
		}
		ver := strVal(p, "fromVersion")
		if to := strVal(p, "toVersion"); to != "" && to != ver {
			ver = ver + " -> " + to
		}
		status := strVal(p, "status")
		detail := ""
		if added := strSliceVal(p, "addedPermissions"); len(added) > 0 {
			detail = "new permissions: " + strings.Join(added, ", ")
		}
		if status == "requires_confirmation" {
			detail = strings.TrimSpace(detail + "  Review in Library > Plugins.")
		}
		if errMsg := strVal(p, "error"); errMsg != "" {
			detail = errMsg
		}
		rows = append(rows, []string{strVal(p, "id"), strVal(p, "name"), ver, status, detail})
	}
	writeTable(w, []string{"ID", "NAME", "VERSION", "STATUS", "NOTES"}, rows)
}

func formatTrashListOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "items")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(trash is empty)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it == nil {
			continue
		}
		kind := "file"
		if boolVal(it, "dir") {
			kind = "dir"
		}
		rows = append(rows, []string{
			strVal(it, "spaceName"),
			strVal(it, "path"),
			kind,
			strVal(it, "deleted"),
		})
	}
	writeTable(w, []string{"SPACE", "PATH", "KIND", "DELETED"}, rows)
}

func formatFavoritesOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "favorites")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no favorites)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it == nil {
			continue
		}
		rows = append(rows, []string{
			strVal(it, "space"),
			strVal(it, "path"),
			strVal(it, "kind"),
		})
	}
	writeTable(w, []string{"SPACE", "PATH", "KIND"}, rows)
}

func formatPinnedOutput(w io.Writer, res any, totalOnly bool) {
	m := normalizeMap(res)
	items := sliceVal(m, "pinned")
	if totalOnly {
		fmt.Fprintln(w, intVal(m, "count"))
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(w, "(no pinned items)")
		return
	}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it == nil {
			continue
		}
		kind := strVal(it, "kind")
		if boolVal(it, "dir") {
			kind = "folder"
		}
		rows = append(rows, []string{
			strVal(it, "path"),
			kind,
		})
	}
	writeTable(w, []string{"PATH", "KIND"}, rows)
}
