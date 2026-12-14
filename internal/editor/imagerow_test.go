package editor

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testPhotoBitmap(w, h int, topCol, botCol color.RGBA, accent color.RGBA) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		t := float64(y) / float64(max(1, h-1))
		r := uint8(float64(topCol.R)*(1-t) + float64(botCol.R)*t)
		g := uint8(float64(topCol.G)*(1-t) + float64(botCol.G)*t)
		b := uint8(float64(topCol.B)*(1-t) + float64(botCol.B)*t)
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	cx, cy := w*2/3, h/3
	rad := min(w, h) / 6
	for y := max(0, cy-rad); y < min(h, cy+rad); y++ {
		for x := max(0, cx-rad); x < min(w, cx+rad); x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= rad*rad {
				img.SetRGBA(x, y, accent)
			}
		}
	}
	return ui.NewBitmap(img)
}

func makeGalleryTester(md string, dark bool) (*Editor, *ui.Tester) {
	bmpWide := testPhotoBitmap(480, 270, color.RGBA{R: 245, G: 138, B: 92, A: 255}, color.RGBA{R: 58, G: 44, B: 88, A: 255}, color.RGBA{R: 253, G: 224, B: 132, A: 255})
	bmpTall := testPhotoBitmap(270, 360, color.RGBA{R: 56, G: 148, B: 168, A: 255}, color.RGBA{R: 26, G: 66, B: 74, A: 255}, color.RGBA{R: 214, G: 245, B: 238, A: 255})
	bmpSquare := testPhotoBitmap(320, 320, color.RGBA{R: 99, G: 102, B: 241, A: 255}, color.RGBA{R: 49, G: 46, B: 129, A: 255}, color.RGBA{R: 248, G: 189, B: 214, A: 255})

	e := New(md)
	theme := ui.LightTheme()
	if dark {
		theme = ui.DarkTheme()
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Background)).Children(func() {
			View(e, Options{
				Width:  c.Size().Get().Width,
				Column: 680,
				Theme:  theme,
				LoadImage: func(src string) ImageResource {
					switch src {
					case "wide.png", "assets/wide.png":
						return ImageResource{Bitmap: bmpWide, Width: 480, Height: 270, Local: true}
					case "tall.png", "assets/tall.png":
						return ImageResource{Bitmap: bmpTall, Width: 270, Height: 360, Local: true}
					case "square.png", "assets/square.png":
						return ImageResource{Bitmap: bmpSquare, Width: 320, Height: 320, Local: true}
					default:
						return ImageResource{Bitmap: bmpWide, Width: 480, Height: 270, Local: true}
					}
				},
			})
		})
	}, 960, 760)
	tt.Frame()
	return e, tt
}

func rowPictureURLs(b *document.Block) []string {
	var out []string
	for _, col := range b.Children {
		if len(col.Children) > 0 {
			out = append(out, col.Children[0].URL)
		}
	}
	return out
}

func TestImageRowEqualHeightLayoutAndSeamResize(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![square](square.png)\n"
	e, tt := makeGalleryTester(md, false)

	ids := []string{e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID}
	if !e.Engine.MergeBlocksIntoColumns(ids) {
		t.Fatal("MergeBlocksIntoColumns failed")
	}
	e.ready = false
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	if len(e.Doc.Blocks) != 1 || !isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected 1 image row block, got %+v", e.Doc.Blocks)
	}
	var figs []*imageFigure
	for i := range e.rows {
		if f := e.indexedRow(i).picture; f != nil {
			figs = append(figs, f)
		}
	}
	if len(figs) != 3 {
		t.Fatalf("expected 3 image figures, got %d", len(figs))
	}
	// Mixed 16:9, 3:4, and 1:1 images share equal row height and vertical alignment.
	h0 := figs[0].bounds.H
	for i, f := range figs {
		if !f.inImageRow {
			t.Fatalf("figure %d missing inImageRow", i)
		}
		if math.Abs(float64(f.bounds.H-h0)) > 1.5 {
			t.Fatalf("figure %d height=%v differs from figure 0 height=%v", i, f.bounds.H, h0)
		}
		if math.Abs(float64(f.bounds.Y-figs[0].bounds.Y)) > 0.5 {
			t.Fatalf("figure %d Y=%v differs from figure 0 Y=%v", i, f.bounds.Y, figs[0].bounds.Y)
		}
	}
	// Verify landscape photo is wider than square, which is wider than portrait.
	if !(figs[0].bounds.W > figs[2].bounds.W && figs[2].bounds.W > figs[1].bounds.W) {
		t.Fatalf("unexpected aspect-proportional widths: wide=%v tall=%v square=%v", figs[0].bounds.W, figs[1].bounds.W, figs[2].bounds.W)
	}

	// Seam resize drag updates widths live and double-clicking snaps back to equal height.
	if len(e.resizers) < 1 {
		t.Fatal("expected seam resizer for image row")
	}
	seam := *e.indexedResizer(0)
	if !seam.isImageRow {
		t.Fatal("expected resizer isImageRow=true")
	}
	surface, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing writing surface")
	}
	sx := surface.X + seam.x
	sy := surface.Y + seam.y + seam.h/2
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx - 55, Y: sy})
	tt.Frame()
	if e.resizing == nil || !e.resizing.isImageRow {
		t.Fatal("seam resize not active during drag")
	}
	w0During := e.rows[0].picture.bounds.W
	if w0During >= figs[0].bounds.W-30 {
		t.Fatalf("expected live width shrink during seam drag: before=%v during=%v", figs[0].bounds.W, w0During)
	}
	tt.Release(ui.Point{X: sx - 55, Y: sy})
	tt.Frame()
	if len(e.Doc.Blocks[0].Widths) != 3 {
		t.Fatalf("expected custom Widths saved after seam drag, got %v", e.Doc.Blocks[0].Widths)
	}

	// Double-click seam resets Widths to nil (equal-height mode).
	seam = *e.indexedResizer(0)
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: seam.x, Y: seam.y + seam.h/2, Button: 0, Clicks: 2})
	tt.Frame()
	if len(e.Doc.Blocks[0].Widths) != 0 {
		t.Fatalf("expected double-click seam reset Widths to nil, got %v", e.Doc.Blocks[0].Widths)
	}

	// Markdown round-trip preserves the multi-image row cleanly.
	exported := ExportMarkdown(e.Doc)
	reimported := ImportMarkdown(exported)
	if len(reimported.Blocks) != 1 || !isImageRow(reimported.Blocks[0]) || len(reimported.Blocks[0].Children) != 3 {
		t.Fatalf("Markdown round-trip failed for image row:\nmd:\n%s\nblocks=%+v", exported, reimported.Blocks)
	}
}

func TestImageRowDirectDragCreateInsertReorderExtractAndEscape(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![square](square.png)\n"
	e, tt := makeGalleryTester(md, false)
	focus(e, tt)
	tt.Frame()

	surface, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing writing surface")
	}

	picRect := func(idx int) ui.Rect {
		r := e.rows[idx].picture.bounds
		return ui.Rect{X: surface.X + r.X, Y: surface.Y + r.Y, W: r.W, H: r.H}
	}

	// 1. Escape cancels active drag with zero document change.
	r1 := picRect(1)
	r0 := picRect(0)
	revBefore := e.Revision()
	tt.Press(ui.Point{X: r1.X + r1.W/2, Y: r1.Y + r1.H/2}, 0)
	tt.MoveTo(ui.Point{X: r0.X + r0.W*0.8, Y: r0.Y + r0.H*0.5})
	tt.Frame()
	if !e.imgDrag.active || e.imgDrag.target.mode != imageDropSide || !e.imgDrag.target.right {
		t.Fatalf("expected active right side-by-side drag target, got %+v", e.imgDrag)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(ui.Point{X: r0.X + r0.W*0.8, Y: r0.Y + r0.H*0.5})
	tt.Frame()
	if e.Revision() != revBefore || len(e.Doc.Blocks) != 3 {
		t.Fatalf("Escape cancel modified document: rev=%d->%d blocks=%d", revBefore, e.Revision(), len(e.Doc.Blocks))
	}

	// 2. Direct drag tall.png onto right half of wide.png -> [wide.png, tall.png].
	r1 = picRect(1)
	r0 = picRect(0)
	tt.Press(ui.Point{X: r1.X + r1.W/2, Y: r1.Y + r1.H/2}, 0)
	tt.MoveTo(ui.Point{X: r0.X + r0.W*0.82, Y: r0.Y + r0.H*0.5})
	tt.Frame()
	tt.Release(ui.Point{X: r0.X + r0.W*0.82, Y: r0.Y + r0.H*0.5})
	tt.Frame()
	if len(e.Doc.Blocks) != 2 || !isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected 2-image row + square.png, got %+v", e.Doc.Blocks)
	}
	if got := rowPictureURLs(e.Doc.Blocks[0]); !slices.Equal(got, []string{"wide.png", "tall.png"}) {
		t.Fatalf("2-image row URLs = %v, want [wide.png tall.png]", got)
	}
	// Smooth morph settles cleanly after advancing time.
	tt.Advance(500 * time.Millisecond)
	if e.motion.moving {
		t.Fatal("expected image morph animation to settle")
	}

	// 3. Drag square.png (row 2) into the middle between wide.png and tall.png -> [wide, square, tall].
	r2 := picRect(2)
	rLeft := picRect(0)
	rRight := picRect(1)
	midX := (rLeft.X + rLeft.W + rRight.X) / 2
	midY := rLeft.Y + rLeft.H/2
	tt.Press(ui.Point{X: r2.X + r2.W/2, Y: r2.Y + r2.H/2}, 0)
	tt.MoveTo(ui.Point{X: midX, Y: midY})
	tt.Frame()
	if !e.imgDrag.active || e.imgDrag.target.mode != imageDropInRow || e.imgDrag.target.colIndex != 1 {
		t.Fatalf("expected imageDropInRow colIndex=1, got %+v", e.imgDrag.target)
	}
	tt.Release(ui.Point{X: midX, Y: midY})
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 1 || !isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected single 3-image row, got %+v", e.Doc.Blocks)
	}
	if got := rowPictureURLs(e.Doc.Blocks[0]); !slices.Equal(got, []string{"wide.png", "square.png", "tall.png"}) {
		t.Fatalf("3-image row URLs = %v, want [wide.png square.png tall.png]", got)
	}

	// 4. Intra-row reorder: drag tall.png (col 2) onto col 0 -> [tall, wide, square].
	rTall := picRect(2)
	rWide := picRect(0)
	tt.Press(ui.Point{X: rTall.X + rTall.W/2, Y: rTall.Y + rTall.H/2}, 0)
	tt.MoveTo(ui.Point{X: rWide.X + rWide.W*0.3, Y: rWide.Y + rWide.H/2})
	tt.Frame()
	if !e.imgDrag.active || e.imgDrag.target.mode != imageDropInRow || !e.imgDrag.target.reorder || e.imgDrag.target.colIndex != 0 {
		t.Fatalf("expected intra-row reorder to col 0, got %+v", e.imgDrag.target)
	}
	tt.Release(ui.Point{X: rWide.X + rWide.W*0.3, Y: rWide.Y + rWide.H/2})
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if got := rowPictureURLs(e.Doc.Blocks[0]); !slices.Equal(got, []string{"tall.png", "wide.png", "square.png"}) {
		t.Fatalf("reordered row URLs = %v, want [tall.png wide.png square.png]", got)
	}

	// 5. Drag wide.png (col 1) below the row -> extracts to standalone line [row(tall, square), wide].
	rMid := picRect(1)
	belowY := rMid.Y + rMid.H + 40
	tt.Press(ui.Point{X: rMid.X + rMid.W/2, Y: rMid.Y + rMid.H/2}, 0)
	tt.MoveTo(ui.Point{X: rMid.X + rMid.W/2, Y: belowY})
	tt.Frame()
	if !e.imgDrag.active || e.imgDrag.target.mode != imageDropLine {
		t.Fatalf("expected imageDropLine when dragging below row, got %+v", e.imgDrag.target)
	}
	tt.Release(ui.Point{X: rMid.X + rMid.W/2, Y: belowY})
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 2 || !isImageRow(e.Doc.Blocks[0]) || e.Doc.Blocks[1].URL != "wide.png" {
		t.Fatalf("expected [row(tall, square), wide.png], got %+v", e.Doc.Blocks)
	}

	// 6. Drag square.png below wide.png -> remaining tall.png auto-unwraps -> 3 standalone blocks.
	rSq := picRect(1)
	rBot := picRect(2)
	tt.Press(ui.Point{X: rSq.X + rSq.W/2, Y: rSq.Y + rSq.H/2}, 0)
	tt.MoveTo(ui.Point{X: rBot.X + rBot.W/2, Y: rBot.Y + rBot.H + 40})
	tt.Frame()
	tt.Release(ui.Point{X: rBot.X + rBot.W/2, Y: rBot.Y + rBot.H + 40})
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 3 || isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected auto-unwrapped 3 standalone images, got %+v", e.Doc.Blocks)
	}
	if e.Doc.Blocks[0].URL != "tall.png" || e.Doc.Blocks[1].URL != "wide.png" || e.Doc.Blocks[2].URL != "square.png" {
		t.Fatalf("unexpected standalone URLs: %s %s %s", e.Doc.Blocks[0].URL, e.Doc.Blocks[1].URL, e.Doc.Blocks[2].URL)
	}
}

func TestImageRowHandleDragAlignmentPillMenusAndLightbox(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![square](square.png)\n"
	e, tt := makeGalleryTester(md, false)
	focus(e, tt)
	tt.Frame()

	// 1. Standalone hover alignment pill switches left / right alignment.
	pic0, ok := tt.Find("查看图片：wide.png")
	if !ok {
		t.Fatal("missing wide.png button")
	}
	tt.MoveTo(ui.Point{X: pic0.X + pic0.W/2, Y: pic0.Y + pic0.H/2})
	tt.Frame()
	if err := tt.Click("左对齐"); err != nil {
		t.Fatalf("hover alignment pill 左对齐 failed: %v", err)
	}
	tt.Frame()
	if e.Doc.Blocks[0].Align != "left" {
		t.Fatalf("expected Align=left, got %q", e.Doc.Blocks[0].Align)
	}

	// 2. Block-handle drag on picture 1 onto left half of picture 0 -> [tall.png, wide.png].
	h1 := *e.indexedHandle(1)
	pic0Rect := e.rows[0].picture.bounds
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: h1.rect.X + h1.rect.W/2, Y: h1.rect.Y + h1.rect.H/2, Button: 0})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerMove, X: pic0Rect.X + pic0Rect.W*0.2, Y: pic0Rect.Y + pic0Rect.H*0.5})
	if e.handleImageDrop.mode != imageDropSide || e.handleImageDrop.right {
		t.Fatalf("expected handle drag left side-by-side target, got %+v", e.handleImageDrop)
	}
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: pic0Rect.X + pic0Rect.W*0.2, Y: pic0Rect.Y + pic0Rect.H*0.5, Button: 0})
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 2 || !isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("handle drag did not create image row: %+v", e.Doc.Blocks)
	}
	if got := rowPictureURLs(e.Doc.Blocks[0]); !slices.Equal(got, []string{"tall.png", "wide.png"}) {
		t.Fatalf("handle drag row URLs = %v, want [tall.png wide.png]", got)
	}

	// 3. Standalone context menu "与上一张并排" appends square.png into the row.
	sqBox, ok := tt.Find("查看图片：square.png")
	if !ok {
		t.Fatal("missing square.png button")
	}
	tt.RightClickAt(ui.Point{X: sqBox.X + sqBox.W/2, Y: sqBox.Y + sqBox.H/2})
	if err := choosePopoverItem(tt, "与上一张并排"); err != nil {
		t.Fatalf("与上一张并排 failed: %v", err)
	}
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 1 || !isImageRow(e.Doc.Blocks[0]) || len(e.Doc.Blocks[0].Children) != 3 {
		t.Fatalf("expected 3-image row after 与上一张并排, got %+v", e.Doc.Blocks)
	}

	// 4. In-row context menu "排列方式" -> "向左移动".
	wideBox, ok := tt.Find("查看图片：wide.png")
	if !ok {
		t.Fatal("missing wide.png in row")
	}
	tt.RightClickAt(ui.Point{X: wideBox.X + wideBox.W/2, Y: wideBox.Y + wideBox.H/2})
	if err := choosePopoverItem(tt, "排列方式", "向左移动"); err != nil {
		t.Fatalf("排列方式 -> 向左移动 failed: %v", err)
	}
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if got := rowPictureURLs(e.Doc.Blocks[0]); !slices.Equal(got, []string{"wide.png", "tall.png", "square.png"}) {
		t.Fatalf("row URLs after 向左移动 = %v", got)
	}

	// 5. Lightbox opens gallery with Prev / Next switching.
	wideBox, _ = tt.Find("查看图片：wide.png")
	tt.RightClickAt(ui.Point{X: wideBox.X + wideBox.W/2, Y: wideBox.Y + wideBox.H/2})
	if err := choosePopoverItem(tt, "放大查看"); err != nil {
		t.Fatalf("放大查看 failed: %v", err)
	}
	tt.Frame()
	if !e.imageViewer.open || len(e.imageViewer.gallery) != 3 || e.imageViewer.name != "wide.png" {
		t.Fatalf("lightbox gallery unexpected: open=%v len=%d name=%q", e.imageViewer.open, len(e.imageViewer.gallery), e.imageViewer.name)
	}
	if err := tt.Click("下一张"); err != nil {
		t.Fatalf("lightbox 下一张 failed: %v", err)
	}
	tt.Frame()
	if e.imageViewer.name != "tall.png" {
		t.Fatalf("expected lightbox next image tall.png, got %q", e.imageViewer.name)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("lightbox 关闭 failed: %v", err)
	}
	tt.Frame()

	// 6. In-row context menu "拆分全部图片", then multi-select "并排展示图片".
	wideBox, _ = tt.Find("查看图片：wide.png")
	tt.RightClickAt(ui.Point{X: wideBox.X + wideBox.W/2, Y: wideBox.Y + wideBox.H/2})
	if err := choosePopoverItem(tt, "排列方式", "拆分全部图片"); err != nil {
		t.Fatalf("拆分全部图片 failed: %v", err)
	}
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 3 || isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected 3 standalone images after split, got %+v", e.Doc.Blocks)
	}

	e.SelectBlocks(e.Doc.Blocks[0].ID, e.Doc.Blocks[2].ID)
	tt.Frame()
	h0 := *e.indexedHandle(0)
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerDown, X: h0.rect.X + h0.rect.W/2, Y: h0.rect.Y + h0.rect.H/2, Button: 0})
	e.structuralPointer(canvasinput.Event{Kind: canvasinput.PointerUp, X: h0.rect.X + h0.rect.W/2, Y: h0.rect.Y + h0.rect.H/2, Button: 0})
	tt.Frame()
	if err := tt.Click("并排展示图片"); err != nil {
		t.Fatalf("multi-select 并排展示图片 failed: %v", err)
	}
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if len(e.Doc.Blocks) != 1 || !isImageRow(e.Doc.Blocks[0]) || len(e.Doc.Blocks[0].Children) != 3 {
		t.Fatalf("multi-select merge failed: %+v", e.Doc.Blocks)
	}
}

func TestImageRowSnapshots(t *testing.T) {
	dir := os.Getenv("ARCMD_SNAPSHOT")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, tt *ui.Tester) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	md := "# 旅行摄影笔记\n\n把横向风景、竖向人像与方形构图拖到同一行，自动等高对齐并保持清晰呼吸感。\n\n" +
		`<div class="arcmd-columns" style="display:flex;gap:24px">` + "\n\n" +
		`<div class="arcmd-column" style="flex:1;min-width:0">` + "\n\n![日落山峦](wide.png)\n\n</div>\n\n" +
		`<div class="arcmd-column" style="flex:1;min-width:0">` + "\n\n![海边灯塔](tall.png)\n\n</div>\n\n</div>\n\n" +
		`<div class="arcmd-columns" style="display:flex;gap:24px">` + "\n\n" +
		`<div class="arcmd-column" style="flex:1;min-width:0">` + "\n\n![日落山峦](wide.png)\n\n</div>\n\n" +
		`<div class="arcmd-column" style="flex:1;min-width:0">` + "\n\n![林间木屋](square.png)\n\n</div>\n\n" +
		`<div class="arcmd-column" style="flex:1;min-width:0">` + "\n\n![海边灯塔](tall.png)\n\n</div>\n\n</div>\n"

	// 1. Light gallery snapshot.
	e, tt := makeGalleryTester(md, false)
	tt.Advance(500 * time.Millisecond)
	save("gallery-light.png", tt)

	// 2. Dark gallery snapshot.
	_, ttDark := makeGalleryTester(md, true)
	ttDark.Advance(500 * time.Millisecond)
	save("gallery-dark.png", ttDark)

	// 3. Active seam resize pill snapshot.
	seam := *e.indexedResizer(0)
	surface, _ := tt.Find("文档")
	sx, sy := surface.X+seam.x, surface.Y+seam.y+seam.h/2
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx - 48, Y: sy})
	tt.Frame()
	save("gallery-seam-resize.png", tt)
	tt.Release(ui.Point{X: sx - 48, Y: sy})
	tt.Frame()

	// 4. Active drag reflow overlay snapshot.
	dragMD := "# 拖拽并排预览\n\n![wide](wide.png)\n\n![tall](tall.png)\n"
	eDrag, ttDrag := makeGalleryTester(dragMD, false)
	ttDrag.Advance(400 * time.Millisecond)
	surfDrag, _ := ttDrag.Find("文档")
	r0 := eDrag.rows[1].picture.bounds
	r1 := eDrag.rows[2].picture.bounds
	ttDrag.Press(ui.Point{X: surfDrag.X + r1.X + r1.W/2, Y: surfDrag.Y + r1.Y + r1.H/2}, 0)
	ttDrag.MoveTo(ui.Point{X: surfDrag.X + r0.X + r0.W*0.82, Y: surfDrag.Y + r0.Y + r0.H*0.5})
	ttDrag.Advance(60 * time.Millisecond)
	save("gallery-drag-reflow.png", ttDrag)
}

func TestImageDragSurvivesCaptionRelayoutAndScrollOut(t *testing.T) {
	// 1. Dragging while caption edit is open triggers e.ready = false relayout on move > 6px;
	// pointer capture must survive without freezing e.imgDrag.
	e, tt := makeGalleryTester("![wide](wide.png)\n\n![tall](tall.png)\n", false)
	tt.Advance(400 * time.Millisecond)
	surf, ok := tt.Find("文档")
	if !ok {
		t.Fatal("missing document surface")
	}
	id0 := e.Doc.Blocks[0].ID
	id1 := e.Doc.Blocks[1].ID
	e.FocusBlock(id1)
	e.imageCaptionID = id1
	e.ready = false
	tt.Frame()

	r0 := e.rows[0].picture.bounds
	r1 := e.rows[1].picture.bounds
	tt.Press(ui.Point{X: surf.X + r1.X + r1.W/2, Y: surf.Y + r1.Y + r1.H/2}, 0)
	tt.MoveTo(ui.Point{X: surf.X + r0.X + r0.W*0.8, Y: surf.Y + r0.Y + r0.H*0.5})
	tt.Frame()
	if !e.imgDrag.active {
		t.Fatal("expected image drag to stay active after caption relayout")
	}
	tt.Release(ui.Point{X: surf.X + r0.X + r0.W*0.8, Y: surf.Y + r0.Y + r0.H*0.5})
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	if e.imgDrag.active || e.imgDrag.holding {
		t.Fatal("expected image drag state to clear on release")
	}
	if len(e.Doc.Blocks) != 1 || !isImageRow(e.Doc.Blocks[0]) {
		t.Fatalf("expected side-by-side image row after drag, got %+v", e.Doc.Blocks)
	}
	_ = id0

	// 2. Dragging an image after scrolling it out of visibleRows(overscan).
	var sb strings.Builder
	sb.WriteString("![wide](wide.png)\n\n")
	for i := 0; i < 45; i++ {
		sb.WriteString("filler paragraph line\n\n")
	}
	sb.WriteString("![tall](tall.png)\n")
	e2, tt2 := makeGalleryTester(sb.String(), false)
	tt2.Advance(400 * time.Millisecond)
	surf2, ok := tt2.Find("文档")
	if !ok {
		t.Fatal("missing document surface")
	}
	topPic := e2.rows[0].picture.bounds
	tt2.Press(ui.Point{X: surf2.X + topPic.X + topPic.W/2, Y: surf2.Y + topPic.Y + topPic.H/2}, 0)
	tt2.MoveTo(ui.Point{X: surf2.X + topPic.X + topPic.W/2, Y: surf2.Y + topPic.Y + topPic.H/2 + 20})
	tt2.Frame()

	// Scroll down past overscan so topPic leaves visibleRows.
	lastIdx := len(e2.rows) - 1
	tallRect := e2.rows[lastIdx].picture.bounds
	e2.Scroll.SetY(max(0, tallRect.Y-220))
	tt2.Frame()

	dropPt := ui.Point{
		X: surf2.X + tallRect.X + tallRect.W*0.8,
		Y: surf2.Y + (tallRect.Y - e2.Scroll.Y()) + tallRect.H*0.5,
	}
	tt2.MoveTo(dropPt)
	tt2.Frame()
	if !e2.imgDrag.active {
		t.Fatal("expected image drag to stay active after scrolling past overscan")
	}
	tt2.Release(dropPt)
	tt2.Frame()
	tt2.Advance(400 * time.Millisecond)
	if e2.imgDrag.active || e2.imgDrag.holding {
		t.Fatal("expected scrolled image drag to finish cleanly")
	}
	lastBlock := e2.Doc.Blocks[len(e2.Doc.Blocks)-1]
	if !isImageRow(lastBlock) {
		t.Fatalf("expected wide.png and tall.png to pair at bottom after scroll drag, got %+v", lastBlock)
	}
}

func TestImageRowSeamEqualSnapThreeColumns(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![square](square.png)\n"
	e, tt := makeGalleryTester(md, false)
	ids := []string{e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID}
	if !e.Engine.MergeBlocksIntoColumns(ids) {
		t.Fatal("MergeBlocksIntoColumns failed")
	}
	e.ready = false
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	surf, _ := tt.Find("文档")
	// 1. Shift seam 0 significantly right (keeping col 1 above minW=64) so col 0 is no longer equal-height width.
	seam0 := *e.indexedResizer(0)
	s0x, s0y := surf.X+seam0.x, surf.Y+seam0.y+seam0.h/2
	tt.Press(ui.Point{X: s0x, Y: s0y}, 0)
	tt.MoveTo(ui.Point{X: s0x + 60, Y: s0y})
	tt.Release(ui.Point{X: s0x + 60, Y: s0y})
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	row := e.Doc.Blocks[0]
	if len(row.Widths) != 3 {
		t.Fatalf("expected custom 3 widths after seam 0 resize, got %v", row.Widths)
	}
	col0W := row.Widths[0]

	// 2. Drag seam 1 to the x position where col 1 equals equalWidths[1]; because col 0 is not equal,
	// it must NOT set equalSnap=true (must not reset row.Widths to nil or change col0W).
	seam1 := *e.indexedResizer(1)
	targetDelta := seam1.equalWidths[1] - seam1.widths[1]
	if delta, _, equalSnap := clampedResizeDeltaEx(&seam1, seam1.x+targetDelta, true); equalSnap {
		t.Fatalf("unexpected global equalSnap=true when col 0 is non-equal (delta=%v)", delta)
	}
	s1x, s1y := surf.X+seam1.x, surf.Y+seam1.y+seam1.h/2
	tt.Press(ui.Point{X: s1x, Y: s1y}, 0)
	tt.MoveTo(ui.Point{X: s1x + targetDelta, Y: s1y})
	tt.Release(ui.Point{X: s1x + targetDelta, Y: s1y})
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	if len(e.Doc.Blocks[0].Widths) != 3 {
		t.Fatalf("expected row.Widths preserved when only seam 1 moved, got %v", e.Doc.Blocks[0].Widths)
	}
	if math.Abs(float64(e.Doc.Blocks[0].Widths[0]-col0W)) > 1 {
		t.Fatalf("col 0 jumped from %v to %v", col0W, e.Doc.Blocks[0].Widths[0])
	}
}

func TestStackedImageRowDragReorderAndNoOverflow(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![square](square.png)\n\n![wide2](wide.png)\n"
	e, tt := makeGalleryTester(md, false)
	ids := []string{e.Doc.Blocks[0].ID, e.Doc.Blocks[1].ID, e.Doc.Blocks[2].ID, e.Doc.Blocks[3].ID}
	if !e.Engine.MergeBlocksIntoColumns(ids) {
		t.Fatal("MergeBlocksIntoColumns failed")
	}
	// 380px viewport gives bodyW < 4*110 (440), so the 4-image row enters stacked vertical layout.
	tt.Resize(380, 760)
	e.ready = false
	tt.Frame()
	tt.Advance(400 * time.Millisecond)

	row := e.Doc.Blocks[0]
	pic0 := row.Children[0].Children[0]
	pic2 := row.Children[2].Children[0]
	fig2 := e.indexedRow(e.rowIDs[pic2.ID]).picture
	target := e.resolveImageDropTarget(pic0.ID, fig2.bounds.X+fig2.bounds.W/2, fig2.bounds.Y+fig2.bounds.H/2)
	if target.mode != imageDropInRow || !target.reorder || target.colIndex != 2 {
		t.Fatalf("expected stacked reorder to colIndex 2, got %+v", target)
	}

	e.imgDrag = imageDragState{
		id:     pic0.ID,
		active: true,
		aspect: clampedImageAspect(480, 270),
		target: target,
	}
	preview, slot, _, hasSlot := e.computeImageDragReflow()
	if !hasSlot {
		t.Fatal("expected slot in stacked reflow")
	}
	maxRight := e.padding + e.bodyWidth() + 0.5
	if slot.X < e.padding-0.5 || slot.X+slot.W > maxRight {
		t.Fatalf("stacked slot overflows bodyWidth: slot=%+v padding=%v bodyW=%v", slot, e.padding, e.bodyWidth())
	}
	for id, pr := range preview {
		if pr.X < e.padding-0.5 || pr.X+pr.W > maxRight {
			t.Fatalf("stacked preview %s overflows bodyWidth: %+v", id, pr)
		}
	}
	e.imgDrag = imageDragState{}
}

func TestLightboxDuplicateImageURLSelectsClickedBlock(t *testing.T) {
	md := "![wide](wide.png)\n\n![tall](tall.png)\n\n![wide](wide.png)\n"
	e, tt := makeGalleryTester(md, false)
	tt.Advance(400 * time.Millisecond)

	surf, _ := tt.Find("文档")
	r2 := e.rows[2].picture.bounds
	e.Scroll.SetY(max(0, r2.Y-120))
	tt.Frame()
	pt := ui.Point{X: surf.X + r2.X + r2.W/2, Y: surf.Y + (r2.Y - e.Scroll.Y()) + r2.H/2}
	tt.RightClickAt(pt)
	if err := choosePopoverItem(tt, "放大查看"); err != nil {
		t.Fatalf("放大查看 failed: %v", err)
	}
	tt.Frame()

	if !e.imageViewer.open {
		t.Fatal("expected lightbox to open")
	}
	if len(e.imageViewer.gallery) != 3 {
		t.Fatalf("expected 3 gallery items, got %d", len(e.imageViewer.gallery))
	}
	if e.imageViewer.galleryIndex != 2 {
		t.Fatalf("expected galleryIndex 2 for duplicate URL 3rd image, got %d", e.imageViewer.galleryIndex)
	}
}
