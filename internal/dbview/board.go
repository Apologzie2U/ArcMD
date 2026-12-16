package dbview

import (
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type boardCardDrag struct {
	state        *State
	recordID     string
	fromGroupKey string
	fromSubKey   string
}

type boardColDrag struct {
	key string
}

type boardSwimlane struct {
	key       string
	label     string
	color     string
	val       database.Value
	collapsed bool
	total     int
	cells     map[string][]*database.Record // primaryGroupKey -> records
}

func boardView(
	st *State,
	view database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	opts Options,
	pal Palette,
) {
	type boardMode struct{ assignee, rename string }
	ui.DynamicOn(func() boardMode { return boardMode{st.BoardAssigneeFilter.Get(), st.BoardRenamingColKey.Get()} }, func(boardMode) {

		var groupProp database.Property
		hasGroup := false
		if view.Group != nil && view.Group.PropertyID != "" {
			if gp, gpIdx := db.PropertyByID(view.Group.PropertyID); gpIdx >= 0 && gp != nil {
				groupProp = *gp
				hasGroup = true
			}
		}

		bcfg := database.BoardViewConfig{
			CardSize:    "medium",
			CoverSource: "none",
			ColorColumn: true,
			ShowCount:   true,
		}
		if view.Board != nil {
			bcfg = *view.Board
		}
		colW, covH := boardDimensions(bcfg.CardSize)

		var subProp *database.Property
		if hasGroup && bcfg.SubGroup != nil && bcfg.SubGroup.PropertyID != "" {
			if sp, sIdx := db.PropertyByID(bcfg.SubGroup.PropertyID); sIdx >= 0 && sp.ID != groupProp.ID {
				subProp = sp
			}
		}

		var excludeIDs []string
		if hasGroup && groupProp.ID != "" {
			excludeIDs = append(excludeIDs, groupProp.ID)
		}
		if subProp != nil {
			excludeIDs = append(excludeIDs, subProp.ID)
		}
		cardProps := visibleNonTitleProps(db, &view, excludeIDs...)

		personProp := resolveBoardAssigneeProp(db, bcfg)
		assignees := collectBoardAssignees(res, personProp)
		if st.BoardAssigneeFilter.Peek() != "" && !slices.Contains(assignees, st.BoardAssigneeFilter.Peek()) {
			ui.Current().After(0, func() { st.BoardAssigneeFilter.Set("") })
		}

		boardRes := res
		if !hasGroup {
			groupProp = database.Property{Name: i18n.T("全部记录"), Type: database.PropText}
			var allRows []*database.Record
			if res != nil {
				allRows = res.Rows
			}
			var cp database.QueryResult
			if res != nil {
				cp = *res
			}
			cp.Groups = []database.RecordGroup{{
				Key:   "__all__",
				Label: i18n.T("全部记录"),
				Rows:  allRows,
				Count: len(allRows),
			}}
			boardRes = &cp
		}

		overlayCtx := &boardOverlayContext{
			view:      view,
			db:        db,
			res:       boardRes,
			bcfg:      bcfg,
			covH:      covH,
			cardProps: cardProps,
			opts:      opts,
			pal:       pal,
		}
		st.BoardDrag.beginBoardFrame(st, view, overlayCtx)

		boardRoot := ui.Column().Key("board-root").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
		if !opts.ReadOnly {
			boardRoot.OnDragMove(func(d boardCardDrag, at ui.Point) {
				if d.state == st {
					st.BoardDrag.move(st, at)
				}
			})
			boardRoot.OnDrop(func(d boardCardDrag, at ui.Point) {
				if d.state == st {
					st.BoardDrag.move(st, at)
				}
				st.BoardDrag.handleBoardDrop(st, &view, db, boardRes, d, "", database.EmptyValue(), "", database.EmptyValue(), false, opts)
			})
		}
		boardRoot.Children(func() {
			renderBoardSubToolbar(st, &view, db, bcfg, groupProp, personProp, assignees, opts, pal)
			if !hasGroup {
				action := ""
				if !opts.ReadOnly {
					action = "+ " + i18n.T("新建状态列")
				}
				renderFallbackBindingBanner("board-nogroup-banner", i18n.T("当前未设置分组列，已展示全部记录"), action, pal, func() {
					addDefaultStatusProperty(st, db, view, opts)
				})
			}

			if hasGroup && subProp != nil && bcfg.SubGroup != nil {
				renderBoardSwimlanes(st, view, db, boardRes, groupProp, *subProp, *bcfg.SubGroup, bcfg, colW, covH, cardProps, personProp, opts, pal)
				return
			}

			renderBoardColumns(st, view, db, boardRes, groupProp, bcfg, colW, covH, cardProps, personProp, opts, pal)
		})

	})
}

func boardDimensions(cardSize string) (colW, covH float32) {
	switch cardSize {
	case "small":
		return 228, 108
	case "large":
		return 324, 168
	default:
		return 268, 136
	}
}

func renderBoardColumns(
	st *State,
	view database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	groupProp database.Property,
	bcfg database.BoardViewConfig,
	colW, covH float32,
	cardProps []database.Property,
	personProp *database.Property,
	opts Options,
	pal Palette,
) {
	scroller := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Key("board-x").TrackScroll(st.BoardScrollX)

	scroller.Children(func() {
		ui.Row().Key("board-row").Style(style.Padding(12, 18, 18, 18), style.Gap(12), style.Align(style.Stretch), style.MinHeight(style.Percent(100))).Children(func() {
			for i := range res.Groups {
				g := res.Groups[i]
				filteredRows := filterRowsByAssignee(g.Rows, personProp, st.BoardAssigneeFilter.Peek())
				if g.Collapsed {
					renderCollapsedBoardColumn(st, &view, db, res, groupProp, g, len(filteredRows), bcfg.ColorColumn, opts, pal)
					continue
				}
				renderExpandedBoardColumn(st, &view, db, res, groupProp, g, filteredRows, bcfg, colW, covH, cardProps, opts, pal)
			}

			if canAddBoardGroup(groupProp, view.Group, opts) {
				renderAddBoardGroupSlot(st, groupProp, opts, pal)
			}
		})
	})
}

func renderCollapsedBoardColumn(
	st *State,
	view *database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	groupProp database.Property,
	g database.RecordGroup,
	visibleCount int,
	colorCol bool,
	opts Options,
	pal Palette,
) {
	bg := columnFillColor(g.Color, colorCol, pal)
	col := ui.Column().Key("bcol-collapsed:"+g.Key).Style(style.Width(42), style.NoShrink(true), style.Radius(14), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Border.Alpha(0.7)), style.Padding(10, 4), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: dbSpringList, Position: true, Width: true, Colors: true})).Focusable().Role(ui.RoleButton).Label(i18n.T("展开此列") + ": " + g.Label)

	col.Style(style.Hover(style.BorderWidth(1), style.BorderColor(pal.BorderStrong)))
	applyPressSpring(col, false)

	if !opts.ReadOnly {
		colAccent := columnAccentColor(g.Color, pal)
		st.BoardDrag.curBuckets = append(st.BoardDrag.curBuckets, boardBucketFrame{
			groupKey:  g.Key,
			groupVal:  g.Value,
			collapsed: true,
			element:   col, r: col.Bounds(),
			accent: colAccent,
		})
		col.OnDragMove(func(d boardCardDrag, at ui.Point) {
			if d.state == st {
				st.BoardDrag.move(st, at)
			}
		})
		col.OnDrop(func(d boardCardDrag, at ui.Point) {
			if d.state == st {
				st.BoardDrag.move(st, at)
			}
			st.BoardDrag.handleBoardDrop(st, view, db, res, d, g.Key, g.Value, "", database.EmptyValue(), true, opts)
		})
		col.Style(style.Dynamic(func() style.Attr {
			st.BoardDrag.slotVersion.Get()
			if slot := st.BoardDrag.slot; slot.active && slot.collapsed && slot.groupKey == g.Key && slot.subKey == "" {
				return style.Of(style.BorderWidth(1.5), style.BorderColor(colAccent), style.Background(pal.AccentSoft))
			}
			return style.Of(style.BorderWidth(1), style.BorderColor(pal.Border.Alpha(0.7)), style.Background(bg))
		}))
	}

	col.Children(func() {
		ui.Icon(iconChevronRight).Style(style.FontSize(13), style.TextColor(pal.TextMuted))
		if g.Color != "" && g.Color != "default" {
			ui.Box().Style(style.Width(7), style.Height(7)).Style(style.Radius(3.5), style.Background(StatusDotColor(pal.Dark, g.Color)))
		}
		ui.Textf("%d", visibleCount).Style(style.FontSize(11.5), style.TextColor(pal.TextMuted), style.SingleLine(true))
		ui.Text(g.Label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.TextMuted), style.MaxWidth(28), style.TextAlign(style.Center))
	})

	col.OnClick(func() {
		if view.Group != nil {
			vc := view.Clone()
			vc.Group.Collapsed = toggleStringInSlice(slices.Clone(vc.Group.Collapsed), g.Key)
			saveViewAndNotify(st, vc, opts)
		}
	})
}

func renderExpandedBoardColumn(
	st *State,
	view *database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	groupProp database.Property,
	g database.RecordGroup,
	rows []*database.Record,
	bcfg database.BoardViewConfig,
	colW, covH float32,
	cardProps []database.Property,
	opts Options,
	pal Palette,
) {
	bg := columnFillColor(g.Color, bcfg.ColorColumn, pal)
	colAccent := columnAccentColor(g.Color, pal)
	colDragging := st.Motion.isDragging(dragKindGroup, g.Key)

	col := ui.Column().Key("bcol:"+g.Key).Style(style.Width(colW), style.NoShrink(true), style.Radius(14), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Border.Alpha(0.65)), style.Overflow(style.Clip), ui.Animate(&ui.Transition{Animation: dbSpringList, Position: true, Width: true, Colors: true}))
	if colDragging {
		col.Style(ui.LiveOpacity(0.35))
	}
	columnHover := hoverState(col)

	if !opts.ReadOnly {
		restingCount := 0
		for _, r := range rows {
			if r != nil && !st.BoardDrag.grab.matchesCard(r.ID, g.Key, "") {
				restingCount++
			}
		}
		st.BoardDrag.curBuckets = append(st.BoardDrag.curBuckets, boardBucketFrame{
			groupKey: g.Key,
			groupVal: g.Value,
			element:  col, r: col.Bounds(),
			accent: colAccent,
			count:  restingCount,
		})
		col.OnDragMove(func(d boardCardDrag, at ui.Point) {
			if d.state == st {
				st.BoardDrag.move(st, at)
			}
		})
		col.OnDrop(func(d boardCardDrag, at ui.Point) {
			if d.state == st {
				st.BoardDrag.move(st, at)
			}
			st.BoardDrag.handleBoardDrop(st, view, db, res, d, g.Key, g.Value, "", database.EmptyValue(), false, opts)
		})
		col.Style(style.Dynamic(func() style.Attr {
			st.BoardDrag.slotVersion.Get()
			if slot := st.BoardDrag.slot; slot.active && !slot.collapsed && slot.groupKey == g.Key && slot.subKey == "" && st.BoardDrag.grab.active && st.BoardDrag.grab.fromGroupKey != g.Key {
				return style.Of(style.BorderWidth(1.5), style.BorderColor(colAccent.Alpha(0.75)), style.Background(bg.Mix(colAccent, 0.08)))
			}
			return style.Of(style.BorderWidth(1), style.BorderColor(style.Transparent), style.Background(bg))
		}))
		col.OnDrop(func(cd boardColDrag, _ ui.Point) {
			if cd.key != g.Key {
				reorderBoardGroup(st, view, res, cd.key, g.Key, opts)
			}
		})
		dropOver := ui.NewSignal(false)
		col.OnDragOver(func(cd boardColDrag, over bool) { dropOver.Set(over && cd.key != g.Key); col.Repaint() })
		col.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if !dropOver.Peek() {
				return
			}
			paintDropRail(p, r, colAccent, true)
		})
	}

	var grpCfg database.GroupConfig
	if view.Group != nil {
		grpCfg = *view.Group
	}

	col.Children(func() {
		// DayFlow inline rename box when editing column name.
		if st.BoardRenamingColKey.Peek() == g.Key && !opts.ReadOnly {
			renderBoardColumnRenameBox(st, db, res, groupProp, g, opts, pal)
		} else {
			// Column Header: pill badge + soft count + smoothly fading hover actions (+, ..., fold).
			hdr := ui.Row().Key("bhdr:"+g.Key).Style(style.Height(42), style.Padding(4, 8, 2, 10), style.Gap(6), style.Align(style.Center))
			if view.Group != nil && !opts.ReadOnly {
				hdr.Style(style.Cursor(style.CursorGrab)).Drag(boardColDrag{key: g.Key})
				st.Motion.trackDrag(hdr, dragKindGroup, g.Key, g.Label, formatRecordDragSubtitle(len(rows)), colAccent, true)
			}
			hdr.Children(func() {
				if g.Color != "" && g.Color != "default" {
					renderTagPill(g.Label, g.Color, groupProp.Type == database.PropStatus, pal)
				} else {
					ui.Box().Style(style.Height(24), style.Padding(0, 8), style.Radius(6), style.Background(pal.Surface), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(g.Label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(pal.Text), style.SingleLine(true))
					})
				}
				if bcfg.ShowCount {
					ui.Textf("%d", len(rows)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(colAccent.Alpha(0.78)), style.SingleLine(true))
				}
				ui.Spacer()

				if !opts.ReadOnly {
					addBtn := ui.Box().Key("bhdr-add:"+g.Key).Style(style.Width(24), style.Height(24)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Role(ui.RoleButton).Label(i18n.T("在此分组新建") + ": " + g.Label).
						Tooltip(i18n.T("在此分组新建"))

					addBtn.Style(ui.LiveOpacity(fadeOn(columnHover.Get, 0, 1)))
					addBtn.Style(style.Hover(style.Background(colAccent.Alpha(0.14))))
					applyPressSpring(addBtn, false)
					addBtn.Children(func() {
						ui.Icon(iconPlus).Style(style.FontSize(13), style.TextColor(colAccent))
					})

					addBtn.OnClick(func() {
						createBoardRecordInBucket(st, db, groupProp, grpCfg, g, nil, nil, database.RecordGroup{}, opts)
					})

					if canEditBoardOption(groupProp, view.Group, g.Key) {
						menuBtn := ui.Box().Key("bhdr-menu:"+g.Key).Style(style.Width(24), style.Height(24)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Role(ui.RoleMenuButton).Label(i18n.T("列菜单") + ": " + g.Label).
							Tooltip(i18n.T("列菜单"))

						menuBtn.Style(ui.LiveOpacity(fadeOn(columnHover.Get, 0, 1)))
						menuBtn.Style(style.Hover(style.Background(colAccent.Alpha(0.14))))
						applyPressSpring(menuBtn, false)
						menuBtn.Children(func() {
							ui.Icon(iconMoreHoriz).Style(style.FontSize(13), style.TextColor(colAccent))
						})

						menuBtn.PopoverMenuButton(func(m *ui.Menu) {
							dbMenuItem(m, iconViewForm, i18n.T("重命名列")).OnClick(func() {
								st.BoardRenamingColKey.Set(g.Key)
								st.BoardRenamingColDraft = g.Label
								st.BoardRenamingColPending = true
							})
							dbSubmenuItem(m, iconPalette, i18n.T("更改颜色"), func(sub *ui.Menu) {
								for _, colName := range database.OptionColors {
									cn := colName
									dbColorMenuItem(sub, pal.Dark, cn).Checked(g.Color == cn).OnClick(func() {
										updateBoardOptionColor(st, groupProp, g.Key, cn, opts)
									})
								}
							})
							m.Separator()
							dbMenuItem(m, iconChevronLeft, i18n.T("折叠此列")).OnClick(func() {
								if view.Group != nil {
									vc := view.Clone()
									vc.Group.Collapsed = toggleStringInSlice(slices.Clone(vc.Group.Collapsed), g.Key)
									saveViewAndNotify(st, vc, opts)
								}
							})
						}, dbGlassMenuBtnOptions())
					}
				}

				if view.Group != nil {
					foldBtn := ui.Box().Key("bhdr-fold:"+g.Key).Style(style.Width(24), style.Height(24)).Style(style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Role(ui.RoleButton).Label(i18n.T("折叠此列") + ": " + g.Label).
						Tooltip(i18n.T("折叠此列"))

					foldBtn.Style(style.Hover(style.Background(colAccent.Alpha(0.14))))
					applyPressSpring(foldBtn, false)
					foldBtn.Children(func() {
						ui.Icon(iconChevronLeft).Style(style.FontSize(13), style.TextColor(pal.TextMuted))
					})
					foldBtn.OnClick(func() {
						vc := view.Clone()
						vc.Group.Collapsed = toggleStringInSlice(slices.Clone(vc.Group.Collapsed), g.Key)
						saveViewAndNotify(st, vc, opts)
					})
				}
			})
		}

		// Cards Scroll Body.
		ui.ScrollView().Key("bcol-sc:"+g.Key).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Key("bcards:"+g.Key).Style(style.Padding(2, 8, 10, 8), style.Gap(8)).Children(func() {
				var ids []string
				for _, rec := range rows {
					if rec != nil {
						ids = append(ids, rec.ID)
					}
				}
				index := 0
				for _, rec := range rows {
					if rec == nil {
						continue
					}
					if !opts.ReadOnly {
						st.BoardDrag.slotBefore(colAccent, g.Key, "", index, ids)
					}
					renderBoardCard(st, view, db, res, rec, g.Key, "", index, bcfg, covH, cardProps, colAccent, opts, pal)
					index++
				}
				if !opts.ReadOnly {
					st.BoardDrag.slotBefore(colAccent, g.Key, "", index, ids)
				}
				if !opts.ReadOnly {
					footAdd := ui.Row().Key("bfoot-add:"+g.Key).Style(style.Height(32), style.Padding(0, 9), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: boardListAnim, Position: true, Colors: true})).Role(ui.RoleButton).Label(i18n.T("新建") + ": " + g.Label)

					footAdd.Style(style.Hover(style.Background(colAccent.Alpha(0.12))))
					applyPressSpring(footAdd, false)
					footAdd.Children(func() {
						ui.Icon(iconPlus).Style(style.FontSize(13), style.TextColor(colAccent.Alpha(0.8)))
						ui.Text(i18n.T("新建")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(colAccent.Alpha(0.85)), style.SingleLine(true))
					})
					footAdd.OnClick(func() {
						createBoardRecordInBucket(st, db, groupProp, grpCfg, g, nil, nil, database.RecordGroup{}, opts)
					})
				}
			})
		})
	})
}

func renderBoardCard(
	st *State,
	view *database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	rec *database.Record,
	fromGroupKey string,
	fromSubKey string,
	restIndex int,
	bcfg database.BoardViewConfig,
	covH float32,
	cardProps []database.Property,
	colAccent style.Color,
	opts Options,
	pal Palette,
) {
	borderCol := pal.Border.Alpha(0.85)
	cardBg := pal.Paper
	tintBg, tintAccent, tinted := tintedRowBackground(pal, res, rec.ID)
	if tinted {
		cardBg = tintBg
	}
	isFocused := func() bool { return st.boardFocusSig.Get() == rec.ID }
	card := ui.Column().Key("bcard:" + fromGroupKey + ":" + fromSubKey + ":" + rec.ID)

	if !opts.ReadOnly {
		card.Drag(boardCardDrag{
			state:        st,
			recordID:     rec.ID,
			fromGroupKey: fromGroupKey,
			fromSubKey:   fromSubKey,
		})
	}

	if !opts.ReadOnly {
		dragging := ui.NewSignal(false)
		card.OnPointer(func(ev ui.PointerEvent) { st.Motion.pointer = ev.Window })
		card.OnDragging(func(active bool) {
			dragging.Set(active)
			if active {
				st.BoardDrag.startOrUpdateGrab(st, rec, card, fromGroupKey, fromSubKey, restIndex, colAccent)
				st.BoardDrag.move(st, st.Motion.pointer)
			} else {
				// MyGo ends dragging on the source before delivering the target's drop.
				ui.Current().Post(func() {
					if st.BoardDrag.grab.matchesCard(rec.ID, fromGroupKey, fromSubKey) {
						st.BoardDrag.startSettle(st, false)
					}
				})
			}
			st.Motion.animate()
		})
		card.Style(style.When(dragging, style.Position(style.Absolute), style.Opacity(0)))
	}

	card.Style(style.Radius(11)).Style(style.Background(cardBg)).Style(style.BorderWidth(1), style.BorderColor(borderCol)).
		Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.ShadowEdge})).Style(style.Cursor(style.CursorPointer)).Style(style.Overflow(style.Clip)).
		Focusable().Role(ui.RoleListItem).Label(rec.Title).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: boardListAnim, Position: true, Colors: true, Shadow: true, ExitDuration: 150 * time.Millisecond, Opacity: true, Pose: true}), style.Enter(style.Y(-6), style.Scale(0.97), style.Opacity(0.78)), style.Exit(style.Scale(0.95), style.Opacity(0))))

	st.BoardDrag.mountedCards = append(st.BoardDrag.mountedCards, boardCardFrame{
		recordID: rec.ID,
		groupKey: fromGroupKey,
		subKey:   fromSubKey,
		index:    restIndex,
		element:  card, r: card.Bounds(),
		target: card.LayoutBounds(),
	})

	if tinted {
		card.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 3, H: r.H}, tintAccent, 0)
		})
	}
	st.Motion.drawPulse(card, rec.ID, 11, colAccent)

	if st.BoardFocusedCardID == rec.ID && st.BoardFocusPending {
		card.Focus()
		st.BoardFocusPending = false
	}
	card.Style(style.Dynamic(func() style.Attr {
		if isFocused() {
			return style.Of(style.BorderWidth(1.5), style.BorderColor(pal.Accent))
		}
		return style.Of(style.BorderWidth(1), style.BorderColor(borderCol), style.Hover(style.BorderWidth(1), style.BorderColor(pal.BorderStrong)))
	}))
	card.Style(style.Hover(style.Shadow(style.BoxShadow{Y: 6, Blur: 16, Spread: -3, Color: pal.ShadowEdge})))
	applyCardHoverLift(card, false)
	card.OnFocus(func(focused bool) {
		if focused {
			st.BoardFocusedCardID = rec.ID
			st.boardFocusSig.Set(rec.ID)
		}
	})
	if !opts.ReadOnly {
		// DayFlow keyboard card move: Alt+Left/Right between columns, Alt+Up/Down within column.

		card.OnShortcut(ui.Alt, ui.KeyLeft, func() { moveBoardCardHoriz(st, view, res, db, rec, fromGroupKey, fromSubKey, -1, opts) })
		card.OnShortcut(ui.Alt, ui.KeyRight, func() { moveBoardCardHoriz(st, view, res, db, rec, fromGroupKey, fromSubKey, 1, opts) })
		card.OnShortcut(ui.Alt, ui.KeyUp, func() { moveBoardCardVert(st, view, res, fromGroupKey, rec.ID, -1, opts) })
		card.OnShortcut(ui.Alt, ui.KeyDown, func() { moveBoardCardVert(st, view, res, fromGroupKey, rec.ID, 1, opts) })
	}

	attachRecordContextMenu(card, st, rec, opts)

	childClicked := new(bool)
	card.Children(func() {
		renderBoardCardContent(st, db, rec, bcfg, covH, cardProps, opts, pal, childClicked)
	})

	card.OnClick(func() {
		if *childClicked {
			*childClicked = false
			return
		}
		if opts.OnOpenRecord != nil {
			st.BoardFocusedCardID = rec.ID
			st.boardFocusSig.Set(rec.ID)
			opts.OnOpenRecord(rec, resolveCardOpenMode(*view))
		}
	})
}

func renderBoardCardContent(
	st *State,
	db *database.Database,
	rec *database.Record,
	bcfg database.BoardViewConfig,
	covH float32,
	cardProps []database.Property,
	opts Options,
	pal Palette,
	consumed *bool,
) {
	renderCardPreview(db, rec, bcfg.CoverSource, bcfg.FitImage, covH, false, opts, pal)
	ui.Column().Key("bcard-body").Style(style.Padding(10, 11), style.Gap(6), style.MinWidth(0)).Children(func() {
		priProp, dateProp, personProp, extraProps := splitDayflowBoardProps(db, bcfg, cardProps)

		// Title + DayFlow 3-bar Priority Signal Indicator in Head Row.
		if priProp != nil && !rec.ValueFor(*priProp).IsEmpty() {
			ui.Row().Key("bcard-head").Style(style.Gap(6), style.Align(style.Start), style.MinWidth(0)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderCardTitleRow(st, db, rec, true, true, opts, pal, consumed)
				})
				renderDayflowPriorityBadge(st, rec, *priProp, opts, pal, consumed)
			})
		} else {
			renderCardTitleRow(st, db, rec, true, true, opts, pal, consumed)
		}

		if len(extraProps) > 0 {
			renderCardProperties(st, rec, extraProps, false, opts, pal, consumed)
		}

		renderDayflowCardFooter(st, db, rec, dateProp, personProp, opts, pal, consumed)
	})
}

func renderBoardSwimlanes(
	st *State,
	view database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	groupProp database.Property,
	subProp database.Property,
	subCfg database.GroupConfig,
	bcfg database.BoardViewConfig,
	colW, covH float32,
	cardProps []database.Property,
	personProp *database.Property,
	opts Options,
	pal Palette,
) {
	lanes := collectBoardSwimlanes(res.Groups, subCfg)

	scrollerX := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Key("board-swim-x").TrackScroll(st.BoardScrollX)

	scrollerX.Children(func() {
		ui.Column().Key("board-swim-root").Style(style.Padding(12, 18, 18, 18), style.Gap(8), style.Grow(1), style.MinHeight(0)).Children(func() {
			// Column Header Row aligned with cells below.
			ui.Row().Key("bswim-colhdrs").Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				for _, g := range res.Groups {
					if g.Collapsed {
						hdr := ui.Box().Key("bsw-ch:"+g.Key).Style(style.Width(42), style.Height(34), style.Radius(8), style.Background(columnFillColor(g.Color, bcfg.ColorColumn, pal)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("展开此列") + ": " + g.Label)
						hdr.Children(func() {
							ui.Icon(iconChevronRight).Style(style.FontSize(13), style.TextColor(pal.TextMuted))
						})
						hdr.OnClick(func() {
							vc := view.Clone()
							vc.Group.Collapsed = toggleStringInSlice(slices.Clone(vc.Group.Collapsed), g.Key)
							saveViewAndNotify(st, vc, opts)
						})
						continue
					}
					hdr := ui.Row().Key("bsw-ch:"+g.Key).Style(style.Width(colW), style.Height(36), style.Padding(0, 10), style.Radius(8), style.Background(columnFillColor(g.Color, bcfg.ColorColumn, pal)), style.Gap(6), style.Align(style.Center))
					hdr.Children(func() {
						if g.Color != "" && g.Color != "default" {
							renderTagPill(g.Label, g.Color, groupProp.Type == database.PropStatus, pal)
						} else {
							ui.Text(g.Label).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(pal.Text), style.SingleLine(true))
						}
						if bcfg.ShowCount {
							cnt := len(filterRowsByAssignee(g.Rows, personProp, st.BoardAssigneeFilter.Peek()))
							ui.Textf("%d", cnt).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.SingleLine(true))
						}
						ui.Spacer()
						fold := ui.Box().Key("bsw-fold:"+g.Key).Style(style.Width(22), style.Height(22)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("折叠此列") + ": " + g.Label)
						fold.Style(style.Hover(style.Background(pal.RowHover)))
						fold.Children(func() {
							ui.Icon(iconChevronLeft).Style(style.FontSize(12), style.TextColor(pal.TextMuted))
						})
						fold.OnClick(func() {
							vc := view.Clone()
							vc.Group.Collapsed = toggleStringInSlice(slices.Clone(vc.Group.Collapsed), g.Key)
							saveViewAndNotify(st, vc, opts)
						})
					})
				}
			})

			// Vertically scrollable Swimlane Matrix.
			ui.ScrollView().Key("board-swim-y").TrackScroll(st.BoardScrollY).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Key("bswim-lanes").Style(style.Gap(10)).Children(func() {
					for _, lane := range lanes {
						ln := lane
						ui.Column().Key("bsw-lane:" + ln.key).Style(style.Gap(6)).Children(func() {
							// Swimlane Header.
							lhdr := ui.Row().Key("bsw-lhdr:"+ln.key).Style(style.Height(32), style.Padding(0, 10), style.Radius(7), style.Background(pal.Surface), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
								Role(ui.RoleButton).Label(ln.label)
							lhdr.Style(style.Hover(style.Background(pal.RowHover)))
							lhdr.Children(func() {
								chev := iconChevronDown
								if ln.collapsed {
									chev = iconChevronRight
								}
								ui.Icon(chev).Style(style.FontSize(13), style.TextColor(pal.TextMuted))
								if ln.color != "" && ln.color != "default" {
									renderTagPill(ln.label, ln.color, subProp.Type == database.PropStatus, pal)
								} else {
									ui.Text(ln.label).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(pal.Text), style.SingleLine(true))
								}
								ui.Textf("%d", ln.total).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.SingleLine(true))
							})
							lhdr.OnClick(func() {
								if view.Board != nil && view.Board.SubGroup != nil {
									vc := view.Clone()
									vc.Board.SubGroup.Collapsed = toggleStringInSlice(slices.Clone(vc.Board.SubGroup.Collapsed), ln.key)
									saveViewAndNotify(st, vc, opts)
								}
							})

							if ln.collapsed {
								return
							}

							// Swimlane Cells Row.
							ui.Row().Key("bsw-row:"+ln.key).Style(style.Gap(12), style.Align(style.Stretch)).Children(func() {
								for _, g := range res.Groups {
									bg := columnFillColor(g.Color, bcfg.ColorColumn, pal)
									colAccent := columnAccentColor(g.Color, pal)
									if g.Collapsed {
										cell := ui.Box().Key("bsw-c:"+g.Key).Style(style.Width(42), style.MinHeight(64), style.Radius(9), style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Transparent))
										if !opts.ReadOnly {
											st.BoardDrag.curBuckets = append(st.BoardDrag.curBuckets, boardBucketFrame{
												groupKey:  g.Key,
												groupVal:  g.Value,
												subKey:    ln.key,
												subVal:    ln.val,
												collapsed: true,
												element:   cell, r: cell.Bounds(),
												accent: colAccent,
											})
											cell.OnDragMove(func(d boardCardDrag, at ui.Point) {
												if d.state == st {
													st.BoardDrag.move(st, at)
												}
											})
											cell.OnDrop(func(d boardCardDrag, at ui.Point) {
												if d.state == st {
													st.BoardDrag.move(st, at)
												}
												st.BoardDrag.handleBoardDrop(st, &view, db, res, d, g.Key, g.Value, ln.key, ln.val, true, opts)
											})
											cell.Style(style.Dynamic(func() style.Attr {
												st.BoardDrag.slotVersion.Get()
												if slot := st.BoardDrag.slot; slot.active && slot.collapsed && slot.groupKey == g.Key && slot.subKey == ln.key {
													return style.Of(style.BorderWidth(1.5), style.BorderColor(colAccent), style.Background(pal.AccentSoft))
												}
												return style.Of(style.BorderWidth(1), style.BorderColor(style.Transparent), style.Background(bg))
											}))
										}
										continue
									}

									cellRows := filterRowsByAssignee(ln.cells[g.Key], personProp, st.BoardAssigneeFilter.Peek())
									cell := ui.Column().Key("bsw-cell:"+g.Key).Style(style.Width(colW), style.MinHeight(72), style.Radius(10), style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Transparent), style.Padding(8), style.Gap(7))
									if !opts.ReadOnly {
										restingCount := 0
										for _, r := range cellRows {
											if r != nil && !st.BoardDrag.grab.matchesCard(r.ID, g.Key, ln.key) {
												restingCount++
											}
										}
										st.BoardDrag.curBuckets = append(st.BoardDrag.curBuckets, boardBucketFrame{
											groupKey: g.Key,
											groupVal: g.Value,
											subKey:   ln.key,
											subVal:   ln.val,
											element:  cell, r: cell.Bounds(),
											accent: colAccent,
											count:  restingCount,
										})
										cell.OnDragMove(func(d boardCardDrag, at ui.Point) {
											if d.state == st {
												st.BoardDrag.move(st, at)
											}
										})
										cell.OnDrop(func(d boardCardDrag, at ui.Point) {
											if d.state == st {
												st.BoardDrag.move(st, at)
											}
											st.BoardDrag.handleBoardDrop(st, &view, db, res, d, g.Key, g.Value, ln.key, ln.val, false, opts)
										})
										cell.Style(style.Dynamic(func() style.Attr {
											st.BoardDrag.slotVersion.Get()
											if slot := st.BoardDrag.slot; slot.active && !slot.collapsed && slot.groupKey == g.Key && slot.subKey == ln.key && st.BoardDrag.grab.active && (st.BoardDrag.grab.fromGroupKey != g.Key || st.BoardDrag.grab.fromSubKey != ln.key) {
												return style.Of(style.BorderWidth(1.5), style.BorderColor(colAccent))
											}
											return style.Of(style.BorderWidth(1), style.BorderColor(style.Transparent))
										}))
									}
									cell.Children(func() {
										var ids []string
										for _, rec := range cellRows {
											if rec != nil {
												ids = append(ids, rec.ID)
											}
										}
										index := 0
										for _, rec := range cellRows {
											if rec == nil {
												continue
											}
											if !opts.ReadOnly {
												st.BoardDrag.slotBefore(colAccent, g.Key, ln.key, index, ids)
											}
											renderBoardCard(st, &view, db, res, rec, g.Key, ln.key, index, bcfg, covH, cardProps, colAccent, opts, pal)
											index++
										}
										if !opts.ReadOnly {
											st.BoardDrag.slotBefore(colAccent, g.Key, ln.key, index, ids)
										}
										if !opts.ReadOnly {
											addCell := ui.Row().Key("bsw-add:"+g.Key+":"+ln.key).Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).
												Label(i18n.T("新建") + ": " + g.Label + " / " + ln.label)
											addCell.Style(style.Hover(style.Background(pal.RowHover)))
											addCell.Children(func() {
												ui.Icon(iconPlus).Style(style.FontSize(12), style.TextColor(pal.TextMuted))
												ui.Text(i18n.T("新建")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.SingleLine(true))
											})
											addCell.OnClick(func() {
												lg := database.RecordGroup{Key: ln.key, Label: ln.label, Value: ln.val}
												createBoardRecordInBucket(st, db, groupProp, *view.Group, g, &subProp, &subCfg, lg, opts)
											})
										}
									})
								}
							})
						})
					}
				})
			})
		})
	})
}

func collectBoardSwimlanes(cols []database.RecordGroup, subCfg database.GroupConfig) []boardSwimlane {
	collapsedSet := make(map[string]bool, len(subCfg.Collapsed))
	for _, k := range subCfg.Collapsed {
		collapsedSet[k] = true
	}

	idxMap := make(map[string]int)
	var lanes []boardSwimlane

	for _, col := range cols {
		for _, sub := range col.SubGroups {
			idx, ok := idxMap[sub.Key]
			if !ok {
				idx = len(lanes)
				idxMap[sub.Key] = idx
				lanes = append(lanes, boardSwimlane{
					key:       sub.Key,
					label:     sub.Label,
					color:     sub.Color,
					val:       sub.Value,
					collapsed: collapsedSet[sub.Key],
					cells:     make(map[string][]*database.Record),
				})
			}
			if len(sub.Rows) > 0 {
				lanes[idx].cells[col.Key] = append(lanes[idx].cells[col.Key], sub.Rows...)
				lanes[idx].total += len(sub.Rows)
			}
		}
	}

	if subCfg.HideEmpty {
		lanes = slices.DeleteFunc(lanes, func(l boardSwimlane) bool { return l.total == 0 })
	}
	return lanes
}

func canAddBoardGroup(groupProp database.Property, grp *database.GroupConfig, opts Options) bool {
	if opts.ReadOnly || grp == nil {
		return false
	}
	if groupProp.Type == database.PropSelect {
		return true
	}
	return groupProp.Type == database.PropStatus && !strings.EqualFold(grp.StatusBy, "group")
}

func renderAddBoardGroupSlot(
	st *State,
	groupProp database.Property,
	opts Options,
	pal Palette,
) {
	ui.DynamicOn(st.AddingGroup.Get, func(adding bool) {

		if !adding {
			btn := ui.Row().Key("board-add-grp").Style(style.Width(148), style.Height(38), style.Padding(0, 12), style.Radius(12), style.Gap(6), style.Align(style.Center), style.Background(pal.Surface), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: dbSpringList, Position: true, Colors: true})).Role(ui.RoleButton).Label(i18n.T("添加分组"))

			btn.Style(style.Hover(style.Background(pal.RowHover)))
			btn.Draw(func(p *ui.Painter, r ui.Rect) {
				col := pal.BorderStrong
				if p.Hovered() {
					col = pal.Accent.Alpha(0.55)
				}
				p.StrokeDashed(rectInset(r, 0.5), col, 12, 1.1)
			})
			applyPressSpring(btn, false)
			btn.Children(func() {
				ui.Icon(iconPlus).Style(style.FontSize(13), style.TextColor(pal.TextMuted))
				ui.Text(i18n.T("添加分组")).Style(style.FontSize(13), style.TextColor(pal.TextMuted), style.SingleLine(true))
			})
			btn.OnClick(func() {
				st.CloseToolbarPopovers()
				st.AddingGroup.Set(true)
				st.NewGroupName = ""
				st.NewGroupFocusPending = true
			})
			return
		}

		commit := func() {
			name := strings.TrimSpace(st.NewGroupName)
			st.AddingGroup.Set(false)
			st.NewGroupName = ""
			if name == "" {
				return
			}
			for _, opt := range groupProp.Options {
				if strings.EqualFold(opt.Name, name) {
					return
				}
			}
			updated := groupProp.Clone()
			newOpt := database.SelectOption{
				ID:    "opt_" + database.NewID()[:6],
				Name:  name,
				Color: ensureOptionColor(len(updated.Options)),
			}
			if updated.Type == database.PropStatus {
				newOpt.Group = database.StatusTodo
			}
			updated.Options = append(updated.Options, newOpt)
			if _, err := st.Store.UpdateProperty(updated); err == nil && opts.OnChanged != nil {
				opts.OnChanged(nil)
			}
		}

		ui.Column().Key("board-new-grp-box").Style(style.Width(216), style.Padding(10), style.Radius(12), style.Background(pal.HeaderBg), style.BorderWidth(1), style.BorderColor(pal.Accent), style.Gap(8), style.NoShrink(true)).
			Style(style.Of(ui.Animate(&ui.Transition{Animation: dbSpringSnappy, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Scale(0.96), style.Opacity(0)))).Children(func() {
			in := uimenu.TextInput(&st.NewGroupName)
			in.
				Placeholder(i18n.T("分组名称…")).Label(i18n.T("分组名称")).
				Style(style.Height(30), style.Padding(4, 8), style.Radius(6), style.Background(pal.Paper), style.TextColor(pal.Text))
			if st.NewGroupFocusPending {
				in.Focus()
				st.NewGroupFocusPending = false
			}
			in.OnShortcut(0, ui.KeyEscape, func() {
				st.AddingGroup.Set(false)
				st.NewGroupName = ""
				return
			})
			in.OnSubmit(func() {
				commit()
				return
			})
			ui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
				ui.Button(i18n.T("取消")).Key("bng-cancel").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
					st.AddingGroup.Set(false)
					st.NewGroupName = ""
				})
				ui.PrimaryButton(i18n.T("创建")).Key("bng-ok").Style(style.Height(26), style.Padding(0, 10)).OnClick(func() {
					commit()
				})
			})
		})
	})
}

func columnFillColor(colorName string, colorColumn bool, pal Palette) style.Color {
	if !colorColumn || colorName == "" || colorName == "default" {
		return pal.HeaderBg
	}
	dot := StatusDotColor(pal.Dark, colorName)
	ratio := float32(0.045)
	if pal.Dark {
		ratio = 0.075
	}
	return pal.Paper.Mix(dot, ratio)
}

func resolveGroupDropValue(
	prop database.Property,
	cfg database.GroupConfig,
	rec *database.Record,
	fromKey, toKey string,
	toVal database.Value,
	now time.Time,
) (database.Value, bool) {
	switch prop.Type {
	case database.PropTitle, database.PropCreatedTime, database.PropEditedTime,
		database.PropUniqueID, database.PropFormula, database.PropRollup:
		return database.EmptyValue(), false

	case database.PropStatus:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		if strings.EqualFold(cfg.StatusBy, "group") {
			wantGrp := database.StatusGroup(toKey)
			for _, opt := range prop.Options {
				eff := opt.Group
				if eff == "" {
					eff = database.StatusTodo
				}
				if eff == wantGrp {
					return database.TextValue(opt.Name), true
				}
			}
			return database.EmptyValue(), false
		}
		return database.TextValue(toKey), true

	case database.PropSelect:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		return database.TextValue(toKey), true

	case database.PropCheckbox:
		return database.BoolValue(toKey == "true"), true

	case database.PropMultiSelect, database.PropPerson, database.PropRelation, database.PropFiles:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		var cur []string
		if rec != nil {
			cur = slices.Clone(rec.ValueFor(prop).List)
		}
		if fromKey != "" {
			cur = slices.DeleteFunc(cur, func(s string) bool { return s == fromKey })
		}
		if !slices.Contains(cur, toKey) {
			cur = append(cur, toKey)
		}
		return database.ListValue(cur...), true

	case database.PropDate:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		if cfg.DateBy == "" || cfg.DateBy == "day" {
			return database.DateRangeValue(toKey, "", false), true
		}
		if strings.EqualFold(cfg.DateBy, "relative") && toKey == "today" {
			t := now
			if t.IsZero() {
				t = time.Now()
			}
			return database.DateRangeValue(t.Format("2006-01-02"), "", false), true
		}
		return database.EmptyValue(), false

	case database.PropNumber:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		if cfg.NumberStep > 0 {
			return database.EmptyValue(), false
		}
		return toVal, true

	default:
		if toKey == "" {
			return database.EmptyValue(), true
		}
		return database.TextValue(toKey), true
	}
}

func applyBoardCardDrop(
	st *State,
	view *database.ViewConfig,
	db *database.Database,
	res *database.QueryResult,
	drag boardCardDrag,
	toGroupKey string,
	toGroupVal database.Value,
	toSubKey string,
	toSubVal database.Value,
	beforeRecordID string,
	opts Options,
) {
	if st == nil || st.Store == nil || view == nil || db == nil || opts.ReadOnly {
		return
	}
	if drag.state != nil && drag.state != st {
		return
	}
	rec := st.Store.Record(drag.recordID)
	if rec == nil {
		return
	}

	var edits []database.CellEdit
	if view.Group != nil && view.Group.PropertyID != "" && drag.fromGroupKey != toGroupKey {
		if prop, idx := db.PropertyByID(view.Group.PropertyID); idx >= 0 {
			if nextVal, ok := resolveGroupDropValue(*prop, *view.Group, rec, drag.fromGroupKey, toGroupKey, toGroupVal, opts.Now); ok {
				edits = append(edits, database.CellEdit{
					RecordID: drag.recordID,
					PropID:   prop.ID,
					Value:    nextVal,
				})
			}
		}
	}

	if view.Board != nil && view.Board.SubGroup != nil && view.Board.SubGroup.PropertyID != "" && drag.fromSubKey != toSubKey {
		if subProp, idx := db.PropertyByID(view.Board.SubGroup.PropertyID); idx >= 0 {
			if nextVal, ok := resolveGroupDropValue(*subProp, *view.Board.SubGroup, rec, drag.fromSubKey, toSubKey, toSubVal, opts.Now); ok {
				edits = append(edits, database.CellEdit{
					RecordID: drag.recordID,
					PropID:   subProp.ID,
					Value:    nextVal,
				})
			}
		}
	}

	if len(edits) > 0 {
		affected, err := st.Store.SetCellsBatch(edits)
		if err != nil {
			if opts.OnNotify != nil {
				opts.OnNotify(err.Error())
			}
			return
		}
		if opts.OnChanged != nil {
			opts.OnChanged(affected)
		}
		return
	}

	if beforeRecordID != "" && beforeRecordID != drag.recordID && len(view.Sorts) == 0 {
		reorderRecordRow(st, view, res, drag.recordID, beforeRecordID, opts)
	}
}

func createBoardRecordInBucket(
	st *State,
	db *database.Database,
	groupProp database.Property,
	groupCfg database.GroupConfig,
	g database.RecordGroup,
	subProp *database.Property,
	subCfg *database.GroupConfig,
	subGroup database.RecordGroup,
	opts Options,
) {
	initial := make(map[string]database.Value, 2)
	if groupProp.ID != "" {
		if val, ok := resolveGroupDropValue(groupProp, groupCfg, nil, "", g.Key, g.Value, opts.Now); ok && !val.IsEmpty() {
			initial[groupProp.ID] = val
		}
	}
	if subProp != nil && subCfg != nil {
		if val, ok := resolveGroupDropValue(*subProp, *subCfg, nil, "", subGroup.Key, subGroup.Value, opts.Now); ok && !val.IsEmpty() {
			initial[subProp.ID] = val
		}
	}
	createRecordWithInitial(st, db, initial, opts)
}

func reorderBoardGroup(
	st *State,
	view *database.ViewConfig,
	res *database.QueryResult,
	fromKey, toKey string,
	opts Options,
) {
	if view == nil || view.Group == nil || res == nil || len(res.Groups) == 0 || opts.ReadOnly {
		return
	}
	order := make([]string, len(res.Groups))
	for i, g := range res.Groups {
		order[i] = g.Key
	}
	fromIdx := slices.Index(order, fromKey)
	toIdx := slices.Index(order, toKey)
	if fromIdx < 0 || toIdx < 0 || fromIdx == toIdx {
		return
	}
	order = slices.Delete(order, fromIdx, fromIdx+1)
	order = slices.Insert(order, toIdx, fromKey)

	vc := view.Clone()
	vc.Group.Sort = "manual"
	vc.Group.Order = order
	saveViewAndNotify(st, vc, opts)
}
