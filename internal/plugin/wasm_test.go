package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memSecrets map[string][]byte

func TestPluginRedirectTransportPolicy(t *testing.T) {
	https := &url.URL{Scheme: "https", Host: "example.test"}
	local := &url.URL{Scheme: "http", Host: "localhost"}
	remote := &url.URL{Scheme: "http", Host: "example.test"}
	for _, tc := range []struct {
		from, to      *url.URL
		allowInsecure bool
		wantOK        bool
	}{
		{https, local, false, false},
		{https, remote, false, false},
		{https, https, false, true},
		{local, local, false, true},
		{local, https, false, true},
		{https, remote, true, true},
	} {
		if err := checkPluginHTTPRedirect(tc.from, tc.to, tc.allowInsecure); (err == nil) != tc.wantOK {
			t.Errorf("%s -> %s, allowInsecure=%v: got %v", tc.from, tc.to, tc.allowInsecure, err)
		}
	}
}

func (m memSecrets) Get(key string) ([]byte, error) {
	v, ok := m[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return slices.Clone(v), nil
}

func TestManifestSettingsValidation(t *testing.T) {
	valid := `{
	  "id": "dev.arcmd.cloud-sync",
	  "name": "Cloud Sync",
	  "version": "0.1.0",
	  "runtime": "wasm",
	  "main": "plugin.wasm",
	  "permissions": ["secrets", "network", "space:read", "space:write"],
	  "contributes": {
	    "commands": [{"id": "sync", "title": "Sync Now", "primary": true, "inSettings": true}],
	    "settings": [
	      {"id": "provider", "title": "Provider", "type": "segmented", "options": [{"value": "s3", "label": "S3"}]},
	      {"id": "token", "title": "Token", "type": "secret", "when": {"field": "provider", "equals": "s3"}}
	    ]
	  }
	}`
	if _, err := ParseManifest([]byte(valid)); err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}

	noSecretPerm := strings.Replace(valid, `"secrets", `, "", 1)
	if _, err := ParseManifest([]byte(noSecretPerm)); err == nil || !strings.Contains(err.Error(), "secrets") {
		t.Fatalf("expected secret permission error, got %v", err)
	}

	noOptions := `{
	  "id": "dev.arcmd.bad",
	  "name": "Bad",
	  "version": "0.1.0",
	  "runtime": "wasm",
	  "main": "plugin.wasm",
	  "contributes": {"settings": [{"id": "mode", "title": "Mode", "type": "select"}]}
	}`
	if _, err := ParseManifest([]byte(noOptions)); err == nil || !strings.Contains(err.Error(), "options") {
		t.Fatalf("expected options error, got %v", err)
	}
}

func TestConfigStoreAndSecretIsolation(t *testing.T) {
	dir := t.TempDir()
	store := &ConfigStore{Dir: dir}
	m := &Manifest{
		ID:          "dev.arcmd.sync",
		Name:        "Sync",
		Version:     "0.1.0",
		Runtime:     RuntimeWASM,
		Main:        "plugin.wasm",
		Permissions: []Permission{PermSecrets},
		Contributes: Contributes{
			Settings: []SettingField{
				{ID: "endpoint", Title: "Endpoint", Type: "string", Default: "https://s3.example.com"},
				{ID: "secretKey", Title: "Secret", Type: "secret"},
			},
		},
	}

	cfg, err := store.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	if cfg["endpoint"] != "https://s3.example.com" {
		t.Fatalf("default not applied: %+v", cfg)
	}

	if err := store.Save(m, map[string]any{
		"endpoint":  "https://r2.example.com",
		"secretKey": "must-not-be-saved-here",
	}); err != nil {
		t.Fatal(err)
	}
	p, _ := store.SettingsPath(m.ID)
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "must-not-be-saved-here") {
		t.Fatal("secret leaked into settings.json")
	}

	sk, err := SecretKey(m.ID, "secretKey")
	if err != nil {
		t.Fatal(err)
	}
	if sk == "ai-api-key" || !strings.HasPrefix(sk, "plugin-dev.arcmd.sync-") {
		t.Fatalf("unexpected secret key %q", sk)
	}
	if _, err := SecretKey(m.ID, "../ai-api-key"); err == nil {
		t.Fatal("unsafe field ID accepted")
	}
}

func TestWASMHostDispatchPermissionsAndNetwork(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	spaceDir := t.TempDir()
	os.WriteFile(filepath.Join(spaceDir, "Note.md"), []byte("hello"), 0o644)

	var plainHits atomic.Int32
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHits.Add(1)
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "plain")
	}))
	defer plainSrv.Close()

	var authOnRedirect string
	var tlsSrv *httptest.Server
	otherTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authOnRedirect = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "redirected")
	}))
	defer otherTLS.Close()

	tlsSrv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, otherTLS.URL+"/target", http.StatusFound)
			return
		}
		if r.URL.Path == "/s3-redirect" {
			w.Header().Set("Location", otherTLS.URL+"/bucket/key")
			w.WriteHeader(http.StatusTemporaryRedirect)
			io.WriteString(w, `<Error><Code>TemporaryRedirect</Code><Endpoint>other.s3.amazonaws.com</Endpoint></Error>`)
			return
		}
		if r.URL.Path == "/downgrade" {
			http.Redirect(w, r, "http://example.com/evil", http.StatusFound)
			return
		}
		w.Header().Set("X-Method", r.Method)
		io.WriteString(w, "secure")
	}))
	defer tlsSrv.Close()

	// Trust both TLS test servers on the injected client.
	client := tlsSrv.Client()
	origTransport := client.Transport.(*http.Transport).Clone()
	origTransport.TLSClientConfig.InsecureSkipVerify = true
	client.Transport = origTransport

	secrets := memSecrets{
		"ai-api-key":                    []byte("core-ai-secret"),
		"plugin-dev.arcmd.test-token":   []byte("plugin-secret"),
		"plugin-dev.arcmd.other-secret": []byte("other-plugin-secret"),
	}
	host, err := NewWASMHost(ctx, HostConfig{
		DataDir:    dataDir,
		Secrets:    secrets,
		HTTPClient: func() *http.Client { return client },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	spaces := NewFolderSpaces([]SpaceSnapshot{{ID: "sp1", Name: "Work", Root: spaceDir}}, nil, nil)

	// Plugin with NO permissions.
	unpriv := &Installed{
		Manifest: &Manifest{
			ID:      "dev.arcmd.test",
			Name:    "Test",
			Version: "0.1.0",
			Runtime: RuntimeWASM,
			Main:    "plugin.wasm",
		},
	}
	invUnpriv := &invocationState{installed: unpriv, spaces: spaces}
	for _, op := range []HostRequest{
		{Op: "secrets.get", Key: "token"},
		{Op: "spaces.list"},
		{Op: "space.list_files", SpaceID: "sp1"},
		{Op: "space.read_file", SpaceID: "sp1", Path: "Note.md"},
		{Op: "space.write_file", SpaceID: "sp1", Path: "Note.md"},
		{Op: "space.delete_file", SpaceID: "sp1", Path: "Note.md"},
		{Op: "http.request", Method: "GET", URL: tlsSrv.URL},
	} {
		rep, _ := host.dispatch(ctx, invUnpriv, op, nil)
		if rep.OK || rep.Code != CodePermissionDenied {
			t.Errorf("op %s succeeded without permission: %+v", op.Op, rep)
		}
	}

	// Plugin WITH secrets + network + space:read.
	priv := &Installed{
		Manifest: &Manifest{
			ID:          "dev.arcmd.test",
			Name:        "Test",
			Version:     "0.1.0",
			Runtime:     RuntimeWASM,
			Main:        "plugin.wasm",
			Permissions: []Permission{PermSecrets, PermNetwork, PermSpaceRead},
		},
	}
	invPriv := &invocationState{installed: priv, spaces: spaces}

	// Secret isolation: plugin only reads its own prefixed key, never ai-api-key or other plugin.
	rep, _ := host.dispatch(ctx, invPriv, HostRequest{Op: "secrets.get", Key: "token"}, nil)
	if !rep.OK || rep.Value != "plugin-secret" {
		t.Fatalf("secrets.get(token) = %+v", rep)
	}
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{Op: "secrets.get", Key: "../ai-api-key"}, nil)
	if rep.OK {
		t.Fatal("secrets.get accepted traversal key")
	}

	// State storage isolates plugin and rejects path traversal.
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{Op: "state.set", Key: "../escape"}, []byte("x"))
	if rep.OK {
		t.Fatal("state.set accepted traversal key")
	}
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{Op: "state.set", Key: "cursor.json"}, []byte(`{"ok":true}`))
	if !rep.OK {
		t.Fatalf("state.set failed: %+v", rep)
	}
	rep, body := host.dispatch(ctx, invPriv, HostRequest{Op: "state.get", Key: "cursor.json"}, nil)
	if !rep.OK || string(body) != `{"ok":true}` {
		t.Fatalf("state.get = %+v, %q", rep, body)
	}

	// Network guard: non-loopback plain HTTP rejected before sending.
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{Op: "http.request", Method: "GET", URL: "http://example.com/dav"}, nil)
	if rep.OK {
		t.Fatal("plain remote http accepted without AllowInsecureHTTP")
	}
	// Loopback plain HTTP allowed.
	rep, body = host.dispatch(ctx, invPriv, HostRequest{Op: "http.request", Method: "PROPFIND", URL: plainSrv.URL}, nil)
	if !rep.OK || string(body) != "plain" || plainHits.Load() != 1 {
		t.Fatalf("loopback http failed: %+v, %q", rep, body)
	}
	// HTTPS works, redirect downgrade rejected, cross-origin redirect strips Authorization.
	rep, body = host.dispatch(ctx, invPriv, HostRequest{Op: "http.request", Method: "MKCOL", URL: tlsSrv.URL + "/ok"}, nil)
	if !rep.OK || rep.Headers["X-Method"] != "MKCOL" || string(body) != "secure" {
		t.Fatalf("https custom method failed: %+v, %q", rep, body)
	}
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{Op: "http.request", Method: "GET", URL: tlsSrv.URL + "/downgrade"}, nil)
	if rep.OK {
		t.Fatal("https->http downgrade redirect succeeded")
	}
	rep, _ = host.dispatch(ctx, invPriv, HostRequest{
		Op:      "http.request",
		Method:  "GET",
		URL:     tlsSrv.URL + "/redir",
		Headers: map[string]string{"Authorization": "Bearer top-secret"},
	}, nil)
	if !rep.OK || authOnRedirect != "" {
		t.Fatalf("cross-origin redirect leaked Authorization %q: %+v", authOnRedirect, rep)
	}

	// NoRedirect returns raw 307 response including Location header and XML body without following redirect.
	rep, body = host.dispatch(ctx, invPriv, HostRequest{
		Op:         "http.request",
		Method:     "GET",
		URL:        tlsSrv.URL + "/s3-redirect",
		NoRedirect: true,
	}, nil)
	if !rep.OK || rep.Status != http.StatusTemporaryRedirect || rep.Headers["Location"] != otherTLS.URL+"/bucket/key" || !strings.Contains(string(body), "TemporaryRedirect") {
		t.Fatalf("NoRedirect failed: rep=%+v body=%q", rep, body)
	}
}

func TestWASMHostRealModuleExecution(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	pluginDir := t.TempDir()
	wasmBytes := buildEchoSecretsWASM()
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.wasm"), wasmBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	host, err := NewWASMHost(ctx, HostConfig{
		DataDir: dataDir,
		Secrets: memSecrets{"plugin-dev.arcmd.echo-apiKey": []byte("sk-123")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	// Without document:read/write or ui:panel, Request.Document and Response.Edits are stripped.
	inst, err := host.Start(ctx, &Installed{
		Dir:     pluginDir,
		Enabled: true,
		Manifest: &Manifest{
			ID:          "dev.arcmd.echo",
			Name:        "Echo",
			Version:     "0.1.0",
			Runtime:     RuntimeWASM,
			Main:        "plugin.wasm",
			Permissions: []Permission{PermSecrets},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()

	resp, err := inst.Invoke(ctx, Request{
		Command:  "ping",
		Document: &DocumentContext{Path: "a.md", Text: "secret doc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Toast != "ping" {
		t.Fatalf("resp = %+v, want Toast=ping", resp)
	}
	if len(resp.Edits) != 0 {
		t.Fatalf("edits should be stripped without document:write: %+v", resp.Edits)
	}

	// Panel invocation requires ui:panel.
	if _, err := inst.Invoke(ctx, Request{Panel: "status"}); err == nil {
		t.Fatal("panel invocation succeeded without ui:panel")
	}

	// Verify InspectArchive + InstallArchive flow.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, _ := zw.Create(ManifestFile)
	w.Write([]byte(`{"id":"dev.arcmd.echo","name":"Echo","version":"0.1.0","runtime":"wasm","main":"plugin.wasm"}`))
	w2, _ := zw.Create("plugin.wasm")
	w2.Write(wasmBytes)
	zw.Close()
	man, digest, err := InspectArchive(zipBuf.Bytes())
	if err != nil || man.ID != "dev.arcmd.echo" || len(digest) != 64 {
		t.Fatalf("InspectArchive = %+v, %q, %v", man, digest, err)
	}
	mgr := NewManager(t.TempDir())
	installed, err := mgr.InstallArchive(zipBuf.Bytes(), Listing{ID: man.ID, Version: man.Version, SHA256: digest})
	if err != nil || !installed.Enabled {
		t.Fatalf("InstallArchive = %+v, %v", installed, err)
	}
}

// buildEchoSecretsWASM builds a valid WASI WebAssembly module that:
// 1. Calls arcmd.call with a HostRequest{Op:"secrets.get",Key:"apiKey"} at memory 0..N
// 2. Calls arcmd.read_result to read the HostReply frame
// 3. Writes `{"toast":"ping","edits":[{"range":{"start":0,"end":0},"text":"x"}]}` to stdout via fd_write
// 4. Calls proc_exit(0)
func buildEchoSecretsWASM() []byte {
	frame, _ := EncodeFrame(HostRequest{Op: "secrets.get", Key: "apiKey"}, nil)
	outJSON := []byte(`{"toast":"ping","edits":[{"range":{"start":0,"end":0},"text":"x"}]}`)

	const (
		reqOff  = 64
		iovOff  = 16
		nwrOff  = 32
		outOff  = 256
		recvOff = 512
	)

	var mod bytes.Buffer
	// WASM header
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	lebU := func(v uint32) []byte {
		var out []byte
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if v != 0 {
				b |= 0x80
			}
			out = append(out, b)
			if v == 0 {
				break
			}
		}
		return out
	}
	sec := func(id byte, body []byte) {
		mod.WriteByte(id)
		mod.Write(lebU(uint32(len(body))))
		mod.Write(body)
	}
	str := func(s string) []byte {
		b := lebU(uint32(len(s)))
		return append(b, s...)
	}

	// Type section (1):
	// 0: (i32, i32) -> i32   [arcmd.call, arcmd.read_result]
	// 1: (i32, i32, i32, i32) -> i32 [wasi.fd_write]
	// 2: (i32) -> ()         [wasi.proc_exit]
	// 3: () -> ()            [_start]
	var tsec bytes.Buffer
	tsec.WriteByte(4)
	tsec.Write([]byte{0x60, 2, 0x7f, 0x7f, 1, 0x7f})
	tsec.Write([]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f})
	tsec.Write([]byte{0x60, 1, 0x7f, 0})
	tsec.Write([]byte{0x60, 0, 0})
	sec(1, tsec.Bytes())

	// Import section (2):
	// 0: arcmd.call (type 0)
	// 1: arcmd.read_result (type 0)
	// 2: wasi_snapshot_preview1.fd_write (type 1)
	// 3: wasi_snapshot_preview1.proc_exit (type 2)
	var isec bytes.Buffer
	isec.WriteByte(4)
	isec.Write(str("arcmd"))
	isec.Write(str("call"))
	isec.Write([]byte{0x00, 0})
	isec.Write(str("arcmd"))
	isec.Write(str("read_result"))
	isec.Write([]byte{0x00, 0})
	isec.Write(str("wasi_snapshot_preview1"))
	isec.Write(str("fd_write"))
	isec.Write([]byte{0x00, 1})
	isec.Write(str("wasi_snapshot_preview1"))
	isec.Write(str("proc_exit"))
	isec.Write([]byte{0x00, 2})
	sec(2, isec.Bytes())

	// Function section (3): func 4 has type 3 (_start)
	sec(3, []byte{1, 3})

	// Memory section (5): 1 page
	sec(5, []byte{1, 0x00, 1})

	// Export section (7): memory + _start
	var esec bytes.Buffer
	esec.WriteByte(2)
	esec.Write(str("memory"))
	esec.Write([]byte{0x02, 0})
	esec.Write(str("_start"))
	esec.Write([]byte{0x00, 4})
	sec(7, esec.Bytes())

	// Code section (10): body for _start
	var fn bytes.Buffer
	fn.WriteByte(1)           // 1 local group
	fn.Write([]byte{1, 0x7f}) // 1 local i32 (len)
	i32const := func(v int32) {
		fn.WriteByte(0x41)
		// signed LEB128
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
				fn.WriteByte(b)
				break
			}
			fn.WriteByte(b | 0x80)
		}
	}
	// len = arcmd.call(reqOff, len(frame))
	i32const(reqOff)
	i32const(int32(len(frame)))
	fn.Write([]byte{0x10, 0}) // call 0
	fn.Write([]byte{0x21, 0}) // local.set 0
	// _ = arcmd.read_result(recvOff, local 0)
	i32const(recvOff)
	fn.Write([]byte{0x20, 0}) // local.get 0
	fn.Write([]byte{0x10, 1}) // call 1
	fn.WriteByte(0x1a)        // drop
	// fd_write(1, iovOff, 1, nwrOff)
	i32const(1)
	i32const(iovOff)
	i32const(1)
	i32const(nwrOff)
	fn.Write([]byte{0x10, 2}) // call 2
	fn.WriteByte(0x1a)        // drop
	// proc_exit(0)
	i32const(0)
	fn.Write([]byte{0x10, 3}) // call 3
	fn.WriteByte(0x0b)        // end

	var csec bytes.Buffer
	csec.WriteByte(1)
	csec.Write(lebU(uint32(fn.Len())))
	csec.Write(fn.Bytes())
	sec(10, csec.Bytes())

	// Data section (11):
	// seg 0: frame at reqOff
	// seg 1: iov {outOff, len(outJSON)} at iovOff
	// seg 2: outJSON at outOff
	var dsec bytes.Buffer
	dsec.WriteByte(3)
	addSeg := func(off int32, data []byte) {
		dsec.WriteByte(0)    // active mem 0
		dsec.WriteByte(0x41) // i32.const
		u := off
		for {
			b := byte(u & 0x7f)
			u >>= 7
			if (u == 0 && b&0x40 == 0) || (u == -1 && b&0x40 != 0) {
				dsec.WriteByte(b)
				break
			}
			dsec.WriteByte(b | 0x80)
		}
		dsec.WriteByte(0x0b)
		dsec.Write(lebU(uint32(len(data))))
		dsec.Write(data)
	}
	addSeg(reqOff, frame)
	iov := make([]byte, 8)
	binary.LittleEndian.PutUint32(iov[0:4], outOff)
	binary.LittleEndian.PutUint32(iov[4:8], uint32(len(outJSON)))
	addSeg(iovOff, iov)
	addSeg(outOff, outJSON)
	sec(11, dsec.Bytes())

	return mod.Bytes()
}

func TestWASMSandboxLimitsAndDefaultHTTPTimeout(t *testing.T) {
	ctx := context.Background()
	host, err := NewWASMHost(ctx, HostConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	if host.cfg.HTTPClient == nil {
		t.Fatal("expected default HTTPClient provider when HTTPClient is nil")
	}
	if hc := host.cfg.HTTPClient(); hc == nil || hc == http.DefaultClient || hc.Timeout != 60*time.Second {
		t.Fatalf("expected default 60s HTTP client when HTTPClient is nil, got %+v", hc)
	}

	makePlugin := func(id string, wasmBytes []byte) *Installed {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "plugin.wasm"), wasmBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		return &Installed{
			Dir:     dir,
			Enabled: true,
			Manifest: &Manifest{
				ID:      id,
				Name:    id,
				Version: "0.1.0",
				Runtime: RuntimeWASM,
				Main:    "plugin.wasm",
			},
		}
	}

	// 1. Plugin declaring > 4096 linear memory pages (> 256 MiB) is rejected by RuntimeConfig limit.
	if _, err := host.Start(ctx, makePlugin("dev.arcmd.memlimit", buildWASMWithMinPages(5000))); err == nil {
		t.Fatal("expected WASM module exceeding 4096 memory pages to be rejected")
	}

	// 2. Stdout exceeding 1 MiB is capped and rejected without OOM; stderr > 1 MiB is capped and tolerated.
	spamOutInst, err := host.Start(ctx, makePlugin("dev.arcmd.spamout", buildSpamStdioWASM(1, 40)))
	if err != nil {
		t.Fatal(err)
	}
	defer spamOutInst.Close()
	if _, err := spamOutInst.Invoke(ctx, Request{Command: "run"}); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected oversized stdout error, got %v", err)
	}

	spamErrInst, err := host.Start(ctx, makePlugin("dev.arcmd.spamerr", buildSpamStdioWASM(2, 40)))
	if err != nil {
		t.Fatal(err)
	}
	defer spamErrInst.Close()
	if resp, err := spamErrInst.Invoke(ctx, Request{Command: "run"}); err != nil || resp == nil {
		t.Fatalf("oversized stderr broke valid invocation: resp=%+v err=%v", resp, err)
	}

	// 3. Infinite WASM loop aborts promptly when context times out.
	loopInst, err := host.Start(ctx, makePlugin("dev.arcmd.infloop", buildInfiniteLoopWASM()))
	if err != nil {
		t.Fatal(err)
	}
	defer loopInst.Close()
	tctx, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := loopInst.Invoke(tctx, Request{Command: "hang"}); err == nil {
		t.Fatal("expected infinite WASM loop to fail on context timeout")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("WASM cancellation took too long: %v", elapsed)
	}
}

func wasmLEBU32(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			break
		}
	}
	return out
}

func buildWASMWithMinPages(pages uint32) []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	var msec bytes.Buffer
	msec.WriteByte(1)    // 1 memory
	msec.WriteByte(0x00) // min only
	msec.Write(wasmLEBU32(pages))
	mod.WriteByte(5)
	mod.Write(wasmLEBU32(uint32(msec.Len())))
	mod.Write(msec.Bytes())
	return mod.Bytes()
}

func buildInfiniteLoopWASM() []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	sec := func(id byte, body []byte) {
		mod.WriteByte(id)
		mod.Write(wasmLEBU32(uint32(len(body))))
		mod.Write(body)
	}
	// Type 0: () -> ()
	sec(1, []byte{1, 0x60, 0, 0})
	// Func 0: type 0
	sec(3, []byte{1, 0})
	// Memory: 1 page
	sec(5, []byte{1, 0x00, 1})
	// Export "_start" -> func 0
	sec(7, append([]byte{1, 6}, append([]byte("_start"), 0x00, 0)...))
	// Code: (loop (br 0))
	body := []byte{0, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b}
	sec(10, append([]byte{1, byte(len(body))}, body...))
	return mod.Bytes()
}

// buildSpamStdioWASM writes chunks of 32 KiB 'x' bytes to fd (1=stdout, 2=stderr)
// iterations times via WASI fd_write.
func buildSpamStdioWASM(fd int32, iterations int32) []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	sec := func(id byte, body []byte) {
		mod.WriteByte(id)
		mod.Write(wasmLEBU32(uint32(len(body))))
		mod.Write(body)
	}
	str := func(s string) []byte {
		return append(wasmLEBU32(uint32(len(s))), s...)
	}
	// Types: 0=(i32,i32,i32,i32)->i32 [fd_write], 1=()->() [_start]
	var tsec bytes.Buffer
	tsec.WriteByte(2)
	tsec.Write([]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f})
	tsec.Write([]byte{0x60, 0, 0})
	sec(1, tsec.Bytes())

	// Import wasi_snapshot_preview1.fd_write (func 0)
	var isec bytes.Buffer
	isec.WriteByte(1)
	isec.Write(str("wasi_snapshot_preview1"))
	isec.Write(str("fd_write"))
	isec.Write([]byte{0x00, 0})
	sec(2, isec.Bytes())

	// Function 1: type 1
	sec(3, []byte{1, 1})
	// Memory: 1 page (64 KiB)
	sec(5, []byte{1, 0x00, 1})

	// Exports: memory + _start
	var esec bytes.Buffer
	esec.WriteByte(2)
	esec.Write(str("memory"))
	esec.Write([]byte{0x02, 0})
	esec.Write(str("_start"))
	esec.Write([]byte{0x00, 1})
	sec(7, esec.Bytes())

	i32const := func(dst *bytes.Buffer, v int32) {
		dst.WriteByte(0x41)
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
				dst.WriteByte(b)
				break
			}
			dst.WriteByte(b | 0x80)
		}
	}

	// Code for _start: local 0 = iterations; loop { fd_write(fd, 16, 1, 32); local0--; br_if 0 }
	var fn bytes.Buffer
	fn.Write([]byte{1, 1, 0x7f}) // 1 i32 local
	i32const(&fn, iterations)
	fn.Write([]byte{0x21, 0})    // local.set 0
	fn.Write([]byte{0x03, 0x40}) // loop
	i32const(&fn, fd)
	i32const(&fn, 16)
	i32const(&fn, 1)
	i32const(&fn, 32)
	fn.Write([]byte{0x10, 0}) // call fd_write
	fn.WriteByte(0x1a)        // drop
	fn.Write([]byte{0x20, 0}) // local.get 0
	i32const(&fn, 1)
	fn.WriteByte(0x6b)           // i32.sub
	fn.Write([]byte{0x22, 0})    // local.tee 0
	fn.Write([]byte{0x0d, 0x00}) // br_if 0
	fn.WriteByte(0x0b)           // end loop
	fn.WriteByte(0x0b)           // end func

	var csec bytes.Buffer
	csec.WriteByte(1)
	csec.Write(wasmLEBU32(uint32(fn.Len())))
	csec.Write(fn.Bytes())
	sec(10, csec.Bytes())

	// Data section: iovec {1024, 32768} at offset 16, and 32768 'x' bytes at offset 1024
	var dsec bytes.Buffer
	dsec.WriteByte(2)
	iov := make([]byte, 8)
	binary.LittleEndian.PutUint32(iov[0:4], 1024)
	binary.LittleEndian.PutUint32(iov[4:8], 32768)
	dsec.WriteByte(0)
	i32const(&dsec, 16)
	dsec.WriteByte(0x0b)
	dsec.Write(wasmLEBU32(8))
	dsec.Write(iov)

	payload := bytes.Repeat([]byte{'x'}, 32768)
	dsec.WriteByte(0)
	i32const(&dsec, 1024)
	dsec.WriteByte(0x0b)
	dsec.Write(wasmLEBU32(uint32(len(payload))))
	dsec.Write(payload)
	sec(11, dsec.Bytes())

	return mod.Bytes()
}

func TestWASMHostStateSetBatchAndHTTPBatchConcurrency(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dataDir := t.TempDir()

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	barrierReady := make(chan struct{})
	var readyOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur >= 2 {
			readyOnce.Do(func() { close(barrierReady) })
		}
		select {
		case <-barrierReady:
		case <-r.Context().Done():
		}
		inFlight.Add(-1)
		_, _ = w.Write([]byte("resp:" + r.URL.Path))
	}))
	defer srv.Close()

	host, err := NewWASMHost(ctx, HostConfig{DataDir: dataDir, HTTPClient: srv.Client})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	inv := &invocationState{
		installed: &Installed{
			Manifest: &Manifest{
				ID:          "dev.arcmd.batch",
				Name:        "Batch",
				Version:     "0.1.0",
				Runtime:     RuntimeWASM,
				Main:        "plugin.wasm",
				Permissions: []Permission{PermNetwork},
			},
		},
	}

	// 1. state.set_batch writes multiple keys readable via state.get.
	var stateFrames [][]byte
	for _, kv := range [][2]string{{"k1.txt", "alpha"}, {"k2.txt", "beta"}, {"k3.txt", "gamma"}} {
		f, err := EncodeFrame(StateBatchEntry{Key: kv[0]}, []byte(kv[1]))
		if err != nil {
			t.Fatal(err)
		}
		stateFrames = append(stateFrames, f)
	}
	stateBatch, err := EncodeBatch(stateFrames)
	if err != nil {
		t.Fatal(err)
	}
	rep, _ := host.dispatch(ctx, inv, HostRequest{Op: "state.set_batch"}, stateBatch)
	if !rep.OK {
		t.Fatalf("state.set_batch failed: %+v", rep)
	}
	for _, kv := range [][2]string{{"k1.txt", "alpha"}, {"k2.txt", "beta"}, {"k3.txt", "gamma"}} {
		gRep, gBody := host.dispatch(ctx, inv, HostRequest{Op: "state.get", Key: kv[0]}, nil)
		if !gRep.OK || string(gBody) != kv[1] {
			t.Fatalf("state.get(%q) = %+v %q, want %q", kv[0], gRep, gBody, kv[1])
		}
	}

	changed, err := EncodeFrame(StateBatchEntry{Key: "k1.txt"}, []byte("changed"))
	if err != nil {
		t.Fatal(err)
	}
	emptyKey, err := EncodeFrame(StateBatchEntry{}, []byte("invalid"))
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{nil, emptyKey} {
		batch, err := EncodeBatch([][]byte{changed, invalid})
		if err != nil {
			t.Fatal(err)
		}
		if rep, _ := host.dispatch(ctx, inv, HostRequest{Op: "state.set_batch"}, batch); rep.Code != CodeInvalidArgument {
			t.Fatalf("invalid state.set_batch returned %+v", rep)
		}
		if rep, data := host.dispatch(ctx, inv, HostRequest{Op: "state.get", Key: "k1.txt"}, nil); !rep.OK || string(data) != "alpha" {
			t.Fatalf("invalid state.set_batch changed existing state: %+v %q", rep, data)
		}
	}

	// 2. http.batch executes requests concurrently and preserves exact order.
	paths := []string{"/one", "/two", "/three", "/four"}
	reqFrames := make([][]byte, len(paths))
	for i, p := range paths {
		f, err := EncodeFrame(HostRequest{Op: "http.request", Method: "GET", URL: srv.URL + p}, nil)
		if err != nil {
			t.Fatal(err)
		}
		reqFrames[i] = f
	}
	httpBatch, err := EncodeBatch(reqFrames)
	if err != nil {
		t.Fatal(err)
	}
	hRep, hBody := host.dispatch(ctx, inv, HostRequest{Op: "http.batch"}, httpBatch)
	if !hRep.OK {
		t.Fatalf("http.batch failed: %+v", hRep)
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent execution in http.batch, maxInFlight=%d", maxInFlight.Load())
	}
	replyFrames, err := DecodeBatch(hBody)
	if err != nil || len(replyFrames) != len(paths) {
		t.Fatalf("DecodeBatch failed: len=%d err=%v", len(replyFrames), err)
	}
	for i, rf := range replyFrames {
		var sub HostReply
		body, err := DecodeFrame(rf, &sub)
		if err != nil || !sub.OK || sub.Status != 200 || string(body) != "resp:"+paths[i] {
			t.Fatalf("reply[%d] = %+v %q err=%v", i, sub, body, err)
		}
	}
	// All four bodies and response headers must fit inside the outer ABI frame.
	framed, err := EncodeFrame(hRep, hBody)
	if err != nil {
		t.Fatal(err)
	}
	if rep, _ := host.doHTTPBatch(ctx, httpBatch, len(framed)); !rep.OK {
		t.Fatalf("exactly fitting batch was rejected: %+v", rep)
	}
	if rep, _ := host.doHTTPBatch(ctx, httpBatch, len(framed)-1); rep.Code != CodeNetworkError {
		t.Fatalf("oversized framed batch returned %+v", rep)
	}
}

func TestHTTPBatchStopsReadingWhenReplyExceedsLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 1024))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	host := &WASMHost{cfg: HostConfig{HTTPClient: srv.Client}}
	req, err := EncodeFrame(HostRequest{Op: "http.request", URL: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := EncodeBatch([][]byte{req, req})
	if err != nil {
		t.Fatal(err)
	}
	rep, _ := host.doHTTPBatch(ctx, batch, 256)
	if rep.Code != CodeNetworkError || rep.Error != errBatchReplyTooLarge.Error() {
		t.Fatalf("streamed batch returned %+v", rep)
	}
}

func TestBatchItemCountLimit(t *testing.T) {
	items := make([][]byte, maxBatchItems)
	blob, err := EncodeBatch(items)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeBatch(blob); err != nil || len(got) != len(items) {
		t.Fatalf("decode at count limit: len=%d err=%v", len(got), err)
	}
	if _, err := EncodeBatch(append(items, nil)); err == nil {
		t.Fatal("encoded more items than the decoder supports")
	}
}

func TestWASMDocumentSelectionAndEditsPermissions(t *testing.T) {
	ctx := context.Background()
	pluginDir := t.TempDir()
	wasmBytes := buildStdinEchoWithEditsWASM()
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.wasm"), wasmBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	host, err := NewWASMHost(ctx, HostConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	runWithPerms := func(perms ...Permission) *Response {
		t.Helper()
		inst, err := host.Start(ctx, &Installed{
			Dir:     pluginDir,
			Enabled: true,
			Manifest: &Manifest{
				ID:          "dev.arcmd.seltest",
				Name:        "Selection Test",
				Version:     "0.1.0",
				Runtime:     RuntimeWASM,
				Main:        "plugin.wasm",
				Permissions: perms,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		resp, err := inst.Invoke(ctx, Request{
			Command: "encode",
			Document: &DocumentContext{
				Path:          "demo.md",
				Text:          "# Base64 示例\n\n编码我：hello world\n",
				Selection:     Range{Start: 14, End: 25},
				SelectionText: "hello world",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Both read and write: SelectionText reaches WASM and Edits survive.
	resp := runWithPerms(PermDocumentRead, PermDocumentWrite)
	reqMap, _ := resp.Data["req"].(map[string]any)
	docMap, _ := reqMap["document"].(map[string]any)
	if docMap == nil || docMap["selectionText"] != "hello world" {
		t.Fatalf("expected selectionText in WASM stdin, got %#v", resp.Data)
	}
	selMap, _ := docMap["selection"].(map[string]any)
	if selMap == nil || selMap["start"] != float64(14) || selMap["end"] != float64(25) {
		t.Fatalf("expected selection 14..25 in WASM stdin, got %#v", selMap)
	}
	if len(resp.Edits) != 1 || resp.Edits[0] != (Edit{Range: Range{Start: 14, End: 25}, Text: "aGVsbG8gd29ybGQ="}) {
		t.Fatalf("expected edits to survive with document:write, got %+v", resp.Edits)
	}

	// Read only: SelectionText reaches WASM, Edits are stripped.
	resp = runWithPerms(PermDocumentRead)
	reqMap, _ = resp.Data["req"].(map[string]any)
	docMap, _ = reqMap["document"].(map[string]any)
	if docMap == nil || docMap["selectionText"] != "hello world" {
		t.Fatalf("expected selectionText with document:read, got %#v", resp.Data)
	}
	if len(resp.Edits) != 0 {
		t.Fatalf("edits should be stripped without document:write, got %+v", resp.Edits)
	}

	// Write only: Document (including SelectionText) is stripped, Edits survive.
	resp = runWithPerms(PermDocumentWrite)
	reqMap, _ = resp.Data["req"].(map[string]any)
	if _, hasDoc := reqMap["document"]; hasDoc {
		t.Fatalf("document should be stripped without document:read, got %#v", reqMap)
	}
	if len(resp.Edits) != 1 {
		t.Fatalf("edits should survive with document:write, got %+v", resp.Edits)
	}
}

// buildStdinEchoWithEditsWASM builds a minimal WASI module that reads stdin
// (up to 4096 bytes) and writes:
//
//	{"data":{"req":<stdin>},"edits":[{"range":{"start":14,"end":25},"text":"aGVsbG8gd29ybGQ="}]}
//
// to stdout, then exits 0.
func buildStdinEchoWithEditsWASM() []byte {
	prefix := []byte(`{"data":{"req":`)
	suffix := []byte(`},"edits":[{"range":{"start":14,"end":25},"text":"aGVsbG8gd29ybGQ="}]}`)

	const (
		iovInOff  = 16
		nreadOff  = 32
		iovOutOff = 64
		nwrOff    = 112
		prefixOff = 256
		suffixOff = 512
		stdinOff  = 1024
		stdinCap  = 4096
	)

	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	lebU := func(v uint32) []byte {
		var out []byte
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if v != 0 {
				b |= 0x80
			}
			out = append(out, b)
			if v == 0 {
				break
			}
		}
		return out
	}
	sec := func(id byte, body []byte) {
		mod.WriteByte(id)
		mod.Write(lebU(uint32(len(body))))
		mod.Write(body)
	}
	str := func(s string) []byte {
		return append(lebU(uint32(len(s))), s...)
	}

	// Type section:
	// 0: (i32, i32, i32, i32) -> i32 [fd_read, fd_write]
	// 1: (i32) -> ()                 [proc_exit]
	// 2: () -> ()                    [_start]
	var tsec bytes.Buffer
	tsec.WriteByte(3)
	tsec.Write([]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f})
	tsec.Write([]byte{0x60, 1, 0x7f, 0})
	tsec.Write([]byte{0x60, 0, 0})
	sec(1, tsec.Bytes())

	// Import section:
	// 0: fd_read, 1: fd_write, 2: proc_exit
	var isec bytes.Buffer
	isec.WriteByte(3)
	for _, imp := range []struct {
		name string
		typ  byte
	}{{"fd_read", 0}, {"fd_write", 0}, {"proc_exit", 1}} {
		isec.Write(str("wasi_snapshot_preview1"))
		isec.Write(str(imp.name))
		isec.Write([]byte{0x00, imp.typ})
	}
	sec(2, isec.Bytes())

	// Function section: func 3 is _start (type 2).
	sec(3, []byte{1, 2})
	// Memory section: 1 page.
	sec(5, []byte{1, 0x00, 1})
	// Export section: memory + _start.
	var esec bytes.Buffer
	esec.WriteByte(2)
	esec.Write(str("memory"))
	esec.Write([]byte{0x02, 0})
	esec.Write(str("_start"))
	esec.Write([]byte{0x00, 3})
	sec(7, esec.Bytes())

	// Code section: _start
	var fn bytes.Buffer
	fn.WriteByte(0) // 0 locals
	i32const := func(v int32) {
		fn.WriteByte(0x41)
		for {
			b := byte(v & 0x7f)
			v >>= 7
			if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
				fn.WriteByte(b)
				break
			}
			fn.WriteByte(b | 0x80)
		}
	}
	storeI32 := func(addr, val int32) {
		i32const(addr)
		i32const(val)
		fn.Write([]byte{0x36, 0x02, 0x00})
	}

	// Read stdin into stdinOff..stdinOff+stdinCap.
	storeI32(iovInOff, stdinOff)
	storeI32(iovInOff+4, stdinCap)
	i32const(0) // fd=stdin
	i32const(iovInOff)
	i32const(1)
	i32const(nreadOff)
	fn.Write([]byte{0x10, 0, 0x1a}) // call fd_read; drop

	// Prepare 3 iovs: prefix, stdin[0:nread], suffix.
	storeI32(iovOutOff, prefixOff)
	storeI32(iovOutOff+4, int32(len(prefix)))
	storeI32(iovOutOff+8, stdinOff)
	i32const(iovOutOff + 12)
	i32const(nreadOff)
	fn.Write([]byte{0x28, 0x02, 0x00}) // i32.load nread
	fn.Write([]byte{0x36, 0x02, 0x00}) // i32.store iovOut[1].len
	storeI32(iovOutOff+16, suffixOff)
	storeI32(iovOutOff+20, int32(len(suffix)))

	// Write all 3 iovs to stdout.
	i32const(1) // fd=stdout
	i32const(iovOutOff)
	i32const(3)
	i32const(nwrOff)
	fn.Write([]byte{0x10, 1, 0x1a}) // call fd_write; drop

	// Exit 0.
	i32const(0)
	fn.Write([]byte{0x10, 2}) // call proc_exit
	fn.WriteByte(0x0b)        // end

	var csec bytes.Buffer
	csec.WriteByte(1)
	csec.Write(lebU(uint32(fn.Len())))
	csec.Write(fn.Bytes())
	sec(10, csec.Bytes())

	// Data section: prefix and suffix.
	var dsec bytes.Buffer
	dsec.WriteByte(2)
	addData := func(off uint32, b []byte) {
		dsec.WriteByte(0)
		dsec.WriteByte(0x41)
		dsec.Write(lebU(off))
		dsec.WriteByte(0x0b)
		dsec.Write(lebU(uint32(len(b))))
		dsec.Write(b)
	}
	addData(prefixOff, prefix)
	addData(suffixOff, suffix)
	sec(11, dsec.Bytes())

	return mod.Bytes()
}
