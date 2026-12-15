package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/app"
)

// dryRunDoneCode is an internal sentinel returned by execControlAction after
// emitting a dry-run preview so callers unwind cleanly without running normal
// post-execution formatters; runRegisteredCommand translates it to exit code 0.
const dryRunDoneCode = -77

type controlActionInfo struct {
	Action   string `json:"action"`
	Category string `json:"category"`
	Mutates  bool   `json:"mutates"`
	Summary  string `json:"summary"`
}

var controlActionCatalog = []controlActionInfo{
	// App & Status
	{Action: "status", Category: "App", Mutates: false, Summary: "Inspect ArcMD version, live/offline mode, active Space, and active document"},
	{Action: "app.version", Category: "App", Mutates: false, Summary: "Return ArcMD version and runtime platform details"},
	{Action: "app.reload", Category: "App", Mutates: true, Summary: "Reload file tree and full-text search index in the live window"},
	{Action: "format_guide", Category: "App", Mutates: false, Summary: "Return ArcMD rich Markdown, whiteboard, and database format guide"},

	// Spaces
	{Action: "space.list", Category: "Spaces", Mutates: false, Summary: "List all registered Spaces"},
	{Action: "space.create", Category: "Spaces", Mutates: true, Summary: "Create and register a new Space"},
	{Action: "space.update", Category: "Spaces", Mutates: true, Summary: "Update Space name, icon, theme, or attachments folder"},
	{Action: "space.switch", Category: "Spaces", Mutates: true, Summary: "Switch the active Space"},
	{Action: "space.remove", Category: "Spaces", Mutates: true, Summary: "Unregister a Space while keeping its folder on disk"},

	// Documents
	{Action: "doc.list", Category: "Documents", Mutates: false, Summary: "List documents in a Space with optional subfolder and kind filter"},
	{Action: "doc.folders", Category: "Documents", Mutates: false, Summary: "List subfolders in a Space"},
	{Action: "doc.active", Category: "Documents", Mutates: false, Summary: "Return the active document in the live window or Space LastOpen"},
	{Action: "doc.favorites", Category: "Documents", Mutates: false, Summary: "List global Favorite documents"},
	{Action: "doc.pinned", Category: "Documents", Mutates: false, Summary: "List Pinned documents in a Space"},
	{Action: "doc.random", Category: "Documents", Mutates: false, Summary: "Pick a random document in a Space (optionally read or open it)"},
	{Action: "doc.outline", Category: "Documents", Mutates: false, Summary: "Return heading outline of a document"},
	{Action: "doc.search", Category: "Documents", Mutates: false, Summary: "Run full-text ranked search, grep, links query, or Space overview"},
	{Action: "doc.read", Category: "Documents", Mutates: false, Summary: "Read document lines, outline, links, or structured snapshot"},
	{Action: "doc.create", Category: "Documents", Mutates: true, Summary: "Create a new document from content, template, or daily note"},
	{Action: "doc.edit", Category: "Documents", Mutates: true, Summary: "Modify a document via replace, patch, append, prepend, or frontmatter"},
	{Action: "doc.organize", Category: "Documents", Mutates: true, Summary: "Open, mkdir, rename, move, pin, unpin, favorite, or unfavorite"},
	{Action: "doc.delete", Category: "Documents", Mutates: true, Summary: "Move item to 30-day Trash, list Trash, or restore by ID/path"},

	// Document Comments
	{Action: "doc.comments.list", Category: "Comments", Mutates: false, Summary: "List inline review comment threads on a document"},
	{Action: "doc.comments.read", Category: "Comments", Mutates: false, Summary: "Read a specific comment thread and its replies"},
	{Action: "doc.comments.create", Category: "Comments", Mutates: true, Summary: "Create an anchored inline comment thread on a document"},
	{Action: "doc.comments.reply", Category: "Comments", Mutates: true, Summary: "Reply to an existing document comment thread"},
	{Action: "doc.comments.edit", Category: "Comments", Mutates: true, Summary: "Edit a comment message body"},
	{Action: "doc.comments.resolve", Category: "Comments", Mutates: true, Summary: "Mark a comment thread as resolved"},
	{Action: "doc.comments.reopen", Category: "Comments", Mutates: true, Summary: "Reopen a resolved comment thread"},
	{Action: "doc.comments.delete", Category: "Comments", Mutates: true, Summary: "Delete a comment or reply"},

	// Daily Notes & Templates
	{Action: "daily.info", Category: "Daily & Templates", Mutates: false, Summary: "Return today's Daily Note relative path and existence"},
	{Action: "daily.read", Category: "Daily & Templates", Mutates: false, Summary: "Read today's Daily Note"},
	{Action: "daily.append", Category: "Daily & Templates", Mutates: true, Summary: "Append content to today's Daily Note (creating if needed)"},
	{Action: "daily.prepend", Category: "Daily & Templates", Mutates: true, Summary: "Prepend content to today's Daily Note (creating if needed)"},
	{Action: "template.list", Category: "Daily & Templates", Mutates: false, Summary: "List Space templates in .arcmd/templates"},
	{Action: "template.read", Category: "Daily & Templates", Mutates: false, Summary: "Read a template raw or with placeholders resolved"},

	// Tasks, Tags, Links & Properties
	{Action: "tasks.list", Category: "PKM & Graph", Mutates: false, Summary: "List Markdown checklist tasks across a Space or document"},
	{Action: "tasks.update", Category: "PKM & Graph", Mutates: true, Summary: "Toggle or set checkbox status of a task line"},
	{Action: "tags.list", Category: "PKM & Graph", Mutates: false, Summary: "List #tags with counts or files matching a tag"},
	{Action: "links.outgoing", Category: "PKM & Graph", Mutates: false, Summary: "List outgoing [[wikilinks]] and embeds from a document"},
	{Action: "links.backlinks", Category: "PKM & Graph", Mutates: false, Summary: "List incoming backlinks pointing to a document"},
	{Action: "links.unresolved", Category: "PKM & Graph", Mutates: false, Summary: "List broken/unresolved [[wikilinks]] in a Space"},
	{Action: "links.orphans", Category: "PKM & Graph", Mutates: false, Summary: "List notes with zero incoming backlinks"},
	{Action: "links.deadends", Category: "PKM & Graph", Mutates: false, Summary: "List notes with zero outgoing wikilinks"},
	{Action: "prop.list", Category: "PKM & Graph", Mutates: false, Summary: "List frontmatter properties on a file or across a Space"},
	{Action: "prop.read", Category: "PKM & Graph", Mutates: false, Summary: "Read a single frontmatter property value"},
	{Action: "prop.set", Category: "PKM & Graph", Mutates: true, Summary: "Set a typed frontmatter property on a document"},
	{Action: "prop.remove", Category: "PKM & Graph", Mutates: true, Summary: "Remove a frontmatter property from a document"},
	{Action: "aliases.list", Category: "PKM & Graph", Mutates: false, Summary: "List frontmatter aliases on a file or across a Space"},

	// History & Export
	{Action: "history.list", Category: "History & Export", Mutates: false, Summary: "List version snapshots for a document"},
	{Action: "history.read", Category: "History & Export", Mutates: false, Summary: "Read content of a historical snapshot"},
	{Action: "history.diff", Category: "History & Export", Mutates: false, Summary: "Compute unified diff between snapshots or current text"},
	{Action: "history.restore", Category: "History & Export", Mutates: true, Summary: "Restore a document to a historical snapshot"},
	{Action: "export.doc", Category: "History & Export", Mutates: true, Summary: "Export a document to PDF, MDZip (.mdz), or Markdown"},

	// Whiteboard & Database
	{Action: "whiteboard.write", Category: "Whiteboard & DB", Mutates: true, Summary: "Synthesize or update an .excalidraw.svg whiteboard from Mermaid or elements"},
	{Action: "database.schema", Category: "Whiteboard & DB", Mutates: true, Summary: "Inspect, create, or alter .db.md properties, views, and embeds"},
	{Action: "database.records", Category: "Whiteboard & DB", Mutates: true, Summary: "Query, add, update, or delete .db.md records"},

	// Plugins & Clipper
	{Action: "plugin.list", Category: "Plugins & Clipper", Mutates: false, Summary: "List installed WASM plugins"},
	{Action: "plugin.info", Category: "Plugins & Clipper", Mutates: false, Summary: "Inspect a plugin's metadata, permissions, and tools"},
	{Action: "plugin.enable", Category: "Plugins & Clipper", Mutates: true, Summary: "Enable an installed plugin"},
	{Action: "plugin.disable", Category: "Plugins & Clipper", Mutates: true, Summary: "Disable an installed plugin"},
	{Action: "plugin.install", Category: "Plugins & Clipper", Mutates: true, Summary: "Install a plugin from catalog ID, URL, or .zip"},
	{Action: "plugin.update", Category: "Plugins & Clipper", Mutates: true, Summary: "Check for or apply catalog plugin updates"},
	{Action: "plugin.uninstall", Category: "Plugins & Clipper", Mutates: true, Summary: "Uninstall a plugin by ID"},
	{Action: "clip.ping", Category: "Plugins & Clipper", Mutates: false, Summary: "Health check for Web Clipper Native Messaging"},
	{Action: "clip.context", Category: "Plugins & Clipper", Mutates: false, Summary: "Return active Space and folder context for Web Clipper"},
	{Action: "clip.check_url", Category: "Plugins & Clipper", Mutates: false, Summary: "Check whether a URL was already clipped in a Space"},
	{Action: "clip.upload_asset", Category: "Plugins & Clipper", Mutates: true, Summary: "Write a clipped image/asset into Space attachments"},
	{Action: "clip.save", Category: "Plugins & Clipper", Mutates: true, Summary: "Save a clipped web page as a Markdown document"},
	{Action: "clip.ai", Category: "Plugins & Clipper", Mutates: false, Summary: "Summarize or transform clipped content via configured AI model"},
}

func findControlActionInfo(name string) (controlActionInfo, bool) {
	needle := strings.TrimSpace(name)
	for _, info := range controlActionCatalog {
		if strings.EqualFold(info.Action, needle) {
			return info, true
		}
	}
	return controlActionInfo{}, false
}

func normalizeParamsForPreview(params any) any {
	if params == nil {
		return map[string]any{}
	}
	var raw []byte
	switch v := params.(type) {
	case json.RawMessage:
		raw = bytes.TrimSpace(v)
	case []byte:
		raw = bytes.TrimSpace(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return map[string]any{}
		}
		raw = bytes.TrimSpace(b)
	}
	if len(raw) == 0 || string(raw) == "null" {
		return map[string]any{}
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return string(raw)
	}
	return decoded
}

func emitDryRunPreview(cfg app.Config, action string, params any, asJSON bool, stdout io.Writer) bool {
	live := app.ProbeLiveIPC(context.Background(), cfg)
	norm := normalizeParamsForPreview(params)
	if asJSON {
		writeJSON(stdout, map[string]any{
			"ok":         true,
			"dryRun":     true,
			"liveWindow": live,
			"action":     action,
			"params":     norm,
		})
		return live
	}
	target := "offline (headless)"
	if live {
		target = "live (desktop window IPC)"
	}
	fmt.Fprintln(stdout, "[dry-run] No changes were applied.")
	fmt.Fprintf(stdout, "Action:  %s\n", action)
	fmt.Fprintf(stdout, "Target:  %s\n", target)
	raw, err := json.MarshalIndent(norm, "  ", "  ")
	if err == nil && string(raw) != "{}" {
		fmt.Fprintf(stdout, "Params:\n  %s\n", string(raw))
	} else {
		fmt.Fprintln(stdout, "Params:  {}")
	}
	return live
}

// --- `arcmd schema [command]` ---

type schemaParamJSON struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	ValueHint   string   `json:"valueHint,omitempty"`
	Values      []string `json:"values,omitempty"`
	Complete    string   `json:"complete,omitempty"`
	Required    bool     `json:"required"`
	Description string   `json:"description"`
}

type schemaFlagJSON struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	Description string   `json:"description"`
}

func handleSchema(ctx cliExecContext) int {
	target := strings.TrimSpace(ctx.kv.get("command"))
	if target == "" {
		cmds := allCommands()
		items := make([]map[string]any, 0, len(cmds))
		for _, cmd := range cmds {
			entry := map[string]any{
				"kind":     "command",
				"name":     cmd.Name,
				"category": cmd.Category,
				"summary":  cmd.Summary,
				"usage":    "arcmd " + cmd.Usage,
			}
			if len(cmd.Aliases) > 0 {
				entry["aliases"] = cmd.Aliases
			}
			items = append(items, entry)
		}
		writeJSON(ctx.stdout, map[string]any{
			"version":            app.Version,
			"commandCount":       len(items),
			"controlActionCount": len(controlActionCatalog),
			"globalModifiers": map[string]string{
				"space":  `space="<Name|ID>" (leading or inline; alias: vault=)`,
				"json":   "json | --json | format=json",
				"dryRun": "dry-run | --dry-run (preview action without applying changes)",
			},
			"commands": items,
		})
		return 0
	}

	if spec, ok := findCommand(target); ok {
		params := make([]schemaParamJSON, 0, len(spec.Params))
		for _, p := range spec.Params {
			params = append(params, schemaParamJSON{
				Name:        p.Name,
				Aliases:     p.Aliases,
				ValueHint:   p.ValueHint,
				Values:      p.Values,
				Complete:    p.Complete,
				Required:    p.Required,
				Description: p.Description,
			})
		}
		flags := make([]schemaFlagJSON, 0, len(spec.Flags)+2)
		hasJSON, hasDryRun := false, false
		for _, f := range spec.Flags {
			if f.Name == "json" {
				hasJSON = true
			}
			if f.Name == "dry-run" {
				hasDryRun = true
			}
			flags = append(flags, schemaFlagJSON{
				Name:        f.Name,
				Aliases:     f.Aliases,
				Description: f.Description,
			})
		}
		if !hasJSON {
			flags = append(flags, schemaFlagJSON{Name: "json", Description: "Output structured JSON"})
		}
		if !hasDryRun {
			flags = append(flags, schemaFlagJSON{Name: "dry-run", Description: "Preview control request without modifying files or window"})
		}
		writeJSON(ctx.stdout, map[string]any{
			"kind":         "command",
			"name":         spec.Name,
			"aliases":      spec.Aliases,
			"category":     spec.Category,
			"summary":      spec.Summary,
			"usage":        "arcmd " + spec.Usage,
			"acceptsSpace": !spec.NoSpaceHint,
			"positional":   spec.Positional,
			"params":       params,
			"flags":        flags,
			"examples":     spec.Examples,
			"outputEnvelope": map[string]string{
				"ok":         "boolean",
				"liveWindow": "boolean (true when executed via live desktop IPC)",
				"result":     "object",
			},
		})
		return 0
	}

	if act, ok := findControlActionInfo(target); ok {
		writeJSON(ctx.stdout, map[string]any{
			"kind":       "controlAction",
			"action":     act.Action,
			"category":   act.Category,
			"mutates":    act.Mutates,
			"summary":    act.Summary,
			"invocation": fmt.Sprintf(`arcmd ctl %s '<json-params>'`, act.Action),
			"outputEnvelope": map[string]string{
				"ok":         "boolean",
				"liveWindow": "boolean",
				"result":     "object",
			},
		})
		return 0
	}

	fmt.Fprintf(ctx.stderr, "arcmd schema: unknown command or control action %q (run `arcmd schema` or `arcmd ctl --list`)\n", target)
	return 2
}

// --- `arcmd ctl <action> [params]` (alias: `api`) ---

func handleControlRaw(ctx cliExecContext) int {
	action := strings.TrimSpace(ctx.kv.get("action"))
	if ctx.kv.flag("list") || strings.EqualFold(action, "list") || strings.EqualFold(action, "ls") {
		if ctx.kv.JSON {
			writeJSON(ctx.stdout, map[string]any{
				"ok":      true,
				"count":   len(controlActionCatalog),
				"actions": controlActionCatalog,
			})
			return 0
		}
		rows := make([][]string, 0, len(controlActionCatalog))
		for _, info := range controlActionCatalog {
			mode := "read"
			if info.Mutates {
				mode = "write"
			}
			rows = append(rows, []string{info.Action, info.Category, mode, info.Summary})
		}
		writeTable(ctx.stdout, []string{"ACTION", "CATEGORY", "MODE", "SUMMARY"}, rows)
		return 0
	}

	if action == "" {
		fmt.Fprintln(ctx.stderr, "arcmd ctl: action is required (e.g. `arcmd ctl status` or `arcmd ctl --list`)")
		return 2
	}

	rawParams := strings.TrimSpace(ctx.kv.get("params"))
	if ctx.kv.flag("stdin") {
		b, err := io.ReadAll(ctx.stdin)
		if err != nil {
			fmt.Fprintln(ctx.stderr, "arcmd ctl:", err)
			return 1
		}
		rawParams = strings.TrimSpace(string(b))
	}

	var parsedParams map[string]any
	if rawParams != "" {
		if err := json.Unmarshal([]byte(rawParams), &parsedParams); err != nil {
			fmt.Fprintf(ctx.stderr, "arcmd ctl: invalid params JSON: %v\n", err)
			return 2
		}
	}
	if ctx.space != "" {
		if parsedParams == nil {
			parsedParams = map[string]any{"space": ctx.space}
		} else if _, hasSpace := parsedParams["space"]; !hasSpace {
			parsedParams["space"] = ctx.space
		}
	}
	if info, ok := findControlActionInfo(action); ok {
		action = info.Action
	}
	if strings.EqualFold(action, "doc.comments.create") || strings.EqualFold(action, "doc.comments.reply") || strings.EqualFold(action, "doc.comments.edit") {
		if parsedParams == nil {
			parsedParams = map[string]any{"source": "cli"}
		} else if _, hasSource := parsedParams["source"]; !hasSource {
			parsedParams["source"] = "cli"
		}
	}

	var payload any
	if len(parsedParams) > 0 {
		payload = parsedParams
	}
	res, live, code := execControlAction(ctx, action, payload)
	if code != 0 {
		return code
	}
	return writeControlJSON(ctx, res, live)
}
