package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
)

// Executable returns the path to save in CLI links and agent configurations.
// An AppImage's mounted executable disappears when the application exits.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err == nil && runtime.GOOS == "linux" {
		if image := AppImagePath(exe); image != "" {
			return image, nil
		}
	}
	return exe, err
}

// AppImagePath returns the outer image only when exe is its AppRun entry.
// A terminal packaged as an AppImage also exports APPIMAGE and APPDIR to
// every program it launches. ArcMD's AppRun links directly to its binary.
func AppImagePath(exe string) string {
	image, dir := os.Getenv("APPIMAGE"), os.Getenv("APPDIR")
	if !filepath.IsAbs(image) || !filepath.IsAbs(dir) {
		return ""
	}
	entry, err := os.Stat(filepath.Join(dir, "AppRun"))
	if err != nil || !entry.Mode().IsRegular() {
		return ""
	}
	if binary, err := os.Stat(exe); err != nil || !os.SameFile(binary, entry) {
		return ""
	}
	if info, err := os.Stat(image); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return image
}
