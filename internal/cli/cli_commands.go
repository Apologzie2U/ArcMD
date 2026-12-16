package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/cliinstall"
)

// ParamSpec describes a key=value parameter accepted by a CLI command.
type ParamSpec struct {
	Name        string   // canonical key, e.g. "file", "content", "format"
	Aliases     []string // accepted aliases, e.g. []string{"path"}
	ValueHint   string   // e.g. "<path>", "<text>", "pdf|mdz|md"
	Values      []string // optional fixed enum values for autocomplete
	Complete    string   // dynamic completion hint: "", "file", "folder", "space", "template", "tag", "plugin", "command"
	Required    bool
	Description string
}

// FlagSpec describes a boolean flag accepted bare (`open`) or dashed (`--open`).
type FlagSpec struct {
	Name        string
	Aliases     []string
	Description string
}

// CommandSpec is the single source of truth for a CLI command's metadata,
// help text, shell completion, TUI autocomplete, and execution handler.
type CommandSpec struct {
	Name        string
	Aliases     []string
	Category    string
	Summary     string
	Usage       string
	Params      []ParamSpec
	Flags       []FlagSpec
	Examples    []string
	Positional  []string // ordered param names filled by positional shortcuts
	NoSpaceHint bool     // true for global commands that do not scope to a Space
	Handler     func(ctx cliExecContext) int
}

type cliExecContext struct {
	cfg     app.Config
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	space   string
	kv      *kvArgs
	rawArgs []string
	spec    *CommandSpec
}

var cliCategoryOrder = []string{
	"General",
	"Spaces",
	"Files & Notes",
	"Daily Notes",
	"Search",
	"Tasks",
	"Tags & Graph",
	"Properties & Aliases",
	"Templates",
	"History & Diff",
	"Export",
	"Plugins",
	"ArcMD Exclusives",
}

func commandCategories() []string {
	out := make([]string, len(cliCategoryOrder))
	copy(out, cliCategoryOrder)
	return out
}

func allCommands() []CommandSpec {
	return cliRegistry
}

func findCommand(name string) (*CommandSpec, bool) {
	needle := strings.ToLower(strings.TrimSpace(name))
	if needle == "" {
		return nil, false
	}
	for i := range cliRegistry {
		cmd := &cliRegistry[i]
		if strings.EqualFold(cmd.Name, needle) {
			return cmd, true
		}
		for _, al := range cmd.Aliases {
			if strings.EqualFold(al, needle) {
				return cmd, true
			}
		}
	}
	return nil, false
}

func runRegisteredCommand(spec *CommandSpec, rawArgs []string, leadSpace string, cfg app.Config, stdin io.Reader, stdout, stderr io.Writer) int {
	kv, err := parseKVArgs(spec, rawArgs)
	if err != nil {
		fmt.Fprintf(stderr, "arcmd %s: %v\n", spec.Name, err)
		return 2
	}
	if kv.Help {
		formatCommandHelp(stdout, spec)
		return 0
	}
	effectiveSpace := kv.get("space")
	if effectiveSpace == "" {
		effectiveSpace = leadSpace
	}
	ctx := cliExecContext{
		cfg:     cfg,
		stdin:   stdin,
		stdout:  stdout,
		stderr:  stderr,
		space:   effectiveSpace,
		kv:      kv,
		rawArgs: rawArgs,
		spec:    spec,
	}
	code := spec.Handler(ctx)
	if code == dryRunDoneCode {
		return 0
	}
	return code
}

func execControlAction(ctx cliExecContext, action string, params any) (any, bool, int) {
	if ctx.kv != nil && ctx.kv.DryRun {
		live := emitDryRunPreview(ctx.cfg, action, params, ctx.kv.JSON, ctx.stdout)
		return nil, live, dryRunDoneCode
	}
	res, live, err := app.ExecuteControl(context.Background(), ctx.cfg, app.ControlRequest{
		Action: action,
		Params: mustJSON(params),
	})
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd:", err)
		return nil, false, 1
	}
	return res, live, 0
}

func writeControlJSON(ctx cliExecContext, res any, live bool) int {
	writeJSON(ctx.stdout, map[string]any{
		"ok":         true,
		"liveWindow": live,
		"result":     res,
	})
	return 0
}

func readBodyContent(ctx cliExecContext) (string, error) {
	if ctx.kv.flag("stdin") {
		b, err := io.ReadAll(ctx.stdin)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	return unescapeContent(ctx.kv.get("content")), nil
}

func looksLikeDocPath(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(s, "/") ||
		strings.HasSuffix(lower, ".md") ||
		strings.HasSuffix(lower, ".arcmd") ||
		strings.HasSuffix(lower, ".svg") ||
		strings.HasSuffix(lower, ".excalidraw") ||
		strings.HasSuffix(lower, ".pdf") ||
		strings.HasSuffix(lower, ".epub") ||
		strings.HasSuffix(lower, ".html") ||
		strings.HasSuffix(lower, ".htm") ||
		strings.HasSuffix(lower, ".mdz")
}

// --- Command Handlers ---

func handleVersion(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "app.version", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatVersionOutput(ctx.stdout, res, live)
	return 0
}

func handleHelp(ctx cliExecContext) int {
	target := strings.TrimSpace(ctx.kv.get("command"))
	if target == "" {
		formatHelpOverview(ctx.stdout)
		return 0
	}
	spec, ok := findCommand(target)
	if !ok {
		fmt.Fprintf(ctx.stderr, "arcmd: unknown command %q (run `arcmd help` for available commands)\n", target)
		return 2
	}
	formatCommandHelp(ctx.stdout, spec)
	return 0
}

func handleStatus(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "status", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatStatusOutput(ctx.stdout, res, live)
	return 0
}

func handleCLIInstallCmd(sub string) func(ctx cliExecContext) int {
	return func(ctx cliExecContext) int {
		action := sub
		if action == "" {
			action = strings.ToLower(strings.TrimSpace(ctx.kv.get("action")))
			if action == "" {
				action = "status"
			}
		}
		opts := cliinstall.Options{
			TargetDir: strings.TrimSpace(ctx.kv.get("dir")),
			Force:     ctx.kv.flag("force"),
		}
		switch action {
		case "status":
			info := cliinstall.Status(opts)
			if ctx.kv.JSON {
				writeJSON(ctx.stdout, info)
				return 0
			}
			formatCLIInstallOutput(ctx.stdout, info)
			return 0
		case "install":
			bin := strings.TrimSpace(ctx.kv.get("bin"))
			if ctx.kv.DryRun {
				emitDryRunPreview(ctx.cfg, "cli.install", map[string]any{"bin": bin, "dir": opts.TargetDir, "force": opts.Force}, ctx.kv.JSON, ctx.stdout)
				return 0
			}
			info, err := cliinstall.Install(bin, opts)
			if err != nil {
				fmt.Fprintln(ctx.stderr, "arcmd cli install:", err)
				return 1
			}
			if ctx.kv.JSON {
				writeJSON(ctx.stdout, info)
				return 0
			}
			formatCLIInstallOutput(ctx.stdout, info)
			return 0
		case "uninstall":
			if ctx.kv.DryRun {
				emitDryRunPreview(ctx.cfg, "cli.uninstall", map[string]any{"dir": opts.TargetDir, "force": opts.Force}, ctx.kv.JSON, ctx.stdout)
				return 0
			}
			info, err := cliinstall.Uninstall(opts)
			if err != nil {
				fmt.Fprintln(ctx.stderr, "arcmd cli uninstall:", err)
				return 1
			}
			if ctx.kv.JSON {
				writeJSON(ctx.stdout, info)
				return 0
			}
			formatCLIInstallOutput(ctx.stdout, info)
			return 0
		default:
			fmt.Fprintf(ctx.stderr, "arcmd cli: unknown action %q (use status, install, or uninstall)\n", action)
			return 2
		}
	}
}

func handleReload(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "app.reload", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	if live || boolVal(m, "liveWindow") {
		fmt.Fprintf(ctx.stdout, "Reloaded live ArcMD window (active space: %s, %d spaces)\n", strVal(m, "activeSpace"), intVal(m, "spaceCount"))
	} else {
		fmt.Fprintf(ctx.stdout, "OK (offline mode; %d spaces registered)\n", intVal(m, "spaceCount"))
	}
	return 0
}

func handleSpaces(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "space.list", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatSpacesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleSpaceSwitch(ctx cliExecContext) int {
	target := strings.TrimSpace(ctx.space)
	if target == "" {
		fmt.Fprintln(ctx.stderr, "arcmd space:switch: space name or ID is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "space.switch", map[string]any{"space": target})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Switched active Space to %s (%s)\n", strVal(m, "name"), strVal(m, "root"))
	return 0
}

func handleSpaceCreate(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd space:create: name is required")
		return 2
	}
	doSwitch := true
	if ctx.kv.flag("no-switch") {
		doSwitch = false
	} else if sw, ok := ctx.kv.Flags["switch"]; ok {
		doSwitch = sw
	}
	params := map[string]any{
		"name":       name,
		"root":       ctx.kv.get("root"),
		"icon":       ctx.kv.get("icon"),
		"symbol":     ctx.kv.get("symbol"),
		"appearance": ctx.kv.get("appearance"),
		"starter":    ctx.kv.flag("starter"),
		"switch":     doSwitch,
	}
	if c := strings.TrimSpace(ctx.kv.get("color")); c != "" {
		params["colors"] = splitComma(c)
	}
	res, live, code := execControlAction(ctx, "space.create", params)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Created Space %s (%s)\n", strVal(m, "name"), strVal(m, "root"))
	return 0
}

func handleSpaceUpdate(ctx cliExecContext) int {
	params := map[string]any{
		"space":  ctx.space,
		"switch": ctx.kv.flag("switch"),
	}
	if v := ctx.kv.get("name"); v != "" {
		params["name"] = v
	}
	if v := ctx.kv.get("icon"); v != "" {
		params["icon"] = v
	}
	if v := ctx.kv.get("symbol"); v != "" {
		params["symbol"] = v
	}
	if v := strings.TrimSpace(ctx.kv.get("color")); v != "" {
		params["colors"] = splitComma(v)
	}
	if v := ctx.kv.get("appearance"); v != "" {
		params["appearance"] = v
	}
	if ctx.kv.hasParam("attachments") {
		params["attachmentsDir"] = ctx.kv.get("attachments")
	}
	res, live, code := execControlAction(ctx, "space.update", params)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Updated Space %s\n", strVal(m, "name"))
	return 0
}

func handleSpaceRemove(ctx cliExecContext) int {
	target := strings.TrimSpace(ctx.space)
	if target == "" {
		fmt.Fprintln(ctx.stderr, "arcmd space:remove: space name or ID is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "space.remove", map[string]any{"space": target})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Removed Space %s (folder kept at %s)\n", strVal(m, "removedName"), strVal(m, "keptFolder"))
	return 0
}

func handleActive(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.active", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatActiveOutput(ctx.stdout, res)
	return 0
}

func handleFiles(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.list", map[string]any{
		"space": ctx.space,
		"dir":   ctx.kv.get("dir"),
		"kind":  ctx.kv.get("kind"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatFilesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleFolders(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.folders", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatFoldersOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleRead(ctx cliExecContext) int {
	from, err := ctx.kv.getInt("from", 0)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd read:", err)
		return 2
	}
	to, err := ctx.kv.getInt("to", 0)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd read:", err)
		return 2
	}
	file := strings.TrimSpace(ctx.kv.get("file"))
	if file == "" {
		fmt.Fprintln(ctx.stderr, "arcmd read: file=<path> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.read", map[string]any{
		"space":           ctx.space,
		"path":            file,
		"startLine":       from,
		"endLine":         to,
		"withLineNumbers": ctx.kv.flag("lines"),
		"includeOutline":  ctx.kv.flag("outline"),
		"includeLinks":    ctx.kv.flag("links"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatReadOutput(ctx.stdout, res)
	return 0
}

func handleCreate(ctx cliExecContext) int {
	body, err := readBodyContent(ctx)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd create:", err)
		return 1
	}
	goal, err := ctx.kv.getInt("goal", 0)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd create:", err)
		return 2
	}
	docPath := strings.TrimSpace(ctx.kv.get("path"))
	title := strings.TrimSpace(ctx.kv.get("name"))
	if docPath == "" && title != "" && looksLikeDocPath(title) {
		docPath = title
		title = ""
	}
	params := map[string]any{
		"space":     ctx.space,
		"path":      docPath,
		"dir":       ctx.kv.get("dir"),
		"title":     title,
		"content":   body,
		"template":  ctx.kv.get("template"),
		"icon":      ctx.kv.get("icon"),
		"cover":     ctx.kv.get("cover"),
		"overwrite": ctx.kv.flag("overwrite"),
		"pin":       ctx.kv.flag("pin"),
		"favorite":  ctx.kv.flag("favorite"),
		"open":      ctx.kv.flag("open"),
	}
	if goal > 0 {
		params["goal"] = goal
	}
	res, live, code := execControlAction(ctx, "doc.create", params)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Created %s (Space: %s)\n", strVal(m, "path"), strVal(m, "space"))
	return 0
}

func handleAppendPrepend(mode string) func(ctx cliExecContext) int {
	return func(ctx cliExecContext) int {
		file := strings.TrimSpace(ctx.kv.get("file"))
		if file == "" {
			fmt.Fprintf(ctx.stderr, "arcmd %s: file=<path> is required\n", mode)
			return 2
		}
		body, err := readBodyContent(ctx)
		if err != nil {
			fmt.Fprintf(ctx.stderr, "arcmd %s: %v\n", mode, err)
			return 1
		}
		res, live, code := execControlAction(ctx, "doc.edit", map[string]any{
			"space":   ctx.space,
			"path":    file,
			"mode":    mode,
			"content": body,
			"heading": ctx.kv.get("heading"),
			"open":    ctx.kv.flag("open"),
		})
		if code != 0 {
			return code
		}
		if ctx.kv.JSON {
			return writeControlJSON(ctx, res, live)
		}
		m := normalizeMap(res)
		verb := "Appended to"
		if mode == "prepend" {
			verb = "Prepended to"
		}
		fmt.Fprintf(ctx.stdout, "%s %s\n", verb, strVal(m, "path"))
		return 0
	}
}

func handleOpen(ctx cliExecContext) int {
	file := strings.TrimSpace(ctx.kv.get("file"))
	if file == "" {
		fmt.Fprintln(ctx.stderr, "arcmd open: file=<path> is required")
		return 2
	}
	rawMode := strings.TrimSpace(ctx.kv.get("mode"))
	switch {
	case rawMode != "":
	case ctx.kv.flag("split"):
		rawMode = string(app.OpenModeSplit)
	case ctx.kv.flag("source"):
		rawMode = string(app.OpenModeSource)
	case ctx.kv.flag("rich"):
		rawMode = string(app.OpenModeRich)
	}
	mode, ok := app.ParseOpenViewMode(rawMode)
	if !ok {
		fmt.Fprintf(ctx.stderr, "arcmd open: invalid mode %q (supported: rich, source, split)\n", rawMode)
		return 2
	}
	params := map[string]any{
		"space": ctx.space,
		"op":    "open",
		"path":  file,
	}
	if mode != app.OpenModeDefault {
		params["mode"] = string(mode)
	}
	res, live, code := execControlAction(ctx, "doc.organize", params)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	p := strVal(m, "path")
	if p == "" {
		p = file
	}
	if mode != app.OpenModeDefault {
		fmt.Fprintf(ctx.stdout, "Opened %s (%s)\n", p, mode)
		return 0
	}
	fmt.Fprintf(ctx.stdout, "Opened %s\n", p)
	return 0
}

func handleOrganizeSimple(op, verb string) func(ctx cliExecContext) int {
	return func(ctx cliExecContext) int {
		file := strings.TrimSpace(ctx.kv.get("file"))
		if file == "" {
			fmt.Fprintf(ctx.stderr, "arcmd %s: file=<path> is required\n", op)
			return 2
		}
		res, live, code := execControlAction(ctx, "doc.organize", map[string]any{
			"space": ctx.space,
			"op":    op,
			"path":  file,
		})
		if code != 0 {
			return code
		}
		if ctx.kv.JSON {
			return writeControlJSON(ctx, res, live)
		}
		m := normalizeMap(res)
		p := strVal(m, "path")
		if p == "" {
			p = file
		}
		fmt.Fprintf(ctx.stdout, "%s %s\n", verb, p)
		return 0
	}
}

func handleMove(ctx cliExecContext) int {
	file := strings.TrimSpace(ctx.kv.get("file"))
	if file == "" {
		fmt.Fprintln(ctx.stderr, "arcmd move: file=<path> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.organize", map[string]any{
		"space":   ctx.space,
		"op":      "move",
		"path":    file,
		"toDir":   ctx.kv.get("to"),
		"toSpace": ctx.kv.get("to-space"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Moved %s -> %s (Space: %s)\n", strVal(m, "from"), strVal(m, "to"), strVal(m, "toSpace"))
	return 0
}

func handleRename(ctx cliExecContext) int {
	file := strings.TrimSpace(ctx.kv.get("file"))
	name := strings.TrimSpace(ctx.kv.get("name"))
	if file == "" || name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd rename: file=<path> and name=<new> are required")
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.organize", map[string]any{
		"space":   ctx.space,
		"op":      "rename",
		"path":    file,
		"newName": name,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Renamed %s -> %s\n", strVal(m, "from"), strVal(m, "to"))
	return 0
}

func handleDelete(ctx cliExecContext) int {
	file := strings.TrimSpace(ctx.kv.get("file"))
	if file == "" {
		fmt.Fprintln(ctx.stderr, "arcmd delete: file=<path> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.delete", map[string]any{
		"space": ctx.space,
		"op":    "trash",
		"path":  file,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	id := strVal(m, "trashID")
	if id != "" {
		fmt.Fprintf(ctx.stdout, "Moved %s to Trash (restore ID: %s)\n", strVal(m, "trashed"), id)
	} else {
		fmt.Fprintf(ctx.stdout, "Moved %s to Trash\n", strVal(m, "trashed"))
	}
	return 0
}

func handleTrashList(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.delete", map[string]any{
		"op": "list_trash",
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatTrashListOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleTrashRestore(ctx cliExecContext) int {
	trashID := strings.TrimSpace(ctx.kv.get("id"))
	docPath := strings.TrimSpace(ctx.kv.get("file"))
	if trashID != "" && docPath == "" && looksLikeDocPath(trashID) {
		docPath = trashID
		trashID = ""
	}
	if trashID == "" && docPath == "" {
		fmt.Fprintln(ctx.stderr, "arcmd trash:restore: id=<trashID> or file=<path> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.delete", map[string]any{
		"op":      "restore",
		"trashID": trashID,
		"path":    docPath,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Restored %s (Space: %s)\n", strVal(m, "restoredPath"), strVal(m, "space"))
	return 0
}

func handleOutline(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.outline", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatOutlineOutput(ctx.stdout, res)
	return 0
}

func handleRandom(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.random", map[string]any{
		"space": ctx.space,
		"dir":   ctx.kv.get("dir"),
		"open":  ctx.kv.flag("open"),
		"read":  ctx.kv.flag("read"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	if ctx.kv.flag("read") {
		if c, ok := m["content"].(string); ok {
			fmt.Fprint(ctx.stdout, c)
			if c != "" && !strings.HasSuffix(c, "\n") {
				fmt.Fprintln(ctx.stdout)
			}
			return 0
		}
	}
	fmt.Fprintln(ctx.stdout, strVal(m, "path"))
	return 0
}

func handleFavorites(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.favorites", nil)
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatFavoritesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handlePinned(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "doc.pinned", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatPinnedOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleDaily(ctx cliExecContext) int {
	wantOpen := ctx.kv.flag("open")
	wantRead := ctx.kv.flag("read")
	if wantOpen {
		res, live, code := execControlAction(ctx, "daily.append", map[string]any{
			"space": ctx.space,
			"open":  true,
		})
		if code != 0 {
			return code
		}
		if !wantRead {
			if ctx.kv.JSON {
				return writeControlJSON(ctx, res, live)
			}
			m := normalizeMap(res)
			verb := "Opened"
			if boolVal(m, "created") {
				verb = "Created and opened"
			}
			fmt.Fprintf(ctx.stdout, "%s %s\n", verb, strVal(m, "path"))
			return 0
		}
	}
	if wantRead {
		res, live, code := execControlAction(ctx, "daily.read", map[string]any{
			"space": ctx.space,
		})
		if code != 0 {
			return code
		}
		if ctx.kv.JSON {
			return writeControlJSON(ctx, res, live)
		}
		formatReadOutput(ctx.stdout, res)
		return 0
	}
	res, live, code := execControlAction(ctx, "daily.info", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	state := "not created yet"
	if boolVal(m, "exists") {
		state = "exists"
	}
	fmt.Fprintf(ctx.stdout, "%s (%s, %s)\n", strVal(m, "path"), strVal(m, "date"), state)
	return 0
}

func handleDailyPath(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "daily.info", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	fmt.Fprintln(ctx.stdout, strVal(normalizeMap(res), "path"))
	return 0
}

func handleDailyRead(ctx cliExecContext) int {
	from, err := ctx.kv.getInt("from", 0)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd daily:read:", err)
		return 2
	}
	to, err := ctx.kv.getInt("to", 0)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd daily:read:", err)
		return 2
	}
	res, live, code := execControlAction(ctx, "daily.read", map[string]any{
		"space":           ctx.space,
		"startLine":       from,
		"endLine":         to,
		"withLineNumbers": ctx.kv.flag("lines"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatReadOutput(ctx.stdout, res)
	return 0
}

func handleDailyEdit(action, verb string) func(ctx cliExecContext) int {
	return func(ctx cliExecContext) int {
		body, err := readBodyContent(ctx)
		if err != nil {
			fmt.Fprintf(ctx.stderr, "arcmd %s: %v\n", ctx.spec.Name, err)
			return 1
		}
		if strings.TrimSpace(body) == "" && !ctx.kv.flag("open") {
			fmt.Fprintf(ctx.stderr, "arcmd %s: content=<text> (or stdin) is required\n", ctx.spec.Name)
			return 2
		}
		res, live, code := execControlAction(ctx, action, map[string]any{
			"space":   ctx.space,
			"content": body,
			"heading": ctx.kv.get("heading"),
			"open":    ctx.kv.flag("open"),
		})
		if code != 0 {
			return code
		}
		if ctx.kv.JSON {
			return writeControlJSON(ctx, res, live)
		}
		m := normalizeMap(res)
		fmt.Fprintf(ctx.stdout, "%s %s\n", verb, strVal(m, "path"))
		return 0
	}
}

func handleSearch(ctx cliExecContext) int {
	query := strings.TrimSpace(ctx.kv.get("query"))
	if query == "" {
		fmt.Fprintln(ctx.stderr, "arcmd search: query=<text> is required")
		return 2
	}
	limit, err := ctx.kv.getInt("limit", 10)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd search:", err)
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.search", map[string]any{
		"space": ctx.space,
		"query": query,
		"mode":  "search",
		"scope": ctx.kv.get("scope"),
		"limit": limit,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	outStr := strVal(normalizeMap(res), "output")
	if ctx.kv.flag("total") {
		fmt.Fprintln(ctx.stdout, parseLeadingCount(outStr))
		return 0
	}
	fmt.Fprint(ctx.stdout, outStr)
	if outStr != "" && !strings.HasSuffix(outStr, "\n") {
		fmt.Fprintln(ctx.stdout)
	}
	return 0
}

func handleSearchContext(ctx cliExecContext) int {
	query := strings.TrimSpace(ctx.kv.get("query"))
	if query == "" {
		fmt.Fprintln(ctx.stderr, "arcmd search:context: query=<pattern> is required")
		return 2
	}
	ctxLines, err := ctx.kv.getInt("context", 1)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd search:context:", err)
		return 2
	}
	limit, err := ctx.kv.getInt("limit", 20)
	if err != nil {
		fmt.Fprintln(ctx.stderr, "arcmd search:context:", err)
		return 2
	}
	res, live, code := execControlAction(ctx, "doc.search", map[string]any{
		"space":   ctx.space,
		"query":   query,
		"mode":    "grep",
		"regex":   ctx.kv.flag("regex"),
		"context": ctxLines,
		"scope":   ctx.kv.get("scope"),
		"limit":   limit,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	outStr := strVal(normalizeMap(res), "output")
	fmt.Fprint(ctx.stdout, outStr)
	if outStr != "" && !strings.HasSuffix(outStr, "\n") {
		fmt.Fprintln(ctx.stdout)
	}
	return 0
}

func parseLeadingCount(s string) int {
	first, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	n, err := strconv.Atoi(first)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func handleTasks(ctx cliExecContext) int {
	status := strings.TrimSpace(ctx.kv.get("status"))
	if ctx.kv.flag("todo") {
		status = "todo"
	} else if ctx.kv.flag("done") {
		status = "done"
	}
	res, live, code := execControlAction(ctx, "tasks.list", map[string]any{
		"space":  ctx.space,
		"file":   ctx.kv.get("file"),
		"daily":  ctx.kv.flag("daily"),
		"status": status,
		"query":  ctx.kv.get("query"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatTasksOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleTaskUpdate(ctx cliExecContext) int {
	file := strings.TrimSpace(ctx.kv.get("file"))
	if file == "" && !ctx.kv.flag("daily") {
		fmt.Fprintln(ctx.stderr, "arcmd task: file=<path> (or daily) is required")
		return 2
	}
	line, err := ctx.kv.getInt("line", 0)
	if err != nil || line <= 0 {
		fmt.Fprintln(ctx.stderr, "arcmd task: line=<n> (positive 1-based line number) is required")
		return 2
	}
	op := "toggle"
	status := ""
	switch {
	case ctx.kv.flag("done"):
		op = "done"
	case ctx.kv.flag("todo"):
		op = "todo"
	case ctx.kv.hasParam("status"):
		op = "set"
		status = ctx.kv.get("status")
	case ctx.kv.flag("toggle"):
		op = "toggle"
	}
	res, live, code := execControlAction(ctx, "tasks.update", map[string]any{
		"space":  ctx.space,
		"file":   file,
		"daily":  ctx.kv.flag("daily"),
		"line":   line,
		"op":     op,
		"status": status,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	st := strVal(m, "status")
	if st == "" {
		st = " "
	}
	fmt.Fprintf(ctx.stdout, "[%s] %s:%d  %s\n", st, strVal(m, "path"), intVal(m, "line"), strVal(m, "text"))
	return 0
}

func handleTags(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "tags.list", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
		"sort":  ctx.kv.get("sort"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatTagsOutput(ctx.stdout, res, ctx.kv.flag("counts"), ctx.kv.flag("total"))
	return 0
}

func handleTag(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd tag: name=<tag> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "tags.list", map[string]any{
		"space": ctx.space,
		"tag":   name,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatTagFilesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleLinks(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "links.outgoing", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatLinksOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleBacklinks(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "links.backlinks", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatBacklinksOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleUnresolved(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "links.unresolved", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatUnresolvedOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleOrphans(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "links.orphans", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatSimpleFilesList(ctx.stdout, res, "(no orphan notes)", ctx.kv.flag("total"))
	return 0
}

func handleDeadends(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "links.deadends", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatSimpleFilesList(ctx.stdout, res, "(no dead-end notes)", ctx.kv.flag("total"))
	return 0
}

func handleProperties(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "prop.list", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatPropertiesOutput(ctx.stdout, res, ctx.kv.flag("counts"), ctx.kv.flag("total"))
	return 0
}

func handlePropertyRead(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd property:read: name=<key> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "prop.read", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
		"name":  name,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	if !boolVal(m, "exists") {
		fmt.Fprintf(ctx.stderr, "arcmd property:read: property %q not found on %s\n", name, strVal(m, "path"))
		return 1
	}
	fmt.Fprintln(ctx.stdout, formatAnyValue(m["value"]))
	return 0
}

func handlePropertySet(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd property:set: name=<key> is required")
		return 2
	}
	if !ctx.kv.hasParam("value") {
		fmt.Fprintln(ctx.stderr, "arcmd property:set: value=<val> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "prop.set", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
		"name":  name,
		"value": ctx.kv.get("value"),
		"type":  ctx.kv.get("type"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Set %s = %s on %s\n", strVal(m, "name"), formatAnyValue(m["value"]), strVal(m, "path"))
	return 0
}

func handlePropertyRemove(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd property:remove: name=<key> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "prop.remove", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
		"name":  name,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	if boolVal(m, "removed") {
		fmt.Fprintf(ctx.stdout, "Removed property %s from %s\n", strVal(m, "name"), strVal(m, "path"))
	} else {
		fmt.Fprintf(ctx.stdout, "Property %s was not present on %s\n", strVal(m, "name"), strVal(m, "path"))
	}
	return 0
}

func handleAliases(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "aliases.list", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatAliasesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleTemplates(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "template.list", map[string]any{"space": ctx.space})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatTemplatesOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleTemplateRead(ctx cliExecContext) int {
	name := strings.TrimSpace(ctx.kv.get("name"))
	if name == "" {
		fmt.Fprintln(ctx.stderr, "arcmd template:read: name=<template> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "template.read", map[string]any{
		"space":   ctx.space,
		"name":    name,
		"resolve": ctx.kv.flag("resolve"),
		"title":   ctx.kv.get("title"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatReadOutput(ctx.stdout, res)
	return 0
}

func handleHistoryList(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "history.list", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatHistoryListOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handleHistoryRead(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "history.read", map[string]any{
		"space":   ctx.space,
		"file":    ctx.kv.get("file"),
		"version": ctx.kv.get("version"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatReadOutput(ctx.stdout, res)
	return 0
}

func handleHistoryDiff(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "history.diff", map[string]any{
		"space": ctx.space,
		"file":  ctx.kv.get("file"),
		"from":  ctx.kv.get("from"),
		"to":    ctx.kv.get("to"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatHistoryDiffOutput(ctx.stdout, res)
	return 0
}

func handleHistoryRestore(ctx cliExecContext) int {
	ver := strings.TrimSpace(ctx.kv.get("version"))
	if ver == "" {
		fmt.Fprintln(ctx.stderr, "arcmd history:restore: version=<id|index> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "history.restore", map[string]any{
		"space":   ctx.space,
		"file":    ctx.kv.get("file"),
		"version": ver,
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Restored %s to version #%d (%s)\n", strVal(m, "path"), intVal(m, "restoredIndex"), strVal(m, "restoredID"))
	return 0
}

func handleExport(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "export.doc", map[string]any{
		"space":  ctx.space,
		"file":   ctx.kv.get("file"),
		"format": ctx.kv.get("format"),
		"out":    ctx.kv.get("out"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatExportOutput(ctx.stdout, res)
	return 0
}

func handlePlugins(ctx cliExecContext) int {
	res, live, code := execControlAction(ctx, "plugin.list", map[string]any{
		"enabled":  ctx.kv.flag("enabled"),
		"disabled": ctx.kv.flag("disabled"),
	})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatPluginsOutput(ctx.stdout, res, ctx.kv.flag("total"))
	return 0
}

func handlePluginInfo(ctx cliExecContext) int {
	id := strings.TrimSpace(ctx.kv.get("id"))
	if id == "" {
		fmt.Fprintln(ctx.stderr, "arcmd plugin: id=<plugin-id> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "plugin.info", map[string]any{"id": id})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	formatPluginInfoOutput(ctx.stdout, res)
	return 0
}

func handlePluginToggle(action, verb string) func(ctx cliExecContext) int {
	return func(ctx cliExecContext) int {
		id := strings.TrimSpace(ctx.kv.get("id"))
		if id == "" {
			fmt.Fprintf(ctx.stderr, "arcmd %s: id=<plugin-id> is required\n", ctx.spec.Name)
			return 2
		}
		res, live, code := execControlAction(ctx, action, map[string]any{"id": id})
		if code != 0 {
			return code
		}
		if ctx.kv.JSON {
			return writeControlJSON(ctx, res, live)
		}
		m := normalizeMap(res)
		fmt.Fprintf(ctx.stdout, "%s plugin %s (%s)\n", verb, strVal(m, "name"), strVal(m, "id"))
		return 0
	}
}

func handlePluginInstall(ctx cliExecContext) int {
	src := strings.TrimSpace(ctx.kv.get("source"))
	if src == "" {
		fmt.Fprintln(ctx.stderr, "arcmd plugin:install: source=<zip-or-id> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "plugin.install", map[string]any{"source": src})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Installed plugin %s %s (%s)\n", strVal(m, "name"), strVal(m, "version"), strVal(m, "id"))
	return 0
}

func handlePluginUpdate(ctx cliExecContext) int {
	params := map[string]any{}
	if id := strings.TrimSpace(ctx.kv.get("id")); id != "" {
		params["id"] = id
	}
	if ctx.kv.flag("check") {
		params["check"] = true
	}
	if allow := splitComma(ctx.kv.get("allow")); len(allow) > 0 {
		params["allowPermissions"] = allow
	}
	res, live, code := execControlAction(ctx, "plugin.update", params)
	if code != 0 {
		return code
	}
	return writePluginUpdateResult(ctx, res, live)
}

func writePluginUpdateResult(ctx cliExecContext, res any, live bool) int {
	summary := normalizeMap(res)
	complete := intVal(summary, "failedCount") == 0 && intVal(summary, "confirmationCount") == 0
	if ctx.kv.JSON {
		writeJSON(ctx.stdout, map[string]any{"ok": complete, "liveWindow": live, "result": res})
	} else {
		formatPluginUpdateOutput(ctx.stdout, summary)
	}
	if !complete {
		return 1
	}
	return 0
}

func handlePluginUninstall(ctx cliExecContext) int {
	id := strings.TrimSpace(ctx.kv.get("id"))
	if id == "" {
		fmt.Fprintln(ctx.stderr, "arcmd plugin:uninstall: id=<plugin-id> is required")
		return 2
	}
	res, live, code := execControlAction(ctx, "plugin.uninstall", map[string]any{"id": id})
	if code != 0 {
		return code
	}
	if ctx.kv.JSON {
		return writeControlJSON(ctx, res, live)
	}
	m := normalizeMap(res)
	fmt.Fprintf(ctx.stdout, "Uninstalled plugin %s\n", strVal(m, "id"))
	return 0
}

// --- Single-Source-of-Truth Command Registry ---

var cliRegistry []CommandSpec

func init() {
	cliRegistry = buildCLIRegistry()
}

func buildCLIRegistry() []CommandSpec {
	return []CommandSpec{
		// General
		{
			Name:        "version",
			Aliases:     []string{"--version", "-v"},
			Category:    "General",
			Summary:     "Show ArcMD version, runtime, and live/offline mode",
			Usage:       "version [json]",
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples:    []string{"arcmd version", "arcmd version json"},
			NoSpaceHint: true,
			Handler:     handleVersion,
		},
		{
			Name:        "help",
			Aliases:     []string{"--help", "-h"},
			Category:    "General",
			Summary:     "Show categorized command overview or detailed help for one command",
			Usage:       "help [command]",
			Params:      []ParamSpec{{Name: "command", ValueHint: "<command>", Complete: "command", Description: "Command name to inspect"}},
			Positional:  []string{"command"},
			Examples:    []string{"arcmd help", "arcmd help daily:append", "arcmd tasks --help"},
			NoSpaceHint: true,
			Handler:     handleHelp,
		},
		{
			Name:        "schema",
			Category:    "General",
			Summary:     "Print machine-readable JSON schema for one command, action, or all commands",
			Usage:       "schema [command|action]",
			Params:      []ParamSpec{{Name: "command", Aliases: []string{"action", "name"}, ValueHint: "<command|action>", Complete: "command", Description: "Command or control action to inspect"}},
			Positional:  []string{"command"},
			Examples:    []string{"arcmd schema", "arcmd schema property:set", "arcmd schema doc.comments.create"},
			NoSpaceHint: true,
			Handler:     handleSchema,
		},
		{
			Name:        "status",
			Category:    "General",
			Summary:     "Show version, live/offline mode, active Space, and open document",
			Usage:       "status [json]",
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples:    []string{"arcmd status", "arcmd status json"},
			NoSpaceHint: true,
			Handler:     handleStatus,
		},
		{
			Name:     "cli",
			Aliases:  []string{"cli:status"},
			Category: "General",
			Summary:  "Check or manage arcmd CLI registration in PATH",
			Usage:    "cli [status|install|uninstall] [bin=<path>] [dir=<dir>] [force] [json]",
			Params: []ParamSpec{
				{Name: "action", ValueHint: "status|install|uninstall", Values: []string{"status", "install", "uninstall"}, Description: "CLI management action (default: status)"},
				{Name: "bin", ValueHint: "<path>", Description: "Explicit ArcMD binary path (for install)"},
				{Name: "dir", ValueHint: "<dir>", Complete: "folder", Description: "Override target bin directory"},
			},
			Flags: []FlagSpec{
				{Name: "force", Description: "Overwrite an existing non-ArcMD binary"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional:  []string{"action"},
			Examples:    []string{"arcmd cli status", "arcmd cli install", "arcmd cli uninstall"},
			NoSpaceHint: true,
			Handler:     handleCLIInstallCmd(""),
		},
		{
			Name:     "cli:install",
			Category: "General",
			Summary:  "Register arcmd into system or user PATH",
			Usage:    "cli:install [bin=<path>] [dir=<dir>] [force] [json]",
			Params: []ParamSpec{
				{Name: "bin", ValueHint: "<path>", Description: "Explicit ArcMD executable path"},
				{Name: "dir", ValueHint: "<dir>", Complete: "folder", Description: "Override target bin directory"},
			},
			Flags: []FlagSpec{
				{Name: "force", Description: "Overwrite an existing non-ArcMD binary"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples:    []string{"arcmd cli:install", "arcmd cli:install dir=~/.local/bin"},
			NoSpaceHint: true,
			Handler:     handleCLIInstallCmd("install"),
		},
		{
			Name:     "cli:uninstall",
			Category: "General",
			Summary:  "Remove arcmd registration from PATH",
			Usage:    "cli:uninstall [dir=<dir>] [json]",
			Params: []ParamSpec{
				{Name: "dir", ValueHint: "<dir>", Complete: "folder", Description: "Override target bin directory"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples:    []string{"arcmd cli:uninstall"},
			NoSpaceHint: true,
			Handler:     handleCLIInstallCmd("uninstall"),
		},
		{
			Name:     "completion",
			Category: "General",
			Summary:  "Generate shell completion script for zsh, bash, or fish",
			Usage:    "completion <zsh|bash|fish>",
			Params: []ParamSpec{
				{Name: "shell", ValueHint: "zsh|bash|fish", Values: []string{"zsh", "bash", "fish"}, Required: true, Description: "Target shell"},
			},
			Positional:  []string{"shell"},
			Examples:    []string{"arcmd completion zsh", "eval \"$(arcmd completion bash)\"", "arcmd completion fish | source"},
			NoSpaceHint: true,
			Handler:     runCompletionCommand,
		},
		{
			Name:     "shell",
			Aliases:  []string{"tui", "repl", "-i", "--interactive"},
			Category: "General",
			Summary:  "Launch interactive TUI shell with live autocomplete and history",
			Usage:    "shell [space=<name>]",
			Params: []ParamSpec{
				{Name: "space", Aliases: []string{"vault"}, ValueHint: "<space>", Complete: "space", Description: "Initial active Space context"},
			},
			Examples: []string{"arcmd shell", `arcmd space="Work" shell`},
		},
		{
			Name:        "reload",
			Category:    "General",
			Summary:     "Reload file tree and search index in the live ArcMD window",
			Usage:       "reload [json]",
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples:    []string{"arcmd reload"},
			NoSpaceHint: true,
			Handler:     handleReload,
		},

		// Spaces
		{
			Name:     "spaces",
			Category: "Spaces",
			Summary:  "List all Spaces (marks the active Space with *)",
			Usage:    "spaces [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print Space count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples:    []string{"arcmd spaces", "arcmd spaces json"},
			NoSpaceHint: true,
			Handler:     handleSpaces,
		},
		{
			Name:     "space:switch",
			Category: "Spaces",
			Summary:  "Switch the active Space",
			Usage:    "space:switch space=<name> [json]",
			Params: []ParamSpec{
				{Name: "space", Aliases: []string{"name", "id", "vault"}, ValueHint: "<name|id>", Complete: "space", Required: true, Description: "Target Space name or ID"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"space"},
			Examples:   []string{`arcmd space:switch "Work"`, `arcmd space:switch space="Personal"`},
			Handler:    handleSpaceSwitch,
		},
		{
			Name:     "space:create",
			Category: "Spaces",
			Summary:  "Create a new Space",
			Usage:    "space:create name=<name> [root=<dir>] [icon=<emoji>] [color=<#hex>] [appearance=auto|light|dark] [starter] [switch] [json]",
			Params: []ParamSpec{
				{Name: "name", ValueHint: "<name>", Required: true, Description: "Space name"},
				{Name: "root", ValueHint: "<dir>", Complete: "folder", Description: "Optional backing folder path"},
				{Name: "icon", ValueHint: "<emoji>", Description: "Optional emoji icon"},
				{Name: "symbol", ValueHint: "<lucide>", Description: "Optional Lucide symbol name"},
				{Name: "color", Aliases: []string{"colors"}, ValueHint: "<#RRGGBB,...>", Description: "1–3 comma-separated hex colors"},
				{Name: "appearance", ValueHint: "auto|light|dark", Values: []string{"auto", "light", "dark"}, Description: "Theme appearance"},
			},
			Flags: []FlagSpec{
				{Name: "starter", Description: "Write starter guide when folder is empty"},
				{Name: "switch", Description: "Switch to the new Space (default true)"},
				{Name: "no-switch", Description: "Do not switch to the new Space"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional:  []string{"name"},
			Examples:    []string{`arcmd space:create name="Engineering" icon="⚡" color="#245BDB"`},
			NoSpaceHint: true,
			Handler:     handleSpaceCreate,
		},
		{
			Name:     "space:update",
			Category: "Spaces",
			Summary:  "Update Space name, icon, theme, or attachments folder",
			Usage:    "space:update [space=<name>] [name=<new>] [icon=<emoji>] [color=<#hex>] [appearance=auto|light|dark] [attachments=<dir>] [switch] [json]",
			Params: []ParamSpec{
				{Name: "space", Aliases: []string{"vault"}, ValueHint: "<name|id>", Complete: "space", Description: "Target Space (default: active)"},
				{Name: "name", ValueHint: "<new>", Description: "New Space name"},
				{Name: "icon", ValueHint: "<emoji>", Description: "New emoji icon ('-' clears)"},
				{Name: "symbol", ValueHint: "<lucide>", Description: "New Lucide symbol ('-' clears)"},
				{Name: "color", Aliases: []string{"colors"}, ValueHint: "<#RRGGBB,...>", Description: "1–3 comma-separated hex colors"},
				{Name: "appearance", ValueHint: "auto|light|dark", Values: []string{"auto", "light", "dark"}, Description: "Theme appearance"},
				{Name: "attachments", Aliases: []string{"attachmentsDir"}, ValueHint: "<dir>", Description: "Attachments folder ('*.assets' or '-' to reset)"},
			},
			Flags: []FlagSpec{
				{Name: "switch", Description: "Switch to this Space"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{`arcmd space:update space="Work" appearance=dark color="#1D4ED8"`},
			Handler:  handleSpaceUpdate,
		},
		{
			Name:     "space:remove",
			Category: "Spaces",
			Summary:  "Remove a Space from ArcMD (keeps physical folder intact)",
			Usage:    "space:remove space=<name> [json]",
			Params: []ParamSpec{
				{Name: "space", Aliases: []string{"name", "id", "vault"}, ValueHint: "<name|id>", Complete: "space", Required: true, Description: "Space name or ID to remove"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"space"},
			Examples:   []string{`arcmd space:remove "Archive"`},
			Handler:    handleSpaceRemove,
		},

		// Files & Notes
		{
			Name:     "active",
			Category: "Files & Notes",
			Summary:  "Show the active document in the live ArcMD window",
			Usage:    "active [json]",
			Flags:    []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples: []string{"arcmd active", "arcmd active json"},
			Handler:  handleActive,
		},
		{
			Name:     "files",
			Category: "Files & Notes",
			Summary:  "List documents in a Space",
			Usage:    "files [dir=<folder>] [kind=markdown|whiteboard|database|pdf|book|mdz] [total] [json]",
			Params: []ParamSpec{
				{Name: "dir", Aliases: []string{"folder"}, ValueHint: "<folder>", Complete: "folder", Description: "Filter to subfolder"},
				{Name: "kind", ValueHint: "markdown|whiteboard|database|pdf|book|mdz", Values: []string{"markdown", "whiteboard", "database", "pdf", "book", "mdz"}, Description: "Filter by document kind"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print file count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"dir"},
			Examples:   []string{"arcmd files", `arcmd space="Work" files kind=markdown`, "arcmd files total"},
			Handler:    handleFiles,
		},
		{
			Name:     "folders",
			Category: "Files & Notes",
			Summary:  "List subfolders in a Space",
			Usage:    "folders [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print folder count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd folders", "arcmd folders total"},
			Handler:  handleFolders,
		},
		{
			Name:     "read",
			Category: "Files & Notes",
			Summary:  "Read a document (supports line range, line numbers, outline, and links)",
			Usage:    "read file=<path> [from=<n>] [to=<n>] [lines] [outline] [links] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document relative path or title"},
				{Name: "from", Aliases: []string{"start"}, ValueHint: "<n>", Description: "1-based start line"},
				{Name: "to", Aliases: []string{"end"}, ValueHint: "<n>", Description: "1-based end line"},
			},
			Flags: []FlagSpec{
				{Name: "lines", Description: "Prefix lines with L<n>: numbers"},
				{Name: "outline", Description: "Include heading outline"},
				{Name: "links", Description: "Include outgoing links, backlinks, and tags"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{`arcmd read "Architecture.md"`, `arcmd read file="Notes/Spec.md" from=1 to=40 lines`},
			Handler:    handleRead,
		},
		{
			Name:     "create",
			Category: "Files & Notes",
			Summary:  "Create a new Markdown note (inline content, stdin, or template)",
			Usage:    "create [name=<title>] [path=<path>] [dir=<folder>] [content=<text>] [template=<name>] [overwrite] [open] [pin] [favorite] [stdin] [json]",
			Params: []ParamSpec{
				{Name: "name", Aliases: []string{"title"}, ValueHint: "<title>", Description: "Note title"},
				{Name: "path", Aliases: []string{"file"}, ValueHint: "<path>", Complete: "file", Description: "Explicit relative path (e.g. Docs/Plan.md)"},
				{Name: "dir", Aliases: []string{"folder"}, ValueHint: "<folder>", Complete: "folder", Description: "Target subfolder"},
				{Name: "content", ValueHint: "<text>", Description: "Inline Markdown content (supports \\n and \\t)"},
				{Name: "template", ValueHint: "<name>", Complete: "template", Description: "Template name from .arcmd/templates"},
				{Name: "icon", ValueHint: "<emoji>", Description: "Optional page emoji icon"},
				{Name: "cover", ValueHint: "<cover>", Description: "Optional cover (e.g. gradient:dawn)"},
				{Name: "goal", ValueHint: "<n>", Description: "Optional word count goal"},
			},
			Flags: []FlagSpec{
				{Name: "overwrite", Description: "Overwrite existing file at path"},
				{Name: "open", Description: "Open note in ArcMD window"},
				{Name: "pin", Description: "Pin note in the Space"},
				{Name: "favorite", Description: "Add note to global Favorites"},
				{Name: "stdin", Description: "Read Markdown content from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"name"},
			Examples: []string{
				`arcmd create name="Meeting Notes" content="# Sync\n- [ ] Ship v1" open`,
				`arcmd create path="Projects/RFC.md" template="RFC" pin`,
			},
			Handler: handleCreate,
		},
		{
			Name:     "append",
			Category: "Files & Notes",
			Summary:  "Append Markdown content to a note (optionally under a heading)",
			Usage:    "append file=<path> content=<text> [heading=<h>] [open] [stdin] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Target document path"},
				{Name: "content", ValueHint: "<text>", Description: "Markdown text to append (supports \\n and \\t)"},
				{Name: "heading", ValueHint: "<heading>", Description: "Insert under this section heading"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open note in ArcMD window"},
				{Name: "stdin", Description: "Read content from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file", "content"},
			Examples:   []string{`arcmd append file="Inbox.md" content="- [ ] Review PR"`, `arcmd append "Inbox.md" heading="## Ideas" content="- Try TUI"`},
			Handler:    handleAppendPrepend("append"),
		},
		{
			Name:     "prepend",
			Category: "Files & Notes",
			Summary:  "Prepend Markdown content to a note (optionally under a heading)",
			Usage:    "prepend file=<path> content=<text> [heading=<h>] [open] [stdin] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Target document path"},
				{Name: "content", ValueHint: "<text>", Description: "Markdown text to prepend (supports \\n and \\t)"},
				{Name: "heading", ValueHint: "<heading>", Description: "Insert at start of this section heading"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open note in ArcMD window"},
				{Name: "stdin", Description: "Read content from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file", "content"},
			Examples:   []string{`arcmd prepend file="Log.md" content="> Updated today"`},
			Handler:    handleAppendPrepend("prepend"),
		},
		{
			Name:     "open",
			Category: "Files & Notes",
			Summary:  "Open a document in the ArcMD desktop window",
			Usage:    "open file=<path> [mode=rich|source|split] [rich|source|split] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
				{Name: "mode", Values: []string{"rich", "source", "split"}, ValueHint: "rich|source|split", Description: "Editor view mode (rich, source, or split preview)"},
			},
			Flags: []FlagSpec{
				{Name: "rich", Description: "Open in rich-text editor mode"},
				{Name: "source", Description: "Open in Markdown source mode"},
				{Name: "split", Aliases: []string{"preview"}, Description: "Open in split source + preview mode"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{`arcmd open "Roadmap.md"`, `arcmd open "Roadmap.md" mode=split`, `arcmd open "Roadmap.md" --source`},
			Handler:    handleOpen,
		},
		{
			Name:     "move",
			Category: "Files & Notes",
			Summary:  "Move a document to another folder or Space",
			Usage:    "move file=<path> [to=<folder>] [to-space=<space>] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
				{Name: "to", Aliases: []string{"to-dir", "dir", "folder"}, ValueHint: "<folder>", Complete: "folder", Description: "Destination folder"},
				{Name: "to-space", Aliases: []string{"toSpace"}, ValueHint: "<space>", Complete: "space", Description: "Destination Space"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "to"},
			Examples:   []string{`arcmd move file="Draft.md" to="Archive"`, `arcmd move file="Spec.md" to-space="Work" to="Docs"`},
			Handler:    handleMove,
		},
		{
			Name:     "rename",
			Category: "Files & Notes",
			Summary:  "Rename a document or folder (rewrites wikilinks)",
			Usage:    "rename file=<path> name=<new> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Current path"},
				{Name: "name", Aliases: []string{"to", "new"}, ValueHint: "<new-name>", Required: true, Description: "New filename or folder name"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "name"},
			Examples:   []string{`arcmd rename file="Old.md" name="New.md"`, `arcmd rename "Old.md" "New.md"`},
			Handler:    handleRename,
		},
		{
			Name:     "delete",
			Category: "Files & Notes",
			Summary:  "Safely move a document or folder to ArcMD Trash",
			Usage:    "delete file=<path> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document or folder path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd delete file="Scratch.md"`},
			Handler:    handleDelete,
		},
		{
			Name:     "trash",
			Category: "Files & Notes",
			Summary:  "List items in ArcMD Recently Deleted (30-day backup)",
			Usage:    "trash [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print trash count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples:    []string{"arcmd trash", "arcmd trash json"},
			NoSpaceHint: true,
			Handler:     handleTrashList,
		},
		{
			Name:     "trash:restore",
			Category: "Files & Notes",
			Summary:  "Restore an item from ArcMD Trash by ID or path",
			Usage:    "trash:restore [id=<trashID>] [file=<path>] [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"trashID"}, ValueHint: "<trashID>", Description: "Trash item ID"},
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Description: "Original file path or name"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd trash:restore file="Scratch.md"`, `arcmd trash:restore id="<trashID>"`},
			NoSpaceHint: true,
			Handler:     handleTrashRestore,
		},
		{
			Name:     "outline",
			Category: "Files & Notes",
			Summary:  "Show the heading outline of a document",
			Usage:    "outline [file=<path>] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd outline file="Architecture.md"`, "arcmd outline"},
			Handler:    handleOutline,
		},
		{
			Name:     "random",
			Category: "Files & Notes",
			Summary:  "Pick a random note in the Space (optionally open or read it)",
			Usage:    "random [dir=<folder>] [open] [read] [json]",
			Params: []ParamSpec{
				{Name: "dir", Aliases: []string{"folder"}, ValueHint: "<folder>", Complete: "folder", Description: "Limit to subfolder"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open the picked note in ArcMD"},
				{Name: "read", Description: "Print the picked note's contents"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd random", "arcmd random dir=Notes read", "arcmd random open"},
			Handler:  handleRandom,
		},
		{
			Name:     "favorites",
			Category: "Files & Notes",
			Summary:  "List global Favorite documents",
			Usage:    "favorites [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print favorites count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples:    []string{"arcmd favorites"},
			NoSpaceHint: true,
			Handler:     handleFavorites,
		},
		{
			Name:     "pinned",
			Category: "Files & Notes",
			Summary:  "List Pinned documents in the Space",
			Usage:    "pinned [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print pinned count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd pinned", `arcmd space="Work" pinned`},
			Handler:  handlePinned,
		},
		{
			Name:     "favorite",
			Category: "Files & Notes",
			Summary:  "Add a document to global Favorites",
			Usage:    "favorite file=<path> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd favorite "Roadmap.md"`},
			Handler:    handleOrganizeSimple("favorite", "Added to Favorites:"),
		},
		{
			Name:     "unfavorite",
			Category: "Files & Notes",
			Summary:  "Remove a document from global Favorites",
			Usage:    "unfavorite file=<path> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd unfavorite "Roadmap.md"`},
			Handler:    handleOrganizeSimple("unfavorite", "Removed from Favorites:"),
		},
		{
			Name:     "pin",
			Category: "Files & Notes",
			Summary:  "Pin a document in the Space",
			Usage:    "pin file=<path> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd pin "README.md"`},
			Handler:    handleOrganizeSimple("pin", "Pinned"),
		},
		{
			Name:     "unpin",
			Category: "Files & Notes",
			Summary:  "Unpin a document in the Space",
			Usage:    "unpin file=<path> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Required: true, Description: "Document path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file"},
			Examples:   []string{`arcmd unpin "README.md"`},
			Handler:    handleOrganizeSimple("unpin", "Unpinned"),
		},

		// Daily Notes
		{
			Name:     "daily",
			Category: "Daily Notes",
			Summary:  "Show, open, or read today's Daily Note",
			Usage:    "daily [open] [read] [json]",
			Flags: []FlagSpec{
				{Name: "open", Description: "Create if missing and open in ArcMD"},
				{Name: "read", Description: "Print today's Daily Note content"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd daily", "arcmd daily open", "arcmd daily read"},
			Handler:  handleDaily,
		},
		{
			Name:     "daily:path",
			Category: "Daily Notes",
			Summary:  "Print the relative path of today's Daily Note",
			Usage:    "daily:path [json]",
			Flags:    []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Examples: []string{"arcmd daily:path"},
			Handler:  handleDailyPath,
		},
		{
			Name:     "daily:read",
			Category: "Daily Notes",
			Summary:  "Read today's Daily Note",
			Usage:    "daily:read [from=<n>] [to=<n>] [lines] [json]",
			Params: []ParamSpec{
				{Name: "from", Aliases: []string{"start"}, ValueHint: "<n>", Description: "1-based start line"},
				{Name: "to", Aliases: []string{"end"}, ValueHint: "<n>", Description: "1-based end line"},
			},
			Flags: []FlagSpec{
				{Name: "lines", Description: "Prefix lines with L<n>: numbers"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd daily:read", "arcmd daily:read lines"},
			Handler:  handleDailyRead,
		},
		{
			Name:     "daily:append",
			Category: "Daily Notes",
			Summary:  "Append content to today's Daily Note (creates it if missing)",
			Usage:    "daily:append content=<text> [heading=<h>] [open] [stdin] [json]",
			Params: []ParamSpec{
				{Name: "content", ValueHint: "<text>", Description: "Markdown text to append (supports \\n and \\t)"},
				{Name: "heading", ValueHint: "<heading>", Description: "Append under this section heading"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open today's note in ArcMD"},
				{Name: "stdin", Description: "Read content from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"content"},
			Examples: []string{
				`arcmd daily:append content="- [ ] Buy milk"`,
				`arcmd daily:append "- [ ] Follow up with design" heading="## Tasks"`,
			},
			Handler: handleDailyEdit("daily.append", "Appended to"),
		},
		{
			Name:     "daily:prepend",
			Category: "Daily Notes",
			Summary:  "Prepend content to today's Daily Note (creates it if missing)",
			Usage:    "daily:prepend content=<text> [heading=<h>] [open] [stdin] [json]",
			Params: []ParamSpec{
				{Name: "content", ValueHint: "<text>", Description: "Markdown text to prepend (supports \\n and \\t)"},
				{Name: "heading", ValueHint: "<heading>", Description: "Prepend under this section heading"},
			},
			Flags: []FlagSpec{
				{Name: "open", Description: "Open today's note in ArcMD"},
				{Name: "stdin", Description: "Read content from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"content"},
			Examples:   []string{`arcmd daily:prepend content="> Focus: Finish CLI"`},
			Handler:    handleDailyEdit("daily.prepend", "Prepended to"),
		},

		// Search
		{
			Name:     "search",
			Category: "Search",
			Summary:  "Full-text ranked search across a Space",
			Usage:    "search query=<text> [scope=<folder>] [limit=<n>] [total] [json]",
			Params: []ParamSpec{
				{Name: "query", Aliases: []string{"q"}, ValueHint: "<text>", Required: true, Description: "Search query"},
				{Name: "scope", Aliases: []string{"dir", "folder"}, ValueHint: "<folder|glob>", Complete: "folder", Description: "Optional folder or glob scope"},
				{Name: "limit", ValueHint: "<n>", Description: "Max results (default 10)"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print match count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"query"},
			Examples:   []string{`arcmd search "latency"`, `arcmd search query="release plan" scope="Projects" limit=5`},
			Handler:    handleSearch,
		},
		{
			Name:     "search:context",
			Category: "Search",
			Summary:  "Grep-style search with matching lines and surrounding context",
			Usage:    "search:context query=<pattern> [regex] [context=<n>] [scope=<folder>] [limit=<n>] [json]",
			Params: []ParamSpec{
				{Name: "query", Aliases: []string{"q", "pattern"}, ValueHint: "<pattern>", Required: true, Description: "Text or regex pattern"},
				{Name: "context", Aliases: []string{"C"}, ValueHint: "<n>", Description: "Context lines around each match (default 1)"},
				{Name: "scope", Aliases: []string{"dir", "folder"}, ValueHint: "<folder|glob>", Complete: "folder", Description: "Optional folder or glob scope"},
				{Name: "limit", ValueHint: "<n>", Description: "Max results"},
			},
			Flags: []FlagSpec{
				{Name: "regex", Description: "Treat query as a regular expression"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"query"},
			Examples:   []string{`arcmd search:context query="TODO|FIXME" regex context=2`},
			Handler:    handleSearchContext,
		},

		// Tasks
		{
			Name:     "tasks",
			Category: "Tasks",
			Summary:  "List Markdown checklist tasks across a Space, file, or Daily Note",
			Usage:    "tasks [file=<path>] [daily] [todo|done] [status=<char>] [query=<text>] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Filter to a single document"},
				{Name: "status", ValueHint: "all|todo|done|<char>", Values: []string{"all", "todo", "done"}, Description: "Filter by task status"},
				{Name: "query", Aliases: []string{"q"}, ValueHint: "<text>", Description: "Filter task text substring"},
			},
			Flags: []FlagSpec{
				{Name: "daily", Description: "List tasks from today's Daily Note"},
				{Name: "todo", Description: "Show only incomplete tasks"},
				{Name: "done", Description: "Show only completed tasks"},
				{Name: "total", Description: "Print task count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{"arcmd tasks todo", "arcmd tasks daily todo", `arcmd tasks file="Sprint.md" done total`},
			Handler:    handleTasks,
		},
		{
			Name:     "task",
			Category: "Tasks",
			Summary:  "Toggle or set a checklist task's checkbox status",
			Usage:    "task file=<path> line=<n> [toggle|done|todo|status=<char>] [daily] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (or pass daily flag)"},
				{Name: "line", ValueHint: "<n>", Required: true, Description: "1-based line number of the task"},
				{Name: "status", ValueHint: "<char>", Description: "Custom checkbox character (e.g. '-', '/', 'x', ' ')"},
			},
			Flags: []FlagSpec{
				{Name: "daily", Description: "Target today's Daily Note"},
				{Name: "toggle", Description: "Toggle between [ ] and [x] (default)"},
				{Name: "done", Description: "Mark task completed [x]"},
				{Name: "todo", Description: "Mark task incomplete [ ]"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file", "line"},
			Examples:   []string{`arcmd task file="Sprint.md" line=12 done`, `arcmd task daily line=5 toggle`},
			Handler:    handleTaskUpdate,
		},

		// Tags & Graph
		{
			Name:     "tags",
			Category: "Tags & Graph",
			Summary:  "List #tags across a Space or in a specific document",
			Usage:    "tags [file=<path>] [counts] [sort=count|name] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Filter tags to one document"},
				{Name: "sort", ValueHint: "count|name", Values: []string{"count", "name"}, Description: "Sort order (default: count)"},
			},
			Flags: []FlagSpec{
				{Name: "counts", Description: "Show occurrence counts"},
				{Name: "total", Description: "Print tag count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{"arcmd tags counts", "arcmd tags sort=name", `arcmd tags file="Plan.md"`},
			Handler:    handleTags,
		},
		{
			Name:     "tag",
			Category: "Tags & Graph",
			Summary:  "List all notes containing a specific #tag",
			Usage:    "tag name=<tag> [total] [json]",
			Params: []ParamSpec{
				{Name: "name", Aliases: []string{"tag"}, ValueHint: "<tag>", Complete: "tag", Required: true, Description: "Tag name (with or without #)"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print matching file count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"name"},
			Examples:   []string{`arcmd tag name="roadmap"`, `arcmd tag "#urgent"`},
			Handler:    handleTag,
		},
		{
			Name:     "links",
			Category: "Tags & Graph",
			Summary:  "List outgoing [[wikilinks]] and embeds from a document",
			Usage:    "links [file=<path>] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print outgoing link count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{`arcmd links file="Index.md"`, "arcmd links"},
			Handler:    handleLinks,
		},
		{
			Name:     "backlinks",
			Category: "Tags & Graph",
			Summary:  "List incoming backlinks pointing to a document",
			Usage:    "backlinks [file=<path>] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print backlink count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{`arcmd backlinks file="Architecture.md"`},
			Handler:    handleBacklinks,
		},
		{
			Name:     "unresolved",
			Category: "Tags & Graph",
			Summary:  "Find broken/unresolved [[wikilinks]] in a Space",
			Usage:    "unresolved [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print unresolved target count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd unresolved", "arcmd unresolved total"},
			Handler:  handleUnresolved,
		},
		{
			Name:     "orphans",
			Category: "Tags & Graph",
			Summary:  "Find notes with zero incoming backlinks",
			Usage:    "orphans [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print orphan note count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd orphans", "arcmd orphans total"},
			Handler:  handleOrphans,
		},
		{
			Name:     "deadends",
			Category: "Tags & Graph",
			Summary:  "Find notes with zero outgoing wikilinks",
			Usage:    "deadends [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print dead-end note count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd deadends"},
			Handler:  handleDeadends,
		},

		// Properties & Aliases
		{
			Name:     "properties",
			Category: "Properties & Aliases",
			Summary:  "List frontmatter properties for one file or across the Space",
			Usage:    "properties [file=<path>] [counts] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Inspect properties on one document"},
			},
			Flags: []FlagSpec{
				{Name: "counts", Description: "Show usage counts across the Space"},
				{Name: "total", Description: "Print property count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{"arcmd properties counts", `arcmd properties file="Spec.md"`},
			Handler:    handleProperties,
		},
		{
			Name:     "property:read",
			Category: "Properties & Aliases",
			Summary:  "Read a frontmatter property value from a document",
			Usage:    "property:read file=<path> name=<key> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "name", Aliases: []string{"key"}, ValueHint: "<key>", Required: true, Description: "Property key"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "name"},
			Examples:   []string{`arcmd property:read file="Spec.md" name="status"`},
			Handler:    handlePropertyRead,
		},
		{
			Name:     "property:set",
			Category: "Properties & Aliases",
			Summary:  "Set a frontmatter property on a document",
			Usage:    "property:set file=<path> name=<key> value=<val> [type=text|number|boolean|list] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "name", Aliases: []string{"key"}, ValueHint: "<key>", Required: true, Description: "Property key"},
				{Name: "value", Aliases: []string{"val"}, ValueHint: "<value>", Required: true, Description: "Property value (comma-separated for list)"},
				{Name: "type", ValueHint: "text|number|boolean|list", Values: []string{"text", "number", "boolean", "list"}, Description: "Value type"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "name", "value"},
			Examples:   []string{`arcmd property:set file="Spec.md" name="status" value="approved"`, `arcmd property:set file="Spec.md" name="tags" value="cli,v1" type=list`},
			Handler:    handlePropertySet,
		},
		{
			Name:     "property:remove",
			Category: "Properties & Aliases",
			Summary:  "Remove a frontmatter property from a document",
			Usage:    "property:remove file=<path> name=<key> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "name", Aliases: []string{"key"}, ValueHint: "<key>", Required: true, Description: "Property key to remove"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "name"},
			Examples:   []string{`arcmd property:remove file="Spec.md" name="draft"`},
			Handler:    handlePropertyRemove,
		},
		{
			Name:     "aliases",
			Category: "Properties & Aliases",
			Summary:  "List frontmatter aliases for a document or across the Space",
			Usage:    "aliases [file=<path>] [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Filter aliases to one document"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print alias count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{"arcmd aliases", `arcmd aliases file="Architecture.md"`},
			Handler:    handleAliases,
		},

		// Templates
		{
			Name:     "templates",
			Category: "Templates",
			Summary:  "List templates in .arcmd/templates",
			Usage:    "templates [total] [json]",
			Flags: []FlagSpec{
				{Name: "total", Description: "Print template count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples: []string{"arcmd templates"},
			Handler:  handleTemplates,
		},
		{
			Name:     "template:read",
			Category: "Templates",
			Summary:  "Read a template (raw or with {{date}}/{{title}} placeholders resolved)",
			Usage:    "template:read name=<template> [resolve] [title=<title>] [json]",
			Params: []ParamSpec{
				{Name: "name", Aliases: []string{"template"}, ValueHint: "<name>", Complete: "template", Required: true, Description: "Template name"},
				{Name: "title", ValueHint: "<title>", Description: "Title value for {{title}} placeholder"},
			},
			Flags: []FlagSpec{
				{Name: "resolve", Description: "Expand {{date}}, {{time}}, {{weekday}}, {{title}}"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"name"},
			Examples:   []string{`arcmd template:read name="Meeting" resolve title="Weekly Sync"`},
			Handler:    handleTemplateRead,
		},

		// History & Diff
		{
			Name:     "history",
			Aliases:  []string{"history:list"},
			Category: "History & Diff",
			Summary:  "List saved version snapshots for a document",
			Usage:    "history file=<path> [total] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
			},
			Flags: []FlagSpec{
				{Name: "total", Description: "Print snapshot count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"file"},
			Examples:   []string{`arcmd history file="Architecture.md"`},
			Handler:    handleHistoryList,
		},
		{
			Name:     "history:read",
			Category: "History & Diff",
			Summary:  "Read a historical snapshot of a document",
			Usage:    "history:read file=<path> [version=<id|index>] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "version", Aliases: []string{"id"}, ValueHint: "<index|id|label>", Description: "1-based index (1=newest), snapshot ID, or milestone label"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "version"},
			Examples:   []string{`arcmd history:read file="Spec.md" version=1`},
			Handler:    handleHistoryRead,
		},
		{
			Name:     "history:diff",
			Category: "History & Diff",
			Summary:  "Show unified diff between historical versions or current content",
			Usage:    "history:diff file=<path> [from=<id|index>] [to=<id|index|current>] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "from", ValueHint: "<index|id|label>", Description: "Base version (default: latest snapshot)"},
				{Name: "to", ValueHint: "<index|id|current>", Description: "Target version (default: current)"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "from", "to"},
			Examples:   []string{`arcmd history:diff file="Spec.md"`, `arcmd history:diff file="Spec.md" from=2 to=1`},
			Handler:    handleHistoryDiff,
		},
		{
			Name:     "history:restore",
			Category: "History & Diff",
			Summary:  "Restore a document to a saved snapshot (snapshots current first)",
			Usage:    "history:restore file=<path> version=<id|index> [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "version", Aliases: []string{"id"}, ValueHint: "<index|id|label>", Required: true, Description: "Snapshot index, ID, or milestone label"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "version"},
			Examples:   []string{`arcmd history:restore file="Spec.md" version=2`},
			Handler:    handleHistoryRestore,
		},

		// Export
		{
			Name:     "export",
			Category: "Export",
			Summary:  "Export a document as pure-Go vector PDF, MDZip (.mdz), or Markdown",
			Usage:    "export file=<path> format=pdf|mdz|md [out=<path>] [json]",
			Params: []ParamSpec{
				{Name: "file", Aliases: []string{"path"}, ValueHint: "<path>", Complete: "file", Description: "Document path (default: active doc)"},
				{Name: "format", ValueHint: "pdf|mdz|md", Values: []string{"pdf", "mdz", "md"}, Description: "Export format (inferred from out= if omitted)"},
				{Name: "out", Aliases: []string{"output"}, ValueHint: "<path>", Description: "Destination output file path"},
			},
			Flags:      []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional: []string{"file", "format", "out"},
			Examples:   []string{`arcmd export file="Report.md" format=pdf out="/tmp/report.pdf"`, `arcmd export file="Handbook.md" format=mdz out="/tmp/handbook.mdz"`},
			Handler:    handleExport,
		},

		// Plugins
		{
			Name:     "plugins",
			Category: "Plugins",
			Summary:  "List installed ArcMD plugins",
			Usage:    "plugins [enabled|disabled] [total] [json]",
			Flags: []FlagSpec{
				{Name: "enabled", Description: "Show only enabled plugins"},
				{Name: "disabled", Description: "Show only disabled plugins"},
				{Name: "total", Description: "Print plugin count only"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Examples:    []string{"arcmd plugins", "arcmd plugins enabled"},
			NoSpaceHint: true,
			Handler:     handlePlugins,
		},
		{
			Name:     "plugin",
			Category: "Plugins",
			Summary:  "Show detailed metadata, permissions, and commands for a plugin",
			Usage:    "plugin id=<plugin-id> [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"name"}, ValueHint: "<plugin-id>", Complete: "plugin", Required: true, Description: "Plugin ID"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd plugin id="dev.arcmd.cloud-sync"`},
			NoSpaceHint: true,
			Handler:     handlePluginInfo,
		},
		{
			Name:     "plugin:enable",
			Category: "Plugins",
			Summary:  "Enable an installed plugin",
			Usage:    "plugin:enable id=<plugin-id> [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"name"}, ValueHint: "<plugin-id>", Complete: "plugin", Required: true, Description: "Plugin ID"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd plugin:enable id="dev.arcmd.cloud-sync"`},
			NoSpaceHint: true,
			Handler:     handlePluginToggle("plugin.enable", "Enabled"),
		},
		{
			Name:     "plugin:disable",
			Category: "Plugins",
			Summary:  "Disable an installed plugin",
			Usage:    "plugin:disable id=<plugin-id> [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"name"}, ValueHint: "<plugin-id>", Complete: "plugin", Required: true, Description: "Plugin ID"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd plugin:disable id="dev.arcmd.cloud-sync"`},
			NoSpaceHint: true,
			Handler:     handlePluginToggle("plugin.disable", "Disabled"),
		},
		{
			Name:     "plugin:install",
			Category: "Plugins",
			Summary:  "Install a plugin from a local .zip archive, URL, or catalog ID",
			Usage:    "plugin:install source=<zip-or-id> [json]",
			Params: []ParamSpec{
				{Name: "source", Aliases: []string{"path", "id", "url"}, ValueHint: "<zip|url|id>", Required: true, Description: "Local .zip path, https:// URL, or catalog plugin ID"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"source"},
			Examples:    []string{`arcmd plugin:install source="dev.arcmd.image-host"`, `arcmd plugin:install source="./my-plugin.zip"`},
			NoSpaceHint: true,
			Handler:     handlePluginInstall,
		},
		{
			Name:     "plugin:update",
			Category: "Plugins",
			Summary:  "Check for or install updates for installed catalog plugins",
			Usage:    "plugin:update [id=<plugin-id>] [check] [allow=<permission,...>] [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"name"}, ValueHint: "<plugin-id>", Complete: "plugin", Description: "Optional plugin ID (default: all installed plugins)"},
				{Name: "allow", ValueHint: "<permission,...>", Description: "Grant listed new permissions when updating one named plugin"},
			},
			Flags: []FlagSpec{
				{Name: "check", Description: "Only check for available updates without installing"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd plugin:update`, `arcmd plugin:update check`, `arcmd plugin:update id="dev.arcmd.cloud-sync"`},
			NoSpaceHint: true,
			Handler:     handlePluginUpdate,
		},
		{
			Name:     "plugin:uninstall",
			Category: "Plugins",
			Summary:  "Uninstall a plugin by ID",
			Usage:    "plugin:uninstall id=<plugin-id> [json]",
			Params: []ParamSpec{
				{Name: "id", Aliases: []string{"name"}, ValueHint: "<plugin-id>", Complete: "plugin", Required: true, Description: "Plugin ID"},
			},
			Flags:       []FlagSpec{{Name: "json", Description: "Output structured JSON"}},
			Positional:  []string{"id"},
			Examples:    []string{`arcmd plugin:uninstall id="dev.arcmd.image-host"`},
			NoSpaceHint: true,
			Handler:     handlePluginUninstall,
		},

		// ArcMD Exclusives (routed to existing specialized handlers in control.go / ask.go)
		{
			Name:     "ask",
			Category: "ArcMD Exclusives",
			Summary:  "Ask the built-in read-only Space QA agent a question",
			Usage:    `ask [-space <name>] [-model <m>] [-v] "<question>"`,
			Params: []ParamSpec{
				{Name: "space", ValueHint: "<name>", Complete: "space", Description: "Target Space name, ID, or folder"},
				{Name: "model", ValueHint: "<model>", Description: "Override AI model name"},
				{Name: "base-url", ValueHint: "<url>", Description: "Override AI API base URL"},
				{Name: "protocol", ValueHint: "auto|chat-completions|responses", Values: []string{"auto", "chat-completions", "responses"}, Description: "API protocol"},
				{Name: "max-steps", ValueHint: "<n>", Description: "Max agent tool-calling steps"},
			},
			Flags:    []FlagSpec{{Name: "v", Description: "Print full tool results"}},
			Examples: []string{`ARCMD_AI_KEY=sk-xxx arcmd ask -space Work "Why was the release delayed?"`},
		},
		{
			Name:     "doc",
			Aliases:  []string{"docs"},
			Category: "ArcMD Exclusives",
			Summary:  "Grouped Unix-flag document subcommands (list, search, read, create, edit, organize, delete)",
			Usage:    "doc <list|search|read|create|daily|edit|organize|open|mkdir|rename|move|pin|unpin|favorite|unfavorite|delete|trash-list|restore> [flags]",
			Examples: []string{
				`arcmd doc create -space Work -path "Docs/Spec.md" -content "# Spec"`,
				`arcmd doc edit -space Work -mode patch -old "Draft" -new "Final" "Docs/Spec.md"`,
			},
		},
		{
			Name:     "space",
			Category: "ArcMD Exclusives",
			Summary:  "Grouped Unix-flag Space subcommands (list, create, switch, update, remove)",
			Usage:    "space <list|create|switch|update|remove> [flags]",
			Examples: []string{
				`arcmd space list -json`,
				`arcmd space create -name "Work" -color "#245BDB" -switch`,
			},
		},
		{
			Name:     "db",
			Aliases:  []string{"database"},
			Category: "ArcMD Exclusives",
			Summary:  "Create, inspect, query, and update multi-view databases (.db.md)",
			Usage:    "db <inspect|create|query|add-record|update-record|delete-record|add-prop|update-prop|delete-prop|add-view|update-view|delete-view|embed> [flags]",
			Examples: []string{
				`arcmd db query -space Work -db "Tasks.db.md"`,
				`arcmd db add-record -db "Tasks.db.md" -title "Ship CLI" -fields '{"Status":"Done"}'`,
			},
		},
		{
			Name:     "board",
			Aliases:  []string{"whiteboard"},
			Category: "ArcMD Exclusives",
			Summary:  "Read or synthesize hand-drawn Excalidraw whiteboards (.excalidraw.svg)",
			Usage:    "board <read|write> [flags]",
			Examples: []string{
				`arcmd board write -path "assets/arch.excalidraw.svg" -embed "Spec.md" -mermaid < flow.mmd`,
			},
		},
		{
			Name:        "mcp",
			Category:    "ArcMD Exclusives",
			Summary:     "Run stdio Model Context Protocol (MCP) server for local AI agents",
			Usage:       "mcp",
			Examples:    []string{"arcmd mcp"},
			NoSpaceHint: true,
		},
		{
			Name:        "skill",
			Category:    "ArcMD Exclusives",
			Summary:     "Print or install SKILL.md and MCP config for Claude/Codex/Cursor/Antigravity",
			Usage:       "skill [print|install|mcp-config] [flags]",
			Examples:    []string{"arcmd skill print", "arcmd skill install", "arcmd skill mcp-config"},
			NoSpaceHint: true,
		},
		{
			Name:        "clipper",
			Category:    "ArcMD Exclusives",
			Summary:     "Manage browser Web Clipper Native Messaging host",
			Usage:       "clipper [status|install|uninstall] [flags]",
			Examples:    []string{"arcmd clipper status", "arcmd clipper install"},
			NoSpaceHint: true,
		},
		{
			Name:     "format-guide",
			Aliases:  []string{"formats"},
			Category: "ArcMD Exclusives",
			Summary:  "Print ArcMD rich Markdown, HTML, Whiteboard, and Database format spec",
			Usage:    "format-guide [all|markdown|annotations|tables|whiteboard|database]",
			Params: []ParamSpec{
				{Name: "topic", ValueHint: "<topic>", Values: []string{"all", "markdown", "annotations", "tables", "whiteboard", "database"}, Description: "Format guide topic"},
			},
			Positional:  []string{"topic"},
			Examples:    []string{"arcmd format-guide", "arcmd format-guide tables"},
			NoSpaceHint: true,
		},
		{
			Name:     "ctl",
			Aliases:  []string{"api"},
			Category: "ArcMD Exclusives",
			Summary:  "Invoke any low-level ArcMD control bus action with JSON parameters",
			Usage:    "ctl <action|--list> [params=<json>] [stdin] [--dry-run]",
			Params: []ParamSpec{
				{Name: "action", ValueHint: "<action>", Description: "Control action name (e.g. doc.comments.list, status)"},
				{Name: "params", Aliases: []string{"data", "payload"}, ValueHint: "<json>", Description: "JSON object of control parameters"},
			},
			Flags: []FlagSpec{
				{Name: "list", Aliases: []string{"ls"}, Description: "List all available low-level control actions"},
				{Name: "stdin", Description: "Read JSON parameters from stdin"},
				{Name: "json", Description: "Output structured JSON"},
			},
			Positional: []string{"action", "params"},
			Examples: []string{
				"arcmd ctl --list",
				`arcmd ctl doc.comments.list '{"path":"Spec.md"}'`,
				`arcmd space="Work" ctl doc.comments.create '{"path":"Spec.md","quote":"Draft","body":"Review this"}' --dry-run`,
			},
			Handler: handleControlRaw,
		},
	}
}
