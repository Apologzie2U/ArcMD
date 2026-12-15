package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaCommand(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// 1. Full schema catalog.
	out, errStr, code := runTestCLI(t, cfg, "", "schema")
	if code != 0 {
		t.Fatalf("schema overview failed (code=%d): %s", code, errStr)
	}
	var overview struct {
		Version            string           `json:"version"`
		CommandCount       int              `json:"commandCount"`
		ControlActionCount int              `json:"controlActionCount"`
		Commands           []map[string]any `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &overview); err != nil {
		t.Fatalf("unmarshal schema overview: %v\nout=%s", err, out)
	}
	if overview.CommandCount == 0 || len(overview.Commands) != overview.CommandCount || overview.ControlActionCount < 50 {
		t.Fatalf("unexpected schema counts: %+v", overview)
	}
	foundDoc := false
	for _, item := range overview.Commands {
		if item["kind"] != "command" {
			t.Fatalf("expected kind=command on overview entry %v", item["name"])
		}
		if item["name"] == "doc" {
			foundDoc = true
		}
	}
	if !foundDoc {
		t.Fatalf("expected grouped 'doc' command in schema overview")
	}

	// 2. Single command schema (property:set).
	out, errStr, code = runTestCLI(t, cfg, "", "schema", "property:set")
	if code != 0 {
		t.Fatalf("schema property:set failed (code=%d): %s", code, errStr)
	}
	var cmdSchema struct {
		Kind         string            `json:"kind"`
		Name         string            `json:"name"`
		AcceptsSpace bool              `json:"acceptsSpace"`
		Positional   []string          `json:"positional"`
		Params       []schemaParamJSON `json:"params"`
		Flags        []schemaFlagJSON  `json:"flags"`
	}
	if err := json.Unmarshal([]byte(out), &cmdSchema); err != nil {
		t.Fatalf("unmarshal command schema: %v", err)
	}
	if cmdSchema.Kind != "command" || cmdSchema.Name != "property:set" || !cmdSchema.AcceptsSpace {
		t.Fatalf("unexpected command schema metadata: %+v", cmdSchema)
	}
	foundTypeEnum := false
	for _, p := range cmdSchema.Params {
		if p.Name == "type" && len(p.Values) == 4 {
			foundTypeEnum = true
		}
	}
	if !foundTypeEnum {
		t.Fatalf("expected enum values on type param: %+v", cmdSchema.Params)
	}

	// 3. Low-level control action schema lookup.
	out, errStr, code = runTestCLI(t, cfg, "", "schema", "doc.comments.create")
	if code != 0 {
		t.Fatalf("schema doc.comments.create failed (code=%d): %s", code, errStr)
	}
	var actSchema map[string]any
	if err := json.Unmarshal([]byte(out), &actSchema); err != nil || actSchema["kind"] != "controlAction" {
		t.Fatalf("unexpected controlAction schema: %s", out)
	}

	// 4. Unknown command returns exit 2.
	_, _, code = runTestCLI(t, cfg, "", "schema", "no-such-command")
	if code != 2 {
		t.Fatalf("expected exit 2 for unknown schema target, got %d", code)
	}
}

func TestCtlRawControlCommand(t *testing.T) {
	cfg := newTestCLIConfig(t)
	spaceDir := filepath.Join(t.TempDir(), "work")

	// List all control actions via `ctl --list` and `api list json`.
	out, errStr, code := runTestCLI(t, cfg, "", "ctl", "--list")
	if code != 0 || !strings.Contains(out, "doc.comments.create") || !strings.Contains(out, "database.records") {
		t.Fatalf("ctl --list unexpected (code=%d): out=%q err=%q", code, out, errStr)
	}
	out, errStr, code = runTestCLI(t, cfg, "", "api", "list", "json")
	if code != 0 {
		t.Fatalf("api list json failed (code=%d): %s", code, errStr)
	}
	var listResp struct {
		OK    bool `json:"ok"`
		Count int  `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &listResp); err != nil || !listResp.OK || listResp.Count < 50 {
		t.Fatalf("unexpected api list json: %s", out)
	}

	// Create Space and document, then invoke doc.comments.create and doc.comments.list via `ctl` / `api`.
	if _, errStr, code = runTestCLI(t, cfg, "", "space:create", "name=Work", "root="+spaceDir); code != 0 {
		t.Fatalf("space:create failed: %s", errStr)
	}
	if _, errStr, code = runTestCLI(t, cfg, "", "space=Work", "create", "path=Spec.md", `content=# Architecture\nHello review target.`); code != 0 {
		t.Fatalf("create Spec.md failed: %s", errStr)
	}

	commentPayload := `{"path":"Spec.md","quote":"Hello review target.","body":"Check latency budget"}`
	out, errStr, code = runTestCLI(t, cfg, commentPayload, "space=Work", "ctl", "doc.comments.create", "--stdin")
	if code != 0 {
		t.Fatalf("ctl doc.comments.create failed (code=%d): %s", code, errStr)
	}

	out, errStr, code = runTestCLI(t, cfg, "", "space=Work", "api", "doc.comments.list", `{"path":"Spec.md"}`)
	if code != 0 || !strings.Contains(out, "Check latency budget") || !strings.Contains(out, `"source": "cli"`) {
		t.Fatalf("api doc.comments.list unexpected (code=%d): out=%q err=%q", code, out, errStr)
	}
}

func TestDryRunPreventsDiskMutations(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// 1. Dry-run on a brand-new uninitialized config must NOT even create ConfigDir or DocumentsDir.
	out, errStr, code := runTestCLI(t, cfg, "", "space:create", "name=Ghost", "--dry-run")
	if code != 0 || !strings.Contains(out, "[dry-run]") || !strings.Contains(out, "space.create") {
		t.Fatalf("dry-run space:create unexpected (code=%d): out=%q err=%q", code, out, errStr)
	}
	if _, err := os.Stat(cfg.ConfigDir); !os.IsNotExist(err) {
		t.Fatalf("expected ConfigDir to remain untouched during dry-run, stat err=%v", err)
	}
	if _, err := os.Stat(cfg.DocumentsDir); !os.IsNotExist(err) {
		t.Fatalf("expected DocumentsDir to remain untouched during dry-run, stat err=%v", err)
	}

	// 2. Initialize a real Space and verify dry-run on kv commands and flagset subcommands.
	spaceDir := filepath.Join(t.TempDir(), "notes")
	if _, errStr, code = runTestCLI(t, cfg, "", "space:create", "name=Notes", "root="+spaceDir); code != 0 {
		t.Fatalf("space:create Notes failed: %s", errStr)
	}
	if _, errStr, code = runTestCLI(t, cfg, "", "create", "path=Keep.md", "content=Original"); code != 0 {
		t.Fatalf("create Keep.md failed: %s", errStr)
	}

	// Bare `dry-run` + `json` on `create`.
	out, errStr, code = runTestCLI(t, cfg, "", "create", "path=NeverWritten.md", "content=Secret", "dry-run", "json")
	if code != 0 {
		t.Fatalf("create dry-run json failed (code=%d): %s", code, errStr)
	}
	var preview struct {
		OK     bool           `json:"ok"`
		DryRun bool           `json:"dryRun"`
		Action string         `json:"action"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil || !preview.OK || !preview.DryRun || preview.Action != "doc.create" {
		t.Fatalf("unexpected JSON dry-run preview: %s", out)
	}
	if _, err := os.Stat(filepath.Join(spaceDir, "NeverWritten.md")); !os.IsNotExist(err) {
		t.Fatalf("NeverWritten.md should not exist on disk")
	}

	// `--dry-run` on `delete` keeps existing file intact.
	if _, errStr, code = runTestCLI(t, cfg, "", "delete", "file=Keep.md", "--dry-run"); code != 0 {
		t.Fatalf("delete --dry-run failed: %s", errStr)
	}
	if _, err := os.Stat(filepath.Join(spaceDir, "Keep.md")); err != nil {
		t.Fatalf("Keep.md should still exist after delete --dry-run: %v", err)
	}

	// `--dry-run` on grouped `doc create` subcommand prevents write, whereas
	// `-content "--dry-run"` without the flag treats "--dry-run" as literal value.
	if _, errStr, code = runTestCLI(t, cfg, "", "doc", "create", "-path", "SubDry.md", "-content", "NoWrite", "--dry-run"); code != 0 {
		t.Fatalf("doc create --dry-run failed: %s", errStr)
	}
	if _, err := os.Stat(filepath.Join(spaceDir, "SubDry.md")); !os.IsNotExist(err) {
		t.Fatalf("SubDry.md should not exist after --dry-run")
	}

	if _, errStr, code = runTestCLI(t, cfg, "", "doc", "create", "-path", "LiteralFlagText.md", "-content", "--dry-run"); code != 0 {
		t.Fatalf("doc create with literal --dry-run content failed: %s", errStr)
	}
	raw, err := os.ReadFile(filepath.Join(spaceDir, "LiteralFlagText.md"))
	if err != nil || !strings.Contains(string(raw), "--dry-run") {
		t.Fatalf("expected literal --dry-run content on disk, err=%v raw=%q", err, string(raw))
	}
}

func TestRenameAndMoveRewritePathWikiLinks(t *testing.T) {
	cfg := newTestCLIConfig(t)
	workDir := filepath.Join(t.TempDir(), "work")
	otherDir := filepath.Join(t.TempDir(), "other")

	mustRun := func(args ...string) string {
		t.Helper()
		out, errStr, code := runTestCLI(t, cfg, "", args...)
		if code != 0 {
			t.Fatalf("cli %v failed (code=%d): %s", args, code, errStr)
		}
		return out
	}

	mustRun("space:create", "name=Work", "root="+workDir)
	mustRun("space:create", "name=Other", "root="+otherDir)

	// Other space has its own Notes/Ref.md; renaming Work's must NOT touch Other.
	mustRun("space=Other", "create", "path=Notes/Ref.md", "content=# Other Ref")
	mustRun("space=Other", "create", "path=Index.md", "content=Keep [[Notes/Ref]] and [[Ref]]")

	// 1. Rename with both path-based and title-based links (preserving heading & alias).
	mustRun("space=Work", "create", "path=Notes/Ref.md", "content=# Ref")
	mustRun("space=Work", "create", "path=Specs/Plan.md", "content=Links: [[Notes/Ref]], [[Notes/Ref.md#Intro|参考]], [[Ref#Top]]")
	mustRun("space=Work", "rename", "file=Notes/Ref.md", "name=RefV2.md")

	planAfterRename := mustRun("space=Work", "read", "file=Specs/Plan.md")
	for _, want := range []string{"[[Notes/RefV2]]", "[[Notes/RefV2.md#Intro|参考]]", "[[RefV2#Top]]"} {
		if !strings.Contains(planAfterRename, want) {
			t.Fatalf("after rename, Plan.md missing %q:\n%s", want, planAfterRename)
		}
	}
	otherIndex := mustRun("space=Other", "read", "file=Index.md")
	if !strings.Contains(otherIndex, "[[Notes/Ref]]") || !strings.Contains(otherIndex, "[[Ref]]") {
		t.Fatalf("Other space links should remain untouched:\n%s", otherIndex)
	}

	// 2. Move within the same space updates path-based links while keeping bare title links.
	mustRun("space=Work", "move", "file=Notes/RefV2.md", "to=Archive")
	planAfterMove := mustRun("space=Work", "read", "file=Specs/Plan.md")
	for _, want := range []string{"[[Archive/RefV2]]", "[[Archive/RefV2.md#Intro|参考]]", "[[RefV2#Top]]"} {
		if !strings.Contains(planAfterMove, want) {
			t.Fatalf("after move, Plan.md missing %q:\n%s", want, planAfterMove)
		}
	}

	// 3. Disambiguation: when two docs share the same title in the same space
	// (A/Dup.md and Z/Dup.md), renaming Z/Dup.md rewrites [[Z/Dup]] without
	// rewriting bare [[Dup]] (which resolves to A/Dup.md).
	mustRun("space=Work", "create", "path=A/Dup.md", "content=# Dup A")
	mustRun("space=Work", "create", "path=Z/Dup.md", "content=# Dup Z")
	mustRun("space=Work", "create", "path=Specs/Disambig.md", "content=Both [[Z/Dup]] and [[Dup]]")
	mustRun("space=Work", "rename", "file=Z/Dup.md", "name=DupZ2.md")

	disambig := mustRun("space=Work", "read", "file=Specs/Disambig.md")
	if !strings.Contains(disambig, "[[Z/DupZ2]]") || !strings.Contains(disambig, "[[Dup]]") {
		t.Fatalf("disambiguation rewrite mismatch:\n%s", disambig)
	}
}

func TestHeadlessDeleteIsolatesTrashUnderArcmdHome(t *testing.T) {
	base := t.TempDir()
	hostHome := filepath.Join(base, "host-home")
	arcmdHome := filepath.Join(base, "arcmd-home")
	spaceDir := filepath.Join(arcmdHome, "spaces", "Iso")
	if err := os.MkdirAll(hostHome, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", hostHome)
	t.Setenv("ARCMD_HOME", arcmdHome)

	cfg, err := ResolveConfig()
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "space:create", "name=Iso", "root="+spaceDir); code != 0 {
		t.Fatalf("space:create failed: %s", errStr)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "space=Iso", "create", "path=Secret.md", "content=keep out of host trash"); code != 0 {
		t.Fatalf("create failed: %s", errStr)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "space=Iso", "delete", "file=Secret.md"); code != 0 {
		t.Fatalf("delete failed: %s", errStr)
	}

	// Host OS Trash must remain untouched.
	if _, err := os.Stat(filepath.Join(hostHome, ".Trash")); !os.IsNotExist(err) {
		t.Fatalf("expected host ~/.Trash not to be created when ARCMD_HOME is set, stat err=%v", err)
	}
	// File must be safely moved inside $ARCMD_HOME/os-trash and restorable from ArcMD trashbin.
	if _, err := os.Stat(filepath.Join(arcmdHome, "os-trash", "Secret.md")); err != nil {
		t.Fatalf("expected deleted file in $ARCMD_HOME/os-trash/Secret.md: %v", err)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "trash:restore", "file=Secret.md"); code != 0 {
		t.Fatalf("trash:restore failed: %s", errStr)
	}
	if _, err := os.Stat(filepath.Join(spaceDir, "Secret.md")); err != nil {
		t.Fatalf("expected Secret.md restored: %v", err)
	}
}

func TestCLICtlCaseInsensitiveActionAndCommentEditSource(t *testing.T) {
	cfg := newTestCLIConfig(t)

	// Uppercase action name should match schema behavior and normalize to canonical action.
	out, errStr, code := runTestCLI(t, cfg, "", "ctl", "STATUS")
	if code != 0 {
		t.Fatalf("ctl STATUS failed (code=%d): %s", code, errStr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("ctl STATUS invalid JSON: %v\n%s", err, out)
	}
	if ok, _ := env["ok"].(bool); !ok {
		t.Fatalf("expected ok=true, got %+v", env)
	}

	// Create space/doc, add comment, edit via ctl doc.comments.edit, verify EditedSource == "cli".
	if _, errStr, code := runTestCLI(t, cfg, "", "space:create", "name=Notes"); code != 0 {
		t.Fatalf("space:create failed: %s", errStr)
	}
	if _, errStr, code := runTestCLI(t, cfg, "", "space=Notes", "create", "path=Doc.md", "content=hello world"); code != 0 {
		t.Fatalf("create failed: %s", errStr)
	}
	createOut, errStr, code := runTestCLI(t, cfg, "", "space=Notes", "ctl", "doc.comments.create", `{"path":"Doc.md","quote":"hello","body":"initial"}`)
	if code != 0 {
		t.Fatalf("ctl doc.comments.create failed: %s", errStr)
	}
	var createEnv struct {
		Result struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(createOut), &createEnv); err != nil {
		t.Fatalf("decode create comment: %v\n%s", err, createOut)
	}
	editPayload := fmt.Sprintf(`{"path":"Doc.md","threadId":%q,"body":"updated"}`, createEnv.Result.Thread.ID)
	editOut, errStr, code := runTestCLI(t, cfg, "", "space=Notes", "ctl", "doc.comments.edit", editPayload)
	if code != 0 {
		t.Fatalf("ctl doc.comments.edit failed: %s", errStr)
	}
	var editEnv struct {
		Result struct {
			Thread struct {
				Replies []struct {
					EditedSource string `json:"editedSource"`
				} `json:"replies"`
			} `json:"thread"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(editOut), &editEnv); err != nil {
		t.Fatalf("decode edit comment: %v\n%s", err, editOut)
	}
	if len(editEnv.Result.Thread.Replies) == 0 || editEnv.Result.Thread.Replies[0].EditedSource != "cli" {
		t.Fatalf("expected editedSource=\"cli\", got %+v", editEnv.Result.Thread.Replies)
	}
}
