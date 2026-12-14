package app

import (
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	moreMenuWidth    float32 = 272
	moreSubMenuWidth float32 = 216
	morePanelRadius          = editor.GlassMenuRadius
	moreRowRadius            = editor.GlassMenuRowRadius
	moreRowHeight            = editor.GlassMenuRowHeight
	// Parent padding (6) + border (1) + visible gap (4) = 11 DIP, as the
	// editor's submenus.
	moreSubMenuOffset float32 = 11
)

func moreSubmenuOpenedLeft(at, self s.Anchor) bool {
	return at == s.AnchorTopStart || at == s.AnchorBottomStart || at == s.AnchorTopLeft || at == s.AnchorBottomLeft ||
		self == s.AnchorTopEnd || self == s.AnchorBottomEnd || self == s.AnchorTopRight || self == s.AnchorBottomRight
}

func moreSubmenuOpenedBottom(at s.Anchor) bool {
	return at == s.AnchorBottomEnd || at == s.AnchorBottomStart || at == s.AnchorBottomLeft || at == s.AnchorBottomRight
}

// styleMorePanel gives the "⋯" menu and its submenus the surface of every
// glass menu. A width > 0 fixes the panel to it; a width <= 0 leaves the
// panel to size itself to its content, which MyGo computes for an AttachTo
// overlay that has no fixed Width, and only floors it at moreSubMenuWidth.
func styleMorePanel(panel ui.Element, width float32, t *ui.Theme, pg editor.Page, drawExtra func(*ui.Painter, ui.Rect)) {
	if width > 0 {
		panel.Style(s.Width(width))
	} else {
		panel.Style(s.MinWidth(moreSubMenuWidth))
	}
	editor.StyleGlassMenuPanel(panel, t, pg, drawExtra)
}

type moreMenuSubKey struct{}

type moreMenuSubState struct {
	openRow int
	subHi   bool
}

// moreMenu renders the top-right "⋯" document quick-control popover:
// a 4-tile view switcher, inline page width & zoom controls (keep-open for
// live preview), and compact grouped document & application actions.
func (a *App) moreMenu() {
	open := ui.NewSignal(a.moreMenuOpen)
	ui.Watch(open.Get, func(v, _ bool) { a.moreMenuOpen = v; a.modelChanged() })
	m := ui.MenuBase(open)
	m.Trigger.Key("more")

	trig := m.Trigger
	trig.Style(s.Width(30), s.Height(30)).Style(s.Radius(8)).Style(s.Align(s.Center), s.Justify(s.Center)).Style(s.Cursor(s.CursorPointer)).
		Label(i18n.T("更多")).Tooltip(i18n.T("更多"))
	trig.Style(s.Dynamic(func() s.Attr {
		th := ui.Current().Theme()
		if open.Get() {
			return s.Background(glass(th))
		}
		return s.Hover(s.Background(hoverFill(th)))
	}))
	trig.Children(func() {
		ui.Icon(iconEllipsis).Style(s.FontSize(16), s.TextColor(func() s.Color {
			if open.Get() {
				return s.Palette.Text
			}
			return s.Palette.Text.Alpha(0.72)
		}))
	})

	m.Popup(func(panel ui.Element) {
		t := ui.Current().Theme()
		pg := a.pageStyle(t.Dark)
		pal := moreMenuColors(t, pg)
		docSnap := func() (d *document, noDoc, wb, isPDF, isBook, isMDZ, isDB bool, sp *space.Space) {
			d = a.doc
			if a.updates.whatsNewOpen {
				d = nil
			}
			noDoc = d == nil || d.loadErr != nil
			wb = d != nil && d.isWhiteboard()
			isPDF = d != nil && d.isPDF()
			isBook = d != nil && d.isBook()
			isMDZ = d != nil && d.isMDZ()
			isDB = d != nil && d.isDatabase()
			sp = a.state.ActiveSpace()
			if !noDoc && d.space != nil {
				sp = d.space
			}
			return
		}
		d, noDoc, wb, isPDF, isBook, isMDZ, isDB, sp := docSnap()
		canWidth := a.canAdjustPageWidth(d)
		canZoom := a.canZoomPage(d)
		if a.updates.whatsNewOpen {
			canWidth = true
			canZoom = true
		}

		divider := func() {
			ui.Box().Style(s.Height(1), s.Margin(3, 6), s.Background(pal.Separator), s.NoShrink(true))
		}

		var curPill *editor.GlassMenuPanel

		actionRow := func(item ui.Element, icon *ui.SVG, label, shortcut string, disabled, submenu bool) ui.Element {
			item.Style(s.Height(moreRowHeight)).Style(s.Padding(0, 10)).Style(s.Radius(moreRowRadius)).
				Style(s.Align(s.Center)).Style(s.Gap(9)).Label(label).Disabled(disabled).Style(s.NoShrink(true))
			if !disabled {
				item.Style(s.Cursor(s.CursorPointer))
			}
			fg, ic, mut := pal.Text, pal.Icon, pal.Muted
			if disabled {
				fg, ic, mut = pal.Disabled, pal.Disabled, pal.Disabled
			} else {
				curPill.Bind(item, pal.Highlight, moreRowRadius)
			}
			pill := curPill
			active := func() bool { return pill.RowActive(item, disabled) }
			item.Children(func() {
				if icon != nil {
					ui.Icon(icon).Style(s.FontSize(14.5), s.TextColor(ic), s.When(active, s.TextColor(pal.OnHighlight)), s.NoShrink(true))
				}
				ui.Text(label).Style(s.FontSize(13), s.TextColor(fg), s.When(active, s.TextColor(pal.OnHighlight)), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				if shortcut != "" {
					ui.Text(shortcut).Style(s.FontSize(11), s.TextColor(mut), s.When(active, s.TextColor(pal.OnHighlightMuted)), s.NoWrap(true), s.NoShrink(true), s.MarginStart(10))
				}
				if submenu {
					ui.Icon(iconChevronRight).Style(s.FontSize(13), s.TextColor(mut), s.When(active, s.TextColor(pal.OnHighlightMuted)), s.NoShrink(true))
				}
			})
			return item
		}

		mainPill := editor.NewGlassMenuPanel(panel, morePanelRadius)
		curPill = mainPill

		styleMorePanel(panel, moreMenuWidth, t, pg, func(pt *ui.Painter, r ui.Rect) {
			mainPill.Paint(pt, r, pal.Highlight)
		})

		// 1. Quick view toggle tiles (single compact 4-column row).
		m.Group(func(row ui.Element) {
			row.Label(i18n.T("视图切换")).Style(s.Gap(5)).Style(s.Padding(0.5, 0)).Style(s.Align(s.Stretch))
			quickTile := func(icon *ui.SVG, shortLabelFn func() string, label, tip string, activeFn, disabledFn func() bool, run func()) {
				checkedSig := ui.NewSignal(ui.Untrack(activeFn))
				ui.Watch(activeFn, func(v, _ bool) { checkedSig.Set(v) })
				tile := m.CheckItem(checkedSig).Style(s.Basis(0), s.Grow(1)).Style(s.MinWidth(0)).Style(s.Height(46)).Style(s.Radius(9.5)).
					Label(label).Tooltip(tip).Disabled(disabledFn)
				tile.Style(ui.LiveOpacity(func() float32 {
					if disabledFn() {
						return 0.42
					}
					return 1
				}))
				tile.Style(s.Dynamic(func() s.Attr {
					dis := disabledFn()
					act := activeFn()
					hov := mainPill.RowActive(tile, dis)
					switch {
					case dis:
						return s.Of(s.Background(pal.tileBg), s.BorderWidth(1), s.BorderColor(pal.tileBorder))
					case hov && act:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileActiveBg), s.BorderWidth(1), s.BorderColor(pal.Accent))
					case hov:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileHover), s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.36)))
					case act:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileActiveBg), s.BorderWidth(1), s.BorderColor(pal.tileActiveRim))
					default:
						return s.Of(s.Cursor(s.CursorPointer), s.Background(pal.tileBg), s.BorderWidth(1), s.BorderColor(pal.tileBorder))
					}
				}))
				tile.Children(func() {
					ui.Show(func() bool { return activeFn() && !disabledFn() }, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Right(5), s.Radius(2.5), s.Background(pal.tileDot)).Style(s.Width(4.5), s.Height(4.5)).PassThrough(true)
					})
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(3)).Children(func() {
						colFn := func() s.Color {
							dis := disabledFn()
							act := activeFn()
							hov := mainPill.RowActive(tile, dis)
							switch {
							case dis:
								return pal.Disabled
							case act:
								return pal.tileActiveInk
							case hov:
								return pal.Text
							default:
								return pal.Icon
							}
						}
						txtColFn := func() s.Color {
							dis := disabledFn()
							act := activeFn()
							hov := mainPill.RowActive(tile, dis)
							switch {
							case dis:
								return pal.Disabled
							case act:
								return pal.tileActiveInk
							case hov:
								return pal.Text
							default:
								return pal.Text.Alpha(0.84)
							}
						}
						ui.Icon(icon).Style(s.FontSize(15), s.TextColor(colFn))
						ui.DynamicOn(shortLabelFn, func(shortLabel string) {
							ui.Text(shortLabel).Style(s.FontSize(11), s.TextColor(txtColFn), s.SingleLine(true), s.Dynamic(func() s.Attr {
								if activeFn() && !disabledFn() {
									return s.FontWeight(s.Weight(600))
								}
								return s.FontWeight(s.Weight(500))
							}))
						})
					})
				})
				tile.OnClick(func() {
					run()
					a.modelChanged()
				})
			}

			quickTile(iconMaximize2, func() string { return i18n.T("专注") }, i18n.T("专注模式"), a.withKey(i18n.T("专注模式"), "focus"),
				func() bool { a.watchModel(); return a.focus },
				func() bool { return false },
				a.toggleFocus)
			quickTile(iconAlignJustify, func() string { return i18n.T("目录") }, i18n.T("目录"), a.withKey(i18n.T("目录"), "outline"),
				func() bool { a.watchModel(); return a.outlineOpen() },
				func() bool {
					a.watchModel()
					if a.updates.whatsNewOpen {
						return false
					}
					dd, nd, w, _, _, mz, db, _ := docSnap()
					return nd || dd.source || w || db || (mz && !dd.mdz.hasActivePage())
				},
				a.toggleOutline)

			sourceMode := i18n.T("Markdown 源码模式")
			if d != nil && d.source {
				sourceMode = i18n.T("返回富文本编辑")
			}
			quickTile(iconCode, func() string {
				a.watchModel()
				if dd, _, _, _, _, _, _, _ := docSnap(); dd != nil && dd.source {
					return i18n.T("富文本")
				}
				return i18n.T("源码")
			}, sourceMode, a.withKey(sourceMode, "source"),
				func() bool { a.watchModel(); dd, _, _, _, _, _, _, _ := docSnap(); return dd != nil && dd.source },
				func() bool {
					a.watchModel()
					_, nd, w, pdf, bk, mz, db, _ := docSnap()
					return nd || w || pdf || bk || mz || db
				},
				a.toggleSource)
			quickTile(iconMindMap, func() string { return i18n.T("导图") }, i18n.T("思维导图"), a.withKey(i18n.T("思维导图"), "mindmap"),
				func() bool { a.watchModel(); dd, nd, _, _, _, _, _, _ := docSnap(); return !nd && dd.mindMap != nil },
				func() bool {
					a.watchModel()
					dd, nd, w, pdf, bk, mz, db, _ := docSnap()
					return nd || w || pdf || bk || mz || db || dd.source
				},
				func() {
					dd, _, _, _, _, _, _, _ := docSnap()
					a.toggleDocumentMap(dd)
				})
		})

		divider()

		// 2. Inline Page Width segmented control (KeepOpen for live preview).
		ui.Column().Key("more-page-width").Style(s.Gap(4), s.Padding(0.5, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Padding(0, 4), s.Gap(6), s.Align(s.Center)).Children(func() {
				lblCol := pal.sectionInk
				if !canWidth {
					lblCol = pal.Disabled
				}
				ui.Icon(iconUnfoldHorizontal).Style(s.FontSize(12), s.TextColor(lblCol))
				ui.Text(i18n.T("页面宽度")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(lblCol), s.Grow(1))
				if key := a.firstKey("full-width"); key != "" && canWidth {
					ui.Text(key).Style(s.FontSize(10.5), s.TextColor(pal.Muted.Alpha(0.78)), s.NoWrap(true))
				}
			})
			m.Group(func(row ui.Element) {
				row.Label(i18n.T("页面宽度")).Style(s.Height(28)).Style(s.Padding(2.5)).Style(s.Gap(2)).Style(s.Radius(8.5)).
					Style(s.Background(pal.trackBg)).Style(s.BorderWidth(1), s.BorderColor(pal.trackBorder)).Style(s.Align(s.Stretch))
				if !canWidth {
					row.Style(ui.LiveOpacity(0.45))
				}

				pageWidth := ui.NewSignal(a.prefs.Page)
				ui.Watch(func() string { a.watchModel(); return a.prefs.Page }, func(v, _ string) { pageWidth.Set(v) })
				for _, opt := range pageWidthChoices {
					val := opt.value
					lbl := i18n.T(opt.label)
					seg := m.RadioItem(pageWidth, val).KeepOpen().Disabled(!canWidth).
						Style(s.Basis(0), s.Grow(1)).Style(s.MinWidth(0)).Style(s.Radius(6.5)).Style(s.Align(s.Center), s.Justify(s.Center)).Label(lbl)
					if canWidth {
						seg.Style(s.Cursor(s.CursorPointer))
					}
					if val == "full" {
						seg.Tooltip(a.withKey(i18n.T("全宽"), "full-width"))
					}
					seg.Style(s.Dynamic(func() s.Attr {
						selected := pageWidth.Get() == val
						segActive := mainPill.RowActive(seg, !canWidth)
						switch {
						case !canWidth:
							if selected {
								return s.Background(pal.segActiveBg)
							}
							return s.Attr{}
						case selected:
							rim := pal.segActiveRim
							if segActive {
								rim = pal.Accent.Alpha(0.65)
							}
							return s.Of(s.Background(pal.segActiveBg), s.BorderWidth(1), s.BorderColor(rim), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.segActiveShadow}))
						case segActive:
							return s.Background(pal.segHoverBg)
						default:
							return s.Attr{}
						}
					}))
					seg.Children(func() {
						ui.Text(lbl).Style(s.FontSize(12), s.SingleLine(true), s.Dynamic(func() s.Attr {
							selected := pageWidth.Get() == val
							segActive := mainPill.RowActive(seg, !canWidth)
							txtCol := pal.Muted
							switch {
							case !canWidth:
								txtCol = pal.Disabled
							case selected:
								txtCol = pal.segActiveInk
							case segActive:
								txtCol = pal.Text
							}
							w := s.Weight(500)
							if selected {
								w = s.Weight(600)
							}
							return s.Of(s.TextColor(txtCol), s.FontWeight(w))
						}))
					})
					seg.OnClick(func() {
						a.setPageWidth(val)
						a.modelChanged()
					})
				}
			})
		})

		// 3. Inline Page Zoom stepper control (KeepOpen for repeated taps).
		m.Group(func(row ui.Element) {
			row.Label(i18n.T("页面缩放")).Style(s.Height(30)).Style(s.Padding(0, 2, 0, 4)).Style(s.Gap(8)).Style(s.Align(s.Center))
			lblCol, icCol := pal.Text, pal.Icon
			if !canZoom {
				lblCol, icCol = pal.Disabled, pal.Disabled
			}

			ui.Icon(iconZoomIn).Style(s.FontSize(14), s.TextColor(icCol), s.NoShrink(true))
			ui.Text(i18n.T("页面缩放")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(lblCol), s.Grow(1), s.SingleLine(true))

			capsule := ui.Row().Key("more-zoom-capsule").Style(s.Height(28), s.Padding(2), s.Gap(1), s.Radius(7.5), s.Background(pal.trackBg), s.BorderWidth(1), s.BorderColor(pal.trackBorder), s.Align(s.Center), s.NoShrink(true))
			if !canZoom {
				capsule.Style(ui.LiveOpacity(0.45))
			}
			capsule.Children(func() {
				stepBtn := func(icon *ui.SVG, label, tip string, disabledFn func() bool, run func()) {
					btn := m.Item().KeepOpen().Disabled(disabledFn).Style(s.Width(25), s.Height(22)).Style(s.Radius(5.5)).Style(s.Align(s.Center), s.Justify(s.Center)).
						Label(label).Tooltip(tip)
					btn.Style(s.Dynamic(func() s.Attr {
						dis := disabledFn()
						if dis {
							return s.Attr{}
						}
						if mainPill.RowActive(btn, dis) {
							return s.Of(s.Background(pal.stepperBtnHover), s.Cursor(s.CursorPointer))
						}
						return s.Cursor(s.CursorPointer)
					}))
					btn.Children(func() {
						ui.Icon(icon).Style(s.FontSize(12.5), s.TextColor(func() s.Color {
							dis := disabledFn()
							switch {
							case dis:
								return pal.Disabled
							case mainPill.RowActive(btn, dis):
								return pal.Text
							default:
								return pal.Icon
							}
						}))
					})
					btn.OnClick(func() {
						run()
						a.modelChanged()
					})
				}

				stepBtn(iconMinus, i18n.T("缩小页面"), a.withKey(i18n.T("缩小页面"), "zoom-out"),
					func() bool { a.watchModel(); return !canZoom || a.pageZoom() <= prefs.MinPageZoom },
					func() { a.stepPageZoom(-1) })

				resetDisabledFn := func() bool { a.watchModel(); return !canZoom || a.pageZoom() == prefs.DefaultPageZoom }
				reset := m.Item().KeepOpen().Disabled(resetDisabledFn).Style(s.MinWidth(50)).Style(s.Height(22)).Style(s.PaddingX(6)).Style(s.Radius(5.5)).Style(s.Align(s.Center), s.Justify(s.Center)).
					Label(i18n.T("重置为 100%")).Tooltip(a.withKey(i18n.T("重置为 100%"), "zoom-reset"))
				reset.Style(s.Dynamic(func() s.Attr {
					a.watchModel()
					modified := a.pageZoom() != prefs.DefaultPageZoom
					resetDis := !canZoom || !modified
					switch {
					case modified && mainPill.RowActive(reset, resetDis):
						return s.Of(s.Background(pal.Accent), s.Cursor(s.CursorPointer))
					case modified:
						return s.Of(s.Background(pal.badgeBg), s.Cursor(s.CursorPointer))
					default:
						return s.Attr{}
					}
				}))
				reset.Children(func() {
					ui.DynamicOn(func() int {
						a.watchModel()
						return pageZoomPercent(a.pageZoom())
					}, func(pct int) {
						ui.Textf("%d%%", pct).Style(s.FontSize(12), s.FontWeight(600), s.NoWrap(true), s.TextColor(func() s.Color {
							a.watchModel()
							modified := a.pageZoom() != prefs.DefaultPageZoom
							resetDis := !canZoom || !modified
							switch {
							case !canZoom:
								return pal.Disabled
							case modified && mainPill.RowActive(reset, resetDis):
								return pal.OnAccent
							case modified:
								return pal.badgeInk
							default:
								return pal.Text.Alpha(0.84)
							}
						}))
					})
				})
				reset.OnClick(func() {
					a.resetPageZoom()
					a.modelChanged()
				})

				stepBtn(iconPlus, i18n.T("放大页面"), a.withKey(i18n.T("放大页面"), "zoom-in"),
					func() bool { a.watchModel(); return !canZoom || a.pageZoom() >= prefs.MaxPageZoom },
					func() { a.stepPageZoom(1) })
			})
		})

		divider()

		// 4. Document & workspace actions.
		{
			splitRow := actionRow(m.Item(), iconColumns2, i18n.T("添加分屏"), a.firstKey("split-add"), d == nil, false)
			splitRow.OnClick(func() {
				a.addSplitPane()
			})
		}
		{
			histRow := actionRow(m.Item(), iconHistory, i18n.T("版本历史…"), a.firstKey("history"), noDoc || isPDF || isBook || isMDZ, false)
			histRow.OnClick(func() {
				a.openVersions()
			})
		}

		withSubmenuPanel := func(parentTrigger ui.Element, subPanel ui.Element, width float32, build func()) {
			savedPill := curPill
			subPill := editor.NewGlassMenuPanel(subPanel, morePanelRadius)
			curPill = subPill
			ui.OnCleanup(savedPill.OpenSubmenu(parentTrigger))
			defer func() {
				curPill = savedPill
			}()
			styleMorePanel(subPanel, width, t, pg, func(pt *ui.Painter, r ui.Rect) {
				subPill.Paint(pt, r, pal.Highlight)
			})
			build()
		}

		exportMenu := m.Submenu()
		actionRow(exportMenu.Trigger, iconUpload, i18n.T("导出"), "", noDoc || isPDF || isBook || isMDZ, true)
		exportMenu.Popup(func(subPanel ui.Element) {
			withSubmenuPanel(exportMenu.Trigger, subPanel, 0, func() {
				switch {
				case wb:
					{
						r := actionRow(exportMenu.Item(), iconImage, i18n.T("导出 PNG 图片"), "", noDoc, false)
						r.OnClick(func() {
							a.exportWhiteboardPNG(d)
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconCopy, i18n.T("复制为 PNG 图片"), "", noDoc, false)
						r.OnClick(func() {
							a.copyWhiteboardPNG(d)
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconWhiteboard, i18n.T("导出 SVG 文件"), "", noDoc, false)
						r.OnClick(func() {
							a.exportWhiteboardSVG(d)
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFilePDF, i18n.T("导出 PDF"), a.firstKey("export-pdf"), noDoc, false)
						r.OnClick(func() {
							a.exportPDF()
						})
					}
				case isDB:
					{
						r := actionRow(exportMenu.Item(), iconDatabase, i18n.T("导出 CSV 文件"), "", noDoc, false)
						r.OnClick(func() {
							_, _ = a.exportDatabaseCSV(d)
						})
					}
				default:
					mdDisabled := noDoc || isPDF || isBook || isMDZ || isDB
					{
						r := actionRow(exportMenu.Item(), iconFilePDF, i18n.T("导出 PDF"), a.firstKey("export-pdf"), mdDisabled, false)
						r.OnClick(func() {
							a.exportPDF()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFileType, i18n.T("导出 Word (.docx)"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportDOCX()
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconImage, i18n.T("导出长图片…"), "", mdDisabled, false)
						r.OnClick(func() {
							a.openLongImageExport()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconCopy, i18n.T("复制为长图片"), "", mdDisabled, false)
						r.OnClick(func() {
							a.copyLongImage()
						})
					}
					divider()
					{
						r := actionRow(exportMenu.Item(), iconFileCode, i18n.T("导出 HTML 网页"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportHTML()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFile, i18n.T("导出 Markdown 文件"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportMarkdown()
						})
					}
					{
						r := actionRow(exportMenu.Item(), iconFileArchive, i18n.T("导出 MDZip (.mdz)"), "", mdDisabled, false)
						r.OnClick(func() {
							a.exportMDZ()
						})
					}
				}
			})
		}, ui.Placement{Side: ui.SideRight, Offset: moreSubMenuOffset, EdgeMargin: 12})

		importMenu := m.Submenu()
		actionRow(importMenu.Trigger, iconDownload, i18n.T("导入数据"), "", sp == nil || sp.IsExternal(), true)
		importMenu.Popup(func(subPanel ui.Element) {
			withSubmenuPanel(importMenu.Trigger, subPanel, 0, func() {
				{
					r := actionRow(importMenu.Item(), iconLink, i18n.T("从网页链接导入…"), "", false, false)
					r.OnClick(func() {
						a.openWebClipModal(a.currentDir(), "")
					})
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconFolder, i18n.T("导入文件夹…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportFolder()
					})
				}
				{
					r := actionRow(importMenu.Item(), iconFolderOpen, i18n.T("打开文件夹作为空间…"), "", false, false)
					r.OnClick(func() {
						a.openFolderAsSpace()
					})
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconDatabase, i18n.T("从 CSV 导入数据库…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportCSV(nil)
					})
				}
				if isDB {
					{
						r := actionRow(importMenu.Item(), iconDatabase, i18n.T("向当前数据库导入 CSV…"), "", false, false)
						r.OnClick(func() {
							a.pickAndImportCSV(d)
						})
					}
				}
				divider()
				{
					r := actionRow(importMenu.Item(), iconFileArchive, i18n.T("从 Notion 导出导入 (ZIP)…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportNotionZIP()
					})
				}
				{
					r := actionRow(importMenu.Item(), iconFolder, i18n.T("从 Notion 导出导入 (文件夹)…"), "", false, false)
					r.OnClick(func() {
						a.pickAndImportNotionFolder()
					})
				}
			})
		}, ui.Placement{Side: ui.SideRight, Offset: moreSubMenuOffset, EdgeMargin: 12})

		if !noDoc && !wb && !isPDF && !isBook && !isMDZ && !isDB && d.mindMap == nil && !d.ed.ReadOnly {
			actionRow(m.Item(), iconSearch, i18n.T("查找和替换"), a.keyLabel("replace"), false, false).OnClick(func() {
				a.openDocumentFind(d, true)
			})
		}
		{
			printRow := actionRow(m.Item(), iconPrinter, i18n.T("打印…"), "", noDoc || isBook || isMDZ || isDB, false)
			printRow.OnClick(func() {
				a.printDoc()
			})
		}
		if !noDoc && a.doc.supportsComments() {
			cmtRow := actionRow(m.Item(), iconMessageSquareText, i18n.T("批注…"), a.firstKey("comments"), false, false)
			cmtRow.OnClick(func() {
				a.toggleCommentsPanel()
			})
		}
		{
			revealRow := actionRow(m.Item(), iconFolderOpen, i18n.RevealDocumentInFileManager(), "", noDoc, false)
			revealRow.OnClick(func() {
				a.revealIn(d.space, d.rel)
			})
		}

		divider()

		// 5. App-wide destinations.
		{
			libRow := actionRow(m.Item(), iconSpaces, i18n.T("资料库"), a.firstKey("library"), false, false)
			libRow.OnClick(func() {
				a.toggleLibrary()
			})
		}
		{
			setRow := actionRow(m.Item(), iconSettings, i18n.T("设置…"), a.firstKey("settings"), false, false)
			setRow.OnClick(func() {
				a.openSettings(tabGeneral)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6, EdgeMargin: 12})
}
