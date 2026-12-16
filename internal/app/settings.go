package app

import (
	_ "embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo"
	uiglass "github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/logo-horizontal.png
var logoHorizontalBytes []byte

//go:embed assets/logo-horizontal-dark.png
var logoHorizontalDarkBytes []byte

var logoHorizontalBitmap = sync.OnceValue(func() *ui.Bitmap {
	bm, err := ui.DecodeBitmap(logoHorizontalBytes)
	if err != nil {
		panic(err)
	}
	return bm
})

var logoHorizontalDarkBitmap = sync.OnceValue(func() *ui.Bitmap {
	bm, err := ui.DecodeBitmap(logoHorizontalDarkBytes)
	if err != nil {
		panic(err)
	}
	return bm
})

// aboutSerifFont mirrors ArcMD's serif stack so the About editorial headline
// and tribute quote match the official website's literary typography.
const aboutSerifFont = "Georgia, Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, SimSun, serif"

// Settings tabs.
const (
	tabGeneral    = "general"
	tabAppearance = "appearance"
	tabSpaces     = "spaces"
	tabShortcuts  = "shortcuts"
	tabAI         = "ai"
	tabAbout      = "about"
)

const (
	sbtnSecondary = iota
	sbtnPrimary
	sbtnGhost
	sbtnDanger
)

const (
	statusOK = iota
	statusWarn
	statusErr
)

// openSettings shows the settings on a tab.
func (a *App) openSettings(tab string) {
	defer a.modelChanged()
	a.settingsOpen = true
	a.settingsTab = tab
	a.shortcutQuery = ""
	a.refreshAgentSkillsCache()
	a.refreshClipperTargets()
	a.refreshSettingsSpacesCache()
}

func settingsTabTitle(tab string) string {
	switch tab {
	case tabAppearance:
		return i18n.T("外观")
	case tabSpaces:
		return i18n.T("空间")
	case tabShortcuts:
		return i18n.T("快捷键")
	case tabAI:
		return i18n.T("AI 问答")
	case tabAbout:
		return i18n.T("关于")
	default:
		return i18n.T("通用")
	}
}

// settingsView renders a clean neutral studio Settings modal inspired by
// Skylight's inset white content sheet and Brainwave 2.0's hairline rows:
// a soft neutral shell with categorized left navigation and a crisp inset
// sheet featuring a fixed header bar and borderless open rows.
func (a *App) settingsView() {
	c := ui.Current()
	if !a.settingsOpen {
		return
	}
	t := c.Theme()

	w, h := c.Size().Peek().Width, c.Size().Peek().Height
	modalW := min(float32(800), max(float32(540), w-36))
	modalH := min(float32(588), max(float32(400), h-40))
	narrow := modalW < 640
	navW := float32(204)
	if narrow {
		navW = 162
	}
	const modalRadius float32 = 16

	pal := settingsColors(t, a.look)
	contentTheme := settingsContentTheme(t, pal)

	type navItem struct {
		id, label, icon string
	}
	navGroups := []struct {
		heading string
		items   []navItem
	}{
		{
			heading: i18n.T("偏好设置"),
			items: []navItem{
				{tabGeneral, i18n.T("通用"), "settings"},
				{tabAppearance, i18n.T("外观"), "type"},
				{tabShortcuts, i18n.T("快捷键"), "keyboard"},
			},
		},
		{
			heading: i18n.T("工作区"),
			items: []navItem{
				{tabSpaces, i18n.T("空间"), "layers"},
				{tabAI, i18n.T("AI 问答"), "ask"},
			},
		},
		{
			heading: i18n.T("应用"),
			items: []navItem{
				{tabAbout, i18n.T("关于"), "info"},
			},
		},
	}

	a.dialog("settings", &a.settingsOpen, func() { a.settingsOpen = false }, func(backdrop, panel ui.Element) {
		styleModalBackdrop(backdrop, t, a.look)

		panel.Style(style.Width(modalW), style.Height(modalH), style.Radius(modalRadius), style.Background(pal.shellBg), style.Shadow(style.BoxShadow{Y: 24, Blur: 64, Spread: -12, Color: pal.shadow}), style.Overflow(style.Clip)).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				if len(a.look.stops) >= 2 {
					a.look.paint(pt, r, modalRadius, false)
				} else {
					pt.Fill(r, pal.shellBg, modalRadius)
				}
				pt.Border(r, pal.shellBorder, 1, modalRadius)
			}).
			Style(modalTransition)

		panel.Children(func() {
			ui.DynamicOn(func() string { a.watchModel(); return a.settingsTab }, func(string) {
				ui.Row().Key("settings-body").Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0), style.Align(style.Stretch)).Children(func() {
					// Left neutral navigation rail. Top header matches right sticky header
					// height (8px inset + 54px bar = 62px) so RoleTabList aligns cleanly
					// with the right-hand scrollable viewport.
					ui.Column().Key("settings-rail").Style(style.Width(navW), style.Align(style.Stretch)).Children(func() {
						ui.Row().Key("settings-rail-head").Style(style.Height(62), style.Padding(8, 14, 0, 20), style.Align(style.Center)).Children(func() {
							ui.Text(i18n.T("设置")).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(pal.navActiveText), style.SingleLine(true))
						})

						ui.Column().Key("settings-tabs").Style(style.Grow(1), style.Padding(4, 10, 14, 10), style.Gap(2)).
							Role(ui.RoleTabList).Label(i18n.T("设置")).FocusGroup(ui.Vertical).Children(func() {
							for gi, grp := range navGroups {
								topPad := float32(14)
								if gi == 0 {
									topPad = 2
								}
								ui.Text(grp.heading).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.navGroupInk), style.Padding(topPad, 10, 4, 10), style.SingleLine(true))

								for _, tab := range grp.items {
									on := a.settingsTab == tab.id
									row := ui.Row().Key("settings-tab-"+tab.id).Style(style.Height(36), style.Padding(0, 10, 0, 6), style.Gap(9), style.Radius(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
										Role(ui.RoleTab).Label(tab.label).AccessSelected(on)
									switch {
									case on:
										row.Style(style.Background(pal.navActiveBg))
										if !pal.dark {
											row.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.navIconTileShad}))
										}
									default:
										row.Style(style.Hover(style.Background(pal.navHoverBg)))
									}
									row.Children(func() {
										tile := ui.Box().Style(style.Width(26), style.Height(26)).Style(style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
										icCol := pal.navIcon
										if on {
											tile.Style(style.Background(pal.navIconTileBg)).Style(style.BorderWidth(1), style.BorderColor(pal.navIconTileRim)).
												Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: pal.navIconTileShad}))
											icCol = pal.navActiveIcon
										}
										tile.Children(func() {
											ui.Icon(settingsIcons[tab.icon]).Style(style.FontSize(14.5), style.TextColor(icCol))
										})
										txtCol := pal.navText
										lbl := ui.Text(tab.label).Style(style.FontSize(13.5), style.SingleLine(true))
										if on {
											txtCol = pal.navActiveText
											lbl.Style(style.FontWeight(600))
										} else {
											lbl.Style(style.FontWeight(500))
										}
										lbl.Style(style.TextColor(txtCol))
									})
									row.OnClick(func() {
										a.settingsTab = tab.id
									})
								}
							}
						})
					})

					// Right inset pure white / deep obsidian sheet (warm ivory paper on About).
					sheetBg := pal.sheetBg
					if a.settingsTab == tabAbout {
						sheetBg = pal.aboutPaperBg
					}
					ui.Box().Key("settings-inset").Style(style.Grow(1), style.MinWidth(0), style.Padding(8, 8, 8, 0)).Children(func() {
						ui.Themed(func() *ui.Theme { a.watchModel(); return a.withUIFont(contentTheme, "") }).Key("settings-canvas").Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(12), style.Background(sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorder), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.sheetShadow}), style.Overflow(style.Clip)).Children(func() {
							padH := float32(28)
							if narrow {
								padH = 18
							}
							sheet := ui.Column().Key("settings-sheet").Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0))
							if a.settingsTab == tabAbout {
								sheet.Draw(func(pt *ui.Painter, r ui.Rect) {
									// Silky ambient warm glow spanning seamlessly behind header & body.
									pt.FillRadialGradient(r, ui.RadialGradient{
										Center: ui.Point{X: 0.5, Y: 0.18},
										Radius: max(r.W*0.74, 340),
										Oklab:  true,
										Stops: []ui.GradientStop{
											{Color: pal.aboutAuraRose, At: 0},
											{Color: pal.aboutAuraBlue, At: 0.42},
											{Color: pal.aboutAuraWarm, At: 0.72},
											{Color: style.Transparent, At: 1},
										},
									}, 0)
								})
							}
							sheet.Children(func() {
								// Fixed sheet top header bar: title + tab actions + clean close button.
								ui.Row().Key("settings-header").Style(style.Height(54), style.Padding(0, 14, 0, padH), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
									ui.Text(settingsTabTitle(a.settingsTab)).Style(style.FontSize(16.5), style.FontWeight(600), style.TextColor(pal.text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))

									switch a.settingsTab {
									case tabSpaces:
										settingsBtn(pal, "settings-open-folder", i18n.T("打开文件夹…"), sbtnSecondary, false).
											Tooltip(i18n.T("就地使用本地或共享文件夹作为空间，不拷贝文件")).OnClick(func() {
											a.settingsOpen = false
											a.openFolderAsSpace()
										})
										settingsBtn(pal, "settings-new-space", i18n.T("新建空间…"), sbtnPrimary, false).OnClick(func() {
											a.settingsOpen = false
											a.newSpaceForm()
										})
									case tabShortcuts:
										settingsBtn(pal, "keys-typora-headings", i18n.T("Typora 标题键"), sbtnSecondary, a.prefs == nil).
											Tooltip(i18n.T("将标题 1–6 设为 ⌘1–⌘6（切换空间仍可用 ⌃1–⌃9）")).OnClick(func() {
											a.applyTyporaHeadings()
										})
										ui.DynamicOn(func() bool { a.watchModel(); return a.prefs == nil || len(a.prefs.Keys) == 0 }, func(dis bool) {
											settingsBtn(pal, "keys-reset-all", i18n.T("全部恢复默认"), sbtnSecondary, dis).OnClick(func() {
												a.resetKeys("")
												a.recording = ""
											})
										})
									case tabAI:
										ui.DynamicOn(func() string {
											a.watchModel()
											if err := a.qaReady(); err != nil {
												return err.Error()
											}
											return ""
										}, func(message string) {
											if message == "" {
												settingsStatusPill(pal, "ai-status", statusOK, i18n.T("可以提问了。"))
											} else {
												settingsStatusPill(pal, "ai-status", statusErr, message)
											}
										})
									}

									closeBtn := ui.ButtonBase().Key("settings-close").Style(style.Width(28), style.Height(28)).Style(style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(i18n.T("关闭")).Tooltip(i18n.T("关闭") + " (Esc)")
									closeBtn.Style(style.Hover(style.Background(pal.closeHoverBg)))
									closeBtn.Children(func() {
										closeBtn.Style(style.TextColor(pal.muted), style.Hover(style.TextColor(pal.text)))
										ui.Icon(iconX).Style(style.FontSize(15))
									})
									closeBtn.OnClick(func() {
										a.settingsOpen = false
									})
								})

								headerLine := pal.headerLine
								if a.settingsTab == tabAbout {
									headerLine = pal.aboutRule
								}
								ui.Box().Style(style.Height(1), style.Background(headerLine), style.NoShrink(true))

								// Scrollable body with subtle bottom scroll fade.
								ui.Box().Key("settings-stage").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
									scrollPadTop := float32(6)
									scrollPadBot := float32(26)
									if a.settingsTab == tabAbout {
										scrollPadTop, scrollPadBot = 4, 20
									}
									ui.ScrollView().Key("settings-page-"+a.settingsTab).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(scrollPadTop, padH, scrollPadBot, padH), style.Gap(0)).Children(func() {
										switch a.settingsTab {
										case tabAppearance:
											type appearance struct {
												options uint64
												custom  *prefs.StyleConfig
												dark    bool
											}
											modelView(a, func() appearance { return appearance{a.optionsRevision, a.styleCfg.active, a.paperDark} }, func() { a.settingsAppearance(pal) })
										case tabSpaces:
											modelView(a, a.settingsSpacesKey, func() { a.settingsSpaces(pal) })
										case tabShortcuts:
											a.settingsShortcuts(pal)
										case tabAI:
											a.settingsAI(pal)
										case tabAbout:
											a.settingsAbout(pal, narrow)
										default:
											a.settingsGeneral(pal)
										}
									})

									ui.Box().Key("settings-edge-bot").Style(style.Position(style.Absolute), style.Bottom(0), style.Left(0), style.Right(0), style.Height(22)).PassThrough(true).
										Material(uiglass.ScrollEdge{Bottom: true, Background: sheetBg})
								})
							})
						})
					})
				})
			})
		})
	})

}

// settingsLead renders a calm introductory subtitle directly under the sheet header.
func settingsLead(pal settingsLook, note string) {
	if note == "" {
		return
	}
	ui.Text(note).Style(style.FontSize(12.5), style.LineHeight(1.5), style.TextColor(pal.muted), style.Padding(10, 0, 10, 0))
	settingsDivider(pal)
}

// settingsSection renders a quiet subsection label with generous top breathing room.
func settingsSection(pal settingsLook, title, note string) {
	ui.Column().Style(style.Gap(3), style.Padding(22, 0, 8, 0)).Children(func() {
		ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(pal.sectionInk))
		if note != "" {
			ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		}
	})
	settingsDivider(pal)
}

// settingsHeading is kept for callers outside the main settings sheet.
func settingsHeading(title, note string) {
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Text(title).Style(style.FontSize(18), style.FontWeight(600))
		if note != "" {
			ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
	})
}

func settingsDivider(pal settingsLook) {
	ui.Box().Style(style.Height(1), style.Background(pal.rowLine))
}

// settingsGroup is a rounded group of rows, shared with plugin settings dialogs.
func settingsGroup(key string, rows func()) {
	ui.Column().Key(key).Style(style.Radius(10), style.Background(style.Palette.Text.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(style.Palette.Text.Alpha(0.06))).Children(rows)
}

// settingsBtn renders a sculpted tactile button (elevated warm-white/satin secondary,
// luminous satin-blue primary, soft rose danger, or quiet ghost).
func settingsBtn(pal settingsLook, key, label string, variant int, disabled bool) ui.Element {
	const r float32 = 8.5
	padX := float32(12.5)
	if variant == sbtnPrimary {
		padX = 14
	}
	b := ui.ButtonBase().Key(key).Style(style.Height(30), style.Padding(0, padX, 0, padX), style.Radius(r), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Focusable().Role(ui.RoleButton).Label(label).Disabled(disabled)
	if !disabled {

		b.Style(style.Cursor(style.CursorPointer))
	}

	fg := pal.btnText
	raised := func(shadow style.BoxShadow) {
		if !disabled {
			b.Style(style.Shadow(shadow), style.Pressed(style.Shadow(style.BoxShadow{})))
		}
	}
	switch variant {
	case sbtnPrimary:
		fg = pal.primaryText
		raised(style.BoxShadow{Y: 2, Blur: 6, Spread: -1, Color: pal.primaryShadow})
		b.Draw(func(pt *ui.Painter, rect ui.Rect) {
			if pt.Pressed() && !disabled {
				pt.Fill(rect, pal.primaryHoverBot, r)
			} else {
				top, bot := pal.primaryTop, pal.primaryBot
				if pt.Hovered() && !disabled {
					top, bot = pal.primaryHoverTop, pal.primaryHoverBot
				}
				pt.FillGradient(rect, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: top}, {At: 1, Color: bot}}}, r)
			}
			pt.Border(rect, pal.primaryRim, 1, r)
		})
	case sbtnGhost:
		fg = pal.muted
		if !disabled {
			b.Style(style.Hover(style.Background(pal.segHoverBg)))
		}
	case sbtnDanger:
		if disabled {
			fg = pal.muted
			b.Style(style.Background(pal.btnTop), style.BorderWidth(1), style.BorderColor(pal.btnBorder))
		} else {
			fg = pal.dangerInk
			b.Style(style.Background(pal.dangerBg), style.BorderWidth(1), style.BorderColor(pal.dangerBorder), style.Hover(style.Background(pal.dangerHoverBg), style.BorderColor(pal.dangerHoverBorder)))
			raised(style.BoxShadow{Y: 1, Blur: 2, Color: pal.btnShadow})
		}
	default:
		raised(style.BoxShadow{Y: 1, Blur: 2.5, Color: pal.btnShadow})
		paintSecondaryButton(b, pal, r, disabled)
	}
	if disabled {

		b.Style(ui.LiveOpacity(0.45))
	}
	if label != "" {
		b.Children(func() {

			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg), style.NoWrap(true))
		})
	}
	return b
}

// settingsMenuBtn renders a sculpted tactile dropdown trigger matching sbtnSecondary.
func (a *App) settingsMenuBtn(pal settingsLook, key, label string, build func(m *editor.PopupMenu)) ui.Element {
	const r float32 = 8.5
	b := a.menuButton(build)
	b.Key(key).Style(style.Height(32), style.Padding(0, 10, 0, 12), style.Radius(r), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(label)
	b.Style(style.Shadow(style.BoxShadow{Y: 1, Blur: 2.5, Color: pal.btnShadow}), style.Pressed(style.Shadow(style.BoxShadow{})))
	paintSecondaryButton(b, pal, r, false)
	b.Children(func() {
		ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {

			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.btnText), style.NoWrap(true))

			ui.Icon(iconChevronDown).Style(style.FontSize(13), style.TextColor(pal.muted))
		})
	})
	return b
}

// settingsInputStyle gives Settings text inputs a crisp white/recessed surface
// and unified 32px height so they separate cleanly from adjacent buttons.
func settingsInputStyle(input *ui.TextInputElement, pal settingsLook) *ui.TextInputElement {
	input.Style(style.Height(32), style.Radius(8.5), style.Padding(0, 10), style.FontSize(13), style.Background(pal.inputBg),
		style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: pal.inputShadow}), style.Focused(style.Shadow(style.BoxShadow{})))
	return input
}

// settingsSwitch renders a refined tactile capsule toggle using SwitchBase.
func settingsSwitch(pal settingsLook, key, label string, on *ui.Signal[bool]) ui.Element {
	sw := ui.SwitchBase(on).Key(key).Style(style.Width(40), style.Height(22)).Style(style.Radius(11), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(label)
	animated := ui.AnimateTo(func() float32 { return b2f(on.Get()) }, ui.Animation{Duration: 150 * time.Millisecond})
	ui.Effect(func() { animated.Get(); sw.Repaint() })
	sw.Draw(func(pt *ui.Painter, r ui.Rect) {
		pos := animated.Peek()
		rad := r.H / 2
		track := pal.switchOffBg.Mix(pal.switchAccent, pos)
		pt.Fill(r, track, rad)
		if pos > 0.01 {
			pt.FillGradient(r, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: white.Alpha(0.15 * pos), At: 0},
					{Color: style.Transparent, At: 0.6},
				},
			}, rad)
		}
		pt.Border(r, pal.switchOffRim.Mix(black.Alpha(0.10), pos), 1, rad)
		const in float32 = 2
		d := r.H - 2*in
		knob := ui.Rect{X: r.X + in + pos*(r.W-r.H), Y: r.Y + in, W: d, H: d}
		pt.Shadow(knob, d/2, 0, 1.5, 3.5, 0, pal.switchKnobShad)
		pt.Fill(knob, white, d/2)
	})
	return sw
}

// settingsSegmented renders a recessed warm track with a floating tactile active pill.
func settingsSegmented(pal settingsLook, key, label string, selected *int, labels ...string) ui.Element {
	value := ui.NewSignal(*selected)
	parts := ui.SegmentedBase(value)
	track := parts.Group.Key(key).Label(label).Style(style.Height(32), style.Padding(3), style.Gap(2), style.Radius(9.5), style.Background(pal.segTrackBg), style.BorderWidth(1), style.BorderColor(pal.segTrackRim), style.Align(style.Stretch), style.NoShrink(true))
	track.OnChange(func() { *selected = value.Peek() })
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment()
			seg.Style(style.Padding(0, 11), style.Radius(6.5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(pal.segHoverBg)), style.Checked(style.Background(pal.segThumbBg), style.BorderWidth(1), style.BorderColor(pal.segThumbRim), style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: pal.segThumbShadow})))
			hover := ui.NewSignal(false)
			seg.OnHover(hover.Set).Children(func() {
				ui.Text(label).Style(style.FontSize(12.5), style.SingleLine(true), style.TextColor(func() style.Color {
					if value.Get() == i || hover.Get() {
						return pal.text
					}
					return pal.muted
				}), style.FontWeight(func() style.Weight {
					if value.Get() == i {
						return 600
					}
					return 500
				}))
			})
		}
	})
	return track
}

func paintSecondaryButton(b ui.Element, pal settingsLook, r float32, disabled bool) {
	b.Draw(func(pt *ui.Painter, rect ui.Rect) {
		border := pal.btnBorder
		if pt.Hovered() && !disabled {
			border = pal.btnHoverBorder
		}
		switch {
		case pt.Pressed() && !disabled:
			pt.Fill(rect, pal.btnPressed, r)
		case pt.Hovered() && !disabled:
			pt.Fill(rect, pal.btnHover, r)
		default:
			pt.FillGradient(rect, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: pal.btnTop}, {At: 1, Color: pal.btnBot}}}, r)
		}
		pt.Border(rect, border, 1, r)
	})
}

// settingsCallout renders a quiet warm editorial notice strip.
func settingsCallout(pal settingsLook, key string, icon *ui.SVG, text string) {
	ui.Row().Key(key).Style(style.Margin(12, 0, 4, 0), style.Padding(10, 12), style.Gap(9), style.Radius(9.5), style.Align(style.Center), style.Background(pal.infoBg), style.BorderWidth(1), style.BorderColor(pal.infoRim)).Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), style.TextColor(pal.infoIcon), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.infoInk), style.Grow(1), style.MinWidth(0))
	})
}

// settingsStatusPill renders a compact semantic status capsule with a colored dot.
func settingsStatusPill(pal settingsLook, key string, kind int, text string) {
	dot, bg, ink := pal.okDot, pal.okBg, pal.okInk
	switch kind {
	case statusWarn:
		dot, bg, ink = pal.warnDot, pal.warnBg, pal.warnInk
	case statusErr:
		dot, bg, ink = pal.errDot, pal.errBg, pal.errInk
	}
	ui.Row().Key(key).Style(style.Padding(4, 10), style.Gap(6), style.Radius(99), style.Align(style.Center), style.Background(bg), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.Background(dot), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(ink), style.SingleLine(true))
	})
}

// settingsKbd renders a compact sculptural keyboard keycap badge.
func settingsKbd(pal settingsLook, text string) {
	const r float32 = 7
	ui.Box().Style(style.Height(25), style.MinWidth(32), style.Padding(0, 8.5), style.Radius(r), style.Align(style.Center), style.Justify(style.Center), style.Shadow(style.BoxShadow{X: 0, Y: 1.5, Blur: 0, Spread: 0, Color: pal.kbdShadow}), style.NoShrink(true)).
		Draw(func(pt *ui.Painter, rect ui.Rect) {
			pt.FillGradient(rect, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: pal.kbdTop, At: 0},
					{Color: pal.kbdBot, At: 1},
				},
			}, r)
			pt.Border(rect, pal.kbdBorder, 1, r)
		}).Children(func() {
		ui.Text(text).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.kbdInk), style.NoWrap(true))
	})
}

// settingsToggleRow is an open hairline switch row directly on the white/dark sheet.
func settingsToggleRow(pal settingsLook, key, label, note string, on *bool, changed func()) {
	state := ui.NewSignal(*on)
	apply := func() {
		*on = state.Peek()
		if changed != nil {
			changed()
		}
	}
	ui.Row().Key(key).Style(style.Padding(14, 0), style.Gap(16), style.Align(style.Center)).Children(func() {
		col := ui.Column().Key("label").Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5), style.Cursor(style.CursorPointer))
		col.Children(func() {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			if note != "" {
				ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
			}
		})
		col.OnClick(func() {
			state.Set(!state.Peek())
			apply()
		})
		settingsSwitch(pal, "switch", label, state).OnChange(apply)
	})
}

// folderRow is a labeled folder row with a subtle button that opens it.
func folderRow(pal settingsLook, key, label, dir string) {
	ui.Row().Key(key).Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(2.5)).Children(func() {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(shortPath(dir)).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true)).Tooltip(dir)
		})
		settingsBtn(pal, "open", i18n.RevealInFileManager(), sbtnSecondary, false).OnClick(func() {
			os.MkdirAll(dir, 0o755)
			revealDir(dir)
		})
	})
}

func (a *App) defaultSpacesRow(pal settingsLook) {
	dir := a.defaultSpacesDir()
	custom := a.prefs != nil && strings.TrimSpace(a.prefs.SpacesDir) != ""
	ui.Row().Key("documents").Style(style.Padding(14, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("新空间的默认位置")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(shortPath(dir)).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true)).Tooltip(dir)
		})
		if custom {
			settingsBtn(pal, "reset", i18n.T("恢复默认"), sbtnGhost, false).OnClick(func() {
				a.setDefaultSpacesDir("")
			})
		}
		settingsBtn(pal, "change", i18n.T("更改…"), sbtnSecondary, false).OnClick(func() {
			a.chooseDefaultSpacesDir()
		})
		settingsBtn(pal, "open", i18n.RevealInFileManager(), sbtnSecondary, false).OnClick(func() {
			os.MkdirAll(dir, 0o755)
			revealDir(dir)
		})
	})
}

func (a *App) setDefaultSpacesDir(dir string) {
	if a.prefs == nil {
		return
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		if a.prefs.SpacesDir == "" {
			return
		}
		a.prefs.SpacesDir = ""
		a.savePrefs()
		return
	}
	clean, err := filepath.Abs(dir)
	if err != nil {
		a.notify("无法使用该文件夹。%v", err)
		return
	}
	if fi, err := os.Stat(clean); err != nil || !fi.IsDir() {
		a.notify("所选路径不是有效文件夹。")
		return
	}
	if defClean, err := filepath.Abs(a.cfg.DocumentsDir); err == nil && clean == defClean {
		if a.prefs.SpacesDir != "" {
			a.prefs.SpacesDir = ""
			a.savePrefs()
		}
		return
	}
	a.prefs.SpacesDir = clean
	a.savePrefs()
}

func (a *App) chooseDefaultSpacesDir() {
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    win,
			Title:     i18n.T("选择新空间的默认位置"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		chosen := paths[0]
		win.Update(func() { a.setDefaultSpacesDir(chosen) })
	}()
}

func (a *App) settingsGeneral(pal settingsLook) {
	settingsLead(pal, i18n.T("ArcMD 把文档保存在你的文件夹里，设置与空间列表保存在配置文件夹。"))
	modelView(a, a.defaultSpacesDir, func() { a.defaultSpacesRow(pal) })
	settingsDivider(pal)
	folderRow(pal, "config", i18n.T("配置文件夹（spaces.json、插件）"), a.cfg.ConfigDir)
	settingsCallout(pal, "space-theme-hint", iconPalette, i18n.T("颜色、外观与图标按空间设置：在侧边栏的空间名称上右键，选择要修改的属性。"))

	settingsSection(pal, i18n.T("写作"), "")
	defaultTitle := !a.prefs.NoDefaultTitle
	settingsToggleRow(pal, "default-title", i18n.T("新建文档默认使用一级标题"), i18n.T("关闭后新建文档从空正文开始，可直接输入 ## 使用二级或其他级别标题。"), &defaultTitle, func() {
		a.prefs.NoDefaultTitle = !defaultTitle
		a.savePrefs()
	})
	settingsDivider(pal)
	autosave := !a.prefs.NoAutosave
	settingsToggleRow(pal, "autosave", i18n.T("自动保存"), fmt.Sprintf(i18n.T("编辑后自动写入文件；关闭后需按 %s 手动保存。"), a.keyLabel("save")), &autosave, a.toggleAutosave)
	settingsDivider(pal)
	a.lineEndingRow(pal)
	settingsDivider(pal)
	settingsToggleRow(pal, "typewriter", i18n.T("打字机滚动"), i18n.T("正在写的一行始终停在页面中间。"), &a.prefs.Typewriter, a.savePrefs)
	settingsDivider(pal)
	settingsToggleRow(pal, "draw-annotations", i18n.T("打开文档时画出手绘标注"), i18n.T("页面上的标注依次画出来；减弱动态效果时直接显示。"), &a.prefs.DrawAnnotations, a.savePrefs)
	settingsDivider(pal)
	petOn := !a.prefs.PetHidden
	settingsToggleRow(pal, "beaver-pet", i18n.T("显示小海狸伙伴"), i18n.T("在窗口角落陪伴写作，随打字、AI 问答与点击做出互动；可自由拖动位置。"), &petOn, a.togglePet)
	settingsDivider(pal)
	dim := !a.prefs.NoDim
	settingsToggleRow(pal, "dim", i18n.T("专注模式淡化其他段落"), i18n.T("专注模式（")+a.keyLabel("focus")+i18n.T("）下只突出光标所在的段落。"), &dim, a.toggleDim)
	settingsDivider(pal)
	pair := !a.prefs.NoAutoPair
	settingsToggleRow(pal, "auto-pair", i18n.T("括号与引号自动配对"), i18n.T("支持中文符号、包裹选区和成对删除。"), &pair, func() {
		a.prefs.NoAutoPair = !pair
		a.savePrefs()
	})
	settingsDivider(pal)
	settingsToggleRow(pal, "auto-space", i18n.T("中英文之间自动加空格"), i18n.T("输入时在汉字与英文字母、数字之间加一个空格；代码与公式不受影响。"), &a.prefs.AutoSpace, a.savePrefs)
	settingsDivider(pal)
	settingsToggleRow(pal, "copy-plain-text", i18n.T("默认复制去除 Markdown 格式"), i18n.T("常规复制到其他应用时去除列表符号、标题与样式标记；在 ArcMD 内粘贴仍保留格式。"), &a.prefs.CopyPlainText, a.savePrefs)
	settingsDivider(pal)
	settingsToggleRow(pal, "decode-pasted-urls", i18n.T("粘贴时解码链接文字"), i18n.T("粘贴单个网址时显示可读的中文等字符，保留原始链接地址。"), &a.prefs.DecodePastedURLs, a.savePrefs)
	settingsDivider(pal)
	codeWrap := !a.prefs.CodeNoWrap
	settingsToggleRow(pal, "code-wrap", i18n.T("代码块自动换行"), i18n.T("关闭后长代码行横向滚动，也可在单个代码块右上角单独切换。"), &codeWrap, func() {
		a.prefs.CodeNoWrap = !codeWrap
		a.savePrefs()
	})
	settingsDivider(pal)
	codeAutoFormat := !a.prefs.NoCodeAutoFormat
	settingsToggleRow(pal, "code-auto-format", i18n.T("粘贴代码时自动格式化"), i18n.T("根据代码块语言自动整理缩进与排版；按住 Shift 粘贴保持原文。"), &codeAutoFormat, func() {
		a.prefs.NoCodeAutoFormat = !codeAutoFormat
		a.savePrefs()
	})
	settingsDivider(pal)
	a.compactHeightRow(pal, "code-max-h", i18n.T("代码块最大高度"), i18n.T("超出高度时折叠并支持块内滚动，可随时展开完整代码。"),
		[]float32{0, 300, 480, 640}, &a.prefs.CodeMaxHeight, &a.codeMaxHBuf, &a.codeMaxHSynced)
	settingsDivider(pal)
	a.compactHeightRow(pal, "image-max-h", i18n.T("图片最大高度"), i18n.T("超出高度时折叠并支持块内滚动，可随时展开完整图片。"),
		[]float32{0, 320, 480, 640}, &a.prefs.ImageMaxHeight, &a.imageMaxHBuf, &a.imageMaxHSynced)

	a.settingsWindow(pal)
	a.settingsUpdates(pal)
}

func (a *App) settingsWindow(pal settingsLook) {
	title := i18n.T("窗口")
	if runtime.GOOS != "darwin" {
		title = i18n.T("窗口与托盘")
	}
	settingsSection(pal, title, "")
	autoPeek := a.sidebarAutoPeekEnabled()
	hint := i18n.T("指针移至窗口左边缘时浮出侧边栏。关闭后可通过工具栏按钮手动展开。")
	if key := a.keyLabel("sidebar"); key != "" {
		hint = fmt.Sprintf(i18n.T("指针移至窗口左边缘时浮出侧边栏；关闭后仅通过 %s 或工具栏按钮手动展开。"), key)
	}
	settingsToggleRow(
		pal,
		"sidebar-auto-peek",
		i18n.T("侧边栏收起时自动弹出"),
		hint,
		&autoPeek,
		func() { a.setSidebarAutoPeek(autoPeek) },
	)
	if runtime.GOOS == "darwin" {
		return
	}
	settingsDivider(pal)
	showTray := !a.prefs.HideTrayIcon
	settingsToggleRow(pal, "show-tray-icon", i18n.T("显示系统托盘图标"), i18n.T("在系统托盘常驻图标，方便快速唤出主窗口并保持本地服务在线。"), &showTray, func() {
		a.prefs.HideTrayIcon = !showTray
		a.savePrefs()
		a.syncTray()
	})
	ui.DynamicOn(func() bool { a.watchModel(); return !a.prefs.HideTrayIcon }, func(visible bool) {
		if !visible {
			return
		}
		settingsDivider(pal)
		closeToTray := a.prefs.EffectiveCloseBehavior() == prefs.CloseBehaviorTray
		settingsToggleRow(pal, "close-to-tray", i18n.T("关闭主窗口时最小化到托盘"), i18n.T("点击关闭按钮时隐藏窗口到托盘，需从托盘菜单或快捷键退出应用；关闭后将直接退出。"), &closeToTray, func() {
			if closeToTray {
				a.prefs.CloseBehavior = prefs.CloseBehaviorTray
			} else {
				a.prefs.CloseBehavior = prefs.CloseBehaviorQuit
			}
			a.savePrefs()
		})
	})
}

func (a *App) lineEndingRow(pal settingsLook) {
	at := 0
	for i, v := range prefs.LineEndings {
		if v == a.prefs.LineEnding {
			at = i
			break
		}
	}
	ui.Row().Key("line-ending").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("换行符")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(i18n.T("保存 Markdown 时统一全文换行符；自动模式沿用原文件风格，新建文档默认 LF。")).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		})
		settingsSegmented(pal, "choice", i18n.T("换行符"), &at, i18n.T("自动"), "LF", "CRLF").OnChange(func() {
			a.prefs.LineEnding = prefs.LineEndings[at]
			a.savePrefs()
		})
	})
}

func formatHeightSetting(h float32) string {
	if !(h > 0) {
		return ""
	}
	return strconv.Itoa(int(math.Round(float64(h))))
}

func (a *App) compactHeightRow(pal settingsLook, key, label, note string, presets []float32, current *float32, buf *string, synced *float32) {
	formatted := formatHeightSetting(*current)
	if *synced != *current || (*synced == 0 && *current > 0 && *buf == "") {
		*buf = formatted
		*synced = *current
	}

	segLabels := make([]string, 0, len(presets)+1)
	for _, p := range presets {
		if p == 0 {
			segLabels = append(segLabels, i18n.T("完整"))
		} else {
			segLabels = append(segLabels, strconv.Itoa(int(p)))
		}
	}
	segLabels = append(segLabels, i18n.T("自定义"))

	ui.Column().Key(key).Style(style.Padding(14, 0), style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
				ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
				ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				commit := func() {
					raw := strings.TrimSpace(*buf)
					var next float32
					if raw != "" {
						v, err := strconv.Atoi(raw)
						if err != nil {
							*buf = formatHeightSetting(*current)
							return
						}
						if v <= 0 {
							next = 0
						} else {
							if v < 120 {
								v = 120
							}
							if v > 2000 {
								v = 2000
							}
							next = float32(v)
						}
					}
					*buf = formatHeightSetting(next)
					*synced = next
					if next != *current {
						*current = next
						a.savePrefs()
					}
				}
				value := ui.NewSignal(*buf)
				ui.Watch(func() float32 { a.watchModel(); return *current }, func(v, _ float32) {
					f := formatHeightSetting(v)
					*buf = f
					*synced = v
					value.Set(f)
				})
				input := uimenu.BoundTextInput(value)
				finish := func() { *buf = value.Peek(); commit(); value.Set(*buf) }
				input.OnSubmit(finish).OnFocus(func(focused bool) {
					if !focused {
						finish()
					}
				})
				input.Placeholder("0").Label(label + " (px)").Style(style.Width(68))
				settingsInputStyle(input, pal)
				ui.Text("px").Style(style.FontSize(12), style.TextColor(pal.muted))
			})
		})
		ui.DynamicOn(func() float32 { a.watchModel(); return *current }, func(cur float32) {
			curAt := len(presets)
			for i, p := range presets {
				if cur == p {
					curAt = i
					break
				}
			}
			settingsSegmented(pal, "choice", label, &curAt, segLabels...).Style(style.AlignSelf(style.Start)).OnChange(func() {
				var next float32
				if curAt < len(presets) {
					next = presets[curAt]
				} else if cur > 0 {
					next = cur
				} else {
					next = 400
				}
				*current = next
				*buf = formatHeightSetting(next)
				*synced = next
				a.savePrefs()
			})
		})
	})
}

// settingsAppearance leads with a framed live paper preview and Vektora-style
// miniature paper preset cards, followed by clean hairline typography controls.
func (a *App) settingsAppearance(pal settingsLook) {
	// Studio preview well wrapping the live miniature document sheet.
	family := a.prefs.BodyFamily()
	if family == "" {
		family = "system-ui"
	}
	sampleTheme := a.documentTheme(a.paperDark)
	samplePage := a.pageStyle(a.paperDark)
	sampleHeading := sampleTheme.Text
	if samplePage.HeadingText.A != 0 {
		sampleHeading = samplePage.HeadingText
	}
	size := a.prefs.ReadingSize()
	line := a.prefs.ReadingLine()

	ui.Box().Key("appearance-preview-well").Style(style.Margin(12, 0, 8, 0), style.Padding(10), style.Radius(12), style.Background(pal.wellBg), style.BorderWidth(1), style.BorderColor(pal.wellRim)).Children(func() {
		ui.Column().Key("appearance-sample").Style(style.Padding(14, 16), style.Gap(5), style.Radius(8.5), style.Background(sampleTheme.Background), style.BorderWidth(1), style.BorderColor(sampleTheme.Border), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: -2, Color: pal.sheetShadow})).Children(func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				ui.Text(i18n.T("预览")).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(sampleTheme.TextMuted), style.Grow(1))
				ui.Box().Style(style.Padding(2, 7), style.Radius(5), style.Background(sampleTheme.Text.Alpha(0.06))).Children(func() {
					ui.Textf("%.2g px · %.2g", size, line).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(sampleTheme.TextMuted), style.NoWrap(true))
				})
			})
			ui.Text(i18n.T("留一点空白")).Style(style.Font(family), style.FontSize(size*1.25), style.FontWeight(style.Weight(samplePage.HeadingFontWeight())), style.TextColor(sampleHeading))
			ui.Text(i18n.T("写作可以很简单。打开一页，记下此刻的想法，让文字慢慢成为自己的形状。Quiet words, written slowly.")).
				Style(style.Font(family), style.FontSize(size), style.LineHeight(line), style.TextColor(sampleTheme.Text))
			ui.Text(`const idea = "写下你的想法";`).Style(style.Font(a.prefs.CodeFamily()), style.FontSize(12.5), style.TextColor(sampleTheme.Text),
				style.Padding(7, 9), style.Radius(6), style.Background(samplePage.CodeFill), style.SingleLine(true)).Label(i18n.T("代码字体预览"))
		})
	})

	// Visual miniature paper-preset cards (Vektora-inspired visual selector).
	curPreset := a.paperPreset()
	ui.Column().Key("paper-preset").Style(style.Padding(10, 0, 14, 0), style.Gap(9)).Children(func() {
		ui.Text(i18n.T("纸面配色")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text), style.NoWrap(true))
		ui.Row().Key("paper-preset-swatches").Style(style.Gap(8), style.Align(style.Stretch)).Role(ui.RoleRadioGroup).Label(i18n.T("纸面配色")).Children(func() {
			for _, opt := range paperPresetChoices {
				presetID := opt.id
				label := i18n.T(opt.label)
				on := curPreset == presetID
				paperCol, inkCol, borderCol := paperPresetSwatchColors(presetID, a.paperDark)
				card := ui.Column().Key("paper-swatch:"+presetID).Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Padding(5, 5, 7, 5), style.Gap(6), style.Radius(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
					Role(ui.RoleRadio).Label(label).Checked(on)
				if on {
					card.Style(style.Background(pal.accentSoftBg)).Style(style.BorderWidth(1.5), style.BorderColor(pal.accent)).Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: -2, Color: pal.accent.Alpha(0.20)}))
				} else {
					card.Style(style.Background(pal.wellBg)).Style(style.BorderWidth(1), style.BorderColor(pal.wellRim))
					card.Style(style.Hover(style.Background(pal.btnHover), style.BorderWidth(1), style.BorderColor(pal.btnBorder)))
				}
				card.Children(func() {
					// Miniature page card showing paper tone and abstract typographic lines.
					ui.Column().Key("swatch").Style(style.Width(style.Fill), style.Height(38), style.Padding(8, 9), style.Gap(5), style.Radius(6), style.Background(paperCol), style.BorderWidth(1), style.BorderColor(borderCol)).Children(func() {
						ui.Box().Style(style.Width(24), style.Height(3.5), style.Radius(2), style.Background(inkCol.Alpha(0.75)))
						ui.Box().Style(style.Width(style.Fill), style.Height(2.5), style.Radius(1.5), style.Background(inkCol.Alpha(0.30)))
						ui.Box().Style(style.Width(32), style.Height(2.5), style.Radius(1.5), style.Background(inkCol.Alpha(0.22)))
					})
					txt := ui.Text(label).Style(style.FontSize(12), style.TextColor(pal.text), style.SingleLine(true))
					if on {
						txt.Style(style.FontWeight(600)).Style(style.TextColor(pal.accent))
					} else {
						txt.Style(style.FontWeight(500)).Style(style.TextColor(pal.muted))
					}
				})
				card.OnClick(func() {
					a.setPaperPreset(presetID)
				})
			}
		})
		if a.hasCustomPaper() {
			useCustom := !a.prefs.PreferPresetPaper
			settingsToggleRow(pal, "custom-paper", i18n.T("使用 style.json 中的纸面底色"), "", &useCustom, func() {
				a.prefs.PreferPresetPaper = !useCustom
				a.styleCfg.mergedValid = false
				a.savePrefs()
			})
		}
	})

	settingsDivider(pal)

	// Open hairline rows for typography & interface settings.
	language := func() {
		at := map[string]int{"": 0, "zh-Hans": 1, "zh-Hant": 2, "en": 3}[a.prefs.Language]
		ui.Row().Key("language").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
				ui.Text(i18n.T("界面语言")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
				ui.Text(i18n.T("菜单栏在重新启动后切换。")).Style(style.FontSize(12), style.TextColor(pal.muted))
			})
			settingsSegmented(pal, "choice", i18n.T("界面语言"), &at, i18n.T("跟随系统"), "简体中文", "繁體中文", "English").OnChange(func() {
				a.prefs.Language = []string{"", "zh-Hans", "zh-Hant", "en"}[at]
				a.savePrefs()
				a.applyLanguage()
			})
		})
	}
	language()
	settingsDivider(pal)

	choice := func(key, label string, values []string, names []string, current *string, set func(string)) {
		at := 0
		for i, v := range values {
			if v == *current {
				at = i
			}
		}
		ui.Row().Key(key).Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text), style.Grow(1))
			settingsSegmented(pal, "choice", label, &at, names...).OnChange(func() {
				if set != nil {
					set(values[at])
				} else {
					*current = values[at]
					a.savePrefs()
				}
			})
		})
	}
	a.settingsFontPicker(pal, fontSlotUI)
	settingsDivider(pal)
	a.settingsFontPicker(pal, fontSlotBody)
	settingsDivider(pal)
	a.settingsFontPicker(pal, fontSlotBodyLatin)
	settingsDivider(pal)
	a.settingsFontPicker(pal, fontSlotCode)
	settingsDivider(pal)
	a.settingsImportedFonts(pal)
	settingsDivider(pal)
	choice("page", i18n.T("页面宽度"), prefs.Pages, []string{i18n.T("窄"), i18n.T("标准"), i18n.T("宽"), i18n.T("全宽")}, &a.prefs.Page, a.setPageWidth)
	settingsDivider(pal)
	choice("sidebar-density", i18n.T("侧边栏行高"), prefs.SidebarDensities, []string{i18n.T("紧凑"), i18n.T("标准"), i18n.T("舒适")}, &a.prefs.SidebarDensity, nil)
	settingsDivider(pal)
	choice("outline-density", i18n.T("目录行高"), prefs.OutlineDensities, []string{i18n.T("紧凑"), i18n.T("标准"), i18n.T("舒适")}, &a.prefs.OutlineDensity, nil)
	settingsDivider(pal)
	choice("outline-position", i18n.T("目录位置"), prefs.OutlinePositions, []string{i18n.T("左侧"), i18n.T("右侧")}, &a.prefs.OutlinePosition, nil)
	settingsDivider(pal)
	settingsToggleRow(pal, "minimap", i18n.T("文档小地图"),
		i18n.T("在编辑器右侧显示整篇文档的缩略图与当前阅读位置；点击或拖动可快速跳转。"),
		&a.prefs.Minimap, a.savePrefs)
	settingsDivider(pal)
	showBacklinks := !a.prefs.HideBacklinks
	settingsToggleRow(pal, "backlinks", i18n.T("底部反向链接"),
		i18n.T("在文档底部显示链接到当前文档的反向链接；隐藏后不影响底部标签显示。"),
		&showBacklinks, a.toggleBacklinks)
	settingsDivider(pal)

	stepperRow := func(key, label string, value, stepSize, lo, hi float32, set func(float32)) {
		ui.Row().Key(key).Style(style.Padding(13, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text), style.Grow(1))

			ui.Row().Key("stepper").Style(style.Height(32), style.Padding(3), style.Gap(2), style.Radius(9.5), style.Background(pal.segTrackBg), style.BorderWidth(1), style.BorderColor(pal.segTrackRim), style.Align(style.Center)).Children(func() {
				step := func(k, aria string, icon *ui.SVG, disabled bool, delta float32) {
					btn := ui.ButtonBase().Key(k).Style(style.Width(28), style.Height(26)).Style(style.Radius(6.5), style.Align(style.Center), style.Justify(style.Center)).
						Focusable().Role(ui.RoleButton).Label(aria).Disabled(disabled)
					ic := pal.text.Alpha(0.84)
					if disabled {
						ic = pal.muted.Alpha(0.40)
					} else {
						btn.Style(style.Cursor(style.CursorPointer)).Style(style.Background(pal.segThumbBg)).Style(style.BorderWidth(1), style.BorderColor(pal.segThumbRim))
						btn.Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: pal.segThumbShadow}))
						btn.Style(style.Hover(style.Background(pal.btnHover), style.BorderWidth(1), style.BorderColor(pal.btnHoverBorder), style.TextColor(pal.text)), style.Pressed(style.Shadow(style.BoxShadow{})))
					}
					btn.Children(func() {
						ui.Icon(icon).Style(style.FontSize(13), style.TextColor(ic))
					})
					btn.OnClick(func() {
						set(max(lo, min(hi, value+delta)))
						a.savePrefs()
					})
				}
				step("dec", i18n.T("减小")+label, iconMinus, value <= lo+0.001, -stepSize)
				ui.Textf("%.2g", value).Style(style.Width(48), style.FontSize(13), style.FontWeight(600), style.TextColor(pal.text), style.TextAlign(style.Center), style.NoWrap(true))
				step("inc", i18n.T("增大")+label, iconPlus, value >= hi-0.001, stepSize)
			})
		})
	}

	stepperRow("font-size", i18n.T("正文字号"), a.prefs.ReadingSize(), 1, 12, 28, func(v float32) { a.prefs.FontSize = v })
	settingsDivider(pal)
	stepperRow("line-height", i18n.T("行距"), a.prefs.ReadingLine(), .1, 1.2, 2.2, func(v float32) { a.prefs.LineHeight = v })

	settingsSection(pal, i18n.T("助手"), "")
	stepperRow("assistant-font-size", i18n.T("助手字号"), a.prefs.AssistantReadingSize(), 1, prefs.MinAssistantFontSize, prefs.MaxAssistantFontSize, func(v float32) { a.prefs.AssistantFontSize = v })
	settingsDivider(pal)
	a.settingsAssistantScrollMode(pal)

	settingsSection(pal, i18n.T("工具栏与样式"), "")
	ui.Row().Key("toolbar-row").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("文档快捷工具栏")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			note := i18n.T("在文档右上角放置表格、代码块、链接、公式等常用按钮。")
			if n := len(a.activeToolbarItems()); n > 0 {
				note = fmt.Sprintf(i18n.T("已启用 %d 项"), n)
			}
			ui.Text(note).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		})
		settingsBtn(pal, "customize-toolbar", i18n.T("自定义工具栏…"), sbtnSecondary, false).OnClick(func() {
			a.openCustomToolbar()
		})
	})
	settingsDivider(pal)
	ui.Row().Key("style-config-row").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("自定义样式配置 (style.json)")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.Text(i18n.T("配置浅色与深色纸面配色、标题与粗体字重、表格对齐及高亮颜色，保存后自动生效。")).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			settingsBtn(pal, "reload-style", i18n.T("重新载入样式配置"), sbtnSecondary, false).OnClick(func() {
				a.reloadStyleConfigAction()
			})
			settingsBtn(pal, "open-style", i18n.T("打开样式配置文件"), sbtnSecondary, false).OnClick(func() {
				a.openStyleConfigFile()
			})
		})
	})
	settingsDivider(pal)
	ui.Row().Style(style.Padding(14, 0, 2, 0), style.Align(style.Center)).Children(func() {
		settingsBtn(pal, "appearance-reset", i18n.T("恢复默认外观"), sbtnSecondary, false).OnClick(func() {
			a.prefs.FontSize, a.prefs.LineHeight, a.prefs.Font, a.prefs.Page, a.prefs.SidebarDensity, a.prefs.PaperPreset = 0, 0, "", "", "", ""
			a.prefs.UIFontFamily, a.prefs.FontFamily, a.prefs.LatinFontFamily, a.prefs.CodeFontFamily = "", "", "", ""
			a.prefs.AssistantFontSize = 0
			a.prefs.PreferPresetPaper = a.hasCustomPaper()
			a.prefs.OutlineDensity, a.prefs.OutlinePosition, a.prefs.OutlineWidth = "", "", 0
			a.prefs.SidebarWidth = 0
			a.prefs.Minimap = false
			a.prefs.HideBacklinks = false
			a.styleCfg.mergedValid = false
			a.pageWidthBeforeFull = ""
			a.savePrefs()
			a.jumpDockToSidebar()
		})
	})
}

// settingsAssistantScrollMode changes follow behavior without scrolling the open conversation.
func (a *App) settingsAssistantScrollMode(pal settingsLook) {
	type choice struct {
		mode        prefs.AssistantScrollMode
		label, note string
	}
	modes := []choice{
		{prefs.AssistantScrollSmart, "智能跟随", "发送前已在底部时跟随；正在翻阅时保留位置。"},
		{prefs.AssistantScrollAlways, "发送后总是跟随", "发送时前往最新内容；生成中往上滚可暂停跟随。"},
		{prefs.AssistantScrollManual, "只手动滚动", "新回复不自动滚动；仍可滚动或点「回到最新」。"},
	}
	ui.DynamicOn(func() prefs.AssistantScrollMode {
		a.watchModel()
		return a.prefs.AssistantFollowMode()
	}, func(current prefs.AssistantScrollMode) {
		selected := modes[0]
		for _, c := range modes {
			if c.mode == current {
				selected = c
			}
		}
		ui.Row().Key("assistant-scroll-mode").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
				ui.Text(i18n.T("助手回复跟随")).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
				ui.Text(i18n.T(selected.note)).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(pal.muted))
			})
			a.settingsMenuBtn(pal, "mode", i18n.T(selected.label), func(m *editor.PopupMenu) {
				for _, c := range modes {
					menuChoiceItem(m, i18n.T(c.label), c.mode == current).OnClick(func() {
						a.prefs.AssistantScrollMode = c.mode
						a.savePrefs()
					})
				}
			})
		})
	})
}

// toggleRow is a labeled switch shared with plugin settings dialogs; changed runs when flipped.
func toggleRow(key, label, note string, on *bool, changed func()) {
	state := ui.NewSignal(*on)
	apply := func() {
		*on = state.Peek()
		if changed != nil {
			changed()
		}
	}
	ui.Row().Key(key).Style(style.Padding(10, 12), style.Gap(12), style.Align(style.Center)).Children(func() {
		col := ui.Column().Key("label").Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Cursor(style.CursorPointer))
		col.Children(func() {
			ui.Text(label)
			ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		col.OnClick(func() {
			state.Set(!state.Peek())
			apply()
		})
		ui.Switch(state, "").Key("switch").Label(label).OnChange(apply)
	})
}

func (a *App) settingsSpacesKey() string {
	var b strings.Builder
	active := a.state.ActiveSpace()
	for _, sp := range a.state.Spaces {
		isActive := active != nil && active.ID == sp.ID
		offline := !sp.IsExternal() && ((isActive && a.treeErr != nil) || a.settingsSpaceOffline[sp.ID])
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%v|%v|%v;", sp.ID, sp.Name, sp.Root, sp.Icon, sp.Symbol, isActive, sp.ExternalHistory, offline)
	}
	fmt.Fprintf(&b, "|%v|%d|%v|%v", a.look.systemDark, a.regularSpaceCount(), a.prefs.ExternalRemember, a.prefs.ExternalSiblingFolder)
	return b.String()
}

func (a *App) settingsSpaces(pal settingsLook) {
	settingsLead(pal, i18n.T("从 ArcMD 移除空间只删除记录，不会删除文件夹。"))
	active := a.state.ActiveSpace()
	for i, s := range a.state.Spaces {
		sp := s
		if i > 0 {
			settingsDivider(pal)
		}
		spLook := lookOf(space.ThemeOf(sp), a.look.systemDark)
		isActive := active != nil && active.ID == sp.ID
		isExternal := sp.IsExternal()
		linked := !isExternal && !a.isManagedSpaceRoot(sp.Root)
		offline := !isExternal && ((isActive && a.treeErr != nil) || a.settingsSpaceOffline[sp.ID])
		ui.Row().Key("space-row-"+sp.ID).Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(38), style.Height(38)).Style(style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.BorderWidth(1), style.BorderColor(pal.wellRim)).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					spLook.paint(pt, r, 10, false)
				}).Children(func() {
				spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 17, spLook.text)
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Gap(2.5)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(sp.Name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(pal.text), style.SingleLine(true))
					if isActive {
						ui.Box().Style(style.Padding(2, 7.5), style.Radius(99), style.Background(pal.accentSoftBg), style.BorderWidth(1), style.BorderColor(pal.accentSoftRim), style.NoShrink(true)).Children(func() {
							ui.Text(i18n.T("当前")).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.accent), style.NoWrap(true))
						})
					}
					if linked {
						ui.Box().Style(style.Padding(2, 7), style.Radius(99), style.Background(pal.wellBg), style.BorderWidth(1), style.BorderColor(pal.wellRim), style.NoShrink(true)).Children(func() {
							ui.Text(i18n.T("关联文件夹")).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.muted), style.NoWrap(true))
						})
					}
					if offline {
						ui.Box().Style(style.Padding(2, 7), style.Radius(99), style.Background(pal.errBg), style.BorderWidth(1), style.BorderColor(pal.errDot.Alpha(0.35)), style.NoShrink(true)).Children(func() {
							ui.Text(i18n.T("不可访问")).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.errInk), style.NoWrap(true))
						})
					}
				})
				if isExternal {
					ui.Text(i18n.T("内置空间 · 文件保留在原位置")).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true))
				} else if sp.ExternalHistory {
					tip := sp.Root + " · " + i18n.T("版本历史保存在 ArcMD 数据目录")
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Tooltip(tip).Children(func() {
						ui.Text(shortPath(sp.Root)).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
						ui.Text("· "+i18n.T("历史外置")).Style(style.FontSize(12), style.TextColor(pal.muted), style.NoShrink(true), style.NoWrap(true))
					})
				} else {
					ui.Text(shortPath(sp.Root)).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true)).Tooltip(sp.Root)
				}
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				settingsBtn(pal, "edit", i18n.T("编辑"), sbtnSecondary, false).Label(i18n.T("编辑 ") + sp.Name).OnClick(func() {
					a.settingsOpen = false
					a.editSpace(sp)
				})
				if !isExternal {
					settingsBtn(pal, "relocate", i18n.T("更换…"), sbtnSecondary, false).
						Label(i18n.T("更换文件夹 ") + sp.Name).
						Tooltip(i18n.T("更改此空间对应的本地或共享文件夹")).OnClick(func() {
						a.relocateSpaceFolder(sp)
					})
				}
				settingsBtn(pal, "reveal", i18n.T("显示"), sbtnSecondary, isExternal || offline).Label(i18n.RevealInFileManagerPrefix() + sp.Name).OnClick(func() {
					revealDir(sp.Root)
				})
				if isExternal {
					settingsBtn(pal, "hide-external", i18n.T("清空并隐藏"), sbtnDanger, a.regularSpaceCount() == 0).
						Label(i18n.T("清空并隐藏 ") + sp.Name).
						Tooltip(i18n.T("移除所有外部文件引用并隐藏此空间，文件保留在原位置")).OnClick(func() {
						a.clearAndHideExternal()
					})
				} else {
					settingsBtn(pal, "remove", i18n.T("移除"), sbtnDanger, a.regularSpaceCount() < 2).
						Label(i18n.T("从 ArcMD 移除 ") + sp.Name).Tooltip(i18n.T("只删除记录，文件夹保留")).OnClick(func() { a.removeSpace(sp.ID) })
				}
			})
		})
	}
	settingsSection(pal, i18n.T("外部文件"), "")
	settingsToggleRow(pal, "external-remember", i18n.T("打开外部文件时自动记入外部空间"),
		i18n.T("关闭时默认以临时方式打开外部文件，关闭或退出后不会留在外部空间。"),
		&a.prefs.ExternalRemember, a.savePrefs)
	settingsDivider(pal)
	settingsToggleRow(pal, "external-sibling-folder", i18n.T("打开外部文件时显示同目录文档"),
		i18n.T("在侧栏临时浏览所在文件夹及子目录中受支持的文档；未打开的文件不会加入外部空间或索引。"),
		&a.prefs.ExternalSiblingFolder, a.applyExternalFolderPreference)
}

// settingsUpdates is the general tab's updates: whether ArcMD downloads
// new versions by itself, and the check of "检查更新…".
func (a *App) settingsUpdates(pal settingsLook) {
	settingsSection(pal, i18n.T("更新"), "")
	auto := a.prefs.AutoDownloadUpdate
	settingsToggleRow(pal, "auto-update", i18n.T("自动在后台下载更新"), i18n.T("默认发现新版本时先提示你，点击后再下载；开启后将在后台静默下载，重启生效。"), &auto, func() {
		a.toggleAutoUpdate()
	})
	settingsDivider(pal)
	autoPlugins := a.prefs.AutoUpdatePlugins
	settingsToggleRow(pal, "auto-update-plugins", i18n.T("自动更新官方插件"), i18n.T("开启后将在后台检查官方目录并自动更新无新增权限的已安装插件；若版本新增权限仍会提示确认。"), &autoPlugins, func() {
		a.toggleAutoUpdatePlugins()
	})
	settingsDivider(pal)
	ui.Row().Key("check").Style(style.Padding(14, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2.5)).Children(func() {
			ui.Text(i18n.T("当前版本 ")+Version).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(pal.text))
			ui.DynamicOn(func() string { a.watchModel(); return a.updateSummary() }, func(summary string) {
				ui.Text(summary).Style(style.FontSize(12), style.TextColor(pal.muted))
			})
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			settingsBtn(pal, "whats-new", i18n.T("更新日志"), sbtnSecondary, false).OnClick(func() {
				a.openWhatsNew(Version)
			})
			settingsBtn(pal, "check-now", i18n.T("检查更新…"), sbtnSecondary, false).OnClick(func() {
				a.checkForUpdates()
			})
		})
	})
}

func (a *App) settingsAbout(pal settingsLook, narrow bool) {
	const repoURL = "https://github.com/Ciao1019/ArcMD"

	logo := logoHorizontalBitmap()
	if pal.dark {
		logo = logoHorizontalDarkBitmap()
	}

	topPad := float32(24)
	logoW, logoH := float32(138), float32(50)
	headlineSize := float32(27)
	quoteSize := float32(13.2)
	signSize := float32(12)
	if narrow {
		topPad = 14
		logoW, logoH = 114, 41
		headlineSize = 21
		quoteSize = 12.5
		signSize = 11.5
	}

	ui.Column().Key("about-editorial").Style(style.Width(style.Fill), style.Padding(topPad, 0, 8, 0), style.Align(style.Center)).Children(func() {
		// Hand-drawn mascot + crayon ArcMD wordmark.
		ui.Image(logo).Style(style.Width(logoW), style.Height(logoH))

		// Version & craft pill badge.
		ui.Row().Key("about-version-pill").Style(style.Margin(11, 0, 0, 0), style.Padding(4, 12), style.Gap(7), style.Radius(99), style.Align(style.Center), style.Background(pal.aboutPillBg), style.BorderWidth(1), style.BorderColor(pal.aboutPillRim)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(99), style.Background(pal.aboutDot), style.NoShrink(true))
			ui.Text(i18n.T("版本 ")+Version+" · "+i18n.T("纯 Go 原生 Markdown 工作台")).
				Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.aboutPillInk), style.SingleLine(true))
		})

		// Editorial serif headline & calm subtitle.
		ui.Text(i18n.T("Arc 风格的本地 Markdown 编辑器")).
			Style(style.Margin(18, 0, 0, 0), style.Font(aboutSerifFont), style.FontSize(headlineSize), style.FontWeight(600), style.LineHeight(1.22), style.TextAlign(style.Center), style.TextColor(pal.aboutHeading))

		ui.Text(i18n.T("ArcMD 是一款开源桌面编辑器。直接打开本地 .md 文件，用空间整理笔记，把文档大纲展开成思维导图。")).
			Style(style.Margin(10, 0, 0, 0), style.MaxWidth(422), style.FontSize(12.5), style.LineHeight(1.65), style.TextAlign(style.Center), style.TextColor(pal.aboutSubtext))

		// Quiet editorial epigraph: Tribute & Origin.
		ui.Column().Key("about-tribute").Style(style.Margin(26, 0, 0, 0), style.Width(style.Fill), style.MaxWidth(506), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.aboutRule))
			ui.Column().Style(style.Width(style.Fill), style.Padding(20, 4, 20, 4), style.Gap(11), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					ui.Icon(iconHeartFill).Style(style.FontSize(11), style.TextColor(pal.aboutRose))
					ui.Text(i18n.T("致敬与起源")).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.aboutRose), style.SingleLine(true))
				})
				ui.Text(i18n.T("“The Browser Company 宣布 Arc 步入维护模式的那天，无数人都在惋惜一款充满审美、手感与灵魂的软件走向终局。作为一个长期拥趸，我不舍得那些彻底改变了我工作流的竖向侧栏、多彩 Space、全局收藏与安静克制的呼吸感。既然 Arc 停下了脚步，那我们就用纯 Go 与原生 UI，在文档编辑的世界里把它延续下去。”")).
					Style(style.Width(style.Fill), style.Font(aboutSerifFont), style.FontSize(quoteSize), style.LineHeight(1.85), style.TextAlign(style.Center), style.TextColor(pal.aboutQuote))
				ui.Text(i18n.T("—— 献给每一个依然相信「软件应该有审美与触感」的创作者")).
					Style(style.Margin(2, 0, 0, 0), style.Width(style.Fill), style.Font(aboutSerifFont), style.FontSize(signSize), style.FontWeight(500), style.TextAlign(style.End), style.TextColor(pal.aboutSign))
			})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.aboutRule))
		})

		// Whisper-quiet colophon footer links.
		ui.Row().Key("about-footer").Style(style.Margin(16, 0, 0, 0), style.Gap(10), style.Align(style.Center), style.Justify(style.Center), style.Wrap(true)).Children(func() {
			repoLink := ui.Link(i18n.T("GitHub 开源仓库"), repoURL).Key("repository").
				Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.aboutSign), style.NoWrap(true)).
				Tooltip(i18n.T("在浏览器中打开 GitHub 开源仓库"))
			repoLink.Style(style.Hover(style.TextColor(pal.aboutHeading)))

			ui.Text("·").Style(style.FontSize(12), style.TextColor(pal.aboutSign.Alpha(0.45)))

			tourBtn := ui.ButtonBase().Key("replay-tour").Style(style.Padding(2, 4), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Label(i18n.T("重新观看")).Tooltip(i18n.T("重新观看新手教程"))
			tourBtn.Style(style.TextColor(pal.aboutSign), style.Hover(style.TextColor(pal.aboutHeading), style.Underline(true)))
			tourBtn.Children(func() {
				ui.Text(i18n.T("重新观看新手教程")).Style(style.FontSize(12), style.FontWeight(500), style.NoWrap(true))
			})
			tourBtn.OnClick(func() {
				a.startTour()
			})

			ui.Text("·").Style(style.FontSize(12), style.TextColor(pal.aboutSign.Alpha(0.45)))

			coffeeBtn := ui.ButtonBase().Key("about-sponsor").Style(style.Padding(2, 4), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Label(i18n.T("请作者喝杯咖啡")).Tooltip(i18n.T("微信扫码赞赏作者"))
			coffeeBtn.Style(style.TextColor(pal.aboutSign), style.Hover(style.TextColor(pal.aboutHeading), style.Underline(true)))
			coffeeBtn.Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(iconCoffee).Style(style.FontSize(12))
					ui.Text(i18n.T("请作者喝杯咖啡")).Style(style.FontSize(12), style.FontWeight(500), style.NoWrap(true))
				})
			})
			coffeeBtn.OnClick(func() {
				a.openSponsor()
			})
		})
	})
}
