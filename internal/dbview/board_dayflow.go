package dbview

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func columnAccentColor(colorName string, pal Palette) style.Color {
	if colorName == "" || colorName == "default" {
		return pal.Accent
	}
	return StatusDotColor(pal.Dark, colorName)
}

func collectBoardAssignees(res *database.QueryResult, personProp *database.Property) []string {
	if res == nil || personProp == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, r := range res.Rows {
		if r == nil {
			continue
		}
		for _, n := range extractAssigneeNames(r, personProp) {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

func filterRowsByAssignee(rows []*database.Record, personProp *database.Property, filter string) []*database.Record {
	if filter == "" || personProp == nil {
		return rows
	}
	var out []*database.Record
	for _, r := range rows {
		if r == nil {
			continue
		}
		for _, n := range extractAssigneeNames(r, personProp) {
			if n == filter {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

func personInitial(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(s)
	return strings.ToUpper(string(r))
}

func renderPersonAvatarCircle(name string, size float32, ringColor style.Color) ui.Element {
	bg := personAvatarColor(name)
	el := ui.Box().Style(style.Width(size), style.Height(size)).Style(style.Radius(size*0.5), style.Background(bg), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	if ringColor.A > 0 {
		el.Style(style.BorderWidth(1.5), style.BorderColor(ringColor))
	}
	el.Children(func() {
		ui.Text(personInitial(name)).Style(style.FontSize(size*0.46), style.FontWeight(600), style.TextColor(solidAvatarTextColor()), style.NoWrap(true))
	})
	return el
}

func renderBoardSubToolbar(
	st *State,
	view *database.ViewConfig,
	db *database.Database,
	bcfg database.BoardViewConfig,
	groupProp database.Property,
	personProp *database.Property,
	assignees []string,
	opts Options,
	pal Palette,
) {
	ui.Row().Key("board-subtb").Style(style.Height(36), style.Padding(2, 22), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Border.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		groupLabel := groupProp.Name
		if groupProp.ID == "" {
			groupLabel = i18n.T("未分组")
		}
		// Group-by pill selector.
		grpBtn := ui.Row().Key("board-grp-pick").Style(style.Height(26), style.Padding(0, 9), style.Radius(7), style.Gap(5), style.Background(pal.Surface), style.BorderWidth(1), style.BorderColor(pal.Border.Alpha(0.75)), style.Align(style.Center), style.Cursor(style.CursorPointer), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).Role(ui.RoleMenuButton).
			Label(i18n.T("分组方式") + ": " + groupLabel)

		grpBtn.Style(style.Hover(style.Background(pal.RowHover), style.BorderWidth(1), style.BorderColor(pal.BorderStrong)))
		applyPressSpring(grpBtn, false)
		grpBtn.Children(func() {
			ui.Text(i18n.T("分组方式")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.NoWrap(true))
			ui.Text(groupLabel).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.Text), style.NoWrap(true))
			ui.Icon(iconChevronDown).Style(style.FontSize(12), style.TextColor(pal.TextMuted))
		})
		grpBtn.PopoverMenuButton(func(m *ui.Menu) {
			m.Item(i18n.T("不分组")).Checked(groupProp.ID == "").OnClick(func() {
				vc := view.Clone()
				vc.Group = nil
				saveViewAndNotify(st, vc, opts)
			})
			var hasGroupProps bool
			for _, p := range db.Properties {
				if p.Type == database.PropTitle {
					continue
				}
				if !hasGroupProps {
					m.Separator()
					hasGroupProps = true
				}
				cand := p
				m.Item(cand.Name).Checked(cand.ID == groupProp.ID).OnClick(func() {
					vc := view.Clone()
					vc.Group = &database.GroupConfig{PropertyID: cand.ID}
					if cand.Type == database.PropStatus {
						vc.Group.StatusBy = "option"
					} else if cand.Type == database.PropDate || cand.Type == database.PropCreatedTime || cand.Type == database.PropEditedTime {
						vc.Group.DateBy = "month"
					}
					saveViewAndNotify(st, vc, opts)
				})
			}
			if !opts.ReadOnly {
				m.Separator()
				m.Item("+ " + i18n.T("新建状态列")).OnClick(func() {
					addDefaultStatusProperty(st, db, *view, opts)
				})
			}
		}, dbGlassMenuBtnOptions())

		assigneeLabel := i18n.T("关闭")
		if personProp != nil {
			assigneeLabel = personProp.Name
		}
		assigneeBtn := renderFieldBindingPill("board-assignee-pick", i18n.T("成员"), assigneeLabel, personProp == nil, pal)
		assigneeBtn.PopoverMenuButton(func(m *ui.Menu) {
			isOff := bcfg.AssigneePropID == database.PropBindNone || (personProp == nil && bcfg.AssigneePropID == "")
			m.Item(i18n.T("关闭")).Checked(isOff).OnClick(func() {
				st.BoardAssigneeFilter.Set("")
				vc := view.Clone()
				ensureBoardConfig(&vc).AssigneePropID = database.PropBindNone
				saveViewAndNotify(st, vc, opts)
			})
			cands := assigneePropertiesOf(db)
			if len(cands) > 0 {
				m.Separator()
				for _, p := range cands {
					cand := p
					checked := personProp != nil && personProp.ID == cand.ID && bcfg.AssigneePropID != database.PropBindNone
					m.Item(cand.Name).Checked(checked).OnClick(func() {
						st.BoardAssigneeFilter.Set("")
						vc := view.Clone()
						ensureBoardConfig(&vc).AssigneePropID = cand.ID
						saveViewAndNotify(st, vc, opts)
					})
				}
			}
		}, dbGlassMenuBtnOptions())

		// Overlapping Circular Assignee Filter Avatars matching DayFlow .df-board-people.
		if personProp != nil && len(assignees) > 0 {
			hasFilter := st.BoardAssigneeFilter.Peek() != ""
			ui.Row().Key("board-people").Style(style.Align(style.Center)).Children(func() {
				for idx, person := range assignees {
					name := person
					active := st.BoardAssigneeFilter.Peek() == name
					btn := ui.Box().Key("bp:"+name).Style(style.Width(26), style.Height(26)).Style(style.Radius(13), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
						Label(i18n.T("筛选成员") + ": " + name).Tooltip(name)
					if idx > 0 {
						btn.Style(style.Margin(0, 0, 0, -5))
					}
					if active {
						btn.Style(style.BorderWidth(2), style.BorderColor(pal.Accent))
					} else if hasFilter {
						btn.Style(ui.LiveOpacity(0.36))
					}
					btn.Children(func() {
						renderPersonAvatarCircle(name, 22, pal.Paper)
					})
					btn.OnClick(func() {
						if active {
							st.BoardAssigneeFilter.Set("")
						} else {
							st.BoardAssigneeFilter.Set(name)
						}
					})
				}
			})

			if hasFilter {
				clr := ui.ButtonBase().Key("board-clr-filter").Style(style.Height(24), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("清除筛选"))
				clr.Style(style.Hover(style.Background(pal.RowHover)))
				clr.Children(func() {
					ui.Text(i18n.T("清除筛选")).Style(style.FontSize(12), style.TextColor(pal.TextMuted), style.NoWrap(true))
				})
				clr.OnClick(func() {
					st.BoardAssigneeFilter.Set("")
				})
			}
		}

		ui.Spacer()
	})
}

func canEditBoardOption(groupProp database.Property, grp *database.GroupConfig, groupKey string) bool {
	if groupKey == "" || grp == nil {
		return false
	}
	if groupProp.Type == database.PropSelect {
		return true
	}
	return groupProp.Type == database.PropStatus && !strings.EqualFold(grp.StatusBy, "group")
}

func updateBoardOptionColor(st *State, groupProp database.Property, optionName, colorName string, opts Options) {
	if st == nil || st.Store == nil || opts.ReadOnly {
		return
	}
	updated := groupProp.Clone()
	found := false
	for i := range updated.Options {
		if updated.Options[i].Name == optionName {
			updated.Options[i].Color = colorName
			found = true
			break
		}
	}
	if !found {
		return
	}
	if affected, err := st.Store.UpdateProperty(updated); err == nil && opts.OnChanged != nil {
		opts.OnChanged(affected)
	}
}

func renderBoardColumnRenameBox(
	st *State,
	db *database.Database,
	res *database.QueryResult,
	groupProp database.Property,
	g database.RecordGroup,
	opts Options,
	pal Palette,
) {
	_ = db
	_ = res
	commit := func() {
		oldName := st.BoardRenamingColKey.Peek()
		newName := strings.TrimSpace(st.BoardRenamingColDraft)
		st.BoardRenamingColKey.Set("")
		st.BoardRenamingColDraft = ""
		if newName == "" || newName == oldName || opts.ReadOnly {
			return
		}
		updated := groupProp.Clone()
		for i := range updated.Options {
			if updated.Options[i].Name == oldName {
				updated.Options[i].Name = newName
				break
			}
		}
		if _, err := st.Store.UpdateProperty(updated); err != nil {
			if opts.OnNotify != nil {
				opts.OnNotify(err.Error())
			}
			return
		}
		var edits []database.CellEdit
		for _, r := range g.Rows {
			if r != nil && r.ValueFor(groupProp).Text == oldName {
				edits = append(edits, database.CellEdit{
					RecordID: r.ID,
					PropID:   groupProp.ID,
					Value:    database.TextValue(newName),
				})
			}
		}
		if len(edits) > 0 {
			if affected, err := st.Store.SetCellsBatch(edits); err == nil && opts.OnChanged != nil {
				opts.OnChanged(affected)
			}
		} else if opts.OnChanged != nil {
			opts.OnChanged(nil)
		}
	}

	ui.Row().Key("bcol-rename:"+g.Key).Style(style.Height(42), style.Padding(4, 6), style.Gap(4), style.Align(style.Center), style.Background(pal.Paper), style.BorderWidth(1), style.BorderColor(pal.BorderStrong), style.Radius(8)).Children(func() {
		in := uimenu.TextInput(&st.BoardRenamingColDraft)
		in.
			Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.Padding(2, 6), style.Radius(5), style.Background(pal.Surface), style.TextColor(pal.Text)).Label(i18n.T("重命名列"))
		if st.BoardRenamingColPending {
			in.Focus()
			st.BoardRenamingColPending = false
		}
		in.OnShortcut(0, ui.KeyEscape, func() {
			st.BoardRenamingColKey.Set("")
			st.BoardRenamingColDraft = ""
			return
		})
		in.OnSubmit(func() {
			commit()
			return
		})
		ui.PrimaryButton(i18n.T("保存")).Key("bcol-rok").Style(style.Height(26), style.Padding(0, 8)).OnClick(func() {
			commit()
		})
	})
}

func moveBoardCardHoriz(
	st *State,
	view *database.ViewConfig,
	res *database.QueryResult,
	db *database.Database,
	rec *database.Record,
	fromGroupKey string,
	fromSubKey string,
	dir int,
	opts Options,
) {
	if res == nil || len(res.Groups) == 0 || opts.ReadOnly {
		return
	}
	var visibleGroups []database.RecordGroup
	curIdx := -1
	for _, g := range res.Groups {
		if g.Collapsed {
			continue
		}
		if g.Key == fromGroupKey {
			curIdx = len(visibleGroups)
		}
		visibleGroups = append(visibleGroups, g)
	}
	if curIdx < 0 {
		return
	}
	targetIdx := curIdx + dir
	if targetIdx < 0 || targetIdx >= len(visibleGroups) {
		return
	}
	target := visibleGroups[targetIdx]
	st.BoardFocusedCardID = rec.ID
	st.BoardFocusPending = true
	applyBoardCardDrop(st, view, db, res, boardCardDrag{
		state:        st,
		recordID:     rec.ID,
		fromGroupKey: fromGroupKey,
		fromSubKey:   fromSubKey,
	}, target.Key, target.Value, fromSubKey, database.EmptyValue(), "", opts)
}

func moveBoardCardVert(
	st *State,
	view *database.ViewConfig,
	res *database.QueryResult,
	groupKey string,
	recordID string,
	dir int,
	opts Options,
) {
	if res == nil || len(view.Sorts) > 0 || opts.ReadOnly {
		return
	}
	for _, g := range res.Groups {
		if g.Key != groupKey {
			continue
		}
		idx := -1
		for i, r := range g.Rows {
			if r != nil && r.ID == recordID {
				idx = i
				break
			}
		}
		target := idx + dir
		if idx < 0 || target < 0 || target >= len(g.Rows) || g.Rows[target] == nil {
			return
		}
		st.BoardFocusedCardID = recordID
		st.BoardFocusPending = true
		reorderRecordRow(st, view, res, recordID, g.Rows[target].ID, opts)
		return
	}
}

func isPriorityProperty(p database.Property) bool {
	if p.Type != database.PropSelect && p.Type != database.PropStatus {
		return false
	}
	lower := strings.ToLower(p.Name)
	if strings.Contains(lower, "优先") || strings.Contains(lower, "priority") {
		return true
	}
	for _, opt := range p.Options {
		on := strings.ToLower(opt.Name)
		if strings.HasPrefix(on, "p0") || strings.HasPrefix(on, "p1") || strings.HasPrefix(on, "p2") || on == "high" || on == "medium" || on == "low" {
			return true
		}
	}
	return false
}

func splitDayflowBoardProps(db *database.Database, bcfg database.BoardViewConfig, cardProps []database.Property) (priProp, dateProp, personProp *database.Property, extra []database.Property) {
	priProp = resolveBoardPriorityProp(db, bcfg, cardProps)
	dateProp = resolveBoardDateProp(db, bcfg, cardProps)
	personProp = resolveBoardAssigneeProp(db, bcfg)
	for i := range cardProps {
		p := cardProps[i]
		if priProp != nil && p.ID == priProp.ID {
			continue
		}
		if dateProp != nil && p.ID == dateProp.ID {
			continue
		}
		if personProp != nil && p.ID == personProp.ID {
			continue
		}
		extra = append(extra, p)
	}
	return priProp, dateProp, personProp, extra
}

func renderDayflowPriorityBadge(
	st *State,
	rec *database.Record,
	priProp database.Property,
	opts Options,
	pal Palette,
	consumed *bool,
) {
	val := rec.ValueFor(priProp)
	if val.IsEmpty() {
		return
	}
	opt := findOption(priProp, val.Text)
	level, barCol := priorityLevelAndColor(pal, val.Text, opt)
	popoverOpen := func() bool {
		return !opts.ReadOnly && st.EditPopoverOpen.Get() && st.ActivePopoverRecordID.Get() == rec.ID && st.ActivePopoverPropID.Get() == priProp.ID
	}

	badge := ui.Row().Key("bpri:"+priProp.ID).Style(style.Padding(2, 5), style.Radius(5), style.Gap(4), style.Background(barCol.Alpha(0.11)), style.Align(style.Center), style.NoShrink(true))
	if !opts.ReadOnly {
		badge.Style(style.Cursor(style.CursorPointer))
	}
	badge.Children(func() {
		// Linear/DayFlow 3 ascending priority signal bars.
		bars := ui.Box().Style(style.Width(12), style.Height(11)).Style(style.NoShrink(true))
		bars.Draw(func(p *ui.Painter, r ui.Rect) {
			for b := 0; b < 3; b++ {
				h := float32(3 + b*3)
				x := r.X + 1 + float32(b)*4
				y := r.Y + r.H - 1 - h
				col := barCol
				if b >= level {
					col = barCol.Alpha(0.28)
				}
				p.Fill(ui.Rect{X: x, Y: y, W: 2.5, H: h}, col, 0.75)
			}
		})
		ui.Text(val.Text).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(barCol), style.NoWrap(true))
	})
	badge.OnClick(func() {
		if !opts.ReadOnly {
			if consumed != nil {
				*consumed = true
			}
			st.OpenCellPopover(rec, priProp, opts.Now)
		}
	})
	ui.Show(popoverOpen, func() {
		cellPopover(badge, st, rec, priProp, opts, pal)
	})
}

func renderDayflowCardFooter(
	st *State,
	db *database.Database,
	rec *database.Record,
	dateProp *database.Property,
	personProp *database.Property,
	opts Options,
	pal Palette,
	consumed *bool,
) {
	hasDate := dateProp != nil && !rec.ValueFor(*dateProp).IsEmpty()
	people := extractAssigneeNames(rec, personProp)
	if !hasDate && len(people) == 0 {
		return
	}
	markConsumed := func() {
		if consumed != nil {
			*consumed = true
		}
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	today := dateOnly(now)

	ui.Row().Key("bfoot:"+rec.ID).Style(style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.MinWidth(0)).Children(func() {
		if hasDate {
			dv := rec.ValueFor(*dateProp)
			canEditDate := !opts.ReadOnly && dateProp.Type == database.PropDate
			popoverOpen := func() bool {
				return canEditDate && st.EditPopoverOpen.Get() && st.ActivePopoverRecordID.Get() == rec.ID && st.ActivePopoverPropID.Get() == dateProp.ID
			}

			dueBg := pal.Surface
			dueFg := pal.TextMuted
			label := database.FormatValue(*dateProp, dv)
			if t, _, ok := database.ParseDateString(dv.Date.Start, now.Location()); ok {
				d := dateOnly(t)
				if d.Year() == today.Year() {
					label = fmt.Sprintf(i18n.T("%d/%d"), int(d.Month()), d.Day())
				} else {
					label = d.Format("2006/01/02")
				}
				if dv.Date.End != "" {
					if et, _, okE := database.ParseDateString(dv.Date.End, now.Location()); okE {
						ed := dateOnly(et)
						if ed.After(d) {
							label = fmt.Sprintf("%s–%d/%d", label, int(ed.Month()), ed.Day())
						}
					}
				}
				completed := isRecordCompleted(db, rec)
				if !completed {
					if d.Before(today) {
						dueBg = pal.Danger.Alpha(0.12)
						dueFg = pal.Danger
					} else if d.Equal(today) {
						dueBg = pal.AccentSoft
						dueFg = pal.Accent
					}
				}
			}

			chip := ui.Row().Key("bdue:"+dateProp.ID).Style(style.Height(20), style.Padding(0, 6), style.Radius(5), style.Gap(4), style.Background(dueBg), style.Align(style.Center))
			if canEditDate {
				chip.Style(style.Cursor(style.CursorPointer))
			}
			chip.Children(func() {
				ui.Icon(iconViewCalendar).Style(style.FontSize(10.5), style.TextColor(dueFg))
				ui.Text(label).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(dueFg), style.NoWrap(true))
			})
			chip.OnClick(func() {
				if canEditDate {
					markConsumed()
					st.OpenCellPopover(rec, *dateProp, opts.Now)
				}
			})
			ui.Show(popoverOpen, func() {
				cellPopover(chip, st, rec, *dateProp, opts, pal)
			})
		} else {
			ui.Box()
		}

		if len(people) > 0 && personProp != nil {
			popoverOpen := func() bool {
				return !opts.ReadOnly && st.EditPopoverOpen.Get() && st.ActivePopoverRecordID.Get() == rec.ID && st.ActivePopoverPropID.Get() == personProp.ID
			}
			stack := ui.Row().Key("bpeople:" + personProp.ID).Style(style.Align(style.Center))
			if !opts.ReadOnly {
				stack.Style(style.Cursor(style.CursorPointer))
			}
			stack.Children(func() {
				shown := min(len(people), 3)
				for idx := 0; idx < shown; idx++ {
					av := renderPersonAvatarCircle(people[idx], 20, pal.Paper)
					if idx > 0 {
						av.Style(style.Margin(0, 0, 0, -5))
					}
				}
				if len(people) > 3 {
					ui.Textf("+%d", len(people)-3).Style(style.FontSize(10), style.TextColor(pal.TextMuted), style.Margin(0, 0, 0, 3))
				}
			})
			stack.OnClick(func() {
				if !opts.ReadOnly {
					markConsumed()
					st.OpenCellPopover(rec, *personProp, opts.Now)
				}
			})
			ui.Show(popoverOpen, func() {
				cellPopover(stack, st, rec, *personProp, opts, pal)
			})
		}
	})
}

func isRecordCompleted(db *database.Database, rec *database.Record) bool {
	if db == nil || rec == nil {
		return false
	}
	for _, p := range db.Properties {
		if p.Type == database.PropStatus {
			v := rec.ValueFor(p)
			if !v.IsEmpty() {
				opt := findOption(p, v.Text)
				if opt.Group == database.StatusComplete {
					return true
				}
			}
		}
	}
	return false
}
