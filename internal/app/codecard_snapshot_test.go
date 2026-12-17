package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

const codeCardShowcaseSample = `# Ray.so 代码卡片与折叠交互

优雅的窗口顶栏、柔和语法高亮与顺滑折叠动画，在浅色与深色纸面上保持安静克制。

` + "```go\n// Render a native Ray.so-style code card at 120Hz\npackage codecard\n\nconst DefaultRadius = 12\n\nfunc BuildCard(lang string, lines int) (string, bool) {\n\tif lines <= 0 {\n\t\treturn \"\", false\n\t}\n\treturn fmt.Sprintf(\"%s (%d lines)\", lang, lines), true\n}\n```" + `

` + "```python\n@dataclass(frozen=True)\nclass ThemePalette:\n    name: str = \"raycast-dark\"\n    contrast: float = 13.8\n    enabled: bool = True\n```" + `

` + "```typescript\nexport async function fetchWorkspaceSummary(spaceId: string): Promise<WorkspaceStats> {\n  const response = await client.get(`/spaces/${spaceId}/stats`);\n  return { ok: true, count: response.items.length };\n}\n```" + `

折叠代码块仅收起自身内容，下方的正文段落始终清晰可见。
`

func TestCodeCardSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Ray.so code card snapshots")

	for _, tc := range []struct {
		name    string
		dark    bool
		compact bool
	}{
		{name: "codecard-showcase-light", dark: false, compact: false},
		{name: "codecard-showcase-dark", dark: true, compact: false},
		{name: "codecard-compact-light", dark: false, compact: true},
		{name: "codecard-compact-dark", dark: true, compact: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			a.prefs.OutlineClosed = true

			sample := codeCardShowcaseSample
			if tc.compact {
				var tallLines []string
				for i := 1; i <= 22; i++ {
					tallLines = append(tallLines, fmt.Sprintf("\tpipeline.RegisterStep(%d, \"stage_%02d\", true)", i, i))
				}
				sample = "# 长代码块高度收起与展开\n\n超出最大高度阈值时，底部呈现柔和渐变遮罩与一键展开胶囊按钮。\n\n```go\nfunc registerDefaultPipeline(pipeline *Pipeline) {\n" +
					strings.Join(tallLines, "\n") +
					"\n}\n```\n\n```rust\npub fn checksum(input: &[u8]) -> u32 {\n    input.iter().fold(0u32, |acc, &b| acc.wrapping_mul(31).wrapping_add(b as u32))\n}\n```\n\n下方正文段落在代码块折叠或限高时保持自然排版间距。\n"
				a.prefs.CodeMaxHeight = 200
			}

			doc := editor.ImportMarkdown(sample)
			encoded, err := doc.Encode()
			if err != nil {
				t.Fatal(err)
			}
			if err := vault.Write(root(a), "CodeCard.arcmd", encoded); err != nil {
				t.Fatal(err)
			}
			a.refreshTree()
			a.open("CodeCard.arcmd")

			tt.Resize(1280, 820)
			tt.SetDark(tc.dark)
			for range 4 {
				tt.Frame()
			}

			ed := a.doc.ed
			// Fold the last code block to showcase the collapsed single-line preview + line badge.
			var codeIDs []string
			for _, b := range ed.Doc.Blocks {
				if b.Kind == "code" {
					codeIDs = append(codeIDs, b.ID)
				}
			}
			if len(codeIDs) >= 2 {
				ed.ToggleCodeFold(codeIDs[len(codeIDs)-1])
			}
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			tt.Frame()

			if tc.compact {
				s := a.qaSession(a.state.ActiveSpace().ID)
				turn := &qaTurn{
					question: "这段流水线注册逻辑怎么调用？",
					answer: "可以通过 `RegisterStep` 按阶段注册并执行流水线：\n\n" +
						"```go\nfunc runPipeline(p *Pipeline) {\n    registerDefaultPipeline(p)\n    p.ExecuteAll()\n}\n```\n\n" +
						"辅助校验函数如下：\n\n" +
						"```python\ndef verify_checksum(data: bytes) -> bool:\n    return len(data) > 0\n```",
				}
				s.turns = []*qaTurn{turn}
				a.toggleQA()
				tt.Frame()
				tt.Advance(slide)
				tt.Frame()
				codeIdx := 0
				for i := range turn.view.blocks {
					if turn.view.blocks[i].kind == qaCodeBlock {
						if codeIdx == 1 {
							qaCodeStateFor(&turn.view.blocks[i]).folded = true
						}
						codeIdx++
					}
				}
				tt.Frame()
			}

			// Hover the first code card (computed after any Q&A panel layout settles)
			// so its window dots warm to coral/amber/emerald and header action pills appear.
			if bounds, ok := tt.Find("文档"); ok {
				tt.MoveTo(ui.Point{X: bounds.X + ed.Padding() + 120, Y: bounds.Y + 205})
				tt.Frame()
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
			}

			savePNG(t, filepath.Join(dir, tc.name+".png"), tt)
		})
	}
}

// TestHDLCodeCardSnapshot renders the editor's actual Markdown code cards.
func TestHDLCodeCardSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render HDL code cards")
	const sample = "# HDL syntax highlighting\n\n" +
		"\x60\x60\x60verilog\nmodule counter(input wire clk, output reg [7:0] q);\n  initial q = 8'h00;\n  always @(posedge clk) q <= q + 8'd1;\nendmodule\n\x60\x60\x60\n\n" +
		"\x60\x60\x60systemverilog\nlogic clk, req, ack;\nassert property (@(posedge clk) req |-> ##1 ack);\n\x60\x60\x60\n\n" +
		"\x60\x60\x60uvm\nimport uvm_pkg::*;\nclass smoke_test extends uvm_test;\n  \x60uvm_component_utils(smoke_test)\n  task run_phase(uvm_phase phase);\n    \x60uvm_info(\"SMOKE\", \"Running\", UVM_LOW)\n  endtask\nendclass\n\x60\x60\x60\n"

	a, tt := newTestApp(t)
	a.prefs.OutlineClosed = true
	d := editor.ImportMarkdown(sample)
	encoded, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Write(root(a), "HDL.arcmd", encoded); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("HDL.arcmd")
	tt.Resize(1200, 970)
	for range 4 {
		tt.Frame()
	}
	savePNG(t, filepath.Join(dir, "arcmd-hdl.png"), tt)
}
