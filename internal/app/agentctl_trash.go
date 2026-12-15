package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	headlessTrashCmdTimeout = 10 * time.Second
	isolatedTrashMaxAge     = 30 * 24 * time.Hour
	isolatedTrashMaxEntries = 100
)

func runHeadlessTrashCmd(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), headlessTrashCmdTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// trashIsolatedHome moves target into $ARCMD_HOME/os-trash when ARCMD_HOME is
// set so isolated development, automated tests, and sandboxes never pollute
// the host OS Trash.
func trashIsolatedHome(target string) (handled bool, err error) {
	arcmdHome := strings.TrimSpace(os.Getenv("ARCMD_HOME"))
	if arcmdHome == "" {
		return false, nil
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return true, err
	}
	fi, err := os.Lstat(abs)
	if err != nil {
		return true, err
	}
	isolatedTrash := filepath.Join(arcmdHome, "os-trash")
	if err := os.MkdirAll(isolatedTrash, 0o700); err != nil {
		return true, err
	}
	dst, err := moveIntoDirUnique(abs, isolatedTrash)
	if err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return true, err
		}
		// Cross-device fallback under ARCMD_HOME: copy into $ARCMD_HOME/os-trash
		// before removing the original so callers without a prior trashbin backup
		// never permanently lose data and host OS Trash is still untouched.
		dst, err = copyIntoDirUnique(abs, isolatedTrash)
		if err != nil {
			return true, err
		}
		if rmErr := os.RemoveAll(abs); rmErr != nil {
			_ = os.RemoveAll(dst)
			return true, rmErr
		}
	}
	now := time.Now()
	if fi.Mode()&os.ModeSymlink == 0 {
		_ = os.Chtimes(dst, now, now)
	}
	pruneIsolatedTrash(isolatedTrash, now, isolatedTrashMaxAge, isolatedTrashMaxEntries)
	return true, nil
}

func pruneIsolatedTrash(dir string, now time.Time, maxAge time.Duration, maxEntries int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path    string
		modTime time.Time
	}
	cutoff := now.Add(-maxAge)
	kept := make([]item, 0, len(entries))
	for _, ent := range entries {
		full := filepath.Join(dir, ent.Name())
		info, err := ent.Info()
		if err != nil {
			continue
		}
		if maxAge > 0 && info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(full)
			continue
		}
		kept = append(kept, item{path: full, modTime: info.ModTime()})
	}
	if maxEntries <= 0 || len(kept) <= maxEntries {
		return
	}
	slices.SortFunc(kept, func(a, b item) int {
		if a.modTime.Before(b.modTime) {
			return -1
		}
		if a.modTime.After(b.modTime) {
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	for _, old := range kept[:len(kept)-maxEntries] {
		_ = os.RemoveAll(old.path)
	}
}

// trashItemHeadless moves a file or directory into the operating system's
// Trash / Recycle Bin without requiring mygo's GUI event loop. It never
// permanently deletes user files.
func trashItemHeadless(target string) error {
	if handled, err := trashIsolatedHome(target); handled {
		return err
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return trashDarwinHeadless(abs)
	case "windows":
		return trashWindowsHeadless(abs)
	default:
		return trashFreedesktopHeadless(abs)
	}
}

func trashDarwinHeadless(abs string) error {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		trashDir := filepath.Join(home, ".Trash")
		if mkErr := os.MkdirAll(trashDir, 0o700); mkErr == nil {
			if _, err = moveIntoDirUnique(abs, trashDir); err == nil {
				return nil
			}
			if !errors.Is(err, syscall.EXDEV) {
				return err
			}
		}
	}
	// Cross-volume fallback: macOS 14+ ships /usr/bin/trash; older releases use Finder AppleScript.
	if trashBin, lookErr := exec.LookPath("trash"); lookErr == nil {
		if out, runErr := runHeadlessTrashCmd(trashBin, abs); runErr == nil {
			return nil
		} else {
			return fmt.Errorf("trash: %w (%s)", runErr, strings.TrimSpace(string(out)))
		}
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(abs, `\`, `\\`), `"`, `\"`)
	script := fmt.Sprintf(`tell application "Finder" to delete POSIX file "%s"`, escaped)
	if out, runErr := runHeadlessTrashCmd("osascript", "-e", script); runErr != nil {
		return fmt.Errorf("osascript trash: %w (%s)", runErr, strings.TrimSpace(string(out)))
	}
	return nil
}

func trashFreedesktopHeadless(abs string) error {
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	trashRoot := filepath.Join(dataHome, "Trash")
	filesDir := filepath.Join(trashRoot, "files")
	infoDir := filepath.Join(trashRoot, "info")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(abs)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	now := time.Now().Format("2006-01-02T15:04:05")
	escapedPath := (&url.URL{Path: filepath.ToSlash(abs)}).EscapedPath()

	for i := 1; i < 10000; i++ {
		cand := base
		if i > 1 {
			cand = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		infoPath := filepath.Join(infoDir, cand+".trashinfo")
		destPath := filepath.Join(filesDir, cand)
		if _, err := os.Lstat(destPath); err == nil {
			continue
		}
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, writeErr := fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", escapedPath, now)
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			_ = os.Remove(infoPath)
			if writeErr != nil {
				return writeErr
			}
			return closeErr
		}
		if mvErr := os.Rename(abs, destPath); mvErr != nil {
			_ = os.Remove(infoPath)
			if errors.Is(mvErr, syscall.EXDEV) {
				if gio, lookErr := exec.LookPath("gio"); lookErr == nil {
					if out, runErr := runHeadlessTrashCmd(gio, "trash", abs); runErr == nil {
						return nil
					} else {
						return fmt.Errorf("gio trash: %w (%s)", runErr, strings.TrimSpace(string(out)))
					}
				}
			}
			return mvErr
		}
		return nil
	}
	return errors.New("trash: too many colliding names in Trash")
}

func moveIntoDirUnique(abs, destDir string) (string, error) {
	fi, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	isReg := fi.Mode().IsRegular()
	base := filepath.Base(abs)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 10000; i++ {
		cand := base
		if i > 1 {
			cand = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		dst := filepath.Join(destDir, cand)
		if isReg {
			if err := os.Link(abs, dst); err == nil {
				if rmErr := os.Remove(abs); rmErr != nil {
					_ = os.Remove(dst)
					return "", rmErr
				}
				return dst, nil
			} else if errors.Is(err, os.ErrExist) {
				continue
			} else if errors.Is(err, syscall.EXDEV) {
				return "", err
			}
			// Filesystem may not support hard links; fall through to Lstat+Rename.
		}
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if err := os.Rename(abs, dst); err != nil {
			return "", err
		}
		return dst, nil
	}
	return "", errors.New("trash: too many colliding names")
}

func copyIntoDirUnique(abs, destDir string) (string, error) {
	base := filepath.Base(abs)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 10000; i++ {
		cand := base
		if i > 1 {
			cand = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		dst := filepath.Join(destDir, cand)
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		if err := copyEntryRecursive(abs, dst); err != nil {
			_ = os.RemoveAll(dst)
			return "", err
		}
		return dst, nil
	}
	return "", errors.New("trash: too many colliding names")
}

func copyEntryRecursive(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	if fi.IsDir() {
		if err := os.Mkdir(dst, fi.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, ent := range entries {
			if err := copyEntryRecursive(filepath.Join(src, ent.Name()), filepath.Join(dst, ent.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
