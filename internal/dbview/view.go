package dbview

import (
	"fmt"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// View renders the complete database workspace (header, view tabs, toolbar,
// bulk bar, and active view body) inside c.
func View(st *State, opts Options) {
	c := ui.Current()
	if st == nil || st.Store == nil {
		return
	}
	var revision *ui.Signal[uint64]
	initial, cancel := st.Store.ObserveRevision(func(next uint64) {
		c.Post(func() { revision.Set(next) })
	})
	revision = ui.NewSignal(initial)
	ui.OnCleanup(cancel)
	root := ui.Column().Key("db-root").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(func() s.Color { return paletteOf(c.Theme()).Paper })).Focusable().Role(ui.RoleMain).Ref(&st.RootHandle)
	if st.focusPending {
		st.focusPending = false
		root.Focus()
	}
	ui.Effect(func() { st.Motion.beginFrame() })

	// Global database undo / redo / escape handling.
	root.OnKey(func(k ui.KeyEvent) bool {
		if c.FocusTakesText() {
			return false
		}
		switch {
		case k.Mods == ui.Cmd && k.Key == ui.KeyZ:
			if !opts.ReadOnly {
				if paths, ok := st.Store.Undo(); ok && opts.OnChanged != nil {
					opts.OnChanged(paths)
				}
			}
		case k.Mods == ui.Cmd|ui.Shift && k.Key == ui.KeyZ:
			if !opts.ReadOnly {
				if paths, ok := st.Store.Redo(); ok && opts.OnChanged != nil {
					opts.OnChanged(paths)
				}
			}
		case k.Mods == 0 && k.Key == ui.KeyEscape:
			switch {
			case st.TimelineDragActive:
				st.TimelineDragActive = false
			case st.Editing.Peek() || st.EditPopoverOpen.Peek():
				st.CancelEdit()
			case st.FilterOpen.Peek() || st.SortOpen.Peek() || st.GroupOpen.Peek() || st.PropsOpen.Peek() || st.LayoutOpen.Peek() || st.NewViewOpen.Peek() || st.AddPropOpen.Peek() || st.ColorRulesOpen.Peek() || st.TemplatesOpen.Peek() || st.EditPropOpen.Peek() || st.AddingGroup.Peek() || st.CalendarOverflowOpen.Peek():
				st.CloseToolbarPopovers()
			case len(st.SelectedIDs) > 0:
				st.ClearSelection()
			}
		default:
			return false
		}
		return true
	})

	type viewKey struct {
		revision uint64
		local    string
		dark     bool
	}
	current := func() viewKey {
		return viewKey{revision.Get(), st.LocalViewID.Get(), c.Theme().Dark}
	}
	root.Children(func() {
		ui.DynamicOn(current, func(viewKey) {
			pal := paletteOf(ui.Untrack(func() *ui.Theme { return c.Theme() }))
			db := st.Store.SchemaSnapshot()
			if db == nil {
				return
			}
			view := st.activeViewFrom(db)
			if view == nil {
				return
			}
			root.Label(db.Title)
			if view.Type != database.ViewBoard && (st.BoardDrag.grab.active || st.BoardDrag.settle.active) {
				st.BoardDrag.reset()
				st.Motion.drag = dbDragPreview{}
				st.Motion.settle = dbDragSettle{}
			}
			query := func(search string) *database.QueryResult {
				return st.Store.Query(view.ID, database.QueryOptions{Search: search, Now: opts.Now})
			}
			if !opts.Embedded {
				renderDatabaseHeader(st, db, *view, query(""), opts, pal)
			}
			renderViewToolbar(st, db, *view, opts, pal)
			type bulkKey struct {
				sel uint64
				q   string
			}
			ui.DynamicOn(func() bulkKey { return bulkKey{st.selectionRevision.Get(), st.SearchQuery.Get()} }, func(k bulkKey) {
				if len(st.SelectedIDs) > 0 && !opts.ReadOnly {
					renderBulkActionBar(st, db, query(k.q), opts, pal)
				}
			})
			ui.Box().Style(s.Height(1), s.Background(pal.Border.Alpha(.75)))
			stage := ui.Column().Key("view-stage:"+view.ID).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).
				Style(s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: dbEaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), s.Enter(s.Y(5), s.Opacity(0.78))))
			stage.Children(func() {
				ui.DynamicOn(st.SearchQuery.Get, func(search string) {
					res := query(search)
					if spec, ok := ViewSpecFor(view.Type); ok && spec.Render != nil {
						spec.Render(st, *view, db, res, opts, pal)
					} else {
						renderPlannedViewPlaceholder(st, *view, db, pal)
					}
				})
			})
		})
	})

	// Paint lifted floating drag previews and smooth spring drop settles on top.
	frame := ui.NewSignal(0)
	loop := ui.OnFrame(func(ui.Frame) bool {
		st.Motion.now = c.Now()
		frame.Set(frame.Peek() + 1)
		return st.Motion.drag.active || st.Motion.settle.active || st.BoardDrag.grab.active || st.BoardDrag.settle.active
	})
	loop.Stop()
	st.Motion.loop = loop
	ui.OnCleanup(func() {
		if st.Motion.loop == loop {
			st.Motion.loop = nil
		}
	})
	ui.Dynamic(func() {
		frame.Get()
		st.BoardDrag.finishBoardFrame(st)
		st.Motion.finishFrame(paletteOf(c.Theme()))
	})
}

func renderDatabaseHeader(st *State, db *database.Database, view database.ViewConfig, res *database.QueryResult, opts Options, pal Palette) {
	pad, gap, titleFS := styleAttrPadding(14, 22, 6, 22), float32(10), float32(19)
	if opts.Compact {
		pad, gap, titleFS = s.Padding(10, 14, 4, 14), 8, 16.5
	}
	ui.Row().Key("db-header").Style(pad, s.Gap(gap), s.Align(s.Center)).Children(func() {
		if db.Icon != "" {
			ui.Text(db.Icon).Style(s.FontSize(22), s.NoWrap(true))
		} else {
			ui.Box().Style(s.Width(30), s.Height(30)).Style(s.Radius(8), s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.18)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(iconDatabase).Style(s.FontSize(15), s.TextColor(pal.Accent))
			})
		}

		ui.Show(func() bool { return st.EditingTitle.Get() && !opts.ReadOnly }, func() {
			cancel := func() {
				st.EditingTitle.Set(false)
			}
			commit := func() {
				st.EditingTitle.Set(false)
				next := strings.TrimSpace(st.TitleDraft)
				if next == "" || next == db.Title {
					return
				}
				if opts.OnRenameTitle != nil {
					_ = opts.OnRenameTitle(next)
					return
				}
				if err := st.Store.SetTitle(next); err == nil && opts.OnChanged != nil {
					opts.OnChanged(nil)
				}
			}
			in := uimenu.InlineInput(&st.TitleDraft, commit, cancel, nil)
			in.
				Style(s.FontSize(titleFS), s.FontWeight(700), s.TextColor(pal.Text), s.Grow(1), s.MinWidth(120), s.Height(34), s.Padding(2, 8), s.Radius(7), s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Accent)).Label(i18n.T("数据库名称"))
			if st.TitleFocusPending {
				in.Focus()
				st.TitleFocusPending = false
			}
		}, func() {
			titleEl := ui.Row().Key("db-title").Style(s.Padding(2, 6), s.Radius(7), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Gap(8), s.Shrink(1), s.MinWidth(0), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true}))
			if !opts.ReadOnly {
				titleEl.Style(s.Hover(s.Background(pal.RowHover)))
			}
			titleEl.Children(func() {
				ui.Text(db.Title).Style(s.FontSize(titleFS), s.FontWeight(700), s.TextColor(pal.Text), s.SingleLine(true))
			})
			titleEl.OnClick(func() {
				if !opts.ReadOnly {
					st.EditingTitle.Set(true)
					st.TitleDraft = db.Title
					st.TitleFocusPending = true
				}
			})
		})

		if opts.HideViewTabs && !opts.Compact {
			viewName := strings.TrimSpace(view.Name)
			if viewName == "" {
				viewName = viewTypeLabel(view.Type)
			}
			ui.Text("/").Style(s.FontSize(13), s.TextColor(pal.TextMuted.Alpha(0.55)), s.NoWrap(true), s.NoShrink(true))
			ui.Row().Key("db-active-view").Style(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Gap(5), s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Border.Alpha(0.7)), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Icon(ViewIcon(view.Type)).Style(s.FontSize(12), s.TextColor(pal.TextMuted), s.NoShrink(true))
				ui.Text(viewName).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(pal.TextMuted), s.SingleLine(true))
			})
		}

		if !opts.Compact {
			ui.Box().Style(s.Height(22), s.Padding(0, 8), s.Radius(999), s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Border.Alpha(0.75)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Textf(i18n.T("共 %d 条"), res.TotalCount).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.TextMuted), s.NoWrap(true))
			})
		}
		ui.Spacer()

		renderHeaderRightActions(st, db, view, opts, pal)
	})
}

func styleAttrPadding(top, right, bottom, left float32) s.Attr {
	return s.Padding(top, right, bottom, left)
}

func renderHeaderRightActions(st *State, db *database.Database, view database.ViewConfig, opts Options, pal Palette) {
	ui.Row().Key("db-right-acts").Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {

		ui.Show(st.SearchOpen, func() {
			wrap := ui.Box().Key("db-search-wrap").
				Style(s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: dbEaseOut}, ExitDuration: 120 * time.Millisecond, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), s.Enter(s.X(10), s.Collapse(true), s.Opacity(0)), s.Exit(s.X(8), s.Collapse(true), s.Opacity(0))))
			wrap.Children(func() {
				sw, sh := float32(172), float32(28)
				if opts.Compact {
					sw, sh = 136, 34
				}
				sf := ui.SearchField(st.SearchQuery)
				sf.
					Placeholder(i18n.T("搜索记录…")).Key("db-search").
					Label(i18n.T("搜索记录")).Style(s.Width(sw), s.Height(sh))
				if st.searchFocusPending {
					sf.Focus()
					st.searchFocusPending = false
				}
				sf.OnShortcut(0, ui.KeyEscape, func() {
					st.SearchQuery.Set("")
					st.SearchOpen.Set(false)
				})
			})
		})
		srBtn := toolbarIconBtnLive("tb-search", iconSearch, i18n.T("搜索"), false, func() bool { return st.SearchOpen.Get() || st.SearchQuery.Get() != "" }, pal)
		if opts.Compact {
			srBtn.Style(s.Width(34), s.Height(34), s.Radius(9))
		}
		srBtn.OnClick(func() {
			st.SearchOpen.Set(!st.SearchOpen.Peek())
			if st.SearchOpen.Peek() {
				st.searchFocusPending = true
			} else {
				st.SearchQuery.Set("")
			}
		})

		if !opts.ReadOnly {
			renderUnifiedNewButton(st, db, view, opts, pal)
		}
	})
}

func renderUnifiedNewButton(st *State, db *database.Database, view database.ViewConfig, opts Options, pal Palette) {
	btnH, rad := float32(29), float32(8)
	if opts.Compact {
		btnH, rad = 34, 9
	}
	split := ui.Row().Key("db-new-split").Style(s.Height(btnH), s.Radius(rad), s.Align(s.Center), s.NoShrink(true), s.Background(pal.Accent), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.Accent.Alpha(0.28)}), s.Overflow(s.Clip))
	split.Children(func() {
		newBtn := ui.Row().Key("db-new-rec").Style(s.Height(btnH), s.Padding(0, 11), s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Focusable().Role(ui.RoleButton).Label("+ " + i18n.T("新建"))

		newBtn.Style(s.Hover(s.Background(pal.AccentText.Alpha(0.12))))
		applyPressSpring(newBtn, false)
		newBtn.Children(func() {
			ui.Text("+ "+i18n.T("新建")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(pal.AccentText), s.NoWrap(true))
		})
		newBtn.OnClick(func() {
			createRecordWithDefaults(st, db, "", database.EmptyValue(), opts)
		})

		ui.Box().Style(s.Width(1), s.Height(15), s.Background(pal.AccentText.Alpha(0.24)), s.NoShrink(true))

		tplBtn := ui.Box().Key("db-tpl-menu").Style(s.Width(25), s.Height(btnH)).Style(s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Focusable().
			Role(ui.RoleButton).Label(i18n.T("模板菜单")).Tooltip(i18n.T("记录模板"))

		tplBtn.Style(s.Dynamic(func() s.Attr {
			if st.TemplatesOpen.Get() {
				return s.Background(pal.AccentText.Alpha(0.16))
			}
			return s.Hover(s.Background(pal.AccentText.Alpha(0.16)))
		}))
		applyPressSpring(tplBtn, false)
		tplBtn.Children(func() {
			ui.Icon(iconChevronDown).Style(s.FontSize(12), s.TextColor(pal.AccentText))
		})
		tplBtn.OnClick(func() {
			open := !st.TemplatesOpen.Peek()
			st.CloseToolbarPopovers()
			st.TemplatesOpen.Set(open)
			st.EditingTemplateID.Set("")
		})
		templatesPopover(tplBtn, st, db, view, opts, pal)
	})
}

func renderViewToolbar(st *State, db *database.Database, view database.ViewConfig, opts Options, pal Palette) {
	padTop := float32(2)
	if opts.Embedded {
		padTop = 6
	}
	var toolbar ui.Element
	if opts.Compact {
		toolbar = ui.ScrollView().Key("db-toolbar").Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Padding(padTop, 14, 8, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	} else {
		toolbar = ui.Row().Key("db-toolbar").Style(s.Wrap(true), s.Padding(padTop, 22, 8, 22), s.Gap(8), s.Align(s.Center))
	}
	toolbar.Children(func() {
		// Left: View Tabs (hidden in full-page workspace where views live in the left sidebar tree).
		if !opts.HideViewTabs {
			tabsScroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(160), s.Align(s.Center)).Key("view-tabs").TrackScroll(st.TabScroll)
			tabsScroll.Children(func() {
				ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
					for _, v := range db.Views {
						vc := v
						active := vc.ID == view.ID
						ui.DynamicOn(func() bool { return st.RenameViewID.Get() == vc.ID }, func(renaming bool) {
							if renaming {

								in := uimenu.InlineInput(&st.RenameViewText, func() {
									next := strings.TrimSpace(st.RenameViewText)
									st.RenameViewID.Set("")
									if next != "" && next != vc.Name {
										updated := vc.Clone()
										updated.Name = next
										saveViewAndNotify(st, updated, opts)
									}
								}, func() { st.RenameViewID.Set("") }, nil)
								in.Style(s.Width(120)).Style(s.Height(28)).Style(s.Padding(2, 8)).Style(s.Radius(6)).
									Style(s.Background(pal.Surface)).Style(s.BorderWidth(1), s.BorderColor(pal.Accent)).Style(s.TextColor(pal.Text)).AutoFocus().Label(i18n.T("视图名称"))
								st.RenameViewPending = false
								return
							}

							tab := ui.Row().Key("vtab:"+vc.ID).Style(s.Height(29), s.Padding(0, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Background(s.Transparent), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Focusable().
								Role(ui.RoleTab).AccessSelected(active).Label(vc.Name)

							if !active {
								tab.Style(s.Hover(s.Background(pal.RowHover)))
							}
							applyPressSpring(tab, false)
							tab.Children(func() {
								if active {
									ui.Box().Key("vtab-pill").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Radius(8), s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.18)), s.ZIndex(0), ui.Animate(&ui.Transition{Animation: dbSpringSnappy, Position: true, Size: true, Colors: true, Shadow: true, Match: viewTabPillMatch{}})).IgnoreInput(true)

								}
								ink := pal.TextMuted
								if active {
									ink = pal.Accent
								}
								ui.Icon(ViewIcon(vc.Type)).Style(s.FontSize(13), s.TextColor(ink), s.ZIndex(1))
								lbl := ui.Text(vc.Name).Style(s.FontSize(12.5), s.SingleLine(true), s.ZIndex(1))
								if active {
									lbl.Style(s.FontWeight(s.Weight(600))).Style(s.TextColor(pal.Accent))
								} else {
									lbl.Style(s.TextColor(pal.TextMuted))
								}
							})
							tab.OnClick(func() {
								st.SetActiveView(vc.ID)
								if !st.LocalView && opts.OnChanged != nil {
									opts.OnChanged(nil)
								}
							})
							isPrimary := db.IsPrimaryView(vc.ID)
							uimenu.Context(tab, func(m *ui.Menu) {
								if !opts.ReadOnly {
									dbMenuItem(m, iconViewForm, i18n.T("重命名视图…")).OnClick(func() {
										st.RenameViewID.Set(vc.ID)
										st.RenameViewText = vc.Name
										st.RenameViewPending = true
									})
									dbMenuItem(m, iconLayers, i18n.T("复制视图")).OnClick(func() {
										if _, err := st.Store.DuplicateView(vc.ID); err == nil && opts.OnChanged != nil {
											opts.OnChanged(nil)
										}
									})
									dbSubmenuItem(m, iconPanelRight, i18n.T("默认打开方式"), func(sub *ui.Menu) {
										curMode := vc.OpenMode
										if curMode == "" {
											curMode = OpenSidePeek
										}
										for _, om := range []struct {
											id, label string
											icon      *ui.SVG
										}{
											{OpenSidePeek, i18n.T("侧边预览"), iconPanelRight},
											{OpenCenterPeek, i18n.T("居中弹窗"), iconLayout},
											{OpenFullPage, i18n.T("整页打开"), iconFileDoc},
										} {
											mode := om
											dbMenuItem(sub, mode.icon, mode.label).Checked(curMode == mode.id).OnClick(func() {
												updated := vc.Clone()
												updated.OpenMode = mode.id
												saveViewAndNotify(st, updated, opts)
											})
										}
									})
									if len(db.Views) > 1 && !isPrimary {
										m.Separator()
										dbDangerMenuItem(m, iconTrash, i18n.T("删除视图")).OnClick(func() {
											if err := st.Store.DeleteView(vc.ID); err == nil && opts.OnChanged != nil {
												opts.OnChanged(nil)
											}
										})
									}
								}
							})
						})
					}

					if !opts.ReadOnly {
						addViewBtn := ui.Box().Key("add-view-btn").Style(s.Width(28), s.Height(28)).Style(s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("新建视图")).Tooltip(i18n.T("新建视图"))
						addViewBtn.Style(s.Dynamic(func() s.Attr {
							if st.NewViewOpen.Get() {
								return s.Background(pal.RowHover)
							}
							return s.Hover(s.Background(pal.RowHover))
						}))
						addViewBtn.Children(func() {
							ui.Icon(iconPlus).Style(s.FontSize(14), s.TextColor(pal.TextMuted))
						})
						addViewBtn.OnClick(func() {
							open := !st.NewViewOpen.Peek()
							st.CloseToolbarPopovers()
							st.NewViewOpen.Set(open)
							st.NewViewName = ""
							st.NewViewType = database.ViewTimeline
						})
						newViewPopover(addViewBtn, st, db, opts, pal)
					}
				})
			})
		}

		// Toolbar Actions: Undo/Redo, Filter, Sort, Group, Properties, Layout, Search, New Record.
		actionsRow := ui.Row().Key("tb-actions").Style(s.Gap(4), s.Align(s.Center))
		if opts.Compact {
			actionsRow.Style(s.NoShrink(true), s.Gap(6))
		} else if opts.HideViewTabs {
			actionsRow.Style(s.Wrap(true)).Style(s.Grow(1)).Style(s.MinWidth(0))
		} else {
			actionsRow.Style(s.NoShrink(true))
		}
		compactPill := func(el ui.Element) ui.Element {
			if opts.Compact {
				el.Style(s.Height(34), s.Padding(0, 11), s.Radius(9))
			}
			return el
		}
		compactIcon := func(el ui.Element) ui.Element {
			if opts.Compact {
				el.Style(s.Width(34), s.Height(34), s.Radius(9))
			}
			return el
		}
		actionsRow.Children(func() {
			if !opts.ReadOnly {
				undoBtn := compactIcon(toolbarIconBtn("undo", iconUndo, i18n.T("撤销"), !st.Store.History().CanUndo(), false, pal))
				undoBtn.OnClick(func() {
					if paths, ok := st.Store.Undo(); ok && opts.OnChanged != nil {
						opts.OnChanged(paths)
					}
				})
				redoBtn := compactIcon(toolbarIconBtn("redo", iconRedo, i18n.T("重做"), !st.Store.History().CanRedo(), false, pal))
				redoBtn.OnClick(func() {
					if paths, ok := st.Store.Redo(); ok && opts.OnChanged != nil {
						opts.OnChanged(paths)
					}
				})
				ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, 4), s.Background(pal.Border), s.NoShrink(true))
			}

			filterCount := 0
			if view.Filter != nil {
				filterCount = len(view.Filter.Rules) + len(view.Filter.Groups)
			}
			fLabel := i18n.T("筛选")
			if filterCount > 0 {
				fLabel = fmt.Sprintf("%s (%d)", fLabel, filterCount)
			}
			fBtn := compactPill(toolbarPillBtnLive("tb-filter", iconFilter, fLabel, func() bool { return filterCount > 0 || st.FilterOpen.Get() }, pal))
			fBtn.OnClick(func() {
				open := !st.FilterOpen.Peek()
				st.CloseToolbarPopovers()
				st.FilterOpen.Set(open)
			})
			filterPopover(fBtn, st, view, db, opts, pal)

			sLabel := i18n.T("排序")
			if len(view.Sorts) > 0 {
				sLabel = fmt.Sprintf("%s (%d)", sLabel, len(view.Sorts))
			}
			sBtn := compactPill(toolbarPillBtnLive("tb-sort", iconSort, sLabel, func() bool { return len(view.Sorts) > 0 || st.SortOpen.Get() }, pal))
			sBtn.OnClick(func() {
				open := !st.SortOpen.Peek()
				st.CloseToolbarPopovers()
				st.SortOpen.Set(open)
			})
			sortPopover(sBtn, st, view, db, opts, pal)

			gLabel := i18n.T("分组")
			hasGroup := view.Group != nil && view.Group.PropertyID != ""
			if hasGroup {
				if gp, idx := db.PropertyByID(view.Group.PropertyID); idx >= 0 {
					gLabel = gp.Name
				}
			}
			gBtn := compactPill(toolbarPillBtnLive("tb-group", iconGroup, gLabel, func() bool { return hasGroup || st.GroupOpen.Get() }, pal))
			gBtn.OnClick(func() {
				open := !st.GroupOpen.Peek()
				st.CloseToolbarPopovers()
				st.GroupOpen.Set(open)
			})
			groupPopover(gBtn, st, view, db, opts, pal)

			pBtn := compactPill(toolbarPillBtnLive("tb-props", iconSliders, i18n.T("属性"), func() bool { return st.PropsOpen.Get() || st.EditPropOpen.Get() }, pal))
			pBtn.OnClick(func() {
				open := !st.PropsOpen.Peek()
				st.CloseToolbarPopovers()
				st.PropsOpen.Set(open)
			})
			propertiesPopover(pBtn, st, view, db, opts, pal)
			ui.DynamicOn(st.ConfigPropID.Get, func(id string) {
				if id != "" {
					if ep, pIdx := db.PropertyByID(id); pIdx >= 0 {
						propertyConfigPopover(pBtn, st, db, *ep, opts, pal)
					} else {
						st.EditPropOpen.Set(false)
					}
				}
			})

			cBtn := compactIcon(toolbarIconBtnLive("tb-colors", iconPalette, i18n.T("条件着色"), false, func() bool { return st.ColorRulesOpen.Get() || len(view.Colors) > 0 }, pal))
			cBtn.OnClick(func() {
				open := !st.ColorRulesOpen.Peek()
				st.CloseToolbarPopovers()
				st.ColorRulesOpen.Set(open)
			})
			colorRulesPopover(cBtn, st, view, db, opts, pal)

			lBtn := compactPill(toolbarPillBtnLive("tb-layout", iconLayout, i18n.T("布局"), st.LayoutOpen.Get, pal))
			lBtn.OnClick(func() {
				open := !st.LayoutOpen.Peek()
				st.CloseToolbarPopovers()
				st.LayoutOpen.Set(open)
			})
			layoutPopover(lBtn, st, view, db, opts, pal)

			if opts.Embedded {
				if opts.HideViewTabs {
					ui.Spacer()
				}
				renderHeaderRightActions(st, db, view, opts, pal)
			}
		})
	})
}

func renderBulkActionBar(st *State, db *database.Database, res *database.QueryResult, opts Options, pal Palette) {
	selected := st.SelectedRecords(res.Rows)
	if len(selected) == 0 {
		return
	}
	bar := ui.Row().Key("bulk-bar").Style(s.Margin(0, 22, 8, 22), s.Padding(6, 12), s.Radius(10), s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.24)), s.Gap(10), s.Align(s.Center)).
		Style(s.Of(ui.Animate(&ui.Transition{Animation: dbSpringSnappy, Colors: true, ExitDuration: 120 * time.Millisecond, Opacity: true, Pose: true}), s.Enter(s.Y(-6), s.Scale(0.98), s.Opacity(0.75)), s.Exit(s.Y(-4), s.Scale(0.98), s.Opacity(0))))
	bar.Children(func() {
		ui.Textf(i18n.T("已选择 %d 项"), len(selected)).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(pal.Accent))

		// Offer quick batch status/select edit if available.
		for _, p := range db.Properties {
			if (p.Type == database.PropStatus || p.Type == database.PropSelect) && len(p.Options) > 0 {
				prop := p
				btn := ui.Button(i18n.T("设置")+prop.Name).Key("bulk-set-"+prop.ID).Style(s.Height(24), s.Padding(0, 8))
				btn.PopoverMenuButton(func(m *ui.Menu) {
					for _, opt := range prop.Options {
						optName := opt.Name
						m.Item(optName).OnClick(func() {
							edits := make([]database.CellEdit, 0, len(selected))
							for _, r := range selected {
								edits = append(edits, database.CellEdit{
									RecordID: r.ID,
									PropID:   prop.ID,
									Value:    database.TextValue(optName),
								})
							}
							if affected, err := st.Store.SetCellsBatch(edits); err == nil && opts.OnChanged != nil {
								opts.OnChanged(affected)
							}
						})
					}
				}, dbGlassMenuBtnOptions())
				break
			}
		}

		ui.Spacer()

		ui.Button(i18n.T("移到废纸篓")).Key("bulk-trash").Style(s.Height(24), s.Padding(0, 10), s.TextColor(pal.Danger)).OnClick(func() {
			var trashPaths []string
			for _, r := range selected {
				if bp, err := st.Store.DeleteRecord(r.ID); err == nil && bp != "" {
					trashPaths = append(trashPaths, bp)
				}
			}
			st.ClearSelection()
			if len(trashPaths) > 0 && opts.OnTrashRecords != nil {
				opts.OnTrashRecords(trashPaths)
			}
			if opts.OnChanged != nil {
				opts.OnChanged(nil)
			}
		})
		ui.Button(i18n.T("取消选择")).Key("bulk-clear").Style(s.Height(24), s.Padding(0, 8)).OnClick(func() {
			st.ClearSelection()
		})
	})
}

func renderPlannedViewPlaceholder(st *State, view database.ViewConfig, db *database.Database, pal Palette) {
	ui.Column().Key("view-placeholder").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(32)).Children(func() {
		ui.Box().Style(s.Width(44), s.Height(44)).Style(s.Radius(11), s.Background(pal.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(ViewIcon(view.Type)).Style(s.FontSize(22), s.TextColor(pal.Accent))
		})
		ui.Text(viewTypeLabel(view.Type)).Style(s.FontSize(17), s.FontWeight(600), s.TextColor(pal.Text))
		ui.Textf(i18n.T("「%s」视图将在后续阶段实现，可先切换到表格视图浏览与编辑全部数据。"), viewTypeLabel(view.Type)).
			Style(s.FontSize(13), s.TextColor(pal.TextMuted), s.MaxWidth(420), s.TextAlign(s.Center))
		for _, v := range db.Views {
			if v.Type == database.ViewTable {
				tableID := v.ID
				ui.PrimaryButton(i18n.T("切回表格视图")).Key("back-to-table").Style(s.Height(30), s.Padding(0, 14)).OnClick(func() {
					st.SetActiveView(tableID)
				})
				break
			}
		}
	})
}

func toolbarPillBtn(key string, icon *ui.SVG, label string, active bool, pal Palette) ui.Element {
	return toolbarPillBtnLive(key, icon, label, func() bool { return active }, pal)
}

func toolbarPillBtnLive(key string, icon *ui.SVG, label string, activeFn func() bool, pal Palette) ui.Element {
	btn := ui.Row().Key(key).Style(s.Height(27), s.Padding(0, 9), s.Radius(7), s.Gap(5), s.NoShrink(true), s.Align(s.Center), s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Transparent), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Focusable().
		Role(ui.RoleButton).Label(label)
	hov := hoverState(btn)
	btn.Style(s.Dynamic(func() s.Attr {
		if activeFn() {
			return s.Of(s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.20)))
		}
		if hov.Get() {
			return s.Background(pal.RowHover)
		}
		return s.Of(s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Transparent))
	}))
	applyPressSpring(btn, false)
	ink := func() s.Color {
		if activeFn() {
			return pal.Accent
		}
		if hov.Get() {
			return pal.Text
		}
		return pal.TextMuted
	}
	btn.Style(s.TextColor(ink)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(13))
		ui.Text(label).Style(s.FontSize(12.5), s.NoWrap(true))
	})
	return btn
}

func toolbarIconBtn(key string, icon *ui.SVG, label string, disabled, active bool, pal Palette) ui.Element {
	return toolbarIconBtnLive(key, icon, label, disabled, func() bool { return active }, pal)
}

func toolbarIconBtnLive(key string, icon *ui.SVG, label string, disabled bool, activeFn func() bool, pal Palette) ui.Element {
	btn := ui.Box().Key(key).Style(s.Width(27), s.Height(27)).Style(s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1), s.BorderColor(s.Transparent), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Focusable().Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(disabled)
	hov := hoverState(btn)
	if !disabled {
		btn.Style(s.Cursor(s.CursorPointer))
	}
	btn.Style(s.Dynamic(func() s.Attr {
		if disabled {
			return s.Of()
		}
		if activeFn() {
			return s.Of(s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.20)))
		}
		if hov.Get() {
			return s.Background(pal.RowHover)
		}
		return s.Of(s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Transparent))
	}))
	ink := func() s.Color {
		if disabled {
			return pal.TextMuted.Alpha(0.32)
		}
		if activeFn() {
			return pal.Accent
		}
		if hov.Get() {
			return pal.Text
		}
		return pal.TextMuted
	}
	applyPressSpring(btn, disabled)
	btn.Style(s.TextColor(ink)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(13.5))
	})
	return btn
}

func createRecordWithDefaults(st *State, db *database.Database, groupProp string, groupVal database.Value, opts Options) {
	var initial map[string]database.Value
	if groupProp != "" && !groupVal.IsEmpty() {
		initial = map[string]database.Value{groupProp: groupVal}
	}
	createRecordWithInitial(st, db, initial, opts)
}

func createRecordWithInitial(st *State, db *database.Database, initial map[string]database.Value, opts Options) {
	if st == nil || st.Store == nil || opts.ReadOnly {
		return
	}
	rec, err := st.Store.CreateRecord(i18n.T("未命名记录"), initial, "")
	if err != nil {
		if opts.OnNotify != nil {
			opts.OnNotify(err.Error())
		}
		return
	}
	st.Motion.TrackCreated(rec.ID)
	if opts.OnAfterCreate != nil {
		opts.OnAfterCreate(rec)
	}
	if opts.OnChanged != nil {
		var affected []string
		if rec.Path != "" {
			affected = []string{rec.Path}
		}
		opts.OnChanged(affected)
	}
	if tp := db.TitleProperty(); tp != nil {
		st.StartEditCell(rec.ID, tp.ID, rec.Title)
	}
}

func trashSingleRecord(st *State, rec *database.Record, opts Options) {
	if st == nil || rec == nil || opts.ReadOnly {
		return
	}
	bp, err := st.Store.DeleteRecord(rec.ID)
	if err != nil {
		if opts.OnNotify != nil {
			opts.OnNotify(err.Error())
		}
		return
	}
	st.selectRecord(rec.ID, false)
	if bp != "" && opts.OnTrashRecords != nil {
		opts.OnTrashRecords([]string{bp})
	}
	if opts.OnChanged != nil {
		opts.OnChanged(nil)
	}
}
