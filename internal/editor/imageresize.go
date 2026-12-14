package editor

import (
	"fmt"
	"math"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type imageResize struct {
	id    string
	width float32
}

func (e *Editor) imageHandles(id string, hovered *ui.Signal[string]) {
	current := func() *row {
		e.mount.revision.Get()
		if i, ok := e.rowIDs[id]; ok {
			return e.indexedRow(i)
		}
		return nil
	}
	for _, side := range []int{-1, 1} {
		h := ui.Box().Key(fmt.Sprintf("resize-image:%s:%d", id, side)).
			Style(s.Position(s.Absolute), s.Cursor(s.CursorResizeEW), s.Radius(5), s.Background(e.page.Popover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Width(10), s.Height(36), s.FocusVisible(s.BorderWidth(2))).
			Focusable().Role(ui.RoleSlider).Label(i18n.T("调整图片宽度"))
		handleHover := hoverSignal(h)
		ui.Effect(func() {
			r := current()
			if r == nil || r.picture == nil || r.picture.inImageRow || e.imgDrag.active {
				h.Hidden(true)
				return
			}
			rect := r.picture.bounds
			x := rect.X - 5
			if side > 0 {
				x += rect.W
			}
			h.Style(s.Left(x), s.Top(rect.Y+rect.H/2-18))
			h.Value(fmt.Sprintf("%.0f", rect.W))
			h.Hidden(!handleHover.Get() && !h.Focused() && hovered.Get() != id && e.imageResize.id != id && !e.hovered(rect, 12) && e.LeafAt(e.Caret).Block.ID != id)
		})
		dragBy(h, func(dx, _ float32) {
			r := current()
			if r == nil || r.picture == nil {
				return
			}
			if e.imageResize.id != id {
				e.imageResize = imageResize{id, r.picture.bounds.W}
			}
			mult := float32(2)
			if align := r.leaf.Block.Align; align == "left" || align == "right" {
				mult = 1
			}
			e.imageResize.width = max(48, min(r.rect.W, e.imageResize.width+float32(side)*mult*dx))
			e.ready = false
			e.invalidate()
		}, func(canceled bool) {
			if e.imageResize.id != id {
				return
			}
			if !canceled {
				e.SetImageWidth(id, e.imageResize.width/e.zoomFactor())
			}
			e.imageResize = imageResize{}
			e.ready = false
			e.invalidate()
		})
		h.OnKey(func(ev ui.KeyEvent) bool {
			r := current()
			if r == nil || r.picture == nil {
				return false
			}
			z := e.zoomFactor()
			switch ev.Key {
			case ui.KeyLeft, ui.KeyDown:
				e.SetImageWidth(id, max(48, r.picture.bounds.W-10)/z)
			case ui.KeyRight, ui.KeyUp:
				e.SetImageWidth(id, min(r.rect.W, r.picture.bounds.W+10)/z)
			case ui.KeyHome:
				e.SetImageWidth(id, 0)
			case ui.KeyEscape:
				e.imageResize = imageResize{}
				e.ready = false
			default:
				return false
			}
			e.invalidate()
			return true
		})
	}
}

func (v *imageViewer) scaleFor(w, h float32) float32 {
	if v.zoom > 0 {
		return v.zoom
	}
	if v.actual {
		return 1
	}
	iw, ih := v.intrinsicSize()
	return min(float32(1), w/max(1, iw), h/max(1, ih))
}
func (v *imageViewer) zoomAt(scale, x, y, w, h float32) {
	old := v.scaleFor(w, h)
	next := max(float32(.05), min(8, scale))
	ratio := next / old
	v.pan.X = (v.pan.X-(x-w/2))*ratio + (x - w/2)
	v.pan.Y = (v.pan.Y-(y-h/2))*ratio + (y - h/2)
	v.zoom, v.actual = next, next == 1
	v.clampPan(w, h)
}
func (v *imageViewer) clampPan(w, h float32) {
	iw, ih := v.intrinsicSize()
	scale := v.scaleFor(w, h)
	x, y := max(0, (iw*scale-w)/2), max(0, (ih*scale-h)/2)
	v.pan.X = max(-x, min(x, v.pan.X))
	v.pan.Y = max(-y, min(y, v.pan.Y))
}
func (e *Editor) imageCanvas(w, h float32, updates *ui.Signal[uint64]) {
	c := ui.Current()
	v := &e.imageViewer
	canvas := ui.Box().Key("preview-canvas").Style(s.Width(w), s.Height(h)).Style(s.Overflow(s.Clip), s.Cursor(s.CursorGrab)).Focusable().Role(ui.RoleImage).Label(i18n.T("图片预览画布：滚轮缩放，拖动平移"))
	winActive := c.WindowActive()
	winHidden := c.WindowHidden()
	ui.Effect(func() {
		updates.Get()
		_ = winActive.Get()
		_ = winHidden.Get()
		_ = c.Theme()
		_ = c.Preferences().ReduceMotion
		canvas.Repaint()
	})
	canvas.Style(s.Pressed(s.Cursor(s.CursorGrabbing)))
	dragBy(canvas, func(dx, dy float32) {
		v.pan.X += dx
		v.pan.Y += dy
		v.clampPan(w, h)
		v.shownPan = v.pan
		canvas.Repaint()
	}, nil)

	handleCanvasInput := canvasinput.Handler(func(ev canvasinput.Event) bool {

		defer func() { updates.Set(updates.Peek() + 1) }()
		if ev.Kind == canvasinput.Zoom {
			v.zoomAt(v.scaleFor(w, h)*ev.Scale, ev.X, ev.Y, w, h)
			v.shownScale = v.scaleFor(w, h)
			v.shownPan = v.pan
			return true
		}
		if ev.Kind == canvasinput.Scroll {
			v.zoomAt(v.scaleFor(w, h)*float32(math.Exp(-float64(ev.DY)*.003)), ev.X, ev.Y, w, h)
			return true
		}
		if ev.Kind == canvasinput.KeyDown {
			switch ev.Key {
			case ui.KeyEqual:
				v.zoomAt(v.scaleFor(w, h)*1.15, w/2, h/2, w, h)
			case ui.KeyMinus:
				v.zoomAt(v.scaleFor(w, h)/1.15, w/2, h/2, w, h)
			case ui.KeyLeft:
				if len(v.gallery) > 1 && v.zoom == 0 && !v.actual {
					e.switchLightboxImage(-1, updates)
					return true
				}
				v.pan.X += 32
			case ui.KeyRight:
				if len(v.gallery) > 1 && v.zoom == 0 && !v.actual {
					e.switchLightboxImage(1, updates)
					return true
				}
				v.pan.X -= 32
			case ui.KeyUp:
				v.pan.Y += 32
			case ui.KeyDown:
				v.pan.Y -= 32
			case ui.Key0:
				v.zoom, v.actual, v.pan = 0, false, ui.Point{}
			default:
				return false
			}
			v.clampPan(w, h)
			return true
		}
		return false
	})
	handleCanvasInput.Keys(canvas)
	handleCanvasInput.Gestures(canvas)
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		awake := winActive.Peek() && !winHidden.Peek()
		v.clampPan(w, h)
		targetScale := v.scaleFor(w, h)
		targetPan := v.pan
		now := p.Now()
		reduceMotion := c.Preferences().ReduceMotion
		if v.shownScale <= 0 || reduceMotion {
			v.shownScale, v.shownPan, v.zoomAtTime = targetScale, targetPan, now
		} else {
			dt := now.Sub(v.zoomAtTime).Seconds()
			v.zoomAtTime = now
			if dt > 0 && dt < 0.25 {
				alpha := 1 - float32(math.Exp(-dt/0.036))
				v.shownScale += (targetScale - v.shownScale) * alpha
				v.shownPan.X += (targetPan.X - v.shownPan.X) * alpha
				v.shownPan.Y += (targetPan.Y - v.shownPan.Y) * alpha
			}
			if math.Abs(float64(targetScale-v.shownScale)) < 0.0015 &&
				math.Abs(float64(targetPan.X-v.shownPan.X)) < 0.35 &&
				math.Abs(float64(targetPan.Y-v.shownPan.Y)) < 0.35 {
				v.shownScale, v.shownPan = targetScale, targetPan
			} else if awake {
				p.RepaintNext()
			}
		}
		if awake && !reduceMotion && !v.openedAt.IsZero() && v.origin.W > 0 && v.origin.H > 0 {
			if elapsed := now.Sub(v.openedAt); elapsed >= 0 && elapsed < 180*time.Millisecond {
				p.RepaintNext()
			}
		}

		scale, pan := v.shownScale, v.shownPan
		if scale <= 0 {
			scale = targetScale
		}
		iw, ih := v.intrinsicSize()
		pw, ph := iw*scale, ih*scale
		dst := ui.Rect{X: r.X + (w-pw)/2 + pan.X, Y: r.Y + (h-ph)/2 + pan.Y, W: pw, H: ph}
		if !reduceMotion && !v.openedAt.IsZero() && v.origin.W > 0 && v.origin.H > 0 {
			const heroDur = 180 * time.Millisecond
			if elapsed := p.Now().Sub(v.openedAt); elapsed >= 0 && elapsed < heroDur {
				u := float32(elapsed) / float32(heroDur)
				inv := 1 - u
				k := 1 - inv*inv*inv
				dst = ui.Rect{
					X: v.origin.X + (dst.X-v.origin.X)*k,
					Y: v.origin.Y + (dst.Y-v.origin.Y)*k,
					W: v.origin.W + (dst.W-v.origin.W)*k,
					H: v.origin.H + (dst.H-v.origin.H)*k,
				}
			}
		}
		if bitmap := v.bitmapFor(c.Theme().Dark); bitmap != nil {
			if awake && !reduceMotion {
				res := ImageResource{Bitmap: bitmap, Frames: v.frames, Delays: v.delays, LoopCount: v.loopCount, LoadedAt: v.openedAt}
				bitmap = res.playbackBitmap(p, bitmap)
			}
			p.Image(bitmap, dst, ui.Contain)
		} else if svg := v.svgFor(c.Theme().Dark); svg != nil {
			p.Image(svg, snapSVGRect(dst), ui.Contain)
		}
	})
}
