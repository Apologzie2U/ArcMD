package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFreshVsUpgradeInstallKind(t *testing.T) {
	dirFresh := t.TempDir()
	rFresh := Open(Options{
		ConfigDir:     dirFresh,
		AppVersion:    "0.8.4",
		Locale:        "zh-Hans",
		Enabled:       true,
		ExistingState: false,
	})
	if rFresh.InstallKind() != InstallKindFresh {
		t.Fatalf("expected fresh, got %q", rFresh.InstallKind())
	}

	dirUpgrade := t.TempDir()
	rUpgrade := Open(Options{
		ConfigDir:     dirUpgrade,
		AppVersion:    "0.8.4",
		Locale:        "en",
		Enabled:       true,
		ExistingState: true,
	})
	if rUpgrade.InstallKind() != InstallKindUpgrade {
		t.Fatalf("expected upgrade, got %q", rUpgrade.InstallKind())
	}
}

func TestWhitelistBucketingAndZeroPII(t *testing.T) {
	now := time.Date(2026, 12, 13, 14, 0, 0, 0, time.Local)
	r := Open(Options{
		ConfigDir:  t.TempDir(),
		AppVersion: "0.8.4",
		Locale:     "zh-Hans",
		Enabled:    true,
		NowFn:      func() time.Time { return now },
	})

	r.RecordLaunch("gui")
	r.Inc(FeatMarkdownOpen)
	r.Inc(FeatDBViewKanban)
	r.Inc("secret.private.filename") // must be silently dropped
	r.AddActiveDuration(45 * time.Minute)
	r.UpdateSnapshot(EnvSnapshot{
		AppVersion:        "0.8.4",
		Locale:            "zh-Hans",
		SpacesCount:       5,
		MaxSpaceDocs:      320,
		AIProvider:        "https://private.internal/v1", // must normalize to "custom"
		PaperTheme:        "dark",
		OfficialPlugins:   []string{"dev.arcmd.cloud-sync", "com.company.secret-plugin"},
		CustomPluginCount: 1,
	})

	preview := r.PreviewJSON()
	if strings.Contains(preview, "secret.private.filename") {
		t.Fatalf("non-whitelisted feature leaked into preview: %s", preview)
	}
	if strings.Contains(preview, "private.internal") {
		t.Fatalf("raw AI URL leaked into preview: %s", preview)
	}
	if strings.Contains(preview, "com.company.secret-plugin") {
		t.Fatalf("custom plugin ID leaked into preview: %s", preview)
	}

	reps := r.PreviewReports()
	if len(reps) != 2 {
		t.Fatalf("expected first_launch + daily_summary, got %d", len(reps))
	}
	daily := reps[1]
	if daily.ActiveDurationBucket != "30-120m" {
		t.Fatalf("expected 30-120m bucket, got %q", daily.ActiveDurationBucket)
	}
	if daily.Scale.SpacesBucket != "4-10" || daily.Scale.DocsBucket != "100-500" {
		t.Fatalf("unexpected scale buckets: %+v", daily.Scale)
	}
	if daily.EnvFlags.AIProvider != "custom" {
		t.Fatalf("expected custom ai provider, got %q", daily.EnvFlags.AIProvider)
	}
	if len(daily.EnvFlags.OfficialPlugins) != 1 || daily.EnvFlags.OfficialPlugins[0] != "dev.arcmd.cloud-sync" {
		t.Fatalf("unexpected official plugins: %v", daily.EnvFlags.OfficialPlugins)
	}
	if daily.Features[FeatMarkdownOpen] != 1 || daily.Features[FeatDBViewKanban] != 1 {
		t.Fatalf("unexpected features: %v", daily.Features)
	}
}

func TestDisableImmediatelyWipesQueuedData(t *testing.T) {
	dir := t.TempDir()
	r := Open(Options{
		ConfigDir:  dir,
		AppVersion: "0.8.4",
		Locale:     "en",
		Enabled:    true,
	})
	r.RecordLaunch("gui")
	r.Inc(FeatAIAsk)
	if err := r.Save(); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	r.SetEnabled(false)
	if r.Enabled() {
		t.Fatal("expected disabled")
	}
	if len(r.PreviewReports()) != 0 {
		t.Fatalf("expected zero preview reports after disable, got %d", len(r.PreviewReports()))
	}

	// Verify persisted JSON on disk also wiped queued counters.
	raw, err := os.ReadFile(filepath.Join(dir, "telemetry.json"))
	if err != nil {
		t.Fatalf("read telemetry.json: %v", err)
	}
	if strings.Contains(string(raw), FeatAIAsk) {
		t.Fatalf("expected wiped counters on disk, found %s", string(raw))
	}
}

func TestFirstLaunchRolloverAndUploadCap(t *testing.T) {
	var received []Report
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var batch BatchPayload
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Errorf("decode failed: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received = append(received, batch.Reports...)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer ts.Close()

	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	r := Open(Options{
		ConfigDir:    t.TempDir(),
		AppVersion:   "0.8.4",
		Locale:       "zh-Hans",
		Enabled:      true,
		Endpoint:     ts.URL,
		NowFn:        func() time.Time { return day },
		AllowInTests: true,
	})

	// 1. First launch uploads once
	if err := r.FlushFirstLaunch(context.Background()); err != nil {
		t.Fatalf("FlushFirstLaunch failed: %v", err)
	}
	if !r.FirstLaunchSent() || len(received) != 1 || received[0].ReportType != ReportTypeFirstLaunch {
		t.Fatalf("unexpected first_launch state: sent=%v received=%+v", r.FirstLaunchSent(), received)
	}
	// Second call is a no-op
	if err := r.FlushFirstLaunch(context.Background()); err != nil {
		t.Fatalf("second FlushFirstLaunch failed: %v", err)
	}
	if len(received) != 1 {
		t.Fatalf("expected no duplicate first_launch, got %d", len(received))
	}

	// 2. Simulate 10 offline days -> capped at MaxPendingDays (7)
	for i := 0; i < 10; i++ {
		r.RecordLaunch("gui")
		r.Inc(FeatMarkdownOpen)
		day = day.AddDate(0, 0, 1)
	}
	r.RecordLaunch("gui")
	r.Inc(FeatWorkspaceSplit)

	received = nil
	if err := r.Flush(context.Background(), false, true); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	// 7 sealed days + 1 current day = 8 reports max
	if len(received) != MaxPendingDays+1 {
		t.Fatalf("expected %d reports (7 pending + today), got %d", MaxPendingDays+1, len(received))
	}

	// 3. Flushing again with no new activity should send nothing (signature deduplicated)
	received = nil
	if err := r.Flush(context.Background(), false, true); err != nil {
		t.Fatalf("second Flush failed: %v", err)
	}
	if len(received) != 0 {
		t.Fatalf("expected 0 reports on unchanged re-flush, got %d", len(received))
	}
}

func TestEnvDisabledGuard(t *testing.T) {
	t.Setenv("ARCMD_TELEMETRY", "off")
	if !EnvDisabled() {
		t.Fatal("expected EnvDisabled true when ARCMD_TELEMETRY=off")
	}
	r := Open(Options{
		ConfigDir:  t.TempDir(),
		AppVersion: "0.8.4",
		Enabled:    true,
	})
	if r.Enabled() {
		t.Fatal("expected recorder disabled under ARCMD_TELEMETRY=off")
	}
}

func TestEndpointDefaultsAndDevHomeGuard(t *testing.T) {
	t.Setenv("ARCMD_HOME", "")
	t.Setenv("ARCMD_TELEMETRY_URL", "")
	r := Open(Options{ConfigDir: t.TempDir(), AppVersion: "0.8.4", Enabled: true})
	if got := r.Endpoint(); got != DefaultEndpoint || got != "https://telemetry.beyonder.cc/api/v1/report" {
		t.Fatalf("unexpected default endpoint: %q", got)
	}

	// Isolated ARCMD_HOME dev sessions must not hit production by default.
	t.Setenv("ARCMD_HOME", t.TempDir())
	if got := r.Endpoint(); got != "" {
		t.Fatalf("expected empty endpoint under ARCMD_HOME, got %q", got)
	}

	// Explicit ARCMD_TELEMETRY_URL overrides ARCMD_HOME guard for intentional testing.
	t.Setenv("ARCMD_TELEMETRY_URL", "https://telemetry.beyonder.cc/api/v1/report")
	if got := r.Endpoint(); got != "https://telemetry.beyonder.cc/api/v1/report" {
		t.Fatalf("expected explicit ARCMD_TELEMETRY_URL override, got %q", got)
	}
}
