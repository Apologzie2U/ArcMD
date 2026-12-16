package app

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ciao1019/ArcMD/internal/editor"
)

func TestParseOpenViewMode(t *testing.T) {
	cases := []struct {
		raw  string
		want OpenViewMode
		ok   bool
	}{
		{"", OpenModeDefault, true},
		{"  ", OpenModeDefault, true},
		{"rich", OpenModeRich, true},
		{"RICH", OpenModeRich, true},
		{"wysiwyg", OpenModeRich, true},
		{"editor", OpenModeRich, true},
		{"source", OpenModeSource, true},
		{"raw", OpenModeSource, true},
		{"code", OpenModeSource, true},
		{"markdown", OpenModeSource, true},
		{"md", OpenModeSource, true},
		{"split", OpenModeSplit, true},
		{"preview", OpenModeSplit, true},
		{"split-preview", OpenModeSplit, true},
		{"source-split", OpenModeSplit, true},
		{"side-by-side", OpenModeSplit, true},
		{"invalid", OpenModeDefault, false},
		{"pdf", OpenModeDefault, false},
	}
	for _, tc := range cases {
		got, ok := ParseOpenViewMode(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("ParseOpenViewMode(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseLaunchArgs(t *testing.T) {
	wd := t.TempDir()
	docA := filepath.Join(wd, "a.md")
	docB := filepath.Join(wd, "b.md")
	dashDoc := filepath.Join(wd, "--weird.md")
	folder := filepath.Join(wd, "VaultDir")
	for _, f := range []string{docA, docB, dashDoc} {
		if err := os.WriteFile(f, []byte("# Test\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. --mode=source before relative path.
	req := parseLaunchArgs([]string{"--mode=source", "a.md"}, wd)
	if req.mode != OpenModeSource || req.invalidMode != "" || len(req.files) != 1 || req.files[0] != docA {
		t.Fatalf("--mode=source a.md -> %+v", req)
	}

	// 2. Flag after path, single-dash shorthand, and directory argument.
	req = parseLaunchArgs([]string{"a.md", "-split", "VaultDir"}, wd)
	if req.mode != OpenModeSplit || req.invalidMode != "" || len(req.files) != 2 || req.files[0] != docA || req.files[1] != folder {
		t.Fatalf("a.md -split VaultDir -> %+v", req)
	}

	// 3. Separate --mode <value> and --preview alias; last flag wins.
	req = parseLaunchArgs([]string{"--mode", "source", "--preview", docB}, wd)
	if req.mode != OpenModeSplit || req.invalidMode != "" || len(req.files) != 1 || req.files[0] != docB {
		t.Fatalf("--mode source --preview docB -> %+v", req)
	}

	// 4. --rich shorthand and ignored OS launcher flag (-psn_...).
	req = parseLaunchArgs([]string{"-psn_0_12345", "--rich", "a.md"}, wd)
	if req.mode != OpenModeRich || req.invalidMode != "" || len(req.files) != 1 || req.files[0] != docA {
		t.Fatalf("-psn --rich a.md -> %+v", req)
	}

	// 5. End-of-flags `--` allows opening a file whose name starts with `-`.
	req = parseLaunchArgs([]string{"--source", "--", "--weird.md"}, wd)
	if req.mode != OpenModeSource || len(req.files) != 1 || req.files[0] != dashDoc {
		t.Fatalf("--source -- --weird.md -> %+v", req)
	}

	// 6. file:// URL resolves cleanly.
	fileURL := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(docA), "/")}).String()
	req = parseLaunchArgs([]string{"--mode=split", fileURL}, wd)
	if req.mode != OpenModeSplit || len(req.files) != 1 || req.files[0] != docA {
		t.Fatalf("file:// URL -> %+v (want %s)", req, docA)
	}

	// 7. Invalid mode records invalidMode without dropping the file argument.
	req = parseLaunchArgs([]string{"--mode=bogus", "a.md"}, wd)
	if req.invalidMode != "bogus" || req.mode != OpenModeDefault || len(req.files) != 1 || req.files[0] != docA {
		t.Fatalf("--mode=bogus a.md -> %+v", req)
	}

	// 8. Missing value after --mode right before a .md file does not swallow the file.
	req = parseLaunchArgs([]string{"--mode", "a.md"}, wd)
	if req.invalidMode == "" || len(req.files) != 1 || req.files[0] != docA {
		t.Fatalf("--mode a.md -> %+v", req)
	}

	// 9. Mode-only launch without files.
	req = parseLaunchArgs([]string{"--source"}, wd)
	if req.mode != OpenModeSource || len(req.files) != 0 || req.invalidMode != "" {
		t.Fatalf("--source alone -> %+v", req)
	}

	// 10. A folder in the working directory named like a mode (source/, md/,
	// preview/ …) must not turn the mode value into a folder argument.
	for _, name := range []string{"source", "code", "raw", "md", "preview", "rich"} {
		if err := os.MkdirAll(filepath.Join(wd, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		value string
		want  OpenViewMode
	}{
		{"source", OpenModeSource},
		{"code", OpenModeSource},
		{"raw", OpenModeSource},
		{"md", OpenModeSource},
		{"preview", OpenModeSplit},
		{"rich", OpenModeRich},
	} {
		req = parseLaunchArgs([]string{"--mode", tc.value, "a.md"}, wd)
		if req.mode != tc.want || req.invalidMode != "" || len(req.files) != 1 || req.files[0] != docA {
			t.Fatalf("--mode %s a.md with %s/ folder present -> %+v", tc.value, tc.value, req)
		}
	}

	// 11. An unrecognised value that names an existing folder is still left
	// for the folder argument.
	req = parseLaunchArgs([]string{"--mode", "VaultDir"}, wd)
	if req.invalidMode == "" || req.mode != OpenModeDefault || len(req.files) != 1 || req.files[0] != folder {
		t.Fatalf("--mode VaultDir -> %+v", req)
	}
}

func TestLaunchOpenModesWithUIAndPrefsIsolation(t *testing.T) {
	a, tt := newTestApp(t)
	extMD := externalFile(t, "LaunchMode.md", "# Launch Title\n\nBody paragraph.\n")
	tt.Frame()

	// 1. Open in pure source mode even when user's persisted preference has SourceSplit=true:
	//    document opens in pure source mode, and prefs.SourceSplit stays true.
	a.prefs.SourceSplit = true
	if !a.applyLaunchRequest(parseLaunchArgs([]string{"--source", extMD}, ""), nil) {
		t.Fatal("applyLaunchRequest(--source) returned false")
	}
	tt.Frame()
	if a.doc == nil || !a.doc.source || a.doc.sourceSplit {
		t.Fatalf("after --source: doc=%v source=%v sourceSplit=%v, want source=true sourceSplit=false", a.doc != nil, a.doc != nil && a.doc.source, a.doc != nil && a.doc.sourceSplit)
	}
	if !a.prefs.SourceSplit {
		t.Fatal("--source unexpectedly overwrote prefs.SourceSplit to false")
	}
	if !tt.HasText("分栏预览") || tt.HasText("对调左右") {
		t.Fatalf("expected pure source header without swap button; texts=%q", tt.Texts())
	}

	// 2. Re-open same file (second-instance launch) with --mode=split while prefs.SourceSplit=false:
	//    document switches to split preview, and prefs.SourceSplit stays false.
	a.prefs.SourceSplit = false
	if !a.applyLaunchRequest(parseLaunchArgs([]string{"--mode=split", extMD}, ""), nil) {
		t.Fatal("applyLaunchRequest(--mode=split) returned false")
	}
	tt.Frame()
	if !a.doc.source || !a.doc.sourceSplit {
		t.Fatalf("after --mode=split: source=%v sourceSplit=%v, want both true", a.doc.source, a.doc.sourceSplit)
	}
	if a.prefs.SourceSplit {
		t.Fatal("--mode=split unexpectedly overwrote prefs.SourceSplit to true")
	}
	if !tt.HasText("对调左右") {
		t.Fatalf("expected split preview header with 对调左右; texts=%q", tt.Texts())
	}

	// 3. Re-open same file with --rich switches back to rich-text editor mode.
	if !a.applyLaunchRequest(parseLaunchArgs([]string{extMD, "--rich"}, ""), nil) {
		t.Fatal("applyLaunchRequest(--rich) returned false")
	}
	tt.Frame()
	if a.doc.source || a.doc.sourceSplit {
		t.Fatalf("after --rich: source=%v sourceSplit=%v, want both false", a.doc.source, a.doc.sourceSplit)
	}
	if tt.HasText("分栏预览") {
		t.Fatalf("expected rich-text view without source header; texts=%q", tt.Texts())
	}

	// 4. Mode-only launch (--preview) switches the active document even if MindMap or Library is open.
	a.doc.mindMap = &editor.MindMap{}
	a.prefs.MindMapOpen = true
	a.library.open = true
	if !a.applyLaunchRequest(parseLaunchArgs([]string{"--preview"}, ""), nil) {
		t.Fatal("mode-only applyLaunchRequest(--preview) returned false")
	}
	tt.Frame()
	if a.library.open || a.doc.mindMap != nil || !a.doc.source || !a.doc.sourceSplit {
		t.Fatalf("after mode-only --preview: library=%v mindMap=%v source=%v split=%v",
			a.library.open, a.doc.mindMap != nil, a.doc.source, a.doc.sourceSplit)
	}
	if !a.prefs.MindMapOpen {
		t.Fatal("--preview unexpectedly overwrote prefs.MindMapOpen")
	}

	// 5. Invalid mode notifies user but still opens the requested file.
	otherMD := externalFile(t, "Fallback.md", "# Fallback\n")
	if !a.applyLaunchRequest(parseLaunchArgs([]string{"--mode=bogus", otherMD}, ""), nil) {
		t.Fatal("applyLaunchRequest with invalid mode should still open file")
	}
	if a.doc == nil || a.doc.source {
		t.Fatalf("expected Fallback.md to open in default rich mode, got doc=%v source=%v", a.doc != nil, a.doc != nil && a.doc.source)
	}
	if len(a.notices) == 0 || !strings.Contains(a.notices[len(a.notices)-1], "bogus") {
		t.Fatalf("expected invalid mode notice mentioning bogus, got %q", a.notices)
	}

	// 6. Control bus doc.organize op="open" honors mode="source", "split", "rich" and rejects invalid mode.
	a.controlExec = func(fn func() (any, error)) (any, error) { return fn() }
	defer func() { a.controlExec = nil }()
	sp := a.state.Spaces[0]
	for _, tc := range []struct {
		mode      string
		wantSrc   bool
		wantSplit bool
	}{
		{"source", true, false},
		{"split", true, true},
		{"rich", false, false},
	} {
		raw, _ := json.Marshal(map[string]any{"space": sp.Name, "op": "open", "path": "Welcome.md", "mode": tc.mode})
		res, err := a.ctlDocOrganize(raw)
		if err != nil {
			t.Fatalf("ctlDocOrganize(open mode=%s) err = %v", tc.mode, err)
		}
		m := res.(map[string]any)
		if m["mode"] != tc.mode {
			t.Fatalf("ctlDocOrganize(open mode=%s) response mode = %v", tc.mode, m["mode"])
		}
		if a.doc == nil || a.doc.source != tc.wantSrc || a.doc.sourceSplit != tc.wantSplit {
			t.Fatalf("after ctlDocOrganize(open mode=%s): source=%v split=%v, want (%v,%v)",
				tc.mode, a.doc != nil && a.doc.source, a.doc != nil && a.doc.sourceSplit, tc.wantSrc, tc.wantSplit)
		}
	}
	badRaw, _ := json.Marshal(map[string]any{"space": sp.Name, "op": "open", "path": "Welcome.md", "mode": "bad"})
	if _, err := a.ctlDocOrganize(badRaw); err == nil {
		t.Fatal("expected error for invalid doc.organize open mode")
	}
}
