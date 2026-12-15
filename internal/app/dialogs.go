package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
)

// spaceForm holds a new space draft or one existing space property being edited.
type spaceForm struct {
	open    bool
	id      string // "" for a new space
	edit    string // "theme", "icon", or "name" for an existing space
	focused bool   // the inline name field has received focus
	name    string
	icon    string
	// symbol is the Lucide name of the space's glyph; it wins over icon.
	symbol string
	root   string // "" for the default folder of a new space
	// theme is the look being edited, which the window previews for an
	// existing space until the dialog closes.
	theme             space.Theme
	initialColors     []string
	initialAppearance string
	// page is the page of preset colors shown; knob is the key color being
	// dragged on the wheel, -1 for none.
	page int
	knob int
	// cardOpen shows the theme card beside the sidebar; iconsOpen shows the
	// icon picker.
	cardOpen, iconsOpen    bool
	externalHistory        bool
	externalHistoryTouched bool
	folderInfo             draftFolderInfo
	picker                 iconPickerState
}

// syncTimeGradient clears TimeGradient once the form's colors or appearance
// depart from what the space opened with, so explicit user or test edits
// override the default time-of-day gradient.
func (f *spaceForm) syncTimeGradient() {
	if !f.theme.TimeGradient {
		return
	}
	if !slices.Equal(f.theme.Colors, f.initialColors) || f.theme.Appearance != f.initialAppearance {
		f.theme.TimeGradient = false
	}
}

// newSpaceForm starts a new space in the sidebar, as Arc does: the sidebar
// shows the draft with its name field, the theme card opens beside it and
// the window takes the draft's look until it is made or given up.
func (a *App) newSpaceForm() {
	defer a.modelChanged()
	a.finishSpaceEdit()
	n := len(a.state.Spaces)
	th := space.NewTheme(n)
	a.spaceForm = spaceForm{
		open:              true,
		icon:              space.Icons[n%len(space.Icons)],
		theme:             th,
		initialColors:     slices.Clone(th.Colors),
		initialAppearance: th.Appearance,
		knob:              -1,
		cardOpen:          true,
	}
	a.spaceForm.page = max(0, space.PageOf(a.spaceForm.theme.Colors))
	a.revealSidebar()
}

// editSpace opens only the theme card, leaving the sidebar in place.
func (a *App) editSpace(s *space.Space) {
	a.editSpaceProperty(s, "theme")
}

// editSpaceProperty opens the appropriate anchored editor after switching
// to its space. A failed switch must not edit the space left behind.
func (a *App) editSpaceProperty(s *space.Space, property string) {
	defer a.modelChanged()
	if s.IsExternal() && property == "name" {
		return
	}
	a.finishSpaceEdit()
	if a.state.ActiveSpace() != s {
		a.switchSpace(s.ID)
		if a.state.ActiveSpace() != s {
			return // the open document could not be saved
		}
	}
	th := space.ThemeOf(s)
	a.spaceForm = spaceForm{
		open:              true,
		id:                s.ID,
		edit:              property,
		name:              s.Name,
		icon:              s.Icon,
		symbol:            s.Symbol,
		root:              s.Root,
		theme:             th,
		initialColors:     slices.Clone(th.Colors),
		initialAppearance: th.Appearance,
		knob:              -1,
		cardOpen:          property == "theme",
	}
	a.spaceForm.page = max(0, space.PageOf(th.Colors))
	if property == "icon" {
		a.spaceForm.openIconPicker()
	}
	a.revealSidebar()
}

// finishSpaceEdit keeps a theme preview or nonempty inline name before
// leaving its editor. An unchosen icon and a new draft are discarded.
func (a *App) finishSpaceEdit() {
	f := &a.spaceForm
	// The theme card the tour shows is its own: nothing of it is kept.
	if f.open && f.id != "" && (f.edit == "theme" || f.edit == "name") && !a.tour.themeHeld {
		a.submitSpace()
	}
	a.cancelSpaceForm()
}

// revealSidebar docks the sidebar, where the space form is.
func (a *App) revealSidebar() {
	a.setSidebarHidden(false)
	a.narrowShown = true
	a.focus = false
	a.clearLibraryState()
	a.peek = false
}

// submitSpace makes or updates the space the form describes.
func (a *App) submitSpace() {
	defer a.modelChanged()
	f := &a.spaceForm
	name := strings.TrimSpace(f.name)
	if name == "" {
		return
	}
	if f.id != "" && a.state.Get(f.id) == nil {
		// The space this form was editing is gone (for example the external
		// space was cleared and hidden). Never register its metadata folder as
		// a new ordinary space.
		a.cancelSpaceForm()
		return
	}
	icon := strings.TrimSpace(f.icon)
	if s := a.state.Get(f.id); s != nil {
		switch f.edit {
		case "name":
			s.Name = name
		case "icon":
			s.SetIcon(icon, f.symbol)
		case "theme":
			f.syncTimeGradient()
			s.SetTheme(f.theme)
		}
		f.open = false
		a.saveState()
		return
	}
	root := f.root
	if root == "" {
		root = a.defaultRoot(name)
	}
	if existing := a.findSpaceByRoot(root); existing != nil {
		a.cancelSpaceForm()
		a.switchSpace(existing.ID)
		a.notify("已切换到空间「%s」。", existing.Name)
		return
	}
	var dirExisted, dirEmpty bool
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		dirExisted = true
		if entries, rerr := os.ReadDir(root); rerr == nil {
			dirEmpty = len(entries) == 0
		}
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		a.notify("创建文件夹 %s 失败。%v", root, err)
		return
	}
	s := a.state.Add(name, root)
	s.SetIcon(icon, f.symbol)
	s.SetTheme(f.theme)
	s.ExternalHistory = f.externalHistory
	// Only freshly created spaces (or empty folders under ArcMD's default spaces
	// root) start with a welcome page; existing local/shared folders stay clean.
	if !dirExisted || (dirEmpty && a.isManagedSpaceRoot(root)) {
		if docs, err := vault.List(root); err == nil && len(docs) == 0 {
			if starter := starterFile(); a.writeStarter(root, starter) == nil {
				s.LastOpen = starter
			}
		}
	}
	f.open = false
	a.saveState()
	a.switchSpace(s.ID)
}

// regularSpaceCount counts the spaces that own a folder. The built-in external
// collection does not count when deciding whether the last ordinary space may
// be removed or hidden: ArcMD must always keep at least one real Space.
func (a *App) regularSpaceCount() int {
	n := 0
	for _, s := range a.state.Spaces {
		if s != nil && !s.IsExternal() {
			n++
		}
	}
	return n
}

// removeSpace takes a space out of ArcMD; its folder stays on disk.
func (a *App) removeSpace(id string) {
	sp := a.state.Get(id)
	if sp == nil || sp.IsExternal() || a.regularSpaceCount() < 2 {
		return
	}
	var spaceDocs []*document
	for _, d := range a.residentDocuments() {
		if d.space.ID == id || a.spaceSessionContains(id, d) {
			spaceDocs = append(spaceDocs, d)
		}
	}
	if !a.confirmLeaveDocs(spaceDocs, func() { a.removeSpace(id) }) {
		return
	}
	hadCloudBinding, _ := a.forgetCloudSyncSpace(id)
	a.detachSpace(sp)
	if a.cfg.ConfigDir != "" {
		_ = os.RemoveAll(filepath.Join(a.cfg.ConfigDir, "history", id))
	}
	if hadCloudBinding {
		a.notify("已移除本地空间「%s」，云端备份仍保留，可在云同步设置中重新拉取。", sp.Name)
	}
}

// A space can display another space's favorite or its documents in a split.
func (a *App) spaceSessionContains(id string, d *document) bool {
	if d == nil {
		return false
	}
	if a.state.Active == id && a.doc == d {
		return true
	}
	session := a.sessions[id]
	if session == nil {
		return false
	}
	if session.doc == d {
		return true
	}
	if session.split != nil {
		for _, pane := range session.split.panes {
			if pane.doc == d {
				return true
			}
		}
	}
	return false
}

// detachSpace removes a confirmed space and restores the fallback view if it
// was active. Callers handle cloud bindings and decide whether to keep history.
func (a *App) detachSpace(sp *space.Space) {
	wasActive := a.state.Active == sp.ID
	restoreView := wasActive || a.doc != nil && a.doc.space.ID == sp.ID
	docs := a.residentDocuments()
	if wasActive {
		a.suspendSplit()
		a.doc = nil
	}
	a.releasePDFHandles(sp, "")
	for _, d := range docs {
		if d.space.ID == sp.ID {
			a.replaceReferences(d, nil)
		}
	}
	if a.state.Remove(sp.ID) != nil {
		return
	}
	a.invalidateConflictsCache()
	a.forgetCopiedSpace(sp.ID)
	a.forgetSpaceReadingPositions(sp.ID)
	delete(a.sessions, sp.ID)
	delete(a.pageTrees, sp.ID)
	a.retireClosedDocuments(docs...)
	a.saveState()
	if a.settingsOpen && a.settingsTab == tabSpaces {
		a.refreshSettingsSpacesCache()
	}
	a.refreshTree()
	if active := a.state.ActiveSpace(); active != nil && restoreView {
		a.ensureSplitRestored(active)
		a.restoreSpaceSession(active)
	}
}

// setDraftFolder assigns the chosen directory to the new-space draft, inspects
// it for existing spaces/documents, and fills an empty space name with the
// folder's base name.
func (a *App) setDraftFolder(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	clean := filepath.Clean(dir)
	defer a.modelChanged()
	a.spaceForm.root = clean
	a.spaceForm.folderInfo = a.inspectDraftFolder(clean)
	if !a.spaceForm.externalHistoryTouched {
		a.spaceForm.externalHistory = !a.isManagedSpaceRoot(clean)
	}
	if strings.TrimSpace(a.spaceForm.name) == "" {
		base := filepath.Base(clean)
		if base != "" && base != "." && base != ".." && base != "/" && base != string(filepath.Separator) && base != filepath.VolumeName(clean) {
			a.spaceForm.name = base
		}
	}
}

// chooseFolder asks for the new space's folder, off the main thread as
// the dialog blocks.
func (a *App) chooseFolder() {
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("选择空间文件夹"), Directory: true})
		if err != nil || len(paths) == 0 {
			return
		}
		chosen := paths[0]
		win.Update(func() { a.setDraftFolder(chosen) })
	}()
}

// openFolderAsSpace asks for an existing local folder and opens the new-space
// draft prefilled with its path and name.
func (a *App) openFolderAsSpace() {
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: i18n.T("打开文件夹作为空间…"), Directory: true})
		if err != nil || len(paths) == 0 {
			return
		}
		chosen := paths[0]
		win.Update(func() { a.openFolderPathAsSpace(chosen) })
	}()
}

func revealDir(dir string) { mygo.Shell.OpenPath(dir) }
