package app

import (
	"fmt"
	"slices"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// unsavedPrompt asks what to do with modified documents before an action
// that would close or replace them while background autosave is turned off.
type unsavedPrompt struct {
	open    bool
	docs    []*document
	proceed func()
}

func (a *App) autosaveEnabled() bool {
	return a.prefs == nil || !a.prefs.NoAutosave
}

func (a *App) toggleAutosave() {
	a.prefs.NoAutosave = !a.prefs.NoAutosave
	a.savePrefs()
}

// saveNow explicitly saves resident documents (⌘S or the command bar).
func (a *App) saveNow() {
	a.flush()
}

// discardEdits drops in-memory edits on d, restoring what is on disk without
// touching the file.
func (a *App) discardEdits(d *document) {
	if d == nil {
		return
	}
	d.waitAsyncSave()
	clean := a.openDoc(d.space, d.rel, d.diskText, d.source)
	if d.isWhiteboard() && clean.isWhiteboard() {
		clean.board.PreserveViewport(d.board)
	} else if d.isDatabase() && clean.isDatabase() {
		if v := d.dbView.Store.Database().ActiveView; v != "" {
			clean.dbView.SetActiveView(v)
		}
	} else {
		clean.ed.Scroll = d.ed.Scroll
		if d.source {
			clean.previewScroll = d.previewScroll
		}
	}
	a.replaceReferences(d, clean)
	d.close()
}

func (a *App) discardCurrentEdits() {
	if a.doc == nil || !a.doc.hasUnsavedChanges() {
		return
	}
	a.discardEdits(a.doc)
}

func (a *App) flushDocs(docs []*document) bool {
	for _, d := range docs {
		if d == nil {
			continue
		}
		ok := false
		a.withDocument(d, func() { ok = a.flushCurrent() })
		if !ok {
			a.showSaveFailure(d)
			return false
		}
	}
	return true
}

// confirmLeaveDocs flushes immediately when autosave is enabled, or opens the
// Save / Don't Save / Cancel dialog when autosave is disabled and any of docs
// has unsaved edits.
func (a *App) confirmLeaveDocs(docs []*document, proceed func()) bool {
	if a.autosaveEnabled() {
		return a.flush()
	}
	var dirty []*document
	seen := make(map[*document]bool, len(docs))
	for _, d := range docs {
		if d != nil && !seen[d] && d.loadErr == nil && d.hasUnsavedChanges() {
			seen[d] = true
			dirty = append(dirty, d)
		}
	}
	if len(dirty) == 0 {
		return true
	}
	a.modelChanged()
	a.unsaved = unsavedPrompt{
		open:    true,
		docs:    dirty,
		proceed: proceed,
	}
	return false
}

// confirmNavigation keeps a link in its original pane if a save decision
// postpones opening or creating its destination.
func (a *App) confirmNavigation(proceed func()) bool {
	if a.paneNavigation && a.split != nil {
		pane := a.split.panes[a.split.active]
		return a.confirmLeaveDocs(a.leavingCurrentDoc(), func() {
			if a.split != nil && slices.Contains(a.split.panes, pane) {
				a.navigateInPane(pane.doc, proceed)
			}
		})
	}
	return a.confirmLeaveDocs(a.leavingCurrentDoc(), proceed)
}

// leavingCurrentDoc returns the currently shown document if navigating away in
// place would retire it from memory (unpinned and not held by a split group).
func (a *App) leavingCurrentDoc() []*document {
	d := a.doc
	if d == nil || d.loadErr != nil || !d.hasUnsavedChanges() {
		return nil
	}
	if inPins(d.space, d.rel) {
		return nil
	}
	if a.split != nil && !a.paneNavigation {
		return nil
	}
	return []*document{d}
}

func (a *App) unsavedPromptView() {
	if !a.unsaved.open || len(a.unsaved.docs) == 0 {
		return
	}
	docs := a.unsaved.docs
	proceed := a.unsaved.proceed
	title := fmt.Sprintf(i18n.T("保存对「%s」的修改吗？"), docs[0].title())
	if len(docs) > 1 {
		title = fmt.Sprintf(i18n.T("保存对「%s」等 %d 篇文档的修改吗？"), docs[0].title(), len(docs))
	}
	a.spaceModal("unsaved-prompt", &a.unsaved.open, func(t *ui.Theme) {
		body := ui.Column().Key("unsaved-body").Style(s.Width(390), s.Gap(14))
		if a.cfg.Phone {
			size := ui.Current().Size()
			body.Style(s.Width(s.Fill), s.MaxWidth(func() float32 { return min(390, max(0, size.Get().Width-82)) }))
		}
		body.Children(func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text(title).Style(s.FontSize(16), s.FontWeight(600))
				ui.Text(i18n.T("已关闭自动保存，如果不保存，未保存的修改将会丢失。")).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(t.TextMuted))
			})
			actions := ui.Row().Style(s.Gap(8), s.Align(s.Center))
			if a.cfg.Phone {
				actions.Style(s.Wrap(true))
			}
			actions.Children(func() {
				discardBtn := a.button("discard", i18n.T("不保存"), sbtnSecondary, false).OnClick(func() {
					a.unsaved = unsavedPrompt{}
					for _, d := range docs {
						a.discardEdits(d)
					}
					if proceed != nil {
						proceed()
					}
				})
				if !a.cfg.Phone {
					ui.Spacer()
				}
				cancelBtn := a.button("cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
					a.unsaved = unsavedPrompt{}
				})
				saveBtn := a.button("save", i18n.T("保存"), sbtnPrimary, false).OnClick(func() {
					a.unsaved = unsavedPrompt{}
					if a.flushDocs(docs) && proceed != nil {
						proceed()
					}
				})
				if a.cfg.Phone {
					discardBtn.Style(s.MinHeight(44))
					cancelBtn.Style(s.MinHeight(44))
					saveBtn.Style(s.MinHeight(44))
				}
			})
		})
	})
}

func (a *App) retryCloseMain(w mainWindow, goos string, quitting bool) {
	if quitting && a.win != nil {
		mygo.App.Quit()
		return
	}
	if a.win != nil {
		a.win.Close()
		return
	}
	a.quitting = quitting
	a.closeMain(w, goos)
}
