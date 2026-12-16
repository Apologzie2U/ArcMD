package app

import (
	"image"
	"time"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/dbview"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// narrowWidth is the window width below which the sidebar folds away by
// itself, as Arc's does. Widening again waits until sidebarUnfoldWidth so
// re-opening the sidebar never makes the document narrower than before.
const narrowWidth = 900

// narrowTick notes whether the window is narrow; crossing the threshold
// forgets the sidebar shown while narrow.
func (a *App) narrowTick(w float32) {
	narrow := a.narrow
	switch {
	case !a.narrowReady:
		narrow = w < narrowWidth
		a.narrowReady = true
	case !a.narrow && w < narrowWidth:
		narrow = true
	case a.narrow && w >= a.sidebarUnfoldWidth(w):
		narrow = false
	}
	if narrow != a.narrow {
		a.narrow, a.narrowShown = narrow, false
	}
}

// folded reports whether the sidebar is folded away: by ⌘\, or by a
// narrow window unless shown there.
func (a *App) folded() bool {
	return a.sidebarHidden || a.narrow && !a.narrowShown
}

// setSidebarHidden updates whether the sidebar is folded by user preference
// and persists the change to prefs.json.
func (a *App) setSidebarHidden(hidden bool) {
	a.sidebarHidden = hidden
	if a.prefs != nil && a.prefs.SidebarClosed != hidden {
		a.prefs.SidebarClosed = hidden
		a.savePrefs()
	}
}

func (a *App) toggleSidebar() {
	defer a.modelChanged()
	a.finishSpaceEdit()
	a.moreMenuOpen = false
	a.peek = false
	a.peekLeave = time.Time{}
	if a.focus {
		a.focus = false
		a.clearLibraryState()
		a.setSidebarHidden(false)
		if a.narrow {
			a.narrowShown = true
		}
		if !a.modalBlocksSidebarKeys() {
			a.focusActiveDocument(true)
		}
		return
	}
	if a.library.open {
		a.clearLibraryState()
		if a.narrow {
			a.narrowShown = false
		} else {
			a.setSidebarHidden(true)
		}
		if !a.modalBlocksSidebarKeys() {
			a.focusActiveDocument(false)
		}
		return
	}
	if a.narrow {
		if a.folded() {
			a.setSidebarHidden(false)
			a.narrowShown = true
		} else {
			a.narrowShown = false
		}
	} else {
		a.setSidebarHidden(!a.sidebarHidden)
	}
}

// sidebarAutoPeekEnabled reports whether moving the pointer to the window's
// left edge reveals the floating sidebar while the sidebar is folded.
func (a *App) sidebarAutoPeekEnabled() bool {
	return a.prefs == nil || !a.prefs.NoSidebarAutoPeek
}

// setSidebarAutoPeek enables or disables left-edge hover auto-peek for the
// folded sidebar, immediately dismissing any active floating peek when off.
func (a *App) setSidebarAutoPeek(on bool) {
	if a.prefs == nil {
		return
	}
	next := !on
	if a.prefs.NoSidebarAutoPeek == next && (!next || !a.peek) {
		return
	}
	a.prefs.NoSidebarAutoPeek = next
	if next {
		a.peek = false
		a.peekLeave = time.Time{}
	}
	a.savePrefs()
}

func (a *App) toggleSidebarAutoPeek() {
	a.setSidebarAutoPeek(!a.sidebarAutoPeekEnabled())
}

// focusActiveDocument returns keyboard focus to whichever document surface is
// active. When its host is about to remount, defer database focus to the new root.
func (a *App) focusActiveDocument(remounting bool) {
	if a.modalOwnsKeyboard() {
		return
	}
	if a.updates.whatsNewOpen && a.updates.whatsNewEd != nil {
		a.updates.whatsNewEd.Focus()
		return
	}
	d := a.doc
	if d == nil || d.loadErr != nil {
		return
	}
	switch {
	case d.isWhiteboard():
		if d.board != nil {
			d.board.Focus()
		}
	case d.isPDF():
		if d.pdf != nil {
			d.pdf.Focus()
		}
	case d.isBook():
		if d.book != nil {
			d.book.Focus()
		}
	case d.isMDZ():
		d.mdz.focusPage()
	case d.isDatabase():
		if d.dbView != nil {
			if remounting {
				d.dbView.RequestFocus()
			} else {
				d.dbView.Focus()
			}
		}
	case d.source:
		if d.sourceSplit && d.sourcePreviewEd != nil && d.sourceActiveSide == sourceSidePreview {
			d.sourcePreviewEd.Focus()
		} else {
			d.sourceFocusPending = true
		}
	default:
		if d.ed != nil {
			d.ed.Focus()
		}
	}
}

// clearPendingDocumentFocus cancels deferred document focus flags so a rapid
// switch into Library does not let the document steal focus on the next frame.
func (a *App) clearPendingDocumentFocus() {
	if a.updates.whatsNewEd != nil {
		a.updates.whatsNewEd.RequestFocus = false
	}
	a.doc.clearPendingFocus()
	if s := a.split; s != nil {
		for _, pane := range s.panes {
			pane.doc.clearPendingFocus()
		}
	}
}

func (d *document) clearPendingFocus() {
	if d == nil {
		return
	}
	if d.ed != nil {
		d.ed.RequestFocus = false
	}
	if d.sourcePreviewEd != nil {
		d.sourcePreviewEd.RequestFocus = false
	}
	d.sourceFocusPending = false
	if d.board != nil {
		d.board.RequestFocus = false
	}
	if d.pdf != nil {
		d.pdf.RequestFocus = false
	}
	if d.book != nil {
		d.book.RequestFocus = false
	}
	if d.mdz != nil {
		if ed := d.mdz.editors[d.mdz.currentPage]; ed != nil {
			ed.RequestFocus = false
		}
	}
	if d.dbView != nil {
		d.dbView.ClearPendingFocus()
	}
}

// toggleFocus enters or leaves focus mode, as Zen's: the document alone,
// nothing of the window around it, the other paragraphs faded.
func (a *App) toggleFocus() {
	defer a.modelChanged()
	a.finishSpaceEdit()
	a.moreMenuOpen = false
	a.peek = false
	a.peekLeave = time.Time{}
	a.home.closeOverlays()
	if !a.focus {
		a.qa.focusInput = false
		if a.doc != nil {
			a.doc.commentsOpen = false
		}
		a.clearLibraryState()
		a.focus = true
	} else {
		a.focus = false
	}
	a.focusActiveDocument(true)
}

// toggleTypewriter keeps the line being written in the middle of the page,
// or lets it go.
func (a *App) toggleTypewriter() {
	a.prefs.Typewriter = !a.prefs.Typewriter
	a.savePrefs()
}

// toggleMinimap shows or hides the document overview strip at the editor's
// right edge.
func (a *App) toggleMinimap() {
	a.prefs.Minimap = !a.prefs.Minimap
	a.savePrefs()
}

// toggleBacklinks shows or hides the incoming backlinks section below documents.
func (a *App) toggleBacklinks() {
	a.prefs.HideBacklinks = !a.prefs.HideBacklinks
	a.savePrefs()
}

// setOutline opens or collapses the outline beside the page, in every
// document.
func (a *App) setOutline(open bool) {
	a.prefs.OutlineClosed = !open
	a.savePrefs()
}

func (a *App) setOutlineWidth(width float32) {
	w := prefs.NormalizeOutlineWidth(width)
	if w == prefs.DefaultOutlineWidth {
		w = 0
	}
	if a.prefs.OutlineWidth == w {
		return
	}
	a.prefs.OutlineWidth = w
	a.savePrefs()
}

// toggleOutline opens or collapses the outline of the document in front.
func (a *App) toggleOutline() {
	if a.updates.whatsNewOpen && a.updates.whatsNewEd != nil {
		a.updates.whatsNewEd.ToggleOutline()
		return
	}
	if a.doc == nil || a.doc.loadErr != nil {
		return
	}
	if a.doc.isPDF() {
		a.doc.pdf.ToggleOutline()
		return
	}
	if a.doc.isBook() {
		a.doc.book.ToggleOutline()
		return
	}
	if a.doc.isMDZ() {
		m := a.doc.mdz
		if m.hasActivePage() {
			if len(m.pages) > 1 && m.sidebarOpen && !a.focus {
				m.sidebarOpen = false
				m.pendingOutline = true
				a.setOutline(true)
				return
			}
			if ed := m.activeEditor(); ed != nil {
				ed.ToggleOutline()
			}
		}
		return
	}
	if !a.doc.source && !a.doc.isWhiteboard() && !a.doc.isDatabase() {
		a.doc.ed.ToggleOutline()
	}
}

// outlineOpen reports whether the document in front shows its outline.
func (a *App) outlineOpen() bool {
	if a.updates.whatsNewOpen && a.updates.whatsNewEd != nil {
		return a.updates.whatsNewEd.OutlineOpen()
	}
	if a.doc == nil || a.doc.isWhiteboard() || a.doc.isDatabase() {
		return false
	}
	if a.doc.isPDF() {
		return a.doc.pdf.SidebarOpen
	}
	if a.doc.isBook() {
		return a.doc.book.SidebarOpen
	}
	if a.doc.isMDZ() {
		if len(a.doc.mdz.pages) > 1 && a.doc.mdz.sidebarOpen && !a.focus {
			return false
		}
		if ed := a.doc.mdz.activeEditor(); ed != nil {
			return ed.OutlineOpen()
		}
		return false
	}
	return a.doc.ed.OutlineOpen()
}

// toggleDim fades the paragraphs but the caret's in focus mode, or not.
func (a *App) toggleDim() {
	a.prefs.NoDim = !a.prefs.NoDim
	a.savePrefs()
}

// focusView is focus mode: the card over the whole window, a strip at its
// top to drag the window by and to leave.
func (a *App) focusView() {
	c := ui.Current()
	t := c.Theme()
	ui.Column().Key("focus").Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 8, 8, 8)).Children(func() {
		top := ui.Row().Key("focus-bar").Style(
			s.Height(func() float32 { return max(c.TitleBar().Get().Height, 36) }),
			s.PaddingStart(func() float32 { return c.TitleBar().Get().Left }),
			s.PaddingEnd(func() float32 { a.watchModel(); return c.TitleBar().Get().Right + a.captionWidth() }),
			s.Gap(2), s.Align(s.Center),
		).DragWindow()
		fade := func(el ui.Element) {
			level := ui.AnimateTo(func() float32 { _, py, inside := a.pointerPosition(); return b2f((inside && py < 60) || el.Focused()) }, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
			el.Style(ui.LiveOpacity(level))
		}
		type focusBarState struct {
			news    bool
			title   string
			zoom    float32
			page    string
			source  bool
			doc     *document
			dark    bool
			options uint64
		}
		top.Children(func() {
			ui.DynamicOn(func() focusBarState {
				a.watchModel()
				var title string
				var source bool
				if a.updates.whatsNewOpen {
					title = a.whatsNewTitle()
				} else if a.doc != nil {
					title = a.doc.title()
					source = a.doc.source
				}
				return focusBarState{a.updates.whatsNewOpen, title, a.pageZoom(), a.prefs.Page, source, a.doc, a.paperDark, a.optionsRevision}
			}, func(st focusBarState) {
				ui.Spacer()
				if st.news || st.doc != nil {
					words := ui.Text(st.title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					fade(words)
				}
				ui.Spacer()
				if st.news {
					if st.zoom != prefs.DefaultPageZoom {
						zb := a.pageZoomButton(nil)
						fade(zb)
					}
					pw := a.pageWidthButton(nil)
					fade(pw)
				} else {
					if a.showPageZoomButton(st.doc) {
						zb := a.pageZoomButton(st.doc)
						fade(zb)
					}
					if a.canAdjustPageWidth(st.doc) {
						pw := a.pageWidthButton(st.doc)
						fade(pw)
					}
				}
				exit := iconButton("focus-exit", iconMinimize, i18n.T("退出专注模式"), a.withKey(i18n.T("退出专注模式"), "focus"), false)
				fade(exit)
				exit.OnClick(func() {
					a.toggleFocus()
				})
			})
		})
		card := ui.Themed(func() *ui.Theme { a.watchModel(); return a.documentTheme(a.paperDark) }).Key("card").Style(s.Grow(1), s.MinHeight(0), s.Radius(10), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: cardShadow(t)}), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.35)), s.Overflow(s.Clip))
		card.Children(func() {
			ui.DynamicOn(func() documentPresentation { return a.pagePresentation(a.doc) }, func(documentPresentation) {
				if a.updates.whatsNewOpen {

					w := c.Size().Peek().Width
					a.whatsNewDocumentView(w - 18)
					return
				}
				if a.doc == nil || a.doc.loadErr != nil {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						ui.Text(i18n.T("专注模式下没有可编辑的文档。")).Style(s.TextColor(s.Palette.TextMuted))
						a.button("focus-leave", i18n.T("退出专注模式"), sbtnSecondary, false).OnClick(func() {
							a.toggleFocus()
						})
					})
					return
				}
				if a.doc.source {

					w := c.Size().Peek().Width
					a.sourceView(a.doc, w-18)
					return
				}

				w := c.Size().Peek().Width
				ui.Column().Key("page").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					a.documentConflictBars(a.doc)
					if a.doc.isWhiteboard() {
						editor.BoardView(a.doc.board, a.boardOptionsFor(a.doc)).Key(a.doc.viewKey())
					} else if a.doc.isPDF() {
						editor.PDFView(a.doc.pdf, a.pdfOptionsFor(a.doc)).Key(a.doc.viewKey())
					} else if a.doc.isBook() {
						editor.BookView(a.doc.book, a.bookOptionsFor(a.doc)).Key(a.doc.viewKey())
					} else if a.doc.isMDZ() {
						a.mdzView(a.doc, w-18, true)
					} else if a.doc.isDatabase() {
						a.databaseWorkspace(a.doc, w-18)
					} else {
						a.documentEditor(a.doc, w-18, true)
					}
				})
			})
		})
	})
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// editorOptions are the open document's editor's, width wide; focus mode
// fades the other paragraphs.
// The pane measures its own width. Preference updates change the retained
// editor's configuration without unmounting its native input client.
func (a *App) documentEditor(d *document, width float32, focus bool) {
	editor.View(d.ed, a.editorOptionsFor(width, focus, d))
	type editorConfig struct {
		menuAccent               s.Color
		options, bookmarks       uint64
		comments                 uint64
		commentActive            string
		commentHover             string
		commentFilter            string
		commentPopThread         string
		commentPopBlock          string
		commentPopOpen           bool
		commentComposing         bool
		canComment               bool
		dark, readOnly, resizing bool
	}
	ui.Watch(func() editorConfig {
		a.watchModel()
		var cGen uint64
		if d.comments != nil {
			cGen = d.comments.OverlayGen
		}
		return editorConfig{
			menuAccent:       accentFill(a.look),
			options:          a.optionsRevision,
			bookmarks:        a.bookmarkGen,
			comments:         cGen,
			commentActive:    d.commentsActiveID,
			commentHover:     d.commentsHoverID,
			commentFilter:    d.commentsFilter,
			commentPopThread: d.commentsPopoverThreadID,
			commentPopBlock:  d.commentsPopoverBlockID,
			commentPopOpen:   d.commentsPopoverOpen,
			commentComposing: d.commentsComposing,
			canComment:       a.canStartComment(d),
			dark:             ui.Current().Theme().Dark,
			readOnly:         d.ed.ReadOnly,
			resizing:         a.dockSliding || a.qa.resizing || a.splitResizing || a.sidebarResize.dragging,
		}
	}, func(next, prev editorConfig) {
		if next != prev {
			d.ed.SetOptions(a.editorOptionsFor(width, focus, d))
		}
	})
}

func (a *App) editorOptions(width float32, focus bool) editor.Options {
	return a.editorOptionsFor(width, focus, a.doc)
}

func (a *App) onEditorDocumentChange(d *document) {
	if d == nil || d.ed == nil || a.mainCtx == nil || d.source || d.sourcePreviewEd != nil {
		a.modelChanged()
		return
	}
	if !d.dirtyKnown || !d.dirtyNow || d != a.doc || d.saving || d.conflict || d.missing || d.saveErr != nil ||
		a.hasActiveOverlay() || len(a.state.Bookmarks) > 0 || d.ed.ByteLen() < footerLong {
		a.modelChanged()
		return
	}
	d.editInputAt = a.mainCtx.Now()
	d.editInputVer = d.ed.Version() + d.sourceVersion
	d.editInputRev = d.ed.Revision()
	a.wakeModelAfter(footerSettle)
}

func (a *App) editorOptionsFor(width float32, focus bool, d *document) editor.Options {
	run := func(fn func()) {
		switch {
		case a.activateDocument(d):
			fn()
		case a.dbPeek.open && a.dbPeek.doc == d:
			a.withDocument(d, fn)
		case a.inWindow(d):
			// A document in its own window acts as the document.
			a.withDocument(d, fn)
		}
	}
	docTitle := ""
	hasDB := false
	if d != nil {
		docTitle = d.title()
		store, _, _, _ := a.owningDatabaseFor(d)
		hasDB = store != nil
	}
	var htmlWVFn func(url, slot string, scrollToContainer bool) editor.HTMLWebView
	if a.hostWindowFor(d) != nil || a.makeHTMLWebView != nil {
		htmlWVFn = func(url, slot string, scrollToContainer bool) editor.HTMLWebView {
			return a.htmlWebViewForEmbed(d, url, slot, scrollToContainer)
		}
	}

	var uploadToHost func(id string, inlineAt int, url string)
	if p, _ := a.activeImageHost(); p != nil {
		uploadToHost = func(id string, inlineAt int, url string) { a.uploadSingleImageToHost(d, id, inlineAt, url) }
	}

	dark := a.paperDark
	if a.inWindow(d) {
		if c := ui.Current(); c != nil {
			dark = c.Theme().Dark
		}
	}

	opts := editor.Options{
		OnDocumentChange:   func() { a.onEditorDocumentChange(d) },
		BookmarkGeneration: a.bookmarkGen,
		FontSize:           a.prefs.ReadingSize(),
		LineHeight:         a.prefs.ReadingLine(),
		Zoom:               a.pageZoomFor(d),
		OnZoom:             func(z float32) { a.setPageZoomFor(d, z) },
		OnActivity:         a.petOnActivity,
		FontFamily:         a.prefs.BodyFamily(),
		CodeFontFamily:     a.prefs.CodeFamily(),
		FontRevision:       a.fonts.revision,
		DocTitle:           docTitle,
		HideFrontmatter:    hasDB,
		ShowWordBadge:      true,
		Column:             a.prefs.Column(),
		FullWidth:          a.prefs.FullWidth(),
		NoAutoPair:         a.prefs.NoAutoPair,
		AutoSpace:          a.prefs.AutoSpace,
		CopyPlainText:      a.prefs.CopyPlainText,
		DecodePastedURLs:   a.prefs.DecodePastedURLs,
		CodeNoWrap:         a.prefs.CodeNoWrap,
		NoCodeAutoFormat:   a.prefs.NoCodeAutoFormat,
		CodeMaxHeight:      a.prefs.CodeMaxHeight,
		ImageMaxHeight:     a.prefs.ImageMaxHeight,
		EmojiSuggest:       suggestEmoji,
		Resizing:           a.splitResizing || a.qa.resizing || a.dockSliding || a.sidebarResize.dragging,
		Width:              width,
		Theme:              a.documentTheme(dark),
		Page:               a.pageStyleFor(d, dark),
		OnCustomizeToolbar: a.openCustomToolbar,
		OnAskAssistant:     func(action, selection string) { run(func() { a.handleEditorAskAssistant(action, selection) }) },
		PluginMenuItems: func(hasSelection bool) []editor.PluginMenuItem {
			// Source previews and inline records share these options, but cannot
			// supply a matching rich-text selection or accept range edits.
			if !pluginRichDoc(d) || d.ed.Composing() {
				return nil
			}
			return a.editorPluginMenuItems(hasSelection, run)
		},
		Attach:             func() { run(a.pickImages) },
		DropFiles:          func(paths []string, at int) { a.handleEditorFileDrop(d, paths, at) },
		PasteImage:         func(data []byte) { run(func() { a.pasteImage(data) }) },
		LoadImage:          func(url string) editor.ImageResource { return a.imageResourceFor(d, url) },
		ProbeImage:         func(url string) editor.ImageResource { return a.probeImageResourceFor(d, url) },
		TrimImages:         d.trimImages,
		LoadRawImage:       d.rawImage,
		LoadNoteSection:    func(ref string) (editor.NoteSection, error) { return a.loadNoteSectionFor(d, ref) },
		OpenNoteSection:    func(ref string) { a.openNoteSectionFrom(d, ref) },
		RevealNoteSection:  func(ref string) { a.revealNoteSectionFrom(d, ref) },
		ReplaceImage:       func(id, url string) { a.pickReplacementImage(d, id, url) },
		ReplaceInlineImage: func(at int, url string) { a.pickReplacementInlineImage(d, at, url) },
		RevealImage:        func(url string) { a.revealImage(d, url) },
		CropImage:          func(id, url string, r image.Rectangle, overwrite bool) { a.cropImage(d, id, url, r, overwrite) },
		TransformImage: func(id string, inlineAt int, url string, op editor.ImageTransform) {
			a.transformImage(d, id, inlineAt, url, op)
		},
		CanOverwriteImage:     func(url string) bool { _, _, ok := a.canSafelyMutateSpaceImage(d, url); return ok },
		CopyImage:             func(url string) { a.copyImageToClipboard(d, url) },
		SaveImageAs:           func(url string) { a.saveImageAs(d, url) },
		OpenImageExternal:     func(url string) { a.openImageExternal(d, url) },
		ResolveImagePath:      func(url string) string { return a.resolveImageAbsPath(d, url) },
		ReloadImage:           func(url string) { a.reloadImage(d, url) },
		DownloadImageLocal:    func(id string, inlineAt int, url string) { a.downloadRemoteImageToLocal(d, id, inlineAt, url) },
		UploadImageToHost:     uploadToHost,
		CanTrashImage:         func(url string) bool { _, _, ok := a.canSafelyMutateSpaceImage(d, url); return ok },
		TrashImageFile:        func(url string) bool { return a.trashImageFile(d, url) },
		OpenLink:              func(url string) { a.navigateInPane(d, func() { a.followLink(url) }) },
		OpenWiki:              func(name string) { a.navigateInPane(d, func() { a.openWiki(name) }) },
		OpenTag:               func(tag string) { run(func() { a.openTag(tag) }) },
		PreviewWiki:           func(name string) editor.WikiPreview { return a.previewWikiFor(d, name) },
		WikiSuggest:           func(typed string) []editor.WikiItem { return a.wikiSuggestFor(d, typed) },
		WikiHeadingSuggest:    func(target, typed string) []editor.WikiItem { return a.wikiHeadingsFor(d, target, typed) },
		Footer:                func() { a.pageFooterFor(d) },
		Typewriter:            a.prefs.Typewriter,
		DrawAnnotations:       a.prefs.DrawAnnotations,
		Dim:                   focus && !a.prefs.NoDim,
		PickCover:             func(done func(string)) { run(func() { a.pickCover(done) }) },
		Bindings:              a.editorBindings(),
		Outline:               !a.prefs.OutlineClosed,
		SetOutline:            a.setOutline,
		OutlineWidth:          a.prefs.EffectiveOutlineWidth(),
		SetOutlineWidth:       a.setOutlineWidth,
		OutlineDensity:        a.prefs.OutlineDensity,
		OutlineRight:          a.prefs.OutlineOnRight(),
		Minimap:               a.prefs.Minimap,
		Bookmarks:             a.marksOf(d),
		LoadWhiteboard:        func(url string) (*whiteboard.Scene, uint64, error) { return a.loadWhiteboardFor(d, url) },
		CreateWhiteboard:      func(scene *whiteboard.Scene) (string, error) { return a.createWhiteboardAssetFor(d, scene) },
		SaveWhiteboard:        func(url string, scene *whiteboard.Scene) uint64 { return a.saveWhiteboardFor(d, url, scene) },
		OpenWhiteboard:        func(url string, split bool) { a.openWhiteboardFrom(d, url, split) },
		SaveBlockAsWhiteboard: func(blockID string, scene *whiteboard.Scene) { a.saveBlockAsWhiteboard(d, blockID, scene) },
		BoardWikiSuggest:      func(q string) []string { return a.boardWikiNames(d, q) },
		OpenWikiSplit:         func(name string, split bool) { a.openWikiFromBoard(d, name, split) },
		UserWhiteboardLib:     a.userWhiteboardLibrary,
		SaveWhiteboardLib:     a.saveWhiteboardLibrary,
		ImportWhiteboardLib:   a.importWhiteboardLibrary,
		LoadPDF:               func(url string) (*pdfdoc.Document, uint64, error) { return a.loadPDFFor(d, url) },
		OpenPDF:               func(url string, split bool) { a.openPDFFrom(d, url, split) },
		AttachPDF:             func() { run(a.pickPDFs) },
		AsyncPDF:              a.win != nil,
		LoadBook:              func(url string) (*bookdoc.Document, uint64, error) { return a.loadBookFor(d, url) },
		OpenBook:              func(url string, split bool) { a.openBookFrom(d, url, split) },
		OpenBookInBrowser:     func(url string) { a.openBookInBrowserFor(d, url) },
		LoadBookExternalImg: func(bookURL, imgSrc string) editor.ImageResource {
			return a.loadBookExternalImageFor(d, bookURL, imgSrc)
		},
		HTMLWebView: htmlWVFn,
		AttachHTML:  func() { run(a.pickHTMLFiles) },
		AttachEPUB:  func() { run(a.pickEPUBFiles) },
		LoadDatabase: func(target string) (*database.Store, dbview.Options, uint64, error) {
			return a.loadDatabaseFor(d, target)
		},
		OpenDatabase: func(target, viewID string, split bool) { a.openDatabaseFrom(d, target, viewID, split) },
		ListDatabases: func() []database.SpaceDBInfo {
			if d.space == nil || d.space.IsExternal() || d.space.Root == "" {
				return nil
			}
			dbs, _ := database.ListSpaceDatabases(d.space.Root)
			for i := range dbs {
				if res := a.residentDocument(d.space.ID, dbs[i].RelPath); res != nil && res.loadErr == nil && res.isDatabase() {
					liveDB := res.dbView.Store.Database()
					if liveDB != nil {
						dbs[i].Title = liveDB.Title
						dbs[i].Icon = liveDB.Icon
						views := make([]database.SpaceDBViewInfo, 0, len(liveDB.Views))
						for _, v := range liveDB.Views {
							views = append(views, database.SpaceDBViewInfo{
								ID:   v.ID,
								Name: v.Name,
								Type: v.Type,
							})
						}
						dbs[i].Views = views
					}
				}
			}
			return dbs
		},
		CreateDatabase:   func(title string) (string, string, string, error) { return a.createEmbeddedDatabaseFor(d, title) },
		DatabaseSnapshot: func(target, viewID string) string { return a.databaseSnapshotFor(d, target, viewID) },
		ToggleBookmark: func(id string) {
			a.toggleBookmark(d, id)
		},
		LabelBookmark: func(id, label string) { a.labelBookmark(d.space.ID, d.rel, id, label) },
		BookmarkKey:   a.cachedBookmarkShortKey(),
		CreateCard: func(text, imageURL, blockID string) {
			run(func() { a.openCreateCardFromSelection(d, text, imageURL, blockID) })
		},
		PickCard:         func() { run(a.openCardPicker) },
		EditCardEmbed:    func(ref string) { a.editCardByRef(d, ref) },
		ConvertCardEmbed: func(blockID, ref string) { a.convertCardEmbedToPlain(d, blockID, ref) },
		OpenCardSource:   func(ref string) { a.openCardSourceByRef(d, ref) },
		RevealCardEmbed:  func(ref string) { a.revealCardByRef(d, ref) },
		RelatedCards:     func() []editor.RelatedCardItem { return a.relatedCardItemsForDoc(d) },
		OpenRelatedCard:  a.openRelatedCard,
		CardGeneration:   a.cardGen,
		Comments:         a.visibleCommentSpans(d),
		OnCommentSelection: func(sel editor.CommentSelection) {
			run(func() { a.startCommentDraft(d, sel) })
		},
		OnCommentClick: func(threadID string, anchor ui.Rect) {
			run(func() {
				if d.commentsOpen {
					a.selectCommentThread(d, threadID)
				} else {
					a.openCommentPopoverForThread(d, threadID, anchor)
				}
			})
		},
		OnCommentBlockClick: func(blockID string, anchor ui.Rect) {
			run(func() {
				if d.commentsOpen {
					threads := a.blockThreads(d, blockID)
					if len(threads) > 0 {
						a.selectCommentThread(d, threads[0].ID)
					}
				} else {
					a.openCommentPopoverForBlock(d, blockID, anchor)
				}
			})
		},
		OnCommentHover: func(threadID string) {
			if d.commentsHoverID != threadID {
				d.commentsHoverID = threadID
				a.modelChanged()
			}
		},
		Reserved: a.reservedKeys(),
	}
	// Only main-window document panes host the comment composer.
	if !a.canStartComment(d) {
		opts.Comments = nil
		opts.OnCommentSelection = nil
		opts.OnCommentClick = nil
		opts.OnCommentBlockClick = nil
		opts.OnCommentHover = nil
	}
	return opts
}
