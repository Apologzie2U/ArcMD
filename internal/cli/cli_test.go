package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agentmcp"
	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/history"
)

func newTestCLIConfig(t *testing.T) app.Config {
	t.Helper()
	base := t.TempDir()
	return app.Config{
		ConfigDir:    filepath.Join(base, "config"),
		DocumentsDir: filepath.Join(base, "spaces"),
	}
}

func TestPluginUpdateExitStatus(t *testing.T) {
	for _, tc := range []struct {
		failed, pending, code int
	}{{0, 0, 0}, {1, 0, 1}, {0, 1, 1}} {
		for _, asJSON := range []bool{false, true} {
			var out bytes.Buffer
			ctx := cliExecContext{stdout: &out, kv: &kvArgs{JSON: asJSON}}
			summary := map[string]any{"failedCount": tc.failed, "confirmationCount": tc.pending}
			if got := writePluginUpdateResult(ctx, summary, true); got != tc.code {
				t.Fatalf("json=%v, result=%v: exit %d, want %d", asJSON, summary, got, tc.code)
			}
			if asJSON {
				var reply app.ControlResponse
				if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply.OK != (tc.code == 0) || reply.Result == nil {
					t.Fatalf("unexpected JSON reply: %s", &out)
				}
			}
		}
	}
}

func TestDispatchCLIDesktopFallbackAndHelpVersion(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// No args and plain file paths must NOT be handled by CLI so the desktop app opens.
	for _, tc := range [][]string{
		{},
		{"note.md"},
		{"/tmp/example/spec.pdf"},
		{"space=Work"},
	} {
		var out, errBuf bytes.Buffer
		if _, handled := dispatchCLI(tc, cfg, strings.NewReader(""), &out, &errBuf); handled {
			t.Fatalf("expected args %v to stay unhandled for desktop app, got handled=true (out=%q err=%q)", tc, out.String(), errBuf.String())
		}
	}

	// Version aliases.
	for _, flag := range []string{"version", "--version", "-v"} {
		out, errStr, code := runTestCLI(t, cfg, "", flag)
		if code != 0 || !strings.Contains(out, "ArcMD ") {
			t.Fatalf("%s failed (code=%d): out=%q err=%q", flag, code, out, errStr)
		}
	}

	// Help overview & per-command help.
	out, errStr, code := runTestCLI(t, cfg, "", "help")
	if code != 0 || !strings.Contains(out, "daily:append") || !strings.Contains(out, "property:set") || !strings.Contains(out, "shell") {
		t.Fatalf("help overview unexpected (code=%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "help", "daily:append")
	if code != 0 || !strings.Contains(out, "content=<text>") || !strings.Contains(out, "Examples:") {
		t.Fatalf("help daily:append unexpected (code=%d): out=%q err=%q", code, out, errStr)
	}
	out2, errStr, code := runTestCLI(t, cfg, "", "daily:append", "--help")
	if code != 0 || out2 != out {
		t.Fatalf("daily:append --help mismatch (code=%d): err=%q", code, errStr)
	}
	_, _, code = runTestCLI(t, cfg, "", "help", "no-such-cmd")
	if code != 2 {
		t.Fatalf("expected exit 2 for unknown help target, got %d", code)
	}
}

func TestKVParserAndUnescape(t *testing.T) {
	sp, rest := extractLeadingSpace([]string{`space=Work`, "files", "total"})
	if sp != "Work" || len(rest) != 2 || rest[0] != "files" {
		t.Fatalf("extractLeadingSpace(space=Work) = (%q, %v)", sp, rest)
	}
	sp, rest = extractLeadingSpace([]string{"--vault", "Research", "tasks", "todo"})
	if sp != "Research" || len(rest) != 2 || rest[0] != "tasks" {
		t.Fatalf("extractLeadingSpace(--vault) = (%q, %v)", sp, rest)
	}

	spec, ok := findCommand("daily:append")
	if !ok {
		t.Fatal("daily:append not found in registry")
	}
	kv, err := parseKVArgs(spec, []string{`content=Line1\n\tLine2\\end`, "heading=## Notes", "open", "format=json"})
	if err != nil {
		t.Fatalf("parseKVArgs failed: %v", err)
	}
	if !kv.flag("open") || !kv.JSON || kv.get("heading") != "## Notes" {
		t.Fatalf("unexpected parsed kv: %+v", kv)
	}
	gotContent := unescapeContent(kv.get("content"))
	if gotContent != "Line1\n\tLine2\\end" {
		t.Fatalf("unescapeContent = %q, want %q", gotContent, "Line1\n\tLine2\\end")
	}

	// Positional shortcut joins trailing words for single-slot text commands.
	kv2, err := parseKVArgs(spec, []string{"Buy", "milk", "and", "eggs", "open"})
	if err != nil {
		t.Fatalf("parseKVArgs positional failed: %v", err)
	}
	if kv2.get("content") != "Buy milk and eggs" || !kv2.flag("open") {
		t.Fatalf("unexpected positional parse: %+v", kv2)
	}

	// Unknown dashed flag is rejected cleanly.
	if _, err := parseKVArgs(spec, []string{"--bogus"}); err == nil {
		t.Fatal("expected error for unknown flag --bogus")
	}
}

func TestObsidianCLIEndToEndSpacesFilesDailyTasksGraphPropsTemplatesHistoryExport(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// 1. Status (human & JSON) + Reload.
	out, errStr, code := runTestCLI(t, cfg, "", "status")
	if code != 0 || !strings.Contains(out, "Active Space:") || !strings.Contains(out, "Personal") {
		t.Fatalf("status failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "status", "format=json")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("status format=json failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "reload")
	if code != 0 || !strings.Contains(out, "OK") {
		t.Fatalf("reload failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 2. Spaces: create, list, switch, update, leading space= prefix.
	_, errStr, code = runTestCLI(t, cfg, "", "space:create", "name=Work", "icon=⚡", "color=#245BDB", "appearance=dark")
	if code != 0 {
		t.Fatalf("space:create failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "spaces")
	if code != 0 || !strings.Contains(out, "Work") || !strings.Contains(out, "Personal") {
		t.Fatalf("spaces failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "spaces", "total")
	if code != 0 || strings.TrimSpace(out) == "0" {
		t.Fatalf("spaces total failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space:switch", "Personal")
	if code != 0 {
		t.Fatalf("space:switch failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space:update", "space=Work", "appearance=light")
	if code != 0 {
		t.Fatalf("space:update failed (%d): %s", code, errStr)
	}

	// 3. Files & Notes using leading `space=Work` prefix.
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "create", "path=Projects/Alpha.md",
		`content=# Alpha\n\nSee [[Beta]] and [[MissingDoc]].\n#roadmap #cli\n\n## Tasks\n- [ ] Write specs\n- [x] Setup repo`)
	if code != 0 {
		t.Fatalf("create Alpha.md failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "create", "path=Projects/Beta.md",
		`content=---\naliases:\n  - Project B\n---\n# Beta\n\nLinked from Alpha. #cli`)
	if code != 0 {
		t.Fatalf("create Beta.md failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "create", "path=Orphan.md", `content=# Orphan\n\nStandalone note.`)
	if code != 0 {
		t.Fatalf("create Orphan.md failed (%d): %s", code, errStr)
	}

	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "files")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") || !strings.Contains(out, "Projects/Beta.md") {
		t.Fatalf("files failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "files", "dir=Projects", "total")
	if code != 0 || strings.TrimSpace(out) != "2" {
		t.Fatalf("files dir=Projects total = %q (code=%d err=%q), want 2", out, code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "folders")
	if code != 0 || !strings.Contains(out, "Projects") {
		t.Fatalf("folders failed (%d): out=%q err=%q", code, out, errStr)
	}

	// Append, prepend, read, outline.
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "append", "file=Projects/Alpha.md", "heading=## Tasks", `content=- [ ] Ship binary`)
	if code != 0 {
		t.Fatalf("append failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "prepend", "file=Projects/Alpha.md", `content=> Top banner`)
	if code != 0 {
		t.Fatalf("prepend failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "read", "Projects/Alpha.md", "lines")
	if code != 0 || !strings.Contains(out, "Top banner") || !strings.Contains(out, "Ship binary") {
		t.Fatalf("read failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "outline", "file=Projects/Alpha.md")
	if code != 0 || !strings.Contains(out, "# Alpha") || !strings.Contains(out, "## Tasks") {
		t.Fatalf("outline failed (%d): out=%q err=%q", code, out, errStr)
	}

	// Pin, favorite, random, active.
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "pin", "Projects/Alpha.md")
	if code != 0 {
		t.Fatalf("pin failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "pinned")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") {
		t.Fatalf("pinned failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "favorite", "Projects/Beta.md")
	if code != 0 {
		t.Fatalf("favorite failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "favorites")
	if code != 0 || !strings.Contains(out, "Projects/Beta.md") {
		t.Fatalf("favorites failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "random")
	if code != 0 || strings.TrimSpace(out) == "" {
		t.Fatalf("random failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "active")
	if code != 0 || !strings.Contains(out, "Personal") {
		t.Fatalf("active failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 4. Daily Notes.
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "daily:path")
	if code != 0 || !strings.HasSuffix(strings.TrimSpace(out), ".md") {
		t.Fatalf("daily:path failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "daily:append", `content=- [ ] Daily standup`)
	if code != 0 {
		t.Fatalf("daily:append failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "daily:prepend", `content=> Morning focus`)
	if code != 0 {
		t.Fatalf("daily:prepend failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "daily:read")
	if code != 0 || !strings.Contains(out, "Daily standup") || !strings.Contains(out, "Morning focus") {
		t.Fatalf("daily:read failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 5. Search & Search:context.
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "search", "Ship binary")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") {
		t.Fatalf("search failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "search:context", "query=Ship.*binary", "regex")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") {
		t.Fatalf("search:context failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 6. Tasks & Task toggle/done.
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "tasks", "file=Projects/Alpha.md", "todo", "json")
	if code != 0 {
		t.Fatalf("tasks todo json failed (%d): %s", code, errStr)
	}
	var taskResp struct {
		Result struct {
			Tasks []struct {
				Line int    `json:"line"`
				Text string `json:"text"`
			} `json:"tasks"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &taskResp); err != nil || len(taskResp.Result.Tasks) < 2 {
		t.Fatalf("expected >=2 todo tasks in Alpha.md, got: %s (err=%v)", out, err)
	}
	targetLine := taskResp.Result.Tasks[0].Line
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "task", "file=Projects/Alpha.md", "line="+itoa(targetLine), "done")
	if code != 0 || !strings.Contains(out, "[x]") {
		t.Fatalf("task done failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 7. Tags & Graph Health.
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "tags", "counts")
	if code != 0 || !strings.Contains(out, "#cli") || !strings.Contains(out, "#roadmap") {
		t.Fatalf("tags counts failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "tag", "cli")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") || !strings.Contains(out, "Projects/Beta.md") {
		t.Fatalf("tag cli failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "links", "file=Projects/Alpha.md")
	if code != 0 || !strings.Contains(out, "Beta") || !strings.Contains(out, "MissingDoc") {
		t.Fatalf("links failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "backlinks", "file=Projects/Beta.md")
	if code != 0 || !strings.Contains(out, "Projects/Alpha.md") {
		t.Fatalf("backlinks failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "unresolved")
	if code != 0 || !strings.Contains(out, "MissingDoc") {
		t.Fatalf("unresolved failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "orphans")
	if code != 0 || !strings.Contains(out, "Orphan.md") {
		t.Fatalf("orphans failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "deadends")
	if code != 0 || !strings.Contains(out, "Orphan.md") {
		t.Fatalf("deadends failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 8. Properties & Aliases.
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "property:set", "file=Projects/Alpha.md", "name=status", "value=active")
	if code != 0 {
		t.Fatalf("property:set failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "property:read", "file=Projects/Alpha.md", "name=status")
	if code != 0 || strings.TrimSpace(out) != "active" {
		t.Fatalf("property:read = %q (code=%d err=%q), want active", out, code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "properties", "counts")
	if code != 0 || !strings.Contains(out, "status") {
		t.Fatalf("properties counts failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "property:remove", "file=Projects/Alpha.md", "name=status")
	if code != 0 {
		t.Fatalf("property:remove failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "aliases")
	if code != 0 || !strings.Contains(out, "Project B") {
		t.Fatalf("aliases failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 9. Templates.
	workRoot := filepath.Join(cfg.DocumentsDir, "Work")
	tmplDir := filepath.Join(workRoot, ".arcmd", "templates")
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmplDir, "Meeting.md"), []byte("# {{title}}\n\nDate: {{date}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "templates")
	if code != 0 || !strings.Contains(out, "Meeting") {
		t.Fatalf("templates failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "template:read", "name=Meeting", "resolve", "title=Weekly Sync")
	if code != 0 || !strings.Contains(out, "# Weekly Sync") {
		t.Fatalf("template:read resolve failed (%d): out=%q err=%q", code, out, errStr)
	}

	// 10. History & Diff.
	if err := history.Record(workRoot, "Orphan.md", "# Orphan\n\nVersion 1\n", time.Now().Add(-2*time.Minute), true); err != nil {
		t.Fatal(err)
	}
	if err := history.Record(workRoot, "Orphan.md", "# Orphan\n\nVersion 2\n", time.Now().Add(-1*time.Minute), false); err != nil {
		t.Fatal(err)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "history", "file=Orphan.md")
	if code != 0 || !strings.Contains(out, "#1") {
		t.Fatalf("history failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "history:read", "file=Orphan.md", "version=2")
	if code != 0 || !strings.Contains(out, "Version 1") {
		t.Fatalf("history:read failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "history:diff", "file=Orphan.md", "from=2", "to=current")
	if code != 0 || !strings.Contains(out, "-Version 1") {
		t.Fatalf("history:diff failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "history:restore", "file=Orphan.md", "version=2")
	if code != 0 {
		t.Fatalf("history:restore failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "read", "Orphan.md")
	if code != 0 || !strings.Contains(out, "Version 1") {
		t.Fatalf("expected restored content Version 1, got %q (err=%q)", out, errStr)
	}

	// 11. Export (PDF, MDZ, MD).
	exportDir := t.TempDir()
	pdfOut := filepath.Join(exportDir, "alpha.pdf")
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "export", "file=Projects/Alpha.md", "format=pdf", "out="+pdfOut)
	if code != 0 || !strings.Contains(out, "PDF") {
		t.Fatalf("export pdf failed (%d): out=%q err=%q", code, out, errStr)
	}
	pdfBytes, err := os.ReadFile(pdfOut)
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("expected valid PDF at %s, err=%v len=%d", pdfOut, err, len(pdfBytes))
	}

	mdzOut := filepath.Join(exportDir, "alpha.mdz")
	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "export", "file=Projects/Alpha.md", "format=mdz", "out="+mdzOut)
	if code != 0 || !strings.Contains(out, "MDZ") {
		t.Fatalf("export mdz failed (%d): out=%q err=%q", code, out, errStr)
	}
	mdzBytes, err := os.ReadFile(mdzOut)
	if err != nil || !bytes.HasPrefix(mdzBytes, []byte("PK")) {
		t.Fatalf("expected valid ZIP/MDZ at %s, err=%v len=%d", mdzOut, err, len(mdzBytes))
	}

	mdOut := filepath.Join(exportDir, "alpha.md")
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "export", "file=Projects/Alpha.md", "format=md", "out="+mdOut)
	if code != 0 {
		t.Fatalf("export md failed (%d): %s", code, errStr)
	}
	if b, err := os.ReadFile(mdOut); err != nil || !strings.Contains(string(b), "Alpha") {
		t.Fatalf("expected exported markdown at %s, err=%v", mdOut, err)
	}

	// 12. Rename, Move, Delete, Trash, Trash:restore.
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "rename", "Orphan.md", "OrphanRenamed.md")
	if code != 0 {
		t.Fatalf("rename failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "move", "file=OrphanRenamed.md", "to=Projects")
	if code != 0 {
		t.Fatalf("move failed (%d): %s", code, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "space=Work", "delete", "file=Projects/OrphanRenamed.md")
	if code != 0 {
		t.Fatalf("delete failed (%d): %s", code, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "trash")
	if code != 0 || !strings.Contains(out, "OrphanRenamed.md") {
		t.Fatalf("trash failed (%d): out=%q err=%q", code, out, errStr)
	}
	_, errStr, code = runTestCLI(t, cfg, "", "trash:restore", "file=Projects/OrphanRenamed.md")
	if code != 0 {
		t.Fatalf("trash:restore failed (%d): %s", code, errStr)
	}

	// 13. Plugins list & update check when empty.
	out, errStr, code = runTestCLI(t, cfg, "", "plugins")
	if code != 0 || !strings.Contains(out, "(no plugins installed)") {
		t.Fatalf("plugins failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "plugin:update", "check")
	if code != 0 || !strings.Contains(out, "(no plugins installed)") {
		t.Fatalf("plugin:update check failed (%d): out=%q err=%q", code, out, errStr)
	}
}

func TestCLIInstallSubcommandsAndCompletionsAndSkillDoc(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// Isolated CLI PATH install / status / uninstall inside temp dir (never touches host PATH).
	binDir := filepath.Join(t.TempDir(), "bin")
	fakeBin := filepath.Join(t.TempDir(), "arcmd")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, errStr, code := runTestCLI(t, cfg, "", "cli:install", "bin="+fakeBin, "dir="+binDir, "json")
	if code != 0 || !strings.Contains(out, `"installed": true`) {
		t.Fatalf("cli:install failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "cli", "status", "dir="+binDir)
	if code != 0 || !strings.Contains(out, "installed") {
		t.Fatalf("cli status failed (%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "cli:uninstall", "dir="+binDir, "json")
	if code != 0 || !strings.Contains(out, `"installed": false`) {
		t.Fatalf("cli:uninstall failed (%d): out=%q err=%q", code, out, errStr)
	}

	// Shell completions generated dynamically from command registry.
	for _, sh := range []string{"zsh", "bash", "fish"} {
		out, errStr, code := runTestCLI(t, cfg, "", "completion", sh)
		if code != 0 {
			t.Fatalf("completion %s failed (%d): %s", sh, code, errStr)
		}
		for _, want := range []string{"daily:append", "property:set", "tasks", "export", "shell", "ask", "plugin:update"} {
			if !strings.Contains(out, want) {
				t.Fatalf("completion %s missing command %q", sh, want)
			}
		}
	}
	if _, _, code := runTestCLI(t, cfg, "", "completion", "powershell"); code != 2 {
		t.Fatalf("expected exit 2 for unsupported shell, got %d", code)
	}

	// Verify SKILL.md mentions both legacy and new Obsidian-style CLI commands.
	skillMD := agentmcp.SkillMarkdown("arcmd")
	for _, want := range []string{"daily:append", "tasks todo", "backlinks", "property:set", "arcmd doc list", "arcmd db query", "doc_daily", "doc_tasks", "doc_graph", "doc_properties", "doc_history_export"} {
		if !strings.Contains(skillMD, want) {
			t.Fatalf("SkillMarkdown missing %q", want)
		}
	}
}

func TestMCPAggregatedToolsEndToEnd(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// Seed a document with tasks, tags, and a wikilink.
	_, errStr, code := runTestCLI(t, cfg, "", "create", "path=MCPDoc.md",
		`content=# MCP Spec\n\nLinks to [[Target]]. #mcp\n\n## Todo\n- [ ] Verify MCP tasks\n`)
	if code != 0 {
		t.Fatalf("seed create failed (%d): %s", code, errStr)
	}
	pdfOut := filepath.Join(t.TempDir(), "mcp-export.pdf")
	pdfOutJSON, _ := json.Marshal(pdfOut)

	mcpIn := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"doc_daily","arguments":{"op":"append","content":"- [ ] Daily via MCP"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"doc_daily","arguments":{"op":"read"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"doc_tasks","arguments":{"op":"list","path":"MCPDoc.md","status":"todo"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"doc_tasks","arguments":{"op":"update","path":"MCPDoc.md","line":6,"action":"done"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"doc_graph","arguments":{"op":"tags","path":"MCPDoc.md"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"doc_graph","arguments":{"op":"outline","path":"MCPDoc.md"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"doc_properties","arguments":{"op":"set","path":"MCPDoc.md","name":"owner","value":"agent"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"doc_properties","arguments":{"op":"read","path":"MCPDoc.md","name":"owner"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"doc_history_export","arguments":{"op":"export","path":"MCPDoc.md","format":"pdf","out":` + string(pdfOutJSON) + `}}}`,
	}, "\n") + "\n"

	mcpOut, errStr, code := runTestCLI(t, cfg, mcpIn, "mcp")
	if code != 0 {
		t.Fatalf("arcmd mcp failed (%d): %s", code, errStr)
	}
	lines := strings.Split(strings.TrimSpace(mcpOut), "\n")
	if len(lines) != 10 {
		t.Fatalf("expected 10 MCP replies, got %d:\n%s", len(lines), mcpOut)
	}
	for i, line := range lines {
		if strings.Contains(line, `"isError":true`) || strings.Contains(line, `"error":`) {
			t.Fatalf("MCP reply %d returned error: %s", i+1, line)
		}
	}
	if !strings.Contains(lines[2], "Daily via MCP") {
		t.Fatalf("doc_daily read reply missing appended content: %s", lines[2])
	}
	if !strings.Contains(lines[4], `\"done\": true`) {
		t.Fatalf("doc_tasks update reply expected done=true: %s", lines[4])
	}
	if !strings.Contains(lines[5], "mcp") {
		t.Fatalf("doc_graph tags reply missing #mcp: %s", lines[5])
	}
	if !strings.Contains(lines[6], "MCP Spec") {
		t.Fatalf("doc_graph outline reply missing heading: %s", lines[6])
	}
	if !strings.Contains(lines[8], "agent") {
		t.Fatalf("doc_properties read reply missing owner=agent: %s", lines[8])
	}
	pdfBytes, err := os.ReadFile(pdfOut)
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("expected valid PDF from doc_history_export at %s, err=%v len=%d", pdfOut, err, len(pdfBytes))
	}
}

func TestLaunchModeDesktopPassthroughAndCLIOpen(t *testing.T) {
	cfg := newTestCLIConfig(t)
	if _, errStr, code := runTestCLI(t, cfg, "", "space", "create", "Work"); code != 0 {
		t.Fatalf("space create failed (%d): %s", code, errStr)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "space=Work", "create", "path=Notes.md", "content=# Hello"); code != 0 {
		t.Fatalf("create failed (%d): %s", code, errStr)
	}

	// Desktop launch flags must fall through DispatchDesktop to the GUI launcher.
	for _, argv := range [][]string{
		{"--mode=source", "Notes.md"},
		{"--mode", "split", "Notes.md"},
		{"--source", "Notes.md"},
		{"--split", "Notes.md"},
		{"--preview", "Notes.md"},
		{"--rich", "Notes.md"},
		{"Notes.md", "--source"},
		{"--source"},
	} {
		var out, errBuf bytes.Buffer
		if code, handled := DispatchDesktop(argv, cfg, strings.NewReader(""), &out, &errBuf); handled {
			t.Fatalf("DispatchDesktop(%q) unexpectedly handled launch args (code=%d out=%q err=%q)", argv, code, out.String(), errBuf.String())
		}
	}

	// CLI `open` supports mode=rich|source|split and --rich/--source/--split flags.
	for _, args := range [][]string{
		{"space=Work", "open", "file=Notes.md", "mode=source"},
		{"space=Work", "open", "Notes.md", "--split"},
		{"space=Work", "open", "Notes.md", "--preview"},
		{"space=Work", "open", "Notes.md", "--rich"},
	} {
		out, errStr, code := runTestCLI(t, cfg, "", args...)
		if code != 0 || !strings.Contains(out, "Opened Notes.md") {
			t.Fatalf("runTestCLI(%q) = code %d out=%q err=%q", args, code, out, errStr)
		}
	}

	// Invalid mode fails fast with exit status 2.
	_, errStr, code := runTestCLI(t, cfg, "", "space=Work", "open", "Notes.md", "mode=bogus")
	if code != 2 || !strings.Contains(errStr, "invalid mode") {
		t.Fatalf("invalid open mode = code %d err=%q, want code 2", code, errStr)
	}
}

func itoa(n int) string {
	return string(bytes.TrimSpace([]byte(jsonNumber(n))))
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
