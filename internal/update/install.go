package update

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
)

const fileListName = ".mygo-files"

// DisableReason explains why in-app automatic updates are disabled.
type DisableReason int

const (
	DisableNone DisableReason = iota
	DisableDev
	DisableReadOnly
	DisablePackageManager
	DisableLayoutMismatch
	DisableAppImage
)

func (r DisableReason) String() string {
	switch r {
	case DisableNone:
		return "none"
	case DisableDev:
		return "dev"
	case DisableReadOnly:
		return "read-only"
	case DisablePackageManager:
		return "package-manager"
	case DisableLayoutMismatch:
		return "layout-mismatch"
	case DisableAppImage:
		return "appimage"
	default:
		return "unknown"
	}
}

// WindowMessage returns the message shown in the update window when automatic updates are disabled.
func (r DisableReason) WindowMessage() string {
	switch r {
	case DisableAppImage:
		return i18n.T("请下载新版 AppImage，退出 ArcMD 后替换原文件，并授予新文件执行权限。")
	case DisablePackageManager:
		return i18n.T("此安装由系统包管理器（如 apt/dpkg、pacman）管理，请通过包管理器更新，或从 GitHub 下载新版本。")
	case DisableLayoutMismatch:
		return i18n.T("安装目录结构与应用内更新不兼容，已禁用自动更新以免污染目录。请通过包管理器或从 GitHub 下载新版本。")
	default:
		return i18n.T("这个版本无法自动更新：开发版本，或安装在无法写入的位置。可以从 GitHub 下载新版本。")
	}
}

// SettingsSummary returns the summary shown in the general settings section when automatic updates are disabled.
func (r DisableReason) SettingsSummary() string {
	switch r {
	case DisableAppImage:
		return i18n.T("AppImage 需手动下载并替换文件进行更新。")
	case DisablePackageManager:
		return i18n.T("由系统包管理器管理，请通过包管理器或 GitHub Releases 更新。")
	case DisableLayoutMismatch:
		return i18n.T("安装目录布局不兼容，已禁用应用内自动更新。")
	default:
		return i18n.T("开发版本或无法写入的安装位置不会自动更新。")
	}
}

// LinuxXDGDataDirs parses XDG_DATA_DIRS into clean, deduplicated POSIX absolute paths,
// falling back to "/usr/local/share" and "/usr/share" when empty, and ensuring "/usr/share" is included.
func LinuxXDGDataDirs(env string) []string {
	if strings.TrimSpace(env) == "" {
		return []string{"/usr/local/share", "/usr/share"}
	}
	var dirs []string
	seen := make(map[string]bool)
	for part := range strings.SplitSeq(env, ":") {
		if part == "" || !strings.HasPrefix(part, "/") {
			continue
		}
		clean := path.Clean(part)
		if !seen[clean] {
			seen[clean] = true
			dirs = append(dirs, clean)
		}
	}
	if !seen["/usr/share"] {
		dirs = append(dirs, "/usr/share")
	}
	return dirs
}

// DetectLinuxDisableReason inspects the running Linux installation to see whether it is
// managed by a system package manager or has a layout incompatible with in-app updates.
func DetectLinuxDisableReason(exePath, xdgDataDirs string) DisableReason {
	return detectLinuxDisableReason(exePath, LinuxXDGDataDirs(xdgDataDirs), exec.LookPath)
}

func detectLinuxDisableReason(exePath string, xdgDataDirs []string, lookPath func(string) (string, error)) DisableReason {
	if exePath == "" {
		return DisableNone
	}
	exe := exePath
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exe = resolved
	}
	target := filepath.Dir(exe)
	name := filepath.Base(exe)

	// Check 1: system package manager detection.
	// Portable installs keep <name>.desktop next to the executable; .deb / pacman installs place it under XDG data dirs.
	if _, err := os.Lstat(filepath.Join(target, name+".desktop")); errors.Is(err, fs.ErrNotExist) {
		for _, dir := range xdgDataDirs {
			desktopPath := filepath.Join(dir, "applications", name+".desktop")
			data, err := os.ReadFile(desktopPath)
			if err != nil {
				continue
			}
			cmd := parseDesktopExec(string(data))
			if cmd == "" {
				continue
			}
			if !strings.Contains(cmd, "/") && !strings.ContainsRune(cmd, filepath.Separator) {
				if lookPath == nil {
					continue
				}
				resolvedCmd, err := lookPath(cmd)
				if err != nil || resolvedCmd == "" {
					continue
				}
				cmd = resolvedCmd
			}
			if sameExecutable(cmd, exe) {
				return DisablePackageManager
			}
		}
	}

	// Check 2: .mygo-files layout consistency guard to avoid delta failure or swapFiles pollution.
	listBytes, err := os.ReadFile(filepath.Join(target, fileListName))
	if err == nil {
		for _, entry := range parseFileList(listBytes) {
			if _, err := os.Lstat(filepath.Join(target, entry)); errors.Is(err, fs.ErrNotExist) {
				return DisableLayoutMismatch
			}
		}
	}

	return DisableNone
}

// parseDesktopExec extracts the executable token from the Exec= key inside the [Desktop Entry] section.
func parseDesktopExec(content string) string {
	inEntry := false
	for rawLine := range strings.SplitSeq(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inEntry = line == "[Desktop Entry]"
			continue
		}
		if !inEntry {
			continue
		}
		val, ok := strings.CutPrefix(line, "Exec=")
		if !ok {
			continue
		}
		return firstExecToken(strings.TrimSpace(val))
	}
	return ""
}

func firstExecToken(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	if s[0] == '"' {
		escaped := false
		for i := 1; i < len(s); i++ {
			ch := s[i]
			if escaped {
				b.WriteByte(ch)
				escaped = false
				continue
			}
			if ch == '\\' {
				// MyGo's desktopExec doubles backslashes inside quotes; unescape one level.
				if i+1 < len(s) {
					escaped = true
					continue
				}
				b.WriteByte(ch)
				continue
			}
			if ch == '"' {
				break
			}
			if ch == '%' && i+1 < len(s) && s[i+1] == '%' {
				b.WriteByte('%')
				i++
				continue
			}
			b.WriteByte(ch)
		}
		return b.String()
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == ' ' || ch == '\t' {
			break
		}
		if ch == '%' && i+1 < len(s) && s[i+1] == '%' {
			b.WriteByte('%')
			i++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func sameExecutable(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if sa, errA := os.Stat(a); errA == nil {
		if sb, errB := os.Stat(b); errB == nil {
			return os.SameFile(sa, sb)
		}
	}
	ra := a
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		ra = resolved
	}
	rb := b
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		rb = resolved
	}
	return filepath.Clean(ra) == filepath.Clean(rb)
}

func parseFileList(b []byte) []string {
	var names []string
	for line := range strings.Lines(string(b)) {
		if n := strings.TrimRight(line, "\r\n"); validFileListName(n) {
			names = append(names, n)
		}
	}
	return names
}

func validFileListName(name string) bool {
	return name != "" && name != "." && name != ".." && name != fileListName &&
		!strings.ContainsAny(name, "/\\\x00\r\n")
}
