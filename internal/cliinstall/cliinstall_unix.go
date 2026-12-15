//go:build !windows

package cliinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

var tmpLinkSeq atomic.Uint64

const (
	unixBinName          = "arcmd"
	defaultSystemBinDir  = "/usr/local/bin"
	profileBlockStart    = "# ArcMD CLI"
	profileCreatedMarker = "# created-by-arcmd"
	profileBlockEnd      = "# End ArcMD CLI"
)

func effectiveSystemBinDir(opts Options) string {
	if d := strings.TrimSpace(opts.SystemBinDir); d != "" {
		return filepath.Clean(d)
	}
	return defaultSystemBinDir
}

func userLocalBinDir(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "bin")
}

func candidateLinkPaths(opts Options, home string) []string {
	if d := strings.TrimSpace(opts.TargetDir); d != "" {
		norm := normalizeDir(d, home)
		if norm == "" {
			norm = filepath.Clean(d)
		}
		return []string{filepath.Join(norm, unixBinName)}
	}
	var dirs []string
	addDir := func(d string) {
		norm := normalizeDir(d, home)
		if norm == "" {
			return
		}
		for _, prev := range dirs {
			if sameDir(prev, norm, false) {
				return
			}
		}
		dirs = append(dirs, norm)
	}
	addDir(effectiveSystemBinDir(opts))
	addDir(userLocalBinDir(home))
	for _, d := range profileRegisteredDirs(home) {
		addDir(d)
	}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, filepath.Join(d, unixBinName))
	}
	return out
}

func statusPlatform(opts Options) StatusInfo {
	home := effectiveHomeDir(opts)
	pathEnv := effectivePathEnv(opts)
	profiles := findProfilesWithBlock(home)

	var brokenLink, brokenTarget string
	for _, linkPath := range candidateLinkPaths(opts, home) {
		fi, err := os.Lstat(linkPath)
		if err != nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			continue
		}
		rawTarget, err := os.Readlink(linkPath)
		if err != nil {
			continue
		}
		resolved := rawTarget
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(filepath.Dir(linkPath), resolved)
		}
		if eval, err := filepath.EvalSymlinks(linkPath); err == nil {
			resolved = eval
		}
		if targetInfo, err := os.Stat(linkPath); err == nil && !targetInfo.IsDir() {
			inPath := pathContainsDir(pathEnv, filepath.Dir(linkPath), home, false)
			needsRestart := !inPath && len(profiles) > 0
			msg := "arcmd CLI is installed and available in PATH."
			if needsRestart {
				msg = "arcmd CLI is installed; open a new terminal to refresh PATH."
			} else if !inPath {
				msg = fmt.Sprintf("arcmd CLI is installed at %s, but its directory is not in PATH.", linkPath)
			}
			return StatusInfo{
				Installed:     true,
				InPATH:        inPath,
				LinkPath:      linkPath,
				TargetPath:    resolved,
				ShellProfiles: profiles,
				NeedsRestart:  needsRestart,
				Message:       msg,
			}
		}
		if brokenLink == "" {
			brokenLink = linkPath
			brokenTarget = resolved
		}
	}

	if brokenLink != "" {
		return StatusInfo{
			Installed:     false,
			InPATH:        false,
			LinkPath:      brokenLink,
			TargetPath:    brokenTarget,
			ShellProfiles: profiles,
			Message:       fmt.Sprintf("arcmd CLI symlink at %s points to missing binary %s.", brokenLink, brokenTarget),
		}
	}

	if found, target := findExecutableInPath(pathEnv, home); found != "" {
		return StatusInfo{
			Installed:     false,
			InPATH:        true,
			LinkPath:      found,
			TargetPath:    target,
			ShellProfiles: profiles,
			Message:       fmt.Sprintf("arcmd is available in PATH at %s (externally managed).", found),
		}
	}

	return StatusInfo{
		Installed:     false,
		InPATH:        false,
		ShellProfiles: profiles,
		Message:       "arcmd CLI is not registered in PATH.",
	}
}

func installPlatform(binPath string, opts Options) (StatusInfo, error) {
	home := effectiveHomeDir(opts)
	pathEnv := effectivePathEnv(opts)

	installDir, err := chooseInstallDir(opts, home)
	if err != nil {
		return StatusInfo{}, err
	}

	inPath := pathContainsDir(pathEnv, installDir, home, false)
	var targets []string
	if !inPath && home != "" {
		targets = shellProfilesToUpdate(home, opts.Shell)
		// Preflight all profile targets (e.g. catch dangling symlinks) before
		// creating directories or symlinks so failed installs leave no orphans.
		for _, prof := range targets {
			if _, _, err := resolveProfileTarget(prof); err != nil {
				return StatusInfo{}, fmt.Errorf("cliinstall: update shell profile %q: %w", prof, err)
			}
		}
	}

	_, dirStatErr := os.Stat(installDir)
	dirExisted := dirStatErr == nil
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return StatusInfo{}, fmt.Errorf("cliinstall: create bin directory %q: %w", installDir, err)
	}

	linkPath := filepath.Join(installDir, unixBinName)
	var prevLinkTarget string
	var linkWasSymlink bool
	lfi, linkStatErr := os.Lstat(linkPath)
	linkExisted := linkStatErr == nil
	if linkExisted && lfi.Mode()&os.ModeSymlink != 0 {
		if t, rErr := os.Readlink(linkPath); rErr == nil {
			prevLinkTarget = t
			linkWasSymlink = true
		}
	}
	if err := ensureSymlink(linkPath, binPath, opts.Force); err != nil {
		if !dirExisted {
			_ = os.Remove(installDir)
		}
		return StatusInfo{}, err
	}

	type profileSnapshot struct {
		target  string
		existed bool
		data    []byte
		perm    os.FileMode
	}
	var updatedProfiles []string
	var snapshots []profileSnapshot
	if len(targets) > 0 {
		block := buildProfileBlock(installDir, home)
		for _, prof := range targets {
			snap := profileSnapshot{}
			if target, _, rErr := resolveProfileTarget(prof); rErr == nil {
				snap.target = target
				if fi, sErr := os.Stat(target); sErr == nil {
					snap.existed = true
					snap.perm = fi.Mode().Perm()
					if snap.perm == 0 {
						snap.perm = 0o644
					}
					if raw, readErr := os.ReadFile(target); readErr == nil {
						snap.data = raw
					}
				}
			}
			if err := upsertProfileBlock(prof, block); err != nil {
				for i := len(snapshots) - 1; i >= 0; i-- {
					s := snapshots[i]
					if s.target == "" {
						continue
					}
					if s.existed {
						_ = fsutil.WriteFileAtomic(s.target, s.data, s.perm)
					} else {
						_ = os.Remove(s.target)
					}
				}
				if !linkExisted {
					_ = os.Remove(linkPath)
				} else if linkWasSymlink {
					_ = os.Remove(linkPath)
					_ = os.Symlink(prevLinkTarget, linkPath)
				}
				if !dirExisted {
					_ = os.Remove(installDir)
				}
				return StatusInfo{}, fmt.Errorf("cliinstall: update shell profile %q: %w", prof, err)
			}
			updatedProfiles = append(updatedProfiles, prof)
			snapshots = append(snapshots, snap)
		}
	}

	st := statusPlatform(opts)
	if len(updatedProfiles) > 0 {
		for _, p := range updatedProfiles {
			if !slices.Contains(st.ShellProfiles, p) {
				st.ShellProfiles = append(st.ShellProfiles, p)
			}
		}
		if !st.InPATH {
			st.NeedsRestart = true
			st.Message = "arcmd CLI is installed; open a new terminal to refresh PATH."
		}
	}
	return st, nil
}

func uninstallPlatform(opts Options) (StatusInfo, error) {
	home := effectiveHomeDir(opts)

	for _, linkPath := range candidateLinkPaths(opts, home) {
		fi, err := os.Lstat(linkPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return StatusInfo{}, fmt.Errorf("cliinstall: inspect %q: %w", linkPath, err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			if !opts.Force {
				continue
			}
		} else {
			rawTarget, err := os.Readlink(linkPath)
			if err != nil {
				return StatusInfo{}, fmt.Errorf("cliinstall: readlink %q: %w", linkPath, err)
			}
			if !opts.Force && !isArcMDTarget(rawTarget) {
				// Only remove symlinks that belong to ArcMD unless Force is set.
				if _, statErr := os.Stat(linkPath); statErr == nil {
					continue
				}
			}
		}
		if err := os.Remove(linkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return StatusInfo{}, fmt.Errorf("cliinstall: remove %q: %w", linkPath, err)
		}
	}

	for _, prof := range allKnownProfiles(home) {
		if err := removeProfileBlock(prof); err != nil {
			return StatusInfo{}, fmt.Errorf("cliinstall: clean shell profile %q: %w", prof, err)
		}
	}

	return statusPlatform(opts), nil
}

func chooseInstallDir(opts Options, home string) (string, error) {
	if d := strings.TrimSpace(opts.TargetDir); d != "" {
		norm := normalizeDir(d, home)
		if norm == "" {
			norm = filepath.Clean(d)
		}
		return norm, nil
	}
	sysDir := effectiveSystemBinDir(opts)
	if isDirWritable(sysDir) {
		return sysDir, nil
	}
	if home == "" {
		return "", fmt.Errorf("cliinstall: %s is not writable and home directory is unavailable", sysDir)
	}
	return userLocalBinDir(home), nil
}

func isDirWritable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	probe, err := os.CreateTemp(dir, ".arcmd-cli-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

func ensureSymlink(linkPath, binPath string, force bool) error {
	fi, err := os.Lstat(linkPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cliinstall: inspect %q: %w", linkPath, err)
	}
	if err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			if !force {
				return fmt.Errorf("cliinstall: %q already exists and is not a symlink", linkPath)
			}
		} else {
			existing, rErr := os.Readlink(linkPath)
			if rErr == nil {
				resolvedExisting := existing
				if !filepath.IsAbs(resolvedExisting) {
					resolvedExisting = filepath.Join(filepath.Dir(linkPath), resolvedExisting)
				}
				if eval, eErr := filepath.EvalSymlinks(linkPath); eErr == nil {
					resolvedExisting = eval
				}
				if sameDir(resolvedExisting, binPath, false) {
					return nil
				}
				_, statErr := os.Stat(linkPath)
				if !force && statErr == nil && !isArcMDTarget(existing) && !isArcMDTarget(resolvedExisting) {
					return fmt.Errorf("cliinstall: existing symlink %q points to unrelated target %q", linkPath, existing)
				}
			}
		}
	}

	// Atomically replace via a temporary symlink in the same directory so a
	// running script never observes a missing binary.
	tmpLink := filepath.Join(filepath.Dir(linkPath), fmt.Sprintf(".arcmd-link-%d-%d", os.Getpid(), tmpLinkSeq.Add(1)))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(binPath, tmpLink); err != nil {
		return fmt.Errorf("cliinstall: create symlink %q -> %q: %w", linkPath, binPath, err)
	}
	if err := os.Rename(tmpLink, linkPath); err != nil {
		_ = os.Remove(tmpLink)
		return fmt.Errorf("cliinstall: install symlink %q: %w", linkPath, err)
	}
	return nil
}

func findExecutableInPath(pathEnv, home string) (string, string) {
	if strings.TrimSpace(pathEnv) == "" {
		return "", ""
	}
	for _, entry := range filepath.SplitList(pathEnv) {
		dir := normalizeDir(entry, home)
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, unixBinName)
		fi, err := os.Stat(cand)
		if err != nil || fi.IsDir() {
			continue
		}
		if fi.Mode()&0o111 == 0 {
			continue
		}
		target := cand
		if eval, err := filepath.EvalSymlinks(cand); err == nil {
			target = eval
		}
		return cand, target
	}
	return "", ""
}

func allKnownProfiles(home string) []string {
	if home == "" {
		return nil
	}
	names := []string{".zprofile", ".zshrc", ".bashrc", ".bash_profile", ".profile"}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, filepath.Join(home, n))
	}
	return out
}

func shellProfilesToUpdate(home, shellOverride string) []string {
	if home == "" {
		return nil
	}
	shell := strings.TrimSpace(shellOverride)
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	base := strings.ToLower(filepath.Base(shell))
	exists := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && !fi.IsDir()
	}

	var out []string
	add := func(name string) {
		p := filepath.Join(home, name)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}

	switch {
	case strings.Contains(base, "zsh"):
		add(".zshrc")
		if runtime.GOOS == "darwin" || exists(filepath.Join(home, ".zprofile")) {
			add(".zprofile")
		}
	case strings.Contains(base, "bash"):
		add(".bashrc")
		if exists(filepath.Join(home, ".bash_profile")) {
			add(".bash_profile")
		} else if exists(filepath.Join(home, ".profile")) {
			add(".profile")
		}
	default:
		for _, name := range []string{".zprofile", ".zshrc", ".bashrc", ".bash_profile", ".profile"} {
			if exists(filepath.Join(home, name)) {
				add(name)
			}
		}
		if len(out) == 0 {
			if runtime.GOOS == "darwin" {
				add(".zshrc")
				add(".zprofile")
			} else {
				add(".profile")
			}
		}
	}
	return out
}

func buildProfileBlock(installDir, home string) string {
	var exportLine string
	if home != "" && sameDir(installDir, userLocalBinDir(home), false) {
		exportLine = `export PATH="$HOME/.local/bin:$PATH"`
	} else {
		quoted := "'" + strings.ReplaceAll(installDir, "'", `'\''`) + "'"
		exportLine = fmt.Sprintf(`export PATH=%s:"$PATH"`, quoted)
	}
	return profileBlockStart + "\n" + exportLine + "\n" + profileBlockEnd
}

func findProfilesWithBlock(home string) []string {
	var found []string
	for _, p := range allKnownProfiles(home) {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if hasProfileBlock(string(raw)) {
			found = append(found, p)
		}
	}
	return found
}

// profileRegisteredDirs extracts custom installation directories written into
// `# ArcMD CLI` blocks inside shell profiles so Status and Uninstall without
// explicit dir= still discover and clean up custom-directory symlinks.
func profileRegisteredDirs(home string) []string {
	var dirs []string
	for _, p := range allKnownProfiles(home) {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		content := string(raw)
		start, end := locateProfileBlock(content)
		if start < 0 || end <= start {
			continue
		}
		lines := strings.Split(content, "\n")
		for _, line := range lines[start+1 : end] {
			if dir := parseProfileExportDir(line, home); dir != "" {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}

func parseProfileExportDir(line, home string) string {
	t := strings.TrimSpace(line)
	const prefix = "export PATH="
	if !strings.HasPrefix(t, prefix) {
		return ""
	}
	val := strings.TrimSpace(t[len(prefix):])
	// Form 1: export PATH="$HOME/.local/bin:$PATH"
	if strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `:$PATH"`) {
		inner := strings.TrimSuffix(strings.TrimPrefix(val, `"`), `:$PATH"`)
		return normalizeDir(inner, home)
	}
	// Form 2: export PATH='/custom/dir':"$PATH"
	if strings.HasPrefix(val, `'`) && strings.HasSuffix(val, `':"$PATH"`) {
		inner := strings.TrimSuffix(strings.TrimPrefix(val, `'`), `':"$PATH"`)
		inner = strings.ReplaceAll(inner, `'\''`, `'`)
		return normalizeDir(inner, home)
	}
	return ""
}

func hasProfileBlock(content string) bool {
	start, end := locateProfileBlock(content)
	return start >= 0 && end >= start
}

func locateProfileBlock(content string) (int, int) {
	lines := strings.Split(content, "\n")
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if start < 0 && trimmed == profileBlockStart {
			start = i
			continue
		}
		if start >= 0 && trimmed == profileBlockEnd {
			return start, i
		}
	}
	return -1, -1
}

func markProfileBlockCreated(block string) string {
	return strings.Replace(block, profileBlockStart+"\n", profileBlockStart+"\n"+profileCreatedMarker+"\n", 1)
}

func blockHasCreatedMarker(content string) bool {
	start, end := locateProfileBlock(content)
	if start < 0 || end <= start {
		return false
	}
	lines := strings.Split(content, "\n")
	for _, line := range lines[start+1 : end] {
		if strings.TrimSpace(line) == profileCreatedMarker {
			return true
		}
	}
	return false
}

// resolveProfileTarget follows symlinks on shell profiles (such as dotfiles
// setups where ~/.zshrc -> ~/dotfiles/zshrc) so atomic writes update the real
// target file while preserving both the symlink itself and target permissions.
func resolveProfileTarget(path string) (target string, isSymlink bool, err error) {
	lfi, lerr := os.Lstat(path)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return path, false, nil
		}
		return "", false, lerr
	}
	if lfi.Mode()&os.ModeSymlink == 0 {
		return path, false, nil
	}
	resolved, rerr := filepath.EvalSymlinks(path)
	if rerr != nil {
		return "", true, fmt.Errorf("profile symlink %q points to missing target: %w", path, rerr)
	}
	return resolved, true, nil
}

func upsertProfileBlock(path, block string) error {
	target, isSymlink, err := resolveProfileTarget(path)
	if err != nil {
		return err
	}
	var existing string
	perm := os.FileMode(0o644)
	created := false
	if fi, err := os.Stat(target); err == nil {
		perm = fi.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		raw, rErr := os.ReadFile(target)
		if rErr != nil {
			return rErr
		}
		existing = string(raw)
		if !isSymlink && blockHasCreatedMarker(existing) {
			created = true
		}
	} else if !isSymlink && errors.Is(err, os.ErrNotExist) {
		created = true
	} else {
		return err
	}

	if created {
		block = markProfileBlockCreated(block)
	}
	next := replaceOrAppendBlock(existing, block)
	if next == existing {
		return nil
	}
	return fsutil.WriteFileAtomic(target, []byte(next), perm)
}

func replaceOrAppendBlock(existing, block string) string {
	lines := strings.Split(existing, "\n")
	start, end := locateProfileBlock(existing)
	blockLines := strings.Split(block, "\n")
	if start >= 0 && end >= start {
		var out []string
		out = append(out, lines[:start]...)
		out = append(out, blockLines...)
		out = append(out, lines[end+1:]...)
		res := strings.Join(out, "\n")
		if !strings.HasSuffix(res, "\n") {
			res += "\n"
		}
		return res
	}

	trimmed := strings.TrimRight(existing, "\n")
	if trimmed == "" {
		return block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

func removeProfileBlock(path string) error {
	target, isSymlink, err := resolveProfileTarget(path)
	if err != nil {
		// Leave dangling symlinks untouched during uninstall.
		if isSymlink {
			return nil
		}
		return err
	}
	fi, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	existing := string(raw)
	createdByArcMD := !isSymlink && blockHasCreatedMarker(existing)
	next, changed := stripProfileBlock(existing)
	if !changed {
		return nil
	}
	if next == "" && createdByArcMD {
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	perm := fi.Mode().Perm()
	if perm == 0 {
		perm = 0o644
	}
	return fsutil.WriteFileAtomic(target, []byte(next), perm)
}

func stripProfileBlock(existing string) (string, bool) {
	start, end := locateProfileBlock(existing)
	if start < 0 || end < start {
		return existing, false
	}
	lines := strings.Split(existing, "\n")
	before := lines[:start]
	after := lines[end+1:]

	// Trim one separating blank line that we inserted before the block.
	for len(before) > 0 && strings.TrimSpace(before[len(before)-1]) == "" {
		before = before[:len(before)-1]
	}
	// Avoid leading blank lines when block was at the top of the file.
	if len(before) == 0 {
		for len(after) > 0 && strings.TrimSpace(after[0]) == "" {
			after = after[1:]
		}
	}

	var out []string
	out = append(out, before...)
	if len(before) > 0 && len(after) > 0 && strings.TrimSpace(after[0]) != "" {
		out = append(out, "")
	}
	out = append(out, after...)
	res := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if res != "" {
		res += "\n"
	}
	return res, true
}
