package app

import (
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Historical conversations drawer and delete confirmation modal for the
// Assistant panel, modeled on Petrichor's AssistantHistory sidebar:
// frosted left-side drawer overlaying qa-card with a dimmed right-edge scrim,
// inline search, pinned + recency buckets, single-line session rows, and
// hover-revealed pin / delete actions.

const (
	qaHistoryDrawerWidth    = float32(236)
	qaHistoryDrawerMinWidth = float32(188)
)

func (a *App) clearQAHistoryDeletePrompt() {
	a.qa.historyDeleteSpace = ""
	a.qa.historyDeleteID = ""
	a.qa.historyDeleteTitle = ""
}

func qaHistoryIconButton(key string, icon *ui.SVG, label, tip string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	b := ui.Box().Key(key).Style(style.Width(26), style.Height(26)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
		Label(label).Tooltip(tip)
	ink := hoverValue(hoverState(b), style.Palette.Text.Alpha(0.68), style.Palette.Text)
	b.Style(style.Hover(style.Background(hoverFill(t))))
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), style.TextColor(ink))
	})
	return b
}

// qaHistoryDrawer renders the in-card historical conversations drawer and its
// click-outside scrim inside qa-card.
func (a *App) qaHistoryDrawer(spaceID string, s *qaSession) {
	c := ui.Current()
	if !a.qa.historyOpen || strings.TrimSpace(spaceID) == "" {
		return
	}
	t := c.Theme()
	col := previewColors(t, a.look)

	drawerW := qaHistoryDrawerWidth
	if cardW := s.preview.panelRect.W; cardW > 0 {
		drawerW = min(qaHistoryDrawerWidth, max(qaHistoryDrawerMinWidth, cardW-36))
		if cardW > 140 && drawerW > cardW-24 {
			drawerW = cardW - 24
		}
	}

	scrim := ui.Box().Key("qa-history-scrim").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0), style.ZIndex(10), style.Background(modalScrim(a.look.Dark || t.Dark)), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("关闭历史对话"))

	if !c.Preferences().ReduceMotion {
		scrim.Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 170 * time.Millisecond, ExitEase: ui.EaseIn, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0))))
	}
	scrim.OnClick(func() {
		a.closeQAHistory()
	})

	drawer := ui.Column().Key("qa-history-drawer").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(drawerW), style.ZIndex(11), style.Background(col.fill.Alpha(0.96)), style.BorderColor(separator(t)), style.Shadow(style.BoxShadow{X: 6, Y: 0, Blur: 24, Spread: 0, Color: col.shadow}), style.Overflow(style.Clip), style.BorderWidth(0, 1, 0, 0)).
		Role(ui.RoleGroup).Label(i18n.T("历史对话"))
	drawer.Focusable().AutoFocus().OnShortcut(0, ui.KeyEscape, func() {
		if a.qa.historySearchOpen {
			a.qa.historySearchOpen = false
			a.qa.historyQuery = ""
		} else {
			a.closeQAHistory()
		}
		a.modelChanged()
	})
	if !c.Preferences().ReduceMotion {
		drawerSpring := ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.02}}
		drawer.Style(style.Of(ui.Animate(&ui.Transition{Animation: drawerSpring, ExitDuration: 180 * time.Millisecond, ExitEase: ui.EaseIn, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.TranslatePercent(-100, 0), style.Opacity(0.85)), style.Exit(style.TranslatePercent(-100, 0), style.Opacity(0.6))))
	}

	drawer.Children(func() {
		ui.Column().Key("qa-history-inner").Style(style.Grow(1), style.MinHeight(0), style.Padding(10, 8, 8, 8), style.Gap(6)).Children(func() {
			// Top header bar (32 DIP): switches cleanly between title+actions and inline search.
			ui.DynamicOn(func() bool { a.watchModel(); return a.qa.historySearchOpen }, func(searching bool) {
				if searching {
					bar := ui.Row().Key("qa-history-search-bar").Style(style.Height(32), style.Padding(0, 2, 0, 8), style.Gap(4), style.Radius(8), style.Align(style.Center), style.Background(field(t)), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.45)))
					bar.Children(func() {
						ui.Icon(iconSearch).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
						in := a.textInput(&a.qa.historyQuery).Placeholder(i18n.T("搜索对话"))
						in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).FocusRing(false).Label(i18n.T("搜索对话")).AutoFocus()
						a.trackQAInputFocus(in.Element)
						if in.Focused() {
							bar.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.55)))
						}
						in.OnShortcut(0, ui.KeyEscape, func() {
							a.qa.historySearchOpen = false
							a.qa.historyQuery = ""
						})
						qaHistoryIconButton("qa-history-search-close", iconX, i18n.T("关闭搜索"), i18n.T("关闭搜索")).OnClick(func() {
							a.qa.historySearchOpen = false
							a.qa.historyQuery = ""
						})
					})
				} else {
					ui.Row().Key("qa-history-head").Style(style.Height(32), style.Padding(0, 2, 0, 6), style.Gap(2), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("历史对话")).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(col.title), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						ui.Spacer()
						qaHistoryIconButton("qa-history-new", iconNewChat, i18n.T("新对话"), i18n.T("新对话")).OnClick(func() {
							a.newQASession(spaceID)
						})
						qaHistoryIconButton("qa-history-search", iconSearch, i18n.T("搜索对话"), i18n.T("搜索对话")).OnClick(func() {
							a.qa.historySearchOpen = true
						})
						qaHistoryIconButton("qa-history-close", iconX, i18n.T("关闭"), i18n.T("关闭")).OnClick(func() {
							a.closeQAHistory()
						})
					})
				}

			})
			ui.Box().Style(style.Height(1), style.Background(separator(t)))

			list := ui.NewMemoFunc(func() []agent.SessionSummary { a.watchModel(); return slices.Clone(a.qaSessionList(spaceID)) }, slices.Equal)
			ui.ScrollView().Key("qa-history-scroll-"+spaceID).Style(style.Grow(1), style.MinHeight(0), style.Padding(2, 0, 6, 0), style.Gap(2)).Children(func() {
				query := ui.NewMemo(func() string { a.watchModel(); return a.qa.historyQuery })
				ui.Dynamic(func() {
					buckets := qaHistoryBuckets(list.Get(), c.Now(), query.Get())
					if len(buckets) == 0 {
						msg := i18n.T("还没有历史对话，从新对话开始吧")
						if strings.TrimSpace(a.qa.historyQuery) != "" {
							msg = i18n.T("没有匹配的对话")
						}
						ui.Column().Key("qa-history-empty").Style(style.Padding(24, 10), style.Align(style.Center)).Children(func() {
							ui.Text(msg).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
						})
						return
					}

					for bi, bucket := range buckets {
						topPad := float32(2)
						if bi > 0 {
							topPad = 8
						}
						ui.Column().Key("bucket-"+bucket.Key).Style(style.Padding(topPad, 0, 0, 0), style.Gap(2)).Children(func() {
							ui.Text(bucket.Label).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Padding(2, 8, 2, 8), style.NoWrap(true))
							for _, item := range bucket.Sessions {
								a.qaHistoryRow(spaceID, s, item, col)
							}
						})
					}
				})
			})
		})
	})
}

func (a *App) qaHistoryRow(spaceID string, s *qaSession, item agent.SessionSummary, col previewLook) {
	c := ui.Current()
	t := c.Theme()
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = i18n.T("新对话")
	}
	active := s != nil && s.id != "" && item.SessionID == s.id

	row := ui.Row().Key("sess-"+item.SessionID).Style(style.Height(32), style.Radius(8), style.Align(style.Center), style.Padding(0, 4, 0, 8), style.Gap(2))
	// Suppress row hover actions while the delete confirmation modal is open
	// so the modal's "删除对话" button is unambiguous and the background stays calm.
	over := hoverState(row)
	rowHovered := func() bool { a.watchModel(); return over.Get() && a.qa.historyDeleteID == "" }

	ink := style.Palette.Text.Alpha(0.80)
	weight := 400
	switch {
	case active:
		row.Style(style.Background(glassHover(t))).Style(style.BorderWidth(1), style.BorderColor(col.hairline))
		ink = col.title
		weight = 500
	default:
		row.Style(style.Background(func() style.Color {
			if rowHovered() {
				return hoverFill(t)
			}
			return style.Transparent
		}))
	}

	row.Children(func() {
		openBtn := ui.Row().Key("open").Style(style.Grow(1), style.MinWidth(0), style.Height(32), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(title).AccessSelected(active)
		openBtn.Children(func() {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(func() style.Color {
				if rowHovered() {
					return col.title
				}
				return ink
			}), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		openBtn.OnClick(func() {
			a.switchQASession(spaceID, item.SessionID)
		})

		ui.Show(func() bool { return item.Pinned || rowHovered() }, func() {
			pinLabel := i18n.T("置顶对话")
			if item.Pinned {
				pinLabel = i18n.T("取消置顶")
			}
			pinBtn := ui.Box().Key("pin").Style(style.Width(24), style.Height(24)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
				Label(pinLabel).Tooltip(pinLabel)
			pinInk := style.Palette.TextMuted
			if item.Pinned {
				pinInk = style.Palette.Accent.Alpha(0.85)
			}
			pinHot := style.Palette.Text
			if item.Pinned {
				pinHot = style.Palette.Accent
			}
			pinColor := hoverValue(hoverState(pinBtn), pinInk, pinHot)
			pinBtn.Style(style.Hover(style.Background(hoverFill(t))))
			pinBtn.Children(func() {
				ui.Icon(iconPin).Style(style.FontSize(12.5), style.TextColor(pinColor))
			})
			pinBtn.OnClick(func() {
				a.togglePinQASession(spaceID, item.SessionID)
			})
		})

		ui.Show(rowHovered, func() {
			delLabel := i18n.T("删除对话")
			delBtn := ui.Box().Key("del").Style(style.Width(24), style.Height(24)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
				Label(delLabel).Tooltip(delLabel)
			delInk := hoverValue(hoverState(delBtn), style.Palette.TextMuted, style.Palette.Danger)
			delBtn.Style(style.Hover(style.Background(style.Palette.Danger.Alpha(0.10))))
			delBtn.Children(func() {
				ui.Icon(iconTrash).Style(style.FontSize(12.5), style.TextColor(delInk))
			})
			delBtn.OnClick(func() {
				a.qa.historyDeleteSpace = spaceID
				a.qa.historyDeleteID = item.SessionID
				a.qa.historyDeleteTitle = title
			})
		})
	})
}

// qaHistoryDeleteModal confirms permanent deletion of a historical session
// using the app's unified spaceModal and button primitives.
func (a *App) qaHistoryDeleteModal() {
	if a.qa.historyDeleteID == "" || a.qa.historyDeleteSpace == "" {
		return
	}
	spaceID := a.qa.historyDeleteSpace
	sessionID := a.qa.historyDeleteID
	title := strings.TrimSpace(a.qa.historyDeleteTitle)
	if title == "" {
		title = i18n.T("新对话")
	}
	open := a.qa.historyDeleteID != ""
	a.spaceModalWithDismiss("qa-history-delete-modal", &open, func() { a.clearQAHistoryDeletePrompt() }, func(t *ui.Theme) {
		ui.Column().Key("qa-history-delete-body").Style(style.Width(360), style.Gap(14)).Children(func() {
			ui.Column().Style(style.Gap(6)).Children(func() {
				ui.Text(i18n.T("删除对话？")).Style(style.FontSize(16), style.FontWeight(600))
				ui.Textf(i18n.T("确定要永久删除「%s」吗？此操作无法撤销。"), title).
					Style(style.FontSize(13), style.LineHeight(1.5), style.TextColor(t.TextMuted))
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spacer()
				a.button("qa-del-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
					a.clearQAHistoryDeletePrompt()
				})
				a.button("qa-del-confirm", i18n.T("删除对话"), sbtnDanger, false).OnClick(func() {
					a.deleteQASession(spaceID, sessionID)
				})
			})
		})
	})
}
