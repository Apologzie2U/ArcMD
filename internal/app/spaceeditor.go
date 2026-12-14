package app

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The space's theme card floats beside the sidebar while a space is made
// or edited: Arc's theme editor as Cra (MIT) measured it, a 355-wide card
// painted on softly tinted glass, a dotted square pad of 340 with Auto /
// Light / Dark at its top and − / + (one to three colors) at its foot,
// nine preset swatches between paging arrows, a wave for the intensity and
// a dial for the grain. Every change goes into the form's theme at once,
// which the window previews.

const (
	editorCardW = 355
	padSize     = 340
	// padReach is the distance from the pad's center at full saturation.
	padReach = 153
	// knobMain and knobOther are the diameters of the first color's knob
	// and the others'.
	knobMain, knobOther = 44, 27
)

// padDots is the pad's dotted face: an opaque white dot every 4 DIPs,
// drawn at twice the size for sharp dots on a Retina screen and tinted
// with the card's ink when painted.
var padDots = func() *ui.Bitmap {
	const n = padSize * 2
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 8; y < n; y += 8 {
		for x := 8; x < n; x += 8 {
			for _, d := range [4][2]int{{-1, -1}, {0, -1}, {-1, 0}, {0, 0}} {
				i := img.PixOffset(x+d[0], y+d[1])
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
			}
		}
	}
	return ui.NewBitmap(img)
}()

// knobAt is where a key color sits on the pad, from its center.
func knobAt(hex string) (x, y float32) {
	h, s, _ := space.HSB(space.Components(hex))
	a := h * math.Pi / 180
	return float32(math.Cos(a) * s * padReach), float32(math.Sin(a) * s * padReach)
}

// placeKnob puts key color i under the point (from the pad's center); the
// others keep their places round the wheel from it.
func placeKnob(th *space.Theme, i int, x, y float32) {
	th.TimeGradient = false
	angle := math.Atan2(float64(y), float64(x))*180/math.Pi - space.WheelOffset(i)
	sat := min(1, math.Hypot(float64(x), float64(y))/padReach)
	for j := range th.Colors {
		th.Colors[j] = space.WheelColor(angle+space.WheelOffset(j), sat)
	}
}

// addKey adds a color round the wheel from the first, up to three.
func addKey(th *space.Theme) {
	if len(th.Colors) == 0 || len(th.Colors) >= 3 {
		return
	}
	th.TimeGradient = false
	h, s, _ := space.HSB(space.Components(th.Colors[0]))
	th.Colors = append(th.Colors, space.WheelColor(h+space.WheelOffset(len(th.Colors)), s))
}

// knobUnder returns the key color whose knob is under the point, from the
// wheel's center, the ones drawn on top first; -1 for none.
func knobUnder(colors []string, x, y float32) int {
	for i := len(colors) - 1; i >= 0; i-- {
		kx, ky := knobAt(colors[i])
		r := float32(knobOther) / 2
		if i == 0 {
			r = knobMain / 2
		}
		if math.Hypot(float64(x-kx), float64(y-ky)) <= float64(r+2) {
			return i
		}
	}
	return -1
}

// themeCard is the card editing f.theme, beside anchor (the sidebar's
// header). Closing it commits an existing space; a new draft keeps its
// preview until the space is created or canceled.
func (a *App) themeCard(f *spaceForm, anchor ui.Element) {
	c := ui.Current()
	_, ink, _ := spaceEditorSurface(f.theme, false)

	visible := anchor.InView(ui.InViewOptions{Amount: .92})
	ui.Overlay(func() {
		open := ui.NewSignal(false)
		ui.Watch(visible.Get, func(v, _ bool) {
			if v && f.cardOpen {
				open.Set(true)
			}
		})
		place := ui.Placement{Side: ui.SideRight, Align: style.Start, Offset: 16}
		if f.id == "" {
			place.Align = style.Center
			place.Offset = 26
		}
		ui.Watch(open.Get, func(v, was bool) {
			if was && !v && (f.iconsOpen || a.tour.themeHeld) {
				open.Set(true)
				return
			}
			if was && !v {
				f.cardOpen = false
				if f.id != "" {
					a.submitSpace()
				}
			}
			a.modelChanged()
		})
		build := func(card ui.Element) {
			card.Key("theme-card")
			a.observeModel(card)
			card.
				Style(style.Width(editorCardW)).Style(style.Radius(22)).Style(style.Overflow(style.Clip)).Style(style.Padding(9, 0, 14, 0)).Style(style.Gap(14)).Style(style.Align(style.Center)).
				Style(style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: black.Alpha(0.20)})).
				Style(style.Dynamic(func() style.Attr {
					a.watchModel()
					_, _, rimNow := spaceEditorSurface(f.theme, false)
					return style.Of(style.BorderWidth(0.5), style.BorderColor(rimNow))
				})).
				Role(ui.RoleDialog).Label(i18n.T("空间主题"))
			a.tourMark("theme-card", card)
			card.Draw(func(p *ui.Painter, r ui.Rect) {
				fillNow, _, _ := spaceEditorSurface(f.theme, false)
				p.FillGradient(r, fillNow, 22)
			})
			card.Children(func() {
				ui.DynamicOn(func() float32 {
					return min(float32(padSize), max(220, c.Size().Get().Height-140))
				}, func(size float32) { a.themeControls(f, ink, size, editorCardW) })
			})
		}
		if a.tour.themeHeld {
			ui.Show(open, func() { tourThemePreview(anchor, place, build) })
		} else {
			ui.PopoverBase(anchor, open, build, place)
		}
	})
}

// themeControls keeps the phone and desktop on the same color wheel, presets
// and parameters. Its host supplies the available width and pad size.
func (a *App) themeControls(f *spaceForm, ink style.Color, size, width float32) {
	a.colorPad(f, ink, size)
	type swatchesState struct {
		page   int
		colors string
		time   bool
	}
	ui.DynamicOn(func() swatchesState {
		a.watchModel()
		return swatchesState{f.page, strings.Join(f.theme.Colors, ","), f.theme.IsTimeGradient()}
	}, func(swatchesState) { swatches(f, ink, a.cfg.Phone, width) })
	ui.Row().Style(style.Width(width), style.Padding(0, 20, 0, 14), style.Gap(12), style.Align(style.Center)).Children(func() {
		a.waveSlider(&f.theme.Intensity, ink)
		a.grainDial(&f.theme.Noise, ink)
	})
}

// appearanceSwitch is the segmented control of Sun Cycle / Auto / Light / Dark.
func (a *App) appearanceSwitch(f *spaceForm, ink style.Color, now time.Time, phone bool) ui.Element {
	w, h := float32(38), float32(26)
	if phone {
		w, h = 48, 40
	}
	th := &f.theme
	sunSnap := space.SunAt(now)
	sunTip := fmt.Sprintf("%s · %s", i18n.T("随时间流转"), i18n.T(sunSnap.StageName))
	modes := []struct {
		key, value, label, tip string
		icon                   *ui.SVG
		isTime                 bool
	}{
		{"time", space.AppearanceAuto, i18n.T("随时间流转"), sunTip, iconClock, true},
		{"auto", space.AppearanceAuto, i18n.T("跟随系统"), i18n.T("跟随系统"), iconSparkles, false},
		{"light", space.AppearanceLight, i18n.T("浅色"), i18n.T("浅色"), iconSun, false},
		{"dark", space.AppearanceDark, i18n.T("深色"), i18n.T("深色"), iconMoon, false},
	}
	return ui.Row().Key("appearance").Style(style.Padding(3), style.Gap(2), style.Radius(10), style.Background(ink.Alpha(0.08))).
		Role(ui.RoleRadioGroup).Label(i18n.T("外观")).FocusGroup(ui.Horizontal).Children(func() {
		for _, m := range modes {
			var on bool
			if m.isTime {
				on = th.IsTimeGradient()
			} else {
				on = !th.IsTimeGradient() && th.Appearance == m.value
			}
			b := ui.Box().Key("mode-"+m.key).Style(style.Width(w), style.Height(h)).Style(style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
				Focusable().Role(ui.RoleRadio).Label(m.label).Tooltip(m.tip).Checked(on)
			alpha := float32(0.55)
			switch {
			case on:
				b.Style(style.Background(white.Alpha(0.85))).Style(style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: black.Alpha(0.12)}))
				alpha = 1
			default:
				b.Style(style.Hover(style.Background(ink.Alpha(.06)), style.TextColor(ink.Alpha(.85))))
			}
			color := ink.Alpha(alpha)
			if on {
				color = style.RGB(32, 32, 36)
			}
			b.Style(style.TextColor(color))
			b.Children(func() {
				ui.Icon(m.icon).Style(style.FontSize(14))
			})
			b.OnClick(func() {
				a.hapticSelection()
				if m.isTime {
					th.TimeGradient = true
					th.Appearance = space.AppearanceAuto
					if th.Noise == 0 {
						th.Noise = 1
					}
					if th.Intensity < 1 {
						th.Intensity = 1
					}
					f.initialColors = slices.Clone(th.Colors)
					f.initialAppearance = th.Appearance
				} else {
					th.TimeGradient = false
					th.Appearance = m.value
				}
			})
		}
	})
}

// colorPad is the dotted pad with the key colors' knobs, Auto / Light /
// Dark at its top and − / + at its foot. Pressing on it brings the knob
// there, or the first color's when none is there, and the knob follows the
// drag; the arrows turn the hue and the saturation.
func (a *App) colorPad(f *spaceForm, ink style.Color, size float32) {
	th := &f.theme
	half, scale := size/2, size/padSize
	ui.Box().Key("pad").Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true)).Children(func() {
		pad := ui.Box().Key("wheel").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Radius(12)).Style(style.Width(size), style.Height(size)).
			Focusable().Role(ui.RoleSlider).Label(i18n.T("空间颜色")).
			Value(fmt.Sprint(th.Colors)).Tooltip(i18n.T("拖动选择颜色；方向键调整色相与饱和度"))
		pad.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ink.Alpha(0.06), 12)
			bw, bh := padDots.Size()
			p.Clip(r, 12, func() {
				p.ImageRegion(padDots, ui.Rect{W: float32(bw), H: float32(bh)}, r, ui.ImageOptions{Tint: ink.Alpha(0.2)})
			})
		})
		hovered := ui.NewSignal(-1)
		pad.OnPointerMove(func(x, y float32) { hovered.Set(knobUnder(th.Colors, (x-half)/scale, (y-half)/scale)) })
		pad.OnHover(func(in bool) {
			if !in {
				hovered.Set(-1)
			}
		})
		pad.OnPointer(func(ev ui.PointerEvent) {
			x, y := (ev.X-half)/scale, (ev.Y-half)/scale
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				f.knob = max(0, knobUnder(th.Colors, x, y))
				placeKnob(th, f.knob, x, y)
			case ui.PointerMove:
				if f.knob < 0 {
					return
				}
				placeKnob(th, f.knob, x, y)
			case ui.PointerRelease, ui.PointerCancel:
				f.knob = -1
			}
			a.modelChanged()
		})
		pad.Style(style.Cursor(func() style.CursorShape {
			a.watchModel()
			if f.knob >= 0 {
				return style.CursorGrabbing
			}
			if hovered.Get() >= 0 {
				return style.CursorGrab
			}
			return style.CursorPointer
		}))
		turn := func(dh, ds float64) {
			h, s, _ := space.HSB(space.Components(th.Colors[0]))
			s = min(1, max(0, s+ds))
			a := (h + dh) * math.Pi / 180
			placeKnob(th, 0, float32(math.Cos(a)*s*padReach), float32(math.Sin(a)*s*padReach))
		}
		pad.OnShortcut(0, ui.KeyRight, func() { turn(5, 0); a.modelChanged() })
		pad.OnShortcut(0, ui.KeyLeft, func() { turn(-5, 0); a.modelChanged() })
		pad.OnShortcut(0, ui.KeyUp, func() { turn(0, .05); a.modelChanged() })
		pad.OnShortcut(0, ui.KeyDown, func() { turn(0, -.05); a.modelChanged() })

		type wheelFace struct {
			colors     [3]string
			dark, sun  bool
			appearance string
			intensity  float64
		}
		ui.DynamicOn(func() wheelFace {
			a.watchModel()
			w := wheelFace{dark: a.docTheme.Dark, sun: th.IsTimeGradient(), appearance: string(th.Appearance), intensity: float64(th.Intensity)}
			copy(w.colors[:], th.Colors)
			return w
		}, func(wheelFace) {
			preview := lookOf(*th, a.docTheme.Dark)
			if th.IsTimeGradient() {
				now := today()
				snap := space.SunAt(now)
				cardW, cardH := float32(96)*scale, float32(124)*scale
				skyCard := ui.Column().Key("sun-preview").Style(style.Position(style.Absolute), style.Left(half-cardW/2), style.Top(half-cardH/2), style.Radius(16*scale), style.BorderWidth(2), style.BorderColor(white), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: black.Alpha(0.22)}), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.Center), style.Gap(3)).PassThrough(true).
					Style(style.Width(cardW), style.Height(cardH))

				skyCard.Draw(func(p *ui.Painter, r ui.Rect) {
					stops := make([]ui.GradientStop, 4)
					for i, h := range snap.Stops {
						stops[i] = ui.GradientStop{Color: style.Hex(h), At: float32(i) / 3}
					}
					p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: stops}, 16*scale)
				})
				skyInk := style.Hex(space.InkHex(snap.Accent))
				if snap.Dark {
					skyInk = white.Alpha(0.95)
				}
				skyCard.Children(func() {
					ui.Text(i18n.T(snap.StageName)).Style(style.FontSize(12.5), style.FontWeight(650), style.TextColor(skyInk), style.NoWrap(true))
					ui.Text(now.Format("15:04")).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(skyInk.Alpha(0.78)), style.NoWrap(true))
				})
			} else {
				for i, hex := range th.Colors {
					d, ring := float32(knobOther), float32(2.5)
					if i == 0 {
						d, ring = knobMain, 3.5
					}
					k := ui.Box().Key(fmt.Sprintf("knob%d", i)).Style(style.Position(style.Absolute)).PassThrough(true)
					d *= scale
					k.Style(style.Scale(func() float32 { a.watchModel(); return knobScale(f.knob == i, hovered.Get() == i && f.knob < 0) }), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Pose: true}))
					x, y := knobAt(hex)
					fill := style.Hex(hex)
					if i < len(preview.stops) {
						if preview.Solid {
							fill = preview.stops[i].Over(materialGrey(preview.systemDark))
						} else {
							fill = preview.stops[i]
						}
					}
					k.Style(style.Left(half+x*scale-d/2)).Style(style.Top(half+y*scale-d/2)).Style(style.Width(d), style.Height(d)).Style(style.Radius(d/2)).Style(style.Background(fill)).
						Style(style.BorderWidth(ring), style.BorderColor(white)).Style(style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: black.Alpha(0.28)}))
				}
			}

			keySize, modeHalf, offset := float32(26), float32(82), float32(16)
			if a.cfg.Phone {
				keySize, modeHalf, offset = 44, 102, 8
			}
			a.appearanceSwitch(f, ink, today(), a.cfg.Phone).Style(style.Position(style.Absolute), style.Left(half-modeHalf), style.Top(offset))
			ui.Row().Key("keys").Style(style.Position(style.Absolute), style.Left(half-keySize-3), style.Top(size-keySize-offset), style.Gap(6)).Children(func() {
				editorButton("less", iconMinus, i18n.T("减少颜色"), keySize, ink, false, !th.IsTimeGradient() && len(th.Colors) > 1).OnClick(func() {
					th.TimeGradient = false
					th.Colors = th.Colors[:len(th.Colors)-1]
				})
				editorButton("more", iconPlus, i18n.T("增加颜色"), keySize, ink, false, th.IsTimeGradient() || len(th.Colors) < 3).OnClick(func() {
					if th.IsTimeGradient() {
						th.TimeGradient = false
					} else {
						addKey(th)
					}
				})
			})
		})
	})
}

// knobScale grows a knob a little under the pointer and shrinks it while
// it is held, as Arc's.
func knobScale(held, hovered bool) float32 {
	switch {
	case held:
		return 0.92
	case hovered:
		return 1.08
	}
	return 1
}

// editorButton is a glyph in the card's ink: brighter under the pointer,
// on a faint tile when on, faint when it cannot be pressed.
func editorButton(key string, icon *ui.SVG, label string, size float32, ink style.Color, on, enabled bool) ui.Element {
	b := ui.Box().Key(key).Style(style.Width(size), style.Height(size)).Style(style.Radius(size/2), style.Align(style.Center), style.Justify(style.Center)).Role(ui.RoleButton).Label(label).Tooltip(label).
		Disabled(!enabled)
	alpha := float32(0.22)
	if enabled {
		b.Focusable().Style(style.Cursor(style.CursorPointer))
		alpha = 0.7
		if on {
			alpha = 0.9
		}
		b.Style(style.Hover(style.Background(ink.Alpha(.08)), style.TextColor(ink)))
	}
	if on {
		b.Style(style.Background(ink.Alpha(0.12)))
	}
	b.Style(style.TextColor(ink.Alpha(alpha)))
	b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(14))
	})
	return b
}

// swatches is the page of preset colors between its arrows.
func swatches(f *spaceForm, ink style.Color, phone bool, width float32) {
	arrow, diam, gap := float32(24), float32(20), float32(6)
	if phone {
		arrow, gap = 38, 4
		diam = min(26, (width-2*arrow-8*gap-12)/9)
	}
	page := space.PresetPages[f.page]
	ui.Row().Key("swatches").Style(style.Align(style.Center), style.Gap(2)).Children(func() {
		editorButton("prev", iconChevronLeft, i18n.T("上一页预设颜色"), arrow, ink, false, f.page > 0).OnClick(func() {
			f.page--
		})
		ui.Row().Style(style.Gap(gap)).Children(func() {
			for i, colors := range page.Swatches {
				sw := ui.Box().Key(fmt.Sprintf("swatch%d", i)).Style(style.Width(diam), style.Height(diam)).Style(style.Radius(diam/2), style.Cursor(style.CursorPointer)).
					Focusable().Role(ui.RoleButton).Label(fmt.Sprintf(i18n.T("将空间颜色设为 %s %d"), page.Name, i+1))
				to := colors[len(colors)-1]
				sw.Style(ui.GradientFill(ui.LinearGradient{From: style.Hex(colors[0]), To: style.Hex(to), Angle: 135}))
				sw.Style(style.Hover(style.Scale(knobScale(false, true))), style.Pressed(style.Scale(knobScale(true, true))), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond}, Pose: true}))
				if !f.theme.IsTimeGradient() && slices.Equal(colors, f.theme.Colors) {
					sw.Style(style.BorderWidth(2), style.BorderColor(white))
					sw.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1.5, Color: ink.Alpha(0.35)}))
				} else {
					sw.Style(style.BorderWidth(1), style.BorderColor(ink.Alpha(0.12)))
				}
				sw.OnClick(func() {
					f.theme.TimeGradient = false
					f.theme.Colors = slices.Clone(colors)
				})
			}
		})
		editorButton("next", iconChevronRight, i18n.T("下一页预设颜色"), arrow, ink, false, f.page < len(space.PresetPages)-1).OnClick(func() {
			f.page++
		})
	})
}

// waveSlider sets the intensity: a wave over a faint track that grows with
// the value, solid up to the thumb and faint after it.
func (a *App) waveSlider(value *float64, ink style.Color) {
	level := ui.NewSignal(*value)
	ui.Watch(func() float64 { a.watchModel(); return *value }, func(v, _ float64) { level.Set(v) })
	ui.Watch(level.Get, func(v, _ float64) { *value = v; a.modelChanged() })
	s := ui.SliderBase(level, 0, 1).Key("intensity").Style(style.Height(40), style.Grow(1), style.Padding(0, 6, 0, 6)).Label(i18n.T("强度")).FocusRing(false).
		Tooltip(i18n.T("强度"))

	s.Draw(func(p *ui.Painter, r ui.Rect) {
		v := float32(level.Peek())
		focused := s.FocusVisible()
		w, h := r.W, r.H
		x := r.X + 6 + (w-12)*v
		p.Fill(ui.Rect{X: r.X, Y: r.Y + h/2 - 6, W: w, H: 12}, ink.Alpha(0.08), 6)
		amp := 2 + (h/2-9)*v
		var wave ui.Path
		for px := float32(6); px <= w-6; px++ {
			y := r.Y + h/2 - amp*float32(math.Sin(float64((px-6)/(w-12))*math.Pi*12))
			if px == 6 {
				wave.MoveTo(r.X+px, y)
			} else {
				wave.LineTo(r.X+px, y)
			}
		}
		p.StrokePath(&wave, 3, ink.Alpha(0.2))
		p.Clip(ui.Rect{X: r.X, Y: r.Y, W: x - r.X, H: h}, 0, func() { p.StrokePath(&wave, 3, ink.Alpha(0.8)) })
		thumb := ui.Rect{X: x - 6, Y: r.Y + h/2 - 16, W: 12, H: 32}
		p.Fill(thumb, white, 6)
		p.Border(thumb, black.Alpha(0.12), 1, 6)
		if focused {
			p.FocusRing(thumb, 6)
		}
	})
}

// grainDial sets the grain: a disc showing it in a ring of dots lit from
// twelve o'clock round to the knob; dragging round it turns the knob.
func (a *App) grainDial(value *float64, ink style.Color) {
	const (
		n    = 20
		size = 50
		half = size / 2
	)
	d := ui.Box().Key("grain").Style(style.Width(size), style.Height(size)).Style(style.NoShrink(true), style.Cursor(style.CursorPointer)).Focusable().Role(ui.RoleSlider).Label(i18n.T("颗粒")).
		Value(fmt.Sprintf("%.0f%%", *value*100)).Tooltip(i18n.T("颗粒"))
	d.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress && ev.Kind != ui.PointerMove {
			return
		}
		x, y := ev.X, ev.Y
		ang := math.Atan2(float64(y-half), float64(x-half)) + math.Pi/2
		if ang < 0 {
			ang += 2 * math.Pi
		}
		*value = ang / (2 * math.Pi)
		d.Repaint()
		a.modelChanged()
	})
	step := func(delta float64) { *value = min(1, max(0, *value+delta)); d.Repaint(); a.modelChanged() }
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyRight} {
		d.OnShortcut(0, key, func() { step(.05) })
	}
	for _, key := range []ui.Key{ui.KeyDown, ui.KeyLeft} {
		d.OnShortcut(0, key, func() { step(-.05) })
	}
	d.Draw(func(p *ui.Painter, r ui.Rect) {
		v := *value
		focused := d.FocusVisible()
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for i := range n {
			a := float64(i)/n*2*math.Pi - math.Pi/2
			col := ink.Alpha(0.18)
			if float64(i)/n <= v {
				col = ink.Alpha(0.7)
			}
			x, y := cx+23*float32(math.Cos(a)), cy+23*float32(math.Sin(a))
			p.Fill(ui.Rect{X: x - 1.5, Y: y - 1.5, W: 3, H: 3}, col, 1.5)
		}
		disc := ui.Rect{X: cx - 15, Y: cy - 15, W: 30, H: 30}
		p.Fill(disc, white.Alpha(0.85), 15)
		paintGrainTint(p, disc, 15, black.Alpha(float32(0.1+0.5*v)), false)
		p.Border(disc, black.Alpha(0.1), 1, 15)
		k := v*2*math.Pi - math.Pi/2
		var knob ui.Path
		knob.MoveTo(cx+8*float32(math.Cos(k)), cy+8*float32(math.Sin(k)))
		knob.LineTo(cx+13*float32(math.Cos(k)), cy+13*float32(math.Sin(k)))
		p.StrokePath(&knob, 2.5, style.RGB(32, 32, 36))
		if focused {
			p.FocusRing(r, half)
		}
	})
}
