package app

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// OpenViewMode selects the Markdown editor mode when opening a document from
// desktop launch arguments or CLI/control commands.
type OpenViewMode string

const (
	OpenModeDefault OpenViewMode = ""
	OpenModeRich    OpenViewMode = "rich"
	OpenModeSource  OpenViewMode = "source"
	OpenModeSplit   OpenViewMode = "split"
)

// ParseOpenViewMode parses a launch/CLI view mode value (rich, source, split
// and common aliases). An empty string means default behavior.
func ParseOpenViewMode(raw string) (OpenViewMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return OpenModeDefault, true
	case "rich", "wysiwyg", "editor":
		return OpenModeRich, true
	case "source", "raw", "code", "markdown", "md":
		return OpenModeSource, true
	case "split", "preview", "split-preview", "source-split", "side-by-side":
		return OpenModeSplit, true
	default:
		return OpenModeDefault, false
	}
}

type launchRequest struct {
	files       []string
	mode        OpenViewMode
	invalidMode string
}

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

// applyDocumentOpenMode switches an editable Markdown document to the requested
// launch/CLI view mode without overwriting the user's persisted SourceSplit or
// MindMapOpen preferences.
func (a *App) applyDocumentOpenMode(d *document, mode OpenViewMode) bool {
	if d == nil || mode == OpenModeDefault || d.loadErr != nil ||
		d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
		return false
	}
	if d.mindMap != nil {
		d.mindMap = nil
	}
	switch mode {
	case OpenModeRich:
		if d.source {
			d.toggleMode()
		}
	case OpenModeSource:
		if !d.source {
			d.toggleMode()
		}
		if d.sourceSplit {
			d.sourceSplit = false
			if d.previewScroll.native != nil {
				d.previewScroll.native.Set(d.previewScroll.Y() <= 0.5)
			}
			d.flushSourcePreviewEdits(true)
			d.releaseSourcePreview()
		}
	case OpenModeSplit:
		if !d.source {
			d.toggleMode()
		}
		if !d.sourceSplit {
			d.sourceSplit = true
			if d.previewScroll.native != nil {
				d.previewScroll.native.Set(d.previewScroll.Y() <= 0.5)
			}
			d.sourcePreviewLine = 0
			d.sourcePreviewCaret = -1
			d.sourcePreviewBlock = ""
			d.sourceActiveSide = sourceSideCode
			d.sourceClickPending = false
			d.previewClickPending = false
		}
	default:
		return false
	}
	a.modelChanged()
	return true
}

func (a *App) openSystemFileWithMode(file string, mode OpenViewMode) bool {
	if mode == OpenModeDefault {
		return a.openSystemFile(file)
	}
	return a.openSystemFile(file, func(d *document) {
		a.applyDocumentOpenMode(d, mode)
	})
}

func (a *App) applyLaunchRequest(req launchRequest, onOpened func(string)) bool {
	if req.invalidMode != "" {
		a.notify("不支持的打开模式：%s（支持 rich、source、split）", req.invalidMode)
	}
	if len(req.files) > 0 {
		opened := false
		for _, file := range req.files {
			if a.openSystemFileWithMode(file, req.mode) {
				opened = true
				if onOpened != nil {
					onOpened(file)
				}
			}
		}
		return opened
	}
	if req.mode != OpenModeDefault && a.doc != nil {
		a.focus = false
		if a.library.open {
			a.library.open, a.library.frames = false, 0
		}
		return a.applyDocumentOpenMode(a.doc, req.mode)
	}
	return false
}

// documentArguments accepts arguments without argv[0], as MyGo forwards them.
func documentArguments(args []string, workingDir string) []string {
	return parseLaunchArgs(args, workingDir).files
}

// parseLaunchArgs parses desktop launch arguments (without argv[0]), extracting
// optional Markdown open mode flags (--mode=rich|source|split, --rich, --source,
// --split, --preview, single-dash equivalents) alongside document/folder paths.
func parseLaunchArgs(args []string, workingDir string) launchRequest {
	var req launchRequest
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !endOfFlags {
			if arg == "--" {
				endOfFlags = true
				continue
			}
			lower := strings.ToLower(arg)
			switch lower {
			case "--rich", "-rich":
				req.mode, req.invalidMode = OpenModeRich, ""
				continue
			case "--source", "-source":
				req.mode, req.invalidMode = OpenModeSource, ""
				continue
			case "--split", "-split", "--preview", "-preview":
				req.mode, req.invalidMode = OpenModeSplit, ""
				continue
			case "--mode", "-mode":
				if i+1 < len(args) {
					next := args[i+1]
					// A recognised mode name always wins, even when the working
					// directory happens to contain a folder with the same name
					// (source/, code/, md/ …). Only an unrecognised value is
					// checked against the file system, so that a missing value
					// does not swallow the document path that follows it.
					if m, ok := ParseOpenViewMode(next); ok && m != OpenModeDefault {
						i++
						req.mode, req.invalidMode = m, ""
						continue
					}
					if !strings.HasPrefix(next, "-") && !isDocumentOrDirArg(next, workingDir) {
						i++
						req.invalidMode = next
						continue
					}
				}
				req.invalidMode = "(empty)"
				continue
			}
			if strings.HasPrefix(lower, "--mode=") || strings.HasPrefix(lower, "-mode=") {
				_, val, _ := strings.Cut(arg, "=")
				if m, ok := ParseOpenViewMode(val); ok && m != OpenModeDefault {
					req.mode, req.invalidMode = m, ""
				} else {
					if strings.TrimSpace(val) == "" {
						val = "(empty)"
					}
					req.invalidMode = val
				}
				continue
			}
			if strings.HasPrefix(arg, "-") {
				continue
			}
		}
		if cand, ok := resolveLaunchPath(arg, workingDir); ok {
			req.files = append(req.files, cand)
		}
	}
	return req
}

func isDocumentOrDirArg(arg, workingDir string) bool {
	_, ok := resolveLaunchPath(arg, workingDir)
	return ok
}

func resolveLaunchPath(arg, workingDir string) (string, bool) {
	cand := arg
	if strings.HasPrefix(strings.ToLower(cand), "file://") {
		if u, err := url.Parse(cand); err == nil && strings.EqualFold(u.Scheme, "file") {
			p := filepath.FromSlash(u.Path)
			if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '\\' && p[2] == ':' {
				p = p[1:]
			}
			cand = p
		}
	}
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(workingDir, cand)
	}
	isDir := false
	if info, err := os.Stat(cand); err == nil && info.IsDir() {
		isDir = true
	}
	if !vault.IsDocument(cand) && !isDir {
		return "", false
	}
	return cand, true
}
