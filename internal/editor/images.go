package editor

import (
	"fmt"
	stdcolor "image/color"
	"math"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ImageProblem distinguishes recovery actions from an opaque decode failure.
type ImageProblem uint8

const (
	ImageInvalid ImageProblem = iota
	ImageMissing
	ImageUnsupported
	ImageUnreadable
	ImageRemote
)

const maxSVGDimension = 16384

func validSVGDimensions(w, h float32) (float32, float32, bool) {
	if !(w > 0 && h > 0) || math.IsNaN(float64(w)) || math.IsNaN(float64(h)) || math.IsInf(float64(w), 0) || math.IsInf(float64(h), 0) {
		return 0, 0, false
	}
	if w > maxSVGDimension || h > maxSVGDimension {
		scale := float64(maxSVGDimension) / max(float64(w), float64(h))
		w = max(1, float32(float64(w)*scale))
		h = max(1, float32(float64(h)*scale))
	}
	return w, h, true
}

// SVGImageResource validates svg's dimensions and pre-builds stable light and
// dark SVG handles so per-frame painting hits MyGo's pointer-keyed SVG cache.
func SVGImageResource(svg *ui.SVG, local bool) ImageResource {
	if svg == nil {
		return ImageResource{Problem: ImageUnsupported, Local: local}
	}
	sw, sh := svg.Size()
	vw, vh, ok := validSVGDimensions(sw, sh)
	if !ok {
		return ImageResource{Problem: ImageUnsupported, Local: local}
	}
	return ImageResource{
		SVG:     svg.WithDark(false),
		SVGDark: svg.WithDark(true),
		Width:   int(math.Ceil(float64(vw))),
		Height:  int(math.Ceil(float64(vh))),
		Local:   local,
	}
}

// RasterizeSVGResource validates svg and pre-rasterizes light (and optionally
// dark) GPU-ready bitmaps off the UI thread so smooth scrolling does not
// re-rasterize complex vector scenes on every fractional scroll frame.
func RasterizeSVGResource(svg *ui.SVG, local, adaptive bool) ImageResource {
	res := SVGImageResource(svg, local)
	if res.Problem != ImageInvalid || res.SVG == nil {
		return res
	}
	vw, vh, ok := validSVGDimensions(res.SVG.Size())
	if !ok {
		return res
	}
	const maxRasterSide = 1600
	pw := max(1, int(math.Round(float64(vw)*2)))
	ph := max(1, int(math.Round(float64(vh)*2)))
	if pw > maxRasterSide || ph > maxRasterSide {
		scale := float64(maxRasterSide) / float64(max(pw, ph))
		pw = max(1, int(math.Round(float64(pw)*scale)))
		ph = max(1, int(math.Round(float64(ph)*scale)))
	}
	if rgba := res.SVG.Image(pw, ph, stdcolor.NRGBA{R: 0x1F, G: 0x20, B: 0x23, A: 0xFF}); rgba != nil {
		res.Bitmap = ui.NewBitmap(rgba)
	}
	if adaptive && res.SVGDark != nil {
		if rgba := res.SVGDark.Image(pw, ph, stdcolor.NRGBA{R: 0xE3, G: 0xE4, B: 0xE7, A: 0xFF}); rgba != nil {
			res.BitmapDark = ui.NewBitmap(rgba)
		}
	}
	return res
}

// snapSVGRect rounds fractional DIP coordinates and dimensions so smooth
// scrolling does not flip SVG target pixel heights by 1px and miss MyGo's cache.
func snapSVGRect(r ui.Rect) ui.Rect {
	return ui.Rect{
		X: float32(math.Round(float64(r.X))),
		Y: float32(math.Round(float64(r.Y))),
		W: max(1, float32(math.Round(float64(r.W)))),
		H: max(1, float32(math.Round(float64(r.H)))),
	}
}

// ImageResource is a decoded picture, a picture whose header dimensions are
// already known while its pixels decode in the background, or the reason it
// could not be loaded. Local means the host can reveal its file or the nearest
// existing folder.
type ImageResource struct {
	Bitmap        *ui.Bitmap
	BitmapDark    *ui.Bitmap
	SVG           *ui.SVG
	SVGDark       *ui.SVG
	Width, Height int
	Loading       bool
	Deferred      bool
	LoadedAt      time.Time
	Problem       ImageProblem
	Local         bool
	// Frames and Delays animate a GIF or WebP. Bitmap is its first frame, which
	// prints, and shows when the system reduces motion.
	Frames    []*ui.Bitmap
	Delays    []time.Duration
	LoopCount uint16 // Number of plays from LoadedAt. Zero repeats indefinitely.
}

// HasValidSVG reports whether r holds an SVG with finite, positive dimensions.
func (r ImageResource) HasValidSVG() bool {
	if r.SVG == nil {
		return false
	}
	_, _, ok := validSVGDimensions(r.SVG.Size())
	return ok
}

// SVGFor returns the cached light or dark SVG handle without allocating per frame.
func (r ImageResource) SVGFor(dark bool) *ui.SVG {
	if !r.HasValidSVG() {
		return nil
	}
	if dark && r.SVGDark != nil {
		return r.SVGDark
	}
	return r.SVG
}

// BitmapFor returns the dark-theme bitmap when available, falling back to Bitmap.
func (r ImageResource) BitmapFor(dark bool) *ui.Bitmap {
	if dark && r.BitmapDark != nil {
		return r.BitmapDark
	}
	return r.Bitmap
}

// HasVisual reports whether the resource has a decoded raster bitmap or vector SVG.
func (r ImageResource) HasVisual() bool {
	if r.Bitmap != nil {
		w, h := r.Bitmap.Size()
		if w > 0 && h > 0 {
			return true
		}
	}
	return r.HasValidSVG()
}

// IntrinsicSize returns the picture's natural DIP width and height, preferring
// explicit source dimensions or SVG metrics and falling back to Bitmap pixels.
func (r ImageResource) IntrinsicSize() (float32, float32) {
	if r.SVG != nil {
		if vw, vh, ok := validSVGDimensions(r.SVG.Size()); ok {
			return vw, vh
		}
		return 0, 0
	}
	if r.Width > 0 && r.Height > 0 {
		if vw, vh, ok := validSVGDimensions(float32(r.Width), float32(r.Height)); ok {
			return vw, vh
		}
	}
	if r.Bitmap != nil {
		w, h := r.Bitmap.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h)
		}
	}
	return 0, 0
}

func runsReferenceImage(runs []document.Run, src string) bool {
	for _, r := range runs {
		if r.IsImage() && (src == "" || r.Image.URL == src) {
			return true
		}
	}
	return false
}

// InvalidateImage drops a cached image entry (such as a placeholder whose
// background decode just finished) so the next frame picks up the new resource.
func (e *Editor) InvalidateImage(src string) {
	if e.images != nil {
		delete(e.images, src)
	}
	if v := &e.imageViewer; v.open && v.pending != nil && v.gallery[v.pending.index].src == src {
		e.loadGalleryImage(*v.pending)
	}
	e.invalidateImageLayouts(src)
	e.ready = false
	e.invalidate()
}

func (e *Editor) invalidateImageLayouts(src string) {
	for id, cached := range e.cache {
		if runsReferenceImage(cached.runs, src) {
			delete(e.cache, id)
			delete(e.heightHints, id)
		}
	}
}

// Layouts can outlive an entry in the image cache. Leave the dimensions
// for scrolling, and reload the visuals when the row returns to view.
func (r *ImageResource) deferVisual() {
	*r = ImageResource{Width: r.Width, Height: r.Height, Local: r.Local, Deferred: true}
}

func (l *textLayout) deferImages(evicted map[string]bool) {
	if l == nil || !l.hasImages {
		return
	}
	for j := range l.objects {
		obj := &l.objects[j]
		if obj.hasImage && (evicted == nil || evicted[obj.image.URL]) {
			obj.imageRes.deferVisual()
		}
	}
}

func (e *Editor) deferRowImages(evicted map[string]bool) {
	for i := range e.rows {
		r := &e.rows[i]
		if f := r.picture; f != nil && (evicted == nil || evicted[r.leaf.Block.URL]) {
			f.resource.deferVisual()
		}
		r.layout.deferImages(evicted)
	}
	if evicted == nil || evicted[e.Doc.Cover] {
		e.header.coverImage = nil
		e.header.coverRes = ImageResource{}
	}
}

// EvictBitmaps drops decoded raster bitmaps while preserving scroll, caret,
// undo history, and embedded PDF/book viewer state (such as for backgrounded
// pinned documents).
func (e *Editor) EvictBitmaps() {
	if e == nil {
		return
	}
	if len(e.images) > 0 {
		clear(e.images)
	}
	for id, cached := range e.cache {
		if runsReferenceImage(cached.runs, "") {
			delete(e.cache, id)
		}
	}
	e.deferRowImages(nil)
	for _, v := range e.pdfs {
		if v != nil {
			v.ClearBitmaps()
		}
	}
	for _, v := range e.books {
		if v != nil {
			v.ClearBitmaps()
		}
	}
	for _, section := range e.noteSections {
		if section.editor != nil {
			section.editor.EvictBitmaps()
		}
	}
	e.ready = false
}

// ClearImages releases all cached decoded image and embedded PDF bitmaps owned by this editor.
func (e *Editor) ClearImages() {
	if e == nil {
		return
	}
	if e.images != nil {
		clear(e.images)
		e.images = nil
	}
	for id, cached := range e.cache {
		if runsReferenceImage(cached.runs, "") {
			delete(e.cache, id)
			delete(e.heightHints, id)
		}
	}
	for _, v := range e.pdfs {
		if v != nil {
			v.ClearBitmaps()
		}
	}
	clear(e.pdfs)
	e.pdfs = nil
	for _, v := range e.books {
		if v != nil {
			v.ClearBitmaps()
		}
	}
	clear(e.books)
	e.books = nil
	for _, section := range e.noteSections {
		if section.editor != nil {
			section.editor.ClearImages()
		}
	}
	clear(e.noteSections)
}

type imageEnterEntry struct {
	start   time.Time
	delay   time.Duration
	pending bool
}

// FocusInsertedImage focuses a freshly inserted picture's caption line (with
// its default filename alt selected so typing immediately writes a caption)
// and triggers its Polaroid-to-page spring expansion.
func (e *Editor) FocusInsertedImage(id string) {
	e.sync()
	leaf, ok := e.Engine.LeafByID(id)
	if !ok {
		e.Focus()
		return
	}
	e.SetSelection(leaf.Start, leaf.End)
	e.imageCaptionID = id
	if e.imageEnters == nil {
		e.imageEnters = make(map[string]imageEnterEntry, 4)
	}
	clear(e.imageEnters)
	e.imageEnters[id] = imageEnterEntry{pending: true}
	e.ready = false
	e.Focus()
	e.reveal = true
}

// FocusInsertedImages triggers a staggered Polaroid-to-page entrance across
// multiple newly inserted images and focuses the last one.
func (e *Editor) FocusInsertedImages(ids []string) {
	if len(ids) == 0 {
		e.Focus()
		return
	}
	if len(ids) == 1 {
		e.FocusInsertedImage(ids[0])
		return
	}
	e.sync()
	if e.imageEnters == nil {
		e.imageEnters = make(map[string]imageEnterEntry, len(ids))
	}
	clear(e.imageEnters)
	for i, id := range ids {
		e.imageEnters[id] = imageEnterEntry{
			delay:   time.Duration(i) * 45 * time.Millisecond,
			pending: true,
		}
	}
	lastID := ids[len(ids)-1]
	e.FocusBlock(lastID)
	e.imageCaptionID = ""
	e.ready = false
	e.Focus()
	e.reveal = true
}

func (e *Editor) captionVisible(b *document.Block) bool {
	if e.printing || b == nil || isAtomicVisualBlock(b) {
		return false
	}
	if e.imageCaptionID == b.ID {
		return true
	}
	return e.captionedImages[b.ID] && strings.TrimSpace(b.Text()) != ""
}

// frameAt is the frame of an animated picture at now, and how long until
// the next; a still picture is its bitmap, for ever.
func (r ImageResource) frameAt(now time.Time) (*ui.Bitmap, time.Duration) {
	if len(r.Frames) < 2 || len(r.Delays) != len(r.Frames) {
		return r.Bitmap, 0
	}
	var total time.Duration
	for _, d := range r.Delays {
		total += d
	}
	if total <= 0 {
		return r.Bitmap, 0
	}
	at := time.Duration(now.UnixNano()) % total
	if r.LoopCount != 0 {
		elapsed := max(now.Sub(r.LoadedAt), 0)
		if elapsed/total >= time.Duration(r.LoopCount) {
			return r.Frames[len(r.Frames)-1], 0
		}
		at = elapsed % total
	}
	if at < 0 {
		at += total
	}
	for i, d := range r.Delays {
		if at < d {
			return r.Frames[i], d - at
		}
		at -= d
	}
	return r.Frames[0], r.Delays[0]
}

// playbackBitmap selects the frame to draw and schedules the next one.
// A finished finite animation keeps its final bitmap.
func (r ImageResource) playbackBitmap(p *ui.Painter, poster *ui.Bitmap) *ui.Bitmap {
	if len(r.Frames) < 2 || len(r.Delays) != len(r.Frames) {
		return poster
	}
	frame, next := r.frameAt(p.Now())
	if next > 0 {
		p.RepaintAfter(next)
	}
	return frame
}

// imageFigure owns the geometry shared by drawing, hit targets and printing.
// Like Textus, figures are centered at their natural size, constrained only by
// the column; failed pictures become a compact, actionable dashed card.
type imageFigure struct {
	resource           ImageResource
	bounds             ui.Rect
	contentH           float32
	compact            bool
	expandable         bool
	inImageRow         bool
	rowID              string
	colIndex           int
	colCount           int
	name               string
	title, alt, reason *textlayout.TextLayout
	altY, reasonY      float32
	actions            []imageAction
}

type imageAction struct {
	key, label string
	bounds     ui.Rect
}

type galleryImageItem struct {
	name, src string
	local     bool
}

type galleryRequest struct {
	index, step int
	updates     *ui.Signal[uint64]
}

type imageViewer struct {
	open, actual bool
	zoom         float32
	pan          ui.Point
	shownScale   float32
	shownPan     ui.Point
	zoomAtTime   time.Time
	openedAt     time.Time
	origin       ui.Rect
	name         string
	bitmap       *ui.Bitmap
	bitmapDark   *ui.Bitmap
	frames       []*ui.Bitmap
	delays       []time.Duration
	loopCount    uint16
	width        int
	height       int
	svg          *ui.SVG
	svgDark      *ui.SVG
	scroll       scrollPosition
	gallery      []galleryImageItem
	galleryIndex int
	pending      *galleryRequest
	lightboxOpts Options
}

func (v *imageViewer) hasVisual() bool {
	if v.bitmap != nil {
		w, h := v.bitmap.Size()
		if w > 0 && h > 0 {
			return true
		}
	}
	if v.svg != nil {
		_, _, ok := validSVGDimensions(v.svg.Size())
		return ok
	}
	return false
}

func (v *imageViewer) svgFor(dark bool) *ui.SVG {
	if dark && v.svgDark != nil {
		return v.svgDark
	}
	return v.svg
}

func (v *imageViewer) bitmapFor(dark bool) *ui.Bitmap {
	if dark && v.bitmapDark != nil {
		return v.bitmapDark
	}
	return v.bitmap
}

func (v *imageViewer) intrinsicSize() (float32, float32) {
	if v.bitmap != nil {
		if v.width > 0 && v.height > 0 {
			return float32(v.width), float32(v.height)
		}
		w, h := v.bitmap.Size()
		return float32(w), float32(h)
	}
	if v.svg != nil {
		if vw, vh, ok := validSVGDimensions(v.svg.Size()); ok {
			return vw, vh
		}
	}
	return 0, 0
}

// ReplaceImage preserves the current composition and makes the replacement a
// separate undo step. Invalidating both URLs also clears a cached load failure.
func (e *Editor) ReplaceImage(id, expected, next string) bool {
	e.UnmarkText()
	if !e.Engine.ReplaceImage(id, expected, next) {
		return false
	}
	delete(e.images, expected)
	delete(e.images, next)
	e.ready = false
	e.sync()
	return true
}

// ReplaceImageURLs replaces every image block URL present in replacements in a
// single undoable edit, returning the number of blocks updated.
func (e *Editor) ReplaceImageURLs(replacements map[string]string) int {
	if e.ReadOnly || len(replacements) == 0 {
		return 0
	}
	e.UnmarkText()
	changed := 0
	e.Engine.Edit(func() {
		for _, leaf := range e.Doc.Leaves() {
			if leaf.Block.Kind == "image" {
				next, ok := replacements[leaf.Block.URL]
				if ok && next != "" && next != leaf.Block.URL {
					delete(e.images, leaf.Block.URL)
					delete(e.images, next)
					leaf.Block.URL = next
					changed++
				}
				continue
			}
			for i := range leaf.Block.Runs {
				if !leaf.Block.Runs[i].IsImage() {
					continue
				}
				oldURL := leaf.Block.Runs[i].Image.URL
				next, ok := replacements[oldURL]
				if !ok || next == "" || next == oldURL {
					continue
				}
				delete(e.images, oldURL)
				delete(e.images, next)
				delete(e.cache, leaf.Block.ID)
				delete(e.heightHints, leaf.Block.ID)
				leaf.Block.Runs[i].Image.URL = next
				changed++
			}
		}
	})
	if changed > 0 {
		e.ready = false
		e.sync()
	}
	return changed
}

func imageName(src string) string {
	if u, err := url.Parse(src); err == nil && u.Host != "" {
		src = u.EscapedPath()
		if src == "" || src == "/" {
			return u.Host
		}
	}
	if decoded, err := url.PathUnescape(src); err == nil {
		src = decoded
	}
	src = strings.ReplaceAll(src, `\`, "/")
	if name := path.Base(src); name != "." && name != "/" && name != "" {
		return name
	}
	return i18n.T("未命名图片")
}

func (p ImageProblem) text() string {
	switch p {
	case ImageMissing:
		return i18n.T("这个路径下没有文件。")
	case ImageUnsupported:
		return i18n.T("文件存在，但格式不受支持或图片已损坏。")
	case ImageUnreadable:
		return i18n.T("无法读取图片，请检查文件及访问权限。")
	case ImageRemote:
		return i18n.T("无法加载网络图片，请检查网络、访问权限或替换为本地图片。")
	default:
		return i18n.T("图片路径无效，请重新选择图片。")
	}
}

func normalizeSVGResource(resource ImageResource) ImageResource {
	if resource.SVG != nil {
		if !resource.HasValidSVG() {
			resource.SVG = nil
			resource.SVGDark = nil
			if resource.Bitmap == nil && !resource.Loading && !resource.Deferred {
				resource.Problem = ImageUnsupported
			}
		} else if resource.SVGDark == nil {
			resource.SVGDark = resource.SVG.WithDark(true)
			resource.SVG = resource.SVG.WithDark(false)
		}
	}
	return resource
}

func (e *Editor) imageResource(src string, o Options) ImageResource {
	if resource, ok := e.images[src]; ok && !resource.Loading && !resource.Deferred {
		return resource
	}
	resource := ImageResource{}
	if o.LoadImage != nil {
		resource = normalizeSVGResource(o.LoadImage(src))
		if e.images == nil {
			e.images = make(map[string]ImageResource)
		}
		e.images[src] = resource
	}
	return resource
}

func (e *Editor) probeImageResource(src string, o Options) ImageResource {
	if resource, ok := e.images[src]; ok && !resource.Loading && !resource.Deferred {
		return resource
	}
	if e.printing || o.ProbeImage == nil {
		return e.imageResource(src, o)
	}
	if resource, ok := e.images[src]; ok && resource.Deferred {
		return resource
	}
	resource := normalizeSVGResource(o.ProbeImage(src))
	if e.images == nil {
		e.images = make(map[string]ImageResource)
	}
	e.images[src] = resource
	return resource
}

func (e *Editor) imageLoadWindow(o Options) (viewport, overscan float32) {
	if o.StaticPreviewHeight > 0 {
		return o.StaticPreviewHeight, 0
	}
	return max(e.viewport, 900), max(e.viewport, 1200)
}

func (e *Editor) layoutImageResource(src string, y float32, o Options) ImageResource {
	if e.printing || o.ProbeImage == nil {
		return e.imageResource(src, o)
	}
	vp, overscan := e.imageLoadWindow(o)
	if y <= e.Scroll.Y()+vp+overscan && y+vp >= e.Scroll.Y()-overscan {
		return e.imageResource(src, o)
	}
	return e.probeImageResource(src, o)
}

// syncViewportImages reports when a deferred image has changed its appearance.
func (e *Editor) syncViewportImages(o Options) bool {
	if e.printing || o.ProbeImage == nil || o.LoadImage == nil {
		return false
	}
	if !e.hasLayoutImages && len(e.images) == 0 && (e.Doc.Cover == "" || strings.HasPrefix(e.Doc.Cover, "gradient:")) {
		return false
	}
	vp, overscan := e.imageLoadWindow(o)
	winTop, winBottom := e.Scroll.Y()-overscan, e.Scroll.Y()+vp+overscan
	scanTop := winTop
	var keep map[string]bool
	if o.TrimImages != nil {
		// layoutImageResource allows a viewport of height for an unmeasured
		// picture. Protect those requests on this same pass over the rows.
		scanTop -= vp
		if e.imageKeep == nil {
			e.imageKeep = make(map[string]bool)
		}
		keep = e.imageKeep
	}

	changed := false
	if cover := e.Doc.Cover; cover != "" && !strings.HasPrefix(cover, "gradient:") {
		cr := e.header.coverRect
		if keep != nil && cr.Y+cr.H >= scanTop && cr.Y <= winBottom {
			keep[cover] = true
		}
		if cr.Y+cr.H >= winTop && cr.Y <= winBottom && e.header.coverImage == nil {
			res := e.imageResource(cover, o)
			if res.Bitmap != nil {
				e.header.coverImage = res.Bitmap
				e.header.coverRes = res
				changed = true
			}
		}
	}

	needRelayout := false
	for i := range e.rowSpace.between(scanTop, winBottom) {
		r := e.indexedRow(i)
		if keep != nil {
			if r.picture != nil {
				keep[r.leaf.Block.URL] = true
			}
			if l := r.layout; l != nil {
				for j := range l.objects {
					if l.objects[j].hasImage {
						keep[l.objects[j].image.URL] = true
					}
				}
			}
		}
		if r.rect.Y+r.rect.H < winTop || r.rect.Y > winBottom {
			continue
		}
		if f := r.picture; f != nil && f.resource.Deferred {
			oldW, oldH := f.resource.IntrinsicSize()
			res := e.imageResource(r.leaf.Block.URL, o)
			f.resource = res
			changed = changed || !res.Deferred
			newW, newH := res.IntrinsicSize()
			if (oldW != newW || oldH != newH) || (!res.Loading && !res.Deferred && !res.HasVisual()) {
				needRelayout = true
			}
		}
		if l := r.layout; l != nil {
			for j := range l.objects {
				obj := &l.objects[j]
				if !obj.hasImage || !obj.imageRes.Deferred {
					continue
				}
				oldW, oldH := obj.imageRes.IntrinsicSize()
				res := e.imageResource(obj.image.URL, o)
				obj.imageRes = res
				changed = changed || !res.Deferred
				newW, newH := res.IntrinsicSize()
				if (oldW != newW || oldH != newH) || (!res.Loading && !res.Deferred && !res.HasVisual()) {
					// Keep the resolved resource so relayout uses its final dimensions or error.
					e.invalidateImageLayouts(obj.image.URL)
					needRelayout = true
				}
			}
		}
	}
	if needRelayout {
		e.ready = false
		e.updateAfter(0)
	}

	if keep != nil {
		evicted := o.TrimImages(keep)
		clear(keep)
		if len(evicted) > 0 {
			evictSet := keep // reuse the scratch map
			for _, u := range evicted {
				evictSet[u] = true
				delete(e.images, u)
			}
			e.deferRowImages(evictSet)
			// Folded or virtualized rows can still have cached inline layouts.
			for _, cached := range e.cache {
				cached.layout.deferImages(evictSet)
			}
			clear(evictSet)
		}
	}
	return changed
}

func (e *Editor) layoutImage(r *row, o Options) float32 {
	b := r.leaf.Block
	f := &imageFigure{
		resource:   e.layoutImageResource(b.URL, r.rect.Y, o),
		inImageRow: e.inImageRow,
		rowID:      e.imageRowID,
		colIndex:   e.imageRowCol,
		colCount:   e.imageRowCount,
		name:       imageName(b.URL),
	}
	r.picture = f
	e.hasLayoutImages = true
	topPad, bottomPad := float32(16), float32(18)
	if f.inImageRow {
		topPad, bottomPad = 8, 8
	}
	x, y, w := r.rect.X, r.rect.Y+topPad, r.rect.W
	iw, ih := f.resource.IntrinsicSize()
	if iw > 0 && ih > 0 && (f.resource.HasVisual() || f.resource.Loading || f.resource.Deferred) {
		z := e.zoomFactor()
		var pw, ph float32
		preferredW := b.ImageWidth * z
		preferredH := b.ImageHeight * z
		if e.imageResize.id == b.ID {
			preferredW = e.imageResize.width
			preferredH = 0
		}
		switch {
		case preferredW > 0 && preferredH > 0:
			pw, ph = preferredW, preferredH
			if pw > w {
				s := w / pw
				pw = w
				ph *= s
			}
		case preferredW > 0:
			scale := min(w, preferredW) / max(1, iw)
			pw, ph = min(w, iw*scale), ih*scale
		case preferredH > 0:
			scale := preferredH / max(1, ih)
			if iw*scale > w {
				scale = w / max(1, iw)
			}
			pw, ph = min(w, iw*scale), ih*scale
		default:
			if f.inImageRow && iw >= 32 {
				pw = w
				ph = w * ih / iw
			} else {
				scale := min(z, w/max(1, iw))
				pw, ph = min(w, iw*scale), ih*scale
			}
		}
		if e.printing && ph > 850 {
			// A whole picture fits an A4 page; the interactive view has no
			// fixed height limit, so tall screenshots remain readable.
			s := 850 / ph
			pw *= s
			ph *= s
		}
		f.contentH = ph
		if !e.printing && e.imageMaxHeight > 0 && ph > e.imageMaxHeight {
			f.expandable = true
			if !e.imageExpanded[b.ID] {
				f.compact = true
				ph = e.imageMaxHeight
			}
		}
		fx := x + (w-pw)/2
		switch b.Align {
		case "left":
			fx = x
		case "right":
			fx = x + w - pw
		}
		f.bounds = ui.Rect{X: fx, Y: y, W: pw, H: ph}
		r.x, r.y = x, y+ph+8
		bottom := y + ph
		if e.captionVisible(b) {
			_, h := r.layout.Size()
			bottom = r.y + max(20, h)
		}
		r.rect.H = bottom - r.rect.Y + bottomPad
		return r.rect.H
	}
	if f.resource.Loading || f.resource.Deferred {
		ph := min(float32(220), max(96, w*0.42))
		f.bounds = ui.Rect{X: x, Y: y, W: w, H: ph}
		r.x, r.y = x, y+ph+8
		r.rect.H = y + ph - r.rect.Y + bottomPad
		return r.rect.H
	}
	title := i18n.T("无法显示图片：") + f.name
	if f.resource.Problem == ImageMissing {
		title = i18n.T("找不到图片：") + f.name
	}
	alt := strings.TrimSpace(b.Text())
	if alt == f.name {
		alt = ""
	}
	headFont := textlayout.Font{Family: "system-ui", Size: 14, Weight: 600, LineHeight: 1.45}
	altFont := textlayout.Font{Family: "system-ui", Size: 14, Italic: true, LineHeight: 1.45}
	reasonFont := textlayout.Font{Family: "system-ui", Size: 13, LineHeight: 1.45}
	natural := func(text string, font textlayout.Font) float32 {

		l := textlayout.ShapeText(text, font.Style(), 0)
		width, _ := l.Size()
		return width
	}
	cardW := min(w, max(natural(title, headFont)+22, natural(alt, altFont), natural(f.resource.Problem.text(), reasonFont), 250)+28)
	cardW = min(cardW, 640)
	cardX := x + (w-cardW)/2
	switch b.Align {
	case "left":
		cardX = x
	case "right":
		cardX = x + w - cardW
	}
	f.bounds = ui.Rect{X: cardX, Y: y, W: cardW}
	inner := max(1, cardW-28)
	f.title = textlayout.ShapeText(title, headFont.Style(), max(1, inner-22))
	_, headH := f.title.Size()
	cursor := float32(10) + max(18, headH)
	if alt != "" {
		cursor += 2
		f.altY = cursor
		f.alt = textlayout.ShapeText(alt, altFont.Style(), inner)
		_, h := f.alt.Size()
		cursor += h
	}
	f.reasonY = cursor + 2
	f.reason = textlayout.ShapeText(f.resource.Problem.text(), reasonFont.Style(), inner)
	_, reasonH := f.reason.Size()
	cursor = f.reasonY + reasonH
	if !e.printing {
		var actions []imageAction
		if o.ReplaceImage != nil {
			actions = append(actions, imageAction{key: "choose", label: i18n.T("重新选择图片…")})
		}
		if o.RevealImage != nil && f.resource.Local {
			actions = append(actions, imageAction{key: "reveal", label: i18n.T("在文件夹中显示")})
		}
		if len(actions) > 0 {
			cursor += 8
			x := float32(14)
			for _, action := range actions {
				bw := min(inner, natural(action.label, textlayout.Font{Family: "system-ui", Size: 13})+20)
				if x > 14 && x+bw > cardW-14 {
					x = 14
					cursor += 34
				}
				action.bounds = ui.Rect{X: f.bounds.X + x, Y: y + cursor, W: bw, H: 28}
				f.actions = append(f.actions, action)
				x += bw + 6
			}
			cursor += 28
		}
	}
	f.bounds.H = cursor + 10
	r.x, r.y = f.bounds.X+14, y+f.altY
	if e.captionVisible(b) {
		// Captions are editable through the block's text input. Keep the
		// editing line outside the recovery card and its action targets.
		r.x, r.y = x, y+f.bounds.H+8
		_, h := r.layout.Size()
		r.rect.H = r.y + max(20, h) - r.rect.Y + 18
	} else {
		r.rect.H = y + f.bounds.H - r.rect.Y + 18
	}
	return r.rect.H
}

func (e *Editor) paintImage(p *ui.Painter, bounds ui.Rect, row row, t *ui.Theme) {
	f := row.picture
	dx, dy := e.visualOffset(row)
	vis := e.imageVisualRect(row)
	r := ui.Rect{X: bounds.X + vis.X, Y: bounds.Y + vis.Y, W: vis.W, H: vis.H}
	if e.isImageDragged(row.leaf.Block.ID) {
		p.Fill(r, t.Accent.Alpha(0.05), 8)
		p.StrokeDashed(r, e.page.TableLine, 8, 1.2)
		return
	}

	drawBody := func() {
		if f.resource.HasVisual() {
			var src ui.ImageSource
			var isSVG bool
			if bitmap := f.resource.BitmapFor(t.Dark); bitmap != nil {
				if !e.printing && !e.reduceMotion && !e.windowInactive && r.Y+r.H > bounds.Y+e.Scroll.Y() && r.Y < bounds.Y+e.Scroll.Y()+e.viewport {
					bitmap = f.resource.playbackBitmap(p, bitmap)
				}
				src = bitmap
			} else if svg := f.resource.SVGFor(t.Dark); svg != nil {
				src = svg
				isSVG = true
			}
			p.Shadow(r, 8, 0, 2, 10, 0, e.page.ImageShadow)
			barBox, viewH, contentH, scrollY, compact := e.imageVScrollFor(row)
			p.Clip(r, 8, func() {
				imgRect := r
				if compact {
					imgRect = ui.Rect{X: r.X, Y: r.Y - scrollY, W: r.W, H: contentH}
				}
				if isSVG {
					imgRect = snapSVGRect(imgRect)
				}
				p.Image(src, imgRect, ui.Contain)
				if !e.printing && !e.reduceMotion && !f.resource.LoadedAt.IsZero() {
					const fadeDur = 120 * time.Millisecond
					if elapsed := p.Now().Sub(f.resource.LoadedAt); elapsed >= 0 && elapsed < fadeDur {
						u := float32(elapsed) / float32(fadeDur)
						veil := (1 - u) * (1 - u)
						p.Fill(r, t.Background.Alpha(veil), 0)
						p.AnimationFrame()
					}
				}
				if compact && scrollY < contentH-viewH-1 {
					fadeH := min(float32(36), r.H)
					paintBottomFade(p, ui.Rect{
						X: r.X,
						Y: r.Y + r.H - fadeH,
						W: r.W,
						H: fadeH,
					}, t.Background, 0.80)
				}
			})
			if compact && (e.hovered(f.bounds, 0) || e.imageVBarDrag == row.leaf.Block.ID || scrollY > 0) {
				barBox.X += bounds.X + (vis.X - f.bounds.X)
				barBox.Y += bounds.Y + (vis.Y - f.bounds.Y)
				p.Scrollbar(ui.Scrollbar{Box: barBox, Horizontal: false, View: viewH, Content: contentH, Offset: scrollY}, ui.ScrollbarState{Dragging: e.imageVBarDrag == row.leaf.Block.ID})
			}
			if !e.printing && e.imageResize.id == row.leaf.Block.ID && row.rect.W > 0 {
				pct := max(1, min(100, int(math.Round(float64(f.bounds.W/row.rect.W*100)))))
				txt := textlayout.ShapeText(fmt.Sprintf("%d%%", pct), style.Of(style.Font("system-ui"), style.FontSize(12), style.FontWeight(600)), 0)
				tw, th := txt.Size()
				pill := ui.Rect{X: r.X + (r.W-tw-20)/2, Y: r.Y + 10, W: tw + 20, H: max(24, th+8)}
				p.Fill(pill, e.page.Scrim.Alpha(0.75), pill.H/2)
				txt.Draw(p, pill.X+10, pill.Y+(pill.H-th)/2, e.page.OnScrim)
			}
		} else if f.resource.Loading || f.resource.Deferred {
			p.Fill(r, e.page.CodeFill, 8)
			p.Border(r, e.page.CodeBorder, 1, 8)
			ic := min(float32(20), min(r.W, r.H)/2)
			if ic >= 12 {
				p.Icon(iconImage, ui.Rect{X: r.X + (r.W-ic)/2, Y: r.Y + (r.H-ic)/2, W: ic, H: ic}, e.page.Placeholder)
			}
		} else {
			p.StrokeDashed(r, e.page.Caption, 8, 1)
			p.Icon(iconImage, ui.Rect{X: r.X + 14, Y: r.Y + 12, W: 16, H: 16}, e.page.Caption)
			f.title.Draw(p, r.X+36, r.Y+10, t.Text)
			if f.alt != nil {
				f.alt.Draw(p, r.X+14, r.Y+f.altY, e.page.Caption)
			}
			f.reason.Draw(p, r.X+14, r.Y+f.reasonY, e.page.Caption)
		}
		selection := e.Selection().Range
		if !e.printing && e.focused && (selection.Start == selection.End && e.Engine.LeafAt(e.Caret).Block.ID == row.leaf.Block.ID || selection.End > row.leaf.Start && selection.Start <= row.leaf.End) {
			p.Border(ui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, t.Accent, 2, 10)
		}
	}

	if enter, ok := e.imageEnters[row.leaf.Block.ID]; ok {
		if e.printing || e.reduceMotion {
			delete(e.imageEnters, row.leaf.Block.ID)
			drawBody()
		} else {
			if enter.pending {
				enter.start = p.Now()
				enter.pending = false
				e.imageEnters[row.leaf.Block.ID] = enter
			}
			const dur = 220 * time.Millisecond
			elapsed := p.Now().Sub(enter.start) - enter.delay
			if elapsed < 0 {
				p.Transform(ui.Scaling(0.86, 0.86).Around(r.X+r.W/2, r.Y+r.H/2), drawBody)
				p.AnimationFrame()
			} else if elapsed < dur {
				u := float32(elapsed) / float32(dur)
				inv := 1 - u
				ease := 1 - inv*inv*inv
				scale := 0.86 + 0.14*ease
				deg := -3.5 * (1 - ease)
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				p.Transform(ui.Rotation(deg).Then(ui.Scaling(scale, scale)).Around(cx, cy), drawBody)
				p.AnimationFrame()
			} else {
				delete(e.imageEnters, row.leaf.Block.ID)
				drawBody()
			}
		}
	} else {
		drawBody()
	}

	if !e.printing && e.imageCaptionID == row.leaf.Block.ID && row.leaf.Block.Text() == "" {
		ph := textlayout.ShapeText(i18n.T("添加图片说明…"), style.Of(style.Font("system-ui"), style.FontSize(13)), 0)
		pw, _ := ph.Size()
		ph.Draw(p, bounds.X+row.rect.X+dx+(row.rect.W-pw)/2, bounds.Y+row.y+dy, e.page.Placeholder)
	}
}

// paintFileDropPreview draws the dashed drop slot and a tilted Polaroid card
// beside the pointer while files are dragged over the document.
func (e *Editor) paintFileDropPreview(p *ui.Painter, bounds ui.Rect, t *ui.Theme) {
	if e.printing || e.fileOver < 0 {
		return
	}
	y := bounds.Y + e.fileOver - 4
	slot := ui.Rect{X: bounds.X + e.padding, Y: y - 14, W: max(48, e.bodyWidth()), H: 28}
	p.Fill(slot, t.Accent.Alpha(0.06), 7)
	p.StrokeDashed(slot, t.Accent.Alpha(0.65), 7, 1.25)
	hint := textlayout.ShapeText(i18n.T("松手插入图片或打开/导入文档"), style.Of(style.Font("system-ui"), style.FontSize(12), style.FontWeight(500)), 0)
	hw, hh := hint.Size()
	if slot.W > hw+16 {
		hint.Draw(p, slot.X+(slot.W-hw)/2, slot.Y+(slot.H-hh)/2, t.Accent.Alpha(0.85))
	}

	if !e.pointerInside && !e.fileDragInside {
		return
	}
	card := ui.Rect{
		X: bounds.X + e.pointer.X + 14,
		Y: bounds.Y + e.pointer.Y - 46,
		W: 96,
		H: 78,
	}
	deg := float32(-4.5)
	if e.reduceMotion {
		deg = 0
	}
	cx, cy := card.X+card.W/2, card.Y+card.H/2
	p.Transform(ui.Rotation(deg).Around(cx, cy), func() {
		p.Shadow(card, 8, 0, 6, 18, 0, e.page.MathShadow)
		p.Fill(card, e.page.Popover, 8)
		p.Border(card, e.page.MathBorder, 1, 8)
		photo := ui.Rect{X: card.X + 7, Y: card.Y + 7, W: card.W - 14, H: card.H - 24}
		p.Fill(photo, t.Accent.Alpha(0.11), 4)
		p.Icon(iconImage, ui.Rect{X: photo.X + (photo.W-20)/2, Y: photo.Y + (photo.H-20)/2, W: 20, H: 20}, t.Accent)
		bar := ui.Rect{X: card.X + 20, Y: card.Y + card.H - 11, W: card.W - 40, H: 4}
		p.Fill(bar, e.page.Placeholder.Alpha(0.45), 2)
	})
}

func (e *Editor) imageControls(surface ui.Element, options *Options) {
	pictureHoverID := ui.NewSignal("")
	type pictureRow struct {
		id                string
		index, start, end int
		figure            *imageFigure
		bounds            ui.Rect
		readonly          bool
	}
	scrollBucket := ui.NewMemo(func() int {
		step := max(float32(250), e.viewport*0.5)
		return int(e.Scroll.Y() / step)
	})
	lastRows := make(map[string]pictureRow)
	rows := func() []pictureRow {
		e.mount.revision.Get()
		if e.printing || (e.dragActive && !e.imgDrag.holding) || !e.hasLayoutImages {
			clear(lastRows)
			return nil
		}
		_ = scrollBucket.Get()
		return ui.Untrack(func() []pictureRow {
			var visible []pictureRow
			overscan := max(float32(250), e.viewport*0.5)
			scrollY := e.Scroll.Y()
			draggingID := ""
			if e.imgDrag.holding || e.imgDrag.active {
				draggingID = e.imgDrag.id
			}
			addedDrag := false
			for i := range e.visibleRows(overscan) {
				row := e.indexedRow(i)
				f := row.picture
				if f == nil || f.resource.Loading || f.resource.Deferred {
					continue
				}
				id := row.leaf.Block.ID
				keepForDrag := draggingID != "" && id == draggingID
				if !keepForDrag && (row.rect.Y+row.rect.H < scrollY-overscan || row.rect.Y > scrollY+e.viewport+overscan) {
					continue
				}
				if keepForDrag {
					if frozen, ok := lastRows[id]; ok {
						visible = append(visible, frozen)
						addedDrag = true
						continue
					}
					addedDrag = true
				}
				visible = append(visible, pictureRow{id, i, row.leaf.Start, row.leaf.End, f, f.bounds, e.ReadOnly})
			}
			if draggingID != "" && !addedDrag {
				if frozen, ok := lastRows[draggingID]; ok {
					visible = append(visible, frozen)
				} else if idx, ok := e.rowIDs[draggingID]; ok {
					row := e.indexedRow(idx)
					if f := row.picture; f != nil && !f.resource.Loading && !f.resource.Deferred {
						visible = append(visible, pictureRow{draggingID, idx, row.leaf.Start, row.leaf.End, f, f.bounds, e.ReadOnly})
					}
				}
			}
			clear(lastRows)
			for _, pr := range visible {
				lastRows[pr.id] = pr
			}
			return visible
		})
	}
	ui.For(rows, func(r pictureRow) string { return r.id }, func(item pictureRow) {
		c := ui.Current()
		o := *options
		row := *e.indexedRow(item.index)
		f := row.picture
		id, src := row.leaf.Block.ID, row.leaf.Block.URL
		key := "image:" + id

		if !f.resource.HasVisual() {
			r := f.bounds
			status := ui.Box().Key(key+":status").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y)).Style(style.Width(r.W), style.Height(r.H)).
				Role(ui.RoleImage).Label(i18n.T("无法显示图片：") + f.name + "。" + row.leaf.Block.Text() + "。" + f.resource.Problem.text()).Tooltip(src)
			status.OnHover(func(in bool) {
				if in {
					e.hoverID = row.leaf.Owner
				}
			})
			status.OnClick(func() {
				e.clearBlocks()
				if e.imageCaptionID != "" {
					e.imageCaptionID, e.ready = "", false
				}
				e.FocusBlock(id)
				e.Focus()
			})
			glassContextMenu(status, c.Theme(), e.page, func(m *PopupMenu) {
				isRemote := !f.resource.Local && isRemoteHTTPImageURL(src)
				hasTop := false
				if isRemote && o.ReloadImage != nil {
					hasTop = true
					GlassMenuItem(m, iconRefreshCW, i18n.T("重新加载")).OnClick(func() {
						o.ReloadImage(src)
					})
				}
				if !e.ReadOnly && o.ReplaceImage != nil {
					hasTop = true
					GlassMenuItem(m, iconImage, i18n.T("重新选择图片…")).OnClick(func() {
						o.ReplaceImage(id, src)
					})
				}
				if src != "" {
					hasTop = true
					GlassMenuItem(m, iconCopy, imageCopyLinkLabel(src)).OnClick(func() {
						c.WriteClipboard(src)
					})
				}
				if isRemote && o.OpenImageExternal != nil {
					hasTop = true
					GlassMenuItem(m, iconGlobe, i18n.T("在浏览器中打开")).OnClick(func() {
						o.OpenImageExternal(src)
					})
				}
				if o.RevealImage != nil && f.resource.Local {
					hasTop = true
					GlassMenuItem(m, iconExternalLink, i18n.T("在文件夹中显示")).OnClick(func() {
						o.RevealImage(src)
					})
				}
				if !e.ReadOnly {
					if hasTop {
						m.Separator()
					}
					GlassDangerMenuItem(m, iconTrash, i18n.T("删除")).OnClick(func() {
						e.deleteAtomicBlock(id, true)
						e.Focus()
					})
				}
			})
		}
		for _, action := range f.actions {
			b := e.imageButton(key+":"+action.key, action.label, action.bounds)
			b.OnClick(func() {
				if action.key == "choose" {
					o.ReplaceImage(id, src)
				} else {
					o.RevealImage(src)
				}
			})
		}

		if !f.resource.HasVisual() {
			return
		}
		r := f.bounds
		picture := ui.Box().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Cursor(style.CursorPointer)).Style(style.Width(r.W), style.Height(r.H)).
			Focusable().Role(ui.RoleButton).Label(i18n.T("查看图片：") + f.name).Tooltip(row.leaf.Block.Text())
		ui.OnCleanup(func() {
			if (e.imgDrag.holding || e.imgDrag.active) && e.imgDrag.id == id {
				e.cancelImageDrag()
			}
		})
		pictureHover := hoverSignal(picture)
		ui.Effect(func() {
			if pictureHover.Get() {
				pictureHoverID.Set(id)
				e.hoverID = row.leaf.Owner
			} else if pictureHoverID.Peek() == id {
				pictureHoverID.Set("")
			}
		})
		picture.OnClick(func() {
			if e.imgDrag.wasActive {
				e.imgDrag.wasActive = false
				return
			}
			e.FocusBlock(id)
			if e.imageCaptionID != "" {
				e.imageCaptionID, e.ready = "", false
			}
		})

		open := func() { e.openImageLightbox(id, f.name, f.resource, picture.Bounds(), src, o); e.invalidate() }
		picture.OnShortcut(0, ui.KeyEnter, open).OnShortcut(0, ui.KeySpace, open)
		handleCanvasInput := canvasinput.Handler(func(ev canvasinput.Event) bool {
			if ev.Kind == canvasinput.PointerDown && ev.Button == 0 && ev.Clicks == 2 {
				open()
				return true
			}
			if e.handleImageBoxInput(id, r, ev) {
				e.invalidate()
				return true
			}
			if ev.Kind != canvasinput.KeyDown {
				return false
			}
			switch ev.Key {
			case ui.KeyEscape:
				if e.imgDrag.holding || e.imgDrag.active {
					e.cancelImageDrag()
					return true
				}
				return false
			case ui.KeyBackspace, ui.KeyDelete:
				if e.ReadOnly {
					e.refused = true
					e.invalidate()
					return true
				}
				e.deleteAtomicBlock(id, ev.Key == ui.KeyBackspace)
			case ui.KeyLeft, ui.KeyUp:
				e.SetSelection(max(0, row.leaf.Start-1), max(0, row.leaf.Start-1))
			case ui.KeyRight, ui.KeyDown:
				e.SetSelection(min(e.Len(), row.leaf.End+1), min(e.Len(), row.leaf.End+1))
			default:
				return false
			}
			e.Focus()
			return true
		})
		handleCanvasInput.Keys(picture)
		handleCanvasInput.Gestures(picture)
		handleCanvasInput.PointerEvents(picture)
		picture.OnPointer(func(ev ui.PointerEvent) {
			if e.ReadOnly {
				return
			}
			sb := e.surfaceBounds(surface)
			pt := ui.Point{X: ev.Window.X - sb.X, Y: ev.Window.Y - sb.Y}
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 || ev.Clicks >= 2 {
					return
				}
				e.imgDrag.wasActive = false
				curRow, curFig := row, f
				if idx, ok := e.rowIDs[id]; ok {
					curRow = *e.indexedRow(idx)
					if curRow.picture != nil {
						curFig = curRow.picture
					}
				}
				barBox, _, _, _, compact := e.imageVScrollFor(curRow)
				if compact && pt.X >= barBox.X && pt.X <= barBox.X+barBox.W && pt.Y >= barBox.Y && pt.Y <= barBox.Y+barBox.H {
					return
				}
				e.startImageDrag(id, curRow.leaf.Owner, curFig, pt)
			case ui.PointerMove:
				if !e.imgDrag.holding || e.imgDrag.id != id {
					return
				}
				changed := e.moveImageDrag(pt)
				if changed {
					e.invalidate()
				} else if e.imgDrag.active {
					surface.Repaint()
				}
			case ui.PointerRelease:
				if !e.imgDrag.holding || e.imgDrag.id != id {
					return
				}
				e.moveImageDrag(pt)
				if e.commitImageDrag() {
					e.sync()
				}
				e.invalidate()
			case ui.PointerCancel:
				if e.imgDrag.holding && e.imgDrag.id == id {
					e.cancelImageDrag()
				}
			}
		})
		picture.Style(style.Focused(style.BorderWidth(2), style.BorderColor(style.Palette.Accent), style.Radius(8)))
		ui.Effect(func() {
			e.mount.revision.Get()
			if e.isImageDragged(id) {
				picture.Style(style.Focused(style.BorderWidth(0)))
			} else {
				picture.Style(style.Focused(style.BorderWidth(2), style.BorderColor(style.Palette.Accent), style.Radius(8)))
			}
		})
		glassContextMenu(picture, c.Theme(), e.page, func(m *PopupMenu) {
			blk := row.leaf.Block
			isRemote := !f.resource.Local && isRemoteHTTPImageURL(src)
			// 1. View & layout.
			GlassMenuItem(m, iconMaximize, i18n.T("放大查看")).OnClick(func() {
				open()
			})
			if f.expandable {
				toggleLabel := i18n.T("展开完整图片")
				if !f.compact {
					toggleLabel = i18n.T("收起图片")
				}
				GlassMenuItem(m, iconFit, toggleLabel).OnClick(func() {
					e.ToggleImageExpand(id)
				})
			}
			if !e.ReadOnly {
				if f.inImageRow && isPictureBlock(blk) {
					rowBlock := e.blockByID(f.rowID)
					hasCustomWidths := rowBlock != nil && len(rowBlock.Widths) > 0
					GlassSubmenuItem(m, iconColumns, i18n.T("排列方式"), func(sub *PopupMenu) {
						GlassMenuItem(sub, iconArrowLeft, i18n.T("向左移动")).Disabled(f.colIndex <= 0).OnClick(func() {
							e.seedImageMotion(nil)
							if e.Engine.MoveColumnInRow(f.rowID, f.colIndex, f.colIndex-1) {
								e.ready = false
								e.sync()
							}
						})
						GlassMenuItem(sub, iconArrowRight, i18n.T("向右移动")).Disabled(f.colIndex >= f.colCount-1).OnClick(func() {
							e.seedImageMotion(nil)
							if e.Engine.MoveColumnInRow(f.rowID, f.colIndex, f.colIndex+1) {
								e.ready = false
								e.sync()
							}
						})
						GlassMenuItem(sub, iconFit, i18n.T("等高对齐")).Disabled(!hasCustomWidths).OnClick(func() {
							e.seedImageMotion(nil)
							e.Engine.SetWidths(f.rowID, nil)
							e.ready = false
							e.sync()
						})
						sub.Separator()
						GlassMenuItem(sub, iconSplit, i18n.T("拆分为独立行")).OnClick(func() {
							e.seedImageMotion(nil)
							if e.Engine.ExtractFromColumns(id, -1) {
								e.ready = false
								e.sync()
							}
						})
						GlassMenuItem(sub, iconSplit, i18n.T("拆分全部图片")).OnClick(func() {
							e.seedImageMotion(nil)
							if e.Engine.SplitColumns(f.rowID) {
								e.ready = false
								e.sync()
							}
						})
					})
				} else {
					GlassSubmenuItem(m, iconAlignCenter, i18n.T("大小与对齐"), func(sub *PopupMenu) {
						GlassChoiceItem(sub, i18n.T("左对齐"), blk.Align == "left").OnClick(func() {
							e.seedImageMotion(nil)
							e.SetBlockAlign(id, "left")
						})
						GlassChoiceItem(sub, i18n.T("居中"), blk.Align == "" || blk.Align == "center").OnClick(func() {
							e.seedImageMotion(nil)
							e.SetBlockAlign(id, "")
						})
						GlassChoiceItem(sub, i18n.T("右对齐"), blk.Align == "right").OnClick(func() {
							e.seedImageMotion(nil)
							e.SetBlockAlign(id, "right")
						})
						sub.Separator()
						colW := max(float32(120), row.rect.W/e.zoomFactor())
						widthChoices := []struct {
							label string
							width float32
						}{
							{"25%", float32(math.Round(float64(colW * 0.25)))},
							{"50%", float32(math.Round(float64(colW * 0.50)))},
							{"75%", float32(math.Round(float64(colW * 0.75)))},
							{i18n.T("适应栏宽"), float32(math.Round(float64(colW)))},
							{i18n.T("原始尺寸"), 0},
						}
						for _, wc := range widthChoices {
							checked := false
							if wc.width == 0 {
								checked = blk.ImageWidth == 0 && blk.ImageHeight == 0
							} else if blk.ImageWidth > 0 && math.Abs(float64(blk.ImageWidth-wc.width)) <= 2 {
								checked = true
							}
							GlassChoiceItem(sub, wc.label, checked).OnClick(func() {
								e.seedImageMotion(nil)
								e.SetImageWidth(id, wc.width)
							})
						}
					})
					if isPictureBlock(blk) {
						topIdx := -1
						for i, b := range e.Doc.Blocks {
							if b.ID == id {
								topIdx = i
								break
							}
						}
						canPair := func(adj *document.Block) bool {
							return isPictureBlock(adj) || (isImageRow(adj) && len(adj.Children) < document.MaxColumns)
						}
						if topIdx > 0 && canPair(e.Doc.Blocks[topIdx-1]) {
							prevID := e.Doc.Blocks[topIdx-1].ID
							GlassMenuItem(m, iconColumns, i18n.T("与上一张并排")).OnClick(func() {
								e.seedImageMotion(nil)
								if e.Engine.PlaceSideBySide(id, prevID, true) {
									e.ready = false
									e.sync()
								}
							})
						}
						if topIdx >= 0 && topIdx+1 < len(e.Doc.Blocks) && canPair(e.Doc.Blocks[topIdx+1]) {
							nextID := e.Doc.Blocks[topIdx+1].ID
							GlassMenuItem(m, iconColumns, i18n.T("与下一张并排")).OnClick(func() {
								e.seedImageMotion(nil)
								if e.Engine.PlaceSideBySide(id, nextID, false) {
									e.ready = false
									e.sync()
								}
							})
						}
					}
				}
			}

			// 2. Copy & export.
			absPath := ""
			if f.resource.Local && o.ResolveImagePath != nil {
				absPath = o.ResolveImagePath(src)
			}
			mdText := imageBlockMarkdown(blk)
			if o.CopyImage != nil || src != "" || absPath != "" || mdText != "" || o.SaveImageAs != nil {
				m.Separator()
				if o.CopyImage != nil {
					GlassMenuItem(m, iconCopy, i18n.T("复制图片")).OnClick(func() {
						o.CopyImage(src)
					})
				}
				if src != "" || absPath != "" || mdText != "" {
					GlassSubmenuItem(m, iconLink, i18n.T("复制更多"), func(sub *PopupMenu) {
						if src != "" {
							GlassMenuItem(sub, iconLink, imageCopyLinkLabel(src)).OnClick(func() {
								c.WriteClipboard(src)
							})
						}
						if absPath != "" {
							GlassMenuItem(sub, iconFolderOpen, i18n.T("复制绝对路径")).OnClick(func() {
								c.WriteClipboard(absPath)
							})
						}
						if mdText != "" {
							GlassMenuItem(sub, iconFileCode, i18n.T("复制 Markdown")).OnClick(func() {
								c.WriteClipboard(mdText)
							})
						}
					})
				}
				if o.SaveImageAs != nil {
					GlassMenuItem(m, iconDownload, i18n.T("另存为…")).OnClick(func() {
						o.SaveImageAs(src)
					})
				}
				if o.CreateCard != nil && src != "" {
					capText := ""
					if blk != nil {
						capText = strings.TrimSpace(blk.Text())
					}
					GlassMenuItem(m, iconLayers, i18n.T("创建知识卡片")).OnClick(func() {
						o.CreateCard(capText, src, id)
					})
				}
			}

			// 3. Edit & replace.
			canCrop := o.CropImage != nil && f.resource.Local && f.resource.Bitmap != nil && len(f.resource.Frames) == 0
			canTransform := o.TransformImage != nil && f.resource.Local && f.resource.Bitmap != nil && len(f.resource.Frames) == 0
			if !e.ReadOnly {
				m.Separator()
				GlassMenuItem(m, iconPencil, i18n.T("编辑图片说明…")).OnClick(func() {
					e.FocusBlock(id)
					e.imageCaptionID, e.ready, e.RequestFocus = id, false, true
				})
				if canCrop {
					GlassMenuItem(m, iconFrame, i18n.T("裁剪图片…")).OnClick(func() {
						e.openCropper(id, src, f.resource.Bitmap)
					})
				}
				if canTransform {
					GlassSubmenuItem(m, iconRotateCw, i18n.T("旋转与翻转"), func(sub *PopupMenu) {
						GlassMenuItem(sub, iconRotateCw, i18n.T("顺时针旋转 90°")).OnClick(func() {
							o.TransformImage(id, -1, src, ImageRotateCW)
						})
						GlassMenuItem(sub, iconRotateCcw, i18n.T("逆时针旋转 90°")).OnClick(func() {
							o.TransformImage(id, -1, src, ImageRotateCCW)
						})
						GlassMenuItem(sub, iconRefreshCW, i18n.T("旋转 180°")).OnClick(func() {
							o.TransformImage(id, -1, src, ImageRotate180)
						})
						sub.Separator()
						GlassMenuItem(sub, iconFlipHorizontal, i18n.T("水平翻转")).OnClick(func() {
							o.TransformImage(id, -1, src, ImageFlipH)
						})
						GlassMenuItem(sub, iconFlipVertical, i18n.T("垂直翻转")).OnClick(func() {
							o.TransformImage(id, -1, src, ImageFlipV)
						})
					})
				}
				if o.ReplaceImage != nil {
					GlassMenuItem(m, iconImage, i18n.T("重新选择图片…")).OnClick(func() {
						o.ReplaceImage(id, src)
					})
				}
			}

			// 4. File & cloud actions.
			canUpload := !e.ReadOnly && o.UploadImageToHost != nil && f.resource.Local && !isAbsoluteImageURL(src)
			canDownload := !e.ReadOnly && o.DownloadImageLocal != nil && isRemote
			hasFileGroup := (f.resource.Local && (o.RevealImage != nil || o.OpenImageExternal != nil || canUpload)) ||
				(isRemote && (o.OpenImageExternal != nil || canDownload))
			if hasFileGroup {
				m.Separator()
				if f.resource.Local {
					if o.RevealImage != nil {
						GlassMenuItem(m, iconExternalLink, i18n.T("在文件夹中显示")).OnClick(func() {
							o.RevealImage(src)
						})
					}
					if o.OpenImageExternal != nil {
						GlassMenuItem(m, iconFolderOpen, i18n.T("用默认应用打开")).OnClick(func() {
							o.OpenImageExternal(src)
						})
					}
					if canUpload {
						GlassMenuItem(m, iconUploadCloud, i18n.T("上传到图床")).OnClick(func() {
							o.UploadImageToHost(id, -1, src)
						})
					}
				} else if isRemote {
					if o.OpenImageExternal != nil {
						GlassMenuItem(m, iconGlobe, i18n.T("在浏览器中打开")).OnClick(func() {
							o.OpenImageExternal(src)
						})
					}
					if canDownload {
						GlassMenuItem(m, iconDownload, i18n.T("下载到本地附件")).OnClick(func() {
							o.DownloadImageLocal(id, -1, src)
						})
					}
				}
			}

			// 5. Delete.
			if !e.ReadOnly {
				m.Separator()
				GlassDangerMenuItem(m, iconTrash, i18n.T("删除")).OnClick(func() {
					e.deleteAtomicBlock(id, true)
					e.Focus()
				})
				if f.resource.Local && o.CanTrashImage != nil && o.TrashImageFile != nil && o.CanTrashImage(src) {
					GlassDangerMenuItem(m, iconTrash, i18n.T("删除并移至废纸篓")).OnClick(func() {
						e.deleteAtomicBlock(id, true)
						o.TrashImageFile(src)
						e.Focus()
					})
				}
			}
		})
		if !e.ReadOnly && !f.inImageRow && isPictureBlock(row.leaf.Block) && r.W >= 180 && r.H >= 72 {
			t := c.Theme()
			pill := ui.Row().Key(key+":align-pill").
				Style(style.Position(style.Absolute), style.Left(r.X+8), style.Top(r.Y+8), style.Height(28), style.Padding(2), style.Gap(2), style.Align(style.Center),
					style.Radius(14), style.Background(e.page.Popover), style.BorderWidth(1), style.BorderColor(e.page.TableLine))
			pillHover := hoverSignal(pill)
			pill.Hidden(func() bool {
				e.mount.revision.Get()
				if e.imgDrag.active {
					return true
				}
				return !pictureHover.Get() && !pillHover.Get() && !picture.Focused() && !e.hovered(r, 0) && !pill.FocusWithin()
			})
			curAlign := row.leaf.Block.Align
			pill.Children(func() {
				for _, opt := range []struct {
					key, val, tip string
					icon          *ui.SVG
				}{
					{"left", "left", i18n.T("左对齐"), iconAlignLeft},
					{"center", "", i18n.T("居中"), iconAlignCenter},
					{"right", "right", i18n.T("右对齐"), iconAlignRight},
				} {
					active := (opt.val == "" && (curAlign == "" || curAlign == "center")) || curAlign == opt.val
					btn := ui.ButtonBase().Key(key+":align:"+opt.key).
						Style(style.Width(24), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
						Label(opt.tip).Tooltip(opt.tip)
					if active {
						btn.Style(style.Background(e.page.Hover))
					}
					btn.Style(style.Hover(style.Background(e.page.Hover)))
					btn.Style(style.FocusVisible(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)))
					ink := e.page.Caption
					if active {
						ink = t.Accent
					}
					btn.Children(func() {
						ui.Icon(opt.icon).Style(style.FontSize(13), style.TextColor(ink))
					})
					val := opt.val
					btn.OnClick(func() {
						e.seedImageMotion(nil)
						e.SetBlockAlign(id, val)
						e.invalidate()
					})
				}
			})
		}
		if r.W >= 100 && r.H >= 56 {
			button := e.imageButton(key+":"+"zoom", i18n.T("放大查看"), ui.Rect{X: r.X + r.W - 82, Y: r.Y + 8, W: 74, H: 28})
			buttonHover := hoverSignal(button)
			button.Style(style.Background(e.page.Popover)).Hidden(func() bool {
				e.mount.revision.Get()
				if e.imgDrag.active {
					return true
				}
				return !pictureHover.Get() && !buttonHover.Get() && !picture.Focused() && !e.hovered(r, 0) && !button.FocusWithin()
			})
			button.OnClick(func() {
				open()
			})
		}
		if f.expandable && r.W >= 100 && r.H >= 72 {
			toggleLabel := i18n.T("展开完整图片")
			if !f.compact {
				toggleLabel = i18n.T("收起图片")
			}
			tw, _ := textlayout.ShapeText(toggleLabel, style.Of(style.Font("system-ui"), style.FontSize(13)), 0).Size()
			bw := min(r.W-16, max(float32(96), tw+28))
			btn := e.imageButton(key+":"+"expand", toggleLabel, ui.Rect{X: r.X + (r.W-bw)/2, Y: r.Y + r.H - 36, W: bw, H: 28})
			btn.Style(style.Background(e.page.Popover.Alpha(0.92))).Hidden(func() bool {
				e.mount.revision.Get()
				return e.imgDrag.active
			})
			btn.OnClick(func() {
				e.ToggleImageExpand(id)
			})
		}
	})
	// Keep the captured resize handles mounted when shaping changes the
	// image rectangle during a drag.
	ui.For(func() []string {
		var ids []string
		for _, row := range rows() {
			if !row.readonly && row.figure.resource.HasVisual() {
				ids = append(ids, row.id)
			}
		}
		return ids
	}, func(id string) string { return id }, func(id string) { e.imageHandles(id, pictureHoverID) })

}

func (e *Editor) imageButton(key, label string, r ui.Rect) ui.Element {
	b := ui.ButtonBase().Key(key).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(14), style.BorderWidth(1), style.BorderColor(e.page.TableLine), style.Cursor(style.CursorPointer)).Style(style.Width(r.W), style.Height(r.H)).
		Label(label)
	b.Style(style.Hover(style.Background(e.page.Hover)))
	b.Style(style.FocusVisible(style.BorderWidth(2), style.BorderColor(style.Palette.Accent)))
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.MinWidth(0), style.MaxLines(1), style.TextColor(style.Palette.Text))
	})
	return b
}

// Explicit typing reveals the editable description; reading and pasting keep
// filenames and alt text out of a successfully loaded picture's layout.
func (e *Editor) editImageCaption() {
	if b := e.Engine.LeafAt(e.Caret).Block; b.Kind == "image" && !isAtomicVisualBlock(b) {
		if e.captionedImages == nil {
			e.captionedImages = map[string]bool{}
		}
		e.captionedImages[b.ID] = true
		if e.imageCaptionID != b.ID {
			e.imageCaptionID, e.ready = b.ID, false
		}
	}
}

func (e *Editor) imagePreview() {
	c := ui.Current()
	v := &e.imageViewer
	if !v.open || !v.hasVisual() {
		*v = imageViewer{}
		return
	}

	w, h := c.Size().Get().Width, c.Size().Get().Height
	w, h = max(200, w-48), max(160, h-48)
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			v.open = false
			e.invalidate()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		updates := ui.NewSignal(uint64(0))
		changed := func() { updates.Set(updates.Peek() + 1) }
		panel.Key("image-preview")
		backdrop.Style(style.Background(e.page.Scrim)).Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0))))
		panel.Style(style.Width(w), style.Height(h)).Style(style.Padding(12)).Style(style.Gap(10)).Style(style.Radius(12)).Style(style.Background(style.Palette.Background)).Label(i18n.T("图片预览")).
			Style(style.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Opacity: true, Pose: true}), style.Enter(style.Opacity(0), style.Scale(0.97))))
		ui.Row().Style(style.Height(32), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(func() string { updates.Get(); return v.name }).Style(style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.FontSize(14), style.FontWeight(600))
			if len(v.gallery) > 1 {
				ui.Button("‹").Label(i18n.T("上一张")).Tooltip(i18n.T("上一张") + " (←)").OnClick(func() {
					e.switchLightboxImage(-1, updates)
				})
				ui.Text(func() string {
					updates.Get()
					if v.pending != nil {
						return fmt.Sprintf("%d / %d…", v.pending.index+1, len(v.gallery))
					}
					return fmt.Sprintf("%d / %d", v.galleryIndex+1, len(v.gallery))
				}).Style(style.FontSize(12))
				ui.Button("›").Label(i18n.T("下一张")).Tooltip(i18n.T("下一张") + " (→)").OnClick(func() {
					e.switchLightboxImage(1, updates)
				})
			}
			ui.Button(func() string {
				updates.Get()
				if v.actual {
					return i18n.T("适应窗口")
				}
				return i18n.T("原始大小")
			}).OnClick(func() {
				defer changed()
				v.actual = !v.actual

				v.scroll = scrollPosition{}
				v.zoom, v.pan = 0, ui.Point{}
			})
			vw, vh := w-24, h-66
			ui.Button("−").Label(i18n.T("缩小图片")).OnClick(func() {
				defer changed()
				v.zoomAt(v.scaleFor(vw, vh)/1.15, vw/2, vh/2, vw, vh)
			})
			ui.Text(func() string { updates.Get(); return fmt.Sprintf("%.0f%%", v.scaleFor(vw, vh)*100) }).Style(style.FontSize(12), style.Width(42))
			ui.Button("+").Label(i18n.T("放大图片")).OnClick(func() {
				defer changed()
				v.zoomAt(v.scaleFor(vw, vh)*1.15, vw/2, vh/2, vw, vh)
			})
			ui.Button(i18n.T("关闭")).Tooltip(i18n.T("关闭 (Esc)")).OnClick(func() {
				open.Set(false)
			})
		})
		e.imageCanvas(w-24, h-66, updates)
	})

}

func (e *Editor) switchLightboxImage(delta int, updates *ui.Signal[uint64]) {
	v := &e.imageViewer
	if len(v.gallery) <= 1 {
		return
	}
	base := v.galleryIndex
	if v.pending != nil {
		base = v.pending.index
	}
	next := (base + delta + len(v.gallery)) % len(v.gallery)
	if next == v.galleryIndex {
		if v.pending != nil {
			v.pending = nil
			if updates != nil {
				updates.Set(updates.Peek() + 1)
			}
		}
		return
	}
	e.loadGalleryImage(galleryRequest{next, delta, updates})
}

// Only the displayed picture owns pixels. Reuse the document's local decoder
// for evicted pictures, keeping the current one visible until it succeeds.
func (e *Editor) loadGalleryImage(req galleryRequest) {
	v := &e.imageViewer
	v.pending = nil
	n := len(v.gallery)
	for ; req.index != v.galleryIndex; req.index = (req.index + req.step + n) % n {
		item := v.gallery[req.index]
		res := e.images[item.src]
		if !res.HasVisual() && item.local && v.lightboxOpts.LoadImage != nil {
			res = v.lightboxOpts.LoadImage(item.src)
			if res.Loading {
				v.pending = &req // InvalidateImage resumes this request.
				if req.updates != nil {
					req.updates.Set(req.updates.Peek() + 1)
				}
				return
			}
		}
		if !res.HasVisual() {
			continue // removed or corrupt file, or a remote no longer cached
		}
		v.galleryIndex = req.index
		v.showImage(item.name, item.src, res)
		v.zoom, v.actual, v.pan = 0, false, ui.Point{}
		v.shownScale, v.shownPan, v.origin = 0, ui.Point{}, ui.Rect{}
		if req.updates != nil {
			req.updates.Set(req.updates.Peek() + 1)
		}
		return
	}
	if req.updates != nil {
		req.updates.Set(req.updates.Peek() + 1)
	}
}

func (v *imageViewer) showImage(name, src string, res ImageResource) {
	bmp := res.Bitmap
	if load := v.lightboxOpts.LoadRawImage; load != nil && res.Local && bmp != nil && len(res.Frames) == 0 {
		bw, bh := bmp.Size()
		if (res.Width > bw || res.Height > bh) && res.Width > 0 && res.Height > 0 {
			if raw := load(src); raw != nil {
				bmp = ui.NewBitmap(raw)
			}
		}
	}
	v.name, v.bitmap, v.bitmapDark = name, bmp, res.BitmapDark
	v.frames, v.delays, v.loopCount = res.Frames, res.Delays, res.LoopCount
	v.width, v.height = res.Width, res.Height
	v.svg, v.svgDark = res.SVGFor(false), res.SVGFor(true)
}

func (e *Editor) openImageLightbox(blockID, name string, res ImageResource, origin ui.Rect, src string, o Options) {
	c := ui.Current()
	var gallery []galleryImageItem
	galleryIdx := 0
	matched := false
	for i := range e.rows {
		r := e.indexedRow(i)
		if r.picture != nil && r.leaf.Block != nil && isPictureBlock(r.leaf.Block) {
			resource := r.picture.resource
			local := resource.Local && !isRemoteHTTPImageURL(r.leaf.Block.URL)
			canLoad := local && o.LoadImage != nil && (resource.Deferred || resource.Loading)
			if !resource.HasVisual() && !canLoad {
				continue
			}
			if blockID != "" && r.leaf.Block.ID == blockID {
				galleryIdx = len(gallery)
				matched = true
			}
			gallery = append(gallery, galleryImageItem{
				name:  r.picture.name,
				src:   r.leaf.Block.URL,
				local: local,
			})
		}
	}
	if !matched {
		for i, item := range gallery {
			if item.src == src && item.name == name {
				galleryIdx = i
				break
			}
		}
	}
	e.imageViewer = imageViewer{
		open:         true,
		origin:       origin,
		openedAt:     c.Now(),
		gallery:      gallery,
		galleryIndex: galleryIdx,
		lightboxOpts: o,
	}
	e.imageViewer.showImage(name, src, res)
}

func imageBlockMarkdown(b *document.Block) string {
	if b == nil {
		return ""
	}
	align := b.Align
	if align == "center" {
		align = ""
	}
	return exportImageMarkdown(b, align)
}

func inlineImageMarkdown(img document.InlineImage, link string) string {
	var body string
	if img.Width > 0 || img.Height > 0 {
		body = formatMarkdownHTMLImgTag(img)
	}
	if body == "" {
		alt := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(img.Alt)
		body = "![" + alt + "](" + formatMarkdownDest(img.URL) + ")"
	}
	if link != "" {
		return "[" + body + "](" + formatMarkdownDest(link) + ")"
	}
	return body
}

func imageCopyLinkLabel(src string) string {
	if isRemoteHTTPImageURL(src) {
		return i18n.T("复制图片链接")
	}
	return i18n.T("复制相对路径")
}

func isAbsoluteImageURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") || path.IsAbs(s) || strings.HasPrefix(s, `\\`) {
		return true
	}
	return len(s) >= 3 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) && s[1] == ':' && (s[2] == '/' || s[2] == '\\')
}
