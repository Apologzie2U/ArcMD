package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleSHA256SUMS(version string) string {
	return strings.Join([]string{
		strings.Repeat("a", 64) + "  arcmd-" + version + "-arm64.dmg",
		strings.Repeat("b", 64) + "  arcmd-" + version + "-amd64.dmg",
		strings.Repeat("c", 64) + "  arcmd-cli-" + version + "-darwin-arm64.tar.gz",
		strings.Repeat("d", 64) + "  arcmd-cli-" + version + "-darwin-amd64.tar.gz",
		strings.Repeat("e", 64) + "  arcmd-cli-" + version + "-linux-arm64.tar.gz",
		strings.Repeat("f", 64) + "  arcmd-cli-" + version + "-linux-amd64.tar.gz",
	}, "\n") + "\n"
}

func TestGenerateHomebrewTap(t *testing.T) {
	dir := t.TempDir()
	sumsPath := filepath.Join(dir, "SHA256SUMS.txt")
	// Include CRLF to verify tolerant parsing.
	if err := os.WriteFile(sumsPath, []byte(strings.ReplaceAll(sampleSHA256SUMS("0.9.3"), "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "tap")
	files, err := generateHomebrewTap("0.9.3", sumsPath, outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %v", files)
	}

	caskBytes, err := os.ReadFile(filepath.Join(outDir, "Casks", "arcmd.rb"))
	if err != nil {
		t.Fatal(err)
	}
	cask := string(caskBytes)
	if strings.Contains(cask, "\r") {
		t.Fatal("cask contains CRLF")
	}
	for _, want := range []string{
		`version "0.9.3"`,
		strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		`url "https://github.com/Ciao1019/ArcMD/releases/download/v#{version}/arcmd-#{version}-#{arch}.dmg"`,
		`binary "#{appdir}/ArcMD.app/Contents/MacOS/ArcMD", target: "arcmd"`,
	} {
		if !strings.Contains(cask, want) {
			t.Fatalf("cask missing %q:\n%s", want, cask)
		}
	}
	if strings.Contains(cask, "~/.arcmd") {
		t.Fatalf("cask zap must not delete ~/.arcmd:\n%s", cask)
	}
	if strings.Contains(cask, "conflicts_with") {
		t.Fatalf("cask must not use invalid conflicts_with formula stanza:\n%s", cask)
	}

	formulaBytes, err := os.ReadFile(filepath.Join(outDir, "Formula", "arcmd-cli.rb"))
	if err != nil {
		t.Fatal(err)
	}
	formula := string(formulaBytes)
	if strings.Contains(formula, "\r") {
		t.Fatal("formula contains CRLF")
	}
	for _, want := range []string{
		`class ArcmdCli < Formula`,
		`v0.9.3/arcmd-cli-0.9.3-darwin-arm64.tar.gz`,
		strings.Repeat("c", 64),
		strings.Repeat("d", 64),
		strings.Repeat("e", 64),
		strings.Repeat("f", 64),
		`bin.install "arcmd"`,
		`shell_output("#{bin}/arcmd version")`,
	} {
		if !strings.Contains(formula, want) {
			t.Fatalf("formula missing %q:\n%s", want, formula)
		}
	}
}

func TestGenerateHomebrewTapErrors(t *testing.T) {
	dir := t.TempDir()
	sumsPath := filepath.Join(dir, "SHA256SUMS.txt")
	if err := os.WriteFile(sumsPath, []byte(sampleSHA256SUMS("0.9.3")), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, badVer := range []string{"", "0.9.3-beta.1", "v0.9.3", "0.9"} {
		if _, err := generateHomebrewTap(badVer, sumsPath, filepath.Join(dir, "out")); err == nil {
			t.Fatalf("expected error for version %q", badVer)
		}
	}

	missingPath := filepath.Join(dir, "missing.txt")
	lines := strings.Split(strings.TrimSpace(sampleSHA256SUMS("0.9.3")), "\n")
	if err := os.WriteFile(missingPath, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generateHomebrewTap("0.9.3", missingPath, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected error for missing checksum")
	}

	badHashPath := filepath.Join(dir, "badhash.txt")
	if err := os.WriteFile(badHashPath, []byte("deadbeef  arcmd-0.9.3-arm64.dmg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generateHomebrewTap("0.9.3", badHashPath, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected error for short sha256")
	}
}
