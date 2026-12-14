package dbview

import (
	"math"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func rectInset(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: max(0, r.W-2*d), H: max(0, r.H-2*d)}
}

func isInlineTextProp(pt database.PropertyType) bool {
	switch pt {
	case database.PropTitle, database.PropText, database.PropNumber,
		database.PropURL, database.PropEmail, database.PropPhone:
		return true
	}
	return false
}

func isPopoverProp(pt database.PropertyType) bool {
	switch pt {
	case database.PropSelect, database.PropMultiSelect, database.PropStatus,
		database.PropDate, database.PropPerson, database.PropFiles, database.PropRelation:
		return true
	}
	return false
}

func cellView(
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	opts Options,
	pal Palette,
) {
	cellViewStyled(st, rec, prop, focused, wrap, leftAlign, 34, nil, opts, pal, nil, nil)
}

func tableCellView(
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	minH float32,
	be beTableColors,
	opts Options,
	pal Palette,
	onSelect func(), onTab func(int),
) {
	cellViewStyled(st, rec, prop, focused, wrap, leftAlign, minH, &be, opts, pal, onSelect, onTab)
}

func cellViewStyled(
	st *State,
	rec *database.Record,
	prop database.Property,
	focused bool,
	wrap bool,
	leftAlign bool,
	minH float32,
	be *beTableColors,
	opts Options,
	pal Palette,
	onSelect func(), onTab func(int),
) {
	if rec == nil {
		return
	}

	type mode struct{ editing, popover bool }
	ui.DynamicOn(func() mode {
		return mode{
			st.Editing.Get() && st.EditRecordID.Get() == rec.ID && st.EditPropID.Get() == prop.ID,
			st.EditPopoverOpen.Get() && st.ActivePopoverRecordID.Get() == rec.ID && st.ActivePopoverPropID.Get() == prop.ID,
		}
	}, func(current mode) {
		inTable := be != nil
		editingInline, popoverHere := current.editing, current.popover

		padY, padX := float32(5), float32(8)
		fontSize := float32(13)
		if inTable {
			padY, padX = 6, 12
			if prop.Type == database.PropDate || prop.Type == database.PropCreatedTime || prop.Type == database.PropEditedTime {
				padX = 8
			}
			fontSize = 13.5
		}

		box := ui.Row().Key("c:"+rec.ID+":"+prop.ID).
			Style(s.Grow(1), s.MinWidth(0), s.MinHeight(minH), s.Padding(padY, padX), s.Gap(6), s.Align(s.Center))

		if focused && !editingInline {
			ringCol := pal.Accent
			rad := float32(4)
			insets := float32(0.5)
			if inTable {
				ringCol = be.primary
				rad = 6
				insets = 1
			}
			box.DrawOver(func(p *ui.Painter, r ui.Rect) {
				p.Border(rectInset(r, insets), ringCol, 1.5, rad)
			})
		}

		val := rec.ValueFor(prop)

		if editingInline && !opts.ReadOnly {
			box.Children(func() {
				inH, inPadX, inRad := float32(26), float32(6), float32(4)
				inBg, inBorder := pal.Paper, pal.Accent
				if inTable {
					inH, inPadX, inRad = 32, 8, 6
					inBg, inBorder = be.headerBg, be.primary
				}

				in := uimenu.InlineInput(&st.EditText, func() { st.CommitTextEdit(opts) }, st.CancelEdit, onTab)
				in.Style(s.Grow(1)).Style(s.MinWidth(0)).Style(s.Height(inH)).Style(s.Padding(2, inPadX)).
					Style(s.TextColor(pal.Text)).Style(s.Background(inBg)).Style(s.Radius(inRad)).Style(s.BorderWidth(1), s.BorderColor(inBorder)).
					AutoFocus().Label(prop.Name)
				st.EditFocusPending = false
			})
			return
		}

		readOnlyProp := opts.ReadOnly ||
			prop.Type == database.PropCreatedTime ||
			prop.Type == database.PropEditedTime ||
			prop.Type == database.PropUniqueID ||
			prop.Type == database.PropRollup ||
			prop.Type == database.PropFormula

		if !readOnlyProp && prop.Type != database.PropCheckbox {
			box.Style(s.Cursor(s.CursorPointer))
		}

		box.Children(func() {
			switch prop.Type {
			case database.PropCheckbox:
				checked := val.Kind == database.ValBool && val.Bool
				var cb ui.Element
				if inTable {
					cb = renderBeuiCheckbox("chk", &checked, false, 18, 5, readOnlyProp, prop.Name, *be)
				} else {
					checkboxValue := ui.NewSignal(checked)
					cb = ui.CheckboxBase(checkboxValue).OnChange(func() { checked = checkboxValue.Peek() }).Key("chk").Style(s.Width(18), s.Height(18)).Style(s.Radius(4), s.Align(s.Center), s.Justify(s.Center)).
						Disabled(readOnlyProp).Label(prop.Name)
					if !readOnlyProp {
						cb.Style(s.Cursor(s.CursorPointer))
					}
					cb.Draw(func(p *ui.Painter, r ui.Rect) {
						if checked {
							p.Fill(r, pal.Accent, 4)
							p.Icon(iconCheck, rectInset(r, 3), pal.AccentText)
						} else {
							p.Border(rectInset(r, 0.5), pal.BorderStrong, 1.3, 4)
						}
					})
				}
				cb.OnChange(func() {
					if !readOnlyProp {
						st.setCellAndNotify(rec.ID, prop.ID, database.BoolValue(checked), opts)
					}
				})

			case database.PropNumber:
				renderNumberCellSized(prop, val, leftAlign, fontSize, pal)

			case database.PropSelect:
				if !val.IsEmpty() {
					opt := findOption(prop, val.Text)
					if inTable {
						renderBeuiPill(val.Text, opt.Color, nil, pal)
					} else {
						renderTagPill(val.Text, opt.Color, false, pal)
					}
				}

			case database.PropStatus:
				if !val.IsEmpty() {
					opt := findOption(prop, val.Text)
					if inTable {
						renderBeuiPill(val.Text, opt.Color, nil, pal)
					} else {
						renderTagPill(val.Text, opt.Color, true, pal)
					}
				}

			case database.PropMultiSelect, database.PropPerson, database.PropFiles, database.PropRelation:
				if len(val.List) > 0 {
					renderTagListCellStyled(prop, relationDisplayLabels(st, prop, val.List), wrap, inTable, pal)
				}

			case database.PropDate, database.PropCreatedTime, database.PropEditedTime:
				if !val.IsEmpty() {
					text := database.FormatValue(prop, val)
					if inTable && prop.Type == database.PropDate && val.Kind == database.ValDate &&
						len(val.Date.Start) >= 10 && len(val.Date.End) >= 10 && val.Date.Start[:4] == val.Date.End[:4] && !val.Date.IncludeTime {
						text = val.Date.Start[:10] + " → " + val.Date.End[5:10]
					}
					dateSize := fontSize
					if inTable {
						dateSize = 12
					}
					el := ui.Text(text).Style(s.FontSize(dateSize), s.TextColor(pal.TextMuted), s.MinWidth(0))
					if !wrap {
						el.Style(s.SingleLine(true))
					}
				}

			case database.PropURL:
				if !val.IsEmpty() {
					u := val.Text
					el := ui.Text(u).Style(s.FontSize(fontSize), s.TextColor(pal.Accent), s.MinWidth(0), s.Grow(1))
					if !wrap {
						el.Style(s.SingleLine(true))
					}
					boxHover := hoverState(box)
					// Reserve the 22x22 slot unconditionally so showing the external-link
					// button on hover never narrows wrapped URL text or jitters row height.
					ui.Box().Key("open-url-slot").Style(s.Width(22), s.Height(22), s.NoShrink(true)).Children(func() {
						ui.Show(func() bool { return boxHover.Get() || focused }, func() {
							btn := ui.Box().Key("open-url").Style(s.Width(22), s.Height(22)).Style(s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
								Role(ui.RoleButton).Label(i18n.T("打开链接")).Tooltip(u)
							btn.Style(s.Hover(s.Background(pal.Surface)))
							btn.Children(func() {
								ui.Icon(iconExternal).Style(s.FontSize(12), s.TextColor(pal.TextMuted))
							})
							btn.OnClick(func() {
								if opts.OnOpenURL != nil {
									opts.OnOpenURL(u)
								}
								return
							})
						})
					})
				}

			case database.PropUniqueID:
				if !val.IsEmpty() {
					rad := float32(5)
					padX := float32(6)
					if inTable {
						rad, padX = 999, 8
					}
					ui.Box().Style(s.Padding(2, padX), s.Radius(rad), s.Background(pal.Surface)).Children(func() {
						ui.Text(val.Text).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.TextMuted), s.SingleLine(true))
					})
				}

			case database.PropFormula, database.PropRollup:
				if val.Kind == database.ValError {
					ui.Text(val.Error).Style(s.FontSize(12), s.TextColor(pal.Danger), s.SingleLine(true))
				} else if val.Kind == database.ValStringList && len(val.List) > 0 {
					renderTagListCellStyled(prop, val.List, wrap, inTable, pal)
				} else if val.Kind == database.ValNumber && prop.Number != nil && (prop.Number.ShowAs == "bar" || prop.Number.ShowAs == "ring") {
					renderNumberCellSized(prop, val, leftAlign, fontSize, pal)
				} else if !val.IsEmpty() {
					txt := database.FormatValue(prop, val)
					el := ui.Text(txt).Style(s.FontSize(fontSize), s.TextColor(pal.TextMuted), s.MinWidth(0))
					if !wrap {
						el.Style(s.SingleLine(true))
					}
				}

			default: // PropText, PropEmail, PropPhone, PropTitle
				if !val.IsEmpty() {
					txt := database.FormatValue(prop, val)
					el := ui.Text(txt).Style(s.FontSize(fontSize), s.TextColor(pal.Text), s.MinWidth(0))
					if inTable && prop.Type == database.PropTitle {
						el.Style(s.FontWeight(s.Weight(500)))
					}
					if !wrap {
						el.Style(s.SingleLine(true))
					}
				}
			}
		})

		box.OnClick(func() {
			if onSelect != nil {
				onSelect()
			}
			if !readOnlyProp && prop.Type != database.PropCheckbox {
				if isInlineTextProp(prop.Type) {
					initial := ""
					if prop.Type == database.PropNumber && val.Kind == database.ValNumber {
						initial = database.FormatValue(database.Property{Type: database.PropText}, val)
					} else if !val.IsEmpty() {
						initial = val.PlainString()
					}
					st.StartEditCell(rec.ID, prop.ID, initial)
				} else if isPopoverProp(prop.Type) {
					st.OpenCellPopover(rec, prop, opts.Now)
				}
			}
		})

		if popoverHere && !readOnlyProp && isPopoverProp(prop.Type) {
			cellPopover(box, st, rec, prop, opts, pal)
		}
		return
	})
}

func renderNumberCell(prop database.Property, val database.Value, leftAlign bool, pal Palette) {
	renderNumberCellSized(prop, val, leftAlign, 13, pal)
}

func renderNumberCellSized(prop database.Property, val database.Value, leftAlign bool, fontSize float32, pal Palette) {
	if val.IsEmpty() {
		return
	}
	txt := database.FormatValue(prop, val)
	cfg := prop.Number
	if cfg == nil || (cfg.ShowAs != "bar" && cfg.ShowAs != "ring") {
		if !leftAlign {
			ui.Spacer()
		}
		ui.Text(txt).Style(s.FontSize(fontSize), s.TextColor(pal.Text), s.SingleLine(true))
		return
	}

	denom := cfg.DivideBy
	if denom <= 0 {
		denom = 100
		if strings.EqualFold(cfg.Format, "percent") {
			denom = 1
		}
	}
	ratio := float32(math.Min(1, math.Max(0, val.Number/denom)))
	barColor := pal.Accent
	if cfg.BarColor != "" && cfg.BarColor != "default" {
		barColor = StatusDotColor(pal.Dark, cfg.BarColor)
	}

	if cfg.ShowAs == "ring" {
		if cfg.ShowNumber || cfg.Format != "" {
			ui.Text(txt).Style(s.FontSize(12.5), s.TextColor(pal.Text), s.SingleLine(true))
		}
		ring := ui.Box().Style(s.Width(18), s.Height(18)).Style(s.NoShrink(true))
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			rad := float32(6.5)
			track := (&ui.Path{}).Circle(cx, cy, rad)
			p.StrokePath(track, 2.4, pal.BorderStrong)
			if ratio > 0 {
				arc := (&ui.Path{}).Circle(cx, cy, rad).Trim(0, ratio).Cap(ui.RoundCap)
				p.Transform(ui.Rotation(-90).Around(cx, cy), func() {
					p.StrokePath(arc, 2.4, barColor)
				})
			}
		})
		return
	}

	// Bar visualization.
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
		if cfg.ShowNumber || cfg.Format != "" {
			ui.Text(txt).Style(s.FontSize(12.5), s.TextColor(pal.Text), s.SingleLine(true))
		}
		bar := ui.Box().Style(s.Grow(1), s.MinWidth(36), s.Height(6), s.Radius(3))
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, pal.Surface, 3)
			if ratio > 0 {
				fw := max(4, r.W*ratio)
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: min(r.W, fw), H: r.H}, barColor, 3)
			}
		})
	})
}

func relationDisplayLabels(st *State, prop database.Property, refs []string) []string {
	if prop.Type != database.PropRelation || len(refs) == 0 {
		return refs
	}
	isSelf := prop.Relation == nil || strings.TrimSpace(prop.Relation.TargetDB) == ""
	var recs []*database.Record
	if isSelf && st != nil && st.Store != nil {
		recs = st.Store.Records()
	}
	out := make([]string, len(refs))
	for i, ref := range refs {
		label := ref
		if recs != nil {
			if matched := database.MatchRelationRecord(recs, ref); matched != nil && matched.Title != "" {
				if matched.Icon != "" {
					label = matched.Icon + " " + matched.Title
				} else {
					label = matched.Title
				}
				out[i] = label
				continue
			}
		}
		trimmed := strings.TrimSpace(ref)
		if slash := strings.LastIndex(trimmed, "/"); slash >= 0 && slash+1 < len(trimmed) {
			trimmed = trimmed[slash+1:]
		}
		trimmed = strings.TrimSuffix(trimmed, ".md")
		if trimmed != "" {
			label = trimmed
		}
		out[i] = label
	}
	return out
}

func renderTagPill(name, colorName string, withDot bool, pal Palette) {
	renderStyledPill(name, colorName, withDot, nil, pal)
}

func renderStyledPill(name, colorName string, withDot bool, pillIcon *ui.SVG, pal Palette) {
	bg, fg := TagColors(pal.Dark, colorName)
	pill := ui.Row().Style(s.Padding(2, 8), s.Radius(5), s.Background(bg), s.Gap(5), s.Align(s.Center), s.NoShrink(true))
	pill.Children(func() {
		if pillIcon != nil {
			ui.Icon(pillIcon).Style(s.FontSize(11), s.TextColor(pal.TextMuted))
		} else if withDot {
			dot := StatusDotColor(pal.Dark, colorName)
			ui.Box().Style(s.Width(6), s.Height(6)).Style(s.Radius(3), s.Background(dot), s.NoShrink(true))
		}
		ui.Text(name).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
	})
}

func renderTagListCell(prop database.Property, items []string, wrap bool, pal Palette) {
	renderTagListCellStyled(prop, items, wrap, false, pal)
}

func renderTagListCellStyled(prop database.Property, items []string, wrap, beuiPill bool, pal Palette) {
	maxShow := len(items)
	if !wrap && maxShow > 3 {
		maxShow = 3
	}
	row := ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0))
	if wrap {
		row.Style(s.Wrap(true))
	} else {
		row.Style(s.Grow(1)).Style(s.Overflow(s.Clip))
	}
	var pillIcon *ui.SVG
	if prop.Type == database.PropRelation {
		pillIcon = iconPropRelation
	}
	row.Children(func() {
		for i := 0; i < maxShow; i++ {
			item := items[i]
			color := "default"
			if prop.Type == database.PropMultiSelect {
				color = findOption(prop, item).Color
			}
			if beuiPill {
				renderBeuiPill(item, color, pillIcon, pal)
			} else {
				renderStyledPill(item, color, false, pillIcon, pal)
			}
		}
		if len(items) > maxShow {
			rad := float32(5)
			if beuiPill {
				rad = 999
			}
			ui.Box().Style(s.Padding(2, 7), s.Radius(rad), s.Background(pal.Surface), s.NoShrink(true)).Children(func() {
				ui.Textf("+%d", len(items)-maxShow).Style(s.FontSize(11.5), s.TextColor(pal.TextMuted), s.SingleLine(true))
			})
		}
	})
}

func findOption(prop database.Property, val string) database.SelectOption {
	for _, opt := range prop.Options {
		if opt.ID == val || strings.EqualFold(opt.Name, val) {
			return opt
		}
	}
	return database.SelectOption{Name: val, Color: "default"}
}
