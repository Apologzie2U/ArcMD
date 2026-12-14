package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	arcmd "github.com/Ciao1019/ArcMD"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo/ui"
)

// fakeUpdates answers checks with release, or err.
type fakeUpdates struct {
	disabled bool
	reason   update.DisableReason
	release  *fakeRelease
	err      error
	checks   int
}

func (f *fakeUpdates) DisableReason() update.DisableReason {
	if f.reason != update.DisableNone {
		return f.reason
	}
	if f.disabled {
		return update.DisableReadOnly
	}
	return update.DisableNone
}
func (f *fakeUpdates) Check(context.Context) (updateRelease, error) {
	f.checks++
	if f.err != nil || f.release == nil {
		return nil, f.err
	}
	return f.release, nil
}

type fakeRelease struct {
	version, notes string
	installs       int
	err            error
}

func (r *fakeRelease) Version() string { return r.version }
func (r *fakeRelease) Notes() string   { return r.notes }
func (r *fakeRelease) Install(_ context.Context, progress func(done, total int64)) error {
	r.installs++
	progress(512, 1024)
	progress(1024, 1024)
	return r.err
}

// withUpdates gives a test app a fake update service, a relaunch it
// counts and pages it records.
func withUpdates(a *App, f *fakeUpdates) (relaunched *int, opened *[]string) {
	relaunched, opened = new(int), new([]string)
	a.updates.svc = f
	a.updates.asked = false
	a.modelChanged()
	a.updates.relaunch = func() { *relaunched++ }
	a.updates.openURL = func(url string) { *opened = append(*opened, url) }
	return
}

func TestUpdateBackgroundDownloadsAndRestarts(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.AutoDownloadUpdate = true
	f := &fakeUpdates{release: &fakeRelease{version: "0.2.0"}}
	relaunched, _ := withUpdates(a, f)
	tt.Frame()
	if f.checks != 0 {
		t.Fatal("no check at launch: it waits", update.FirstCheck)
	}
	tt.Advance(update.FirstCheck)
	tt.Frame()
	if f.checks != 1 || f.release.installs != 1 {
		t.Fatalf("checks %d, installs %d: background download opted in", f.checks, f.release.installs)
	}
	tt.Advance(time.Second)
	if !tt.HasText("更新已准备就绪！") || !tt.HasText("点击重新启动") {
		t.Fatalf("the ready card shows above the spaces: %q", tt.Texts())
	}
	tt.Click("更新已准备就绪！")
	tt.Frame()
	if *relaunched != 1 {
		t.Fatal("clicking the card restarts")
	}
	if a.prefs.PendingUpdate != "0.2.0" {
		t.Fatalf("pending update %q", a.prefs.PendingUpdate)
	}
	// Two hours on, a downloaded update is not checked again.
	a.updates.next = a.services.Now() // the next check falls due
	tt.Frame()
	if f.checks != 1 {
		t.Fatalf("checked %d times with an update waiting", f.checks)
	}
}

func TestUpdateDefaultNotifiesFirstThenDownloads(t *testing.T) {
	a, tt := newTestApp(t)
	if a.prefs.AutoDownloadUpdate {
		t.Fatal("AutoDownloadUpdate must be false by default")
	}
	f := &fakeUpdates{release: &fakeRelease{version: "0.3.0", notes: "## 新功能\n\n- 自动更新"}}
	withUpdates(a, f)
	tt.Frame()
	tt.Advance(update.FirstCheck)
	tt.Frame()
	tt.Advance(time.Second)
	if f.release.installs != 0 {
		t.Fatal("default mode must prompt before downloading")
	}
	if a.updates.toast != nil || tt.HasText("查看更新") {
		t.Fatalf("toast must not duplicate sidebar card when sidebar is visible: %q", tt.Texts())
	}
	if !tt.HasText("ArcMD 有新版本") || !tt.HasText("ArcMD 0.3.0") {
		t.Fatalf("the available card: %q", tt.Texts())
	}
	tt.Click("ArcMD 有新版本")
	tt.Frame()
	if !a.updates.window || !tt.HasText("• 自动更新") || !tt.HasText("下载并安装") {
		t.Fatalf("the update window with the notes: %q", tt.Texts())
	}
	tt.Click("下载并安装")
	tt.Frame()
	if f.release.installs != 1 || !tt.HasText("安装并重新启动") {
		t.Fatalf("downloaded, ready to install: %q", tt.Texts())
	}
	tt.Click("以后再说")
	tt.Frame()
	if a.updates.window || !tt.HasText("更新已准备就绪！") {
		t.Fatalf("later leaves the ready card: %q", tt.Texts())
	}
}

func TestUpdateBackgroundDownloadFailureFallsBackToNotice(t *testing.T) {
	a, tt := newTestApp(t)
	a.prefs.AutoDownloadUpdate = true
	f := &fakeUpdates{release: &fakeRelease{version: "0.3.0", err: errors.New("network timeout")}}
	withUpdates(a, f)
	tt.Frame()
	tt.Advance(update.FirstCheck)
	tt.Frame()
	tt.Advance(time.Second)
	if a.updates.found != "0.3.0" || a.updates.ready != "" {
		t.Fatalf("expected fallback found=0.3.0 ready='', got found=%q ready=%q", a.updates.found, a.updates.ready)
	}
	if a.updates.toast != nil {
		t.Fatalf("toast must stay nil while sidebar is visible, got %+v", a.updates.toast)
	}
	if !tt.HasText("ArcMD 有新版本") || !tt.HasText("ArcMD 0.3.0") {
		t.Fatalf("expected fallback sidebar banner after background download error: %q", tt.Texts())
	}
	if summary := a.updateSummary(); !strings.Contains(summary, "0.3.0") {
		t.Fatalf("expected available summary, got %q", summary)
	}
	if a.updates.checkErr == nil || !strings.Contains(a.updates.checkErr.Error(), "network timeout") {
		t.Fatalf("expected checkErr to retain download error, got %v", a.updates.checkErr)
	}
}

func TestUpdateCheckFailureRetriesSooner(t *testing.T) {
	a, tt := newTestApp(t)
	f := &fakeUpdates{err: errors.New("offline")}
	withUpdates(a, f)
	tt.Frame()
	tt.Advance(update.FirstCheck)
	tt.Frame()
	if f.checks != 1 {
		t.Fatalf("expected 1 check, got %d", f.checks)
	}
	// Should retry after update.RetryInterval (15m), not update.Interval (2h).
	tt.Advance(update.RetryInterval - time.Second)
	tt.Frame()
	if f.checks != 1 {
		t.Fatalf("expected no retry before RetryInterval, got %d checks", f.checks)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if f.checks != 2 {
		t.Fatalf("expected retry after RetryInterval, got %d checks", f.checks)
	}
}

func TestUpdateManualCheck(t *testing.T) {
	a, tt := newTestApp(t)
	f := &fakeUpdates{}
	withUpdates(a, f)
	tt.Frame()
	a.checkForUpdates()
	tt.Frame()
	if !tt.HasText("ArcMD 已是最新版本") {
		t.Fatalf("up to date: %q", tt.Texts())
	}
	tt.Click("好")
	tt.Frame()
	if a.updates.window {
		t.Fatal("the window closes")
	}

	f.err = errors.New("offline")
	a.checkForUpdates()
	tt.Frame()
	if !tt.HasText("无法检查更新：offline") || !tt.HasText("手动下载") {
		t.Fatalf("failed check: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.updates.window {
		t.Fatal("Esc closes the window")
	}

	f.err, f.release = nil, &fakeRelease{version: "0.2.0"}
	a.checkForUpdates()
	tt.Frame()
	if !tt.HasText("ArcMD 0.2.0") || !tt.HasText("当前版本 "+Version) || !tt.HasText("有新版本可用") {
		t.Fatalf("found: %q", tt.Texts())
	}
	tt.Click("以后再说")
	tt.Frame()
	if tt.HasText("ArcMD 有新版本") {
		t.Fatal("put off, the update leaves no banner")
	}
}

func TestUpdateDisabledBuild(t *testing.T) {
	a, tt := newTestApp(t)
	f := &fakeUpdates{disabled: true}
	_, opened := withUpdates(a, f)
	tt.Frame()
	tt.Advance(update.FirstCheck + time.Second)
	tt.Frame()
	if f.checks != 0 {
		t.Fatal("a build that cannot update never checks")
	}
	a.checkForUpdates()
	tt.Frame()
	if !tt.HasText("前往下载页面") {
		t.Fatalf("disabled: %q", tt.Texts())
	}
	tt.Click("前往下载页面")
	tt.Frame()
	if len(*opened) != 1 || (*opened)[0] != update.ReleaseURL("") {
		t.Fatalf("opened %q", *opened)
	}
}

func TestUpdateDisabledReasons(t *testing.T) {
	cases := []struct {
		name   string
		reason update.DisableReason
	}{
		{"package-manager", update.DisablePackageManager},
		{"layout-mismatch", update.DisableLayoutMismatch},
		{"appimage", update.DisableAppImage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			f := &fakeUpdates{reason: tc.reason}
			_, opened := withUpdates(a, f)
			tt.Frame()
			tt.Advance(update.FirstCheck + time.Second)
			tt.Frame()
			if f.checks != 0 {
				t.Fatalf("disabled (%v) build must not run background checks", tc.reason)
			}
			a.openSettings(tabGeneral)
			tt.Frame()
			if !tt.HasText(tc.reason.SettingsSummary()) {
				t.Fatalf("settings summary %q not shown in %q", tc.reason.SettingsSummary(), tt.Texts())
			}
			a.settingsOpen = false
			a.checkForUpdates()
			tt.Frame()
			if !tt.HasText(tc.reason.WindowMessage()) || !tt.HasText("前往下载页面") {
				t.Fatalf("disabled window message %q not shown in %q", tc.reason.WindowMessage(), tt.Texts())
			}
			tt.Click("前往下载页面")
			tt.Frame()
			if len(*opened) != 1 || (*opened)[0] != update.ReleaseURL("") {
				t.Fatalf("opened %q", *opened)
			}
		})
	}
}

func TestUpdateToastWhileSidebarHidden(t *testing.T) {
	a, tt := newTestApp(t)
	relaunched, _ := withUpdates(a, &fakeUpdates{})
	a.updates.ready = "0.2.0"
	tt.Frame()
	if a.updates.toast != nil {
		t.Fatal("the banner says it while the sidebar shows")
	}
	a.toggleSidebar()
	tt.Frame()
	tt.Advance(time.Second)
	if a.updates.toast == nil || !tt.HasText("重新启动") {
		t.Fatalf("the toast: %q", tt.Texts())
	}
	tt.Click("关闭")
	tt.Frame()
	if a.updates.toast != nil {
		t.Fatal("✕ closes the toast")
	}
	a.toggleSidebar()
	tt.Frame()
	a.toggleSidebar()
	tt.Frame()
	if a.updates.toast != nil {
		t.Fatal("a notice toasts once")
	}
	a.updates.ready = "0.2.1"
	tt.Frame()
	tt.Advance(time.Second)
	if a.updates.toast == nil {
		t.Fatal("a newer update is news again")
	}
	tt.Click("重新启动")
	tt.Frame()
	if *relaunched != 1 {
		t.Fatal("the toast's button restarts")
	}
}

func TestUpdatedCardAfterRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")}
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	if err := store.Save(&prefs.Prefs{PendingUpdate: Version}); err != nil {
		t.Fatal(err)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// This launch makes the first space too, whose tour is not the point.
	a.tour = tour{}
	a.tourSeen()
	_, opened := withUpdates(a, &fakeUpdates{})
	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("ArcMD 已更新！") || !tt.HasText("新功能") || !tt.HasText("进入交流群") || !tt.HasText("请作者喝杯咖啡") {
		t.Fatalf("the updated card: %q", tt.Texts())
	}
	if p, _ := store.Load(); p.PendingUpdate != "" {
		t.Fatal("the pending update is cleared")
	}
	notes := update.ReleaseNotes(arcmd.Changelog, Version)
	if notes == "" {
		t.Fatalf("missing changelog section for %s", Version)
	}
	var sampleHeading string
	for _, line := range strings.Split(notes, "\n") {
		if h, ok := strings.CutPrefix(line, "### "); ok {
			sampleHeading = strings.TrimSpace(h)
			break
		}
	}
	if sampleHeading == "" {
		t.Fatalf("expected a ### heading in changelog for %s", Version)
	}

	tt.Click("新功能")
	tt.Frame()
	if len(*opened) != 0 {
		t.Fatalf("clicking 新功能 should open built-in doc, not external URL: %q", *opened)
	}
	if !a.updates.whatsNewOpen || a.updates.whatsNewEd == nil || !a.updates.whatsNewEd.ReadOnly {
		t.Fatalf("expected read-only built-in whats-new editor, open=%v ed=%v", a.updates.whatsNewOpen, a.updates.whatsNewEd)
	}
	if a.updates.whatsNewEd.Doc.Icon == "" || !strings.HasPrefix(a.updates.whatsNewEd.Doc.Cover, "gradient:") {
		t.Fatalf("expected release icon and gradient cover, got icon=%q cover=%q", a.updates.whatsNewEd.Doc.Icon, a.updates.whatsNewEd.Doc.Cover)
	}
	docText := a.updates.whatsNewEd.Text()
	if !strings.Contains(docText, "ArcMD "+Version) || !strings.Contains(docText, sampleHeading) {
		t.Fatalf("whats-new doc missing expected heading %q: %q", sampleHeading, docText)
	}
	if !tt.HasText("v"+Version+" 更新日志.md") || !tt.HasText("只读") || !tt.HasText("在 GitHub 查看") {
		t.Fatalf("whats-new toolbar missing expected labels: %q", tt.Texts())
	}
	if tt.HasText("编辑中，点击设为只读") {
		t.Fatalf("read-only built-in changelog must not show edit lock toggle: %q", tt.Texts())
	}
	tt.Type("edit attempt")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.updates.whatsNewEd.Text() != docText || !a.updates.whatsNewEd.ReadOnly {
		t.Fatalf("built-in changelog must remain strictly read-only")
	}
	tt.Click("在 GitHub 查看")
	tt.Frame()
	if len(*opened) != 1 || (*opened)[0] != update.ReleaseURL(Version) {
		t.Fatalf("opened %q", *opened)
	}
	tt.Click("关闭更新日志")
	tt.Frame()
	if a.updates.whatsNewOpen {
		t.Fatal("关闭更新日志 should close the built-in changelog")
	}
	tt.Click("进入交流群")
	tt.Frame()
	if !a.updates.communityOpen || !tt.HasText("ArcMD 交流群") || !tt.HasText("扫一扫，备注") || !tt.HasText("添加之后拉你进群") {
		t.Fatalf("community modal: %q", tt.Texts())
	}
	tt.Click("ArcMD")
	tt.Frame()
	if got := tt.Clipboard(); got != "ArcMD" {
		t.Fatalf("remark clipboard %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.updates.communityOpen {
		t.Fatal("Esc closes the community modal")
	}
	tt.Click("请作者喝杯咖啡")
	tt.Frame()
	if !a.updates.sponsorOpen || !tt.HasText("喜欢 ArcMD 吗？") || !tt.HasText("微信赞赏码") || !tt.HasText("Cizai_") || !tt.HasText("微信扫一扫 · 赞赏作者") {
		t.Fatalf("sponsor modal: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.updates.sponsorOpen {
		t.Fatal("Esc closes the sponsor modal")
	}
	tt.Click("关闭")
	tt.Frame()
	if tt.HasText("ArcMD 已更新！") {
		t.Fatal("✕ puts the card away")
	}

	// A restart that did not land on the new version says nothing.
	if err := store.Save(&prefs.Prefs{PendingUpdate: "9.9.9"}); err != nil {
		t.Fatal(err)
	}
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b.updates.updatedTo != "" {
		t.Fatal("not updated")
	}
}

func TestAboutSponsorModal(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSettings(tabAbout)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("请作者喝杯咖啡") {
		t.Fatalf("about footer missing sponsor button: %q", tt.Texts())
	}
	tt.Click("请作者喝杯咖啡")
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !a.updates.sponsorOpen || !tt.HasText("喜欢 ArcMD 吗？") || !tt.HasText("微信赞赏码") || !tt.HasText("Cizai_") || !tt.HasText("微信扫一扫 · 赞赏作者") {
		t.Fatalf("about sponsor modal: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.updates.sponsorOpen {
		t.Fatal("Esc should close sponsor modal")
	}
	if !a.settingsOpen {
		t.Fatal("Esc closing top sponsor modal should keep settings open")
	}
}

func TestWhatsNewFromSettingsAndFallback(t *testing.T) {
	a, tt := newTestApp(t)
	_, opened := withUpdates(a, &fakeUpdates{})
	a.openSettings(tabGeneral)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	scrollSettingsTo(t, tt, "更新日志")
	if err := tt.Click("更新日志"); err != nil {
		t.Fatalf("click 更新日志: %v", err)
	}
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("opening built-in changelog from settings should close settings")
	}
	if !a.updates.whatsNewOpen || a.updates.whatsNewEd == nil || !a.updates.whatsNewEd.ReadOnly {
		t.Fatalf("whats-new doc did not open from settings: open=%v ed=%v", a.updates.whatsNewOpen, a.updates.whatsNewEd)
	}
	// Clicking the previously open sidebar document must dismiss the built-in changelog.
	if err := tt.Click("Welcome"); err != nil {
		t.Fatalf("click Welcome: %v", err)
	}
	tt.Frame()
	if a.updates.whatsNewOpen {
		t.Fatal("opening sidebar doc should close built-in changelog")
	}

	a.openWhatsNew("9.9.9-test")
	tt.Frame()
	if !a.updates.whatsNewOpen || a.updates.whatsNewEd == nil || !a.updates.whatsNewEd.ReadOnly {
		t.Fatalf("fallback whats-new doc did not open")
	}
	if got := a.updates.whatsNewEd.Text(); !strings.Contains(got, "暂无该版本的内置更新日志。") {
		t.Fatalf("fallback whats-new text mismatch: %q", got)
	}
	tt.Click("在 GitHub 查看")
	tt.Frame()
	if len(*opened) != 1 || (*opened)[0] != update.ReleaseURL("9.9.9-test") {
		t.Fatalf("opened %q", *opened)
	}
	if err := tt.Click("后退"); err != nil {
		t.Fatalf("click 后退: %v", err)
	}
	tt.Frame()
	if a.updates.whatsNewOpen {
		t.Fatal("后退 should close built-in changelog")
	}
}

func TestArrowCutsOutOfHeart(t *testing.T) {
	area := func(pts [][2]float32) float32 {
		var s float32
		for i := range pts {
			p, q := pts[i], pts[(i+1)%len(pts)]
			s += p[0]*q[1] - q[0]*p[1]
		}
		return s / 2
	}
	var heart [][2]float32
	for _, s := range heartSegments {
		heart = append(heart, s[0])
	}
	arrow := arrowOutline(0)
	if h, w := area(heart), area(arrow); h*w >= 0 || -w > h/4 {
		t.Fatalf("heart %v, arrow %v: the arrow must run the other way, within the heart", h, w)
	}
	for _, p := range arrow {
		if p[0] < 60 || p[0] > 190 || p[1] < 60 || p[1] > 170 {
			t.Fatalf("arrow point %v outside the heart's middle", p)
		}
	}
	if dy, scale, alpha := heartPose(0); dy != 0 || scale != 1 || alpha != 0 {
		t.Fatal("at rest")
	}
	if dy, _, _ := heartPose(15.0 / 120); dy != -10 {
		t.Fatalf("lifted %v", dy)
	}
	if dy, _, _ := heartPose(45.0 / 120); dy != 17.5 {
		t.Fatalf("dipped %v", dy)
	}
	if _, scale, alpha := heartPose(1); scale != 1.29 || alpha != 0 {
		t.Fatal("the ripple ends grown and gone")
	}
}

func TestSnapshotUpdates(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the update banners")
	for _, name := range []string{"ready", "available", "updated", "community", "sponsor", "sponsor@narrow", "whats-new", "whats-new@narrow", "toast", "window-found", "window-ready", "window-disabled-pkg", "window-appimage", "ready@dark", "updated@dark", "community@dark", "sponsor@dark", "whats-new@dark", "settings"} {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			withUpdates(a, &fakeUpdates{})
			if base, ok := strings.CutSuffix(name, "@dark"); ok {
				name = base + "-dark"
				tt.SetDark(true)
			}
			if base, ok := strings.CutSuffix(name, "@narrow"); ok {
				name = base + "-narrow"
				tt.Resize(640, 540)
			}
			rel := &fakeRelease{version: "0.2.0", notes: "## 新功能\n\n- 自动更新：在后台下载新版本\n- 侧边栏的更新提示\n\n## 修复\n\n- 修复了分屏时的滚动问题"}
			switch name {
			case "ready", "ready-dark":
				a.updates.ready = "0.2.0"
			case "available":
				a.updates.found, a.updates.release = "0.2.0", rel
			case "updated", "updated-dark":
				a.updates.updatedTo = Version
			case "community", "community-dark":
				a.updates.updatedTo = Version
				a.updates.communityOpen = true
			case "sponsor", "sponsor-dark", "sponsor-narrow":
				a.updates.updatedTo = Version
				a.updates.sponsorOpen = true
			case "whats-new", "whats-new-dark", "whats-new-narrow":
				a.updates.updatedTo = Version
				a.openWhatsNew(Version)
			case "toast":
				a.updates.ready = "0.2.0"
				a.toggleSidebar()
			case "window-found":
				a.updates.release, a.updates.window, a.updates.phase = rel, true, phaseFound
			case "window-ready":
				a.updates.release, a.updates.ready, a.updates.window, a.updates.phase = rel, "0.2.0", true, phaseReady
			case "window-disabled-pkg":
				withUpdates(a, &fakeUpdates{reason: update.DisablePackageManager})
				a.checkForUpdates()
			case "window-appimage":
				withUpdates(a, &fakeUpdates{reason: update.DisableAppImage})
				a.checkForUpdates()
			case "settings":
				a.openSettings(tabGeneral)
			}
			tt.Frame()
			tt.Advance(1200 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "update-"+name+".png"), tt)
		})
	}
}

func TestUpdatePlanASnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Plan A update flow")
	rel := &fakeRelease{
		version: "0.8.1",
		notes:   "## 重点更新\n\n- 发现新版本立即弹出提示，点击后再下载\n- 修复自动更新初始化时序与下载失败降级提醒\n- 检查失败改为 15 分钟短重试",
	}
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"plan-a-light-available", false},
		{"plan-a-dark-available", true},
		{"plan-a-window-found", false},
		{"plan-a-light-ready", false},
		{"plan-a-settings", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})
			tt.SetDark(tc.dark)
			withUpdates(a, &fakeUpdates{release: rel})
			switch tc.name {
			case "plan-a-light-available", "plan-a-dark-available":
				tt.Frame()
				tt.Advance(update.FirstCheck)
			case "plan-a-window-found":
				tt.Frame()
				tt.Advance(update.FirstCheck)
				tt.Frame()
				tt.Advance(800 * time.Millisecond)
				tt.Click("ArcMD 有新版本")
			case "plan-a-light-ready":
				a.updates.ready = "0.8.1"
			case "plan-a-settings":
				a.openSettings(tabGeneral)
			}
			tt.Frame()
			tt.Advance(1000 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, tc.name+".png"), tt)
		})
	}
}
