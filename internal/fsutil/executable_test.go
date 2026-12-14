package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppImagePath(t *testing.T) {
	dir := t.TempDir()
	image := filepath.Join(dir, "ArcMD portable.AppImage")
	entry := filepath.Join(dir, "AppRun")
	other := filepath.Join(dir, "other")
	for _, file := range []string{image, entry, other} {
		if err := os.WriteFile(file, []byte("test"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("APPDIR", dir)
	t.Setenv("APPIMAGE", image)
	if got := AppImagePath(entry); got != image {
		t.Fatalf("got %q, want %q", got, image)
	}
	if got := AppImagePath(other); got != "" {
		t.Fatalf("inherited another app's image: %q", got)
	}
	for _, invalid := range []string{"", "relative.AppImage", dir, filepath.Join(dir, "missing")} {
		t.Setenv("APPIMAGE", invalid)
		if got := AppImagePath(entry); got != "" {
			t.Fatalf("accepted invalid image %q", got)
		}
	}
}
