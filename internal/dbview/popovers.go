package dbview

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cellPopover(
	anchor ui.Element,
	st *State,
	rec *database.Record,
	prop database.Property,
	opts Options,
	pal Palette,
) {
	styledPopover("cell-pop:"+rec.ID+":"+prop.ID, anchor, st.EditPopoverOpen, pal, func() {
		switch prop.Type {
		case database.PropSelect, database.PropMultiSelect, database.PropStatus:
			optionCellPopover(st, rec, prop, opts, pal)
		case database.PropDate:
			dateCellPopover(st, rec, prop, opts, pal)
		case database.PropRelation:
			relationCellPopover(st, rec, prop, opts, pal)
		case database.PropPerson, database.PropFiles:
			listCellPopover(st, rec, prop, opts, pal)
		}
	})
}

func optionCellPopover(
	st *State,
	rec *database.Record,
	prop database.Property,
	opts Options,
	pal Palette,
) {
	val := rec.ValueFor(prop)
	isMulti := prop.Type == database.PropMultiSelect

	selectedMap := map[string]bool{}
	if isMulti {
		for _, item := range val.List {
			selectedMap[strings.ToLower(item)] = true
		}
	} else if !val.IsEmpty() {
		selectedMap[strings.ToLower(val.Text)] = true
	}

	commitOption := func(name string) {
		if isMulti {
			cur := slices.Clone(val.List)
			idx := slices.IndexFunc(cur, func(x string) bool { return strings.EqualFold(x, name) })
			if idx >= 0 {
				cur = slices.Delete(cur, idx, idx+1)
			} else {
				cur = append(cur, name)
			}
			st.setCellAndNotify(rec.ID, prop.ID, database.ListValue(cur...), opts)
		} else {
			st.setCellAndNotify(rec.ID, prop.ID, database.TextValue(name), opts)
			st.EditPopoverOpen.Set(false)
		}
	}

	createAndSelect := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		updated := prop.Clone()
		exists := false
		for _, opt := range updated.Options {
			if strings.EqualFold(opt.Name, name) {
				name = opt.Name
				exists = true
				break
			}
		}
		if !exists {
			newOpt := database.SelectOption{
				ID:    "opt_" + database.NewID()[:6],
				Name:  name,
				Color: ensureOptionColor(len(updated.Options)),
			}
			if prop.Type == database.PropStatus {
				newOpt.Group = database.StatusTodo
			}
			updated.Options = append(updated.Options, newOpt)
			if _, err := st.Store.UpdateProperty(updated); err == nil {
				if opts.OnChanged != nil {
					opts.OnChanged(nil)
				}
			}
		}
		st.EditOptionQuery = ""
		commitOption(name)
	}

	ui.Column().Key("opt-pop").Style(style.Width(248), style.Gap(6), style.Padding(4)).Children(func() {
		in := uimenu.TextInput(&st.EditOptionQuery)
		in.
			Placeholder(i18n.T("搜索或输入新选项…")).Label(i18n.T("选项搜索")).
			Style(style.Height(30), style.Padding(4, 8), style.Radius(6), style.Background(pal.Surface), style.TextColor(pal.Text)).AutoFocus()
		in.OnSubmit(func() {
			createAndSelect(st.EditOptionQuery)
			return
		})

		q := strings.ToLower(strings.TrimSpace(st.EditOptionQuery))
		exactMatch := false
		for _, opt := range prop.Options {
			if strings.EqualFold(opt.Name, strings.TrimSpace(st.EditOptionQuery)) {
				exactMatch = true
				break
			}
		}

		listBox := ui.ScrollView().Key("opt-scroll").Style(style.MaxHeight(240), style.MinWidth(0))
		listBox.Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				renderOptionRow := func(opt database.SelectOption, idx int) {
					picked := selectedMap[strings.ToLower(opt.Name)]
					row := ui.Row().Key("opt:"+opt.ID).
						Style(style.Height(30), style.Padding(0, 6), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer))
					row.Style(style.Hover(style.Background(pal.RowHover)))
					row.Children(func() {
						renderTagPill(opt.Name, opt.Color, prop.Type == database.PropStatus, pal)
						ui.Spacer()
						if picked {
							ui.Icon(iconCheck).Style(style.FontSize(13), style.TextColor(pal.Accent))
						}
						menuBtn := ui.Box().Key("opt-more:"+opt.ID).Style(style.Width(22), style.Height(22)).Style(style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
							Role(ui.RoleMenuButton).Label(i18n.T("选项设置"))
						menuBtn.Style(style.Hover(style.Background(pal.Surface)))
						menuBtn.Children(func() {
							ui.Text("•••").Style(style.FontSize(11), style.TextColor(pal.TextMuted))
						})
						menuBtn.PopoverMenuButton(func(m *ui.Menu) {
							dbSubmenuItem(m, iconPalette, i18n.T("标签颜色"), func(sub *ui.Menu) {
								for _, col := range database.OptionColors {
									colName := col
									dbColorMenuItem(sub, pal.Dark, colName).Checked(opt.Color == colName).OnClick(func() {
										updated := prop.Clone()
										if idx < len(updated.Options) {
											updated.Options[idx].Color = colName
											_, _ = st.Store.UpdateProperty(updated)
											if opts.OnChanged != nil {
												opts.OnChanged(nil)
											}
										}
									})
								}
							})
							if prop.Type == database.PropStatus {
								dbSubmenuItem(m, iconLayers, i18n.T("所属状态组"), func(sub *ui.Menu) {
									for _, sg := range []struct {
										g     database.StatusGroup
										label string
									}{
										{database.StatusTodo, i18n.T("未开始")},
										{database.StatusInProgress, i18n.T("进行中")},
										{database.StatusComplete, i18n.T("已完成")},
									} {
										sub.Item(sg.label).Checked(opt.Group == sg.g).OnClick(func() {
											updated := prop.Clone()
											if idx < len(updated.Options) {
												updated.Options[idx].Group = sg.g
												_, _ = st.Store.UpdateProperty(updated)
												if opts.OnChanged != nil {
													opts.OnChanged(nil)
												}
											}
										})
									}
								})
							}
							m.Separator()
							dbDangerMenuItem(m, iconTrash, i18n.T("删除选项")).OnClick(func() {
								updated := prop.Clone()
								if idx < len(updated.Options) {
									updated.Options = slices.Delete(updated.Options, idx, idx+1)
									_, _ = st.Store.UpdateProperty(updated)
									if opts.OnChanged != nil {
										opts.OnChanged(nil)
									}
								}
							})
						}, dbGlassMenuBtnOptions())
					})
					row.OnClick(func() {
						commitOption(opt.Name)
					})
				}

				if prop.Type == database.PropStatus {
					groups := []struct {
						g     database.StatusGroup
						label string
					}{
						{database.StatusTodo, i18n.T("未开始")},
						{database.StatusInProgress, i18n.T("进行中")},
						{database.StatusComplete, i18n.T("已完成")},
					}
					for _, grp := range groups {
						var groupIndices []int
						for i, opt := range prop.Options {
							og := opt.Group
							if og == "" {
								og = database.StatusTodo
							}
							if og == grp.g && (q == "" || strings.Contains(strings.ToLower(opt.Name), q)) {
								groupIndices = append(groupIndices, i)
							}
						}
						if len(groupIndices) == 0 {
							continue
						}
						ui.Text(grp.label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextMuted), style.Padding(4, 6, 2, 6))
						for _, idx := range groupIndices {
							renderOptionRow(prop.Options[idx], idx)
						}
					}
				} else {
					for i, opt := range prop.Options {
						if q != "" && !strings.Contains(strings.ToLower(opt.Name), q) {
							continue
						}
						renderOptionRow(opt, i)
					}
				}

				if trimmed := strings.TrimSpace(st.EditOptionQuery); trimmed != "" && !exactMatch {
					createRow := ui.Row().Key("opt-create").Style(style.Height(30), style.Padding(0, 8), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Background(pal.AccentSoft))
					createRow.Children(func() {
						ui.Icon(iconPlus).Style(style.FontSize(13), style.TextColor(pal.Accent))
						ui.Textf(i18n.T("创建「%s」"), trimmed).Style(style.FontSize(12.5), style.TextColor(pal.Accent), style.SingleLine(true))
					})
					createRow.OnClick(func() {
						createAndSelect(trimmed)
					})
				}
			})
		})

		if !val.IsEmpty() {
			clearRow := ui.Row().Key("opt-clear").Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer))
			clearRow.Style(style.Hover(style.Background(pal.RowHover)))
			clearRow.Children(func() {
				ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(pal.TextMuted))
				ui.Text(i18n.T("清除")).Style(style.FontSize(12), style.TextColor(pal.TextMuted))
			})
			clearRow.OnClick(func() {
				st.setCellAndNotify(rec.ID, prop.ID, database.EmptyValue(), opts)
				st.EditPopoverOpen.Set(false)
			})
		}
	})
}

func dateCellPopover(
	st *State,
	rec *database.Record,
	prop database.Property,
	opts Options,
	pal Palette,
) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}

	commitDate := func() {
		start := strings.TrimSpace(st.EditDateStart)
		end := ""
		if st.EditDateHasEnd {
			end = strings.TrimSpace(st.EditDateEnd)
		}
		if start == "" {
			st.setCellAndNotify(rec.ID, prop.ID, database.EmptyValue(), opts)
			return
		}
		val := database.DateRangeValue(start, end, st.EditDateIncludeTime)
		st.setCellAndNotify(rec.ID, prop.ID, val, opts)
	}

	ui.Column().Key("date-pop").Style(style.Width(272), style.Gap(8), style.Padding(6)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			startIn := uimenu.TextInput(&st.EditDateStart)
			startIn.
				Placeholder("YYYY-MM-DD").Label(i18n.T("开始日期")).
				Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(2, 8), style.Radius(6), style.Background(pal.Surface), style.TextColor(pal.Text))
			if startIn.Focused() {
				st.EditDateEditingEnd = false
			}
			startIn.OnSubmit(func() {
				commitDate()
			})
			if st.EditDateHasEnd {
				ui.Text("→").Style(style.FontSize(12), style.TextColor(pal.TextMuted))
				endIn := uimenu.TextInput(&st.EditDateEnd)
				endIn.
					Placeholder("YYYY-MM-DD").Label(i18n.T("结束日期")).
					Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(2, 8), style.Radius(6), style.Background(pal.Surface), style.TextColor(pal.Text))
				if endIn.Focused() {
					st.EditDateEditingEnd = true
				}
				endIn.OnSubmit(func() {
					commitDate()
				})
			}
		})

		date := ui.NewSignal(st.EditDateCursor)
		cal := ui.Calendar(date).Key("date-cal").OnChange(func() { st.EditDateCursor = date.Peek() })
		cal.OnChange(func() {
			chosen := st.EditDateCursor.Format("2006-01-02")
			if st.EditDateHasEnd && st.EditDateEditingEnd {
				st.EditDateEnd = chosen
			} else {
				st.EditDateStart = chosen
			}
			commitDate()
		})

		ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(i18n.T("结束日期")).Style(style.FontSize(12.5), style.TextColor(pal.Text))
			toggleValue := ui.NewSignal(st.EditDateHasEnd)
			sw := ui.Switch(toggleValue, "").Key("date-has-end").Label(i18n.T("结束日期")).OnChange(func() { st.EditDateHasEnd = toggleValue.Peek() })
			sw.OnChange(func() {
				if !st.EditDateHasEnd {
					st.EditDateEnd = ""
				} else if st.EditDateEnd == "" {
					st.EditDateEnd = st.EditDateStart
				}
				commitDate()
			})
		})

		ui.Row().Style(style.Gap(6)).Children(func() {
			ui.Button(i18n.T("今天")).Key("date-today").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
				d := now.Format("2006-01-02")
				st.EditDateCursor = now
				if st.EditDateHasEnd && st.EditDateEditingEnd {
					st.EditDateEnd = d
				} else {
					st.EditDateStart = d
				}
				commitDate()
			})
			ui.Button(i18n.T("明天")).Key("date-tomorrow").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
				tm := now.AddDate(0, 0, 1)
				d := tm.Format("2006-01-02")
				st.EditDateCursor = tm
				if st.EditDateHasEnd && st.EditDateEditingEnd {
					st.EditDateEnd = d
				} else {
					st.EditDateStart = d
				}
				commitDate()
			})
			ui.Button(i18n.T("下周")).Key("date-nextweek").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
				nw := now.AddDate(0, 0, 7)
				d := nw.Format("2006-01-02")
				st.EditDateCursor = nw
				if st.EditDateHasEnd && st.EditDateEditingEnd {
					st.EditDateEnd = d
				} else {
					st.EditDateStart = d
				}
				commitDate()
			})
			ui.Spacer()
			ui.Button(i18n.T("清除")).Key("date-clear").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
				st.EditDateStart = ""
				st.EditDateEnd = ""
				st.EditDateHasEnd = false
				commitDate()
				st.EditPopoverOpen.Set(false)
			})
		})
	})
}

func listCellPopover(
	st *State,
	rec *database.Record,
	prop database.Property,
	opts Options,
	pal Palette,
) {
	val := rec.ValueFor(prop)
	items := slices.Clone(val.List)

	addItem := func() {
		item := strings.TrimSpace(st.EditListItemDraft)
		if item == "" {
			return
		}
		if !slices.Contains(items, item) {
			if prop.Type == database.PropRelation && prop.Relation != nil && prop.Relation.LimitOne {
				items = []string{item}
			} else {
				items = append(items, item)
			}
			st.setCellAndNotify(rec.ID, prop.ID, database.ListValue(items...), opts)
		}
		st.EditListItemDraft = ""
	}

	ui.Column().Key("list-pop").Style(style.Width(240), style.Gap(6), style.Padding(6)).Children(func() {
		ui.Row().Style(style.Gap(6)).Children(func() {
			in := uimenu.TextInput(&st.EditListItemDraft)
			in.
				Placeholder(i18n.T("输入名称后回车添加…")).Label(prop.Name).
				Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(2, 8), style.Radius(6), style.Background(pal.Surface), style.TextColor(pal.Text)).AutoFocus()
			in.OnSubmit(func() {
				addItem()
			})
			ui.Button(i18n.T("添加")).Key("list-add-btn").Style(style.Height(28), style.Padding(0, 8)).OnClick(func() {
				addItem()
			})
		})

		if len(items) == 0 {
			ui.Text(i18n.T("暂无条目")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.Padding(4, 2))
		} else {
			for i, item := range items {
				idx := i
				ui.Row().Key(fmt.Sprintf("item:%d:%s", i, item)).Style(style.Height(28), style.Padding(0, 6), style.Radius(6), style.Align(style.Center), style.Background(pal.Surface)).Children(func() {
					ui.Text(item).Style(style.FontSize(12.5), style.TextColor(pal.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					del := ui.Box().Key("rm").Style(style.Width(20), style.Height(20)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
						Role(ui.RoleButton).Label(i18n.T("移除"))
					del.Style(style.Hover(style.Background(pal.RowHover)))
					del.Children(func() {
						ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(pal.TextMuted))
					})
					del.OnClick(func() {
						next := slices.Delete(slices.Clone(items), idx, idx+1)
						st.setCellAndNotify(rec.ID, prop.ID, database.ListValue(next...), opts)
					})
				})
			}
		}
	})
}

func relationCellPopover(
	st *State,
	rec *database.Record,
	prop database.Property,
	opts Options,
	pal Palette,
) {
	val := rec.ValueFor(prop)
	items := slices.Clone(val.List)
	cands := st.Store.RelationCandidates(prop)
	targetDB := ""
	limitOne := false
	if prop.Relation != nil {
		targetDB = prop.Relation.TargetDB
		limitOne = prop.Relation.LimitOne
	}

	toggleRef := func(ref string) {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return
		}
		if idx := slices.IndexFunc(items, func(s string) bool { return strings.EqualFold(s, ref) }); idx >= 0 {
			next := slices.Delete(slices.Clone(items), idx, idx+1)
			st.setCellAndNotify(rec.ID, prop.ID, database.ListValue(next...), opts)
			return
		}
		var next []string
		if limitOne {
			next = []string{ref}
			st.EditPopoverOpen.Set(false)
		} else {
			next = append(slices.Clone(items), ref)
		}
		st.setCellAndNotify(rec.ID, prop.ID, database.ListValue(next...), opts)
	}

	candTitle := func(ref string) string {
		for _, cand := range cands {
			if strings.EqualFold(cand.Ref, ref) || strings.EqualFold(cand.Title, ref) || strings.EqualFold(cand.Path, ref) {
				if cand.Icon != "" {
					return cand.Icon + " " + cand.Title
				}
				return cand.Title
			}
		}
		return ref
	}

	openRef := func(ref string) {
		st.EditPopoverOpen.Set(false)
		if opts.OnOpenRelationTarget != nil {
			opts.OnOpenRelationTarget(targetDB, ref)
			return
		}
		if targetDB == "" && opts.OnOpenRecord != nil {
			if tr := database.MatchRelationRecord(st.Store.Records(), ref); tr != nil {
				opts.OnOpenRecord(tr, OpenSidePeek)
			}
		}
	}

	ui.Column().Key("rel-pop").Style(style.Width(282), style.Gap(8), style.Padding(6)).Children(func() {
		ui.Text(i18n.T("已关联记录")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(pal.TextMuted))
		if len(items) == 0 {
			ui.Text(i18n.T("尚未关联记录")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.Padding(0, 2))
		} else {
			ui.Column().Key("rel-linked").Style(style.Gap(3)).Children(func() {
				for i, ref := range items {
					curRef := ref
					ui.Row().Key(fmt.Sprintf("rl:%d:%s", i, curRef)).Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Background(pal.AccentSoft)).Children(func() {
						ui.Icon(iconPropRelation).Style(style.FontSize(12), style.TextColor(pal.Accent))
						ui.Text(candTitle(curRef)).Style(style.FontSize(12.5), style.TextColor(pal.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))

						if opts.OnOpenRelationTarget != nil || (targetDB == "" && opts.OnOpenRecord != nil) {
							goBtn := ui.Box().Key("open").Style(style.Width(20), style.Height(20)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
								Role(ui.RoleButton).Label(i18n.T("打开") + ": " + curRef).Tooltip(i18n.T("打开记录"))
							goBtn.Style(style.Hover(style.Background(pal.RowHover)))
							goBtn.Children(func() {
								ui.Icon(iconExternal).Style(style.FontSize(11), style.TextColor(pal.Accent))
							})
							goBtn.OnClick(func() {
								openRef(curRef)
								return
							})
						}

						rm := ui.Box().Key("rm").Style(style.Width(20), style.Height(20)).Style(style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
							Role(ui.RoleButton).Label(i18n.T("移除") + ": " + curRef)
						rm.Style(style.Hover(style.Background(pal.RowHover)))
						rm.Children(func() {
							ui.Icon(iconX).Style(style.FontSize(11), style.TextColor(pal.TextMuted))
						})
						rm.OnClick(func() {
							toggleRef(curRef)
						})
					})
				}
			})
		}
		in := uimenu.BoundTextInput(st.RelationQuery)
		in.
			Placeholder(i18n.T("搜索关联记录…")).Label(i18n.T("搜索关联记录")).
			Style(style.Height(30), style.Padding(4, 8), style.Radius(6), style.Background(pal.Surface), style.TextColor(pal.Text)).AutoFocus()

		matches := func(query string) []database.RelationCandidate {
			q := strings.ToLower(strings.TrimSpace(query))
			var filtered []database.RelationCandidate
			for _, cand := range cands {
				if q == "" || strings.Contains(strings.ToLower(cand.Title), q) || strings.Contains(strings.ToLower(cand.Ref), q) {
					filtered = append(filtered, cand)
				}
			}
			return filtered
		}
		in.OnSubmit(func() {
			filtered := matches(st.RelationQuery.Peek())
			if len(filtered) > 0 {
				toggleRef(filtered[0].Ref)
			} else if raw := strings.TrimSpace(st.RelationQuery.Peek()); raw != "" {
				toggleRef(raw)
			}
			st.RelationQuery.Set("")
			return
		})

		ui.DynamicOn(st.RelationQuery.Get, func(query string) {
			filtered := matches(query)
			ui.ScrollView().Key("rel-cand-scroll").Style(style.MaxHeight(196), style.MinWidth(0)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					if len(filtered) == 0 {

						ui.Text(i18n.T("无匹配的可关联记录")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.Padding(6, 4))
						return
					}
					for i, cand := range filtered {
						rc := cand
						linked := slices.ContainsFunc(items, func(s string) bool { return strings.EqualFold(s, rc.Ref) })
						row := ui.Row().Key(fmt.Sprintf("rc:%d:%s", i, rc.Ref)).Style(style.Height(30), style.Padding(0, 8), style.Radius(6), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).
							Role(ui.RoleOption).AccessSelected(linked).Label(rc.Title)
						row.Style(style.Hover(style.Background(pal.RowHover)))
						row.Children(func() {
							if rc.Icon != "" {
								ui.Text(rc.Icon).Style(style.FontSize(13), style.NoWrap(true))
							} else {

								ui.Icon(iconFileDoc).Style(style.FontSize(12.5), style.TextColor(pal.TextMuted))
							}

							ui.Text(rc.Title).Style(style.FontSize(12.5), style.TextColor(pal.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))

							if linked {

								ui.Icon(iconCheck).Style(style.FontSize(13), style.TextColor(pal.Accent))
							}
						})
						row.OnClick(func() {
							toggleRef(rc.Ref)
						})
					}
				})
			})
		})
	})
}

func colorLabel(name string) string {
	switch name {
	case "default":
		return i18n.T("默认")
	case "gray":
		return i18n.T("灰色")
	case "brown":
		return i18n.T("棕色")
	case "orange":
		return i18n.T("橙色")
	case "yellow":
		return i18n.T("黄色")
	case "green":
		return i18n.T("绿色")
	case "blue":
		return i18n.T("蓝色")
	case "purple":
		return i18n.T("紫色")
	case "pink":
		return i18n.T("粉色")
	case "red":
		return i18n.T("红色")
	default:
		return name
	}
}
