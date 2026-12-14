package editor

import (
	"maps"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TagPaletteSize is the number of harmonious badge slots derived from a space's theme.
const TagPaletteSize = 6

// TagBadge holds the three @uiarc/badge layers (soft surface tint, deepened/pastel
// foreground label, and leading dot mark) plus its hover fill.
type TagBadge struct {
	Fill, HoverFill, Text, Dot s.Color
}

// Page holds the colors of the page beyond ui.Theme. The page's look and
// metrics follow a Feishu-style theme. ArcMD's app passes them from internal/app/theme.go; a zero Page is derived from the
// ui.Theme, so tests and other hosts need none.
type Page struct {
	// Marker colors list bullets, numbers and a done task's check.
	Marker s.Color
	// Caption is secondary text: quotes, line numbers, labels.
	Caption s.Color
	// Placeholder is the hint of an empty block.
	Placeholder s.Color
	// TaskBorder outlines an open task's box; TaskDone is a done task's text.
	TaskBorder, TaskDone s.Color
	QuoteBar             s.Color
	Rule                 s.Color
	// Code blocks: fill, outline, text, and the outline under the pointer.
	CodeFill, CodeBorder, CodeText, CodeHover s.Color
	// Inline code.
	InlineFill, InlineText s.Color
	TableLine, TableHeader s.Color
	// Hover is the fill of a small control under the pointer; TurnActive
	// marks a menu's current choice.
	Hover, TurnActive s.Color
	// Table bars: at rest, under the pointer, selected; the selected
	// line's cells; and the red of a delete about to happen.
	BarFill, BarHover, BarSelected, CellSelected s.Color
	Danger, DangerCell                           s.Color
	// FindMatch marks a find match; FindCurrent the current one.
	FindMatch, FindCurrent s.Color
	// Comment holds Plate-style inline comment highlight and margin badge tokens.
	Comment CommentStyle
	// OnMarker is drawn on Marker, as a pin's plus.
	OnMarker s.Color
	// Popover is the fill of menus and floating bars.
	Popover s.Color
	// MenuAccent fills the highlighted row of every menu, so menus on the
	// page match the host's menus; zero is Marker. White text must read
	// on it. It does not change the layout, so samePage leaves it out.
	MenuAccent s.Color
	// Tints color the slash menu's row icons by block family: blue,
	// indigo, green, orange, teal, yellow, wathet.
	Tints map[string]s.Color
	// TextColors and Highlights show the names of document.TextColors and
	// document.TextHighlights.
	TextColors, Highlights map[string]s.Color
	// CellFills show the names of a cell's Background.
	CellFills map[string]s.Color
	// TagFill is the fill behind a #tag; Tags holds the space-harmonized badge slots.
	TagFill s.Color
	Tags    [TagPaletteSize]TagBadge
	// Scrim is the fill behind words over a picture, as the cover's hint
	// while it is repositioned, and OnScrim their color.
	Scrim, OnScrim s.Color
	ImageShadow    s.Color
	// MathBorder outlines formula blocks; MathShadow belongs to the source panel.
	MathBorder, MathShadow s.Color
	// Covers are the two colors, top-left to bottom-right, of each of
	// document.CoverGradients.
	Covers     map[string][2]s.Color
	CodeCard   CodeCardStyle
	Tokens     CodeTokens
	Callouts   map[string]Callout
	Whiteboard WhiteboardStyle

	// Typography, table alignment and custom color tokens from style.json.
	BoldWeight        int
	HeadingWeight     int
	TableAlign        string
	TableHeaderAlign  string
	TableHeaderWeight int
	HeadingText       s.Color
	BoldText          s.Color
	TableHeaderText   s.Color
	TableStripe       s.Color
	HighlightDefault  s.Color
	InlineTexFill     s.Color
	TexBlockFill      s.Color
}

// WhiteboardStyle holds the Excalidraw-inspired light/dark adaptive design
// tokens for standalone and embedded hand-drawn whiteboards.
type WhiteboardStyle struct {
	Canvas       s.Color
	Grid         s.Color
	IslandFill   s.Color
	IslandBorder s.Color
	IslandShadow s.Color
	ActiveFill   s.Color
	ActiveInk    s.Color
	Selection    s.Color
	HandleFill   s.Color
	Guide        s.Color
	NoteFill     s.Color
	NoteBorder   s.Color
	FrameStroke  s.Color
	FrameLabel   s.Color
	Strokes      map[string]s.Color
	Fills        map[string]s.Color
}

// CodeCardStyle holds the ray.so-inspired window card, header chrome, dot,
// pill, and gutter design tokens for code blocks.
type CodeCardStyle struct {
	Shadow         s.Color // Soft outer elevation shadow (1px Y offset)
	InnerRim       s.Color // 1px crisp inner top/perimeter glass highlight
	BorderHover    s.Color // Tactile card border lift on hover (replaces loud full-blue border)
	HeaderFill     s.Color // Dedicated window header bar background
	HeaderDivider  s.Color // 1px bottom hairline divider under header bar
	HeaderInk      s.Color // Header language pill & control text at rest
	HeaderMuted    s.Color // Fold chevron, line-count badge & folded 1-line preview muted ink
	PillFill       s.Color // Subtle pill fill at rest
	PillHover      s.Color // Header/footer pill hover fill
	ActivePillFill s.Color // Active toggle pill fill (e.g. Wrap ON)
	ActivePillInk  s.Color // Active toggle pill text/icon ink
	BadgeFill      s.Color // Folded "N 行" pill badge fill
	CopiedFill     s.Color // "已复制" feedback pill fill
	CopiedInk      s.Color // "已复制" checkmark & label ink
	DotRest        s.Color // Monochrome traffic-light dot fill at rest
	DotClose       s.Color // Hover macOS coral (#FF5F56)
	DotMinimize    s.Color // Hover macOS amber (#FFBD2E)
	DotExpand      s.Color // Hover macOS emerald (#27C93F)
	DotRim         s.Color // 1px subtle border on traffic-light dots
	LineNumber     s.Color // Right-aligned gutter line-number ink
	PreviewHover   s.Color // Subtle hover fill on folded preview strip
}

// CodeTokens color the tokens of a code block.
type CodeTokens struct {
	Comment, Keyword, String, Number, Type, Function s.Color
	Constant, Decorator, Operator                    s.Color
}

// Callout is the look of a callout's tone.
type Callout struct {
	Fill, Border, Icon s.Color
}

// CommentStyle holds the Plate-inspired highlight, underline, and block-end
// badge tokens for inline comments.
type CommentStyle struct {
	Fill, Underline             s.Color
	ActiveFill, ActiveUnderline s.Color
	OverlapFill, OverlapActive  s.Color
	DraftFill, DraftUnderline   s.Color
	ResolvedFill, ResolvedLine  s.Color
	BadgeFill, BadgeHover       s.Color
	BadgeActive, BadgeInk       s.Color
	BadgeActiveInk              s.Color
}

// pageOf fills a Page from the theme where the host left it empty.
func pageOf(p Page, t *ui.Theme) Page {
	zero := s.Color{}
	set := func(c *s.Color, v s.Color) {
		if *c == zero {
			*c = v
		}
	}
	set(&p.Marker, t.Accent)
	set(&p.Caption, t.TextMuted)
	set(&p.Placeholder, t.TextMuted.Alpha(.7))
	set(&p.TaskBorder, t.Text.Alpha(.35))
	set(&p.TaskDone, t.TextMuted)
	set(&p.QuoteBar, t.Border)
	set(&p.Rule, t.Border)
	set(&p.CodeFill, t.Surface)
	set(&p.CodeBorder, t.Border)
	set(&p.CodeText, t.Text)
	set(&p.CodeHover, t.Accent)
	set(&p.InlineFill, t.Text.Alpha(.06))
	set(&p.InlineText, t.Text)
	set(&p.TableLine, t.Border)
	set(&p.TableHeader, t.Surface)
	set(&p.Hover, t.Text.Alpha(.06))
	set(&p.ImageShadow, t.Text.Alpha(.08))
	set(&p.MathBorder, t.Border)
	set(&p.MathShadow, t.Text.Alpha(.12))
	set(&p.TurnActive, t.Accent.Alpha(.14))
	set(&p.Popover, t.Background)
	set(&p.BarFill, t.Text.Alpha(.06))
	set(&p.BarHover, t.Text.Alpha(.14))
	set(&p.BarSelected, t.Accent.Alpha(.35))
	set(&p.CellSelected, t.Accent.Alpha(.1))
	set(&p.Danger, t.Danger)
	set(&p.DangerCell, t.Danger.Alpha(.08))
	set(&p.OnMarker, t.Background)
	set(&p.FindMatch, t.Warning.Alpha(.25))
	set(&p.FindCurrent, t.Warning.Alpha(.6))
	if t.Dark {
		amber := s.Hex("#FBBF24")
		set(&p.Comment.Fill, amber.Alpha(.14))
		set(&p.Comment.Underline, amber.Alpha(.45))
		set(&p.Comment.ActiveFill, amber.Alpha(.26))
		set(&p.Comment.ActiveUnderline, amber.Alpha(.95))
		set(&p.Comment.OverlapFill, amber.Alpha(.24))
		set(&p.Comment.OverlapActive, amber.Alpha(.38))
		set(&p.Comment.DraftFill, amber.Alpha(.24))
		set(&p.Comment.DraftUnderline, amber.Alpha(.90))
		set(&p.Comment.ResolvedFill, t.Text.Alpha(.07))
		set(&p.Comment.ResolvedLine, t.Text.Alpha(.20))
		set(&p.Comment.BadgeFill, t.Text.Alpha(.08))
		set(&p.Comment.BadgeHover, t.Text.Alpha(.14))
		set(&p.Comment.BadgeActive, amber.Alpha(.20))
		set(&p.Comment.BadgeInk, t.Text.Alpha(.62))
		set(&p.Comment.BadgeActiveInk, s.Hex("#FCD34D"))
	} else {
		amber := s.Hex("#F59E0B")
		amberLine := s.Hex("#D97706")
		set(&p.Comment.Fill, amber.Alpha(.13))
		set(&p.Comment.Underline, amberLine.Alpha(.42))
		set(&p.Comment.ActiveFill, amber.Alpha(.25))
		set(&p.Comment.ActiveUnderline, amberLine.Alpha(.92))
		set(&p.Comment.OverlapFill, amber.Alpha(.24))
		set(&p.Comment.OverlapActive, amber.Alpha(.36))
		set(&p.Comment.DraftFill, amber.Alpha(.22))
		set(&p.Comment.DraftUnderline, amberLine.Alpha(.85))
		set(&p.Comment.ResolvedFill, t.Text.Alpha(.06))
		set(&p.Comment.ResolvedLine, t.Text.Alpha(.18))
		set(&p.Comment.BadgeFill, t.Text.Alpha(.05))
		set(&p.Comment.BadgeHover, t.Text.Alpha(.10))
		set(&p.Comment.BadgeActive, amber.Alpha(.16))
		set(&p.Comment.BadgeInk, t.Text.Alpha(.55))
		set(&p.Comment.BadgeActiveInk, s.Hex("#B45309"))
	}
	set(&p.TagFill, t.Accent.Alpha(.1))
	if p.Tags == ([TagPaletteSize]TagBadge{}) {
		fb := TagBadge{Fill: p.TagFill, HoverFill: t.Accent.Alpha(.16), Text: t.Accent, Dot: t.Accent}
		for i := range p.Tags {
			p.Tags[i] = fb
		}
	}
	set(&p.Scrim, s.RGBA(0, 0, 0, .45))
	set(&p.OnScrim, s.RGBA(255, 255, 255, 1))
	if p.Covers == nil {
		p.Covers = map[string][2]s.Color{}
		for i, name := range document.CoverGradients {
			p.Covers[name] = [2]s.Color{t.Accent.Alpha(.2 + .1*float32(i%3)), t.Accent.Alpha(.5)}
		}
	}
	set(&p.Tokens.Comment, t.TextMuted)
	set(&p.Tokens.Keyword, t.Danger)
	set(&p.Tokens.String, t.Success)
	set(&p.Tokens.Number, t.Warning)
	set(&p.Tokens.Type, t.Accent)
	set(&p.Tokens.Function, t.Accent.Mix(t.Danger, 0.35))
	set(&p.Tokens.Constant, t.Warning.Mix(t.Danger, 0.35))
	set(&p.Tokens.Decorator, t.Danger.Mix(t.Accent, 0.45))
	set(&p.Tokens.Operator, t.TextMuted.Mix(t.Text, 0.45))

	cc := &p.CodeCard
	if t.Dark {
		set(&cc.Shadow, s.RGBA(0, 0, 0, .26))
		set(&cc.InnerRim, s.RGBA(255, 255, 255, .06))
		set(&cc.BorderHover, p.CodeBorder.Mix(s.RGBA(255, 255, 255, 1), .18))
		set(&cc.HeaderFill, p.CodeFill.Mix(s.RGBA(255, 255, 255, 1), .035))
		set(&cc.HeaderDivider, p.CodeBorder)
		set(&cc.HeaderInk, p.CodeText.Alpha(.84))
		set(&cc.HeaderMuted, p.CodeText.Alpha(.58))
		set(&cc.PillFill, s.RGBA(255, 255, 255, .04))
		set(&cc.PillHover, s.RGBA(255, 255, 255, .08))
		set(&cc.ActivePillFill, t.Accent.Alpha(.18))
		set(&cc.ActivePillInk, t.Accent)
		set(&cc.BadgeFill, s.RGBA(255, 255, 255, .07))
		set(&cc.CopiedFill, t.Success.Alpha(.16))
		set(&cc.CopiedInk, t.Success)
		set(&cc.DotRest, p.CodeBorder.Mix(s.RGBA(255, 255, 255, 1), .12))
		set(&cc.DotRim, s.RGBA(255, 255, 255, .10))
		set(&cc.LineNumber, p.CodeText.Alpha(.38))
		set(&cc.PreviewHover, s.RGBA(255, 255, 255, .04))
	} else {
		set(&cc.Shadow, s.RGBA(0, 0, 0, .05))
		set(&cc.InnerRim, s.RGBA(255, 255, 255, .80))
		set(&cc.BorderHover, p.CodeBorder.Mix(p.CodeText, .22))
		set(&cc.HeaderFill, p.CodeFill.Mix(s.RGBA(0, 0, 0, 1), .032))
		set(&cc.HeaderDivider, p.CodeBorder)
		set(&cc.HeaderInk, p.CodeText.Alpha(.78))
		set(&cc.HeaderMuted, p.CodeText.Alpha(.55))
		set(&cc.PillFill, p.CodeText.Alpha(.035))
		set(&cc.PillHover, p.CodeText.Alpha(.07))
		set(&cc.ActivePillFill, t.Accent.Alpha(.12))
		set(&cc.ActivePillInk, t.Accent)
		set(&cc.BadgeFill, p.CodeText.Alpha(.055))
		set(&cc.CopiedFill, t.Success.Alpha(.12))
		set(&cc.CopiedInk, t.Success)
		set(&cc.DotRest, p.CodeBorder.Mix(p.CodeText, .14))
		set(&cc.DotRim, s.RGBA(0, 0, 0, .08))
		set(&cc.LineNumber, p.CodeText.Alpha(.42))
		set(&cc.PreviewHover, p.CodeText.Alpha(.035))
	}
	set(&cc.DotClose, t.Danger)
	set(&cc.DotMinimize, t.Warning)
	set(&cc.DotExpand, t.Success)
	if p.TextColors == nil {
		p.TextColors = map[string]s.Color{"gray": t.TextMuted, "red": t.Danger, "orange": t.Warning, "yellow": t.Warning, "green": t.Success, "blue": t.Accent, "purple": t.Accent}
	}
	if p.Highlights == nil {
		p.Highlights = map[string]s.Color{}
		for name, c := range p.TextColors {
			p.Highlights["light-"+name] = c.Alpha(.15)
			p.Highlights[name] = c.Alpha(.35)
		}
		p.Highlights["medium-gray"] = t.TextMuted.Alpha(.25)
		if p.HighlightDefault != zero {
			p.Highlights["light-yellow"] = p.HighlightDefault
		}
	} else if p.HighlightDefault != zero {
		if _, ok := p.Highlights["light-yellow"]; !ok {
			p.Highlights["light-yellow"] = p.HighlightDefault
		}
	}
	if p.CellFills == nil {
		p.CellFills = map[string]s.Color{}
		for name, c := range p.Highlights {
			p.CellFills[name] = c.Alpha(.5)
		}
	}
	if p.Callouts == nil {
		p.Callouts = map[string]Callout{}
	}
	for _, tone := range []string{"", "green", "purple", "yellow", "red"} {
		if _, ok := p.Callouts[tone]; !ok {
			hue := map[string]s.Color{"": t.Accent, "green": t.Success, "purple": t.Accent, "yellow": t.Warning, "red": t.Danger}[tone]
			p.Callouts[tone] = Callout{Fill: hue.Alpha(.08), Border: hue.Alpha(.25), Icon: hue}
		}
	}
	wb := &p.Whiteboard
	set(&wb.Canvas, t.Background)
	set(&wb.Grid, t.Text.Alpha(.09))
	set(&wb.IslandFill, p.Popover)
	set(&wb.IslandBorder, p.MathBorder)
	set(&wb.IslandShadow, p.MathShadow)
	set(&wb.ActiveFill, t.Accent.Alpha(.14))
	set(&wb.ActiveInk, t.Accent)
	set(&wb.Selection, t.Accent)
	set(&wb.HandleFill, t.Background)
	set(&wb.Guide, t.Danger)
	set(&wb.NoteFill, p.Callouts["yellow"].Fill)
	set(&wb.NoteBorder, p.Callouts["yellow"].Border)
	set(&wb.FrameStroke, t.Border)
	set(&wb.FrameLabel, p.Caption)
	if wb.Strokes == nil {
		wb.Strokes = map[string]s.Color{
			"ink":    t.Text,
			"gray":   t.TextMuted,
			"red":    p.TextColors["red"],
			"orange": p.TextColors["orange"],
			"green":  p.TextColors["green"],
			"blue":   p.TextColors["blue"],
			"purple": p.TextColors["purple"],
		}
	}
	if wb.Fills == nil {
		wb.Fills = map[string]s.Color{
			"ink":    t.Text.Alpha(.14),
			"gray":   t.TextMuted.Alpha(.22),
			"red":    p.Highlights["light-red"],
			"orange": p.Highlights["light-orange"],
			"green":  p.Highlights["light-green"],
			"blue":   p.Highlights["light-blue"],
			"purple": p.Highlights["light-purple"],
		}
	}
	return p
}

func samePage(a, b Page) bool {
	return a.Marker == b.Marker &&
		a.Caption == b.Caption &&
		a.Placeholder == b.Placeholder &&
		a.TaskBorder == b.TaskBorder &&
		a.TaskDone == b.TaskDone &&
		a.QuoteBar == b.QuoteBar &&
		a.Rule == b.Rule &&
		a.CodeFill == b.CodeFill &&
		a.CodeBorder == b.CodeBorder &&
		a.CodeText == b.CodeText &&
		a.CodeHover == b.CodeHover &&
		a.InlineFill == b.InlineFill &&
		a.InlineText == b.InlineText &&
		a.TableLine == b.TableLine &&
		a.TableHeader == b.TableHeader &&
		a.Hover == b.Hover &&
		a.TurnActive == b.TurnActive &&
		a.BarFill == b.BarFill &&
		a.BarHover == b.BarHover &&
		a.BarSelected == b.BarSelected &&
		a.CellSelected == b.CellSelected &&
		a.Danger == b.Danger &&
		a.DangerCell == b.DangerCell &&
		a.FindMatch == b.FindMatch &&
		a.FindCurrent == b.FindCurrent &&
		a.OnMarker == b.OnMarker &&
		a.Popover == b.Popover &&
		a.TagFill == b.TagFill &&
		a.Tags == b.Tags &&
		a.Scrim == b.Scrim &&
		a.OnScrim == b.OnScrim &&
		a.ImageShadow == b.ImageShadow &&
		a.MathBorder == b.MathBorder &&
		a.MathShadow == b.MathShadow &&
		a.InlineTexFill == b.InlineTexFill &&
		a.TexBlockFill == b.TexBlockFill &&
		a.BoldWeight == b.BoldWeight &&
		a.HeadingWeight == b.HeadingWeight &&
		a.TableAlign == b.TableAlign &&
		a.TableHeaderAlign == b.TableHeaderAlign &&
		a.TableHeaderWeight == b.TableHeaderWeight &&
		a.HeadingText == b.HeadingText &&
		a.BoldText == b.BoldText &&
		a.TableHeaderText == b.TableHeaderText &&
		a.TableStripe == b.TableStripe &&
		a.HighlightDefault == b.HighlightDefault &&
		a.CodeCard == b.CodeCard &&
		a.Tokens == b.Tokens &&
		maps.Equal(a.Tints, b.Tints) &&
		maps.Equal(a.TextColors, b.TextColors) &&
		maps.Equal(a.Highlights, b.Highlights) &&
		maps.Equal(a.CellFills, b.CellFills) &&
		maps.Equal(a.Covers, b.Covers) &&
		maps.Equal(a.Callouts, b.Callouts) &&
		sameWhiteboardStyle(a.Whiteboard, b.Whiteboard)
}

func sameWhiteboardStyle(a, b WhiteboardStyle) bool {
	return a.Canvas == b.Canvas &&
		a.Grid == b.Grid &&
		a.IslandFill == b.IslandFill &&
		a.IslandBorder == b.IslandBorder &&
		a.IslandShadow == b.IslandShadow &&
		a.ActiveFill == b.ActiveFill &&
		a.ActiveInk == b.ActiveInk &&
		a.Selection == b.Selection &&
		a.HandleFill == b.HandleFill &&
		a.Guide == b.Guide &&
		a.NoteFill == b.NoteFill &&
		a.NoteBorder == b.NoteBorder &&
		a.FrameStroke == b.FrameStroke &&
		a.FrameLabel == b.FrameLabel &&
		maps.Equal(a.Strokes, b.Strokes) &&
		maps.Equal(a.Fills, b.Fills)
}

// TagBadge returns the badge palette entry for tag name, falling back to the
// theme accent when Tags was left unset.
func (p Page) TagBadge(name string, t *ui.Theme) TagBadge {
	b := p.Tags[wiki.TagSlot(name, TagPaletteSize)]
	if b != (TagBadge{}) {
		return b
	}
	fill := p.TagFill
	if fill == (s.Color{}) && t != nil {
		fill = t.Accent.Alpha(.1)
	}
	var acc s.Color
	if t != nil {
		acc = t.Accent
	}
	return TagBadge{Fill: fill, HoverFill: acc.Alpha(.16), Text: acc, Dot: acc}
}

func clonePage(p Page) Page {
	p.Tints = maps.Clone(p.Tints)
	p.TextColors = maps.Clone(p.TextColors)
	p.Highlights = maps.Clone(p.Highlights)
	p.CellFills = maps.Clone(p.CellFills)
	p.Covers = maps.Clone(p.Covers)
	p.Callouts = maps.Clone(p.Callouts)
	p.Whiteboard.Strokes = maps.Clone(p.Whiteboard.Strokes)
	p.Whiteboard.Fills = maps.Clone(p.Whiteboard.Fills)
	return p
}

func (e *Editor) boldWeight() int {
	if e.page.BoldWeight > 0 {
		return e.page.BoldWeight
	}
	return 600
}

// HeadingFontWeight defaults to the regular face across scripts. A medium weight
// can resolve to semibold for Latin and regular for the CJK fallback font.
func (p *Page) HeadingFontWeight() int {
	if p.HeadingWeight > 0 {
		return p.HeadingWeight
	}
	return 400
}

func (e *Editor) tableHeaderWeight() int {
	if e.page.TableHeaderWeight > 0 {
		return e.page.TableHeaderWeight
	}
	return 500
}

func (e *Editor) effectiveBlockAlign(b *document.Block, header bool) string {
	if b.Align != "" {
		return b.Align
	}
	if b.Kind == "cell" {
		if header && e.page.TableHeaderAlign != "" {
			return e.page.TableHeaderAlign
		}
		if e.page.TableAlign != "" {
			return e.page.TableAlign
		}
	}
	return ""
}
