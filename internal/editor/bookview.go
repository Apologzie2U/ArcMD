package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ciao1019/ArcMD/internal/bookdoc"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	bookSidebarW        = float32(228)
	maxBookChapterCache = 6
	maxBookBitmaps      = 48
)

type flatBookTOC struct {
	title        string
	chapter      int
	anchor       string
	headingIndex int
	depth        int
}

type bookChapterEntry struct {
	ed       *Editor
	anchors  map[string]string
	lastUsed uint64
}

type bookBitmapEntry struct {
	resource ImageResource
	released bool
}

// HTMLWebView is an optional sandboxed native web view supplied by the host
// for faithful HTML/CSS/SVG/JS rendering. Headless tests return nil and fall
// back to the native Go reader view.
type HTMLWebView interface {
	Native() ui.NativeWebView
	ScrollToAnchor(anchor string, headingIndex int)
	Find(query string, forward bool, findNext bool, onResult func(active, total int))
	StopFind()
	Reload()
	Destroy()
}

// BookOptions configures BookView rendering and host callbacks.
type BookOptions struct {
	Theme      *ui.Theme
	Page       Page
	Title      string
	Compact    bool
	Async      bool
	FontSize   float32
	LineHeight float32
	FontFamily string
	Column     float32
	FullWidth  bool
	Zoom       float32
	ZoomFunc   func() float32
	OnZoom     func(float32)

	PinnedChapter int // 1-based pinned chapter for EPUB embeds when > 0
	PinChapter    func(ch1Based int)

	ExpandModal       func()
	OpenSplit         func(ch1Based int, anchor string)
	Done              func()
	RevealFile        func()
	OpenInBrowser     func()
	SaveAsMarkdown    func()
	OpenExternalURL   func(url string)
	LoadExternalImage func(src string) ImageResource
	WebView           func() HTMLWebView
	// Knowledge Card integration callbacks.
	CreateCard      func(text, locator, label string)
	RelatedCards    func() []RelatedCardItem
	OpenRelatedCard func(item RelatedCardItem)
	CardGeneration  uint64
}

// BookViewer holds immediate-mode UI state, chapter editor LRU cache, and
// embedded asset bitmaps for reading an HTML or EPUB document smoothly.
type BookViewer struct {
	viewUpdates
	releasePending bool
	Doc            *bookdoc.Document
	LoadErr        error
	RequestFocus   bool
	TOCScroll      scrollPosition

	CurrentChapter int // 0-based
	SidebarOpen    bool
	SidebarTab     int  // 0 = TOC, 1 = related cards
	ShowSource     bool // HTML raw source toggle

	FindOpen      bool
	FindFocus     bool
	FindQuery     string
	findLastQuery string
	Matches       []bookdoc.Match
	MatchIndex    int

	webFindActive int
	webFindTotal  int
	webFindQuery  string
	activeWebView HTMLWebView

	tocFlat          []flatBookTOC
	activeAnchor     string
	pendingAnchor    string
	pendingHeading   int
	pendingBlockIdx  int
	pendingScrollY   float32
	hasPendingScroll bool

	chapterCache map[int]*bookChapterEntry
	chapterSeq   uint64
	sourceEd     *Editor

	syncedFindCh     int
	syncedFindQ      string
	syncedFindOcc    int
	syncedFindSource bool

	lastViewW float32

	imgMu    sync.Mutex
	imgCache map[string]bookBitmapEntry
	imgLRU   []string

	coverMu    sync.Mutex
	coverBmp   *ui.Bitmap
	coverTried bool

	closed atomic.Bool
}

// NewBookViewer creates a BookViewer for doc (or stores loadErr when doc could not open).
func NewBookViewer(doc *bookdoc.Document, loadErr error) *BookViewer {
	v := &BookViewer{
		Doc:             doc,
		LoadErr:         loadErr,
		pendingHeading:  -1,
		pendingBlockIdx: -1,
		syncedFindCh:    -1,
		syncedFindOcc:   -1,
		chapterCache:    make(map[int]*bookChapterEntry, maxBookChapterCache),
		imgCache:        make(map[string]bookBitmapEntry, maxBookBitmaps),
	}
	if doc != nil {
		v.tocFlat = flattenBookTOC(doc.TOC(), 0)
	}
	return v
}

func flattenBookTOC(items []bookdoc.TOCItem, depth int) []flatBookTOC {
	var out []flatBookTOC
	for _, it := range items {
		out = append(out, flatBookTOC{
			title:        it.Title,
			chapter:      it.Chapter,
			anchor:       it.Anchor,
			headingIndex: it.HeadingIndex,
			depth:        min(depth, 5),
		})
		if len(it.Children) > 0 {
			out = append(out, flattenBookTOC(it.Children, depth+1)...)
		}
	}
	return out
}

// Close releases cached bitmaps, chapter editors, and the underlying BookViewer document.
func (v *BookViewer) Close() {
	if v == nil || !v.closed.CompareAndSwap(false, true) {
		return
	}
	v.ClearBitmaps()
	if v.Doc != nil {
		v.Doc.Close()
	}
}

// ClearBitmaps releases decoded image bitmaps and cached chapter editors.
func (v *BookViewer) ClearBitmaps() {
	if v == nil {
		return
	}
	for _, ent := range v.chapterCache {
		if ent != nil && ent.ed != nil {
			ent.ed.ClearImages()
		}
	}
	clear(v.chapterCache)
	if v.sourceEd != nil {
		v.sourceEd.ClearImages()
		v.sourceEd = nil
	}
	v.imgMu.Lock()
	clear(v.imgCache)
	v.imgLRU = nil
	v.imgMu.Unlock()

	v.coverMu.Lock()
	v.coverBmp = nil
	v.coverTried = false
	v.coverMu.Unlock()
}

// IsEPUB reports whether the opened document is an EPUB e-book.
func (v *BookViewer) IsEPUB() bool {
	return v != nil && v.Doc != nil && v.Doc.Kind() == bookdoc.KindEPUB
}

// IsHTML reports whether the opened document is an HTML file.
func (v *BookViewer) IsHTML() bool {
	return v != nil && v.Doc != nil && v.Doc.Kind() == bookdoc.KindHTML
}

// ChapterCount returns the number of chapters (1 for HTML, >=1 for valid EPUB).
func (v *BookViewer) ChapterCount() int {
	if v == nil || v.Doc == nil {
		return 0
	}
	return v.Doc.ChapterCount()
}

// CurrentChapterTitle returns the display title of the active chapter.
func (v *BookViewer) CurrentChapterTitle() string {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return ""
	}
	ch := min(max(v.CurrentChapter, 0), v.Doc.ChapterCount()-1)
	return v.Doc.Chapter(ch).Title
}

// ToggleOutline toggles the TOC sidebar open/closed.
func (v *BookViewer) ToggleOutline() {
	if v == nil || v.Doc == nil {
		return
	}
	v.SidebarOpen = !v.SidebarOpen
	v.changed()
}

// ToggleSource toggles raw HTML source view for HTML documents.
func (v *BookViewer) ToggleSource() {
	if !v.IsHTML() {
		return
	}
	v.ShowSource = !v.ShowSource
	v.syncedFindCh = -1
	v.RequestFocus = true
	v.changed()
}

// OpenFind opens and focuses the unified find bar.
func (v *BookViewer) OpenFind() {
	if v == nil || v.Doc == nil {
		return
	}
	v.FindOpen = true
	v.FindFocus = true
	v.changed()
}

// FindText populates the find bar with query and jumps to the first match.
func (v *BookViewer) FindText(query string) {
	if v == nil || v.Doc == nil {
		return
	}
	v.hasPendingScroll = false
	v.pendingScrollY = 0
	v.FindOpen = true
	v.FindFocus = true
	v.FindQuery = query
	v.findLastQuery = ""
	v.runSearch(query)
	v.changed()
}

// Position returns the active 0-based chapter and vertical scroll offset in DIPs.
func (v *BookViewer) Position() (chapter int, scrollY float32) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return 0, 0
	}
	ch := min(max(v.CurrentChapter, 0), v.Doc.ChapterCount()-1)
	if v.hasPendingScroll {
		return ch, max(0, v.pendingScrollY)
	}
	if ent := v.chapterCache[ch]; ent != nil && ent.ed != nil {
		return ch, max(0, ent.ed.Scroll.Y())
	}
	return ch, 0
}

// RestorePosition restores the 0-based chapter and vertical scroll offset without
// moving keyboard focus or resetting explicit navigation state unnecessarily.
func (v *BookViewer) RestorePosition(ch int, scrollY float32) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return
	}
	ch = min(max(ch, 0), v.Doc.ChapterCount()-1)
	scrollY = max(0, scrollY)
	v.ShowSource = false
	v.CurrentChapter = ch
	v.activeAnchor = ""
	v.pendingAnchor = ""
	v.pendingHeading = -1
	v.pendingBlockIdx = -1
	v.pendingScrollY = scrollY
	v.hasPendingScroll = scrollY > 0
	if ent := v.chapterCache[ch]; ent != nil && ent.ed != nil {
		ent.ed.Scroll.SetY(scrollY)
		ent.ed.scrollGlide = scrollGlideState{}
		ent.ed.outlineState.jump = outlineJump{}
	}
	v.changed()
}

// GoToChapter switches to 0-based chapter ch and scrolls to its top.
func (v *BookViewer) GoToChapter(ch int, instant bool) {
	_ = instant
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return
	}
	ch = min(max(ch, 0), v.Doc.ChapterCount()-1)
	v.ShowSource = false
	v.CurrentChapter = ch
	v.activeAnchor = ""
	v.pendingAnchor = ""
	v.pendingHeading = -1
	v.pendingBlockIdx = -1
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	if !v.FindOpen {
		v.RequestFocus = true
	}
	if ent := v.chapterCache[ch]; ent != nil && ent.ed != nil {
		ent.ed.Scroll.SetY(0)
		ent.ed.scrollGlide = scrollGlideState{}
	}
	v.changed()
}

// GoToChapterAnchor jumps to 0-based chapter ch and scrolls to anchor if present.
func (v *BookViewer) GoToChapterAnchor(ch int, anchor string, instant bool) {
	_ = instant
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return
	}
	ch = min(max(ch, 0), v.Doc.ChapterCount()-1)
	v.ShowSource = false
	v.CurrentChapter = ch
	v.activeAnchor = anchor
	v.pendingAnchor = anchor
	v.pendingHeading = -1
	v.pendingBlockIdx = -1
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	if !v.FindOpen {
		v.RequestFocus = true
	}
	if anchor == "" {
		if ent := v.chapterCache[ch]; ent != nil && ent.ed != nil {
			ent.ed.Scroll.SetY(0)
			ent.ed.scrollGlide = scrollGlideState{}
		}
	}
	v.changed()
}

// GoToTOCItem jumps to a flattened TOC entry (supporting both #anchor and heading index).
func (v *BookViewer) GoToTOCItem(it flatBookTOC) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 || it.chapter < 0 {
		return
	}
	ch := min(max(it.chapter, 0), v.Doc.ChapterCount()-1)
	v.ShowSource = false
	v.CurrentChapter = ch
	v.activeAnchor = it.anchor
	v.pendingAnchor = it.anchor
	v.pendingHeading = it.headingIndex
	v.pendingBlockIdx = -1
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	if !v.FindOpen {
		v.RequestFocus = true
	}
	if it.anchor == "" && it.headingIndex < 0 {
		if ent := v.chapterCache[ch]; ent != nil && ent.ed != nil {
			ent.ed.Scroll.SetY(0)
			ent.ed.scrollGlide = scrollGlideState{}
		}
	}
	v.changed()
}

// StepChapter advances by delta chapters (+1 / -1).
func (v *BookViewer) StepChapter(delta int) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() <= 1 {
		return
	}
	next := min(max(v.CurrentChapter+delta, 0), v.Doc.ChapterCount()-1)
	if next != v.CurrentChapter {
		v.GoToChapter(next, false)
	}
}

func (v *BookViewer) activeChapterEditor() *Editor {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 || v.ShowSource {
		return nil
	}
	ch := min(max(v.CurrentChapter, 0), v.Doc.ChapterCount()-1)
	if ent := v.chapterCache[ch]; ent != nil {
		return ent.ed
	}
	return nil
}

func (v *BookViewer) scrollChapter(delta float32) {
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	ed := v.activeChapterEditor()
	if ed == nil {
		return
	}
	ed.scrollGlide = scrollGlideState{}
	ed.outlineState.jump = outlineJump{}
	ed.Scroll.SetY(min(ed.outlineState.scrollMax, max(0, ed.Scroll.Y()+delta)))
}

func (v *BookViewer) pageChapter(dir int) {
	ed := v.activeChapterEditor()
	if ed == nil {
		if v.IsEPUB() && v.ChapterCount() > 1 {
			v.StepChapter(dir)
		}
		return
	}
	if v.IsEPUB() && v.ChapterCount() > 1 {
		if dir > 0 && ed.Scroll.Y() >= ed.outlineState.scrollMax-1 && v.CurrentChapter < v.ChapterCount()-1 {
			v.StepChapter(1)
			return
		}
		if dir < 0 && ed.Scroll.Y() <= 1 && v.CurrentChapter > 0 {
			v.StepChapter(-1)
			return
		}
	}
	step := max(ed.viewport-40, ed.viewport/2)
	if step <= 0 {
		step = 360
	}
	v.scrollChapter(float32(dir) * step)
}

// RevealBlockIndex jumps to 0-based chapter ch and reveals top-level block blockIdx.
func (v *BookViewer) RevealBlockIndex(ch int, blockIdx int) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return
	}
	ch = min(max(ch, 0), v.Doc.ChapterCount()-1)
	v.ShowSource = false
	v.CurrentChapter = ch
	v.pendingAnchor = ""
	v.pendingHeading = -1
	v.pendingBlockIdx = max(0, blockIdx)
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	v.changed()
}

// ExportCurrentChapterMarkdown converts the active HTML page or current EPUB
// chapter to Markdown text for saving as an editable note.
func (v *BookViewer) ExportCurrentChapterMarkdown() string {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return ""
	}
	ch := min(max(v.CurrentChapter, 0), v.Doc.ChapterCount()-1)
	ent := v.chapterEntry(ch)
	if ent == nil || ent.ed == nil {
		return ""
	}
	return ExportMarkdown(ent.ed.Doc)
}

// CoverBitmap decodes and caches the EPUB cover image bitmap when present.
func (v *BookViewer) CoverBitmap() *ui.Bitmap {
	if v == nil || v.Doc == nil || v.Doc.Kind() != bookdoc.KindEPUB || v.closed.Load() {
		return nil
	}
	v.coverMu.Lock()
	if v.coverTried {
		bmp := v.coverBmp
		v.coverMu.Unlock()
		return bmp
	}
	v.coverTried = true
	v.coverMu.Unlock()

	data, _, ok := v.Doc.CoverImage()
	if !ok || len(data) == 0 {
		return nil
	}
	bmp, err := DecodeThumbnail(data, 420)
	if err != nil {
		return nil
	}
	v.coverMu.Lock()
	if !v.closed.Load() {
		v.coverBmp = bmp
	}
	v.coverMu.Unlock()
	return bmp
}

func (v *BookViewer) chapterEntry(chIdx int) *bookChapterEntry {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return nil
	}
	chIdx = min(max(chIdx, 0), v.Doc.ChapterCount()-1)
	if v.chapterCache == nil {
		v.chapterCache = make(map[int]*bookChapterEntry, maxBookChapterCache)
	}
	if ent, ok := v.chapterCache[chIdx]; ok && ent != nil && ent.ed != nil {
		v.chapterSeq++
		ent.lastUsed = v.chapterSeq
		return ent
	}

	markup, err := v.Doc.ChapterHTML(chIdx)
	var res HTMLImportResult
	if err != nil {
		doc := document.New()
		doc.Blocks = []*document.Block{document.NewBlock("paragraph", fmt.Sprintf(i18n.T("无法读取章节内容：%v"), err))}
		res = HTMLImportResult{Doc: doc}
	} else {
		res = ImportHTMLDocument(markup, HTMLImportOptions{EmbedImages: true})
	}
	ed := FromOwnedDocument(res.Doc)
	ed.SetReadOnly(true)

	v.chapterSeq++
	ent := &bookChapterEntry{
		ed:       ed,
		anchors:  res.Anchors,
		lastUsed: v.chapterSeq,
	}
	if len(v.chapterCache) >= maxBookChapterCache {
		oldestIdx := -1
		var oldestSeq uint64
		for k, item := range v.chapterCache {
			if k == chIdx {
				continue
			}
			if oldestIdx < 0 || item.lastUsed < oldestSeq {
				oldestIdx = k
				oldestSeq = item.lastUsed
			}
		}
		if oldestIdx >= 0 {
			if evicted := v.chapterCache[oldestIdx]; evicted != nil && evicted.ed != nil {
				evicted.ed.ClearImages()
			}
			delete(v.chapterCache, oldestIdx)
		}
	}
	v.chapterCache[chIdx] = ent
	return ent
}

func (v *BookViewer) sourceEditor() *Editor {
	if v == nil || v.Doc == nil {
		return nil
	}
	if v.sourceEd != nil {
		return v.sourceEd
	}
	doc := document.New()
	code := document.NewBlock("code", v.Doc.RawSource())
	code.Language = "html"
	doc.Blocks = []*document.Block{code}
	ed := FromOwnedDocument(doc)
	ed.SetReadOnly(true)
	v.sourceEd = ed
	return ed
}

func (v *BookViewer) releaseUploadedPixels() {
	c := ui.Current()
	now := c.Now()
	v.imgMu.Lock()
	defer v.imgMu.Unlock()
	needLater := false
	for k, ent := range v.imgCache {
		if ent.released || ent.resource.Bitmap == nil || len(ent.resource.Frames) > 0 || ent.resource.LoadedAt.IsZero() {
			continue
		}
		if wait := 250*time.Millisecond - now.Sub(ent.resource.LoadedAt); wait > 0 {
			needLater = true
			continue
		}
		ent.resource.Bitmap.ReleasePixels()
		ent.released = true
		v.imgCache[k] = ent
	}
	if needLater && !v.releasePending {
		v.releasePending = true
		c.After(260*time.Millisecond, func() { v.releasePending = false; v.releaseUploadedPixels() })
	}
}

func (v *BookViewer) loadBookImage(chIdx int, src string, extLoader func(string) ImageResource) ImageResource {
	if v == nil || v.Doc == nil || v.closed.Load() {
		return ImageResource{}
	}
	data, _, key, ok := v.Doc.ReadAsset(chIdx, src)
	if !ok {
		if extLoader != nil {
			return extLoader(src)
		}
		return ImageResource{Problem: ImageMissing}
	}

	v.imgMu.Lock()
	if ent, exists := v.imgCache[key]; exists {
		v.touchImageLocked(key)
		v.imgMu.Unlock()
		return ent.resource
	}
	v.imgMu.Unlock()

	res, animated := DecodeAnimation(data)
	if !animated {
		if bmp, err := ui.DecodeBitmap(data); err == nil {
			res.Bitmap = bmp
			res.Width, res.Height = bmp.Size()
		} else {
			res.Problem = ImageUnsupported
		}
	}
	res.Local = true
	if res.Bitmap != nil {
		res.LoadedAt = time.Now()
	}

	v.imgMu.Lock()
	if v.imgCache == nil {
		v.imgCache = make(map[string]bookBitmapEntry, maxBookBitmaps)
	}
	v.imgCache[key] = bookBitmapEntry{resource: res}
	v.touchImageLocked(key)
	for len(v.imgCache) > maxBookBitmaps && len(v.imgLRU) > 0 {
		old := v.imgLRU[0]
		v.imgLRU = v.imgLRU[1:]
		delete(v.imgCache, old)
	}
	v.imgMu.Unlock()

	return res
}

func (v *BookViewer) touchImageLocked(key string) {
	if idx := slices.Index(v.imgLRU, key); idx >= 0 {
		v.imgLRU = slices.Delete(v.imgLRU, idx, idx+1)
	}
	v.imgLRU = append(v.imgLRU, key)
}

func (v *BookViewer) runSearch(q string) {
	v.findLastQuery = q
	trimmed := strings.TrimSpace(q)
	if trimmed == "" || v.Doc == nil {
		v.Matches = nil
		v.MatchIndex = 0
		v.syncSearchToEditor(false)
		v.changed()
		return
	}
	v.Matches = v.Doc.Find(trimmed)
	v.MatchIndex = 0
	for i, m := range v.Matches {
		if m.Chapter >= v.CurrentChapter {
			v.MatchIndex = i
			break
		}
	}
	v.jumpToCurrentMatch(true)
	v.changed()
}

func (v *BookViewer) stepMatch(delta int) {
	if len(v.Matches) == 0 {
		return
	}
	v.MatchIndex = (v.MatchIndex + delta + len(v.Matches)) % len(v.Matches)
	v.jumpToCurrentMatch(true)
	v.changed()
}

func (v *BookViewer) jumpToCurrentMatch(scroll bool) {
	if len(v.Matches) == 0 {
		v.syncSearchToEditor(false)
		return
	}
	v.pendingScrollY = 0
	v.hasPendingScroll = false
	m := v.Matches[min(max(v.MatchIndex, 0), len(v.Matches)-1)]
	if m.Chapter != v.CurrentChapter || v.ShowSource {
		v.ShowSource = false
		v.CurrentChapter = m.Chapter
	}
	v.syncSearchToEditor(scroll)
}

func (v *BookViewer) syncSearchToEditor(scroll bool) {
	if v == nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		return
	}
	ch := min(max(v.CurrentChapter, 0), v.Doc.ChapterCount()-1)
	var ed *Editor
	if v.ShowSource && v.IsHTML() {
		ed = v.sourceEditor()
	} else {
		if ent := v.chapterEntry(ch); ent != nil {
			ed = ent.ed
		}
	}
	if ed == nil {
		return
	}
	q := ""
	occ := 0
	if v.FindOpen {
		q = strings.TrimSpace(v.FindQuery)
		if len(v.Matches) > 0 && v.MatchIndex >= 0 && v.MatchIndex < len(v.Matches) {
			m := v.Matches[v.MatchIndex]
			if m.Chapter == ch {
				occ = m.Occurrence
			}
		}
	}
	if !scroll && v.syncedFindCh == ch && v.syncedFindQ == q && v.syncedFindOcc == occ && v.syncedFindSource == v.ShowSource {
		return
	}
	v.syncedFindCh = ch
	v.syncedFindQ = q
	v.syncedFindOcc = occ
	v.syncedFindSource = v.ShowSource
	ed.SetExternalSearch(q, occ, scroll)
}

func (v *BookViewer) applyPendingNavigation(ent *bookChapterEntry, layoutReady bool) {
	if v == nil || ent == nil || ent.ed == nil {
		return
	}
	if v.pendingBlockIdx >= 0 {
		v.pendingScrollY = 0
		v.hasPendingScroll = false
		idx := v.pendingBlockIdx
		v.pendingBlockIdx = -1
		if idx < len(ent.ed.Doc.Blocks) {
			ent.ed.RevealBlock(ent.ed.Doc.Blocks[idx].ID)
		}
		return
	}
	if v.pendingAnchor != "" {
		v.pendingScrollY = 0
		v.hasPendingScroll = false
		anc := v.pendingAnchor
		v.pendingAnchor = ""
		v.pendingHeading = -1
		id := ent.anchors[anc]
		if id == "" {
			id = ent.anchors[strings.ToLower(anc)]
		}
		if id != "" {
			ent.ed.ScrollToBlock(id)
			return
		}
	}
	if v.pendingHeading >= 0 {
		v.pendingScrollY = 0
		v.hasPendingScroll = false
		targetIdx := v.pendingHeading
		v.pendingHeading = -1
		count := 0
		for _, b := range ent.ed.Doc.Blocks {
			if b.Kind == "heading" && strings.TrimSpace(b.Text()) != "" {
				if count == targetIdx {
					ent.ed.ScrollToBlock(b.ID)
					return
				}
				count++
			}
		}
	}
	if v.hasPendingScroll {
		ent.ed.Scroll.SetY(max(0, v.pendingScrollY))
		ent.ed.scrollGlide = scrollGlideState{}
		ent.ed.outlineState.jump = outlineJump{}
		if layoutReady {
			v.pendingScrollY = 0
			v.hasPendingScroll = false
		}
	}
}

// BookView renders an interactive read-only HTML or EPUB reader inside the
// current UI parent.
func BookView(v *BookViewer, opts BookOptions) ui.Element {
	c := ui.Current()
	t := opts.Theme
	if t == nil {
		t = c.Theme()
	}
	pg := opts.Page
	wb := pg.Whiteboard

	root := ui.Row().Key("book-root").Style(s.Grow(1), s.Width(s.Percent(100)), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
	if v == nil || v.LoadErr != nil || v.Doc == nil || v.Doc.ChapterCount() == 0 {
		root.Style(s.Align(s.Center), s.Justify(s.Center)).Style(s.Background(t.Background)).Children(func() {
			card := ui.Column().Key("book-err").Style(s.MaxWidth(440), s.Padding(24), s.Gap(10), s.Radius(12), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center))
			card.Children(func() {
				icon := iconBookOpen
				if v != nil && v.Doc != nil && v.Doc.Kind() == bookdoc.KindHTML {
					icon = iconFileCode
				}
				ui.Icon(icon).Style(s.FontSize(28), s.TextColor(t.TextMuted))
				title := i18n.T("无法打开文档")
				detail := i18n.T("文件可能已损坏或格式不受支持。")
				if v != nil && v.LoadErr != nil {
					if errors.Is(v.LoadErr, bookdoc.ErrEncrypted) {
						title = i18n.T("此 EPUB 受 DRM 保护")
						detail = i18n.T("当前不支持加密的 DRM 电子书预览，可在其他阅读器中打开。")
					} else {
						detail = v.LoadErr.Error()
					}
				}
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
				ui.Text(detail).Style(s.FontSize(13), s.TextColor(t.TextMuted))
				ui.Row().Key("book-err-actions").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if opts.OpenInBrowser != nil {
						openBtn := ui.ButtonBase().Key("book-open-ext").Style(s.Height(30), s.Padding(0, 12, 0, 12), s.Radius(8), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
						openBtn.Style(s.Hover(s.Background(pg.Hover)))
						openBtn.Children(func() {
							ui.Text(i18n.T("在默认浏览器中打开")).Style(s.FontSize(12.5), s.TextColor(t.Text))
						})
						openBtn.OnClick(func() {
							opts.OpenInBrowser()
						})
					}
					if opts.RevealFile != nil {
						btn := ui.ButtonBase().Key("book-reveal-err").Style(s.Height(30), s.Padding(0, 12, 0, 12), s.Radius(8), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
						btn.Style(s.Hover(s.Background(pg.Hover)))
						btn.Children(func() {
							ui.Text(i18n.RevealInFileManager()).Style(s.FontSize(12.5), s.TextColor(t.Text))
						})
						btn.OnClick(func() {
							opts.RevealFile()
						})
					}
				})
			})
		})
		return root
	}

	v.releaseUploadedPixels()

	native := func() HTMLWebView {
		if v.IsHTML() && !v.ShowSource && opts.WebView != nil {
			return opts.WebView()
		}
		return nil
	}
	ui.Effect(func() {
		v.observe()
		liveWV := native()
		v.activeWebView = liveWV

		if liveWV != nil {
			if v.pendingAnchor != "" || v.pendingHeading >= 0 {
				liveWV.ScrollToAnchor(v.pendingAnchor, v.pendingHeading)
				v.pendingAnchor = ""
				v.pendingHeading = -1
			}
			if v.FindOpen {
				if v.FindQuery != v.webFindQuery {
					v.syncWebFind(liveWV, true, false)
				}
			} else if v.webFindQuery != "" {
				liveWV.StopFind()
				v.webFindQuery = ""
				v.webFindActive, v.webFindTotal = 0, 0
			}
		} else {
			if v.webFindQuery != "" {
				v.webFindQuery = ""
				v.webFindActive, v.webFindTotal = 0, 0
			}
			if v.FindOpen && v.FindQuery != v.findLastQuery {
				v.runSearch(v.FindQuery)
			}
		}

	})
	// Reader-wide shortcuts.
	root.OnShortcut(ui.Cmd|ui.Shift, ui.KeyO, func() {
		if !opts.Compact {
			v.ToggleOutline()
		}
	})
	root.OnShortcut(ui.Cmd, ui.KeyF, func() {
		v.OpenFind()
	})
	findNext := func(dir int) {
		if !v.FindOpen {
			return
		}
		if w := v.activeWebView; w != nil {
			v.syncWebFind(w, dir > 0, true)
		} else {
			v.stepMatch(dir)
		}
	}
	root.OnShortcut(ui.Cmd, ui.KeyG, func() { findNext(1) })
	root.OnShortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { findNext(-1) })
	root.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape && ev.Mods == 0 && v.FindOpen {
			v.closeFind()
			return true
		}
		return false
	})
	navigate := func(mods ui.Modifiers, key ui.Key, dir int) {
		root.OnShortcut(mods, key, func() {
			if !v.FindOpen && v.IsEPUB() && v.ChapterCount() > 1 {
				v.StepChapter(dir)
			}
		})
	}
	navigate(0, ui.KeyLeft, -1)
	navigate(ui.Alt, ui.KeyLeft, -1)
	navigate(0, ui.KeyBracketLeft, -1)
	navigate(0, ui.KeyRight, 1)
	navigate(ui.Alt, ui.KeyRight, 1)
	navigate(0, ui.KeyBracketRight, 1)
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyPageUp, ui.KeyPageDown} {
		root.OnShortcut(0, key, func() {
			if v.FindOpen || v.ShowSource || v.activeWebView != nil {
				return
			}
			switch key {
			case ui.KeyUp:
				v.scrollChapter(-72)
			case ui.KeyDown:
				v.scrollChapter(72)
			case ui.KeyPageUp:
				v.pageChapter(-1)
			case ui.KeyPageDown:
				v.pageChapter(1)
			}
		})
	}
	root.Style(s.Background(t.Background))
	root.Children(func() {
		type sidebarKey struct {
			open    bool
			tab     int
			ch      int
			anchor  string
			cardGen uint64
		}
		ui.DynamicOn(func() sidebarKey {
			v.observe()
			return sidebarKey{v.SidebarOpen && !opts.Compact, v.SidebarTab, v.CurrentChapter, v.activeAnchor, opts.CardGeneration}
		}, func(k sidebarKey) {
			if k.open {
				v.sidebarView(t, pg, opts)
			}
		})
		stage := ui.Column().Key("book-stage").Style(s.Grow(1), s.Width(s.Percent(100)), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0), s.Background(t.Background))
		stageSize := stage.Size()
		stage.Children(func() {
			type chapterKey struct {
				ch     int
				source bool
				width  float32
			}
			ui.DynamicOn(func() chapterKey {
				v.observe()
				return chapterKey{v.CurrentChapter, v.ShowSource, stageSize.Get().Width}
			}, func(k chapterKey) {
				availW := k.width
				if availW <= 0 {
					return
				}
				v.lastViewW = availW
				ch := min(max(k.ch, 0), v.Doc.ChapterCount()-1)
				liveWV := native()
				useNativeWebView := liveWV != nil && liveWV.Native() != nil
				showIsland := opts.Compact || v.IsHTML() || (v.IsEPUB() && v.ChapterCount() > 0)
				var ed *Editor
				var edKey string
				if !useNativeWebView {
					if v.ShowSource && v.IsHTML() {
						ed = v.sourceEditor()
						edKey = fmt.Sprintf("book-src-%p", v)
					} else {
						ent := v.chapterEntry(ch)
						ui.Effect(func() {
							v.observe()
							v.applyPendingNavigation(ent, true)
							if ent != nil && ent.ed != nil {
								v.syncSearchToEditor(false)
							}
						})
						if ent != nil {
							ed = ent.ed
						}
						edKey = fmt.Sprintf("book-ch-%p-%d", v, ch)
					}
					v.syncSearchToEditor(false)
				}

				if useNativeWebView {
					wvEl := ui.WebView(liveWV.Native()).Key("book-html-wv").Style(s.Grow(1), s.Width(s.Percent(100)), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0))
					ui.Effect(func() {
						v.observe()
						if v.RequestFocus {
							wvEl.Focus()
							v.RequestFocus = false
						}
					})
				} else if ed != nil {
					ui.Effect(func() {
						v.observe()
						if v.RequestFocus {
							ed.Focus()
							v.RequestFocus = false
						}
					})
					col := opts.Column
					fullW := opts.FullWidth
					fs := opts.FontSize
					lh := opts.LineHeight
					if opts.Compact {
						fullW = true
						if fs <= 0 {
							fs = 15
						} else {
							fs = min(fs, 16)
						}
						if lh <= 0 {
							lh = 1.6
						}
					}
					var footerFn func()
					if (v.IsEPUB() && v.ChapterCount() > 1 && !v.ShowSource) || showIsland {
						footerFn = func() {
							v.chapterFooterView(t, pg, showIsland)
						}
					}

					zoom := opts.Zoom
					if opts.ZoomFunc != nil {
						zoom = ui.Untrack(opts.ZoomFunc)
					}
					onZoom := opts.OnZoom
					if opts.Compact || v.ShowSource {
						zoom = 0
						onZoom = nil
					}
					var reserved []Combo
					if !v.FindOpen && !v.ShowSource {
						reserved = append(reserved,
							Combo{0, ui.KeyUp},
							Combo{0, ui.KeyDown},
							Combo{0, ui.KeyPageUp},
							Combo{0, ui.KeyPageDown},
						)
						if v.IsEPUB() && v.ChapterCount() > 1 {
							reserved = append(reserved,
								Combo{0, ui.KeyLeft},
								Combo{0, ui.KeyRight},
								Combo{ui.Alt, ui.KeyLeft},
								Combo{ui.Alt, ui.KeyRight},
							)
						}
					}
					var createCardFn func(text, imageURL, blockID string)
					if opts.CreateCard != nil {
						curCh := ch
						createCardFn = func(text, _, _ string) {
							loc := fmt.Sprintf("chapter=%d", curCh+1)
							if v.activeAnchor != "" {
								loc += "#" + v.activeAnchor
							}
							chTitle := ""
							if curCh >= 0 && curCh < v.Doc.ChapterCount() {
								chTitle = strings.TrimSpace(v.Doc.Chapter(curCh).Title)
							}
							label := v.Doc.Title()
							if chTitle != "" {
								label = fmt.Sprintf("《%s》· %s", label, chTitle)
							} else if v.IsEPUB() {
								label = fmt.Sprintf("《%s》· %s", label, fmt.Sprintf(i18n.T("第 %d 章"), curCh+1))
							}
							opts.CreateCard(text, loc, label)
						}
					}
					edOpts := Options{
						Width:              availW,
						Theme:              t,
						Page:               pg,
						FontSize:           fs,
						LineHeight:         lh,
						FontFamily:         opts.FontFamily,
						Column:             col,
						FullWidth:          fullW,
						Zoom:               zoom,
						OnZoom:             onZoom,
						CompactMargins:     opts.Compact,
						Outline:            false,
						DirectLinks:        true,
						DisableFind:        true,
						HideReadOnlyNotice: true,
						Reserved:           reserved,
						CreateCard:         createCardFn,
						LoadImage: func(src string) ImageResource {
							return v.loadBookImage(ch, src, opts.LoadExternalImage)
						},
						OpenLink: func(rawURL string) {
							targetCh, anchor, extURL, ok := v.Doc.ResolveLink(ch, rawURL)
							if !ok {
								return
							}
							if extURL != "" {
								if opts.OpenExternalURL != nil {
									opts.OpenExternalURL(extURL)
								}
								return
							}
							if targetCh >= 0 {
								v.GoToChapterAnchor(targetCh, anchor, false)
							}
						},
						Footer: footerFn,
					}
					View(ed, edOpts).Key(edKey)
					if opts.ZoomFunc != nil && !opts.Compact && !v.ShowSource {
						ui.Watch(opts.ZoomFunc, func(next, prev float32) {
							if next != prev {
								updated := edOpts
								updated.Zoom = next
								ed.SetOptions(updated)
							}
						})
					}
				}

			})
			ui.DynamicOn(func() bool { v.observe(); return v.FindOpen }, func(open bool) {
				if open {
					v.findBarView(t, pg)
				}
			})
			type islandKey struct {
				w               float32
				chapter         int
				src, side, find bool
			}
			ui.DynamicOn(func() islandKey {
				v.observe()
				return islandKey{stageSize.Get().Width, v.CurrentChapter, v.ShowSource, v.SidebarOpen, v.FindOpen}
			}, func(k islandKey) {
				if opts.Compact || v.IsHTML() || v.ChapterCount() > 0 {
					v.floatingIslandView(t, pg, wb, k.w, opts)
				}
			})
		})
	})
	return root
}

func (v *BookViewer) chapterFooterView(t *ui.Theme, pg Page, extraBottomSpace bool) {
	cnt := v.ChapterCount()
	if v.IsEPUB() && cnt > 1 && !v.ShowSource {
		ui.Column().Key("book-ch-footer").Style(s.Gap(12), s.Padding(20, 0, 12, 0)).Children(func() {
			ui.Box().Style(s.Height(1), s.Width(s.Percent(100)), s.Background(pg.TableLine))
			ui.Row().Key("book-ch-nav").Style(s.Width(s.Percent(100)), s.Align(s.Center)).Children(func() {
				if v.CurrentChapter > 0 {
					prevTitle := v.Doc.Chapter(v.CurrentChapter - 1).Title
					prev := ui.ButtonBase().Key("book-foot-prev").Style(s.Height(34), s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(8), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center), s.Cursor(s.CursorPointer))
					prev.Style(s.Hover(s.Background(pg.Hover)))
					prev.Children(func() {
						ui.Icon(iconChevronLeft).Style(s.FontSize(13), s.TextColor(t.TextMuted))
						ui.Text(i18n.T("上一章：")+prevTitle).Style(s.FontSize(12.5), s.TextColor(t.Text), s.MaxLines(1))
					})
					prev.OnClick(func() {
						v.StepChapter(-1)
					})
				}
				ui.Spacer()
				if v.CurrentChapter < cnt-1 {
					nextTitle := v.Doc.Chapter(v.CurrentChapter + 1).Title
					next := ui.ButtonBase().Key("book-foot-next").Style(s.Height(34), s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(8), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center), s.Cursor(s.CursorPointer))
					next.Style(s.Hover(s.Background(pg.Hover)))
					next.Children(func() {
						ui.Text(i18n.T("下一章：")+nextTitle).Style(s.FontSize(12.5), s.TextColor(t.Text), s.MaxLines(1))
						ui.Icon(iconChevronRight).Style(s.FontSize(13), s.TextColor(t.TextMuted))
					})
					next.OnClick(func() {
						v.StepChapter(1)
					})
				}
			})
		})
	}
	if extraBottomSpace {
		ui.Box().Style(s.Height(52))
	}
}

func (v *BookViewer) sidebarView(t *ui.Theme, pg Page, opts BookOptions) {
	var related []RelatedCardItem
	if opts.RelatedCards != nil {
		related = opts.RelatedCards()
	}
	rail := ui.Column().Key("book-sidebar").Style(s.Width(bookSidebarW), s.Height(s.Percent(100)), s.NoShrink(true), s.MinHeight(0), s.Background(t.Background), s.BorderColor(pg.TableLine), s.BorderWidth(0, 1, 0, 0))
	rail.Children(func() {
		if v.IsEPUB() {
			bmp := v.CoverBitmap()
			bookHdr := ui.Row().Key("book-side-meta").Style(s.Padding(12, 10, 10, 12), s.Gap(10), s.Align(s.Center), s.BorderColor(pg.TableLine), s.BorderWidth(0, 0, 1, 0))
			bookHdr.Children(func() {
				if bmp != nil {
					cov := ui.Box().Key("book-side-cov").Style(s.Width(34), s.Height(48)).Style(s.Radius(4), s.NoShrink(true), s.Background(s.RGB(255, 255, 255)), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: s.RGBA(0, 0, 0, 0.12)}))
					cov.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Clip(r, 4, func() { p.Image(bmp, r, ui.Cover) })
					})
				} else {
					covIcon := ui.Box().Key("book-side-cov-ph").Style(s.Width(32), s.Height(42)).Style(s.Radius(5), s.NoShrink(true), s.Background(t.Accent.Alpha(0.10)), s.Align(s.Center), s.Justify(s.Center))
					covIcon.Children(func() {
						ui.Icon(iconBookOpen).Style(s.FontSize(16), s.TextColor(t.Accent))
					})
				}
				ui.Column().Key("book-side-titles").Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(v.Doc.Title()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(t.Text), s.MaxLines(2))
					if author := v.Doc.Author(); author != "" {
						ui.Text(author).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.MaxLines(1))
					}
				})
				closeBtn := ui.ButtonBase().Key("book-side-close").Style(s.Width(24), s.Height(24)).Style(s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("收起 (⇧⌘O)"))
				closeBtn.Style(s.Hover(s.Background(pg.Hover)))
				closeBtn.Children(func() {
					ui.Icon(iconChevronsLeft).Style(s.FontSize(14), s.TextColor(t.TextMuted))
				})
				closeBtn.OnClick(func() {
					v.SidebarOpen = false
					v.changed()
				})
			})
		} else {
			hdr := ui.Row().Key("book-side-hdr").Style(s.Height(40), s.Padding(0, 10, 0, 10), s.Gap(6), s.Align(s.Center), s.BorderColor(pg.TableLine), s.BorderWidth(0, 0, 1, 0))
			hdr.Children(func() {
				ui.Text(i18n.T("目录")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(t.TextMuted), s.Padding(0, 4, 0, 4))
				ui.Spacer()
				closeBtn := ui.ButtonBase().Key("book-side-close").Style(s.Width(24), s.Height(24)).Style(s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("收起 (⇧⌘O)"))
				closeBtn.Style(s.Hover(s.Background(pg.Hover)))
				closeBtn.Children(func() {
					ui.Icon(iconChevronsLeft).Style(s.FontSize(14), s.TextColor(t.TextMuted))
				})
				closeBtn.OnClick(func() {
					v.SidebarOpen = false
					v.changed()
				})
			})
		}

		if opts.RelatedCards != nil {
			cardTabLabel := i18n.T("卡片")
			if len(related) > 0 {
				cardTabLabel = fmt.Sprintf("%s %d", cardTabLabel, len(related))
			}
			tabs := ui.Row().Key("book-side-tabs").Style(s.Height(34), s.Padding(4, 10), s.Gap(4), s.Align(s.Center), s.BorderColor(pg.TableLine), s.BorderWidth(0, 0, 1, 0))
			tabs.Children(func() {
				for idx, name := range []string{i18n.T("目录"), cardTabLabel} {
					idx := idx
					active := v.SidebarTab == idx
					tab := ui.ButtonBase().Key(fmt.Sprintf("book-tab:%d", idx)).Style(s.Height(24), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(name)
					if active {
						tab.Style(s.Background(t.Accent.Alpha(0.14)))
					} else {
						tab.Style(s.Hover(s.Background(pg.Hover)))
					}
					fg := t.TextMuted
					weight := 450
					if active {
						fg = t.Accent
						weight = 600
					}
					tab.Children(func() {
						ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Weight(weight)), s.TextColor(fg))
					})
					tab.OnClick(func() {
						v.SidebarTab = idx
						v.changed()
					})
				}
			})
		}

		if opts.RelatedCards != nil && v.SidebarTab == 1 {
			v.relatedCardsListView(t, pg, related, opts)
			return
		}

		if len(v.tocFlat) == 0 {
			ui.Column().Key("book-toc-empty").Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
				ui.Text(i18n.T("此文档没有目录条目")).Style(s.FontSize(12.5), s.TextColor(t.TextMuted))
			})
		} else {
			ui.ScrollView().Key("book-toc-scroll").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(v.TOCScroll.Track()).Children(func() {
				list := ui.Column().Key("book-toc-list").Style(s.Padding(8), s.Gap(2))
				list.Children(func() {
					for i, item := range v.tocFlat {
						active := false
						if v.IsEPUB() {
							active = item.chapter == v.CurrentChapter && (v.activeAnchor == "" || item.anchor == v.activeAnchor)
						} else {
							active = item.anchor != "" && item.anchor == v.activeAnchor
						}
						row := ui.Row().Key(fmt.Sprintf("book-toc:%d", i)).Style(s.MinHeight(30), s.Padding(5, 8, 5, float32(8+item.depth*12)), s.Gap(6), s.Radius(7), s.Align(s.Center), s.Cursor(s.CursorPointer)).Tooltip(item.title)
						if active {
							row.Style(s.Background(t.Accent.Alpha(0.13)))
						} else {
							row.Style(s.Hover(s.Background(pg.Hover)))
						}
						fg := t.Text
						weight := 400
						if active {
							fg = t.Accent
							weight = 550
						}
						row.Children(func() {
							ui.Text(item.title).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(fg), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
						})
						row.OnClick(func() {
							if item.chapter >= 0 {
								v.GoToTOCItem(item)
							}
						})
					}
				})
			})
		}
	})
}

func (v *BookViewer) syncWebFind(wv HTMLWebView, forward, findNext bool) {
	if wv == nil {
		return
	}
	q := strings.TrimSpace(v.FindQuery)
	v.webFindQuery = v.FindQuery
	if q == "" {
		wv.StopFind()
		v.webFindActive, v.webFindTotal = 0, 0
		return
	}
	wv.Find(q, forward, findNext, func(active, total int) {
		v.webFindActive, v.webFindTotal = active, total
		v.changed()
	})
}

func (v *BookViewer) closeFind() {
	v.FindOpen = false
	if v.activeWebView != nil {
		v.activeWebView.StopFind()
		v.webFindQuery = ""
		v.webFindActive, v.webFindTotal = 0, 0
	} else {
		v.syncSearchToEditor(false)
	}
	v.RequestFocus = true
	v.changed()
}

func (v *BookViewer) findBarView(t *ui.Theme, pg Page) {
	bar := ui.Row().Key("book-find-bar").Style(s.Position(s.Absolute), s.Right(16), s.Top(12), s.Width(364), s.Height(38), s.Padding(0, 10, 0, 10), s.Gap(6), s.Radius(10), s.Align(s.Center), s.Background(pg.Popover), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pg.MathShadow}))

	bar.Children(func() {
		ui.Icon(iconSearchPDF).Style(s.FontSize(14), s.TextColor(t.TextMuted))
		in := glassTextInput(&v.FindQuery).Placeholder(i18n.T("在文档中查找…"))
		in.OnChange(v.changed)
		in.Key("book-find-input").Label(i18n.T("在文档中查找")).
			Style(s.FontSize(13), s.Padding(4, 4), s.Grow(1), s.MinWidth(0))
		if v.FindFocus {
			in.Focus()
			v.FindFocus = false
		}

		in.OnTextKey(func(ev ui.TextKey) bool {
			switch ev.Key {
			case ui.KeyEnter:
				if v.activeWebView != nil {
					if v.FindQuery != v.webFindQuery {
						v.syncWebFind(v.activeWebView, true, false)
					} else {
						v.syncWebFind(v.activeWebView, ev.Mods&ui.Shift == 0, true)
					}
					return true
				}
				if v.FindQuery != v.findLastQuery {
					v.runSearch(v.FindQuery)
				} else if ev.Mods&ui.Shift != 0 {
					v.stepMatch(-1)
				} else {
					v.stepMatch(1)
				}
				return true
			case ui.KeyEscape:
				v.closeFind()
				return true
			}
			return false
		})

		ui.DynamicOn(v.observe, func(uint64) {
			noMatches := len(v.Matches) == 0
			if v.activeWebView != nil {
				noMatches = v.webFindTotal == 0
			}
			if strings.TrimSpace(v.FindQuery) != "" {
				status := i18n.T("无结果")
				if v.activeWebView != nil {
					if v.webFindTotal > 0 {
						status = fmt.Sprintf("%d/%d", v.webFindActive, v.webFindTotal)
					}
				} else if len(v.Matches) > 0 {
					if v.IsEPUB() && v.ChapterCount() > 1 {
						m := v.Matches[min(v.MatchIndex, len(v.Matches)-1)]
						status = fmt.Sprintf("%d/%d (Ch.%d)", v.MatchIndex+1, len(v.Matches), m.Chapter+1)
					} else {
						status = fmt.Sprintf("%d/%d", v.MatchIndex+1, len(v.Matches))
					}
				}
				ui.Text(status).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.NoWrap(true))
			}

			prevBtn := pdfIconBtn("book-find-prev", iconArrowUp, i18n.T("上一个匹配 (⇧Enter)"), noMatches, pg, t)
			prevBtn.OnClick(func() {
				if v.activeWebView != nil {
					v.syncWebFind(v.activeWebView, false, true)
				} else {
					v.stepMatch(-1)
				}
			})
			nextBtn := pdfIconBtn("book-find-next", iconArrowDown, i18n.T("下一个匹配 (Enter)"), noMatches, pg, t)
			nextBtn.OnClick(func() {
				if v.activeWebView != nil {
					v.syncWebFind(v.activeWebView, true, true)
				} else {
					v.stepMatch(1)
				}
			})
		})
		closeBtn := pdfIconBtn("book-find-close", iconClose, i18n.T("关闭 (Esc)"), false, pg, t)
		closeBtn.OnClick(func() {
			v.closeFind()
		})
	})
}

func (v *BookViewer) floatingIslandView(t *ui.Theme, pg Page, wb WhiteboardStyle, availW float32, opts BookOptions) {
	cnt := v.ChapterCount()
	bg := wb.IslandFill
	border := wb.IslandBorder
	if bg.A == 0 {
		bg = pg.Popover
		border = pg.TableLine
	}

	holder := ui.Row().Key("book-island-wrap").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(14), s.Justify(s.Center)).PassThrough(true)
	holder.Children(func() {
		island := ui.Row().Key("book-island").Style(s.Height(36), s.Padding(0, 8, 0, 8), s.Gap(3), s.Radius(11), s.Align(s.Center), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 22, Spread: 0, Color: pg.MathShadow}))

		island.Children(func() {
			if !opts.Compact {
				sideBtn := pdfIconBtnActive("book-btn-side", iconOutline, i18n.T("目录 (⇧⌘O)"), false, v.SidebarOpen, pg, t).
					Label(i18n.T("目录"))
				sideBtn.OnClick(func() {
					v.ToggleOutline()
				})
				pdfIslandDivider(pg)
			}

			if v.IsEPUB() && cnt > 0 {
				if cnt > 1 {
					prev := pdfIconBtn("book-btn-prev", iconChevronLeft, i18n.T("上一章 (←)"), v.CurrentChapter <= 0, pg, t)
					prev.OnClick(func() {
						v.StepChapter(-1)
					})
				}
				ui.Textf(i18n.T("第 %d / %d 章"), v.CurrentChapter+1, cnt).
					Style(s.FontSize(12), s.FontWeight(550), s.TextColor(t.Text), s.Padding(0, 6, 0, 6), s.NoWrap(true))
				if cnt > 1 {
					next := pdfIconBtn("book-btn-next", iconChevronRight, i18n.T("下一章 (→)"), v.CurrentChapter >= cnt-1, pg, t)
					next.OnClick(func() {
						v.StepChapter(1)
					})
				}
				pdfIslandDivider(pg)
			}

			if v.IsHTML() {
				if v.ShowSource {
					backBtn := ui.ButtonBase().Key("book-btn-src").Style(s.Height(26), s.Padding(0, 9, 0, 9), s.Gap(5), s.Radius(7), s.Align(s.Center), s.Background(t.Accent.Alpha(0.15)), s.Cursor(s.CursorPointer))
					backBtn.Children(func() {
						ui.Icon(iconCode).Style(s.FontSize(13), s.TextColor(t.Accent))
						ui.Text(i18n.T("返回阅读视图")).Style(s.FontSize(11.5), s.FontWeight(550), s.TextColor(t.Accent), s.NoWrap(true))
					})
					backBtn.OnClick(func() {
						v.ToggleSource()
					})
				} else {
					srcBtn := pdfIconBtnActive("book-btn-src", iconCode, i18n.T("查看 HTML 源码"), false, false, pg, t)
					srcBtn.OnClick(func() {
						v.ToggleSource()
					})
				}
				if opts.OpenInBrowser != nil {
					brBtn := pdfIconBtn("book-btn-browser", iconExternalLink, i18n.T("在默认浏览器中打开"), false, pg, t)
					brBtn.OnClick(func() {
						opts.OpenInBrowser()
					})
				}
			}

			findBtn := pdfIconBtnActive("book-btn-find", iconSearchPDF, i18n.T("在文档中查找 (⌘F)"), false, v.FindOpen, pg, t).
				Label(i18n.T("在文档中查找"))
			findBtn.OnClick(func() {
				if v.FindOpen {
					v.closeFind()
				} else {
					v.OpenFind()
				}
			})

			if opts.PinChapter != nil && v.IsEPUB() {
				pinned := opts.PinnedChapter == v.CurrentChapter+1
				pinTip := fmt.Sprintf(i18n.T("在文档中固定显示第 %d 章"), v.CurrentChapter+1)
				pinBtn := pdfIconBtnActive("book-btn-pin", iconPinPage, pinTip, false, pinned, pg, t)
				pinBtn.OnClick(func() {
					opts.PinChapter(v.CurrentChapter + 1)
				})
			}

			if opts.OpenSplit != nil && availW >= 480 {
				spBtn := pdfIconBtn("book-btn-split", iconExternalSplit, i18n.T("在分屏中阅读"), false, pg, t)
				spBtn.OnClick(func() {
					opts.OpenSplit(v.CurrentChapter+1, v.activeAnchor)
				})
			}

			if opts.ExpandModal != nil {
				maxBtn := pdfIconBtn("book-btn-max", iconMaximize, i18n.T("全屏阅读"), false, pg, t)
				maxBtn.OnClick(func() {
					opts.ExpandModal()
				})
			}

			if opts.Done != nil {
				pdfIslandDivider(pg)
				doneBtn := ui.ButtonBase().Key("book-btn-done").Style(s.Height(26), s.Padding(0, 10, 0, 10), s.Radius(7), s.Background(t.Accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
				doneBtn.Children(func() {
					ui.Text(i18n.T("完成")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.AccentText), s.NoWrap(true))
				})
				doneBtn.OnClick(func() {
					opts.Done()
				})
			}
		})
	})
}

func (v *BookViewer) Focus() { v.RequestFocus = true; v.changed() }
