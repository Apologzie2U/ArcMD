package app

import (
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *phoneUI) page(d *document) {
	ui.Shortcut(0, ui.KeyEscape, p.leavePage)
	ui.Shortcut(0, ui.KeyBack, p.leavePage)
	ui.Shortcut(ui.Ctrl, ui.KeyS, func() { p.savePhoneSession() })
	ui.Column().Key("phone-document").Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 7)).Children(func() {
		ui.Row().Style(s.Height(56), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			phoneIcon("back", "返回", iconBack, p.leavePage)
			ui.Text(func() string { p.watchModel(); return docName(d.title()) }).Style(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.FontWeight(600), s.SingleLine(true), s.TextAlign(s.Center))
			if phoneTextDocument(d.rel) && d.loadErr == nil && !d.source {
				modelView(p.App, func() bool { return d.ed.ReadOnly }, func() {
					icon, label := iconBookOpen, "锁定文档（只读）"
					if d.ed.ReadOnly {
						icon, label = iconUnlock, "解锁文档"
					}
					phoneIcon("lock", label, icon, func() {
						if p.savePhoneSession() {
							d.ed.SetReadOnly(!d.ed.ReadOnly)
							p.modelChanged()
						}
					})
				})
			}
			phoneIcon("document-menu", "文档操作", iconEllipsis, func() { p.actions(place{d.space.ID, d.rel}) })
		})
		paper := ui.Themed(func() *ui.Theme { p.watchModel(); return p.documentTheme(p.paperDark) }).
			Key("phone-paper").Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Radius(21), s.Background(s.Palette.Background))
		p.enter(paper)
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
			ed.Focus()
			p.modelChanged()
		}).KeepFocus().Checked(active).Style(s.Background(func() s.Color {
			if active() {
				return glass(ui.Current().Theme())
			}
			return s.Transparent
		}))
	}
	ui.Show(expanded, func() {
		// A second row can be opened without dismissing the IME or losing
		// the text selection. Share each command with the desktop toolbar.
		c := ui.Current()
		ui.ScrollView().Key("phone-extra-format").Style(s.Height(func() float32 { return min(158, max(64, c.Size().Get().Height*.25)) }), s.NoShrink(true), s.Margin(6, 6, 0, 6), s.Padding(6), s.Radius(18), s.Background(s.Palette.Text.Alpha(.06))).Children(func() {
			ui.Box().Style(s.Columns(s.Repeat(5, s.Fr(1))), s.Gap(2), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
				for _, item := range toolbarItemDefs {
					switch item.id {
					case "bold", "italic", "task", "bullet", "source":
						continue
					}
					action(item.id)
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
		phoneIcon("more-tools", "更多快捷工具", iconChevronsRight, func() { expanded.Set(!expanded.Peek()) }).
			KeepFocus().Expanded(expanded.Get).Style(s.Background(func() s.Color {
			if expanded.Get() {
				return glass(ui.Current().Theme())
			}
			return s.Transparent
		}))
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
