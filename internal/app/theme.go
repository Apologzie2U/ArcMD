package app

import (
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Design tokens. Colors come from the window's theme and the active
// space's look; nothing else in the package names a color.

var (
	white = style.RGB(255, 255, 255)
	black = style.RGB(0, 0, 0)
)

// The companion keeps its pencil colors on either paper. Only its speech
// bubble and the tint on the fur depend on the reading surface.
var (
	petHeartInk = style.RGB(236, 92, 122)
	petConfetti = [...]style.Color{style.RGB(244, 114, 72), style.RGB(247, 194, 68), style.RGB(84, 168, 245), style.RGB(98, 202, 134)}
)

type petPalette struct{ fur, bubble, text, rim, shadow style.Color }

func petColors(dark bool) petPalette {
	if dark {
		return petPalette{style.RGB(234, 228, 230), style.RGB(54, 56, 63).Alpha(0.96), style.RGB(238, 240, 244), white.Alpha(0.18), black.Alpha(0.30)}
	}
	return petPalette{white, white.Alpha(0.96), style.RGB(38, 36, 40), black.Alpha(0.10), black.Alpha(0.10)}
}

// qaBotInk is bot-avatars' original autoInk for the white ghost material.
func qaBotInk() style.Color { return style.Hex("#1E1A33") }

func splitFocus(t *ui.Theme) style.Color { return t.Accent }
func splitEmpty(t *ui.Theme) style.Color { return glass(t) }
func splitGrip(t *ui.Theme) style.Color  { return t.Text.Alpha(0.45) }
func splitDropColors(t *ui.Theme) (style.Color, style.Color) {
	return t.Accent.Alpha(0.18), t.Accent.Alpha(0.7)
}

// quickModalPalette holds the Lumno / Petrichor QuickAsk floating bar tokens
// (large 26px radius, soft layered elevation, pastel blue active row #E4EDFA,
// quickModalPalette holds the frosted-glass color tokens for the Spotlight /
// QuickAsk-style floating creation bar (translucent frosted glass over
// backdrop blur, luminous rim, soft active pill, inline tags, and <kbd> footer).
type quickModalPalette struct {
	surfaceTop   style.Color
	surfaceBot   style.Color
	sheenTop     style.Color
	sheenBot     style.Color
	rimTop       style.Color
	rimMid       style.Color
	rimBot       style.Color
	outerBorder  style.Color
	shadow       style.Color
	text         style.Color
	muted        style.Color
	subtle       style.Color
	line         style.Color
	rowActive    style.Color
	iconActiveBg style.Color
	accent       style.Color
	chipBg       style.Color
	chipMarkBg   style.Color
	chipMarkInk  style.Color
	tagBg        style.Color
	tagText      style.Color
	tagBlueBg    style.Color
	tagBlueText  style.Color
	tagAmberBg   style.Color
	tagAmberText style.Color
	actionBg     style.Color
	actionText   style.Color
	kbdBg        style.Color
	kbdBorder    style.Color
	kbdShadow    style.Color
}

func quickModalColors(dark bool) quickModalPalette {
	if dark {
		return quickModalPalette{
			surfaceTop:   style.RGBA(34, 36, 42, 0.78),
			surfaceBot:   style.RGBA(24, 26, 31, 0.72),
			sheenTop:     white.Alpha(0.10),
			sheenBot:     white.Alpha(0.02),
			rimTop:       white.Alpha(0.24),
			rimMid:       white.Alpha(0.08),
			rimBot:       white.Alpha(0.14),
			outerBorder:  white.Alpha(0.14),
			shadow:       black.Alpha(0.52),
			text:         style.Hex("#F3F4F6"),
			muted:        style.Hex("#9CA3AF"),
			subtle:       style.Hex("#B4B9C3"),
			line:         white.Alpha(0.10),
			rowActive:    style.RGBA(110, 160, 245, 0.22),
			iconActiveBg: white.Alpha(0.12),
			accent:       style.Hex("#7AA7FF"),
			chipBg:       style.Hex("#7AA7FF").Alpha(0.16),
			chipMarkBg:   style.Hex("#7AA7FF").Alpha(0.22),
			chipMarkInk:  style.Hex("#DBEAFE"),
			tagBg:        white.Alpha(0.08),
			tagText:      style.Hex("#B4B9C3"),
			tagBlueBg:    style.Hex("#7AA7FF").Alpha(0.18),
			tagBlueText:  style.Hex("#93C5FD"),
			tagAmberBg:   style.RGBA(217, 119, 6, 0.20),
			tagAmberText: style.Hex("#FBBF24"),
			actionBg:     style.Hex("#7AA7FF").Alpha(0.22),
			actionText:   style.Hex("#F3F4F6"),
			kbdBg:        white.Alpha(0.09),
			kbdBorder:    white.Alpha(0.14),
			kbdShadow:    black.Alpha(0.32),
		}
	}
	return quickModalPalette{
		surfaceTop:   white.Alpha(0.76),
		surfaceBot:   white.Alpha(0.66),
		sheenTop:     white.Alpha(0.42),
		sheenBot:     white.Alpha(0.12),
		rimTop:       white.Alpha(0.95),
		rimMid:       black.Alpha(0.09),
		rimBot:       white.Alpha(0.72),
		outerBorder:  black.Alpha(0.10),
		shadow:       style.RGBA(15, 23, 42, 0.18),
		text:         style.Hex("#111827"),
		muted:        style.Hex("#6B7280"),
		subtle:       style.Hex("#4B5563"),
		line:         black.Alpha(0.08),
		rowActive:    style.RGBA(37, 99, 235, 0.12),
		iconActiveBg: white.Alpha(0.86),
		accent:       style.Hex("#2563EB"),
		chipBg:       style.Hex("#2563EB").Alpha(0.10),
		chipMarkBg:   style.Hex("#2563EB").Alpha(0.14),
		chipMarkInk:  style.Hex("#1D4ED8"),
		tagBg:        black.Alpha(0.055),
		tagText:      style.Hex("#4B5563"),
		tagBlueBg:    style.RGBA(37, 99, 235, 0.11),
		tagBlueText:  style.Hex("#1D4ED8"),
		tagAmberBg:   style.RGBA(217, 119, 6, 0.13),
		tagAmberText: style.Hex("#B45309"),
		actionBg:     style.Hex("#2563EB").Alpha(0.14),
		actionText:   style.Hex("#111827"),
		kbdBg:        white.Alpha(0.62),
		kbdBorder:    black.Alpha(0.11),
		kbdShadow:    style.RGBA(15, 23, 42, 0.08),
	}
}

func quickModalRimGradient(pal quickModalPalette) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 145,
		Stops: []ui.GradientStop{
			{Color: pal.rimTop, At: 0},
			{Color: pal.rimMid, At: 0.48},
			{Color: pal.rimBot, At: 1},
		},
	}
}

func paintQuickModalGlass(p *ui.Painter, r ui.Rect, radius float32, pal quickModalPalette) {
	// Frosted translucent base over the uiglass.Blur backdrop.
	p.FillGradient(r, ui.LinearGradient{
		Angle: 165,
		Stops: []ui.GradientStop{
			{Color: pal.surfaceTop, At: 0},
			{Color: pal.surfaceBot, At: 1},
		},
	}, radius)
	// Diagonal specular glass sheen.
	p.FillGradient(r, ui.LinearGradient{
		Angle: 135,
		Stops: []ui.GradientStop{
			{Color: pal.sheenTop, At: 0},
			{Color: style.Transparent, At: 0.48},
			{Color: pal.sheenBot, At: 1},
		},
	}, radius)
	// Hairline outer definition stroke so the glass silhouette separates cleanly.
	p.Border(r, pal.outerBorder, 1, radius)
}

// spaceEditorSurface is a softly tinted glass surface. The theme controls
// stay on a light surface even while previewing a dark space; icon pickers
// follow the surrounding chrome's appearance.
func spaceEditorSurface(th space.Theme, dark bool) (ui.LinearGradient, style.Color, style.Color) {
	th.Appearance = space.AppearanceLight
	l := lookOf(th, false)
	base, ink, rim := white, l.text, black.Alpha(0.18)
	amount := float32(0.10)
	if dark {
		base, ink, rim = documentTheme(true).Background, white.Alpha(0.92), white.Alpha(0.20)
		amount = 0.16
	}
	return ui.LinearGradient{Angle: 135, From: base.Mix(l.stops[0].Over(white), amount), To: base.Mix(l.stops[len(l.stops)-1].Over(white), amount/3)}, ink, rim
}

// spaceLook is a space's theme as the window paints it now, as Cra (MIT)
// derives Arc's palette from a space's theme: the gradient's stops, and
// the ink and accent of what is drawn over it.
type spaceLook struct {
	space.Look
	systemDark bool
	// stops are the gradient's colors from top to bottom; a solid theme's
	// are see-through, laid over materialScrim.
	stops []style.Color
	// accent colors icons and what is chosen on the chrome; text and muted
	// color its text.
	accent, text, muted style.Color
	// darkness is 1 for a dark look and 0 for a light one, and between for
	// two looks mixed while paging (mixLooks), so that what differs
	// between light and dark chrome changes gradually, not at once.
	darkness float32
}

// materialGrey is what Arc's solid themes are laid over where the window
// has no vibrancy: its material, grey 66 passing 52% of the desktop, over
// a light desktop, or a darker one while the system is dark.
func materialGrey(systemDark bool) style.Color {
	if systemDark {
		return style.RGB(120, 120, 120)
	}
	return style.RGB(180, 180, 180)
}

// materialScrim darkens the window's own vibrancy material, lighter than
// the desktop it blurs, toward Arc's.
var materialScrim = style.RGB(66, 66, 66).Alpha(0.3)

func lookOf(t space.Theme, systemDark bool) spaceLook {
	return lookOfAt(t, systemDark, today())
}

func lookOfAt(t space.Theme, systemDark bool, at time.Time) spaceLook {
	if t.IsTimeGradient() {
		return sunLookOf(t, systemDark, at)
	}
	l := spaceLook{Look: t.Look(systemDark), systemDark: systemDark}
	// Light opaque gradients: intensity 1 is the colors as they are, lower
	// pulls them toward white. Dark looks already apply intensity in
	// space.Theme.Look so intensity 0 stays neutral charcoal instead of
	// collapsing toward pure black.
	pull := float32(0)
	if !l.Solid && !l.Dark {
		pull = float32(1-l.Intensity) * 0.6
	}
	for _, c := range l.Colors {
		col := style.Hex(c).Mix(white, pull)
		if l.Solid {
			col = col.Alpha(float32(space.SolidAlpha(l.Intensity)))
		}
		l.stops = append(l.stops, col)
	}
	if l.Dark {
		l.darkness = 1
		l.text, l.muted = white.Alpha(0.92), white.Alpha(0.6)
		l.accent = style.Hex(space.MidToneHex(l.Accent))
	} else {
		l.text, l.muted = style.Hex(space.InkHex(l.Accent)), black.Alpha(0.5)
		l.accent = style.Hex(space.ToolbarHex(l.Accent, false))
	}
	return l
}

// sunLookOf builds a 4-stop 180° sky gradient look from the 24-hour Sun Cycle
// at clock time at, preserving the exact sky stops at default intensity.
func sunLookOf(t space.Theme, systemDark bool, at time.Time) spaceLook {
	snap := space.SunAt(at)
	intensity := max(0, min(1, t.Intensity))
	noise := max(0, min(1, t.Noise))
	l := spaceLook{
		Look: space.Look{
			Colors:    snap.Stops[:],
			Accent:    snap.Accent,
			Dark:      snap.Dark,
			Intensity: intensity,
			Noise:     noise,
		},
		systemDark: systemDark,
		stops:      make([]style.Color, 4),
	}
	soften := float32(0)
	if intensity < 0.78 {
		soften = float32((0.78 - intensity) / 0.78 * 0.45)
	}
	neutral := white
	if snap.Dark {
		neutral = style.Hex("#22232A")
	}
	for i, hex := range snap.Stops {
		col := style.Hex(hex)
		if soften > 0 {
			col = col.Mix(neutral, soften)
		}
		l.stops[i] = col
	}
	if snap.Dark {
		l.darkness = 1
		l.text, l.muted = white.Alpha(0.94), white.Alpha(0.64)
		l.accent = style.Hex(space.MidToneHex(snap.Accent)).Mix(white, 0.16)
	} else {
		l.darkness = 0
		l.text = style.Hex(space.InkHex(snap.Accent))
		l.muted = l.text.Alpha(0.64)
		l.accent = style.Hex(space.ToolbarHex(snap.Accent, false))
	}
	return l
}

// opaqueTop is the top of the gradient as it shows over the grey material:
// the face of the floating sidebar.
func (l spaceLook) opaqueTop() style.Color { return l.stops[0].Over(materialGrey(l.systemDark)) }

// paint fills r with the space's gradient and its grain. Over the
// window's vibrancy material the material is first darkened as Arc's.
func (l spaceLook) paint(p *ui.Painter, r ui.Rect, radius float32, vibrant bool) {
	stops := make([]ui.GradientStop, len(l.stops))
	for i, c := range l.stops {
		if l.Solid && !vibrant {
			c = c.Over(materialGrey(l.systemDark))
		}
		stops[i] = ui.GradientStop{Color: c, At: float32(i) / float32(len(l.stops)-1)}
	}
	if l.Solid && vibrant {
		p.Fill(r, materialScrim, radius)
	}
	p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: stops}, radius)
	paintGrain(p, r, radius, l.Noise, l.darkness)
}

// grain is a tile of noise: white pixels of random opacity, tinted dark
// over light themes and light over dark ones, as Arc's grain is
// multiplied over the one and screened over the other.
var grain = func() *ui.Bitmap {
	const n = 128
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < n*n; i++ {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2] = 255, 255, 255
		img.Pix[i*4+3] = uint8(rng.IntN(256))
	}
	return ui.NewBitmap(img)
}()

// paintGrain lays the grain dark over a light look and light over a dark
// one. While paging between them both are laid, the light one shifted by
// half a tile so that their specks do not fall on each other and cancel
// out, each at the square root of its share: the grain's strength, which
// goes as the square of its opacity, stays as it is all the way.
func paintGrain(p *ui.Painter, r ui.Rect, radius float32, amount float64, darkness float32) {
	if amount <= 0 {
		return
	}
	a := float32(amount)
	if darkness < 1 {
		paintGrainTint(p, r, radius, black.Alpha(a*0.09*sqrt32(1-darkness)), false)
	}
	if darkness > 0 {
		paintGrainTint(p, r, radius, white.Alpha(a*0.10*sqrt32(darkness)), true)
	}
}

func sqrt32(v float32) float32 { return float32(math.Sqrt(float64(v))) }

// paintGrainTint tiles the grain over r, one texel to a device pixel,
// shifted by half a tile when shift is set.
func paintGrainTint(p *ui.Painter, r ui.Rect, radius float32, tint style.Color, shift bool) {
	// ImageRegion treats a zero Tint as no filter, drawing the white
	// bitmap at full strength. A fading black tint can round to zero;
	// skip it once invisible instead of flashing the original grain.
	if tint.A == 0 {
		return
	}
	bw, bh := grain.Size()
	scale := max(p.Scale(), 1)
	tw, th := float32(bw)/scale, float32(bh)/scale
	x0, y0 := r.X, r.Y
	if shift {
		x0, y0 = x0-tw/2, y0-th/2
	}
	p.Clip(r, radius, func() {
		for y := y0; y < r.Y+r.H; y += th {
			for x := x0; x < r.X+r.W; x += tw {
				p.ImageRegion(grain, ui.Rect{W: float32(bw), H: float32(bh)}, ui.Rect{X: x, Y: y, W: tw, H: th}, ui.ImageOptions{Tint: tint})
			}
		}
	})
}

// spaceTheme is the window's chrome in the space's look, as Arc paints its
// whole window: light or dark as the look is, whatever the system shows,
// with the look's ink and accent. The document's card uses its own white
// paper theme (documentTheme).
func spaceTheme(base *ui.Theme, l spaceLook) *ui.Theme {
	t := mixThemes(ui.LightTheme(), ui.DarkTheme(), l.darkness)
	t.Dark = l.Dark
	t.Font, t.FontSize, t.Spacing, t.ScrollbarWidth = base.Font, base.FontSize, base.Spacing, base.ScrollbarWidth
	t.Text, t.TextMuted = l.text, l.muted
	acc := accentFill(l)
	t.Accent = acc
	t.AccentHover = acc.Mix(white, 0.12)
	t.AccentPressed = acc.Mix(black, 0.15)
	t.Focus = acc.Alpha(0.55)
	t.Selection = acc.Alpha(0.28)
	t.Radius = 8
	return &t
}

// spaceBarTheme switches the bottom space switcher to dark ink when a dark sky
// gradient brightens toward a warm peach/gold horizon at the bottom edge.
func (a *App) spaceBarTheme(t *ui.Theme) *ui.Theme {
	if a.look.Solid || !t.Dark || len(a.look.stops) < 2 || relLuminance(a.look.stops[len(a.look.stops)-1]) < 0.30 {
		return t
	}
	lt := *ui.LightTheme()
	lt.Dark = false
	lt.Font, lt.FontSize, lt.Spacing, lt.ScrollbarWidth, lt.Radius = t.Font, t.FontSize, t.Spacing, t.ScrollbarWidth, t.Radius
	ink := style.Hex(space.InkHex(a.look.Accent))
	lt.Text = ink
	lt.TextMuted = ink.Alpha(0.64)
	lt.Accent = style.Hex(space.ToolbarHex(a.look.Accent, false))
	return &lt
}

// mixThemes is the theme f of the way from x to y, color by color.
func mixThemes(x, y *ui.Theme, f float32) ui.Theme {
	if f <= 0 {
		return *x
	}
	if f >= 1 {
		return *y
	}
	out := *x
	for _, c := range []struct{ out, x, y *style.Color }{
		{&out.Background, &x.Background, &y.Background}, {&out.Surface, &x.Surface, &y.Surface},
		{&out.SurfaceHover, &x.SurfaceHover, &y.SurfaceHover}, {&out.SurfacePressed, &x.SurfacePressed, &y.SurfacePressed},
		{&out.Border, &x.Border, &y.Border}, {&out.Text, &x.Text, &y.Text}, {&out.TextMuted, &x.TextMuted, &y.TextMuted},
		{&out.Accent, &x.Accent, &y.Accent}, {&out.AccentHover, &x.AccentHover, &y.AccentHover},
		{&out.AccentPressed, &x.AccentPressed, &y.AccentPressed}, {&out.AccentText, &x.AccentText, &y.AccentText},
		{&out.Danger, &x.Danger, &y.Danger}, {&out.Warning, &x.Warning, &y.Warning}, {&out.Success, &x.Success, &y.Success},
		{&out.Selection, &x.Selection, &y.Selection}, {&out.Focus, &x.Focus, &y.Focus},
		{&out.Inverse, &x.Inverse, &y.Inverse}, {&out.InverseText, &x.InverseText, &y.InverseText},
		{&out.Scrollbar, &x.Scrollbar, &y.Scrollbar},
	} {
		*c.out = mixColor(*c.x, *c.y, f)
	}
	return out
}

// darknessOf is how dark a theme is, from its background: 0 for a light
// one, 1 for a dark one, and between while two spaces' looks are mixed.
func darknessOf(t *ui.Theme) float32 {
	b := t.Background
	l := (float32(b.R) + float32(b.G) + float32(b.B)) / (3 * 255)
	return min(max((0.9-l)/0.7, 0), 1)
}

// pick is light on a light theme and dark on a dark one, mixed by how
// dark the theme is, so that chrome mixed between two spaces' looks
// changes gradually.
func pick(t *ui.Theme, light, dark style.Color) style.Color {
	return mixColor(light, dark, darknessOf(t))
}

// glass is the fill of what is chosen on the chrome: the document shown,
// as Arc's current tab (Cra's selectedFill).
func glass(t *ui.Theme) style.Color {
	return pick(t, white.Alpha(0.74), white.Alpha(0.13))
}

// accentFill is the one accent of menus, primary buttons, switches and
// badges: the space's accent, darkened until white text on it reads at
// WCAG's 4.5:1 (the mid-tone accent of a dark look is too light for it),
// so every menu highlight and primary button in a space is one color.
func accentFill(l spaceLook) style.Color {
	c := l.accent
	if c.A == 0 {
		return style.Hex("#3B6EC8")
	}
	c.A = 255
	for i := 0; i < 16 && 1.05/(relLuminance(c)+0.05) < 4.5; i++ {
		c = c.Mix(black, 0.06)
	}
	return c
}

// relLuminance is WCAG's relative luminance of an opaque color, 0 to 1.
func relLuminance(c style.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

// glassHover is the brighter chrome button fill under the pointer.
func glassHover(t *ui.Theme) style.Color {
	return pick(t, white.Alpha(0.90), white.Alpha(0.20))
}

// separator is the hairline between the list's pinned and the rest.
func separator(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.09), white.Alpha(0.12))
}

// hoverFill is the fill of a row under the pointer on the chrome.
func hoverFill(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.045), white.Alpha(0.07))
}

// captionCloseColors returns the hover/pressed fill and glyph ink for a
// client-drawn window close button.
func captionCloseColors(t *ui.Theme, pressed bool) (bg, fg style.Color) {
	if pressed {
		return t.Danger.Alpha(0.82), white
	}
	return t.Danger, white
}

// closedIconAlpha and closedInk dim a pinned document that is closed, as
// Zen dims an unloaded pinned tab, so the open ones stand out beside them.
const closedIconAlpha = 0.5

func closedInk(t *ui.Theme) style.Color { return t.Text.Alpha(0.55) }

// closeMarkInk is the ink of a row's close button: Arc's row glyph tone,
// a touch brighter on dark chrome.
func closeMarkInk(t *ui.Theme) style.Color {
	return pick(t, t.Text.Alpha(0.55), white.Alpha(0.6))
}

// docPalette are the colors of documents' icons (documentmap.go): quiet hues
// spread around the wheel, each dark enough to read on its own tint.
var docPalette = []style.Color{
	style.RGB(0x3B, 0x82, 0xF6), // blue
	style.RGB(0x63, 0x66, 0xF1), // indigo
	style.RGB(0x8B, 0x5C, 0xF6), // violet
	style.RGB(0xD9, 0x46, 0xEF), // fuchsia
	style.RGB(0xEC, 0x48, 0x99), // pink
	style.RGB(0xF4, 0x3F, 0x5E), // rose
	style.RGB(0xEA, 0x58, 0x0C), // orange
	style.RGB(0xCA, 0x8A, 0x04), // amber
	style.RGB(0x65, 0xA3, 0x0D), // lime
	style.RGB(0x16, 0xA3, 0x4A), // green
	style.RGB(0x0D, 0x94, 0x88), // teal
	style.RGB(0x08, 0x91, 0xB2), // cyan
}

// docIconInk is the quiet monochrome tone of file-type icons in the sidebar,
// toolbar, and cards, following the chrome's ink without noisy badge fills.
func docIconInk(t *ui.Theme) style.Color {
	return pick(t, t.Text.Alpha(0.62), white.Alpha(0.68))
}

// previewLook are the colors of the card a folder or a document shows
// under the pointer (preview.go).
type previewLook struct {
	fill, title, muted, row, hairline, outline, rim, shadow style.Color
}

// previewColors are the card's colors in the space's look: the face of the
// floating sidebar, lightened on a light theme and darkened on a dark one,
// with the theme's ink and hairlines, so the card sits in the space as its
// sidebar does.
func previewColors(t *ui.Theme, l spaceLook) previewLook {
	face := l.opaqueTop()
	if t.Dark {
		return previewLook{
			fill: face.Mix(black, 0.25), title: t.Text, muted: t.TextMuted,
			row: white.Alpha(0.08), hairline: white.Alpha(0.1),
			outline: black.Alpha(0.4), rim: white.Alpha(0.12), shadow: black.Alpha(0.35),
		}
	}
	return previewLook{
		fill: face.Mix(white, 0.72), title: t.Text, muted: t.TextMuted,
		row: black.Alpha(0.05), hairline: black.Alpha(0.08),
		outline: black.Alpha(0.12), rim: white.Alpha(0.7), shadow: black.Alpha(0.16),
	}
}

// favoriteFill is the fill of a favorite's tile, as Cra measures Arc's:
// at rest a little darker than the sidebar (lighter in the dark), darker
// still under the pointer, and the open favorite light.
func favoriteFill(t *ui.Theme, open, hovered bool) style.Color {
	switch {
	case open:
		return pick(t, white.Alpha(0.38), white.Alpha(0.13))
	case hovered:
		return pick(t, black.Alpha(0.09), white.Alpha(0.15))
	}
	return pick(t, black.Alpha(0.045), white.Alpha(0.08))
}

// favoriteRim is the 2 DIP rim of the open favorite's tile.
func favoriteRim(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.17), white.Alpha(0.14))
}

// dragCardLook are the colors of a sidebar row lifted on its floating card
// while dragged or settling back into place (treedrag.go).
type dragCardLook struct {
	fill, rim, shadow, badgeFill, badgeText style.Color
}

func dragCardColors(t *ui.Theme, l spaceLook) dragCardLook {
	face := l.opaqueTop()
	if t.Dark {
		return dragCardLook{
			fill:      face.Mix(white, 0.12).Alpha(0.96),
			rim:       white.Alpha(0.16),
			shadow:    black.Alpha(0.42),
			badgeFill: white.Alpha(0.15),
			badgeText: t.Text,
		}
	}
	return dragCardLook{
		fill:      face.Mix(white, 0.34).Alpha(0.97),
		rim:       black.Alpha(0.10),
		shadow:    black.Alpha(0.16),
		badgeFill: black.Alpha(0.08),
		badgeText: t.Text,
	}
}

// dashedSlotColors are the fill and dashed outline of an insertion slot or
// new-document row in the sidebar, scaled by strength in [0, 1].
func dashedSlotColors(t *ui.Theme, strength float32) (fill, border style.Color) {
	s := min(max(strength, 0), 1)
	fill = pick(t, black.Alpha(0.035*s), white.Alpha(0.055*s))
	border = pick(t, black.Alpha(0.14+0.18*s), white.Alpha(0.15+0.20*s))
	return fill, border
}

func scaleAlpha(c style.Color, f float32) style.Color {
	return c.Alpha(float32(c.A) / 255 * min(max(f, 0), 1))
}

// field is the fill of the address field.
func field(t *ui.Theme) style.Color {
	return pick(t, white.Alpha(0.45), white.Alpha(0.08))
}

// librarySearch is the fill of the library's search field: a faint shade
// of the chrome's ink.
func librarySearch(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.05), white.Alpha(0.07))
}

// pluginGlassSheen, pluginCardRimGradient and paintPluginGlassCard paint a
// translucent frosted glass card in the library: an angled white frost sheen
// with fine sandblasted grain and a directional specular rim, letting the
// space's color glow softly through instead of turning opaque white.
func pluginGlassSheen(t *ui.Theme) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 140,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.56), white.Alpha(0.14)), At: 0},
			{Color: pick(t, white.Alpha(0.28), white.Alpha(0.06)), At: 0.52},
			{Color: pick(t, white.Alpha(0.42), white.Alpha(0.10)), At: 1},
		},
	}
}

func pluginCardRimGradient(t *ui.Theme) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 140,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.95), white.Alpha(0.28)), At: 0},
			{Color: pick(t, white.Alpha(0.28), white.Alpha(0.07)), At: 0.5},
			{Color: pick(t, white.Alpha(0.68), white.Alpha(0.18)), At: 1},
		},
	}
}

func paintPluginGlassCard(p *ui.Painter, t *ui.Theme, r ui.Rect, radius float32) {
	p.FillGradient(r, pluginGlassSheen(t), radius)
	paintGrainTint(p, r, radius, pick(t, white.Alpha(0.07), white.Alpha(0.04)), false)
}

// pluginCardShadow is the soft ambient shadow under a glass plugin card.
func pluginCardShadow(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.08), black.Alpha(0.30))
}

// pluginTileSheen and pluginTileRim paint the frosted icon squircle inside
// a glass plugin card.
func pluginTileSheen(t *ui.Theme) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 145,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.66), white.Alpha(0.16)), At: 0},
			{Color: pick(t, white.Alpha(0.36), white.Alpha(0.07)), At: 1},
		},
	}
}

func pluginTileRim(t *ui.Theme) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 145,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.92), white.Alpha(0.26)), At: 0},
			{Color: pick(t, white.Alpha(0.35), white.Alpha(0.08)), At: 1},
		},
	}
}

// pluginButtonSheen and pluginButtonRimGradient paint frosted pill buttons
// inside a glass plugin card.
func pluginButtonSheen(t *ui.Theme, hovered, pressed bool) ui.LinearGradient {
	switch {
	case pressed:
		return ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: pick(t, white.Alpha(0.42), white.Alpha(0.08)), At: 0},
				{Color: pick(t, white.Alpha(0.52), white.Alpha(0.12)), At: 1},
			},
		}
	case hovered:
		return ui.LinearGradient{
			Angle: 155,
			Stops: []ui.GradientStop{
				{Color: pick(t, white.Alpha(0.84), white.Alpha(0.24)), At: 0},
				{Color: pick(t, white.Alpha(0.58), white.Alpha(0.14)), At: 1},
			},
		}
	}
	return ui.LinearGradient{
		Angle: 155,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.68), white.Alpha(0.17)), At: 0},
			{Color: pick(t, white.Alpha(0.42), white.Alpha(0.09)), At: 1},
		},
	}
}

func pluginButtonRimGradient(t *ui.Theme) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 145,
		Stops: []ui.GradientStop{
			{Color: pick(t, white.Alpha(0.95), white.Alpha(0.28)), At: 0},
			{Color: pick(t, white.Alpha(0.38), white.Alpha(0.10)), At: 1},
		},
	}
}

// cardShadow is the shadow under the content card.
func cardShadow(t *ui.Theme) style.Color {
	return pick(t, black.Alpha(0.10), black.Alpha(0.35))
}

// documentTheme is the writing surface: white paper, or, while the system
// appearance is dark, dark paper, as a web page that follows
// prefers-color-scheme does in Arc whatever the space's own look.
func documentTheme(dark bool) *ui.Theme {
	if dark {
		return darkPaperTheme()
	}
	// The paper is a Feishu-style document theme.
	t := *ui.LightTheme()
	t.Font = "system-ui"
	t.Background = style.Hex("#FFFFFF")
	t.Surface = style.Hex("#F5F6F7")
	t.Text = style.Hex("#1F2329")
	t.TextMuted = style.Hex("#646A73")
	t.Border = style.Hex("#DEE0E3")
	t.Accent = style.Hex("#336DF4")
	t.Selection = style.Hex("#1456F02E")
	t.Focus = t.Accent.Alpha(0.55)
	return &t
}

// darkPaperTheme is the paper of Feishu's dark document theme: a near-black
// sheet, softened white text and a lighter blue.
func darkPaperTheme() *ui.Theme {
	t := *ui.DarkTheme()
	t.Font = "system-ui"
	t.Background = style.Hex("#1F2023")
	t.Surface = style.Hex("#2A2B2F")
	t.Text = style.Hex("#E3E4E7")
	t.TextMuted = style.Hex("#A2A5AB")
	t.Border = style.Hex("#393B40")
	t.Accent = style.Hex("#4C88FF")
	t.Selection = style.Hex("#4C88FF4D")
	t.Focus = t.Accent.Alpha(0.55)
	return &t
}

func styleColor(s string) (style.Color, bool) {
	c, ok := prefs.ParseColor(s)
	if !ok {
		return style.Color{}, false
	}

	return style.RGBA(c.R, c.G, c.B, float32(c.A)/255), true
}

func documentThemeWith(dark bool, cfg *prefs.StyleConfig) *ui.Theme {
	t := documentTheme(dark)
	if cfg == nil {
		return t
	}
	pal := cfg.Light
	selAlpha := float32(0.18)
	if dark {
		pal = cfg.Dark
		selAlpha = 0.30
	}
	if col, ok := styleColor(pal.Paper); ok {
		t.Background = col
	}
	if col, ok := styleColor(pal.Text); ok {
		t.Text = col
	}
	if col, ok := styleColor(pal.Muted); ok {
		t.TextMuted = col
	}
	if col, ok := styleColor(pal.Accent); ok {
		t.Accent = col
		t.AccentHover = col.Mix(white, 0.12)
		t.AccentPressed = col.Mix(black, 0.15)
		t.Focus = col.Alpha(0.55)
		t.Selection = col.Alpha(selAlpha)
	}
	if col, ok := styleColor(pal.TableLine); ok {
		t.Border = col
	}
	return t
}

func pageStyleWith(dark bool, cfg *prefs.StyleConfig) editor.Page {
	p := pageStyle(dark)
	if cfg == nil {
		return p
	}
	if cfg.BoldWeight > 0 {
		p.BoldWeight = cfg.BoldWeight
	}
	if cfg.HeadingWeight > 0 {
		p.HeadingWeight = cfg.HeadingWeight
	}
	if cfg.TableAlign != "" {
		p.TableAlign = cfg.TableAlign
	}
	if cfg.TableHeaderAlign != "" {
		p.TableHeaderAlign = cfg.TableHeaderAlign
	}
	if cfg.TableHeaderWeight > 0 {
		p.TableHeaderWeight = cfg.TableHeaderWeight
	}
	pal := cfg.Light
	if dark {
		pal = cfg.Dark
	}
	if col, ok := styleColor(pal.Paper); ok && col.A == 255 {
		p.Popover = col
	}
	if col, ok := styleColor(pal.Muted); ok {
		p.Caption = col
	}
	if col, ok := styleColor(pal.HeadingText); ok {
		p.HeadingText = col
	}
	if col, ok := styleColor(pal.BoldText); ok {
		p.BoldText = col
	}
	if col, ok := styleColor(pal.Accent); ok {
		p.Marker = col
		p.CodeHover = col
		pillAlpha := float32(0.14)
		if dark {
			pillAlpha = 0.20
		}
		p.CodeCard.ActivePillFill = col.Alpha(pillAlpha)
		p.CodeCard.ActivePillInk = col
	}
	if col, ok := styleColor(pal.TableHeader); ok {
		p.TableHeader = col
	}
	if col, ok := styleColor(pal.TableHeaderText); ok {
		p.TableHeaderText = col
	}
	if col, ok := styleColor(pal.TableLine); ok {
		p.TableLine = col
	}
	if col, ok := styleColor(pal.TableStripe); ok {
		p.TableStripe = col
	}
	if col, ok := styleColor(pal.Highlight); ok {
		p.HighlightDefault = col
	}
	for k, v := range pal.Highlights {
		if col, ok := styleColor(v); ok {
			p.Highlights[k] = col
		}
	}
	for k, v := range pal.TextColors {
		if col, ok := styleColor(v); ok {
			p.TextColors[k] = col
		}
	}
	for k, v := range pal.CellFills {
		if col, ok := styleColor(v); ok {
			p.CellFills[k] = col
		}
	}
	codeOverridden := false
	if col, ok := styleColor(pal.CodeFill); ok {
		p.CodeFill = col
		codeOverridden = true
	}
	if col, ok := styleColor(pal.CodeBorder); ok {
		p.CodeBorder = col
		codeOverridden = true
	}
	if col, ok := styleColor(pal.CodeText); ok {
		p.CodeText = col
		codeOverridden = true
	}
	if codeOverridden {
		if dark {
			p.CodeCard.HeaderFill = p.CodeFill.Mix(white, 0.035)
			p.CodeCard.HeaderDivider = p.CodeBorder
			p.CodeCard.BorderHover = p.CodeBorder.Mix(white, 0.18)
			p.CodeCard.HeaderInk = p.CodeText.Alpha(0.84)
			p.CodeCard.HeaderMuted = p.CodeText.Alpha(0.58)
			p.CodeCard.LineNumber = p.CodeText.Alpha(0.38)
			p.CodeCard.DotRest = p.CodeBorder.Mix(white, 0.12)
		} else {
			p.CodeCard.HeaderFill = p.CodeFill.Mix(black, 0.032)
			p.CodeCard.HeaderDivider = p.CodeBorder
			p.CodeCard.BorderHover = p.CodeBorder.Mix(p.CodeText, 0.22)
			p.CodeCard.HeaderInk = p.CodeText.Alpha(0.78)
			p.CodeCard.HeaderMuted = p.CodeText.Alpha(0.55)
			p.CodeCard.LineNumber = p.CodeText.Alpha(0.42)
			p.CodeCard.DotRest = p.CodeBorder.Mix(p.CodeText, 0.14)
		}
	}
	if col, ok := styleColor(pal.InlineCodeFill); ok {
		p.InlineFill = col
	}
	if col, ok := styleColor(pal.InlineCodeText); ok {
		p.InlineText = col
	}
	if col, ok := styleColor(pal.InlineTexFill); ok {
		p.InlineTexFill = col
	}
	if col, ok := styleColor(pal.TexBlockFill); ok {
		p.TexBlockFill = col
	}
	if col, ok := styleColor(pal.QuoteBar); ok {
		p.QuoteBar = col
	}
	return p
}

// pageStyle are the page's colors beyond the theme, from the same Feishu
// document theme: blue list markers, gray code blocks with line numbers,
// and callouts tinted with a matching border. Dark paper has its own.
func pageStyle(dark bool) editor.Page {
	if dark {
		p := darkPageStyle()
		p.ImageShadow = style.Hex("#00000026")
		return p
	}
	return editor.Page{
		ImageShadow: style.Hex("#00000014"),
		MathBorder:  style.Hex("#DEE0E3"),
		MathShadow:  style.Hex("#0000001F"),
		Marker:      style.Hex("#1456F0"),
		Caption:     style.Hex("#646A73"),
		Placeholder: style.Hex("#BBBFC4"),
		TaskBorder:  style.Hex("#00000038"),
		TaskDone:    style.Hex("#646A73B3"),
		QuoteBar:    style.Hex("#BBBFC4"),
		Rule:        style.Hex("#1F232926"),
		CodeFill:    style.Hex("#F8F9FB"),
		CodeBorder:  style.Hex("#E2E5EC"),
		CodeText:    style.Hex("#24292F"),
		CodeHover:   style.Hex("#336DF4"),
		CodeCard: editor.CodeCardStyle{
			Shadow:         style.Hex("#0F172A0D"),
			InnerRim:       style.Hex("#FFFFFFCC"),
			BorderHover:    style.Hex("#C8CFD9"),
			HeaderFill:     style.Hex("#F1F3F7"),
			HeaderDivider:  style.Hex("#E3E6EE"),
			HeaderInk:      style.Hex("#4B5262"),
			HeaderMuted:    style.Hex("#7A8291"),
			PillFill:       style.Hex("#1F232908"),
			PillHover:      style.Hex("#1F232912"),
			ActivePillFill: style.Hex("#336DF41A"),
			ActivePillInk:  style.Hex("#245BDB"),
			BadgeFill:      style.Hex("#1F23290D"),
			CopiedFill:     style.Hex("#16A34A17"),
			CopiedInk:      style.Hex("#15803D"),
			DotRest:        style.Hex("#D2D6DF"),
			DotClose:       style.Hex("#FF5F56"),
			DotMinimize:    style.Hex("#FFBD2E"),
			DotExpand:      style.Hex("#27C93F"),
			DotRim:         style.Hex("#00000014"),
			LineNumber:     style.Hex("#98A0AE"),
			PreviewHover:   style.Hex("#1F232909"),
		},
		InlineFill:  style.Hex("#F2F3F5"),
		InlineText:  style.Hex("#2B2F36"),
		TableLine:   style.Hex("#DEE0E3"),
		TableHeader: style.Hex("#F2F3F5"),
		Hover:       style.Hex("#1F232914"),
		TurnActive:  style.Hex("#E0E9FF"),
		// Table bars and the selected line, from the same theme's tokens.
		BarFill:      style.Hex("#EFF0F1"),
		BarHover:     style.Hex("#DEE0E3"),
		BarSelected:  style.Hex("#C5D3FB"),
		CellSelected: style.Hex("#1456F01A"),
		Danger:       style.Hex("#F54A45"),
		DangerCell:   style.Hex("#FEF0F0"),
		OnMarker:     style.Hex("#FFFFFF"),
		// Cell fills: the theme's block backgrounds, light then medium.
		CellFills: map[string]style.Color{
			"light-gray": style.Hex("#F5F6F7E6"), "light-red": style.Hex("#FEF1F1"), "light-orange": style.Hex("#FFF5EB"),
			"light-yellow": style.Hex("#FEFFF0"), "light-green": style.Hex("#F0FBEF"), "light-blue": style.Hex("#F0F4FF"),
			"light-purple": style.Hex("#F6F1FE"), "medium-gray": style.Hex("#F2F3F5"), "gray": style.Hex("#EFF0F1"),
			"red": style.Hex("#FDE2E2"), "orange": style.Hex("#FEEAD2"), "yellow": style.Hex("#FFFFCC"), "green": style.Hex("#D9F5D6"),
			"blue": style.Hex("#E1EAFF"), "purple": style.Hex("#ECE2FE"),
		},
		FindMatch:   style.Hex("#FFF67ACC"),
		FindCurrent: style.Hex("#FFA53D"),
		Comment: editor.CommentStyle{
			Fill:            style.Hex("#F59E0B").Alpha(0.13),
			Underline:       style.Hex("#D97706").Alpha(0.42),
			ActiveFill:      style.Hex("#F59E0B").Alpha(0.25),
			ActiveUnderline: style.Hex("#D97706").Alpha(0.92),
			OverlapFill:     style.Hex("#F59E0B").Alpha(0.24),
			OverlapActive:   style.Hex("#F59E0B").Alpha(0.36),
			DraftFill:       style.Hex("#F59E0B").Alpha(0.22),
			DraftUnderline:  style.Hex("#D97706").Alpha(0.85),
			ResolvedFill:    style.Hex("#1F2329").Alpha(0.055),
			ResolvedLine:    style.Hex("#1F2329").Alpha(0.18),
			BadgeFill:       style.Hex("#1F2329").Alpha(0.05),
			BadgeHover:      style.Hex("#1F2329").Alpha(0.10),
			BadgeActive:     style.Hex("#F59E0B").Alpha(0.16),
			BadgeInk:        style.Hex("#1F2329").Alpha(0.55),
			BadgeActiveInk:  style.Hex("#B45309"),
		},
		// Text colors and highlights, by document.TextColors and
		// document.TextHighlights name.
		TextColors: map[string]style.Color{
			"gray": style.Hex("#8F959E"), "red": style.Hex("#D83931"), "orange": style.Hex("#DE7802"), "yellow": style.Hex("#DC9B04"),
			"green": style.Hex("#2EA121"), "blue": style.Hex("#245BDB"), "purple": style.Hex("#6425D0"),
		},
		Highlights: map[string]style.Color{
			"light-gray": style.Hex("#F2F3F5"), "light-red": style.Hex("#FBBFBC"), "light-orange": style.Hex("#FED4A4CC"),
			"light-yellow": style.Hex("#FFF67ACC"), "light-green": style.Hex("#B7EDB1CC"), "light-blue": style.Hex("#BACEFDB3"),
			"light-purple": style.Hex("#CDB2FAB3"), "medium-gray": style.Hex("#DEE0E3CC"), "gray": style.Hex("#BBBFC4"),
			"red": style.Hex("#F76964"), "orange": style.Hex("#FFA53D"), "yellow": style.Hex("#FFE928"), "green": style.Hex("#62D256"),
			"blue": style.Hex("#4E83FD8C"), "purple": style.Hex("#935AF68C"),
		},
		Popover: style.Hex("#FFFFFF"),
		// The slash menu tints its rows by block family.
		Tints: map[string]style.Color{
			"blue": style.Hex("#336DF4"), "indigo": style.Hex("#5B65F5"), "green": style.Hex("#35BD4B"),
			"orange": style.Hex("#FF811A"), "teal": style.Hex("#2DBEAB"), "yellow": style.Hex("#FFC60A"), "wathet": style.Hex("#1295CA"),
		},
		Tokens: editor.CodeTokens{
			Comment:   style.Hex("#848D97"),
			Keyword:   style.Hex("#CF222E"),
			String:    style.Hex("#0A6847"),
			Number:    style.Hex("#7C3AED"),
			Type:      style.Hex("#0550AE"),
			Function:  style.Hex("#8250DF"),
			Constant:  style.Hex("#B45309"),
			Decorator: style.Hex("#C026D3"),
			Operator:  style.Hex("#57606A"),
		},
		// Keyed as document.CalloutColors: the GitHub alert tones in
		// Feishu's light callout fills, borders and text colors.
		Callouts: map[string]editor.Callout{
			"":       {Fill: style.Hex("#F0F4FF"), Border: style.Hex("#BACEFD"), Icon: style.Hex("#245BDB")},
			"green":  {Fill: style.Hex("#F0FBEF"), Border: style.Hex("#B7EDB1"), Icon: style.Hex("#2EA121")},
			"purple": {Fill: style.Hex("#F6F1FE"), Border: style.Hex("#CDB2FA"), Icon: style.Hex("#6425D0")},
			"yellow": {Fill: style.Hex("#FFF5EB"), Border: style.Hex("#FED4A4"), Icon: style.Hex("#DE7802")},
			"red":    {Fill: style.Hex("#FEF1F1"), Border: style.Hex("#FBBFBC"), Icon: style.Hex("#D83931")},
		},
		Whiteboard: editor.WhiteboardStyle{
			Canvas:       style.Hex("#FFFFFF"),
			Grid:         style.Hex("#1F232914"),
			IslandFill:   style.Hex("#FFFFFFF2"),
			IslandBorder: style.Hex("#DEE0E3"),
			IslandShadow: style.Hex("#1F23291C"),
			ActiveFill:   style.Hex("#ECEAFF"),
			ActiveInk:    style.Hex("#5B5BD6"),
			Selection:    style.Hex("#5B5BD6"),
			HandleFill:   style.Hex("#FFFFFF"),
			Guide:        style.Hex("#E03131"),
			NoteFill:     style.Hex("#FFF9DB"),
			NoteBorder:   style.Hex("#F08C00"),
			FrameStroke:  style.Hex("#C5C9D0"),
			FrameLabel:   style.Hex("#646A73"),
			Strokes: map[string]style.Color{
				"ink":    style.Hex("#1E1E1E"),
				"gray":   style.Hex("#6B7280"),
				"red":    style.Hex("#E03131"),
				"orange": style.Hex("#F08C00"),
				"green":  style.Hex("#2F9E44"),
				"blue":   style.Hex("#1971C2"),
				"purple": style.Hex("#6741D9"),
			},
			Fills: map[string]style.Color{
				"ink":    style.Hex("#E9ECEF"),
				"gray":   style.Hex("#E5E7EB"),
				"red":    style.Hex("#FFC9C9"),
				"orange": style.Hex("#FFEC99"),
				"green":  style.Hex("#B2F2BB"),
				"blue":   style.Hex("#A5D8FF"),
				"purple": style.Hex("#D0BFFF"),
			},
		},
	}
}

// searchMark marks the query in the command bar's text hits: the find
// box's yellow, and in a dark theme a dimmer one that keeps light text
// readable.
func searchMark(t *ui.Theme) style.Color {
	if t.Dark {
		return t.Warning.Alpha(0.3)
	}
	return pageStyle(false).FindMatch
}

// darkPageStyle is pageStyle for dark paper. Fills are deep tints of the
// light theme's hues and text colors are lifted, so that what a document
// keeps by name (text colors, highlights, cell fills, callout tones) reads
// as the same color on either paper.
func darkPageStyle() editor.Page {
	return editor.Page{
		MathBorder:  style.Hex("#393B40"),
		MathShadow:  style.Hex("#00000059"),
		Marker:      style.Hex("#4C88FF"),
		Caption:     style.Hex("#A2A5AB"),
		Placeholder: style.Hex("#61646B"),
		TaskBorder:  style.Hex("#FFFFFF4D"),
		TaskDone:    style.Hex("#BCC0C7"),
		QuoteBar:    style.Hex("#9A9FA8"),
		Rule:        style.Hex("#FFFFFF26"),
		CodeFill:    style.Hex("#16171B"),
		CodeBorder:  style.Hex("#2C2F37"),
		CodeText:    style.Hex("#E5E7EB"),
		CodeHover:   style.Hex("#5B93FF"),
		CodeCard: editor.CodeCardStyle{
			Shadow:         style.Hex("#00000042"),
			InnerRim:       style.Hex("#FFFFFF10"),
			BorderHover:    style.Hex("#3F4452"),
			HeaderFill:     style.Hex("#1C1E24"),
			HeaderDivider:  style.Hex("#282B34"),
			HeaderInk:      style.Hex("#C9CDD6"),
			HeaderMuted:    style.Hex("#858B98"),
			PillFill:       style.Hex("#FFFFFF0A"),
			PillHover:      style.Hex("#FFFFFF14"),
			ActivePillFill: style.Hex("#4C88FF29"),
			ActivePillInk:  style.Hex("#79ACFF"),
			BadgeFill:      style.Hex("#FFFFFF12"),
			CopiedFill:     style.Hex("#22C55E24"),
			CopiedInk:      style.Hex("#4ADE80"),
			DotRest:        style.Hex("#383C47"),
			DotClose:       style.Hex("#FF5F56"),
			DotMinimize:    style.Hex("#FFBD2E"),
			DotExpand:      style.Hex("#27C93F"),
			DotRim:         style.Hex("#FFFFFF1A"),
			LineNumber:     style.Hex("#585E6D"),
			PreviewHover:   style.Hex("#FFFFFF09"),
		},
		InlineFill:   style.Hex("#303136"),
		InlineText:   style.Hex("#D5D7DB"),
		TableLine:    style.Hex("#393B40"),
		TableHeader:  style.Hex("#28292D"),
		Hover:        style.Hex("#FFFFFF14"),
		TurnActive:   style.Hex("#22355C"),
		BarFill:      style.Hex("#2E3034"),
		BarHover:     style.Hex("#3E4046"),
		BarSelected:  style.Hex("#2E4D8F"),
		CellSelected: style.Hex("#4C88FF2E"),
		Danger:       style.Hex("#F76964"),
		DangerCell:   style.Hex("#4A2627"),
		OnMarker:     style.Hex("#FFFFFF"),
		CellFills: map[string]style.Color{
			"light-gray": style.Hex("#FFFFFF0D"), "light-red": style.Hex("#3B2527"), "light-orange": style.Hex("#3B2D21"),
			"light-yellow": style.Hex("#37341F"), "light-green": style.Hex("#22342A"), "light-blue": style.Hex("#222D44"),
			"light-purple": style.Hex("#2E2640"), "medium-gray": style.Hex("#FFFFFF14"), "gray": style.Hex("#FFFFFF1F"),
			"red": style.Hex("#572B2C"), "orange": style.Hex("#573D22"), "yellow": style.Hex("#545023"), "green": style.Hex("#264D2D"),
			"blue": style.Hex("#253D6B"), "purple": style.Hex("#3D2E63"),
		},
		FindMatch:   style.Hex("#FFE92859"),
		FindCurrent: style.Hex("#C9761E"),
		Comment: editor.CommentStyle{
			Fill:            style.Hex("#FBBF24").Alpha(0.14),
			Underline:       style.Hex("#FBBF24").Alpha(0.45),
			ActiveFill:      style.Hex("#FBBF24").Alpha(0.26),
			ActiveUnderline: style.Hex("#FBBF24").Alpha(0.95),
			OverlapFill:     style.Hex("#FBBF24").Alpha(0.24),
			OverlapActive:   style.Hex("#FBBF24").Alpha(0.38),
			DraftFill:       style.Hex("#FBBF24").Alpha(0.24),
			DraftUnderline:  style.Hex("#FBBF24").Alpha(0.90),
			ResolvedFill:    white.Alpha(0.065),
			ResolvedLine:    white.Alpha(0.20),
			BadgeFill:       white.Alpha(0.08),
			BadgeHover:      white.Alpha(0.14),
			BadgeActive:     style.Hex("#FBBF24").Alpha(0.20),
			BadgeInk:        white.Alpha(0.62),
			BadgeActiveInk:  style.Hex("#FCD34D"),
		},
		TextColors: map[string]style.Color{
			"gray": style.Hex("#8F959E"), "red": style.Hex("#F76964"), "orange": style.Hex("#FF9A2E"), "yellow": style.Hex("#FFC60A"),
			"green": style.Hex("#51C443"), "blue": style.Hex("#5B93FF"), "purple": style.Hex("#A57CF5"),
		},
		Highlights: map[string]style.Color{
			"light-gray": style.Hex("#FFFFFF1A"), "light-red": style.Hex("#F7696440"), "light-orange": style.Hex("#FFA53D40"),
			"light-yellow": style.Hex("#FFE92840"), "light-green": style.Hex("#62D25640"), "light-blue": style.Hex("#4E83FD47"),
			"light-purple": style.Hex("#935AF647"), "medium-gray": style.Hex("#FFFFFF2E"), "gray": style.Hex("#FFFFFF47"),
			"red": style.Hex("#F7696480"), "orange": style.Hex("#FFA53D80"), "yellow": style.Hex("#FFE92873"), "green": style.Hex("#62D25680"),
			"blue": style.Hex("#4E83FD80"), "purple": style.Hex("#935AF680"),
		},
		Popover: style.Hex("#2A2B2F"),
		Tints: map[string]style.Color{
			"blue": style.Hex("#4C88FF"), "indigo": style.Hex("#7880F7"), "green": style.Hex("#45C95A"),
			"orange": style.Hex("#FF9233"), "teal": style.Hex("#35C9B5"), "yellow": style.Hex("#FFC60A"), "wathet": style.Hex("#2AA8DA"),
		},
		Tokens: editor.CodeTokens{
			Comment:   style.Hex("#6E7681"),
			Keyword:   style.Hex("#FF7B72"),
			String:    style.Hex("#7EE787"),
			Number:    style.Hex("#D2A8FF"),
			Type:      style.Hex("#79C0FF"),
			Function:  style.Hex("#C084FC"),
			Constant:  style.Hex("#FFA657"),
			Decorator: style.Hex("#F472B6"),
			Operator:  style.Hex("#9CA3AF"),
		},
		Callouts: map[string]editor.Callout{
			"":       {Fill: style.Hex("#222D44"), Border: style.Hex("#2F4880"), Icon: style.Hex("#5B93FF")},
			"green":  {Fill: style.Hex("#22342A"), Border: style.Hex("#2F5C38"), Icon: style.Hex("#51C443")},
			"purple": {Fill: style.Hex("#2E2640"), Border: style.Hex("#4B3A76"), Icon: style.Hex("#A57CF5")},
			"yellow": {Fill: style.Hex("#3B2D21"), Border: style.Hex("#694824"), Icon: style.Hex("#FF9A2E")},
			"red":    {Fill: style.Hex("#3B2527"), Border: style.Hex("#6B3435"), Icon: style.Hex("#F76964")},
		},
		Whiteboard: editor.WhiteboardStyle{
			Canvas:       style.Hex("#1F2023"),
			Grid:         style.Hex("#FFFFFF14"),
			IslandFill:   style.Hex("#2A2B30F2"),
			IslandBorder: style.Hex("#393B40"),
			IslandShadow: style.Hex("#00000059"),
			ActiveFill:   style.Hex("#373262"),
			ActiveInk:    style.Hex("#A5A1FF"),
			Selection:    style.Hex("#8B85FF"),
			HandleFill:   style.Hex("#1F2023"),
			Guide:        style.Hex("#FF6B6B"),
			NoteFill:     style.Hex("#352B1D"),
			NoteBorder:   style.Hex("#F59F00"),
			FrameStroke:  style.Hex("#50535B"),
			FrameLabel:   style.Hex("#A2A5AB"),
			Strokes: map[string]style.Color{
				"ink":    style.Hex("#E3E4E7"),
				"gray":   style.Hex("#9CA3AF"),
				"red":    style.Hex("#FF8787"),
				"orange": style.Hex("#FFC078"),
				"green":  style.Hex("#69DB7C"),
				"blue":   style.Hex("#74C0FC"),
				"purple": style.Hex("#B197FC"),
			},
			Fills: map[string]style.Color{
				"ink":    style.Hex("#34363C"),
				"gray":   style.Hex("#3F4148"),
				"red":    style.Hex("#592B2B"),
				"orange": style.Hex("#523B1E"),
				"green":  style.Hex("#22462E"),
				"blue":   style.Hex("#213B58"),
				"purple": style.Hex("#3B2D59"),
			},
		},
	}
}

// whiteboardSVGPalette converts editor.WhiteboardStyle tokens into a pure Go SVG palette.
func whiteboardSVGPalette(wb editor.WhiteboardStyle) whiteboard.Palette {
	hex := func(c style.Color) string {
		s := c.SRGB()
		return fmt.Sprintf("#%02X%02X%02X", s.R, s.G, s.B)
	}
	pal := whiteboard.Palette{
		Background: hex(wb.Canvas),
		NoteFill:   hex(wb.NoteFill),
		NoteBorder: hex(wb.NoteBorder),
		FrameLabel: hex(wb.FrameLabel),
		Strokes:    make(map[string]string, len(wb.Strokes)),
		Fills:      make(map[string]string, len(wb.Fills)),
	}
	for k, v := range wb.Strokes {
		pal.Strokes[k] = hex(v)
	}
	for k, v := range wb.Fills {
		pal.Fills[k] = hex(v)
	}
	return pal
}

// bannerLook are the colors of the update banners above the spaces
// (updateview.go), after Cra's BannerPalette.
type bannerLook struct {
	// fill and hover grade from the card's top-left to its bottom-right.
	fill, hover                [2]style.Color
	title, secondary, tertiary style.Color
	accent, icon, hoverIcon    style.Color
	heart, tile                style.Color
}

// bannerColors take the banner's colors from the space, as Cra measures
// Arc's on its purple space: a white card fading toward the bottom right,
// text a dark tint of the space, the heart a paler space color, icons the
// space color. On a pale space those tones would vanish into the white
// card, so their brightness is capped where the icon keeps the purple
// space's contrast on white.
func bannerColors(l spaceLook) bannerLook {
	h, s, v := space.HSB(0.55, 0.45, 0.75) // a purple, for a space without one
	if space.ValidHex(l.Look.Accent) {
		h, s, v = space.HSB(space.Components(l.Look.Accent))
	}
	hsb := func(s, v float64, a float32) style.Color {
		r, g, b := space.FromHSB(h, min(max(s, 0), 1), min(max(v, 0), 1))
		return style.RGBA(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)), a)
	}
	lin := func(x float64) float64 {
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	iconLum := func(v float64) float64 {
		r, g, b := space.FromHSB(h, min(s*0.89, 1), min(v*0.913, 1))
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	}
	dark := l.Dark
	if !dark && iconLum(v) > 0.21 {
		lo, hi := 0.0, v
		for range 20 {
			m := (lo + hi) / 2
			if iconLum(m) > 0.21 {
				hi = m
			} else {
				lo = m
			}
		}
		v = lo
	}
	if dark {
		accent := hsb(s*0.55, 0.95, 1)
		return bannerLook{
			fill:  [2]style.Color{white.Alpha(0.12), white.Alpha(0.07)},
			hover: [2]style.Color{white.Alpha(0.16), white.Alpha(0.11)},
			title: l.text, secondary: l.text.Alpha(0.7), tertiary: l.text.Alpha(0.4),
			accent: accent, icon: accent, hoverIcon: hsb(s*0.4, 1, 1),
			heart: hsb(s*0.5, 0.95, 0.45), tile: white.Alpha(0.03),
		}
	}
	ink := hsb(s*1.2, 0.216, 1)
	return bannerLook{
		fill:  [2]style.Color{white.Alpha(0.94), white.Alpha(0.58)},
		hover: [2]style.Color{white.Alpha(0.96), white.Alpha(0.66)},
		title: ink, secondary: ink.Alpha(0.7), tertiary: ink.Alpha(0.36),
		accent: hsb(s*0.9, min(1, max(v, 0.55)*1.04), 1),
		icon:   hsb(s*0.89, v*0.913, 1), hoverIcon: hsb(s*1.28, v*0.78, 1),
		heart: hsb(s*0.735, v, 0.6), tile: black.Alpha(0.015),
	}
}

// toastLook are the colors of the update toast, as Cra's ShinyToast: a
// fill from the space's colors, top to bottom, with a darker outline.
type toastLook struct{ top, bottom, outline, text style.Color }

func toastColors(l spaceLook) toastLook {
	var r, g, b float64
	n := 0
	for _, c := range l.Look.Colors {
		if space.ValidHex(c) {
			cr, cg, cb := space.Components(c)
			r, g, b, n = r+cr, g+cg, b+cb, n+1
		}
	}
	h, sat := 0.0, 0.0
	if n > 0 {
		h, sat, _ = space.HSB(r/float64(n), g/float64(n), b/float64(n))
	}
	hsb := func(s, v float64) style.Color {
		r, g, b := space.FromHSB(h, s, v)
		return style.RGB(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)))
	}
	if l.Dark {
		s := min(0.76, sat*1.9)
		return toastLook{hsb(s, 0.40), hsb(s, 0.31), hsb(s, 0.24), white}
	}
	s := min(0.19, sat*0.3)
	return toastLook{hsb(s, 0.89), hsb(min(0.25, s*1.3), 0.85), hsb(s, 0.61), black}
}

// updaterButton is the update window's wide button, Arc's
// UpdaterButtonBackgroundColor: white, black in the dark.
func updaterButton(t *ui.Theme) style.Color { return pick(t, white, black) }

// tourLook are the colors of the first-run tour (tour.go): the scrim over
// the window and the ring round what a step points at, and, for the
// pictures on its card, the space's own tint with a small mock of the
// window drawn in its ink and accent. alt and alt2 are the accent's hue
// turned, standing for other spaces' colors.
type tourLook struct {
	scrim      style.Color
	scrimAlpha float32
	ring       style.Color
	// ink draws the mock's bars and glyphs, panel its glass surfaces, and
	// paper and paperInk its sheet of writing.
	ink, panel        style.Color
	paper, paperInk   style.Color
	accent, alt, alt2 style.Color
	shadow            style.Color
}

func tourColors(l spaceLook) tourLook {
	acc := l.accent
	h, s, v := space.HSB(float64(acc.R)/255, float64(acc.G)/255, float64(acc.B)/255)
	// The other spaces' colors keep some color and light of their own
	// where the accent is nearly grey or nearly black.
	turned := func(by float64) style.Color {
		r, g, b := space.FromHSB(h+by, min(max(s, 0.5), 0.75), min(max(v, 0.62), 0.9))
		return style.RGB(uint8(math.Round(r*255)), uint8(math.Round(g*255)), uint8(math.Round(b*255)))
	}
	tl := tourLook{
		scrim: black, scrimAlpha: 0.42, ring: white,
		ink: l.text, panel: white.Alpha(0.78),
		paper: style.Hex("#FFFFFF"), paperInk: style.Hex("#1F2329"),
		accent: acc, alt: turned(140), alt2: turned(-95),
		shadow: black.Alpha(0.16),
	}
	if l.Dark {
		tl.scrimAlpha = 0.56
		tl.panel = white.Alpha(0.13)
		tl.paper, tl.paperInk = style.Hex("#1F2023"), style.Hex("#E3E4E7")
		tl.shadow = black.Alpha(0.4)
	}
	return tl
}

// qaCitationLook holds the color tokens for Q&A inline source chips,
// supporting claim highlights, the gliding preview card and the collapsible
// sources list, ported from Kokonut UI's ai-citations component (MIT).
type qaCitationLook struct {
	chipFill, chipHoverFill, chipActiveFill style.Color
	chipInk, chipActiveInk                  style.Color
	monoFill, monoInk, stackRing            style.Color
	claimFill, claimLine                    style.Color
	cardFill, cardBorder, cardShadow        style.Color
	cardTitle, cardMuted                    style.Color
	toggleInk, toggleHover, chevInk         style.Color
	rowHover, rowTitle, rowMeta             style.Color
	arrowInk, arrowHover                    style.Color
}

func qaCitationColors(t *ui.Theme) qaCitationLook {
	return qaCitationLook{
		chipFill:       pick(t, black.Alpha(0.055), white.Alpha(0.10)),
		chipHoverFill:  pick(t, black.Alpha(0.10), white.Alpha(0.15)),
		chipActiveFill: pick(t, style.Hex("#18181B"), white),
		chipInk:        pick(t, style.Hex("#52525B"), style.Hex("#D4D4D8")),
		chipActiveInk:  pick(t, white, style.Hex("#18181B")),
		monoFill:       pick(t, style.Hex("#E4E4E7"), style.Hex("#3F3F46")),
		monoInk:        pick(t, style.Hex("#52525B"), style.Hex("#E4E4E7")),
		stackRing:      pick(t, white.Alpha(0.92), style.Hex("#393B42")),
		claimFill:      pick(t, style.Hex("#E0F2FE").Alpha(0.85), style.Hex("#38BDF8").Alpha(0.16)),
		claimLine:      pick(t, style.Hex("#38BDF8").Alpha(0.72), style.Hex("#38BDF8").Alpha(0.52)),
		cardFill:       pick(t, white, style.Hex("#18181B")),
		cardBorder:     pick(t, black.Alpha(0.10), white.Alpha(0.10)),
		cardShadow:     pick(t, black.Alpha(0.18), black.Alpha(0.42)),
		cardTitle:      pick(t, style.Hex("#18181B"), style.Hex("#F4F4F5")),
		cardMuted:      pick(t, style.Hex("#71717A"), style.Hex("#A1A1AA")),
		toggleInk:      pick(t, style.Hex("#52525B"), style.Hex("#D4D4D8")),
		toggleHover:    pick(t, black.Alpha(0.055), white.Alpha(0.10)),
		chevInk:        pick(t, style.Hex("#71717A"), style.Hex("#A1A1AA")),
		rowHover:       pick(t, black.Alpha(0.05), white.Alpha(0.06)),
		rowTitle:       pick(t, style.Hex("#27272A"), style.Hex("#E4E4E7")),
		rowMeta:        pick(t, style.Hex("#71717A"), style.Hex("#A1A1AA")),
		arrowInk:       pick(t, style.Hex("#A1A1AA"), style.Hex("#71717A")),
		arrowHover:     pick(t, style.Hex("#52525B"), style.Hex("#E4E4E7")),
	}
}

// qaCodePage returns the ray.so code card and syntax token palette for Space Q&A
// blocks, matching the surrounding panel appearance.
func qaCodePage(t *ui.Theme) editor.Page {
	return pageStyle(t.Dark)
}

// versionDiffHighlight returns the intra-line emphasis background behind
// changed grapheme clusters on green (added) or red (removed) diff rows.
func versionDiffHighlight(dark, added bool) style.Color {
	if dark {
		if added {
			return style.Hex("#4ADE80").Alpha(0.28)
		}
		return style.Hex("#F87171").Alpha(0.28)
	}
	if added {
		return style.Hex("#16A34A").Alpha(0.24)
	}
	return style.Hex("#DC2626").Alpha(0.22)
}

// spaceModalTheme derives a Space-tinted theme for floating dialogs and merge
// workspaces so buttons, segmented controls, popovers, and scrollbars harmonize
// with the active Space's palette instead of rendering pure white or pure black.
func spaceModalTheme(base *ui.Theme, l spaceLook) *ui.Theme {
	cp := *base
	face := l.opaqueTop()
	if cp.Dark {
		cp.Background = face.Over(style.Hex("#26222E")).Mix(style.Hex("#221E29"), 0.32)
		cp.Surface = white.Alpha(0.09)
		cp.SurfaceHover = white.Alpha(0.15)
		cp.SurfacePressed = white.Alpha(0.06)
		cp.Border = white.Alpha(0.13)
	} else {
		cp.Background = face.Mix(white, 0.44)
		cp.Surface = white.Alpha(0.54)
		cp.SurfaceHover = white.Alpha(0.76)
		cp.SurfacePressed = white.Alpha(0.38)
		cp.Border = l.text.Alpha(0.12)
	}
	return &cp
}

// paintSpaceModal paints a translucent Space-themed frosted glass modal shell:
// the Space's own gradient stops gently frosted (never pure white or pure black),
// diagonal specular glass sheen, and Arc's fine grain texture.
func paintSpaceModal(p *ui.Painter, r ui.Rect, radius float32, t *ui.Theme, l spaceLook) {
	n := len(l.stops)
	if n == 0 {
		p.Fill(r, t.Background.Alpha(0.88), radius)
		return
	}
	stops := make([]ui.GradientStop, max(n, 2))
	if n == 1 {
		c := l.stops[0]
		if l.Solid {
			c = c.Over(materialGrey(l.systemDark))
		}
		var topCol, botCol style.Color
		if t.Dark {
			base := c.Over(style.Hex("#272230"))
			topCol = base.Mix(white, 0.05).Alpha(0.88)
			botCol = base.Mix(style.Hex("#1E1A26"), 0.35).Alpha(0.90)
		} else {
			topCol = c.Mix(white, 0.40).Alpha(0.84)
			botCol = c.Mix(white, 0.52).Alpha(0.86)
		}
		stops[0] = ui.GradientStop{Color: topCol, At: 0}
		stops[1] = ui.GradientStop{Color: botCol, At: 1}
	} else {
		for i, c := range l.stops {
			if l.Solid {
				c = c.Over(materialGrey(l.systemDark))
			}
			var col style.Color
			if t.Dark {
				col = c.Over(style.Hex("#272230")).Mix(style.Hex("#201C28"), 0.28).Alpha(0.89)
			} else {
				col = c.Mix(white, 0.42).Alpha(0.85)
			}
			stops[i] = ui.GradientStop{Color: col, At: float32(i) / float32(n-1)}
		}
	}
	p.FillGradient(r, ui.LinearGradient{Angle: 168, Stops: stops}, radius)
	p.FillGradient(r, pluginGlassSheen(t), radius)
	paintGrain(p, r, radius, max(l.Noise, 0.18), l.darkness)
}

// gitDiffLook holds the color tokens for the Git-style collapsible diff cards
// (modeled after fredrikalindh/ui's DiffViewer & CollapsibleCard, tinted to the Space theme).
type gitDiffLook struct {
	cardBg, cardBorder, headerHover style.Color
	skipBg, skipHover, skipText     style.Color
	lineNum, codeText               style.Color
	addBar, addRow, addWord, addInk style.Color
	delBar, delRow, delWord, delInk style.Color
	modBadgeBg, modBadgeInk         style.Color
	conflictBadgeBg, conflictInk    style.Color
}

func gitDiffColors(t *ui.Theme, l spaceLook) gitDiffLook {
	face := l.opaqueTop()
	added := style.Hex("#22C55E")
	removed := style.Hex("#EA580C")
	return gitDiffLook{
		cardBg:          pick(t, face.Mix(white, 0.72).Alpha(0.68), face.Over(style.Hex("#26222E")).Mix(white, 0.04).Alpha(0.66)),
		cardBorder:      pick(t, l.text.Alpha(0.11), white.Alpha(0.12)),
		headerHover:     pick(t, white.Alpha(0.32), white.Alpha(0.06)),
		skipBg:          pick(t, face.Mix(black, 0.03).Alpha(0.32), black.Alpha(0.22)),
		skipHover:       pick(t, face.Mix(black, 0.07).Alpha(0.44), white.Alpha(0.08)),
		skipText:        t.TextMuted,
		lineNum:         t.Text.Alpha(0.45),
		codeText:        t.Text,
		addBar:          added.Alpha(0.75),
		addRow:          pick(t, added.Alpha(0.12), added.Alpha(0.16)),
		addWord:         pick(t, added.Alpha(0.26), added.Alpha(0.34)),
		addInk:          pick(t, style.Hex("#15803D"), style.Hex("#4ADE80")),
		delBar:          removed.Alpha(0.84),
		delRow:          pick(t, removed.Alpha(0.11), removed.Alpha(0.17)),
		delWord:         pick(t, removed.Alpha(0.25), removed.Alpha(0.34)),
		delInk:          pick(t, style.Hex("#C2410C"), style.Hex("#FB923C")),
		modBadgeBg:      pick(t, t.Accent.Alpha(0.14), t.Accent.Alpha(0.22)),
		modBadgeInk:     t.Accent,
		conflictBadgeBg: pick(t, style.Hex("#EF4444").Alpha(0.15), style.Hex("#F87171").Alpha(0.22)),
		conflictInk:     pick(t, style.Hex("#DC2626"), style.Hex("#FCA5A5")),
	}
}

// mergeLook holds the color tokens for the IntelliJ IDEA-style 3-way merge view,
// layered translucently over the active Space's theme.
type mergeLook struct {
	paneBg, centerBg, headerBg, gutterBg, border style.Color
	lineNum, text, muted                         style.Color

	conflictRow, conflictWord, conflictRibbon, conflictStroke, conflictInk style.Color
	modRow, modWord, modRibbon, modStroke                                  style.Color
	insRow, insWord, insRibbon, insStroke, insInk                          style.Color
	delRow, delRibbon, delStroke                                           style.Color
	actionBg, actionHover, actionInk                                       style.Color
}

func ideaMergeColors(t *ui.Theme, l spaceLook) mergeLook {
	face := l.opaqueTop()
	red := style.Hex("#EF4444")
	blue := style.Hex("#3B82F6")
	green := style.Hex("#22C55E")
	slate := style.Hex("#64748B")

	return mergeLook{
		paneBg:   pick(t, face.Mix(white, 0.62).Alpha(0.46), white.Alpha(0.035)),
		centerBg: pick(t, face.Mix(white, 0.80).Alpha(0.64), white.Alpha(0.075)),
		headerBg: pick(t, face.Mix(white, 0.34).Alpha(0.55), white.Alpha(0.06)),
		gutterBg: pick(t, face.Mix(black, 0.04).Alpha(0.34), black.Alpha(0.20)),
		border:   pick(t, l.text.Alpha(0.12), white.Alpha(0.12)),
		lineNum:  t.Text.Alpha(0.42),
		text:     t.Text,
		muted:    t.TextMuted,

		conflictRow:    pick(t, red.Alpha(0.14), red.Alpha(0.22)),
		conflictWord:   pick(t, red.Alpha(0.28), red.Alpha(0.38)),
		conflictRibbon: pick(t, red.Alpha(0.24), red.Alpha(0.30)),
		conflictStroke: pick(t, red.Alpha(0.66), style.Hex("#F87171").Alpha(0.72)),
		conflictInk:    pick(t, style.Hex("#DC2626"), style.Hex("#FCA5A5")),

		modRow:    pick(t, blue.Alpha(0.13), blue.Alpha(0.20)),
		modWord:   pick(t, blue.Alpha(0.26), blue.Alpha(0.36)),
		modRibbon: pick(t, blue.Alpha(0.20), blue.Alpha(0.26)),
		modStroke: pick(t, blue.Alpha(0.56), style.Hex("#60A5FA").Alpha(0.64)),

		insRow:    pick(t, green.Alpha(0.13), green.Alpha(0.19)),
		insWord:   pick(t, green.Alpha(0.26), green.Alpha(0.35)),
		insRibbon: pick(t, green.Alpha(0.21), green.Alpha(0.26)),
		insStroke: pick(t, green.Alpha(0.58), style.Hex("#4ADE80").Alpha(0.64)),
		insInk:    pick(t, style.Hex("#15803D"), style.Hex("#4ADE80")),

		delRow:    pick(t, slate.Alpha(0.13), slate.Alpha(0.22)),
		delRibbon: pick(t, slate.Alpha(0.19), slate.Alpha(0.26)),
		delStroke: pick(t, slate.Alpha(0.48), slate.Alpha(0.56)),

		actionBg:    pick(t, white.Alpha(0.72), white.Alpha(0.14)),
		actionHover: pick(t, white.Alpha(0.92), white.Alpha(0.24)),
		actionInk:   t.Text,
	}
}

// moreMenuLook holds the color tokens for the top-right "More" quick-control
// popover (quick view tiles, inline page width & zoom controls, and compact
// document actions). Its surface, rows and highlight are those of every glass
// menu (editor.GlassMenuLook); the rest colors its inline controls.
type moreMenuLook struct {
	editor.GlassMenuLook
	dark bool

	sectionInk           style.Color
	tileBg, tileHover    style.Color
	tileBorder           style.Color
	tileActiveBg         style.Color
	tileActiveRim        style.Color
	tileActiveInk        style.Color
	tileDot              style.Color
	trackBg, trackBorder style.Color
	segActiveBg          style.Color
	segActiveRim         style.Color
	segActiveInk         style.Color
	segActiveShadow      style.Color
	segHoverBg           style.Color
	stepperBtnHover      style.Color
	badgeBg, badgeInk    style.Color
}

func moreMenuColors(t *ui.Theme, pg editor.Page) moreMenuLook {
	g := editor.GlassMenuLookOf(t, pg)
	accent := g.Accent
	if t.Dark {
		activeInk := accent.Mix(white, 0.40)
		return moreMenuLook{
			GlassMenuLook:   g,
			dark:            true,
			sectionInk:      g.Text.Alpha(0.48),
			tileBg:          white.Alpha(0.065),
			tileHover:       white.Alpha(0.125),
			tileBorder:      white.Alpha(0.085),
			tileActiveBg:    accent.Alpha(0.24),
			tileActiveRim:   accent.Alpha(0.54),
			tileActiveInk:   activeInk,
			tileDot:         activeInk,
			trackBg:         black.Alpha(0.28),
			trackBorder:     white.Alpha(0.07),
			segActiveBg:     white.Alpha(0.17),
			segActiveRim:    white.Alpha(0.18),
			segActiveInk:    white,
			segActiveShadow: black.Alpha(0.30),
			segHoverBg:      white.Alpha(0.08),
			stepperBtnHover: white.Alpha(0.12),
			badgeBg:         accent.Alpha(0.22),
			badgeInk:        activeInk,
		}
	}
	return moreMenuLook{
		GlassMenuLook:   g,
		dark:            false,
		sectionInk:      g.Text.Alpha(0.48),
		tileBg:          black.Alpha(0.038),
		tileHover:       black.Alpha(0.075),
		tileBorder:      black.Alpha(0.065),
		tileActiveBg:    accent.Alpha(0.13),
		tileActiveRim:   accent.Alpha(0.40),
		tileActiveInk:   accent,
		tileDot:         accent,
		trackBg:         black.Alpha(0.052),
		trackBorder:     black.Alpha(0.055),
		segActiveBg:     white.Alpha(0.98),
		segActiveRim:    black.Alpha(0.08),
		segActiveInk:    g.Text,
		segActiveShadow: black.Alpha(0.09),
		segHoverBg:      black.Alpha(0.04),
		stepperBtnHover: black.Alpha(0.07),
		badgeBg:         accent.Alpha(0.12),
		badgeInk:        accent,
	}
}

// settingsLook holds the neutral studio color tokens for the Settings modal,
// modeled after Skylight's inset white sheet inside a soft gray shell and
// Brainwave 2.0's borderless hairline rows and tactile icon-tile sidebar.
type settingsLook struct {
	dark bool

	shellBg     style.Color
	shellBorder style.Color
	shadow      style.Color

	sheetBg     style.Color
	sheetBorder style.Color
	sheetShadow style.Color
	headerLine  style.Color

	navGroupInk     style.Color
	navText         style.Color
	navActiveText   style.Color
	navIcon         style.Color
	navActiveIcon   style.Color
	navHoverBg      style.Color
	navActiveBg     style.Color
	navIconTileBg   style.Color
	navIconTileRim  style.Color
	navIconTileShad style.Color

	text, muted     style.Color
	sectionInk      style.Color
	rowLine         style.Color
	rowHover        style.Color
	wellBg, wellRim style.Color
	switchAccent    style.Color
	switchOffBg     style.Color
	switchOffRim    style.Color
	switchKnobShad  style.Color
	accent, linkInk style.Color
	accentSoftBg    style.Color
	accentSoftRim   style.Color

	primaryTop, primaryBot           style.Color
	primaryHoverTop, primaryHoverBot style.Color
	primaryRim, primaryShadow        style.Color
	primaryText                      style.Color

	btnTop, btnBot            style.Color
	btnHover, btnPressed      style.Color
	btnBorder, btnHoverBorder style.Color
	btnShadow, btnText        style.Color

	dangerBg, dangerHoverBg         style.Color
	dangerBorder, dangerHoverBorder style.Color
	dangerInk                       style.Color

	segTrackBg, segTrackRim style.Color
	segThumbBg, segThumbRim style.Color
	segThumbShadow          style.Color
	segHoverBg              style.Color

	inputBg, inputBorder style.Color
	inputShadow          style.Color

	infoBg, infoRim, infoIcon, infoInk style.Color
	okDot, okBg, okInk                 style.Color
	warnDot, warnBg, warnInk           style.Color
	errDot, errBg, errInk              style.Color

	kbdTop, kbdBot, kbdBorder, kbdShadow, kbdInk style.Color
	searchFocusRim                               style.Color
	closeHoverBg                                 style.Color

	// Editorial About page palette (aligned with ArcMD's official site).
	aboutPaperBg                 style.Color
	aboutAuraRose, aboutAuraBlue style.Color
	aboutAuraWarm                style.Color
	aboutPillBg, aboutPillRim    style.Color
	aboutPillInk, aboutDot       style.Color
	aboutHeading, aboutSubtext   style.Color
	aboutRule, aboutRose         style.Color
	aboutQuote, aboutSign        style.Color
}

// modalScrim dims the window behind every dialog (styleModalBackdrop).
func modalScrim(dark bool) style.Color {
	if dark {
		return black.Alpha(0.56)
	}
	return style.RGBA(20, 19, 17, 0.28)
}

// settingsColors are the settings' colors; their buttons, switches and
// accents are every dialog's (App.button), in the space's accent.
func settingsColors(t *ui.Theme, l spaceLook) settingsLook {
	navInk := l.text
	if navInk.A == 0 {
		navInk = t.Text
	}
	accent := accentFill(l)
	if l.Dark || t.Dark {
		return settingsLook{
			dark:              true,
			shellBg:           style.Hex("#141317"),
			shellBorder:       white.Alpha(0.12),
			shadow:            black.Alpha(0.64),
			sheetBg:           style.Hex("#1C1B20"),
			sheetBorder:       white.Alpha(0.09),
			sheetShadow:       black.Alpha(0.36),
			headerLine:        white.Alpha(0.075),
			navGroupInk:       white.Alpha(0.42),
			navText:           white.Alpha(0.72),
			navActiveText:     white.Alpha(0.95),
			navIcon:           white.Alpha(0.56),
			navActiveIcon:     white.Alpha(0.95),
			navHoverBg:        white.Alpha(0.07),
			navActiveBg:       white.Alpha(0.14),
			navIconTileBg:     white.Alpha(0.12),
			navIconTileRim:    white.Alpha(0.15),
			navIconTileShad:   black.Alpha(0.32),
			text:              style.Hex("#F2F0EB"),
			muted:             style.Hex("#918C85"),
			sectionInk:        style.Hex("#827D76"),
			rowLine:           white.Alpha(0.065),
			rowHover:          white.Alpha(0.025),
			wellBg:            style.Hex("#151419"),
			wellRim:           white.Alpha(0.08),
			switchAccent:      accent,
			switchOffBg:       style.Hex("#34333C"),
			switchOffRim:      white.Alpha(0.09),
			switchKnobShad:    black.Alpha(0.42),
			accent:            accent,
			linkInk:           style.Hex("#7CA8FA"),
			accentSoftBg:      accent.Alpha(0.16),
			accentSoftRim:     accent.Alpha(0.44),
			primaryTop:        accent.Mix(white, 0.10),
			primaryBot:        accent,
			primaryHoverTop:   accent.Mix(white, 0.18),
			primaryHoverBot:   accent.Mix(white, 0.07),
			primaryRim:        white.Alpha(0.20),
			primaryShadow:     accent.Mix(black, 0.30).Alpha(0.42),
			primaryText:       white,
			btnTop:            style.Hex("#2B2A32"),
			btnBot:            style.Hex("#24232A"),
			btnHover:          style.Hex("#32313B"),
			btnPressed:        style.Hex("#1F1E24"),
			btnBorder:         white.Alpha(0.12),
			btnHoverBorder:    white.Alpha(0.18),
			btnShadow:         black.Alpha(0.34),
			btnText:           style.Hex("#EFECE6"),
			dangerBg:          style.Hex("#EF4444").Alpha(0.10),
			dangerHoverBg:     style.Hex("#EF4444").Alpha(0.18),
			dangerBorder:      style.Hex("#F87171").Alpha(0.26),
			dangerHoverBorder: style.Hex("#F87171").Alpha(0.42),
			dangerInk:         style.Hex("#FCA5A5"),
			segTrackBg:        style.Hex("#141318"),
			segTrackRim:       white.Alpha(0.075),
			segThumbBg:        style.Hex("#31303A"),
			segThumbRim:       white.Alpha(0.13),
			segThumbShadow:    black.Alpha(0.40),
			segHoverBg:        white.Alpha(0.055),
			inputBg:           style.Hex("#141318"),
			inputBorder:       white.Alpha(0.13),
			inputShadow:       black.Alpha(0.24),
			infoBg:            white.Alpha(0.04),
			infoRim:           white.Alpha(0.07),
			infoIcon:          style.Hex("#918C85"),
			infoInk:           style.Hex("#ABA69F"),
			okDot:             style.Hex("#34D399"),
			okBg:              style.Hex("#10B981").Alpha(0.15),
			okInk:             style.Hex("#6EE7B7"),
			warnDot:           style.Hex("#FBBF24"),
			warnBg:            style.Hex("#F59E0B").Alpha(0.15),
			warnInk:           style.Hex("#FDE68A"),
			errDot:            style.Hex("#F87171"),
			errBg:             style.Hex("#EF4444").Alpha(0.15),
			errInk:            style.Hex("#FCA5A5"),
			kbdTop:            style.Hex("#2D2C34"),
			kbdBot:            style.Hex("#232229"),
			kbdBorder:         white.Alpha(0.13),
			kbdShadow:         black.Alpha(0.54),
			kbdInk:            style.Hex("#E8E5DE"),
			searchFocusRim:    accent.Alpha(0.75),
			closeHoverBg:      white.Alpha(0.08),
			aboutPaperBg:      style.Hex("#1A191D"),
			aboutAuraRose:     style.RGBA(232, 146, 138, 0.095),
			aboutAuraBlue:     style.RGBA(218, 168, 114, 0.06),
			aboutAuraWarm:     style.RGBA(190, 154, 120, 0.02),
			aboutPillBg:       white.Alpha(0.06),
			aboutPillRim:      white.Alpha(0.10),
			aboutPillInk:      style.Hex("#B8B1A6"),
			aboutDot:          style.Hex("#E36D9E"),
			aboutHeading:      style.Hex("#F4F1EC"),
			aboutSubtext:      style.Hex("#A19B91"),
			aboutRule:         white.Alpha(0.085),
			aboutRose:         style.Hex("#FB7185"),
			aboutQuote:        style.Hex("#D4CEC5"),
			aboutSign:         style.Hex("#958F86"),
		}
	}

	return settingsLook{
		dark:              false,
		shellBg:           style.Hex("#F5F2EC"),
		shellBorder:       black.Alpha(0.13),
		shadow:            style.RGBA(20, 19, 17, 0.22),
		sheetBg:           white,
		sheetBorder:       black.Alpha(0.08),
		sheetShadow:       black.Alpha(0.08),
		headerLine:        style.Hex("#EFECE5"),
		navGroupInk:       navInk.Alpha(0.48),
		navText:           navInk.Alpha(0.76),
		navActiveText:     navInk,
		navIcon:           navInk.Alpha(0.64),
		navActiveIcon:     navInk,
		navHoverBg:        black.Alpha(0.055),
		navActiveBg:       white.Alpha(0.76),
		navIconTileBg:     white.Alpha(0.92),
		navIconTileRim:    black.Alpha(0.07),
		navIconTileShad:   black.Alpha(0.08),
		text:              style.Hex("#1C1A17"),
		muted:             style.Hex("#757068"),
		sectionInk:        style.Hex("#8B857B"),
		rowLine:           style.Hex("#F1EEE8"),
		rowHover:          style.Hex("#FAF8F4"),
		wellBg:            style.Hex("#F6F3ED"),
		wellRim:           style.Hex("#EAE5DC"),
		switchAccent:      accent,
		switchOffBg:       style.Hex("#DED9CF"),
		switchOffRim:      style.RGBA(28, 25, 23, 0.08),
		switchKnobShad:    style.RGBA(28, 25, 23, 0.22),
		accent:            accent,
		linkInk:           style.Hex("#2E5EB3"),
		accentSoftBg:      accent.Alpha(0.085),
		accentSoftRim:     accent.Alpha(0.34),
		primaryTop:        accent.Mix(white, 0.10),
		primaryBot:        accent,
		primaryHoverTop:   accent,
		primaryHoverBot:   accent.Mix(black, 0.10),
		primaryRim:        white.Alpha(0.22),
		primaryShadow:     accent.Alpha(0.30),
		primaryText:       white,
		btnTop:            white,
		btnBot:            style.Hex("#F9F7F3"),
		btnHover:          style.Hex("#F6F3ED"),
		btnPressed:        style.Hex("#EFEBE3"),
		btnBorder:         style.RGBA(28, 25, 23, 0.13),
		btnHoverBorder:    style.RGBA(28, 25, 23, 0.21),
		btnShadow:         style.RGBA(28, 25, 23, 0.06),
		btnText:           style.Hex("#26231F"),
		dangerBg:          style.Hex("#FFF7F7"),
		dangerHoverBg:     style.Hex("#FEECEC"),
		dangerBorder:      style.Hex("#DC2626").Alpha(0.22),
		dangerHoverBorder: style.Hex("#DC2626").Alpha(0.36),
		dangerInk:         style.Hex("#C81E1E"),
		segTrackBg:        style.Hex("#EFECE5"),
		segTrackRim:       style.RGBA(28, 25, 23, 0.06),
		segThumbBg:        white,
		segThumbRim:       style.RGBA(28, 25, 23, 0.08),
		segThumbShadow:    style.RGBA(28, 25, 23, 0.11),
		segHoverBg:        style.RGBA(28, 25, 23, 0.045),
		inputBg:           white,
		inputBorder:       style.Hex("#DCD7CD"),
		inputShadow:       style.RGBA(28, 25, 23, 0.045),
		infoBg:            style.Hex("#F7F4EE"),
		infoRim:           style.Hex("#ECE7DD"),
		infoIcon:          style.Hex("#7A746B"),
		infoInk:           style.Hex("#5F5A52"),
		okDot:             style.Hex("#10B981"),
		okBg:              style.Hex("#ECFDF5"),
		okInk:             style.Hex("#047857"),
		warnDot:           style.Hex("#D97706"),
		warnBg:            style.Hex("#FFFBEB"),
		warnInk:           style.Hex("#B45309"),
		errDot:            style.Hex("#DC2626"),
		errBg:             style.Hex("#FEF2F2"),
		errInk:            style.Hex("#B91C1C"),
		kbdTop:            white,
		kbdBot:            style.Hex("#F4F1EA"),
		kbdBorder:         style.Hex("#DCD7CD"),
		kbdShadow:         style.RGBA(28, 25, 23, 0.10),
		kbdInk:            style.Hex("#2E2B26"),
		searchFocusRim:    accent.Alpha(0.65),
		closeHoverBg:      style.RGBA(28, 25, 23, 0.055),
		aboutPaperBg:      style.Hex("#FAF9F5"),
		aboutAuraRose:     style.RGBA(244, 186, 174, 0.14),
		aboutAuraBlue:     style.RGBA(238, 214, 182, 0.16),
		aboutAuraWarm:     style.RGBA(238, 224, 200, 0.06),
		aboutPillBg:       white.Alpha(0.84),
		aboutPillRim:      black.Alpha(0.08),
		aboutPillInk:      style.Hex("#5A554D"),
		aboutDot:          style.Hex("#B03E74"),
		aboutHeading:      style.Hex("#141311"),
		aboutSubtext:      style.Hex("#756F65"),
		aboutRule:         black.Alpha(0.075),
		aboutRose:         style.Hex("#BE123C"),
		aboutQuote:        style.Hex("#45413A"),
		aboutSign:         style.Hex("#6B655B"),
	}
}

// settingsContentTheme builds a clean high-contrast warm-studio ui.Theme for
// the right inset sheet so MyGo built-in widgets (TextInput, Combobox,
// Scrollbar) match the tactile light/dark sheet.
func settingsContentTheme(base *ui.Theme, pal settingsLook) *ui.Theme {
	cp := *base
	cp.Dark = pal.dark
	cp.Background = pal.sheetBg
	cp.Surface = pal.inputBg
	if pal.dark {
		cp.SurfaceHover = style.Hex("#2A2932")
		cp.SurfacePressed = style.Hex("#32313B")
	} else {
		cp.SurfaceHover = style.Hex("#F7F5F0")
		cp.SurfacePressed = style.Hex("#EFECE5")
	}
	cp.Border = pal.inputBorder
	cp.Text = pal.text
	cp.TextMuted = pal.muted
	cp.Accent = pal.accent
	cp.AccentHover = pal.accent.Mix(white, 0.10)
	cp.AccentPressed = pal.accent.Mix(black, 0.14)
	cp.Focus = pal.accent.Alpha(0.55)
	cp.Selection = pal.accent.Alpha(0.22)
	return &cp
}

// spaceDeskPalette holds all surface, ink, heatmap, and ActionMorph tokens for
// the Space Desk home view, derived from the paper theme and the active Space's
// accent so every Space tints its desk, badges, and ink calendar harmoniously.
type spaceDeskPalette struct {
	dark             bool
	deskBg           style.Color
	glassTop         style.Color
	glassBot         style.Color
	glassSheenTop    style.Color
	glassSheenBot    style.Color
	cardRimTop       style.Color
	cardRimMid       style.Color
	cardRimBot       style.Color
	cardShadow       style.Color
	sheetBg          style.Color
	sheetGlassTop    style.Color
	sheetGlassBot    style.Color
	sheetHoverTop    style.Color
	sheetHoverBot    style.Color
	sheetBorder      style.Color
	sheetBorderHover style.Color
	sheetSheen       style.Color
	subtleBg         style.Color
	subtleBorder     style.Color
	ink              style.Color
	muted            style.Color
	faint            style.Color
	line             style.Color
	lineStrong       style.Color
	accent           style.Color
	accentFill       style.Color
	accentSoft       style.Color
	focusRing        style.Color
	successInk       style.Color
	barRest          style.Color
	barZero          style.Color
	heat             [5]style.Color
	heatBorder       style.Color
	tipBg            style.Color
	tipInk           style.Color
	sheetShadow      style.Color
	sheetShadowHover style.Color
	wbDot            style.Color

	morphSubmitBg     style.Color
	morphSubmitInk    style.Color
	morphCardBg       style.Color
	morphGlassTop     style.Color
	morphGlassBot     style.Color
	morphSheenTop     style.Color
	morphCardBorder   style.Color
	morphCardShadow   style.Color
	morphCardAmbient  style.Color
	morphFieldBg      style.Color
	morphFieldFocusBg style.Color
	morphFieldBorder  style.Color
	morphTrackBg      style.Color
	morphPillBg       style.Color
	morphPillShadow   style.Color
}

func spaceDeskHeatPalette(rawHex string, intensity float64, dark bool, ink style.Color) ([5]style.Color, style.Color) {
	h, s, _ := space.HSB(space.Components(rawHex))
	chromatic := s >= 0.12 && intensity >= 0.08
	if !chromatic {
		if dark {
			return [5]style.Color{
				style.Hex("#2A2E37"),
				style.Hex("#0E4429"),
				style.Hex("#006D32"),
				style.Hex("#26A641"),
				style.Hex("#39D353"),
			}, white.Alpha(0.08)
		}
		return [5]style.Color{
			style.Hex("#EBEDF0"),
			style.Hex("#9BE9A8"),
			style.Hex("#40C463"),
			style.Hex("#30A14E"),
			style.Hex("#216E39"),
		}, style.RGBA(27, 31, 35, 0.10)
	}
	if dark {
		tintDark := style.Hex(space.HexOf(space.FromHSB(h, 0.22, 0.28)))
		return [5]style.Color{
			style.Hex("#2A2D36").Mix(tintDark, 0.24),
			style.Hex(space.HexOf(space.FromHSB(h, 0.54, 0.38))),
			style.Hex(space.HexOf(space.FromHSB(h, 0.62, 0.54))),
			style.Hex(space.HexOf(space.FromHSB(h, 0.68, 0.72))),
			style.Hex(space.HexOf(space.FromHSB(h, 0.62, 0.88))),
		}, white.Alpha(0.08)
	}
	tintSoft := style.Hex(space.HexOf(space.FromHSB(h, 0.22, 0.90)))
	return [5]style.Color{
		style.Hex("#EBEDF0").Mix(tintSoft, 0.28),
		style.Hex(space.HexOf(space.FromHSB(h, 0.34, 0.91))),
		style.Hex(space.HexOf(space.FromHSB(h, 0.56, 0.80))),
		style.Hex(space.HexOf(space.FromHSB(h, 0.70, 0.65))),
		style.Hex(space.HexOf(space.FromHSB(h, 0.78, 0.46))),
	}, ink.Alpha(0.11)
}

func spaceDeskColors(dark bool, l spaceLook) spaceDeskPalette {
	rawHex := l.Accent
	if rawHex == "" {
		rawHex = "#9E2669"
	}
	if dark {
		acc := style.Hex(space.MidToneHex(rawHex)).Mix(white, 0.22)
		accFill := style.Hex(space.MidToneHex(rawHex)).Mix(white, 0.10)
		heat, heatBorder := spaceDeskHeatPalette(rawHex, l.Intensity, true, style.Hex("#ECEEF2"))
		return spaceDeskPalette{
			dark:          true,
			deskBg:        style.Transparent,
			glassTop:      style.RGBA(20, 20, 26, 0.30),
			glassBot:      style.RGBA(14, 15, 20, 0.42),
			glassSheenTop: white.Alpha(0.08),
			glassSheenBot: white.Alpha(0.02),
			cardRimTop:    white.Alpha(0.18),
			cardRimMid:    white.Alpha(0.06),
			cardRimBot:    white.Alpha(0.11),
			cardShadow:    black.Alpha(0.34),

			sheetBg:          white.Alpha(0.065),
			sheetGlassTop:    white.Alpha(0.085),
			sheetGlassBot:    white.Alpha(0.045),
			sheetHoverTop:    white.Alpha(0.13),
			sheetHoverBot:    white.Alpha(0.075),
			sheetBorder:      white.Alpha(0.11),
			sheetBorderHover: white.Alpha(0.22),
			sheetSheen:       white.Alpha(0.055),
			subtleBg:         white.Alpha(0.065),
			subtleBorder:     white.Alpha(0.10),

			ink:              style.Hex("#ECEEF2"),
			muted:            white.Alpha(0.72),
			faint:            white.Alpha(0.54),
			line:             white.Alpha(0.09),
			lineStrong:       white.Alpha(0.18),
			accent:           acc,
			accentFill:       accFill,
			accentSoft:       acc.Alpha(0.18),
			focusRing:        acc.Alpha(0.22),
			successInk:       style.Hex("#15181E"),
			barRest:          white.Alpha(0.76),
			barZero:          white.Alpha(0.10),
			heat:             heat,
			heatBorder:       heatBorder,
			tipBg:            style.RGBA(38, 41, 50, 0.94),
			tipInk:           style.Hex("#F3F4F6"),
			sheetShadow:      black.Alpha(0.24),
			sheetShadowHover: black.Alpha(0.38),
			wbDot:            white.Alpha(0.10),

			morphSubmitBg:     style.Hex("#F1F3F8"),
			morphSubmitInk:    style.Hex("#171920"),
			morphCardBg:       style.RGBA(34, 36, 44, 0.78),
			morphGlassTop:     style.RGBA(38, 41, 50, 0.80),
			morphGlassBot:     style.RGBA(26, 28, 35, 0.72),
			morphSheenTop:     white.Alpha(0.09),
			morphCardBorder:   white.Alpha(0.16),
			morphCardShadow:   black.Alpha(0.52),
			morphCardAmbient:  black.Alpha(0.32),
			morphFieldBg:      black.Alpha(0.26),
			morphFieldFocusBg: black.Alpha(0.38),
			morphFieldBorder:  white.Alpha(0.13),
			morphTrackBg:      black.Alpha(0.28),
			morphPillBg:       white.Alpha(0.14),
			morphPillShadow:   black.Alpha(0.32),
		}
	}

	acc := style.Hex(space.ToolbarHex(rawHex, false))
	accFill := acc.Mix(style.Hex(rawHex), 0.35)
	ink := style.Hex(space.InkHex(rawHex))
	if l.text.A > 0 && !l.Dark && l.darkness == 0 {
		ink = l.text
	}
	heat, heatBorder := spaceDeskHeatPalette(rawHex, l.Intensity, false, ink)
	return spaceDeskPalette{
		dark:          false,
		deskBg:        style.Transparent,
		glassTop:      white.Alpha(0.48),
		glassBot:      white.Alpha(0.34),
		glassSheenTop: white.Alpha(0.30),
		glassSheenBot: white.Alpha(0.08),
		cardRimTop:    white.Alpha(0.84),
		cardRimMid:    white.Alpha(0.36),
		cardRimBot:    white.Alpha(0.62),
		cardShadow:    style.RGBA(20, 16, 30, 0.08),

		sheetBg:          white.Alpha(0.62),
		sheetGlassTop:    white.Alpha(0.68),
		sheetGlassBot:    white.Alpha(0.52),
		sheetHoverTop:    white.Alpha(0.82),
		sheetHoverBot:    white.Alpha(0.68),
		sheetBorder:      white.Alpha(0.82),
		sheetBorderHover: white.Alpha(0.95),
		sheetSheen:       white.Alpha(0.36),
		subtleBg:         white.Alpha(0.46),
		subtleBorder:     white.Alpha(0.64),

		ink:              ink,
		muted:            ink.Alpha(0.72),
		faint:            ink.Alpha(0.55),
		line:             ink.Alpha(0.10),
		lineStrong:       ink.Alpha(0.20),
		accent:           acc,
		accentFill:       accFill,
		accentSoft:       acc.Alpha(0.12),
		focusRing:        acc.Alpha(0.16),
		successInk:       white,
		barRest:          ink.Alpha(0.82),
		barZero:          ink.Alpha(0.11),
		heat:             heat,
		heatBorder:       heatBorder,
		tipBg:            ink.Mix(black, 0.25),
		tipInk:           style.Hex("#F7F8FA"),
		sheetShadow:      style.RGBA(20, 16, 30, 0.06),
		sheetShadowHover: style.RGBA(20, 16, 30, 0.11),
		wbDot:            ink.Alpha(0.13),

		morphSubmitBg:     ink.Mix(black, 0.18),
		morphSubmitInk:    white,
		morphCardBg:       white.Alpha(0.78),
		morphGlassTop:     white.Alpha(0.82),
		morphGlassBot:     white.Alpha(0.70),
		morphSheenTop:     white.Alpha(0.42),
		morphCardBorder:   white.Alpha(0.88),
		morphCardShadow:   style.RGBA(20, 16, 30, 0.18),
		morphCardAmbient:  style.RGBA(20, 16, 30, 0.07),
		morphFieldBg:      white.Alpha(0.56),
		morphFieldFocusBg: white.Alpha(0.78),
		morphFieldBorder:  ink.Alpha(0.12),
		morphTrackBg:      ink.Alpha(0.07),
		morphPillBg:       white.Alpha(0.86),
		morphPillShadow:   style.RGBA(18, 16, 26, 0.10),
	}
}

func spaceDeskCardRim(pal spaceDeskPalette) ui.LinearGradient {
	return ui.LinearGradient{
		Angle: 140,
		Stops: []ui.GradientStop{
			{Color: pal.cardRimTop, At: 0},
			{Color: pal.cardRimMid, At: 0.5},
			{Color: pal.cardRimBot, At: 1},
		},
	}
}

func paintSpaceDeskGlass(p *ui.Painter, r ui.Rect, radius float32, pal spaceDeskPalette) {
	p.FillGradient(r, ui.LinearGradient{
		Angle: 162,
		Stops: []ui.GradientStop{
			{Color: pal.glassTop, At: 0},
			{Color: pal.glassBot, At: 1},
		},
	}, radius)
	p.FillGradient(r, ui.LinearGradient{
		Angle: 132,
		Stops: []ui.GradientStop{
			{Color: pal.glassSheenTop, At: 0},
			{Color: style.Transparent, At: 0.46},
			{Color: pal.glassSheenBot, At: 1},
		},
	}, radius)
}

func paintSpaceDeskSheet(p *ui.Painter, r ui.Rect, radius float32, pal spaceDeskPalette, hovered bool) {
	top, bot := pal.sheetGlassTop, pal.sheetGlassBot
	if hovered {
		top, bot = pal.sheetHoverTop, pal.sheetHoverBot
	}
	p.FillGradient(r, ui.LinearGradient{
		Angle: 165,
		Stops: []ui.GradientStop{
			{Color: top, At: 0},
			{Color: bot, At: 1},
		},
	}, radius)
	if pal.sheetSheen.A > 0 {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: pal.sheetSheen, At: 0},
				{Color: style.Transparent, At: 0.52},
			},
		}, radius)
	}
}

func paintSpaceDeskPopoverGlass(p *ui.Painter, r ui.Rect, radius float32, pal spaceDeskPalette) {
	p.FillGradient(r, ui.LinearGradient{
		Angle: 165,
		Stops: []ui.GradientStop{
			{Color: pal.morphGlassTop, At: 0},
			{Color: pal.morphGlassBot, At: 1},
		},
	}, radius)
	if pal.morphSheenTop.A > 0 {
		p.FillGradient(r, ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: pal.morphSheenTop, At: 0},
				{Color: style.Transparent, At: 0.50},
			},
		}, radius)
	}
}

type homeFolderColors struct {
	tab        style.Color
	plateTop   style.Color
	plateBot   style.Color
	edge       style.Color
	edgeActive style.Color
	bar        style.Color
	statusDot  style.Color
	paper      style.Color
	paperRule  style.Color
}

func homeFolderPalette(idx int, dark bool) homeFolderColors {
	type spec struct {
		tab, plateTop, plateBot, edge, edgeActive, bar, dot style.Color
	}
	var specs [4]spec
	if dark {
		specs = [4]spec{
			{
				tab:        style.RGB(108, 74, 42),
				plateTop:   style.RGBA(74, 52, 34, 0.88),
				plateBot:   style.RGBA(46, 36, 30, 0.84),
				edge:       style.RGBA(186, 128, 72, 0.24),
				edgeActive: style.RGBA(214, 152, 92, 0.72),
				bar:        style.RGB(201, 134, 72),
				dot:        style.RGB(218, 154, 86),
			},
			{
				tab:        style.RGB(62, 96, 66),
				plateTop:   style.RGBA(42, 66, 48, 0.88),
				plateBot:   style.RGBA(32, 44, 38, 0.84),
				edge:       style.RGBA(112, 174, 124, 0.24),
				edgeActive: style.RGBA(136, 198, 148, 0.72),
				bar:        style.RGB(116, 178, 128),
				dot:        style.RGB(128, 196, 140),
			},
			{
				tab:        style.RGB(112, 64, 62),
				plateTop:   style.RGBA(76, 46, 48, 0.88),
				plateBot:   style.RGBA(46, 34, 38, 0.84),
				edge:       style.RGBA(198, 114, 110, 0.24),
				edgeActive: style.RGBA(224, 138, 134, 0.72),
				bar:        style.RGB(196, 108, 104),
				dot:        style.RGB(216, 124, 118),
			},
			{
				tab:        style.RGB(72, 76, 116),
				plateTop:   style.RGBA(50, 54, 82, 0.88),
				plateBot:   style.RGBA(34, 38, 56, 0.84),
				edge:       style.RGBA(132, 142, 206, 0.24),
				edgeActive: style.RGBA(162, 172, 232, 0.72),
				bar:        style.RGB(136, 148, 214),
				dot:        style.RGB(154, 166, 232),
			},
		}
		s := specs[((idx%4)+4)%4]
		return homeFolderColors{
			tab:        s.tab,
			plateTop:   s.plateTop,
			plateBot:   s.plateBot,
			edge:       s.edge,
			edgeActive: s.edgeActive,
			bar:        s.bar,
			statusDot:  s.dot,
			paper:      style.RGBA(46, 50, 62, 0.94),
			paperRule:  white.Alpha(0.14),
		}
	}
	specs = [4]spec{
		{
			tab:        style.RGB(224, 192, 152),
			plateTop:   style.RGBA(252, 245, 235, 0.88),
			plateBot:   style.RGBA(246, 237, 224, 0.82),
			edge:       style.RGBA(182, 124, 62, 0.24),
			edgeActive: style.RGBA(168, 104, 42, 0.75),
			bar:        style.RGB(190, 122, 54),
			dot:        style.RGB(194, 124, 52),
		},
		{
			tab:        style.RGB(178, 212, 184),
			plateTop:   style.RGBA(238, 248, 240, 0.88),
			plateBot:   style.RGBA(228, 242, 232, 0.82),
			edge:       style.RGBA(76, 142, 92, 0.24),
			edgeActive: style.RGBA(56, 124, 74, 0.75),
			bar:        style.RGB(74, 146, 92),
			dot:        style.RGB(64, 142, 84),
		},
		{
			tab:        style.RGB(226, 184, 180),
			plateTop:   style.RGBA(252, 241, 240, 0.88),
			plateBot:   style.RGBA(246, 232, 231, 0.82),
			edge:       style.RGBA(184, 96, 92, 0.24),
			edgeActive: style.RGBA(168, 78, 74, 0.75),
			bar:        style.RGB(186, 94, 88),
			dot:        style.RGB(192, 94, 88),
		},
		{
			tab:        style.RGB(188, 194, 230),
			plateTop:   style.RGBA(240, 242, 252, 0.88),
			plateBot:   style.RGBA(231, 235, 248, 0.82),
			edge:       style.RGBA(96, 108, 178, 0.24),
			edgeActive: style.RGBA(76, 88, 162, 0.75),
			bar:        style.RGB(94, 108, 186),
			dot:        style.RGB(88, 102, 182),
		},
	}
	s := specs[((idx%4)+4)%4]
	return homeFolderColors{
		tab:        s.tab,
		plateTop:   s.plateTop,
		plateBot:   s.plateBot,
		edge:       s.edge,
		edgeActive: s.edgeActive,
		bar:        s.bar,
		statusDot:  s.dot,
		paper:      style.RGBA(255, 255, 255, 0.94),
		paperRule:  style.RGBA(20, 22, 30, 0.12),
	}
}

func homeFileTileColors(kind string, dark bool) (bg, border, badgeBg, badgeInk style.Color) {
	if dark {
		switch kind {
		case "board":
			return style.RGBA(42, 62, 76, 0.86), style.RGBA(112, 176, 214, 0.28), style.RGBA(96, 178, 224, 0.18), style.RGB(154, 214, 246)
		case "db":
			return style.RGBA(42, 66, 54, 0.86), style.RGBA(104, 176, 134, 0.28), style.RGBA(94, 186, 132, 0.18), style.RGB(148, 224, 176)
		case "pdf":
			return style.RGBA(78, 48, 46, 0.86), style.RGBA(204, 118, 112, 0.28), style.RGBA(218, 112, 104, 0.18), style.RGB(244, 162, 156)
		case "book", "mdz":
			return style.RGBA(72, 48, 70, 0.86), style.RGBA(194, 126, 182, 0.28), style.RGBA(202, 124, 188, 0.18), style.RGB(238, 174, 226)
		default:
			return style.RGBA(56, 54, 84, 0.86), style.RGBA(144, 140, 212, 0.28), style.RGBA(146, 142, 224, 0.18), style.RGB(192, 188, 246)
		}
	}
	switch kind {
	case "board":
		return style.RGBA(236, 246, 252, 0.90), style.RGBA(72, 146, 196, 0.26), style.RGBA(56, 138, 192, 0.12), style.RGB(38, 106, 156)
	case "db":
		return style.RGBA(236, 248, 241, 0.90), style.RGBA(68, 148, 102, 0.26), style.RGBA(54, 140, 90, 0.12), style.RGB(36, 112, 68)
	case "pdf":
		return style.RGBA(252, 239, 238, 0.90), style.RGBA(192, 92, 86, 0.26), style.RGBA(188, 76, 70, 0.12), style.RGB(154, 52, 46)
	case "book", "mdz":
		return style.RGBA(250, 240, 248, 0.90), style.RGBA(174, 92, 158, 0.26), style.RGBA(168, 76, 150, 0.12), style.RGB(132, 48, 116)
	default:
		return style.RGBA(241, 240, 252, 0.90), style.RGBA(106, 102, 186, 0.26), style.RGBA(98, 94, 184, 0.12), style.RGB(72, 68, 154)
	}
}

// --- Space-harmonized @uiarc/badge palette (OKLab / OKLCH) ---

type tagBadgeCacheKey struct {
	stopCount int
	stops     [4]style.Color
	accent    style.Color
	paperBg   style.Color
	paperInk  style.Color
	dark      bool
}

type tagBadgeCacheState struct {
	valid   bool
	key     tagBadgeCacheKey
	palette [editor.TagPaletteSize]editor.TagBadge
}

func makeTagBadgeCacheKey(l spaceLook, paperBg, paperInk style.Color, dark bool) tagBadgeCacheKey {
	k := tagBadgeCacheKey{
		stopCount: min(len(l.stops), 4),
		accent:    style.RGB(l.accent.R, l.accent.G, l.accent.B),
		paperBg:   paperBg,
		paperInk:  paperInk,
		dark:      dark,
	}
	for i := 0; i < k.stopCount; i++ {
		s := l.stops[i]
		k.stops[i] = style.RGB(s.R, s.G, s.B)
	}
	return k
}

func (a *App) activeLookForBadges(dark bool) spaceLook {
	if len(a.look.stops) > 0 {
		return a.look
	}
	if a.state != nil {
		if sp := a.state.ActiveSpace(); sp != nil {
			return lookOf(space.ThemeOf(sp), dark)
		}
	}
	return lookOf(space.NewTheme(0), dark)
}

func (a *App) tagBadges(dark bool) [editor.TagPaletteSize]editor.TagBadge {
	docTh := a.documentTheme(dark)
	// Tag colors are baked into shaped text. Follow the paper's unmixed
	// look so a chrome transition cannot invalidate the editor's layout.
	look := a.paperLook
	if len(look.stops) == 0 {
		look = a.activeLookForBadges(dark)
	}
	key := makeTagBadgeCacheKey(look, docTh.Background, docTh.Text, dark)
	if a.tagBadgeCache.valid && a.tagBadgeCache.key == key {
		return a.tagBadgeCache.palette
	}
	pal := spaceTagBadges(look, docTh.Background, docTh.Text, dark)
	a.tagBadgeCache = tagBadgeCacheState{valid: true, key: key, palette: pal}
	return pal
}

func (a *App) tagBadgeFor(d *document, name string, dark bool) editor.TagBadge {
	if d != nil && d.space != nil && a.inWindow(d) {
		docTh := a.documentTheme(dark)
		pal := spaceTagBadges(lookOf(space.ThemeOf(d.space), dark), docTh.Background, docTh.Text, dark)
		return pal[wiki.TagSlot(name, editor.TagPaletteSize)]
	}
	pal := a.tagBadges(dark)
	return pal[wiki.TagSlot(name, editor.TagPaletteSize)]
}

func (a *App) tagBadge(name string, dark bool) editor.TagBadge {
	pal := a.tagBadges(dark)
	return pal[wiki.TagSlot(name, editor.TagPaletteSize)]
}

// spaceTagBadges derives 6 harmonious @uiarc/badge tones anchored to look's
// color family within a narrow ±40° OKLCH analogous arc (including one soft
// space-tinted neutral slot), keeping perceptual lightness and chroma close
// so adjacent badges feel calm and unified while adapting to every space.
func spaceTagBadges(look spaceLook, paperBg, paperInk style.Color, dark bool) [editor.TagPaletteSize]editor.TagBadge {
	anchorRad, maxChroma := spaceAnchorOKLCH(look)
	// Smoothly scale tone chroma from subtle stone/slate on greyscale spaces
	// (maxChroma == 0 -> 0.022) up to a refined pastel-mid band (0.108) on
	// chromatic spaces without discontinuities on the theme wheel.
	t := min(1.0, max(0.0, maxChroma/0.09))
	smooth := t * (2 - t)
	baseChroma := 0.022 + 0.086*smooth

	slots := [editor.TagPaletteSize]struct {
		degOffset   float64
		chromaScale float64
	}{
		{0, 1.00},
		{-18, 0.93},
		{+18, 0.93},
		{-9, 0.66},
		{-35, 0.86},
		{+35, 0.86},
	}

	var out [editor.TagPaletteSize]editor.TagBadge
	for i, sl := range slots {
		hRad := anchorRad + sl.degOffset*(math.Pi/180)
		c := baseChroma * sl.chromaScale
		out[i] = buildOKLabBadge(c, hRad, paperBg, paperInk, dark)
	}
	return out
}

func spaceAnchorOKLCH(look spaceLook) (hueRad, maxChroma float64) {
	var sumCos, sumSin, sumWeight float64
	var primaryH float64
	hasPrimary := false

	addSample := func(col style.Color, weight float64, isPrimary bool) {
		_, a, b := colorToOKLab(col)
		c := math.Hypot(a, b)
		if c > maxChroma {
			maxChroma = c
		}
		if c < 1e-4 {
			return
		}
		h := math.Atan2(b, a)
		if isPrimary || !hasPrimary {
			primaryH = h
			hasPrimary = true
		}
		w := weight * c
		sumCos += w * math.Cos(h)
		sumSin += w * math.Sin(h)
		sumWeight += w
	}

	if look.accent != (style.Color{}) {
		addSample(look.accent, 1.25, true)
	}
	for i, st := range look.stops {
		addSample(st, 1.0, i == 0 && !hasPrimary)
	}

	if !hasPrimary || maxChroma < 0.008 {
		return 255 * (math.Pi / 180), maxChroma
	}
	if sumWeight > 0 && math.Hypot(sumCos, sumSin) >= 0.35*sumWeight {
		return math.Atan2(sumSin, sumCos), maxChroma
	}
	return primaryH, maxChroma
}

func buildOKLabBadge(chroma, hueRad float64, paperBg, paperInk style.Color, dark bool) editor.TagBadge {
	if dark {
		toneBg := oklchToColor(0.68, chroma*0.96, hueRad)
		toneText := oklchToColor(0.82, chroma*0.86, hueRad)
		toneDot := oklchToColor(0.75, chroma*1.08, hueRad)
		return editor.TagBadge{
			Fill:      oklabMixColor(paperBg, toneBg, 0.15),
			HoverFill: oklabMixColor(paperBg, toneBg, 0.23),
			Text:      oklabMixColor(paperInk, toneText, 0.92),
			Dot:       toneDot,
		}
	}
	// Light paper: deepen yellow/amber hues slightly (around 90° in OKLCH),
	// matching @uiarc/badge's amber ink adjustment so every hue passes WCAG AA.
	deg := math.Mod(hueRad*(180/math.Pi)+360, 360)
	yellowWeight := 0.0
	if d := math.Abs(deg - 90); d < 35 {
		yellowWeight = math.Cos(d * (math.Pi / 70))
	}
	toneBg := oklchToColor(0.62, chroma, hueRad)
	toneText := oklchToColor(0.41-0.035*yellowWeight, chroma*0.95, hueRad)
	toneDot := oklchToColor(0.51-0.03*yellowWeight, chroma*1.12, hueRad)
	return editor.TagBadge{
		Fill:      oklabMixColor(paperBg, toneBg, 0.125),
		HoverFill: oklabMixColor(paperBg, toneBg, 0.19),
		Text:      oklabMixColor(paperInk, toneText, 0.85),
		Dot:       oklabMixColor(paperInk, toneDot, 0.90),
	}
}

func srgbChanToLinear(v uint8) float64 {
	x := float64(v) / 255.0
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func linearChanToSRGB(x float64) uint8 {
	x = min(1, max(0, x))
	var s float64
	if x <= 0.0031308 {
		s = 12.92 * x
	} else {
		s = 1.055*math.Pow(x, 1.0/2.4) - 0.055
	}
	return uint8(math.Round(min(1, max(0, s)) * 255))
}

func colorToOKLab(c style.Color) (L, a, b float64) {
	r := srgbChanToLinear(c.R)
	g := srgbChanToLinear(c.G)
	bl := srgbChanToLinear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*bl)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*bl)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*bl)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

func oklabToLinearRGB(L, a, b float64) (r, g, bl float64) {
	l_ := L + 0.3963377774*a + 0.2158037573*b
	m_ := L - 0.1055613458*a - 0.0638541728*b
	s_ := L - 0.0894841775*a - 1.2914855480*b
	l, m, s := l_*l_*l_, m_*m_*m_, s_*s_*s_
	return +4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func oklchToColor(L, C, hRad float64) style.Color {
	L = min(1, max(0, L))
	C = max(0, C)
	cosH, sinH := math.Cos(hRad), math.Sin(hRad)
	inGamut := func(ch float64) (float64, float64, float64, bool) {
		r, g, b := oklabToLinearRGB(L, ch*cosH, ch*sinH)
		const eps = 1e-5
		ok := r >= -eps && r <= 1+eps && g >= -eps && g <= 1+eps && b >= -eps && b <= 1+eps
		return r, g, b, ok
	}
	if r, g, b, ok := inGamut(C); ok {
		return style.RGB(linearChanToSRGB(r), linearChanToSRGB(g), linearChanToSRGB(b))
	}
	lo, hi := 0.0, C
	for range 14 {
		mid := (lo + hi) * 0.5
		if _, _, _, ok := inGamut(mid); ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	r, g, b, _ := inGamut(lo)
	return style.RGB(linearChanToSRGB(r), linearChanToSRGB(g), linearChanToSRGB(b))
}

func oklabMixColor(from, to style.Color, t float64) style.Color {
	t = min(1, max(0, t))
	l1, a1, b1 := colorToOKLab(from)
	l2, a2, b2 := colorToOKLab(to)
	L := l1 + (l2-l1)*t
	a := a1 + (a2-a1)*t
	b := b1 + (b2-b1)*t
	return oklchToColor(L, math.Hypot(a, b), math.Atan2(b, a))
}

// sponsorLook holds the foreground palette for the appreciation card modal
// rendered over the active Space's background.
type sponsorLook struct {
	fallbackBg, border   style.Color
	pillBg, pillRim      style.Color
	pillInk              style.Color
	title, body, wave    style.Color
	chipBg, chipRim      style.Color
	chipInk              style.Color
	wechatBg, wechatInk  style.Color
	trayRim, trayShadow  style.Color
	bracket, scanHint    style.Color
	closeInk, closeHover style.Color
}

func sponsorColors(t *ui.Theme, l spaceLook) sponsorLook {
	dark := l.Dark
	if len(l.stops) < 2 {
		dark = t.Dark
	}
	ink := l.text
	if ink.A == 0 {
		ink = t.Text
	}
	if dark {
		return sponsorLook{
			fallbackBg: style.Hex("#1F2023"),
			border:     white.Alpha(0.14),
			pillBg:     style.Hex("#F59F5B").Alpha(0.14),
			pillRim:    style.Hex("#F7B581").Alpha(0.30),
			pillInk:    style.Hex("#F7B581"),
			title:      white.Alpha(0.95),
			body:       white.Alpha(0.72),
			wave:       style.Hex("#F59F5B").Alpha(0.88),
			chipBg:     white.Alpha(0.09),
			chipRim:    white.Alpha(0.16),
			chipInk:    white.Alpha(0.86),
			wechatBg:   style.Hex("#07C160"),
			wechatInk:  style.Hex("#3CE088"),
			trayRim:    white.Alpha(0.18),
			trayShadow: black.Alpha(0.36),
			bracket:    style.Hex("#E5D4B3"),
			scanHint:   style.Hex("#59636E"),
			closeInk:   white.Alpha(0.68),
			closeHover: white.Alpha(0.10),
		}
	}
	return sponsorLook{
		fallbackBg: style.Hex("#F5F2EC"),
		border:     black.Alpha(0.12),
		pillBg:     white.Alpha(0.55),
		pillRim:    ink.Alpha(0.14),
		pillInk:    style.Hex("#9E4C16"),
		title:      ink,
		body:       ink.Alpha(0.74),
		wave:       style.Hex("#EA853B").Alpha(0.88),
		chipBg:     white.Alpha(0.62),
		chipRim:    ink.Alpha(0.12),
		chipInk:    ink.Alpha(0.86),
		wechatBg:   style.Hex("#07C160"),
		wechatInk:  style.Hex("#068A45"),
		trayRim:    black.Alpha(0.10),
		trayShadow: black.Alpha(0.12),
		bracket:    style.Hex("#E5D4B3"),
		scanHint:   style.Hex("#59636E"),
		closeInk:   ink.Alpha(0.65),
		closeHover: black.Alpha(0.07),
	}
}

// phoneField is translucent enough to keep the space gradient continuous
// across the search bar and its recent-documents button.
func phoneField(t *ui.Theme) style.Color {
	return pick(t, white.Alpha(.38), white.Alpha(.10))
}

type commentPalette struct {
	cardBg         style.Color
	cardActiveBg   style.Color
	cardBorder     style.Color
	cardActiveRim  style.Color
	popoverBg      style.Color
	popoverBorder  style.Color
	popoverShadow  style.Color
	text           style.Color
	muted          style.Color
	subtle         style.Color
	line           style.Color
	threadLine     style.Color
	quoteBar       style.Color
	quoteText      style.Color
	resolvedBg     style.Color
	resolvedBadge  style.Color
	resolvedInk    style.Color
	warnBg         style.Color
	warnText       style.Color
	inputBg        style.Color
	inputBorder    style.Color
	inputFocusRim  style.Color
	accent         style.Color
	onAccent       style.Color
	sendMutedBg    style.Color
	sendMutedInk   style.Color
	segTrack       style.Color
	segTrackBorder style.Color
	segActiveBg    style.Color
	segActiveRim   style.Color
	segShadow      style.Color
	hoverBg        style.Color
	avatarMeBg     style.Color
	avatarMeInk    style.Color
	avatarAgentBg  style.Color
	avatarAgentInk style.Color
	avatarOtherBg  style.Color
	avatarOtherInk style.Color
	btnConfirmBg   style.Color
	btnCancelBg    style.Color
}

func commentColors(dark bool, look spaceLook) commentPalette {
	acc := accentFill(look)
	if dark {
		return commentPalette{
			cardBg:         style.Hex("#26272B"),
			cardActiveBg:   style.Hex("#2B2C32"),
			cardBorder:     white.Alpha(0.08),
			cardActiveRim:  style.Hex("#FBBF24").Alpha(0.42),
			popoverBg:      style.Hex("#232429"),
			popoverBorder:  white.Alpha(0.11),
			popoverShadow:  black.Alpha(0.46),
			text:           style.Hex("#E3E4E7"),
			muted:          style.Hex("#9CA3AF"),
			subtle:         style.Hex("#C5C8CE"),
			line:           white.Alpha(0.08),
			threadLine:     white.Alpha(0.16),
			quoteBar:       style.Hex("#FBBF24"),
			quoteText:      style.Hex("#A1A6B0"),
			resolvedBg:     white.Alpha(0.055),
			resolvedBadge:  style.RGBA(34, 197, 94, 0.14),
			resolvedInk:    style.Hex("#4ADE80"),
			warnBg:         style.RGBA(245, 158, 11, 0.14),
			warnText:       style.Hex("#FBBF24"),
			inputBg:        style.Hex("#1A1B1E"),
			inputBorder:    white.Alpha(0.10),
			inputFocusRim:  acc.Alpha(0.65),
			accent:         acc,
			onAccent:       white,
			sendMutedBg:    white.Alpha(0.10),
			sendMutedInk:   white.Alpha(0.35),
			segTrack:       white.Alpha(0.05),
			segTrackBorder: white.Alpha(0.08),
			segActiveBg:    white.Alpha(0.14),
			segActiveRim:   white.Alpha(0.16),
			segShadow:      black.Alpha(0.24),
			hoverBg:        white.Alpha(0.08),
			avatarMeBg:     acc.Alpha(0.24),
			avatarMeInk:    acc.MixOklab(white, 0.45),
			avatarAgentBg:  style.Hex("#F59E0B").Alpha(0.20),
			avatarAgentInk: style.Hex("#FCD34D"),
			avatarOtherBg:  style.Hex("#10B981").Alpha(0.22),
			avatarOtherInk: style.Hex("#6EE7B7"),
			btnConfirmBg:   acc,
			btnCancelBg:    white.Alpha(0.16),
		}
	}
	return commentPalette{
		cardBg:         white.Alpha(0.92),
		cardActiveBg:   white,
		cardBorder:     black.Alpha(0.075),
		cardActiveRim:  style.Hex("#D97706").Alpha(0.45),
		popoverBg:      white,
		popoverBorder:  black.Alpha(0.09),
		popoverShadow:  style.RGBA(15, 23, 42, 0.16),
		text:           style.Hex("#1F2329"),
		muted:          style.Hex("#8F959E"),
		subtle:         style.Hex("#646A73"),
		line:           black.Alpha(0.065),
		threadLine:     black.Alpha(0.14),
		quoteBar:       style.Hex("#F59E0B"),
		quoteText:      style.Hex("#646A73"),
		resolvedBg:     white.Alpha(0.68),
		resolvedBadge:  style.RGBA(22, 163, 74, 0.11),
		resolvedInk:    style.Hex("#15803D"),
		warnBg:         style.RGBA(217, 119, 6, 0.10),
		warnText:       style.Hex("#B45309"),
		inputBg:        style.Hex("#F7F8FA"),
		inputBorder:    black.Alpha(0.09),
		inputFocusRim:  acc.Alpha(0.65),
		accent:         acc,
		onAccent:       white,
		sendMutedBg:    black.Alpha(0.08),
		sendMutedInk:   black.Alpha(0.35),
		segTrack:       black.Alpha(0.045),
		segTrackBorder: black.Alpha(0.06),
		segActiveBg:    white,
		segActiveRim:   black.Alpha(0.07),
		segShadow:      style.RGBA(15, 23, 42, 0.08),
		hoverBg:        black.Alpha(0.06),
		avatarMeBg:     acc.Alpha(0.14),
		avatarMeInk:    acc,
		avatarAgentBg:  style.Hex("#F59E0B").Alpha(0.15),
		avatarAgentInk: style.Hex("#B45309"),
		avatarOtherBg:  style.Hex("#059669").Alpha(0.13),
		avatarOtherInk: style.Hex("#047857"),
		btnConfirmBg:   acc,
		btnCancelBg:    black.Alpha(0.18),
	}
}
