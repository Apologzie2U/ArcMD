package app

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"weak"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	uiglass "github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/beaver.png
var homeBeaverPNG []byte

var (
	homeBeaverBitmap = sync.OnceValue(func() *ui.Bitmap {
		bmp, _ := ui.DecodeBitmap(homeBeaverPNG)
		return bmp
	})
	homeCheckPath   = ui.MustParsePath("M5.5 12.5 L9.7 16.7 L18.5 7.5")
	homeArrowUpIcon = lucide(`<path d="m5 12 7-7 7 7"/><path d="M12 19V5"/>`)
)

type homeMorphView uint8

const (
	homeMorphFAB homeMorphView = iota
	homeMorphMenu
	homeMorphComposer
	homeMorphSuccess
)

type homeMorphAction uint8

const (
	homeActNote homeMorphAction = iota
	homeActDoc
	homeActBoard
	homeActAsk
	homeActCount
)

const (
	homeMorphFabW      = 112
	homeMorphFabH      = 32
	homeMorphMenuW     = 292
	homeMorphComposerW = 368
	homeMorphResetDur  = 1600 * time.Millisecond
)

type homeMorphDraft struct {
	text    string
	choice  int
	invalid bool
	shakeAt time.Time
}

type spaceHomeCacheKey struct {
	spaceID        string
	root, captured string
	docCount       int
	noteRev        uint64
	writeSeq       uint64
	indexedSeq     uint64
	liveRev        uint64
	indexPtr       weak.Pointer[search.Index]
	year           int
	yearDay        int
	language       string
}

type spaceHomeDBRow struct {
	title  string
	status string
	accent bool
}

type spaceHomeCard struct {
	rel        string
	title      string
	folder     string
	modified   time.Time
	words      int
	kind       string // "md", "board", "db", "pdf", "book", "mdz"
	kindBadge  string
	kindDetail string
	excerpt    string
	boardScene *whiteboard.Scene
	dbRows     []spaceHomeDBRow
}

type spaceHomeCalCell struct {
	date     time.Time
	docs     int
	level    int
	isToday  bool
	isFuture bool
}

type spaceHomeMonthTick struct {
	label string
	col   int
}

type spaceHomeDocEntry struct {
	rel      string
	title    string
	folder   string
	kind     string
	modified time.Time
	words    int
	links    int
}

type spaceHomeFolder struct {
	rel          string
	name         string
	hueIdx       int
	docCount     int
	totalWords   int
	lastModified time.Time
	bars14       [14]int
	recentTitles []string
	items        []spaceHomeCard
	subfolders   []string
}

const homeCalWeeks = 53

type spaceHomeData struct {
	loading       bool
	err           error
	totalDocs     int
	totalWords    int
	totalLinks    int
	todayTouched  int
	longestStreak int

	allDocs    []spaceHomeDocEntry
	cards      []spaceHomeCard
	folders    []spaceHomeFolder
	days7      [7]int
	dates7     [7]time.Time
	days30     [30]int
	dates30    [30]time.Time
	calCells   [homeCalWeeks * 7]spaceHomeCalCell
	calMonths  []spaceHomeMonthTick
	halfDocs   int
	halfActive int
	tags       []search.TagCount
	unlinked   []string
}

type spaceHomeState struct {
	scroll           uistate.ScrollPosition
	activeSpaceID    string
	rangeMode        string // "today", "week", "month"
	selectedDay      time.Time
	footprintOpen    bool
	footprintShown   bool
	footprintHeight  float32
	openFolder       string
	openSubfolder    string
	folderFilter     string
	rowShown         [4]string
	rowWasVisible    [4]bool
	rowAnimating     [4]bool
	rowMeasuredH     [4]float32
	drawerAnimating  bool
	lastOpenRowPlus1 int
	revealActive     bool
	revealPending    bool
	revealStart      time.Time
	revealAt         time.Time
	revealLastY      float32
	revealOverflow   float32
	revealHeadroom   float32
	morphView        homeMorphView
	morphGrowing     bool
	morphAction      homeMorphAction
	morphMenuIdx     int
	morphFocus       bool
	submitPending    bool
	successText      string
	successAt        time.Time
	beaverNodAt      time.Time
	justCaptured     string

	unlinkedOpen bool
	hoverBarIdx  int
	hoverCalIdx  int

	building   bool
	indexDirty bool
	wanted     spaceHomeCacheKey
	cacheKey   spaceHomeCacheKey
	cache      spaceHomeData
}

func (s *spaceHomeState) morphOpen() bool {
	return s.morphView == homeMorphMenu || s.morphView == homeMorphComposer || s.unlinkedOpen
}

func (s *spaceHomeState) closeOverlays() {
	if s.morphView == homeMorphMenu || s.morphView == homeMorphComposer {
		s.morphView = homeMorphFAB
		s.morphGrowing = false
	}
	s.submitPending = false
	s.unlinkedOpen = false
	s.submitPending = false
	s.footprintOpen = false
	s.footprintShown = false
	s.footprintHeight = 0
	s.selectedDay = time.Time{}
	s.openSubfolder = ""
	s.openFolder = ""
	s.folderFilter = ""
	s.rowShown = [4]string{}
	s.rowWasVisible = [4]bool{}
	s.rowMeasuredH = [4]float32{}
	s.drawerAnimating = false
	s.lastOpenRowPlus1 = 0
	s.revealActive = false
	s.revealPending = false
}

// isSpaceDeskActive reports whether the main content card is currently showing
// the Space Desk home surface rather than an open document, split, or draft.
func (a *App) isSpaceDeskActive() bool {
	if a.updates.whatsNewOpen {
		return false
	}
	if a.spaceForm.open && a.spaceForm.id == "" {
		return false
	}
	if a.doc != nil || a.split != nil || a.treeErr != nil {
		return false
	}
	sp := a.state.ActiveSpace()
	return sp != nil && !sp.IsExternal()
}

// openSpaceHome leaves the active document (flushing or confirming unsaved edits
// and keeping pinned documents loaded in the background) to show the Space Desk.
func (a *App) openSpaceHome() {
	defer a.modelChanged()
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	if a.doc == nil && a.split == nil {
		if a.updates.whatsNewOpen {
			a.closeWhatsNew()
		}
		a.finishSpaceEdit()
		a.focus = false
		a.clearLibraryState()
		a.moreMenuOpen = false
		a.peek = false
		a.peekLeave = time.Time{}
		return
	}
	if a.autosaveEnabled() {
		if !a.flush() {
			return
		}
	} else if !a.confirmLeaveDocs(a.leavingCurrentDoc(), a.openSpaceHome) {
		return
	}
	if a.updates.whatsNewOpen {
		a.closeWhatsNew()
	}
	a.finishSpaceEdit()
	a.focus = false
	a.clearLibraryState()
	a.moreMenuOpen = false
	a.peek = false
	a.peekLeave = time.Time{}
	a.suspendSplit()
	prev := a.doc
	a.syncOpen()
	if len(a.history) > 0 && a.at < len(a.history) {
		a.history = a.history[:a.at+1]
	}
	a.at = len(a.history)
	a.doc = nil
	if s := a.sessions[sp.ID]; s != nil {
		s.doc = nil
	}
	if sp.LastOpen != "" {
		sp.LastOpen = ""
		a.saveState()
	}
	a.retireClosedDocuments(prev)
}

func (a *App) setMorphView(next homeMorphView, act homeMorphAction) {
	defer a.modelChanged()
	h := &a.home
	prev := h.morphView
	h.morphView = next
	h.morphAction = act
	h.submitPending = false
	switch next {
	case homeMorphMenu:
		h.morphGrowing = prev == homeMorphFAB || prev == homeMorphSuccess
	case homeMorphComposer:
		h.morphGrowing = true
		h.morphFocus = true
	default:
		h.morphGrowing = false
	}
}

type homeMorphActionSpec struct {
	id          homeMorphAction
	label       string
	desc        string
	icon        *ui.SVG
	shortcut    string
	key         ui.Key
	multiline   bool
	lines       int
	placeholder string
	choiceTitle string
	choices     []string
	submitLabel string
	emptyHint   string
}

func (a *App) homeMorphActions(hasDocs bool) []homeMorphActionSpec {
	all := []homeMorphActionSpec{
		{
			id:          homeActNote,
			label:       i18n.T("随手速记"),
			desc:        i18n.T("记入今日笔记或灵感摘录"),
			icon:        iconPencil,
			shortcut:    "N",
			key:         ui.KeyN,
			multiline:   true,
			lines:       3,
			placeholder: i18n.T("随手写下一句想法、摘录或待办…"),
			choiceTitle: i18n.T("归入"),
			choices:     []string{i18n.T("今日笔记"), i18n.T("灵感摘录"), i18n.T("待办事项")},
			submitLabel: i18n.T("记下"),
			emptyHint:   i18n.T("先写下一句内容再保存"),
		},
		{
			id:          homeActDoc,
			label:       i18n.T("新建文档"),
			desc:        i18n.T("空白或模板 Markdown 文稿"),
			icon:        iconFile,
			shortcut:    "D",
			key:         ui.KeyD,
			multiline:   false,
			lines:       1,
			placeholder: i18n.T("给新文稿起个标题…"),
			choiceTitle: i18n.T("模板"),
			choices:     []string{i18n.T("空白文稿"), i18n.T("读书笔记"), i18n.T("周复盘")},
			submitLabel: i18n.T("创建文稿"),
			emptyHint:   i18n.T("先给新文稿起个标题"),
		},
		{
			id:          homeActBoard,
			label:       i18n.T("新建白板"),
			desc:        i18n.T("Excalidraw 手绘白板草图"),
			icon:        iconWhiteboard,
			shortcut:    "B",
			key:         ui.KeyB,
			multiline:   false,
			lines:       1,
			placeholder: i18n.T("白板名称，例如：结构草图…"),
			choiceTitle: i18n.T("画布"),
			choices:     []string{i18n.T("点阵纸"), i18n.T("空白纸"), i18n.T("流程图")},
			submitLabel: i18n.T("创建白板"),
			emptyHint:   i18n.T("先输入白板名称"),
		},
	}
	if hasDocs {
		all = append(all, homeMorphActionSpec{
			id:          homeActAsk,
			label:       i18n.T("问问空间"),
			desc:        i18n.T("检索当前空间文稿并回答"),
			icon:        iconSparkles,
			shortcut:    "A",
			key:         ui.KeyA,
			multiline:   true,
			lines:       2,
			placeholder: i18n.T("想从当前空间的文稿里查什么？"),
			submitLabel: i18n.T("开始提问"),
			emptyHint:   i18n.T("先输入你想检索的问题"),
		})
	}
	return all
}

func (a *App) submitHomeMorph(sp *space.Space, spec homeMorphActionSpec) {
	c := ui.Current()
	if sp == nil || sp.IsExternal() {
		return
	}
	h := &a.home
	draft := &a.session(sp.ID).morphDrafts[spec.id]
	val := strings.TrimSpace(draft.text)
	if val == "" {
		draft.invalid = true
		draft.shakeAt = c.Now()
		h.morphFocus = true
		return
	}
	now := today()

	switch spec.id {
	case homeActNote:
		rel, err := a.appendQuickCapture(sp, val, draft.choice, now)
		if err != nil {
			a.notify("保存失败。%v", err)
			return
		}
		h.justCaptured = rel
		h.successText = i18n.T("已记下")
	case homeActDoc:
		rel, err := a.createDeskDoc(sp, val, draft.choice)
		if err != nil {
			a.notify("新建「%s」失败。%v", val, err)
			return
		}
		h.justCaptured = rel
		h.successText = i18n.T("已创建")
		c.ToastAction(fmt.Sprintf(i18n.T("已创建《%s》"), vault.Title(rel)), i18n.T("打开"), func() {
			a.openIn(sp, rel)
		})
	case homeActBoard:
		rel, err := a.createDeskBoard(sp, val, draft.choice)
		if err != nil {
			a.notify("新建白板失败。%v", err)
			return
		}
		h.justCaptured = rel
		h.successText = i18n.T("已创建")
		c.ToastAction(fmt.Sprintf(i18n.T("已创建《%s》"), vault.Title(rel)), i18n.T("打开"), func() {
			a.openIn(sp, rel)
		})
	case homeActAsk:
		a.qa.input = val
		a.qa.open = true
		a.qa.focusInput = true
		h.successText = i18n.T("已就绪")
	}

	draft.text = ""
	draft.invalid = false
	h.beaverNodAt = c.Now()
	h.successAt = c.Now()
	a.setMorphView(homeMorphSuccess, spec.id)
}

func (a *App) appendQuickCapture(sp *space.Space, text string, choice int, now time.Time) (string, error) {
	stamp := now.Format("15:04")
	entry := stamp + " · " + text
	separator := "\n\n"
	var rel string
	var created bool
	var err error
	if choice == 1 {
		rel = "灵感摘录.md"
		switch {
		case i18n.English():
			rel = "Ideas Inbox.md"
		case i18n.Traditional():
			rel = "靈感摘錄.md"
		}
		entry = "- **" + stamp + "** " + strings.ReplaceAll(text, "\n", " ")
		separator = "\n"
		created, err = a.createCaptureFile(sp, rel, "# "+vault.Title(rel)+"\n\n"+entry+"\n")
	} else {
		if choice == 2 {
			entry = "- [ ] " + strings.ReplaceAll(text, "\n", " ")
		}
		rel, created, err = a.ensureDailyNote(sp, now, entry)
	}
	if err != nil {
		return "", err
	}
	if !created {
		if err := a.appendDeskEntry(sp, rel, entry, separator); err != nil {
			return "", err
		}
	}
	if choice != 1 {
		sp.SetExpanded(templates.Folder(), true)
	}
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	return rel, nil
}

// appendDeskEntry saves only the capture target. The normal document save path
// checks for external edits, preserves line endings and records version history.
func (a *App) appendDeskEntry(sp *space.Space, rel, entry, separator string) error {
	d := a.residentDocument(sp.ID, rel)
	if d != nil {
		if d.ed.ReadOnly {
			return errors.New(i18n.T("只读"))
		}
		d.waitAsyncSave()
	}
	raw, err := vault.Read(sp.Root, rel)
	if err != nil {
		return err
	}
	if d == nil {
		// Keep the original Markdown bytes when appending to a closed file.
		d = a.openDoc(sp, rel, raw, vault.IsMarkdown(rel))
		defer d.close()
	}
	if d.loadErr != nil {
		return d.loadErr
	}
	if d.conflict || d.diskText != raw {
		return errConflict
	}
	if d.missing {
		return errMissing
	}
	if d.source && !d.isArcmd() {
		d.ensureSourceInit()
		d.flushSourcePreviewEdits(true)
		before := d.preview
		d.preview = strings.TrimRight(before, "\r\n") + separator + entry + "\n"
		if err := d.save(); err != nil {
			d.preview = before
			d.noteSourceText()
			return err
		}
	} else {
		d.ed.UnmarkText()
		d.syncSourceToModel()
		engine := d.ed.Engine
		anchor, caret := d.ed.Positions()
		engine.InsertAt(len(engine.Doc.Blocks), editor.ImportMarkdown(entry).Blocks...)
		engine.SetSelection(anchor, caret)
		d.refreshSourceFromModel()
		if err := d.save(); err != nil {
			engine.Undo()
			d.refreshSourceFromModel()
			return err
		}
	}
	return nil
}

func (a *App) createDeskDoc(sp *space.Space, title string, choice int) (string, error) {
	var body string
	switch choice {
	case 1:
		if i18n.English() {
			body = fmt.Sprintf("# %s\n\n## Key Ideas\n\n\n## Highlights & Notes\n\n", title)
		} else {
			body = fmt.Sprintf(i18n.T("# %s\n\n## 核心观点\n\n\n## 摘录与思考\n\n"), title)
		}
	case 2:
		if i18n.English() {
			body = fmt.Sprintf("# %s\n\n## Highlights\n\n\n## Next Week\n\n", title)
		} else {
			body = fmt.Sprintf(i18n.T("# %s\n\n## 本周进展\n\n\n## 下周计划\n\n"), title)
		}
	default:
		body = fmt.Sprintf("# %s\n\n", title)
	}
	rel, err := vault.CreateFile(sp.Root, "", title, ".md", a.formatNewMarkdown(body))
	if err != nil {
		return "", err
	}
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	return rel, nil
}

func (a *App) createDeskBoard(sp *space.Space, title string, choice int) (string, error) {
	scene := whiteboard.NewScene()
	if choice == 1 {
		scene.AppState.GridModeEnabled = new(false)
	} else if choice == 2 {
		scene = whiteboard.StarterScene()
	}
	content, err := whiteboard.ExportEmbeddedSVG(scene, whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		return "", err
	}
	rel, err := vault.CreateFile(sp.Root, "", title, vault.ExtWhiteboard, content)
	if err != nil {
		return "", err
	}
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	return rel, nil
}

// spaceHomeView renders the Space Desk inside the rounded paper card when no
// document is open in an ordinary Space.
func (a *App) spaceHomeView(sp *space.Space, cardWidth float32) {
	c := ui.Current()
	now := today()
	uiNow := c.Now()
	h := &a.home
	if h.activeSpaceID != sp.ID {
		h.activeSpaceID = sp.ID
		h.openFolder = ""
		h.openSubfolder = ""
		h.folderFilter = ""
		h.footprintOpen = false
		h.footprintShown = false
		h.footprintHeight = 0
		h.rowShown = [4]string{}
		h.rowWasVisible = [4]bool{}
		h.rowMeasuredH = [4]float32{}
		h.drawerAnimating = false
		h.lastOpenRowPlus1 = 0
		h.revealActive = false
		h.revealPending = false
		h.submitPending = false
		h.selectedDay = time.Time{}
	}
	if h.rangeMode == "" || h.rangeMode == "7d" || h.rangeMode == "30d" || h.rangeMode == "cal" {
		h.rangeMode = "week"
	}
	if a.modalBlocksSidebarKeys() && (h.morphView == homeMorphMenu || h.morphView == homeMorphComposer) {
		h.morphView = homeMorphFAB
		h.morphGrowing = false
		h.submitPending = false
	}
	if h.morphView == homeMorphSuccess {
		if a.reduceMotion {
			if uiNow.Sub(h.successAt) >= homeMorphResetDur {
				h.morphView = homeMorphFAB
			} else {
				a.wakeModelAfter(homeMorphResetDur - uiNow.Sub(h.successAt))
			}
		} else if rem := homeMorphResetDur - uiNow.Sub(h.successAt); rem > 0 {
			if uiNow.Sub(h.successAt) < 420*time.Millisecond {
				a.wakeModelAfter(16 * time.Millisecond)
			} else {
				a.wakeModelAfter(rem)
			}
		} else {
			h.morphView = homeMorphFAB
		}
	}

	// Single-key shortcuts directly on the Space Desk when no input has focus.
	// Mount them conditionally so they never claim plain letters (n/c) or Esc
	// while the quick-note composer, the AI assistant input, or a modal is active.
	canTakeDeskShortcuts := func() bool {
		a.watchModel()
		return h.morphView == homeMorphFAB &&
			!h.unlinkedOpen &&
			!(a.preview.shown != nil && !a.preview.closing) &&
			!a.modalBlocksSidebarKeys() &&
			!a.qaInputFocused()
	}
	shortcut := func(key ui.Key, fn func()) {
		ui.Shortcut(0, key, func() {
			if h.morphView == homeMorphFAB &&
				!h.unlinkedOpen &&
				!(a.preview.shown != nil && !a.preview.closing) &&
				!a.modalBlocksSidebarKeys() &&
				!a.qaInputFocused() &&
				!c.FocusTakesText() {
				fn()
				a.modelChanged()
			}
		})
	}
	ui.Show(func() bool {
		return canTakeDeskShortcuts() && (h.openFolder != "" || h.footprintOpen)
	}, func() {
		shortcut(ui.KeyEscape, func() {
			if h.openFolder != "" {
				if h.openSubfolder != "" {
					h.openSubfolder = ""
					h.folderFilter = ""
				} else {
					h.openFolder = ""
					h.folderFilter = ""
					h.lastOpenRowPlus1 = 0
					h.revealActive = false
					h.revealPending = false
				}
			} else {
				h.footprintOpen = false
			}
		})
	})
	ui.Show(canTakeDeskShortcuts, func() {
		shortcut(ui.KeyN, func() { a.setMorphView(homeMorphComposer, homeActNote) })
		shortcut(ui.KeyC, func() { a.setMorphView(homeMorphMenu, h.morphAction) })
	})
	pal := spaceDeskColors(a.look.Dark, a.look)
	root := ui.ScrollView().Key("space-desk-scroll").Style(style.Grow(1), style.MinHeight(0), style.Background(pal.deskBg)).TrackScroll(h.scroll.Track())
	size := root.Size()
	ui.Watch(h.scroll.Y, func(y, _ float32) {
		if h.revealActive && !h.revealPending && math.Abs(float64(y-h.revealLastY)) > 1.5 {
			h.revealActive = false
		}
	})
	type deskData struct {
		width   float32
		cache   spaceHomeCacheKey
		loading bool
	}
	root.Children(func() {
		ui.DynamicOn(func() deskData {
			a.watchModel()
			data := a.ensureSpaceHomeData(sp, now)
			width := size.Get().Width
			if width <= 0 {
				width = cardWidth
			}
			return deskData{width, h.cacheKey, data.loading}
		}, func(state deskData) {
			cardWidth := state.width
			data := a.ensureSpaceHomeData(sp, now)
			compact := cardWidth < 940
			padX := float32(36)
			padTop := float32(28)
			if compact {
				padX = 20
				padTop = 20
			}
			innerMaxW := float32(1080)
			contentW := min(innerMaxW, max(280, cardWidth-2*padX))

			rootBounds := root.Bounds()

			ui.Column().Key("space-desk-outer").Style(style.Width(style.Percent(100)), style.MinHeight(style.Percent(100)), style.Align(style.Center), style.Padding(padTop, padX, 24, padX)).Children(func() {
				desk := ui.Column().Key("space-desk").Style(style.Width(contentW), style.Grow(1))
				desk.Children(func() {
					a.renderDeskHeader(sp, data, pal, compact, now)

					if data.loading || data.err != nil {
						return
					}

					a.renderHomeFootprintSlot(sp, data, pal, contentW, compact, now)

					secGap := float32(20)
					if compact {
						secGap = 16
					}
					if len(data.cards) > 0 {
						ui.Box().Style(style.Height(secGap))
						a.renderHomeRecentDocs(sp, data, pal, contentW, compact, now)
					}

					if len(data.folders) > 0 {
						ui.Box().Style(style.Height(secGap))
						a.renderHomeFolders(sp, data, pal, contentW, rootBounds, compact, now)
					}
				})
			})
		})
		ui.Effect(func() {
			a.watchModel()
			if !h.revealActive {
				return
			}
			uiNow := c.Now()
			if h.openFolder == "" {
				h.revealActive = false
				h.revealPending = false
				return
			}
			if !h.revealPending && math.Abs(float64(h.scroll.Y()-h.revealLastY)) > 1.5 {
				h.revealActive = false
				return
			}
			wantY := h.scroll.Y()
			if h.revealOverflow > 0 && h.revealHeadroom > 0 {
				wantY = min(h.scroll.MaxY(), h.scroll.Y()+min(h.revealOverflow, h.revealHeadroom))
			}
			if a.reduceMotion {
				if h.revealPending {
					h.revealPending = false
					a.wakeModelAfter(time.Second / 60)
				} else {
					h.scroll.SetY(wantY)
					h.revealLastY = h.scroll.Y()
					h.revealActive = false
				}
				return
			}
			if h.drawerAnimating {
				h.revealPending = false
			}
			dt := uiNow.Sub(h.revealAt).Seconds()
			if dt < 0 {
				dt = 0
			} else if dt > 0.25 {
				dt = 0.25
			}
			h.revealAt = uiNow
			if dt > 0 && wantY > h.scroll.Y()+0.5 {
				alpha := 1 - float32(math.Exp(-dt/0.075))
				h.scroll.SetY(h.scroll.Y() + (wantY-h.scroll.Y())*alpha)
			}
			h.revealLastY = h.scroll.Y()
			if uiNow.Sub(h.revealStart) > 950*time.Millisecond {
				h.scroll.SetY(wantY)
				h.revealLastY = h.scroll.Y()
				h.revealActive = false
			} else if h.revealPending || h.drawerAnimating || wantY > h.scroll.Y()+0.5 {
				a.wakeModelAfter(time.Second / 60)
			} else {
				h.scroll.SetY(wantY)
				h.revealLastY = h.scroll.Y()
				h.revealActive = false
			}
		})
	})
}

func formatHomeGreeting(hour int) string {
	switch {
	case hour >= 5 && hour < 12:
		return i18n.T("早上好，这里是 ArcMD")
	case hour >= 12 && hour < 14:
		return i18n.T("中午好，这里是 ArcMD")
	case hour >= 14 && hour < 18:
		return i18n.T("下午好，这里是 ArcMD")
	default:
		return i18n.T("晚上好，这里是 ArcMD")
	}
}

func formatHomeHeaderDate(t time.Time) string {
	if i18n.English() {
		return t.Format("Jan 2 · Monday")
	}
	weekdays := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return fmt.Sprintf("%d 月 %d 日 · %s", int(t.Month()), t.Day(), weekdays[t.Weekday()])
}

func (a *App) renderDeskHeader(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, compact bool, now time.Time) {
	h := &a.home
	clockNow := a.now
	if clockNow.IsZero() {
		clockNow = time.Now()
	}

	greetFont := "Songti SC"
	switch {
	case i18n.English():
		greetFont = "Georgia"
	case i18n.Traditional():
		greetFont = "Songti TC"
	}
	greetSize := float32(30)
	if compact {
		greetSize = 24
	}

	header := ui.Row().Key("desk-letterhead").Style(style.Width(style.Percent(100)), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(16), style.Wrap(true))

	var slot ui.Element
	header.Children(func() {
		ui.Column().Key("lh-copy").Style(style.Grow(1), style.MinWidth(220), style.Gap(4)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Wrap(true)).Children(func() {
				ui.Text(formatHomeHeaderDate(clockNow)).Style(style.FontSize(13), style.TextColor(pal.faint), style.SingleLine(true))

				if !data.loading && data.err == nil && data.totalDocs > 0 {
					wStart, wEnd := homeRangeBounds("week", time.Time{}, now)
					weekDocs, weekWords := 0, 0
					for _, doc := range data.allDocs {
						if dateWithinRange(doc.modified, wStart, wEnd) {
							weekDocs++
							weekWords += doc.words
						}
					}
					var pulse string
					if weekDocs > 0 {
						pulse = fmt.Sprintf(i18n.T("本周 %d 篇更新 · %s"), weekDocs, formatTotalWords(weekWords))
					} else {
						pulse = fmt.Sprintf(i18n.T("共 %d 篇文稿 · %s"), data.totalDocs, formatTotalWords(data.totalWords))
					}
					if data.longestStreak > 0 {
						pulse += " · " + fmt.Sprintf(i18n.T("连续 %d 天"), data.longestStreak)
					}

					toggle := ui.Row().Key("home-footprint-toggle").Style(style.Height(22), style.Padding(0, 7), style.Radius(6), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
						Label(i18n.T("写作足迹")).Tooltip(i18n.T("写作足迹"))
					over := hoverState(toggle)
					toggle.Style(style.Dynamic(func() style.Attr {
						a.watchModel()
						if h.footprintOpen {
							return style.Background(pal.accentSoft)
						}
						if over.Get() {
							return style.Background(pal.subtleBg)
						}
						return style.Background(style.Transparent)
					}))
					toggleInk := func() style.Color {
						a.watchModel()
						if h.footprintOpen {
							return pal.accent
						}
						if over.Get() {
							return pal.muted
						}
						return pal.faint
					}
					toggle.Children(func() {
						ui.Text(pulse).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(toggleInk), style.SingleLine(true))
						ui.Icon(func() *ui.SVG {
							a.watchModel()
							if h.footprintOpen {
								return iconChevronUp
							}
							return iconChevronDown
						}).Style(style.FontSize(11.5), style.TextColor(toggleInk), style.NoShrink(true))
					})
					toggle.OnClick(func() {
						h.footprintOpen = !h.footprintOpen
						a.modelChanged()
					})
				}
			})
			ui.Text(formatHomeGreeting(clockNow.Local().Hour())).Style(style.Font(greetFont), style.FontSize(greetSize), style.FontWeight(600), style.TextColor(pal.ink), style.SingleLine(true))
		})

		ui.Row().Key("lh-right").Style(style.Align(style.Center), style.Gap(10), style.NoShrink(true)).Children(func() {
			pillW := float32(228)
			if compact {
				pillW = 190
			}
			searchPill := ui.Row().Key("home-search-pill").Style(style.Width(pillW), style.Height(36), style.Radius(18), style.Padding(0, 4, 0, 13), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer), style.Background(pal.subtleBg), style.BorderWidth(1), style.BorderColor(pal.subtleBorder)).Focusable().Role(ui.RoleButton).Label(i18n.T("搜索或打开文档…"))

			searchPill.Style(style.Hover(style.Background(pal.sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorderHover)))
			searchPill.Children(func() {
				ui.Icon(iconSearch).Style(style.FontSize(13.5), style.TextColor(pal.faint), style.NoShrink(true))
				ui.Text(i18n.T("搜索文档…")).Style(style.FontSize(12.5), style.TextColor(pal.muted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Box().Style(style.Width(28), style.Height(28)).Style(style.Radius(14), style.Background(pal.accent), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Icon(homeArrowUpIcon).Style(style.FontSize(13), style.TextColor(pal.successInk))
				})
			})
			searchPill.OnClick(func() {
				a.openPalette()
			})

			slot = ui.Box().Key("home-morph-slot").Style(style.Width(homeMorphFabW), style.Height(homeMorphFabH)).Style(style.NoShrink(true))
		})
	})

	if slot.Valid() {
		type morphState struct {
			view     homeMorphView
			action   homeMorphAction
			scrolled bool
		}
		ui.DynamicOn(func() morphState {
			a.watchModel()
			return morphState{h.morphView, h.morphAction, h.scroll.Y() > 40}
		}, func(m morphState) {
			a.renderActionMorphOverlay(sp, slot, data.totalDocs > 0, m.scrolled, pal)
			if m.view == homeMorphSuccess {
				ui.OnCleanup(ui.Current().After(homeMorphResetDur, func() { a.setMorphView(homeMorphFAB, h.morphAction) }))
			}
		})
	}
}

func (a *App) renderActionMorphOverlay(sp *space.Space, slot ui.Element, hasDocs, scrolled bool, pal spaceDeskPalette) {
	c := ui.Current()
	h := &a.home
	if h.morphView == homeMorphFAB && scrolled {
		return
	}
	actions := a.homeMorphActions(hasDocs)
	if h.morphMenuIdx >= len(actions) {
		h.morphMenuIdx = 0
	}

	targetW := float32(homeMorphFabW)
	targetH := float32(homeMorphFabH)
	radius := float32(9)

	var activeSpec homeMorphActionSpec
	for _, s := range actions {
		if s.id == h.morphAction {
			activeSpec = s
			break
		}
	}
	if activeSpec.label == "" && len(actions) > 0 {
		activeSpec = actions[0]
		h.morphAction = activeSpec.id
		h.submitPending = false
	}

	switch h.morphView {
	case homeMorphMenu:
		targetW = homeMorphMenuW
		targetH = 48 + float32(len(actions))*54 + 8
		radius = 22
	case homeMorphComposer:
		targetW = homeMorphComposerW
		fieldH := float32(42)
		if activeSpec.multiline {
			fieldH = float32(activeSpec.lines)*22 + 20
		}
		choiceH := float32(0)
		if len(activeSpec.choices) > 0 {
			choiceH = 62
		}
		targetH = 48 + fieldH + choiceH + 46 + 22
		radius = 24
	}

	ui.AttachTo(slot, ui.Placement{Side: ui.SideBottom, Align: style.End, Offset: -homeMorphFabH}, func(surface ui.Element) {
		surface.Key("home-morph-surface").Style(style.Overflow(style.Clip))

		springOpt := ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0}
		if h.morphGrowing {
			springOpt = ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: 0.14}
		}
		surface.Style(style.Width(targetW), style.Height(targetH), style.Radius(radius), ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: springOpt}, Size: true}))
		switch h.morphView {
		case homeMorphFAB, homeMorphSuccess:
			surface.Style(style.Background(pal.sheetBg)).Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: pal.sheetShadow})).
				DrawOver(func(p *ui.Painter, r ui.Rect) { p.Border(r, pal.line, 1, radius) })
		default:
			r := radius
			surface.Style(style.Background(style.Transparent)).
				Material(uiglass.Blur{Radius: 28}).
				Style(style.BorderWidth(1), style.BorderColor(pal.morphCardBorder)).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 20, Blur: 48, Spread: -4, Color: pal.morphCardShadow})).
				Draw(func(p *ui.Painter, box ui.Rect) {
					paintSpaceDeskPopoverGlass(p, box, r, pal)
				})
		}

		// Dismiss open Menu or Composer on outside pointer press.
		surface.OnPressOutside(func() {
			if h.morphView == homeMorphMenu || h.morphView == homeMorphComposer {
				a.setMorphView(homeMorphFAB, h.morphAction)
				return
			}
		})

		compTheme := documentTheme(pal.dark).WithAccent(pal.accent)
		compTheme.Focus = pal.accent.Alpha(0.24)
		compTheme.FocusRingWidth = 2
		compTheme.FocusRingOffset = 0
		surface.Children(func() {
			switch h.morphView {
			case homeMorphFAB:
				label := i18n.T("记一笔")
				btn := a.button("morph-fab-btn", "", sbtnGhost, false).Label(label).
					Style(style.Width(homeMorphFabW), style.Height(homeMorphFabH)).Style(style.Radius(radius), style.Padding(0, 9, 0, 9), style.Gap(6), style.Justify(style.Start)).
					FocusRingColor(pal.accent).FocusRingOffset(-2).
					Tooltip(i18n.T("新建与速记") + " (N)")
				btn.Style(style.Pressed(style.Background(pal.accentSoft)))
				{
					btn.Style(style.Hover(style.Background(pal.sheetHoverTop)))
				}
				btn.Children(func() {
					ui.Icon(iconPlus).Style(style.FontSize(14), style.TextColor(pal.accent))
					ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(pal.ink), style.NoWrap(true))
					ui.Spacer()
					ui.Box().Style(style.Width(17), style.Height(17)).Style(style.Radius(4), style.BorderWidth(1), style.BorderColor(pal.lineStrong), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text("N").Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.muted), style.NoWrap(true))
					})
				})
				btn.OnClick(func() {
					a.setMorphView(homeMorphMenu, h.morphAction)
				})

			case homeMorphSuccess:
				btn := ui.Row().Key("morph-ok-btn").Style(style.Width(homeMorphFabW), style.Height(homeMorphFabH)).
					Style(style.Padding(0, 14, 0, 14), style.Gap(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					Role(ui.RoleButton).Label(h.successText)
				prog := float32(1)
				if !a.reduceMotion {
					el := c.Now().Sub(h.successAt)
					prog = min(1, max(0, float32(el)/float32(320*time.Millisecond)))
				}
				btn.Children(func() {
					checkBox := ui.Box().Key("morph-check").Style(style.Width(18), style.Height(18))
					checkBox.Draw(func(p *ui.Painter, r ui.Rect) {
						scale := r.W / 24
						p.Transform(ui.Translation(r.X, r.Y).Around(0, 0), func() {
							p.Transform(ui.Scaling(scale, scale).Around(0, 0), func() {
								trimmed := homeCheckPath.Trim(0, prog)
								trimmed.Cap(ui.RoundCap).Join(ui.RoundJoin)
								p.StrokePath(trimmed, 2.4, pal.accent)
							})
						})
					})
					ui.Text(h.successText).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.ink), style.NoWrap(true))
				})
				btn.OnClick(func() {
					a.setMorphView(homeMorphMenu, h.morphAction)
				})

			case homeMorphMenu:
				menuIdx := ui.NewSignal(h.morphMenuIdx)
				setMenuIdx := func(idx int) {
					if len(actions) == 0 {
						return
					}
					idx = max(0, min(idx, len(actions)-1))
					h.morphMenuIdx = idx
					menuIdx.Set(idx)
				}
				ui.Show(func() bool {
					a.watchModel()
					return !(a.preview.shown != nil && !a.preview.closing) && !a.modalBlocksSidebarKeys() && !a.qaInputFocused()
				}, func() {
					ui.Shortcut(0, ui.KeyEscape, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() {
							a.setMorphView(homeMorphFAB, h.morphAction)
						}
					})
					ui.Shortcut(0, ui.KeyDown, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() && len(actions) > 0 {
							setMenuIdx((menuIdx.Peek() + 1) % len(actions))
						}
					})
					ui.Shortcut(0, ui.KeyUp, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() && len(actions) > 0 {
							setMenuIdx((menuIdx.Peek() - 1 + len(actions)) % len(actions))
						}
					})
					ui.Shortcut(0, ui.KeyHome, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() && len(actions) > 0 {
							setMenuIdx(0)
						}
					})
					ui.Shortcut(0, ui.KeyEnd, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() && len(actions) > 0 {
							setMenuIdx(len(actions) - 1)
						}
					})
					ui.Shortcut(0, ui.KeyEnter, func() {
						if !a.modalBlocksSidebarKeys() && !c.FocusTakesText() && len(actions) > 0 {
							a.setMorphView(homeMorphComposer, actions[menuIdx.Peek()].id)
						}
					})
					for idx, act := range actions {
						ui.Shortcut(0, act.key, func() {
							if c.Modifiers() == 0 && !a.modalBlocksSidebarKeys() && !c.FocusTakesText() {
								setMenuIdx(idx)
								a.setMorphView(homeMorphComposer, act.id)
							}
						})
					}
				})

				ui.Column().Key("morph-menu-face").Style(style.Width(homeMorphMenuW), style.Padding(10, 8, 8, 8)).Children(func() {
					ui.Row().Key("morph-menu-head").Style(style.Height(30), style.Padding(0, 4, 0, 8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						ui.Text(i18n.T("新建与速记")).Style(style.FontSize(13), style.FontWeight(650), style.TextColor(pal.muted), style.NoWrap(true))
						closeBtn := ui.Box().Key("morph-menu-close").Style(style.Width(28), style.Height(28)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("关闭"))
						closeBtn.Style(style.Hover(style.Background(pal.subtleBg)))
						closeBtn.Children(func() {
							ui.Icon(iconX).Style(style.FontSize(15), style.TextColor(pal.faint))
						})
						closeBtn.OnClick(func() {
							a.setMorphView(homeMorphFAB, h.morphAction)
						})
					})

					listBox := ui.Column().Key("morph-menu-list").Style(style.Gap(2)).Role(ui.RoleMenu).Label(i18n.T("快捷新建动作"))
					hlTarget := func() float32 { return float32(menuIdx.Get()) * 54 }
					var hlY func() float32
					if a.reduceMotion {
						hlY = func() float32 { return float32(menuIdx.Peek()) * 54 }
						ui.Effect(func() { menuIdx.Get(); listBox.Repaint() })
					} else {
						hlSpring := ui.Spring(hlTarget, ui.SpringOptions{Duration: 110 * time.Millisecond, Bounce: 0})
						hlY = hlSpring.Peek
						ui.Effect(func() { hlSpring.Get(); listBox.Repaint() })
					}
					listBox.Draw(func(p *ui.Painter, r ui.Rect) {
						pill := ui.Rect{X: r.X, Y: r.Y + hlY(), W: r.W, H: 52}
						p.Fill(pill, pal.subtleBg, 13)
					})
					listBox.Children(func() {
						for idx, act := range actions {
							item := act
							i := idx
							active := func() bool { return menuIdx.Get() == i }
							row := ui.Row().Key(fmt.Sprintf("morph-act-%d", item.id)).Style(style.Height(52), style.Padding(0, 10), style.Radius(13), style.Gap(11), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleMenuItem).Label(item.label)
							row.OnHover(func(in bool) {
								if in {
									setMenuIdx(i)
								}
							})
							row.OnFocus(func(focused bool) {
								if focused {
									setMenuIdx(i)
								}
							})
							row.Children(func() {
								ui.Box().Style(style.Width(34), style.Height(34)).Style(style.Radius(10), style.Background(pal.accentSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
									ui.Icon(item.icon).Style(style.FontSize(16), style.TextColor(pal.accent))
								})
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
									ui.Text(item.label).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(pal.ink), style.SingleLine(true))
									ui.Text(item.desc).Style(style.FontSize(12), style.TextColor(pal.faint), style.SingleLine(true))
								})
								kbdBg := func() style.Color {
									if active() {
										return pal.morphPillBg
									}
									return pal.morphTrackBg
								}
								kbdInk := func() style.Color {
									if active() {
										return pal.ink
									}
									return pal.muted
								}
								ui.Box().Style(style.Padding(2, 7), style.Radius(6), style.Background(kbdBg), style.NoShrink(true)).Children(func() {
									ui.Text(item.shortcut).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(kbdInk), style.NoWrap(true))
								})
							})
							row.OnClick(func() {
								setMenuIdx(i)
								a.setMorphView(homeMorphComposer, item.id)
							})
						}
					})
				})

			case homeMorphComposer:
				ui.Shortcut(0, ui.KeyEscape, func() {
					a.setMorphView(homeMorphMenu, h.morphAction)
					return
				})
				draft := &a.session(sp.ID).morphDrafts[activeSpec.id]
				if len(activeSpec.choices) > 0 && draft.choice >= len(activeSpec.choices) {
					draft.choice = 0
				}

				shakeX := float32(0)
				if !draft.shakeAt.IsZero() && !a.reduceMotion {
					const shakeDur = 280 * time.Millisecond
					if el := c.Now().Sub(draft.shakeAt); el >= 0 && el < shakeDur {
						u := float64(el) / float64(shakeDur)
						shakeX = float32(math.Sin(u*math.Pi*4)*(1-u)) * 4.5
						a.wakeModelAfter(16 * time.Millisecond)
					} else {
						draft.shakeAt = time.Time{}
					}
				}

				ui.Themed(compTheme).Key("morph-comp-theme").Style(style.Background(style.Transparent)).Children(func() {
					comp := ui.Column().Key(fmt.Sprintf("morph-comp-%d", activeSpec.id)).
						Style(style.Width(homeMorphComposerW), style.Padding(12, 14, 14, 14)).Style(style.Translate(shakeX, 0))
					comp.Children(func() {
						// 1. Header: Back + Title + Close
						ui.Row().Key("comp-head").Style(style.Height(30), style.Margin(0, 0, 8, 0), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								backBtn := ui.Box().Key("morph-back").Style(style.Width(28), style.Height(28)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).
									Label(i18n.T("返回动作菜单")).Tooltip("Esc")
								backBtn.Style(style.Hover(style.Background(pal.subtleBg)))
								backBtn.Children(func() {
									ui.Icon(iconBack).Style(style.FontSize(15), style.TextColor(pal.muted))
								})
								backBtn.OnClick(func() {
									a.setMorphView(homeMorphMenu, h.morphAction)
								})
								ui.Text(activeSpec.label).Style(style.FontSize(14), style.FontWeight(650), style.TextColor(pal.ink), style.NoWrap(true))
							})
							closeBtn := ui.Box().Key("morph-comp-close").Style(style.Width(28), style.Height(28)).Style(style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("关闭"))
							closeBtn.Style(style.Hover(style.Background(pal.subtleBg)))
							closeBtn.Children(func() {
								ui.Icon(iconX).Style(style.FontSize(15), style.TextColor(pal.faint))
							})
							closeBtn.OnClick(func() {
								a.setMorphView(homeMorphFAB, h.morphAction)
							})
						})

						// 2. Input / TextArea field
						borderCol := pal.morphFieldBorder
						if draft.invalid {
							borderCol = pal.accent
						}
						submit := func() { a.submitHomeMorph(sp, activeSpec); a.modelChanged() }
						if activeSpec.multiline {
							in := a.textArea(&draft.text).Lines(activeSpec.lines, activeSpec.lines).Placeholder(activeSpec.placeholder)
							in.Label(activeSpec.label).Style(style.FontSize(14), style.TextColor(pal.ink), style.Background(pal.morphFieldBg), style.Radius(12), style.BorderWidth(1), style.BorderColor(borderCol), style.Padding(9, 12), style.Width(style.Percent(100)))
							in.OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Cmd) {
									submit()
									return true
								}
								return false
							})
							if h.morphFocus {
								in.Focus(ui.FocusOptions{PreventScroll: true})
								h.morphFocus = false
							}
							if in.Focused() {
								in.Style(style.Background(pal.morphFieldFocusBg)).Style(style.BorderColor(pal.accent))
							}
							ui.Effect(func() {
								a.watchModel()
								if h.morphFocus {
									h.morphFocus = false
									in.Focus(ui.FocusOptions{PreventScroll: true})
								}
							})
							in.OnChange(func() {
								if strings.TrimSpace(draft.text) != "" {
									draft.invalid = false
								}
								a.modelChanged()
							})

						} else {
							in := a.textInput(&draft.text).Placeholder(activeSpec.placeholder)
							in.Style(style.Height(40), style.FontSize(14), style.TextColor(pal.ink), style.Background(pal.morphFieldBg), style.Radius(12), style.BorderWidth(1), style.BorderColor(borderCol), style.Padding(8, 12), style.Width(style.Percent(100))).Label(activeSpec.label)

							if h.morphFocus {
								in.Focus(ui.FocusOptions{PreventScroll: true})
								h.morphFocus = false
							}
							if in.Focused() {
								in.Style(style.Background(pal.morphFieldFocusBg)).Style(style.BorderColor(pal.accent))
							}
							ui.Effect(func() {
								a.watchModel()
								if h.morphFocus {
									h.morphFocus = false
									in.Focus(ui.FocusOptions{PreventScroll: true})
								}
							})
							in.OnChange(func() {
								if strings.TrimSpace(draft.text) != "" {
									draft.invalid = false
								}
								a.modelChanged()
							})
							in.OnSubmit(func() {
								submit()
							})
						}

						// 3. Optional Segmented Choices with Spring-Sliding Pill
						if n := len(activeSpec.choices); n > 0 {
							ui.Column().Key("comp-choices").Style(style.Margin(10, 0, 0, 0), style.Gap(5)).Children(func() {
								ui.Text(activeSpec.choiceTitle).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.faint))
								trackW := float32(homeMorphComposerW - 28)
								segW := (trackW - 6) / float32(n)
								track := ui.Row().Key("choice-track").Style(style.Width(trackW), style.Height(34), style.Padding(3), style.Radius(17), style.Background(pal.morphTrackBg)).
									Role(ui.RoleRadioGroup).Label(activeSpec.choiceTitle)
								pillX := ui.Spring(func() float32 { a.watchModel(); return float32(draft.choice) * segW }, ui.SpringOptions{Duration: 210 * time.Millisecond, Bounce: .08})
								ui.Effect(func() { pillX.Get(); track.Repaint() })
								track.Draw(func(p *ui.Painter, r ui.Rect) {
									pr := ui.Rect{X: r.X + 3 + pillX.Peek(), Y: r.Y + 3, W: segW, H: r.H - 6}
									p.Shadow(pr, 14, 0, 1, 4, 0, pal.morphPillShadow)
									p.Fill(pr, pal.morphPillBg, 14)
								})
								track.Children(func() {
									for idx, ch := range activeSpec.choices {
										ci := idx
										checked := func() bool { a.watchModel(); return ci == draft.choice }
										cb := ui.Box().Key(fmt.Sprintf("ch-%d", ci)).Style(style.Grow(1), style.Basis(0), style.Height(28), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Focusable().
											Role(ui.RoleRadio).Checked(checked).Label(ch)
										cb.Children(func() {
											ui.Text(ch).Style(
												style.FontSize(12.5),
												style.FontWeight(func() style.Weight {
													if checked() {
														return 650
													}
													return 500
												}),
												style.TextColor(func() style.Color {
													if checked() {
														return pal.ink
													}
													return pal.muted
												}),
												style.SingleLine(true),
											)
										})
										cb.OnClick(func() {
											draft.choice = ci
											h.morphFocus = true
											a.modelChanged()
										})
									}
								})
							})
						}

						// 4. Footer: Status/Error Hint + High-Contrast Submit Pill
						ui.Row().Key("comp-foot").Style(style.Margin(12, 0, 0, 0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
							ui.DynamicOn(func() bool { a.watchModel(); return draft.invalid }, func(invalid bool) {
								hint := i18n.T("按回车立即创建")
								if activeSpec.multiline {
									hint = i18n.T("回车直接提交 · Shift+回车换行")
								}
								hintCol := pal.faint
								hintWeight := 400
								if invalid {
									hint = activeSpec.emptyHint
									hintCol = pal.accent
									hintWeight = 600
								}
								ui.Text(hint).Style(style.FontSize(12), style.FontWeight(style.Weight(hintWeight)), style.TextColor(hintCol), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))

							})
							sub := ui.Row().Key("morph-submit").Style(style.Height(34), style.Padding(0, 15), style.Radius(17), style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Background(pal.morphSubmitBg), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(activeSpec.submitLabel)
							sub.Style(style.Hover(style.Opacity(0.92)))
							sub.Children(func() {
								ui.Text(activeSpec.submitLabel).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(pal.morphSubmitInk), style.NoWrap(true))
								ui.Icon(iconCornerDownLeft).Style(style.FontSize(13.5), style.TextColor(pal.morphSubmitInk))
							})
							sub.OnClick(func() {
								submit()
							})
						})

					})
				})
			}
		})
	})
}

func homeRangeBounds(rangeMode string, selectedDay, now time.Time) (start, end time.Time) {
	if !selectedDay.IsZero() {
		d := time.Date(selectedDay.Year(), selectedDay.Month(), selectedDay.Day(), 0, 0, 0, 0, selectedDay.Location())
		return d, d
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch rangeMode {
	case "today":
		return todayStart, todayStart
	case "month":
		return todayStart.AddDate(0, 0, -29), todayStart
	default:
		return todayStart.AddDate(0, 0, -6), todayStart
	}
}

func dateWithinRange(ts, start, end time.Time) bool {
	if ts.IsZero() {
		return false
	}
	d := time.Date(ts.Local().Year(), ts.Local().Month(), ts.Local().Day(), 0, 0, 0, 0, start.Location())
	return !d.Before(start) && !d.After(end)
}

func (a *App) renderHomeFootprintSlot(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, contentW float32, compact bool, now time.Time) {
	h := &a.home
	slot := ui.Column().Key("home-footprint-slot").Style(style.Width(style.Percent(100)), style.NoShrink(true))
	slot.Children(func() {
		homeDrawer(func() string {
			a.watchModel()
			if h.footprintOpen {
				return "footprint"
			}
			return ""
		}, func(_ string) ui.Element {
			pad := float32(14)
			if compact {
				pad = 10
			}
			inner := ui.Column().Key("home-footprint-inner").Style(style.Width(style.Fill), style.Padding(pad, 0, 0, 0), style.NoShrink(true))
			inner.Children(func() { a.renderHomeHeatmapCard(sp, data, pal, contentW, compact, now) })
			return inner
		}, func(key string, height float32, moving bool) {
			h.footprintShown = key != ""
			h.footprintHeight = height
		})
	})
}

// homeDrawer retains its contents while closing so their measured height can
// drive the exit. Switching folders in a row replaces just that drawer.
func homeDrawer(selected func() string, build func(string) ui.Element, measured func(string, float32, bool)) {
	shown := ui.NewSignal(ui.Untrack(selected))
	progress := ui.NewAnimated(b2f(shown.Peek() != ""), homeDrawerOpenAnim)
	ui.Watch(selected, func(key, _ string) {
		if key != "" {
			shown.Set(key)
			progress.Animate(1, homeDrawerOpenAnim)
		} else {
			progress.Animate(0, homeDrawerCloseAnim)
		}
	})
	ui.Watch(func() bool {
		sel := selected()
		settled := progress.Settled()
		val := progress.Get()
		return settled && val == 0 && sel == ""
	}, func(done, _ bool) {
		if done {
			shown.Set("")
			measured("", 0, false)
		}
	})
	ui.DynamicOn(shown.Get, func(key string) {
		if key == "" {
			return
		}
		clip := ui.Column().Style(style.Width(style.Fill), style.Overflow(style.Clip))
		clip.Children(func() {
			inner := build(key)
			size := inner.Size()
			inner.IgnoreInput(func() bool { return selected() == "" })
			clip.Style(style.Dynamic(func() style.Attr {
				if progress.Settled() && progress.Get() == 1 {
					return style.Of()
				}
				return style.Height(size.Get().Height * progress.Get())
			}))
			inner.Style(style.Opacity(func() float32 { return min(1, progress.Get()*1.45) }), style.Y(func() float32 { return -8 * (1 - progress.Get()) }))
			ui.Effect(func() { measured(key, size.Get().Height, !progress.Settled()) })
		})
	})

}

func (a *App) renderHomeRecentDocs(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, contentW float32, compact bool, now time.Time) {
	h := &a.home
	cols := 4
	if contentW < 480 {
		cols = 1
	} else if contentW < 860 {
		cols = 2
	}
	const gap = float32(16)
	limit := min(4, len(data.cards))

	var unlinkedBtn ui.Element
	ui.Column().Key("home-recent").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		ui.Row().Key("recent-head").Style(style.Width(style.Percent(100)), style.Align(style.Baseline), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(i18n.T("最近编辑")).Style(style.FontSize(16.5), style.FontWeight(650), style.TextColor(pal.ink))
			if len(data.cards) > limit {
				moreBtn := ui.Box().Key("recent-all").Style(style.Padding(2, 6), style.Margin(0, -6, 0, 0), style.Radius(6), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("全部文档"))
				moreBtn.Style(style.Hover(style.Background(pal.subtleBg)))
				moreBtn.Children(func() {
					ui.Text(i18n.T("全部文档")).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(pal.accent), style.NoWrap(true))
				})
				moreBtn.OnClick(func() {
					a.openPalette()
				})
			}
		})

		ui.Box().Key("recent-grid").Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(gap), style.Width(style.Percent(100))).Children(func() {
			for i := 0; i < limit; i++ {
				a.renderHomeRecentCard(sp, data.cards[i], pal, compact, now)
			}
		})

		if len(data.tags) > 0 || len(data.unlinked) > 0 {
			ui.Row().Key("recent-meta").Style(style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				if len(data.tags) > 0 {
					paper := documentTheme(pal.dark).Background
					deskBadges := spaceTagBadges(a.activeLookForBadges(pal.dark), paper, pal.ink, pal.dark)
					maxTags := min(5, len(data.tags))
					for i := 0; i < maxTags; i++ {
						tc := data.tags[i]
						bs := deskBadges[wiki.TagSlot(tc.Name, editor.TagPaletteSize)]
						bg := bs.Fill
						chip := ui.Row().Key("ftag:"+tc.Name).Style(style.Height(24), style.PaddingStart(9), style.PaddingEnd(10), style.Radius(6), style.Gap(5), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label("#" + tc.Name)
						chip.Style(style.Hover(style.Background(bs.HoverFill)))
						chip.Style(style.Background(bg))
						chip.Children(func() {
							ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.NoShrink(true), style.Background(bs.Dot))
							ui.Text(tc.Name).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(bs.Text), style.SingleLine(true))
							ui.Textf("%d", tc.Count).Style(style.FontSize(11.5), style.TextColor(bs.Text.Alpha(0.86)), style.NoWrap(true))
						})
						chip.OnClick(func() {
							a.openPalette()
							a.palette.query = "#" + tc.Name
						})
					}
				}
				if n := len(data.unlinked); n > 0 {
					label := fmt.Sprintf(i18n.T("%d 个双链待创建文档 →"), n)
					unlinkedBtn = ui.Box().Key("unlinked-trigger").Style(style.Padding(3, 8), style.Radius(6), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(label)
					unlinkedOver := hoverState(unlinkedBtn)
					unlinkedBtn.Style(style.Dynamic(func() style.Attr {
						a.watchModel()
						if h.unlinkedOpen {
							return style.Background(pal.accentSoft)
						}
						if unlinkedOver.Get() {
							return style.Background(pal.subtleBg)
						}
						return style.Background(style.Transparent)
					}))
					unlinkedBtn.Children(func() {
						ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(pal.accent), style.NoWrap(true))
					})
					unlinkedBtn.OnClick(func() {
						h.unlinkedOpen = !h.unlinkedOpen
						a.modelChanged()
					})
				} else {
					h.unlinkedOpen = false
				}
			})
		} else {
			h.unlinkedOpen = false
		}
	})

	a.renderUnlinkedPopover(sp, data, h, unlinkedBtn, pal)
}

func (a *App) renderHomeRecentCard(sp *space.Space, item spaceHomeCard, pal spaceDeskPalette, compact bool, now time.Time) {
	detail := item.kindDetail
	if detail == "" {
		detail = fmt.Sprintf("%s %s", formatCommaInt(item.words), i18n.T("字"))
	}
	tip := item.rel + " · " + item.modified.Local().Format("2006-01-02 15:04") + " · " + detail
	cardH := float32(142)
	if compact {
		cardH = 134
	}
	dt := documentTheme(pal.dark)
	pg := pageStyle(pal.dark)

	card := ui.Column().Key("recent:"+item.rel).Style(style.Width(style.Percent(100)), style.Height(cardH), style.Radius(16), style.Padding(11, 13, 10, 13), style.Gap(8), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(pal.sheetBorder), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: pal.sheetShadow}), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(item.title).Tooltip(tip)
	card.Style(style.Hover(style.BorderColor(pal.sheetBorderHover), style.Shadow(style.BoxShadow{Y: 8, Blur: 20, Spread: -2, Color: pal.sheetShadowHover}), style.Y(-2.5)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Shadow: true}))
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		paintSpaceDeskSheet(p, r, 16, pal, p.Hovered())
	})

	card.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
			a.renderPaperSheetPreview(item, pal, dt, pg, true)
		})

		ui.Column().Style(style.Gap(2), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
				fileIcon(item.rel, a.iconTitle(sp.ID, item.rel), 13.5)
				ui.Text(item.title).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(pal.ink), style.SingleLine(true), style.MinWidth(0))
			})
			sub := homeTimeAgo(item.modified, now)
			if item.folder != "" {
				sub += " · " + item.folder
			} else if item.kindDetail != "" {
				sub += " · " + item.kindDetail
			} else if item.words > 0 {
				sub += " · " + detail
			}
			ui.Text(sub).Style(style.FontSize(11), style.TextColor(pal.faint), style.SingleLine(true))
		})
	})

	card.OnClick(func() {
		a.open(item.rel)
	})
}

func (a *App) renderHomeHeatmapCard(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, contentW float32, compact bool, now time.Time) {
	h := &a.home
	padY, padX := float32(14), float32(20)
	if compact {
		padY, padX = 12, 16
	}
	availW := max(180, contentW-2*padX)
	rangeStart, rangeEnd := homeRangeBounds(h.rangeMode, h.selectedDay, now)

	card := ui.Column().Key("home-heatmap-card").Style(style.Width(style.Percent(100)), style.Radius(20), style.Padding(padY, padX), style.Gap(8), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(pal.sheetBorder), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: pal.sheetShadow})).
		Draw(func(p *ui.Painter, r ui.Rect) {
			paintSpaceDeskSheet(p, r, 20, pal, false)
		})
	card.Children(func() {
		ui.Row().Key("heat-head").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10), style.Wrap(true)).Children(func() {
			ui.Row().Style(style.Align(style.Baseline), style.Gap(8), style.Wrap(true)).Children(func() {
				ui.Text(i18n.T("足迹")).Style(style.FontSize(16), style.FontWeight(650), style.TextColor(pal.ink))
				ui.Text(i18n.T("点任意一天查看当天更新，再点一次取消。")).Style(style.FontSize(11.5), style.TextColor(pal.faint))
			})
			ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
				meta := fmt.Sprintf(i18n.T("近一年 %d 次更新 · 最长连续 %d 天"), data.halfDocs, data.longestStreak)
				ui.Text(meta).Style(style.FontSize(11.5), style.TextColor(pal.faint), style.SingleLine(true))
				closeBtn := ui.Box().Key("footprint-close").Style(style.Width(24), style.Height(24)).Style(style.Radius(12), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.subtleBg), style.BorderWidth(1), style.BorderColor(pal.subtleBorder), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("收起足迹"))
				closeBtn.Style(style.Hover(style.Background(pal.sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorderHover)))
				closeBtn.Children(func() {
					ui.Icon(iconX).Style(style.FontSize(12), style.TextColor(pal.muted))
				})
				closeBtn.OnClick(func() {
					h.footprintOpen = false
					a.modelChanged()
				})
			})
		})

		a.renderHalfYearCalendar(sp, data, pal, availW, compact, now, rangeStart, rangeEnd)
	})
}

var (
	homeDrawerOpenAnim   = ui.Animation{Duration: 360 * time.Millisecond, Ease: ui.CubicBezier(0.32, 0.72, 0, 1)}
	homeDrawerCloseAnim  = ui.Animation{Duration: 280 * time.Millisecond, Ease: ui.CubicBezier(0.32, 0.72, 0, 1)}
	homeDrawerResizeAnim = ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.CubicBezier(0.32, 0.72, 0, 1)}
	homeFolderLiftAnim   = ui.Animation{Duration: 340 * time.Millisecond, Ease: ui.CubicBezier(0.34, 1.3, 0.5, 1)}
)

func (a *App) renderHomeFolders(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, contentW float32, rootBounds ui.Rect, compact bool, now time.Time) {
	h := &a.home
	h.rowAnimating = [4]bool{}
	h.drawerAnimating = false
	h.revealOverflow = 0
	h.revealHeadroom = 0
	rangeStart, rangeEnd := homeRangeBounds(h.rangeMode, h.selectedDay, now)
	highlightDays := 7
	if !h.selectedDay.IsZero() || h.rangeMode == "today" {
		highlightDays = 1
	} else if h.rangeMode == "month" {
		highlightDays = 14
	}

	ui.Column().Key("home-folders").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		ui.Row().Key("folders-head").Style(style.Width(style.Percent(100)), style.Align(style.Baseline), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(i18n.T("文件夹近况")).Style(style.FontSize(16.5), style.FontWeight(650), style.TextColor(pal.ink))
			allBtn := ui.Box().Key("folders-all").Style(style.Padding(2, 6), style.Margin(0, -6, 0, 0), style.Radius(6), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("全部文档"))
			allBtn.Style(style.Hover(style.Background(pal.subtleBg)))
			allBtn.Children(func() {
				ui.Text(i18n.T("全部文档")).Style(style.FontSize(12.5), style.FontWeight(550), style.TextColor(pal.accent), style.NoWrap(true))
			})
			allBtn.OnClick(func() {
				a.openPalette()
			})
		})

		cols := 4
		if contentW < 480 {
			cols = 1
		} else if contentW < 860 {
			cols = 2
		}
		const gap = float32(16)
		colW := (contentW - gap*float32(max(0, cols-1))) / float32(max(1, cols))

		for start := 0; start < len(data.folders); start += cols {
			rowIdx := start / cols
			end := min(len(data.folders), start+cols)
			rowFolders := data.folders[start:end]

			rowGroup := ui.Column().Key(fmt.Sprintf("folder-row-group-%d", start)).Style(style.Width(style.Percent(100)))

			rowGroup.Children(func() {
				ui.Box().Key(fmt.Sprintf("folder-row-%d", start)).Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(gap), style.Width(style.Percent(100))).Children(func() {
					for _, f := range rowFolders {
						a.renderFolderCard(f, rowIdx, pal, highlightDays, rangeStart, rangeEnd, now)
					}
				})

				slot := ui.Column().Key(fmt.Sprintf("folder-drawer-slot-%d", start)).Style(style.Width(style.Percent(100)), style.NoShrink(true))
				selected := func() string {
					a.watchModel()
					for _, f := range rowFolders {
						if f.rel == h.openFolder {
							return f.rel
						}
					}
					return ""
				}
				slot.Children(func() {
					homeDrawer(selected, func(key string) ui.Element {
						col := slices.IndexFunc(rowFolders, func(f spaceHomeFolder) bool { return f.rel == key })
						arrow := colW*(float32(col)+.5) + float32(col)*gap
						drawer := ui.Column().Style(style.Width(style.Fill), style.NoShrink(true))
						drawer.Children(func() {
							type filter struct{ folder, kind string }
							ui.DynamicOn(func() filter { a.watchModel(); return filter{h.openSubfolder, h.folderFilter} }, func(filter) {
								a.renderExpandedFolderDrawer(sp, rowFolders[col], arrow, contentW, pal, compact, now, 1, true)
							})
						})
						return drawer
					}, func(key string, height float32, moving bool) {
						visible := key != ""
						if rowIdx < len(h.rowShown) {
							h.rowWasVisible[rowIdx] = visible
							h.rowMeasuredH[rowIdx] = height
							h.rowShown[rowIdx] = key
							h.rowAnimating[rowIdx] = moving
							h.drawerAnimating = slices.Contains(h.rowAnimating[:], true)
						}
						if visible && h.revealActive && h.revealPending {
							rowGroup.ScrollIntoView(ui.ScrollIntoViewOptions{})
							h.revealPending = false
						}
					})
				})
			})
		}
	})
}

func homeFolderStatus(f spaceHomeFolder, now time.Time) (string, bool) {
	if f.docCount == 0 || f.lastModified.IsZero() {
		return i18n.T("还没有文档"), false
	}
	if sameCalendarDay(f.lastModified, now) {
		return i18n.T("今天更新"), true
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	modDay := time.Date(f.lastModified.Local().Year(), f.lastModified.Local().Month(), f.lastModified.Local().Day(), 0, 0, 0, 0, now.Location())
	days := int(todayStart.Sub(modDay) / (24 * time.Hour))
	if days <= 6 {
		return i18n.T("本周更新"), true
	}
	return fmt.Sprintf(i18n.T("%d 天前"), days), true
}

func (a *App) renderFolderCard(f spaceHomeFolder, rowIdx int, pal spaceDeskPalette, highlightDays int, rangeStart, rangeEnd, now time.Time) {
	c := ui.Current()
	h := &a.home
	fc := homeFolderPalette(f.hueIdx, pal.dark)
	expanded := func() bool { a.watchModel(); return h.openFolder == f.rel }

	card := ui.Column().Key("folder:"+f.rel).Style(style.Padding(14, 0, 0, 0), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(f.name)
	over := hoverState(card)
	lift := ui.AnimateTo(func() float32 { a.watchModel(); return b2f(over.Get() || h.openFolder == f.rel) }, homeFolderLiftAnim)
	ui.Effect(func() { lift.Get(); card.Repaint() })
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		// Top-left folder tab
		p.Fill(ui.Rect{X: r.X + 14, Y: r.Y, W: 64, H: 20}, fc.tab, 8)
		// Top-right peeking paper sheets
		liftY := -3.5 * lift.Peek()
		sheet1 := ui.Rect{X: max(r.X+88, r.X+r.W-72), Y: r.Y + 4 + liftY, W: 34, H: 20}
		sheet2 := ui.Rect{X: max(r.X+98, r.X+r.W-52), Y: r.Y + 2 + liftY*1.2, W: 34, H: 22}
		p.Fill(sheet1, fc.paper, 5)
		p.Border(sheet1, fc.paperRule, 1, 5)
		p.Fill(sheet2, fc.paper, 5)
		p.Border(sheet2, fc.paperRule, 1, 5)
	})

	card.Children(func() {
		body := ui.Column().Key("folder-body").Style(style.Width(style.Percent(100)), style.Radius(16), style.Padding(16), style.Gap(10), style.Background(style.Transparent), style.BorderWidth(func() float32 {
			if expanded() {
				return 1.5
			}
			return 1
		}), style.BorderColor(func() style.Color {
			if !expanded() && over.Get() {
				return fc.edgeActive.Alpha(.55)
			}
			if expanded() {
				return fc.edgeActive
			}
			return fc.edge
		}), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: pal.sheetShadow})).
			Draw(func(p *ui.Painter, r ui.Rect) {
				p.FillGradient(r, ui.LinearGradient{
					Angle: 170,
					Stops: []ui.GradientStop{
						{Color: fc.plateTop, At: 0},
						{Color: fc.plateBot, At: 1},
					},
				}, 16)
			})
		body.Children(func() {
			statusText, activeStatus := homeFolderStatus(f, now)
			dotColor := pal.faint
			if activeStatus {
				dotColor = fc.statusDot
			}
			ui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				ui.Text(f.name).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(pal.ink), style.SingleLine(true), style.MinWidth(0))
				ui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6)).Style(style.Radius(3), style.Background(dotColor))
					ui.Text(statusText).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(dotColor), style.NoWrap(true))
				})
			})

			meta := fmt.Sprintf(i18n.T("%d 篇文稿 · %s"), f.docCount, formatTotalWords(f.totalWords))
			ui.Text(meta).Style(style.FontSize(12), style.TextColor(pal.muted), style.SingleLine(true))

			// 14-day activity sparkbars
			ui.Box().Key("folder-bars").Style(style.Width(style.Percent(100)), style.Height(28)).Draw(func(p *ui.Painter, r ui.Rect) {
				maxBar := 1
				for _, v := range f.bars14 {
					if v > maxBar {
						maxBar = v
					}
				}
				const barGap = float32(3)
				bw := max(3, (r.W-13*barGap)/14)
				for i, v := range f.bars14 {
					bh := float32(3)
					if v > 0 {
						bh = max(5, (float32(v)/float32(maxBar))*r.H)
					}
					col := fc.bar
					if v == 0 {
						col = fc.bar.Alpha(0.32)
					} else if i < 14-highlightDays {
						col = fc.bar.Alpha(0.48)
					}
					bx := r.X + float32(i)*(bw+barGap)
					by := r.Y + r.H - bh
					p.Fill(ui.Rect{X: bx, Y: by, W: bw, H: bh}, col, 2)
				}
			})

			growth := 0
			for _, it := range f.items {
				if dateWithinRange(it.modified, rangeStart, rangeEnd) {
					growth++
				}
			}
			chipText := i18n.T("这段时间没动")
			if growth > 0 {
				chipText = fmt.Sprintf(i18n.T("+%d 篇更新"), growth)
			}
			ui.Row().Children(func() {
				ui.Box().Style(style.Padding(2, 8), style.Radius(6), style.Background(pal.subtleBg)).Children(func() {
					ui.Text(chipText).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.muted), style.NoWrap(true))
				})
			})

			recentText := i18n.T("还没有文档，点进去新建一篇吧")
			if len(f.recentTitles) > 0 {
				recentText = fmt.Sprintf(i18n.T("最近：%s"), strings.Join(f.recentTitles, "、"))
			}
			ui.Text(recentText).Style(style.FontSize(11.5), style.TextColor(pal.faint), style.SingleLine(true))
		})
	})

	card.OnClick(func() {
		if expanded() {
			h.openFolder = ""
			h.lastOpenRowPlus1 = 0
			h.revealActive = false
			h.revealPending = false
		} else {
			h.openFolder = f.rel
			if h.lastOpenRowPlus1 != rowIdx+1 {
				h.lastOpenRowPlus1 = rowIdx + 1
				h.revealActive = true
				h.revealPending = true
				h.revealStart = c.Now()
				h.revealAt = c.Now()
				h.revealLastY = h.scroll.Y()
				a.wakeModelAfter(time.Second / 60)
			}
		}
		h.openSubfolder = ""
		h.folderFilter = ""
		a.modelChanged()
	})
}

func homeParentDir(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return "."
}

func (a *App) renderExpandedFolderDrawer(sp *space.Space, f spaceHomeFolder, arrowX, contentW float32, pal spaceDeskPalette, compact bool, now time.Time, openProg float32, wantOpen bool) ui.Element {
	h := &a.home
	activeDir := f.rel
	if h.openSubfolder != "" && within(h.openSubfolder, f.rel) {
		activeDir = h.openSubfolder
	} else {
		h.openSubfolder = ""
	}
	createDir := activeDir
	if createDir == "." {
		createDir = ""
	}

	// Collect immediate child subfolders of activeDir (root "." only lists its direct files to keep folder cards distinct)
	var childDirs []string
	if activeDir != "." {
		seenSub := make(map[string]bool)
		for _, sub := range f.subfolders {
			if homeParentDir(sub) == activeDir && !seenSub[sub] {
				seenSub[sub] = true
				childDirs = append(childDirs, sub)
			}
		}
	}

	var dirDocs []spaceHomeCard
	kindCounts := map[string]int{}
	for _, it := range f.items {
		if homeParentDir(it.rel) == activeDir {
			dirDocs = append(dirDocs, it)
			kindCounts[it.kind]++
		}
	}
	kindTypes := 0
	for _, k := range []string{"md", "board", "db", "pdf", "book", "mdz"} {
		if kindCounts[k] > 0 {
			kindTypes++
		}
	}
	otherCount := kindCounts["pdf"] + kindCounts["book"] + kindCounts["mdz"]

	var shownDocs []spaceHomeCard
	for _, it := range dirDocs {
		switch h.folderFilter {
		case "md":
			if it.kind != "md" {
				continue
			}
		case "board":
			if it.kind != "board" {
				continue
			}
		case "db":
			if it.kind != "db" {
				continue
			}
		case "other":
			if it.kind != "pdf" && it.kind != "book" && it.kind != "mdz" {
				continue
			}
		}
		shownDocs = append(shownDocs, it)
	}

	fc := homeFolderPalette(f.hueIdx, pal.dark)

	wrap := ui.Column().Key("folder-drawer-inner").Style(style.Width(style.Percent(100)), style.NoShrink(true), style.Padding(18, 0, 0, 0)).Draw(func(p *ui.Painter, r ui.Rect) {
		// Diamond caret pointing up to the active folder card
		tipX := min(max(r.X+24, r.X+arrowX), r.X+r.W-24)
		tipY := r.Y + 10
		var caret ui.Path
		caret.MoveTo(tipX-8, r.Y+18)
		caret.LineTo(tipX, tipY)
		caret.LineTo(tipX+8, r.Y+18)
		caret.Close()
		p.FillPath(&caret, pal.sheetGlassTop)
		p.StrokePath(&caret, 1, pal.sheetBorder)
	})
	if !wantOpen {
		wrap.IgnoreInput(true)
	}
	if !a.reduceMotion && openProg < 0.999 {
		fade := min(1, max(0, openProg*1.45))
		slideY := (1 - openProg) * -10
		scale := 0.975 + 0.025*openProg
		originX := float32(0.5)
		if contentW > 0 {
			originX = min(1, max(0, arrowX/contentW))
		}
		wrap.Style(style.Origin(originX, 0)).Style(ui.LiveOpacity(fade)).Style(style.Translate(0, slideY)).Style(style.Scale(scale))
	}
	wrap.Children(func() {
		drawer := ui.Column().Key("folder-drawer").Style(style.Width(style.Percent(100)), style.Radius(20), style.Padding(18, 20), style.Gap(14), style.Background(style.Transparent), style.BorderWidth(1), style.BorderColor(pal.sheetBorder), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: pal.cardShadow})).
			Draw(func(p *ui.Painter, r ui.Rect) {
				paintSpaceDeskSheet(p, r, 20, pal, false)
			})
		drawer.Children(func() {
			// Header bar: breadcrumb/title + count on left, actions + close on right
			ui.Row().Key("drawer-head").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12), style.Wrap(true)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(8), style.MinWidth(0)).Children(func() {
					ui.Icon(iconFolderOpen).Style(style.FontSize(17), style.TextColor(fc.bar), style.NoShrink(true))
					if activeDir != f.rel {
						back := ui.Box().Key("drawer-back").Style(style.Padding(2, 6), style.Radius(6), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("返回上一级"))
						back.Style(style.Hover(style.Background(pal.subtleBg)))
						back.Children(func() {
							ui.Text(f.name).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(pal.muted), style.SingleLine(true))
						})
						back.OnClick(func() {
							parent := homeParentDir(activeDir)
							if parent == "." || parent == f.rel {
								h.openSubfolder = ""
							} else {
								h.openSubfolder = parent
							}
							h.folderFilter = ""
						})
						ui.Text("/").Style(style.FontSize(14), style.TextColor(pal.faint))
						ui.Text(path.Base(activeDir)).Style(style.FontSize(15), style.FontWeight(650), style.TextColor(pal.ink), style.SingleLine(true))
					} else {
						ui.Text(f.name).Style(style.FontSize(15.5), style.FontWeight(650), style.TextColor(pal.ink), style.SingleLine(true))
					}
					ui.Textf(i18n.T("%d 篇文稿"), len(dirDocs)).Style(style.FontSize(12), style.TextColor(pal.faint), style.NoWrap(true))
				})

				ui.Row().Key("drawer-actions").Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
					newDirBtn := ui.Row().Key("drawer-new-folder").Style(style.Height(30), style.Padding(0, 11), style.Radius(15), style.Gap(5), style.Align(style.Center), style.Background(pal.subtleBg), style.BorderWidth(1), style.BorderColor(pal.subtleBorder), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("新建文件夹"))
					newDirBtn.Style(style.Hover(style.Background(pal.sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorderHover)))
					newDirBtn.Children(func() {
						ui.Icon(iconFolderPlus).Style(style.FontSize(13.5), style.TextColor(pal.ink))
						ui.Text(i18n.T("新建文件夹")).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(pal.ink), style.NoWrap(true))
					})
					newDirBtn.OnClick(func() {
						a.newFolder(createDir)
					})

					newDocBtn := ui.Row().Key("drawer-new-doc").Style(style.Height(30), style.Padding(0, 12), style.Radius(15), style.Gap(5), style.Align(style.Center), style.Background(pal.accentSoft), style.BorderWidth(1), style.BorderColor(pal.accent.Alpha(0.35)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("新建文稿"))
					newDocInk := hoverValue(hoverState(newDocBtn), pal.accent, pal.successInk)
					newDocBtn.Style(style.Hover(style.Background(pal.accent)))
					newDocBtn.Children(func() {
						ui.Icon(iconFilePlus).Style(style.FontSize(13.5), style.TextColor(newDocInk))
						ui.Text(i18n.T("新建文稿")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(newDocInk), style.NoWrap(true))
					})
					newDocBtn.OnClick(func() {
						a.newDoc(createDir)
					})

					closeBtn := ui.Box().Key("drawer-close").Style(style.Width(30), style.Height(30)).Style(style.Radius(15), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.subtleBg), style.BorderWidth(1), style.BorderColor(pal.subtleBorder), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("关闭展开面板"))
					closeBtn.Style(style.Hover(style.Background(pal.sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorderHover)))
					closeBtn.Children(func() {
						ui.Icon(iconX).Style(style.FontSize(14), style.TextColor(pal.muted))
					})
					closeBtn.OnClick(func() {
						h.openFolder = ""
						h.openSubfolder = ""
						h.folderFilter = ""
						h.lastOpenRowPlus1 = 0
						h.revealActive = false
						h.revealPending = false
					})
				})
			})

			// Type filter pills (shown only when >1 type exists in this folder)
			if kindTypes > 1 {
				ui.Row().Key("drawer-filters").Style(style.Wrap(true), style.Gap(6)).Children(func() {
					type filterOpt struct {
						id, label string
						count     int
					}
					opts := []filterOpt{{"", i18n.T("全部"), len(dirDocs)}}
					if kindCounts["md"] > 0 {
						opts = append(opts, filterOpt{"md", i18n.T("文档"), kindCounts["md"]})
					}
					if kindCounts["board"] > 0 {
						opts = append(opts, filterOpt{"board", i18n.T("白板"), kindCounts["board"]})
					}
					if kindCounts["db"] > 0 {
						opts = append(opts, filterOpt{"db", i18n.T("数据库"), kindCounts["db"]})
					}
					if otherCount > 0 {
						opts = append(opts, filterOpt{"other", i18n.T("阅读"), otherCount})
					}
					for _, opt := range opts {
						oid := opt.id
						active := h.folderFilter == oid
						chip := ui.Row().Key("dfilter:"+oid).Style(style.Height(26), style.Padding(0, 10), style.Radius(13), style.Gap(5), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(opt.label)
						if active {
							chip.Style(style.Background(pal.accentSoft)).Style(style.BorderWidth(1), style.BorderColor(pal.accent.Alpha(0.45)))
						} else {
							chip.Style(style.Background(pal.subtleBg)).Style(style.BorderWidth(1), style.BorderColor(pal.subtleBorder))
							chip.Style(style.Hover(style.Background(pal.sheetBg)))
						}
						ink := pal.muted
						if active {
							ink = pal.accent
						}
						chip.Children(func() {
							ui.Text(opt.label).Style(style.FontSize(12), style.FontWeight(550), style.TextColor(ink), style.NoWrap(true))
							ui.Textf("%d", opt.count).Style(style.FontSize(11), style.TextColor(ink.Alpha(0.8)), style.NoWrap(true))
						})
						chip.OnClick(func() {
							h.folderFilter = oid
						})
					}
				})
			}

			if len(childDirs) == 0 && len(shownDocs) == 0 {
				ui.Column().Key("drawer-empty").Style(style.Width(style.Percent(100)), style.Padding(24, 16), style.Gap(10), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(i18n.T("这个文件夹里还没有文稿")).Style(style.FontSize(13.5), style.TextColor(pal.muted))
					btn := ui.Row().Key("drawer-empty-new").Style(style.Height(32), style.Padding(0, 14), style.Radius(16), style.Gap(6), style.Align(style.Center), style.Background(pal.accentSoft), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("新建第一篇文稿"))
					ink := hoverValue(hoverState(btn), pal.accent, pal.successInk)
					btn.Style(style.Hover(style.Background(pal.accent)))
					btn.Children(func() {
						ui.Icon(iconFilePlus).Style(style.FontSize(13.5), style.TextColor(ink))
						ui.Text(i18n.T("新建第一篇文稿")).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(ink), style.NoWrap(true))
					})
					btn.OnClick(func() {
						a.newDoc(createDir)
					})
				})
				return
			}

			tileCols := max(2, min(6, int((contentW-40+14)/148)))
			if contentW < 420 {
				tileCols = 2
			}
			ui.Box().Key("drawer-grid").Style(style.Columns(style.Repeat(tileCols, style.Fr(1))), style.Gap(14), style.Width(style.Percent(100))).Children(func() {
				for _, sub := range childDirs {
					subCount := 0
					for _, it := range f.items {
						if within(it.rel, sub) {
							subCount++
						}
					}
					a.renderFolderSubTile(sub, subCount, f.hueIdx, pal)
				}
				for _, item := range shownDocs {
					a.renderFolderFileTile(sp, item, pal, compact, now)
				}
			})
		})
	})
	return wrap
}

func (a *App) renderFolderSubTile(subRel string, itemCount, hueIdx int, pal spaceDeskPalette) {
	h := &a.home
	fc := homeFolderPalette(hueIdx, pal.dark)
	name := path.Base(subRel)
	tile := ui.Column().Key("dsub:"+subRel).Style(style.Gap(7), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(name)
	over := hoverState(tile)
	lift := ui.AnimateTo(func() float32 { return b2f(over.Get()) }, homeFolderLiftAnim)
	tile.Children(func() {
		sheet := ui.Box().Key("sub-art").Style(style.Width(style.Percent(100)), style.Height(138), style.Padding(12, 0, 0, 0)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + 8, Y: r.Y, W: 44, H: 14}, fc.tab, 6)
			liftY := -3.5 * lift.Peek()
			p.Fill(ui.Rect{X: r.X + 14, Y: r.Y + 6 + liftY, W: max(20, r.W-28), H: 38}, fc.paper, 5)
			body := ui.Rect{X: r.X, Y: r.Y + 12, W: r.W, H: max(40, r.H-12)}
			p.FillGradient(body, ui.LinearGradient{
				Angle: 170,
				Stops: []ui.GradientStop{
					{Color: fc.plateTop, At: 0},
					{Color: fc.plateBot, At: 1},
				},
			}, 12)
			border := fc.edge
			if over.Peek() {
				border = fc.edgeActive
			}
			p.Border(body, border, 1, 12)
		})
		ui.Effect(func() { lift.Get(); over.Get(); sheet.Repaint() })
		sheet.Children(func() {
			ui.Column().Style(style.Grow(1), style.Padding(18, 12, 10, 12), style.Justify(style.End)).Children(func() {
				ui.Textf(i18n.T("%d 项"), itemCount).Style(style.FontSize(11.5), style.FontWeight(550), style.TextColor(pal.muted))
			})
		})
		ui.Column().Style(style.Gap(1)).Children(func() {
			ui.Text(name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(pal.ink), style.SingleLine(true))
			ui.Text(i18n.T("文件夹")).Style(style.FontSize(11), style.TextColor(pal.faint), style.SingleLine(true))
		})
	})
	tile.OnClick(func() {
		h.openSubfolder = subRel
		h.folderFilter = ""
	})
}

func (a *App) renderFolderFileTile(sp *space.Space, item spaceHomeCard, pal spaceDeskPalette, compact bool, now time.Time) {
	tileBg, tileBorder, badgeBg, badgeInk := homeFileTileColors(item.kind, pal.dark)
	badgeLabel := item.kindBadge
	if badgeLabel == "" {
		switch item.kind {
		case "board":
			badgeLabel = i18n.T("白板")
		case "db":
			badgeLabel = "DB"
		default:
			badgeLabel = "MD"
		}
	}
	detail := item.kindDetail
	if detail == "" {
		detail = fmt.Sprintf("%s %s", formatCommaInt(item.words), i18n.T("字"))
	}
	tip := item.rel + " · " + item.modified.Local().Format("2006-01-02 15:04") + " · " + detail
	wrap := ui.Column().Key("dfile:"+item.rel).Style(style.Gap(7), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(item.title).Tooltip(tip)
	over := hoverState(wrap)
	hoverT := ui.AnimateTo(func() float32 { return b2f(over.Get()) }, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
	dt := documentTheme(pal.dark)
	pg := pageStyle(pal.dark)

	wrap.Children(func() {
		sheet := ui.Column().Key("tile-sheet").Style(style.Width(style.Percent(100)), style.Height(138), style.Radius(12), style.Padding(11, 11, 9, 11), style.Overflow(style.Clip), style.Background(tileBg), style.BorderWidth(1), style.BorderColor(tileBorder), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 7, Spread: 0, Color: pal.sheetShadow}))
		sheet.Style(style.Y(func() float32 { return -2.5 * hoverT.Get() }), style.BorderColor(hoverValue(over, tileBorder, pal.sheetBorderHover)), style.Shadow(hoverValue(over, style.BoxShadow{Y: 2, Blur: 7, Color: pal.sheetShadow}, style.BoxShadow{Y: 6, Blur: 16, Spread: -2, Color: pal.sheetShadowHover})))
		sheet.Children(func() {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
				switch item.kind {
				case "board", "db":
					a.renderPaperSheetPreview(item, pal, dt, pg, true)
				default:
					ui.Box().Style(style.Width(style.Percent(44)), style.Height(5), style.Radius(2.5), style.Background(pal.lineStrong), style.Margin(0, 0, 7, 0))
					ex := strings.TrimSpace(item.excerpt)
					if ex == "" {
						ex = item.title
					}
					ui.Text(ex).Style(style.FontSize(11.5), style.LineHeight(1.48), style.TextColor(pal.muted), style.MaxLines(4))
				}
			})
			ui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Margin(4, 0, 0, 0)).Children(func() {
				ui.Box().Style(style.Padding(1, 6), style.Radius(4), style.Background(badgeBg)).Children(func() {
					ui.Text(badgeLabel).Style(style.FontSize(10.5), style.FontWeight(700), style.TextColor(badgeInk), style.NoWrap(true))
				})
			})
		})

		ui.Column().Style(style.Gap(1)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
				fileIcon(item.rel, a.iconTitle(sp.ID, item.rel), 13.5)
				ui.Text(item.title).Style(style.FontSize(13), style.FontWeight(550), style.TextColor(pal.ink), style.SingleLine(true), style.MinWidth(0))
			})
			sub := homeTimeAgo(item.modified, now)
			if item.words > 0 {
				sub += " · " + detail
			}
			ui.Text(sub).Style(style.FontSize(11), style.TextColor(pal.faint), style.SingleLine(true))
		})
	})

	wrap.OnClick(func() {
		a.open(item.rel)
	})
}

func (a *App) renderPaperSheetPreview(item spaceHomeCard, pal spaceDeskPalette, dt *ui.Theme, pg editor.Page, compact bool) {
	switch item.kind {
	case "board":
		canvas := ui.Box().Key("wb-canvas").Style(style.Grow(1), style.Width(style.Percent(100)))
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			// Respect the stored canvas background in the thumbnail, too.
			if item.boardScene == nil || item.boardScene.AppState.GridVisible() {
				for y := r.Y + 4; y < r.Y+r.H-2; y += 10 {
					for x := r.X + 4; x < r.X+r.W-2; x += 10 {
						p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, pal.wbDot, 0.75)
					}
				}
			}
			if item.boardScene != nil && len(item.boardScene.Elements) > 0 {
				editor.PaintSceneFit(p, r, item.boardScene, pg.Whiteboard, dt, 6)
				return
			}
			// Minimal schematic motif when a whiteboard is freshly created and empty
			cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
			leftBox := ui.Rect{X: cx - 58, Y: cy - 22, W: 48, H: 26}
			botBox := ui.Rect{X: cx - 18, Y: cy + 8, W: 54, H: 22}
			p.Fill(leftBox, pal.accentSoft, 6)
			p.Border(leftBox, pal.accent, 1.3, 6)
			p.Fill(botBox, pal.sheetBg, 6)
			p.Border(botBox, pal.muted, 1.3, 6)
			var cir ui.Path
			cir.Circle(cx+44, cy-9, 13)
			p.StrokePath(&cir, 1.3, pal.muted)
			p.Line(leftBox.X+leftBox.W, cy-9, cx+31, cy-9, 1.2, pal.muted)
		})

	case "db":
		ui.Column().Key("db-mini").Style(style.Grow(1), style.Gap(0)).Children(func() {
			ui.Row().Style(style.Height(20), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderColor(pal.line), style.Padding(0, 2, 3, 2), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(i18n.T("条目")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.faint))
				ui.Text(i18n.T("状态")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.faint))
			})
			maxR := min(3, len(item.dbRows))
			for i := 0; i < maxR; i++ {
				r := item.dbRows[i]
				rowEl := ui.Row().Key(fmt.Sprintf("dbr-%d", i)).Style(style.Height(26), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8), style.Padding(0, 2))
				if i < maxR-1 {
					rowEl.Style(style.BorderWidth(0, 0, 1, 0)).Style(style.BorderColor(pal.line))
				}
				rowEl.Children(func() {
					ui.Text(r.title).Style(style.FontSize(11.5), style.TextColor(pal.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
					if r.status != "" {
						bg, ink := pal.subtleBg, pal.muted
						w := 500
						if r.accent {
							bg, ink = pal.accentSoft, pal.accent
							w = 600
						}
						ui.Box().Style(style.Padding(1, 6), style.Radius(5), style.Background(bg), style.NoShrink(true)).Children(func() {
							ui.Text(r.status).Style(style.FontSize(11), style.FontWeight(style.Weight(w)), style.TextColor(ink), style.SingleLine(true))
						})
					}
				})
			}
		})

	case "pdf", "book", "mdz":
		ui.Column().Key("doc-badge-preview").Style(style.Grow(1), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				ui.Box().Style(style.Padding(1, 6), style.Radius(4), style.Background(pal.accentSoft)).Children(func() {
					ui.Text(item.kindBadge).Style(style.FontSize(11), style.FontWeight(700), style.TextColor(pal.accent), style.NoWrap(true))
				})
				if item.kindDetail != "" {
					ui.Text(item.kindDetail).Style(style.FontSize(11.5), style.TextColor(pal.faint), style.SingleLine(true))
				}
			})
			ex := item.excerpt
			if ex == "" {
				ex = item.title
			}
			lines := 3
			if compact {
				lines = 2
			}
			ui.Text(ex).Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(pal.muted), style.MaxLines(lines))
		})

	default:
		lines := 5
		fontSize := float32(12.5)
		lineH := float32(1.58)
		if compact {
			lines = 3
			fontSize = 12
			lineH = 1.5
		}
		spans := buildExcerptSpans(item.excerpt, pal)
		if len(spans) == 0 {
			spans = []ui.Span{{Text: item.title, Style: style.Of(style.TextColor(pal.faint), style.FontSize(fontSize))}}
		} else {
			for i := range spans {
				spans[i].Style = style.Of(spans[i].Style, style.FontSize(fontSize))
			}
		}
		ui.Spans(spans).Style(style.FontSize(fontSize), style.LineHeight(lineH), style.MaxLines(lines))
	}
}

func buildExcerptSpans(text string, pal spaceDeskPalette) []ui.Span {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	links := wiki.Links(text)
	if len(links) == 0 {
		return []ui.Span{{Text: text, Style: style.Of(style.TextColor(pal.muted), style.FontSize(12.5))}}
	}
	var spans []ui.Span
	pos := 0
	for _, l := range links {
		if l.Start > pos {
			spans = append(spans, ui.Span{Text: text[pos:l.Start], Style: style.Of(style.TextColor(pal.muted), style.FontSize(12.5))})
		}
		spans = append(spans, ui.Span{Text: text[l.Start:l.End], Style: style.Of(style.TextColor(pal.accent), style.FontSize(12.5), style.FontWeight(550))})
		pos = l.End
	}
	if pos < len(text) {
		spans = append(spans, ui.Span{Text: text[pos:], Style: style.Of(style.TextColor(pal.muted), style.FontSize(12.5))})
	}
	return spans
}

type homeCalLabelKey struct {
	label string
	size  float32
	maxW  float32
}

var homeCalLabelCache = struct {
	mu      sync.Mutex
	entries map[homeCalLabelKey]*textlayout.TextLayout
}{
	entries: map[homeCalLabelKey]*textlayout.TextLayout{},
}

func homeCalTextLayout(label string, size, maxW float32) *textlayout.TextLayout {
	key := homeCalLabelKey{label: label, size: size, maxW: maxW}
	homeCalLabelCache.mu.Lock()
	if tl, ok := homeCalLabelCache.entries[key]; ok {
		homeCalLabelCache.mu.Unlock()
		return tl
	}
	homeCalLabelCache.mu.Unlock()

	tl := textlayout.ShapeText(label, style.Of(style.Font("system-ui"), style.FontSize(size)), maxW)

	homeCalLabelCache.mu.Lock()
	if len(homeCalLabelCache.entries) >= 64 {
		homeCalLabelCache.entries = map[homeCalLabelKey]*textlayout.TextLayout{}
	}
	homeCalLabelCache.entries[key] = tl
	homeCalLabelCache.mu.Unlock()
	return tl
}

func (a *App) renderHalfYearCalendar(sp *space.Space, data spaceHomeData, pal spaceDeskPalette, availW float32, compact bool, now, rangeStart, rangeEnd time.Time) {
	h := &a.home
	const (
		rows        = 7
		leftLabelW  = float32(24)
		monthTrackH = float32(17)
	)
	visibleCols := homeCalWeeks
	startCol := 0
	if availW < 580 {
		visibleCols = 26
		startCol = homeCalWeeks - visibleCols
	}
	maxGridW := max(120, availW-leftLabelW)
	gap := float32(3)
	if maxGridW >= 900 {
		gap = 3.5
	} else if maxGridW < 420 {
		gap = 2.5
	}
	cell := (maxGridW - float32(visibleCols-1)*gap) / float32(visibleCols)
	cell = min(14.5, max(7, float32(math.Floor(float64(cell*2)))/2))
	stride := cell + gap
	gridW := float32(visibleCols)*cell + float32(visibleCols-1)*gap
	gridH := float32(rows)*cell + float32(rows-1)*gap
	totalW := leftLabelW + gridW
	totalH := monthTrackH + gridH
	cellRadius := min(float32(3), max(1.8, cell*0.22))

	var calBox ui.Element
	ui.Row().Key("half-year-cal-wrap").Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
		calBox = ui.Box().Key("half-year-cal").Style(style.Width(totalW), style.Height(totalH)).
			Style(style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleImage).Label(i18n.T("文档更新日历"))
	})
	hover := ui.NewSignal(-1)
	calBox.OnHover(func(in bool) {
		if !in {
			hover.Set(-1)
			h.hoverCalIdx = -1
		}
	})
	calBox.OnPointerMove(func(px, py float32) {
		hoverCell := -1
		{
			gx := px - leftLabelW
			gy := py - monthTrackH
			if gx >= 0 && gx <= gridW && gy >= 0 && gy <= gridH {
				col := min(visibleCols-1, max(0, int(gx/stride)))
				row := min(rows-1, max(0, int(gy/stride)))
				idx := (startCol+col)*7 + row
				if idx >= 0 && idx < len(data.calCells) && !data.calCells[idx].isFuture {
					hoverCell = idx
				}
			}
		}
		h.hoverCalIdx = hoverCell
		hover.Set(hoverCell)
	})
	calBox.OnClick(func() {
		hoverCell := hover.Get()
		if hoverCell >= 0 {
			clickedDate := data.calCells[hoverCell].date
			if !h.selectedDay.IsZero() && sameCalendarDay(h.selectedDay, clickedDate) {
				h.selectedDay = time.Time{}
			} else {
				h.selectedDay = clickedDate
			}
			calBox.Repaint()
			a.modelChanged()
		}
	})
	type calRangeKey struct {
		mode string
		day  int64
	}
	ui.Watch(func() calRangeKey {
		a.watchModel()
		return calRangeKey{h.rangeMode, h.selectedDay.UnixNano()}
	}, func(_, _ calRangeKey) {
		calBox.Repaint()
	})

	calBox.Draw(func(p *ui.Painter, r ui.Rect) {
		rangeStart, rangeEnd := homeRangeBounds(h.rangeMode, h.selectedDay, now)
		gridX := r.X + leftLabelW
		gridY := r.Y + monthTrackH

		// Month labels along top
		prevCol := -4
		for _, m := range data.calMonths {
			if m.col < startCol {
				continue
			}
			relCol := m.col - startCol
			if relCol-prevCol < 3 {
				continue
			}
			prevCol = relCol
			ml := homeCalTextLayout(m.label, 10.5, 52)
			mw, _ := ml.Size()
			mx := gridX + float32(relCol)*stride
			if mx+mw > r.X+r.W {
				mx = r.X + r.W - mw
			}
			ml.Draw(p, mx, r.Y, pal.faint)
		}

		// Left weekday labels: Mon (1), Wed (3), Fri (5)
		for _, wd := range []struct {
			row   int
			label string
		}{
			{1, i18n.T("一")},
			{3, i18n.T("三")},
			{5, i18n.T("五")},
		} {
			wl := homeCalTextLayout(wd.label, 10.5, leftLabelW)
			_, wh := wl.Size()
			wy := gridY + float32(wd.row)*stride + (cell-wh)*0.5
			wl.Draw(p, r.X, wy, pal.faint)
		}

		// 53 x 7 (or 26 x 7 on narrow viewports) GitHub-style square cells
		for col := 0; col < visibleCols; col++ {
			for row := 0; row < rows; row++ {
				idx := (startCol+col)*7 + row
				if idx < 0 || idx >= len(data.calCells) {
					continue
				}
				cellData := data.calCells[idx]
				if cellData.isFuture {
					continue
				}
				cx := gridX + float32(col)*stride
				cy := gridY + float32(row)*stride
				cr := ui.Rect{X: cx, Y: cy, W: cell, H: cell}
				fill := pal.heat[cellData.level]
				if cellData.level > 0 && !dateWithinRange(cellData.date, rangeStart, rangeEnd) {
					fill = fill.Mix(pal.heat[0], 0.45)
				}
				p.Fill(cr, fill, cellRadius)
				p.Border(cr, pal.heatBorder, 1, cellRadius)
				if !h.selectedDay.IsZero() && sameCalendarDay(cellData.date, h.selectedDay) {
					p.Border(cr, pal.ink, 1.8, cellRadius)
				} else if cellData.isToday {
					p.Border(cr, pal.accent, 1.6, cellRadius)
				}
				if idx == hover.Get() {
					p.Border(cr, pal.ink, 1.6, cellRadius)
				}
			}
		}
	})

	// Bottom readout + Less/More legend
	ui.DynamicOn(func() time.Time { a.watchModel(); return h.selectedDay }, func(time.Time) {
		ui.Row().Key("cal-foot").Style(style.Margin(1, 0, 0, 0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8), style.Wrap(true)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Wrap(true), style.Shrink(1), style.MinWidth(0)).Children(func() {
				ui.DynamicOn(hover.Get, func(hoverCell int) {
					selected := spaceHomeCalCell{date: now, docs: data.todayTouched, isToday: true}
					for _, cellData := range data.calCells {
						if (!h.selectedDay.IsZero() && sameCalendarDay(cellData.date, h.selectedDay)) || (h.selectedDay.IsZero() && cellData.isToday) {
							selected = cellData
							break
						}
					}
					if hoverCell >= 0 && hoverCell < len(data.calCells) {
						selected = data.calCells[hoverCell]
					}

					dStr := shortDateLabel(selected.date, now)
					var readout string
					if selected.docs > 0 {
						readout = fmt.Sprintf(i18n.T("%s · 修改 %s 篇"), dStr, formatCommaInt(selected.docs))
					} else {
						readout = fmt.Sprintf(i18n.T("%s · 无更新"), dStr)
					}
					ui.Text(readout).Style(style.FontSize(11.5), style.FontWeight(550), style.TextColor(pal.ink), style.SingleLine(true))
				})
				if !h.selectedDay.IsZero() {
					for i, count := 0, 0; i < len(data.allDocs) && count < 3; i++ {
						doc := data.allDocs[i]
						if !sameCalendarDay(doc.modified, h.selectedDay) {
							continue
						}
						count++
						pill := ui.Box().Key("cal-doc:"+doc.rel).Style(style.Padding(1, 7), style.Radius(5), style.Background(pal.subtleBg), style.BorderWidth(1), style.BorderColor(pal.subtleBorder), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(doc.title)
						pill.Style(style.Hover(style.Background(pal.sheetBg), style.BorderWidth(1), style.BorderColor(pal.sheetBorderHover)))
						pill.Children(func() {
							ui.Text(doc.title).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.ink), style.SingleLine(true), style.MaxWidth(130))
						})
						pill.OnClick(func() {
							a.open(doc.rel)
						})
					}

					clearBtn := ui.Row().Key("clear-day-chip").Style(style.Height(22), style.Padding(0, 7), style.Radius(11), style.Gap(4), style.Align(style.Center), style.Background(pal.accentSoft), style.BorderWidth(1), style.BorderColor(pal.accent.Alpha(0.45)), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleButton).Label(i18n.T("取消选中日期"))
					clearBtn.Children(func() {
						ui.Text(i18n.T("取消选中日期")).Style(style.FontSize(11), style.FontWeight(550), style.TextColor(pal.accent), style.NoWrap(true))
						ui.Icon(iconX).Style(style.FontSize(10), style.TextColor(pal.accent))
					})
					clearBtn.OnClick(func() {
						h.selectedDay = time.Time{}
					})
				}
			})

			ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Text(i18n.T("少")).Style(style.FontSize(11), style.TextColor(pal.faint), style.Margin(0, 2, 0, 0))
				for lv := 0; lv < 5; lv++ {
					ui.Box().Style(style.Width(10), style.Height(10)).Style(style.Radius(2.5), style.Background(pal.heat[lv]), style.BorderWidth(1), style.BorderColor(pal.heatBorder))
				}
				ui.Text(i18n.T("多")).Style(style.FontSize(11), style.TextColor(pal.faint), style.Margin(0, 0, 0, 2))
			})
		})
	})
}

func (a *App) renderUnlinkedPopover(sp *space.Space, data spaceHomeData, h *spaceHomeState, unlinkedBtn ui.Element, pal spaceDeskPalette) {
	if unlinkedBtn.Valid() && len(data.unlinked) > 0 {
		open := ui.NewSignal(h.unlinkedOpen)
		ui.Watch(func() bool { a.watchModel(); return h.unlinkedOpen }, func(v, _ bool) { open.Set(v) })
		ui.Watch(open.Get, func(v, _ bool) { h.unlinkedOpen = v })
		ui.PopoverBase(unlinkedBtn, open, func(panel ui.Element) {
			panel.Key("home-unlinked-pop")
			panel.Style(style.Width(304)).Style(style.Padding(12)).Style(style.Radius(12)).
				Style(style.Background(style.Transparent)).
				Material(uiglass.Blur{Radius: 26}).
				Style(style.BorderWidth(1), style.BorderColor(pal.morphCardBorder)).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: pal.morphCardShadow})).
				Style(style.Margin(0, 0, 8, 0)).
				Role(ui.RoleDialog).Label(i18n.T("尚未创建文档的双链")).
				Draw(func(p *ui.Painter, r ui.Rect) {
					paintSpaceDeskPopoverGlass(p, r, 12, pal)
				})
			panel.Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Margin(0, 0, 8, 0)).Children(func() {
					ui.Text(i18n.T("尚未创建文档的双链")).Style(style.FontSize(12.5), style.FontWeight(650), style.TextColor(pal.ink))
					ui.Textf(i18n.T("%d 个"), len(data.unlinked)).Style(style.FontSize(12), style.TextColor(pal.faint))
				})
				maxItems := min(6, len(data.unlinked))
				ui.Column().Style(style.Gap(2)).Children(func() {
					for i := 0; i < maxItems; i++ {
						target := data.unlinked[i]
						row := ui.Row().Key("unlinked:"+target).Style(style.Height(32), style.Padding(0, 6), style.Radius(7), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8))
						row.Style(style.Hover(style.Background(pal.subtleBg)))
						row.Children(func() {
							ui.Text("[["+target+"]]").Style(style.FontSize(12.5), style.TextColor(pal.ink), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
							mk := ui.Box().Key("mk:"+target).Style(style.Padding(2, 8), style.Radius(5), style.Background(pal.accentSoft), style.Cursor(style.CursorPointer), style.NoShrink(true)).Focusable().Role(ui.RoleButton).Label(i18n.T("新建") + " " + target)
							mkInk := hoverValue(hoverState(mk), pal.accent, pal.successInk)
							mk.Style(style.Hover(style.Background(pal.accent)))
							mk.Children(func() {
								ui.Text(i18n.T("新建")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(mkInk), style.NoWrap(true))
							})
							mk.OnClick(func() {
								h.unlinkedOpen = false
								a.newDocNamed("", target)
								_ = sp
							})
						})
					}
				})
			})
		}, ui.Placement{Side: ui.SideTop, Offset: 8})
	}
}

// ensureSpaceHomeData computes and caches all Space Desk cards, daily document counts,
// 26-week activity calendar, tags, and uncreated wikilinks for sp.
func (a *App) ensureSpaceHomeData(sp *space.Space, now time.Time) spaceHomeData {
	if a.home.indexDirty || (a.search.index == nil && !a.search.busy) {
		if a.home.indexDirty {
			a.search.writeSeq++
			a.home.indexDirty = false
		}
		a.refreshSearch()
	}
	ix := a.liveIndex()
	key := spaceHomeCacheKey{
		spaceID:    sp.ID,
		root:       sp.Root,
		captured:   a.home.justCaptured,
		docCount:   len(a.docs),
		noteRev:    a.noteRevision,
		writeSeq:   a.search.writeSeq,
		indexedSeq: a.search.indexedSeq,
		liveRev:    a.search.liveRevision,
		indexPtr:   weak.Make(ix),
		year:       now.Year(),
		yearDay:    now.YearDay(),
		language:   i18n.Language(),
	}
	h := &a.home
	h.wanted = key
	if h.cacheKey == key {
		return h.cache
	}
	if !h.building {
		snapshot := space.Space{
			ID:              sp.ID,
			Name:            sp.Name,
			Root:            sp.Root,
			Pins:            slices.Clone(sp.Pins),
			AttachmentsDir:  sp.AttachmentsDir,
			PerDocAssets:    sp.PerDocAssets,
			DocSubdirAssets: sp.DocSubdirAssets,
			AssetsDirName:   sp.AssetsDirName,
		}
		if post := a.asyncPost(); post != nil {
			h.building = true
			go func() {
				data := buildSpaceHomeData(&snapshot, ix, now, key.captured)
				post(func() {
					h.building = false
					if h.wanted == key {
						h.cacheKey, h.cache = key, data
					}
				})
			}()
		} else {
			h.cache = buildSpaceHomeData(&snapshot, ix, now, key.captured)
			h.cacheKey = key
			return h.cache
		}
	}
	if h.cacheKey.spaceID == key.spaceID && h.cacheKey.root == key.root && h.cacheKey.language == key.language {
		return h.cache
	}
	return spaceHomeData{loading: true}
}

// buildSpaceHomeData only reads immutable inputs. Desktop callers run it off the UI thread.
func buildSpaceHomeData(sp *space.Space, ix *search.Index, now time.Time, captured string) spaceHomeData {
	stats, err := vault.ListStat(sp.Root)
	if err != nil {
		return spaceHomeData{err: err}
	}
	if folder := sp.AttachmentsDir; folder != "" && folder != "." {
		stats = slices.DeleteFunc(stats, func(st vault.DocStat) bool { return within(st.Path, folder) })
	}
	if sp.AssetsDirName != "" {
		stats = slices.DeleteFunc(stats, func(st vault.DocStat) bool {
			return slices.Contains(strings.Split(path.Dir(st.Path), "/"), sp.AssetsDirName)
		})
	}
	out := spaceHomeData{totalDocs: len(stats)}
	if len(stats) == 0 {
		fillHomeCalendar(&out, nil, now)
		return out
	}
	// Sort most-recently modified first; pin freshly captured doc to index 0 if timestamps tie.
	slices.SortStableFunc(stats, func(x, y vault.DocStat) int {
		if !x.Modified.Equal(y.Modified) {
			if x.Modified.After(y.Modified) {
				return -1
			}
			return 1
		}
		if captured != "" {
			if x.Path == captured && y.Path != captured {
				return -1
			}
			if y.Path == captured && x.Path != captured {
				return 1
			}
		}
		return strings.Compare(x.Path, y.Path)
	})

	existingTitles := make(map[string]bool, len(stats))
	for id, rel := range ix.Paths {
		if id != sp.ID {
			existingTitles[strings.ToLower(vault.Title(rel))] = true
		}
	}
	var dbPrefixes []string
	for _, st := range stats {
		existingTitles[strings.ToLower(st.Title())] = true
		if vault.IsDatabase(st.Path) {
			if mdir := strings.TrimSuffix(st.Path, vault.ExtDatabase); mdir != "" && !sp.IsPinned(mdir) {
				dbPrefixes = append(dbPrefixes, mdir+"/")
			}
		}
	}
	isManagedDBRow := func(rel string) bool {
		for _, pref := range dbPrefixes {
			if strings.HasPrefix(rel, pref) {
				return true
			}
		}
		return false
	}

	dayDocs := make(map[[3]int]int, 64)
	tagMap := make(map[string]*search.TagCount)
	var tagOrder []string
	unlinkedSeen := make(map[string]bool)

	docWords := make([]int, len(stats))
	docLinks := make([]int, len(stats))
	for i, st := range stats {
		txt, ok := ix.TextOf(sp.ID, st.Path)
		if !ok && i < 8 && st.Size < 256<<10 && !vault.IsPDF(st.Path) && !vault.IsBook(st.Path) && !vault.IsMDZ(st.Path) {
			if raw, err := vault.Read(sp.Root, st.Path); err == nil {
				ex, _ := extractText(st.Path, raw)
				txt = ex.Text
			}
		}
		w := countHomeWords(txt)
		docWords[i] = w
		out.totalWords += w

		dk := dayKeyOf(st.Modified)
		dayDocs[dk]++
		if sameCalendarDay(st.Modified, now) {
			out.todayTouched++
		}

		if strings.Contains(txt, "[[") {
			links := wiki.Links(txt)
			docLinks[i] = len(links)
			out.totalLinks += len(links)
			for _, l := range links {
				target := strings.TrimSpace(l.Target)
				if target == "" {
					continue
				}
				low := strings.ToLower(target)
				if !existingTitles[low] && !unlinkedSeen[low] {
					// Wiki names and already-lowercase map keys are slices
					// of txt. Keep neither tied to the full disk-backed page.
					name := strings.Clone(target)
					unlinkedSeen[strings.ToLower(name)] = true
					out.unlinked = append(out.unlinked, name)
				}
			}
		}
		if strings.Contains(txt, "#") {
			for _, tn := range wiki.TagNames(txt) {
				low := strings.ToLower(tn)
				tc := tagMap[low]
				if tc == nil {
					tc = &search.TagCount{Name: strings.Clone(tn)}
					low = strings.ToLower(tc.Name)
					tagMap[low] = tc
					tagOrder = append(tagOrder, low)
				}
				tc.Count++
			}
		}
	}

	out.allDocs = make([]spaceHomeDocEntry, 0, len(stats))
	for i, st := range stats {
		if isManagedDBRow(st.Path) {
			continue
		}
		folderName := st.Dir()
		if folderName == "" {
			folderName = i18n.T("根目录")
		}
		out.allDocs = append(out.allDocs, spaceHomeDocEntry{
			rel:      st.Path,
			title:    st.Title(),
			folder:   folderName,
			kind:     homeDocKind(st.Path),
			modified: st.Modified,
			words:    docWords[i],
			links:    docLinks[i],
		})
	}

	for _, k := range tagOrder {
		out.tags = append(out.tags, *tagMap[k])
	}
	slices.SortStableFunc(out.tags, func(x, y search.TagCount) int {
		if x.Count != y.Count {
			return y.Count - x.Count
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})

	// Build top 4 Amphibious Paper Cards (skipping internal row pages inside .db.md backing folders)
	out.cards = make([]spaceHomeCard, 0, 4)
	for i, st := range stats {
		if isManagedDBRow(st.Path) {
			continue
		}
		out.cards = append(out.cards, buildSpaceHomeCard(sp, ix, st, docWords[i]))
		if len(out.cards) >= 4 {
			break
		}
	}
	if len(out.cards) == 0 {
		for i := 0; i < min(4, len(stats)); i++ {
			out.cards = append(out.cards, buildSpaceHomeCard(sp, ix, stats[i], docWords[i]))
		}
	}

	out.folders = buildSpaceHomeFolders(sp, ix, stats, docWords, isManagedDBRow, now)

	// 7-day & 30-day arrays ending at today
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for i := range 7 {
		d := todayStart.AddDate(0, 0, -(6 - i))
		out.dates7[i] = d
		out.days7[i] = dayDocs[dayKeyOf(d)]
	}
	for i := range 30 {
		d := todayStart.AddDate(0, 0, -(29 - i))
		out.dates30[i] = d
		out.days30[i] = dayDocs[dayKeyOf(d)]
	}

	fillHomeCalendar(&out, dayDocs, now)
	return out
}

func fillHomeCalendar(out *spaceHomeData, dayDocs map[[3]int]int, now time.Time) {
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// 53-week (371-day) GitHub-style heatmap grid starting from Sunday 52 weeks ago
	startSunday := todayStart.AddDate(0, 0, -int(todayStart.Weekday())-(homeCalWeeks-1)*7)
	lastMonth := time.Month(0)
	curStreak := 0
	for i := range homeCalWeeks * 7 {
		d := startSunday.AddDate(0, 0, i)
		col := i / 7
		if d.Month() != lastMonth && d.Day() <= 7 {
			out.calMonths = append(out.calMonths, spaceHomeMonthTick{
				label: monthTickLabel(d.Month()),
				col:   col,
			})
			lastMonth = d.Month()
		}
		isFuture := d.After(todayStart)
		isToday := sameCalendarDay(d, todayStart)
		w := 0
		if !isFuture && dayDocs != nil {
			w = dayDocs[dayKeyOf(d)]
		}
		lv := 0
		switch {
		case w >= 8:
			lv = 4
		case w >= 4:
			lv = 3
		case w >= 2:
			lv = 2
		case w > 0:
			lv = 1
		}
		if !isFuture {
			if w > 0 {
				out.halfDocs += w
				out.halfActive++
				curStreak++
				if curStreak > out.longestStreak {
					out.longestStreak = curStreak
				}
			} else {
				curStreak = 0
			}
		}
		out.calCells[i] = spaceHomeCalCell{
			date:     d,
			docs:     w,
			level:    lv,
			isToday:  isToday,
			isFuture: isFuture,
		}
	}
}

func homeDocKind(rel string) string {
	switch {
	case vault.IsWhiteboard(rel):
		return "board"
	case vault.IsDatabase(rel):
		return "db"
	case vault.IsPDF(rel):
		return "pdf"
	case vault.IsBook(rel):
		return "book"
	case vault.IsMDZ(rel):
		return "mdz"
	default:
		return "md"
	}
}

func firstPathSegment(rel string) string {
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return "."
}

func homeFolderHueIndex(rel string) int {
	h := uint32(0)
	for i := 0; i < len(rel); i++ {
		h = h*31 + uint32(rel[i])
	}
	return int(h % 4)
}

func buildSpaceHomeFolders(sp *space.Space, ix *search.Index, stats []vault.DocStat, docWords []int, isManagedDBRow func(string) bool, now time.Time) []spaceHomeFolder {
	type bucket struct {
		rel          string
		name         string
		dirModified  time.Time
		modified     time.Time
		docCount     int
		totalWords   int
		bars14       [14]int
		recentTitles []string
		items        []spaceHomeCard
		subfolders   []string
	}
	buckets := make(map[string]*bucket)
	getBucket := func(rel, name string) *bucket {
		b := buckets[rel]
		if b == nil {
			b = &bucket{rel: rel, name: name}
			buckets[rel] = b
		}
		return b
	}

	isHiddenTopDir := func(p string) bool {
		if sp.AttachmentsDir != "" && sp.AttachmentsDir != "." && within(p, sp.AttachmentsDir) {
			return true
		}
		if sp.AssetsDirName != "" && slices.Contains(strings.Split(p, "/"), sp.AssetsDirName) {
			return true
		}
		for _, st := range stats {
			if vault.IsDatabase(st.Path) {
				if mdir := strings.TrimSuffix(st.Path, vault.ExtDatabase); mdir != "" && !sp.IsPinned(mdir) && (p == mdir || within(p, mdir)) {
					return true
				}
			}
		}
		return false
	}

	var collectSubfolders func(node *vault.Node, out *[]string)
	collectSubfolders = func(node *vault.Node, out *[]string) {
		for _, child := range node.Children {
			if child.Dir && !isHiddenTopDir(child.Path) {
				*out = append(*out, child.Path)
				collectSubfolders(child, out)
			}
		}
	}

	var realTopDirs []string
	if nodes, err := vault.Tree(sp.Root); err == nil {
		for _, n := range nodes {
			if !n.Dir || isHiddenTopDir(n.Path) {
				continue
			}
			realTopDirs = append(realTopDirs, n.Path)
			b := getBucket(n.Path, n.Name)
			b.dirModified = n.Modified
			collectSubfolders(n, &b.subfolders)
		}
	}

	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for i, st := range stats {
		if isManagedDBRow(st.Path) {
			continue
		}
		top := firstPathSegment(st.Path)
		name := top
		if top == "." {
			if len(realTopDirs) == 0 && strings.TrimSpace(sp.Name) != "" {
				name = sp.Name
			} else {
				name = i18n.T("根目录")
			}
		}
		b := getBucket(top, name)
		b.docCount++
		b.totalWords += docWords[i]
		if st.Modified.After(b.modified) {
			b.modified = st.Modified
		}
		dayStart := time.Date(st.Modified.Local().Year(), st.Modified.Local().Month(), st.Modified.Local().Day(), 0, 0, 0, 0, todayStart.Location())
		diffDays := int(todayStart.Sub(dayStart) / (24 * time.Hour))
		if diffDays >= 0 && diffDays < 14 {
			b.bars14[13-diffDays]++
		}
		if len(b.recentTitles) < 3 {
			b.recentTitles = append(b.recentTitles, st.Title())
		}
		if len(b.items) < 24 {
			b.items = append(b.items, buildSpaceHomeCard(sp, ix, st, docWords[i]))
		} else {
			folder := st.Dir()
			if folder == "" {
				folder = i18n.T("根目录")
			}
			b.items = append(b.items, spaceHomeCard{
				rel:      st.Path,
				title:    st.Title(),
				folder:   folder,
				modified: st.Modified,
				words:    docWords[i],
				kind:     homeDocKind(st.Path),
			})
		}
	}

	var dirs []*bucket
	var rootBucket *bucket
	for rel, b := range buckets {
		if b.docCount == 0 && b.modified.IsZero() {
			b.modified = b.dirModified
		}
		if rel == "." {
			rootBucket = b
			continue
		}
		dirs = append(dirs, b)
	}
	slices.SortStableFunc(dirs, func(x, y *bucket) int {
		if !x.modified.Equal(y.modified) {
			if x.modified.After(y.modified) {
				return -1
			}
			return 1
		}
		if x.docCount != y.docCount {
			return y.docCount - x.docCount
		}
		return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
	})

	if len(dirs) > 4 {
		dirs = dirs[:4]
	}
	if len(dirs) < 4 && rootBucket != nil && (rootBucket.docCount > 0 || len(dirs) == 0) {
		dirs = append(dirs, rootBucket)
	}

	out := make([]spaceHomeFolder, 0, len(dirs))
	var usedHues [4]bool
	for _, b := range dirs {
		hue := homeFolderHueIndex(b.rel)
		for step := 0; step < 4; step++ {
			cand := (hue + step) % 4
			if !usedHues[cand] {
				hue = cand
				usedHues[cand] = true
				break
			}
		}
		out = append(out, spaceHomeFolder{
			rel:          b.rel,
			name:         b.name,
			hueIdx:       hue,
			docCount:     b.docCount,
			totalWords:   b.totalWords,
			lastModified: b.modified,
			bars14:       b.bars14,
			recentTitles: b.recentTitles,
			items:        b.items,
			subfolders:   b.subfolders,
		})
	}
	return out
}

func buildSpaceHomeCard(sp *space.Space, ix *search.Index, st vault.DocStat, words int) spaceHomeCard {
	folder := st.Dir()
	if folder == "" {
		folder = i18n.T("根目录")
	}
	card := spaceHomeCard{
		rel:      st.Path,
		title:    st.Title(),
		folder:   folder,
		modified: st.Modified,
		words:    words,
		kind:     "md",
	}

	switch {
	case vault.IsWhiteboard(st.Path):
		card.kind = "board"
		card.kindDetail = i18n.T("白板")
		if raw, err := vault.Read(sp.Root, st.Path); err == nil {
			if sc, decErr := whiteboard.Decode(raw); decErr == nil {
				card.boardScene = sc
			}
		}
	case vault.IsDatabase(st.Path):
		card.kind = "db"
		card.kindDetail = i18n.T("数据库")
		if raw, err := vault.Read(sp.Root, st.Path); err == nil {
			card.dbRows = extractHomeDBRows(sp.Root, st.Path, raw)
		}
	case vault.IsPDF(st.Path):
		card.kind = "pdf"
		card.kindBadge = "PDF"
		card.kindDetail = i18n.T("只读 PDF")
		if full, err := vault.Resolve(sp.Root, st.Path); err == nil {
			if doc, pErr := pdfdoc.Open(full); pErr == nil {
				pages := doc.PageCount()
				if pages > 0 {
					card.kindDetail = fmt.Sprintf(i18n.T("%s · 共 %d 页"), "PDF", pages)
				}
				card.excerpt = cleanHomeExcerpt(doc.PlainText(3), card.title)
				doc.Close()
			}
		}
	case vault.IsBook(st.Path):
		card.kind = "book"
		card.kindBadge = strings.ToUpper(strings.TrimPrefix(path.Ext(st.Path), "."))
		card.kindDetail = i18n.T("电子书")
		if txt, ok := ix.TextOf(sp.ID, st.Path); ok {
			card.excerpt = cleanHomeExcerpt(txt, card.title)
		}
	case vault.IsMDZ(st.Path):
		card.kind = "mdz"
		card.kindBadge = "MDZ"
		card.kindDetail = i18n.T("归档包")
		if txt, ok := ix.TextOf(sp.ID, st.Path); ok {
			card.excerpt = cleanHomeExcerpt(txt, card.title)
		}
	default:
		txt, ok := ix.TextOf(sp.ID, st.Path)
		if !ok && st.Size < 256<<10 {
			if raw, err := vault.Read(sp.Root, st.Path); err == nil {
				ex, _ := extractText(st.Path, raw)
				txt = ex.Text
			}
		}
		card.excerpt = cleanHomeExcerpt(txt, card.title)
	}
	return card
}

func extractHomeDBRows(spaceRoot, dbRel, raw string) []spaceHomeDBRow {
	var rows []spaceHomeDBRow
	// Only parse the header, separator and three visible rows with the same
	// Markdown table parser as the editor (including escaped pipes and links).
	if table := database.SnapshotMarkdown(raw); table != "" {
		lines := strings.SplitN(table, "\n", 6)
		preview := editor.ImportMarkdown(strings.Join(lines[:min(5, len(lines))], "\n"))
		for _, block := range preview.Blocks {
			if block.Kind != "table" || len(block.Children) < 2 {
				continue
			}
			for _, row := range block.Children[1:] {
				if len(row.Children) == 0 {
					continue
				}
				item := spaceHomeDBRow{title: cleanWikiCell(row.Children[0].Text()), accent: len(rows) == 0}
				if len(row.Children) > 1 {
					item.status = cleanWikiCell(row.Children[1].Text())
				}
				rows = append(rows, item)
			}
			return rows
		}
	}

	// Fallback: inspect schema or sibling backing folder when snapshot table is empty.
	if db, err := database.DecodeDatabaseMarkdown(raw); err == nil && db != nil {
		backingDir := strings.TrimSuffix(dbRel, vault.ExtDatabase)
		if fullDir, rErr := vault.Resolve(spaceRoot, backingDir); rErr == nil {
			if entries, dErr := os.ReadDir(fullDir); dErr == nil {
				for _, e := range entries {
					if !e.IsDir() && vault.IsMarkdown(e.Name()) {
						rows = append(rows, spaceHomeDBRow{
							title:  vault.Title(e.Name()),
							accent: len(rows) == 0,
						})
						if len(rows) >= 3 {
							break
						}
					}
				}
			}
		}
	}
	return rows
}

func cleanWikiCell(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[[") && strings.HasSuffix(s, "]]") {
		inner := s[2 : len(s)-2]
		if _, alias, ok := strings.Cut(inner, "|"); ok {
			return strings.TrimSpace(alias)
		}
		return path.Base(strings.TrimSpace(inner))
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, ")") {
		if idx := strings.Index(s, "]("); idx > 1 {
			return strings.TrimSpace(s[1:idx])
		}
	}
	if dec, err := url.PathUnescape(s); err == nil {
		s = dec
	}
	return s
}

func cleanHomeExcerpt(text, title string) string {
	const limit = 140
	var excerpt strings.Builder
	length := 0
	first := true
	for line := range strings.SplitSeq(text, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		s = strings.TrimLeft(s, "#>-* \t")
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if first {
			first = false
			if strings.EqualFold(s, strings.TrimSpace(title)) {
				continue
			}
		}
		if length > 0 {
			if length+1 == limit {
				break
			}
			excerpt.WriteByte(' ')
			length++
		}
		for _, r := range s {
			excerpt.WriteRune(r)
			length++
			if length == limit {
				return excerpt.String()
			}
		}
	}
	return excerpt.String()
}

func countHomeWords(text string) int {
	count := 0
	inWord := false
	for _, r := range text {
		switch {
		case isHomeCJK(r):
			inWord = false
			count++
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if !inWord {
				inWord = true
				count++
			}
		case r == '\'' || r == '’' || r == '-':
			// Keep contractions/hyphenated words together
		default:
			inWord = false
		}
	}
	return count
}

func isHomeCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0xAC00 && r <= 0xD7AF)
}

func dayKeyOf(t time.Time) [3]int {
	if t.IsZero() {
		return [3]int{}
	}
	loc := t.Local()
	return [3]int{loc.Year(), int(loc.Month()), loc.Day()}
}

func sameCalendarDay(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	return dayKeyOf(a) == dayKeyOf(b)
}

func drawDashedHLine(p *ui.Painter, x0, x1, y float32, c style.Color, dash, gap float32) {
	for x := x0; x < x1; x += dash + gap {
		end := min(x1, x+dash)
		p.Line(x, y, end, y, 1, c)
	}
}

func niceChartCeiling(maxVal int) int {
	target := max(1, int(math.Ceil(float64(maxVal)*1.15)))
	for _, step := range []int{1, 2, 5, 10, 20, 50, 100, 200, 400, 600, 900, 1200, 1600, 2400, 3600, 6000, 9000, 12000, 16000} {
		if step >= target {
			return step
		}
	}
	return ((target + 999) / 1000) * 1000
}

func formatAxisK(v int) string {
	if v >= 1000 {
		k := float64(v) / 1000
		if v%1000 == 0 {
			return fmt.Sprintf("%dk", v/1000)
		}
		return fmt.Sprintf("%.1fk", k)
	}
	return fmt.Sprintf("%d", v)
}

func formatCommaInt(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatTotalWords(n int) string {
	if i18n.English() {
		if n >= 10000 {
			return fmt.Sprintf("%.1fk words", float64(n)/1000)
		}
		return fmt.Sprintf("%s words", formatCommaInt(n))
	}
	if n >= 10000 {
		return fmt.Sprintf(i18n.T("%.1f 万字"), float64(n)/10000)
	}
	return fmt.Sprintf("%s 字", formatCommaInt(n))
}

func formatHomeDate(t time.Time) string {
	if i18n.English() {
		return t.Format("Monday, January 2")
	}
	months := [...]string{"", "一月", "二月", "三月", "四月", "五月", "六月", "七月", "八月", "九月", "十月", "十一月", "十二月"}
	weekdays := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	return fmt.Sprintf("%s%s日，%s", months[t.Month()], chineseDayNum(t.Day()), weekdays[t.Weekday()])
}

func chineseDayNum(d int) string {
	digits := [...]string{"", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	switch {
	case d <= 0 || d > 31:
		return fmt.Sprintf("%d", d)
	case d < 10:
		return digits[d]
	case d == 10:
		return "十"
	case d < 20:
		return "十" + digits[d%10]
	case d == 20:
		return "二十"
	case d < 30:
		return "二十" + digits[d%10]
	case d == 30:
		return "三十"
	default:
		return "三十" + digits[d%10]
	}
}

func monthTickLabel(m time.Month) string {
	if i18n.English() {
		names := [...]string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
		return names[m]
	}
	return fmt.Sprintf("%d 月", int(m))
}

func shortDayTick(d, now time.Time, weekMode bool) string {
	if sameCalendarDay(d, now) {
		if i18n.English() {
			return "Today"
		}
		return "今天"
	}
	if weekMode {
		if i18n.English() {
			return d.Format("Mon")
		}
		wd := [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
		return i18n.T(wd[d.Weekday()])
	}
	return fmt.Sprintf("%d/%d", int(d.Month()), d.Day())
}

func shortDateLabel(d, now time.Time) string {
	if sameCalendarDay(d, now) {
		if i18n.English() {
			return d.Format("Jan 2 (Today)")
		}
		return fmt.Sprintf("%d 月 %d 日（今天）", int(d.Month()), d.Day())
	}
	if i18n.English() {
		return d.Format("Jan 2")
	}
	return fmt.Sprintf("%d 月 %d 日", int(d.Month()), d.Day())
}

func homeTimeAgo(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	diff := now.Sub(t)
	switch {
	case diff < time.Minute:
		return i18n.T("刚刚")
	case diff < time.Hour:
		return fmt.Sprintf(i18n.T("%d 分钟前"), max(1, int(diff.Minutes())))
	case sameCalendarDay(t, now):
		return fmt.Sprintf(i18n.T("%d 小时前"), max(1, int(diff.Hours())))
	case sameCalendarDay(t, now.AddDate(0, 0, -1)):
		return i18n.T("昨天")
	default:
		return shortDateLabel(t, now)
	}
}
