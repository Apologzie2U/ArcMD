package cliinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func createFakeArcMDBinary(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho arcmd\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	return p
}

func TestUnixInstallSystemBinAndUninstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	sysBin := filepath.Join(tmp, "sysbin")
	appDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sysBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binV1 := createFakeArcMDBinary(t, appDir, "arcmd")
	binV2 := createFakeArcMDBinary(t, appDir, "arcmd-v2")

	opts := Options{
		HomeDir:      home,
		SystemBinDir: sysBin,
		PathEnv:      sysBin,
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}

	// Initially not installed.
	st := Status(opts)
	if st.Installed || st.InPATH {
		t.Fatalf("expected uninstalled initially, got %+v", st)
	}

	// Install prefers writable SystemBinDir and does not touch shell profiles when already in PATH.
	st, err := Install(binV1, opts)
	if err != nil {
		t.Fatalf("Install v1: %v", err)
	}
	wantLink := filepath.Join(sysBin, "arcmd")
	if !st.Installed || !st.InPATH || st.NeedsRestart {
		t.Fatalf("expected installed & in PATH without restart, got %+v", st)
	}
	if st.LinkPath != wantLink {
		t.Fatalf("LinkPath = %q, want %q", st.LinkPath, wantLink)
	}
	if !sameDir(st.TargetPath, binV1, false) {
		t.Fatalf("TargetPath = %q, want %q", st.TargetPath, binV1)
	}
	if len(st.ShellProfiles) != 0 {
		t.Fatalf("expected no shell profiles touched when sysBin in PATH, got %v", st.ShellProfiles)
	}

	// Updating symlink to a newer ArcMD binary succeeds cleanly.
	st, err = Install(binV2, opts)
	if err != nil {
		t.Fatalf("Install v2: %v", err)
	}
	if !sameDir(st.TargetPath, binV2, false) {
		t.Fatalf("TargetPath after update = %q, want %q", st.TargetPath, binV2)
	}

	// Uninstall removes the symlink cleanly.
	st, err = Uninstall(opts)
	if err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if st.Installed || st.InPATH {
		t.Fatalf("expected uninstalled after Uninstall, got %+v", st)
	}
	if _, err := os.Lstat(wantLink); !os.IsNotExist(err) {
		t.Fatalf("expected symlink removed, lstat err = %v", err)
	}

	// Second Uninstall is idempotent.
	st, err = Uninstall(opts)
	if err != nil {
		t.Fatalf("second Uninstall: %v", err)
	}
	if st.Installed {
		t.Fatalf("expected uninstalled, got %+v", st)
	}
}

func TestUnixFallbackLocalBinAndShellProfiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	appDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-populate ~/.zshrc to verify existing user config is preserved.
	zshrc := filepath.Join(home, ".zshrc")
	origZshrc := "# my shell config\nexport EDITOR=vim\n"
	if err := os.WriteFile(zshrc, []byte(origZshrc), 0o644); err != nil {
		t.Fatal(err)
	}

	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	// Point SystemBinDir to a non-existent path so Install falls back to ~/.local/bin.
	opts := Options{
		HomeDir:      home,
		SystemBinDir: filepath.Join(tmp, "missing-sysbin"),
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}

	st, err := Install(bin, opts)
	if err != nil {
		t.Fatalf("Install fallback: %v", err)
	}
	wantLink := filepath.Join(home, ".local", "bin", "arcmd")
	if !st.Installed || st.InPATH || !st.NeedsRestart {
		t.Fatalf("expected installed, !InPATH, NeedsRestart=true, got %+v", st)
	}
	if st.LinkPath != wantLink {
		t.Fatalf("LinkPath = %q, want %q", st.LinkPath, wantLink)
	}
	if len(st.ShellProfiles) == 0 {
		t.Fatalf("expected ShellProfiles populated, got %+v", st)
	}

	raw, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if !strings.Contains(content, "export EDITOR=vim") {
		t.Fatalf("existing zshrc content lost: %q", content)
	}
	if !strings.Contains(content, "# ArcMD CLI") || !strings.Contains(content, `export PATH="$HOME/.local/bin:$PATH"`) || !strings.Contains(content, "# End ArcMD CLI") {
		t.Fatalf("missing marked block in zshrc: %q", content)
	}

	// Re-installing must be idempotent (exactly one marked block).
	if _, err := Install(bin, opts); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	raw2, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(raw2), "# ArcMD CLI"); count != 1 {
		t.Fatalf("expected 1 marked block after re-install, got %d:\n%s", count, string(raw2))
	}

	// If PATH later includes ~/.local/bin, Status reports InPATH=true and NeedsRestart=false.
	optsWithPath := opts
	optsWithPath.PathEnv = filepath.Join(home, ".local", "bin") + ":/usr/bin:/bin"
	st2 := Status(optsWithPath)
	if !st2.Installed || !st2.InPATH || st2.NeedsRestart {
		t.Fatalf("expected Installed & InPATH & !NeedsRestart once PATH refreshed, got %+v", st2)
	}

	// Uninstall removes both the symlink and the marked block, restoring original zshrc cleanly.
	st3, err := Uninstall(opts)
	if err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if st3.Installed || len(st3.ShellProfiles) != 0 {
		t.Fatalf("expected clean uninstall, got %+v", st3)
	}
	rawAfter, err := os.ReadFile(zshrc)
	if err != nil {
		t.Fatal(err)
	}
	if string(rawAfter) != origZshrc {
		t.Fatalf("zshrc after uninstall = %q, want %q", string(rawAfter), origZshrc)
	}
}

func TestUnixNeverOverwritesUnrelatedRegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	targetDir := filepath.Join(tmp, "bin")
	appDir := filepath.Join(tmp, "app")
	for _, d := range []string{home, targetDir, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	unrelated := filepath.Join(targetDir, "arcmd")
	if err := os.WriteFile(unrelated, []byte("unrelated binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := createFakeArcMDBinary(t, appDir, "arcmd")

	opts := Options{
		HomeDir:    home,
		TargetDir:  targetDir,
		PathEnv:    targetDir,
		PathEnvSet: true,
	}

	// Install without Force must refuse.
	if _, err := Install(bin, opts); err == nil {
		t.Fatalf("expected Install to refuse overwriting unrelated non-symlink file")
	}
	got, err := os.ReadFile(unrelated)
	if err != nil || string(got) != "unrelated binary" {
		t.Fatalf("unrelated file was modified: %q, err=%v", string(got), err)
	}

	// Uninstall without Force must not delete the unrelated file.
	if _, err := Uninstall(opts); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file should remain untouched: %v", err)
	}

	// Install with Force succeeds and replaces with symlink.
	optsForce := opts
	optsForce.Force = true
	st, err := Install(bin, optsForce)
	if err != nil {
		t.Fatalf("Install with Force: %v", err)
	}
	if !st.Installed || !st.InPATH {
		t.Fatalf("expected installed after Force, got %+v", st)
	}
}

func TestUnixBrokenSymlinkDetectedAndRepaired(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	targetDir := filepath.Join(tmp, "bin")
	appDir := filepath.Join(tmp, "app")
	for _, d := range []string{home, targetDir, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	linkPath := filepath.Join(targetDir, "arcmd")
	if err := os.Symlink(filepath.Join(tmp, "gone", "arcmd"), linkPath); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		HomeDir:    home,
		TargetDir:  targetDir,
		PathEnv:    targetDir,
		PathEnvSet: true,
	}

	st := Status(opts)
	if st.Installed {
		t.Fatalf("expected broken symlink to report Installed=false, got %+v", st)
	}
	if st.LinkPath != linkPath {
		t.Fatalf("expected LinkPath=%q, got %q", linkPath, st.LinkPath)
	}

	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	st, err := Install(bin, opts)
	if err != nil {
		t.Fatalf("Install over broken symlink: %v", err)
	}
	if !st.Installed || !st.InPATH {
		t.Fatalf("expected repaired symlink, got %+v", st)
	}
}

func TestUnixBashProfileUpdateAndClean(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	appDir := filepath.Join(tmp, "app")
	for _, d := range []string{home, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	opts := Options{
		HomeDir:      home,
		SystemBinDir: filepath.Join(tmp, "no-sysbin"),
		PathEnv:      "/usr/bin",
		PathEnvSet:   true,
		Shell:        "/bin/bash",
	}

	st, err := Install(bin, opts)
	if err != nil {
		t.Fatalf("Install bash: %v", err)
	}
	bashrc := filepath.Join(home, ".bashrc")
	raw, err := os.ReadFile(bashrc)
	if err != nil {
		t.Fatalf("expected .bashrc created: %v", err)
	}
	if !strings.Contains(string(raw), "# ArcMD CLI") {
		t.Fatalf("expected ArcMD CLI block in .bashrc, got %q", string(raw))
	}
	if !st.NeedsRestart {
		t.Fatalf("expected NeedsRestart=true, got %+v", st)
	}
}

func TestInstallRejectsMissingBinaryAndResolvesEmptyBinPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	targetDir := filepath.Join(tmp, "bin")
	for _, d := range []string{home, targetDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{
		HomeDir:    home,
		TargetDir:  targetDir,
		PathEnv:    targetDir,
		PathEnvSet: true,
	}

	if _, err := Install(filepath.Join(tmp, "does-not-exist"), opts); err == nil {
		t.Fatalf("expected error for missing binary path")
	}

	// Empty binPath resolves the running test executable.
	st, err := Install("", opts)
	if err != nil {
		t.Fatalf("Install with empty binPath: %v", err)
	}
	if !st.Installed || !st.InPATH || st.TargetPath == "" {
		t.Fatalf("expected installed with resolved executable, got %+v", st)
	}
}

func TestPreferCompanionCLIBinary(t *testing.T) {
	dir := t.TempDir()
	desktopUnix := createFakeArcMDBinary(t, dir, "ArcMD")
	if got := preferCompanionCLI(desktopUnix); got != desktopUnix {
		t.Fatalf("without companion: got %q, want %q", got, desktopUnix)
	}
	companionUnix := createFakeArcMDBinary(t, dir, "arcmd-cli")
	if got := preferCompanionCLI(desktopUnix); got != companionUnix {
		t.Fatalf("with unix companion: got %q, want %q", got, companionUnix)
	}

	winDir := t.TempDir()
	desktopWin := createFakeArcMDBinary(t, winDir, "ArcMD.exe")
	companionWin := createFakeArcMDBinary(t, winDir, "arcmd-cli.exe")
	if got := preferCompanionCLI(desktopWin); got != companionWin {
		t.Fatalf("with windows companion: got %q, want %q", got, companionWin)
	}
}

func TestUnixCustomDirStatusAndUninstallWithoutTargetDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	appDir := filepath.Join(tmp, "app")
	customBin := filepath.Join(tmp, "custom-bin")
	for _, d := range []string{home, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	missingSys := filepath.Join(tmp, "missing-sysbin")

	installOpts := Options{
		HomeDir:      home,
		TargetDir:    customBin,
		SystemBinDir: missingSys,
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}
	st, err := Install(bin, installOpts)
	if err != nil {
		t.Fatalf("Install into customDir: %v", err)
	}
	wantLink := filepath.Join(customBin, "arcmd")
	if !st.Installed || st.LinkPath != wantLink {
		t.Fatalf("unexpected install status: %+v", st)
	}

	// Status without TargetDir must still discover the custom-dir symlink via the profile block.
	plainOpts := Options{
		HomeDir:      home,
		SystemBinDir: missingSys,
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}
	st = Status(plainOpts)
	if !st.Installed || st.LinkPath != wantLink {
		t.Fatalf("Status without TargetDir failed to discover custom dir: %+v", st)
	}

	// Uninstall without TargetDir must remove BOTH the custom-dir symlink and the profile PATH block,
	// and delete profile files that were newly created by Install instead of leaving 0-byte leftovers.
	st, err = Uninstall(plainOpts)
	if err != nil {
		t.Fatalf("Uninstall without TargetDir: %v", err)
	}
	if st.Installed || len(st.ShellProfiles) != 0 {
		t.Fatalf("expected fully uninstalled, got %+v", st)
	}
	if _, err := os.Lstat(wantLink); !os.IsNotExist(err) {
		t.Fatalf("expected custom-dir symlink %q to be removed, lstat err=%v", wantLink, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".zshrc")); !os.IsNotExist(err) {
		t.Fatalf("expected newly created .zshrc to be removed on uninstall, stat err=%v", err)
	}

	// A pre-existing empty profile file must NOT be deleted on uninstall.
	preExistingEmpty := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(preExistingEmpty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(bin, installOpts); err != nil {
		t.Fatalf("re-install with pre-existing empty .zshrc: %v", err)
	}
	if _, err := Uninstall(plainOpts); err != nil {
		t.Fatalf("uninstall with pre-existing empty .zshrc: %v", err)
	}
	if fi, err := os.Stat(preExistingEmpty); err != nil || fi.Size() != 0 {
		t.Fatalf("expected pre-existing empty .zshrc preserved, err=%v fi=%v", err, fi)
	}
}

func TestUnixSymlinkProfilePreservedOnInstallAndUninstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	dotfiles := filepath.Join(tmp, "dotfiles")
	appDir := filepath.Join(tmp, "app")
	customBin := filepath.Join(tmp, "custom-bin")
	for _, d := range []string{home, dotfiles, appDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	realZshrc := filepath.Join(dotfiles, "zshrc")
	origContent := "# dotfiles managed zshrc\nexport LANG=en_US.UTF-8\n"
	if err := os.WriteFile(realZshrc, []byte(origContent), 0o600); err != nil {
		t.Fatal(err)
	}
	linkZshrc := filepath.Join(home, ".zshrc")
	if err := os.Symlink(realZshrc, linkZshrc); err != nil {
		t.Fatal(err)
	}

	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	missingSys := filepath.Join(tmp, "missing-sysbin")
	installOpts := Options{
		HomeDir:      home,
		TargetDir:    customBin,
		SystemBinDir: missingSys,
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}

	if _, err := Install(bin, installOpts); err != nil {
		t.Fatalf("Install with symlink .zshrc: %v", err)
	}

	// ~/.zshrc must remain a symlink pointing to dotfiles/zshrc.
	lfi, err := os.Lstat(linkZshrc)
	if err != nil || lfi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected .zshrc to remain a symlink, lstat err=%v mode=%v", err, lfi.Mode())
	}
	gotTarget, err := os.Readlink(linkZshrc)
	if err != nil || gotTarget != realZshrc {
		t.Fatalf("symlink target changed: got %q, want %q (err=%v)", gotTarget, realZshrc, err)
	}

	// Real dotfiles target must contain the ArcMD block AND preserve 0600 permissions.
	targetInfo, err := os.Stat(realZshrc)
	if err != nil {
		t.Fatal(err)
	}
	if targetInfo.Mode().Perm() != 0o600 {
		t.Fatalf("dotfiles target perm = %#o, want 0600", targetInfo.Mode().Perm())
	}
	afterInstall, err := os.ReadFile(realZshrc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(afterInstall), "# ArcMD CLI") || !strings.Contains(string(afterInstall), "export LANG=en_US.UTF-8") {
		t.Fatalf("unexpected dotfiles zshrc after install:\n%s", string(afterInstall))
	}

	// Uninstall must cleanly strip block from dotfiles target while keeping symlink & 0600 mode intact.
	plainOpts := Options{
		HomeDir:      home,
		SystemBinDir: missingSys,
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}
	if _, err := Uninstall(plainOpts); err != nil {
		t.Fatalf("Uninstall with symlink .zshrc: %v", err)
	}
	lfiAfter, err := os.Lstat(linkZshrc)
	if err != nil || lfiAfter.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected .zshrc to remain a symlink after uninstall, err=%v", err)
	}
	targetInfoAfter, err := os.Stat(realZshrc)
	if err != nil || targetInfoAfter.Mode().Perm() != 0o600 {
		t.Fatalf("dotfiles target perm after uninstall = %#o (err=%v), want 0600", targetInfoAfter.Mode().Perm(), err)
	}
	afterUninstall, err := os.ReadFile(realZshrc)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterUninstall) != origContent {
		t.Fatalf("dotfiles zshrc after uninstall = %q, want %q", string(afterUninstall), origContent)
	}

	// Dangling symlink must never be overwritten with a regular file, and a failed
	// install must not leave an orphaned symlink or newly created target directory.
	danglingHome := filepath.Join(tmp, "dangling-home")
	danglingBin := filepath.Join(tmp, "dangling-bin")
	if err := os.MkdirAll(danglingHome, 0o755); err != nil {
		t.Fatal(err)
	}
	danglingLink := filepath.Join(danglingHome, ".zshrc")
	if err := os.Symlink(filepath.Join(dotfiles, "missing-zshrc"), danglingLink); err != nil {
		t.Fatal(err)
	}
	danglingOpts := installOpts
	danglingOpts.HomeDir = danglingHome
	danglingOpts.TargetDir = danglingBin
	if _, err := Install(bin, danglingOpts); err == nil {
		t.Fatalf("expected Install to refuse overwriting dangling symlink .zshrc")
	}
	if dfi, err := os.Lstat(danglingLink); err != nil || dfi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("dangling symlink was altered: err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(danglingBin, "arcmd")); !os.IsNotExist(err) {
		t.Fatalf("failed install left orphan symlink behind: err=%v", err)
	}
	if _, err := os.Stat(danglingBin); !os.IsNotExist(err) {
		t.Fatalf("failed install left newly created bin dir behind: err=%v", err)
	}
}

func TestUnixTargetDirTildeExpansion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-only test")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	appDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := createFakeArcMDBinary(t, appDir, "arcmd")
	opts := Options{
		HomeDir:      home,
		TargetDir:    "~/mybin",
		SystemBinDir: filepath.Join(tmp, "missing-sysbin"),
		PathEnv:      "/usr/bin:/bin",
		PathEnvSet:   true,
		Shell:        "/bin/zsh",
	}
	st, err := Install(bin, opts)
	if err != nil {
		t.Fatalf("Install with ~/mybin: %v", err)
	}
	wantLink := filepath.Join(home, "mybin", "arcmd")
	if !st.Installed || st.LinkPath != wantLink {
		t.Fatalf("Install status = %+v, want Installed=true LinkPath=%q", st, wantLink)
	}
	if _, err := os.Lstat(wantLink); err != nil {
		t.Fatalf("expected symlink at %q: %v", wantLink, err)
	}
	if _, err := Uninstall(opts); err != nil {
		t.Fatalf("Uninstall with ~/mybin: %v", err)
	}
	if _, err := os.Lstat(wantLink); !os.IsNotExist(err) {
		t.Fatalf("expected symlink removed after uninstall, err=%v", err)
	}
}
