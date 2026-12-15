package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	minToolbarCardWidth   = 520
	toolbarButtonWidth    = 30
	toolbarSeparatorWidth = 14
	toolbarGap            = 2
)

// customToolbarModal holds the UI state for the customizable document toolbar modal.
type customToolbarModal struct {
	open bool
}

var toolbarCommonPreset = []string{
	"table", "code-block", "link", "image", "math", "callout",
}

type toolbarItemDef struct {
	id       string
	label    string
	tip      string
	shortcut string
	icon     *ui.SVG
	group    string
}

var toolbarGroups = []string{
	"插入",
	"列表与结构",
	"文字与视图",
}

var toolbarItemDefs = []toolbarItemDef{
	{id: prefs.ToolbarSeparator, label: "工具栏分隔符", tip: "可重复添加，用竖线给工具分组", group: "布局"},
	// 插入
	{id: "table", label: "表格", tip: "插入表格", icon: iconTable, group: "插入"},
	{id: "code-block", label: "代码块", tip: "插入代码块", icon: iconCodeBlock, group: "插入"},
	{id: "link", label: "链接", tip: "插入链接…", icon: iconLink, group: "插入"},
	{id: "image", label: "图片", tip: "插入图片…", icon: iconImage, group: "插入"},
	{id: "math", label: "公式块", tip: "插入公式", icon: iconSigma, group: "插入"},
	{id: "inline-math", label: "行内公式", tip: "插入行内公式", icon: iconSquareSigma, group: "插入"},
	{id: "callout", label: "高亮块", tip: "插入高亮块", icon: iconLightbulb, group: "插入"},
	{id: "rule", label: "分隔线", tip: "插入分隔线", icon: iconMinus, group: "插入"},
	{id: "columns", label: "分栏", tip: "插入双栏", icon: iconColumns2, group: "插入"},
	{id: "mermaid", label: "流程图", tip: "插入流程图", icon: iconWorkflow, group: "插入"},
	{id: "whiteboard", label: "手绘白板", tip: "插入手绘白板", icon: iconWhiteboard, group: "插入"},
	// 列表与结构
	{id: "task", label: "任务列表", tip: "任务列表", icon: iconListTodo, group: "列表与结构"},
	{id: "bullet", label: "无序列表", tip: "无序列表", icon: iconListBullet, group: "列表与结构"},
	{id: "numbered", label: "有序列表", tip: "有序列表", icon: iconListOrdered, group: "列表与结构"},
	{id: "quote", label: "引用", tip: "引用", icon: iconTextQuote, group: "列表与结构"},
	{id: "toggle", label: "折叠块", tip: "插入折叠块", icon: iconSquareChevron, group: "列表与结构"},
	// 文字与视图
	{id: "bold", label: "粗体", tip: "加粗", shortcut: "bold", icon: iconBold, group: "文字与视图"},
	{id: "italic", label: "斜体", tip: "斜体", shortcut: "italic", icon: iconItalic, group: "文字与视图"},
	{id: "underline", label: "下划线", tip: "下划线", shortcut: "underline", icon: iconUnderline, group: "文字与视图"},
	{id: "strike", label: "删除线", tip: "删除线", shortcut: "strike", icon: iconStrikethrough, group: "文字与视图"},
	{id: "highlight", label: "高亮", tip: "文字高亮", shortcut: "highlight", icon: iconHighlighter, group: "文字与视图"},
	{id: "inline-code", label: "行内代码", tip: "行内代码", shortcut: "code", icon: iconCode, group: "文字与视图"},
	{id: "annotate", label: "手绘标注", tip: "手绘标注", icon: iconPencil, group: "文字与视图"},
	{id: "source", label: "源码模式", tip: "Markdown 源码模式", shortcut: "source", icon: iconFileCode, group: "文字与视图"},
}

var toolbarItemByID = func() map[string]toolbarItemDef {
	m := make(map[string]toolbarItemDef, len(toolbarItemDefs))
	for _, d := range toolbarItemDefs {
		m[d.id] = d
	}
	return m
}()

func (a *App) openCustomToolbar() {
	a.palette.open = false
	a.settingsOpen = false
	a.toolbarModal.open = true
	a.modelChanged()
}

func (a *App) activeToolbarItems() []string {
	if a.prefs == nil {
		return nil
	}
	return a.prefs.ToolbarItems
}

func (a *App) setToolbarItems(items []string) {
	if a.prefs == nil {
		return
	}
	cleaned := prefs.NormalizeToolbarItems(items)
	if !slices.Equal(a.prefs.ToolbarItems, cleaned) {
		a.prefs.ToolbarItems = cleaned
		a.savePrefs()
	}
}

func (a *App) toolbarItemTooltip(def toolbarItemDef) string {
	tip := i18n.T(def.tip)
	if def.shortcut != "" {
		return a.withKey(tip, def.shortcut)
	}
	return tip
}

func (a *App) toolbarItemActive(d *document, id string) bool {
	if d == nil {
		return false
	}
	if id == "source" {
		return d.source
	}
	ed := d.toolbarRichEditor()
	if ed == nil || ed.ReadOnly {
		return false
	}
	style := ed.Engine.CurrentStyle()
	switch id {
	case "bold":
		return style.Bold
	case "italic":
		return style.Italic
	case "underline":
		return style.Underline
	case "strike":
		return style.Strike
	case "highlight":
		return style.Highlight != ""
	case "inline-code":
		return style.Code
	case "annotate":
		return style.Annotation != ""
	}
	leaf := ed.Engine.LeafAt(ed.Caret)
	if leaf.Block == nil {
		return false
	}
	switch id {
	case "task":
		return leaf.Block.Kind == "task"
	case "bullet":
		return leaf.Block.Kind == "bullet"
	case "numbered":
		return leaf.Block.Kind == "numbered"
	case "quote":
		return leaf.Block.Kind == "quote"
	case "callout":
		return leaf.Block.Kind == "callout"
	case "toggle":
		return leaf.Block.Kind == "toggle"
	case "math":
		return leaf.Block.Kind == "math"
	case "code-block":
		return leaf.Block.Kind == "code" && !strings.EqualFold(strings.TrimSpace(leaf.Block.Language), "mermaid")
	case "mermaid":
		return leaf.Block.Kind == "code" && strings.EqualFold(strings.TrimSpace(leaf.Block.Language), "mermaid")
	}
	return false
}

func (a *App) runToolbarItem(d *document, id string) {
	if id == prefs.ToolbarSeparator || d == nil || d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() || d.isWhiteboard() {
		return
	}
	run := func(fn func()) {
		switch {
		case a.activateDocument(d):
			fn()
		case a.dbPeek.open && a.dbPeek.doc == d:
			a.withDocument(d, fn)
		case a.inWindow(d):
			a.withDocument(d, fn)
		default:
			a.withDocument(d, fn)
		}
	}
	if id == "source" {
		run(a.toggleSource)
		return
	}
	ed := d.toolbarRichEditor()
	if ed == nil || ed.ReadOnly {
		return
	}
	run(func() {
		switch id {
		case "table":
			ed.InsertTableBlock(3, 3)
		case "code-block":
			ed.InsertCodeBlock()
		case "link":
			ed.OpenLinkPopover()
		case "image":
			a.pickImages()
		case "math":
			ed.InsertMathBlock()
		case "inline-math":
			ed.InsertInlineMath()
			ed.Focus()
		case "callout":
			ed.InsertCalloutBlock()
		case "task":
			ed.SetBlockKind("task", 0)
		case "bullet":
			ed.SetBlockKind("bullet", 0)
		case "numbered":
			ed.SetBlockKind("numbered", 0)
		case "quote":
			ed.SetBlockKind("quote", 0)
		case "toggle":
			ed.InsertToggleBlock()
		case "rule":
			ed.InsertRuleBlock()
		case "columns":
			ed.InsertColumnsBlock()
		case "mermaid":
			ed.InsertMermaidFlowchart()
			ed.Focus()
		case "whiteboard":
			ed.InsertWhiteboard()
			ed.Focus()
		case "bold":
			ed.Wrap("**")
			ed.Focus()
		case "italic":
			ed.Wrap("*")
			ed.Focus()
		case "underline":
			ed.Wrap("_")
			ed.Focus()
		case "strike":
			ed.Wrap("~~")
			ed.Focus()
		case "highlight":
			ed.Wrap("==")
			ed.Focus()
		case "inline-code":
			ed.Wrap("`")
			ed.Focus()
		case "annotate":
			ed.ToggleQuickAnnotation()
		}
	})
}

func (a *App) customToolbarContextMenu(m *editor.PopupMenu) {
	menuItem(m, iconSliders, i18n.T("自定义工具栏…")).OnClick(func() {
		a.openCustomToolbar()
	})
}

// toolbarControl draws both the live toolbar and its editable preview. Only
// the caller wires interactions, so arranging tools never edits the document.
func toolbarControl(t *ui.Theme, def toolbarItemDef, key, tip string, disabled bool) ui.Element {
	label := i18n.T(def.label)
	if def.id != prefs.ToolbarSeparator {
		return iconButtonWithTheme(t, key, def.icon, label, tip, disabled).Style(s.NoShrink(true))
	}
	b := ui.Box().Key(key).Role(ui.RoleSeparator).Label(label).
		Style(s.Width(toolbarSeparatorWidth), s.Height(toolbarButtonWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	b.Children(func() { toolbarDividerLine(t) })
	return b
}

func toolbarDividerLine(t *ui.Theme) {
	ui.Box().Style(s.Width(1), s.Height(14), s.Background(t.Text.Alpha(0.32)))
}

func toolbarItemWidth(id string) float32 {
	if id == prefs.ToolbarSeparator {
		return toolbarSeparatorWidth
	}
	return toolbarButtonWidth
}

// toolbarInlineCount reserves room for the overflow button only when the
// whole strip does not fit. A divider takes less room than an action.
func toolbarInlineCount(items []string, cardWidth float32) int {
	if cardWidth <= 0 {
		return len(items)
	}
	available := cardWidth - 310
	var used float32
	withOverflow := 0
	for i, id := range items {
		if i != 0 {
			used += toolbarGap
		}
		used += toolbarItemWidth(id)
		if used > available {
			if !slices.ContainsFunc(items[i:], toolbarAction) {
				return i // Only trailing dividers would overflow.
			}
			return withOverflow
		}
		if used+toolbarGap+toolbarButtonWidth <= available {
			withOverflow = i + 1
		}
	}
	return len(items)
}

func toolbarAction(id string) bool { return id != prefs.ToolbarSeparator }

func (a *App) customToolbarCorner(d *document, cardWidth float32) {
	c := ui.Current()
	if cardWidth > 0 && cardWidth < minToolbarCardWidth {
		return
	}
	items := a.activeToolbarItems()
	if len(items) == 0 {
		return
	}
	maxInline := toolbarInlineCount(items, cardWidth)
	t := c.Theme()
	row := ui.Row().Key("custom-toolbar-strip").Style(s.Gap(toolbarGap), s.Align(s.Center))
	a.contextMenu(row, a.customToolbarContextMenu)
	row.Children(func() {
		for i, id := range items[:maxInline] {
			def, ok := toolbarItemByID[id]
			if !ok {
				continue
			}
			if id == prefs.ToolbarSeparator {
				toolbarControl(t, def, fmt.Sprintf("quick-divider-%d", i), "", false)
				continue
			}
			richEd := d.toolbarRichEditor()
			disabled := id != "source" && (richEd == nil || richEd.ReadOnly)
			tip := a.toolbarItemTooltip(def)
			if id == "source" && d.source {
				tip = a.withKey(i18n.T("返回富文本编辑"), "source")
			} else if disabled && d.ed != nil && d.ed.ReadOnly {
				tip = i18n.T("只读时不能修改格式")
			}
			btn := toolbarControl(t, def, "quick-"+id, tip, disabled)
			a.contextMenu(btn, a.customToolbarContextMenu)
			if !disabled && a.toolbarItemActive(d, id) {
				if !a.inWindow(d) && a.split == nil {
					btn.Style(s.Background(glass(t)))
				} else {
					btn.Style(s.Background(s.Palette.Accent.Alpha(0.14)))
				}
			}
			btn.OnClick(func() {
				a.runToolbarItem(d, id)
			})
		}
		rest := items[maxInline:]
		hasMore := slices.ContainsFunc(rest, toolbarAction)
		if hasMore {
			more := a.iconMenuButton("quick-overflow", iconChevronsRight, i18n.T("更多快捷工具"), i18n.T("更多快捷工具"), false, func(m *editor.PopupMenu) {
				// At a menu boundary there is no previous group to divide.
				hasAction, divide := false, false
				for _, id := range rest {
					if id == prefs.ToolbarSeparator {
						divide = hasAction
						continue
					}
					if divide {
						m.Separator()
						divide = false
					}
					hasAction = true
					def, ok := toolbarItemByID[id]
					if !ok {
						continue
					}
					richEd := d.toolbarRichEditor()
					disabled := id != "source" && (richEd == nil || richEd.ReadOnly)
					label := i18n.T(def.label)
					if id == "source" && d.source {
						label = i18n.T("返回富文本编辑")
					}
					item := menuCheckItem(m, def.icon, label, !disabled && a.toolbarItemActive(d, id)).Disabled(disabled)
					if def.shortcut != "" {
						item = a.menuKey(item, def.shortcut)
					}
					item.OnClick(func() {
						a.runToolbarItem(d, id)
					})
				}
				m.Separator()
				menuItem(m, iconSettings, i18n.T("自定义工具栏…")).OnClick(func() {
					a.openCustomToolbar()
				})
			})
			a.contextMenu(more, a.customToolbarContextMenu)
		}
		if !d.source && (hasMore || maxInline > 0 && items[maxInline-1] != prefs.ToolbarSeparator) {
			ui.Box().Style(s.Width(1), s.Height(14)).Style(s.Margin(0, 3), s.Background(separator(t)))
		}
	})
}
