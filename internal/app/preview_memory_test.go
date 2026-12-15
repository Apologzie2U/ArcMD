package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/vault"
)

func writePreviewAlbums(t *testing.T, a *App, files, images int) {
	t.Helper()
	rootDir := root(a)
	data := string(makeTestPNG(640, 640))
	var md strings.Builder
	for i := range images {
		url := fmt.Sprintf("assets/shot-%02d.png", i)
		if err := vault.Write(rootDir, url, data); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&md, "![](%s)\n\n", url)
	}
	for i := range files {
		if err := vault.Write(rootDir, fmt.Sprintf("Album%d.md", i), md.String()); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
}

func TestPreviewDecodesOnlyVisiblePictures(t *testing.T) {
	a, tt := newTestApp(t)
	const files = 8
	writePreviewAlbums(t, a, files, 25)
	settle(tt)
	runGC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range files {
		rel := fmt.Sprintf("Album%d.md", i)
		hoverRow(t, a, tt, rel)
		tt.Advance(previewOpenDelay + time.Millisecond)
		tt.Frame()
		tt.Advance(previewFadeIn + time.Millisecond)
		tt.Frame()
		if shown := a.preview.shown; shown == nil || shown.rel != rel {
			t.Fatalf("preview missing for %s", rel)
		}
	}
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "preview-album.png"), tt)
	}
	runGC()
	runtime.ReadMemStats(&after)
	total, pixels := 0, 0
	for _, item := range a.preview.thumbs {
		for _, img := range item.doc.imgCache {
			if img.resource.Bitmap != nil {
				total++
				w, h := img.resource.Bitmap.Size()
				pixels += w * h
			}
		}
		if item.doc.imgCache["assets/shot-00.png"].resource.Bitmap == nil {
			t.Error("first visible image missing")
		}
	}
	t.Logf("decoded %d images, %.2f MiB pixels, %.2f MiB live heap delta", total, float64(4*pixels)/(1<<20), float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20))
	if total < files || total > 2*files {
		t.Fatalf("decoded %d images for %d cards", total, files)
	}
	runtime.KeepAlive(tt)
}

func TestPhoneRecentDecodesOnlyVisiblePictures(t *testing.T) {
	a, tt := phoneTest(t, 360, 728)
	writePreviewAlbums(t, a, 1, 12)
	a.open("Album0.md")
	phoneTap(t, tt, "继续写作")
	var card *document
	for _, item := range a.preview.thumbs {
		if item.doc.rel == "Album0.md" {
			card = item.doc
		}
	}
	if card == nil || card == a.doc || card.imgCache["assets/shot-00.png"].resource.Bitmap == nil {
		t.Fatal("recent card did not show the first image in a separate editor")
	}
	if n := len(card.imgCache); n > 3 {
		t.Fatalf("decoded %d images in one phone card", n)
	}
	if os.Getenv("ARCMD_SNAPSHOT") != "" {
		savePNG(t, filepath.Join(snapshotDir(t, ""), "preview-phone-album.png"), tt)
	}
}

func TestPreviewReleasesMarkdownTail(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "Long.md"
	text := strings.Repeat("A paragraph.\n\n", 5000)
	if err := vault.Write(sp.Root, rel, text); err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		if live {
			a.open(rel)
		}
		doc := a.thumbOf(sp, rel).ed.Doc
		if doc.ImportSource != "" || len(doc.Blocks) != previewMaxBlocks || cap(doc.Blocks) > previewMaxBlocks*2 {
			t.Fatalf("live=%t: preview retained %d source bytes, len/cap %d/%d blocks", live, len(doc.ImportSource), len(doc.Blocks), cap(doc.Blocks))
		}
	}
	if a.doc.ed.Doc.ImportSource != text || len(a.doc.ed.Doc.Blocks) != 5000 {
		t.Fatal("thumbnail changed the live document")
	}
	longLine := strings.Repeat("文", previewMaxMarkdownBytes)
	prefix := truncateMarkdownForPreview(longLine)
	if len(prefix) > previewMaxMarkdownBytes || !utf8.ValidString(prefix) || !strings.HasPrefix(longLine, prefix) {
		t.Fatal("a long line must yield a byte-bounded UTF-8 prefix")
	}
}
