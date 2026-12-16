package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	stableVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	sha256HexRe     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type homebrewChecksums struct {
	dmgArm64       string
	dmgAmd64       string
	cliDarwinArm64 string
	cliDarwinAmd64 string
	cliLinuxArm64  string
	cliLinuxAmd64  string
}

func parseChecksums(data []byte) (map[string]string, error) {
	sums := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		hash, name, ok := strings.Cut(line, "  ")
		if !ok || name == "" {
			return nil, fmt.Errorf("line %d: expected '<sha256>  <filename>'", i+1)
		}
		hash = strings.ToLower(hash)
		if !sha256HexRe.MatchString(hash) {
			return nil, fmt.Errorf("line %d: invalid sha256 %q for %s", i+1, hash, name)
		}
		sums[name] = hash
	}
	return sums, nil
}

func resolveHomebrewChecksums(version string, sums map[string]string) (homebrewChecksums, error) {
	need := func(name string) (string, error) {
		hash, ok := sums[name]
		if !ok || !sha256HexRe.MatchString(hash) {
			return "", fmt.Errorf("missing or invalid sha256 for %s", name)
		}
		return hash, nil
	}
	var out homebrewChecksums
	var err error
	if out.dmgArm64, err = need(fmt.Sprintf("arcmd-%s-arm64.dmg", version)); err != nil {
		return out, err
	}
	if out.dmgAmd64, err = need(fmt.Sprintf("arcmd-%s-amd64.dmg", version)); err != nil {
		return out, err
	}
	if out.cliDarwinArm64, err = need(fmt.Sprintf("arcmd-cli-%s-darwin-arm64.tar.gz", version)); err != nil {
		return out, err
	}
	if out.cliDarwinAmd64, err = need(fmt.Sprintf("arcmd-cli-%s-darwin-amd64.tar.gz", version)); err != nil {
		return out, err
	}
	if out.cliLinuxArm64, err = need(fmt.Sprintf("arcmd-cli-%s-linux-arm64.tar.gz", version)); err != nil {
		return out, err
	}
	if out.cliLinuxAmd64, err = need(fmt.Sprintf("arcmd-cli-%s-linux-amd64.tar.gz", version)); err != nil {
		return out, err
	}
	return out, nil
}

func renderHomebrewCask(version string, c homebrewChecksums) string {
	return fmt.Sprintf(`cask "arcmd" do
  arch arm: "arm64", intel: "amd64"

  version "%s"
  sha256 arm:   "%s",
         intel: "%s"

  url "https://github.com/Ciao1019/ArcMD/releases/download/v#{version}/arcmd-#{version}-#{arch}.dmg"
  name "ArcMD"
  desc "Arc-inspired native Markdown editor written in Go"
  homepage "https://arcmd.wl.do/"

  livecheck do
    url :url
    strategy :github_latest
  end

  auto_updates true
  depends_on macos: :monterey

  app "ArcMD.app"
  binary "#{appdir}/ArcMD.app/Contents/MacOS/ArcMD", target: "arcmd"

  zap trash: [
    "~/Library/Application Support/ArcMD",
    "~/Library/Caches/com.cizai.arcmd",
    "~/Library/Preferences/com.cizai.arcmd.plist",
    "~/Library/Saved Application State/com.cizai.arcmd.savedState",
  ]
end
`, version, c.dmgArm64, c.dmgAmd64)
}

func renderHomebrewFormula(version string, c homebrewChecksums) string {
	return fmt.Sprintf(`class ArcmdCli < Formula
  desc "Standalone CLI and TUI for ArcMD spaces and Markdown documents"
  homepage "https://arcmd.wl.do/"
  license "MIT"

  livecheck do
    url :stable
    strategy :github_latest
  end

  on_macos do
    on_arm do
      url "https://github.com/Ciao1019/ArcMD/releases/download/v%s/arcmd-cli-%s-darwin-arm64.tar.gz"
      sha256 "%s"
    end
    on_intel do
      url "https://github.com/Ciao1019/ArcMD/releases/download/v%s/arcmd-cli-%s-darwin-amd64.tar.gz"
      sha256 "%s"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Ciao1019/ArcMD/releases/download/v%s/arcmd-cli-%s-linux-arm64.tar.gz"
      sha256 "%s"
    end
    on_intel do
      url "https://github.com/Ciao1019/ArcMD/releases/download/v%s/arcmd-cli-%s-linux-amd64.tar.gz"
      sha256 "%s"
    end
  end

  def install
    bin.install "arcmd"
  end

  def caveats
    <<~EOS
      If you installed the macOS desktop app via:
        brew install --cask ciao1019/tap/arcmd
      it already links the `+"`arcmd`"+` command, so you do not need both.
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/arcmd version")
  end
end
`,
		version, version, c.cliDarwinArm64,
		version, version, c.cliDarwinAmd64,
		version, version, c.cliLinuxArm64,
		version, version, c.cliLinuxAmd64,
	)
}

func generateHomebrewTap(version, checksumsPath, outDir string) ([]string, error) {
	if !stableVersionRe.MatchString(version) {
		return nil, fmt.Errorf("homebrew tap requires a stable X.Y.Z version, got %q", version)
	}
	raw, err := os.ReadFile(checksumsPath)
	if err != nil {
		return nil, err
	}
	sums, err := parseChecksums(raw)
	if err != nil {
		return nil, fmt.Errorf("parse checksums %s: %w", checksumsPath, err)
	}
	resolved, err := resolveHomebrewChecksums(version, sums)
	if err != nil {
		return nil, err
	}
	caskPath := filepath.Join(outDir, "Casks", "arcmd.rb")
	formulaPath := filepath.Join(outDir, "Formula", "arcmd-cli.rb")
	for _, item := range []struct {
		path    string
		content string
	}{
		{path: caskPath, content: renderHomebrewCask(version, resolved)},
		{path: formulaPath, content: renderHomebrewFormula(version, resolved)},
	} {
		if err := os.MkdirAll(filepath.Dir(item.path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(item.path, []byte(item.content), 0o644); err != nil {
			return nil, err
		}
	}
	return []string{caskPath, formulaPath}, nil
}
