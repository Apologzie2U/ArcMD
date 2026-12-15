package app

import (
	"context"
	"strings"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	telemetryUpgradeDelay = 30 * time.Second
	telemetryFirstDaily   = 5 * time.Minute
	telemetryFlushEvery   = 30 * time.Minute
	telemetryActiveCap    = 2 * time.Minute
)

const (
	docFeatMath uint8 = 1 << iota
	docFeatMermaid
	docFeatTransclude
	docFeatAnnotation
)

type telemetryState struct {
	rec             *telemetry.Recorder
	previewOpen     bool
	previewJSON     string
	lastDBViewKey   string
	nextFlush       time.Time
	lastActiveTick  time.Time
	flushing        bool
	async           bool
	seenDocFeatures map[string]uint8
}

func (a *App) initTelemetry(existingSpaces bool) {
	if a == nil {
		return
	}
	enabled := a.prefs == nil || !a.prefs.TelemetryDisabled
	a.telemetry.rec = telemetry.Open(telemetry.Options{
		ConfigDir:     a.cfg.ConfigDir,
		AppVersion:    Version,
		Locale:        i18n.Language(),
		Enabled:       enabled,
		ExistingState: existingSpaces,
	})
	a.telemetry.rec.RecordLaunch("gui")
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()
}

func (a *App) telemetryEnabled() bool {
	if a == nil || a.prefs == nil {
		return false
	}
	return !a.prefs.TelemetryDisabled && !telemetry.EnvDisabled()
}

func (a *App) setTelemetryEnabled(on bool) {
	if a == nil || a.prefs == nil {
		return
	}
	defer a.modelChanged()
	a.prefs.TelemetryDisabled = !on
	if !a.prefsBroken {
		a.savePrefs()
	}
	if a.telemetry.rec != nil {
		a.telemetry.rec.SetEnabled(on)
		if on {
			a.refreshTelemetrySnapshot()
			_ = a.telemetry.rec.Save()
		}
		if a.telemetry.previewOpen {
			a.telemetry.previewJSON = a.telemetry.rec.PreviewJSON()
		}
	}
}

func (a *App) telemetryInc(feature string) {
	if a == nil || a.telemetry.rec == nil || feature == "" {
		return
	}
	a.telemetry.rec.Inc(feature)
}

func (a *App) telemetryRecordDocOpen(d *document) {
	if a == nil || a.telemetry.rec == nil || d == nil || d.loadErr != nil {
		return
	}
	switch {
	case d.isPDF():
		a.telemetry.rec.Inc(telemetry.FeatReaderPDF)
	case d.isBook():
		if vault.IsEPUB(d.rel) {
			a.telemetry.rec.Inc(telemetry.FeatReaderEPUB)
		} else {
			a.telemetry.rec.Inc(telemetry.FeatReaderHTML)
		}
	case d.isMDZ():
		a.telemetry.rec.Inc(telemetry.FeatArchiveMDZ)
	case d.isWhiteboard():
		a.telemetry.rec.Inc(telemetry.FeatBoardOpen)
	case d.isDatabase():
		// Database opens are counted via telemetryTrackDBView using the active view type.
	default:
		a.telemetry.rec.Inc(telemetry.FeatMarkdownOpen)
	}
}

func (a *App) telemetryTrackDBView() {
	if a == nil || a.telemetry.rec == nil {
		return
	}
	if a.doc == nil || !a.doc.isDatabase() || a.doc.dbView == nil || a.doc.loadErr != nil {
		a.telemetry.lastDBViewKey = ""
		return
	}
	v := a.doc.dbView.ActiveView()
	if v == nil {
		return
	}
	key := a.doc.rel + ":" + v.ID
	if a.telemetry.lastDBViewKey == key {
		return
	}
	a.telemetry.lastDBViewKey = key
	if feat := telemetry.DBViewFeature(string(v.Type)); feat != "" {
		a.telemetry.rec.Inc(feat)
	}
}

func (a *App) telemetryInspectSavedDoc(d *document) {
	if a == nil || a.telemetry.rec == nil || d == nil || d.ed == nil || d.loadErr != nil {
		return
	}
	if d.isDatabase() || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() {
		return
	}
	doc := d.ed.Committed()
	if doc == nil {
		return
	}
	var mask uint8
	var walk func([]*model.Block)
	walk = func(blocks []*model.Block) {
		for _, b := range blocks {
			if b == nil {
				continue
			}
			switch b.Kind {
			case "math":
				mask |= docFeatMath
			case "code":
				if strings.EqualFold(strings.TrimSpace(b.Language), "mermaid") {
					mask |= docFeatMermaid
				}
			case "image":
				if _, _, ok := wiki.ParseSectionRef(b.URL); ok {
					mask |= docFeatTransclude
				}
			}
			for _, r := range b.Runs {
				if r.Style.Annotation != "" {
					mask |= docFeatAnnotation
				}
				if !r.Style.NoMath && strings.Count(r.Text, "$") >= 2 {
					mask |= docFeatMath
				}
			}
			if len(b.Children) > 0 {
				walk(b.Children)
			}
		}
	}
	walk(doc.Blocks)
	if mask == 0 {
		return
	}
	if a.telemetry.seenDocFeatures == nil {
		a.telemetry.seenDocFeatures = make(map[string]uint8)
	}
	docKey := d.rel
	if d.space != nil {
		docKey = d.space.ID + "/" + d.rel
	}
	prev := a.telemetry.seenDocFeatures[docKey]
	newly := mask &^ prev
	if newly == 0 {
		return
	}
	a.telemetry.seenDocFeatures[docKey] = prev | mask
	if newly&docFeatMath != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorMath)
	}
	if newly&docFeatMermaid != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorMermaid)
	}
	if newly&docFeatTransclude != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorTransclude)
	}
	if newly&docFeatAnnotation != 0 {
		a.telemetry.rec.Inc(telemetry.FeatEditorAnnotation)
	}
}

func (a *App) refreshTelemetrySnapshot() {
	if a == nil || a.telemetry.rec == nil || !a.telemetry.rec.Enabled() {
		return
	}
	spacesCount := 0
	maxDocs := len(a.docs)
	if a.state != nil {
		for _, sp := range a.state.Spaces {
			if sp != nil && !sp.IsExternal() {
				spacesCount++
			}
		}
	}
	for _, pt := range a.pageTrees {
		if n := countTreeDocs(pt.nodes); n > maxDocs {
			maxDocs = n
		}
	}

	aiProvider := "none"
	if a.prefs != nil && strings.TrimSpace(a.prefs.AI.Provider) != "" {
		aiProvider = a.prefs.AI.Provider
	}

	paperTheme := "auto"
	if a.state != nil {
		if sp := a.state.ActiveSpace(); sp != nil {
			th := space.ThemeOf(sp)
			if th.Appearance == "light" || th.Appearance == "dark" {
				paperTheme = th.Appearance
			}
		}
	}

	var officialPlugins []string
	customCount := 0
	for _, p := range a.installed {
		if p == nil || !p.Enabled {
			continue
		}
		if strings.HasPrefix(p.Manifest.ID, "dev.arcmd.") {
			officialPlugins = append(officialPlugins, p.Manifest.ID)
		} else {
			customCount++
		}
	}

	a.telemetry.rec.UpdateSnapshot(telemetry.EnvSnapshot{
		AppVersion:        Version,
		Locale:            i18n.Language(),
		SpacesCount:       spacesCount,
		MaxSpaceDocs:      maxDocs,
		AIProvider:        aiProvider,
		PaperTheme:        paperTheme,
		OfficialPlugins:   officialPlugins,
		CustomPluginCount: customCount,
	})
}

func countTreeDocs(nodes []*vault.Node) int {
	n := 0
	for _, nd := range nodes {
		if nd == nil {
			continue
		}
		if nd.Dir {
			n += countTreeDocs(nd.Children)
		} else {
			n++
		}
	}
	return n
}

// onTourFinishedTelemetry runs when the introductory tour is finished or skipped:
// if telemetry remains enabled (default opt-out), transmit the one-time first_launch
// report together with the initial daily_summary in one batch so Day-1 DAU, platform,
// and version metrics are immediately consistent.
func (a *App) onTourFinishedTelemetry() {
	if a == nil || a.telemetry.rec == nil || !a.telemetryEnabled() {
		return
	}
	if !a.telemetry.rec.FirstLaunchSent() {
		a.telemetry.nextFlush = time.Time{}
		a.flushTelemetry(true, true)
	}
}

func (a *App) telemetryTick(c *ui.Context) {
	if a == nil || a.telemetry.rec == nil {
		return
	}
	a.telemetryTrackDBView()

	if !a.telemetryEnabled() {
		return
	}

	now := c.Now()
	if windowAwake(c) {
		if !a.telemetry.lastActiveTick.IsZero() {
			delta := now.Sub(a.telemetry.lastActiveTick)
			if delta > 0 {
				if delta > telemetryActiveCap {
					delta = telemetryActiveCap
				}
				a.telemetry.rec.AddActiveDuration(delta)
			}
		}
		a.telemetry.lastActiveTick = now
	} else {
		a.telemetry.lastActiveTick = time.Time{}
	}

	// Defer automatic upload while the first-run tour is still open so the user
	// sees the notice and can opt out before any first_launch packet leaves.
	if a.tour.open {
		return
	}

	if a.telemetry.nextFlush.IsZero() {
		if !a.telemetry.rec.FirstLaunchSent() {
			a.telemetry.nextFlush = now.Add(telemetryUpgradeDelay)
		} else {
			a.telemetry.nextFlush = now.Add(telemetryFirstDaily)
		}
	}

	if !now.Before(a.telemetry.nextFlush) {
		a.telemetry.nextFlush = now.Add(telemetryFlushEvery)
		a.flushTelemetry(!a.telemetry.rec.FirstLaunchSent(), true)
	}
	a.wakeModelAfter(a.telemetry.nextFlush.Sub(now))
}

func (a *App) flushTelemetry(includeFirst, includeToday bool) {
	if a == nil || a.telemetry.rec == nil || !a.telemetryEnabled() || a.telemetry.flushing {
		return
	}
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()

	rec := a.telemetry.rec
	if !a.telemetry.async || a.win == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rec.Flush(ctx, includeFirst, includeToday)
		return
	}

	a.telemetry.flushing = true
	win := a.win
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rec.Flush(ctx, includeFirst, includeToday)
		win.Update(func() {
			a.telemetry.flushing = false
		})
	}()
}

func (a *App) saveTelemetryOnQuit() {
	if a == nil || a.telemetry.rec == nil || !a.telemetryEnabled() {
		return
	}
	a.refreshTelemetrySnapshot()
	_ = a.telemetry.rec.Save()
}

func (a *App) openTelemetryPreview() {
	if a == nil {
		return
	}
	defer a.modelChanged()
	a.refreshTelemetrySnapshot()
	if a.telemetry.rec != nil {
		a.telemetry.previewJSON = a.telemetry.rec.PreviewJSON()
	} else {
		a.telemetry.previewJSON = "{}"
	}
	a.telemetry.previewOpen = true
}

func (a *App) settingsTelemetry(pal settingsLook) {
	settingsSection(pal, i18n.T("隐私与统计"), "")
	enabled := a.telemetryEnabled()
	note := i18n.T("仅按天汇总版本、系统与功能使用频次，绝不包含任何文档内容、文件名、路径或个人信息；关闭后立即清空本地待上报缓存。")
	if telemetry.EnvDisabled() {
		note = i18n.T("已通过环境变量（ARCMD_TELEMETRY=off 或 DO_NOT_TRACK=1）强制关闭。")
	}
	settingsToggleRow(pal, "telemetry-enabled", i18n.T("发送匿名使用统计"), note, &enabled, func() {
		if telemetry.EnvDisabled() {
			return
		}
		a.setTelemetryEnabled(enabled)
	})
	settingsDivider(pal)
	ui.Row().Key("telemetry-inspect-row").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("待上报的匿名统计数据")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(i18n.T("以下为 ArcMD 下一次发送的完整明文 JSON，不含任何文档内容、文件名或个人身份信息。")).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		})
		settingsBtn(pal, "telemetry-preview-btn", i18n.T("查看待上报数据…"), sbtnSecondary, false).OnClick(func() {
			a.openTelemetryPreview()
		})
	})
}

func (a *App) telemetryPreviewView() {
	a.spaceModal("telemetry-preview", &a.telemetry.previewOpen, func(mt *ui.Theme) {
		ui.Column().Style(style.Width(540), style.Gap(12)).Children(func() {
			ui.Text(i18n.T("待上报的匿名统计数据")).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(mt.Text))
			ui.Text(i18n.T("以下为 ArcMD 下一次发送的完整明文 JSON，不含任何文档内容、文件名或个人身份信息。")).
				Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(mt.TextMuted))

			ui.Box().Key("telemetry-json-well").Style(
				style.Height(300),
				style.Radius(10),
				style.Background(mt.Surface.Alpha(0.75)),
				style.BorderWidth(1),
				style.BorderColor(mt.Border.Alpha(0.7)),
				style.Overflow(style.Clip),
			).Children(func() {
				ui.ScrollView().Key("telemetry-json-scroll").Style(
					style.Width(style.Fill),
					style.Height(style.Fill),
					style.Padding(12, 14),
				).Children(func() {
					ui.Text(a.telemetry.previewJSON).Style(
						style.Font("monospace"),
						style.FontSize(11.5),
						style.LineHeight(1.55),
						style.TextColor(mt.Text),
					)
				})
			})

			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spacer()
				a.button("telemetry-copy", i18n.T("复制 JSON"), sbtnSecondary, false).OnClick(func() {
					mygo.Clipboard.WriteText(a.telemetry.previewJSON)
					a.notify("已复制统计 JSON。")
				})
				a.button("telemetry-close", i18n.T("关闭"), sbtnPrimary, false).OnClick(func() {
					a.telemetry.previewOpen = false
					a.modelChanged()
				})
			})
		})
	})
}
