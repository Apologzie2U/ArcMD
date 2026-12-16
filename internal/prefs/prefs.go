// Package prefs keeps ArcMD's preferences beyond the spaces: how focus
// mode writes and the keyboard shortcuts rebound, in prefs.json beside
// spaces.json. The package has no dependency on the window.
package prefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Ciao1019/ArcMD/internal/fsutil"
)

// CurrentVersion is the version of prefs.json this ArcMD writes.
const CurrentVersion = 1

// Page zoom bounds and discrete keyboard/menu step (10%).
const (
	MinPageZoom     float32 = 0.50
	MaxPageZoom     float32 = 2.00
	DefaultPageZoom float32 = 1.00
	PageZoomStep    float32 = 0.10
)

// Outline panel width bounds and default in DIPs; 0 in prefs.json means DefaultOutlineWidth.
const (
	MinOutlineWidth     float32 = 160
	MaxOutlineWidth     float32 = 400
	DefaultOutlineWidth float32 = 248
)

// Assistant reading sizes are in DIPs, independent of the document and its zoom.
const (
	MinAssistantFontSize     float32 = 12
	DefaultAssistantFontSize float32 = 14
	MaxAssistantFontSize     float32 = 28
)

// Assistant panel width bounds and default in DIPs; 0 in prefs.json means DefaultAssistantWidth.
const (
	MinAssistantWidth     float32 = 300
	MaxAssistantWidth     float32 = 720
	DefaultAssistantWidth float32 = 380
)

// File sidebar width bounds and default in DIPs; 0 in prefs.json means
// DefaultSidebarWidth, the Zen-aligned 230.
const (
	MinSidebarWidth     float32 = 180
	MaxSidebarWidth     float32 = 480
	DefaultSidebarWidth float32 = 230
)

// AssistantScrollMode controls how the assistant conversation responds to a
// newly sent question and streamed replies. The zero preference is smart.
type AssistantScrollMode string

const (
	AssistantScrollSmart  AssistantScrollMode = "smart"
	AssistantScrollAlways AssistantScrollMode = "always"
	AssistantScrollManual AssistantScrollMode = "manual"
)

// Prefs are the preferences.
type Prefs struct {
	Version             int                 `json:"version"`
	FontSize            float32             `json:"fontSize,omitempty"`
	AssistantFontSize   float32             `json:"assistantFontSize,omitempty"`
	AssistantScrollMode AssistantScrollMode `json:"assistantScrollMode,omitempty"`
	LineHeight          float32             `json:"lineHeight,omitempty"`
	// PageZoom scales the entire document page proportionally (0.50–2.00);
	// 0 means 100% (DefaultPageZoom).
	PageZoom float32 `json:"pageZoom,omitempty"`
	// NoAutosave disables background automatic saving so edits stay in memory
	// until explicitly saved or confirmed when closing.
	NoAutosave bool `json:"noAutosave,omitempty"`
	// LineEnding selects the line terminator written to Markdown files:
	// "" (auto: preserve each existing file's style, defaulting to LF for new files),
	// "lf" (always \n), or "crlf" (always \r\n).
	LineEnding string `json:"lineEnding,omitempty"`
	NoAutoPair bool   `json:"noAutoPair,omitempty"`
	// NoDefaultTitle starts newly created blank documents with an empty
	// paragraph instead of a default H1 page title.
	NoDefaultTitle bool `json:"noDefaultTitle,omitempty"`
	// ToolbarItems lists quick actions and group separators in display order.
	ToolbarItems []string `json:"toolbarItems,omitempty"`
	// AutoSpace puts a space between Chinese and Latin text as it is typed.
	AutoSpace bool `json:"autoSpace,omitempty"`
	// CopyPlainText strips Markdown formatting and omits external HTML/Markdown
	// pasteboard formats on standard copy while keeping ArcMD's internal
	// fragment format for in-app rich paste.
	CopyPlainText    bool `json:"copyPlainText,omitempty"`
	DecodePastedURLs bool `json:"decodePastedURLs,omitempty"`
	// CodeNoWrap disables soft wrapping in code blocks by default so long
	// lines scroll horizontally instead.
	CodeNoWrap bool `json:"codeNoWrap,omitempty"`
	// NoCodeAutoFormat disables automatic formatting when pasting into a code block.
	NoCodeAutoFormat bool `json:"noCodeAutoFormat,omitempty"`
	// CodeMaxHeight and ImageMaxHeight cap the display height (DIP) of long
	// code blocks and images in the editor with internal scrolling; 0 means full height.
	CodeMaxHeight  float32 `json:"codeMaxHeight,omitempty"`
	ImageMaxHeight float32 `json:"imageMaxHeight,omitempty"`
	// RecentCommands are the command bar's commands used last, latest
	// first, which it lists first.
	RecentCommands []string `json:"recentCommands,omitempty"`
	// Language is the interface's language, "zh-Hans", "zh-Hant" or "en"; "" follows
	// the system.
	Language string `json:"language,omitempty"`
	// Font is the legacy body typeface preset. FontFamily overrides it with
	// an installed or imported family. LatinFontFamily optionally precedes
	// FontFamily for Latin letters and digits when left non-empty. CodeFontFamily
	// is shared by Markdown source and code, with monospace as its default.
	// UIFontFamily sets the application chrome and controls without affecting
	// document prose.
	UIFontFamily    string `json:"uiFontFamily,omitempty"`
	FontFamily      string `json:"fontFamily,omitempty"`
	LatinFontFamily string `json:"latinFontFamily,omitempty"`
	CodeFontFamily  string `json:"codeFontFamily,omitempty"`
	// Font is one of Fonts ("" the system's);
	// Page the text column's width, one of Pages ("" the standard 820);
	// SidebarDensity the sidebar file tree row density, one of SidebarDensities
	// ("" the standard 32 DIP row height).
	Font            string  `json:"font,omitempty"`
	Page            string  `json:"page,omitempty"`
	PaperPreset     string  `json:"paperPreset,omitempty"`
	SidebarDensity  string  `json:"sidebarDensity,omitempty"`
	OutlineDensity  string  `json:"outlineDensity,omitempty"`
	OutlinePosition string  `json:"outlinePosition,omitempty"`
	OutlineWidth    float32 `json:"outlineWidth,omitempty"`
	AssistantWidth  float32 `json:"assistantWidth,omitempty"`
	// SidebarWidth is the docked file sidebar's width. 0 keeps the default 230.
	SidebarWidth float32 `json:"sidebarWidth,omitempty"`
	// SidebarClosed folds the file sidebar away across launches; false keeps
	// the sidebar open by default.
	SidebarClosed bool `json:"sidebarClosed,omitempty"`
	// NoSidebarAutoPeek disables the floating sidebar peek when hovering the
	// window's left edge while the sidebar is folded; the sidebar then opens
	// only when explicitly toggled.
	NoSidebarAutoPeek bool `json:"noSidebarAutoPeek,omitempty"`
	// PreferPresetPaper uses the selected swatch's background even when
	// style.json specifies a paper color. Other style fields still apply.
	PreferPresetPaper bool `json:"preferPresetPaper,omitempty"`
	// Typewriter keeps the line being written in the middle of the page.
	Typewriter bool `json:"typewriter,omitempty"`
	// DrawAnnotations lets the hand-drawn marks in view draw themselves,
	// one after another, when a document opens.
	DrawAnnotations bool `json:"drawAnnotations,omitempty"`
	// NoDim keeps the other paragraphs bright in focus mode, which fades
	// them by default.
	NoDim bool `json:"noDim,omitempty"`
	// OutlineClosed collapses the outline left of the page, which is open
	// by default.
	OutlineClosed bool `json:"outlineClosed,omitempty"`
	// Minimap shows a scaled overview of the document at the editor's right
	// edge, with a viewport thumb for navigation.
	Minimap            bool `json:"minimap,omitempty"`
	HideBacklinks      bool `json:"hideBacklinks,omitempty"`
	MindMapBothSides   bool `json:"mindMapBothSides,omitempty"`
	MindMapOpen        bool `json:"mindMapOpen,omitempty"`
	SourceSplit        bool `json:"sourceSplit,omitempty"`
	SourceSplitSwapped bool `json:"sourceSplitSwapped,omitempty"`
	// Keys rebind commands, by their IDs, to shortcuts written as
	// "Cmd+Shift+K"; a command left out keeps its default.
	Keys map[string]string `json:"keys,omitempty"`
	// AutoDownloadUpdate downloads new versions in the background as soon as
	// a check finds one. When false (default), ArcMD notifies the user first
	// and downloads only after they confirm in the update dialog.
	AutoDownloadUpdate bool `json:"autoDownloadUpdate,omitempty"`
	// AutoUpdatePlugins checks the official plugin catalog in the background
	// and automatically installs newer versions of installed plugins that do
	// not request additional permissions.
	AutoUpdatePlugins bool `json:"autoUpdatePlugins,omitempty"`
	// PendingUpdate is the version ArcMD restarted to install; the launch
	// that runs it says ArcMD was updated, then clears it.
	PendingUpdate string `json:"pendingUpdate,omitempty"`
	// TourSeen is set once the tour of the window was finished or skipped.
	// Until then every launch shows it: the first of a new installation,
	// and the first after an update from a version that had no tour.
	TourSeen bool `json:"tourSeen,omitempty"`
	// AI is the model the space's questions are asked of. Its API key is
	// not here but in a separate local file managed by Secrets.
	AI AI `json:"ai,omitzero"`
	// ClipperExtensionIDs holds optional additional Chromium extension IDs
	// allowed to connect to ArcMD's Native Messaging host alongside the built-in default.
	ClipperExtensionIDs []string `json:"clipperExtensionIds,omitempty"`
	// SpacesDir overrides the default parent folder for newly created spaces;
	// "" uses the built-in default (~/.arcmd/spaces).
	SpacesDir string `json:"spacesDir,omitempty"`
	// PetHidden hides the built-in beaver companion widget.
	PetHidden bool `json:"petHidden,omitempty"`
	// PetCustomPos, PetPosX, PetPosY store the user's dragged normalized position (0..1)
	// within the window's safe area; when PetCustomPos is false, it docks in the bottom-right corner.
	PetCustomPos bool    `json:"petCustomPos,omitempty"`
	PetPosX      float32 `json:"petPosX,omitempty"`
	PetPosY      float32 `json:"petPosY,omitempty"`
	// HideTrayIcon hides the system tray icon on Linux and Windows.
	HideTrayIcon bool `json:"hideTrayIcon,omitempty"`
	// ExternalRemember persists externally opened files in the built-in External
	// Space across restarts. When false (default), external files open in
	// temporary mode and are omitted from spaces.json unless explicitly kept.
	ExternalRemember bool `json:"externalRemember,omitempty"`
	// ExternalSiblingFolder shows a temporary folder tree of supported documents
	// in the same directory when opening an external file.
	ExternalSiblingFolder bool `json:"externalSiblingFolder,omitempty"`
	// CloseBehavior controls what closing the main window does on Linux and
	// Windows: "" or "tray" hides to the system tray (when the tray icon is
	// shown), while "quit" exits immediately.
	CloseBehavior string `json:"closeBehavior,omitempty"`
}

// Close-window behaviors on platforms with a system tray.
const (
	CloseBehaviorTray = "tray"
	CloseBehaviorQuit = "quit"
)

// EffectiveCloseBehavior returns CloseBehaviorQuit when CloseBehavior is
// "quit", otherwise CloseBehaviorTray.
func (p *Prefs) EffectiveCloseBehavior() string {
	if p != nil && p.CloseBehavior == CloseBehaviorQuit {
		return CloseBehaviorQuit
	}
	return CloseBehaviorTray
}

// AI write permission policies for the built-in Space Assistant.
const (
	AIWriteAsk  = "ask"
	AIWriteAuto = "auto"
)

// AISendShortcut controls how Enter and Cmd/Ctrl+Enter behave in the assistant composer.
type AISendShortcut string

const (
	// AISendEnter sends on Enter and inserts a newline on Shift+Enter (default).
	AISendEnter AISendShortcut = "enter"
	// AISendCmdEnterMultiline sends on Enter for single-line drafts, and requires
	// Cmd/Ctrl+Enter once the draft spans multiple lines (Enter inserts a newline).
	AISendCmdEnterMultiline AISendShortcut = "multiline"
	// AISendCmdEnter always inserts a newline on Enter and sends on Cmd/Ctrl+Enter.
	AISendCmdEnter AISendShortcut = "cmd-enter"
)

// AI selects a model service, its streaming protocol, and assistant preferences.
type AI struct {
	// Provider is a preset's ID (agent.Presets), "custom" for another.
	Provider string `json:"provider,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	BaseURL  string `json:"baseURL,omitempty"`
	Model    string `json:"model,omitempty"`
	// WritePolicy controls whether non-destructive assistant write actions ask
	// before mutating space files: "" or "ask" prompts every write (default),
	// while "auto" runs normal writes automatically (destructive ops still ask).
	WritePolicy string `json:"writePolicy,omitempty"`
	// SendShortcut controls how Enter vs Cmd/Ctrl+Enter sends assistant prompts:
	// "" or "enter" (default), "multiline", or "cmd-enter".
	SendShortcut AISendShortcut `json:"sendShortcut,omitempty"`
}

// EffectiveWritePolicy returns AIWriteAuto when WritePolicy is "auto",
// otherwise AIWriteAsk (the safe default).
func (a AI) EffectiveWritePolicy() string {
	if a.WritePolicy == AIWriteAuto {
		return AIWriteAuto
	}
	return AIWriteAsk
}

// EffectiveSendShortcut returns the active assistant send shortcut mode,
// defaulting to AISendEnter for unset or unrecognized values.
func (a AI) EffectiveSendShortcut() AISendShortcut {
	switch a.SendShortcut {
	case AISendCmdEnterMultiline, AISendCmdEnter:
		return a.SendShortcut
	default:
		return AISendEnter
	}
}

// Store reads and writes prefs.json.
type Store struct{ Path string }

// Load reads the preferences; none yet are the defaults. A newer version
// is refused rather than overwritten.
func (s Store) Load() (*Prefs, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return &Prefs{Version: CurrentVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var p Prefs
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("prefs: %w", err)
	}
	if p.Version > CurrentVersion || p.Version < 1 {
		return nil, fmt.Errorf("prefs: unsupported version %d", p.Version)
	}
	p.normalize()
	return &p, nil
}

// Save writes the preferences.
func (s Store) Save(p *Prefs) error {
	p.normalize()
	p.Version = CurrentVersion
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.Path, append(data, '\n'), 0o644)
}

func (p *Prefs) ReadingSize() float32 {
	if p.FontSize >= 12 && p.FontSize <= 28 {
		return p.FontSize
	}
	return 16
}

// AssistantReadingSize preserves the existing 14 DIP type for older preferences.
func (p *Prefs) AssistantReadingSize() float32 {
	if p != nil && p.AssistantFontSize >= MinAssistantFontSize && p.AssistantFontSize <= MaxAssistantFontSize {
		return p.AssistantFontSize
	}
	return DefaultAssistantFontSize
}

// AssistantFollowMode defaults to smart for older or unrecognized preferences.
func (p *Prefs) AssistantFollowMode() AssistantScrollMode {
	if p != nil && (p.AssistantScrollMode == AssistantScrollAlways || p.AssistantScrollMode == AssistantScrollManual) {
		return p.AssistantScrollMode
	}
	return AssistantScrollSmart
}

func (p *Prefs) ReadingLine() float32 {
	if p.LineHeight >= 1.2 && p.LineHeight <= 2.2 {
		return p.LineHeight
	}
	return 26.0 / 16
}

// NormalizePageZoom clamps zoom to [MinPageZoom, MaxPageZoom] rounded to whole
// percents, returning DefaultPageZoom for invalid or non-positive values.
func NormalizePageZoom(z float32) float32 {
	if math.IsNaN(float64(z)) || math.IsInf(float64(z), 0) || z <= 0 {
		return DefaultPageZoom
	}
	pct := math.Round(float64(z) * 100)
	if pct < float64(MinPageZoom*100) {
		pct = float64(MinPageZoom * 100)
	}
	if pct > float64(MaxPageZoom*100) {
		pct = float64(MaxPageZoom * 100)
	}
	return float32(pct / 100)
}

// StepPageZoom moves cur up (delta > 0) or down (delta < 0) in PageZoomStep
// (10%) stops within [MinPageZoom, MaxPageZoom].
func StepPageZoom(cur float32, delta int) float32 {
	z := NormalizePageZoom(cur)
	if delta == 0 {
		return z
	}
	pct := int(math.Round(float64(z) * 100))
	step := int(math.Round(float64(PageZoomStep) * 100))
	minPct := int(math.Round(float64(MinPageZoom) * 100))
	maxPct := int(math.Round(float64(MaxPageZoom) * 100))
	if delta > 0 {
		next := ((pct / step) + 1) * step
		if delta > 1 {
			next += (delta - 1) * step
		}
		if next > maxPct {
			next = maxPct
		}
		return float32(next) / 100
	}
	next := ((pct - 1) / step) * step
	if delta < -1 {
		next += (delta + 1) * step
	}
	if next < minPct {
		next = minPct
	}
	return float32(next) / 100
}

// Zoom returns the document page zoom factor (1.0 when unset).
func (p *Prefs) Zoom() float32 {
	if p == nil {
		return DefaultPageZoom
	}
	return NormalizePageZoom(p.PageZoom)
}

// Fonts are the typefaces body text may be set in, Pages the widths
// of the text column, and SidebarDensities the sidebar row densities,
// by the names prefs.json keeps them under.
var (
	Fonts            = []string{"", "serif", "kai", "mono"}
	Pages            = []string{"narrow", "", "wide", "full"}
	SidebarDensities = []string{"compact", "", "comfortable"}
	OutlineDensities = []string{"compact", "", "comfortable"}
	OutlinePositions = []string{"", "right"}
	LineEndings      = []string{"", "lf", "crlf"}
)

// ToolbarSeparator is a visual divider. Each occurrence is an independent item.
const ToolbarSeparator = "separator"

// ValidToolbarItems are the item IDs supported in the customizable
// document toolbar.
var ValidToolbarItems = []string{
	"table", "code-block", "link", "image", "math", "inline-math",
	"callout", "task", "bullet", "numbered", "quote", "toggle",
	"rule", "columns", "mermaid", "whiteboard", "bold", "italic",
	"underline", "strike", "highlight", "inline-code", "annotate", "source", ToolbarSeparator,
}

var validToolbarItemSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(ValidToolbarItems))
	for _, id := range ValidToolbarItems {
		m[id] = struct{}{}
	}
	return m
}()

// IsValidToolbarItem reports whether id is a valid customizable toolbar item.
func IsValidToolbarItem(id string) bool {
	_, ok := validToolbarItemSet[id]
	return ok
}

// fontFamilies are the family lists of Fonts: the first a system has sets
// the text, Latin before CJK so each script gets a face of its kind.
var fontFamilies = map[string]string{
	"serif": "Georgia, Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, SimSun, serif",
	"kai":   "Kaiti SC, STKaiti, KaiTi, Noto Serif CJK SC, serif",
	"mono":  "monospace",
}

// UIFamily is the family list the application's chrome and controls are set in,
// "" for the system's default UI font.
func (p *Prefs) UIFamily() string {
	if p.UIFontFamily != "" {
		return FontFamilyList(p.UIFontFamily, "system-ui")
	}
	return ""
}

// BodyFamily is the family list body text is set in, "" for the system's.
func (p *Prefs) BodyFamily() string {
	if p.FontFamily != "" {
		return FontFamilyChain("system-ui", p.LatinFontFamily, p.FontFamily)
	}
	if p.LatinFontFamily != "" {
		fallback := fontFamilies[p.Font]
		if fallback == "" {
			fallback = "system-ui"
		}
		return FontFamilyChain(fallback, p.LatinFontFamily)
	}
	return fontFamilies[p.Font]
}

func (p *Prefs) CodeFamily() string {
	if p.CodeFontFamily != "" {
		return FontFamilyList(p.CodeFontFamily, "monospace")
	}
	return "monospace"
}

func quoteFontFamily(family string) string {
	family = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, family)
	family = strings.TrimSpace(family)
	if family == "" {
		return ""
	}
	return `"` + strings.ReplaceAll(strings.ReplaceAll(family, `\`, `\\`), `"`, `\"`) + `"`
}

// FontFamilyChain quotes each non-empty family in order, deduplicates case-insensitively,
// and appends the fallback list.
func FontFamilyChain(fallback string, families ...string) string {
	parts := make([]string, 0, len(families)+1)
	seen := make(map[string]struct{}, len(families))
	for _, family := range families {
		quoted := quoteFontFamily(family)
		if quoted == "" {
			continue
		}
		key := strings.ToLower(quoted)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		parts = append(parts, quoted)
	}
	if fallback = strings.TrimSpace(fallback); fallback != "" {
		parts = append(parts, fallback)
	}
	return strings.Join(parts, ", ")
}

// FontFamilyList quotes a single family and preserves the system's fallback
// for scripts the selected font does not cover.
func FontFamilyList(family, fallback string) string {
	return FontFamilyChain(fallback, family)
}

func cleanFontFamily(name string) string {
	if len(name) > 512 || strings.ContainsFunc(name, unicode.IsControl) {
		return ""
	}
	return strings.TrimSpace(name)
}

// Column is the width of the text column: 680 narrow, 1040 wide, 0 for
// the standard 820 (FullWidth takes precedence when Page is "full").
func (p *Prefs) Column() float32 {
	switch p.Page {
	case "narrow":
		return 680
	case "wide":
		return 1040
	}
	return 0
}

// FullWidth reports whether the reader chose to span the full editor viewport.
func (p *Prefs) FullWidth() bool { return p.Page == "full" }

// SidebarRowHeight returns the sidebar file tree row height in DIPs:
// 28 compact, 32 standard (default), 40 comfortable.
func (p *Prefs) SidebarRowHeight() float32 {
	if p == nil {
		return 32
	}
	switch p.SidebarDensity {
	case "compact":
		return 28
	case "comfortable":
		return 40
	default:
		return 32
	}
}

// NormalizeOutlineWidth clamps width to [MinOutlineWidth, MaxOutlineWidth]
// rounded to whole DIPs, returning DefaultOutlineWidth for invalid or non-positive values.
func NormalizeOutlineWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultOutlineWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinOutlineWidth {
		return MinOutlineWidth
	}
	if d > MaxOutlineWidth {
		return MaxOutlineWidth
	}
	return d
}

// EffectiveOutlineWidth returns the outline panel width in DIPs (248 when unset).
func (p *Prefs) EffectiveOutlineWidth() float32 {
	if p == nil {
		return DefaultOutlineWidth
	}
	return NormalizeOutlineWidth(p.OutlineWidth)
}

// NormalizeAssistantWidth clamps width to [MinAssistantWidth, MaxAssistantWidth]
// rounded to whole DIPs, returning DefaultAssistantWidth for invalid or non-positive values.
func NormalizeAssistantWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultAssistantWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinAssistantWidth {
		return MinAssistantWidth
	}
	if d > MaxAssistantWidth {
		return MaxAssistantWidth
	}
	return d
}

// EffectiveAssistantWidth returns the assistant panel width in DIPs (380 when unset).
func (p *Prefs) EffectiveAssistantWidth() float32 {
	if p == nil {
		return DefaultAssistantWidth
	}
	return NormalizeAssistantWidth(p.AssistantWidth)
}

// NormalizeSidebarWidth clamps width to [MinSidebarWidth, MaxSidebarWidth]
// rounded to whole DIPs, returning DefaultSidebarWidth for invalid or non-positive values.
func NormalizeSidebarWidth(w float32) float32 {
	if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) || w <= 0 {
		return DefaultSidebarWidth
	}
	d := float32(math.Round(float64(w)))
	if d < MinSidebarWidth {
		return MinSidebarWidth
	}
	if d > MaxSidebarWidth {
		return MaxSidebarWidth
	}
	return d
}

// EffectiveSidebarWidth returns the file sidebar width in DIPs (230 when unset).
func (p *Prefs) EffectiveSidebarWidth() float32 {
	if p == nil {
		return DefaultSidebarWidth
	}
	return NormalizeSidebarWidth(p.SidebarWidth)
}

// OutlineOnRight reports whether the outline panel sits on the right side of the page.
func (p *Prefs) OutlineOnRight() bool {
	return p != nil && p.OutlinePosition == "right"
}

func (p *Prefs) normalize() {
	if p.AI.Protocol != "responses" && p.AI.Protocol != "chat-completions" {
		p.AI.Protocol = ""
	}
	if p.AI.WritePolicy != AIWriteAsk && p.AI.WritePolicy != AIWriteAuto {
		p.AI.WritePolicy = ""
	}
	if p.AI.EffectiveSendShortcut() == AISendEnter {
		p.AI.SendShortcut = ""
	}
	if p.Language != "zh-Hans" && p.Language != "zh-Hant" && p.Language != "en" {
		p.Language = ""
	}
	if p.LineEnding != "lf" && p.LineEnding != "crlf" {
		p.LineEnding = ""
	}
	if p.CloseBehavior != CloseBehaviorTray && p.CloseBehavior != CloseBehaviorQuit {
		p.CloseBehavior = ""
	}
	if _, ok := fontFamilies[p.Font]; !ok {
		p.Font = ""
	}
	p.UIFontFamily = cleanFontFamily(p.UIFontFamily)
	p.FontFamily = cleanFontFamily(p.FontFamily)
	p.LatinFontFamily = cleanFontFamily(p.LatinFontFamily)
	p.CodeFontFamily = cleanFontFamily(p.CodeFontFamily)
	if p.Page != "narrow" && p.Page != "wide" && p.Page != "full" {
		p.Page = ""
	}
	if !IsValidPaperPreset(p.PaperPreset) {
		p.PaperPreset = ""
	}
	if p.SidebarDensity != "compact" && p.SidebarDensity != "comfortable" {
		p.SidebarDensity = ""
	}
	if p.OutlineDensity != "compact" && p.OutlineDensity != "comfortable" {
		p.OutlineDensity = ""
	}
	if p.OutlinePosition != "right" {
		p.OutlinePosition = ""
	}
	if p.OutlineWidth != 0 {
		w := NormalizeOutlineWidth(p.OutlineWidth)
		if w == DefaultOutlineWidth {
			p.OutlineWidth = 0
		} else {
			p.OutlineWidth = w
		}
	}
	if p.AssistantWidth != 0 {
		w := NormalizeAssistantWidth(p.AssistantWidth)
		if w == DefaultAssistantWidth {
			p.AssistantWidth = 0
		} else {
			p.AssistantWidth = w
		}
	}
	if p.SidebarWidth != 0 {
		w := NormalizeSidebarWidth(p.SidebarWidth)
		if w == DefaultSidebarWidth {
			p.SidebarWidth = 0
		} else {
			p.SidebarWidth = w
		}
	}
	if !(p.FontSize >= 12 && p.FontSize <= 28) {
		p.FontSize = 0
	}
	if p.AssistantReadingSize() == DefaultAssistantFontSize {
		p.AssistantFontSize = 0
	}
	if p.AssistantFollowMode() == AssistantScrollSmart {
		p.AssistantScrollMode = ""
	}
	if !(p.LineHeight >= 1.2 && p.LineHeight <= 2.2) {
		p.LineHeight = 0
	}
	if p.PageZoom != 0 {
		z := NormalizePageZoom(p.PageZoom)
		if z == DefaultPageZoom {
			p.PageZoom = 0
		} else {
			p.PageZoom = z
		}
	}
	p.CodeMaxHeight = sanitizeMaxHeight(p.CodeMaxHeight)
	p.ImageMaxHeight = sanitizeMaxHeight(p.ImageMaxHeight)
	p.ToolbarItems = NormalizeToolbarItems(p.ToolbarItems)
	if d := strings.TrimSpace(p.SpacesDir); d != "" {
		d = filepath.Clean(d)
		if filepath.IsAbs(d) {
			p.SpacesDir = d
		} else {
			p.SpacesDir = ""
		}
	} else {
		p.SpacesDir = ""
	}
	if !p.PetCustomPos {
		p.PetPosX = 0
		p.PetPosY = 0
	} else {
		p.PetPosX = clampUnitFloat32(p.PetPosX)
		p.PetPosY = clampUnitFloat32(p.PetPosY)
	}
}

func clampUnitFloat32(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// NormalizeToolbarItems copies the supported items in order. Actions occur at
// most once, while a separator can mark any number of group boundaries.
func NormalizeToolbarItems(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, id := range items {
		if !IsValidToolbarItem(id) {
			continue
		}
		if _, dup := seen[id]; dup && id != ToolbarSeparator {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeMaxHeight(h float32) float32 {
	if !(h > 0) {
		return 0
	}
	if h > 2000 {
		return 2000
	}
	return h
}
