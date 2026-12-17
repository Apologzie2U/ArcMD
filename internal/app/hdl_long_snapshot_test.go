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

func longHDLSnapshotCode(tag string) string {
	long := strings.Repeat("0123456789_ABCDEFGHIJ_", 11) + "RIGHT_EDGE"
	var out strings.Builder
	switch tag {
	case "verilog":
		fmt.Fprintf(&out, "module pipeline(input wire clk, input wire rst_n);\n  reg [31:0] stage [0:135];\n  localparam LABEL = %q;\n  // A bank of pipeline stages\n  always @(posedge clk) begin\n", long)
		for i := range 136 {
			fmt.Fprintf(&out, "    stage[%3d] <= rst_n ? 32'h%08X : 32'd0;\n", i, i*2971)
		}
		out.WriteString("  end\n  initial $display(\"VERILOG_END\");\nendmodule")
	case "systemverilog":
		fmt.Fprintf(&out, "module pipeline_checks(input logic clk, rst_n);\n  logic [135:0] req, ack;\n  localparam string LABEL = %q;\n  // Requests must be acknowledged in the next cycle.\n", long)
		for i := range 136 {
			fmt.Fprintf(&out, "  check_%03d: assert property (@(posedge clk) disable iff (!rst_n) req[%d] |=> ack[%d]);\n", i, i, i)
		}
		out.WriteString("  final $display(\"SYSTEMVERILOG_END\");\nendmodule")
	case "uvm":
		fmt.Fprintf(&out, "import uvm_pkg::*;\nclass smoke_test extends uvm_test;\n  localparam string LABEL = %q;\n  \x60uvm_component_utils(smoke_test)\n  task run_phase(uvm_phase phase);\n    phase.raise_objection(this);\n", long)
		for i := range 136 {
			fmt.Fprintf(&out, "    \x60uvm_info(\"SMOKE\", $sformatf(\"checked item %03d: %%s\", LABEL), UVM_LOW)\n", i)
		}
		out.WriteString("    \x60uvm_info(\"SMOKE\", \"UVM_END\", UVM_NONE)\n    phase.drop_objection(this);\n  endtask\nendclass")
	}
	return out.String()
}

func TestHDLLongCodeSnapshots(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render long HDL code cards")
	for i, tag := range []string{"verilog", "systemverilog", "uvm"} {
		t.Run(tag, func(t *testing.T) {
			code := longHDLSnapshotCode(tag)
			lineCount := strings.Count(code, "\n") + 1
			if lineCount < 140 || len(strings.Split(code, "\n")[2]) < 250 {
				t.Fatal("fixture must cover both height and width overflow")
			}
			makeApp := func(dark bool, height float32) (*editor.Editor, *ui.Tester, string) {
				t.Helper()
				a, tt := newTestApp(t)
				a.prefs.OutlineClosed = true
				a.prefs.CodeMaxHeight = height
				sample := fmt.Sprintf("# %s · %d lines\n\n\x60\x60\x60%s\n%s\n\x60\x60\x60\n\nEnd of sample.\n", editor.CodeLanguageLabel(tag), lineCount, tag, code)
				d := editor.ImportMarkdown(sample)
				var id string
				for _, b := range d.Blocks {
					if b.Kind == "code" {
						id = b.ID
					}
				}
				if id == "" || !strings.Contains(editor.ExportMarkdown(d), code) {
					t.Fatal("import/export did not preserve long code")
				}
				encoded, err := d.Encode()
				if err != nil {
					t.Fatal(err)
				}
				if err := vault.Write(root(a), "HDL-Long.arcmd", encoded); err != nil {
					t.Fatal(err)
				}
				a.refreshTree()
				a.open("HDL-Long.arcmd")
				tt.Resize(1260, 780)
				tt.SetDark(dark)
				for range 4 {
					tt.Frame()
				}
				return a.doc.ed, tt, id
			}
			save := func(n int, name string, tt *ui.Tester) {
				t.Helper()
				savePNG(t, filepath.Join(dir, fmt.Sprintf("%02d-%s-%s.png", i*4+n, tag, name)), tt)
			}
			ed, tt, id := makeApp(false, 320)
			if !ed.IsCodeCompact(id) {
				t.Fatal("expected height cap with long code")
			}
			save(1, "light-wrapped-top", tt)
			tt.ClickAt(ui.Point{X: 741, Y: 562})
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			_, maxY, _, _, _ := ed.ScrollMetrics()
			if ed.IsCodeCompact(id) || maxY < 1000 {
				t.Fatalf("long block did not expand (max=%.1f)", maxY)
			}
			ed.SetScrollYImmediate(maxY)
			tt.Frame()
			y, _, _, _, _ := ed.ScrollMetrics()
			if y < maxY-2 {
				t.Fatalf("document did not scroll to the end: %.1f / %.1f", y, maxY)
			}
			save(2, "light-expanded-end", tt)

			dark, dt, darkID := makeApp(true, 320)
			dark.ToggleCodeWrap(darkID)
			dt.Resize(1261, 780)
			dt.Frame()
			bounds, found := dt.Find("文档")
			if !found {
				t.Fatal("document surface not found")
			}
			mouse := ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + 265}
			dt.Wheel(mouse, 1800, 0, false, 0)
			dt.Frame()
			save(3, "dark-horizontal-scroll", dt)
			dt.ClickAt(ui.Point{X: 407, Y: 190})
			dt.Frame()
			dt.Advance(500 * time.Millisecond)
			dt.Frame()
			for _, b := range dark.Doc.Blocks {
				if b.ID == darkID && !b.Folded {
					t.Fatal("code card did not fold")
				}
			}
			save(4, "dark-folded", dt)
		})
	}
}
