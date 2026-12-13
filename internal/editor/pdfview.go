package editor

import (
	"fmt"
	"image"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/pdfdoc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	iconChevronLeft = lucide(`<path d="m15 18-6-6 6-6"/>`)
	iconRotateCW    = lucide(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`)
	iconSearchPDF   = lucide(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`)
	iconMinusZoom   = lucide(`<path d="M5 12h14"/>`)
	iconPinPage     = lucide(`<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>`)
)

// PDFFitMode controls how PDF pages size themselves inside the viewport.
type PDFFitMode uint8

const (
	PDFFitWidth PDFFitMode = iota
	PDFFitPage
	PDFFreeZoom
)

const (
	maxPDFPageBitmaps  = 20
	maxPDFThumbBitmaps = 64
	pdfSidebarW        = float32(212)
	pdfOuterPad        = float32(24)
	pdfCompactOuterPad = float32(14)
	pdfPageGap         = float32(16)
	pdfThumbW          = 160
)

var pdfRenderSem = make(chan struct{}, 2)

type pdfBitmapKey struct {
	page    int
	widthPx int
	rotate  int
}

type pdfRenderedBitmap struct {
	bmp      *ui.Bitmap
	loadedAt time.Time
	released bool
}

type pdfRenderResult struct {
	key pdfBitmapKey
	img *image.RGBA
	err error
}

type pdfPageSlot struct {
	page int
	rect ui.Rect // content-space coordinates inside scroll box
}

type flatPDFOutline struct {
	title string
	page  int
	depth int
}

// PDFOptions configures PDFView rendering and host callbacks.
type PDFOptions struct {
	Theme       *ui.Theme
	Page        Page
	Title       string
	Compact     bool
	Async       bool // when true (live desktop window), rasterizes pages & searches asynchronously
	PinnedPage  int  // 1-based pinned page when > 0
	PinPage     func(page1Based int)
	ExpandModal func()
	OpenSplit   func(page1Based int)
	Done        func()
	RevealFile  func()
	// Knowledge Card integration callbacks.
	CreateCardFromCrop func(pngBytes []byte, extractedText string, pageIndex int)
	RelatedCards       func() []RelatedCardItem
	OpenRelatedCard    func(item RelatedCardItem)
	CardGeneration     uint64
}

// PDFViewer holds immediate-mode UI state and bounded multi-resolution page
// caches for viewing a read-only PDF document smoothly at 60fps.
type PDFViewer struct {
	viewUpdates
	releasePending bool
	Doc            *pdfdoc.Document
	LoadErr        error
	RequestFocus   bool
	Scroll         scrollPosition

	ThumbScroll scrollPosition

	OutlineScroll scrollPosition

	CurrentPage int // 0-based
	FitMode     PDFFitMode
	Zoom        float32 // 1.0 = 100% of fit-width base
	TwoPage     bool
	ExtraRotate int // 0, 90, 180, 270

	SidebarOpen bool
	SidebarTab  int // 0 = thumbnails, 1 = outline, 2 = related cards

	CropMode     bool
	cropDragging bool
	cropStart    ui.Point
	cropCurr     ui.Point

	PageInputOpen  bool
	PageInputText  string
	PageInputFocus bool

	FindOpen      bool
	FindFocus     bool
	FindQuery     string
	findLastQuery string
	Matches       []pdfdoc.Match
	MatchIndex    int
	searching     bool
	searchSeq     uint64
	searchDone    chan pdfSearchResult

	pendingJumpPage int // >= 0 when waiting for layout geometry to scroll
	pendingJumpFrac float32
	pendingInstant  bool
	suppressSyncTil time.Time

	outlinesFlat []flatPDFOutline
	slotPad      float32
	lastViewW    float32
	lastViewH    float32
	slots        []pdfPageSlot
	totalContent float32

	mu       sync.Mutex
	pages    map[pdfBitmapKey]pdfRenderedBitmap
	pageLRU  []pdfBitmapKey
	inflight map[pdfBitmapKey]bool
	thumbs   map[pdfBitmapKey]*ui.Bitmap
	thumbLRU []pdfBitmapKey
	thumbRun map[pdfBitmapKey]bool
	results  chan pdfRenderResult
	thumbRes chan pdfRenderResult
	closed   atomic.Bool
}

type pdfSearchResult struct {
	seq     uint64
	query   string
	matches []pdfdoc.Match
}

// NewPDFViewer creates a viewer for doc (or records loadErr when doc could not open).
func NewPDFViewer(doc *pdfdoc.Document, loadErr error) *PDFViewer {
	v := &PDFViewer{
		Doc:             doc,
		LoadErr:         loadErr,
		FitMode:         PDFFitWidth,
		Zoom:            1.0,
		pendingJumpPage: -1,
		pages:           make(map[pdfBitmapKey]pdfRenderedBitmap, maxPDFPageBitmaps),
		inflight:        make(map[pdfBitmapKey]bool),
		thumbs:          make(map[pdfBitmapKey]*ui.Bitmap, maxPDFThumbBitmaps),
		thumbRun:        make(map[pdfBitmapKey]bool),
		results:         make(chan pdfRenderResult, 24),
		thumbRes:        make(chan pdfRenderResult, 32),
		searchDone:      make(chan pdfSearchResult, 4),
	}
	if doc != nil {
		v.outlinesFlat = flattenPDFOutlines(doc.Outlines(), 0)
		if len(v.outlinesFlat) > 0 {
			v.SidebarTab = 1
		}
	}
	return v
}

func flattenPDFOutlines(items []pdfdoc.OutlineItem, depth int) []flatPDFOutline {
	var out []flatPDFOutline
	for _, it := range items {
		out = append(out, flatPDFOutline{
			title: it.Title,
			page:  it.Page,
			depth: depth,
		})
		if len(it.Children) > 0 && depth < 8 {
			out = append(out, flattenPDFOutlines(it.Children, depth+1)...)
		}
	}
	return out
}

// Close cancels background rasterizers and releases cached bitmaps and native handles.
func (v *PDFViewer) Close() {
	if v == nil {
		return
	}
	v.closed.Store(true)
	v.mu.Lock()
	clear(v.pages)
	v.pageLRU = nil
	clear(v.thumbs)
	v.thumbLRU = nil
	v.mu.Unlock()
	if v.Doc != nil {
		v.Doc.Close()
	}
}

// ClearBitmaps drops cached GPU/CPU bitmaps without closing the underlying PDF
// (used when sharing or suspending background views).
func (v *PDFViewer) ClearBitmaps() {
	if v == nil {
		return
	}
	v.mu.Lock()
	clear(v.pages)
	v.pageLRU = nil
	clear(v.thumbs)
	v.thumbLRU = nil
	v.mu.Unlock()
}

// PageCount returns the number of pages in the PDF.
func (v *PDFViewer) PageCount() int {
	if v == nil || v.Doc == nil {
		return 0
	}
	return v.Doc.PageCount()
}

// PreviewBitmap returns a cached thumbnail bitmap of 0-based page p for hover cards.
func (v *PDFViewer) PreviewBitmap(p int) *ui.Bitmap {
	return v.thumbBitmap(p, nil)
}

// ToggleOutline toggles the left thumbnail / outline rail (⇧⌘O).
func (v *PDFViewer) ToggleOutline() {
	if v == nil || v.Doc == nil {
		return
	}
	v.SidebarOpen = !v.SidebarOpen
	v.changed()
}

// OpenFind opens the top-right PDF search bar and focuses its input (⌘F).
func (v *PDFViewer) OpenFind() {
	if v == nil || v.Doc == nil {
		return
	}
	v.FindOpen = true
	v.FindFocus = true
	v.changed()
}

// FindText opens the search bar with query and jumps to its first match.
func (v *PDFViewer) FindText(query string) {
	if v == nil || v.Doc == nil {
		return
	}
	v.FindQuery = query
	v.FindOpen = true
	v.FindFocus = true
	v.findLastQuery = ""
	v.runSearchSync(query)
	v.changed()
}

// Position anchors the top of the viewport to a page, independently of the
// toolbar page number. The toolbar can already show the next page while the
// bottom of the previous page is still visible.
func (v *PDFViewer) Position() (page int, frac float32) {
	if v == nil || v.Doc == nil || v.Doc.PageCount() == 0 {
		return 0, 0
	}
	if v.pendingJumpPage >= 0 {
		return v.pendingJumpPage, v.pendingJumpFrac
	}
	page = min(max(v.CurrentPage, 0), v.Doc.PageCount()-1)
	if page >= len(v.slots) {
		return page, 0
	}
	y := v.Scroll.Y() + v.slotPad
	// Prefer the active page when both pages of a spread span the anchor.
	r := v.slots[page].rect
	if y < r.Y || y > r.Y+r.H {
		// Pages of a spread can have different heights and are centered vertically.
		// In a gap, use the closest page edge.
		best := float32(math.MaxFloat32)
		for i, slot := range v.slots {
			rect := slot.rect
			distance := max(0, rect.Y-y, y-(rect.Y+rect.H))
			if distance < best {
				page, r, best = i, rect, distance
				if distance == 0 {
					break
				}
			}
		}
	}
	return page, min(max((y-r.Y)/max(1, r.H), 0), 1)
}

// RestorePosition restores the 0-based page and within-page fraction immediately once layout is ready.
func (v *PDFViewer) RestorePosition(page int, frac float32) {
	if v == nil || v.Doc == nil || v.Doc.PageCount() == 0 {
		return
	}
	page = min(max(page, 0), v.Doc.PageCount()-1)
	v.CurrentPage = page
	v.pendingJumpPage = page
	if !isFinite32(frac) {
		frac = 0
	}
	v.pendingJumpFrac = min(max(frac, 0), 1)
	v.pendingInstant = true
	v.changed()
}

// GoToPage scrolls smoothly (or immediately when instant is true) to 0-based page p.
func (v *PDFViewer) GoToPage(p int, instant bool) {
	if v == nil || v.Doc == nil || v.Doc.PageCount() == 0 {
		return
	}
	p = min(max(p, 0), v.Doc.PageCount()-1)
	v.CurrentPage = p
	v.pendingJumpPage = p
	v.pendingJumpFrac = 0
	v.pendingInstant = instant
	v.changed()
}

// StepPage moves delta pages (-1 or +1).
func (v *PDFViewer) StepPage(delta int) {
	if v == nil || v.Doc == nil || v.Doc.PageCount() == 0 {
		return
	}
	step := delta
	if v.TwoPage && step != 0 {
		step *= 2
	}
	next := min(max(v.CurrentPage+step, 0), v.Doc.PageCount()-1)
	if next != v.CurrentPage {
		v.GoToPage(next, false)
	}
}

// ViewState returns the active zoom factor and fit mode for persistence.
func (v *PDFViewer) ViewState() (zoom float32, fitMode PDFFitMode) {
	if v == nil {
		return 1.0, PDFFitWidth
	}
	z := v.Zoom
	if !isFinite32(z) || z < 0.25 || z > 4.0 {
		z = 1.0
	}
	return z, v.FitMode
}

// RestoreViewState restores a previously saved zoom factor and fit mode without
// clobbering any pending page/fraction jump.
func (v *PDFViewer) RestoreViewState(zoom float32, fitMode PDFFitMode) {
	if v == nil {
		return
	}
	if fitMode > PDFFreeZoom {
		fitMode = PDFFitWidth
	}
	if zoom >= 0.25 && zoom <= 4.0 {
		v.Zoom = zoom
	} else {
		v.Zoom = 1.0
	}
	v.FitMode = fitMode
	v.changed()
}

// SetZoom updates zoom clamped to [0.25, 4.0] and switches to free zoom mode.
func (v *PDFViewer) SetZoom(z float32) {
	if v == nil || !isFinite32(z) {
		return
	}
	clamped := min(max(z, 0.25), 4.0)
	if math.Abs(float64(clamped-v.Zoom)) < 0.001 && v.FitMode == PDFFreeZoom {
		return
	}
	// Capture the page-relative offset against the old layout before zooming.
	if v.Scroll.MaxY() > 0 {
		v.pendingJumpPage, v.pendingJumpFrac = v.Position()
		v.pendingInstant = true
	}
	v.FitMode = PDFFreeZoom
	v.Zoom = clamped
	v.changed()
}

// SetFitMode switches the PDF fit mode while preserving the page-relative
// scroll offset across the resulting layout change.
func (v *PDFViewer) SetFitMode(mode PDFFitMode) {
	if v == nil {
		return
	}
	if mode > PDFFreeZoom {
		mode = PDFFitWidth
	}
	nextZoom := v.Zoom
	if mode == PDFFitWidth {
		nextZoom = 1.0
	}
	if v.FitMode == mode && math.Abs(float64(nextZoom-v.Zoom)) < 0.001 {
		return
	}
	if v.Scroll.MaxY() > 0 {
		v.pendingJumpPage, v.pendingJumpFrac = v.Position()
		v.pendingInstant = true
	}
	v.FitMode = mode
	v.Zoom = nextZoom
	v.changed()
}

// RotateCW rotates all pages 90 degrees clockwise for the current session.
func (v *PDFViewer) RotateCW() {
	if v == nil {
		return
	}
	v.ExtraRotate = (v.ExtraRotate + 90) % 360
	v.pendingJumpPage = v.CurrentPage
	v.pendingInstant = true
	v.changed()
}

func quantizePDFWidth(px int) int {
	px = min(max(px, 192), 3200)
	buckets := [...]int{256, 384, 512, 640, 768, 896, 1024, 1280, 1536, 1920, 2400, 3200}
	for _, b := range buckets {
		if px <= b {
			return b
		}
	}
	return 3200
}

func (v *PDFViewer) drainRenderResults(now time.Time) bool {
	changed := false
	for {
		select {
		case res := <-v.results:
			v.mu.Lock()
			delete(v.inflight, res.key)
			if res.err == nil && res.img != nil && !v.closed.Load() {
				bmp := ui.NewBitmap(res.img)
				v.putPageLocked(res.key, pdfRenderedBitmap{bmp: bmp, loadedAt: now})
				changed = true
			}
			v.mu.Unlock()
		default:
			goto drainThumbs
		}
	}
drainThumbs:
	for {
		select {
		case res := <-v.thumbRes:
			v.mu.Lock()
			delete(v.thumbRun, res.key)
			if res.err == nil && res.img != nil && !v.closed.Load() {
				v.putThumbLocked(res.key, ui.NewBitmap(res.img))
				changed = true
			}
			v.mu.Unlock()
		default:
			goto drainSearch
		}
	}
drainSearch:
	for {
		select {
		case sr := <-v.searchDone:
			if sr.seq == v.searchSeq && sr.query == v.FindQuery {
				v.searching = false
				v.Matches = sr.matches
				v.MatchIndex = 0
				if len(v.Matches) > 0 {
					v.GoToPage(v.Matches[0].Page, false)
				}
				changed = true
			}
		default:
			return changed
		}
	}
}

func (v *PDFViewer) releaseUploadedPixels() {
	c := ui.Current()
	now := c.Now()
	v.mu.Lock()
	defer v.mu.Unlock()
	needLater := false
	for k, ent := range v.pages {
		if ent.released || ent.bmp == nil || ent.loadedAt.IsZero() {
			continue
		}
		if wait := 250*time.Millisecond - now.Sub(ent.loadedAt); wait > 0 {
			needLater = true
			continue
		}
		ent.bmp.ReleasePixels()
		ent.released = true
		v.pages[k] = ent
	}
	if needLater && !v.releasePending {
		v.releasePending = true
		c.After(260*time.Millisecond, func() { v.releasePending = false; v.releaseUploadedPixels() })
	}
}

func (v *PDFViewer) putPageLocked(k pdfBitmapKey, ent pdfRenderedBitmap) {
	v.pages[k] = ent
	if idx := slices.Index(v.pageLRU, k); idx >= 0 {
		v.pageLRU = slices.Delete(v.pageLRU, idx, idx+1)
	}
	v.pageLRU = append(v.pageLRU, k)
	for len(v.pages) > maxPDFPageBitmaps && len(v.pageLRU) > 0 {
		old := v.pageLRU[0]
		v.pageLRU = v.pageLRU[1:]
		delete(v.pages, old)
	}
}

func (v *PDFViewer) putThumbLocked(k pdfBitmapKey, bmp *ui.Bitmap) {
	v.thumbs[k] = bmp
	if idx := slices.Index(v.thumbLRU, k); idx >= 0 {
		v.thumbLRU = slices.Delete(v.thumbLRU, idx, idx+1)
	}
	v.thumbLRU = append(v.thumbLRU, k)
	for len(v.thumbs) > maxPDFThumbBitmaps && len(v.thumbLRU) > 0 {
		old := v.thumbLRU[0]
		v.thumbLRU = v.thumbLRU[1:]
		delete(v.thumbs, old)
	}
}

// pageBitmap returns the best available bitmap for (page, targetPx, rotate) and
// schedules an async high-DPI render when needed (or renders synchronously in
// headless tests where invalidate == nil).
func (v *PDFViewer) pageBitmap(page, targetPx int, now time.Time, invalidate func()) *ui.Bitmap {
	if v == nil || v.Doc == nil || v.closed.Load() {
		return nil
	}
	rot := ((v.ExtraRotate % 360) + 360) % 360
	bucket := quantizePDFWidth(targetPx)
	key := pdfBitmapKey{page: page, widthPx: bucket, rotate: rot}

	v.mu.Lock()
	if ent, ok := v.pages[key]; ok && ent.bmp != nil {
		if idx := slices.Index(v.pageLRU, key); idx >= 0 && idx != len(v.pageLRU)-1 {
			v.pageLRU = slices.Delete(v.pageLRU, idx, idx+1)
			v.pageLRU = append(v.pageLRU, key)
		}
		v.mu.Unlock()
		return ent.bmp
	}

	// Pick any existing resolution of this page & rotation so zooming never flashes blank.
	var fallback *ui.Bitmap
	bestDiff := int(1e9)
	for k, ent := range v.pages {
		if k.page == page && k.rotate == rot && ent.bmp != nil {
			diff := k.widthPx - bucket
			if diff < 0 {
				diff = -diff
			}
			if diff < bestDiff {
				bestDiff = diff
				fallback = ent.bmp
			}
		}
	}
	if fallback == nil {
		if th, ok := v.thumbs[pdfBitmapKey{page: page, widthPx: pdfThumbW, rotate: rot}]; ok {
			fallback = th
		}
	}

	if invalidate == nil {
		v.mu.Unlock()
		img, err := v.Doc.RenderPage(page, bucket, rot)
		if err != nil || img == nil {
			return fallback
		}
		bmp := ui.NewBitmap(img)
		v.mu.Lock()
		v.putPageLocked(key, pdfRenderedBitmap{bmp: bmp, loadedAt: now})
		v.mu.Unlock()
		return bmp
	}

	if !v.inflight[key] {
		v.inflight[key] = true
		doc := v.Doc
		go func() {
			pdfRenderSem <- struct{}{}
			defer func() { <-pdfRenderSem }()
			if v.closed.Load() {
				return
			}
			img, err := doc.RenderPage(page, bucket, rot)
			if v.closed.Load() {
				return
			}
			select {
			case v.results <- pdfRenderResult{key: key, img: img, err: err}:
			default:
			}
			invalidate()
		}()
	}
	v.mu.Unlock()
	return fallback
}

func (v *PDFViewer) thumbBitmap(page int, invalidate func()) *ui.Bitmap {
	if v == nil || v.Doc == nil || v.closed.Load() {
		return nil
	}
	rot := ((v.ExtraRotate % 360) + 360) % 360
	key := pdfBitmapKey{page: page, widthPx: pdfThumbW, rotate: rot}

	v.mu.Lock()
	if bmp, ok := v.thumbs[key]; ok && bmp != nil {
		v.mu.Unlock()
		return bmp
	}
	if invalidate == nil {
		v.mu.Unlock()
		img, err := v.Doc.RenderPage(page, pdfThumbW, rot)
		if err != nil || img == nil {
			return nil
		}
		bmp := ui.NewBitmap(img)
		v.mu.Lock()
		v.putThumbLocked(key, bmp)
		v.mu.Unlock()
		return bmp
	}
	if !v.thumbRun[key] {
		v.thumbRun[key] = true
		doc := v.Doc
		go func() {
			pdfRenderSem <- struct{}{}
			defer func() { <-pdfRenderSem }()
			if v.closed.Load() {
				return
			}
			img, err := doc.RenderPage(page, pdfThumbW, rot)
			if v.closed.Load() {
				return
			}
			select {
			case v.thumbRes <- pdfRenderResult{key: key, img: img, err: err}:
			default:
			}
			invalidate()
		}()
	}
	v.mu.Unlock()
	return nil
}

func (v *PDFViewer) runSearchSync(q string) {
	v.searchSeq++
	v.searching = false
	if strings.TrimSpace(q) == "" || v.Doc == nil {
		v.Matches = nil
		v.MatchIndex = 0
		return
	}
	v.Matches = v.Doc.Find(q)
	v.MatchIndex = 0
	if len(v.Matches) > 0 {
		v.GoToPage(v.Matches[0].Page, false)
	}
	v.changed()
}

func (v *PDFViewer) triggerSearch(q string, invalidate func()) {
	defer v.changed()
	v.findLastQuery = q
	if strings.TrimSpace(q) == "" || v.Doc == nil {
		v.searchSeq++
		v.searching = false
		v.Matches = nil
		v.MatchIndex = 0
		return
	}
	if invalidate == nil || v.Doc.PageCount() <= 12 {
		v.runSearchSync(q)
		return
	}
	v.searchSeq++
	seq := v.searchSeq
	v.searching = true
	doc := v.Doc
	go func() {
		if v.closed.Load() {
			return
		}
		matches := doc.Find(q)
		if v.closed.Load() {
			return
		}
		select {
		case v.searchDone <- pdfSearchResult{seq: seq, query: q, matches: matches}:
		default:
		}
		invalidate()
	}()
}

func (v *PDFViewer) stepMatch(delta int) {
	if len(v.Matches) == 0 {
		return
	}
	n := len(v.Matches)
	v.MatchIndex = ((v.MatchIndex+delta)%n + n) % n
	v.GoToPage(v.Matches[v.MatchIndex].Page, false)
}

func (v *PDFViewer) computeSlots(availW, availH float32, compact bool) {
	cnt := v.PageCount()
	v.slots = v.slots[:0]
	if cnt == 0 || availW <= 0 {
		v.totalContent = 0
		return
	}
	pad := pdfOuterPad
	if compact {
		pad = pdfCompactOuterPad
	}
	v.slotPad = pad
	innerW := max(120, availW-2*pad)
	innerH := max(120, availH-2*pad-48)

	twoPage := v.TwoPage && !compact && innerW >= 460 && cnt > 1
	y := pad

	sizePage := func(idx int, colW float32) (float32, float32) {
		info := v.Doc.PageInfoRotated(idx, v.ExtraRotate)
		aspect := float32(info.Aspect())
		if aspect <= 0 {
			aspect = 595.28 / 841.89
		}
		var w, h float32
		switch v.FitMode {
		case PDFFitPage:
			h = innerH
			w = h * aspect
			if w > colW {
				w = colW
				h = w / aspect
			}
		case PDFFreeZoom:
			baseW := min(colW, float32(860))
			w = baseW * v.Zoom
			h = w / aspect
		default: // PDFFitWidth
			w = min(colW, float32(860))
			h = w / aspect
		}
		return max(48, w), max(48, h)
	}

	if twoPage {
		colW := max(80, (innerW-pdfPageGap)/2)
		for i := 0; i < cnt; i += 2 {
			w0, h0 := sizePage(i, colW)
			if i+1 < cnt {
				w1, h1 := sizePage(i+1, colW)
				rowH := max(h0, h1)
				totalPairW := w0 + pdfPageGap + w1
				startX := max(pad, (availW-totalPairW)/2)
				v.slots = append(v.slots,
					pdfPageSlot{page: i, rect: ui.Rect{X: startX, Y: y + (rowH-h0)/2, W: w0, H: h0}},
					pdfPageSlot{page: i + 1, rect: ui.Rect{X: startX + w0 + pdfPageGap, Y: y + (rowH-h1)/2, W: w1, H: h1}},
				)
				y += rowH + pdfPageGap
			} else {
				startX := max(pad, (availW-w0)/2)
				v.slots = append(v.slots, pdfPageSlot{page: i, rect: ui.Rect{X: startX, Y: y, W: w0, H: h0}})
				y += h0 + pdfPageGap
			}
		}
	} else {
		for i := range cnt {
			w, h := sizePage(i, innerW)
			startX := max(pad, (availW-w)/2)
			v.slots = append(v.slots, pdfPageSlot{page: i, rect: ui.Rect{X: startX, Y: y, W: w, H: h}})
			y += h + pdfPageGap
		}
	}
	v.totalContent = y + pad + 36 // extra room for floating bottom bar
}

// PDFView renders a read-only interactive PDF reader inside the current UI parent.
func PDFView(v *PDFViewer, opts PDFOptions) ui.Element {
	c := ui.Current()
	t := opts.Theme
	if t == nil {
		t = c.Theme()
	}
	pg := opts.Page
	wb := pg.Whiteboard

	root := ui.Row().Key("pdf-root").Style(s.Grow(1), s.Width(s.Percent(100)), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
	if v == nil || v.LoadErr != nil || v.Doc == nil || v.Doc.PageCount() == 0 {
		root.Style(s.Align(s.Center), s.Justify(s.Center)).Style(s.Background(t.Background)).Children(func() {
			card := ui.Column().Key("pdf-err").Style(s.MaxWidth(420), s.Padding(24), s.Gap(10), s.Radius(12), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center))
			card.Children(func() {
				ui.Icon(iconFileDoc).Style(s.FontSize(28), s.TextColor(t.TextMuted))
				title := i18n.T("无法打开 PDF 文档")
				detail := i18n.T("文件可能已损坏或格式不受支持。")
				if v != nil && v.LoadErr != nil {
					if strings.Contains(v.LoadErr.Error(), "password-protected") {
						title = i18n.T("此 PDF 受密码保护")
						detail = i18n.T("当前暂不支持带密码锁定的加密 PDF 预览，可在系统阅读器中打开。")
					} else {
						detail = v.LoadErr.Error()
					}
				}
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
				ui.Text(detail).Style(s.FontSize(13), s.TextColor(t.TextMuted))
				if opts.RevealFile != nil {
					btn := ui.ButtonBase().Key("pdf-reveal-err").Style(s.Height(30), s.Padding(0, 12, 0, 12), s.Radius(8), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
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
		return root
	}

	var invalidate func()
	if opts.Async && !c.Instant() {
		invalidate = func() {
			c.Post(func() {
				if v.closed.Load() {
					return
				}
				if v.drainRenderResults(c.Now()) {
					v.changed()
				}
				v.releaseUploadedPixels()
			})
		}
	}
	v.drainRenderResults(c.Now())
	v.releaseUploadedPixels()
	deskBg := t.Background.Mix(t.Text, 0.035)
	root.Style(s.Background(deskBg))

	// Reader-wide shortcuts work whether focus is on the viewport or any toolbar button.
	root.OnShortcut(ui.Cmd|ui.Shift, ui.KeyO, func() {
		if !opts.Compact {
			v.ToggleOutline()
		}
	})
	root.OnShortcut(ui.Cmd, ui.KeyF, func() {
		v.OpenFind()
	})
	root.OnShortcut(ui.Cmd, ui.KeyG, func() {
		if v.FindOpen {
			v.stepMatch(1)
		}
	})
	root.OnShortcut(ui.Cmd|ui.Shift, ui.KeyG, func() {
		if v.FindOpen {
			v.stepMatch(-1)
		}
	})
	root.OnShortcut(ui.Cmd, ui.KeyEqual, func() {
		v.SetZoom(v.effectiveZoom() * 1.15)
	})
	root.OnShortcut(ui.Cmd, ui.KeyMinus, func() {
		v.SetZoom(v.effectiveZoom() / 1.15)
	})
	root.OnShortcut(ui.Cmd, ui.Key0, func() {
		v.SetFitMode(PDFFitWidth)
	})
	navigate := func(mod ui.Modifiers, key ui.Key, run func()) {
		root.OnShortcut(mod, key, func() {
			if !v.FindOpen && !v.PageInputOpen {
				run()
			}
		})
	}
	for _, k := range []ui.Key{ui.KeyLeft, ui.KeyPageUp} {
		navigate(0, k, func() { v.StepPage(-1) })
	}
	for _, k := range []ui.Key{ui.KeyRight, ui.KeyPageDown} {
		navigate(0, k, func() { v.StepPage(1) })
	}
	first := func() { v.GoToPage(0, false) }
	last := func() { v.GoToPage(v.PageCount()-1, false) }
	navigate(0, ui.KeyHome, first)
	navigate(ui.Cmd, ui.KeyUp, first)
	navigate(0, ui.KeyEnd, last)
	navigate(ui.Cmd, ui.KeyDown, last)
	root.Children(func() {
		ui.DynamicOn(func() [4]uint64 {
			v.observe()
			if !v.SidebarOpen || opts.Compact {
				return [4]uint64{^uint64(0)}
			}
			return [4]uint64{uint64(v.SidebarTab), uint64(v.CurrentPage), uint64(v.ExtraRotate), opts.CardGeneration}
		}, func(k [4]uint64) {
			if k[0] != ^uint64(0) {
				v.sidebarView(t, pg, opts, invalidate)
			}
		})
		stage := ui.Column().Key("pdf-stage").Style(s.Grow(1), s.Height(s.Percent(100)), s.MinWidth(0), s.MinHeight(0))
		stageSize := stage.Size()
		stage.Children(func() {
			scroll := ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Key("pdf-scroll").TrackScroll(v.Scroll.Track()).Focusable().FocusRing(false).Role(ui.RoleRegion).Label(i18n.T("PDF 阅读器"))
			scroll.Children(func() {
				canvas := ui.Box().Key("pdf-canvas").Style(s.NoShrink(true), s.Cursor(func() s.CursorShape {
					v.observe()
					if v.CropMode {
						return s.CursorCrosshair
					}
					return s.CursorDefault
				}))
				canvas.OnPress(func(down bool) {
					if down && !v.FindOpen && !v.PageInputOpen {
						scroll.Focus(ui.FocusOptions{PreventScroll: true})
					}
				})
				canvas.OnPointer(func(ev ui.PointerEvent) {
					if !v.CropMode {
						return
					}
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							v.cropDragging = true
							v.cropStart = ui.Point{X: ev.X, Y: ev.Y}
							v.cropCurr = v.cropStart
							canvas.Repaint()
						}
					case ui.PointerMove:
						if v.cropDragging {
							v.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
							canvas.Repaint()
						}
					case ui.PointerRelease:
						if v.cropDragging {
							v.cropCurr = ui.Point{X: ev.X, Y: ev.Y}
							v.finishPDFCrop(opts)
							canvas.Repaint()
						}
					case ui.PointerCancel:
						if v.cropDragging {
							v.cropDragging = false
							canvas.Repaint()
						}
					}
				})
				var lastCanvasW, lastCanvasH float32
				ui.Effect(func() {
					v.observe()
					size := stageSize.Get()
					availW, availH := size.Width, size.Height
					if availW <= 0 || availH <= 0 {
						return
					}
					if v.pendingJumpPage >= 0 {
						_ = v.Scroll.MaxY()
					}
					ui.Untrack(func() int {
						prevW := v.lastViewW
						hasResizeAnchor := false
						resizeFrac := float32(0)
						if prevW > 0 && math.Abs(float64(availW-prevW)) > 1.5 && v.pendingJumpPage < 0 && v.CurrentPage >= 0 && v.CurrentPage < len(v.slots) {
							oldSlot := v.slots[v.CurrentPage]
							if v.CurrentPage > 0 || v.Scroll.Y() > 4 {
								hasResizeAnchor = true
								resizeFrac = min(max((v.Scroll.Y()-oldSlot.rect.Y)/max(1, oldSlot.rect.H), -0.08), 0.95)
							}
						}
						v.lastViewW, v.lastViewH = availW, availH
						v.computeSlots(availW, availH, opts.Compact)
						if hasResizeAnchor && v.CurrentPage < len(v.slots) {
							newSlot := v.slots[v.CurrentPage]
							v.Scroll.SetY(max(0, newSlot.rect.Y+resizeFrac*newSlot.rect.H))
							v.suppressSyncTil = c.Now().Add(150 * time.Millisecond)
						}

						// Apply pending page jump once layout geometry and scroll bounds are ready.
						if v.pendingJumpPage >= 0 && v.pendingJumpPage < len(v.slots) {
							if (v.pendingJumpPage == 0 && v.pendingJumpFrac == 0) || v.Scroll.MaxY() > 0 || v.totalContent <= availH+4 {
								v.CurrentPage = v.pendingJumpPage
								targetSlot := v.slots[v.pendingJumpPage]
								targetY := max(0, targetSlot.rect.Y-v.slotPad) + v.pendingJumpFrac*targetSlot.rect.H
								// MaxY still describes the old canvas until the next layout.
								targetY = min(targetY, max(0, v.totalContent-availH))
								v.suppressSyncTil = c.Now().Add(320 * time.Millisecond)
								if v.pendingInstant || c.Preferences().ReduceMotion {
									v.Scroll.SetY(targetY)
								} else {
									v.Scroll.ScrollTo(v.Scroll.X(), targetY, ui.Animation{Duration: 240 * time.Millisecond})
								}
								v.pendingJumpPage = -1
								v.pendingJumpFrac = 0
								v.pendingInstant = false
							}
						}

						if v.RequestFocus {
							scroll.Focus(ui.FocusOptions{PreventScroll: true})
							v.RequestFocus = false
						}

						//Compute max content width for horizontal scroll when zoomed in > 100%.
						maxContentW := availW
						for _, sl := range v.slots {
							if right := sl.rect.X + sl.rect.W + pdfOuterPad; right > maxContentW {
								maxContentW = right
							}
						}

						canvasH := max(availH, v.totalContent)
						if maxContentW != lastCanvasW || canvasH != lastCanvasH {
							lastCanvasW, lastCanvasH = maxContentW, canvasH
							canvas.Style(s.Width(maxContentW), s.Height(canvasH))
						}
						canvas.Repaint()
						return 0
					})
				})
				ui.Watch(func() int {
					y := v.Scroll.Y()
					if v.Scroll.Scrolling() || v.pendingJumpPage >= 0 || len(v.slots) == 0 || v.lastViewH <= 0 {
						return -1
					}
					if c.Now().Before(v.suppressSyncTil) {
						return -1
					}
					return v.pageAtScroll(y, v.lastViewH)
				}, func(best, _ int) {
					if best >= 0 && v.CurrentPage != best {
						v.CurrentPage = best
						v.changed()
					}
				})
				canvas.Draw(func(p *ui.Painter, bounds ui.Rect) {
					_ = p.Visible()
					paintY := max(0, scroll.LayoutBounds().Y-canvas.LayoutBounds().Y)
					v.paintPages(p, bounds, paintY, v.lastViewH, t, pg, invalidate)
					v.paintCropOverlay(p, bounds, t)
				})
			})
			handleCanvasInput := canvasinput.Handler(func(ev canvasinput.Event) bool {
				return v.handleViewportInput(ev, v.lastViewH, opts)
			})
			handleCanvasInput.Keys(scroll)
			handleCanvasInput.Gestures(scroll)
			glassContextMenu(scroll, t, pg, func(m *PopupMenu) {
				v.buildContextMenu(m, opts)
			})

			ui.DynamicOn(func() bool { v.observe(); return v.FindOpen }, func(open bool) {
				if open {
					v.findBarView(t, pg, invalidate)
				}
			})
			type islandKey struct {
				width, zoom                  float32
				page, rotate                 int
				fit                          PDFFitMode
				side, two, input, find, crop bool
			}
			ui.DynamicOn(func() islandKey {
				v.observe()
				return islandKey{stageSize.Get().Width, v.Zoom, v.CurrentPage, v.ExtraRotate, v.FitMode, v.SidebarOpen, v.TwoPage, v.PageInputOpen, v.FindOpen, v.CropMode}
			}, func(k islandKey) { v.floatingIslandView(t, pg, wb, k.width, opts) })
		})
	})
	return root
}

func (v *PDFViewer) pageAtScroll(y, availH float32) int {
	if len(v.slots) == 0 {
		return v.CurrentPage
	}
	if v.CurrentPage >= 0 && v.CurrentPage < len(v.slots) {
		curRect := v.slots[v.CurrentPage].rect
		visTop, visBot := y, y+availH
		overlap := min(curRect.Y+curRect.H, visBot) - max(curRect.Y, visTop)
		if overlap >= min(curRect.H*0.65, availH*0.45) {
			return v.CurrentPage
		}
	}
	focalY := y + max(availH*0.36, 48)
	idx := sort.Search(len(v.slots), func(i int) bool {
		return v.slots[i].rect.Y > focalY
	})
	start := max(0, idx-4)
	end := min(len(v.slots), idx+2)
	best := v.CurrentPage
	if start > 0 {
		best = v.slots[start-1].page
	}
	for i := start; i < end; i++ {
		sl := v.slots[i]
		if focalY >= sl.rect.Y && focalY <= sl.rect.Y+sl.rect.H+pdfPageGap {
			return sl.page
		}
		if sl.rect.Y <= focalY {
			best = sl.page
		}
	}
	return best
}

func (v *PDFViewer) paintPages(p *ui.Painter, bounds ui.Rect, scrollY, viewH float32, t *ui.Theme, pg Page, invalidate func()) {
	dpi := max(p.Scale(), 1.0)
	overscan := max(viewH*0.85, 360)
	visTop := scrollY - overscan
	visBot := scrollY + max(viewH, 480) + overscan

	paperFill := s.RGB(255, 255, 255)
	paperBorder := s.RGBA(0, 0, 0, 0.08)
	shadowCol := s.RGBA(0, 0, 0, 0.11)
	matchFill := pg.FindMatch.Alpha(0.32)
	if pg.FindMatch.A == 0 {
		matchFill = s.RGBA(250, 204, 21, 0.30)
	}
	activeFill := pg.FindCurrent.Alpha(0.28)
	activeStroke := pg.FindCurrent.Alpha(0.85)
	if pg.FindCurrent.A == 0 {
		activeFill = s.RGBA(249, 115, 22, 0.26)
		activeStroke = s.RGBA(234, 88, 12, 0.85)
	}

	for _, sl := range v.slots {
		if sl.rect.Y+sl.rect.H < visTop || sl.rect.Y > visBot {
			continue
		}
		dst := ui.Rect{
			X: bounds.X + sl.rect.X,
			Y: bounds.Y + sl.rect.Y,
			W: sl.rect.W,
			H: sl.rect.H,
		}
		p.Shadow(dst, 5, 0, 4, 16, 0, shadowCol)
		p.Fill(dst, paperFill, 5)

		targetPx := int(math.Ceil(float64(sl.rect.W * dpi)))
		bmp := v.pageBitmap(sl.page, targetPx, p.Now(), invalidate)
		if bmp != nil {
			p.Clip(dst, 5, func() {
				p.Image(bmp, dst, ui.Contain)
			})
		} else {
			// Quiet skeleton shimmer lines while background worker decodes first frame.
			lineCol := s.RGBA(0, 0, 0, 0.055)
			mx := dst.X + dst.W*0.1
			mw := dst.W * 0.8
			for row := range 6 {
				ly := dst.Y + dst.H*(0.12+float32(row)*0.09)
				rw := mw
				if row == 0 {
					rw = mw * 0.55
				} else if row == 5 {
					rw = mw * 0.68
				}
				p.Fill(ui.Rect{X: mx, Y: ly, W: rw, H: max(6, dst.H*0.016)}, lineCol, 3)
			}
		}
		p.Border(dst, paperBorder, 1, 5)

		// Highlight in-PDF search matches on this page.
		if v.FindOpen && len(v.Matches) > 0 {
			for mi, m := range v.Matches {
				if m.Page != sl.page {
					continue
				}
				active := mi == v.MatchIndex
				fill := matchFill
				if active {
					fill = activeFill
				}
				if len(m.Rects) > 0 {
					for _, nr := range m.Rects {
						rr := pdfdoc.RotateNormRect(nr, v.ExtraRotate)
						hr := ui.Rect{
							X: dst.X + float32(rr.X)*dst.W - 2,
							Y: dst.Y + float32(rr.Y)*dst.H - 1.5,
							W: float32(rr.W)*dst.W + 4,
							H: float32(rr.H)*dst.H + 3,
						}
						p.Fill(hr, fill, 3)
						if active {
							p.Border(hr, activeStroke, 1.5, 3)
						}
					}
				} else if active {
					// Fallback page-level ring when native character boxes aren't available.
					p.Border(dst, activeStroke, 2, 5)
				}
			}
		}
	}
	_ = t
}

func (v *PDFViewer) handleViewportInput(ev canvasinput.Event, viewH float32, opts PDFOptions) bool {

	if ev.Kind == canvasinput.Scroll && ev.Mods&ui.Cmd != 0 {
		// ⌘ + wheel zooms smoothly.
		base := v.effectiveZoom()
		delta := float32(-ev.DY) * 0.0025
		if delta == 0 {
			delta = float32(ev.DX) * 0.0025
		}
		if delta != 0 {
			v.SetZoom(base * float32(math.Exp(float64(delta))))
			return true
		}
	}
	if ev.Kind != canvasinput.KeyDown {
		return false
	}
	shift := ev.Mods&ui.Shift != 0
	switch ev.Key {
	case ui.KeyEscape:
		if v.CropMode {
			v.CropMode = false
			v.cropDragging = false
			v.changed()
			return true
		}
		if v.PageInputOpen {
			v.PageInputOpen = false
			v.changed()
			return true
		}
		if v.FindOpen {
			v.FindOpen = false
			v.changed()
			return true
		}
		if opts.Done != nil {
			opts.Done()
			return true
		}
	case ui.KeyUp:
		v.Scroll.SetY(max(0, v.Scroll.Y()-72))
		return true
	case ui.KeyDown:
		v.Scroll.SetY(min(v.Scroll.MaxY(), v.Scroll.Y()+72))
		return true
	case ui.KeySpace:
		step := max(160, viewH*0.82)
		if shift {
			v.Scroll.ScrollTo(v.Scroll.X(), max(0, v.Scroll.Y()-step), ui.Animation{Duration: 180 * time.Millisecond})
		} else {
			v.Scroll.ScrollTo(v.Scroll.X(), min(v.Scroll.MaxY(), v.Scroll.Y()+step), ui.Animation{Duration: 180 * time.Millisecond})
		}
		return true
	}
	return false
}

func (v *PDFViewer) effectiveZoom() float32 {
	if v.FitMode == PDFFreeZoom {
		return v.Zoom
	}
	return 1.0
}

func (v *PDFViewer) zoomPercentLabel() string {
	if v.FitMode == PDFFitPage {
		return i18n.T("整页")
	}
	return fmt.Sprintf("%d%%", int(math.Round(float64(v.effectiveZoom()*100))))
}

func (v *PDFViewer) buildContextMenu(m *PopupMenu, opts PDFOptions) {
	GlassMenuItem(m, iconBookOpen, i18n.T("查找…")).OnClick(func() {
		defer v.changed()
		v.OpenFind()
	})
	if !opts.Compact {
		label := i18n.T("展开缩略图与目录")
		if v.SidebarOpen {
			label = i18n.T("收起缩略图与目录")
		}
		GlassMenuItem(m, iconOutline, label).OnClick(func() {
			defer v.changed()
			v.ToggleOutline()
		})
	}
	if !opts.Compact && opts.CreateCardFromCrop != nil {
		cropLabel := i18n.T("框选创建卡片")
		if v.CropMode {
			cropLabel = i18n.T("退出框选模式")
		}
		GlassMenuItem(m, iconCrop, cropLabel).OnClick(func() {
			defer v.changed()
			v.CropMode = !v.CropMode
			v.cropDragging = false
		})
	}
	m.Separator()
	GlassMenuItem(m, iconFit, i18n.T("适应宽度")).OnClick(func() {
		v.SetFitMode(PDFFitWidth)
	})
	GlassMenuItem(m, iconMaximize, i18n.T("适应整页")).OnClick(func() {
		v.SetFitMode(PDFFitPage)
	})
	if !opts.Compact {
		spreadLabel := i18n.T("双页并排视图")
		if v.TwoPage {
			spreadLabel = i18n.T("单页连续视图")
		}
		GlassMenuItem(m, iconColumns, spreadLabel).OnClick(func() {
			defer v.changed()
			v.TwoPage = !v.TwoPage
			v.pendingJumpPage = v.CurrentPage
			v.pendingInstant = true
		})
	}
	GlassMenuItem(m, iconRefreshCW, i18n.T("顺时针旋转 90°")).OnClick(func() {
		defer v.changed()
		v.RotateCW()
	})
	if opts.OpenSplit != nil {
		m.Separator()
		GlassMenuItem(m, iconExternalSplit, i18n.T("在分屏中阅读")).OnClick(func() {
			defer v.changed()
			opts.OpenSplit(v.CurrentPage + 1)
		})
	}
	if opts.RevealFile != nil {
		m.Separator()
		GlassMenuItem(m, iconExternalLink, i18n.RevealInFileManager()).OnClick(func() {
			defer v.changed()
			opts.RevealFile()
		})
	}
}

func (v *PDFViewer) sidebarView(t *ui.Theme, pg Page, opts PDFOptions, invalidate func()) {
	var related []RelatedCardItem
	if opts.RelatedCards != nil {
		related = opts.RelatedCards()
	}
	rail := ui.Column().Key("pdf-sidebar").Style(s.Width(pdfSidebarW), s.Height(s.Percent(100)), s.NoShrink(true), s.MinHeight(0), s.Background(t.Background), s.BorderColor(pg.TableLine), s.BorderWidth(0, 1, 0, 0))
	rail.Children(func() {
		hasOutlines := len(v.outlinesFlat) > 0
		hasCardsTab := opts.RelatedCards != nil
		hdr := ui.Row().Key("pdf-side-hdr").Style(s.Height(40), s.Padding(0, 8, 0, 8), s.Gap(3), s.Align(s.Center), s.BorderColor(pg.TableLine), s.BorderWidth(0, 0, 1, 0))
		hdr.Children(func() {
			if hasOutlines || hasCardsTab {
				type pdfTab struct {
					idx  int
					name string
				}
				var tabs []pdfTab
				tabs = append(tabs, pdfTab{0, i18n.T("缩略图")})
				if hasOutlines {
					tabs = append(tabs, pdfTab{1, i18n.T("目录")})
				}
				if hasCardsTab {
					lbl := i18n.T("卡片")
					if len(related) > 0 {
						lbl = fmt.Sprintf("%s %d", lbl, len(related))
					}
					tabs = append(tabs, pdfTab{2, lbl})
				}
				for _, tb := range tabs {
					tb := tb
					active := v.SidebarTab == tb.idx
					tab := ui.ButtonBase().Key(fmt.Sprintf("pdf-tab:%d", tb.idx)).Style(s.Height(26), s.Padding(0, 8, 0, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(tb.name)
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
						ui.Text(tb.name).Style(s.FontSize(12), s.FontWeight(s.Weight(weight)), s.TextColor(fg))
					})
					tab.OnClick(func() {
						defer v.changed()
						v.SidebarTab = tb.idx
					})
				}
			} else {
				ui.Textf(i18n.T("缩略图 · %d 页"), v.PageCount()).
					Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(t.TextMuted), s.Padding(0, 4, 0, 4))
			}
			ui.Box().Style(s.Grow(1))
			closeBtn := ui.ButtonBase().Key("pdf-side-close").Style(s.Width(24), s.Height(24)).Style(s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("收起 (⇧⌘O)"))
			closeBtn.Style(s.Hover(s.Background(pg.Hover)))
			closeBtn.Children(func() {
				ui.Icon(iconChevronsLeft).Style(s.FontSize(14), s.TextColor(t.TextMuted))
			})
			closeBtn.OnClick(func() {
				defer v.changed()
				v.SidebarOpen = false
			})
		})

		if hasCardsTab && v.SidebarTab == 2 {
			v.relatedCardsListView(t, pg, related, opts)
			return
		}

		if hasOutlines && v.SidebarTab == 1 {
			ui.ScrollView().Key("pdf-outline-scroll").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(v.OutlineScroll.Track()).Children(func() {
				list := ui.Column().Key("pdf-outline-list").Style(s.Padding(8), s.Gap(2))
				list.Children(func() {
					for i, item := range v.outlinesFlat {
						active := item.page == v.CurrentPage
						row := ui.Row().Key(fmt.Sprintf("pdf-out:%d", i)).Style(s.Height(30), s.Padding(0, 8, 0, float32(8+item.depth*12)), s.Gap(6), s.Radius(7), s.Align(s.Center), s.Cursor(s.CursorPointer)).Tooltip(item.title)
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
							ui.Text(item.title).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(fg), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
							if item.page >= 0 {
								ui.Text(strconv.Itoa(item.page+1)).Style(s.FontSize(11), s.TextColor(t.TextMuted))
							}
						})
						row.OnClick(func() {
							defer v.changed()
							if item.page >= 0 {
								v.GoToPage(item.page, false)
							}
						})
					}
				})
			})
			return
		}

		// Virtualized thumbnail strip.
		const itemH = float32(174)
		cnt := v.PageCount()
		ui.ScrollView().Key("pdf-thumb-scroll").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(v.ThumbScroll.Track()).Children(func() {
			totalH := float32(cnt)*itemH + 16
			wrap := ui.Box().Key("pdf-thumb-wrap").Style(s.Height(totalH), s.NoShrink(true))
			visTop := max(0, v.ThumbScroll.Y()-itemH*2)
			visBot := v.ThumbScroll.Y() + max(v.lastViewH, 600) + itemH*2
			first := max(0, int(visTop/itemH))
			last := min(cnt-1, int(visBot/itemH)+1)
			wrap.Children(func() {
				for idx := first; idx <= last; idx++ {
					pageIdx := idx
					active := pageIdx == v.CurrentPage
					info := v.Doc.PageInfoRotated(pageIdx, v.ExtraRotate)
					aspect := float32(info.Aspect())
					boxW, boxH := float32(118), float32(132)
					if aspect > boxW/boxH {
						boxH = max(44, boxW/aspect)
					} else {
						boxW = max(44, boxH*aspect)
					}

					cell := ui.Column().Key(fmt.Sprintf("pdf-th:%d", pageIdx)).
						Style(s.Position(s.Absolute), s.Left(10), s.Top(8+float32(pageIdx)*itemH), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Cursor(s.CursorPointer)).Style(s.Width(pdfSidebarW-20), s.Height(itemH-6))

					if active {
						cell.Style(s.Background(t.Accent.Alpha(0.11)))
					} else {
						cell.Style(s.Hover(s.Background(pg.Hover)))
					}

					bmp := v.thumbBitmap(pageIdx, invalidate)
					cell.Children(func() {
						sheet := ui.Box().Key("sheet").Style(s.Width(boxW), s.Height(boxH)).Style(s.Radius(4), s.Background(s.RGB(255, 255, 255)), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: s.RGBA(0, 0, 0, 0.11)}))
						if active {
							sheet.Style(s.BorderWidth(2), s.BorderColor(t.Accent))
						} else {
							sheet.Style(s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0.10)))
						}
						sheet.Draw(func(p *ui.Painter, r ui.Rect) {
							if bmp != nil {
								p.Clip(r, 4, func() {
									p.Image(bmp, r, ui.Contain)
								})
							}
						})
						numFg := t.TextMuted
						numWeight := 450
						if active {
							numFg = t.Accent
							numWeight = 600
						}
						ui.Text(strconv.Itoa(pageIdx+1)).Style(s.FontSize(11.5), s.FontWeight(s.Weight(numWeight)), s.TextColor(numFg))
					})
					cell.OnClick(func() {
						defer v.changed()
						v.GoToPage(pageIdx, false)
					})
				}
			})
		})
	})
}

func (v *PDFViewer) findBarView(t *ui.Theme, pg Page, invalidate func()) {
	bar := ui.Row().Key("pdf-find-bar").Style(s.Position(s.Absolute), s.Right(16), s.Top(12), s.Width(348), s.Height(38), s.Padding(0, 10, 0, 10), s.Gap(6), s.Radius(10), s.Align(s.Center), s.Background(pg.Popover), s.BorderWidth(1), s.BorderColor(pg.TableLine), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pg.MathShadow}))

	bar.Children(func() {
		ui.Icon(iconSearchPDF).Style(s.FontSize(14), s.TextColor(t.TextMuted))
		in := glassTextInput(&v.FindQuery).Placeholder(i18n.T("在 PDF 中查找…"))
		in.OnChange(func() { v.triggerSearch(v.FindQuery, invalidate) })
		in.Key("pdf-find-input").Label(i18n.T("在 PDF 中查找")).
			Style(s.FontSize(13), s.Padding(4, 4), s.Grow(1), s.MinWidth(0))
		if v.FindFocus {
			in.Focus()
			v.FindFocus = false
		}

		in.OnTextKey(func(ev ui.TextKey) bool {
			defer v.changed()
			switch ev.Key {
			case ui.KeyEnter:
				if v.FindQuery != v.findLastQuery {
					v.triggerSearch(v.FindQuery, invalidate)
				} else if ev.Mods&ui.Shift != 0 {
					v.stepMatch(-1)
				} else {
					v.stepMatch(1)
				}
				return true
			case ui.KeyEscape:
				v.FindOpen = false
				v.RequestFocus = true
				return true
			}
			return false
		})

		ui.DynamicOn(v.observe, func(uint64) {
			if strings.TrimSpace(v.FindQuery) != "" {
				status := i18n.T("无结果")
				if v.searching {
					status = "…"
				} else if len(v.Matches) > 0 {
					status = fmt.Sprintf("%d/%d", v.MatchIndex+1, len(v.Matches))
				}
				ui.Text(status).Style(s.FontSize(11.5), s.TextColor(t.TextMuted), s.NoWrap(true))
			}

			prevBtn := pdfIconBtn("pdf-find-prev", iconArrowUp, i18n.T("上一个匹配 (⇧Enter)"), len(v.Matches) == 0, pg, t)
			prevBtn.OnClick(func() {
				defer v.changed()
				v.stepMatch(-1)
			})
			nextBtn := pdfIconBtn("pdf-find-next", iconArrowDown, i18n.T("下一个匹配 (Enter)"), len(v.Matches) == 0, pg, t)
			nextBtn.OnClick(func() {
				defer v.changed()
				v.stepMatch(1)
			})
		})
		closeBtn := pdfIconBtn("pdf-find-close", iconClose, i18n.T("关闭 (Esc)"), false, pg, t)
		closeBtn.OnClick(func() {
			defer v.changed()
			v.FindOpen = false
			v.RequestFocus = true
		})
	})
}

func (v *PDFViewer) floatingIslandView(t *ui.Theme, pg Page, wb WhiteboardStyle, availW float32, opts PDFOptions) {
	cnt := v.PageCount()
	bg := wb.IslandFill
	border := wb.IslandBorder
	if bg.A == 0 {
		bg = pg.Popover
		border = pg.TableLine
	}

	holder := ui.Row().Key("pdf-island-wrap").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(14), s.Justify(s.Center)).PassThrough(true)
	holder.Children(func() {
		island := ui.Row().Key("pdf-island").Style(s.Height(36), s.Padding(0, 8, 0, 8), s.Gap(3), s.Radius(11), s.Align(s.Center), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 22, Spread: 0, Color: pg.MathShadow}))

		island.Children(func() {
			if !opts.Compact {
				sideBtn := pdfIconBtnActive("pdf-btn-side", iconOutline, i18n.T("缩略图与目录 (⇧⌘O)"), false, v.SidebarOpen, pg, t).
					Label(i18n.T("缩略图与目录"))
				sideBtn.OnClick(func() {
					defer v.changed()
					v.ToggleOutline()
				})
				pdfIslandDivider(pg)
			}

			prev := pdfIconBtn("pdf-btn-prev", iconChevronLeft, i18n.T("上一页 (←)"), v.CurrentPage <= 0, pg, t)
			prev.OnClick(func() {
				defer v.changed()
				v.StepPage(-1)
			})

			if v.PageInputOpen {
				pin := glassTextInput(&v.PageInputText)
				pin.Key("pdf-page-in").Style(s.Width(56), s.FontSize(12.5), s.Padding(2, 6)).Label(i18n.T("跳转到页码"))
				if v.PageInputFocus {
					pin.Focus()
					v.PageInputFocus = false
				}

				pin.OnTextKey(func(ev ui.TextKey) bool {
					defer v.changed()
					switch ev.Key {
					case ui.KeyEnter:
						if pNum, err := strconv.Atoi(strings.TrimSpace(v.PageInputText)); err == nil {
							v.GoToPage(pNum-1, false)
						}
						v.PageInputOpen = false
						v.RequestFocus = true
						return true
					case ui.KeyEscape:
						v.PageInputOpen = false
						v.RequestFocus = true
						return true
					}
					return false
				})
			} else {
				pagePill := ui.ButtonBase().Key("pdf-page-pill").Style(s.Height(26), s.Padding(0, 8, 0, 8), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("点击输入页码跳转"))
				pagePill.Style(s.Hover(s.Background(pg.Hover)))
				pagePill.Children(func() {
					ui.Textf("%d / %d", v.CurrentPage+1, cnt).
						Style(s.FontSize(12.5), s.FontWeight(550), s.TextColor(t.Text), s.NoWrap(true))
				})
				pagePill.OnClick(func() {
					defer v.changed()
					v.PageInputOpen = true
					v.PageInputFocus = true
					v.PageInputText = strconv.Itoa(v.CurrentPage + 1)
				})
			}

			next := pdfIconBtn("pdf-btn-next", iconChevronRight, i18n.T("下一页 (→)"), v.CurrentPage >= cnt-1, pg, t)
			next.OnClick(func() {
				defer v.changed()
				v.StepPage(1)
			})

			pdfIslandDivider(pg)

			zOut := pdfIconBtn("pdf-btn-zout", iconMinusZoom, i18n.T("缩小 (⌘-)"), false, pg, t)
			zOut.OnClick(func() {
				defer v.changed()
				v.SetZoom(v.effectiveZoom() / 1.2)
			})

			zReset := ui.ButtonBase().Key("pdf-btn-zpct").Style(s.Height(26), s.Padding(0, 7, 0, 7), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("重置为适应宽度 (⌘0)"))
			zReset.Style(s.Hover(s.Background(pg.Hover)))
			zReset.Children(func() {
				ui.Text(v.zoomPercentLabel()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(t.TextMuted), s.NoWrap(true))
			})
			zReset.OnClick(func() {
				v.SetFitMode(PDFFitWidth)
			})

			zIn := pdfIconBtn("pdf-btn-zin", iconPlus, i18n.T("放大 (⌘+)"), false, pg, t)
			zIn.OnClick(func() {
				defer v.changed()
				v.SetZoom(v.effectiveZoom() * 1.2)
			})

			if availW >= 420 {
				fitTip := i18n.T("适应整页")
				if v.FitMode == PDFFitPage {
					fitTip = i18n.T("适应宽度")
				}
				fitBtn := pdfIconBtnActive("pdf-btn-fit", iconFit, fitTip, false, v.FitMode == PDFFitPage, pg, t)
				fitBtn.OnClick(func() {
					if v.FitMode == PDFFitPage {
						v.SetFitMode(PDFFitWidth)
					} else {
						v.SetFitMode(PDFFitPage)
					}
				})
			}

			if !opts.Compact && availW >= 540 && cnt > 1 {
				twoBtn := pdfIconBtnActive("pdf-btn-two", iconColumns, i18n.T("双页并排视图"), false, v.TwoPage, pg, t)
				twoBtn.OnClick(func() {
					defer v.changed()
					v.TwoPage = !v.TwoPage
					v.pendingJumpPage = v.CurrentPage
					v.pendingInstant = true
				})
			}

			if availW >= 480 {
				rotBtn := pdfIconBtn("pdf-btn-rot", iconRotateCW, i18n.T("顺时针旋转 90°"), false, pg, t)
				rotBtn.OnClick(func() {
					defer v.changed()
					v.RotateCW()
				})
			}

			if !opts.Compact && opts.CreateCardFromCrop != nil {
				cropTip := i18n.T("框选摘录为知识卡片")
				if v.CropMode {
					cropTip = i18n.T("拖拽框选区域（Esc 退出）")
				}
				cropBtn := pdfIconBtnActive("pdf-btn-crop", iconCrop, cropTip, false, v.CropMode, pg, t).
					Label(i18n.T("框选摘录"))
				cropBtn.OnClick(func() {
					defer v.changed()
					v.CropMode = !v.CropMode
					v.cropDragging = false
				})
			}

			findBtn := pdfIconBtnActive("pdf-btn-find", iconSearchPDF, i18n.T("在 PDF 中查找 (⌘F)"), false, v.FindOpen, pg, t).
				Label(i18n.T("在 PDF 中查找"))
			findBtn.OnClick(func() {
				defer v.changed()
				if v.FindOpen {
					v.FindOpen = false
				} else {
					v.OpenFind()
				}
			})

			if opts.PinPage != nil {
				pinned := opts.PinnedPage == v.CurrentPage+1
				pinTip := fmt.Sprintf(i18n.T("在文档中固定显示第 %d 页"), v.CurrentPage+1)
				pinBtn := pdfIconBtnActive("pdf-btn-pin", iconPinPage, pinTip, false, pinned, pg, t)
				pinBtn.OnClick(func() {
					defer v.changed()
					opts.PinPage(v.CurrentPage + 1)
				})
			}

			if opts.OpenSplit != nil && availW >= 520 {
				spBtn := pdfIconBtn("pdf-btn-split", iconExternalSplit, i18n.T("在分屏中阅读"), false, pg, t)
				spBtn.OnClick(func() {
					defer v.changed()
					opts.OpenSplit(v.CurrentPage + 1)
				})
			}

			if opts.ExpandModal != nil {
				maxBtn := pdfIconBtn("pdf-btn-max", iconMaximize, i18n.T("全屏阅读"), false, pg, t)
				maxBtn.OnClick(func() {
					defer v.changed()
					opts.ExpandModal()
				})
			}

			if opts.Done != nil {
				pdfIslandDivider(pg)
				doneBtn := ui.ButtonBase().Key("pdf-btn-done").Style(s.Height(26), s.Padding(0, 10, 0, 10), s.Radius(7), s.Background(t.Accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
				doneBtn.Children(func() {
					ui.Text(i18n.T("完成")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.AccentText), s.NoWrap(true))
				})
				doneBtn.OnClick(func() {
					defer v.changed()
					opts.Done()
				})
			}
		})
	})
}

func pdfIslandDivider(pg Page) {
	ui.Box().Style(s.Width(1), s.Height(16)).Style(s.Background(pg.TableLine))
}

func pdfIconBtn(key string, icon *ui.SVG, tip string, disabled bool, pg Page, t *ui.Theme) ui.Element {
	return pdfIconBtnActive(key, icon, tip, disabled, false, pg, t)
}

func pdfIconBtnActive(key string, icon *ui.SVG, tip string, disabled, active bool, pg Page, t *ui.Theme) ui.Element {
	btn := ui.ButtonBase().Key(key).Style(s.Width(28), s.Height(28)).Style(s.Radius(7), s.Align(s.Center), s.Justify(s.Center)).Label(tip).Tooltip(tip)
	if disabled {
		btn.Disabled(true)
	} else {
		btn.Style(s.Cursor(s.CursorPointer))
		if active {
			btn.Style(s.Background(t.Accent.Alpha(0.15)))
		} else {
			btn.Style(s.Hover(s.Background(pg.Hover)))
		}
	}
	fg := t.Text
	if disabled {
		fg = t.TextMuted.Alpha(0.4)
	} else if active {
		fg = t.Accent
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.FontSize(14), s.TextColor(fg))
	})
	return btn
}

func (v *PDFViewer) Focus() { v.RequestFocus = true; v.changed() }
