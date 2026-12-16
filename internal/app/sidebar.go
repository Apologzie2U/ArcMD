package app

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dragged is a file or folder of the sidebar being dragged: the ID of its
// space, which it may leave for another (crossspace.go), and its path.
type dragged struct{ space, rel string }

// Sidebar list geometry: row height follows the user's density preference
// (28 compact, 32 standard, 40 comfortable), with matching corner radius,
// icon size and font size.
const (
	rowIndent = 16
	rowGap    = 1
	rowInset  = 8 // the rows' margin from the sidebar's edges

	sidebarVirtualThreshold = 160
	sidebarVirtualOverscan  = 480
)

type sidebarVirtual struct {
	winTop     float32
	winBottom  float32
	curY       float32
	inColumn   bool
	skipH      float32
	skipCount  int
	spacerSeq  int
	sectionKey string
}

func (v *sidebarVirtual) beginSection(key string) {
	if v == nil {
		return
	}
	v.sectionKey = key
	v.inColumn = false
	v.skipH = 0
	v.skipCount = 0
	v.spacerSeq = 0
}

func (v *sidebarVirtual) flush() {
	if v == nil || v.skipCount == 0 {
		return
	}
	h := v.skipH + float32(v.skipCount-1)*rowGap
	ui.Box().Key(fmt.Sprintf("%s-spacer-%d", v.sectionKey, v.spacerSeq)).Style(style.Height(h))
	v.spacerSeq++
	v.skipH = 0
	v.skipCount = 0
	v.inColumn = true
}

func (v *sidebarVirtual) step(h float32, mustKeep bool) bool {
	if v == nil {
		return true
	}
	if v.inColumn || v.skipCount > 0 {
		v.curY += rowGap
	}
	y0 := v.curY
	v.curY += h
	if mustKeep || (y0+h >= v.winTop && y0 <= v.winBottom) {
		v.flush()
		v.inColumn = true
		return true
	}
	v.skipH += h
	v.skipCount++
	return false
}

func (v *sidebarVirtual) noteZeroHeightEmit() {
	c := ui.Current()
	if v == nil {
		return
	}
	// Do not flush into the column or add rowGap: a zero-sized absolute drag
	// source takes no flow space in the column.
	_ = c
}

func (a *App) countVisibleSidebarRows(sp *space.Space, pins, nodes []*vault.Node, limit int) int {
	count := 0
	var walk func(items []*vault.Node, rootPins bool)
	walk = func(items []*vault.Node, rootPins bool) {
		for _, n := range items {
			if count > limit {
				return
			}
			if rootPins {
				if sp.PinsCollapsed && !a.holdsOpen(sp, n.Path) {
					continue
				}
			} else if a.hidden(sp, n) {
				continue
			}
			count++
			if n.Dir {
				if sp.IsExpanded(n.Path) {
					if len(n.Children) == 0 {
						count++
					} else {
						walk(n.Children, false)
					}
				} else if a.holdsOpen(sp, n.Path) && (a.doc != nil && a.doc.rel != n.Path) {
					count++
				}
			} else if vault.IsDatabase(n.Path) {
				if mdir := a.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) && sp.IsExpanded(mdir.Path) {
					count += 1 + len(mdir.Children)
				}
			}
		}
	}
	walk(pins, true)
	if count <= limit {
		walk(nodes, false)
	}
	return count
}

func (a *App) isDraggedSidebarSource(sp *space.Space, rel string, live bool) bool {
	if a.carried != nil && *a.carried == (dragged{sp.ID, rel}) {
		return true
	}
	if a.carrying != nil && *a.carrying == (dragged{sp.ID, rel}) {
		return true
	}
	return live && a.dragGrab.active && a.dragGrab.space == sp.ID && a.dragGrab.rel == rel
}

func (a *App) mustKeepSidebarRow(sp *space.Space, n *vault.Node, live bool) bool {
	if vault.IsDatabase(n.Path) {
		return true
	}
	if a.isDraggedSidebarSource(sp, n.Path, live) {
		return true
	}
	if live && a.dragSettle.active && a.dragSettle.space == sp.ID && a.dragSettle.rel == n.Path {
		return true
	}
	if live && a.renameSpace == sp.ID && a.renaming == n.Path {
		return true
	}
	return false
}

func (a *App) sidebarDensity() string {
	if a.prefs == nil {
		return ""
	}
	return a.prefs.SidebarDensity
}

func (a *App) sidebarRowHeight() float32 {
	if a.prefs == nil {
		return 32
	}
	return a.prefs.SidebarRowHeight()
}

func (a *App) sidebarRowFontSize() float32 {
	switch a.sidebarDensity() {
	case "compact":
		return 13
	case "comfortable":
		return 14
	default:
		return 13.5
	}
}

func (a *App) sidebarRowRadius() float32 {
	switch a.sidebarDensity() {
	case "compact":
		return 7
	case "comfortable":
		return 10
	default:
		return 8
	}
}

func (a *App) sidebarRowInsetY() float32 {
	if a.sidebarDensity() == "compact" {
		return 1.5
	}
	return 2
}

func (a *App) sidebarRowIconSize() float32 {
	if a.sidebarDensity() == "compact" {
		return 15
	}
	return 16
}

// holdSidebarMenu pairs a root menu's lifetime with the floating sidebar,
// including menus opened by a button or the keyboard.
func (a *App) holdSidebarMenu() {
	if !a.folded() {
		return
	}
	a.peekMenus++
	a.modelChanged()
	ui.OnCleanup(func() {
		a.peekMenus--
		a.modelChanged()
	})
}

// sidebar is Arc's sidebar: room for the window's buttons, the favorites,
// the strip of spaces with the active one's header and folders, and the
// spaces at the foot. floating draws it over the content, while it is
// folded away.
func (a *App) sidebar(floating bool) {
	c := ui.Current()
	sp := a.state.ActiveSpace()
	bars := c.TitleBar()
	// The strip of spaces runs edge to edge, so the sidebar's margins are
	// its parts' own.
	col := ui.Column().Key("sidebar").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 0, 10, 0))
	// Follow the card through gaps in the list and the space bar.
	// MyGo sends drag moves only to drop targets. A gap commits no move.
	col.OnDrop[dragged](func(dragged, ui.Point) {})
	col.OnFileDragOver(func(in bool) {
		if cur := a.state.ActiveSpace(); cur != nil && !a.modalBlocksSidebarKeys() {
			a.fileDropTarget(in, fileDropSidebar, "", cur.Name)
		}
	}).OnFileDrop(func(files []string) {
		if cur := a.state.ActiveSpace(); cur != nil && !a.modalBlocksSidebarKeys() {
			a.importDroppedFiles(cur, "", files)
			a.modelChanged()
		}
	})
	a.trackDragCard(col)
	// A sideways swipe over the sidebar pages through the spaces.
	col.OnScroll(func(ev ui.ScrollEvent) bool {
		if a.pagerScroll(ev, c.Now()) {
			a.modelChanged()
			return true
		}
		return false
	})
	col.Children(func() {
		top := ui.Row().Style(style.Height(func() float32 { return max(bars.Get().Height, 46) }), style.Padding(0, 10, 0, 10), style.Align(style.Center))
		if !floating {
			top.Style(style.PaddingStart(func() float32 { return bars.Get().Left })).DragWindow()
		}
		topFavOver := ui.NewSignal(false)
		if sp != nil {
			a.trackDragCard(top)
			top.OnDrop[dragged](func(d dragged, _ ui.Point) {
				if !a.acceptsFavoriteDrop(d) {
					return
				}
				a.dragGrab.consumed = true
				a.pinAt(d, 0)
				a.listDrop = nil
				a.favStripOver = false
				a.modelChanged()
			})
			top.OnDragOver[dragged](func(d dragged, in bool) { topFavOver.Set(in && a.acceptsFavoriteDrop(d)) })
		}
		top.Children(func() {
			ui.Spacer()
			label := i18n.T("收起侧边栏")
			if floating {
				label = i18n.T("固定侧边栏")
			}
			iconButton("toggle-sidebar", iconSidebar, label, a.withKey(label, "sidebar"), false).OnClick(func() {
				a.toggleSidebar()
			})
		})
		if sp == nil {
			return
		}
		padded := func(key string, fn func()) {
			ui.Column().Key(key).Style(style.Padding(0, 10, 0, 10)).Children(fn)
		}
		type sections struct{ draft, favorites bool }
		ui.DynamicOn(func() sections {
			a.watchModel()
			return sections{a.spaceForm.open && a.spaceForm.id == "", a.favoritesVisible() || topFavOver.Get() || a.favStripOver}
		}, func(v sections) {
			if f := &a.spaceForm; v.draft {
				ui.Column().Key("space-form-pad").Style(style.Grow(1), style.MinHeight(0), style.Margin(6, 0, 6, 0), style.Padding(0, 10, 0, 10)).Children(func() { a.spaceDraft(f) })
				padded("foot", a.spaceBar)
				return
			}
			favShown := v.favorites
			body := ui.Column().Key("sidebar-body").Style(style.Grow(1), style.MinHeight(0), style.Gap(6))
			if favShown {
				body.Style(style.Margin(6, 0, 0, 0))
			}
			body.Children(func() {
				if favShown {
					grid := ui.NewMemo(func() favoriteGrid {
						a.watchModel()
						slots := len(a.state.Favorites)
						if drop := a.favDrop; drop != nil && drop.from < 0 {
							slots++
						}
						return a.gridOf(slots)
					})
					gridHeight := ui.AnimateTo(func() float32 { return grid.Get().h }, listAnim)
					type gridState struct {
						revision uint64
						doc      *document
						drop     favDrop
						over     bool
						renaming string
						dark     bool
						darkness int
					}
					ui.DynamicOn(func() gridState {
						a.watchModel()
						k := gridState{
							revision: a.sidebarRevision,
							doc:      a.doc,
							over:     topFavOver.Get(),
							renaming: a.renaming,
							dark:     a.look.Dark,
							darkness: int(a.look.darkness*100 + 0.5),
						}
						if a.favDrop != nil {
							k.drop = *a.favDrop
						}
						return k
					}, func(k gridState) { a.favorites(k.over, grid, gridHeight) })
				} else {
					a.favStripOver = false
				}
				a.pagerView(favShown)
				a.updateBanner()
				padded("foot", a.spaceBar)
			})
		})
	})
}

// pagerView is the strip of spaces, each a page as wide as the sidebar, at
// the place the pager shows; only the pages in view are built.
func (a *App) pagerView(favShown bool) {
	box := ui.Column().Key("pager").Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip))
	a.tourMark("swipe", box)
	size := box.Size()
	ui.Watch(func() float32 { return size.Get().Width }, func(w, _ float32) {
		if w > 0 {
			a.pager.width = w
		}
	})
	left := func(sp *space.Space) float32 {
		a.watchModel()
		i := a.spaceIndex(sp.ID)
		if i < 0 {
			return 0
		}
		return float32(i-a.activeIndex())*size.Get().Width + float32(a.pagerOffset())
	}
	box.Children(func() {
		ui.For(func() []*space.Space {
			a.watchModel()
			active, w := a.activeIndex(), size.Get().Width
			var visible []*space.Space
			for i, sp := range a.state.Spaces {
				x := left(sp)
				carrying := a.carried != nil && a.carried.space == sp.ID
				if i == active || carrying || w > 0 && x < w && x+w > 0 {
					visible = append(visible, sp)
				}
			}
			return visible
		}, func(sp *space.Space) string { return sp.ID }, func(sp *space.Space) {
			isLive := func() bool {
				a.watchModel()
				// A spring-loaded destination takes the carried row as
				// soon as its tree slides under the pointer.
				return sp == a.state.ActiveSpace() && (!a.pager.moving() || a.carried != nil)
			}
			ui.Column().Key("page-"+sp.ID).Style(style.Position(style.Absolute), style.Left(func() float32 { return left(sp) }),
				style.Top(0), style.Width(style.Percent(100)), style.Height(style.Percent(100))).Children(func() {
				a.spaceColumn(sp, isLive, true, favShown)
			})
		})
	})
}

// spaceColumn is a space's page: its header, its pinned documents and
// folders, Cra's line, and the rest of its folders, in its own look. live
// is the active space at rest, whose rows act; the others show only.
func (a *App) spaceColumn(sp *space.Space, isLive func() bool, header, favShown bool) {
	c := ui.Current()
	pinHeight := ui.NewAnimated(0, listAnim)
	pinMeasured := ui.NewSignal(false)
	ui.Watch(pinHeight.Settled, func(settled, _ bool) {
		if settled && a.state.ActiveSpace() == sp {
			a.modelChanged()
		}
	})
	build := func(live bool) {
		t := a.columnTheme(c, sp)
		nodes, err := a.treeOf(sp)
		if sp.IsExternal() {
			if missing := countMissingNodes(nodes); missing > 0 {
				a.externalMissingBar(sp, missing, live)
			}
		}
		pins := pinnedNodes(sp, nodes)
		sess := a.session(sp.ID)
		rowCount := a.countVisibleSidebarRows(sp, pins, nodes, sidebarVirtualThreshold)
		sticky := func() bool {
			a.watchModel()
			stiff := err == nil && (rowCount > sidebarVirtualThreshold || sess.tree.MaxY() > 2 || (sess.stickyNewDoc && (sess.tree.MaxY() > 0.5 || a.listDragging)))
			sess.stickyNewDoc = stiff
			return stiff
		}
		ui.Column().Key("tree-wrap").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			tree := ui.ScrollView().Key("tree").Style(style.Grow(1), style.MinHeight(0)).TrackScroll(sess.tree.Track())
			restingPins := len(pins)
			highlight := 0
			if live {
				if !a.modalBlocksSidebarKeys() {
					over := ui.NewSignal(false)
					tree.OnFileDragOver(func(in bool) { over.Set(in); a.fileDropTarget(in, fileDropSidebar, "", sp.Name); tree.Repaint() })
					tree.DrawOver(func(p *ui.Painter, r ui.Rect) {
						if !over.Peek() {
							return
						}
						p.StrokeDashed(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}, style.Palette.Accent.Alpha(0.65), 10, 1.5)
					})
					tree.OnFileDrop(func(files []string) { a.importDroppedFiles(sp, "", files); a.modelChanged() })
				}
				a.listDrag(tree)

				a.contextMenu(tree, func(m *editor.PopupMenu) { a.listMenu(m, sp) })
				{
					tree.OnShortcut(ui.Cmd, ui.KeyBackspace, func() {
						if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
							return
						}
						if group := a.activePickedGroup(); len(group) > 0 {
							a.trashGroup(group)
						}
					})
					tree.OnShortcut(ui.Cmd, ui.KeyC, func() {
						if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
							return
						}
						if group := a.activePickedGroup(); len(group) > 0 {
							a.copyEntries(sp, group)
						}
					})
					tree.OnShortcut(ui.Cmd, ui.KeyV, func() {
						if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
							return
						}
						if a.canPasteInto(sp, "") {
							a.pasteInto(sp, "", "")
						}
					})
				}
			}
			rh := a.sidebarRowHeight()
			treeSize := tree.Size()
			type window struct {
				band     int
				height   float32
				dragged  string
				drop     listDrop
				dragging bool
				floating bool
			}
			tree.Children(func() {
				ui.DynamicOn(func() window {
					var w window
					if live {
						a.watchModel()
						w.dragging = a.listDragging
						// Restore the landed row when the floating card finishes
						// its glide, even if the pointer hasn't moved.
						w.floating = a.dragGrab.active || a.dragSettle.active
						if a.carrying != nil {
							w.dragged = a.carrying.rel
						}
						if a.listDrop != nil {
							w.drop = *a.listDrop
						}
					}
					if rowCount > sidebarVirtualThreshold {
						w.band = int(sess.tree.Y() / sidebarVirtualOverscan)
						w.height = treeSize.Get().Height
					}
					return w
				}, func(w window) {
					if live {
						a.rows = a.rows[:0]
						a.slot, restingPins = a.computeSlot(sp, pins, a.listOver)
						highlight = a.dropSection(a.listDrop)
					}
					var virt *sidebarVirtual
					if rowCount > sidebarVirtualThreshold {
						top := float32(w.band) * sidebarVirtualOverscan
						height := w.height
						if height <= 0 {
							height = 800
						}
						virt = &sidebarVirtual{winTop: top - sidebarVirtualOverscan, winBottom: top + height + 2*sidebarVirtualOverscan}
					}

					if err != nil {
						card := ui.Column().Key("tree-offline").Style(style.Margin(4, 2), style.Padding(10, 10), style.Gap(6), style.Radius(10), style.Background(style.Palette.Danger.Alpha(0.1)), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.28)))
						card.Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Icon(iconAlert).Style(style.FontSize(13), style.TextColor(style.Palette.Danger), style.NoShrink(true))
								ui.Text(i18n.T("无法访问空间文件夹")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.MinWidth(0))
							})
							ui.Text(shortPath(sp.Root)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(sp.Root)
							ui.Row().Style(style.Gap(6), style.Padding(2, 0, 0, 0)).Children(func() {
								a.button("tree-retry", i18n.T("重试"), sbtnSecondary, false).OnClick(func() {
									a.refreshSpaceFolder(sp, true)
								})
								a.button("tree-relocate", i18n.T("重新定位…"), sbtnPrimary, false).OnClick(func() {
									a.relocateSpaceFolder(sp)
								})
							})
						})
						if virt != nil {
							virt.curY += 108
						}
					}
					// Cra's sections: 3 DIPs on top, the pinned rows (with the
					// placeholder taking a drag while there are none), the line,
					// then the rest. The section a drop pins or unpins into lights up.
					ui.Box().Style(style.Height(3))
					if virt != nil {
						virt.curY += 3
					}
					// The sections, the line and the rows all move as Cra's list
					// moves its views: rows coming fade in, rows going fade out
					// where they were, the rest slide, over 0.22 s.
					pinClip := ui.Column().Style(style.Height(func() style.Length {
						if !pinMeasured.Get() {
							return style.Auto
						}
						return style.Px(pinHeight.Get())
					}), style.Overflow(style.Clip), style.NoShrink(true))
					pinClip.Children(func() {
						pinned := ui.Column().Key("pinned").Style(style.NoShrink(true)).Style(style.Gap(rowGap), style.Radius(10)).Style(sectionMove)
						if highlight == sectionPinned && restingPins > 0 {
							pinned.Style(style.Background(hoverFill(t)))
						}
						if live {
							a.tourMark("pinned", pinned)
						}
						pinned.Children(func() {
							virt.beginSection("pinned")
							slotHere := live && a.slot.active && a.slot.parent == pinRoot
							for i, n := range pins {
								// Folded, the section keeps only the pin holding the
								// open document in sight.
								if sp.PinsCollapsed && !a.holdsOpen(sp, n.Path) {
									continue
								}
								if slotHere && !a.slot.emitted && a.slot.index <= i {
									virt.step(rh, true)
									a.dragSlot(0, pinRoot, a.slot.index, a.slot.self)
									a.slot.emitted = true
								}
								if a.isDraggedSidebarSource(sp, n.Path, live) {
									virt.noteZeroHeightEmit()
									a.nodeRow(sp, n, 0, pinRoot, i, live, virt != nil)
								} else if virt.step(rh, a.mustKeepSidebarRow(sp, n, live)) {
									a.nodeRow(sp, n, 0, pinRoot, i, live, virt != nil)
								}
								if n.Dir {
									a.folderContent(sp, n, 1, live, virt)
								} else if vault.IsDatabase(n.Path) {
									a.databaseViewTree(sp, n, 1, live)
									if mdir := a.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
										a.databaseManagedFolderContent(sp, mdir, 1, live, virt)
									}
								}
							}
							if slotHere && !a.slot.emitted {
								virt.step(rh, true)
								a.dragSlot(0, pinRoot, a.slot.index, a.slot.self)
								a.slot.emitted = true
							}
							if live && a.listDragging && restingPins == 0 && !(a.slot.active && a.slot.parent == pinRoot) {
								virt.step(rh, true)
								a.pinPlaceholder(highlight == sectionPinned)
							}
							virt.flush()
						})
						size := pinned.Size()
						ui.Watch(size.Get, func(measured, _ ui.Size) {
							// A newly mounted section has no layout yet. Keep the
							// previous height until its first measured frame.
							if measured.Width == 0 {
								return
							}
							if !pinMeasured.Peek() {
								pinHeight.Jump(measured.Height)
								pinMeasured.Set(true)
							} else {
								pinHeight.Set(measured.Height)
							}
						})
					})
					today := a.showsAny(sp, nodes) || live && a.slot.active && a.slot.parent != pinRoot
					a.divider(sp, live, today)
					if virt != nil && today {
						virt.curY += 18
					}
					rest := ui.Column().Key("today").Style(style.Gap(rowGap), style.Radius(10)).Style(sectionMove)
					if highlight == sectionToday {
						rest.Style(style.Background(hoverFill(t)))
					}
					rest.Children(func() {
						virt.beginSection("today")
						a.splitSidebarRow(sp, live)
						if virt != nil {
							if s := sess.split; s != nil && len(s.panes) >= 2 {
								virt.curY += rh + 6
								virt.inColumn = true
							}
						}
						a.nodes(sp, nodes, 0, "", live, virt)
						virt.flush()
					})
					ui.Show(func() bool { return err == nil && !sticky() }, func() {
						ui.Box().Key("new-doc-inline").Style(style.Padding(6, 0, 0, 0)).Children(func() {
							a.newDocRow(sp, live, true)
						})
					})
					ui.Box().Style(style.Height(6))
				})
			})
			ui.Show(sticky, func() {
				footer := ui.Box().Key("new-doc-sticky").Style(style.Padding(6, 0, 0, 0), style.NoShrink(true))
				footer.Draw(func(p *ui.Painter, r ui.Rect) {
					if sess.tree.Y() < sess.tree.MaxY()-1 {
						p.Fill(ui.Rect{X: r.X + 4, Y: r.Y, W: max(0, r.W-8), H: 1}, separator(t), 0)
					}
				})
				footer.Children(func() {
					a.newDocRow(sp, live, false)
				})
			})
		})
	}
	// Every page sits in a Themed, the active one at rest in the window's
	// theme, so a row keeps its identity as its page stops being active:
	// a drag carried to another space goes on from it.
	th := func() *ui.Theme {
		a.watchModel()
		return a.columnTheme(c, sp)
	}
	type treeState struct {
		folder                       string
		revision                     uint64
		treeEpoch                    uint64
		doc                          *document
		renaming, spaceName, density string
		picks                        string
		live, edit, dark             bool
		darkness                     int
		virtualized                  bool
	}
	ui.Themed(th).Key("theme").Style(style.Grow(1), style.MinHeight(0), style.Background(style.Transparent)).Children(func() {
		// Cra's column: the header 8 DIPs under the favorites when shown, or
		// aligned flush with the main card's top edge when favorites are hidden.
		ui.Column().Key("column").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, rowInset, 0, rowInset)).Children(func() {
			if header {
				pad := ui.Column().Key("header-pad")
				if favShown {
					pad.Style(style.Margin(8, 0, 0, 0))
				}
				pad.Children(func() {
					type headerState struct {
						name, icon, symbol, edit string
						collapsed, live          bool
					}
					ui.DynamicOn(func() headerState {
						a.watchModel()
						h := headerState{sp.Name, sp.Icon, sp.Symbol, "", sp.PinsCollapsed, isLive()}
						if f := &a.spaceForm; f.open && f.id == sp.ID {
							h.edit = f.edit
						}
						return h
					}, func(h headerState) { a.spaceHeader(sp, h.live) })
				})
			}
			ui.DynamicOn(func() treeState {
				a.watchModel()
				if sp.IsExternal() && isLive() {
					if folder := a.visibleExternalFolder(sp); folder != nil {
						return treeState{folder: folder.dir}
					}
				}
				nodes, _ := a.treeOf(sp)
				pins := pinnedNodes(sp, nodes)
				virt := a.countVisibleSidebarRows(sp, pins, nodes, sidebarVirtualThreshold) > sidebarVirtualThreshold
				if !virt {
					return treeState{treeEpoch: a.treeEpoch, live: isLive()}
				}
				lk := a.columnLook(sp)
				return treeState{
					"", a.sidebarRevision, a.treeEpoch, a.doc, a.renaming, sp.Name, a.sidebarDensity(), a.picksFingerprint(), isLive(), a.spaceForm.open,
					lk.Dark, int(lk.darkness*100 + 0.5), true,
				}
			}, func(ts treeState) {
				if ts.folder != "" {
					a.externalFolderSidebar(sp, ts.folder)
					return
				}
				if !ts.virtualized {
					a.spaceColumnPersistent(sp, ts.live, pinHeight, pinMeasured)
					return
				}
				build(ts.live)
			})
			if sp.IsExternal() {
				ui.DynamicOn(func() string {
					a.watchModel()
					if !isLive() {
						return ""
					}
					return a.externalFolderSwitchLabel(sp)
				}, func(label string) {
					if label == "" {
						return
					}
					btn := ui.ButtonBase().Key("external-folder-switch").Style(style.Height(28), style.Margin(2, 0, 4, 0), style.Padding(0, 10), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
						Label(i18n.T(label))
					btn.Style(style.Hover(style.Background(hoverFill(th()))))
					btn.Children(func() {
						ui.Text(i18n.T(label)).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
					btn.OnClick(func() {
						a.toggleExternalFolder(sp)
					})
				})
			}
		})
	})
}

type sidebarRowKind uint8

const (
	sbRowNode sidebarRowKind = iota
	sbRowEmpty
	sbRowDragSlot
	sbRowPinPlaceholder
	sbRowSplit
	sbRowDBViews
	sbRowDBFilesHdr
)

type sidebarRowItem struct {
	kind        sidebarRowKind
	key         string
	path        string
	parent      string
	title       string
	depth       int
	index       int
	dir         bool
	renaming    bool
	pinned      bool
	missing     bool
	carried     bool
	settling    bool
	holdsOpen   bool
	pulsing     bool
	density     string
	slotSelf    bool
	slotFromLst bool
	lit         bool
	count       int
	splitKey    string
	dbViewsKey  string
	externalTip string
}

type sidebarSnapshot struct {
	err         error
	pinned      []sidebarRowItem
	today       []sidebarRowItem
	restingPins int
	highlight   int
	showToday   bool
	nodesByPath map[string]*vault.Node
}

func (s sidebarSnapshot) equal(o sidebarSnapshot) bool {
	if (s.err == nil) != (o.err == nil) || s.restingPins != o.restingPins || s.highlight != o.highlight || s.showToday != o.showToday {
		return false
	}
	return slices.Equal(s.pinned, o.pinned) && slices.Equal(s.today, o.today)
}

func sidebarRowItemKey(it sidebarRowItem) string { return it.key }

func (a *App) syncSidebarRowBounds(key string, el ui.Element, isDrop bool) {
	lb := el.LayoutBounds()
	for i := range a.rows {
		if a.rows[i].el == el || (isDrop && ((key == "drag-slot" && a.rows[i].slot) || (key == "pin-placeholder" && a.rows[i].placeholder))) || (!isDrop && "node:"+a.rows[i].rel == key) {
			a.rows[i].el = el
			a.rows[i].r = lb
			if isDrop {
				a.rows[i].target = lb
			}
			break
		}
	}
}

func (a *App) registerSidebarRowEl(rowEls map[string]ui.Element, key string, el ui.Element, isDrop bool) {
	if rowEls == nil {
		return
	}
	rowEls[key] = el
	ui.OnCleanup(func() {
		if rowEls[key] == el {
			delete(rowEls, key)
		}
	})
	a.syncSidebarRowBounds(key, el, isDrop)
	size := el.Size()
	ui.Effect(func() {
		a.watchModel()
		size.Get()
		a.syncSidebarRowBounds(key, el, isDrop)
	})
}

func (a *App) buildSidebarSnapshot(sp *space.Space, live bool, rowEls map[string]ui.Element) sidebarSnapshot {
	nodes, err := a.treeOf(sp)
	pins := pinnedNodes(sp, nodes)
	density := a.sidebarDensity()

	restingPins := len(pins)
	highlight := 0
	if live {
		a.slot, restingPins = a.computeSlot(sp, pins, a.listOver)
		highlight = a.dropSection(a.listDrop)
	}

	snap := sidebarSnapshot{
		err:         err,
		restingPins: restingPins,
		highlight:   highlight,
		showToday:   a.showsAny(sp, nodes) || live && a.slot.active && a.slot.parent != pinRoot,
		nodesByPath: map[string]*vault.Node{},
	}
	var frames []rowFrame
	attachEl := func(key string, f rowFrame, isDrop bool) rowFrame {
		if el, ok := rowEls[key]; ok && el.Valid() {
			f.el = el
			lb := el.LayoutBounds()
			f.r = lb
			if isDrop {
				f.target = lb
			}
		}
		return f
	}

	emitSlot := func(dst *[]sidebarRowItem, depth int, parent string, idx int, self bool) {
		it := sidebarRowItem{
			kind:        sbRowDragSlot,
			key:         "drag-slot",
			parent:      parent,
			depth:       depth,
			index:       idx,
			slotSelf:    self,
			slotFromLst: a.slot.fromList,
			density:     density,
		}
		*dst = append(*dst, it)
		if live {
			frames = append(frames, attachEl(it.key, rowFrame{
				slot:     true,
				slotSelf: self,
				parent:   parent,
				index:    idx,
				depth:    depth,
			}, true))
		}
	}

	makeNodeItem := func(n *vault.Node, depth int, parent string, index int) sidebarRowItem {
		snap.nodesByPath[n.Path] = n
		chosen := !a.updates.whatsNewOpen && !n.Dir && a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path
		renaming := live && a.renameSpace == sp.ID && a.renaming == n.Path
		pinned := !n.Dir && inPins(sp, n.Path)
		missing := !n.Dir && sp.IsExternal() && n.Missing
		carried := a.carried != nil && *a.carried == dragged{sp.ID, n.Path}
		settling := live && !renaming && a.dragSettle.active && a.dragSettle.space == sp.ID && a.dragSettle.rel == n.Path
		externalTip := ""
		if sp.IsExternal() {
			externalTip = sp.ExternalFiles[n.Path]
			if n.Missing {
				externalTip = i18n.T("文件已不存在") + " · " + externalTip
			}
		}
		it := sidebarRowItem{
			kind:        sbRowNode,
			key:         "node:" + n.Path,
			path:        n.Path,
			parent:      parent,
			title:       n.Title(),
			depth:       depth,
			index:       index,
			dir:         n.Dir,
			renaming:    renaming,
			pinned:      pinned,
			missing:     missing,
			carried:     carried,
			settling:    settling,
			holdsOpen:   a.holdsOpen(sp, n.Path),
			pulsing:     chosen && !a.newDocPulse.IsZero(),
			density:     density,
			externalTip: externalTip,
		}
		if live && !carried {
			frames = append(frames, attachEl(it.key, rowFrame{
				rel:    n.Path,
				parent: parent,
				index:  index,
				depth:  depth,
				dir:    n.Dir,
				open:   n.Dir && sp.IsExpanded(n.Path),
			}, false))
		}
		return it
	}

	var collectNodes func(dst *[]sidebarRowItem, list []*vault.Node, depth int, parent string)
	var collectFolderBody func(dst *[]sidebarRowItem, n *vault.Node, depth int)
	var collectFolderContent func(dst *[]sidebarRowItem, n *vault.Node, depth int)
	var collectDBContent func(dst *[]sidebarRowItem, n *vault.Node, depth int)

	collectDBContent = func(dst *[]sidebarRowItem, n *vault.Node, depth int) {
		if sp.IsExpanded(n.Path) {
			views := a.sidebarViewsFor(sp, n.Path, n.Modified)
			if len(views) > 0 {
				var kb strings.Builder
				isDocActive := a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path && a.doc.isDatabase()
				if isDocActive {
					kb.WriteString(a.doc.dbView.ActiveViewID())
				}
				kb.WriteByte('|')
				if live && a.dbViewRename.spaceID == sp.ID && a.dbViewRename.dbRel == n.Path {
					kb.WriteString(a.dbViewRename.viewID)
				}
				for _, v := range views {
					kb.WriteByte('\x00')
					kb.WriteString(v.ID)
					kb.WriteByte(':')
					kb.WriteString(string(v.Type))
					kb.WriteByte(':')
					kb.WriteString(v.Name)
				}
				snap.nodesByPath[n.Path] = n
				*dst = append(*dst, sidebarRowItem{
					kind:       sbRowDBViews,
					key:        "db-views:" + n.Path,
					path:       n.Path,
					depth:      depth,
					density:    density,
					dbViewsKey: kb.String(),
				})
			}
		}
		if mdir := a.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
			if !sp.IsExpanded(mdir.Path) {
				collectFolderContent(dst, mdir, depth)
				return
			}
			snap.nodesByPath[mdir.Path] = mdir
			*dst = append(*dst, sidebarRowItem{
				kind:    sbRowDBFilesHdr,
				key:     "db-files-hdr:" + mdir.Path,
				path:    mdir.Path,
				depth:   depth,
				count:   docCount(mdir),
				density: density,
			})
			collectFolderBody(dst, mdir, depth+1)
		}
	}

	collectFolderBody = func(dst *[]sidebarRowItem, n *vault.Node, depth int) {
		if !a.showsAny(sp, n.Children) {
			if live && a.slot.active && a.slot.parent == n.Path && !a.slot.emitted {
				emitSlot(dst, depth, n.Path, a.slot.index, a.slot.self)
				a.slot.emitted = true
				return
			}
			*dst = append(*dst, sidebarRowItem{
				kind:    sbRowEmpty,
				key:     "empty:" + n.Path,
				path:    n.Path,
				depth:   depth,
				density: density,
			})
			return
		}
		collectNodes(dst, n.Children, depth, n.Path)
	}

	collectFolderContent = func(dst *[]sidebarRowItem, n *vault.Node, depth int) {
		if sp.IsExpanded(n.Path) {
			collectFolderBody(dst, n, depth)
			return
		}
		if !a.holdsOpen(sp, n.Path) || a.doc.rel == n.Path {
			return
		}
		doc := vault.Find(n.Children, a.doc.rel)
		if doc == nil || a.hidden(sp, doc) {
			return
		}
		parent := parentDir(doc.Path)
		index := 0
		if pn := vault.Find(n.Children, parent); pn != nil || parent == n.Path {
			kids := n.Children
			if pn != nil {
				kids = pn.Children
			}
			for i, k := range kids {
				if k.Path == doc.Path {
					index = i
				}
			}
		}
		*dst = append(*dst, makeNodeItem(doc, depth, parent, index))
	}

	collectNodes = func(dst *[]sidebarRowItem, list []*vault.Node, depth int, parent string) {
		slotHere := live && a.slot.active && a.slot.parent == parent
		for i, n := range list {
			if slotHere && !a.slot.emitted && a.slot.index <= i {
				emitSlot(dst, depth, parent, a.slot.index, a.slot.self)
				a.slot.emitted = true
			}
			if a.hidden(sp, n) {
				continue
			}
			*dst = append(*dst, makeNodeItem(n, depth, parent, i))
			if n.Dir {
				collectFolderContent(dst, n, depth+1)
			} else if vault.IsDatabase(n.Path) {
				collectDBContent(dst, n, depth+1)
			}
		}
		if slotHere && !a.slot.emitted {
			emitSlot(dst, depth, parent, a.slot.index, a.slot.self)
			a.slot.emitted = true
		}
	}

	// Collect pinned section.
	slotPin := live && a.slot.active && a.slot.parent == pinRoot
	for i, n := range pins {
		if sp.PinsCollapsed && !a.holdsOpen(sp, n.Path) {
			continue
		}
		if slotPin && !a.slot.emitted && a.slot.index <= i {
			emitSlot(&snap.pinned, 0, pinRoot, a.slot.index, a.slot.self)
			a.slot.emitted = true
		}
		snap.pinned = append(snap.pinned, makeNodeItem(n, 0, pinRoot, i))
		if n.Dir {
			collectFolderContent(&snap.pinned, n, 1)
		} else if vault.IsDatabase(n.Path) {
			collectDBContent(&snap.pinned, n, 1)
		}
	}
	if slotPin && !a.slot.emitted {
		emitSlot(&snap.pinned, 0, pinRoot, a.slot.index, a.slot.self)
		a.slot.emitted = true
	}
	if live && a.listDragging && restingPins == 0 && !(a.slot.active && a.slot.parent == pinRoot) {
		it := sidebarRowItem{
			kind:    sbRowPinPlaceholder,
			key:     "pin-placeholder",
			lit:     highlight == sectionPinned,
			density: density,
		}
		snap.pinned = append(snap.pinned, it)
		frames = append(frames, attachEl(it.key, rowFrame{placeholder: true, parent: pinRoot}, true))
	}

	// Collect today section.
	if s := a.session(sp.ID).split; s != nil && len(s.panes) >= 2 {
		var kb strings.Builder
		if a.split == s {
			kb.WriteString(fmt.Sprintf("act:%d|", s.active))
		}
		for _, p := range s.panes {
			if p.doc != nil {
				kb.WriteString(p.doc.rel)
				kb.WriteByte(':')
				kb.WriteString(p.doc.title())
			}
			kb.WriteByte('|')
		}
		snap.today = append(snap.today, sidebarRowItem{
			kind:     sbRowSplit,
			key:      "split-row",
			density:  density,
			splitKey: kb.String(),
		})
	}
	collectNodes(&snap.today, nodes, 0, "")

	if live {
		a.rows = frames
	}
	return snap
}

func (a *App) renderSidebarItem(sp *space.Space, live bool, snap *ui.Memo[sidebarSnapshot], rowEls map[string]ui.Element, it sidebarRowItem) {
	switch it.kind {
	case sbRowNode:
		n := snap.Peek().nodesByPath[it.path]
		if n == nil {
			nodes, _ := a.treeOf(sp)
			n = vault.Find(nodes, it.path)
		}
		if n == nil {
			return
		}
		a.nodeRowWith(sp, n, it.depth, it.parent, it.index, live, false, rowEls)
	case sbRowEmpty:
		txt := ui.Text(i18n.T("空文件夹")).Key("empty:"+it.path).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.PaddingStart(float32(10+it.depth*rowIndent+27)), style.Height(28))
		tr := &ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true, ExitDuration: 140 * time.Millisecond, ExitEase: ui.EaseOut}
		txt.Style(style.Of(ui.Animate(tr), style.Enter(style.Y(-6), style.Opacity(0)), style.Exit(style.Y(-6), style.Opacity(0))))
	case sbRowDragSlot:
		a.dragSlotWith(it.depth, it.parent, it.index, it.slotSelf, rowEls)
	case sbRowPinPlaceholder:
		a.pinPlaceholderWith(it.lit, rowEls)
	case sbRowSplit:
		a.splitSidebarRow(sp, live)
	case sbRowDBViews:
		n := snap.Peek().nodesByPath[it.path]
		if n != nil {
			a.databaseViewTree(sp, n, it.depth, live)
		}
	case sbRowDBFilesHdr:
		c := ui.Current()
		t := c.Theme()
		indent := float32(it.depth * rowIndent)
		hdr := ui.Row().Key("db-files-hdr:"+sp.ID+"/"+it.path).Style(style.Height(28), style.Margin(2, 0, 0, indent), style.Padding(0, 8, 0, 10), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
			Role(ui.RoleButton).Label(i18n.T("收起数据文件")).Tooltip(i18n.T("收起数据文件"))
		hdrTr := &ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true, ExitDuration: 140 * time.Millisecond, ExitEase: ui.EaseOut}
		hdr.Style(style.Of(ui.Animate(hdrTr), style.Enter(style.Y(-6), style.Opacity(0)), style.Exit(style.Y(-6), style.Opacity(0))))
		if live {
			hdr.Style(style.Hover(style.Background(hoverFill(t))))
		}
		hdr.Children(func() {
			ui.Icon(iconChevronDown).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			ui.Text(i18n.T("数据文件")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			if it.count > 0 {
				ui.Text(fmt.Sprint(it.count)).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
			}
		})
		hdr.OnClick(func() {
			if live {
				sp.SetExpanded(it.path, false)
				a.saveState()
			}
		})
	}
}

func (a *App) spaceColumnPersistent(sp *space.Space, live bool, pinHeight *ui.Animated, pinMeasured *ui.Signal[bool]) {
	c := ui.Current()
	sess := a.session(sp.ID)
	rowEls := map[string]ui.Element{}

	if sp.IsExternal() {
		type extMissingKey struct {
			missing  int
			dark     bool
			darkness int
		}
		ui.DynamicOn(func() extMissingKey {
			a.watchModel()
			nodes, _ := a.treeOf(sp)
			lk := a.columnLook(sp)
			return extMissingKey{countMissingNodes(nodes), lk.Dark, int(lk.darkness*100 + 0.5)}
		}, func(k extMissingKey) {
			if k.missing > 0 {
				a.externalMissingBar(sp, k.missing, live)
			}
		})
	}

	snap := ui.NewMemoFunc(func() sidebarSnapshot {
		a.watchModel()
		return a.buildSidebarSnapshot(sp, live, rowEls)
	}, func(x, y sidebarSnapshot) bool {
		return x.equal(y)
	})

	sticky := func() bool {
		a.watchModel()
		s := snap.Get()
		stiff := s.err == nil && (sess.tree.MaxY() > 2 || (sess.stickyNewDoc && (sess.tree.MaxY() > 0.5 || a.listDragging)))
		sess.stickyNewDoc = stiff
		return stiff
	}

	ui.Column().Key("tree-wrap").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		tree := ui.ScrollView().Key("tree").Style(style.Grow(1), style.MinHeight(0)).TrackScroll(sess.tree.Track())
		if live {
			if !a.modalBlocksSidebarKeys() {
				over := ui.NewSignal(false)
				tree.OnFileDragOver(func(in bool) { over.Set(in); a.fileDropTarget(in, fileDropSidebar, "", sp.Name); tree.Repaint() })
				tree.DrawOver(func(p *ui.Painter, r ui.Rect) {
					if !over.Peek() {
						return
					}
					p.StrokeDashed(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}, style.Palette.Accent.Alpha(0.65), 10, 1.5)
				})
				tree.OnFileDrop(func(files []string) { a.importDroppedFiles(sp, "", files); a.modelChanged() })
			}
			a.listDrag(tree)
			a.contextMenu(tree, func(m *editor.PopupMenu) { a.listMenu(m, sp) })
			tree.OnShortcut(ui.Cmd, ui.KeyBackspace, func() {
				if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
					return
				}
				if group := a.activePickedGroup(); len(group) > 0 {
					a.trashGroup(group)
				}
			})
			tree.OnShortcut(ui.Cmd, ui.KeyC, func() {
				if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
					return
				}
				if group := a.activePickedGroup(); len(group) > 0 {
					a.copyEntries(sp, group)
				}
			})
			tree.OnShortcut(ui.Cmd, ui.KeyV, func() {
				if a.renaming != "" || c.FocusTakesText() || a.modalBlocksSidebarKeys() {
					return
				}
				if a.canPasteInto(sp, "") {
					a.pasteInto(sp, "", "")
				}
			})
		}

		tree.Children(func() {
			ui.Show(func() bool { return snap.Get().err != nil }, func() {
				card := ui.Column().Key("tree-offline").Style(style.Margin(4, 2), style.Padding(10, 10), style.Gap(6), style.Radius(10), style.Background(style.Palette.Danger.Alpha(0.1)), style.BorderWidth(1), style.BorderColor(style.Palette.Danger.Alpha(0.28)))
				card.Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Icon(iconAlert).Style(style.FontSize(13), style.TextColor(style.Palette.Danger), style.NoShrink(true))
						ui.Text(i18n.T("无法访问空间文件夹")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.MinWidth(0))
					})
					ui.Text(shortPath(sp.Root)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(sp.Root)
					ui.Row().Style(style.Gap(6), style.Padding(2, 0, 0, 0)).Children(func() {
						a.button("tree-retry", i18n.T("重试"), sbtnSecondary, false).OnClick(func() {
							a.refreshSpaceFolder(sp, true)
						})
						a.button("tree-relocate", i18n.T("重新定位…"), sbtnPrimary, false).OnClick(func() {
							a.relocateSpaceFolder(sp)
						})
					})
				})
			})
			ui.Box().Style(style.Height(3))
			pinClip := ui.Column().Style(style.Height(func() style.Length {
				if !pinMeasured.Get() {
					return style.Auto
				}
				return style.Px(pinHeight.Get())
			}), style.Overflow(style.Clip), style.NoShrink(true))
			pinClip.Children(func() {
				pinned := ui.Column().Key("pinned").Style(style.NoShrink(true)).Style(style.Gap(rowGap), style.Radius(10)).Style(sectionMove).Style(style.Background(func() style.Color {
					s := snap.Get()
					if s.highlight == sectionPinned && s.restingPins > 0 {
						return hoverFill(a.columnTheme(c, sp))
					}
					return style.Transparent
				}))
				if live {
					a.tourMark("pinned", pinned)
				}
				pinned.Children(func() {
					ui.For(func() []sidebarRowItem { return snap.Get().pinned }, sidebarRowItemKey, func(it sidebarRowItem) {
						a.renderSidebarItem(sp, live, snap, rowEls, it)
					})
				})
				size := pinned.Size()
				ui.Watch(size.Get, func(measured, _ ui.Size) {
					if measured.Width == 0 {
						return
					}
					if !pinMeasured.Peek() {
						pinHeight.Jump(measured.Height)
						pinMeasured.Set(true)
					} else {
						pinHeight.Set(measured.Height)
					}
				})
			})
			a.dividerReactive(sp, live, func() bool { return snap.Get().showToday })
			rest := ui.Column().Key("today").Style(style.Gap(rowGap), style.Radius(10)).Style(sectionMove).Style(style.Background(func() style.Color {
				s := snap.Get()
				if s.highlight == sectionToday {
					return hoverFill(a.columnTheme(c, sp))
				}
				return style.Transparent
			}))
			rest.Children(func() {
				ui.For(func() []sidebarRowItem { return snap.Get().today }, sidebarRowItemKey, func(it sidebarRowItem) {
					a.renderSidebarItem(sp, live, snap, rowEls, it)
				})
			})
			ui.Show(func() bool { return snap.Get().err == nil && !sticky() }, func() {
				box := ui.Box().Key("new-doc-inline").Style(style.Padding(6, 0, 0, 0)).Style(ui.Animate(&ui.Transition{Animation: listAnim, Position: true}))
				box.Children(func() {
					type newDocKey struct {
						density  string
						dark     bool
						darkness int
						ext      bool
					}
					ui.DynamicOn(func() newDocKey {
						a.watchModel()
						lk := a.columnLook(sp)
						return newDocKey{a.sidebarDensity(), lk.Dark, int(lk.darkness*100 + 0.5), sp.IsExternal()}
					}, func(newDocKey) {
						a.newDocRow(sp, live, true)
					})
				})
			})
			ui.Box().Style(style.Height(6))
		})
		ui.Show(sticky, func() {
			footer := ui.Box().Key("new-doc-sticky").Style(style.Padding(6, 0, 0, 0), style.NoShrink(true))
			footer.Draw(func(p *ui.Painter, r ui.Rect) {
				if sess.tree.Y() < sess.tree.MaxY()-1 {
					p.Fill(ui.Rect{X: r.X + 4, Y: r.Y, W: max(0, r.W-8), H: 1}, separator(a.columnTheme(c, sp)), 0)
				}
			})
			footer.Children(func() {
				type newDocKey struct {
					density  string
					dark     bool
					darkness int
					ext      bool
				}
				ui.DynamicOn(func() newDocKey {
					a.watchModel()
					lk := a.columnLook(sp)
					return newDocKey{a.sidebarDensity(), lk.Dark, int(lk.darkness*100 + 0.5), sp.IsExternal()}
				}, func(newDocKey) {
					a.newDocRow(sp, live, false)
				})
			})
		})
	})
}

func (a *App) dividerReactive(sp *space.Space, live bool, shown func() bool) {
	c := ui.Current()
	line := ui.Box().Key("divider").Style(style.Height(func() style.Length {
		if shown() {
			return style.Px(18)
		}
		return style.Px(0)
	})).Style(sectionMove)
	if live {
		size := line.Size()
		ui.Effect(func() { a.watchModel(); size.Get(); b := line.LayoutBounds(); a.dividerY = b.Y + b.H/2 })
	}
	line.Draw(func(p *ui.Painter, r ui.Rect) {
		if !shown() || r.H <= 0 {
			return
		}
		inset := float32(18 - rowInset)
		p.Fill(ui.Rect{X: r.X + inset, Y: r.Y + (r.H-1)/2, W: r.W - 2*inset, H: 1}, separator(a.columnTheme(c, sp)), 0)
	})
}

func (a *App) picksFingerprint() string {
	if len(a.picks) == 0 {
		return ""
	}
	keys := make([]string, 0, len(a.picks))
	for k := range a.picks {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return a.picksSpace + "\x00" + strings.Join(keys, "\x00")
}

// sidebarRowMatch pairs rebuilt sidebar rows across frames so MyGo's Match
// glides them smoothly whenever the tree re-renders (e.g. during drag).
type sidebarRowMatch struct {
	space, kind, key string
}

func (a *App) sidebarRowMatchEnabled(live, virtualized bool) bool {
	return live && !virtualized && (a.listDragging || a.dragGrab.active || a.dragSettle.active) && !a.pager.moving() && !a.dockSliding
}

// sectionMove slides the list's sections and line to new places with
// their rows.
var sectionMove = ui.Animate(&ui.Transition{Animation: listAnim, Position: true, Colors: true})

// externalMissingBar appears directly under the External Space header only
// when one or more registered external files no longer exist on disk.
func (a *App) externalMissingBar(sp *space.Space, missing int, live bool) {
	c := ui.Current()
	t := c.Theme()
	bar := ui.Row().Key("external-missing-bar").Style(style.Height(30), style.Margin(4, 0, 2, 0), style.Padding(0, 5, 0, 10), style.Gap(6), style.Radius(8), style.Align(style.Center), style.Background(hoverFill(t)))
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Border(r, separator(t), 1, 8)
	})
	bar.Children(func() {
		ui.Icon(iconAlert).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		label := fmt.Sprintf(i18n.T("%d 个文件已不存在"), missing)
		if missing == 1 {
			label = i18n.T("1 个文件已不存在")
		}
		ui.Text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		btn := ui.Box().Key("external-clean-btn").Style(style.Height(22), style.Padding(0, 8, 0, 8), style.Radius(6), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
		if live {
			btn.Style(style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
				Label(i18n.T("清理不存在的文件")).Tooltip(i18n.T("仅从外部空间移除，不删除磁盘文件"))
		}
		fill := glass(t)
		if live {
			btn.Style(style.Hover(style.Background(glassHover(t))))
		}
		btn.Style(style.Background(fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			if !t.Dark {
				p.Shadow(r, 6, 0, 1, 2, 0, black.Alpha(0.06))
			}
			p.Border(r, separator(t), 1, 6)
		})
		btn.Children(func() {
			ui.Text(i18n.T("清理")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
		})
		btn.OnClick(func() {
			if live {
				a.cleanMissingExternal(sp)
			}
		})
	})
}

// divider is Cra's line between the pinned and the rest: 18 DIPs with a
// hairline 18 in from the sidebar's edges, while there is a rest to part.
func (a *App) divider(sp *space.Space, live, shown bool) {
	c := ui.Current()
	t := c.Theme()
	h := float32(0)
	if shown {
		h = 18
	}
	line := ui.Box().Key("divider").Style(style.Height(h))
	if a.sidebarRowMatchEnabled(live, false) && shown {
		line.Style(ui.Animate(&ui.Transition{Match: sidebarRowMatch{sp.ID, "divider", ""}, Animation: listAnim, Position: true, Colors: true}))
	} else {
		line.Style(sectionMove)
	}
	if live {
		size := line.Size()
		ui.Effect(func() { a.watchModel(); size.Get(); b := line.LayoutBounds(); a.dividerY = b.Y + b.H/2 })
	}
	if shown {
		line.Draw(func(p *ui.Painter, r ui.Rect) {
			inset := float32(18 - rowInset)
			p.Fill(ui.Rect{X: r.X + inset, Y: r.Y + (r.H-1)/2, W: r.W - 2*inset, H: 1}, separator(t), 0)
		})
	}
}

// newDocRow is the dashed creation slot below the document list (pinned at
// the bottom of the scroll region when the list overflows).
func (a *App) newDocRow(sp *space.Space, live, inline bool) {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	label, tip := i18n.T("新建"), i18n.T("新建文档、数据库或白板")
	ext := sp.IsExternal()
	if ext {
		label, tip = i18n.T("打开文件…"), i18n.T("只添加选中的文件，保留原位置")
	}
	pulsing := false
	if live && !a.newDocPulse.IsZero() {
		const pulseDur = 260 * time.Millisecond
		if rem := pulseDur - c.Now().Sub(a.newDocPulse); rem > 0 {
			pulsing = true
			a.wakeModelAfter(rem)
		} else {
			a.newDocPulse = time.Time{}
		}
	}
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	row := ui.Row().Key("new-doc-row").Style(style.Height(rh), style.Padding(0, 10, 0, 10), style.Gap(6), style.Radius(rad), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Transparent))
	if live {
		row.Style(style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(label).Tooltip(tip)
	}
	if a.sidebarRowMatchEnabled(live, false) && inline {
		row.Style(ui.Animate(&ui.Transition{Match: sidebarRowMatch{sp.ID, "new-doc", ""}, Animation: listAnim, Position: true}))
	} else if live && (pulsing || a.listDragging) {
		row.Style(ui.Animate(&ui.Transition{Animation: listAnim, Position: true}))
	}
	over := hoverState(row)
	lit := ui.AnimateTo(func() float32 { a.watchModel(); return b2f(live && (over.Get() || pulsing || !ext && a.newModal.open)) }, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
	ui.Effect(func() { lit.Get(); row.Repaint() })
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		fill, border := dashedSlotColors(t, lit.Peek())
		fr := ui.Rect{X: r.X + 0.5, Y: r.Y + insetY + 0.5, W: max(0, r.W-1), H: max(0, r.H-2*insetY-1)}
		if fill.A > 0 {
			p.Fill(fr, fill, rad)
		}
		p.StrokeDashed(fr, border, rad, 1)
	})
	ink := func() style.Color { return style.Palette.Text.Alpha(.48 + .34*lit.Get()) }
	row.Children(func() {
		ui.Icon(iconPlus).Style(style.FontSize(14), style.TextColor(ink))
		ui.Text(label).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(ink), style.NoWrap(true))
	})
	row.OnClick(func() {
		if live {
			if ext {
				a.chooseExternalFiles()
			} else {
				a.openNewModal("")
			}
		}
	})
}

// pinPlaceholder is the empty pinned section while something is dragged:
// a dashed row saying "拖到此处置顶", lit while the drop would land there.
func (a *App) trackDropRow(row ui.Element, frame rowFrame) {
	index := len(a.rows)
	frame.el = row
	a.rows = append(a.rows, frame)
	size := row.Size()
	ui.Effect(func() {
		a.watchModel()
		size.Get()
		if index < len(a.rows) {
			lb := row.LayoutBounds()
			a.rows[index].r = lb
			a.rows[index].target = lb
		}
	})
}

func (a *App) pinPlaceholder(active bool) {
	a.pinPlaceholderWith(active, nil)
}

func (a *App) pinPlaceholderWith(active bool, rowEls map[string]ui.Element) {
	c := ui.Current()
	t := c.Theme()
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	row := ui.Row().Key("pin-placeholder").Style(style.Height(rh), style.Radius(rad), style.Gap(6), style.Align(style.Center), style.Justify(style.Center)).
		Style(style.Of(ui.Animate(&ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond, ExitEase: ui.EaseOut}), style.Enter(style.Scale(0.98), style.Opacity(0)), style.Exit(style.Opacity(0))))
	if rowEls != nil {
		a.registerSidebarRowEl(rowEls, "pin-placeholder", row, true)
	} else {
		a.trackDropRow(row, rowFrame{placeholder: true, parent: pinRoot})
	}
	border := style.Palette.TextMuted.Alpha(0.3)
	if active {
		border = style.Palette.TextMuted.Alpha(0.6)
		row.Style(style.Background(hoverFill(t)))
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		p.StrokeDashed(ui.Rect{X: r.X + 0.5, Y: r.Y + insetY + 0.5, W: r.W - 1, H: max(0, r.H-2*insetY-1)}, border, rad, 1)
	})
	row.Children(func() {
		ui.Icon(iconPin).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		ui.Text(i18n.T("拖到此处置顶")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
	})
}

// dragSlot is the dashed placeholder holding the target insertion spot in
// the list while a row is lifted onto the floating drag card.
func (a *App) dragSlot(depth int, parent string, index int, self bool) {
	a.dragSlotWith(depth, parent, index, self, nil)
}

func (a *App) dragSlotWith(depth int, parent string, index int, self bool, rowEls map[string]ui.Element) {
	c := ui.Current()
	t := c.Theme()
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	row := ui.Box().Key("drag-slot").Style(style.Height(rh), style.Background(style.Transparent))
	row.Style(ui.Animate(&ui.Transition{Match: "sidebar-drag-slot", Animation: listAnim, Position: true, Pose: true}))
	if !a.slot.fromList {
		row.Style(style.Enter(style.Scale(.97)))
	}
	if rowEls != nil {
		a.registerSidebarRowEl(rowEls, "drag-slot", row, true)
	} else {
		a.trackDropRow(row, rowFrame{
			slot:     true,
			slotSelf: self,
			parent:   parent,
			index:    index,
			depth:    depth,
			r:        row.LayoutBounds(),
			target:   row.LayoutBounds(),
		})
	}
	inset := float32(depth * rowIndent)
	fill, border := dashedSlotColors(t, 1)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		fr := ui.Rect{X: r.X + inset + 0.5, Y: r.Y + insetY + 0.5, W: max(0, r.W-inset-1), H: max(0, r.H-2*insetY-1)}
		if fill.A > 0 {
			p.Fill(fr, fill, rad)
		}
		p.StrokeDashed(fr, border, rad, 1)
	})
}

// monogram is a document's mark on its tile: the first letter or emoji of
// its title.
func monogram(title string) string {
	for _, r := range title {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		return string(unicode.ToUpper(r))
	}
	if r, _ := utf8.DecodeRuneInString(title); r != utf8.RuneError {
		return string(r)
	}
	return "·"
}

// spaceHeader is the space's header as Cra measures Arc's: 36 DIPs with
// 12 DIP corners, the icon in a 26 DIP box 5 in, the name 36 in at 13
// semibold in the secondary ink. Under the pointer it fills, a chevron
// takes the icon's place (down, or right while the pinned section is
// folded, turning a quarter over 0.12 s) and ••• opens the space's menu. A
// click on the icon folds the pins; renaming is an explicit menu action.
// Files dropped on the header move to the root.
func (a *App) spaceHeader(sp *space.Space, live bool) {
	c := ui.Current()
	h := ui.Row().Key("space-header").Style(style.Height(36), style.PaddingEnd(5), style.Radius(12), style.Align(style.Center)).
		Label(i18n.T("空间标题"))
	if live {
		a.tourMark("theme", h)
	}
	lit := hoverState(h)
	if live {
		over := a.dropZone(h, "")
		h.Style(style.Background(func() style.Color {
			a.watchModel()
			t := a.columnTheme(c, sp)
			if over.Get() {
				return t.Accent.Alpha(.16)
			}
			if lit.Get() {
				if t.Dark {
					return white.Alpha(.1)
				}
				return hoverFill(t)
			}
			return style.Transparent
		}))
	}
	ink := func() style.Color {
		a.watchModel()
		t := a.columnTheme(c, sp)
		if t.Dark {
			return white.Alpha(0.45)
		}
		return t.TextMuted
	}
	collapsed := sp.PinsCollapsed
	h.Children(func() {
		icon := ui.Box().Key("header-icon").Style(style.Width(26), style.Height(26)).Style(style.Margin(0, 0, 0, 5), style.Align(style.Center), style.Justify(style.Center))
		if live {
			icon.Focusable().Style(style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(i18n.T("折叠或展开置顶")).Expanded(!collapsed).Tooltip(i18n.T("折叠或展开置顶"))
		}
		icon.Children(func() {
			hasIcon := sp.Icon != "" || sp.Symbol != ""
			ui.DynamicOn(func() bool { return (live && lit.Get()) || collapsed && !hasIcon }, func(chevron bool) {
				if chevron {
					turn := float32(0)
					if collapsed {
						turn = -90
					}
					ui.Icon(iconChevronDown).Key("chevron").Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted)).
						Style(style.Pose(style.Transform{Rotate: turn}), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseInOut}, Pose: true}))
				} else {
					spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 14.5, style.Palette.Accent)
				}
			})
		})
		icon.OnClick(func() {
			if live {
				sp.PinsCollapsed = !sp.PinsCollapsed
				a.saveState()
			}
		})
		f := &a.spaceForm
		if live && f.open && f.id == sp.ID && f.edit == "name" {
			a.spaceNameField(f)
		} else {
			name := ui.Box().Key("space-title").Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Justify(style.Center), style.Margin(0, 0, 0, 5))
			if live {
				name.Label(sp.Name)
			}
			name.Children(func() {
				ui.Text(sp.Name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.SingleLine(true), style.MinWidth(0))
			})
		}
		var more ui.Element
		if live {
			more = a.iconMenuButton("space-more", iconEllipsis, i18n.T("空间菜单"), i18n.T("空间菜单"), false, func(m *editor.PopupMenu) { a.listMenu(m, sp) })
		} else {
			more = iconButton("space-more", iconEllipsis, i18n.T("空间菜单"), i18n.T("空间菜单"), false)
		}
		more.Style(style.Width(24), style.Height(24)).Style(style.NoShrink(true))
		more.Style(style.Opacity(func() float32 { return b2f(live && (lit.Get() || more.FocusVisible())) }))
	})
	if !live {
		return
	}
	a.contextMenu(h, func(m *editor.PopupMenu) { a.listMenu(m, sp) })
	if f := &a.spaceForm; f.open && f.id == sp.ID && f.edit == "theme" {
		a.themeCard(f, h)
	}
}

// dropZone makes e take files and folders dragged onto it, moving them into
// the folder dir, and reports whether one is over it.
func (a *App) dropZone(e ui.Element, dir string) *ui.Signal[bool] {
	a.trackDragCard(e)
	e.OnDrop[dragged](func(d dragged, _ ui.Point) {
		if a.foreign(d) {
			a.moveGroupAcross(d.space, a.dragGroup(d.space, d.rel), a.state.ActiveSpace().ID, dir)
		} else {
			a.moveIntoGroup(d.rel, dir)
		}
		a.modelChanged()
	})
	valid := func(d dragged) bool {
		if a.foreign(d) {
			return true
		}
		group := a.dragGroup(d.space, d.rel)
		for _, m := range group {
			if under(dir, m) {
				return false
			}
		}
		for _, m := range group {
			if m != dir && parentDir(m) != dir {
				return true
			}
		}
		return false
	}
	over := ui.NewSignal(false)
	e.OnDragOver[dragged](func(d dragged, in bool) { over.Set(in && valid(d)) })
	return over
}

// nodes builds the rows of folders and documents of the folder parent, the
// open folders' children under them. What is pinned or a favorite shows
// there alone: it has no row here.
func (a *App) nodes(sp *space.Space, nodes []*vault.Node, depth int, parent string, live bool, virt *sidebarVirtual) {
	rh := a.sidebarRowHeight()
	slotHere := live && a.slot.active && a.slot.parent == parent
	for i, n := range nodes {
		if a.hidden(sp, n) {
			continue
		}
		if slotHere && !a.slot.emitted && a.slot.index <= i {
			virt.step(rh, true)
			a.dragSlot(depth, parent, a.slot.index, a.slot.self)
			a.slot.emitted = true
		}
		if a.isDraggedSidebarSource(sp, n.Path, live) {
			virt.noteZeroHeightEmit()
			a.nodeRow(sp, n, depth, parent, i, live, virt != nil)
		} else if virt.step(rh, a.mustKeepSidebarRow(sp, n, live)) {
			a.nodeRow(sp, n, depth, parent, i, live, virt != nil)
		}
		if n.Dir {
			a.folderContent(sp, n, depth+1, live, virt)
		} else if vault.IsDatabase(n.Path) {
			a.databaseViewTree(sp, n, depth+1, live)
			if mdir := a.managedFolderFor(sp, n); mdir != nil && !sp.IsPinned(mdir.Path) {
				a.databaseManagedFolderContent(sp, mdir, depth+1, live, virt)
			}
		}
	}
	if slotHere && !a.slot.emitted {
		virt.step(rh, true)
		a.dragSlot(depth, parent, a.slot.index, a.slot.self)
		a.slot.emitted = true
	}
}

// holdsOpen reports whether the open document is rel of the space sp or
// inside it (including a database's folded managed folder).
func (a *App) holdsOpen(sp *space.Space, rel string) bool {
	if a.doc == nil || a.doc.space != sp {
		return false
	}
	if under(a.doc.rel, rel) {
		return true
	}
	if vault.IsDatabase(rel) {
		mdir := strings.TrimSuffix(rel, vault.ExtDatabase)
		return mdir != "" && !sp.IsPinned(mdir) && under(a.doc.rel, mdir)
	}
	return false
}

// databaseManagedFolderContent renders a database's folded backing folder:
// when collapsed it peeks only the active open record (Arc FolderPeek); when
// expanded it shows a collapsible header row so the user can fold the raw data
// files away in one click without collapsing the database's views.
func (a *App) databaseManagedFolderContent(sp *space.Space, mdir *vault.Node, depth int, live bool, virt *sidebarVirtual) {
	c := ui.Current()
	if mdir == nil || sp.IsPinned(mdir.Path) {
		return
	}
	if !sp.IsExpanded(mdir.Path) {
		a.folderContent(sp, mdir, depth, live, virt)
		return
	}
	virt.step(30, true)
	t := c.Theme()
	indent := float32(depth * rowIndent)
	count := docCount(mdir)
	hdr := ui.Row().Key("db-files-hdr:"+sp.ID+"/"+mdir.Path).Style(style.Height(28), style.Margin(2, 0, 0, indent), style.Padding(0, 8, 0, 10), style.Radius(8), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().
		Role(ui.RoleButton).Label(i18n.T("收起数据文件")).Tooltip(i18n.T("收起数据文件"))
	hdrTr := &ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true}
	if a.sidebarRowMatchEnabled(live, virt != nil) {
		hdrTr.Match = sidebarRowMatch{sp.ID, "db-files-hdr", mdir.Path}
	} else if !live || virt != nil {
		hdr.Style(style.Exit(style.Opacity(0)))
	}
	hdr.Style(style.Of(ui.Animate(hdrTr), style.Enter(style.Y(-6), style.Opacity(0))))
	if live {
		hdr.Style(style.Hover(style.Background(hoverFill(t))))
	}
	hdr.Children(func() {
		ui.Icon(iconChevronDown).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Text(i18n.T("数据文件")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if count > 0 {
			ui.Text(fmt.Sprint(count)).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		}
	})
	hdr.OnClick(func() {
		if live {
			sp.SetExpanded(mdir.Path, false)
			a.saveState()
		}
	})
	a.folderBody(sp, mdir, depth+1, live, virt)
}

// folderContent is what a folder shows under its row: open, its rows; closed,
// the open document when it holds it, one level in, as Arc keeps the open
// tab of a closed folder in sight.
func (a *App) folderContent(sp *space.Space, n *vault.Node, depth int, live bool, virt *sidebarVirtual) {
	if sp.IsExpanded(n.Path) {
		a.folderBody(sp, n, depth, live, virt)
		return
	}
	if !a.holdsOpen(sp, n.Path) || a.doc.rel == n.Path {
		return
	}
	doc := vault.Find(n.Children, a.doc.rel)
	if doc == nil || a.hidden(sp, doc) {
		return
	}
	parent := parentDir(doc.Path)
	index := 0
	if pn := vault.Find(n.Children, parent); pn != nil || parent == n.Path {
		kids := n.Children
		if pn != nil {
			kids = pn.Children
		}
		for i, k := range kids {
			if k.Path == doc.Path {
				index = i
			}
		}
	}
	if a.isDraggedSidebarSource(sp, doc.Path, live) {
		virt.noteZeroHeightEmit()
		a.nodeRow(sp, doc, depth, parent, index, live, virt != nil)
	} else if virt.step(a.sidebarRowHeight(), a.mustKeepSidebarRow(sp, doc, live)) {
		a.nodeRow(sp, doc, depth, parent, index, live, virt != nil)
	}
}

// columnLook is the look a space's page is drawn in.
func (a *App) columnLook(sp *space.Space) spaceLook {
	if sp == a.state.ActiveSpace() && !a.pager.moving() {
		return a.look
	}
	return lookOf(space.ThemeOf(sp), a.docTheme.Dark)
}

// folderBody is an open folder's rows, or a line saying it is empty.
func (a *App) folderBody(sp *space.Space, n *vault.Node, depth int, live bool, virt *sidebarVirtual) {
	if !a.showsAny(sp, n.Children) {
		if live && a.slot.active && a.slot.parent == n.Path && !a.slot.emitted {
			virt.step(a.sidebarRowHeight(), true)
			a.dragSlot(depth, n.Path, a.slot.index, a.slot.self)
			a.slot.emitted = true
			return
		}
		if virt.step(28, false) {
			txt := ui.Text(i18n.T("空文件夹")).Key("empty:"+n.Path).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.PaddingStart(float32(10+depth*rowIndent+27)), style.Height(28))
			if virt == nil {
				emptyTr := &ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true}
				if a.sidebarRowMatchEnabled(live, false) {
					emptyTr.Match = sidebarRowMatch{sp.ID, "empty", n.Path}
				} else if !live {
					txt.Style(style.Exit(style.Opacity(0)))
				}
				txt.Style(style.Of(ui.Animate(emptyTr), style.Enter(style.Y(-6), style.Opacity(0))))
			}
		}
		return
	}
	a.nodes(sp, n.Children, depth, n.Path, live, virt)
}

// docCount is how many documents a folder holds, at any depth, as a closed
// folder tells on hover.
func docCount(n *vault.Node) int {
	k := 0
	for _, ch := range n.Children {
		if ch.Dir {
			k += docCount(ch)
		} else {
			k++
		}
	}
	return k
}

// nodeRow is a folder's or a document's row: a click opens it, its context
// menu offers renaming, and dragging lifts it onto a floating card while a
// dashed slot holds where it will land in the list, into a folder, across
// the divider to pin or unpin, or onto the favorites.
func (a *App) nodeRow(sp *space.Space, n *vault.Node, depth int, parent string, index int, live bool, virtualized bool) {
	a.nodeRowWith(sp, n, depth, parent, index, live, virtualized, nil)
}

func (a *App) nodeRowWith(sp *space.Space, n *vault.Node, depth int, parent string, index int, live bool, virtualized bool, rowEls map[string]ui.Element) {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.columnLook(sp))
	rh, rad, insetY := a.sidebarRowHeight(), a.sidebarRowRadius(), a.sidebarRowInsetY()
	fontSize, iconSize := a.sidebarRowFontSize(), a.sidebarRowIconSize()
	isChosen := func() bool {
		a.watchModel()
		return !a.updates.whatsNewOpen && !n.Dir && a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path
	}
	isHighlighted := func() bool {
		a.watchModel()
		return a.rowHighlighted(sp, n.Path, isChosen())
	}
	chosen := isChosen()
	highlighted := isHighlighted()
	isOpen := func() bool { a.watchModel(); return n.Dir && sp.IsExpanded(n.Path) }
	open := n.Dir && sp.IsExpanded(n.Path)
	renaming := live && a.renameSpace == sp.ID && a.renaming == n.Path
	pinned := !n.Dir && inPins(sp, n.Path)
	isOpened := func() bool { a.watchModel(); return pinned && a.isOpen(sp, n.Path) }
	opened := pinned && a.isOpen(sp, n.Path)
	missing := !n.Dir && sp.IsExternal() && n.Missing
	isDim := func() bool { return pinned && !isOpened() || missing }
	dim := pinned && !opened || missing
	inset := float32(depth * rowIndent)

	row := ui.Row().Key("node:" + n.Path)
	// The row dragged to another space keeps dragging from its page,
	// which no longer acts.
	carried := a.carried != nil && *a.carried == dragged{sp.ID, n.Path}
	if live && !renaming || carried {
		row.Drag(dragged{sp.ID, n.Path})
		row.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
				a.dragOffset = ui.Point{X: ev.X - inset, Y: ev.Y}
			}
		})
	}
	dragging := ui.NewSignal(false)
	row.OnDragging(func(in bool) {
		dragging.Set(in)
		if in {
			if a.picksSpace == sp.ID && len(a.picks) > 0 && !a.picks[n.Path] {
				a.clearPicks("")
			}
			d := dragged{sp.ID, n.Path}
			a.carrying, a.carried = &d, &d
			r := row.Bounds()
			cardW := r.W - inset
			if cardW <= 0 {
				cardW = a.sidebarPaneWidth() - 2*rowInset - inset
			}
			cardW = max(48, cardW)
			gx := min(max(a.dragOffset.X, 8), max(8, cardW-8))
			gy := min(max(a.dragOffset.Y, 4), max(4, rh-4))
			a.dragSettle = dragSettle{}
			a.dragGrab = dragGrab{
				dragRow: dragRow{space: sp.ID, rel: n.Path, title: n.Title(), count: len(a.dragGroup(sp.ID, n.Path)),
					dir: n.Dir, openFolder: n.Dir && sp.IsExpanded(n.Path), holdsOpen: a.holdsOpen(sp, n.Path), dim: dim, highlighted: a.rowHighlighted(sp, n.Path, chosen)},
				active: true, grabX: gx, grabY: gy,
				cardW: cardW, x: r.X + inset, y: r.Y, started: c.Now(),
			}
		} else {
			a.carrying, a.carried = nil, nil
			a.listDragging = false
			a.listOver = nil
		}
		a.modelChanged()
	})
	// Hide MyGo's pointer copy immediately, independently of row transitions.
	row.Style(ui.LiveOpacity(func() float32 { return b2f(!dragging.Get()) }))
	gap := float32(9)
	if n.Dir {
		gap = 10
	}
	externalTip := ""
	if sp.IsExternal() {
		externalTip = sp.ExternalFiles[n.Path]
		if n.Missing {
			externalTip = i18n.T("文件已不存在") + " · " + externalTip
		}
	}
	if externalTip != "" {
		// Keep the path description on the focusable row for assistive tech,
		// while hosting the tooltip on a non-focusable inner row so focus on
		// the row does not keep the path tooltip open after the pointer leaves.
		row.Style(style.Height(rh)).Style(style.Cursor(style.CursorPointer)).Focusable().FocusRing(false).Label(n.Title()).Description(externalTip)
	} else {
		row.Style(style.Height(rh)).Style(style.PaddingStart(float32(10 + depth*rowIndent))).Style(style.PaddingEnd(8)).
			Style(style.Gap(gap)).Style(style.Align(style.Center)).Style(style.Cursor(style.CursorPointer)).Focusable().FocusRing(false).Label(n.Title())
	}
	if n.Dir {
		if rowEls != nil {
			row.Role(ui.RoleTreeItem).Expanded(isOpen).AccessSelected(isHighlighted)
		} else {
			row.Role(ui.RoleTreeItem).Expanded(open).AccessSelected(highlighted)
		}
	} else {
		if rowEls != nil {
			row.Role(ui.RoleTreeItem).AccessSelected(isHighlighted)
		} else {
			row.Role(ui.RoleTreeItem).AccessSelected(highlighted)
		}
	}

	settling := live && !renaming && a.dragSettle.active && a.dragSettle.space == sp.ID && a.dragSettle.rel == n.Path
	if carried {
		row.Style(style.Position(style.Absolute), style.Width(0), style.Height(0), style.Opacity(0)).IgnoreInput(true)
		return
	}
	matchOK := a.sidebarRowMatchEnabled(live, virtualized)
	if settling {
		a.dragSettle.target, a.dragSettle.inset = row, inset
		a.dragSettle.openFolder, a.dragSettle.holdsOpen = open, a.holdsOpen(sp, n.Path)
		a.dragSettle.dim, a.dragSettle.highlighted = dim, highlighted
	} else if virtualized {
		if a.listDragging {
			row.Style(ui.Animate(&ui.Transition{Animation: listAnim, Position: true}))
		} else if chosen && !a.newDocPulse.IsZero() {
			row.Style(style.Of(ui.Animate(&ui.Transition{Animation: listAnim, Position: true, Opacity: true, Pose: true}), style.Enter(style.Y(-6), style.Scale(0.97), style.Opacity(0))))
		}
	} else if rowEls != nil {
		tr := &ui.Transition{
			Animation:    listAnim,
			Position:     true,
			Pose:         true,
			Opacity:      true,
			ExitDuration: 140 * time.Millisecond,
			ExitEase:     ui.EaseOut,
		}
		row.Style(ui.Animate(tr))
		if depth > 0 {
			row.Style(style.Enter(style.Y(-6), style.Opacity(0)), style.Exit(style.Y(-6), style.Opacity(0)))
		} else if chosen && !a.newDocPulse.IsZero() {
			row.Style(style.Enter(style.Y(-6), style.Scale(.97), style.Opacity(0)), style.Exit(style.Opacity(0)))
		} else {
			row.Style(style.Exit(style.Opacity(0)))
		}
	} else {
		tr := &ui.Transition{Animation: listAnim, Position: true, Pose: true, Opacity: true}
		if matchOK {
			tr.Match = sidebarRowMatch{sp.ID, "node", n.Path}
		}
		row.Style(ui.Animate(tr), style.Enter(style.Opacity(0)))
		if !live {
			row.Style(style.Exit(style.Opacity(0)))
		}
		if depth > 0 {
			row.Style(style.Enter(style.Y(-6), style.Opacity(0)))
		} else if chosen && !a.newDocPulse.IsZero() {
			row.Style(style.Enter(style.Y(-6), style.Scale(.97), style.Opacity(0)))
		}
	}

	if live {
		if rowEls != nil {
			a.registerSidebarRowEl(rowEls, "node:"+n.Path, row, false)
		} else {
			// Use the row's resting box for drops. Sampling a position transition
			// can leave the hit target halfway between rows until the next resize.
			rb := row.LayoutBounds()
			rowIndex := len(a.rows)
			size := row.Size()
			ui.Effect(func() {
				a.watchModel()
				size.Get()
				if rowIndex < len(a.rows) && a.rows[rowIndex].rel == n.Path {
					a.rows[rowIndex].r = row.LayoutBounds()
				}
			})
			a.rows = append(a.rows, rowFrame{rel: n.Path, parent: parent, index: index, depth: depth, dir: n.Dir, open: open, r: rb, el: row})
		}
	}

	if live && n.Dir && !sp.IsExternal() && !a.modalBlocksSidebarKeys() {
		row.OnFileDragOver(func(in bool) { a.fileDropTarget(in, fileDropFolder, n.Path, n.Name); a.modelChanged() })
		row.OnFileDrop(func(files []string) { a.importDroppedFiles(sp, n.Path, files); a.modelChanged() })
	}
	isInto := func() bool {
		a.watchModel()
		if !live {
			return false
		}
		d := a.listDrop
		fileOver := n.Dir && !sp.IsExternal() && !a.modalBlocksSidebarKeys() &&
			a.fileDrop.over && a.fileDrop.targetKind == fileDropFolder && a.fileDrop.targetDir == n.Path
		return d != nil && d.kind == dropInto && d.parent == n.Path || fileOver
	}
	over := hoverState(row)
	hovered := func() bool {
		return live && !settling && over.Get() && a.listDrop == nil && !a.listDragging && !a.fileDrop.over
	}
	minus := func() bool { return isOpened() && hovered() && !renaming }
	a.rowBounce(row, place{sp.ID, n.Path})
	wasHovered := false
	ui.Effect(func() {
		if hovered() && !renaming {
			wasHovered = true
			a.preview.pointer = place{sp.ID, n.Path}
			// Resting here previews a closed folder's documents, or the
			// document.
			switch {
			case n.Dir && !isOpen():
				a.hoverRow(previewFolder, sp, n.Path, row.Bounds())
			case !n.Dir && !n.Missing && a.overClosed != (place{sp.ID, n.Path}):
				// Not while the pointer is on the row's minus, about to click it.
				a.hoverRow(previewDoc, sp, n.Path, row.Bounds())
			}
		} else if wasHovered {
			wasHovered = false
			a.leavePreviewRow(place{sp.ID, n.Path})
		}
	})
	if rowEls != nil {
		row.Style(ui.LiveOpacity(func() float32 {
			a.watchModel()
			if dragging.Get() {
				return 0
			}
			if a.inDraggedGroup(sp.ID, n.Path) {
				return 0.45
			}
			return 1
		}))
	} else if a.inDraggedGroup(sp.ID, n.Path) {
		row.Style(ui.LiveOpacity(0.45))
	}
	// The fill starts after the indent, so the gutter by a folder's rows
	// stays empty, as Arc's does; the row's own background and selected
	// text override, which a chosen tree item would take, are cleared so
	// child controls such as the inline rename input inherit readable ink.
	row.Style(style.Background(style.Transparent)).Style(style.TextColor(style.Palette.Text))
	pulse := float32(0)
	if live && !settling {
		pulse = a.applyImportPulse(row, place{sp.ID, n.Path})
	}
	if rowEls != nil {
		ui.Effect(func() {
			a.columnTheme(c, sp)
			isHighlighted()
			isInto()
			hovered()
			row.Repaint()
		})
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if rowEls != nil {
			a.syncSidebarRowBounds("node:"+n.Path, row, false)
		}
		dt := t
		if rowEls != nil {
			dt = a.columnTheme(c, sp)
		}
		if settling {
			slotFade := 1 - a.dragSettle.progress(p.Now())
			sfill, sborder := dashedSlotColors(dt, 1)
			if slotFade > 0 {
				p.RepaintNext()
			}
			sfr := ui.Rect{X: r.X + inset + 0.5, Y: r.Y + insetY + 0.5, W: max(0, r.W-inset-1), H: max(0, r.H-2*insetY-1)}
			if sfill.A > 0 {
				p.Fill(sfr, scaleAlpha(sfill, slotFade), rad)
			}
			p.StrokeDashed(sfr, scaleAlpha(sborder, slotFade), rad, 1)
			return
		}
		fr := ui.Rect{X: r.X + inset, Y: r.Y + insetY, W: r.W - inset, H: max(0, r.H-2*insetY)}
		hl := !settling && a.rowHighlighted(sp, n.Path, !a.updates.whatsNewOpen && !n.Dir && a.doc != nil && a.doc.space == sp && a.doc.rel == n.Path)
		var fill style.Color
		lifted := false
		if hl {
			fill, lifted = glass(dt), !dt.Dark
		}
		if !hl && hovered() {
			fill = hoverFill(dt)
		}
		if lifted {
			p.Shadow(fr, rad, 0, 1, 3, 0, black.Alpha(0.06))
		}
		if fill.A > 0 {
			p.Fill(fr, fill, rad)
		}
		if pulse > 0 {
			p.Fill(fr, style.Palette.Accent.Alpha(0.18*pulse), rad)
		}
		if live && (a.listDrop != nil && a.listDrop.kind == dropInto && a.listDrop.parent == n.Path ||
			(n.Dir && !sp.IsExternal() && !a.modalBlocksSidebarKeys() && a.fileDrop.over && a.fileDrop.targetKind == fileDropFolder && a.fileDrop.targetDir == n.Path)) {
			p.Border(fr, style.Palette.Text.Alpha(0.3), 1.5, rad)
		}
		if row.FocusVisible() && a.sidebarClickFocusEl != row {
			p.FocusRing(fr, rad)
		}
	})
	closed := false
	if !settling {
		buildContent := func() {
			if n.Dir {
				folderGlyph(a.columnLook(sp), open, a.holdsOpen(sp, n.Path), func() bool { a.watchModel(); return sp.IsExpanded(n.Path) })
			} else if icon := fileIcon(n.Path, n.Title(), iconSize); rowEls != nil {
				icon.Style(ui.LiveOpacity(func() float32 {
					if isDim() {
						return closedIconAlpha
					}
					return 1
				}))
			} else if dim {
				icon.Style(ui.LiveOpacity(closedIconAlpha))
			}
			if renaming {
				a.renameField()
				return
			}
			inkFn := func() style.Color {
				if isDim() {
					return closedInk(a.columnTheme(c, sp))
				}
				return style.Palette.Text
			}
			name := ui.Text(docName(n.Title())).Style(style.FontSize(fontSize), style.TextColor(inkFn), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			if n.Dir {
				name.Style(style.FontWeight(style.Weight(500)))
			}
			ui.Show(func() bool { return n.Dir && !isOpen() && hovered() }, func() {
				// A closed folder tells how many documents it holds.
				ui.Text(fmt.Sprint(docCount(n))).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
			})
			if !n.Dir && vault.IsDatabase(n.Path) {
				dbState := func() (viewsOpen, dbOpen bool, mdir *vault.Node) {
					a.watchModel()
					viewsOpen = sp.IsExpanded(n.Path)
					mdir = a.managedFolderFor(sp, n)
					if mdir != nil && sp.IsPinned(mdir.Path) {
						mdir = nil
					}
					mdirOpen := mdir != nil && sp.IsExpanded(mdir.Path)
					return viewsOpen, viewsOpen || mdirOpen, mdir
				}
				ui.Show(func() bool {
					_, dbOpen, _ := dbState()
					return hovered() || dbOpen || chosen || a.holdsOpen(sp, n.Path)
				}, func() {
					tipFn := func() string {
						viewsOpen, dbOpen, _ := dbState()
						if !dbOpen {
							return i18n.T("展开视图")
						}
						if viewsOpen {
							return i18n.T("收起视图")
						}
						return i18n.T("收起数据文件")
					}
					glyphFn := func() *ui.SVG {
						_, dbOpen, _ := dbState()
						if dbOpen {
							return iconChevronDown
						}
						return iconChevronRight
					}
					fb := ui.Box().Key("db-views-fold").Style(style.Width(20), style.Height(20)).Style(style.Radius(5), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
						Focusable().Role(ui.RoleButton).Label(tipFn).Tooltip(tipFn)
					fb.Style(style.Hover(style.Background(hoverFill(t))))
					fb.Children(func() { ui.Icon(glyphFn).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)) })
					fb.OnClick(func() {
						_, dbOpen, mdir := dbState()
						if dbOpen {
							sp.SetExpanded(n.Path, false)
							if mdir != nil {
								sp.SetExpanded(mdir.Path, false)
							}
						} else {
							sp.SetExpanded(n.Path, true)
						}
						a.saveState()
						closed = true
					})
				})
			}
			type tailKind uint8
			const (
				tailNone tailKind = iota
				tailMinus
				tailDirty
				tailMissing
				tailTemp
			)
			tailFn := func() tailKind {
				if minus() {
					return tailMinus
				}
				if isChosen() && a.doc != nil && a.doc.hasUnsavedChanges() {
					return tailDirty
				}
				if missing {
					return tailMissing
				}
				if sp.IsTemporaryExternal(n.Path) {
					return tailTemp
				}
				return tailNone
			}
			ui.DynamicOn(tailFn, func(tk tailKind) {
				switch tk {
				case tailMinus:
					// The button takes the dot's place while hovered, as Arc's.
					closeSize := min(float32(24), rh-6)
					b := ui.Box().Key("close-open").Style(style.Width(closeSize), style.Height(closeSize)).Style(style.Radius(6), style.NoShrink(true), style.Cursor(style.CursorPointer)).
						Focusable().Role(ui.RoleButton).Label(i18n.T("关闭并保持置顶")).Tooltip(i18n.T("关闭并保持置顶"))
					b.Style(style.Hover(style.Background(hoverFill(t))))
					b.OnHover(func(in bool) {
						if in {
							a.overClose = place{sp.ID, n.Path}
						} else if a.overClose == (place{sp.ID, n.Path}) {
							a.overClose = place{}
						}
					})
					ink := closeMarkInk(t)
					b.Draw(func(p *ui.Painter, r ui.Rect) { minusMark(p, r, ink) })
					b.OnClick(func() {
						a.closeOpen(sp, n.Path)
						delete(a.picks, n.Path)
						if len(a.picks) == 0 {
							a.picksSpace = ""
						}
						closed = true
					})
				case tailDirty:
					ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.Background(style.Palette.Accent)).Tooltip(i18n.T("已修改"))
				case tailMissing:
					ui.Icon(iconAlert).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.NoShrink(true))
				case tailTemp:
					ui.Text(i18n.T("临时")).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted.Alpha(0.75)), style.NoWrap(true), style.NoShrink(true))
				}
			})
			ui.Show(isInto, intoBadge)
		}
		row.Children(func() {
			if externalTip != "" {
				body := ui.Row().Key("body").Style(style.Grow(1), style.MinWidth(0), style.Height(rh)).
					Style(style.PaddingStart(float32(10+depth*rowIndent)), style.PaddingEnd(8), style.Gap(gap), style.Align(style.Center))
				if !renaming {
					body.Tooltip(externalTip)
				}
				body.Children(buildContent)
				return
			}
			buildContent()
		})
	}
	if !live {
		return
	}
	a.contextMenu(row, func(m *editor.PopupMenu) {
		a.holdSidebarMenu()
		if raw := a.rawGroupFor(sp.ID, n.Path); len(raw) > 1 {
			a.pickedMenu(m, sp, raw)
			return
		}
		a.nodeMenu(m, sp, n)
	})
	if !renaming && a.renaming == "" && !c.FocusTakesText() && !a.modalBlocksSidebarKeys() {
		row.OnShortcut(ui.Cmd, ui.KeyC, func() {
			a.copyEntries(sp, a.dragGroup(sp.ID, n.Path))
		})
		row.OnShortcut(ui.Cmd, ui.KeyV, func() {
			if n.Dir {
				if a.canPasteInto(sp, n.Path) {
					a.pasteInto(sp, n.Path, "")
				} else if a.canPasteInto(sp, parentDir(n.Path)) {
					a.pasteInto(sp, parentDir(n.Path), n.Path)
				}
			} else if a.canPasteInto(sp, parentDir(n.Path)) {
				a.pasteInto(sp, parentDir(n.Path), n.Path)
			}
		})
	}
	if live && !renaming && a.sidebarRefocus == (place{sp.ID, n.Path}) {
		click := a.sidebarRefocusClick
		a.sidebarRefocus = place{}
		a.sidebarRefocusClick = false
		if click {
			a.sidebarClickFocusEl = row
		} else {
			a.sidebarClickFocusEl = ui.Element{}
		}
		row.Focus(ui.FocusOptions{PreventScroll: true})
	}
	if live {
		row.OnFocus(func(in bool) {
			if !in && a.sidebarClickFocusEl == row {
				a.sidebarClickFocusEl = ui.Element{}
			}
		})
	}
	if !renaming && !closed {
		row.OnClick(func() {
			a.dismissPreview()
			a.sidebarRefocus = place{sp.ID, n.Path}
			a.sidebarRefocusClick = true
			a.sidebarClickFocusEl = row
			a.preview.suppress = a.sidebarRefocus
			mods := c.Modifiers()
			if mods&(ui.Cmd|ui.Shift) != 0 {
				a.pickRow(sp, n.Path, mods&ui.Shift != 0)
			} else {
				a.clearPicks(n.Path)
				if n.Dir {
					a.toggleFolder(n.Path)
				} else {
					a.open(n.Path)
				}
			}
		})
	}
}

// renameField edits the name of the row being renamed: Enter or leaving
// it keeps the name, Escape gives up.
func (a *App) renameField() {
	h := min(float32(26), a.sidebarRowHeight()-4)
	in := uimenu.RenameInput(&a.newName, a.commitRename, func() { a.finishRename(false) }, func() {
		a.renaming = ""
		a.openAfterRename = ""
		a.flushPendingDupUndo("", "")
	})
	in.AutoFocus().Key("rename-field").Label(i18n.T("名称")).Style(style.Grow(1), style.MinWidth(0), style.Height(h), style.Padding(2, 6), style.TextColor(style.Palette.Text))
}

// nodeMenu is the context menu of a folder's or document's row, as Cra's
// tab and folder menus.
func (a *App) nodeMenu(m *editor.PopupMenu, sp *space.Space, n *vault.Node) {
	pin, pinIcon := i18n.T("置顶"), iconPin
	if sp.IsPinned(n.Path) {
		pin, pinIcon = i18n.T("取消置顶"), iconPinOff
	}
	if n.Dir {
		menuItem(m, iconPencil, i18n.T("重命名…")).OnClick(func() {
			a.renameIn(sp, n.Path)
		})
		menuItem(m, iconCopy, i18n.T("复制")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
			a.copyEntries(sp, []string{n.Path})
		})
		if !sp.IsExternal() {
			menuItem(m, iconCopyPlus, i18n.T("创建副本")).OnClick(func() {
				a.duplicateEntry(sp, n.Path)
			})
			menuItem(m, iconClipboard, a.pasteMenuLabel()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!a.canPasteInto(sp, n.Path)).OnClick(func() {
				a.pasteInto(sp, n.Path, "")
			})
		}
		m.Separator()
		menuItem(m, iconFilePlus, i18n.T("新建文档")).OnClick(func() {
			a.newDoc(n.Path)
		})
		a.menuKey(menuItem(m, iconWhiteboard, i18n.T("新建白板")), "new-board").OnClick(func() {
			a.newWhiteboard(n.Path)
		})
		a.menuKey(menuItem(m, iconDatabase, i18n.T("新建数据库")), "new-database").OnClick(func() {
			a.newDatabase(n.Path)
		})
		a.templateMenu(m, n.Path)
		menuItem(m, iconFolderPlus, i18n.T("在其中新建文件夹")).OnClick(func() {
			a.newFolder(n.Path)
		})
		if !sp.IsExternal() {
			menuItem(m, iconLink, i18n.T("从网页链接导入…")).OnClick(func() {
				a.openWebClipModal(n.Path, "")
			})
		}
		menuItem(m, pinIcon, pin).OnClick(func() {
			a.togglePin(sp, n.Path)
		})
		a.sortMenu(m, sp, n.Path)
		folders := collectFolders(a.tree)
		hasTarget := parentDir(n.Path) != ""
		for _, f := range folders {
			if !under(f.Path, n.Path) {
				hasTarget = true
				break
			}
		}
		if hasTarget && !sp.IsExternal() {
			m.Separator()
			submenuItem(m, iconFolderInput, i18n.T("移到文件夹"), func(sub *editor.PopupMenu) {
				if parentDir(n.Path) != "" {
					menuItem(sub, iconFolder, i18n.T("根目录")).OnClick(func() {
						a.placeEntry(n.Path, "", len(a.childrenOf("")))
					})
					if len(folders) > 0 {
						sub.Separator()
					}
				}
				for _, f := range folders {
					menuItem(sub, iconFolder, folderMenuLabel(f.Path)).Disabled(under(f.Path, n.Path) || parentDir(n.Path) == f.Path && !sp.IsPinned(n.Path)).OnClick(func() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, f.Path, len(a.childrenOf(f.Path)))
					})
				}
			})
		}
	} else {
		menuItem(m, iconColumns2, i18n.T("在分屏中打开")).Disabled(a.doc == nil && a.split == nil).OnClick(func() {
			a.openSplit(sp, n.Path, false, false)
		})
		menuItem(m, iconAppWindow, i18n.T("在新窗口中打开")).OnClick(func() {
			a.openInWindow(sp, n.Path)
		})
		if vault.IsDatabase(n.Path) {
			a.databaseNodeMenu(m, sp, n)
		}
		if inPins(sp, n.Path) && a.isOpen(sp, n.Path) {
			menuItem(m, iconCircleX, i18n.T("关闭并保持置顶")).OnClick(func() {
				a.closeOpen(sp, n.Path)
			})
			m.Separator()
		}
		menuItem(m, pinIcon, pin).OnClick(func() {
			a.togglePin(sp, n.Path)
		})
		fav, favIcon := i18n.T("添加到收藏"), iconStar
		if a.state.IsFavorite(sp.ID, n.Path) {
			fav, favIcon = i18n.T("从收藏中移除"), iconStarOff
		}
		menuItem(m, favIcon, fav).OnClick(func() {
			a.toggleFavorite(sp, n.Path)
		})
		m.Separator()
		menuItem(m, iconPencil, i18n.T("重命名…")).OnClick(func() {
			a.renameIn(sp, n.Path)
		})
		menuItem(m, iconCopy, i18n.T("复制")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
			a.copyEntries(sp, []string{n.Path})
		})
		if !sp.IsExternal() {
			menuItem(m, iconCopyPlus, i18n.T("创建副本")).OnClick(func() {
				a.duplicateEntry(sp, n.Path)
			})
			menuItem(m, iconClipboard, a.pasteMenuLabel()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!a.canPasteInto(sp, parentDir(n.Path))).OnClick(func() {
				a.pasteInto(sp, parentDir(n.Path), n.Path)
			})
		}
		m.Separator()
		if sp.IsExternal() {
			a.spacesMenu(m, sp, n.Path)
			m.Separator()
			a.copyPathMenuItems(m, sp, []string{n.Path})
			menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
				a.revealIn(sp, n.Path)
			})
			if sp.IsTemporaryExternal(n.Path) {
				menuItem(m, iconBookmark, i18n.T("保留到外部空间")).OnClick(func() {
					a.keepExternal(sp, n.Path)
				})
				menuDangerItem(m, iconX, i18n.T("关闭临时文档")).OnClick(func() {
					a.forgetExternal(sp, n.Path)
				})
			} else {
				menuDangerItem(m, iconTrash, i18n.T("从外部空间移除")).OnClick(func() {
					a.forgetExternal(sp, n.Path)
				})
			}
			return
		}
		folders := collectFolders(a.tree)
		if len(folders) > 0 || parentDir(n.Path) != "" {
			submenuItem(m, iconFolderInput, i18n.T("移到文件夹"), func(sub *editor.PopupMenu) {
				if parentDir(n.Path) != "" {
					menuItem(sub, iconFolder, i18n.T("根目录")).OnClick(func() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, "", len(a.childrenOf("")))
					})
					if len(folders) > 0 {
						sub.Separator()
					}
				}
				for _, f := range folders {
					menuItem(sub, iconFolder, folderMenuLabel(f.Path)).Disabled(parentDir(n.Path) == f.Path && !sp.IsPinned(n.Path)).OnClick(func() {
						if sp.IsPinned(n.Path) {
							sp.Unpin(n.Path)
						}
						a.placeEntry(n.Path, f.Path, len(a.childrenOf(f.Path)))
					})
				}
			})
		}
		menuItem(m, iconFolderPlus, i18n.T("新建包含此文档的文件夹")).OnClick(func() {
			a.newFolderWith(n.Path)
		})
	}
	a.spacesMenu(m, sp, n.Path)
	m.Separator()
	a.copyPathMenuItems(m, sp, []string{n.Path})
	menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
		a.revealInFinder(n.Path)
	})
	menuDangerItem(m, iconTrash, i18n.T("移到废纸篓")).OnClick(func() {
		a.trash(n.Path)
	})
}

// listMenu is the menu of the list's empty space, as Cra's: the space's
// look first, then what the list can make.
func (a *App) listMenu(m *editor.PopupMenu, sp *space.Space) {
	a.holdSidebarMenu()
	a.spaceEditMenu(m, sp)
	m.Separator()
	if sp.IsExternal() {
		menuItem(m, iconFolderOpen, i18n.T("打开文件…")).OnClick(func() {
			a.chooseExternalFiles()
		})
		menuItem(m, iconBroom, a.externalCleanMenuLabel(sp)).Disabled(len(sp.ExternalFiles) == 0).OnClick(func() {
			a.cleanMissingExternal(sp)
		})
		a.sortMenu(m, sp, "")
		m.Separator()
		menuDangerItem(m, iconTrash, i18n.T("清空并隐藏外部空间")).Disabled(a.regularSpaceCount() == 0).OnClick(func() {
			a.clearAndHideExternal()
		})
		return
	}
	menuItem(m, iconFilePlus, i18n.T("新建文档")).Shortcut(ui.Cmd, ui.KeyN).OnClick(func() {
		a.newDoc("")
	})
	a.menuKey(menuItem(m, iconWhiteboard, i18n.T("新建白板")), "new-board").OnClick(func() {
		a.newWhiteboard("")
	})
	a.menuKey(menuItem(m, iconDatabase, i18n.T("新建数据库")), "new-database").OnClick(func() {
		a.newDatabase("")
	})
	a.templateMenu(m, "")
	menuItem(m, iconLink, i18n.T("从网页链接导入…")).OnClick(func() {
		a.openWebClipModal("", "")
	})
	a.sortMenu(m, sp, "")
	menuItem(m, iconCalendar, i18n.T("今日笔记")).Shortcut(ui.Cmd|ui.Alt, ui.KeyT).OnClick(func() {
		a.openDaily()
	})
	menuItem(m, iconFolderPlus, i18n.T("新建文件夹")).Shortcut(ui.Cmd|ui.Shift, ui.KeyN).OnClick(func() {
		a.newFolder("")
	})
	menuItem(m, iconClipboard, a.pasteMenuLabel()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!a.canPasteInto(sp, "")).OnClick(func() {
		a.pasteInto(sp, "", "")
	})
	m.Separator()
	menuItem(m, iconRefresh, i18n.T("刷新文件夹")).OnClick(func() {
		a.refreshSpaceFolder(sp, true)
	})
	menuItem(m, iconFolderInput, i18n.T("更换文件夹…")).OnClick(func() {
		a.relocateSpaceFolder(sp)
	})
	menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
		revealDir(sp.Root)
	})
	menuItem(m, iconTrash, i18n.T("最近删除…")).OnClick(func() {
		a.openTrash()
	})
}

// spaceEditMenu keeps the three independent editors available from both
// the header and the space switcher's context menus, and the folder new
// attachments go in.
func (a *App) spaceEditMenu(m *editor.PopupMenu, sp *space.Space) {
	menuItem(m, iconSmile, i18n.T("更改空间图标…")).OnClick(func() {
		a.editSpaceProperty(sp, "icon")
	})
	menuItem(m, iconPencil, i18n.T("重命名空间…")).Disabled(sp.IsExternal()).OnClick(func() {
		a.editSpaceProperty(sp, "name")
	})
	menuItem(m, iconPalette, i18n.T("编辑主题颜色…")).OnClick(func() {
		a.editSpace(sp)
	})
	folder := attachmentFolder(sp)
	perDoc := perDocAssets(sp)
	aname := attachmentAssetsName(sp)
	docSubdir := docSubdirAssets(sp)
	besideSubdir := besideDocSubdirAssets(sp)
	label := attachmentModeLabel(sp)
	attachments := submenuItem(m, iconPaperclip, i18n.T("附件目录"), func(sub *editor.PopupMenu) {
		defaultLabel := i18n.T("文档旁的 assets（默认）")
		if aname != assetsDir {
			defaultLabel = fmt.Sprintf(i18n.T("文档旁的 %s（默认）"), aname)
		}
		menuChoiceItem(sub, defaultLabel, folder == "" && !perDoc && !docSubdir).OnClick(func() {
			a.setAttachmentsFolder(sp, "")
		})
		menuChoiceItem(sub, fmt.Sprintf(i18n.T("文档旁的 %s/文档名"), aname), besideSubdir).OnClick(func() {
			a.setBesideDocSubdirAssets(sp)
		})
		menuChoiceItem(sub, i18n.T("文档同名的 .assets"), perDoc).OnClick(func() {
			a.setPerDocAssets(sp, true)
		})
		sub.Separator()
		if folder != "" {
			_ = menuChoiceItem(sub, folder, true)
			menuChoiceItem(sub, i18n.T("按文档名建子目录"), docSubdir).OnClick(func() {
				a.setDocSubdirAssets(sp, !docSubdir)
			})
		}
		menuChoiceItem(sub, i18n.T("选择文件夹…"), false).OnClick(func() {
			a.chooseAttachmentsFolder(sp)
		})
		sub.Separator()
		menuChoiceItem(sub, i18n.T("自定义默认目录名…"), false).OnClick(func() {
			a.openAssetsDirNameModal(sp)
		})
	})
	attachments.Subtitle(label)
	attachments.Disabled(sp.IsExternal())
	histSub := i18n.T("内置")
	if sp.ExternalHistory {
		histSub = i18n.T("外置")
	}
	histMenu := submenuItem(m, iconHistory, i18n.T("版本历史位置"), func(sub *editor.PopupMenu) {
		menuChoiceItem(sub, i18n.T("空间内 .arcmd/history"), !sp.ExternalHistory).OnClick(func() {
			a.setSpaceExternalHistory(sp, false)
		})
		menuChoiceItem(sub, i18n.T("ArcMD 数据目录（不污染文件夹）"), sp.ExternalHistory).OnClick(func() {
			a.setSpaceExternalHistory(sp, true)
		})
	})
	histMenu.Subtitle(histSub)
	histMenu.Disabled(sp.IsExternal())
	menuItem(m, iconBroom, i18n.T("清理未引用附件…")).Disabled(sp.IsExternal()).OnClick(func() {
		a.openAttachmentCleanup(sp)
	})
}

// spaceBar is the foot of the sidebar, as Arc's: the library at the left,
// the spaces spread evenly across the middle (scrolling when they do not
// fit), the chosen one bright and the others faint, and + at the right.
func (a *App) spaceBar() {
	a.spaceBarContents()
}

func (a *App) spaceBarContents() {
	c := ui.Current()
	barTheme := func() *ui.Theme {
		a.watchModel()
		return a.spaceBarTheme(c.Theme())
	}
	isDraft := func() bool {
		a.watchModel()
		return a.spaceForm.open && a.spaceForm.id == ""
	}
	foot := ui.Row().Key("spaces").Style(style.Height(36), style.Gap(2), style.Align(style.Center), style.Radius(10))
	over := ui.NewSignal(false)
	foot.OnFileDragOver(func(in bool) {
		if a.modalBlocksSidebarKeys() {
			over.Set(false)
			return
		}
		over.Set(in)
		a.fileDropTarget(in, fileDropSpaceBar, "", "")
		foot.Repaint()
	})
	foot.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if a.modalBlocksSidebarKeys() || !over.Peek() {
			return
		}
		p.StrokeDashed(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}, ui.Untrack(barTheme).Accent.Alpha(0.75), 10, 1.5)
	})
	foot.OnFileDrop(func(files []string) {
		if a.modalBlocksSidebarKeys() {
			return
		}
		a.openDroppedFoldersAsSpaces(files)
		a.modelChanged()
	})
	a.tourMark("spaces", foot)
	foot.Children(func() {
		a.libraryFootButton(barTheme).OnClick(func() {
			a.toggleLibrary()
		})
		list := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(34)).Key("space-list").
			FocusGroup(ui.Horizontal).TrackScroll(a.spaceScroll.Track()).Scrollbars(false)
		size := list.Size()
		list.Children(func() {
			// As wide as the bar at least, so a few spaces spread across it.
			ui.Row().Key("space-row").Style(style.MinWidth(func() float32 { return size.Get().Width }), style.Height(34), style.Gap(2), style.Justify(style.SpaceEvenly), style.Align(style.Center)).Children(func() {
				ui.For(func() []*space.Space {
					a.watchModel()
					return slices.Clone(a.state.Spaces)
				}, func(s *space.Space) string { return s.ID }, func(s *space.Space) {
					isActive := func() bool {
						a.watchModel()
						return !isDraft() && a.state.Active == s.ID
					}
					b := ui.Box().Key("space-"+s.ID).Style(style.Width(30), style.Height(30)).Style(style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
						Focusable().Role(ui.RoleButton)
					type spaceBtnMeta struct {
						name           string
						index          int
						on, pickerOpen bool
					}
					meta := func() spaceBtnMeta {
						a.watchModel()
						on := isActive()
						return spaceBtnMeta{
							name:       s.Name,
							index:      a.spaceIndex(s.ID),
							on:         on,
							pickerOpen: on && a.spaceForm.open && a.spaceForm.id == s.ID && a.spaceForm.edit == "icon",
						}
					}
					applyMeta := func(m spaceBtnMeta) {
						tip := m.name
						if m.on {
							tip = i18n.T("更改空间图标")
						} else if m.index >= 0 && m.index < 9 {
							tip = fmt.Sprintf("%s (⌘%d)", m.name, m.index+1)
						}
						b.Label(i18n.T("切换到 ") + m.name).Tooltip(tip).Checked(m.on).Expanded(m.pickerOpen)
					}
					applyMeta(meta())
					ui.Watch(meta, func(m, prev spaceBtnMeta) {
						applyMeta(m)
						if m.on && !prev.on {
							if list.FocusWithin() {
								b.Focus()
							}
							b.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
					ui.Effect(func() {
						if b.FocusVisible() {
							b.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
					targeted := a.spaceIconDrag(b, s, isActive)
					over := hoverState(b)
					b.Style(style.Background(func() style.Color {
						if targeted.Get() || (!isActive() && over.Get()) {
							return hoverFill(barTheme())
						}
						return style.Transparent
					}))
					b.Children(func() {
						type glyphKey struct {
							icon, symbol, name string
							on, hovered        bool
							text, accent       style.Color
						}
						ui.DynamicOn(func() glyphKey {
							bt := barTheme()
							return glyphKey{s.Icon, s.Symbol, s.Name, isActive(), over.Get(), bt.Text, bt.Accent}
						}, func(g glyphKey) {
							a.spaceBarGlyph(ui.Untrack(barTheme), g.icon, g.symbol, g.name, g.on, g.hovered)
						})
					})
					a.contextMenu(b, func(m *editor.PopupMenu) {
						a.holdSidebarMenu()
						a.spaceEditMenu(m, s)
						m.Separator()
						if s.IsExternal() {
							menuItem(m, iconBroom, a.externalCleanMenuLabel(s)).Disabled(len(s.ExternalFiles) == 0).OnClick(func() {
								a.cleanMissingExternal(s)
							})
							m.Separator()
							menuDangerItem(m, iconTrash, i18n.T("清空并隐藏外部空间")).Disabled(a.regularSpaceCount() == 0).OnClick(func() {
								a.clearAndHideExternal()
							})
						} else {
							menuItem(m, iconRefresh, i18n.T("刷新文件夹")).OnClick(func() {
								a.refreshSpaceFolder(s, true)
							})
							menuItem(m, iconFolderInput, i18n.T("更换文件夹…")).OnClick(func() {
								a.relocateSpaceFolder(s)
							})
							menuItem(m, iconFolderOpen, i18n.RevealInFileManager()).OnClick(func() {
								revealDir(s.Root)
							})
							m.Separator()
							menuDangerItem(m, iconTrash, i18n.T("从 ArcMD 移除")).Disabled(a.regularSpaceCount() < 2).OnClick(func() {
								a.removeSpace(s.ID)
							})
						}
					})
					b.OnClick(func() {
						if isActive() {
							if a.spaceForm.open && a.spaceForm.id == s.ID && a.spaceForm.edit == "icon" {
								a.cancelSpaceForm()
							} else {
								a.editSpaceProperty(s, "icon")
							}
						} else {
							a.switchSpace(s.ID)
						}
					})
					picker := func() bool {
						a.watchModel()
						return isActive() && a.spaceForm.open && a.spaceForm.id == s.ID && a.spaceForm.edit == "icon"
					}
					ui.Watch(picker, func(open, was bool) {
						if was && !open && isActive() {
							b.Focus(ui.FocusOptions{PreventScroll: true})
						}
					})
					ui.Show(picker, func() { a.iconPicker(&a.spaceForm, b) })
				})
				ui.Show(isDraft, func() {
					// The draft takes its place at the end, chosen.
					d := ui.Box().Key("space-draft").Style(style.Width(30), style.Height(30)).Style(style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(i18n.T("新空间"))
					d.ScrollIntoView(ui.ScrollIntoViewOptions{})
					d.Children(func() {
						type draftGlyphKey struct {
							icon, symbol, name string
							text, accent       style.Color
						}
						ui.DynamicOn(func() draftGlyphKey {
							a.watchModel()
							bt := barTheme()
							f := &a.spaceForm
							return draftGlyphKey{f.icon, f.symbol, f.name, bt.Text, bt.Accent}
						}, func(g draftGlyphKey) {
							a.spaceBarGlyph(ui.Untrack(barTheme), g.icon, g.symbol, g.name, true, false)
						})
					})
				})
			})
		})
		addSpace := ui.Box().Key("add-space").Role(ui.RoleButton).
			Style(style.Width(30), style.Height(30)).Style(style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
			Focusable().Label(i18n.T("新建空间")).Tooltip(i18n.T("新建空间"))
		addOver := hoverState(addSpace)
		addSpace.Style(style.Background(func() style.Color {
			if addOver.Get() {
				return hoverFill(barTheme())
			}
			return style.Transparent
		}))
		addSpace.Children(func() {
			ui.Icon(iconPlus).Style(style.FontSize(16), style.TextColor(func() style.Color {
				return barTheme().Text.Alpha(0.72)
			}))
		})
		a.contextMenu(addSpace, func(m *editor.PopupMenu) {
			a.holdSidebarMenu()
			menuItem(m, iconPlus, i18n.T("新建空白空间…")).OnClick(func() {
				a.newSpaceForm()
			})
			menuItem(m, iconFolderOpen, i18n.T("打开已有文件夹作为空间…")).OnClick(func() {
				a.openFolderAsSpace()
			})
			if a.canPullCloudSpaces() {
				m.Separator()
				menuItem(m, iconCloud, i18n.T("从云端拉取空间…")).OnClick(a.openCloudSyncPull)
			}
		})
		addSpace.OnClick(func() {
			a.newSpaceForm()
		})
	})
}

// spaceBarGlyph is a space's icon on the bar: in the accent and a little
// larger when chosen, faint otherwise and brighter under the pointer.
func (a *App) spaceBarGlyph(t *ui.Theme, emoji, symbol, name string, on, hovered bool) {
	size, color := float32(15), t.Text
	if on {
		size, color = 17, t.Accent
	}
	g := spaceGlyph(emoji, symbol, name, size, color)
	switch {
	case on:
	case hovered:
		g.Style(ui.LiveOpacity(0.8))
	default:
		g.Style(ui.LiveOpacity(0.42))
	}
}

// sortNames name the ways a folder sorts, as its menu offers them.
var sortNames = map[string]string{"": "手动排序", "name": "按名称", "modified": "按修改时间（新→旧）"}

// sortMenu adds 排序方式 ▸ to a folder's menu: its own order, which
// dragging leaves, by name, or newest first.
func (a *App) sortMenu(m *editor.PopupMenu, sp *space.Space, dir string) {
	submenuItem(m, iconArrowUpDown, i18n.T("排序方式"), func(sub *editor.PopupMenu) {
		for _, mode := range space.Sorts {
			menuChoiceItem(sub, i18n.T(sortNames[mode]), sp.SortOf(dir) == mode).OnClick(func() {
				a.setSort(sp, dir, mode)
			})
		}
	})
}

// setSort sorts the folder dir of sp so and keeps it.
func (a *App) setSort(sp *space.Space, dir, mode string) {
	sp.SetSort(dir, mode)
	a.saveState()
	delete(a.pageTrees, sp.ID)
	a.refreshTree()
}
