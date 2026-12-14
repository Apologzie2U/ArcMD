package plugin

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const hardenedWASMChildEnv = "ARCMD_TEST_HARDENED_WASM_CHILD"

// TestWASMHostUnderHardenedRuntime verifies that executing a real WASI plugin
// survives macOS Hardened Runtime without JIT or unsigned-executable-memory
// entitlements (matching notarized Developer ID releases).
func TestWASMHostUnderHardenedRuntime(t *testing.T) {
	if os.Getenv(hardenedWASMChildEnv) == "1" {
		runHardenedWASMChild(t)
		return
	}

	codesignPath, err := exec.LookPath("codesign")
	if err != nil {
		t.Skip("codesign not available")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	signedExe := filepath.Join(t.TempDir(), "plugin.hardened.test")
	if err := copyExecutable(exe, signedExe); err != nil {
		t.Fatalf("copy test binary: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	signCmd := exec.CommandContext(ctx, codesignPath, "--force", "--options", "runtime", "--sign", "-", signedExe)
	if out, err := signCmd.CombinedOutput(); err != nil {
		t.Fatalf("codesign --options runtime failed: %v\n%s", err, out)
	}
	verifyOut, err := exec.CommandContext(ctx, codesignPath, "-dv", "--verbose=4", signedExe).CombinedOutput()
	if err != nil {
		t.Fatalf("codesign -dv failed: %v\n%s", err, verifyOut)
	}
	if !hasHardenedRuntimeFlag(string(verifyOut)) {
		t.Fatalf("expected hardened runtime flag in codesign output:\n%s", verifyOut)
	}

	child := exec.CommandContext(ctx, signedExe, "-test.run", "^TestWASMHostUnderHardenedRuntime$", "-test.v")
	child.Env = append(os.Environ(), hardenedWASMChildEnv+"=1")
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("WASM plugin execution failed under macOS Hardened Runtime: %v\n%s", err, out)
	}
}

func runHardenedWASMChild(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	host, err := NewWASMHost(ctx, HostConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewWASMHost: %v", err)
	}
	defer host.Close()

	pluginDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.wasm"), buildEchoSecretsWASM(), 0o644); err != nil {
		t.Fatalf("write plugin.wasm: %v", err)
	}
	inst, err := host.Start(ctx, &Installed{
		Dir:     pluginDir,
		Enabled: true,
		Manifest: &Manifest{
			ID:      "dev.arcmd.hardened-echo",
			Name:    "Hardened Echo",
			Version: "0.1.0",
			Runtime: RuntimeWASM,
			Main:    "plugin.wasm",
		},
	})
	if err != nil {
		t.Fatalf("host.Start: %v", err)
	}
	defer inst.Close()

	resp, err := inst.Invoke(ctx, Request{Command: "ping"})
	if err != nil {
		t.Fatalf("inst.Invoke: %v", err)
	}
	if resp == nil || resp.Toast != "ping" {
		t.Fatalf("resp = %+v, want Toast=ping", resp)
	}
}

func hasHardenedRuntimeFlag(codesignOutput string) bool {
	for line := range strings.SplitSeq(codesignOutput, "\n") {
		if strings.HasPrefix(line, "CodeDirectory ") && strings.Contains(line, "flags=") && strings.Contains(line, "runtime") {
			return true
		}
	}
	return false
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
