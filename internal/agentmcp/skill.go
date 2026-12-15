package agentmcp

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// SkillTarget describes a local coding agent's skill directory on disk.
type SkillTarget struct {
	Agent     string
	RootDir   string
	SkillFile string
	Detected  bool
}

// ResolveBinaryCommand returns the CLI command path to embed in SKILL.md and
// MCP configs. It prefers "arcmd" when `arcmd` on PATH resolves to the running
// executable (surviving reinstalls/symlink moves), and falls back to "arcmd"
// when running from an ephemeral `go run` build cache, test binary, or macOS
// AppTranslocation path.
func ResolveBinaryCommand() string {
	exe, err := fsutil.Executable()
	if err != nil {
		return "arcmd"
	}
	return resolveBinaryCommand(exe, exec.LookPath, filepath.EvalSymlinks)
}

func resolveBinaryCommand(
	exe string,
	lookPath func(string) (string, error),
	evalSymlinks func(string) (string, error),
) string {
	resolved := resolveBinaryPath(exe)
	if resolved == "arcmd" || lookPath == nil {
		return resolved
	}
	lp, err := lookPath("arcmd")
	if err != nil || strings.TrimSpace(lp) == "" {
		return resolved
	}
	if sameBinaryPath(lp, resolved, evalSymlinks) || sameBinaryPath(lp, exe, evalSymlinks) {
		return "arcmd"
	}
	return resolved
}

func sameBinaryPath(a, b string, evalSymlinks func(string) (string, error)) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if ca == cb {
		return true
	}
	if evalSymlinks != nil {
		if ra, errA := evalSymlinks(ca); errA == nil {
			ca = filepath.Clean(ra)
		}
		if rb, errB := evalSymlinks(cb); errB == nil {
			cb = filepath.Clean(rb)
		}
	}
	return ca == cb
}

func resolveBinaryPath(exe string) string {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return "arcmd"
	}
	slash := filepath.ToSlash(exe)
	if strings.Contains(slash, "go-build") ||
		strings.Contains(slash, "/AppTranslocation/") ||
		strings.HasSuffix(slash, ".test") ||
		strings.HasSuffix(slash, ".test.exe") {
		return "arcmd"
	}
	base := filepath.Base(exe)
	companion := "arcmd-cli"
	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		companion = "arcmd-cli.exe"
	}
	if !strings.EqualFold(base, companion) {
		cand := filepath.Join(filepath.Dir(exe), companion)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return exe
}

// MCPConfigJSON returns a ready-to-paste mcpServers JSON configuration for
// Claude Desktop, Cursor, Windsurf, Antigravity, and other MCP hosts.
func MCPConfigJSON(binPath string) string {
	binPath = strings.TrimSpace(binPath)
	if binPath == "" {
		binPath = "arcmd"
	}
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"arcmd": map[string]any{
				"command": binPath,
				"args":    []string{"mcp"},
			},
		},
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	return string(raw) + "\n"
}

// DetectSkillTargets checks standard local coding agent configuration folders
// under homeDir and reports where the ArcMD SKILL.md can be installed.
func DetectSkillTargets(homeDir string) []SkillTarget {
	homeDir = strings.TrimSpace(homeDir)
	if homeDir == "" {
		return nil
	}
	candidates := []struct {
		agent string
		root  string
		skill string
	}{
		{"Claude Code", filepath.Join(homeDir, ".claude"), filepath.Join(homeDir, ".claude", "skills", "arcmd", "SKILL.md")},
		{"Codex", filepath.Join(homeDir, ".codex"), filepath.Join(homeDir, ".codex", "skills", "arcmd", "SKILL.md")},
		{"Cursor", filepath.Join(homeDir, ".cursor"), filepath.Join(homeDir, ".cursor", "skills", "arcmd", "SKILL.md")},
		{"Antigravity", filepath.Join(homeDir, ".gemini", "config"), filepath.Join(homeDir, ".gemini", "config", "skills", "arcmd", "SKILL.md")},
		{"Agents", filepath.Join(homeDir, ".agents"), filepath.Join(homeDir, ".agents", "skills", "arcmd", "SKILL.md")},
	}
	out := make([]SkillTarget, 0, len(candidates))
	for _, c := range candidates {
		info, err := os.Stat(c.root)
		out = append(out, SkillTarget{
			Agent:     c.agent,
			RootDir:   c.root,
			SkillFile: c.skill,
			Detected:  err == nil && info.IsDir(),
		})
	}
	return out
}

// InstallSkills writes ArcMD's SKILL.md into every detected local agent skill
// directory under homeDir. When no agent directory exists yet, it installs to
// ~/.agents/skills/arcmd/SKILL.md as the universal fallback.
func InstallSkills(homeDir, binPath string) ([]string, error) {
	targets := DetectSkillTargets(homeDir)
	if len(targets) == 0 {
		return nil, fmt.Errorf("home directory is empty")
	}
	content := []byte(SkillMarkdown(binPath))
	var installed []string
	for _, t := range targets {
		if !t.Detected {
			continue
		}
		if err := fsutil.WriteFileAtomic(t.SkillFile, content, 0o644); err != nil {
			return installed, err
		}
		installed = append(installed, t.SkillFile)
	}
	if len(installed) == 0 {
		fallback := filepath.Join(homeDir, ".agents", "skills", "arcmd", "SKILL.md")
		if err := fsutil.WriteFileAtomic(fallback, content, 0o644); err != nil {
			return nil, err
		}
		installed = append(installed, fallback)
	}
	return installed, nil
}

// InstallSkillToDir writes SKILL.md inside targetDir (creating arcmd/SKILL.md
// unless targetDir is already named "arcmd" or ends with SKILL.md).
func InstallSkillToDir(targetDir, binPath string) (string, error) {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return "", fmt.Errorf("target directory is empty")
	}
	dest := targetDir
	switch {
	case strings.EqualFold(filepath.Base(dest), "SKILL.md"):
	case strings.EqualFold(filepath.Base(dest), "arcmd"):
		dest = filepath.Join(dest, "SKILL.md")
	default:
		dest = filepath.Join(dest, "arcmd", "SKILL.md")
	}
	if err := fsutil.WriteFileAtomic(dest, []byte(SkillMarkdown(binPath)), 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

// SkillMarkdown renders the complete SKILL.md file teaching local AI agents
// how to operate ArcMD Spaces, documents, rich annotations, whiteboards, and databases.
func skillFallbackCandidates(binPath string) string {
	cands := []string{
		`"$HOME/.local/bin/arcmd"`,
		`"$HOME/.local/opt/arcmd/arcmd"`,
		`/opt/arcmd/arcmd`,
	}
	trimmed := strings.TrimSpace(binPath)
	if trimmed != "" && !strings.EqualFold(trimmed, "arcmd") && !strings.EqualFold(trimmed, "arcmd.exe") {
		clean := filepath.ToSlash(filepath.Clean(trimmed))
		if clean != "/opt/arcmd/arcmd" &&
			!strings.HasSuffix(clean, "/.local/bin/arcmd") &&
			!strings.HasSuffix(clean, "/.local/opt/arcmd/arcmd") {
			quoted := trimmed
			if strings.ContainsAny(quoted, " \t'\"\\") {
				quoted = `"` + strings.ReplaceAll(quoted, `"`, `\"`) + `"`
			}
			cands = append(cands, quoted)
		}
	}
	return strings.Join(cands, " ")
}

func SkillMarkdown(binPath string) string {
	cands := skillFallbackCandidates(binPath)
	var b strings.Builder
	b.WriteString(`---
name: arcmd
description: Operate the user's local ArcMD app, Spaces, rich Markdown notes, hand-drawn Excalidraw whiteboards (.excalidraw.svg), and multi-view databases (.db.md). Activate whenever the user mentions ArcMD, asks to manage Spaces, or wants to read, create, edit, highlight, annotate, draw whiteboards, or manage databases in ArcMD.
---

# Operating ArcMD

ArcMD is a native rich-document workspace. When the ArcMD desktop app is open, CLI and MCP commands automatically synchronize with the live window over local IPC (updating the sidebar, switching Spaces, preserving ` + "`⌘Z`" + ` undo on open documents, and avoiding file conflicts). When the desktop app is closed, the exact same commands operate safely on disk.

If the ` + "`arcmd`" + ` MCP server is connected in your environment, prefer its structured MCP tools (` + "`space_*`" + `, ` + "`doc_*`" + ` including ` + "`doc_daily`" + `, ` + "`doc_tasks`" + `, ` + "`doc_graph`" + `, ` + "`doc_properties`" + `, ` + "`doc_history_export`" + `, plus ` + "`whiteboard_write`" + `, ` + "`database_*`" + `). Otherwise run the CLI commands below (add ` + "`json`" + ` / ` + "`-json`" + ` whenever you want machine-readable JSON output).

## 1. Quick CLI Reference

### Binary Resolution
Do not hardcode an absolute install path like ` + "`/opt/arcmd/arcmd`" + `. Prefer ` + "`arcmd`" + ` directly on ` + "`PATH`" + ` (e.g. ` + "`~/.local/bin/arcmd`" + `), falling back to standard install locations only when ` + "`command -v arcmd`" + ` is empty (when not on ` + "`PATH`" + `, invoke ` + "`\"$ARCMD_BIN\"`" + `):
` + "```sh" + `
ARCMD_BIN="$(command -v arcmd 2>/dev/null || true)"
if [ -z "$ARCMD_BIN" ]; then
  for cand in ` + cands + `; do
    [ -x "$cand" ] && { ARCMD_BIN="$cand"; break; }
  done
fi
[ -x "$ARCMD_BIN" ] || { echo "arcmd binary not found" >&2; exit 1; }
` + "```" + `

ArcMD also supports Obsidian-style ` + "`key=value`" + ` syntax (` + "`arcmd [space=\"Name\"] <command> [key=value ...] [flags]`" + `, bare flags like ` + "`json`" + ` / ` + "`open`" + ` / ` + "`todo`" + ` / ` + "`counts`" + `, plus interactive TUI via ` + "`arcmd shell`" + `):
` + "```sh" + `
arcmd help                                         # Categorized command overview (or: help <command>)
arcmd schema [command]                             # Machine-readable JSON parameter schema for AI agents
arcmd version                                      # Version, runtime, live/offline mode
arcmd spaces                                       # List Spaces (* marks active)
arcmd space="研发规范" files kind=markdown          # List Markdown docs in a Space
arcmd daily:append content="- [ ] 评审架构方案" open # Append to today's Daily Note
arcmd tasks todo                                   # List incomplete checklist tasks
arcmd task file="Q4 规划.md" line=12 done           # Mark a checklist item done
arcmd tags counts                                  # List #tags with counts
arcmd backlinks file="架构设计.md"                  # Incoming backlinks & snippets
arcmd unresolved                                   # Broken [[wikilinks]]
arcmd orphans                                      # Notes with zero backlinks
arcmd property:set file="Q4 规划.md" name=status value=active
arcmd move file="草稿.md" to="归档" --dry-run       # Preview any mutating command without modifying files
arcmd ctl doc.comments.list '{"path":"Q4 规划.md"}' # Low-level control bus escape hatch (ctl --list)
arcmd history:diff file="Q4 规划.md"                # Unified diff vs latest snapshot
arcmd export file="Q4 规划.md" format=pdf out="/tmp/q4.pdf"
arcmd cli status                                   # Check/manage PATH registration (cli install|uninstall)
arcmd completion zsh                               # Generate zsh / bash / fish completions
` + "```" + `

### Status & Spaces
` + "```sh" + `
arcmd status -json
arcmd space list -json
arcmd space create -name "研发规范" -icon "🛠️" -color "#245BDB" -switch
arcmd space switch "研发规范"
arcmd space update -space "研发规范" -appearance dark -attachments "assets"
arcmd space remove "旧空间"   # Removes from ArcMD list only; physical folder stays untouched
` + "```" + `

### Documents (List, Search, Read, Create, Edit, Organize, Safe Trash)
` + "```sh" + `
arcmd doc list -space "研发规范" -json
arcmd doc search -space "研发规范" "延迟优化"
arcmd doc read -space "研发规范" -lines "架构设计.md"
arcmd doc create -space "研发规范" -title "Q4 规划" -icon "🎯" -cover "gradient:dawn" -open -stdin <<'EOF'
# Q4 规划

> [!IMPORTANT]
> <span data-emoji="🚀"></span>本季度核心目标是完成 <mark>本地 Agent 深度协同</mark>。
EOF

# Edit modes: replace | patch | append | prepend | frontmatter
arcmd doc edit -space "研发规范" -mode append -heading "## 待办" "Q4 规划.md" -stdin <<'EOF'
- [ ] 完成 <span style="border-bottom:1.5px solid #D83931" data-mark="circle" data-mark-color="red">MCP 与 CLI 双通道验证</span>
EOF

arcmd doc edit -space "研发规范" -mode patch -old "待确认" -new "已排期" "Q4 规划.md"
arcmd doc organize -space "研发规范" -op pin "Q4 规划.md"
arcmd doc organize -space "研发规范" -op move -to-dir "归档" "旧方案.md"
arcmd doc delete -space "研发规范" "草稿.md"     # Moves to OS Trash + 30-day ArcMD Recently Deleted backup
arcmd doc trash-list
arcmd doc restore -id "<trashID>"
` + "```" + `

### Hand-Drawn Excalidraw Whiteboards (` + "`.excalidraw.svg`" + `)
Never hand-craft base64 SVG metadata. Let ArcMD synthesize Rough hand-drawn strokes and connector bindings from Mermaid or declarative JSON, and optionally embed right into a document:
` + "```sh" + `
# 1) Convert Mermaid flowchart/sequenceDiagram into an editable hand-drawn whiteboard + embed into a doc:
arcmd board write -space "研发规范" -path "assets/agent-flow.excalidraw.svg" -embed "Q4 规划.md" -caption "Agent 调用链路" -mermaid <<'EOF'
flowchart LR
  A[本地 Agent] -->|MCP / CLI| B{ArcMD 控制层}
  B -->|实时 IPC| C([桌面端窗口])
  B -->|离线回退| D[(本地 Vault)]
EOF

# 2) Or pass declarative JSON elements (auto-sizes boxes and snaps "from" -> "to" arrows):
arcmd board write -space "研发规范" -path "路线图.excalidraw.svg" -elements-stdin <<'EOF'
[
  {"id": "n1", "type": "rectangle", "text": "需求调研", "color": "blue"},
  {"id": "n2", "type": "diamond", "text": "架构评审", "color": "orange"},
  {"id": "n3", "type": "stadium", "text": "正式发布", "color": "green"},
  {"id": "n4", "type": "note", "text": "支持 ⌘Z 撤销与深浅纸面自适应"},
  {"type": "arrow", "from": "n1", "to": "n2", "text": "输出方案"},
  {"type": "arrow", "from": "n2", "to": "n3", "text": "通过", "color": "green"}
]
EOF
` + "```" + `

### Amphibious Multi-View Databases (` + "`.db.md`" + `)
Always use ` + "`arcmd db`" + ` (or ` + "`database_schema`" + ` / ` + "`database_records`" + `) so schema JSON, formula/rollup evaluation, backing ` + "`.md`" + ` frontmatter, and GFM snapshot tables stay in sync:
` + "```sh" + `
# Create a database with typed properties, views, and initial records from JSON:
arcmd db create -space "研发规范" -path "任务看板.db.md" -spec-stdin <<'EOF'
{
  "title": "任务看板",
  "icon": "📋",
  "sourceType": "folder",
  "properties": [
    {"name": "状态", "type": "status"},
    {"name": "优先级", "type": "select", "options": [{"name": "P0", "color": "red"}, {"name": "P1", "color": "orange"}, {"name": "P2", "color": "blue"}]},
    {"name": "负责人", "type": "person"},
    {"name": "截止日期", "type": "date"},
    {"name": "进度", "type": "number", "number": {"format": "percent", "showAs": "bar", "barColor": "green"}},
    {"name": "健康度", "type": "formula", "formula": {"expression": "if(prop(\"进度\") >= 1, \"✅ 完成\", \"🚀 推进中\")"}}
  ],
  "views": [
    {"name": "全部任务", "type": "table"},
    {"name": "状态看板", "type": "board", "groupBy": "状态"},
    {"name": "排期甘特", "type": "timeline", "startProp": "截止日期"}
  ],
  "records": [
    {"title": "接入 MCP Server", "fields": {"状态": "进行中", "优先级": "P0", "进度": 0.8, "截止日期": "2026-12-01"}, "body": "# 接入 MCP Server\n\n支持 stdio JSON-RPC 调用。"}
  ]
}
EOF

arcmd db query -space "研发规范" -db "任务看板.db.md" -json
arcmd db add-record -space "研发规范" -db "任务看板.db.md" -title "补充单元测试" -fields '{"状态":"未开始","优先级":"P1","进度":0.2}'
arcmd db update-record -space "研发规范" -db "任务看板.db.md" -record "接入 MCP Server" -fields '{"进度":1}'
arcmd db embed -space "研发规范" -db "任务看板.db.md" -view "状态看板" -doc "Q4 规划.md"
` + "```" + `

---

`)
	b.WriteString(FormatGuide("all"))
	b.WriteByte('\n')
	return b.String()
}
