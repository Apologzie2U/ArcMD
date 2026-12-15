package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"runtime"
	"strings"
	"testing"
	"weak"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

func TestScrollingLargeImagesReclaimsOffscreenBitmaps(t *testing.T) {
	a, tt := newTestApp(t)
	drain := setupAsyncHarness(a)
	// Scaled images have no compressed backing that can restore their pixels.
	// Use fewer than 16 images so the item limit alone cannot evict them.
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2450, 1225))); err != nil {
		t.Fatal(err)
	}
	const count = 8
	var md strings.Builder
	for i := range count {
		url := fmt.Sprintf("assets/photo%d.png", i)
		if err := vault.Write(root(a), url, data.String()); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&md, "![photo](%s)\n\n%s", url, strings.Repeat("paragraph\n\n", 65))
	}
	if err := vault.Write(root(a), "Photos.md", md.String()); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("Photos.md")
	tt.Frame()
	d := a.doc
	show := func(ed *editor.Editor, id, url string) *ui.Bitmap {
		t.Helper()
		y, ok := ed.BlockAnchorY(id)
		if !ok {
			t.Fatalf("no row for %s", url)
		}
		ed.SetScrollYImmediate(y)
		tt.Frame()
		drain()
		tt.Frame()
		bmp := d.imgCache[url].resource.Bitmap
		if bmp == nil {
			t.Fatalf("visible image %s missing", url)
		}
		return bmp
	}
	var firstID, firstURL string
	var seen []weak.Pointer[ui.Bitmap]
	for _, b := range d.ed.Doc.Blocks {
		if b.Kind != "image" {
			continue
		}
		if firstID == "" {
			firstID, firstURL = b.ID, b.URL
		}
		seen = append(seen, weak.Make(show(d.ed, b.ID, b.URL)))
	}
	drain()
	tt.Frame()
	runGC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	live := 0
	for _, bmp := range seen {
		if bmp.Value() != nil {
			live++
		}
	}
	t.Logf("heap after GC %.1f MiB, cache entries %d, live images %d/%d", float64(m.HeapAlloc)/(1<<20), len(d.imgCache), live, len(seen))
	if len(seen) != count || live != len(d.imgCache) || live > maxDocBitmapBytes/(2400*1200*4) || seen[0].Value() != nil {
		t.Fatalf("expected oldest large images to be reclaimed")
	}
	// The lightbox must still wrap from the last picture to the evicted first.
	settle(tt)
	if err := tt.Click("查看图片：photo7.png"); err != nil {
		r, _ := tt.Find("查看图片：photo7.png")
		t.Fatalf("%v (bounds=%+v scroll=%v)", err, r, d.ed.Scroll.Y())
	}
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	drain()
	tt.Frame()
	if !tt.HasText("1 / 8") || !tt.HasText("photo0.png") {
		t.Fatal("gallery did not load the evicted first picture")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	first := weak.Make(show(d.ed, firstID, firstURL))
	// The preview shares the document's cache. Its evictions must not be
	// disabled or defeated by references in the hidden main editor.
	a.toggleSource()
	a.toggleSourceSplit(d)
	settle(tt)
	if d.sourcePreviewEd == nil {
		t.Fatal("source preview failed to open")
	}
	for _, b := range d.sourcePreviewEd.Doc.Blocks {
		if b.Kind == "image" {
			show(d.sourcePreviewEd, b.ID, b.URL)
		}
	}
	runGC()
	if first.Value() != nil {
		t.Fatal("hidden rich editor or source preview kept the first image alive")
	}
	a.toggleSource()
	settle(tt)
	show(d.ed, firstID, firstURL)
	runtime.KeepAlive(tt)
}

func TestBitmapBytesIncludesAnimationAndDarkVariant(t *testing.T) {
	bmp := func(w, h int) *ui.Bitmap { return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, h))) }
	poster, second := bmp(6, 4), bmp(6, 4)
	animated := editor.ImageResource{Bitmap: poster, Frames: []*ui.Bitmap{poster, second}, Width: 600, Height: 400}
	if got := bitmapBytes(animated); got != 2*6*4*4 {
		t.Fatalf("animation counted %d bytes for two frames", got)
	}
	if got := bitmapBytes(editor.ImageResource{Bitmap: poster, BitmapDark: bmp(8, 5)}); got != (6*4+8*5)*4 {
		t.Fatalf("adaptive image counted %d bytes for two variants", got)
	}
}
