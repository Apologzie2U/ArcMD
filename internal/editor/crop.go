package editor

// Cropping a picture: its context menu opens the picture in a dialog with
// a frame to drag — its corners resize it, its inside moves it — and 裁剪
// hands the frame, in the picture's pixels, to the host, which keeps the
// cut as a new file beside the document and points the picture at it as
// one step of the history. The original file stays.

import (
	"fmt"
	"image"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// imageCropper is the open crop dialog: the picture, and the frame in its
// pixels.
type imageCropper struct {
	open         bool
	id, url      string
	bitmap       *ui.Bitmap
	x0, y0       float32
	x1, y1       float32
	canOverwrite bool
	overwrite    bool
}

// cropMin is the smallest frame, in the picture's pixels.
const cropMin = 8

// openCropper opens the dialog for picture id at url, framing all of it.
func (e *Editor) openCropper(id, url string, b *ui.Bitmap) {
	if e.loadRawImage != nil {
		if res, ok := e.images[url]; ok && res.Local && len(res.Frames) == 0 {
			bw, bh := b.Size()
			if (res.Width > bw || res.Height > bh) && res.Width > 0 && res.Height > 0 {
				if raw := e.loadRawImage(url); raw != nil {
					b = ui.NewBitmap(raw)
				}
			}
		}
	}
	w, h := b.Size()
	canOver := e.canOverwriteImage != nil && e.canOverwriteImage(url)
	e.cropper = imageCropper{
		open:         true,
		id:           id,
		url:          url,
		bitmap:       b,
		x1:           float32(w),
		y1:           float32(h),
		canOverwrite: canOver,
		overwrite:    canOver,
	}
	e.updateAfter(0)
}

// cropRect is the frame as whole pixels.
func (k *imageCropper) cropRect() image.Rectangle {
	return image.Rect(int(k.x0+.5), int(k.y0+.5), int(k.x1+.5), int(k.y1+.5))
}

// move drags the frame by dx, dy pixels, kept on the picture.
func (k *imageCropper) move(dx, dy float32) {
	w, h := k.bitmap.Size()
	dx = max(-k.x0, min(dx, float32(w)-k.x1))
	dy = max(-k.y0, min(dy, float32(h)-k.y1))
	k.x0, k.x1, k.y0, k.y1 = k.x0+dx, k.x1+dx, k.y0+dy, k.y1+dy
}

// resize drags corner (0 top left, 1 top right, 2 bottom right, 3 bottom
// left) by dx, dy pixels, kept on the picture and no smaller than cropMin.
func (k *imageCropper) resize(corner int, dx, dy float32) {
	w, h := k.bitmap.Size()
	if corner == 0 || corner == 3 {
		k.x0 = max(0, min(k.x0+dx, k.x1-cropMin))
	} else {
		k.x1 = min(float32(w), max(k.x1+dx, k.x0+cropMin))
	}
	if corner == 0 || corner == 1 {
		k.y0 = max(0, min(k.y0+dy, k.y1-cropMin))
	} else {
		k.y1 = min(float32(h), max(k.y1+dy, k.y0+cropMin))
	}
}

// cropView is the crop dialog.
func (e *Editor) cropView() {
	c := ui.Current()
	k := &e.cropper
	if !k.open || k.bitmap == nil {
		k.bitmap = nil
		return
	}
	t := c.Theme()

	ww, wh := c.Size().Peek().Width, c.Size().Peek().Height
	iw, ih := k.bitmap.Size()
	// The picture fits the dialog, never enlarged.
	areaW, areaH := min(720, ww-80), min(460, wh-180)
	scale := min(float32(1), areaW/float32(max(1, iw)), areaH/float32(max(1, ih)))
	pw, ph := float32(iw)*scale, float32(ih)*scale
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			k.open = false
			e.invalidate()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		panel.Key("image-crop")
		frame := ui.NewSignal(k.cropRect())
		updateFrame := func() { frame.Set(k.cropRect()) }
		// Dimmed behind, without full-window realtime backdrop blur.
		backdrop.Style(s.Background(e.page.Scrim))
		panel.Style(s.Padding(16)).Style(s.Gap(12)).Style(s.Radius(12)).Style(s.Background(s.Palette.Background)).Label(i18n.T("裁剪图片"))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(i18n.T("裁剪图片")).Style(s.FontSize(15), s.FontWeight(600), s.Grow(1))
			ui.Text(func() string { r := frame.Get(); return fmt.Sprintf("%d × %d", r.Dx(), r.Dy()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		stage := ui.Box().Key("crop-stage").Style(s.Width(pw), s.Height(ph)).Style(s.AlignSelf(s.Center))
		stage.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Image(k.bitmap, r, ui.Contain)
			f := ui.Rect{X: r.X + k.x0*scale, Y: r.Y + k.y0*scale, W: (k.x1 - k.x0) * scale, H: (k.y1 - k.y0) * scale}
			shade := s.RGB(0, 0, 0).Alpha(.5)
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: f.Y - r.Y}, shade, 0)
			p.Fill(ui.Rect{X: r.X, Y: f.Y + f.H, W: r.W, H: r.Y + r.H - f.Y - f.H}, shade, 0)
			p.Fill(ui.Rect{X: r.X, Y: f.Y, W: f.X - r.X, H: f.H}, shade, 0)
			p.Fill(ui.Rect{X: f.X + f.W, Y: f.Y, W: r.X + r.W - f.X - f.W, H: f.H}, shade, 0)
			p.Border(f, cropWhite, 1.5, 0)
			// Thirds, as cameras show them.
			for i := float32(1); i < 3; i++ {
				p.Line(f.X+f.W*i/3, f.Y, f.X+f.W*i/3, f.Y+f.H, 1, cropWhite.Alpha(.4))
				p.Line(f.X, f.Y+f.H*i/3, f.X+f.W, f.Y+f.H*i/3, 1, cropWhite.Alpha(.4))
			}
		})
		ui.Effect(func() { frame.Get(); stage.Repaint() })
		stage.Children(func() {
			inside := ui.Box().Key("crop-move").Style(s.Position(s.Absolute), s.Cursor(s.CursorMove)).Label(i18n.T("移动裁剪框")).Focusable()
			ui.Effect(func() {
				frame.Get()
				inside.Style(s.Left(k.x0*scale), s.Top(k.y0*scale), s.Width((k.x1-k.x0)*scale), s.Height((k.y1-k.y0)*scale))
			})
			dragBy(inside, func(dx, dy float32) { k.move(dx/scale, dy/scale); updateFrame() }, nil)
			inside.OnKey(func(ev ui.KeyEvent) bool {
				step := float32(10)
				switch ev.Key {
				case ui.KeyLeft:
					k.move(-step, 0)
				case ui.KeyRight:
					k.move(step, 0)
				case ui.KeyUp:
					k.move(0, -step)
				case ui.KeyDown:
					k.move(0, step)
				default:
					return false
				}
				updateFrame()
				return true
			})
			for i := range 4 {
				cursor := s.CursorResizeNWSE
				if i == 1 || i == 3 {
					cursor = s.CursorResizeNESW
				}
				h := ui.Box().Key(fmt.Sprintf("crop-corner-%d", i)).Style(s.Position(s.Absolute), s.Radius(3), s.Background(cropWhite), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Cursor(cursor)).Style(s.Width(14), s.Height(14)).
					Label(i18n.T("调整裁剪框"))
				ui.Effect(func() {
					frame.Get()
					x, y := k.x0, k.y0
					if i == 1 || i == 2 {
						x = k.x1
					}
					if i >= 2 {
						y = k.y1
					}
					h.Style(s.Left(x*scale-7), s.Top(y*scale-7))
				})
				dragBy(h, func(dx, dy float32) { k.resize(i, dx/scale, dy/scale); updateFrame() }, nil)
			}
		})
		// The main button in the menus' accent, as the host's dialogs.
		bt := *t
		if acc := e.page.MenuAccent; acc.A != 0 {
			bt.Accent, bt.AccentHover, bt.AccentPressed = acc, acc.Mix(cropWhite, 0.12), acc.Mix(s.RGB(0, 0, 0), 0.15)
		}
		ui.Themed(&bt).Key("crop-buttons").Style(s.Background(s.Transparent)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(i18n.T("重置")).Key("crop-reset").OnClick(func() {
					k.x0, k.y0, k.x1, k.y1 = 0, 0, float32(iw), float32(ih)
					updateFrame()
				})
				if k.canOverwrite {
					overwrite := ui.NewSignal(k.overwrite)
					ui.Watch(overwrite.Get, func(on, _ bool) { k.overwrite = on })
					ui.Checkbox(overwrite, i18n.T("覆盖原图")).Key("crop-overwrite").
						Tooltip(i18n.T("原图将保留在「最近删除」和系统废纸篓中"))
				} else if e.canOverwriteImage != nil {
					ui.Text(i18n.T("多处引用或外部图片，将另存为副本")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				ui.Box().Style(s.Grow(1))
				ui.Button(i18n.T("取消")).Key("crop-cancel").Tooltip(i18n.T("取消 (Esc)")).OnClick(func() {
					open.Set(false)
				})
				whole := func() bool { return frame.Get() == image.Rect(0, 0, iw, ih) }
				ui.PrimaryButton(i18n.T("裁剪")).Key("crop-apply").Disabled(whole).OnClick(func() {
					open.Set(false)
					if e.cropImage != nil {
						e.cropImage(k.id, k.url, k.cropRect(), k.overwrite && k.canOverwrite)
					}
				})
			})
		})
	})

}

var cropWhite = s.RGB(255, 255, 255)

// OpenCropper opens the crop dialog for the picture id, when it is shown
// and still.
func (e *Editor) OpenCropper(id string) bool {
	for _, r := range e.rows {
		if r.picture != nil && r.leaf.Block.ID == id && r.picture.resource.Bitmap != nil && len(r.picture.resource.Frames) == 0 {
			e.openCropper(id, r.leaf.Block.URL, r.picture.resource.Bitmap)
			return true
		}
	}
	return false
}
