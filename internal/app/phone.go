package app

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// RunPhone uses the same private directory on Android across launches. A
// desktop preview gets its own directory, separate from the desktop vault.
func RunPhone() error {
	home := os.Getenv("ARCMD_HOME")
	if home == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		home = filepath.Join(base, "ArcMD-Phone")
	}
	cfg := Config{Phone: true, StartupGuard: true, ConfigDir: filepath.Join(home, "config"), DocumentsDir: filepath.Join(home, "spaces")}
	mygo.App.SetPath(mygo.PathUserData, cfg.ConfigDir)
	mygo.App.SetLanguages(i18n.Languages...)
	mobile.SetLook(mobile.Material)
	a, err := New(cfg)
	if err != nil {
		return err
	}
	mygo.App.WhenReady(func() {
		a.setLocale = mygo.App.SetLocale
		a.systemLanguages = mygo.App.PreferredLanguages()
		a.systemLanguage = i18n.Pick(a.systemLanguages)
		a.applyLanguage()
		title := "ArcMD"
		if os.Getenv("ARCMD_PHONE_PREVIEW") == "1" {
			title = i18n.T("ArcMD · Android 预览")
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: title, Width: 393, Height: 824, Content: ui.View(a.phoneView)})
		a.search.async = true
		a.refreshSearch()
		mygo.Power.OnSuspend(func() { a.savePhoneSession() })
		mygo.Power.OnResume(func() {
			a.win.Update(func() {
				a.checkDisk()
				a.refreshTree()
				a.refreshSearch()
			})
		})
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if !a.savePhoneSession() {
				e.PreventDefault()
				return
			}
			a.closePlugins()
		})
	})
	return mygo.App.Run()
}

// Android can stop the process without closing a window, including during
// the autosave delay. Commit composition before saving the reading position.
func (a *App) savePhoneSession() bool {
	if !a.flush() {
		a.modelChanged()
		return false
	}
	a.rememberReadingPosition(a.doc)
	return true
}

func (a *App) firstPhoneSpace() error {
	root := filepath.Join(a.cfg.DocumentsDir, "Personal")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	sp := a.state.Add(i18n.T("个人空间"), root)
	sp.SetIcon("", "leaf")
	sp.SetTheme(phoneTheme(0))
	docs, err := vault.List(root)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		if err := a.writeStarter(root, starterFile()); err != nil {
			return err
		}
		ideas := i18n.T("灵感收集")
		if err := vault.Write(root, ideas+".md", "# "+ideas+"\n\n"); err != nil {
			return err
		}
		sp.LastOpen = starterFile()
	}
	return a.store.Save(a.state)
}

func phoneStarter() string {
	return "# " + i18n.T("欢迎使用 ArcMD") + "\n\n" +
		i18n.T("轻点右下角的 **＋**，写下第一个想法。标题就是文件名，修改会自动保存。") + "\n\n" +
		"## " + i18n.T("试试这几个手势") + "\n\n" +
		"- [ ] " + i18n.T("轻点日历，打开今天的笔记") + "\n" +
		"- [ ] " + i18n.T("长按文档，把它加入收藏或置顶") + "\n" +
		"- [ ] " + i18n.T("轻点底部的空间按钮新建空间，再左右滑动切换") + "\n\n" +
		"> " + i18n.T("文档保存在本机。用文档菜单里的「导出 Markdown」在其他地方留一份副本。") + "\n"
}

// Pair Arc's swatches with a soft top stop so the page's ink remains
// legible. Saved colors are ordinary space themes, including on desktop.
func phoneTheme(n int) space.Theme {
	th := space.NewTheme(n)
	i := max(0, slices.Index(space.Brand, th.Colors[0]))
	th.Colors = []string{space.Pastel[i], space.Brand[i], space.BrandPairs[i]}
	th.Intensity, th.Noise = .56, .42
	return th
}

type phoneUI struct {
	*App
	chrome       *ui.Signal[*ui.Theme]
	writing      *ui.Signal[bool]
	panelCompact *ui.Signal[string]
	panelTall    *ui.Signal[string]
	shownCompact *ui.Signal[bool]
	shownTall    *ui.Signal[bool]
	target       place
	editing      *ui.Signal[bool]
	recent       *ui.Signal[bool]
}

func (p *phoneUI) dismissSheets() {
	p.shownCompact.Set(false)
	p.shownTall.Set(false)
}

func (a *App) hapticSelection() {
	if runtime.GOOS == "android" {
		mygo.Haptics.Selection()
	}
}

func (a *App) hapticLight() {
	if runtime.GOOS == "android" {
		mygo.Haptics.Light()
	}
}

func (a *App) hapticMedium() {
	if runtime.GOOS == "android" {
		mygo.Haptics.Medium()
	}
}

func (a *App) hapticWarning() {
	if runtime.GOOS == "android" {
		mygo.Haptics.Warning()
	}
}

func (p *phoneUI) screenShell(key string, modal bool, body func()) {
	col := ui.Column().Key("phone-screen:"+key).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0))
	if !p.reduceMotion {
		if modal {
			col.Style(
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 140 * time.Millisecond, Opacity: true, Pose: true}),
				s.Enter(s.Opacity(0), s.Y(18), s.Scale(.975)),
				s.Exit(s.Opacity(0), s.Y(14), s.Scale(.975)),
			)
		} else {
			col.Style(
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 130 * time.Millisecond, Opacity: true, Pose: true}),
				s.Enter(s.Opacity(.72), s.Scale(.985)),
				s.Exit(s.Opacity(0), s.Scale(.985)),
			)
		}
	}
	col.Children(body)
}

func (a *App) phoneView() {
	c := ui.Current()
	a.services, a.mainCtx = c, c
	a.bindWindowModel(c, true)
	a.now, a.reduceMotion = c.Now(), ui.Untrack(c.Preferences).ReduceMotion
	a.syncOpen()
	chrome := ui.NewSignalFunc(a.updateWindowTheme(c, ui.Untrack(c.Theme)), func(x, y *ui.Theme) bool { return reflect.DeepEqual(x, y) })
	// The window root spans the system bars. Its children are still laid
	// out inside the safe area, including while the keyboard is visible.
	root := c.Root()
	root.Draw(func(p *ui.Painter, r ui.Rect) { a.look.paint(p, r, 0, false) })
	if runtime.GOOS == "android" {
		ui.Watch(func() bool { return chrome.Get().Dark }, func(dark, _ bool) {
			style := mygo.BarStyleDark
			if dark {
				style = mygo.BarStyleLight
			}
			mygo.SystemBars.SetStyle(style)
		})
		ui.Watch(func() string { a.watchModel(); return a.state.Active }, func(id, previous string) {
			if previous != "" && id != previous {
				mygo.Haptics.Selection()
			}
		})
	}
	ui.OnCleanup(func() {
		if a.cancelMaintenance != nil {
			a.cancelMaintenance()
		}
		a.mainCtx = nil
	})
	type appearance struct {
		revision uint64
		base     *ui.Theme
		reduced  bool
	}
	ui.Watch(func() appearance { return appearance{a.watchModel(), c.Theme(), c.Preferences().ReduceMotion} }, func(v, _ appearance) {
		a.now, a.reduceMotion = c.Now(), v.reduced
		prev := a.look
		chrome.Set(a.updateWindowTheme(c, v.base))
		if !looksEqual(prev, a.look) {
			root.Repaint()
		}
		a.syncOpen()
		a.maintainDocuments(c)
		a.showNotices(c)
	})
	p := &phoneUI{App: a, chrome: chrome, writing: ui.NewSignal(false), panelCompact: ui.NewSignal(""), panelTall: ui.NewSignal(""), shownCompact: ui.NewSignal(false), shownTall: ui.NewSignal(false), editing: ui.NewSignal(false), recent: ui.NewSignal(false)}
	p.notices()
	ui.Column().Key("phone").Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Themed(chrome).Style(s.Background(s.Transparent), s.Width(s.Fill), s.MaxWidth(740), s.Height(s.Fill)).Children(func() {
			type screen struct {
				doc                            *document
				source, library, theme, recent bool
			}
			ui.DynamicOn(func() screen {
				a.watchModel()
				if p.editing.Get() {
					return screen{theme: true}
				}
				if a.library.open {
					return screen{library: true}
				}
				if p.recent.Get() {
					return screen{recent: true}
				}
				if p.writing.Get() && a.doc != nil {
					return screen{doc: a.doc, source: a.doc.source}
				}
				return screen{}
			}, func(v screen) {
				switch {
				case v.theme:
					p.screenShell("theme", true, p.themeEditor)
				case v.library:
					p.screenShell("library", true, p.libraryView)
				case v.recent:
					p.screenShell("recent", true, p.recentView)
				case v.doc != nil:
					p.screenShell("doc", true, func() { p.page(v.doc) })
				default:
					p.screenShell("home", false, p.homeView)
				}
			})
			p.sheets()
			a.pluginDialogs()
			a.modalView(func() bool { return a.unsaved.open }, a.unsavedPromptView)
		})
	})
	a.clearStartupGuard()
}

func (p *phoneUI) showDocument(at place) {
	if p.openAnywhere(at.space, at.rel) {
		p.clearLibraryState()
		p.dismissSheets()
		p.recent.Set(false)
		p.writing.Set(true)
		p.modelChanged()
	}
}

func phoneTextDocument(rel string) bool {
	return vault.IsMarkdown(rel) || strings.EqualFold(filepath.Ext(rel), ".arcmd")
}

func (p *phoneUI) createDocument(dir string) {
	old := p.doc
	p.newDoc(dir)
	if p.doc != nil && p.doc != old {
		p.dismissSheets()
		p.recent.Set(false)
		p.writing.Set(true)
	}
}

func (p *phoneUI) leavePage() {
	if p.savePhoneSession() {
		p.writing.Set(false)
	}
}

func (p *phoneUI) enter(el ui.Element) {
	if !p.reduceMotion {
		el.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
			s.Enter(s.Opacity(.72), s.Scale(.975), s.Y(10)))
	}
}

// Keep actionable undo messages clear of the library tabs, search pill
// and formatting toolbar. A tap on a tab must never undo the last edit.
func (p *phoneUI) notices() {
	c := ui.Current()
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(s.Position(s.Absolute), s.Left(14), s.Right(14), s.Bottom(func() float32 {
			p.watchModel()
			inset := c.SafeArea().Get().Bottom
			if p.library.open {
				return 96 + inset
			}
			if p.writing.Get() {
				return 70 + inset
			}
			return 136 + inset
		}), s.Gap(6), s.Align(s.Center))
	}, func(msg ui.ToastParts) {
		msg.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(6, 10, 6, 16), s.Radius(18), s.Gap(6), s.Width(s.Fill), s.MaxWidth(480),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(.09)))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(msg.Title).Style(s.FontSize(14), s.FontWeight(550), s.TextColor(s.Palette.Text))
			if msg.Description != "" {
				phoneCaption(msg.Description)
			}
		})
		if msg.Action != "" {
			msg.ActionButton().Style(s.MinWidth(50), s.Height(44), s.Justify(s.Center), s.Align(s.Center)).Children(func() { phoneTitle(msg.Action, 14) })
		}
		msg.CloseButton().Label(i18n.T("关闭提示")).Style(s.Width(40), s.Height(44), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconX).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
		})
	})
}
