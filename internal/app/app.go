// Package app is ArcMD's interface: one native window, drawn by MyGo's
// package ui, in the manner of Arc and Zen — a sidebar of the active
// space's pinned documents and folders over the window's tinted material,
// a toolbar with the document's address, the document in a rounded card,
// a command bar, and the spaces at the sidebar's foot.
//
// The package holds state and draws it; files, spaces, plugins and the
// Markdown editing engine live in their own packages.
package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agentmcp"
	"github.com/Ciao1019/ArcMD/internal/cards"
	"github.com/Ciao1019/ArcMD/internal/clipper"
	"github.com/Ciao1019/ArcMD/internal/comments"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/plugin"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/egoist/mygo/ui"
)

// Version is ArcMD's version, which plugins' engines are checked against.
const Version = "0.9.4"

// Config says where ArcMD keeps its files.
type Config struct {
	// ConfigDir holds spaces.json and the plugins folder.
	ConfigDir string
	// DocumentsDir is where the folders of new spaces go by default.
	DocumentsDir string
	// LegacyDocumentsDir, when set, is the previous default spaces folder
	// (~/Documents/ArcMD). On startup, non-external spaces still rooted inside
	// it are migrated into DocumentsDir.
	LegacyDocumentsDir string
	// StartupGuard, when true, writes a sentinel while restoring startup
	// documents and clears it once the first frame completes so a crash during
	// restore does not trap subsequent launches in a crash loop.
	StartupGuard bool
	// Phone uses the touch shell and its local onboarding instead of desktop services.
	Phone bool
}

// DefaultConfig returns the user's usual places: the system's
// configuration folder and ~/.arcmd/spaces.
func DefaultConfig() (Config, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return Config{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, err
	}
	return Config{
		ConfigDir:          filepath.Join(cfg, "ArcMD"),
		DocumentsDir:       filepath.Join(home, ".arcmd", "spaces"),
		LegacyDocumentsDir: filepath.Join(home, "Documents", "ArcMD"),
	}, nil
}

// place is a document of a space, a step of the navigation history.
type place struct{ space, rel string }

// spaceSession keeps each space's last editor and sidebar scroll position
// while the window is open. The Markdown file remains authoritative.
type spaceSession struct {
	morphDrafts [homeActCount]homeMorphDraft
	// doc is the document the space showed when it was left: its own, or
	// a favorite of another space, which it shows again on coming back.
	doc           *document
	tree          uistate.ScrollPosition
	stickyNewDoc  bool
	split         *splitGroup
	splitShown    bool
	splitDeferred bool
}

// App is ArcMD's state.
type App struct {
	tourAnchors map[string]ui.Element
	// bookmarkGen counts changes to the bookmarks, which documents resolve
	// again (bookmarks.go).
	bookmarkGen uint64

	// Knowledge cards index, modal/picker state, and virtual image holders (cards.go).
	cardIndex   *cards.Index
	cardGen     uint64
	cardUI      cardLibraryState
	cardModal   cardModalState
	cardPicker  cardPickerState
	cardImgDocs map[string]*document

	cfg                 Config
	startupPending      string
	win                 *mygo.Window
	testCaptionWindow   captionWindow
	tray                *mygo.Tray
	trayFailed          bool
	quitting            bool
	hideAfterFullScreen bool
	store               *space.Store
	state               *space.State
	plugins             *plugin.Manager
	pluginsUI           pluginState

	installed     []*plugin.Installed
	brokenPlugins []plugin.Broken

	// tree and docs are the folders and documents of treeFor, the space
	// they were read for; docs lists the documents in tree order.
	tree    []*vault.Node
	docs    []*vault.Node
	treeFor string
	treeErr error

	doc             *document
	movingDoc       *document
	wbCache         map[string]cachedWhiteboard
	noteCache       map[string]cachedNoteSource
	noteResolved    map[noteResolveKey]resolvedNoteTarget
	noteRevision    uint64
	noteCacheClock  uint64
	wbOrder         []string
	wbLib           whiteboardLibState
	pdfCache        map[string]cachedPDFDoc
	pdfOrder        []string
	bookCache       map[string]cachedBookDoc
	bookOrder       []string
	htmlViews       map[htmlWebViewKey]*htmlWebViewHandle
	htmlViewOrder   []htmlWebViewKey
	makeHTMLWebView func(win *mygo.Window, fullPath string, rev uint64, anchor string, scrollToContainer bool) editor.HTMLWebView
	// split owns the visible panes; doc and history follow its focused pane.
	split           *splitGroup
	paneNavigation  bool
	documentContext int
	splitResizing   bool
	dockSliding     bool
	sessions        map[string]*spaceSession
	// openDocs are the pinned documents kept open behind the one shown,
	// and bounce the row springing from a close (opendocs.go).
	openDocs map[place]*document
	bounce   bounce
	// overClose is the row whose minus is under the pointer this frame,
	// overClosed the one the frame before; it shows no preview.
	overClose, overClosed place
	spaceScroll           uistate.ScrollPosition
	// imgResolved caches where image URLs resolved, keyed by document and
	// URL, so a missing picture does not walk the attachment folder every
	// frame; dropped whenever files change.
	imgResolved map[imageKey]resolvedImage
	imgRefGen   uint64
	imgRefCache map[string]cachedImageRefCount
	// selfWrites remembers the files ArcMD just wrote, so its own asset
	// writes do not trigger attachment relinking.
	selfWrites map[string]time.Time
	// attachmentRelinks keeps at most one background scan per space active.
	attachmentRelinks map[string]*attachmentRelink
	// history is the documents shown, as a browser's; at is the one
	// shown now.
	history []place
	at      int

	// sidebarHidden folds the sidebar away with ⌘\; it peeks out
	// over the content while the pointer is at the window's edge.
	sidebarHidden bool
	sidebarResize sidebarResize
	// windowWidth is the last known window width, so layout can clamp the
	// sidebar outside a view callback without calling ui.Current.
	windowWidth float32
	// dockWidth is the sidebar column's animated width. A drag jumps it
	// so the edge follows the pointer instead of easing over the fold.
	dockWidth *ui.Animated
	peek      bool
	peekLeave time.Time
	peekMenus int // mounted root menus in the floating sidebar
	// renaming is the path of the file or folder whose name is being
	// edited in the sidebar, and newName the name typed.
	renaming      string
	newName       string
	renameFocused bool
	// renameSpace is the ID of the space holding the item being renamed.
	renameSpace string
	// openAfterRename opens a freshly duplicated document once its inline
	// rename is confirmed with Enter (copy.go).
	openAfterRename string
	// pendingDupUndo defers a duplicated item's Undo toast until its inline
	// rename finishes so the toast shows the final name with a fresh timeout.
	pendingDupUndo *place
	// picks are the sidebar rows picked with Cmd/Shift-click in picksSpace,
	// and pickAnchor where the next Shift-click range starts (multiselect.go).
	picks      map[string]bool
	picksSpace string
	pickAnchor string
	// copied holds the sidebar items copied for pasting, and recentCopies
	// keeps live paths for paste/duplicate undo toasts (copy.go).
	copied       []place
	recentCopies []*place

	palette  palette
	newModal newModalState
	home     spaceHomeState
	// qa is the panel of questions about the space (qa.go).
	qa qaState
	// rightPanelShown is the animated width of whichever right-side dock (QA or comments) is visible.
	rightPanelShown float32
	lastRightPanel  uint8
	// pager is the strip of spaces the sidebar pages along (spaceswitch.go),
	// and pageTrees the folders of the spaces it shows beside the active
	// one; now and reduceMotion are this frame's clock and the system's
	// wish for less motion.
	pager        pager
	pageTrees    map[string]pageTree
	now          time.Time
	reduceMotion bool
	// listDrop is where the file or folder dragged over the sidebar's list
	// would land (treedrag.go), and favDrop the slot the favorites hold
	// open for one dragged over them (favorites.go).
	listDrop   *listDrop
	springOpen springOpen
	// spaceSpring is the space icon a drag rests on (crossspace.go);
	// carrying is the row seen dragged this frame and carried the one the
	// frame before, which outlive the row's element when its space pages
	// away.
	spaceSpring spaceSpring
	carrying    *dragged
	carried     *dragged
	// listDragging is whether something is dragged over the list, which
	// opens the empty pinned section's placeholder; dividerY is where the
	// line between the pinned and the rest was.
	listDragging bool
	listOver     sidebarDrag
	dividerY     float32
	rows         []rowFrame
	slot         slotState
	dragOffset   ui.Point // press within the sidebar row, after its indent
	dragPose     *ui.Signal[dragCardPose]
	dragGrab     dragGrab
	dragSettle   dragSettle
	fileDrop     fileDropState
	newDocPulse  time.Time
	favDrop      *favDrop
	favStripOver bool
	// preview is the card a folder or a document shows when the pointer
	// rests on it (preview.go).
	preview preview
	// overview shows every space at once, as Zen's.
	library        library
	spaceForm      spaceForm
	externalFolder *externalFolderView
	// settingsOpen shows the settings window on settingsTab.
	settingsOpen         bool
	settingsTab          string
	settingsSpaceOffline map[string]bool
	shortcutQuery        string
	moreMenuOpen         bool
	codeMaxHBuf          string
	imageMaxHBuf         string
	codeMaxHSynced       float32
	imageMaxHSynced      float32
	toolbarModal         customToolbarModal
	styleCfg             styleConfigState
	tagBadgeCache        tagBadgeCacheState
	// look is the window's look this frame, blending spaces while paging.
	// paperLook keeps the active space's unmixed colors for the document,
	// whose paperDark can also follow the Sun Cycle's time of day.
	look, paperLook spaceLook
	// docTheme is the system theme, before either space or paper styling.
	docTheme    *ui.Theme
	chromeTheme *ui.Theme
	paperDark   bool
	// pickFiles, when set, asks for pictures in place of the system's
	// dialog: tests answer it.
	pickFiles func(done func(paths []string))
	// pasteNow, when set, supplies the timestamp for pasted screenshot names.
	pasteNow func() time.Time
	// saveImageDialog and openExternal substitute for native dialogs/shells in tests.
	saveImageDialog func(defaultName string, done func(string))
	openExternal    func(target string)
	// revealFile substitutes for the platform file manager in image tests.
	revealFile func(path string)
	// notices are messages for the user, shown as toasts by the next frame.
	notices []string
	// deferredNotices are startup messages translated when rendered, after Run
	// applies the system's preferred language.
	deferredNotices []deferredNotice
	// undos are toasts that offer to undo a file operation (undo.go).
	undos []ui.Toast
	// replace is the find and replace across documents (replace.go).
	replace replaceState
	// tagRename is the window renaming a #tag everywhere (tags.go).
	tagRename tagRename
	// assetsNameModal edits a space's custom beside-document attachment folder name.
	assetsNameModal assetsDirNameModal
	// systemLanguage is the language the system prefers of those the
	// interface is written in; systemLanguages are the raw OS preferences
	// and setLocale synchronizes MyGo's built-in controls and menus.
	systemLanguage  string
	systemLanguages []string
	setLocale       func(string)
	// windows are the documents shown in windows of their own
	// (windows.go); newWindow, when set, makes them in tests.
	windows   []*docWindow
	newWindow func(title string, view func(), close func() bool) windowHandle
	// watchFiles follows a space's folder (watch.go), and watches are the
	// folders followed, by space ID.
	watchFiles        watchFunc
	watches           map[string]folderWatch
	pendingWatchAlive *atomic.Bool
	lastFocusSync     time.Time
	// search is the command bar's full-text search (search.go).
	search searchState
	// prefs are the preferences beyond the spaces (prefs.json); prefsBroken
	// keeps a file this ArcMD cannot read from being overwritten.
	prefStore   prefs.Store
	prefs       *prefs.Prefs
	prefsBroken bool
	// pageWidthBeforeFull remembers the last non-full page width so toggling
	// full width off returns to what the reader used before (pagewidth.go).
	pageWidthBeforeFull string
	// recording is the command whose new key the settings wait for.
	recording   string
	recordFocus bool
	// focus is focus mode; narrow whether the window is narrow enough to
	// fold the sidebar away, narrowShown whether it is shown anyway
	// (focus.go).
	focus, narrow, narrowReady, narrowShown bool
	unsaved                                 unsavedPrompt
	// versions is the history window (versions.go); bin keeps what was
	// deleted recently, which the library lists (trash.go).
	versions     versionsState
	gitChanges   gitChangesState
	mergeUI      threeWayMergeState
	cleanupModal attachmentCleanupModal
	bin          trashbin.Bin
	// printFile, when set, takes the PDF to print in place of the system's
	// viewer: tests answer it.
	services            *ui.Context
	mainCtx             *ui.Context
	pdfExport           *pdfExport
	imgExport           *imgExport
	docxExport          *docxExport
	writeImageClip      func(data []byte) error
	longImageMaxPartPx  int
	longImageBandHeight int
	printFile           func(path string)
	// trashFile, when set, moves a file to the trash in place of the
	// system: tests answer it.
	trashFile func(path string) error
	// trashFileResult, when set, moves a file to the trash and reports where
	// it landed inside the trash directory; tests use it to verify OS trash
	// cleanup on restore.
	trashFileResult func(path string) (string, error)
	// updates are the software updates (update.go).
	updates updateState
	// tour introduces the sidebar on the first run (tour.go).
	tour tour

	runAsync             func(func())
	remoteImages         remoteImageState
	navDir               int
	navAt                time.Time
	keyGen               uint64
	modelRevision        *ui.Signal[uint64]
	modelFrames          map[*ui.FrameLoop]bool
	sidebarRefocus       place
	sidebarRefocusClick  bool
	sidebarClickFocusEl  ui.Element
	sidebarRevision      uint64
	treeEpoch            uint64
	optionsRevision      uint64
	pageTreesGen         uint64
	favDragging          bool
	pointer              *ui.Signal[windowPointer]
	nextMaintenance      time.Time
	cancelMaintenance    func()
	heapTrim             heapTrim
	shortcutRevision     *ui.Signal[uint64]
	keysCacheGen         uint64
	keysCachePrefs       *prefs.Prefs
	keysCacheLen         int
	keysCacheValid       bool
	cachedEditorBindings map[string]editor.Combo
	cachedReserved       []editor.Combo
	cachedBookmarkKey    string

	dbPeek             dbPeekState
	pageDBCache        map[string]*pageDBEntry
	embedDBs           map[string]*embedDBEntry
	dbViewListCache    map[string]*sidebarDBMeta
	webClipModal       webClipModalState
	webClipMu          sync.Mutex
	webClipSess        *mygo.Session
	webClipFetch       func(context.Context, string) (clipper.WebClipPage, error)
	webClipImageClient *http.Client
	openWebClipLogin   func(string)
	dbThumbCache       map[string]cachedImage
	dbThumbOrder       []string
	dbViewRename       sidebarDBViewRename
	pagePropsExpanded  map[string]bool

	conflictsCache []persistedConflict
	conflictsValid bool
	docConflictGen uint64
	docConflict    docConflictSyncCache

	agentIPC           *agentIPCServer
	agentHomeDir       string
	agentSkillTargets  []agentmcp.SkillTarget
	agentBinCmd        string
	agentSkillsChecked bool
	clipperTargets     []clipper.BrowserTarget
	clipperChecked     bool
	clipperExtInput    string
	controlExec        func(func() (any, error)) (any, error)
	readingPos         map[place]readingPosition
	readingPosDirty    bool
	fonts              fontState
	pet                beaverPet
}

// trashItem moves the file or folder at p to the system's trash.
func (a *App) trashItem(p string) error {
	_, err := a.trashItemResult(p)
	return err
}

// trashItemResult moves the file or folder at p to the system's trash and
// returns the path where it landed inside the trash directory, when known.
func (a *App) trashItemResult(p string) (string, error) {
	if a.trashFileResult != nil {
		return a.trashFileResult(p)
	}
	if a.trashFile != nil {
		return "", a.trashFile(p)
	}
	if handled, err := trashIsolatedHome(p); handled {
		return "", err
	}
	trashPath, err := mygo.Shell.TrashItemResult(p)
	if errors.Is(err, errors.ErrUnsupported) {
		return "", mygo.Shell.TrashItem(p)
	}
	return trashPath, err
}

// New loads ArcMD's state, making the first space and its welcome
// document on the first run.
func New(cfg Config) (*App, error) {
	a := &App{
		cfg:        cfg,
		store:      space.NewStore(filepath.Join(cfg.ConfigDir, "spaces.json")),
		plugins:    plugin.NewManager(filepath.Join(cfg.ConfigDir, "plugins")),
		sessions:   make(map[string]*spaceSession),
		openDocs:   make(map[place]*document),
		readingPos: make(map[place]readingPosition),
		prefStore:  prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")},
		bin:        trashbin.Bin{Dir: filepath.Join(cfg.ConfigDir, "trash")},
		qa:         qaState{secrets: prefs.Secrets{Dir: filepath.Join(cfg.ConfigDir, "credentials")}},
		// The spaces fade in on coming back from the library, not at start.
		library: library{frames: 1},
	}
	if p, err := a.prefStore.Load(); err == nil {
		a.prefs = p
	} else {
		a.prefs, a.prefsBroken = &prefs.Prefs{Version: prefs.CurrentVersion}, true
		a.notify("读取偏好设置失败，本次使用默认设置且不会覆盖原文件。%v", err)
	}
	a.sidebarHidden = a.prefs.SidebarClosed
	a.systemLanguage = "zh-Hans"
	if cfg.Phone {
		a.systemLanguages = mygo.App.PreferredLanguages()
		a.systemLanguage = i18n.Pick(a.systemLanguages)
	}
	a.applyLanguage()
	a.loadImportedFonts()
	st, err := a.store.Load()
	if err != nil {
		return nil, err
	}
	a.state = st
	a.configureCommentTrash()
	a.migrateLegacySpaces()
	if p := a.searchCachePath(); p != "" {
		if ix, err := search.LoadCache(p); err == nil {
			a.search.index = ix
			// Loading hands the decoder many short-lived string buffers;
			// return them before the window starts allocating.
			debug.FreeOSMemory()
		}
	}
	if sp := st.Get(space.ExternalID); sp != nil {
		sp.Name = i18n.T("外部空间")
		sp.Root = filepath.Join(cfg.ConfigDir, "external")
		if err := os.MkdirAll(sp.Root, 0700); err != nil {
			return nil, err
		}
	}
	if len(st.Spaces) == 0 {
		if err := a.firstRun(); err != nil {
			return nil, err
		}
	}
	if !cfg.Phone {
		a.startUpdates()
	}
	a.initPlugins()
	a.reloadPlugins()
	a.syncTree()
	a.loadReadingPositions()
	skipRestore := false
	if guard := a.startupGuardPath(); guard != "" {
		if _, err := os.Stat(guard); err == nil {
			_ = os.Remove(guard)
			skipRestore = true
			if sp := a.state.ActiveSpace(); sp != nil {
				changed := false
				if sp.LastOpen != "" {
					sp.LastOpen = ""
					changed = true
				}
				if sp.Split != nil {
					sp.Split = nil
					changed = true
				}
				if changed {
					a.saveState()
				}
			}
			a.notifyDeferred("上次启动时恢复文档发生异常，已跳过自动恢复。")
		}
	}
	if !skipRestore {
		if sp := a.state.ActiveSpace(); sp != nil {
			hasSavedSplit := sp.Split != nil && len(sp.Split.Panes) >= 2 && len(sp.Split.Panes) <= splitLimit
			if guard := a.startupGuardPath(); guard != "" && (sp.LastOpen != "" || hasSavedSplit) {
				if err := os.MkdirAll(cfg.ConfigDir, 0o700); err == nil {
					if err := os.WriteFile(guard, []byte(sp.LastOpen), 0o600); err == nil {
						a.startupPending = guard
					}
				}
			}
			if hasSavedSplit && sp.Split.Shown {
				a.restoreSplits()
				if a.split == nil && sp.LastOpen != "" {
					a.open(sp.LastOpen)
				}
			} else {
				if sp.LastOpen != "" {
					a.open(sp.LastOpen)
				}
				a.restoreSplits()
			}
		} else {
			a.restoreSplits()
		}
	}
	// The tour shows until it was seen once. Preferences that cannot be
	// saved could not remember that, and would show it at every launch.
	if !cfg.Phone && !a.prefs.TourSeen && !a.prefsBroken {
		a.startTour()
	}
	return a, nil
}

// firstRun makes the Personal space with a welcome document.
func (a *App) firstRun() error {
	if a.cfg.Phone {
		return a.firstPhoneSpace()
	}
	root := filepath.Join(a.cfg.DocumentsDir, "Personal")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	sp := a.state.Add("Personal", root)
	if sp.Theme != nil {
		sp.Theme.TimeGradient = true
		sp.Theme.Intensity = 1
		sp.Theme.Noise = 1
	}
	if docs, _ := vault.List(root); len(docs) == 0 {
		if err := vault.Write(root, "Welcome.md", welcome); err != nil {
			return err
		}
		if err := vault.Write(root, "Journal/Ideas.md", ideas); err != nil {
			return err
		}
		sp.LastOpen = "Welcome.md"
		a.state.ToggleFavorite(sp.ID, "Welcome.md")
		sp.Expanded = []string{"Journal"}
	}
	return a.store.Save(a.state)
}

// AcquireSingleInstance takes the desktop single-instance lock before App
// initialization so a second launch exits immediately without racing on
// spaces.json or legacy space migration.
func AcquireSingleInstance(cfg Config) bool {
	mygo.App.SetPath(mygo.PathUserData, cfg.ConfigDir)
	return mygo.App.RequestSingleInstanceLock()
}

// Run opens the window and runs the app until it quits.
func (a *App) Run() error {
	mygo.App.SetPath(mygo.PathUserData, a.cfg.ConfigDir)
	// MyGo reopens crash.log in PathLogs when a packaged app starts.
	mygo.App.SetPath(mygo.PathLogs, a.cfg.ConfigDir)
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	a.styleCfg.portablePath = discoverPortableStylePathFor(a.cfg)
	wd, _ := os.Getwd()
	coldLaunch := parseLaunchArgs(os.Args[1:], wd)
	var pending []string
	var suppressBatches []*map[string]int
	normalizeOpenPath := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		p = filepath.Clean(p)
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}
		return p
	}
	addSuppressedFiles := func(files []string) *map[string]int {
		batch := make(map[string]int, len(files))
		for _, f := range files {
			if f == "" {
				continue
			}
			batch[normalizeOpenPath(f)]++
		}
		if len(batch) == 0 {
			return nil
		}
		bp := &batch
		suppressBatches = append(suppressBatches, bp)
		return bp
	}
	releaseSuppressedBatch := func(target *map[string]int) {
		for i, b := range suppressBatches {
			if b == target {
				suppressBatches = append(suppressBatches[:i], suppressBatches[i+1:]...)
				return
			}
		}
	}
	open := func(file string, mode OpenViewMode) {
		if a.openSystemFileWithMode(file, mode) {
			a.showMainWindow()
			_ = mygo.App.AddRecentDocument(file)
		}
	}
	applyLaunch := func(req launchRequest) {
		if a.applyLaunchRequest(req, func(file string) {
			a.showMainWindow()
			_ = mygo.App.AddRecentDocument(file)
		}) {
			a.showMainWindow()
		}
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
	})
	mygo.App.OnQuitCanceled(func() {
		a.quitting = false
	})
	mygo.App.OnWindowAllClosed(func() {
		if runtime.GOOS != "darwin" && a.tray == nil {
			mygo.App.Quit()
		}
	})
	if runtime.GOOS == "darwin" {
		// Standard macOS lifecycle: closing all windows with ⌘W or the red
		// button leaves ArcMD running in the Dock until ⌘Q.
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				a.showMainWindow()
			}
		})
	}
	mygo.App.OnOpenFile(func(file string) {
		if len(suppressBatches) > 0 {
			key := normalizeOpenPath(file)
			for _, bp := range suppressBatches {
				b := *bp
				if n := b[key]; n > 0 {
					if n == 1 {
						delete(b, key)
					} else {
						b[key] = n - 1
					}
					return
				}
			}
		}
		if a.win == nil {
			pending = append(pending, file)
			return
		}
		a.win.Update(func() { open(file, OpenModeDefault) })
	})
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		req := parseLaunchArgs(args, workingDir)
		if mygo.App.IsPackaged() && len(req.files) > 0 {
			// MyGo runs deliverArgs(msg.Args, msg.WorkingDir) synchronously
			// right after OnSecondInstance, which would re-fire OnOpenFile
			// without our parsed mode. Suppress only those forwarded paths and
			// drop the batch on the next main-loop turn.
			if batch := addSuppressedFiles(req.files); batch != nil {
				mygo.App.WhenReady(func() { releaseSuppressedBatch(batch) })
			}
		}
		if a.win == nil {
			coldLaunch.files = append(coldLaunch.files, req.files...)
			if req.mode != OpenModeDefault {
				coldLaunch.mode, coldLaunch.invalidMode = req.mode, ""
			} else if req.invalidMode != "" {
				coldLaunch.invalidMode = req.invalidMode
			}
		} else if len(req.files) > 0 || req.mode != OpenModeDefault || req.invalidMode != "" {
			a.win.Update(func() { applyLaunch(req) })
		}
		a.showMainWindow()
	})
	mygo.App.SetLanguages(i18n.Languages...)
	a.systemLanguages = mygo.App.PreferredLanguages()
	a.systemLanguage = i18n.Pick(a.systemLanguages)
	a.applyLanguage()
	mygo.App.WhenReady(func() {
		a.setLocale = mygo.App.SetLocale
		a.systemLanguages = mygo.App.PreferredLanguages()
		a.systemLanguage = i18n.Pick(a.systemLanguages)
		a.applyLanguage()
		windowItems := []*mygo.MenuItem{
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
		}
		if runtime.GOOS == "darwin" {
			windowItems = append([]*mygo.MenuItem{
				{Label: i18n.T("主窗口"), Accelerator: "CmdOrCtrl+Shift+0", Click: func(*mygo.MenuItem, *mygo.Window) {
					a.showMainWindow()
				}},
				mygo.Separator(),
			}, windowItems...)
			mygo.App.Dock.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
				{Label: i18n.T("主窗口"), Click: func(*mygo.MenuItem, *mygo.Window) {
					a.showMainWindow()
				}},
				{Label: i18n.T("新建文档"), Click: func(*mygo.MenuItem, *mygo.Window) {
					a.showMainWindow()
					if a.win != nil {
						a.win.Update(func() { a.newDoc(a.currentDir()) })
					}
				}},
			}))
		}
		windowItems = append(windowItems,
			mygo.Separator(),
			&mygo.MenuItem{Label: i18n.T("下一个空间"), Accelerator: "CmdOrCtrl+Alt+Right", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.showMainWindow()
				a.win.Update(func() { a.stepSpace(1) })
			}},
			&mygo.MenuItem{Label: i18n.T("上一个空间"), Accelerator: "CmdOrCtrl+Alt+Left", Click: func(*mygo.MenuItem, *mygo.Window) {
				a.showMainWindow()
				a.win.Update(func() { a.stepSpace(-1) })
			}},
			mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleFront},
		)
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			a.appMenu(),
			a.fileMenu(),
			{Role: mygo.RoleEditMenu},
			a.formatMenu(),
			a.viewMenu(),
			{Role: mygo.RoleWindow, Submenu: windowItems},
		}))
		a.watchFiles = a.watchFolder
		a.updates.svc, a.updates.async = mygoUpdates{}, true
		a.win = newAppWindow(mygo.WindowOptions{
			Title:                "ArcMD",
			Width:                1240,
			Height:               800,
			MinWidth:             640,
			MinHeight:            420,
			StateKey:             "main",
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 20},
			Vibrancy:             mygo.VibrancySidebar,
		}, a.View)
		a.win.OnFocus(func() { a.win.Update(a.onWindowFocus) })
		a.win.OnLeaveFullScreen(func() {
			if a.hideAfterFullScreen {
				a.hideAfterFullScreen = false
				if !a.quitting {
					a.win.Hide()
					a.refreshTrayMenu()
				}
			}
		})
		if mygo.App.IsPackaged() && len(coldLaunch.files) > 0 {
			// MyGo schedules launchArgs() via postMain right after WhenReady;
			// absorb its OnOpenFile echo for files already opened with coldLaunch.mode.
			if batch := addSuppressedFiles(coldLaunch.files); batch != nil {
				mygo.App.WhenReady(func() {
					mygo.App.WhenReady(func() {
						releaseSuppressedBatch(batch)
					})
				})
			}
		}
		if len(coldLaunch.files) > 0 || coldLaunch.mode != OpenModeDefault || coldLaunch.invalidMode != "" || len(pending) > 0 {
			req := coldLaunch
			coldLaunch = launchRequest{}
			extra := pending
			pending = nil
			a.win.Update(func() {
				applyLaunch(req)
				for _, file := range extra {
					open(file, OpenModeDefault)
				}
			})
		}
		// Index the documents now, on a goroutine, so that the first search
		// finds text at once.
		a.search.async = true
		a.refreshSearch()
		_ = a.startAgentIPC()
		a.win.OnClose(func(event *mygo.CloseEvent) {
			if !a.closeMain(a.win, runtime.GOOS) {
				event.PreventDefault()
			}
		})
		a.syncTray()
	})
	err := mygo.App.Run()
	a.clearStartupGuard()
	a.stopAgentIPC()
	a.destroyTray()
	return err
}

func (a *App) startupGuardPath() string {
	if !a.cfg.StartupGuard || a.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.ConfigDir, "startup.pending")
}

// clearStartupGuard removes the startup restoration sentinel once the first
// frame (or a clean shutdown) has completed without panicking.
func (a *App) clearStartupGuard() {
	if a.startupPending == "" {
		return
	}
	_ = os.Remove(a.startupPending)
	a.startupPending = ""
}

type mainWindow interface {
	Show()
	Hide()
	Focus()
	Restore()
	IsMinimized() bool
	IsFullScreen() bool
	SetFullScreen(bool)
}

func (a *App) showMainWindow() {
	if a.win != nil {
		a.showMain(a.win)
	}
}

func (a *App) showMain(w mainWindow) {
	if w == nil {
		return
	}
	a.hideAfterFullScreen = false
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
	a.refreshTrayMenu()
}

// hideMain flushes autosaved documents and hides the main window without
// tearing down background services (IPC, file watches, or plugins).
func (a *App) hideMain(w mainWindow) bool {
	if a.autosaveEnabled() {
		if !a.flush() {
			if w != nil {
				a.showMain(w)
			}
			return false
		}
	}
	a.finishSpaceEdit()
	if a.captureSplits() {
		a.saveState()
	}
	a.flushReadingPositions()
	if w != nil {
		if w.IsFullScreen() {
			a.hideAfterFullScreen = true
			w.SetFullScreen(false)
		} else {
			w.Hide()
		}
	}
	a.refreshTrayMenu()
	return false
}

// closeMain flushes unsaved state when the main window is asked to close. On
// macOS, or when close-to-tray is active on Linux/Windows, closing the main
// window hides it so the app stays running until an explicit Quit.
func (a *App) closeMain(w mainWindow, goos string) bool {
	if !a.quitting && a.closeToTrayFor(goos) {
		return a.hideMain(w)
	}
	if a.autosaveEnabled() {
		if !a.flush() {
			if w != nil {
				a.showMain(w)
			}
			return false
		}
	} else {
		quitting := a.quitting
		if !a.confirmLeaveDocs(a.residentDocuments(), func() { a.retryCloseMain(w, goos, quitting) }) {
			if w != nil {
				a.showMain(w)
			}
			return false
		}
	}
	a.finishSpaceEdit()
	if a.captureSplits() {
		a.saveState()
	}
	a.flushReadingPositions()
	a.cancelPDF()
	a.cancelLongImage()
	a.cancelDOCX()
	a.clearDBThumbCache("")
	a.stopAgentIPC()
	a.closePlugins()
	a.destroyTray()
	return true
}

// appMenu is the application menu, with "检查更新…" after About on macOS
// as Sparkle's; the other systems keep their own, and reach the updates
// from the ⋯ menu and the command bar.
func (a *App) appMenu() *mygo.MenuItem {
	if runtime.GOOS != "darwin" {
		return &mygo.MenuItem{Role: mygo.RoleAppMenu}
	}
	return &mygo.MenuItem{Label: "ArcMD", Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleAbout},
		{Label: i18n.T("检查更新…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(a.checkForUpdates)
		}},
		mygo.Separator(),
		{Label: i18n.T("设置…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(func() { a.openSettings(tabGeneral) })
		}},
		mygo.Separator(),
		{Role: mygo.RoleServices},
		mygo.Separator(),
		{Role: mygo.RoleHide},
		{Role: mygo.RoleHideOthers},
		{Role: mygo.RoleUnhide},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	}}
}

// fileMenu provides File actions including opening an existing folder as a
// space, without accelerators that would intercept ArcMD's custom keymap.
func (a *App) fileMenu() *mygo.MenuItem {
	items := []*mygo.MenuItem{
		{Label: i18n.T("新建文档"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(func() { a.newDoc(a.currentDir()) })
		}},
		{Label: i18n.T("新建空间…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(a.newSpaceForm)
		}},
		mygo.Separator(),
		{Label: i18n.T("打开文件…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(a.chooseExternalFiles)
		}},
		{Label: i18n.T("打开文件夹作为空间…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(a.openFolderAsSpace)
		}},
		{Label: i18n.T("导入文件夹…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.win.Update(a.pickAndImportFolder)
		}},
		mygo.Separator(),
		{Role: mygo.RoleClose},
	}
	if runtime.GOOS != "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleQuit})
	}
	return &mygo.MenuItem{Role: mygo.RoleFileMenu, Submenu: items}
}

// formatMenu is the Format menu without MyGo's default alignment items: the
// editor does not handle alignLeft/alignCenter/alignRight commands, and
// macOS's RoleAlignCenter binds Cmd+| (Shift+Cmd+\), which would otherwise
// intercept Clear Formatting in NSMenu before key events reach the window.
func (a *App) formatMenu() *mygo.MenuItem {
	return &mygo.MenuItem{
		Role: mygo.RoleFormatMenu,
		Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleBold},
			{Role: mygo.RoleItalic},
			{Role: mygo.RoleUnderline},
			{Role: mygo.RoleStrikethrough},
		},
	}
}

// viewMenu is the View menu without MyGo's webview reload and zoom roles:
// native UI windows ignore those roles in performRole, yet their NSMenu
// key equivalents (Cmd+R, Shift+Cmd+R, Cmd+0, Cmd++ / hidden Cmd+=, and
// Cmd+-) would otherwise intercept ArcMD's reload, global replace, and
// zoom shortcuts before key events reach the window.
func (a *App) viewMenu() *mygo.MenuItem {
	return &mygo.MenuItem{
		Role: mygo.RoleViewMenu,
		Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		},
	}
}

type deferredNotice struct {
	format string
	args   []any
}

// notify queues a message for the user.
func (a *App) notify(format string, args ...any) {
	a.notices = append(a.notices, fmt.Sprintf(i18n.T(format), args...))
	a.modelChanged()
}

// notifyDeferred queues a message whose translation is resolved when the UI
// renders its toast, after Run has detected the OS preferred language.
func (a *App) notifyDeferred(format string, args ...any) {
	a.deferredNotices = append(a.deferredNotices, deferredNotice{format: format, args: args})
}

// savePrefs writes prefs.json, telling the user when it fails.
func (a *App) savePrefs() {
	a.optionsRevision++
	a.modelChanged()
	if a.prefsBroken {
		a.notify("偏好设置文件无法读取，修改不会保存。")
		return
	}
	if err := a.prefStore.Save(a.prefs); err != nil {
		a.notify("保存偏好设置失败。%v", err)
	}
}

func (a *App) sidebarChanged() { a.sidebarRevision++; a.modelChanged() }

// saveState writes spaces.json, telling the user when it fails.
func (a *App) saveState() {
	defer a.sidebarChanged()
	a.captureSplits()
	if err := a.store.Save(a.state); err != nil {
		a.notify("保存空间设置失败。%v", err)
	}
}

// flush saves the open document now and reports whether it is safe to leave.
func (a *App) flush() bool {
	for _, d := range a.residentDocuments() {
		ok := false
		a.withDocument(d, func() { ok = a.flushCurrent() })
		if !ok {
			a.showSaveFailure(d)
			return false
		}
	}
	return true
}

func (a *App) flushCurrent() bool {
	if a.doc == nil || a.doc.loadErr != nil {
		return true
	}
	a.doc.ed.UnmarkText()
	if err := a.doc.save(); err != nil {
		if errors.Is(err, errConflict) || errors.Is(err, errMissing) {
			a.notify("「%s」%v，请先在文档上方选择保留哪个版本。", a.doc.title(), err)
		} else {
			a.notify("保存 %s 失败。%v", a.doc.title(), err)
		}
		return false
	}
	a.syncSavedSearch(a.doc)
	a.followTitle()
	return true
}

func (a *App) asyncPost() func(func()) {
	if !a.search.async {
		return nil
	}
	post := a.runAsync
	if post == nil && a.win != nil {
		post = a.win.Update
	}
	if post == nil {
		return nil
	}
	return func(fn func()) { post(func() { fn(); a.modelChanged() }) }
}

// isResidentDocument reports whether d is still retained by an active or
// suspended editor view, split pane, pinned background tab, or secondary window.
func (a *App) isResidentDocument(d *document) bool {
	if d == nil {
		return false
	}
	if d == a.movingDoc {
		return true
	}
	for _, r := range a.residentDocuments() {
		if r == d {
			return true
		}
	}
	return false
}

// retireClosedDocuments releases decoded image bitmaps and strong map keys for
// documents that are no longer resident anywhere in the app.
func (a *App) retireClosedDocuments(candidates ...*document) {
	if a.documentContext > 0 {
		return
	}
	resident := make(map[*document]bool, 8)
	for _, d := range a.residentDocuments() {
		resident[d] = true
	}
	for _, cached := range a.noteCache {
		if cached.resource != nil {
			resident[cached.resource] = true
		}
	}
	if a.movingDoc != nil {
		resident[a.movingDoc] = true
	}
	if a.versions.open && a.versions.for_ != nil {
		resident[a.versions.for_] = true
	}
	if a.mergeUI.open && a.mergeUI.diskConflictDoc != nil {
		resident[a.mergeUI.diskConflictDoc] = true
	}
	for _, d := range candidates {
		if d != nil && !resident[d] {
			a.destroyHTMLWebViewsForDoc(d)
			d.close()
			if d.space != nil && d.space.IsTemporaryExternal(d.rel) && a.residentDocument(d.space.ID, d.rel) == nil {
				a.dropTemporaryExternal(d.space, d.rel)
			}
			a.scheduleHeapTrim()
		}
	}
	if len(a.imgResolved) > 0 {
		removed := 0
		for k := range a.imgResolved {
			if k.doc != nil && !resident[k.doc] {
				k.doc.close()
				delete(a.imgResolved, k)
				removed++
			} else if k.doc == nil && len(resident) == 0 {
				delete(a.imgResolved, k)
				removed++
			}
		}
		if len(a.imgResolved) == 0 {
			a.imgResolved = nil
		} else if removed > 0 {
			compact := make(map[imageKey]resolvedImage, len(a.imgResolved))
			for k, v := range a.imgResolved {
				compact[k] = v
			}
			a.imgResolved = compact
		}
	}
	for d := range a.search.liveDocs {
		if !resident[d] {
			a.search.invalidateOverlay()
			break
		}
	}
}

// imageResourceFor resolves the picture's file through a cache before the
// document decodes it. A missing picture keeps its (negative) answer, so a
// broken reference does not walk the attachments folder again on every
// frame; the cache is dropped whenever files change or the document closes.
func (a *App) imageResourceFor(d *document, url string) editor.ImageResource {
	if d == nil || d.closed.Load() {
		return editor.ImageResource{}
	}
	if isRemoteImageURL(url) {
		return a.remoteImageResource(d, url)
	}
	key := imageKey{doc: d, url: url}
	res, ok := a.imgResolved[key]
	if !ok {
		full, err := d.displayImage(url)
		res = resolvedImage{full: full, err: err}
		if a.documentContext > 0 || a.isResidentDocument(d) {
			if a.imgResolved == nil {
				a.imgResolved = map[imageKey]resolvedImage{}
			}
			a.imgResolved[key] = res
		}
	}
	if res.err != nil {
		problem := editor.ImageInvalid
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			problem = editor.ImageRemote
		}
		return editor.ImageResource{Problem: problem}
	}
	return d.imageResourceFrom(res.full, url, a.asyncPost())
}

func (a *App) probeImageResourceFor(d *document, url string) editor.ImageResource {
	if d == nil || d.closed.Load() {
		return editor.ImageResource{}
	}
	if isRemoteImageURL(url) {
		if cachePath := a.remoteImageCachePath(url); cachePath != "" {
			if info, err := os.Stat(cachePath); err == nil && info.Mode().IsRegular() {
				out := d.probeImageFrom(cachePath, url)
				out.Local = false
				return out
			}
		}
		a.remoteImages.mu.Lock()
		failed := a.remoteImages.failed[url]
		loading := a.remoteImages.loading[url]
		a.remoteImages.mu.Unlock()
		if failed || a.asyncPost() == nil {
			return editor.ImageResource{Problem: editor.ImageRemote}
		}
		if loading {
			return editor.ImageResource{Loading: true}
		}
		return editor.ImageResource{Deferred: true}
	}
	key := imageKey{doc: d, url: url}
	res, ok := a.imgResolved[key]
	if !ok {
		full, err := d.displayImage(url)
		res = resolvedImage{full: full, err: err}
		if a.documentContext > 0 || a.isResidentDocument(d) {
			if a.imgResolved == nil {
				a.imgResolved = map[imageKey]resolvedImage{}
			}
			a.imgResolved[key] = res
		}
	}
	if res.err != nil {
		problem := editor.ImageInvalid
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			problem = editor.ImageRemote
		}
		return editor.ImageResource{Problem: problem}
	}
	return d.probeImageFrom(res.full, url)
}

// invalidateResolvedImages drops the cached picture resolutions, as after a
// file or folder of the space changed.
func (a *App) invalidateResolvedImages() {
	a.imgResolved = nil
	a.imgRefGen++
	clear(a.imgRefCache)
	a.invalidateNoteTargets()
}

func (a *App) session(id string) *spaceSession {
	s := a.sessions[id]
	if s == nil {
		s = &spaceSession{}
		a.sessions[id] = s
	}
	return s
}

// refreshTree reads the active space's folder again.
func (a *App) refreshTree() {
	defer a.sidebarChanged()
	a.treeEpoch++
	a.treeFor = ""
	a.imgRefGen++
	clear(a.imgRefCache)
	a.invalidatePageDBCache("")
	a.invalidateNoteTargets()
	a.syncTree()
}

// syncTree reads the active space's folder when the space changed.
func (a *App) syncTree() {
	sp := a.state.ActiveSpace()
	if sp == nil || a.treeFor == sp.ID {
		return
	}
	a.treeFor = sp.ID
	a.tree, a.treeErr = readTree(sp)
	if a.treeErr == nil {
		// Pins of what is gone go with it.
		kept := pinnedNodes(sp, a.tree)
		if len(kept) != len(sp.Pins) {
			sp.Pins = sp.Pins[:0]
			for _, n := range kept {
				sp.Pins = append(sp.Pins, n.Path)
			}
			a.saveState()
		}
	}
	a.docs = a.docs[:0]
	var walk func([]*vault.Node)
	walk = func(nodes []*vault.Node) {
		for _, n := range nodes {
			if n.Dir {
				walk(n.Children)
			} else {
				a.docs = append(a.docs, n)
			}
		}
	}
	walk(a.tree)
	a.prunePicks(sp, a.tree)
}

// open shows the document at rel of the active space, adding it to the
// history.
func (a *App) open(rel string) { a.openIn(a.state.ActiveSpace(), rel) }

// openFavorite shows a favorite where it is, without leaving the active
// space, as Arc opens a favorite in any space.
func (a *App) openFavorite(f space.Favorite) {
	if sp := a.state.Get(f.Space); sp != nil && a.canEnter(sp.Root) {
		a.clearPicks("")
		a.openIn(sp, f.Path)
	}
}

// openIn shows the document at rel of the space sp, adding it to the
// history. shown, when given, runs on the document that ends up shown:
// at once, once the user has answered a prompt to leave the one open now,
// or in the window that already has it.
func (a *App) openIn(sp *space.Space, rel string, shown ...func(*document)) {
	if sp != nil && a.showIn(sp, rel, shown...) {
		a.recordVisit(place{sp.ID, rel})
	}
}

func (a *App) recordVisit(p place) {
	if a.at < len(a.history) && a.history[a.at] == p {
		return
	}
	if len(a.history) > 0 && a.at < len(a.history) {
		a.history = a.history[:a.at+1]
	}
	a.history = append(a.history, p)
	a.at = len(a.history) - 1
}

// show shows the document at rel of the active space, saving the one
// shown before, and reports whether it could.
func (a *App) show(rel string) bool { return a.showIn(a.state.ActiveSpace(), rel) }

// showIn shows the document at rel of the space sp: the active one, or a
// favorite's. shown, when given, is called on the document that ends up
// showing, which for a document another window has is that window's.
func (a *App) showIn(sp *space.Space, rel string, shown ...func(*document)) bool {
	if sp == nil {
		return false
	}
	then := func(*document) {}
	if len(shown) > 0 {
		then = shown[0]
	}
	if a.paneNavigation && a.split != nil {
		a.syncSplit()
		for i, p := range a.split.panes {
			if p.doc != nil && p.doc.space == sp && p.doc.rel == rel {
				a.focusPane(i, true)
				a.closeWhatsNew()
				then(p.doc)
				return true
			}
		}
	}
	if !a.paneNavigation {
		if group := a.session(a.state.ActiveSpace().ID).split; group != nil {
			a.syncSplit()
			for i, p := range group.panes {
				if p.doc != nil && p.doc.space == sp && p.doc.rel == rel {
					if a.split != group {
						if a.restoreSplit(group, i) {
							a.closeWhatsNew()
							then(p.doc)
							return true
						}
						return false
					}
					a.focusPane(i, false)
					a.closeWhatsNew()
					then(p.doc)
					return true
				}
			}
		}
	}
	active := sp == a.state.ActiveSpace()
	if a.doc != nil && a.doc.space == sp && a.doc.rel == rel {
		a.closeWhatsNew()
		then(a.doc)
		return true
	}
	if w := a.windowOf(sp.ID, rel); w != nil {
		// Its window has it: one file has one editor.
		w.win.Focus()
		then(w.doc)
		return false
	}
	restoring := a.doc == nil && sp.LastOpen == rel
	text, err := readDocSource(sp, rel)
	if err != nil {
		if a.noteMissingExternal(sp, rel, err) {
			return false
		}
		if errors.Is(err, os.ErrNotExist) {
			a.forgetCopied(sp.ID, rel)
			a.state.Forget(sp.ID, rel)
			a.forgetReadingPositions(sp.ID, rel)
			a.saveState()
			a.refreshTree()
		} else {
			a.notify("打开 %s 失败。%v", vault.Title(rel), err)
		}
		return false
	}
	if !a.confirmNavigation(func() { a.openIn(sp, rel, shown...) }) {
		return false
	}
	prev := a.doc
	if a.split != nil && a.doc != nil && !a.paneNavigation {
		a.suspendSplit()
	} else {
		a.rememberReadingPosition(prev)
	}
	a.syncOpen() // the document left, if pinned, stays open
	activeSp := a.state.ActiveSpace()
	var cached *document
	if restoring && active {
		cached = a.session(sp.ID).doc
	} else if a.doc == nil && !active && activeSp != nil {
		// A favorite of another space the active space had open when it
		// was left, as it was.
		if d := a.session(activeSp.ID).doc; d != nil && d.space == sp {
			cached = d
		}
	}
	if resident := a.residentDocument(sp.ID, rel); resident != nil {
		if !resident.hasUnsavedChanges() && resident.diskText != text {
			replacement := a.openDoc(sp, rel, text, resident.source)
			if resident.isPDF() && replacement.isPDF() {
				zoom, fit := resident.pdf.ViewState()
				page, frac := resident.pdf.Position()
				replacement.pdf.RestoreViewState(zoom, fit)
				replacement.pdf.RestorePosition(page, frac)
			} else if resident.isWhiteboard() && replacement.isWhiteboard() {
				replacement.board.PreserveViewport(resident.board)
			} else if resident.isBook() && replacement.isBook() {
				ch, sy := resident.book.Position()
				replacement.book.RestorePosition(ch, sy)
				replacement.book.SidebarOpen = resident.book.SidebarOpen
				replacement.book.ShowSource = resident.book.ShowSource
			} else if resident.isMDZ() && replacement.isMDZ() {
				replacement.mdz.preserveFrom(resident.mdz)
			} else if resident.isDatabase() && replacement.isDatabase() {
				if v := resident.dbView.Store.Database().ActiveView; v != "" {
					replacement.dbView.SetActiveView(v)
				}
			} else {
				replacement.ed.Scroll = resident.ed.Scroll
				if resident.source {
					replacement.previewScroll = resident.previewScroll
				}
			}
			a.replaceReferences(resident, replacement)
			resident = replacement
		}
		a.doc = resident
	} else if kept := a.keptDoc(sp, rel, text); kept != nil {
		a.doc = kept // a pinned document kept open, as it was left
	} else if cached != nil && cached.rel == rel && cached.diskText == text {
		a.doc = cached
	} else {
		preferSource := cached != nil && cached.rel == rel && cached.source
		a.doc = a.openDoc(sp, rel, text, preferSource)
		a.restoreReadingPosition(a.doc)
	}
	a.closeWhatsNew()
	if a.doc.isDatabase() {
		if (prev == nil || prev.space != sp || prev.rel != rel) && !sp.IsExternal() {
			sp.SetExpanded(rel, true)
		}
		a.refreshOpenDatabases(sp.ID)
	}
	if a.dbPeek.open && a.dbPeek.dbDoc != nil && a.dbPeek.dbDoc != a.doc {
		stillOpen := false
		for _, r := range a.residentDocuments() {
			if r == a.dbPeek.dbDoc {
				stillOpen = true
				break
			}
		}
		if !stillOpen {
			a.closeRecordPeek()
		}
	}
	var prevSessionDoc *document
	if activeSp != nil && a.documentContext == 0 {
		if s := a.sessions[activeSp.ID]; s != nil && s.doc != nil {
			prevSessionDoc = s.doc
			s.doc = nil
		}
	}
	a.retireClosedDocuments(prev, prevSessionDoc)
	if a.doc.isWhiteboard() {
		a.doc.board.Focus()
	} else if a.paneNavigation {
		if a.doc.isPDF() {
			a.doc.pdf.Focus()
		} else if a.doc.isBook() {
			a.doc.book.Focus()
		} else if a.doc.isMDZ() {
			a.doc.mdz.focusPage()
		} else if a.doc.isDatabase() {
			a.doc.dbView.Focus()
		} else {
			a.doc.ed.Focus()
		}
	}
	if a.search.async {
		// The backlinks below the document read the index.
		a.refreshSearch()
	}
	if !active {
		then(a.doc)
		return true // a favorite of another space leaves that space as it was
	}
	if !restoring {
		a.reveal(rel)
	}
	if sp.LastOpen != rel {
		sp.LastOpen = rel
		a.saveState()
	}
	then(a.doc)
	return true
}

// reveal opens the folders holding rel in the sidebar. Folded database
// backing folders stay collapsed unless already opened explicitly, so opening
// a single database record peeks only that document instead of dumping every
// record file into the sidebar.
func (a *App) reveal(rel string) {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	var dirs []string
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		dirs = append(dirs, dir)
	}
	changed := false
	for i := len(dirs) - 1; i >= 0; i-- {
		dir := dirs[i]
		if a.isFoldedDBDir(sp, dir) && !sp.IsExpanded(dir) {
			break
		}
		if !sp.IsExpanded(dir) {
			sp.SetExpanded(dir, true)
			changed = true
		}
	}
	if changed {
		a.saveState()
	}
}

// canGo reports whether the history has a document step steps away.
func (a *App) canGo(step int) bool {
	if step < 0 && a.updates.whatsNewOpen {
		return true
	}
	i := a.at + step
	return i >= 0 && i < len(a.history)
}

// goHistory goes back (-1) or forward (+1) in the history, switching space
// where the document is in another.
func (a *App) goHistory(step int) {
	if step < 0 && a.updates.whatsNewOpen {
		a.closeWhatsNew()
		return
	}
	if a.split != nil {
		a.paneNavigation = true
		defer func() { a.paneNavigation = false; a.syncSplit() }()
	}
	if !a.confirmLeaveDocs(a.leavingCurrentDoc(), func() { a.goHistory(step) }) {
		return
	}
	for a.canGo(step) {
		a.at += step
		p := a.history[a.at]
		if a.state.Get(p.space) == nil {
			continue
		}
		sp := a.state.Get(p.space)
		if a.state.IsFavorite(p.space, p.rel) {
			// A favorite opens where the window is, as from its tile.
			if a.showIn(sp, p.rel) {
				a.navDir, a.navAt = step, time.Time{}
				return
			}
			continue
		}
		if a.split != nil {
			if a.showIn(sp, p.rel) {
				a.navDir, a.navAt = step, time.Time{}
				return
			}
			continue
		}
		a.switchSpaceOnly(p.space)
		if a.show(p.rel) {
			a.navDir, a.navAt = step, time.Time{}
			return
		}
	}
}

// reload reads the open document from its file again, after saving it.
func (a *App) reload() {
	if a.doc == nil {
		return
	}
	if a.doc.conflict || a.doc.missing {
		// Reloading is what the user asks for: the file wins.
		a.useDisk()
		return
	}
	if !a.confirmLeaveDocs([]*document{a.doc}, a.reload) {
		return
	}
	rel, source := a.doc.rel, a.doc.source
	text, err := readDocSource(a.doc.space, rel)
	if err != nil {
		a.notify("重新载入 %s 失败。%v", vault.Title(rel), err)
		return
	}
	next := a.openDoc(a.doc.space, rel, text, source)
	if a.doc.isPDF() && next.isPDF() {
		zoom, fit := a.doc.pdf.ViewState()
		page, frac := a.doc.pdf.Position()
		next.pdf.RestoreViewState(zoom, fit)
		next.pdf.RestorePosition(page, frac)
	} else if a.doc.isWhiteboard() && next.isWhiteboard() {
		next.board.PreserveViewport(a.doc.board)
	} else if a.doc.isBook() && next.isBook() {
		ch, sy := a.doc.book.Position()
		next.book.RestorePosition(ch, sy)
		next.book.SidebarOpen = a.doc.book.SidebarOpen
		next.book.ShowSource = a.doc.book.ShowSource
	} else if a.doc.isMDZ() && next.isMDZ() {
		next.mdz.preserveFrom(a.doc.mdz)
	} else if a.doc.ed != nil && next.ed != nil {
		next.ed.Scroll.SetY(a.doc.ed.Scroll.Y())
		if source && next.source {
			next.previewScroll.SetY(a.doc.previewScroll.Y())
		}
	}
	a.search.writeSeq++
	next.savedSeq = a.search.writeSeq
	a.replaceReferences(a.doc, next)
	a.refreshTree()
	a.refreshSearch()
}

// toggleSource switches the open document between live preview and source.
func (a *App) toggleSource() {
	if a.doc == nil {
		return
	}
	a.doc.toggleMode()
	a.modelChanged()
}

// newDoc makes a document in the folder dir of the active space and
// opens it.
func (a *App) newDoc(dir string) {
	a.newDocAt(dir, -1)
}

// newDocAt makes a document in the folder dir of the active space, placed
// at index among dir's entries when index >= 0, and opens it.
func (a *App) newDocAt(dir string, index int) {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	if sp.IsExternal() {
		a.notify("请在普通空间中新建文档。")
		return
	}
	// Resolve pending edits before allocating an untitled file or a sidebar slot.
	if !a.confirmNavigation(func() { a.newDocAt(dir, index) }) {
		return
	}
	var names []string
	if index >= 0 {
		kids := a.childrenOf(dir)
		names = make([]string, len(kids))
		for i, n := range kids {
			names[i] = n.Name
		}
	}
	// An empty title to type, its placeholder showing, and the starter
	// below — or a single empty paragraph when default H1 titles are off;
	// the file is named for its first heading once it has one.
	doc := model.New()
	if a.prefs != nil && a.prefs.NoDefaultTitle {
		doc.Blocks = []*model.Block{model.NewBlock("paragraph", "")}
	} else {
		title := model.NewBlock("heading", "")
		title.Level = 1
		doc.Blocks = []*model.Block{title, model.NewBlock("paragraph", "")}
	}
	content := a.exportNewMarkdown(doc)
	rel, err := vault.CreateFile(sp.Root, dir, untitled, ".md", content)
	if err != nil {
		a.notify("新建文档失败。%v", err)
		return
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	if index >= 0 {
		sp.Place(dir, names, path.Base(rel), index)
		a.saveState()
	}
	a.clearPicks("")
	a.refreshTree()
	a.openIn(sp, rel, func(d *document) {
		a.clearLibraryState()
		if d.loadErr != nil {
			return
		}
		d.ensureBodyParagraph()
		d.ed.SetSelection(0, 0)
		d.ed.Focus()
	})
}

// untitled is a new document's file name until its title names it.
const untitled = "未命名"

// isUntitled reports whether a document's name is one newDoc gives:
// 未命名, or 未命名 numbered when that was taken.
func isUntitled(name string) bool {
	rest, ok := strings.CutPrefix(name, untitled)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	n, ok := strings.CutPrefix(rest, " ")
	if !ok || n == "" {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// followTitle names the open document's file for its title once it is
// saved, while the file is still untitled or has the name this did give
// it, so that a new page is named by writing its title and a page renamed
// by hand keeps its name. A title taken by another file is numbered.
func (a *App) followTitle() {
	d := a.doc
	if d == nil || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.space.IsExternal() || d.loadErr != nil || d.conflict || d.missing || !vault.IsDocument(d.rel) || d.hasUnsavedChanges() {
		return
	}
	if d.sourceModeComposing() {
		return
	}
	if _, composing := d.ed.MarkedRange(); composing {
		return // renaming now would end the input method's composition
	}
	name := vault.Title(d.rel)
	if !isUntitled(name) && name != d.named {
		return
	}
	title := docTitle(d.committedForRead())
	if title == "" || title == name || title == d.namedFor && name == d.named {
		return // nothing to do, or done for this title already
	}
	sp := d.space
	untitled := isUntitled(name)
	var sources map[string]bool
	if !untitled {
		sources = a.renameSources(sp, d.rel)
	}
	for i := 1; i < 100; i++ {
		want := title
		if i > 1 {
			want = fmt.Sprintf("%s %d", title, i)
		}
		to, err := a.renameWithResources(sp, d.rel, want)
		if errors.Is(err, vault.ErrExists) {
			continue
		}
		if err != nil {
			// A name the file system refuses: keep the file's, and do not
			// try this title again.
			d.named, d.namedFor = name, title
			return
		}
		focus := d.ed.Focused()
		from := d.rel
		d.named, d.namedFor = vault.Title(to), title
		if to != from {
			a.movedKeepingTree(sp, from, to, !untitled)
			if !untitled {
				a.relinkDoc(sp, from, to, sources)
			}
		}
		if d.source {
			if d.sourceSplit && d.sourcePreviewEd != nil && d.sourceActiveSide == sourceSidePreview {
				d.sourcePreviewEd.Focus()
			} else {
				d.sourceFocusPending = true
			}
		} else {
			d.ed.RequestFocus = focus
		}
		return
	}
}

func cleanDocTitle(raw string) string {
	title := strings.Join(strings.Fields(raw), " ")
	if r := []rune(title); len(r) > 60 {
		title = strings.TrimSpace(string(r[:60]))
	}
	return strings.Trim(title, ". ")
}

// docTitle is the text of a document's first non-empty level 1 heading, or
// when it has none, its first non-empty heading of any level, on one line
// and at most 60 characters, as a file name can hold it.
func docTitle(doc *model.Document) string {
	if doc == nil {
		return ""
	}
	for _, b := range doc.Blocks {
		if b.Kind == "heading" && b.Level <= 1 {
			if t := cleanDocTitle(b.Text()); t != "" {
				return t
			}
		}
	}
	for _, b := range doc.Blocks {
		if b.Kind == "heading" {
			if t := cleanDocTitle(b.Text()); t != "" {
				return t
			}
		}
	}
	return ""
}

// newFolder makes a folder in dir and starts naming it.
func (a *App) newFolder(dir string) {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	rel, err := vault.Mkdir(sp.Root, dir, i18n.T("新建文件夹"))
	if err != nil {
		a.notify("新建文件夹失败。%v", err)
		return
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
		a.saveState()
	}
	a.clearPicks("")
	a.refreshTree()
	a.revealSidebar()
	a.startRename(rel)
}

// startRename edits the name of the file or folder at rel of the active
// space in the sidebar.
func (a *App) startRename(rel string) {
	if sp := a.state.ActiveSpace(); sp != nil {
		a.renameIn(sp, rel)
	}
}

// renameIn edits the name of the file or folder at rel of the space sp: in
// its row, or under its tile for a favorite, which may be another space's.
func (a *App) renameIn(sp *space.Space, rel string) {
	a.flushPendingDupUndo("", "")
	a.dismissPreview()
	a.renaming, a.renameSpace, a.renameFocused, a.openAfterRename = rel, sp.ID, false, ""
	if sp.IsExternal() {
		rel = filepath.Base(sp.ExternalFiles[rel])
	}
	a.newName = path.Base(rel)
	if vault.IsDocument(rel) {
		a.newName = vault.Title(rel)
	}
	a.modelChanged()
}

// commitRename gives the file or folder being renamed the name typed, opening
// a freshly duplicated document when its inline rename is confirmed.
func (a *App) commitRename() { a.finishRename(true) }

func (a *App) finishRename(openDuplicated bool) {
	rel, name := a.renaming, strings.TrimSpace(a.newName)
	openPending := openDuplicated && a.openAfterRename != "" && a.openAfterRename == rel
	dupPending := a.pendingDupUndo != nil && a.pendingDupUndo.space == a.renameSpace && a.pendingDupUndo.rel == rel
	a.renaming = ""
	a.openAfterRename = ""
	if rel == "" || name == "" {
		if dupPending {
			a.flushPendingDupUndo("", "")
		}
		return
	}
	sp := a.state.Get(a.renameSpace)
	if sp == nil {
		if dupPending {
			a.flushPendingDupUndo("", "")
		}
		return
	}
	renaming := a.residentDocument(sp.ID, rel)
	if a.autosaveEnabled() && !a.flush() {
		if dupPending {
			a.flushPendingDupUndo("", "")
		}
		return
	}
	if renaming != nil {
		rel = renaming.rel
	}
	sources := a.renameSources(sp, rel)
	a.releasePDFHandles(sp, rel)
	to, err := a.renameWithResources(sp, rel, name)
	if err != nil {
		a.reopenResidentPDFs(sp, rel)
		a.notify("重命名 %s 失败。%v", path.Base(rel), err)
		if dupPending {
			a.flushPendingDupUndo(sp.ID, rel)
		}
		return
	}
	if to != rel {
		a.moved(sp, rel, to)
		if vault.IsDocument(rel) {
			a.relinkDoc(sp, rel, to, sources)
		}
	} else {
		a.reopenResidentPDFs(sp, rel)
	}
	if dupPending {
		a.flushPendingDupUndo(sp.ID, to)
	}
	if openPending && sp == a.state.ActiveSpace() && vault.IsDocument(to) {
		a.open(to)
		if d := a.doc; d != nil && d.space == sp && d.rel == to && d.loadErr == nil && !d.isWhiteboard() && !d.isPDF() && !d.isBook() && !d.isMDZ() && !d.isDatabase() {
			d.ensureBodyParagraph()
			leaves := d.ed.Doc.Leaves()
			pos := 0
			if len(d.ed.Doc.Blocks) > 0 && d.ed.Doc.Blocks[0].Kind == "heading" && len(leaves) > 1 {
				pos = leaves[1].End
			}
			d.ed.SetSelection(pos, pos)
			d.ed.Focus()
		}
	}
}

// moveInto moves the file or folder at rel into the folder dir.
func (a *App) moveInto(rel, dir string) {
	if path.Dir(rel) == dir || dir == "." && !strings.Contains(rel, "/") {
		return
	}
	sp := a.state.ActiveSpace()
	if a.autosaveEnabled() && !a.flush() {
		return
	}
	to, _, err := a.moveWithResources(sp, rel, sp, dir)
	if err != nil {
		a.notify("移动 %s 失败。%v", path.Base(rel), err)
		return
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	a.movedAfterRelocate(sp, rel, to)
}

// moved follows a file or folder of the space sp that moved from one path
// to another.
func (a *App) moved(sp *space.Space, from, to string) {
	a.movedImpl(sp, from, to, true, true)
}

// movedAfterRelocate follows a move already handled by moveWithResources,
// which already rewrote note section references for the move.
func (a *App) movedAfterRelocate(sp *space.Space, from, to string) {
	a.movedImpl(sp, from, to, true, false)
	if to != from && vault.IsDocument(from) {
		a.relinkDoc(sp, from, to, nil)
	}
}

// movedKeepingTree is moved for a title-following rename: the sidebar node
// is updated in place instead of re-reading the whole space folder.
func (a *App) movedKeepingTree(sp *space.Space, from, to string, relinkSections bool) {
	a.movedImpl(sp, from, to, false, relinkSections)
}

func (a *App) movedImpl(sp *space.Space, from, to string, refreshTree, relinkSections bool) {
	if sp.IsExternal() && from != to {
		delete(sp.ExternalFiles, from)
		delete(sp.TemporaryExternal, from)
	}
	_ = history.Move(a.historyRoot(sp), from, to)
	if !sp.IsExternal() {
		var cErr error
		if vault.IsDocument(from) && vault.IsDocument(to) {
			cErr = comments.RenameDoc(sp.Root, from, sp.Root, to)
		} else {
			cErr = comments.MoveDir(sp.Root, from, sp.Root, to)
			if cErr == nil {
				cErr = comments.RenameDoc(sp.Root, from, sp.Root, to)
			}
		}
		if cErr != nil {
			a.notify("迁移评论失败：%v", cErr)
		}
	}
	a.state.Renamed(sp.ID, from, to)
	a.invalidateResolvedImages()
	a.invalidateConflictsCache()
	if a.dragGrab.active && a.dragGrab.space == sp.ID && a.dragGrab.rel == from {
		a.dragGrab.rel = to
	}
	a.followPicks(sp.ID, from, to)
	a.followCopied(sp.ID, from, sp.ID, to)
	a.followOpen(sp.ID, from, sp.ID, to)
	a.followSplitPaths(sp.ID, from, sp.ID, to)
	a.followDatabaseRecordMove(sp, from, to)
	a.followCardSourceMove(sp, from, to)
	a.saveState()
	if refreshTree {
		a.refreshTree()
	} else {
		a.invalidatePageDBCache("")
		a.renameTreeInPlace(sp, from, to)
	}
	a.relinkWhiteboardEmbed(sp, from, to)
	if relinkSections {
		a.relinkNoteSectionFiles(noteSectionMove{sp, sp, from, to}, false)
	}
}

// renameTreeInPlace updates a single renamed document in the already-read
// active-space tree, avoiding a full directory walk on every title change.
func (a *App) renameTreeInPlace(sp *space.Space, from, to string) {
	a.invalidateNoteTargets()
	if sp == nil {
		a.refreshTree()
		return
	}
	if a.treeFor != sp.ID {
		delete(a.pageTrees, sp.ID)
		return
	}
	if a.treeErr != nil || path.Dir(from) != path.Dir(to) {
		a.refreshTree()
		return
	}
	node, parent := removeTreeNode(&a.tree, from)
	if node == nil {
		a.refreshTree()
		return
	}
	node.Name = path.Base(to)
	node.Path = to
	if sp.SortOf(parentDir(to)) == "name" {
		// Only this title changed. Its siblings are still in natural order.
		i, _ := slices.BinarySearchFunc(*parent, node, compareNodeTitles)
		*parent = slices.Insert(*parent, i, node)
	} else {
		*parent = append(*parent, node)
		sortTreeNodes(*parent)
	}

	a.docs = a.docs[:0]
	var walk func([]*vault.Node)
	walk = func(nodes []*vault.Node) {
		for _, n := range nodes {
			if n.Dir {
				walk(n.Children)
			} else {
				a.docs = append(a.docs, n)
			}
		}
	}
	walk(a.tree)
}

// removeTreeNode finds rel in nodes and removes it, returning the node and
// the slice it was removed from.
func removeTreeNode(nodes *[]*vault.Node, rel string) (*vault.Node, *[]*vault.Node) {
	kids := *nodes
	for i, n := range kids {
		if n.Path == rel {
			copy(kids[i:], kids[i+1:])
			kids[len(kids)-1] = nil
			*nodes = kids[:len(kids)-1]
			return n, nodes
		}
		if n.Dir && strings.HasPrefix(rel, n.Path+"/") {
			if child, parent := removeTreeNode(&n.Children, rel); child != nil {
				return child, parent
			}
		}
	}
	return nil, nil
}

// sortTreeNodes orders folders first, then files, matching vault.Tree.
func sortTreeNodes(nodes []*vault.Node) {
	byName := func(a, b *vault.Node) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	slices.SortStableFunc(nodes, func(a, b *vault.Node) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return byName(a, b)
	})
}

// switchSpaceOnly makes the space with the ID active, without opening a
// document.
func (a *App) switchSpaceOnly(id string) bool {
	if cur := a.state.ActiveSpace(); cur != nil && cur.ID == id {
		return false
	}
	next := a.state.Get(id)
	if next == nil || !a.canEnter(next.Root) || (a.autosaveEnabled() && !a.flush()) {
		return false
	}
	if a.carrying == nil && a.carried == nil {
		a.clearPicks("")
	}
	a.finishSpaceEdit()
	a.closeWhatsNew()
	a.home.closeOverlays()
	a.home.justCaptured = ""
	from := a.pagerShown(a.now)
	if cur := a.state.ActiveSpace(); cur != nil {
		a.session(cur.ID).doc = a.doc
		a.session(cur.ID).splitShown = a.split != nil
	}
	a.suspendSplit()
	a.state.SetActive(id)
	a.invalidateConflictsCache()
	a.saveState()
	a.syncOpen()
	a.doc = nil
	a.flushPendingDupUndo("", "")
	a.renaming = ""
	a.openAfterRename = ""
	a.syncTree()
	a.ensureSplitRestored(next)
	a.pager.swipe = 0
	a.pagerSettle(a.spaceIndex(id), from)
	delete(a.pageTrees, id) // the active space reads its own
	return true
}

// switchSpace makes the space with the ID active and opens what it showed
// when it was left: a favorite of another space it had open, or else its
// last document. Each space keeps its own, as Arc's spaces keep their
// tabs, so a favorite opened in one does not follow into the next.
func (a *App) switchSpace(id string) {
	if !a.switchSpaceOnly(id) || a.doc != nil {
		return
	}
	a.restoreSpaceSession(a.state.ActiveSpace())
}

func (a *App) restoreSpaceSession(sp *space.Space) {
	session := a.session(sp.ID)
	clearSessionDoc := func() {
		if session.doc != nil {
			old := session.doc
			session.doc = nil
			a.retireClosedDocuments(old)
		}
	}
	if session.splitShown && session.split != nil {
		a.restoreSplit(session.split, session.split.active)
		clearSessionDoc()
		return
	}
	// Reattach a draft before consulting the filesystem. Reopening by path
	// would discard its only reference if a watcher hasn't seen a deletion yet.
	if d := session.doc; d != nil && d.hasLiveEdits() {
		a.doc, session.doc = d, nil
		if !d.saving && d.hasUnsavedChanges() {
			a.checkDisk()
		}
		if d.space == sp {
			a.recordVisit(place{sp.ID, d.rel})
		}
		return
	}
	if d := session.doc; d != nil && d.space != sp && a.state.IsFavorite(d.space.ID, d.rel) {
		if a.showIn(d.space, d.rel) {
			clearSessionDoc()
			return
		}
	}
	if sp.LastOpen != "" {
		a.open(sp.LastOpen)
	}
	clearSessionDoc()
}

// switchSpaceAt switches to the space at index i, for Cmd+1…9.
func (a *App) switchSpaceAt(i int) {
	if i >= 0 && i < len(a.state.Spaces) {
		a.switchSpace(a.state.Spaces[i].ID)
	}
}

// toggleFavorite adds the document at rel of the space sp to the
// favorites, out of the space's pins, or removes it.
func (a *App) toggleFavorite(sp *space.Space, rel string) {
	if sp != nil {
		a.state.ToggleFavorite(sp.ID, rel)
		if a.state.IsFavorite(sp.ID, rel) {
			sp.PromoteExternal(rel)
			sp.Unpin(rel)
		}
		a.saveState()
	}
}

// togglePin pins the document or folder at rel at the end of the space's
// pinned section, out of the favorites, or unpins it.
func (a *App) togglePin(sp *space.Space, rel string) {
	if sp == nil {
		return
	}
	if sp.IsPinned(rel) {
		if d := a.openDocs[place{sp.ID, rel}]; d != nil && d != a.doc && !a.confirmLeaveDocs([]*document{d}, func() { a.togglePin(sp, rel) }) {
			return
		}
		sp.Unpin(rel)
		a.saveState()
		return
	}
	a.pinIn(sp, rel, len(pinnedNodes(sp, a.tree)))
}

// newFolderWith makes a folder beside the document at rel, moves the
// document into it, and starts naming the folder, as Cra's "New Folder with
// Tab".
func (a *App) newFolderWith(rel string) {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	dir := parentDir(rel)
	folder, err := vault.Mkdir(sp.Root, dir, i18n.T("新建文件夹"))
	if err != nil {
		a.notify("新建文件夹失败。%v", err)
		return
	}
	a.refreshTree()
	if sp.IsPinned(rel) {
		sp.Unpin(rel)
	}
	a.placeEntry(rel, folder, 0)
	sp.SetExpanded(folder, true)
	a.saveState()
	a.startRename(folder)
}

// toggleFolder opens or closes a folder in the sidebar.
func (a *App) toggleFolder(rel string) {
	sp := a.state.ActiveSpace()
	sp.SetExpanded(rel, !sp.IsExpanded(rel))
	a.saveState()
}

// trash moves the file or folder at rel of the active space to the
// system's trash, which never deletes it for good.
func (a *App) trash(rel string) {
	sp := a.state.ActiveSpace()
	if sp.IsExternal() {
		a.forgetExternal(sp, rel)
		return
	}
	p, err := resolveFile(sp, rel)
	if err != nil {
		return
	}
	if a.autosaveEnabled() && !a.flush() {
		return
	}
	kept, ok, commentArchID, kErr := a.keepDeletedChecked(sp.ID, sp.Name, sp.Root, rel)
	if kErr != nil {
		a.notify("将 %s 移到废纸篓失败：%v", path.Base(rel), kErr)
		return
	}
	a.releasePDFHandles(sp, rel)
	itemTrashPath, assetsTrashPath, err := a.trashDocOrItemResult(sp, rel, p)
	if err != nil {
		a.reopenResidentPDFs(sp, rel)
		if ok {
			a.bin.Forget(kept)
		}
		if !sp.IsExternal() && commentArchID != "" {
			comments.DiscardTrashBackup(sp.Root, commentArchID)
		}
		a.notify("将 %s 移到废纸篓失败。%v", path.Base(rel), err)
		return
	}
	a.recordOSTrashPaths(&kept, ok, itemTrashPath, assetsTrashPath)
	a.forgetRemovedFile(sp, rel)
	a.invalidateConflictsCache()
	a.saveState()
	a.refreshTree()
	if ok {
		a.offerUndo(i18n.T("已移到废纸篓"), path.Base(rel), func() { a.restoreDeleted(kept) })
	}
}

func (a *App) forgetRemovedFile(sp *space.Space, rel string) {
	for _, d := range a.residentDocuments() {
		if d.space == sp && within(d.rel, rel) {
			a.replaceReferences(d, nil)
		}
	}
	a.forgetPicks(sp.ID, rel)
	a.forgetCopied(sp.ID, rel)
	a.state.Forget(sp.ID, rel)
	a.forgetReadingPositions(sp.ID, rel)
}

// revealInFinder shows the file or folder at rel of the active space in
// the file manager.
func (a *App) revealInFinder(rel string) { a.revealIn(a.state.ActiveSpace(), rel) }

// revealIn shows the file or folder at rel of the space sp in the file
// manager.
func (a *App) revealIn(sp *space.Space, rel string) {
	if p, err := resolveFile(sp, rel); err == nil {
		mygo.Shell.ShowItemInFolder(p)
	}
}

// reloadPlugins scans the plugins folder again.
func (a *App) reloadPlugins() {
	a.pluginsUI.catalogRevision++
	defer a.modelChanged()
	var err error
	a.installed, a.brokenPlugins, err = a.plugins.Scan()
	if err != nil {
		a.notify("读取插件文件夹失败。%v", err)
	}
	a.syncPluginInstances()
	a.invalidateConflictsCache()
}

// defaultSpacesDir returns the parent folder where newly created spaces go by
// default: the user's chosen directory in preferences, or cfg.DocumentsDir.
func (a *App) defaultSpacesDir() string {
	if a.prefs != nil && strings.TrimSpace(a.prefs.SpacesDir) != "" {
		return a.prefs.SpacesDir
	}
	return a.cfg.DocumentsDir
}

// defaultRoot returns the folder a new space named name gets by default.
func (a *App) defaultRoot(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" {
		name = i18n.T("空间")
	}
	return filepath.Join(a.defaultSpacesDir(), name)
}

const welcome = `# Welcome to ArcMD

ArcMD is a calm place for writing, in the spirit of Arc and Zen. Documents save directly as standard Markdown (.md) files, so any editor, Git or sync tool works on the same folder. Use the formatting bar or type ` + "`#`" + ` and a space for a heading, ` + "`-`" + ` and a space for a list, ` + "`**bold**`" + ` for **bold**.

- **Spaces** keep separate worlds apart: each is a folder of local documents with its own color. Switch with the icons at the foot of the sidebar, or ⌘1…⌘9.
- **The command bar** (⌘K) finds documents and runs commands; click the address above to open it.
- **⌘N** makes a document, **⌘\\** folds the sidebar away (point at the window's left edge to peek at it), **⇧⌘M** switches to Markdown source mode.
- [ ] Drag a document onto a folder to move it
- [ ] Right-click a name and choose Rename to rename it

## Plugins

AI and other powers will come from the plugin marketplace. ArcMD's core stays small.
`

const ideas = `# Ideas

Folders open and close in the sidebar, as Arc's do.
`

func writeNative(root, rel, markdown string) error {
	if strings.EqualFold(path.Ext(rel), ".arcmd") {
		text, err := editor.ImportMarkdown(markdown).Encode()
		if err != nil {
			return err
		}
		return vault.Write(root, rel, text)
	}
	return vault.Write(root, rel, markdown)
}

func (a *App) exportMarkdown() {
	if a.doc == nil || a.doc.loadErr != nil || a.doc.isWhiteboard() || a.doc.isPDF() || a.doc.isBook() || a.doc.isMDZ() || a.doc.isDatabase() {
		return
	}
	a.doc.ed.UnmarkText()
	a.doc.ed.FlushNoteSection()
	if a.doc.sourcePreviewEd != nil {
		a.doc.sourcePreviewEd.UnmarkText()
		a.doc.sourcePreviewEd.FlushNoteSection()
	}
	a.doc.flushSourcePreviewEdits(false)
	root, name, err := fileLocation(a.doc.space, a.doc.rel)
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	rel, err := vault.CreateFile(root, path.Dir(name), a.doc.title()+" Export", ".md", editor.ExportMarkdownWithLineEnding(a.documentForExport(a.doc), a.doc.targetLineEnding()))
	if err != nil {
		a.notify("导出失败。%v", err)
		return
	}
	a.refreshTree()
	a.notify("已导出 %s", rel)
}

// mygoLocaleTag returns the tag to pass to mygo.App.SetLocale so MyGo's
// built-in controls and editing menus always match ArcMD's active language.
// When following the system (prefLang == "") and the OS preferences already
// name Chinese or English, returning "" clears any previously saved override
// file so MyGo tracks OS language changes; otherwise the resolved ArcMD tag is
// passed explicitly so MyGo does not fall back to a different language.
func mygoLocaleTag(prefLang string, preferred []string, resolved string) string {
	if prefLang != "" {
		return resolved
	}
	for _, p := range preferred {
		low := strings.ToLower(p)
		if strings.HasPrefix(low, "zh") || strings.HasPrefix(low, "en") {
			return ""
		}
	}
	return resolved
}

// applyLanguage shows the interface in the language the preferences pick,
// or the system's.
func (a *App) applyLanguage() {
	defer a.modelChanged()
	tag := a.prefs.Language
	if tag == "" {
		tag = a.systemLanguage
	}
	i18n.SetLanguage(tag)
	templates.English = i18n.English()
	templates.Traditional = i18n.Traditional()
	if a.state != nil {
		if sp := a.state.Get(space.ExternalID); sp != nil {
			sp.Name = i18n.T("外部空间")
		}
	}
	locale := mygoLocaleTag(a.prefs.Language, a.systemLanguages, i18n.Language())
	if a.setLocale != nil {
		a.setLocale(locale)
	} else if a.win != nil {
		mygo.App.SetLocale(locale)
	}
	a.refreshTrayMenu()
}
