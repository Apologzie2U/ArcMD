package app

import (
	"fmt"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// sidebarWidth is the Zen profile's 230 CSS-pixel sidebar, used when
	// prefs leave the width unset. A drag on the docked edge can change it.
	sidebarWidth = 230
	// slide is how long the sidebar takes to fold and unfold.
	slide = 240 * time.Millisecond
	// peekDelay lets the pointer cross the floating panel's small outer gap.
	peekDelay = 160 * time.Millisecond
)

// Content returns the window's content: the view of the app.
func (a *App) Content() *ui.Content { return ui.View(a.View) }

// View mounts the native window once. Each region follows the model fields
// that determine its contents, so editing and pointer capture survive updates.
func (a *App) View() {
	c := ui.Current()
	a.services = c
	a.mainCtx = c
	a.bindWindowModel(c, true)
	a.pointer = ui.NewSignal(windowPointer{})
	c.Root().OnPointerMove(func(x, y float32) { a.pointer.Set(windowPointer{x, y, true}) }).OnHover(func(in bool) {
		if !in {
			a.pointer.Set(windowPointer{})
		}
	})
	a.now = c.Now()
	a.reduceMotion = ui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	ui.Watch(func() bool { return c.Preferences().ReduceMotion }, func(v, _ bool) {
		a.reduceMotion = v
		a.modelChanged()
	})
	a.windowWidth = c.Size().Peek().Width
	ui.Watch(func() float32 { return c.Size().Get().Width }, func(w, _ float32) {
		a.windowWidth = w
		a.narrowTick(w)
		a.modelChanged()
	})
	a.syncOpen()
	initialChrome := a.updateWindowTheme(c, ui.Untrack(func() *ui.Theme { return c.Theme() }))
	chrome := ui.NewSignalFunc(initialChrome, func(a, b *ui.Theme) bool { return reflect.DeepEqual(a, b) })
	lookRev := ui.NewSignal(uint64(0))
	ui.OnCleanup(func() {
		a.stopStyleConfigPoll()
		if a.mainCtx == c {
			a.heapTrim.stop()
			a.mainCtx = nil
		}
		if a.cancelMaintenance != nil {
			a.cancelMaintenance()
			a.cancelMaintenance = nil
		}
	})
	ui.Watch(func() bool { return c.WindowActive().Get() && !c.WindowHidden().Get() }, func(awake, wasAwake bool) {
		if !awake {
			a.stopStyleConfigPoll()
			return
		}
		if !wasAwake {
			changed := false
			if a.styleCfg.loaded {
				a.styleCfg.lastCheck = c.Now()
				_, changed = a.checkStyleConfigDetailed(false)
			}
			a.scheduleStyleConfigPoll(c, styleConfigPollInterval)
			if changed || space.ThemeOf(a.state.ActiveSpace()).IsTimeGradient() || (a.updatesEnabled() && update.Due(a.updates.next, c.Now())) {
				a.modelChanged()
			}
		}
	})
	type appearance struct {
		revision uint64
		base     *ui.Theme
		reduced  bool
	}
	ui.Watch(func() appearance { return appearance{a.watchModel(), c.Theme(), c.Preferences().ReduceMotion} }, func(v, _ appearance) {
		prevDocDark := a.docTheme != nil && a.docTheme.Dark
		a.now, a.reduceMotion = c.Now(), v.reduced
		prevLook := a.look
		next := a.updateWindowTheme(c, v.base)
		if !looksEqual(prevLook, a.look) || a.pager.moving() {
			lookRev.Set(lookRev.Peek() + 1)
		}
		if !reflect.DeepEqual(chrome.Peek(), next) {
			chrome.Set(next)
			a.modelChanged()
		} else if prevDocDark != (a.docTheme != nil && a.docTheme.Dark) {
			a.modelChanged()
		}
		a.maintainWindow(c)
	})
	ui.DynamicOn(func() string {
		c.Locale()
		a.watchModel()
		return i18n.Language()
	}, func(string) {
		ui.Themed(chrome).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Transparent)).Children(func() { a.windowContents(c, lookRev) })
	})
	a.clearStartupGuard()
}

func (a *App) windowContents(c *ui.Context, lookRev *ui.Signal[uint64]) {
	a.shortcuts()
	frame := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch))
	frame.OnDrop[dragged](func(dragged, ui.Point) {})
	a.trackDragCard(frame)
	ui.Effect(func() {
		lookRev.Get()
		if c.Vibrancy().Get() {
			c.Root().Style(style.Background(style.Transparent))
		}
		frame.Repaint()
	})
	frame.Draw(func(p *ui.Painter, r ui.Rect) { a.look.paint(p, r, 0, c.Vibrancy().Get()) })
	frame.OnFileDragOver(func(in bool) {
		if sp := a.state.ActiveSpace(); sp != nil && !a.modalBlocksSidebarKeys() {
			a.fileDropTarget(in, fileDropWindow, "", sp.Name)
		}
	}).OnFileDrop(func(files []string) {
		if sp := a.state.ActiveSpace(); sp != nil && !a.modalBlocksSidebarKeys() {
			a.handleWindowOrEditorFileDrop(nil, sp, "", files)
			a.modelChanged()
		}
	})
	frame.Children(func() {
		ui.DynamicOn(func() bool { a.watchModel(); return a.focus }, func(focus bool) {
			if focus {
				a.dockSliding = false
				a.dockWidth = nil
				a.focusView()
				return
			}
			target := func() float32 {
				a.watchModel()
				if a.library.open {
					return a.libraryWidth(c.Size().Get().Width)
				}
				if a.folded() {
					return 0
				}
				return a.sidebarPaneWidth()
			}
			width := ui.AnimateTo(target, ui.Animation{Duration: slide, Ease: ui.EaseOut})
			a.dockWidth = width
			ui.OnCleanup(func() {
				if a.dockWidth == width {
					a.dockWidth = nil
				}
			})
			dock := ui.Column().Key("dock").Style(style.NoShrink(true), style.Overflow(style.Clip), style.Width(width.Get)).Hidden(func() bool { return width.Get() < 0.5 })
			ui.Watch(width.Settled, func(settled, _ bool) { a.dockSliding = !settled; a.modelChanged() })
			dock.Children(func() {
				ui.DynamicOn(func() bool { a.watchModel(); return a.library.open }, func(library bool) {
					if library {
						a.libraryView(target())
						return
					}
					side := ui.Column().Key("side").Style(style.Width(func() float32 { a.watchModel(); return a.sidebarPaneWidth() }), style.Grow(1), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: librarySlideIn, Ease: ui.EaseOut}, Opacity: true}), style.Enter(style.Opacity(0)))
					side.Children(func() { ui.Show(func() bool { return width.Get() > .5 }, func() { a.sidebar(false) }) })
				})
			})
			a.mainWithDock(width.Get)
			ui.DynamicOn(func() bool {
				a.watchModel()
				return !a.library.open && !a.folded()
			}, func(show bool) {
				if show {
					a.sidebarResizeHandle(width.Get)
				}
			})
		})
	})
	a.mainWindowButtons()
	a.modalView(func() bool { return a.folded() && !a.library.open && !a.focus && a.sidebarAutoPeekEnabled() }, a.peekSidebar)
	ui.DynamicOn(func() bool { a.watchModel(); return a.petEnabled() && !a.tour.open }, func(on bool) {
		if on {
			a.petView()
		}
	})
	type commentPopKey struct {
		open, composing bool
		doc             *document
		size            ui.Size
		threadID        string
		blockID         string
		editThreadID    string
		editReplyID     string
		anchor          ui.Rect
		gen             uint64
		paperDark       bool
	}
	ui.DynamicOn(func() commentPopKey {
		a.watchModel()
		d := a.doc
		if d == nil || !d.supportsComments() || !d.commentsPopoverOpen || d.commentsOpen {
			return commentPopKey{}
		}
		return commentPopKey{
			open:         true,
			composing:    d.commentsComposing,
			doc:          d,
			size:         c.Size().Get(),
			threadID:     d.commentsPopoverThreadID,
			blockID:      d.commentsPopoverBlockID,
			editThreadID: d.commentsEditingThreadID,
			editReplyID:  d.commentsEditingReplyID,
			anchor:       d.commentsPopoverAnchor,
			gen:          a.commentsOverlayGen(d),
			paperDark:    a.paperDark,
		}
	}, func(k commentPopKey) {
		if k.open && a.doc == k.doc {
			a.commentFloatingPopover(a.doc)
		}
	})
	a.dragOverlayView()
	a.fileDropOverlayView()
	a.previewView()
	a.modalView(func() bool { return a.palette.open }, a.paletteView)
	a.modalView(func() bool { return a.cardModal.open }, a.cardModalView)
	a.modalView(func() bool { return a.cardPicker.open }, a.cardPickerView)
	a.modalView(func() bool { return a.newModal.open }, a.newModalView)
	a.modalView(func() bool { return a.webClipModal.open }, a.webClipModalView)
	a.updateToast()
	a.modalView(func() bool { return a.settingsOpen }, a.settingsView)
	a.modalView(func() bool { return a.toolbarModal.open }, a.customToolbarView)
	a.modalView(func() bool { return a.replace.open }, a.replaceView)
	a.modalView(func() bool { return a.tagRename.open }, a.tagRenameView)
	a.modalView(func() bool { return a.versions.open }, a.versionsView)
	a.modalView(func() bool { return a.cleanupModal.open }, a.attachmentCleanupView)
	a.modalView(func() bool { return a.assetsNameModal.open }, a.assetsDirNameView)
	a.modalView(func() bool { return a.updates.window }, a.updateWindowView)
	a.modalView(func() bool { return a.updates.communityOpen }, a.communityGroupView)
	a.modalView(func() bool { return a.updates.sponsorOpen }, a.sponsorView)
	a.pdfExportView()
	a.imageExportView()
	a.docxExportView()
	a.pluginDialogs()
	a.modalView(func() bool { return a.gitChanges.open }, a.gitChangesView)
	a.modalView(func() bool { return a.mergeUI.open }, a.mergeView)
	a.modalView(func() bool { return a.unsaved.open }, a.unsavedPromptView)
	a.modalView(func() bool { return a.qa.historyDeleteID != "" }, a.qaHistoryDeleteModal)
	a.modalView(func() bool { return a.dbPeek.open && a.dbPeek.mode == dbview.OpenCenterPeek }, a.databasePeekModal)
	a.modalView(func() bool { return a.tour.open }, a.tourView)

}

func (a *App) pluginDialogs() {
	a.modalView(func() bool { return a.pluginsUI.settings.open }, a.pluginSettingsView)
	modelView(a, func() *plugin.Manifest {
		if a.pluginsUI.install.open {
			return a.pluginsUI.install.manifest
		}
		return nil
	}, a.pluginInstallConfirmView)
	a.modalView(func() bool { return a.pluginsUI.sheet.open }, a.pluginMarkdownView)
}

type windowPointer struct {
	x, y   float32
	inside bool
}

func (a *App) pointerPosition() (float32, float32, bool) {
	if a.pointer == nil {
		return 0, 0, false
	}
	p := a.pointer.Get()
	return p.x, p.y, p.inside
}

func (a *App) withUIFont(t *ui.Theme, fallback string) *ui.Theme {
	if t == nil {
		return nil
	}
	f := a.prefs.UIFamily()
	if f == "" {
		f = fallback
	}
	if t.Font == f {
		return t
	}
	cp := *t
	cp.Font = f
	return &cp
}

func (a *App) baseTheme(c *ui.Context) *ui.Theme {
	if a.docTheme != nil {
		return a.docTheme
	}
	base := c.Theme()
	return a.withUIFont(base, base.Font)
}

func (a *App) updateWindowTheme(c *ui.Context, base *ui.Theme) *ui.Theme {
	a.pagerTick()
	a.tourTheme()
	sp := a.state.ActiveSpace()

	base = a.withUIFont(base, base.Font)
	a.docTheme = base
	th := space.ThemeOf(sp)
	if f := &a.spaceForm; f.open && (f.id == "" || sp != nil && f.id == sp.ID) {
		f.syncTimeGradient()
		th = f.theme // the space being made or edited shows its look at once
	}
	sunNow := today()
	a.paperLook = lookOfAt(th, base.Dark, sunNow)
	a.look = a.paperLook
	a.paperDark = a.paperLook.Dark
	if th.IsTimeGradient() {
		a.paperDark = space.SunPaperDark(sunNow)
		if windowAwake(c) {
			a.wakeModelAfter(time.Minute - time.Duration(sunNow.Second())*time.Second)
		}
	}
	if !a.spaceForm.open && a.pager.moving() {
		// Paging, the window's tint is the two spaces either side mixed.
		pos := a.pagerShown(c.Now())
		last := float64(len(a.state.Spaces) - 1)
		pos = min(max(pos, 0), last)
		lo := int(pos)
		hi := min(lo+1, int(last))
		x := lookOfAt(space.ThemeOf(a.state.Spaces[lo]), base.Dark, sunNow)
		y := lookOfAt(space.ThemeOf(a.state.Spaces[hi]), base.Dark, sunNow)
		a.look = mixLooks(x, y, float32(pos-float64(lo)))
	}
	t := spaceTheme(base, a.look)
	a.chromeTheme = t

	c.SetMenuPresentation(ui.PopoverMenus)
	return t
}

func looksEqual(a, b spaceLook) bool {
	return a.Dark == b.Dark &&
		a.Solid == b.Solid &&
		a.Noise == b.Noise &&
		a.darkness == b.darkness &&
		a.accent == b.accent &&
		a.text == b.text &&
		a.muted == b.muted &&
		a.systemDark == b.systemDark &&
		slices.Equal(a.stops, b.stops)
}

func (a *App) columnTheme(c *ui.Context, sp *space.Space) *ui.Theme {
	if sp == a.state.ActiveSpace() && !a.pager.moving() && !a.spaceForm.open && a.chromeTheme != nil {
		return a.chromeTheme
	}
	return spaceTheme(a.baseTheme(c), a.columnLook(sp))
}

func (a *App) maintainWindow(c *ui.Context) {
	a.now = c.Now()
	a.releaseClosedModals()
	for p, started := range a.fileDrop.pulse {
		if a.now.Sub(started) >= fileDropPulseDur {
			delete(a.fileDrop.pulse, p)
		} else {
			a.wakeModelAfter(fileDropPulseDur - a.now.Sub(started))
		}
	}
	a.syncOpen()
	a.applyPendingDatabasePeekMode()
	a.syncPeekBodyEdits()
	a.syncTree()
	a.updatePreview(c)
	a.syncWatches()
	if a.captureSplits() {
		a.saveState()
	}
	a.maintainDocuments(c)
	a.pluginSyncTick()
	a.pluginUpdateTick()
	a.styleConfigTick()
	a.showNotices(c)
	a.updateTick()
	a.updateToastTick()
}

func (a *App) maintainDocuments(c *ui.Context) {
	post := a.asyncPost()
	visibleDocs := make(map[*document]bool, 4)
	for _, vd := range a.visibleDocuments() {
		visibleDocs[vd] = true
	}
	for _, d := range a.residentDocuments() {
		a.withDocument(d, func() {
			if a.autosaveEnabled() {
				d.autosaveWith(post, a.wakeModelAfter)
			} else {
				d.pollAsyncSave()
			}
			a.syncSavedSearch(d)
			a.followTitle()
			a.syncExcerpts(a.doc)
		})
		if !visibleDocs[d] && !a.inWindow(d) {
			d.suspendRendering()
		} else {
			d.suspendWhenUnmounted = false
			if a.win != nil {
				d.releaseShownImagePixels(c.Now())
			}
		}
		if d.justSaved {
			d.justSaved = false
			if d.space != nil {
				a.onDocumentSaved(d.space.ID)
				if !d.isDatabase() {
					a.refreshOpenDatabases(d.space.ID)
				}
			}
		}
	}
}

func (a *App) showNotices(c *ui.Context) {
	for _, n := range a.notices {
		c.Toast(n)
	}
	a.notices = a.notices[:0]
	for _, n := range a.deferredNotices {
		c.Toast(fmt.Sprintf(i18n.T(n.format), n.args...))
	}
	a.deferredNotices = a.deferredNotices[:0]
	for _, u := range a.undos {
		c.AddToast(u)
	}
	a.undos = a.undos[:0]
}

// shortcuts handles the window's keys.
func (a *App) shortcuts() {
	ui.DynamicOn(a.shortcutGeneration, func(uint64) {
		ui.Shortcut(0, ui.KeyEscape, func() {
			if a.recording != "" || a.tour.open || a.modalOrOverlayBlocksEsc() {
				return
			}
			if a.qa.open && a.qa.historyOpen && a.qa.historyDeleteID == "" {
				if a.qa.historySearchOpen {
					a.qa.historySearchOpen = false
					a.qa.historyQuery = ""
				} else {
					a.closeQAHistory()
				}
			} else if len(a.picks) > 0 {
				a.clearPicks("")
			}
		})
		a.commandShortcut("palette", func() { a.openPalette() })
		// Library allows switching workspace modes, while a dialog over it
		// must keep its keyboard focus and pending edits.
		modeShortcut := func(id string, run func()) {
			a.commandShortcut(id, func() {
				if !a.modalBlocksLibraryEsc() {
					run()
				}
			})
		}
		modeShortcut("split-add", a.addSplitPane)
		modeShortcut("split-close", func() {
			if a.split != nil {
				a.closePane(a.split.active)
			}
		})
		modeShortcut("split-next", a.cyclePane)
		a.commandShortcut("new-doc", func() { a.newDoc(a.currentDir()) })
		a.commandShortcut("new-board", func() { a.newWhiteboard(a.currentDir()) })
		a.commandShortcut("new-database", func() { a.newDatabase(a.currentDir()) })
		a.commandShortcut("new-folder", func() { a.newFolder(a.currentDir()) })
		a.commandShortcut("daily", func() { a.openDaily() })
		a.commandShortcut("replace-all", func() { a.openReplaceAll() })
		a.commandShortcut("sidebar", func() { a.toggleSidebar() })
		modeShortcut("focus", a.toggleFocus)
		a.commandShortcut("source", func() { a.toggleSource() })
		a.commandShortcut("back", func() { a.goHistory(-1) })
		a.commandShortcut("forward", func() { a.goHistory(1) })
		a.commandShortcut("prev-space", func() { a.stepSpace(-1) })
		a.commandShortcut("next-space", func() { a.stepSpace(1) })
		a.commandShortcut("reload", func() { a.reload() })
		a.commandShortcut("save", func() { a.saveNow() })
		a.commandShortcut("settings", func() { a.openSettings(tabGeneral) })
		a.commandShortcut("overview", func() { a.toggleOverview() })
		a.commandShortcut("space-home", func() { a.openSpaceHome() })
		a.commandShortcut("library", func() { a.toggleLibrary() })
		a.commandShortcut("outline", func() { a.toggleOutline() })
		a.commandShortcut("comments", func() { a.toggleCommentsPanel() })
		a.commandShortcut("mindmap", func() { a.toggleActiveDocumentMap() })
		a.commandShortcut("minimap", func() { a.toggleMinimap() })
		a.commandShortcut("full-width", func() { a.toggleFullWidth() })
		a.commandShortcut("zoom-in", func() {
			if !a.overlayBlocksZoom() && (a.updates.whatsNewOpen || a.canZoomPage(a.doc)) {
				a.stepPageZoom(1)
			}
		})
		a.commandShortcut("zoom-out", func() {
			if !a.overlayBlocksZoom() && (a.updates.whatsNewOpen || a.canZoomPage(a.doc)) {
				a.stepPageZoom(-1)
			}
		})
		a.commandShortcut("zoom-reset", func() {
			if !a.overlayBlocksZoom() && (a.updates.whatsNewOpen || a.canZoomPage(a.doc)) {
				a.resetPageZoom()
			}
		})
		a.commandShortcut("bookmark", func() { a.toggleBookmarkAtCaret() })
		a.commandShortcut("bookmarks", func() { a.openBookmarks() })
		a.commandShortcut("prev-bookmark", func() { a.stepBookmark(-1) })
		a.commandShortcut("next-bookmark", func() { a.stepBookmark(1) })
		a.commandShortcut("history", func() { a.openVersions() })
		a.commandShortcut("ask", func() { a.toggleQA() })
		a.commandShortcut("export-pdf", func() { a.exportPDF() })
		ui.Shortcut(0, ui.KeyBack, func() {
			if a.recording == "" && !a.tour.open {
				a.stepSpace(-1)
			}
		})
		ui.Shortcut(0, ui.KeyForward, func() {
			if a.recording == "" && !a.tour.open {
				a.stepSpace(1)
			}
		})
		for i, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
			if i < splitLimit {
				ui.Shortcut(ui.Ctrl|ui.Shift, k, func() {
					if !a.modalBlocksLibraryEsc() {
						a.focusPane(i, true)
					}
				})
			}
			switchAt := func() {
				if a.recording == "" && !a.tour.open {
					a.switchSpaceAt(i)
				}
			}
			if !a.isComboBound(combo(ui.Cmd, k)) {
				ui.Shortcut(ui.Cmd, k, switchAt)
			}
			if ui.Ctrl != ui.Cmd && !a.isComboBound(combo(ui.Ctrl, k)) {
				ui.Shortcut(ui.Ctrl, k, switchAt)
			}
		}
	})
}

// currentDir is the folder new documents go in: the open document's.
func (a *App) currentDir() string {
	if a.doc == nil || a.doc.space != a.state.ActiveSpace() {
		return ""
	}
	if dir := path.Dir(a.doc.rel); dir != "." {
		return dir
	}
	return ""
}

// peekSidebar shows the folded sidebar over the content while the pointer
// is at the window's left edge or over it, as Arc does.
func (a *App) peekSidebar() {
	c := ui.Current()
	edge := ui.NewSignal(false)
	panelHover := ui.NewSignal(false)
	show := func() float32 {
		a.watchModel()
		over := edge.Get() || panelHover.Get()

		switch {
		case a.palette.open || a.settingsOpen || !a.sidebarAutoPeekEnabled():
			a.peek = false
			a.peekLeave = time.Time{}
		case over || a.peekMenus > 0 || a.renaming != "":
			a.peek = true
			a.peekLeave = time.Time{}
		case a.peek:
			if a.peekLeave.IsZero() {
				a.peekLeave = c.Now().Add(peekDelay)
			}
			if wait := a.peekLeave.Sub(c.Now()); wait > 0 {
				a.wakeModelAfter(wait)
			} else {
				a.peek = false
				a.peekLeave = time.Time{}
			}
		}
		return b2f(a.peek)
	}
	progress := ui.AnimateTo(show, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
	pane := func() float32 { a.watchModel(); return a.sidebarPaneWidth() }
	ui.Overlay(func() {
		ui.Box().Key("peek-edge").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(func() float32 {
			if progress.Get() > 0.001 {
				return pane() + 12
			}
			return 8
		})).OnHover(edge.Set)

		panel := ui.Column().Key("peek").Style(style.Position(style.Absolute), style.Left(6), style.Top(6), style.Width(pane), style.Bottom(6), style.Radius(12), style.Background(func() style.Color { a.watchModel(); return a.look.opaqueTop() }), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.5)), style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 32, Spread: 0, Color: black.Alpha(0.28)}), style.Overflow(style.Clip)).Draw(func(p *ui.Painter, r ui.Rect) { a.look.paint(p, r, 12, false) })

		panel.Style(style.X(func() float32 { return -(pane() + 24) * (1 - progress.Get()) })).Hidden(func() bool { return progress.Get() < 0.01 })
		panel.OnHover(panelHover.Set)
		// A right-click returns focus to the sidebar when its menu closes.
		panel.FocusRing(false).OnMenuPress(func(ui.Point) {
			panel.Focus(ui.FocusOptions{PreventScroll: true})
		})
		a.observeModel(panel)
		panel.Children(func() { ui.Show(func() bool { return progress.Get() >= .01 }, func() { a.sidebar(true) }) })
	})
}

// main is the toolbar over the card holding the open document.
func (a *App) main(docked float32) { a.mainWithDock(func() float32 { return docked }) }

const (
	rightPanelNone uint8 = iota
	rightPanelQA
	rightPanelComments
)

func (a *App) rightPanelKind() uint8 {
	if a.spaceForm.open && a.spaceForm.id == "" {
		return rightPanelNone
	}
	if a.qa.open && a.state.ActiveSpace() != nil {
		return rightPanelQA
	}
	if a.doc != nil && a.doc.commentsOpen && a.doc.supportsComments() {
		return rightPanelComments
	}
	return rightPanelNone
}

func (a *App) mainWithDock(dock func() float32) {
	c := ui.Current()
	main := ui.Row().Key("main").Style(style.Grow(1), style.MinWidth(0), style.Align(style.Stretch))
	kind := func() uint8 {
		a.watchModel()
		k := a.rightPanelKind()
		if k != rightPanelNone {
			a.lastRightPanel = k
		}
		return k
	}
	isOpen := func() bool { return kind() != rightPanelNone }
	progress := ui.AnimateTo(func() float32 { return b2f(isOpen()) }, ui.Animation{Duration: slide, Ease: ui.EaseOut})
	activeKind := func() uint8 {
		if k := kind(); k != rightPanelNone {
			return k
		}
		return a.lastRightPanel
	}
	target := func() float32 {
		a.watchModel()
		if activeKind() == rightPanelComments {
			return a.commentsPanelTargetWidth(c.Size().Get().Width, dock())
		}
		return a.qaTargetWidth(c.Size().Get().Width, dock())
	}
	panel := func() float32 { return target() * progress.Get() }
	ui.Watch(panel, func(w, _ float32) {
		a.qa.shown = w
		a.rightPanelShown = w
	})
	ui.Watch(func() bool { a.watchModel(); return a.qa.dragging || !progress.Settled() }, func(resizing, _ bool) { a.qa.resizing = resizing })
	left := func() float32 {
		if dock() > .5 {
			return 0
		}
		return 8
	}
	right := func() float32 {
		if panel() > .5 {
			return 0
		}
		return 8
	}
	main.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(0, 0, 8, 0), style.PaddingStart(left), style.PaddingEnd(right)).Children(func() {
			ui.DynamicOn(func() bool { a.watchModel(); return a.splitViewActive() }, func(split bool) {
				if split {
					a.splitView()
					return
				}
				cardWidth := func() float32 { return c.Size().Get().Width - dock() - left() - right() - 2 - panel() }
				ui.DynamicOn(func() toolbarState {
					a.watchModel()
					rel := ""
					if a.doc != nil {
						rel = a.doc.rel
					}
					cw := cardWidth()
					pw := panel()
					commentsOpen := false
					commentsCount := 0
					if a.doc != nil && a.doc.supportsComments() {
						commentsOpen = a.doc.commentsOpen
						commentsCount, _ = a.commentCounts(a.doc)
					}
					return toolbarState{
						rel: rel, presentation: a.pagePresentation(a.doc), doc: a.doc, library: a.library.open,
						folded: a.folded(), news: a.updates.whatsNewOpen, zoom: a.pageZoom(), qa: a.qa.open,
						commentsOpen: commentsOpen, commentsCount: commentsCount,
						width: int(cw), panel: int(pw + 0.5), caption: a.captionWidth(), bar: c.TitleBar().Get(),
						dark: a.look.Dark, darkness: int(a.look.darkness*100 + 0.5),
					}
				}, func(state toolbarState) {
					caption := max(0, state.caption-float32(state.panel))
					a.toolbar(state.library && state.panel == 0 && caption > 0 && state.width < 400, caption, float32(state.width), state.bar)
				})
				card := ui.Themed(func() *ui.Theme { a.watchModel(); return a.documentTheme(a.paperDark) }).Key("card").Style(style.Grow(1), style.MinHeight(0), style.Radius(10), style.Overflow(style.Clip))
				// Space Desk sits over the static window gradient, so skipping
				// full-card realtime backdrop blur prevents AddBackdrops from
				// expanding overlay/menu hover damage into a full-screen redraw.
				card.Style(style.Dynamic(func() style.Attr {
					a.watchModel()
					if a.isSpaceDeskActive() {
						deskPal := spaceDeskColors(a.look.Dark, a.look)
						return style.Of(
							style.Background(style.Transparent),
							style.BorderWidth(1),
							ui.BorderGradient(spaceDeskCardRim(deskPal)),
							style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 28, Spread: -6, Color: deskPal.cardShadow}),
						)
					}
					docTheme := a.documentTheme(a.paperDark)
					return style.Of(
						style.BorderWidth(1),
						style.BorderColor(style.Palette.Border.Alpha(0.35)),
						style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: cardShadow(docTheme)}),
					)
				})).Draw(func(p *ui.Painter, r ui.Rect) {
					if a.isSpaceDeskActive() {
						deskPal := spaceDeskColors(a.look.Dark, a.look)
						paintSpaceDeskGlass(p, r, 10, deskPal)
					}
				})
				a.splitDropTarget(card)
				a.tourMark("bookmarks", card)
				card.Children(func() {
					ui.DynamicOn(func() documentPresentation { return a.pagePresentation(a.doc) }, func(state documentPresentation) { a.documentContent(state.doc, ui.Untrack(cardWidth)) })
				})
			})
		})
		type rightDockState struct {
			kind   uint8
			qaSess *qaSession
			doc    *document
		}
		ui.DynamicOn(func() rightDockState {
			a.watchModel()
			if progress.Get() < 0.001 {
				return rightDockState{}
			}
			k := activeKind()
			switch k {
			case rightPanelQA:
				if sp := a.state.ActiveSpace(); sp != nil {
					return rightDockState{kind: k, qaSess: a.qaSession(sp.ID)}
				}
			case rightPanelComments:
				if a.doc != nil && a.doc.supportsComments() {
					return rightDockState{kind: k, doc: a.doc}
				}
			}
			return rightDockState{}
		}, func(st rightDockState) {
			switch st.kind {
			case rightPanelQA:
				if st.qaSess != nil {
					a.qaPanel(target, panel)
				}
			case rightPanelComments:
				a.commentsPanel(st.doc, target, panel)
			}
		})
		a.modalView(func() bool { return kind() == rightPanelQA }, func() { a.qaResizeHandle(panel) })
	})
}

type documentPresentation struct {
	archivePage                          string
	archiveRail                          bool
	newsVersion                          string
	draftName, draftIcon, draftSymbol    string
	draftRoot                            string
	draftCardOpen                        bool
	doc                                  *document
	space                                *space.Space
	key                                  string
	mapView                              *editor.MindMap
	source, news, draft, dark, loadError bool
}

func (a *App) pagePresentation(d *document) documentPresentation {
	a.watchModel()
	m := documentPresentation{newsVersion: a.updates.whatsNewVersion, doc: d, space: a.state.ActiveSpace(), news: a.updates.whatsNewOpen, draft: a.spaceForm.open && a.spaceForm.id == "", dark: a.paperDark}
	if m.draft {
		m.draftName = a.spaceForm.name
		m.draftIcon = a.spaceForm.icon
		m.draftSymbol = a.spaceForm.symbol
		m.draftRoot = a.spaceForm.root
		m.draftCardOpen = a.spaceForm.cardOpen
	}
	if d != nil {
		m.key = d.viewKey()
		if d.mdz != nil {
			m.archivePage = d.mdz.currentPage
			m.archiveRail = d.mdz.sidebarOpen
		}
		m.source = d.source
		m.mapView = d.mindMap
		m.loadError = d.loadErr != nil
	}
	return m
}

type toolbarState struct {
	rel                   string
	presentation          documentPresentation
	doc                   *document
	library, folded, news bool
	zoom                  float32
	qa                    bool
	commentsOpen          bool
	commentsCount         int
	width, panel          int
	caption               float32
	bar                   ui.TitleBar
	dark                  bool
	darkness              int
}

func (a *App) documentContent(d *document, cardWidth float32) {
	c := ui.Current()
	if a.spaceForm.open && a.spaceForm.id == "" {
		a.draftState()
		return
	}
	if a.updates.whatsNewOpen {
		a.whatsNewDocumentView(cardWidth)
		return
	}
	if d == nil {
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() && a.treeErr == nil {
			a.spaceHomeView(sp, cardWidth)
			return
		}
		a.emptyState()
		return
	}
	if d.loadErr != nil {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
			ui.Text(i18n.T("文档无法打开")).Style(style.FontSize(20))
			ui.Text(d.loadErr.Error()).Style(style.TextColor(style.Palette.Danger), style.MaxWidth(460))
			a.button("reload-document", i18n.T("重新载入"), sbtnSecondary, false).OnClick(func() {
				a.activateDocument(d)
				a.reload()
			})
		})
		return
	}
	applyModeFade := func(el ui.Element) {
		if !d.modeSwitchPending {
			return
		}
		d.modeSwitchPending = false
		if !a.reduceMotion {
			d.modeAt = c.Now()
			started := d.modeAt
			c.After(90*time.Millisecond, func() {
				if d.modeAt == started {
					d.modeAt = time.Time{}
				}
			})
			el.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 90 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true}), style.Enter(style.Opacity(.84)))
		}
	}
	if d.source {
		box := a.sourceView(d, cardWidth)
		applyModeFade(box)
		return
	}
	// One column always, so that the bar coming and going keeps the
	// editor's place in the tree, and with it its scroll and focus.
	page := ui.Column().Key("page").Style(style.Grow(1), style.MinHeight(0))
	applyModeFade(page)
	if d == a.doc && a.navDir != 0 && !a.reduceMotion {
		page.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 90 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}), style.Enter(style.Opacity(.86), style.X(float32(a.navDir)*6)))
		a.navAt = c.Now()
		started := a.navAt
		c.After(90*time.Millisecond, func() {
			if a.navAt == started {
				a.navDir = 0
			}
		})
	} else if d == a.doc && !a.fileDrop.landAt.IsZero() {
		if !a.reduceMotion {
			page.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: fileDropLandDur, Ease: ui.EaseOut}, Opacity: true, Pose: true}), style.Enter(style.Opacity(.72), style.Y(10), style.Scale(.975)))
		}
		started := a.fileDrop.landAt
		c.After(fileDropLandDur, func() {
			if a.fileDrop.landAt == started {
				a.fileDrop.landAt = time.Time{}
			}
		})
	}
	page.Children(func() {
		a.documentConflictBars(d)
		if d.isWhiteboard() {
			editor.BoardView(d.board, a.boardOptionsFor(d)).Key(d.viewKey())
		} else if d.isPDF() {
			editor.PDFView(d.pdf, a.pdfOptionsFor(d)).Key(d.viewKey())
		} else if d.isBook() {
			editor.BookView(d.book, a.bookOptionsFor(d)).Key(d.viewKey())
		} else if d.isMDZ() {
			a.mdzView(d, cardWidth, false)
		} else if d.isDatabase() {
			a.databaseWorkspace(d, cardWidth)
		} else {
			a.documentMapWorkspace(d, cardWidth)
		}
	})
}

// toolbar is the row above the card: the history's arrows, the address
// of the document, as Arc's, the editor's word count and format menu,
// and the more menu. It drags the window.
func (a *App) toolbar(compact bool, caption, cardWidth float32, bar ui.TitleBar) {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.look)
	// The sidebar reserves the left controls; Windows and Linux can keep
	// their window buttons on the right, over this toolbar instead.
	right := bar.Right
	if a.rightPanelShown > 0.5 {
		right = 0 // the right dock panel's header holds the window buttons' room
	}
	right += caption
	toolbar := ui.Row().Key("toolbar").Style(style.Height(max(bar.Height, 46)), style.Padding(0, right, 0, 0), style.Gap(2), style.Align(style.Center)).DragWindow()
	customMenu := !a.updates.whatsNewOpen && a.doc != nil && a.doc.loadErr == nil && !a.doc.isPDF() && !a.doc.isBook() && !a.doc.isMDZ() && !a.doc.isDatabase() && !a.doc.isWhiteboard()
	if customMenu {
		a.contextMenu(toolbar, a.customToolbarContextMenu)
	}
	if a.rightPanelShown > 0.5 {
		// A narrow document's controls must not paint or receive clicks over
		// the right dock panel while it takes room beside the document.
		toolbar.Style(style.Overflow(style.Clip))
	}
	toolbar.Children(func() {
		if compact {
			ui.Spacer()
			a.moreMenu()
			return
		}
		if a.folded() {
			ui.Box().Style(style.Width(bar.Left + 4))
			iconButtonWithTheme(t, "show-sidebar", iconSidebar, i18n.T("展开侧边栏"), a.withKey(i18n.T("展开侧边栏"), "sidebar"), false).OnClick(func() {
				a.toggleSidebar()
			})
		}
		iconButtonWithTheme(t, "back", iconBack, i18n.T("后退"), a.withKey(i18n.T("后退"), "back"), !a.canGo(-1)).OnClick(func() {
			a.goHistory(-1)
		})
		iconButtonWithTheme(t, "forward", iconForward, i18n.T("前进"), a.withKey(i18n.T("前进"), "forward"), !a.canGo(1)).OnClick(func() {
			a.goHistory(1)
		})
		if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
			homeBtn := iconButtonWithTheme(t, "space-home", iconHome, i18n.T("空间书桌"), a.withKey(i18n.T("空间书桌"), "space-home"), false)
			if !a.updates.whatsNewOpen && a.doc == nil && a.split == nil && !(a.spaceForm.open && a.spaceForm.id == "") {
				homeBtn.Style(style.Background(glass(t)))
			}
			homeBtn.OnClick(func() {
				a.openSpaceHome()
			})
		}
		ui.Box().Style(style.Width(6))
		// Keep the address pill sized to its content inside a flex slot so the
		// remaining toolbar strip stays an unobstructed native DragWindow area.
		// When the toolbar has enough net width, cap long paths at 80% of the
		// slot so even very long filenames leave an easy-to-grab drag strip.
		usable := cardWidth - right
		if a.folded() {
			usable -= bar.Left + 4
		}
		slot := ui.Row().Key("address-slot").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Height(style.Fill))
		if customMenu {
			a.contextMenu(slot, a.customToolbarContextMenu)
		}
		slot.Children(func() {
			a.address(usable >= 520)
			if !a.updates.whatsNewOpen && a.doc != nil && a.doc.space.IsTemporaryExternal(a.doc.rel) {
				ui.Box().Style(style.Width(6), style.NoShrink(true))
				a.temporaryExternalControls(t, a.doc.space, a.doc.rel)
			}
		})
		ui.Box().Style(style.Width(6))
		if a.updates.whatsNewOpen {
			a.whatsNewCorner()
		} else {
			a.documentCornerWidth(a.doc, cardWidth)
			modelView(a, a.cloudStatus, a.gitToolbarButton)
			if a.doc != nil && a.doc.supportsComments() {
				openCount, _ := a.commentCounts(a.doc)
				cmtWrap := ui.Box().Key("comments-toolbar-btn-wrap").Style(style.Width(30), style.Height(30), style.Align(style.Center), style.Justify(style.Center))
				cmtWrap.Children(func() {
					cmtBtn := iconButtonWithTheme(t, "comments", iconMessageSquareText, i18n.T("批注"), a.withKey(i18n.T("显示/隐藏批注栏"), "comments"), false)
					if a.doc.commentsOpen {
						cmtBtn.Style(style.Background(glass(t)))
					}
					cmtBtn.OnClick(func() {
						a.toggleCommentsPanel()
					})
					if openCount > 0 {
						label := fmt.Sprintf("%d", openCount)
						if openCount > 99 {
							label = "99+"
						}
						ui.Box().Key("comments-toolbar-count").Style(
							style.Position(style.Absolute), style.Top(2), style.Right(1),
							style.MinWidth(14), style.Height(13), style.Padding(0, 3), style.Radius(7),
							style.Background(accentFill(a.look)), style.Align(style.Center), style.Justify(style.Center),
						).PassThrough(true).Children(func() {
							ui.Text(label).Style(style.FontSize(8.5), style.FontWeight(700), style.TextColor(style.RGB(255, 255, 255)), style.SingleLine(true))
						})
					}
				})
			}
		}
		ask := iconButtonWithTheme(t, "ask", iconAsk, i18n.T("问答"), a.withKey(i18n.T("向当前空间提问"), "ask"), a.state.ActiveSpace() == nil)
		if a.qa.open {
			ask.Style(style.Background(glass(t)))
		}
		ask.OnClick(func() {
			a.toggleQA()
		})
		a.moreMenu()
	})
}

// address shows where the document is as a compact clickable title pill: the
// space, its folders and its name; a click opens the command bar, while the
// empty strip to its right remains part of the toolbar's DragWindow region.
func (a *App) address(reserveDrag bool) {
	c := ui.Current()
	t := spaceTheme(a.baseTheme(c), a.look)
	f := ui.Row().Key("address").Style(style.Shrink(1), style.MinWidth(0), style.Height(30), style.Radius(8), style.Padding(0, 8, 0, 8), style.Gap(7), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("文档路径"))
	if reserveDrag {
		f.Style(style.MaxWidth(style.Percent(80)))
	}
	f.Style(style.Hover(style.Background(hoverFill(t))))
	f.Children(func() {
		if a.spaceForm.open && a.spaceForm.id == "" {
			ui.Icon(iconSearch).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text(i18n.T("新空间")).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			return
		}
		if a.updates.whatsNewOpen {
			ver := a.updates.whatsNewVersion
			if ver == "" {
				ver = Version
			}
			ui.Icon(iconFile).Style(style.FontSize(15), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text("ArcMD /").Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			ui.Text("v"+ver+" "+i18n.T("更新日志")+".md").Style(style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			return
		}
		if a.doc == nil {
			if sp := a.state.ActiveSpace(); sp != nil {
				spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 14, style.Palette.Accent)
				ui.Text(sp.Name+" /").Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
				ui.Text(i18n.T("主页")).Style(style.FontWeight(500), style.SingleLine(true), style.NoShrink(true))
			} else {
				ui.Icon(iconSearch).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(i18n.T("主页")).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			}
			return
		}
		fileIcon(a.doc.rel, a.iconTitle(a.doc.space.ID, a.doc.rel), 16)
		sp := a.doc.space
		parts := []string{sp.Name}
		if dir := path.Dir(a.doc.rel); dir != "." {
			parts = append(parts, strings.Split(dir, "/")...)
		}
		ui.Text(strings.Join(parts, " / ")+" /").Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		tip := a.doc.rel
		if sp.IsExternal() {
			tip = sp.ExternalFiles[a.doc.rel]
		}
		ui.Text(path.Base(a.doc.rel)).Style(style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)).Tooltip(tip)
		d := a.doc
		ui.DynamicOn(func() string {
			a.watchModel()
			if d.saveErr != nil {
				return errText(d.saveErr)
			}
			if d.hasUnsavedChanges() {
				return i18n.T("已修改")
			}
			return ""
		}, func(status string) {
			if status == "" {
				return
			}
			color := style.Palette.TextMuted
			if d.saveErr != nil {
				status, color = i18n.T("保存失败"), style.Palette.Danger
			}
			ui.Text(status).Style(style.FontSize(12), style.TextColor(color), style.NoWrap(true), style.NoShrink(true)).Tooltip(errText(d.saveErr))
		})

	})
	f.OnClick(func() {
		a.openPalette()
	})
}

func (a *App) temporaryExternalControls(t *ui.Theme, sp *space.Space, rel string) {
	ui.Row().Key("temp-external-controls").Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		keep := ui.ButtonBase().Key("temp-external-keep").
			Style(style.Height(22), style.Padding(0, 8), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).
			Style(style.Background(hoverFill(t)), style.Hover(style.Background(glass(t)))).
			Label(i18n.T("保留到外部空间")).Tooltip(i18n.T("临时打开，关闭或退出后不会保留；点击可保留到外部空间"))
		keep.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Border(r, separator(t), 1, 6)
		})
		keep.Children(func() {
			ui.Text(i18n.T("临时")).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(t.Text.Alpha(0.76)), style.NoWrap(true))
		})
		keep.OnClick(func() {
			a.keepExternal(sp, rel)
		})

		closeBtn := ui.ButtonBase().Key("temp-external-close").
			Style(style.Width(22), style.Height(22), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Cursor(style.CursorPointer)).
			Style(style.Hover(style.Background(hoverFill(t)))).
			Label(i18n.T("关闭临时文档")).Tooltip(i18n.T("关闭临时文档"))
		closeBtn.Children(func() {
			ui.Icon(iconX).Style(style.FontSize(13), style.TextColor(t.Text.Alpha(0.68)))
		})
		closeBtn.OnClick(func() {
			a.forgetExternal(sp, rel)
		})
	})
}

// iconButton is a quiet square button showing an icon, as in Arc's
// toolbar.
func iconButton(key string, icon *ui.SVG, label, tip string, disabled bool) ui.Element {
	c := ui.Current()
	return iconButtonWithTheme(ui.Untrack(func() *ui.Theme { return c.Theme() }), key, icon, label, tip, disabled)
}

func iconButtonWithTheme(t *ui.Theme, key string, icon *ui.SVG, label, tip string, disabled bool) ui.Element {
	return styleIconButton(ui.Box().Role(ui.RoleButton), t, key, icon, label, tip, disabled)
}

func styleIconButton(b ui.Element, t *ui.Theme, key string, icon *ui.SVG, label, tip string, disabled bool) ui.Element {
	b.Key(key).Style(style.Width(30), style.Height(30)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).Focusable().
		Label(label).Tooltip(tip).Disabled(disabled)
	color := t.Text.Alpha(0.72)
	if disabled {
		color = t.Text.Alpha(0.25)
	} else {
		b.Style(style.Cursor(style.CursorPointer))
		b.Style(style.Hover(style.Background(hoverFill(t))))
	}
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(16), style.TextColor(color))
	})
	return b
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return i18n.T(err.Error())
}

func regularLinkTarget(full string) bool {
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular()
}

// followLink opens a link of the document: another document of the space,
// a heading of this document or of another one, or a web address in the
// browser.
func (a *App) followLink(url string) {
	if a.doc != nil {
		if editor.IsPDFURL(url) && !strings.Contains(url, "://") {
			a.openPDFFrom(a.doc, url, false)
			return
		}
		if editor.IsBookURL(url) && !strings.Contains(url, "://") {
			a.openBookFrom(a.doc, url, false)
			return
		}
		atHeading := func(fragment string) func(*document) {
			return func(d *document) { a.jumpToHeading(d, fragment) }
		}
		if fragment, ok := strings.CutPrefix(url, "#"); ok {
			a.jumpToHeading(a.doc, fragment)
			return
		}
		if raw, _, fragment, ok := splitDocumentLink(url); ok {
			if a.doc.space.IsExternal() {
				if full, err := a.doc.localImage(raw); err == nil && regularLinkTarget(full) {
					a.openSystemFile(full, atHeading(fragment))
					return
				}
			} else if rel, _, ok := a.doc.resolveLink(url); ok {
				if full, err := resolveFile(a.doc.space, rel); err == nil && regularLinkTarget(full) {
					a.openIn(a.doc.space, rel, atHeading(fragment))
					return
				}
			}
			a.notify("找不到链接目标：%s", url)
			return
		}
	}
	if ui.SafeToOpen(url) {
		if a.openExternal != nil {
			a.openExternal(url)
			return
		}
		mygo.Shell.OpenExternal(url)
	}
}

// jumpToHeading brings the heading fragment names to the top of d,
// unfolding what hides it; a heading matches by its text or anchor slug.
// Without one it says so and leaves d as it is.
func (a *App) jumpToHeading(d *document, fragment string) {
	if fragment == "" || d == nil || d.loadErr != nil || d.ed == nil || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
		return
	}
	id := findHeadingByFragment(d.committedForRead(), fragment)
	if id == "" {
		a.notify("文档中找不到链接目标：%s", "#"+fragment)
		return
	}
	if d.source {
		d.toggleMode()
		// Leaving source mode rebuilds the model from its text.
		id = findHeadingByFragment(d.ed.Doc, fragment)
	}
	d.ed.Engine.Reveal(id)
	d.ed.ScrollToBlock(id)
}

// emptyState shows when no document is open.
func (a *App) emptyState() {
	sp := a.state.ActiveSpace()
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
		if sp != nil {
			spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 40, style.Palette.Accent)
			ui.Text(sp.Name).Style(style.FontSize(20), style.FontWeight(style.Bold))
		}
		switch {
		case a.treeErr != nil && sp != nil && !sp.IsExternal():
			ui.Text(i18n.T("无法读取空间文件夹")).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(style.Palette.Danger))
			ui.Text(shortPath(sp.Root)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxWidth(420), style.SingleLine(true)).Tooltip(sp.Root)
			ui.Text(a.treeErr.Error()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.MaxWidth(420), style.TextAlign(style.Center))
		case a.treeErr != nil:
			ui.Text(i18n.T("读取空间文件夹失败。")+a.treeErr.Error()).Style(style.TextColor(style.Palette.Danger), style.MaxWidth(420), style.TextAlign(style.Center))
		case sp.IsExternal() && len(a.docs) == 0:
			ui.Text(i18n.T("打开的外部文档会显示在这里，文件保留在原位置。")).Style(style.TextColor(style.Palette.TextMuted), style.MaxWidth(360), style.TextAlign(style.Center))
		case len(a.docs) == 0:
			ui.Text(i18n.T("此空间暂无文档。")).Style(style.TextColor(style.Palette.TextMuted))
		default:
			ui.Text(i18n.T("选择一篇文档，或按 ⌘K 搜索。")).Style(style.TextColor(style.Palette.TextMuted))
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			switch {
			case a.treeErr != nil && sp != nil && !sp.IsExternal():
				a.button("empty-relocate", i18n.T("重新定位文件夹…"), sbtnPrimary, false).OnClick(func() {
					a.relocateSpaceFolder(sp)
				})
				a.button("empty-retry", i18n.T("重试"), sbtnSecondary, false).OnClick(func() {
					a.refreshSpaceFolder(sp, true)
				})
			case sp.IsExternal():
				a.button("empty-open", i18n.T("打开文件…"), sbtnPrimary, false).OnClick(func() {
					a.chooseExternalFiles()
				})
				a.button("empty-palette", i18n.T("命令栏"), sbtnSecondary, false).Tooltip("⌘K").OnClick(func() {
					a.openPalette()
				})
			default:
				a.button("empty-new", i18n.T("新建文档"), sbtnPrimary, false).Tooltip("⌘N").OnClick(func() {
					a.newDoc("")
				})
				a.button("empty-palette", i18n.T("命令栏"), sbtnSecondary, false).Tooltip("⌘K").OnClick(func() {
					a.openPalette()
				})
			}
		})
	})
}
