package editor

import (
	"fmt"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	uiglass "github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	contextMenuWidth    float32 = 248
	contextSubMenuWidth float32 = 160
	contextMenuRadius   float32 = 14
	contextRowRadius    float32 = 8
	contextRowHeight    float32 = 30
	// contextSubMenuOffset offsets the submenu panel relative to its trigger
	// item: 6px parent padding + 1px parent border + 4px visible gap = 11 DIP.
	// AttachTo mirrors this offset automatically when flipping to the left.
	contextSubMenuOffset float32 = 11
)

// contextBgSwatches are the 7 quick-pick block background colors shown inline
// as circular dots inside the body context menu ("" clears the background).
var contextBgSwatches = []string{"", "purple", "red", "orange", "yellow", "green", "blue"}

type glassMenuPalette struct {
	dark             bool
	glassTint        s.Color
	opaqueBg         s.Color
	clarity          float32
	sheenTop         s.Color
	sheenBot         s.Color
	rimGrad          ui.LinearGradient
	shadow           s.Color
	text             s.Color
	icon             s.Color
	muted            s.Color
	disabled         s.Color
	sep              s.Color
	accent           s.Color
	onAccent         s.Color
	onAccentMuted    s.Color
	highlight        s.Color
	onHighlight      s.Color
	onHighlightMuted s.Color
	parentHover      s.Color
	dangerInk        s.Color
	dangerFill       s.Color
	onDanger         s.Color
	quickActiveBg    s.Color
	quickActiveInk   s.Color
	hoverBg          s.Color
	ringColor        s.Color
}

func glassMenuColors(t *ui.Theme, pg Page) glassMenuPalette {
	white := s.RGB(255, 255, 255)
	black := s.RGB(0, 0, 0)
	accent := pg.Marker
	if accent.A == 0 {
		accent = t.Accent
	}
	onAccent := pg.OnMarker
	if onAccent.A == 0 || (t.Dark && onAccent == t.Background) {
		onAccent = white
	}
	if pg.MenuAccent.A != 0 {
		accent, onAccent = pg.MenuAccent, white
	}
	dangerFill := s.RGB(220, 38, 38)
	dangerInk := t.Danger
	if dangerInk.A == 0 {
		if t.Dark {
			dangerInk = s.RGB(248, 113, 113)
		} else {
			dangerInk = dangerFill
		}
	}
	hi := uimenu.Highlight(t.Dark)
	if t.Dark {
		text := t.Text.Mix(white, 0.22)

		return glassMenuPalette{
			dark:      true,
			glassTint: s.RGBA(44, 47, 56, 0.44),
			opaqueBg:  s.RGB(44, 47, 56),
			clarity:   0.25,
			sheenTop:  white.Alpha(0.11),
			sheenBot:  white.Alpha(0.01),
			rimGrad: ui.LinearGradient{
				Angle: 145,
				Stops: []ui.GradientStop{
					{Color: white.Alpha(0.32), At: 0},
					{Color: white.Alpha(0.10), At: 0.48},
					{Color: white.Alpha(0.20), At: 1},
				},
			},
			shadow:           black.Alpha(0.50),
			text:             text,
			icon:             text.Alpha(0.86),
			muted:            text.Alpha(0.54),
			disabled:         text.Alpha(0.35),
			sep:              white.Alpha(0.13),
			accent:           accent,
			onAccent:         onAccent,
			onAccentMuted:    onAccent.Alpha(0.84),
			highlight:        hi.Fill,
			onHighlight:      hi.OnFill,
			onHighlightMuted: hi.OnFillMuted,
			parentHover:      hi.ParentFill,
			dangerInk:        dangerInk,
			dangerFill:       dangerFill,
			onDanger:         white,
			quickActiveBg:    accent.Alpha(0.26),
			quickActiveInk:   accent.Mix(onAccent, 0.42),
			hoverBg:          white.Alpha(0.10),
			ringColor:        white.Alpha(0.92),
		}
	}
	popover := pg.Popover
	if popover.A == 0 {
		popover = white
	}
	icon := pg.CodeText
	if icon.A == 0 {
		icon = t.Text.Alpha(0.82)
	}
	muted := pg.Caption
	if muted.A == 0 {
		muted = t.TextMuted
	}
	opaqueBg := popover
	if opaqueBg.A < 255 {
		opaqueBg = opaqueBg.Over(white)
	}
	opaqueBg.A = 255
	return glassMenuPalette{
		dark:      false,
		glassTint: popover.Alpha(0.58),
		opaqueBg:  opaqueBg,
		clarity:   0.20,
		sheenTop:  white.Alpha(0.42),
		sheenBot:  white.Alpha(0.06),
		rimGrad: ui.LinearGradient{
			Angle: 145,
			Stops: []ui.GradientStop{
				{Color: white.Alpha(0.96), At: 0},
				{Color: t.Text.Alpha(0.10), At: 0.48},
				{Color: white.Alpha(0.76), At: 1},
			},
		},
		shadow:           t.Text.Alpha(0.16),
		text:             t.Text,
		icon:             icon,
		muted:            muted,
		disabled:         t.Text.Alpha(0.34),
		sep:              t.Text.Alpha(0.09),
		accent:           accent,
		onAccent:         onAccent,
		onAccentMuted:    onAccent.Alpha(0.86),
		highlight:        hi.Fill,
		onHighlight:      hi.OnFill,
		onHighlightMuted: hi.OnFillMuted,
		parentHover:      hi.ParentFill,
		dangerInk:        dangerInk,
		dangerFill:       dangerFill,
		onDanger:         white,
		quickActiveBg:    accent.Alpha(0.14),
		quickActiveInk:   accent,
		hoverBg:          t.Text.Alpha(0.06),
		ringColor:        t.Text.Alpha(0.72),
	}
}

func styleGlassSurface(panel ui.Element, pal glassMenuPalette, drawExtra ...func(*ui.Painter, ui.Rect)) ui.Element {
	var extra func(*ui.Painter, ui.Rect)
	if len(drawExtra) > 0 {
		extra = drawExtra[0]
	}
	return panel.Style(s.Background(s.Transparent)).Style(s.Radius(contextMenuRadius)).
		Material(uimenu.GlassMaterial{Glass: uiglass.Glass{Style: uiglass.Regular, Tint: pal.glassTint, Clarity: pal.clarity}, Opaque: pal.opaqueBg}).
		Style(s.BorderWidth(1)).Style(ui.BorderGradient(pal.rimGrad)).
		Style(s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 34, Spread: -6, Color: pal.shadow})).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.FillGradient(r, ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: pal.sheenTop, At: 0},
					{Color: s.Transparent, At: 0.50},
					{Color: pal.sheenBot, At: 1},
				},
			}, contextMenuRadius)
			if extra != nil {
				extra(pt, r)
			}
		}).
		Style(popoverTransition)
}

// glassMenuTransition is how a glass menu's panel comes in: it fades and
// grows in, but neither slides nor resizes. MyGo shows every submenu of a
// level in one panel, so moving it smeared one submenu into the next across
// the rows the pointer passed. It has no Exit: a leaving copy would paint
// the submenu's DrawOver with an element of a past pass.
var glassMenuTransition = s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}, Colors: true, Opacity: true, Pose: true}), s.Enter(s.Opacity(0.9), s.Scale(0.96), s.Y(3)))

func styleGlassMenuPanel(panel ui.Element, width float32, pal glassMenuPalette, drawExtra ...func(*ui.Painter, ui.Rect)) {
	if width > 0 {
		panel.Style(s.Width(width))
	} else {
		panel.Style(s.MinWidth(196))
	}

	styleGlassSurface(panel.Style(s.Padding(6)).Style(s.Gap(2)), pal, drawExtra...).Style(glassMenuTransition)
}

// Metrics of every glass menu, for hosts that build their own panels.
const (
	GlassMenuRadius    = contextMenuRadius
	GlassMenuRowRadius = contextRowRadius
	GlassMenuRowHeight = contextRowHeight
)

// GlassMenuLook is the palette every glass menu shares, for hosts that
// build their own menu panels (the app's "⋯" menu) to match the menus
// built here.
type GlassMenuLook struct {
	Text, Icon, Muted, Disabled, Separator s.Color
	// Accent fills the highlighted row, OnAccent and OnAccentMuted are its
	// label and its shortcut; Hover is the fill of a row under the pointer
	// that is not highlighted, as an open submenu's parent.
	Accent, OnAccent, OnAccentMuted, Hover s.Color
	// Highlight fills the highlighted row with fixed light/dark neutral gray.
	Highlight, OnHighlight, OnHighlightMuted, ParentHover s.Color
}

// GlassMenuLookOf is the palette of the glass menus on t with pg.
func GlassMenuLookOf(t *ui.Theme, pg Page) GlassMenuLook {
	pal := glassMenuColors(t, pg)
	return GlassMenuLook{
		Text: pal.text, Icon: pal.icon, Muted: pal.muted, Disabled: pal.disabled, Separator: pal.sep,
		Accent: pal.accent, OnAccent: pal.onAccent, OnAccentMuted: pal.onAccentMuted, Hover: pal.parentHover,
		Highlight: pal.highlight, OnHighlight: pal.onHighlight, OnHighlightMuted: pal.onHighlightMuted, ParentHover: pal.parentHover,
	}
}

// StyleGlassMenuPanel gives panel the surface of every glass menu (glass,
// rim, shadow, corners, padding and entrance) on t with pg; drawExtra
// paints over it, as a sliding highlight. The caller sets the width.
func StyleGlassMenuPanel(panel ui.Element, t *ui.Theme, pg Page, drawExtra ...func(*ui.Painter, ui.Rect)) ui.Element {

	return styleGlassSurface(panel.Style(s.Padding(6)).Style(s.Gap(2)), glassMenuColors(t, pg), drawExtra...).Style(glassMenuTransition)
}

// themedOverlay opens a ui.Overlay that preserves the caller's scoped ui.Theme
// across DynamicOn rebuilds (where MyGo removes the transient scaffolding group
// after build, dropping layer.from's theme lookup).
func themedOverlay(fn func()) {
	t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
	ui.Overlay(func() {
		ui.Themed(t).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent)).PassThrough(true).Children(fn)
	})
}

// glassPopover styles a custom overlay menu panel with the same Liquid Glass
// surface, rounded corner clipping, and focus-preserving behavior as the
// editor's context menus.
func (e *Editor) glassPopover(el ui.Element, drawExtra ...func(*ui.Painter, ui.Rect)) (ui.Element, glassMenuPalette) {
	c := ui.Current()
	pal := glassMenuColors(ui.Untrack(func() *ui.Theme { return c.Theme() }), e.page)
	return styleGlassSurface(el, pal, drawExtra...).Style(s.Overflow(s.Clip)).KeepFocus(), pal
}

// GlassPopoverMenuOptions styles a drawn menu at the point where it opens.
func GlassPopoverMenuOptions(t *ui.Theme, pg Page) s.Attr {
	pal := glassMenuColors(t, pg)
	return s.Of(
		s.MinWidth(196),
		s.Radius(contextMenuRadius),
		s.Padding(6),
		s.Gap(2),
		s.Background(pal.opaqueBg),
		ui.GradientFill(ui.LinearGradient{
			Angle: 135,
			Stops: []ui.GradientStop{
				{Color: pal.sheenTop.Over(pal.opaqueBg), At: 0},
				{Color: pal.opaqueBg, At: 0.5},
				{Color: pal.sheenBot.Over(pal.opaqueBg), At: 1},
			},
		}),
		s.BorderWidth(1),
		ui.BorderGradient(pal.rimGrad),
		s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 34, Spread: -6, Color: pal.shadow}),
		glassMenuTransition,
	)
}
func glassContextMenu(el ui.Element, _ *ui.Theme, pg Page, build func(*PopupMenu)) ui.Element {
	return GlassContextMenuPage(el, s.Attr{}, func() Page { return pg }, func() s.Color { return glassMenuColors(ui.Current().Theme(), pg).accent }, nil, build)
}
func GlassPopoverMenuButtonOptions(t *ui.Theme, pg Page, base ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var opts ui.PopoverMenuButtonOptions
	if len(base) > 0 {
		opts = base[0]
	}
	opts.Panel = GlassPopoverMenuOptions(t, pg)
	opts.Item = s.Of(s.Height(contextRowHeight), s.Radius(contextRowRadius), s.Padding(0, 10))
	return opts
}
func GlassTextInput(el ui.Element, _ *ui.Theme, pg Page) ui.Element {
	return GlassTextInputPage(el, func() Page { return pg })
}

// GlassTextInputPage attaches a glass edit menu whose theme and paper look are
// evaluated each time the menu opens.
func GlassTextInputPage(el ui.Element, page func() Page) ui.Element {
	el.OnMenuPress(func(ui.Point) {
		if !el.Focused() {
			el.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
	return el.PopoverMenu(func(m *ui.Menu) {
		var pg Page
		if page != nil {
			pg = page()
		}
		m.Style(GlassPopoverMenuOptions(ui.Current().Theme(), pg), s.Width(204))
		DismissNativeIME()
		m.EditItems()
	})
}
func (e *Editor) textInput(value *string) *ui.TextInputElement { return uimenu.TextInput(value) }
func glassTextInput(value *string) *ui.TextInputElement {
	return uimenu.TextInput(value)
}

func glassTextArea(value *string) *ui.TextAreaElement {
	return uimenu.TextArea(value)
}

func glassMenuItemContent(icon *ui.SVG, tint s.Color, label string, reserveIcon, danger, checked bool) func(ui.MenuItemContent) {
	return func(mc ui.MenuItemContent) {
		row := ui.Row().Style(s.Align(s.Center), s.Gap(9), s.MinWidth(0))
		row.Children(func() {
			if icon != nil {
				el := ui.Icon(icon).Style(s.FontSize(14.5), s.NoShrink(true))
				if tint.IsSet() {
					el.Style(s.When(func() bool { return !mc.Highlighted.Get() && !mc.Disabled }, s.TextColor(tint)))
				}
			} else if reserveIcon {
				ui.Box().Style(s.Width(14.5), s.Height(14.5), s.NoShrink(true))
			}
			txt := ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0))
			if checked {
				txt.Style(s.Grow(1))
				ui.Icon(iconCheck).Style(s.FontSize(13.5), s.NoShrink(true))
			}
		})
	}
}

type contentItem[I any] interface {
	Content(func(ui.MenuItemContent)) I
	Danger() I
}
type itemMenu[I contentItem[I]] interface{ Item(string) I }

// GlassMenuItem adds a menu item with a crisp vector Lucide icon (or aligned
// spacer when icon is nil) while preserving label matching for accessibility
// and ui.Tester.ChooseMenuItem.
func GlassMenuItem[I contentItem[I]](m itemMenu[I], icon *ui.SVG, label string) I {
	return m.Item(label).Content(glassMenuItemContent(icon, s.Color{}, label, true, false, false))
}

// GlassCheckMenuItem adds a toggle menu item with a leading vector Lucide icon
// and an inline trailing check glyph when checked is true. It avoids calling
// ui.MenuItem.Checked so MyGo does not prepend an empty 24-DIP left checkmark
// gutter across every row of an icon-bearing menu.
func GlassCheckMenuItem[I contentItem[I]](m itemMenu[I], icon *ui.SVG, label string, checked bool) I {
	return m.Item(label).Content(glassMenuItemContent(icon, s.Color{}, label, true, false, checked))
}

// GlassChoiceItem adds a text-only item, with the trailing check of
// GlassCheckMenuItem while checked, for menus whose items have no icons:
// its label starts at the row's edge instead of after an icon's room.
func GlassChoiceItem[I contentItem[I]](m itemMenu[I], label string, checked bool) I {
	return m.Item(label).Content(glassMenuItemContent(nil, s.Color{}, label, false, false, checked))
}

// GlassDangerMenuItem adds a destructive menu item that shows red text/icon at
// rest and switches to a crisp red capsule with white text/icon when hovered.
func GlassDangerMenuItem[I contentItem[I]](m itemMenu[I], icon *ui.SVG, label string) I {
	return m.Item(label).Danger().Content(glassMenuItemContent(icon, s.Color{}, label, true, true, false))
}

// GlassMenuItemTinted adds a menu item with a softly tinted vector Lucide icon
// that switches cleanly to the highlight contrast color on hover.
func GlassMenuItemTinted[I contentItem[I]](m itemMenu[I], icon *ui.SVG, tint s.Color, label string) I {
	return m.Item(label).Content(glassMenuItemContent(icon, tint, label, true, false, false))
}

// GlassSubmenuItem adds a submenu trigger item with a crisp vector Lucide icon.
func GlassSubmenuItem[M interface{ Submenu(string, func(M)) I }, I contentItem[I]](m M, icon *ui.SVG, label string, build func(M)) I {
	return m.Submenu(label, build).Content(glassMenuItemContent(icon, s.Color{}, label, true, false, false))
}

// GlassColorMenuItem adds a menu item with a circular color dot (or a hollow
// neutral ring when none is true) beside label, and the trailing check of
// GlassCheckMenuItem while checked.
func GlassColorMenuItem[I contentItem[I]](m itemMenu[I], fill s.Color, none bool, label string, checked bool) I {
	return m.Item(label).Content(func(mc ui.MenuItemContent) {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
			dot := ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true))
			w, normal, over := float32(.75), float32(.18), float32(.55)
			if none {
				w, normal, over = 1.25, .45, .8
			} else {
				dot.Style(s.Background(fill))
			}
			dot.Style(s.BorderWidth(w), s.BorderColor(func() s.Color {
				if mc.Highlighted.Get() {
					return uimenu.Highlight(ui.Current().Theme().Dark).OnFill.Alpha(over)
				}
				return s.Palette.Text.Alpha(normal)
			}))
			txt := ui.Text(label).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0))
			if checked {
				txt.Style(s.Grow(1))
				ui.Icon(iconCheck).Style(s.FontSize(13.5), s.NoShrink(true))
			}
		})
	})
}

func glassMenuSeparator(pal glassMenuPalette) {

	ui.Box().Style(s.Height(1), s.Margin(3, 6), s.Background(pal.sep), s.NoShrink(true))
}

func glassSwatchDotColor(name string, pal glassMenuPalette, pg Page) (fill, checkInk, border s.Color) {
	white := s.RGB(255, 255, 255)
	darkInk := s.RGB(28, 30, 36)
	if name == "" {
		if pal.dark {

			return s.RGBA(206, 210, 218, 0.88), darkInk, white.Alpha(0.24)
		}
		return s.RGBA(220, 224, 232, 0.95), darkInk, s.RGBA(15, 23, 42, 0.16)
	}
	base := pg.TextColors[name]
	if base.A == 0 {
		base = pg.CellFills[name]
	}
	if pal.dark {
		fill = base.Mix(white, 0.34)
		return fill, darkInk, white.Alpha(0.16)
	}
	fill = base.Mix(white, 0.40)
	return fill, darkInk, s.RGBA(15, 23, 42, 0.14)
}

func blockSupportsInlineFormat(b *document.Block) bool {
	if b == nil || literalBlock(b.Kind) || b.Kind == "rule" || isAtomicVisualBlock(b) {
		return false
	}
	return true
}

func (e *Editor) canInlineFormat() bool {
	if e.ReadOnly || len(e.blocks.ids) > 0 {
		return false
	}
	sel := e.Selection().Range
	a := e.Engine.LeafAt(sel.Start)
	if sel.Start == sel.End {
		return blockSupportsInlineFormat(a.Block)
	}
	z := e.Engine.LeafAt(sel.End)
	if a.Block == z.Block {
		return blockSupportsInlineFormat(a.Block)
	}
	for i := 0; i < e.Engine.LeafCount(); i++ {
		leaf := e.Engine.LeafAtIndex(i)
		if leaf.End <= sel.Start {
			continue
		}
		if leaf.Start >= sel.End {
			break
		}
		if blockSupportsInlineFormat(leaf.Block) {
			return true
		}
	}
	return false
}

func (e *Editor) closeTransientPopupsForContextMenu() {
	e.menuOpen, e.menuID, e.menuSub = false, "", ""
	e.slashOpen = false
	e.resetSlashSub()
	e.linkOpen = false
	e.annotatePanel = false
	e.selTurnOpen, e.selAlignOpen = false, false
	e.colorOpen, e.listNumOpen = false, false
	e.closeLangPicker()
	e.cellFillOpen = false
	e.markPop = markPopover{}
}

type glassBodySubKey struct{}

type glassBodySubState struct {
	openRow int
	subHi   bool
}

type inlineImageContext struct {
	active bool
	at     int
	image  document.InlineImage
	link   string
	res    ImageResource
	origin ui.Rect
}

// PluginMenuItem is one plugin command contributed to the editor context menu.
type PluginMenuItem struct {
	Label string
	Group string // adjacent items with different group names are separated
	Run   func()
}

type bodyMenuRowOpts struct {
	iconTint s.Color
	shortcut string
	disabled bool
	submenu  bool
	danger   bool
	checked  bool
}

func (e *Editor) bodyContextMenu(surface ui.Element, o Options, read func() string, write func(string)) {
	c := ui.Current()
	open := ui.NewSignal(false)
	e.contextOpen = open
	ui.OnCleanup(func() {
		if e.contextOpen == open {
			e.contextOpen = nil
			e.ctxMenuOpen = false
		}
	})
	ui.Watch(open.Get, func(v, _ bool) {
		e.ctxMenuOpen = v
		if !v {
			e.ctxInlineImg = inlineImageContext{}
		}
		e.invalidate()
	})
	surface.OnMenuPress(func(at ui.Point) {
		if lx, ly, ok := surface.WindowToLocal(at.X, at.Y); ok {
			e.handleContextMenuPress(lx, ly)
		}
	})
	m := ui.ContextMenuBase(surface, open)
	m.Popup(func(panel ui.Element) {
		e.contextCodeID = e.codeCardAt(e.pointer.X, e.pointer.Y)
		DismissNativeIME()
		e.UnmarkText()
		e.closeTransientPopupsForContextMenu()
		e.ctxInlineImg = inlineImageContext{}
		if obj, r, ok := e.inlineImageAtPoint(e.pointer.X, e.pointer.Y); ok {
			at := r.leaf.Start + obj.start
			selA, selZ := min(e.Anchor, e.Caret), max(e.Anchor, e.Caret)
			hasMultiSel := len(e.blocks.ids) > 0 || (selA != selZ && !(selA == at && selZ == r.leaf.Start+obj.end))
			if !hasMultiSel {
				surfB := surface.Bounds()
				origin := ui.Rect{
					X: surfB.X + r.x + obj.rect.X,
					Y: surfB.Y + r.y + obj.rect.Y - e.Scroll.Y(),
					W: obj.rect.W,
					H: obj.rect.H,
				}
				e.ctxInlineImg = inlineImageContext{
					active: true,
					at:     at,
					image:  obj.image,
					link:   obj.imageLink,
					res:    obj.imageRes,
					origin: origin,
				}
			}
		}
		t := c.Theme()
		pal := glassMenuColors(t, e.page)
		hasSelection := e.Anchor != e.Caret || len(e.blocks.ids) > 0
		noContent := e.Len() == 0 && len(e.blocks.ids) == 0

		// Resolve block background target: multi-block selection or caret block.
		var bgSupported bool
		var currentBg string
		var bgBlockID string
		blockIDs := e.BlockSelection()
		if !e.ReadOnly {
			if len(blockIDs) > 0 {
				bgSupported, currentBg = e.blocksBackgroundState(blockIDs)
			} else {
				leaf := e.Engine.LeafAt(e.Caret)
				if leaf.Block != nil && document.AllowsBlockBackground(leaf.Block.Kind) {
					bgSupported = true
					currentBg = leaf.Block.Background
					bgBlockID = leaf.Block.ID
				}
			}
		}

		var bmTarget *document.Block
		var bmMarked bool
		if e.bookmarks.toggle != nil {
			bmTarget = e.BookmarkTarget()
			if bmTarget != nil {
				_, bmMarked = e.bookmarks.marks[bmTarget.ID]
			}
		}

		// Anchor horizontally so the menu can use the full window height
		// even when the selection is near the vertical midpoint.
		panel.Style(s.Overflow(s.Scroll))
		mainPill := NewGlassMenuPanel(panel, contextMenuRadius)
		styleGlassMenuPanel(panel, contextMenuWidth, pal, func(p *ui.Painter, r ui.Rect) { mainPill.Paint(p, r, pal.highlight) })
		curPill := mainPill
		menuRowOpts := func(item ui.Element, icon *ui.SVG, label string, opts bodyMenuRowOpts) (ui.Element, int) {
			item.Style(s.Height(contextRowHeight), s.Padding(0, 10), s.Radius(contextRowRadius), s.Align(s.Center), s.Gap(10), s.NoShrink(true)).Label(label).Disabled(opts.disabled)
			fg, ic, mut := pal.text, opts.iconTint, pal.muted
			color := pal.highlight
			hiFg, hiMut := pal.onHighlight, pal.onHighlightMuted
			if !ic.IsSet() {
				ic = pal.icon
			}
			if opts.danger {
				fg, ic, color = pal.dangerInk, pal.dangerInk, pal.dangerFill
				hiFg, hiMut = pal.onDanger, pal.onDanger.Alpha(0.84)
			}
			if opts.disabled {
				fg, ic, mut = pal.disabled, pal.disabled, pal.disabled
			} else {
				item.Style(s.Cursor(s.CursorPointer))
			}
			pill := curPill
			id := pill.Bind(item, color, contextRowRadius)
			active := func() bool { return pill.RowActive(item, opts.disabled) }
			item.Children(func() {
				if icon != nil {
					ui.Icon(icon).Style(s.FontSize(15), s.TextColor(ic), s.When(active, s.TextColor(hiFg)))
				}
				ui.Text(label).Style(s.FontSize(13), s.TextColor(fg), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.When(active, s.TextColor(hiFg)))
				if opts.shortcut != "" {
					ui.Text(opts.shortcut).Style(s.FontSize(11.5), s.TextColor(mut), s.NoWrap(true), s.NoShrink(true), s.MarginStart(12), s.When(active, s.TextColor(hiMut)))
				}
				if opts.checked {
					ui.Icon(iconCheck).Style(s.FontSize(13.5), s.TextColor(fg), s.When(active, s.TextColor(hiFg)))
				}
				if opts.submenu {
					ui.Icon(iconChevronRight).Style(s.FontSize(13), s.TextColor(mut), s.When(active, s.TextColor(hiMut)))
				}
			})
			return item, id
		}
		menuRow := func(item ui.Element, icon *ui.SVG, iconTint s.Color, label, shortcut string, disabled, submenu bool) (ui.Element, int) {
			return menuRowOpts(item, icon, label, bodyMenuRowOpts{
				iconTint: iconTint,
				shortcut: shortcut,
				disabled: disabled,
				submenu:  submenu,
			})
		}

		submenu := func(icon *ui.SVG, label string, build func(*ui.MenuParts)) {
			sub := m.Submenu()
			menuRow(sub.Trigger, icon, s.Color{}, label, "", false, true)
			sub.Popup(func(panel ui.Element) {
				previous := curPill
				curPill = NewGlassMenuPanel(panel, contextMenuRadius)
				pill := curPill
				ui.OnCleanup(previous.OpenSubmenu(sub.Trigger))
				defer func() { curPill = previous }()
				styleGlassMenuPanel(panel, contextSubMenuWidth, pal, func(p *ui.Painter, r ui.Rect) { pill.Paint(p, r, pal.highlight) })
				build(sub)
			}, ui.Placement{Side: ui.SideRight, Offset: contextSubMenuOffset, EdgeMargin: 15})
		}
		if e.ctxInlineImg.active {
			imgCtx := e.ctxInlineImg
			src := imgCtx.image.URL
			isRemote := !imgCtx.res.Local && isRemoteHTTPImageURL(src)
			hasVisual := imgCtx.res.HasVisual()
			// Sync the latest inline image fields if the document still holds it.
			liveImg := imgCtx.image
			if img, _, ok := e.singleInlineImageInRange(ui.TextInputRange{Start: imgCtx.at, End: imgCtx.at + 1}); ok && img.URL == src {
				liveImg = img
			}

			// 1. View & size.
			hasViewGroup := false
			if hasVisual {
				hasViewGroup = true
				zoomIt, _ := menuRow(m.Item(), iconMaximize, s.Color{}, i18n.T("放大查看"), "", false, false)
				zoomIt.OnClick(func() {
					name := strings.TrimSpace(liveImg.Alt)
					if name == "" {
						name = imageName(src)
					}
					e.openImageLightbox("", name, imgCtx.res, imgCtx.origin, src, o)
				})
			} else if isRemote && o.ReloadImage != nil {
				hasViewGroup = true
				reloadIt, _ := menuRow(m.Item(), iconRefreshCW, s.Color{}, i18n.T("重新加载"), "", false, false)
				reloadIt.OnClick(func() {
					o.ReloadImage(src)
				})
			}
			if !e.ReadOnly && hasVisual {
				hasViewGroup = true

				submenu(iconFit, i18n.T("调整大小"), func(m *ui.MenuParts) {
					for _, sz := range []struct {
						label string
						w     float32
					}{
						{i18n.T("原始尺寸"), 0},
						{i18n.T("宽 64px"), 64},
						{i18n.T("宽 120px"), 120},
						{i18n.T("宽 240px"), 240},
						{i18n.T("宽 400px"), 400},
					} {
						checked := false
						if sz.w == 0 {
							checked = liveImg.Width == 0 && liveImg.Height == 0
						} else {
							checked = liveImg.Width == sz.w && liveImg.Height == 0
						}
						it, _ := menuRowOpts(m.Item(), nil, sz.label, bodyMenuRowOpts{checked: checked})
						it.OnClick(func() {
							e.Engine.SetInlineImageSize(imgCtx.at, sz.w, 0)
							e.ready = false
							e.sync()
						})
					}
				})
			}

			// 2. Copy & export.
			absPath := ""
			if imgCtx.res.Local && o.ResolveImagePath != nil {
				absPath = o.ResolveImagePath(src)
			}
			mdText := inlineImageMarkdown(liveImg, imgCtx.link)
			if (hasVisual && (o.CopyImage != nil || o.SaveImageAs != nil)) || src != "" || absPath != "" || mdText != "" {
				if hasViewGroup {
					glassMenuSeparator(pal)
				}
				if hasVisual && o.CopyImage != nil {
					cpImg, _ := menuRow(m.Item(), iconCopy, s.Color{}, i18n.T("复制图片"), "", false, false)
					cpImg.OnClick(func() {
						o.CopyImage(src)
					})
				}
				if src != "" || absPath != "" || mdText != "" {
					submenu(iconLink, i18n.T("复制更多"), func(m *ui.MenuParts) {
						if src != "" {
							it, _ := menuRow(m.Item(), iconLink, s.Color{}, imageCopyLinkLabel(src), "", false, false)
							it.OnClick(func() {
								write(src)
							})
						}
						if absPath != "" {
							it, _ := menuRow(m.Item(), iconFolderOpen, s.Color{}, i18n.T("复制绝对路径"), "", false, false)
							it.OnClick(func() {
								write(absPath)
							})
						}
						if mdText != "" {
							it, _ := menuRow(m.Item(), iconFileCode, s.Color{}, i18n.T("复制 Markdown"), "", false, false)
							it.OnClick(func() {
								write(mdText)
							})
						}
					})
				}
				if hasVisual && o.SaveImageAs != nil {
					saveIt, _ := menuRow(m.Item(), iconDownload, s.Color{}, i18n.T("另存为…"), "", false, false)
					saveIt.OnClick(func() {
						o.SaveImageAs(src)
					})
				}
				if o.CreateCard != nil && src != "" {
					cardIt, _ := menuRow(m.Item(), iconLayers, s.Color{}, i18n.T("创建知识卡片"), "", false, false)
					cardIt.OnClick(func() {
						o.CreateCard("", src, "")
					})
				}
			}

			// 3. Edit & replace.
			canTransform := !e.ReadOnly && o.TransformImage != nil && imgCtx.res.Local && imgCtx.res.Bitmap != nil && len(imgCtx.res.Frames) == 0
			if !e.ReadOnly && (imgCtx.link != "" || canTransform || o.ReplaceInlineImage != nil) {
				glassMenuSeparator(pal)
				if imgCtx.link != "" {
					editLinkIt, _ := menuRow(m.Item(), iconPencil, s.Color{}, i18n.T("编辑链接与说明…"), "", false, false)
					editLinkIt.OnClick(func() {
						e.openLinkSpan(linkSpan{url: imgCtx.link, start: imgCtx.at, end: imgCtx.at + 1})
					})
				}
				if canTransform {
					submenu(iconRotateCw, i18n.T("旋转与翻转"), func(m *ui.MenuParts) {
						{
							it, _ := menuRow(m.Item(), iconRotateCw, s.Color{}, i18n.T("顺时针旋转 90°"), "", false, false)
							it.OnClick(func() {
								o.TransformImage("", imgCtx.at, src, ImageRotateCW)
							})
						}
						{
							it, _ := menuRow(m.Item(), iconRotateCcw, s.Color{}, i18n.T("逆时针旋转 90°"), "", false, false)
							it.OnClick(func() {
								o.TransformImage("", imgCtx.at, src, ImageRotateCCW)
							})
						}
						{
							it, _ := menuRow(m.Item(), iconRefreshCW, s.Color{}, i18n.T("旋转 180°"), "", false, false)
							it.OnClick(func() {
								o.TransformImage("", imgCtx.at, src, ImageRotate180)
							})
						}
						glassMenuSeparator(pal)
						{
							it, _ := menuRow(m.Item(), iconFlipHorizontal, s.Color{}, i18n.T("水平翻转"), "", false, false)
							it.OnClick(func() {
								o.TransformImage("", imgCtx.at, src, ImageFlipH)
							})
						}
						{
							it, _ := menuRow(m.Item(), iconFlipVertical, s.Color{}, i18n.T("垂直翻转"), "", false, false)
							it.OnClick(func() {
								o.TransformImage("", imgCtx.at, src, ImageFlipV)
							})
						}
					})
				}
				if o.ReplaceInlineImage != nil {
					repIt, _ := menuRow(m.Item(), iconImage, s.Color{}, i18n.T("重新选择图片…"), "", false, false)
					repIt.OnClick(func() {
						o.ReplaceInlineImage(imgCtx.at, src)
					})
				}
			}

			// 4. File & cloud actions.
			canUpload := !e.ReadOnly && o.UploadImageToHost != nil && imgCtx.res.Local && !isAbsoluteImageURL(src)
			canDownload := !e.ReadOnly && o.DownloadImageLocal != nil && isRemote
			hasTargetLink := imgCtx.link != "" && o.OpenLink != nil && safeLinkURL(imgCtx.link)
			hasFileGroup := (imgCtx.res.Local && (o.RevealImage != nil || o.OpenImageExternal != nil || canUpload)) ||
				(isRemote && (o.OpenImageExternal != nil || canDownload)) || hasTargetLink
			if hasFileGroup {
				glassMenuSeparator(pal)
				if imgCtx.res.Local {
					if o.RevealImage != nil {
						revIt, _ := menuRow(m.Item(), iconExternalLink, s.Color{}, i18n.T("在文件夹中显示"), "", false, false)
						revIt.OnClick(func() {
							o.RevealImage(src)
						})
					}
					if o.OpenImageExternal != nil {
						openExtIt, _ := menuRow(m.Item(), iconFolderOpen, s.Color{}, i18n.T("用默认应用打开"), "", false, false)
						openExtIt.OnClick(func() {
							o.OpenImageExternal(src)
						})
					}
					if canUpload {
						upIt, _ := menuRow(m.Item(), iconUploadCloud, s.Color{}, i18n.T("上传到图床"), "", false, false)
						upIt.OnClick(func() {
							o.UploadImageToHost("", imgCtx.at, src)
						})
					}
				} else if isRemote {
					if o.OpenImageExternal != nil {
						openBrIt, _ := menuRow(m.Item(), iconGlobe, s.Color{}, i18n.T("在浏览器中打开"), "", false, false)
						openBrIt.OnClick(func() {
							o.OpenImageExternal(src)
						})
					}
					if canDownload {
						dlIt, _ := menuRow(m.Item(), iconDownload, s.Color{}, i18n.T("下载到本地附件"), "", false, false)
						dlIt.OnClick(func() {
							o.DownloadImageLocal("", imgCtx.at, src)
						})
					}
				}
				if hasTargetLink {
					linkIt, _ := menuRow(m.Item(), iconExternalLink, s.Color{}, i18n.T("打开目标链接"), "", false, false)
					linkIt.OnClick(func() {
						o.OpenLink(strings.TrimSpace(imgCtx.link))
					})
				}
			}

			// 5. Delete.
			if !e.ReadOnly {
				glassMenuSeparator(pal)
				delIt, _ := menuRowOpts(m.Item(), iconTrash, i18n.T("删除"), bodyMenuRowOpts{danger: true})
				delIt.OnClick(func() {
					e.Engine.DeleteInlineImage(imgCtx.at)
					e.ready = false
					e.sync()
					e.Focus()
				})
				if imgCtx.res.Local && o.CanTrashImage != nil && o.TrashImageFile != nil && o.CanTrashImage(src) {
					trashIt, _ := menuRowOpts(m.Item(), iconTrash, i18n.T("删除并移至废纸篓"), bodyMenuRowOpts{danger: true})
					trashIt.OnClick(func() {
						if e.Engine.DeleteInlineImage(imgCtx.at) {
							o.TrashImageFile(src)
							e.ready = false
							e.sync()
						}
						e.Focus()
					})
				}
			}
			return
		}

		if e.canInlineFormat() {
			style := e.Engine.CurrentStyle()
			formatTip := func(name, command string) string {
				if command != "" {
					if combo := e.binding(command); combo.Valid() {
						return fmt.Sprintf("%s (%s)", name, combo.Label())
					}
				}
				return name
			}

			// Top quick-formatting icon strip (single compact row, keyboard Left/Right navigable).
			m.Group(func(row ui.Element) {
				row.Label(i18n.T("文本格式")).Style(s.Gap(2)).Style(s.Padding(1, 0)).Style(s.Justify(s.SpaceBetween)).Style(s.Align(s.Center))
				quickBtn := func(key, label, tip string, icon *ui.SVG, active, checkable bool, run func()) {
					var btn ui.Element
					if checkable {
						btn = m.CheckItem(ui.NewSignal(active))
					} else {
						btn = m.Item()
					}
					mainPill.Bind(btn, pal.highlight, contextRowRadius)
					btn.Style(s.Width(27), s.Height(28)).Style(s.Radius(contextRowRadius)).Style(s.Align(s.Center), s.Justify(s.Center)).
						Label(label).Tooltip(tip).Style(s.Cursor(s.CursorPointer))
					icColor := pal.icon
					if active {
						btn.Style(s.Background(pal.quickActiveBg))
						icColor = pal.quickActiveInk
					}
					btn.Children(func() {
						ui.Icon(icon).Style(s.FontSize(15), s.TextColor(icColor), s.When(func() bool { return mainPill.RowActive(btn, false) }, s.TextColor(pal.onHighlight)))
					})
					btn.OnClick(func() {
						run()
					})
				}
				quickBtn("bold", i18n.T("加粗"), formatTip(i18n.T("加粗"), "bold"), iconBold, style.Bold, true, func() {
					e.Wrap("**")
					e.Focus()
				})
				quickBtn("italic", i18n.T("斜体"), formatTip(i18n.T("斜体"), "italic"), iconItalic, style.Italic, true, func() {
					e.Wrap("*")
					e.Focus()
				})
				quickBtn("underline", i18n.T("下划线"), formatTip(i18n.T("下划线"), "underline"), iconUnderline, style.Underline, true, func() {
					e.Wrap("_")
					e.Focus()
				})
				quickBtn("strike", i18n.T("删除线"), formatTip(i18n.T("删除线"), "strike"), iconStrike, style.Strike, true, func() {
					e.Wrap("~~")
					e.Focus()
				})
				quickBtn("code", i18n.T("行内代码"), formatTip(i18n.T("行内代码"), "code"), iconCode, style.Code, true, func() {
					e.Wrap("`")
					e.Focus()
				})
				quickBtn("highlight", i18n.T("高亮"), formatTip(i18n.T("高亮"), "highlight"), iconHighlighter, style.Highlight != "", true, func() {
					e.Wrap("==")
					e.Focus()
				})
				quickBtn("link", i18n.T("添加链接"), i18n.T("添加链接"), iconLink, style.Link != "", true, func() {
					e.EditLink()
				})
				quickBtn("clear", i18n.T("清除样式"), formatTip(i18n.T("清除样式"), "clear-format"), iconRemoveFormatting, false, false, func() {
					e.ClearFormatting()
				})
			})
			glassMenuSeparator(pal)
		}

		if e.onCommentSelection != nil && e.CanCommentSelection() {
			commentRow, _ := menuRow(m.Item(), iconMessageSquareText, s.Color{}, i18n.T("添加批注"), (Combo{Mods: ui.Cmd | ui.Alt, Key: ui.KeyC}).Label(), false, false)
			commentRow.OnClick(func() {
				e.TriggerCommentSelection()
			})
			glassMenuSeparator(pal)
		}

		// Clipboard actions.
		if !e.ReadOnly {
			cut, _ := menuRow(m.Item(), iconScissors, s.Color{}, i18n.T("剪切"), (Combo{Mods: ui.Cmd, Key: ui.KeyX}).Label(), !hasSelection, false)
			cut.OnClick(func() {
				e.command("cut", read, write)
				e.Focus()
			})
		}
		copyItem, _ := menuRow(m.Item(), iconCopy, s.Color{}, i18n.T("复制"), (Combo{Mods: ui.Cmd, Key: ui.KeyC}).Label(), !hasSelection, false)
		copyItem.OnClick(func() {
			e.command("copy", read, write)
			e.Focus()
		})
		copyPlainKey := ""
		if combo := e.binding("copy-plain"); combo.Valid() {
			copyPlainKey = combo.Label()
		}
		copyPlainItem, _ := menuRow(m.Item(), iconFileDoc, s.Color{}, i18n.T("复制为纯文本"), copyPlainKey, !hasSelection, false)
		copyPlainItem.OnClick(func() {
			e.command("copyPlain", read, write)
			e.Focus()
		})
		if !e.ReadOnly {
			paste, _ := menuRow(m.Item(), iconClipboard, s.Color{}, i18n.T("粘贴"), (Combo{Mods: ui.Cmd, Key: ui.KeyV}).Label(), false, false)
			paste.OnClick(func() {
				e.command("paste", read, write)
				e.Focus()
			})
			pastePlain, _ := menuRow(m.Item(), iconClipboardType, s.Color{}, i18n.T("粘贴为纯文本"), (Combo{Mods: ui.Cmd | ui.Shift, Key: ui.KeyV}).Label(), false, false)
			pastePlain.OnClick(func() {
				e.command("pasteAndMatchStyle", read, write)
				e.Focus()
			})
		}

		if !e.ReadOnly && len(e.blocks.ids) == 0 {
			var codeBlock *document.Block
			if e.contextCodeID != "" {
				codeBlock = e.blockByID(e.contextCodeID)
			}
			if codeBlock == nil {
				codeBlock = e.Engine.LeafAt(e.Caret).Block
			}
			if isNormalCodeBlock(codeBlock) {
				glassMenuSeparator(pal)
				disabled := !CanFormatCodeLanguage(codeBlock.Language) || strings.TrimSpace(codeBlock.Text()) == ""
				fmtItem, _ := menuRow(m.Item(), iconSparkles, s.Color{}, i18n.T("格式化代码"), "", disabled, false)
				codeID := codeBlock.ID
				fmtItem.OnClick(func() {
					e.FormatCodeBlock(codeID)
					e.Focus()
				})
			}
		}

		if o.CreateCard != nil {
			glassMenuSeparator(pal)
			cardItem, _ := menuRow(m.Item(), iconLayers, s.Color{}, i18n.T("创建知识卡片"), "", false, false)
			cardItem.OnClick(func() {
				body, blockID := e.CardSelectionMarkdown()
				o.CreateCard(body, "", blockID)
			})
		}

		if o.OnAskAssistant != nil {
			glassMenuSeparator(pal)
			selText := e.SelectedText()

			if strings.TrimSpace(selText) != "" {
				submenu(iconLaser, i18n.T("交给助手"), func(m *ui.MenuParts) {
					addAssist := func(action, label string, icon *ui.SVG) {
						it, _ := menuRow(m.Item(), icon, s.Color{}, label, "", false, false)
						it.OnClick(func() {
							o.OnAskAssistant(action, selText)
						})
					}
					addAssist("polish", i18n.T("润色选区"), iconLaser)
					addAssist("rewrite", i18n.T("改写表达"), iconPencil)
					addAssist("translate", i18n.T("翻译选区"), iconGlobe)
					addAssist("summarize", i18n.T("总结选区"), iconFileDoc)
					glassMenuSeparator(pal)
					addAssist("ask", i18n.T("向助手提问…"), iconMessageCircle)

				})
			} else {
				askItem, _ := menuRow(m.Item(), iconLaser, s.Color{}, i18n.T("向助手提问…"), "", false, false)
				askItem.OnClick(func() {
					o.OnAskAssistant("ask", "")
				})
			}
		}

		pluginMenuFn := o.PluginMenuItems
		if e.mount != nil && e.mount.options.PluginMenuItems != nil {
			pluginMenuFn = e.mount.options.PluginMenuItems
		}
		if pluginMenuFn != nil {
			if pluginItems := pluginMenuFn(e.Anchor != e.Caret); len(pluginItems) > 0 {
				glassMenuSeparator(pal)
				submenu(iconPlugins, i18n.T("插件"), func(m *ui.MenuParts) {
					for i, item := range pluginItems {
						if i > 0 && item.Group != pluginItems[i-1].Group {
							glassMenuSeparator(pal)
						}
						it, _ := menuRow(m.Item(), nil, s.Color{}, item.Label, "", false, false)
						run := item.Run
						it.OnClick(func() {
							if run != nil {
								run()
							}
						})
					}
				})
			}
		}

		if bmTarget != nil || !e.ReadOnly {
			glassMenuSeparator(pal)

			// Bookmark toggle for the target block (also available on locked read-only pages).
			if bmTarget != nil {
				bmIcon := iconBookmark
				bmColor := s.Color{}
				bmLabel := i18n.T("添加书签")
				if bmMarked {
					bmIcon = iconBookmarkFilled
					bmColor = pal.accent
					bmLabel = i18n.T("移除书签")
				}
				bm, _ := menuRow(m.Item(), bmIcon, bmColor, bmLabel, e.bookmarks.key, false, false)
				bm.OnClick(func() {
					e.bookmarks.toggle(bmTarget.ID)
					e.Focus()
				})
			}

			if !e.ReadOnly {
				// Inline circular block background color swatches (KeepOpen for live glass preview).
				if bgSupported {
					m.Group(func(row ui.Element) {
						row.Label(i18n.T("块背景色")).Style(s.Padding(4, 6)).Style(s.Justify(s.SpaceBetween)).Style(s.Align(s.Center))
						selectedName := ui.NewSignal(currentBg)
						for _, name := range contextBgSwatches {
							label := i18n.T("清除背景")
							if name != "" {
								label = i18n.T("块背景色：") + ColorName(name, true)
							}

							dot := m.RadioItem(selectedName, name).KeepOpen().Style(s.Width(24), s.Height(24)).Style(s.Radius(12)).Style(s.Align(s.Center), s.Justify(s.Center)).
								Label(label).Tooltip(strings.TrimPrefix(label, i18n.T("块背景色："))).Style(s.Cursor(s.CursorPointer))
							fill, checkInk, border := glassSwatchDotColor(name, pal, e.page)
							dot.Style(s.Focused(s.BorderWidth(1.5), s.BorderColor(pal.accent)))
							dot.Style(s.When(func() bool { return selectedName.Get() == name }, s.BorderWidth(1.5), s.BorderColor(pal.ringColor)))
							dot.Children(func() {
								circle := ui.Box().Style(s.Width(18), s.Height(18)).Style(s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Background(fill), s.BorderWidth(0.75), s.BorderColor(border))
								circle.Children(func() {
									ui.Show(func() bool { return selectedName.Get() == name }, func() {
										ui.Icon(iconCheck).Style(s.FontSize(11), s.TextColor(checkInk))
									})
								})
							})
							dot.OnClick(func() {
								if len(blockIDs) > 0 {
									e.Engine.SetBlocksBackground(blockIDs, name)
								} else if bgBlockID != "" {
									e.Engine.SetBlockBackground(bgBlockID, name)
								}
								e.sync()
							})
						}
					})
				}

				// Insert submenu with softly tinted Lucide icons.
				submenu(iconSquarePlus, i18n.T("插入元素"), func(m *ui.MenuParts) {
					addInsert := func(label, mdHint string, icon *ui.SVG, tintName string, run func()) {
						it, _ := menuRow(m.Item(), icon, e.tint(tintName), label, "", false, false)
						if mdHint != "" {
							it.Tooltip(label + "\n" + i18n.T("Markdown：") + i18n.T(mdHint))
						}
						it.OnClick(func() {
							if len(blockIDs) > 0 {
								e.Engine.FocusBlock(blockIDs[len(blockIDs)-1])
								e.clearBlocks()
							}
							run()
							e.RequestFocus, e.reveal = true, true
							e.sync()
						})
					}
					addInsert(i18n.T("表格"), "", iconTable, "teal", func() {
						e.Engine.Insert(document.Table(3, 3))
					})
					addInsert(i18n.T("代码块"), "``` 空格", iconCodeBlock, "green", func() {
						e.Engine.Insert(document.NewBlock("code", ""))
					})
					addInsert(i18n.T("公式"), "$$", iconSigma, "teal", func() {
						e.Engine.Insert(document.NewBlock("math", ""))
					})
					addInsert(i18n.T("高亮块"), "", iconBulb, "orange", func() {
						e.Engine.Insert(document.NewBlock("callout", ""))
					})
					addInsert(i18n.T("引用"), "> 空格", iconQuote, "blue", func() {
						e.Engine.Insert(document.NewBlock("quote", ""))
					})
					addInsert(i18n.T("分隔线"), "---", iconRule, "orange", func() {
						e.Engine.Insert(document.NewBlock("rule", ""))
					})
					if e.attach != nil {
						addInsert(i18n.T("图片"), "", iconImage, "yellow", func() {
							e.attach()
						})
					}

				})
			}
		}

		glassMenuSeparator(pal)

		selectAll, _ := menuRow(m.Item(), iconSelectAll, s.Color{}, i18n.T("全选"), (Combo{Mods: ui.Cmd, Key: ui.KeyA}).Label(), noContent, false)
		selectAll.OnClick(func() {
			if len(e.blocks.ids) > 0 {
				e.SelectAllBlocks()
			} else {
				e.SetSelection(0, e.Len())
				e.vertical = false
			}
			e.Focus()
		})
	}, ui.Placement{Side: ui.SideRight})
}
