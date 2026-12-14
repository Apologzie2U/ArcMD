package app

// Documents in windows of their own (a row's menu, the command bar):
// beside the main window and its split view, for a second display. The
// document moves there — out of the main window, which shows the one
// before it — keeping its caret, scroll and undo; opening it again from
// the main window brings its window forward rather than opening it twice,
// since one file has one editor. It saves as the main window's documents
// do, follows renames and moves, and closing the window saves it.

import (
	"os"
	"reflect"

	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// windowHandle is what the app does with a document's window; tests stand
// in for the system's.
type windowHandle interface {
	Focus()
	Close()
	SetTitle(string)
}

// docWindow is a document shown in a window of its own.
type docWindow struct {
	win windowHandle
	doc *document
}

// windowOf is the window showing the document at rel of the space with
// the ID, or nil.
func (a *App) windowOf(id, rel string) *docWindow {
	for _, w := range a.windows {
		if w.doc != nil && w.doc.space.ID == id && w.doc.rel == rel {
			return w
		}
	}
	return nil
}

// openInWindow shows the document at rel of sp in a window of its own.
func (a *App) openInWindow(sp *space.Space, rel string) {
	if sp == nil || !vault.IsDocument(rel) {
		return
	}
	if w := a.windowOf(sp.ID, rel); w != nil {
		w.win.Focus()
		return
	}
	if a.autosaveEnabled() && !a.flush() {
		return
	}
	d := a.documentForWindow(sp, rel)
	if d == nil {
		return
	}
	w := &docWindow{doc: d}
	w.win = a.makeWindow(docName(d.title()), func() { a.windowView(w) }, func() bool { return a.closeWindow(w) })
	a.windows = append(a.windows, w)
}

// documentForWindow transfers an existing editor or loads a new one. The
// caller installs it in the receiving window before retiring the old editor.
func (a *App) documentForWindow(sp *space.Space, rel string) *document {
	d := a.residentDocument(sp.ID, rel)
	if d != nil {
		// Keep d marked resident while detaching it from its previous owner.
		a.movingDoc = d
		defer func() { a.movingDoc = nil }()
		// It leaves the main window, which shows what it showed before.
		if a.split != nil {
			for i, p := range a.split.panes {
				if p.doc == d {
					a.closePane(i)
					break
				}
			}
		}
		if a.doc == d {
			a.showAfter(sp, rel)
		}
		a.replaceReferences(d, nil)
		delete(a.openDocs, place{sp.ID, rel})
	} else {
		text, err := readDocSource(sp, rel)
		if err != nil {
			if a.noteMissingExternal(sp, rel, err) {
				return nil
			}
			a.notify("无法打开 %s。%v", vault.Title(rel), err)
			return nil
		}
		d = a.openDoc(sp, rel, text, false)
		a.restoreReadingPosition(d)
	}
	return d
}

// A focus-only drop should not ask to discard either draft. Match the actual
// file even if the space root uses a different spelling or a symlink.
func (a *App) focusVisibleFile(info os.FileInfo) bool {
	matches := func(d *document) bool {
		if d == nil {
			return false
		}
		open, err := os.Stat(d.fullPath())
		return err == nil && os.SameFile(open, info)
	}
	for _, w := range a.windows {
		if matches(w.doc) {
			w.win.Focus()
			return true
		}
	}
	for _, d := range a.visibleDocuments() {
		if matches(d) {
			a.activateDocument(d)
			a.showMainWindow()
			return true
		}
	}
	return false
}

func (a *App) openDroppedInWindow(w *docWindow, sp *space.Space, rel string) {
	// A batch may select a document only after importing the other entries.
	if other := a.windowOf(sp.ID, rel); other != nil {
		other.win.Focus()
		return
	}
	if d := a.residentDocument(sp.ID, rel); d != nil && (a.activateDocument(d) || a.dbPeek.open && a.dbPeek.doc == d) {
		a.showMainWindow()
		return
	}
	d := a.documentForWindow(sp, rel)
	if d == nil {
		return
	}
	old := w.doc
	a.rememberReadingPosition(old)
	w.doc = d
	a.retireClosedDocuments(old)
	a.modelChanged()
}

// makeWindow opens a system window titled title that shows view; closing
// it asks close, which may keep it open.
func (a *App) makeWindow(title string, view func(), close func() bool) windowHandle {
	if a.newWindow != nil {
		return a.newWindow(title, view, close)
	}
	win := newAppWindow(mygo.WindowOptions{
		Title:                title,
		Width:                900,
		Height:               760,
		MinWidth:             480,
		MinHeight:            360,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
	}, view)
	win.OnClose(func(e *mygo.CloseEvent) {
		if !close() {
			e.PreventDefault()
		}
	})
	return win
}

// closeWindow saves the window's document and lets the window go, unless
// it cannot be saved.
func (a *App) closeWindow(w *docWindow) bool {
	if d := w.doc; d != nil {
		if a.autosaveEnabled() {
			ok := true
			a.withDocument(d, func() { ok = a.flushCurrent() })
			if !ok {
				a.showSaveFailure(d)
				return false
			}
		} else if !a.confirmLeaveDocs([]*document{d}, func() {
			if w.win != nil {
				w.win.Close()
			}
		}) {
			if w.win != nil {
				w.win.Focus()
			}
			return false
		}
		a.rememberReadingPosition(d)
	}
	for i, x := range a.windows {
		if x == w {
			a.windows = append(a.windows[:i], a.windows[i+1:]...)
			break
		}
	}
	if mw, ok := w.win.(*mygo.Window); ok {
		a.destroyHTMLWebViewsForWindow(mw)
	}
	a.retireClosedDocuments(w.doc)
	return true
}

// backToMain closes the window and shows its document in the main window.
func (a *App) backToMain(w *docWindow) {
	d := w.doc
	if d == nil || !a.closeWindow(w) {
		return
	}
	w.win.Close()
	sp := d.space
	if sp != a.state.ActiveSpace() && !a.state.IsFavorite(sp.ID, d.rel) {
		a.switchSpace(sp.ID)
	}
	a.openIn(sp, d.rel)
}

// windowView is a document's window: a bar to drag it by, with its name,
// over the page.
func (a *App) windowView(w *docWindow) {
	c := ui.Current()
	a.bindWindowModel(c, false)
	c.SetMenuPresentation(ui.PopoverMenus)
	paperFor := func(base *ui.Theme) *ui.Theme {
		dark := a.paperDark
		if d := w.doc; d != nil && d.space != nil {
			th := space.ThemeOf(d.space)
			if f := &a.spaceForm; f.open && f.id == d.space.ID {
				th = f.theme
			}
			dark = lookOfAt(th, base.Dark, today()).Dark
			if th.IsTimeGradient() {
				dark = space.SunPaperDark(today())
			}
		}
		return a.documentTheme(dark)
	}
	paperTheme := ui.NewSignalFunc(paperFor(c.Theme()), func(x, y *ui.Theme) bool { return reflect.DeepEqual(x, y) })
	type themeKey struct {
		rev  uint64
		base *ui.Theme
	}
	ui.Watch(func() themeKey { return themeKey{a.watchModel(), c.Theme()} }, func(themeKey, themeKey) {
		next := paperFor(c.Theme())
		if !reflect.DeepEqual(paperTheme.Peek(), next) {
			paperTheme.Set(next)
		}
	})
	c.Root().Style(s.Background(func() s.Color { return paperTheme.Get().Background }))
	// A file watch can replace the document without closing its window. Rebind
	// shortcuts, title and unsaved prompts along with the editor in that case.
	ui.DynamicOn(func() *document { a.watchModel(); return w.doc }, func(d *document) {
		if d == nil {
			ui.Text(i18n.T("文档已关闭")).Style(s.TextColor(s.Palette.TextMuted), s.Padding(80, 24))
			return
		}
		a.windowDocument(w, d, paperTheme)
	})
}

func (a *App) windowDocument(w *docWindow, d *document, paperTheme *ui.Signal[*ui.Theme]) {
	c := ui.Current()
	if w.win != nil {
		w.win.SetTitle(docName(d.title()))
	}
	ui.Watch(func() string { a.watchModel(); return docName(d.title()) }, func(title, _ string) {
		if w.win != nil {
			w.win.SetTitle(title)
		}
	})

	ui.Themed(paperTheme).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(a.shortcutGeneration, func(uint64) {
			a.commandShortcut("save", func() { a.withDocument(d, func() { a.flushCurrent() }) })
			a.commandShortcut("source", func() { a.withDocument(d, a.toggleSource) })
			a.commandShortcut("minimap", a.toggleMinimap)
			a.commandShortcut("full-width", func() {
				if a.canAdjustPageWidth(d) {
					a.withDocument(d, a.toggleFullWidth)
				}
			})
			for id, delta := range map[string]int{"zoom-in": 1, "zoom-out": -1, "zoom-reset": 0} {
				a.commandShortcut(id, func() {
					if a.canZoomPage(d) {
						if delta == 0 {
							a.resetPageZoomFor(d)
						} else {
							a.stepPageZoomFor(d, delta)
						}
					}
				})
			}
		})
		ui.Column().Key("window-doc").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			top := ui.Row().Key("window-bar").Style(
				s.Height(func() float32 { return max(44, c.TitleBar().Get().Height) }),
				s.Padding(0, 12, 0, 12), s.Gap(8), s.Align(s.Center),
			).DragWindow()
			if d.loadErr == nil && !d.isPDF() && !d.isBook() && !d.isMDZ() && !d.isDatabase() && !d.isWhiteboard() {
				a.contextMenu(top, a.customToolbarContextMenu)
			}
			top.Children(func() {
				ui.Box().Style(s.Width(func() float32 { return c.TitleBar().Get().Left }))
				type titleState struct {
					rel, title, spaceName, iconTitle string
				}
				ui.DynamicOn(func() titleState {
					a.watchModel()
					return titleState{d.rel, d.title(), d.space.Name, a.iconTitle(d.space.ID, d.rel)}
				}, func(ts titleState) {
					fileIcon(ts.rel, ts.iconTitle, 16)
					ui.Text(docName(ts.title)).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					ui.Text(ts.spaceName).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				})
				ui.Box().Style(s.Grow(1))

				type winActionsState struct {
					winW    float32
					dark    bool
					blocked bool
				}
				ui.DynamicOn(func() winActionsState {
					a.watchModel()
					return winActionsState{c.Size().Get().Width, paperTheme.Get().Dark, a.docCaptionBlocked(d)}
				}, func(st winActionsState) {
					a.documentCornerWidth(d, st.winW)
					winCap := a.docCaptionWindow(w)
					t := ui.Current().Theme()
					ui.Row().Key("window-actions").Style(s.NoShrink(true), s.Align(s.Center)).Children(func() {
						iconButton("window-main", iconWindowBack, i18n.T("在主窗口中打开"), i18n.T("在主窗口中打开"), false).OnClick(func() {
							a.backToMain(w)
						})
						if winCap != nil {
							windowButtons(winCap, t, !st.blocked)
						}
					})
				})
				ui.Box().Style(s.Width(func() float32 { return c.TitleBar().Get().Right })).Hidden(func() bool { return c.TitleBar().Get().Right <= 0 })
			})
			type winDocState struct {
				pres documentPresentation
				w    float32
				dark bool
			}
			ui.DynamicOn(func() winDocState {
				pres := a.pagePresentation(d)
				var width float32
				if pres.doc != nil && (pres.doc.isMDZ() || pres.doc.isDatabase() || pres.mapView != nil) {
					width = c.Size().Get().Width
				}
				return winDocState{pres, width, paperTheme.Get().Dark}
			}, func(state winDocState) {
				d := state.pres.doc
				if d == nil {
					return
				}
				if d.loadErr != nil {
					ui.Text(i18n.T("文档无法打开。")+d.loadErr.Error()).Style(s.TextColor(s.Palette.Danger), s.Padding(24))
					return
				}
				if d.isWhiteboard() {
					editor.BoardView(d.board, a.boardOptionsFor(d)).Key(d.viewKey())
					return
				}
				if d.isPDF() {
					editor.PDFView(d.pdf, a.pdfOptionsFor(d)).Key(d.viewKey())
					return
				}
				if d.isBook() {
					editor.BookView(d.book, a.bookOptionsFor(d)).Key(d.viewKey())
					return
				}
				if d.isMDZ() {
					a.mdzView(d, state.w, false)
					return
				}
				if d.isDatabase() {
					a.databaseWorkspace(d, state.w)
					return
				}
				if d.source {
					a.sourceView(d, c.Size().Peek().Width)
					return
				}
				a.documentMapWorkspace(d, state.w)
			})
		})
		a.modalView(func() bool { return a.dbPeek.open && a.dbPeek.mode == dbview.OpenCenterPeek }, a.databasePeekModal)
		a.modalView(func() bool { return a.unsaved.open && len(a.unsaved.docs) == 1 && a.unsaved.docs[0] == d }, a.unsavedPromptView)
	})
}

// inWindow reports whether d is shown in a window of its own.
func (a *App) inWindow(d *document) bool {
	for _, w := range a.windows {
		if w.doc == d && d != nil {
			return true
		}
	}
	return false
}
