package update

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/i18n"
)

func TestLinuxXDGDataDirs(t *testing.T) {
	if got := LinuxXDGDataDirs(""); !reflect.DeepEqual(got, []string{"/usr/local/share", "/usr/share"}) {
		t.Fatalf("empty env: got %q", got)
	}
	if got := LinuxXDGDataDirs("   "); !reflect.DeepEqual(got, []string{"/usr/local/share", "/usr/share"}) {
		t.Fatalf("blank env: got %q", got)
	}
	got := LinuxXDGDataDirs(":relative/path:/opt/share/:/usr/local/share:/opt/share::")
	want := []string{"/opt/share", "/usr/local/share", "/usr/share"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("custom env: got %q, want %q", got, want)
	}
	gotWithUsrShare := LinuxXDGDataDirs("/usr/share/:/var/lib/flatpak/exports/share")
	wantWithUsrShare := []string{"/usr/share", "/var/lib/flatpak/exports/share"}
	if !reflect.DeepEqual(gotWithUsrShare, wantWithUsrShare) {
		t.Fatalf("with /usr/share: got %q, want %q", gotWithUsrShare, wantWithUsrShare)
	}
}

func TestParseDesktopExec(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name: "standard unquoted with %U",
			content: `[Desktop Entry]
Type=Application
Name=ArcMD
Exec=/opt/arcmd/arcmd %U
`,
			want: "/opt/arcmd/arcmd",
		},
		{
			name: "quoted path with spaces and escaped quote and percent",
			content: `[Desktop Entry]
Exec="/opt/My \"App\"/100%% bin/arcmd" --flag %U
`,
			want: `/opt/My "App"/100% bin/arcmd`,
		},
		{
			name: "bare command name",
			content: `[Desktop Entry]
Exec=arcmd %F
`,
			want: "arcmd",
		},
		{
			name: "ignore other sections and comments",
			content: `# comment
[Desktop Action NewWindow]
Exec=/usr/bin/other --new

[Desktop Entry]
# Exec=/wrong
Exec=/opt/arcmd/arcmd
`,
			want: "/opt/arcmd/arcmd",
		},
		{
			name: "no desktop entry section",
			content: `[Desktop Action NewWindow]
Exec=/opt/arcmd/arcmd
`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseDesktopExec(tc.content); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDetectLinuxDisableReason(t *testing.T) {
	writeFile := func(t *testing.T, p, content string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("deb or pacman layout even when writable", func(t *testing.T) {
		root := t.TempDir()
		opt := filepath.Join(root, "opt", "arcmd")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(opt, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		writeFile(t, filepath.Join(opt, "LICENSE"), "MIT", 0o644)
		writeFile(t, filepath.Join(opt, fileListName), "LICENSE\narcmd\narcmd.desktop\n", 0o644)
		writeFile(t, filepath.Join(share, "applications", "arcmd.desktop"), "[Desktop Entry]\nExec="+exe+" %U\n", 0o644)

		got := detectLinuxDisableReason(exe, []string{share}, nil)
		if got != DisablePackageManager {
			t.Fatalf("got %v, want %v", got, DisablePackageManager)
		}
	})

	t.Run("launched via symlink with symlink Exec", func(t *testing.T) {
		root := t.TempDir()
		opt := filepath.Join(root, "opt", "arcmd")
		bin := filepath.Join(root, "usr", "bin", "arcmd")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(opt, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, bin); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(share, "applications", "arcmd.desktop"), "[Desktop Entry]\nExec="+bin+" %U\n", 0o644)

		got := detectLinuxDisableReason(bin, []string{share}, nil)
		if got != DisablePackageManager {
			t.Fatalf("got %v, want %v", got, DisablePackageManager)
		}
	})

	t.Run("launched via symlink with bare command Exec via lookPath", func(t *testing.T) {
		root := t.TempDir()
		opt := filepath.Join(root, "opt", "arcmd")
		bin := filepath.Join(root, "usr", "bin", "arcmd")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(opt, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, bin); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(share, "applications", "arcmd.desktop"), "[Desktop Entry]\nExec=arcmd %U\n", 0o644)

		lookPath := func(cmd string) (string, error) {
			if cmd == "arcmd" {
				return bin, nil
			}
			return "", errors.New("not found")
		}
		got := detectLinuxDisableReason(bin, []string{share}, lookPath)
		if got != DisablePackageManager {
			t.Fatalf("got %v, want %v", got, DisablePackageManager)
		}
	})

	t.Run("layout mismatch when system desktop absent and .mygo-files misses entries", func(t *testing.T) {
		root := t.TempDir()
		opt := filepath.Join(root, "opt", "arcmd")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(opt, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		writeFile(t, filepath.Join(opt, "LICENSE"), "MIT", 0o644)
		writeFile(t, filepath.Join(opt, fileListName), "LICENSE\narcmd\narcmd.desktop\narcmd.png\narcmd.xml\n", 0o644)

		got := detectLinuxDisableReason(exe, []string{share}, nil)
		if got != DisableLayoutMismatch {
			t.Fatalf("got %v, want %v", got, DisableLayoutMismatch)
		}
	})

	t.Run("portable tar.gz layout with all entries present", func(t *testing.T) {
		root := t.TempDir()
		appDir := filepath.Join(root, "home", "user", ".local", "arcmd.app")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(appDir, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		writeFile(t, filepath.Join(appDir, "LICENSE"), "MIT", 0o644)
		writeFile(t, filepath.Join(appDir, "arcmd.desktop"), "[Desktop Entry]\nExec=arcmd\n", 0o644)
		writeFile(t, filepath.Join(appDir, "arcmd.png"), "png", 0o644)
		writeFile(t, filepath.Join(appDir, "arcmd.xml"), "<mime-info/>", 0o644)
		writeFile(t, filepath.Join(appDir, fileListName), "LICENSE\narcmd\narcmd.desktop\narcmd.png\narcmd.xml\n", 0o644)

		got := detectLinuxDisableReason(exe, []string{share}, nil)
		if got != DisableNone {
			t.Fatalf("got %v, want %v", got, DisableNone)
		}
	})

	t.Run("legacy portable layout without .mygo-files", func(t *testing.T) {
		root := t.TempDir()
		appDir := filepath.Join(root, "portable")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(appDir, "arcmd")
		writeFile(t, exe, "bin", 0o755)

		got := detectLinuxDisableReason(exe, []string{share}, nil)
		if got != DisableNone {
			t.Fatalf("got %v, want %v", got, DisableNone)
		}
	})

	t.Run("system desktop pointing to another binary", func(t *testing.T) {
		root := t.TempDir()
		appDir := filepath.Join(root, "portable")
		otherExe := filepath.Join(root, "other", "arcmd")
		share := filepath.Join(root, "usr", "share")
		exe := filepath.Join(appDir, "arcmd")
		writeFile(t, exe, "bin", 0o755)
		writeFile(t, otherExe, "other", 0o755)
		writeFile(t, filepath.Join(share, "applications", "arcmd.desktop"), "[Desktop Entry]\nExec="+otherExe+" %U\n", 0o644)

		got := detectLinuxDisableReason(exe, []string{share}, nil)
		if got != DisableNone {
			t.Fatalf("got %v, want %v", got, DisableNone)
		}
	})
}

func TestDisableReasonMessages(t *testing.T) {
	reasons := []DisableReason{DisableDev, DisableReadOnly, DisablePackageManager, DisableLayoutMismatch, DisableAppImage}
	for _, r := range reasons {
		if r.String() == "" || r.String() == "unknown" {
			t.Fatalf("unexpected String() for %v: %q", r, r.String())
		}
		if r.WindowMessage() == "" || r.SettingsSummary() == "" {
			t.Fatalf("empty message for %v", r)
		}
	}
	if DisableNone.String() != "none" {
		t.Fatalf("DisableNone.String() = %q", DisableNone.String())
	}

	i18n.SetLanguage("zh-Hans")
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	pkgZH := DisablePackageManager.WindowMessage()
	sumZH := DisablePackageManager.SettingsSummary()
	layZH := DisableLayoutMismatch.WindowMessage()
	laySumZH := DisableLayoutMismatch.SettingsSummary()
	imageZH := DisableAppImage.WindowMessage()
	imageSumZH := DisableAppImage.SettingsSummary()
	for _, lang := range []string{"en", "zh-Hant"} {
		i18n.SetLanguage(lang)
		if got := DisableAppImage.WindowMessage(); got == "" || got == imageZH {
			t.Fatalf("missing %s AppImage window message: %q", lang, got)
		}
		if got := DisableAppImage.SettingsSummary(); got == "" || got == imageSumZH {
			t.Fatalf("missing %s AppImage settings summary: %q", lang, got)
		}
	}

	i18n.SetLanguage("en")
	if got := DisablePackageManager.WindowMessage(); got == "" || got == pkgZH {
		t.Fatalf("missing English translation for package-manager window message: %q", got)
	}
	if got := DisablePackageManager.SettingsSummary(); got == "" || got == sumZH {
		t.Fatalf("missing English translation for package-manager settings summary: %q", got)
	}
	if got := DisableLayoutMismatch.WindowMessage(); got == "" || got == layZH {
		t.Fatalf("missing English translation for layout-mismatch window message: %q", got)
	}
	if got := DisableLayoutMismatch.SettingsSummary(); got == "" || got == laySumZH {
		t.Fatalf("missing English translation for layout-mismatch settings summary: %q", got)
	}
}
