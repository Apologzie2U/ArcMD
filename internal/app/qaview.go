package app

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/spacefs"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Assistant panel width bounds and default, in DIPs.
const (
	qaWidth       = prefs.DefaultAssistantWidth
	qaMinWidth    = prefs.MinAssistantWidth
	qaMaxWidth    = prefs.MaxAssistantWidth
	qaMinDocWidth = float32(280)
)

type qaReadingStyle struct {
	scale      float32
	codeNoWrap bool
}

// Keep the conversation's type hierarchy proportional without zooming controls,
// diagrams or the document. The panel-only renderer is also used without an App.
func (a *App) qaReadingStyle() qaReadingStyle {
	if a == nil || a.prefs == nil {
		return qaReadingStyle{scale: 1}
	}
	return qaReadingStyle{a.prefs.AssistantReadingSize() / prefs.DefaultAssistantFontSize, a.prefs.CodeNoWrap}
}

func (s *qaSession) stepWheel(now time.Time, manual bool, schedule func()) {
	if s == nil || !s.wheel.active || s.list == nil {
		s.cancelWheel()
		return
	}
	dt := now.Sub(s.wheel.lastAt)
	if dt <= 0 {
		s.wheel.lastAt = now
		schedule()
		return
	}
	s.wheel.lastAt = now
	frac := float32(1 - math.Exp(-dt.Seconds()/0.045))
	step := s.wheel.remaining * frac
	if math.Abs(float64(s.wheel.remaining)) < 0.75 || math.Abs(float64(s.wheel.remaining-step)) < 0.5 {
		step = s.wheel.remaining
	}
	if step < 0 && !manual {
		s.list.HoldPlace()
	}
	if !s.list.ScrollBy(step) {
		s.cancelWheel()
		return
	}
	s.wheel.remaining -= step
	if math.Abs(float64(s.wheel.remaining)) < 0.5 {
		s.cancelWheel()
		return
	}
	schedule()
}

func (a *App) qaPreferredWidth() float32 {
	if a.qa.width > 0 {
		return prefs.NormalizeAssistantWidth(a.qa.width)
	}
	if a.prefs != nil {
		return a.prefs.EffectiveAssistantWidth()
	}
	return qaWidth
}

func (a *App) qaWidthBounds(winW, docked float32) (minW, maxW float32) {
	avail := max(0, winW-docked)
	maxW = min(qaMaxWidth, max(qaWidth, avail-qaMinDocWidth))
	if maxW > avail {
		maxW = avail
	}
	minW = min(qaMinWidth, maxW)
	return minW, maxW
}

func (a *App) qaTargetWidth(winW, docked float32) float32 {
	minW, maxW := a.qaWidthBounds(winW, docked)
	return min(maxW, max(minW, a.qaPreferredWidth()))
}

func (a *App) setQAPrefsWidth(width float32) {
	w := prefs.NormalizeAssistantWidth(width)
	a.qa.width = w
	if a.prefs == nil {
		return
	}
	stored := w
	if stored == prefs.DefaultAssistantWidth {
		stored = 0
	}
	if a.prefs.AssistantWidth == stored {
		return
	}
	a.prefs.AssistantWidth = stored
	a.savePrefs()
}

// qaResizeHandle places an ergonomic left-edge resize splitter between the
// document card and the Assistant panel, supporting drag, double-click reset,
// and Left/Right keyboard nudges.
func (a *App) qaResizeHandle(panel func() float32) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	top := max(bar.Height, 46)
	handle := ui.Box().Key("qa-resize-handle").Style(style.Position(style.Absolute), style.Right(func() float32 { return max(0, panel()-8) }), style.Top(top), style.Bottom(8), style.Width(10), style.Cursor(style.CursorResizeEW)).Focusable().Role(ui.RoleSplitter).
		Label(i18n.T("调整助手宽度")).
		Tooltip(i18n.T("拖动调整助手宽度；双击恢复默认"))

	bounds := func() (float32, float32) {
		var docked float32
		if !a.library.open && !a.folded() && !a.focus {
			docked = a.sidebarPaneWidth()
		}
		return a.qaWidthBounds(c.Size().Get().Width, docked)
	}
	handle.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != ui.PointerCancel {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks == 2 {
				a.setQAPrefsWidth(qaWidth)
				a.modelChanged()
				return
			}
			a.qa.dragStartW = panel()
			a.qa.dragDist = ev.Window.X
			a.qa.dragging = true
		case ui.PointerMove:
			if a.qa.dragging {
				minW, maxW := bounds()
				a.qa.width = float32(math.Round(float64(min(maxW, max(minW, a.qa.dragStartW-ev.Window.X+a.qa.dragDist)))))
				a.modelChanged()
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.qa.dragging {
				a.qa.dragging = false
				if ev.Kind == ui.PointerRelease {
					a.setQAPrefsWidth(a.qa.width)
				} else {
					a.qa.width = a.qa.dragStartW
				}
				a.modelChanged()
			}
		}
	})
	handle.OnShortcut(0, ui.KeyLeft, func() {
		minW, maxW := bounds()
		a.setQAPrefsWidth(min(maxW, max(minW, panel()+16)))
	})
	handle.OnShortcut(0, ui.KeyRight, func() {
		minW, maxW := bounds()
		a.setQAPrefsWidth(min(maxW, max(minW, panel()-16)))
	})
	handle.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !(a.qa.dragging || p.Hovered() || handle.FocusVisible()) {
			return
		}
		acc := accentFill(a.look)
		lineAlpha := float32(0.18)
		pillAlpha := float32(0.55)
		if a.qa.dragging {
			lineAlpha = 0.30
			pillAlpha = 0.85
		}
		cx := r.X + r.W/2
		p.Fill(ui.Rect{X: cx - 0.5, Y: r.Y + 8, W: 1, H: max(0, r.H-16)}, acc.Alpha(lineAlpha), 0.5)
		pillH := min(float32(36), max(0, r.H-24))
		if pillH > 0 {
			p.Fill(ui.Rect{X: cx - 1.5, Y: r.Y + (r.H-pillH)/2, W: 3, H: pillH}, acc.Alpha(pillAlpha), 1.5)
		}
	})
}

var (
	iconAsk          = lucide(`<path d="M14 9a2 2 0 0 1-2 2H6l-4 4V4a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2z"/><path d="M18 9h2a2 2 0 0 1 2 2v11l-4-4h-6a2 2 0 0 1-2-2v-1"/>`)
	iconArrowUp      = lucide(`<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>`)
	iconArrowDown    = lucide(`<path d="M12 5v14"/><path d="m19 12-7 7-7-7"/>`)
	iconArrowUpRight = lucide(`<path d="M7 7h10v10"/><path d="M7 17 17 7"/>`)
	iconStop         = lucide(`<rect width="14" height="14" x="5" y="5" rx="2"/>`)
	iconList         = lucide(`<path d="M3 12h.01"/><path d="M3 18h.01"/><path d="M3 6h.01"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M8 6h13"/>`)
	iconListTree     = lucide(`<path d="M21 12h-8"/><path d="M21 6H8"/><path d="M21 18h-8"/><path d="M3 6v4c0 1.1.9 2 2 2h3"/><path d="M3 10v6c0 1.1.9 2 2 2h3"/>`)
	iconNewChat      = lucide(`<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>`)
)

type qaExampleItem struct {
	icon *ui.SVG
	text string
}

// qaAssistantExamples are action-oriented starters shown in Assistant mode.
var qaAssistantExamples = []qaExampleItem{
	{icon: iconFilePlus, text: "根据最近修改的笔记起草一篇周报文档"},
	{icon: iconListTodo, text: "整理这个空间里所有未完成的待办任务"},
	{icon: iconWhiteboard, text: "把当前项目架构画成一张 Mermaid 白板图"},
	{icon: iconLink, text: "找出空间里的孤立笔记和未解析的双链"},
}

// qaAskExamples are concise read-only questions shown in Ask-only mode.
var qaAskExamples = []qaExampleItem{
	{icon: iconSearch, text: "这个空间里有哪些还没完成的任务？"},
	{icon: iconFile, text: "总结一下最近修改的几篇笔记"},
	{icon: iconAlert, text: "有没有前后矛盾的记录？"},
}

type qaQuickAction struct {
	kind  string
	label string
	icon  *ui.SVG
}

var qaSelectionQuickActions = []qaQuickAction{
	{kind: "polish", label: "润色", icon: iconSparkles},
	{kind: "rewrite", label: "改写", icon: iconPencil},
	{kind: "translate", label: "翻译", icon: iconArrowLeftRight},
	{kind: "summarize", label: "总结", icon: iconAlignJustify},
}

// qaPanel is the assistant panel right of the document: its header level
// with the toolbar, a card with the conversation and the composer.
// It slides open as the sidebar does.
func (a *App) qaPanel(targetW, shown func() float32) {
	c := ui.Current()
	t := c.Theme()
	sp := a.state.ActiveSpace()
	col := ui.Column().Key("qa-dock").Style(style.NoShrink(true), style.Overflow(style.Clip))
	col.Style(style.Width(shown)).Hidden(func() bool { return shown() < .5 }).Children(func() {
		if sp == nil {
			return
		}
		bar := c.TitleBar().Get()
		caption := func() float32 { a.watchModel(); return a.captionWidth() }

		ui.Column().Key("qa").Style(style.Width(func() float32 {
			a.watchModel()
			if caption() > 0 || a.qa.dragging {
				return shown()
			}
			// Lay out at the current target while the dock slides open or closed.
			return targetW()
		}), style.Grow(1), style.MinHeight(0), style.Padding(0, 8, 8, 6)).Children(func() {
			s := a.qaSession(sp.ID)
			header := ui.Row().Key("qa-head").Style(style.Height(max(bar.Height, 46)), style.PaddingStart(6), style.PaddingEnd(func() float32 { return c.TitleBar().Get().Right + min(shown(), caption()) }), style.Gap(6), style.Align(style.Center)).DragWindow()
			header.Style(style.Overflow(style.Clip))
			header.Children(func() {
				ui.DynamicOn(func() agent.Mode { a.watchModel(); return a.qaMode() }, func(mode agent.Mode) {
					headIcon := iconSparkles
					if mode == agent.ModeAsk {
						headIcon = iconAsk
					}
					ui.Icon(headIcon).Style(style.FontSize(15), style.TextColor(style.Palette.Text.Alpha(0.72))).IgnoreInput(true)
				})
				ui.Text(i18n.T("助手")).Style(style.FontWeight(600), style.NoWrap(true)).IgnoreInput(true)
				ui.Text(sp.Name).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).IgnoreInput(true)
				ui.Spacer()
				ui.DynamicOn(func() bool { a.watchModel(); return a.qa.historyOpen }, func(histOpen bool) {
					histBtn := iconButton("qa-history", iconHistory, i18n.T("历史对话"), i18n.T("历史对话"), false)
					if histOpen {
						histBtn.Style(style.Background(hoverFill(ui.Current().Theme()))).AccessSelected(true)
					}
					histBtn.OnClick(func() {
						a.toggleQAHistory(sp.ID)
					})
				})
				ui.DynamicOn(func() bool { a.watchModel(); return len(s.turns) == 0 }, func(empty bool) {
					iconButton("qa-new", iconNewChat, i18n.T("新对话"), i18n.T("新对话"), empty).OnClick(a.clearQA)
				})
				iconButton("qa-close", iconX, i18n.T("关闭助手"), a.withKey(i18n.T("关闭助手"), "ask"), false).OnClick(func() {
					a.qa.open = false
				})
			})
			ui.Column().Key("qa-card").Style(style.Grow(1), style.MinHeight(0), style.Radius(10), style.Background(glass(t)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.35)), style.Overflow(style.Clip)).Children(func() {
				a.qaBody(sp.ID, sp.Name, s)
				a.modalView(func() bool { return a.qa.historyOpen }, func() { a.qaHistoryDrawer(sp.ID, s) })
			})
		})
	})
}

func (a *App) qaBody(spaceID, name string, s *qaSession) {
	c := ui.Current()
	t := c.Theme()
	a.modalView(func() bool { return s.preview.open || !s.preview.openAt.IsZero() }, s.citationShortcut)
	rowsNow := func() []qaRow {
		a.watchModel()
		s.beginCitationFrame()
		for _, turn := range s.turns {
			turn.prepareStream(a.wakeModelAfter)
		}
		rows := s.visibleRowsWith(func() *spacefs.FS {
			if fs := a.qa.spaces[spaceID]; fs != nil {
				return fs
			}
			return a.qaSpace(spaceID)
		})
		for _, turn := range s.turns {
			turn.view.animate(c.Now(), turn.animateAnswer())
		}
		return rows
	}
	// Deduplicate identical row lists so model ticks that only mutate inline text
	// or UI state do not mark the virtual list stale and wipe measured row heights.
	rowsMemo := ui.NewMemoFunc(func() []qaRow {
		return append([]qaRow(nil), rowsNow()...)
	}, slices.Equal)
	wrap := ui.Column().Key("qa-list-wrap").Style(style.Grow(1), style.MinHeight(0))
	wrap.Draw(func(_ *ui.Painter, r ui.Rect) {
		s.preview.panelRect = r
	})
	listBody := func(manual bool) {
		list := ui.List(rowsMemo, func(r qaRow) qaRow { return r }, func(r qaRow, row ui.ListRow) {
			rows := s.rows
			gap := r.gap()
			if row.Index()+1 < len(rows) && rows[row.Index()+1].turn != r.turn {
				gap = 18
			}
			ui.Column().Key("content").Style(style.Padding(0, 0, gap, 0)).Children(func() {
				switch r.kind {
				case qaEmptyRow:
					modelView(a, a.qaMode, func() { a.qaEmpty(name) })
				case qaQuestionRow:
					modelView(a, a.prefs.AssistantReadingSize, func() { a.qaQuestion(r.turn) })
				case qaNarrativeRow:
					modelView(a, a.prefs.AssistantReadingSize, func() { a.qaNarrativeRow(r.turn, r.index) })
				case qaStepsRow:
					type timeline struct {
						count         int
						open, waiting bool
					}
					ui.DynamicOn(func() timeline {
						a.watchModel()
						t := r.turn
						return timeline{len(t.steps), t.stepsOpen(), (t.running || t.revealing) && t.displayAnswer() == ""}
					}, func(timeline) { a.qaSteps(spaceID, r.turn) })
				case qaApprovalRow:
					ui.DynamicOn(func() uint64 { a.watchModel(); return r.turn.actionVer }, func(uint64) { a.qaApproval(r.turn) })
				case qaAnswerRow:
					type content struct {
						raw      string
						revision uint32
						reading  qaReadingStyle
						partBase int
						kind     qaBlockKind
					}
					ui.DynamicOn(func() content {
						a.watchModel()
						if r.index >= len(r.turn.view.blocks) {
							return content{}
						}
						b := &r.turn.view.blocks[r.index]
						return content{b.raw, b.revision, a.qaReadingStyle(), b.partBase, b.kind}
					}, func(content) {
						if r.index < len(r.turn.view.blocks) {
							a.qaAnswerBlock(spaceID, s, r.turn, &r.turn.view.blocks[r.index])
						}
					})
				case qaActionsRow:
					ui.DynamicOn(func() uint64 { a.watchModel(); return r.turn.actionVer }, func(uint64) { a.qaActions(r.turn) })
				case qaSourcesRow:
					modelView(a, a.prefs.AssistantReadingSize, func() { a.qaSources(spaceID, r.turn) })
				case qaStatusRow:
					type status struct {
						running, stopped, thinking, retrying bool
						message                              string
					}
					ui.DynamicOn(func() status {
						a.watchModel()
						t := r.turn
						return status{t.running || t.revealing, t.stopped, t.thinking, t.retrying, errText(t.err)}
					}, func(status) { a.qaStatus(spaceID, r.turn) })
				}
			})
		})
		list.Label(i18n.T("助手对话")).Style(style.Grow(1), style.MinHeight(0), style.Padding(14)).Key("qa-scroll-" + spaceID).Scrollbars(false)
		// DynamicOn mounts the replacement list before running the previous
		// list's OnCleanup, so capture the live bottom state before overwriting s.list.
		atEnd := s.scroll == nil
		if s.list != nil {
			atEnd = s.list.AtEnd()
		}
		s.cancelWheel()
		if atEnd {
			s.scroll = nil
		}
		if !manual {
			// MyGo tracks the reader's intent across both appended and resized
			// rows. Streaming callbacks must not rearm it against their wishes.
			list.FollowEnd().FollowAnimation(ui.Smooth)
			if !atEnd {
				list.HoldPlace()
			}
		}
		if s.scroll == nil {
			s.scroll = ui.NewScrollState()
		}
		list.TrackScroll(s.scroll)
		if manual && atEnd && len(s.turns) > 0 {
			// Preserve or initialize the bottom anchor in manual mode without
			// arming auto-follow.
			list.ScrollToEnd()
		}
		var scheduleWheel func()
		scheduleWheel = func() {
			if s.wheel.cancel != nil {
				return
			}
			// Drive the notched wheel glide on a dedicated timer instead of
			// wakeModelAfter/modelChanged so gliding never triggers a global
			// model broadcast or invalidates virtual row height measurements.
			s.wheel.cancel = c.After(16*time.Millisecond, func() {
				if s.list != list {
					return
				}
				s.wheel.cancel = nil
				if !a.qa.open || c.Preferences().ReduceMotion {
					s.cancelWheel()
					return
				}
				s.stepWheel(c.Now(), manual, scheduleWheel)
			})
		}
		// Stop coasting before a child starts selecting text or dragging.
		// Observe the press without taking pointer capture from the child.
		list.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown && s.list == list {
				s.cancelWheel()
			}
		})
		list.OnScroll(func(ev ui.ScrollEvent) bool {
			dy := ev.DY
			// At a code block's horizontal edge, ignore vertical drift from
			// a sideways swipe instead of breaking reply follow.
			if s.list != list || !a.qa.open || dy == 0 || ev.Mods&ui.Shift != 0 || math.Abs(float64(ev.DX)) > math.Abs(float64(dy)) {
				return false
			}
			if dy < 0 && !manual {
				// Disarm auto-follow and smooth follow glide immediately on
				// upward scroll so streaming cannot pull the viewport back down.
				list.HoldPlace()
			}
			if ev.Precise || c.Preferences().ReduceMotion {
				s.cancelWheel()
				return list.ScrollBy(dy)
			}
			// Bypass MyGo's absolute-offset notched wheel glide, which can
			// jump to the bottom when streaming invalidates virtual row heights.
			const (
				immediateFrac = float32(0.35)
				maxPending    = float32(1200)
			)
			first := dy * immediateFrac
			if !list.ScrollBy(first) {
				s.cancelWheel()
				return false
			}
			rest := dy - first
			if s.wheel.active && (s.wheel.remaining < 0) == (rest < 0) {
				s.wheel.remaining += rest
			} else {
				s.wheel.remaining = rest
			}
			if s.wheel.remaining > maxPending {
				s.wheel.remaining = maxPending
			} else if s.wheel.remaining < -maxPending {
				s.wheel.remaining = -maxPending
			}
			s.wheel.active = true
			s.wheel.lastAt = c.Now()
			scheduleWheel()
			return true
		})
		s.list = list
		ui.Watch(func() bool {
			a.watchModel()
			return !a.qa.open || c.Preferences().ReduceMotion
		}, func(stop, _ bool) {
			if stop && s.list == list {
				s.cancelWheel()
			}
		})
		ui.OnCleanup(func() {
			if s.list == list {
				s.cancelWheel()
				// Restore a reading anchor on remount, but clear stale offsets
				// when closing at the bottom so reopening lands cleanly at end.
				if list.AtEnd() {
					s.scroll = nil
				}
				s.list = nil
			}
		})
		a.modalView(func() bool { _, lastVis := list.Visible(); return len(s.turns) > 0 && lastVis >= 0 && !list.AtEnd() }, func() {
			col := previewColors(t, a.look)
			ui.Row().Key("qa-jump-pos").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(10), style.Justify(style.Center)).PassThrough(true).
				Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(6), style.Opacity(0)), style.Exit(style.Y(6), style.Opacity(0)))).Children(func() {
				pill := ui.Row().Key("qa-jump-latest").Style(style.Height(28), style.Padding(0, 11), style.Gap(5), style.Radius(14), style.Align(style.Center), style.Background(col.fill), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.42)), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: col.shadow}), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("回到最新"))
				pill.Style(style.Hover(style.Background(col.fill.Mix(t.Accent, 0.08)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.72))))
				pill.Children(func() {
					if s.running() {
						pulse := float32(0.55 + 0.45*math.Sin(float64(c.Now().UnixMilli())/260.0))
						ui.Box().Key("dot").Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.Background(style.Palette.Accent.Alpha(pulse)), style.NoShrink(true))
						if !c.Preferences().ReduceMotion {
							a.wakeModelAfter(33 * time.Millisecond)
						}
					}
					ui.Icon(iconArrowDown).Style(style.FontSize(12), style.TextColor(style.Palette.Accent))
					ui.Text(i18n.T("回到最新")).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(col.title), style.NoWrap(true))
				})
				pill.OnClick(func() {
					if s.list == list {
						s.cancelWheel()
						list.ScrollToEnd()
					}
				})
			})
		})
		ui.DynamicOn(func() int { return len(rowsMemo.Get()) }, func(int) { a.qaThreadTOC(spaceID, s, s.rows) })
	}
	wrap.Children(func() {
		// MyGo's FollowEnd is a mount-time feature without a disable method.
		// Only crossing the manual boundary remounts the list, with the same
		// tracked row anchor. The composer stays mounted.
		ui.DynamicOn(func() bool {
			a.watchModel()
			return a.prefs.AssistantFollowMode() == prefs.AssistantScrollManual
		}, listBody)
	})
	ui.Watch(a.watchModel, func(_, _ uint64) { s.finishCitationFrame(a.wakeModelAfter) })
	ui.DynamicOn(func() struct {
		turn *qaTurn
		part int
		x, y float32
		open bool
	} {
		a.watchModel()
		p := s.preview
		return struct {
			turn *qaTurn
			part int
			x, y float32
			open bool
		}{p.turn, p.part, p.renderedX, p.renderedY, p.open}
	}, func(_ struct {
		turn *qaTurn
		part int
		x, y float32
		open bool
	}) {
		modelView(a, a.prefs.AssistantReadingSize, func() { a.qaCitationPreview(s) })
	})

	ui.Box().Style(style.Height(1), style.Background(separator(t)))
	ui.Column().Key("qa-composer").Children(func() {
		type selection struct {
			text string
			busy bool
		}
		ui.DynamicOn(func() selection { a.watchModel(); return selection{a.qaSelection(), s.running()} }, func(v selection) {
			if v.text != "" {
				a.qaSelectionBar(v.text, v.busy)
			}
		})
		ui.Row().Key("qa-input").Style(style.Padding(10, 10, 6, 10), style.Gap(8), style.Align(style.End)).Children(func() {
			in := a.textArea(&a.qa.input).Lines(1, 6).Placeholder(func() string {
				a.watchModel()
				if a.qaMode() == agent.ModeAsk {
					return fmt.Sprintf(i18n.T("询问「%s」…"), name)
				}
				return fmt.Sprintf(i18n.T("让助手处理「%s」…"), name)
			})
			in.Style(style.Grow(1), style.MinWidth(0), style.MinHeight(36), style.Radius(10), style.Padding(8, 12, 8, 12), style.Background(field(t))).Label(i18n.T("问题"))
			a.trackQAInputFocus(in.Element)
			// The composer stays mounted while Library is open. Consume each
			// focus request here, including ones superseded by another surface.
			ui.Watch(a.watchModel, func(_, _ uint64) {
				if !a.qa.focusInput {
					return
				}
				a.qa.focusInput = false
				if a.qa.open && !a.qa.historyOpen && !a.focus && !a.modalBlocksSidebarKeys() {
					in.Focus()
				}
			})
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || in.Composing() {
					return false
				}
				// Leave Shift+Enter and other editing keys to the text area.
				if k.Mods != ui.Cmd && (k.Mods != 0 || a.qaRequiresSendMod(k.Text())) {
					return false
				}
				a.askQA()
				return true
			})
			type sendState struct {
				busy, disabled bool
				label          string
			}
			ui.Box().Key("qa-send-wrap").Style(style.Padding(0, 0, 2, 0), style.NoShrink(true)).Children(func() {
				ui.DynamicOn(func() sendState {
					a.watchModel()
					// Disable before pointer down: taking focus can discard the
					// marked text before the button's click handler runs.
					return sendState{s.running(), in.Composing() || strings.TrimSpace(a.qa.input) == "", a.qaSendButtonLabel(a.qa.input)}
				}, func(state sendState) {
					if state.busy {
						a.qaRoundButton("qa-stop", iconStop, i18n.T("停止"), false).OnClick(func() {
							a.stopQA()
						})
						return
					}
					a.qaRoundButton("qa-send", iconArrowUp, state.label, state.disabled).OnClick(a.askQA)
				})
			})
		})
		type modeInfo struct {
			mode    agent.Mode
			policy  string
			trusted bool
		}
		ui.DynamicOn(func() modeInfo {
			a.watchModel()
			return modeInfo{a.qaMode(), a.qaWritePolicy(), a.qaSessionAllowsWrites(spaceID)}
		}, func(modeInfo) { a.qaModeBar() })
	})
}

func (a *App) qaSendShortcut() prefs.AISendShortcut {
	if a.prefs == nil {
		return prefs.AISendEnter
	}
	return a.prefs.AI.EffectiveSendShortcut()
}

func qaSendModName() string {
	if ui.Cmd == ui.Super {
		return "⌘"
	}
	return "Ctrl"
}

func (a *App) qaRequiresSendMod(draft string) bool {
	switch a.qaSendShortcut() {
	case prefs.AISendCmdEnter:
		return true
	case prefs.AISendCmdEnterMultiline:
		return strings.ContainsAny(draft, "\r\n")
	}
	return false
}

func (a *App) qaSendButtonLabel(draft string) string {
	if a.qaRequiresSendMod(draft) {
		return fmt.Sprintf(i18n.T("发送 (%s+Enter)"), qaSendModName())
	}
	return i18n.T("发送 (Enter)")
}

// qaModeBar renders the compact segmented Assistant / Q&A-only pill in the composer footer.
func (a *App) qaModeBar() {
	c := ui.Current()
	t := c.Theme()
	mode := a.qaMode()
	acc := accentFill(a.look)
	ui.Row().Key("qa-mode-bar").Style(style.Padding(0, 10, 9, 10), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Row().Key("qa-mode-seg").Style(style.Padding(2), style.Radius(8), style.Gap(2), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.055)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.22)), style.NoShrink(true)).Children(func() {
			seg := func(key string, m agent.Mode, icon *ui.SVG, label string) {
				active := mode == m
				lbl := i18n.T(label)
				btn := ui.Row().Key(key).Style(style.Height(22), style.Padding(0, 9), style.Radius(6), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Focusable().Role(ui.RoleButton).Label(lbl)
				fg := style.Palette.TextMuted
				weight := 500
				if active {
					btn.Style(style.Background(acc))
					fg = white
					weight = 600
				} else {
					btn.Style(style.Hover(style.Background(hoverFill(t))))
				}
				hot := fg
				if !active {
					hot = style.Palette.Text.Alpha(.86)
				}
				ink := hoverValue(hoverState(btn), fg, hot)
				btn.Children(func() {
					ui.Icon(icon).Style(style.FontSize(11), style.TextColor(ink))
					ui.Text(lbl).Style(style.FontSize(11.5), style.FontWeight(style.Weight(weight)), style.TextColor(ink), style.NoWrap(true))
				})
				btn.OnClick(func() {
					a.setQAMode(m)
				})
			}
			seg("mode-assistant", agent.ModeAssistant, iconSparkles, "助手")
			seg("mode-ask", agent.ModeAsk, iconAsk, "仅问答")
		})
		ui.Spacer()
		hint := i18n.T("修改前会先确认")
		switch {
		case mode == agent.ModeAsk:
			hint = i18n.T("只读检索回答")
		case a.qaWritePolicy() == prefs.AIWriteAuto:
			hint = i18n.T("可读写空间文档")
		case a.state.ActiveSpace() != nil && a.qaSessionAllowsWrites(a.state.ActiveSpace().ID):
			hint = i18n.T("本次会话已允许写入")
		}
		ui.Text(hint).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted.Alpha(0.85)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	})
}

// qaSelectionBar renders the active editor selection chip and quick rewrite pills above the input.
func (a *App) qaSelectionBar(sel string, running bool) {
	c := ui.Current()
	t := c.Theme()
	preview, chars := qaSelectionPreview(sel)
	chipText := fmt.Sprintf(i18n.T("已选中 · “%s” · %d 字"), preview, chars)

	ui.Column().Key("qa-sel-wrap").Style(style.Padding(8, 10, 0, 10), style.Gap(6)).Children(func() {
		ui.Row().Key("qa-sel-chip").Style(style.Padding(5, 6, 5, 9), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Background(style.Palette.Accent.Alpha(0.085)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.22))).Children(func() {
			ui.Icon(iconTextQuote).Style(style.FontSize(12), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			ui.Text(chipText).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.88)), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Tooltip(sel)
			dismiss := ui.Box().Key("qa-sel-dismiss").Style(style.Width(20), style.Height(20)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).Focusable().Role(ui.RoleButton).
				Label(i18n.T("清除选中上下文")).Tooltip(i18n.T("清除选中上下文"))
			dismiss.Style(style.Hover(style.Background(hoverFill(t))))
			dismiss.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			})
			dismiss.OnClick(func() {
				a.dismissQASelection()
			})
		})

		ui.Row().Key("qa-sel-actions").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			for _, act := range qaSelectionQuickActions {
				lbl := i18n.T(act.label)
				pill := ui.Row().Key("qa-sel-"+act.kind).Style(style.Height(24), style.Padding(0, 9), style.Radius(7), style.Gap(4), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.045)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.24)), style.NoShrink(true)).Focusable().Role(ui.RoleButton).Label(lbl).Disabled(running)
				if !running {
					pill.Style(style.Cursor(style.CursorPointer))
					pill.Style(style.Hover(style.Background(hoverFill(t)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.38))))
				}
				pill.Children(func() {
					ui.Icon(act.icon).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
					ui.Text(lbl).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.86)), style.NoWrap(true))
				})
				pill.OnClick(func() {
					a.qaApplySelectionQuickAction(act.kind)
				})
			}
		})
	})
}

func qaSelectionPreview(sel string) (preview string, chars int) {
	clean := strings.Join(strings.Fields(sel), " ")
	rs := []rune(clean)
	chars = utf8.RuneCountInString(strings.TrimSpace(sel))
	const maxPreview = 24
	if len(rs) > maxPreview {
		return string(rs[:maxPreview]) + "…", chars
	}
	return string(rs), chars
}

// qaRoundButton is the round send or stop button beside the field.
func (a *App) qaRoundButton(key string, icon *ui.SVG, label string, disabled bool) ui.Element {
	b := ui.Box().Key(key).Style(style.Width(32), style.Height(32)).Style(style.Radius(16), style.Align(style.Center), style.Justify(style.Center)).Focusable().Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(disabled)
	fill, ink := accentFill(a.look), white
	if disabled {
		fill, ink = style.Palette.Text.Alpha(0.08), style.Palette.Text.Alpha(0.3)
	} else {
		b.Style(style.Cursor(style.CursorPointer))
		b.Style(style.Hover(style.Background(fill.Mix(white, 0.12))))
	}
	b.Style(style.Background(fill)).Children(func() { ui.Icon(icon).Style(style.FontSize(16), style.TextColor(ink)) })
	return b
}

func (a *App) qaEmpty(name string) {
	c := ui.Current()
	t := c.Theme()
	isAsk := a.qaMode() == agent.ModeAsk
	leadIcon := iconSparkles
	desc := i18n.T("搜索阅读空间文档并标出出处，也能直接帮你起草笔记、整理待办、绘制白板与管理数据库。")
	examples := qaAssistantExamples
	if isAsk {
		leadIcon = iconAsk
		desc = i18n.T("ArcMD 会像翻资料一样搜索、阅读这个空间里的文档来回答，并标出每句话的出处。")
		examples = qaAskExamples
	}
	ui.Column().Key("qa-empty").Style(style.Gap(10), style.Padding(24, 6, 6, 6), style.Align(style.Center)).Children(func() {
		ui.Icon(leadIcon).Style(style.FontSize(28), style.TextColor(style.Palette.Accent))
		ui.Textf(i18n.T("向「%s」提问"), name).Style(style.FontSize(15), style.FontWeight(600), style.TextAlign(style.Center))
		ui.Text(desc).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.MaxWidth(290))
		if err := a.qaReady(); err != nil {
			ui.Text(err.Error()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
			a.button("qa-setup", i18n.T("设置模型…"), sbtnPrimary, false).OnClick(func() {
				a.openSettings(tabAI)
			})
			return
		}
		ui.Column().Style(style.Gap(6), style.Padding(8, 0, 0, 0), style.Align(style.Stretch), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
			for i, item := range examples {
				ex := i18n.T(item.text)
				row := ui.Row().Key(fmt.Sprintf("qa-example-%d", i)).Style(style.Padding(8, 12), style.Radius(9), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.22)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(ex)
				row.Style(style.Hover(style.Background(hoverFill(t).Mix(style.Palette.Text.Alpha(0.04), 0.5)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.42))))
				row.Children(func() {
					ui.Icon(item.icon).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Text(ex).Style(style.FontSize(13), style.Shrink(1), style.MinWidth(0))
				})
				row.OnClick(func() {
					a.qa.input = ex
					a.askQA()
				})
			}
		})
		ui.Text(i18n.T("提问时，读到的文档片段会发送给你设置的模型服务。")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted.Alpha(0.8)), style.TextAlign(style.Center), style.MaxWidth(290), style.Padding(6, 0, 0, 0))
	})
}

func (a *App) qaQuestion(turn *qaTurn) {
	ui.Row().Key("q").Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(5), style.Opacity(0)))).Children(func() {
		ui.Spacer()
		ui.Box().Key("bubble").Style(style.Padding(9, 13), style.Radius(13), style.Background(style.Palette.Accent.Alpha(0.13)), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.20)), style.MaxWidth(style.Percent(84))).Children(func() {
			ui.Text(turn.question).Style(style.FontSize(13.5*a.qaReadingStyle().scale), style.LineHeight(1.5)).Selectable()
		})
	})
}

// qaApproval renders the in-chat confirmation card for destructive or sensitive actions,
// collapsing into a quiet single-line badge once resolved.
func (a *App) qaApproval(turn *qaTurn) {
	ap := turn.pendingApproval
	if ap == nil {
		return
	}

	resolve := func(allow, session bool) {
		if turn.pendingApproval == ap {
			a.resolveQAApprovalWithSession(turn, allow, session)
			a.modelChanged()
		}
	}

	title := strings.TrimSpace(ap.Title)
	if title == "" {
		title = i18n.T("确认执行操作")
	}

	if ap.resolved {
		statusText := fmt.Sprintf(i18n.T("已拒绝 · %s"), title)
		badgeIcon := iconX
		badgeInk := style.Palette.TextMuted
		if ap.allowed {
			statusText = fmt.Sprintf(i18n.T("已允许 · %s"), title)
			badgeIcon = iconCheck
			badgeInk = style.Palette.Success
		}
		displayPath := strings.TrimSpace(ap.Path)
		if displayPath == "" {
			displayPath = strings.TrimSpace(ap.Target)
		}
		if displayPath != "" {
			statusText += " · " + displayPath
		}
		ui.Row().Key("approval-done").Style(style.Gap(7), style.Padding(6, 10), style.Radius(9), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.035)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.28))).Children(func() {
			ui.Icon(badgeIcon).Style(style.FontSize(12.5), style.TextColor(badgeInk), style.NoShrink(true))
			ui.Text(statusText).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(statusText)
		})
		return
	}

	tint := style.Palette.Accent
	badgeLabel := i18n.T("写入确认")
	if ap.Destructive {
		tint = style.Palette.Danger
		badgeLabel = i18n.T("需确认")
	}
	displayPath := strings.TrimSpace(ap.Path)
	if displayPath == "" {
		displayPath = strings.TrimSpace(ap.Target)
	}
	ui.Column().Key("approval-card").Style(style.Gap(9), style.Padding(11, 12), style.Radius(11), style.Background(tint.Alpha(0.075)), style.BorderWidth(1), style.BorderColor(tint.Alpha(0.32))).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(4), style.Opacity(0)))).Children(func() {
		ui.Row().Key("head").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Key("badge").Style(style.Width(22), style.Height(22)).Style(style.Radius(6), style.Background(tint.Alpha(0.14)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ui.Icon(iconAlert).Style(style.FontSize(13), style.TextColor(tint))
			})
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			ui.Box().Key("risk").Style(style.Padding(2, 6), style.Radius(5), style.Background(tint.Alpha(0.14)), style.NoShrink(true)).Children(func() {
				ui.Text(badgeLabel).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(tint), style.NoWrap(true))
			})
		})
		if displayPath != "" {
			ui.Row().Key("path").Style(style.Gap(6), style.Padding(5, 8), style.Radius(7), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.04)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.22))).Children(func() {
				fileIcon(displayPath, vault.Title(displayPath), 13)
				ui.Text(displayPath).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.86)), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0)).Tooltip(displayPath)
			})
		}
		if detail := strings.TrimSpace(ap.Detail); detail != "" {
			ui.Text(detail).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(style.Palette.TextMuted))
		}
		ui.Row().Key("btns").Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			if ap.Destructive {
				a.button("approval-allow", i18n.T("允许"), sbtnDanger, false).OnClick(func() {
					resolve(true, false)
				})
				a.button("approval-deny", i18n.T("拒绝"), sbtnSecondary, false).OnClick(func() {
					resolve(false, false)
				})
				return
			}
			a.button("approval-allow", i18n.T("允许"), sbtnPrimary, false).OnClick(func() {
				resolve(true, false)
			})
			a.button("approval-session", i18n.T("本次会话允许"), sbtnSecondary, false).OnClick(func() {
				resolve(true, true)
			})
			a.button("approval-deny", i18n.T("拒绝"), sbtnGhost, false).OnClick(func() {
				resolve(false, false)
			})
		})
	})
}

// qaActions renders compact clickable action result cards with Open and Undo controls.
func (a *App) qaActions(turn *qaTurn) {
	if len(turn.actions) == 0 {
		return
	}

	ui.Column().Key("actions").Style(style.Gap(6), style.Padding(2, 0, 0, 0)).Children(func() {
		for i, card := range turn.actions {
			if card == nil {
				continue
			}
			key := fmt.Sprintf("act-%d", i)
			if card.ID != "" {
				key = "act-" + card.ID
			}
			iconBg := style.Palette.Accent.Alpha(0.11)
			iconInk := style.Palette.Accent
			titleInk := style.Palette.Text.Alpha(0.92)
			if card.Undone {
				iconBg = style.Palette.Text.Alpha(0.06)
				iconInk = style.Palette.TextMuted
				titleInk = style.Palette.TextMuted
			}

			title := strings.TrimSpace(card.Title)
			if title == "" {
				title = qaActionCardFallbackTitle(card)
			}
			sub := qaActionCardSubtitle(card)
			canOpen := (card.Path != "" || card.OutPath != "") && card.Action != "doc.delete" && !(card.Undone && card.CreatedNew)

			ui.Row().Key(key).Style(style.Padding(8, 10), style.Radius(10), style.Gap(9), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.036)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.28))).
				Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(4), style.Opacity(0)))).Children(func() {
				ui.Box().Key("ic").Style(style.Width(28), style.Height(28)).Style(style.Radius(8), style.Background(iconBg), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(qaActionCardIcon(card)).Style(style.FontSize(14), style.TextColor(iconInk))
				})
				ui.Column().Key("info").Style(style.Gap(1), style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(titleInk), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(title)
					if sub != "" {
						ui.Text(sub).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(sub)
					}
				})
				ui.Row().Key("btns").Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if canOpen {
						a.button("open", i18n.T("打开"), sbtnSecondary, false).OnClick(func() {
							a.openQAActionCard(card)
						})
					}
					switch {
					case card.Undone:
						ui.Box().Key("undone").Style(style.Padding(3, 7), style.Radius(6), style.Background(style.Palette.Text.Alpha(0.055)), style.NoShrink(true)).Children(func() {
							ui.Text(i18n.T("已撤销")).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
						})
					case card.Undoable:
						a.button("undo", i18n.T("撤销"), sbtnGhost, false).OnClick(func() {
							a.undoQAActionCard(card)
						})
					}
				})
			})
		}
	})
}

func qaActionCardIcon(card *qaActionCard) *ui.SVG {
	if card == nil {
		return iconSparkles
	}
	switch card.Tool {
	case agent.ToolWriteWhiteboard:
		return iconWhiteboard
	case agent.ToolManageDatabase:
		return iconDatabase
	case agent.ToolManageTasks:
		return iconListTodo
	case agent.ToolDocProperties:
		return iconHash
	case agent.ToolDailyNote:
		return iconCalendar
	case agent.ToolCreateDoc:
		return iconFilePlus
	case agent.ToolEditDoc:
		return iconPencil
	case agent.ToolOrganizeDoc:
		switch card.Op {
		case "delete":
			return iconTrash
		case "pin", "unpin":
			return iconPin
		case "favorite", "unfavorite":
			return iconStar
		case "mkdir":
			return iconFolderPlus
		default:
			return iconFolder
		}
	case agent.ToolHistoryExport:
		if card.Action == "export.doc" || card.OutPath != "" {
			low := strings.ToLower(card.OutPath)
			switch {
			case strings.HasSuffix(low, ".pdf"):
				return iconFilePDF
			case strings.HasSuffix(low, ".mdz"):
				return iconFileArchive
			default:
				return iconDownload
			}
		}
		return iconHistory
	}
	if card.Path != "" {
		return fileIconGlyph(card.Path)
	}
	return iconSparkles
}

func qaActionCardFallbackTitle(card *qaActionCard) string {
	if card == nil {
		return i18n.T("已完成操作")
	}
	if card.Path != "" {
		return vault.Title(card.Path)
	}
	if card.OutPath != "" {
		return card.OutPath
	}
	return i18n.T("已完成操作")
}

func qaActionCardSubtitle(card *qaActionCard) string {
	if card == nil {
		return ""
	}
	target := strings.TrimSpace(card.Path)
	if target == "" {
		target = strings.TrimSpace(card.OutPath)
	}
	detail := strings.TrimSpace(card.Detail)
	switch {
	case target != "" && detail != "" && detail != target:
		return target + " · " + detail
	case detail != "":
		return detail
	default:
		return target
	}
}

func (a *App) qaStatus(spaceID string, turn *qaTurn) {
	if (turn.running || turn.revealing) && turn.displayAnswer() == "" && len(turn.steps) == 0 && turn.pendingApproval == nil {
		label := i18n.T("正在查找…")
		switch {
		case turn.retrying:
			label = i18n.T("正在重试")
		case turn.thinking:
			label = i18n.T("思考中…")
		}
		ui.Row().Key("working").Style(style.Gap(9), style.Padding(8, 11), style.Radius(11), style.Align(style.Center), style.Background(style.Palette.Text.Alpha(0.032)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.32))).
			Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Y(4), style.Opacity(0)), style.Exit(style.Collapse(true), style.Opacity(0)))).Children(func() {
			qaGhostAvatar(&turn.avatar, a.pointerPosition)
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.82))).Role(ui.RoleStatus)
			ui.Spacer()
			qaPulseDots(style.Palette.Accent)
		})
	}
	if turn.stopped {
		ui.Row().Key("stopped").Style(style.Gap(6), style.Align(style.Center), style.Padding(2, 0)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.Background(style.Palette.TextMuted.Alpha(0.55)))
			ui.Text(i18n.T("已停止")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
	}
	if turn.err != nil {
		ui.Column().Key("error").Style(style.Gap(8), style.Padding(10, 12), style.Radius(10), style.Background(style.Palette.Danger.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.22))).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
				ui.Icon(iconAlert).Style(style.FontSize(14), style.TextColor(style.Palette.Danger), style.Padding(2, 0, 0, 0))
				ui.Text(qaErrorText(turn.err)).Style(style.FontSize(13), style.LineHeight(1.45), style.TextColor(style.Palette.Danger), style.Shrink(1), style.MinWidth(0)).Selectable()
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.button("retry", i18n.T("重试"), sbtnSecondary, false).OnClick(func() {
					a.retryQA(spaceID, turn)
				})
				if a.qaReady() != nil {
					a.button("setup", i18n.T("设置模型…"), sbtnSecondary, false).OnClick(func() {
						a.openSettings(tabAI)
					})
				}
			})
		})
	}
}

// qaPulseDots renders three softly breathing dots during live agent work,
// falling back to a static ellipsis when ReduceMotion is enabled.
func qaPulseDots(color style.Color) {
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		return
	}
	phase := ui.Loop(1366*time.Millisecond, ui.Linear)
	ui.Row().Key("dots").Style(style.Gap(3), style.Align(style.Center)).Children(func() {
		for i := range 3 {
			wave := func() float32 { return .5 + .5*float32(math.Sin(float64(phase.Get())*2*math.Pi-float64(i)*.65)) }
			ui.Box().Key(i).Style(style.Width(3.5), style.Height(3.5), style.Radius(2), style.Background(func() style.Color { return color.Alpha(.25 + .65*wave()) }), style.Y(func() float32 { return -1.4 * wave() }))
		}
	})
}

// liveStepHeadline describes what the agent is actively doing in the header.
func (t *qaTurn) liveStepHeadline() string {
	if t.retrying {
		return i18n.T("正在重试")
	}
	if t.pendingApproval != nil && !t.pendingApproval.resolved {
		return i18n.T("等待确认…")
	}
	for i := len(t.steps) - 1; i >= 0; i-- {
		st := t.steps[i]
		if !st.done {
			m := assistantStepMeta(st.call)
			if m.subject != "" {
				return m.active + " " + m.subject
			}
			return m.active
		}
	}
	if t.thinking {
		return i18n.T("思考中…")
	}
	return i18n.T("正在查找…")
}

// consultedTitles returns up to 3 distinct document titles inspected or modified in steps.
func (t *qaTurn) consultedTitles() []string {
	var out []string
	seen := map[string]bool{}
	for _, st := range t.steps {
		m := assistantStepMeta(st.call)
		if m.docPath == "" || m.subject == "" {
			continue
		}
		key := strings.ToLower(m.docPath)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m.subject)
		if len(out) == 3 {
			break
		}
	}
	return out
}

func isAssistantMutatingTool(name string) bool {
	switch name {
	case agent.ToolCreateDoc,
		agent.ToolEditDoc,
		agent.ToolOrganizeDoc,
		agent.ToolDailyNote,
		agent.ToolManageTasks,
		agent.ToolDocProperties,
		agent.ToolWriteWhiteboard,
		agent.ToolManageDatabase,
		agent.ToolHistoryExport:
		return true
	}
	return false
}

// qaSteps renders the unified Agent Exploration Card: live Ghost + active
// headline while exploring, compact docIcon-badged summary once answering,
// and a smoothly collapsible vertical timeline of interactive steps.
func (a *App) qaSteps(spaceID string, turn *qaTurn) {
	c := ui.Current()
	t := c.Theme()
	waiting := (turn.running || turn.revealing) && turn.displayAnswer() == ""
	open := turn.stepsOpen()

	reads := 0
	actions := 0
	for _, st := range turn.steps {
		switch {
		case st.call.Name == agent.ToolRead || st.call.Name == agent.ToolReadImage:
			reads++
		case isAssistantMutatingTool(st.call.Name):
			actions++
		}
	}

	borderCol := style.Palette.Border.Alpha(0.34)
	if waiting {
		borderCol = style.Palette.Accent.Alpha(0.24)
	}

	card := ui.Column().Key("steps").Style(style.Radius(11), style.Background(style.Palette.Text.Alpha(0.032)), style.BorderWidth(1), style.BorderColor(borderCol), style.Overflow(style.Clip)).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Size: true, Opacity: true, Pose: true}), style.Enter(style.Y(4), style.Opacity(0))))

	card.Children(func() {
		if waiting {
			ui.Column().Key("live-banner").
				Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Collapse(true), style.Opacity(0)), style.Exit(style.Collapse(true), style.Opacity(0)))).Children(func() {
				ui.Row().Key("live-row").Style(style.Gap(8), style.Padding(7, 10), style.Align(style.Center), style.Background(style.Palette.Accent.Alpha(0.05))).Children(func() {
					qaGhostAvatar(&turn.avatar, a.pointerPosition)
					ui.Text(func() string { a.watchModel(); return turn.liveStepHeadline() }).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(style.Palette.Text.Alpha(0.88)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Role(ui.RoleStatus)
					ui.Spacer()
					qaPulseDots(style.Palette.Accent)
				})
				ui.Box().Style(style.Height(1), style.Background(separator(t)))
			})
		}

		head := ui.Row().Key("steps-head").Style(style.Gap(8), style.Padding(7, 10), style.MinHeight(32), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("查找过程"))
		head.Style(style.Hover(style.Background(hoverFill(t).Alpha(0.65))))
		head.Children(func() {
			titles := turn.consultedTitles()
			if len(titles) > 0 {
				ui.Row().Key("doc-stack").Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					for idx, title := range titles {
						ui.Box().Key(idx).Children(func() { docIcon(title, 15) })
					}
				})
			} else {
				ui.Box().Key("search-badge").Style(style.Width(17), style.Height(17)).Style(style.Radius(5), style.Background(style.Palette.Accent.Alpha(0.12)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(iconSparkles).Style(style.FontSize(10.5), style.TextColor(style.Palette.Accent))
				})
			}
			summary := fmt.Sprintf(i18n.T("查找了 %d 步 · 阅读 %d 处"), len(turn.steps), reads)
			if actions > 0 {
				summary = fmt.Sprintf(i18n.T("执行了 %d 步 · 操作 %d 处"), len(turn.steps), actions)
			}
			ui.Text(summary).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.82)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Spacer()
			rot := float32(0)
			if open {
				rot = 90
			}
			ui.Box().Key("chev").Style(style.Width(16), style.Height(16)).Style(style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
				Style(style.Pose(style.Transform{Rotate: rot}), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true})).Children(func() {
				ui.Icon(iconChevronRight).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
		head.OnClick(func() {
			if list := a.qaSession(spaceID).list; !open && list != nil {
				// Keep the heading under the pointer as its details unfold.
				list.HoldPlace()
			}
			turn.expanded = !open
			turn.userToggled = true
			a.modelChanged()
		})

		if !open {
			return
		}

		ui.Column().Key("steps-body").
			Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Collapse(true), style.Y(-4), style.Opacity(0)), style.Exit(style.Collapse(true), style.Y(-4), style.Opacity(0)))).Children(func() {
			ui.Box().Style(style.Height(1), style.Background(separator(t)))
			ui.Column().Key("timeline").Style(style.Padding(6, 8, 7, 10)).Children(func() {
				for i, st := range turn.steps {
					type step struct {
						result       string
						done, failed bool
					}
					ui.DynamicOn(func() step { a.watchModel(); return step{st.result, st.done, st.failed} }, func(step) { a.qaStepItem(spaceID, st, i, len(turn.steps)) })
				}
			})
		})
	})
}

func (a *App) qaStepItem(spaceID string, st *qaStep, index, total int) {
	c := ui.Current()
	t := c.Theme()
	meta := assistantStepMeta(st.call)
	hits := st.ensureHits()
	canJump := meta.docPath != "" && !st.failed
	canExpand := meta.docPath == "" && len(hits) > 0
	interactive := canJump || canExpand

	ui.Row().Key(fmt.Sprintf("step-%d", index)).Style(style.Gap(8), style.Align(style.Stretch)).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Collapse(true), style.Y(-3), style.Opacity(0)))).Children(func() {
		// Left timeline rail + circular step node.
		ui.Column().Key("rail").Style(style.Width(18), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			topAlpha := float32(0.55)
			if index == 0 {
				topAlpha = 0
			}
			ui.Box().Style(style.Width(1.5), style.Height(5), style.Background(style.Palette.Border.Alpha(topAlpha)))
			qaStepNode(st, meta)
			botAlpha := float32(0.55)
			if index == total-1 {
				botAlpha = 0
			}
			ui.Box().Style(style.Width(1.5), style.Grow(1), style.MinHeight(5), style.Background(style.Palette.Border.Alpha(botAlpha)))
		})

		// Right step body + optional inline hit preview drawer.
		ui.Column().Key("main").Style(style.Grow(1), style.MinWidth(0), style.Padding(1, 0, 2, 0)).Children(func() {
			row := ui.Row().Key("bar").Style(style.Gap(5), style.Padding(4, 6), style.Radius(7), style.MinHeight(24), style.Align(style.Center))
			if interactive {
				row.Style(style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
					Label(strings.TrimSpace(meta.verb + " " + meta.subject))
				row.Style(style.Hover(style.Background(hoverFill(t))))
			}
			hovered := hoverState(row)
			row.Children(func() {
				verbInk := style.Palette.TextMuted
				subjInk := style.Palette.Text.Alpha(0.86)
				if st.failed {
					verbInk, subjInk = style.Palette.Danger, style.Palette.Danger
				}
				ui.Text(meta.verb).Style(style.FontSize(11.5), style.TextColor(verbInk), style.NoWrap(true), style.NoShrink(true))
				if meta.subject != "" {
					ui.Text(docName(meta.subject)).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(subjInk), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(meta.subject)
				}
				if meta.scope != "" {
					ui.Box().Key("scope").Style(style.Padding(1, 5), style.Radius(4), style.Background(style.Palette.Text.Alpha(0.055)), style.Shrink(2), style.MinWidth(0), style.MaxWidth(96), style.Overflow(style.Clip)).Children(func() {
						ui.Text(meta.scope).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(meta.scope)
					})
				}
				ui.Spacer()
				if r := assistantStepResult(st); r != "" {
					resInk := style.Palette.TextMuted
					resBg := style.Color{}
					if st.failed {
						resInk = style.Palette.Danger
						resBg = style.Palette.Danger.Alpha(0.10)
					} else if !strings.HasPrefix(st.result, "No ") && (st.call.Name == agent.ToolSearch || st.call.Name == agent.ToolGrep) {
						resInk = style.Palette.Accent
						resBg = style.Palette.Accent.Alpha(0.10)
					}
					ui.Box().Key("res").Style(style.Padding(1, 6), style.Radius(5), style.Background(resBg), style.NoShrink(true)).Children(func() {
						ui.Text(r).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(resInk), style.NoWrap(true))
					})
				}
				if canExpand {
					rot := func() style.Transform {
						a.watchModel()
						if st.open {
							return style.Transform{Rotate: 90}
						}
						return style.Transform{}
					}
					ui.Box().Key("hit-chev").Style(style.Width(13), style.Height(13)).Style(style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
						Style(style.Pose(rot), ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true})).Children(func() {
						ui.Icon(iconChevronRight).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
					})
				} else if canJump {
					ui.Show(hovered.Get, func() {
						ui.Icon(iconArrowUpRight).Style(style.FontSize(11), style.TextColor(style.Palette.Accent), style.NoShrink(true))
					})
				}
			})

			row.OnClick(func() {
				switch {
				case canJump:
					a.openCitation(spaceID, agent.Citation{Path: meta.docPath, From: meta.from, To: meta.to})
				case canExpand:
					st.open = !st.open
					a.modelChanged()
				}
			})

			ui.Show(func() bool { a.watchModel(); return canExpand && st.open }, func() {
				ui.Column().Key("hits").Style(style.Gap(2), style.Padding(3, 2, 4, 4)).
					Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Collapse(true), style.Y(-3), style.Opacity(0)), style.Exit(style.Collapse(true), style.Y(-3), style.Opacity(0)))).Children(func() {
					for hi, h := range hits {
						hRow := ui.Column().Key(hi).Style(style.Gap(2), style.Padding(4, 7), style.Radius(6), style.Background(style.Palette.Text.Alpha(0.028)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleLink).Label(h.head)
						hRow.Style(style.Hover(style.Background(hoverFill(t))))
						hRow.Children(func() {
							iconTitle := h.head
							if h.path != "" {
								iconTitle = vault.Title(h.path)
							}
							ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
								fileIcon(h.path, iconTitle, 13)
								ui.Text(docName(h.head)).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text.Alpha(0.84)), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
								ui.Spacer()
								if h.loc != "" {
									ui.Text(h.loc).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.NoWrap(true), style.NoShrink(true))
								}
							})
							if h.text != "" {
								ui.Text(h.text).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Padding(0, 0, 0, 18))
							}
						})
						hRow.OnClick(func() {
							if h.path != "" {
								a.openCitation(spaceID, agent.Citation{Path: h.path, From: max(h.line, 1), To: max(h.line, 1)})
							}
						})
					}
				})
			})
		})
	})
}

func qaStepNode(st *qaStep, meta qaStepMeta) {
	switch {
	case !st.done:
		ui.Box().Key("spin").Style(style.Width(18), style.Height(18)).Style(style.Radius(9), style.Background(style.Palette.Accent.Alpha(0.13)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Spinner().Style(style.Width(11), style.Height(11))
		})
	case st.failed:
		ui.Box().Key("err").Style(style.Width(18), style.Height(18)).Style(style.Radius(9), style.Background(style.Palette.Danger.Alpha(0.13)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(iconAlert).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
		})
	case meta.docPath != "" && st.call.Name == agent.ToolRead:
		ui.Box().Key("doc").Style(style.Width(18), style.Height(18)).Style(style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			fileIcon(meta.docPath, meta.subject, 16)
		})
	case st.call.Name == agent.ToolSearch:
		ui.Box().Key("spark").Style(style.Width(18), style.Height(18)).Style(style.Radius(9), style.Background(style.Palette.Accent.Alpha(0.12)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(iconSparkles).Style(style.FontSize(11), style.TextColor(style.Palette.Accent))
		})
	default:
		icon := qaStepToolIcon(st.call)
		bg := style.Palette.Text.Alpha(0.06)
		ink := style.Palette.TextMuted
		if isAssistantMutatingTool(st.call.Name) {
			bg = style.Palette.Accent.Alpha(0.11)
			ink = style.Palette.Accent
		}
		ui.Box().Key("ic").Style(style.Width(18), style.Height(18)).Style(style.Radius(9), style.Background(bg), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(10.5), style.TextColor(ink))
		})
	}
}

func qaStepToolIcon(call agent.ToolCall) *ui.SVG {
	var args struct {
		Op string `json:"op"`
	}
	_ = json.Unmarshal([]byte(call.Args), &args)
	switch call.Name {
	case agent.ToolGlob:
		return iconFolder
	case agent.ToolReadImage:
		return iconImage
	case agent.ToolOutline:
		return iconListTree
	case agent.ToolLinks:
		return iconLink
	case agent.ToolCreateDoc:
		return iconFilePlus
	case agent.ToolEditDoc:
		return iconPencil
	case agent.ToolOrganizeDoc:
		switch args.Op {
		case "delete":
			return iconTrash
		case "pin", "unpin":
			return iconPin
		case "favorite", "unfavorite":
			return iconStar
		case "mkdir":
			return iconFolderPlus
		default:
			return iconFolder
		}
	case agent.ToolDailyNote:
		return iconCalendar
	case agent.ToolManageTasks:
		return iconListTodo
	case agent.ToolSpaceGraph:
		if args.Op == "tags" {
			return iconHash
		}
		return iconLink
	case agent.ToolDocProperties:
		return iconSliders
	case agent.ToolWriteWhiteboard:
		return iconWhiteboard
	case agent.ToolManageDatabase:
		return iconDatabase
	case agent.ToolHistoryExport:
		switch args.Op {
		case "export":
			return iconDownload
		case "template_list", "template_read":
			return iconLayoutTemplate
		default:
			return iconHistory
		}
	default:
		return iconSearch
	}
}

// assistantStepMeta localizes the 10 assistant action tools cleanly and
// falls back to stepMeta for the 6 read-only space exploration tools.
func assistantStepMeta(call agent.ToolCall) qaStepMeta {
	var args struct {
		Op      string `json:"op"`
		Mode    string `json:"mode"`
		Path    string `json:"path"`
		Title   string `json:"title"`
		Name    string `json:"name"`
		Query   string `json:"query"`
		Tag     string `json:"tag"`
		Heading string `json:"heading"`
		Status  string `json:"status"`
		Format  string `json:"format"`
		Target  string `json:"target"`
		To      string `json:"to"`
		Line    int    `json:"line"`
	}
	_ = json.Unmarshal([]byte(call.Args), &args)

	docSubject := func() string {
		if args.Path != "" {
			return vault.Title(args.Path)
		}
		if args.Title != "" {
			return args.Title
		}
		if args.Name != "" {
			return args.Name
		}
		return ""
	}

	switch call.Name {
	case agent.ToolCreateDoc:
		return qaStepMeta{
			verb:    i18n.T("新建文档"),
			active:  i18n.T("正在新建文档"),
			subject: docSubject(),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolEditDoc:
		verb, active := i18n.T("编辑文档"), i18n.T("正在编辑文档")
		mode := args.Op
		if mode == "" {
			mode = args.Mode
		}
		switch mode {
		case "append":
			verb, active = i18n.T("追加内容"), i18n.T("正在追加内容")
		case "prepend":
			verb, active = i18n.T("写入开头"), i18n.T("正在写入开头")
		case "patch":
			verb, active = i18n.T("局部修改"), i18n.T("正在修改文档")
		case "frontmatter":
			verb, active = i18n.T("更新属性"), i18n.T("正在更新属性")
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: docSubject(),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolOrganizeDoc:
		verb, active := i18n.T("整理文档"), i18n.T("正在整理文档")
		jumpPath := args.Path
		switch args.Op {
		case "open":
			verb, active = i18n.T("打开文档"), i18n.T("正在打开文档")
		case "mkdir":
			verb, active = i18n.T("新建文件夹"), i18n.T("正在新建文件夹")
			jumpPath = ""
		case "rename":
			verb, active = i18n.T("重命名"), i18n.T("正在重命名")
		case "move":
			verb, active = i18n.T("移动文档"), i18n.T("正在移动文档")
		case "pin":
			verb, active = i18n.T("置顶文档"), i18n.T("正在置顶")
		case "unpin":
			verb, active = i18n.T("取消置顶"), i18n.T("正在取消置顶")
		case "favorite":
			verb, active = i18n.T("收藏文档"), i18n.T("正在收藏")
		case "unfavorite":
			verb, active = i18n.T("取消收藏"), i18n.T("正在取消收藏")
		case "delete":
			verb, active = i18n.T("删除文档"), i18n.T("正在删除文档")
			jumpPath = ""
		}
		sub := docSubject()
		if sub == "" {
			if args.Target != "" {
				sub = args.Target
			} else if args.To != "" {
				sub = args.To
			}
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: sub,
			scope:   docFolderBreadcrumb(args.Path),
			docPath: jumpPath,
			from:    1,
			to:      1,
		}
	case agent.ToolDailyNote:
		verb, active := i18n.T("今日笔记"), i18n.T("正在查看今日笔记")
		switch args.Op {
		case "read":
			verb, active = i18n.T("阅读日记"), i18n.T("正在阅读今日笔记")
		case "append":
			verb, active = i18n.T("追加日记"), i18n.T("正在写入今日笔记")
		case "prepend":
			verb, active = i18n.T("写入日记"), i18n.T("正在写入今日笔记")
		}
		sub := args.Heading
		if sub == "" {
			sub = i18n.T("今日")
		}
		return qaStepMeta{verb: verb, active: active, subject: sub}
	case agent.ToolManageTasks:
		verb, active := i18n.T("查看任务"), i18n.T("正在查看待办任务")
		if args.Op == "update" {
			verb, active = i18n.T("更新任务"), i18n.T("正在更新待办任务")
		}
		sub := docSubject()
		if sub == "" && args.Query != "" {
			sub = "“" + args.Query + "”"
		}
		if sub == "" {
			sub = i18n.T("空间待办")
		}
		scope := ""
		switch {
		case args.Line > 0:
			scope = humanLines(args.Line, args.Line)
		case args.Status == "todo":
			scope = i18n.T("未完成")
		case args.Status == "done":
			scope = i18n.T("已完成")
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: sub,
			scope:   scope,
			docPath: args.Path,
			from:    max(args.Line, 1),
			to:      max(args.Line, 1),
		}
	case agent.ToolSpaceGraph:
		verb, active := i18n.T("空间图谱"), i18n.T("正在分析空间图谱")
		switch args.Op {
		case "tags":
			verb, active = i18n.T("查看标签"), i18n.T("正在查看空间标签")
		case "backlinks":
			verb, active = i18n.T("反向链接"), i18n.T("正在查找反向链接")
		case "unresolved":
			verb, active = i18n.T("未解析双链"), i18n.T("正在检查未解析双链")
		case "orphans":
			verb, active = i18n.T("孤立笔记"), i18n.T("正在查找孤立笔记")
		case "deadends":
			verb, active = i18n.T("无出链笔记"), i18n.T("正在查找无出链笔记")
		}
		sub := docSubject()
		if sub == "" && args.Tag != "" {
			sub = "#" + strings.TrimPrefix(args.Tag, "#")
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: sub,
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolDocProperties:
		verb, active := i18n.T("文档属性"), i18n.T("正在查看文档属性")
		switch args.Op {
		case "read":
			verb, active = i18n.T("读取属性"), i18n.T("正在读取文档属性")
		case "set":
			verb, active = i18n.T("设置属性"), i18n.T("正在设置文档属性")
		case "remove":
			verb, active = i18n.T("移除属性"), i18n.T("正在移除文档属性")
		case "aliases":
			verb, active = i18n.T("查看别名"), i18n.T("正在查看文档别名")
		}
		sub := vault.Title(args.Path)
		scope := args.Name
		if sub == "" {
			sub = args.Name
			scope = ""
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: sub,
			scope:   scope,
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolWriteWhiteboard:
		return qaStepMeta{
			verb:    i18n.T("绘制白板"),
			active:  i18n.T("正在绘制白板"),
			subject: docSubject(),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolManageDatabase:
		verb, active := i18n.T("管理数据库"), i18n.T("正在操作数据库")
		switch args.Op {
		case "query", "list":
			verb, active = i18n.T("查询数据库"), i18n.T("正在查询数据库")
		case "add_record", "create_record":
			verb, active = i18n.T("新增记录"), i18n.T("正在新增数据库记录")
		case "update_record":
			verb, active = i18n.T("更新记录"), i18n.T("正在更新数据库记录")
		case "delete_record":
			verb, active = i18n.T("删除记录"), i18n.T("正在删除数据库记录")
		case "add_property", "update_property", "delete_property":
			verb, active = i18n.T("调整字段"), i18n.T("正在调整数据库字段")
		case "add_view", "update_view", "delete_view":
			verb, active = i18n.T("调整视图"), i18n.T("正在调整数据库视图")
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: docSubject(),
			scope:   docFolderBreadcrumb(args.Path),
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	case agent.ToolHistoryExport:
		verb, active := i18n.T("历史与导出"), i18n.T("正在处理历史与导出")
		switch args.Op {
		case "history_list":
			verb, active = i18n.T("版本历史"), i18n.T("正在查看版本历史")
		case "history_read":
			verb, active = i18n.T("读取历史"), i18n.T("正在读取历史版本")
		case "history_diff":
			verb, active = i18n.T("对比版本"), i18n.T("正在对比历史版本")
		case "history_restore":
			verb, active = i18n.T("恢复版本"), i18n.T("正在恢复历史版本")
		case "template_list":
			verb, active = i18n.T("查看模板"), i18n.T("正在查看空间模板")
		case "template_read":
			verb, active = i18n.T("读取模板"), i18n.T("正在读取模板")
		case "export":
			verb, active = i18n.T("导出文档"), i18n.T("正在导出文档")
		}
		scope := ""
		if args.Op == "export" && args.Format != "" {
			scope = strings.ToUpper(args.Format)
		} else {
			scope = docFolderBreadcrumb(args.Path)
		}
		return qaStepMeta{
			verb:    verb,
			active:  active,
			subject: docSubject(),
			scope:   scope,
			docPath: args.Path,
			from:    1,
			to:      1,
		}
	}
	return stepMeta(call)
}

func assistantStepResult(st *qaStep) string {
	if r := stepResult(st); r != "" {
		return r
	}
	if !st.done || st.failed {
		return ""
	}
	if strings.HasPrefix(st.result, "User declined") {
		return i18n.T("已拒绝")
	}
	switch st.call.Name {
	case agent.ToolCreateDoc:
		return i18n.T("已创建")
	case agent.ToolEditDoc:
		return i18n.T("已修改")
	case agent.ToolWriteWhiteboard:
		return i18n.T("已绘制")
	case agent.ToolOrganizeDoc, agent.ToolDailyNote, agent.ToolManageTasks,
		agent.ToolDocProperties, agent.ToolManageDatabase, agent.ToolHistoryExport:
		return i18n.T("已完成")
	}
	return ""
}
