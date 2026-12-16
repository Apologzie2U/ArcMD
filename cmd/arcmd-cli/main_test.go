package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/cli"
)

func TestStandaloneCLINoDesktopWorkflow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARCMD_HOME", home)
	cfg, err := cli.ResolveConfig()
	if err != nil {
		t.Fatalf("ResolveConfig: %v", err)
	}

	// 1. No args prints help overview and exits 0 without opening any GUI.
	var out, errBuf bytes.Buffer
	if code := cli.RunStandalone(nil, cfg, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("no-arg exit = %d, want 0 (stderr=%q)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "ArcMD CLI") || !strings.Contains(out.String(), "shell") {
		t.Fatalf("unexpected no-arg help output: %q", out.String())
	}

	// 2. Unknown command, bare file path, or standalone space prefix returns exit 2 with helpful hint.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunStandalone([]string{"Note.md"}, cfg, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("bare file path exit = %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "arcmd read") {
		t.Fatalf("expected read hint for bare file path, got %q", errBuf.String())
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"space=Demo"}, `missing command after space="Demo"`},
		{[]string{"vault=Work"}, `missing command after space="Work"`},
		{[]string{"--space", "Demo"}, `missing command after space="Demo"`},
		{[]string{"--space"}, `missing value and command after "--space"`},
		// Desktop launch flags point to `arcmd open` instead of "unknown command".
		{[]string{"--mode=source", "a.md"}, "`arcmd open \"a.md\" mode=source`"},
		{[]string{"--mode", "split", "a.md"}, "`arcmd open \"a.md\" mode=split`"},
		{[]string{"a.md", "--preview"}, "`arcmd open \"a.md\" mode=split`"},
		{[]string{"--rich"}, "`arcmd open <file.md> mode=rich`"},
		{[]string{"--mode=bogus", "a.md"}, "mode=rich|source|split"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.RunStandalone(tc.args, cfg, strings.NewReader(""), &out, &errBuf); code != 2 {
			t.Fatalf("RunStandalone(%v) exit = %d, want 2", tc.args, code)
		}
		if !strings.Contains(errBuf.String(), tc.want) {
			t.Fatalf("RunStandalone(%v) stderr = %q, want substring %q", tc.args, errBuf.String(), tc.want)
		}
	}

	// 3. Create a Space and write/read a Markdown document purely headless.
	spaceRoot := filepath.Join(home, "work-space")
	out.Reset()
	errBuf.Reset()
	if code := cli.RunStandalone([]string{"space:create", "name=Work", "root=" + spaceRoot}, cfg, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("space:create failed (code=%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := cli.RunStandalone([]string{"space=Work", "create", "path=Docs/Hello.md", `content=# Hello\n- [ ] Standalone CLI`}, cfg, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("create failed (code=%d): %s", code, errBuf.String())
	}

	raw, err := os.ReadFile(filepath.Join(spaceRoot, "Docs", "Hello.md"))
	if err != nil {
		t.Fatalf("read written markdown file: %v", err)
	}
	if !strings.Contains(string(raw), "# Hello") || !strings.Contains(string(raw), "Standalone CLI") {
		t.Fatalf("unexpected markdown file content: %q", string(raw))
	}
}
