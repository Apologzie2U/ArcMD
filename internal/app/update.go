package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	arcmd "github.com/Ciao1019/ArcMD"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// updateStartExe captures the executable path at startup before any in-app update replaces it on Linux.
var updateStartExe, _ = os.Executable()

// Software updates, as Arc's and Cra's: ArcMD checks its GitHub releases
// in the background, ten seconds after launch and every eight hours,
// downloads a new version on its own (unless the user turned that off) and
// says so in a card above the spaces at the foot of the sidebar, or in a
// toast while the sidebar is hidden. Clicking it restarts into the new
// version, whose first launch says "ArcMD 已更新！". "检查更新…" opens the
// update window. MyGo's Updater downloads, checks the signature and
// replaces the app; the views are in updateview.go.

// updateService finds and installs new versions: MyGo's Updater, or a
// fake in tests.
type updateService interface {
	// DisableReason reports why this build cannot update itself, or DisableNone when enabled.
	DisableReason() update.DisableReason
	// Check returns the newer release, or nil when ArcMD is up to date.
	Check(ctx context.Context) (updateRelease, error)
}

// updateRelease is a newer version of ArcMD.
type updateRelease interface {
	Version() string
	// Notes are the release notes, in Markdown.
	Notes() string
	// Install downloads the release and puts it in place of the app; it
	// runs at the next launch.
	Install(ctx context.Context, progress func(done, total int64)) error
}

// mygoUpdates is MyGo's Updater.
type mygoUpdates struct{}

func linuxUpdateDisableReason() update.DisableReason {
	if runtime.GOOS != "linux" {
		return update.DisableNone
	}
	exe := updateStartExe
	if exe == "" {
		exe, _ = os.Executable()
	}
	if fsutil.AppImagePath(exe) != "" {
		return update.DisableAppImage
	}
	return update.DetectLinuxDisableReason(exe, os.Getenv("XDG_DATA_DIRS"))
}

func (mygoUpdates) DisableReason() update.DisableReason {
	if mygo.IsDev() {
		return update.DisableDev
	}
	if reason := linuxUpdateDisableReason(); reason != update.DisableNone {
		return reason
	}
	if !mygo.Updater.Enabled() {
		return update.DisableReadOnly
	}
	return update.DisableNone
}

func (u mygoUpdates) Check(ctx context.Context) (updateRelease, error) {
	if u.DisableReason() != update.DisableNone {
		return nil, mygo.ErrUpdatesDisabled
	}
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return mygoRelease{up}, nil
}

type mygoRelease struct{ up *mygo.Update }

func (r mygoRelease) Version() string { return r.up.Version }
func (r mygoRelease) Notes() string   { return r.up.Notes }
func (r mygoRelease) Install(ctx context.Context, progress func(done, total int64)) error {
	if reason := linuxUpdateDisableReason(); reason != update.DisableNone {
		return errors.New(reason.WindowMessage())
	}
	return r.up.Install(ctx, progress)
}

// updatePhase is what the update window shows (Cra's UpdaterWindowView).
type updatePhase int

const (
	phaseChecking updatePhase = iota
	phaseUpToDate
	phaseFound
	phaseDownloading
	phaseReady
	phaseFailed
	phaseDisabled
)

// updateState is the updater's state.
type updateState struct {
	svc updateService
	// async runs checks and downloads on goroutines, as the running app
	// does; tests run them at once.
	async bool
	// disabledReason is svc.DisableReason, asked once: it probes the disk.
	disabledReason update.DisableReason
	asked          bool
	// next is when the next background check is due.
	next time.Time
	// checking and downloading are the work under way; cancel stops it.
	checking, downloading bool
	cancel                context.CancelFunc
	// release is the newer version found, downloading or downloaded;
	// received and total its download's progress.
	release         updateRelease
	received, total int64
	// ready is the version downloaded and waiting for a restart; found the
	// one a background check found while automatic updates are off.
	ready, found string
	// updatedTo is the version this launch was updated to, for the
	// "updated" card, until its ✕.
	updatedTo string
	// dismissed hides the ready/found banner until a newer version or launch.
	dismissed        bool
	dismissedVersion string
	// window shows the update window on phase; failure is why it failed.
	window          bool
	communityOpen   bool
	sponsorOpen     bool
	whatsNewOpen    bool
	whatsNewVersion string
	whatsNewEd      *editor.Editor
	phase           updatePhase
	failure         string
	// told is the last notice toasted, toast the one showing.
	told, toast *update.Notice
	toastFrames int
	// shown is the banner shown last frame and since when, for its
	// entrance and the heart's first beat.
	shown      string
	shownSince time.Time
	// lastCheck is when the last check answered.
	lastCheck time.Time
	checkErr  error
	// relaunch restarts ArcMD and openURL opens a page in the browser;
	// tests replace them.
	relaunch func()
	openURL  func(url string)
}

// startUpdates notes, at launch, whether the restart before installed the
// version this ArcMD is.
func (a *App) startUpdates() {
	if v := a.prefs.PendingUpdate; v != "" {
		if v == Version {
			a.updates.updatedTo = Version
		}
		a.prefs.PendingUpdate = ""
		if !a.prefsBroken {
			a.savePrefs()
		}
	}
}

// updateDisableReason reports why this build cannot update itself, or DisableNone when enabled.
func (a *App) updateDisableReason() update.DisableReason {
	u := &a.updates
	if u.svc == nil {
		return update.DisableReadOnly
	}
	if !u.asked {
		u.disabledReason, u.asked = u.svc.DisableReason(), true
	}
	return u.disabledReason
}

// updatesEnabled reports whether this build can update itself.
func (a *App) updatesEnabled() bool {
	return a.updateDisableReason() == update.DisableNone
}

// updateTick runs the background checks.
func (a *App) updateTick() {
	c := ui.Current()
	u := &a.updates
	if !a.updatesEnabled() {
		return
	}
	now := c.Now()
	if u.next.IsZero() {
		u.next = now.Add(update.FirstCheck)
	}
	if update.Due(u.next, now) {
		u.next = now.Add(update.Interval)
		if !u.checking && !u.downloading && u.ready == "" {
			a.checkUpdates(false)
		}
	}
	a.wakeModelAfter(u.next.Sub(now))
}

// run does work off the main thread in the running app, and done back on
// it; tests do both at once.
func (a *App) runUpdate(work func() func()) {
	if !a.updates.async || a.win == nil {
		work()()
		return
	}
	go func() {
		done := work()
		a.win.Update(done)
	}()
}

// checkForUpdates is "检查更新…": the update window, checking at once.
func (a *App) checkForUpdates() {
	defer a.modelChanged()
	u := &a.updates
	u.window = true
	switch {
	case u.ready != "":
		u.phase = phaseReady
	case !a.updatesEnabled():
		u.phase = phaseDisabled
	case u.downloading:
		u.phase = phaseDownloading
	case u.found != "" && u.release != nil:
		u.phase = phaseFound
	default:
		u.phase = phaseChecking
		if !u.checking {
			a.checkUpdates(true)
		}
	}
}

// checkUpdates asks for a newer release; manual is the user's own check,
// which the window answers.
func (a *App) checkUpdates(manual bool) {
	u := &a.updates
	u.checking = true
	svc := u.svc
	a.runUpdate(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		rel, err := svc.Check(ctx)
		return func() { a.checked(rel, err) }
	})
}

// checked takes a check's answer.
func (a *App) checked(rel updateRelease, err error) {
	defer a.modelChanged()
	u := &a.updates
	u.checking = false
	u.lastCheck, u.checkErr = a.now, err
	asked := u.window && u.phase == phaseChecking
	switch {
	case err != nil:
		u.next = a.now.Add(update.RetryInterval)
		if asked {
			u.phase, u.failure = phaseFailed, i18n.T("无法检查更新：")+err.Error()
		}
	case rel == nil:
		if asked {
			u.phase = phaseUpToDate
		}
	case asked:
		// The user checked: the window offers the download.
		u.release = rel
		u.dismissed = false
		u.dismissedVersion = ""
		u.phase = phaseFound
	case a.prefs.AutoDownloadUpdate:
		u.release = rel
		a.downloadUpdate()
	default:
		u.release, u.found = rel, rel.Version()
		if u.dismissedVersion != rel.Version() {
			u.dismissed = false
			u.dismissedVersion = ""
		}
	}
}

// downloadUpdate downloads the release found, which a restart installs.
func (a *App) downloadUpdate() {
	defer a.modelChanged()
	u := &a.updates
	if u.release == nil || u.downloading {
		return
	}
	rel := u.release
	u.downloading = true
	u.received, u.total = 0, 0
	if u.window {
		u.phase = phaseDownloading
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	var shown atomic.Int64
	shown.Store(-1)
	a.runUpdate(func() func() {
		err := rel.Install(ctx, func(done, total int64) {
			// Tell the window as the percentage changes, not every block.
			pct := int64(0)
			if total > 0 {
				pct = done * 100 / total
			}
			if !a.updates.async || a.win == nil || shown.Swap(pct) == pct {
				if !a.updates.async || a.win == nil {
					u.received, u.total = done, total
				}
				return
			}
			a.win.Update(func() { u.received, u.total = done, total; a.modelChanged() })
		})
		return func() { a.downloaded(rel, err) }
	})
}

// downloaded takes the end of a download.
func (a *App) downloaded(rel updateRelease, err error) {
	defer a.modelChanged()
	u := &a.updates
	u.downloading = false
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		u.checkErr = err
		if u.ready == "" {
			u.release, u.found = rel, rel.Version()
			if u.dismissedVersion != rel.Version() {
				u.dismissed = false
				u.dismissedVersion = ""
			}
		}
		if u.window && u.phase == phaseDownloading {
			u.phase, u.failure = phaseFailed, i18n.T("下载更新失败：")+err.Error()
		}
		return
	}
	u.checkErr = nil
	u.ready, u.found = rel.Version(), ""
	u.dismissed = false
	u.dismissedVersion = ""
	if u.window {
		u.phase = phaseReady
	}
}

// installUpdate restarts into the downloaded version, or downloads the one
// found first. Documents are saved as on quitting: a document that cannot
// be saved keeps ArcMD open.
func (a *App) installUpdate() {
	defer a.modelChanged()
	u := &a.updates
	if u.ready == "" {
		a.downloadUpdate()
		return
	}
	if !a.confirmLeaveDocs(a.residentDocuments(), a.installUpdate) {
		return
	}
	a.prefs.PendingUpdate = u.ready
	a.savePrefs()
	if u.relaunch != nil {
		u.relaunch()
		return
	}
	mygo.App.Relaunch()
}

// closeUpdateWindow is the window's Later, Cancel and Close: a download
// under way stops, and an update found and put off leaves the banner.
func (a *App) closeUpdateWindow() {
	defer a.modelChanged()
	u := &a.updates
	if u.downloading && u.cancel != nil {
		u.cancel()
		u.downloading = false
	}
	if u.phase == phaseFound {
		u.found = ""
		if u.ready == "" {
			u.release = nil
		}
	}
	u.window = false
}

// updateNotice is what the update banner says now.
func (a *App) updateNotice() *update.Notice {
	u := &a.updates
	return update.Current(u.ready, u.found, u.dismissed)
}

// actOnNotice is a click on the banner or the toast's button.
func (a *App) actOnNotice(n update.Notice) {
	defer a.modelChanged()
	u := &a.updates
	u.toast = nil
	if n.Kind == update.Ready {
		a.installUpdate()
		return
	}
	u.window, u.phase = true, phaseFound
}

// dismissBanner is a banner's ✕: the ready/found card hides until a newer
// version or launch, the updated card goes.
func (a *App) dismissBanner() {
	defer a.modelChanged()
	u := &a.updates
	switch {
	case u.ready != "":
		u.dismissed = true
		u.dismissedVersion = u.ready
		u.toast = nil
	case u.found != "":
		u.dismissedVersion = u.found
		u.found, u.release = "", nil
		u.toast = nil
	default:
		u.updatedTo = ""
	}
}

// openUpdatePage opens a page about ArcMD's releases in the browser.
func (a *App) openUpdatePage(url string) {
	if a.updates.openURL != nil {
		a.updates.openURL(url)
		return
	}
	mygo.Shell.OpenExternal(url)
}

// openCommunityGroup opens the community QR code dialog from the post-update banner.
func (a *App) openCommunityGroup() {
	defer a.modelChanged()
	a.updates.communityOpen = true
}

// openSponsor opens the WeChat appreciation QR code dialog from the
// post-update banner or Settings → About.
func (a *App) openSponsor() {
	defer a.modelChanged()
	a.updates.sponsorOpen = true
}

// openWhatsNew opens the built-in read-only changelog document for version
// (defaulting to the running Version) in the main document card.
func (a *App) openWhatsNew(version string) {
	defer a.modelChanged()
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		v = Version
	}
	a.settingsOpen = false
	a.library.open = false
	u := &a.updates
	if u.whatsNewOpen && u.whatsNewVersion == v && u.whatsNewEd != nil {
		u.whatsNewEd.ReadOnly = true
		u.whatsNewEd.Focus()
		return
	}
	notes := update.ReleaseNotes(arcmd.Changelog, v)
	meta, body := update.ExtractReleaseMeta(notes)
	header := fmt.Sprintf("---\nicon: %q\ncover: %q\n---\n\n# ArcMD %s %s\n\n", meta.Icon, meta.Cover, v, i18n.T("更新日志"))
	var md string
	if body != "" {
		md = header + body + "\n"
	} else {
		md = header + fmt.Sprintf("%s [%s](%s)\n", i18n.T("暂无该版本的内置更新日志。"), i18n.T("在 GitHub 查看"), update.ReleaseURL(v))
	}
	ed := editor.New(md)
	ed.ReadOnly = true
	ed.Focus()
	u.whatsNewVersion = v
	u.whatsNewEd = ed
	u.whatsNewOpen = true
}

func (a *App) closeWhatsNew() {
	defer a.modelChanged()
	u := &a.updates
	u.whatsNewOpen = false
	u.whatsNewVersion = ""
	u.whatsNewEd = nil
}

func (a *App) whatsNewTitle() string {
	ver := a.updates.whatsNewVersion
	if ver == "" {
		ver = Version
	}
	return "ArcMD " + ver + " " + i18n.T("更新日志")
}

// updateToastTick toasts the banner's news while the sidebar is hidden.
func (a *App) updateToastTick() {
	u := &a.updates
	if u.window {
		u.toast = nil
		return
	}
	n := a.updateNotice()
	if n == nil {
		u.toast = nil
		return
	}
	visible := !a.focus && (!a.folded() || a.library.open)
	if t := update.Toast(n, u.told, visible); t != nil {
		u.toast, u.told, u.toastFrames = t, t, 0
	}
	if u.toast != nil && *u.toast != *n {
		u.toast = nil
	}
}

// toggleAutoUpdate turns automatic background downloading of new versions on or off.
func (a *App) toggleAutoUpdate() {
	defer a.modelChanged()
	a.prefs.AutoDownloadUpdate = !a.prefs.AutoDownloadUpdate
	a.savePrefs()
	u := &a.updates
	if a.prefs.AutoDownloadUpdate && u.found != "" && u.release != nil {
		// Turned on with an update found: download it now.
		u.found = ""
		a.downloadUpdate()
	}
}

// updateSummary says where the updates stand, for the settings.
func (a *App) updateSummary() string {
	u := &a.updates
	switch {
	case !a.updatesEnabled():
		return a.updateDisableReason().SettingsSummary()
	case u.ready != "":
		return "ArcMD " + u.ready + i18n.T(" 已下载，重新启动后安装。")
	case u.downloading:
		return i18n.T("正在下载新版本…")
	case u.found != "":
		return "ArcMD " + u.found + i18n.T(" 可以更新。")
	case u.checking:
		return i18n.T("正在检查更新…")
	case u.lastCheck.IsZero():
		return i18n.T("从 GitHub Releases 获取新版本。")
	case u.checkErr != nil:
		return i18n.T("上次检查失败：") + u.checkErr.Error()
	}
	return i18n.T("上次检查：") + u.lastCheck.Format(i18n.T("1月2日 15:04")) + i18n.T("，已是最新版本。")
}
