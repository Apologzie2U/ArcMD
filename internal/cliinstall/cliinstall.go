// Package cliinstall registers and unregisters the `arcmd` CLI command on the
// user's PATH across macOS, Linux, and Windows without cgo.
package cliinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// StatusInfo describes the current installation state of the `arcmd` CLI.
type StatusInfo struct {
	Installed     bool     `json:"installed"`
	InPATH        bool     `json:"inPath"`
	LinkPath      string   `json:"linkPath,omitempty"`
	TargetPath    string   `json:"targetPath,omitempty"`
	ShellProfiles []string `json:"shellProfiles,omitempty"`
	Message       string   `json:"message,omitempty"`
	NeedsRestart  bool     `json:"needsRestart,omitempty"`
}

// Options configures CLI installation and status checks. All fields are
// optional; zero values use standard OS locations and environment variables.
type Options struct {
	// HomeDir overrides os.UserHomeDir() when non-empty.
	HomeDir string
	// TargetDir overrides the destination bin directory (e.g. /usr/local/bin or
	// ~/.local/bin on Unix, %LOCALAPPDATA%\ArcMD\bin on Windows).
	TargetDir string
	// SystemBinDir overrides the preferred system bin directory on Unix
	// (defaults to /usr/local/bin).
	SystemBinDir string
	// LocalAppData overrides %LOCALAPPDATA% on Windows when non-empty.
	LocalAppData string
	// PathEnv overrides the PATH environment variable when non-empty or when
	// PathEnvSet is true.
	PathEnv string
	// PathEnvSet allows explicitly supplying an empty PathEnv ("").
	PathEnvSet bool
	// Shell overrides $SHELL on Unix when non-empty (e.g. "/bin/zsh").
	Shell string
	// Force overwrites an existing unrelated file at the link/shim path.
	Force bool
}

// Status reports whether the `arcmd` CLI is currently registered and reachable
// on PATH.
func Status(opts Options) StatusInfo {
	return statusPlatform(opts)
}

// Install registers the `arcmd` CLI pointing to binPath. When binPath is empty,
// the currently running executable (with symlinks resolved) is used.
func Install(binPath string, opts Options) (StatusInfo, error) {
	resolved, err := resolveBinPath(binPath)
	if err != nil {
		return StatusInfo{}, err
	}
	return installPlatform(resolved, opts)
}

// Uninstall removes the `arcmd` CLI registration and any shell/PATH entries
// added by Install.
func Uninstall(opts Options) (StatusInfo, error) {
	return uninstallPlatform(opts)
}

func resolveBinPath(binPath string) (string, error) {
	explicit := strings.TrimSpace(binPath) != ""
	p := strings.TrimSpace(binPath)
	if !explicit {
		exe, err := fsutil.Executable()
		if err != nil {
			return "", fmt.Errorf("cliinstall: resolve current executable: %w", err)
		}
		p = exe
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("cliinstall: resolve absolute binary path: %w", err)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		abs = realPath
	}
	if !explicit {
		abs = preferCompanionCLI(abs)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("cliinstall: binary %q is not accessible: %w", abs, err)
	}
	if fi.IsDir() {
		return "", fmt.Errorf("cliinstall: binary path %q is a directory", abs)
	}
	return abs, nil
}

// preferCompanionCLI checks whether a standalone pure-console CLI binary
// (arcmd-cli / arcmd-cli.exe) sits alongside the desktop executable and
// prefers registering it when present.
func preferCompanionCLI(exeAbs string) string {
	if exeAbs == "" {
		return exeAbs
	}
	base := filepath.Base(exeAbs)
	companion := "arcmd-cli"
	if strings.HasSuffix(strings.ToLower(base), ".exe") {
		companion = "arcmd-cli.exe"
	}
	if strings.EqualFold(base, companion) {
		return exeAbs
	}
	cand := filepath.Join(filepath.Dir(exeAbs), companion)
	if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
		return cand
	}
	return exeAbs
}

func effectiveHomeDir(opts Options) string {
	if h := strings.TrimSpace(opts.HomeDir); h != "" {
		return filepath.Clean(h)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Clean(h)
}

func effectivePathEnv(opts Options) string {
	if opts.PathEnvSet || opts.PathEnv != "" {
		return opts.PathEnv
	}
	return os.Getenv("PATH")
}

func normalizeDir(dir, home string) string {
	d := strings.TrimSpace(dir)
	if d == "" {
		return ""
	}
	if home != "" {
		switch {
		case d == "~":
			d = home
		case strings.HasPrefix(d, "~/") || strings.HasPrefix(d, `~\`):
			d = filepath.Join(home, d[2:])
		case d == "$HOME":
			d = home
		case strings.HasPrefix(d, "$HOME/"):
			d = filepath.Join(home, d[len("$HOME/"):])
		}
	}
	return filepath.Clean(d)
}

func sameDir(a, b string, caseInsensitive bool) bool {
	if a == "" || b == "" {
		return false
	}
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if equalPath(ca, cb, caseInsensitive) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(ca)
	rb, errB := filepath.EvalSymlinks(cb)
	if errA == nil && errB == nil {
		return equalPath(filepath.Clean(ra), filepath.Clean(rb), caseInsensitive)
	}
	return false
}

func equalPath(a, b string, caseInsensitive bool) bool {
	if caseInsensitive {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func pathContainsDir(pathEnv, dir, home string, caseInsensitive bool) bool {
	target := normalizeDir(dir, home)
	if target == "" || strings.TrimSpace(pathEnv) == "" {
		return false
	}
	for _, entry := range filepath.SplitList(pathEnv) {
		norm := normalizeDir(entry, home)
		if sameDir(norm, target, caseInsensitive) {
			return true
		}
	}
	return false
}

func isArcMDTarget(target string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	return strings.Contains(lower, "arcmd")
}
