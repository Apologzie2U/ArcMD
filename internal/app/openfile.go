package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// openSystemFile handles file associations and command-line documents. The
// deepest existing folder space wins. External files share one collection;
// opening a Markdown file never converts it or copies the user's document.
// shown, when given, is passed on to openAnywhere.
func (a *App) openSystemFile(file string, shown ...func(*document)) bool {
	return a.openFileFromFolder(file, nil, shown...)
}

func (a *App) openFileFromFolder(file string, folder *externalFolderView, shown ...func(*document)) bool {
	full, err := filepath.Abs(file)
	if err == nil {
		full, err = filepath.EvalSymlinks(full)
	}
	if err != nil {
		a.notify("无法打开文件。%v", err)
		return false
	}
	info, err := os.Stat(full)
	if err != nil {
		a.notify("不支持打开此文件类型：%s", filepath.Base(full))
		return false
	}
	if info.IsDir() {
		if !a.flush() {
			return false
		}
		return a.openFolderPathAsSpace(full)
	}
	if !info.Mode().IsRegular() || !vault.IsDocument(full) {
		a.notify("不支持打开此文件类型：%s", filepath.Base(full))
		return false
	}
	if !a.confirmNavigation(func() { a.openFileFromFolder(file, folder, shown...) }) {
		return false
	}
	target, rel := a.folderSpaceForFile(full)
	if target == nil {
		target, err = a.ensureExternalSpace(!a.rememberExternal())
		if err != nil {
			a.notify("无法打开文件。%v", err)
			return false
		}
		rel = a.registerExternalFile(target, full)
		delete(a.pageTrees, target.ID)
		if a.state.ActiveSpace() == target {
			a.refreshTree()
		}
		a.saveState()
	}
	if !a.showSystemDocument(target, rel, shown...) {
		return false
	}
	if a.prefs != nil && a.prefs.ExternalSiblingFolder && target.IsExternal() {
		if folder == nil || a.externalFolder != folder {
			a.showExternalFolder(filepath.Dir(full))
		}
	} else {
		a.closeExternalFolder()
	}
	return true
}

// folderSpaceForFile locates a canonical file in the deepest folder space.
func (a *App) folderSpaceForFile(full string) (*space.Space, string) {
	var target *space.Space
	var rel string
	depth := -1
	for _, sp := range a.state.Spaces {
		if sp.IsExternal() {
			continue
		}
		root, err := filepath.EvalSymlinks(sp.Root)
		if err != nil {
			continue
		}
		r, err := filepath.Rel(root, full)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
			continue
		}
		if len(root) > depth {
			target, rel, depth = sp, filepath.ToSlash(r), len(root)
		}
	}
	return target, rel
}

// showSystemDocument leaves the library once the user's file is open.
func (a *App) showSystemDocument(target *space.Space, rel string, shown ...func(*document)) bool {
	if !a.openAnywhere(target.ID, rel, shown...) {
		return false
	}
	a.focus = false
	if a.library.open {
		a.library.open, a.library.frames = false, 0
	}
	return true
}

// documentArguments accepts arguments without argv[0], as MyGo forwards them.
func documentArguments(args []string, workingDir string) []string {
	var files []string
	for _, file := range args {
		cand := file
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(workingDir, cand)
		}
		isDir := false
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			isDir = true
		}
		if !vault.IsDocument(file) && !isDir {
			continue
		}
		files = append(files, cand)
	}
	return files
}
