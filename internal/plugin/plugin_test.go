package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodManifest = `{
  "id": "dev.arcmd.ai-writer",
  "name": "AI Writer",
  "version": "0.1.0",
  "runtime": "wasm",
  "main": "plugin.wasm",
  "permissions": ["document:read", "document:write", "network", "ui:panel"],
  "contributes": {
    "commands": [{"id": "rewrite", "title": "Rewrite selection", "when": "selection"}],
    "panels": [{"id": "chat", "title": "Chat"}]
  }
}`

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(goodManifest))
	if err != nil {
		t.Fatal(err)
	}
	if m.Contributes.Commands[0].Title != "Rewrite selection" {
		t.Errorf("commands = %+v", m.Contributes.Commands)
	}
	bad := `{"id": "Bad", "name": "", "version": "1", "runtime": "lua", "main": "../x",
	  "permissions": ["root"], "contributes": {"panels": [{"id": "p"}]}}`
	_, err = ParseManifest([]byte(bad))
	if err == nil {
		t.Fatal("bad manifest accepted")
	}
	for _, want := range []string{"id", "name", "version", "runtime", "main", "unknown permission", "panels need"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestParseManifestMenusAndGroupParsing(t *testing.T) {
	validWithMenus := `{
	  "id": "dev.arcmd.base64",
	  "name": "Base64",
	  "version": "0.1.0",
	  "runtime": "wasm",
	  "main": "plugin.wasm",
	  "contributes": {
	    "commands": [
	      {"id": "encode", "title": "Base64 编码选区", "when": "selection"},
	      {"id": "stamp", "title": "插入时间戳", "when": "document"}
	    ],
	    "menus": [
	      {"command": "encode", "where": "editor/selection", "group": "plugin@10"},
	      {"command": "stamp", "where": "editor", "group": "plugin@20"},
	      {"command": "stamp", "where": "files", "group": "other@1"},
	      {"command": "encode", "where": "space"},
	      {"command": "stamp", "where": "files"}
	    ]
	  }
	}`
	m, err := ParseManifest([]byte(validWithMenus))
	if err != nil {
		t.Fatalf("manifest with menus and unknown where should parse: %v", err)
	}
	if len(m.Contributes.Menus) != 5 {
		t.Fatalf("menus len = %d, want 5", len(m.Contributes.Menus))
	}
	unknown := m.UnknownMenuLocations()
	if len(unknown) != 2 || unknown[0] != "files" || unknown[1] != "space" {
		t.Fatalf("UnknownMenuLocations() = %q, want [files space]", unknown)
	}

	// Unknown command or empty where must be rejected.
	badMenu := `{
	  "id": "dev.arcmd.badmenu",
	  "name": "Bad Menu",
	  "version": "0.1.0",
	  "runtime": "wasm",
	  "main": "plugin.wasm",
	  "contributes": {
	    "commands": [{"id": "encode", "title": "Encode"}],
	    "menus": [
	      {"command": "missing", "where": "editor"},
	      {"command": "encode", "where": "   "}
	    ]
	  }
	}`
	_, err = ParseManifest([]byte(badMenu))
	if err == nil {
		t.Fatal("expected bad menu manifest to fail validation")
	}
	for _, want := range []string{"unknown command", "where is missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}

	// ParseMenuGroup cases.
	cases := []struct {
		in    string
		group string
		order int
		has   bool
	}{
		{"plugin@10", "plugin", 10, true},
		{" plugin @ -5 ", "plugin", -5, true},
		{"plugin", "plugin", 0, false},
		{"plugin@abc", "plugin", 0, false},
		{"", "", 0, false},
	}
	for _, tc := range cases {
		g, o, has := ParseMenuGroup(tc.in)
		if g != tc.group || o != tc.order || has != tc.has {
			t.Errorf("ParseMenuGroup(%q) = (%q, %d, %v), want (%q, %d, %v)", tc.in, g, o, has, tc.group, tc.order, tc.has)
		}
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

func serve(t *testing.T, b []byte) (Listing, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(b)
	return Listing{ID: "dev.arcmd.ai-writer", Version: "0.1.0", Download: srv.URL + "/p.zip", SHA256: hex.EncodeToString(sum[:])}, srv.Client()
}

func TestInstallScanToggleUninstall(t *testing.T) {
	m := NewManager(filepath.Join(t.TempDir(), "plugins"))
	l, client := serve(t, zipOf(t, map[string]string{ManifestFile: goodManifest, "plugin.wasm": "\x00asm"}))
	if _, err := m.Install(context.Background(), client, l); err != nil {
		t.Fatal(err)
	}
	// A broken folder sits next to it.
	os.MkdirAll(filepath.Join(m.Dir(), "junk"), 0o755)
	got, broken, err := m.Scan()
	if err != nil || len(got) != 1 || len(broken) != 1 || !got[0].Enabled {
		t.Fatalf("Scan = %v, %v, %v", got, broken, err)
	}
	if err := m.SetEnabled(l.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = m.Scan(); got[0].Enabled {
		t.Error("still enabled")
	}
	// Reinstalling replaces the folder and keeps the choice.
	if p, err := m.Install(context.Background(), client, l); err != nil || p.Enabled {
		t.Fatalf("reinstall = %+v, %v", p, err)
	}
	if err := m.Uninstall(l.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = m.Scan(); len(got) != 0 {
		t.Errorf("after Uninstall, Scan = %v", got)
	}
}

func TestInstallRejects(t *testing.T) {
	m := NewManager(t.TempDir())
	ctx := context.Background()

	l, client := serve(t, zipOf(t, map[string]string{ManifestFile: goodManifest}))
	l.SHA256 = strings.Repeat("0", 64)
	if _, err := m.Install(ctx, client, l); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("wrong digest: %v", err)
	}

	l, client = serve(t, zipOf(t, map[string]string{ManifestFile: goodManifest, "../evil.txt": "x"}))
	if _, err := m.Install(ctx, client, l); err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Errorf("zip slip: %v", err)
	}

	l, client = serve(t, zipOf(t, map[string]string{ManifestFile: goodManifest}))
	l.Version = "9.9.9"
	if _, err := m.Install(ctx, client, l); err == nil || !strings.Contains(err.Error(), "index says") {
		t.Errorf("version mismatch: %v", err)
	}

	if _, err := FetchIndex(ctx, http.DefaultClient, "http://example.com/index.json"); err == nil {
		t.Error("plain http index accepted")
	}
}

func TestInstallRejectsZipBombAndUint64SizeOverflow(t *testing.T) {
	// 1. uint64 UncompressedSize64 >= 1<<63 must not overflow int64 to negative.
	var overflowBuf bytes.Buffer
	zw := zip.NewWriter(&overflowBuf)
	mw, err := zw.Create(ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = mw.Write([]byte(goodManifest))
	rw, err := zw.CreateRaw(&zip.FileHeader{
		Name:               "overflow.bin",
		Method:             zip.Store,
		CompressedSize64:   4,
		UncompressedSize64: (1 << 63) + 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = rw.Write([]byte("abcd"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	overflowZip := overflowBuf.Bytes()
	if _, _, err := InspectArchive(overflowZip); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("InspectArchive failed to reject uint64 overflow: %v", err)
	}
	sum := sha256.Sum256(overflowZip)
	mgr := NewManager(t.TempDir())
	if _, err := mgr.InstallArchive(overflowZip, Listing{ID: "dev.arcmd.ai-writer", Version: "0.1.0", SHA256: hex.EncodeToString(sum[:])}); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("InstallArchive failed to reject uint64 overflow: %v", err)
	}

	// 2. Compressed multi-entry zip bomb (~68 KiB zip expanding to 66 MiB > MaxPackageSize).
	var bombBuf bytes.Buffer
	bzw := zip.NewWriter(&bombBuf)
	bmw, err := bzw.Create(ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = bmw.Write([]byte(goodManifest))
	chunk := bytes.Repeat([]byte{'Z'}, 64<<10)
	for _, entryName := range []string{"part1.bin", "part2.bin"} {
		bw, err := bzw.Create(entryName)
		if err != nil {
			t.Fatal(err)
		}
		for written := 0; written < 33<<20; written += len(chunk) {
			if _, err := bw.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := bzw.Close(); err != nil {
		t.Fatal(err)
	}

	bombZip := bombBuf.Bytes()
	if _, _, err := InspectArchive(bombZip); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("InspectArchive failed to reject compressed zip bomb: %v", err)
	}
	bombSum := sha256.Sum256(bombZip)
	installDir := t.TempDir()
	mgr2 := NewManager(installDir)
	if _, err := mgr2.InstallArchive(bombZip, Listing{ID: "dev.arcmd.ai-writer", Version: "0.1.0", SHA256: hex.EncodeToString(bombSum[:])}); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("InstallArchive failed to stop compressed zip bomb: %v", err)
	}
	entries, err := os.ReadDir(installDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("staging or partial plugin left behind after zip bomb rejection: %v, %v", entries, err)
	}

	// 3. Direct unpack actual decompressed-byte tracking (defeating forged-header bombs
	// and cleaning up partial output as soon as written > remaining).
	smallZip := zipOf(t, map[string]string{
		"a.bin": strings.Repeat("A", 4096),
		"b.bin": strings.Repeat("B", 4096),
	})
	zr, err := zip.NewReader(bytes.NewReader(smallZip), int64(len(smallZip)))
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	remaining := int64(6000)
	dst0 := filepath.Join(outDir, "a.bin")
	if err := unpack(zr.File[0], dst0, &remaining); err != nil {
		t.Fatalf("first unpack within budget failed: %v", err)
	}
	if remaining != 6000-4096 {
		t.Fatalf("remaining = %d, want %d", remaining, 6000-4096)
	}
	dst1 := filepath.Join(outDir, "b.bin")
	if err := unpack(zr.File[1], dst1, &remaining); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("second unpack exceeding remaining budget should fail, got %v", err)
	}
	if _, err := os.Stat(dst1); !os.IsNotExist(err) {
		t.Fatalf("partial output file was not removed on size limit overflow: %v", err)
	}
}

func TestCompareVersionsAndAddedPermissions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.1", "0.2.3", -1},
		{"0.2.10", "0.2.3", 1},
		{"v0.2.3", "0.2.3", 0},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha.2", "1.0.0-alpha.10", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"1.0.0--1", "1.0.0-2", 1},
		{"1.0.0-99999999999999999999", "1.0.0-beta", -1},
		{"100000000000000000000.0.0", "99999999999999999999.0.0", 1},
		{"1.0.0+build.23", "v1.0.0+different", 0},
		{"1.0.0-rc.1+build.23", "1.0.0", -1},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = (%d, %v), want (%d, nil)", tc.a, tc.b, got, err, tc.want)
		}
	}
	if IsNewerVersion("bad", "0.1.0") || IsNewerVersion("0.1.0", "0.1.0") || !IsNewerVersion("0.2.3", "0.1.1") {
		t.Fatal("IsNewerVersion returned unexpected result")
	}

	added := AddedPermissions(
		[]Permission{PermSpaceRead, PermNetwork},
		[]Permission{PermNetwork, PermSpaceWrite, PermSecrets, PermSpaceWrite},
	)
	if len(added) != 2 || added[0] != PermSpaceWrite || added[1] != PermSecrets {
		t.Fatalf("AddedPermissions = %v", added)
	}
	if len(AddedPermissions([]Permission{PermNetwork, PermSecrets}, []Permission{PermNetwork})) != 0 {
		t.Fatal("subset permissions should report no added permissions")
	}
}

func TestFetchArchiveValidatesManifestAndPreservesDisabledOnUpdate(t *testing.T) {
	m := NewManager(filepath.Join(t.TempDir(), "plugins"))
	l1, c1 := serve(t, zipOf(t, map[string]string{ManifestFile: goodManifest, "plugin.wasm": "\x00asm"}))
	if _, err := m.Install(context.Background(), c1, l1); err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(l1.ID, false); err != nil {
		t.Fatal(err)
	}

	v2Manifest := strings.Replace(goodManifest, `"0.1.0"`, `"0.2.0"`, 1)
	l2, c2 := serve(t, zipOf(t, map[string]string{ManifestFile: v2Manifest, "plugin.wasm": "\x00asm"}))
	l2.Version = "0.2.0"
	raw, man, err := FetchArchive(context.Background(), c2, l2)
	if err != nil || man.Version != "0.2.0" {
		t.Fatalf("FetchArchive = (%d bytes, %+v, %v)", len(raw), man, err)
	}
	inst, err := m.InstallArchive(raw, l2)
	if err != nil || inst.Manifest.Version != "0.2.0" || inst.Enabled {
		t.Fatalf("update did not preserve disabled state: %+v, err=%v", inst, err)
	}
}

func TestStagedUpdatePreservesOtherInstallations(t *testing.T) {
	mgr := NewManager(t.TempDir())
	prepare := func(id, version string) *StagedInstall {
		t.Helper()
		manifest := strings.NewReplacer("dev.arcmd.ai-writer", id, "0.1.0", version).Replace(goodManifest)
		data := zipOf(t, map[string]string{ManifestFile: manifest, "plugin.wasm": "wasm"})
		staged, err := mgr.PrepareArchive(data, Listing{ID: id, Version: version, SHA256: hexSum(data)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(staged.Discard)
		return staged
	}
	const id = "dev.example.writer"
	original, err := prepare(id, "1.0.0").Commit()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(id+".old", "1.0.0").Commit(); err != nil {
		t.Fatal(err)
	}
	delayed := prepare(id, "2.0.0")
	if _, err := prepare(id, "3.0.0").CommitUpdate(original.Manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := delayed.CommitUpdate(original.Manifest); err == nil {
		t.Fatal("a stale download replaced a newer installation")
	}
	installed, broken, err := mgr.Scan()
	if err != nil || len(broken) != 0 || len(installed) != 2 {
		t.Fatalf("unexpected plugin directories: %+v, %+v, %v", installed, broken, err)
	}
	for _, p := range installed {
		if p.Manifest.ID == id && p.Manifest.Version != "3.0.0" {
			t.Fatalf("newer installation was changed: %+v", p.Manifest)
		}
	}
	if err := mgr.Uninstall(id); err != nil {
		t.Fatal(err)
	}
	if _, err := delayed.CommitUpdate(original.Manifest); err == nil {
		t.Fatal("a stale download reinstalled a removed plugin")
	}
}
