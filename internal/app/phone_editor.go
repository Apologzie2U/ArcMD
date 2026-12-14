package app

import (
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *phoneUI) page(d *document) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, p.leavePage)
	ui.Shortcut(0, ui.KeyBack, p.leavePage)
	ui.Shortcut(ui.Ctrl, ui.KeyS, func() { p.savePhoneSession() })
	dragX := ui.NewSignal[float32](0)
	dragging := ui.NewSignal(false)
	doc := ui.Column().Key("phone-document").Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 7))
	if !p.reduceMotion {
		doc.Style(s.Dynamic(func() s.Attr {
			x := dragX.Get()
			w := max(float32(320), doc.Bounds().W)
			frac := min(1, max(0, x/w))
			attrs := s.Of(s.X(x), s.Scale(1-.035*frac), s.Opacity(1-.22*frac))
			if dragging.Get() {
				return s.Of(attrs, ui.Animate(nil))
			}
			return s.Of(attrs, ui.Animate(&ui.Transition{Animation: ui.Snappy, Pose: true, Opacity: true}))
		}))
	}
	doc.Children(func() {
		ui.Row().Style(s.Height(56), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			phoneIcon("back", "返回", iconBack, p.leavePage)
			hasLock := phoneTextDocument(d.rel) && d.loadErr == nil && !d.source
			if hasLock {
				// Match the right-side lock + menu buttons so the title stays centered.
				ui.Box().Style(s.Width(48), s.NoShrink(true))
			}
			ui.Text(func() string { p.watchModel(); return docName(d.title()) }).Style(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.FontWeight(600), s.SingleLine(true), s.TextAlign(s.Center))
			if hasLock {
				modelView(p.App, func() bool { return d.ed.ReadOnly }, func() {
					icon, label := iconLock, "锁定文档（只读）"
					if d.ed.ReadOnly {
						icon, label = iconUnlock, "解锁文档"
					}
					phoneIcon("lock", label, icon, func() {
						if p.savePhoneSession() {
							d.ed.SetReadOnly(!d.ed.ReadOnly)
							p.hapticLight()
							p.modelChanged()
						}
					})
				})
			}
			phoneIcon("document-menu", "文档操作", iconEllipsis, func() { p.actions(place{d.space.ID, d.rel}) })
		})
		paperHost := ui.Box().Key("phone-paper-host").Style(s.Grow(1), s.MinHeight(0))
		paperHost.Children(func() {
			paper := ui.Themed(func() *ui.Theme { p.watchModel(); return p.documentTheme(p.paperDark) }).
				Key("phone-paper").Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Radius(21), s.Background(s.Palette.Background))
			paper.Children(func() {
				if d.loadErr != nil || d.source || !phoneTextDocument(d.rel) {
					p.documentContent(d, ui.Current().Size().Peek().Width)
					return
				}
				p.conflict(d)
				// Keep the same editor mounted through IME insets, rotation and
				// theme changes so its composition and selection survive.
				config := func() editor.Options {
					width := paper.Size().Get().Width
					if width <= 0 {
						width = ui.Current().Size().Peek().Width - 14
					}
					opts := p.editorOptionsFor(width, false, d)
					opts.CompactMargins, opts.ShowWordBadge = true, false
					opts.Outline, opts.Minimap, opts.SetOutline = false, false, nil
					opts.Footer, opts.OnAskAssistant, opts.OnCustomizeToolbar = nil, nil, nil
					opts.RevealImage, opts.OpenImageExternal, opts.CanTrashImage = nil, nil, nil
					opts.OnActivity = nil
					return opts
				}
				editor.View(d.ed, ui.Untrack(config))
				type layout struct {
					width        float32
					dark, locked bool
					revision     uint64
				}
				ui.Watch(func() layout {
					p.watchModel()
					return layout{paper.Size().Get().Width, p.paperDark, d.ed.ReadOnly, p.optionsRevision}
				}, func(next, prev layout) {
					if next != prev {
						d.ed.SetOptions(config())
					}
				})
			})
			// Left-edge strip handles swipe-back without interfering with inner canvas, table gestures, or bottom editBar.
			var startX, startY, lastX, vx float32
			var lastAt time.Time
			var down, swiping bool
			ui.Box().Key("phone-edge-back").Style(s.Position(s.Absolute), s.Left(-7), s.Top(0), s.Bottom(0), s.Width(26)).
				DragAxis(s.Horizontal).OnPointer(func(ev ui.PointerEvent) {
				now := c.Now()
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 || ev.X < 0 || ev.X > 28 {
						return
					}
					down, swiping = true, false
					startX, startY, lastX, lastAt, vx = ev.Window.X, ev.Window.Y, ev.Window.X, now, 0
				case ui.PointerMove:
					if !down {
						return
					}
					dx := ev.Window.X - startX
					if !swiping {
						if dx < swipeDecide || dx < abs32(ev.Window.Y-startY)*1.3 {
							return
						}
						swiping = true
						dragging.Set(true)
					}
					if dt := now.Sub(lastAt).Seconds(); dt > 0.001 {
						vx = (ev.Window.X - lastX) / float32(dt)
					}
					lastX, lastAt = ev.Window.X, now
					dragX.Set(max(0, dx))
				case ui.PointerRelease, ui.PointerCancel:
					if !down {
						return
					}
					down = false
					if !swiping {
						return
					}
					swiping = false
					cur := dragX.Peek()
					w := max(float32(320), doc.Bounds().W)
					dragging.Set(false)
					dragX.Set(0)
					if ev.Kind == ui.PointerRelease && (cur > w*0.30 || vx > 450) {
						p.hapticMedium()
						p.leavePage()
					}
				}
			})
		})
		modelView(p.App, func() bool { return d.loadErr == nil && !d.source && phoneTextDocument(d.rel) && !d.ed.ReadOnly }, func() {
			if d.loadErr == nil && !d.source && phoneTextDocument(d.rel) && !d.ed.ReadOnly {
				p.editBar(d)
			} else {
				ui.Box().Style(s.Height(12))
			}
		})
	})
}

func (p *phoneUI) editBar(d *document) {
	ed := d.ed
	expanded := ui.NewSignal(false)
	action := func(id string) {
		item := toolbarItemByID[id]
		active := func() bool { p.watchModel(); return p.toolbarItemActive(d, id) }
		phoneIcon("format:"+id, item.tip, item.icon, func() {
			if ed.ReadOnly {
				return
			}
			expanded.Set(false)
			p.runToolbarItem(d, id)
			p.hapticLight()
			ed.Focus()
			p.modelChanged()
		}).KeepFocus().Checked(active).Style(s.Background(func() s.Color {
			if active() {
				return glass(ui.Current().Theme())
			}
			return s.Transparent
		}))
	}
	tileAction := func(id string) {
		item := toolbarItemByID[id]
		active := func() bool { p.watchModel(); return p.toolbarItemActive(d, id) }
		el := phoneButton(ui.Column(), "phone-format:"+id, i18n.T(item.tip), func() {
			if ed.ReadOnly {
				return
			}
			expanded.Set(false)
			p.runToolbarItem(d, id)
			p.hapticLight()
			ed.Focus()
			p.modelChanged()
		}).KeepFocus().Checked(active).Style(s.MinHeight(56), s.Radius(12), s.Padding(6, 2), s.Gap(4), s.Justify(s.Center),
			s.Background(func() s.Color {
				if active() {
					return glass(ui.Current().Theme())
				}
				return s.Transparent
			}))
		phoneRipple(el, true, p.reduceMotion)
		el.Children(func() {
			ui.Icon(item.icon).Style(s.FontSize(19), s.TextColor(s.Palette.Text))
			ui.Text(i18n.T(item.label)).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MaxWidth(s.Percent(100)))
		})
	}
	ui.Show(expanded, func() {
		// A second row can be opened without dismissing the IME or losing
		// the text selection. Share each command with the desktop toolbar.
		c := ui.Current()
		drawer := ui.ScrollView().Key("phone-extra-format").Style(
			s.Height(func() float32 { return min(210, max(72, c.Size().Get().Height*.32)) }),
			s.NoShrink(true), s.Margin(6, 6, 0, 6), s.Padding(6), s.Radius(18), s.Background(s.Palette.Text.Alpha(.06)))
		if !p.reduceMotion {
			drawer.Style(
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 120 * time.Millisecond, Opacity: true, Pose: true}),
				s.Enter(s.Opacity(0), s.Y(14), s.Scale(.97)),
				s.Exit(s.Opacity(0), s.Y(12), s.Scale(.97)),
			)
		}
		drawer.Children(func() {
			ui.Box().Style(s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(4), s.NoShrink(true)).Children(func() {
				for _, item := range toolbarItemDefs {
					if item.id == prefs.ToolbarSeparator || item.icon == nil {
						continue
					}
					switch item.id {
					case "bold", "italic", "task", "bullet", "source":
						continue
					}
					tileAction(item.id)
				}
			})
		})
	})
	ui.Row().Key("phone-format").Style(s.Height(60), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		phoneIcon("undo", "撤销", iconUndo, func() { ed.Undo(); ed.Focus(); p.modelChanged() }).KeepFocus().
			Disabled(func() bool { p.watchModel(); return !ed.CanUndo() && !ed.Composing() })
		for _, id := range []string{"bold", "italic", "bullet", "task"} {
			action(id)
		}
		more := phoneButton(ui.Box(), "phone-more-tools", i18n.T("更多快捷工具"), func() {
			expanded.Set(!expanded.Peek())
			p.hapticLight()
		}).KeepFocus().Expanded(expanded.Get).Style(s.Width(48), s.Height(48), s.NoShrink(true), s.Radius(24), s.Justify(s.Center),
			s.Background(func() s.Color {
				if expanded.Get() {
					return glass(ui.Current().Theme())
				}
				return s.Transparent
			}))
		phoneRipple(more, true, p.reduceMotion)
		more.Children(func() {
			chev := ui.Icon(iconChevronsRight).Style(s.FontSize(21), s.TextColor(s.Palette.Text),
				s.Rotate(func() float32 {
					if expanded.Get() {
						return 90
					}
					return 0
				}))
			if !p.reduceMotion {
				chev.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}, Pose: true}))
			}
		})
	})
}

// Present both choices vertically. The desktop merge controls would leave
// the save action unreachable on a narrow phone.
func (p *phoneUI) conflict(d *document) {
	type state struct{ conflict, missing bool }
	modelView(p.App, func() state { return state{d.conflict, d.missing} }, func() {
		if !d.conflict && !d.missing {
			return
		}
		msg, mine, theirs := "文件已在其他地方修改", "保留我的修改", "使用磁盘上的版本"
		if d.missing {
			msg, mine, theirs = "文件已被移动或删除", "重新保存到原位置", "放弃修改并关闭"
		}
		ui.Column().Key("phone-conflict").Role(ui.RoleStatus).Style(s.Padding(12), s.Gap(6), s.Background(s.Palette.Warning.Alpha(.14))).Children(func() {
			phoneTitle(i18n.T(msg), 14)
			p.button("phone-mine", i18n.T(mine), sbtnPrimary, false).Style(s.Height(48)).OnClick(p.keepMine)
			p.button("phone-theirs", i18n.T(theirs), sbtnSecondary, false).Style(s.Height(48)).OnClick(func() {
				p.useDisk()
				if p.doc == nil {
					p.writing.Set(false)
				}
			})
		})
	})
}
