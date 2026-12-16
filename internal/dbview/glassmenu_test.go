package dbview_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/egoist/mygo/ui"
)

func TestGlassMenuDatabaseColumnGapDangerAndBoardColors(t *testing.T) {
	st := buildTestStore(t)
	if err := st.AddView(dbview.NewViewConfig(database.ViewBoard, "看板", st.Database()), false); err != nil {
		t.Fatal(err)
	}
	_, tt, _, _, _ := makeTesterWithOptions(t, st, nil)

	// 1. Table view: right-click "状态" column header -> hover "修改属性类型" submenu -> verify ~4 DIP gap.
	colR, ok := tt.Find("状态")
	if !ok {
		t.Fatalf("missing 状态 column header; texts=%q", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: colR.X + colR.W/2, Y: colR.Y + colR.H/2})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	typeR, ok := tt.Find("修改属性类型")
	if !ok {
		t.Fatalf("missing 修改属性类型 in column menu; texts=%q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: typeR.X + typeR.W/2, Y: typeR.Y + typeR.H/2})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	numR, ok := tt.Find("数字")
	if !ok {
		t.Fatalf("hovering 修改属性类型 did not open property type submenu; texts=%q", tt.Texts())
	}
	mainRight := typeR.X + typeR.W + 7
	subLeft := numR.X - 7
	if gap := subLeft - mainRight; gap < 2.5 || gap > 5.5 {
		t.Fatalf("db column submenu gap = %.2f DIP (mainRight=%.1f subLeft=%.1f); want ~4 DIP", gap, mainRight, subLeft)
	}

	// Hover "删除属性" -> verify red capsule fill.
	delR, ok := tt.Find("删除属性")
	if !ok {
		t.Fatal("missing 删除属性 in column menu")
	}
	tt.MoveTo(ui.Point{X: delR.X + delR.W/2, Y: delR.Y + delR.H/2})
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	img := tt.Image()
	redCount := 0
	for y := int(delR.Y) + 4; y < int(delR.Y+delR.H)-4; y++ {
		for x := int(delR.X) + 4; x < int(delR.X+delR.W)-4; x++ {
			c := img.RGBAAt(x, y)
			if c.R >= 180 && c.G <= 85 && c.B <= 85 {
				redCount++
			}
		}
	}
	if redCount < 24 {
		t.Fatalf("hovered 删除属性 did not render crisp red capsule (redPixels=%d)", redCount)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 2. Board view: open column menu -> hover "更改颜色" -> verify localized Chinese color names (NOT raw keys).
	if err := tt.Click("看板"); err != nil {
		t.Fatalf("switch to 看板: %v", err)
	}
	tt.Frame()
	if hdrR, ok := tt.Find("未开始"); ok {
		tt.MoveTo(ui.Point{X: hdrR.X + hdrR.W/2, Y: hdrR.Y + hdrR.H/2})
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click("列菜单: 未开始"); err != nil {
		t.Fatalf("open kanban column menu: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	chgR, ok := tt.Find("更改颜色")
	if !ok {
		t.Fatalf("missing 更改颜色 in kanban column menu; texts=%q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: chgR.X + chgR.W/2, Y: chgR.Y + chgR.H/2})
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"默认", "灰色", "红色", "蓝色"} {
		if !tt.HasText(want) {
			t.Fatalf("kanban color submenu missing localized %q; texts=%q", want, tt.Texts())
		}
	}
	for _, raw := range []string{"default", "gray", "brown", "orange"} {
		if tt.HasText(raw) {
			t.Fatalf("kanban color submenu still shows untranslated raw key %q; texts=%q", raw, tt.Texts())
		}
	}

	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "glass-menu-kanban-color-light.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGlassMenuDatabaseSlidingPillReduceMotion(t *testing.T) {
	st := buildTestStore(t)
	_, tt, _, _, _ := makeTesterWithOptions(t, st, nil)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	colR, ok := tt.Find("状态")
	if !ok {
		t.Fatalf("missing 状态 column header; texts=%q", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: colR.X + colR.W/2, Y: colR.Y + colR.H/2})
	tt.Frame()

	delR, ok := tt.Find("删除属性")
	if !ok {
		t.Fatal("missing 删除属性 in column menu")
	}
	// Under ReduceMotion, hovering 删除属性 snaps immediately to red without advancing time.
	tt.MoveTo(ui.Point{X: delR.X + delR.W/2, Y: delR.Y + delR.H/2})
	tt.Frame()
	img := tt.Image()
	redCount := 0
	for y := int(delR.Y) + 4; y < int(delR.Y+delR.H)-4; y++ {
		for x := int(delR.X) + 4; x < int(delR.X+delR.W)-4; x++ {
			c := img.RGBAAt(x, y)
			if c.R >= 180 && c.G <= 85 && c.B <= 85 {
				redCount++
			}
		}
	}
	if redCount < 24 {
		t.Fatalf("ReduceMotion hovered 删除属性 should snap immediately to red capsule (redPixels=%d)", redCount)
	}
}

func TestGlassMenuDatabaseOpaqueUnderReduceTransparency(t *testing.T) {
	st := buildTestStore(t)
	_, tt, _, _, _ := makeTesterWithOptions(t, st, nil)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true, ReduceMotion: true})
	tt.Frame()

	colR, ok := tt.Find("状态")
	if !ok {
		t.Fatalf("missing 状态 column header; texts=%q", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: colR.X + colR.W/2, Y: colR.Y + colR.H/2})
	tt.Frame()

	row1, ok := tt.Find("修改属性类型")
	if !ok {
		t.Fatalf("missing 修改属性类型 in column menu; texts=%q", tt.Texts())
	}
	// Sample pixels across the 2px gap directly below the first menu row,
	// which overlaps table borders/cells behind the panel: under
	// ReduceTransparency, the menu background must be solid opaque white.
	img := tt.Image()
	gapY := int(row1.Y + row1.H + 1)
	for x := int(row1.X) + 8; x < int(row1.X+row1.W)-8; x += 6 {
		px := img.RGBAAt(x, gapY)
		if px.R != 255 || px.G != 255 || px.B != 255 || px.A != 255 {
			t.Fatalf("dbview column menu leaked underlying table at (%d,%d): rgba(%d,%d,%d,%d), want opaque white",
				x, gapY, px.R, px.G, px.B, px.A)
		}
	}
}
