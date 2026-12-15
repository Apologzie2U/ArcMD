package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/egoist/mygo/ui"
)

func attachTestTelemetryServer(t *testing.T, a *App, existingSpaces bool) (received func() []telemetry.Report) {
	t.Helper()
	var mu sync.Mutex
	var got []telemetry.Report
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var batch telemetry.BatchPayload
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		got = append(got, batch.Reports...)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(ts.Close)

	// Clear telemetry.json written by New() using wall-clock time so the fixed
	// test clock below does not trigger a spurious date rollover on other dates.
	_ = os.Remove(filepath.Join(a.cfg.ConfigDir, "telemetry.json"))
	a.telemetry.rec = telemetry.Open(telemetry.Options{
		ConfigDir:     a.cfg.ConfigDir,
		AppVersion:    Version,
		Locale:        "zh-Hans",
		Enabled:       !a.prefs.TelemetryDisabled,
		Endpoint:      ts.URL,
		NowFn:         func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local) },
		AllowInTests:  true,
		ExistingState: existingSpaces,
	})
	a.telemetry.rec.RecordLaunch("gui")
	a.refreshTelemetrySnapshot()
	return func() []telemetry.Report {
		mu.Lock()
		defer mu.Unlock()
		out := make([]telemetry.Report, len(got))
		copy(out, got)
		return out
	}
}

func TestTelemetryTourDefaultSendsFirstLaunch(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")})
	if err != nil {
		t.Fatal(err)
	}
	got := attachTestTelemetryServer(t, a, false)

	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	tt.Frame()
	tt.Advance(time.Second)

	if !a.tour.open {
		t.Fatal("expected tour open on first launch")
	}
	if !tt.HasText("发送匿名使用统计以帮助改进 ArcMD（不含文档内容与个人信息，随时可在设置关闭）") {
		t.Fatalf("expected telemetry opt-out notice in tour: %v", tt.Texts())
	}
	// Nothing sent before the user finishes or skips the tour.
	if len(got()) != 0 {
		t.Fatalf("expected 0 reports while tour is open, got %d", len(got()))
	}

	// Skipping the tour while keeping default ON immediately sends first_launch (fresh)
	// plus initial daily_summary so Day-1 DAU, launch count, and platform/version are populated.
	if err := tt.Click("跳过"); err != nil {
		t.Fatal(err)
	}
	settleTour(tt)

	reps := got()
	if len(reps) != 2 ||
		reps[0].ReportType != telemetry.ReportTypeFirstLaunch ||
		reps[0].InstallKind != telemetry.InstallKindFresh ||
		reps[1].ReportType != telemetry.ReportTypeDailySummary ||
		reps[1].Launches.GUI < 1 {
		t.Fatalf("expected fresh first_launch + initial daily_summary, got %+v", reps)
	}

	// Recording a feature after the tour uploads at the 5-minute sync window,
	// and a subsequent 30-minute tick with no changes sends nothing.
	a.telemetryInc(telemetry.FeatDBViewKanban)
	tt.Advance(telemetryFirstDaily + time.Second)
	tt.Frame()
	reps = got()
	if len(reps) != 3 || reps[2].Features[telemetry.FeatDBViewKanban] != 1 {
		t.Fatalf("expected updated daily_summary with kanban feature after 5m, got %+v", reps)
	}

	// Advancing 30m updates the active duration bucket ("<5m" -> "30-120m");
	// advancing another 30m while still within "30-120m" and with no new features sends nothing.
	tt.Advance(telemetryFlushEvery + time.Second)
	tt.Frame()
	reps = got()
	if len(reps) != 4 || reps[3].ActiveDurationBucket != "30-120m" {
		t.Fatalf("expected duration bucket update to 30-120m, got %+v", reps)
	}

	tt.Advance(telemetryFlushEvery + time.Second)
	tt.Frame()
	if len(got()) != 4 {
		t.Fatalf("expected no redundant upload when counters and bucket unchanged, got %d reports", len(got()))
	}
}

func TestTelemetryTourOptOutBlocksFirstLaunch(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")})
	if err != nil {
		t.Fatal(err)
	}
	got := attachTestTelemetryServer(t, a, false)

	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	tt.Frame()
	tt.Advance(time.Second)

	// Opt out directly on the tour card before dismissing.
	if err := tt.Click("发送匿名使用统计"); err != nil {
		t.Fatalf("click tour telemetry checkbox: %v", err)
	}
	tt.Frame()
	if !a.prefs.TelemetryDisabled {
		t.Fatal("expected TelemetryDisabled=true after clicking tour checkbox")
	}

	if err := tt.Click("跳过"); err != nil {
		t.Fatal(err)
	}
	settleTour(tt)
	tt.Advance(45 * time.Second)
	tt.Frame()

	if len(got()) != 0 {
		t.Fatalf("expected 0 reports after opting out in tour, got %+v", got())
	}
}

func TestTelemetryUpgradeDelayedFirstLaunch(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")}
	// Seed existing spaces.json & TourSeen=true to simulate an existing user upgrading.
	first, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	first.prefs.TourSeen = true
	first.savePrefs()
	// Remove telemetry.json to simulate upgrading from a version prior to telemetry.
	_ = os.Remove(filepath.Join(cfg.ConfigDir, "telemetry.json"))

	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a.telemetry.rec.InstallKind() != telemetry.InstallKindUpgrade {
		t.Fatalf("expected New() to detect upgrade install_kind, got %q", a.telemetry.rec.InstallKind())
	}
	got := attachTestTelemetryServer(t, a, true)

	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	tt.Frame()

	tt.Advance(10 * time.Second)
	tt.Frame()
	if len(got()) != 0 {
		t.Fatalf("expected no report before 30s upgrade delay, got %d", len(got()))
	}

	tt.Advance(25 * time.Second)
	tt.Frame()
	reps := got()
	if len(reps) == 0 || reps[0].ReportType != telemetry.ReportTypeFirstLaunch || reps[0].InstallKind != telemetry.InstallKindUpgrade {
		t.Fatalf("expected upgrade first_launch after 30s delay, got %+v", reps)
	}
}

func TestTelemetrySettingsPreviewAndFeatureHooks(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.prefs.TourSeen = true
	a.tour = tour{}

	tt := ui.NewTester(a.View, 1200, 820)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	tt.Frame()

	// Exercise real user features and verify counters + zero PII.
	a.newDocNamed("", "SuperSecretTitle")
	tt.Frame()
	a.toggleSource()
	tt.Frame()
	a.newDatabaseNamed("", "PrivateCRM")
	tt.Frame()
	if a.doc != nil && a.doc.isDatabase() {
		a.doc.dbView.SetActiveView("view_board")
		tt.Frame()
	}

	// Open Settings -> General and open the plaintext JSON preview modal.
	a.openSettings(tabGeneral)
	tt.Frame()
	a.openTelemetryPreview()
	tt.Frame()

	if !a.telemetry.previewOpen || !tt.HasText("待上报的匿名统计数据") {
		t.Fatalf("expected telemetry preview modal open: %v", tt.Texts())
	}
	preview := a.telemetry.previewJSON
	for _, want := range []string{
		telemetry.FeatMarkdownCreate,
		telemetry.FeatSourceMode,
		telemetry.FeatDBCreate,
		telemetry.FeatDBViewTable,
	} {
		if !strings.Contains(preview, want) {
			t.Fatalf("expected preview JSON to include %q, got:\n%s", want, preview)
		}
	}
	// Privacy check: document titles and temp paths must NEVER appear in telemetry JSON.
	for _, forbidden := range []string{"SuperSecretTitle", "PrivateCRM", dir} {
		if strings.Contains(preview, forbidden) {
			t.Fatalf("privacy leak: found %q in telemetry preview JSON:\n%s", forbidden, preview)
		}
	}

	// Disabling telemetry wipes queued data and updates preview immediately.
	a.setTelemetryEnabled(false)
	tt.Frame()
	if !strings.Contains(a.telemetry.previewJSON, `"disabled"`) {
		t.Fatalf("expected disabled status in preview JSON after opt-out, got:\n%s", a.telemetry.previewJSON)
	}
}

func TestTelemetrySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render telemetry preview")
	for _, dark := range []bool{false, true} {
		name := "telemetry-preview-light"
		if dark {
			name = "telemetry-preview-dark"
		}
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			a, err := New(Config{ConfigDir: filepath.Join(tmp, "config"), DocumentsDir: filepath.Join(tmp, "docs")})
			if err != nil {
				t.Fatal(err)
			}
			a.prefs.TourSeen = true
			a.tour = tour{}
			tt := ui.NewTester(a.View, 1200, 760)
			tt.SetLocale("zh-Hans")
			tt.SetDark(dark)
			tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
			tt.Frame()

			a.telemetryInc(telemetry.FeatMarkdownOpen)
			a.telemetryInc(telemetry.FeatDBViewKanban)
			a.telemetryInc(telemetry.FeatAIAsk)
			a.openSettings(tabGeneral)
			a.openTelemetryPreview()
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}
