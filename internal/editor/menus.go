package editor

// The slash menu, the block menu and the bar over a selection: a 248 wide
// Liquid Glass popover matching bodyContextMenu (a single-row quick-insert
// strip, 30 tall rows, cascading side submenus and a sliding highlight pill),
// a block handle menu, and a 40 tall selection bar of 24 buttons.

import (
	"fmt"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/canvasinput"
	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	menuWidth         = 248
	slashSubMenuWidth = 196
	slashMaxH         = 351
	gridCols          = 6
)

type slashCategorySpec struct {
	id     string
	title  string
	search string
	icon   *ui.SVG
}

// Slash menu submenu categories shown in the default "/" state.
var slashCategories = []slashCategorySpec{
	{id: "media", title: "媒体与文档", search: "媒体 文件 文档 嵌入 media file document embed meiti wenjian wendang qianru", icon: iconImage},
	{id: "diagrams", title: "图表与白板", search: "图表 图形 白板 画布 diagram chart whiteboard canvas tubiao baiban huabu", icon: iconShapes},
	{id: "database", title: "数据库", search: "数据库 多维表格 database table shujuku sjk", icon: iconDatabase},
}

// insertion is an item of the slash menu and the block type menus.
type insertion struct {
	name, kind, search string
	level              int
	icon               *ui.SVG
	// tint names the icon's color in the slash menu's rows.
	tint string
	// md is the Markdown shortcut, shown in tooltips.
	md string
	// hint is the short right-aligned Markdown symbol shown in slash rows.
	hint string
	// category names the default slash menu submenu ("blocks", "media",
	// "diagrams", "database"), "" for top-level or search-only items.
	category string
}

var insertions = []insertion{
	{name: "正文", kind: "paragraph", search: "text paragraph zhengwen zw wenben", icon: iconParagraph, tint: "blue"},
	{name: "一级标题", kind: "heading", level: 1, search: "h1 heading title yijibiaoti yjbt", icon: iconHeading1, tint: "blue", md: "# 空格", hint: "#"},
	{name: "二级标题", kind: "heading", level: 2, search: "h2 heading erjibiaoti ejbt", icon: iconHeading2, tint: "blue", md: "## 空格", hint: "##"},
	{name: "三级标题", kind: "heading", level: 3, search: "h3 heading sanjibiaoti sjbt", icon: iconHeading3, tint: "blue", md: "### 空格", hint: "###"},
	{name: "四级标题", kind: "heading", level: 4, search: "h4 heading sijibiaoti sjbt", icon: iconHeading4, tint: "blue", md: "#### 空格", hint: "####"},
	{name: "五级标题", kind: "heading", level: 5, search: "h5 heading wujibiaoti wjbt", icon: iconHeading5, tint: "blue", md: "##### 空格", hint: "#####"},
	{name: "有序列表", kind: "numbered", search: "ordered numbered list youxuliebiao yxlb", icon: iconOrdered, tint: "indigo", md: "1. 空格", hint: "1."},
	{name: "无序列表", kind: "bullet", search: "bullet unordered list wuxuliebiao wxlb", icon: iconList, tint: "indigo", md: "- 空格", hint: "-"},
	{name: "任务", kind: "task", search: "todo task renwu rw", icon: iconTodo, tint: "indigo", md: "[] 空格", hint: "[]"},
	{name: "代码块", kind: "code", search: "code daimakuai dmk", icon: iconCodeBlock, tint: "green", md: "``` 空格", hint: "```"},
	{name: "引用", kind: "quote", search: "quote yinyong yy cite", icon: iconQuote, tint: "blue", md: "> 空格", hint: ">"},
	{name: "高亮块", kind: "callout", search: "callout gaoliangkuai glk highlight", icon: iconBulb, tint: "orange"},
	{name: "分隔线", kind: "rule", search: "divider rule fengexian fgx line", icon: iconRule, tint: "orange", md: "---", hint: "---"},
	{name: "图片", kind: "image", search: "image picture tupian tp", icon: iconImage, tint: "yellow", category: "media"},
	{name: "PDF 文档", kind: "pdf", search: "pdf document paper slide wendang wd", icon: iconFileDoc, tint: "orange", category: "media"},
	{name: "EPUB 电子书", kind: "epub", search: "epub book ebook dianzishu dzs yuedu", icon: iconBookOpen, tint: "teal", category: "media"},
	{name: "HTML 文档", kind: "html", search: "html htm web page wangye wy", icon: iconFileCode, tint: "blue", category: "media"},
	{name: "知识卡片", kind: "card", search: "card knowledge zhishikapian zskp kapian kp", icon: iconLayers, tint: "indigo", category: "media"},
	{name: "表格", kind: "table", search: "table biaoge bg", icon: iconTable, tint: "teal"},
	{name: "折叠块", kind: "toggle", search: "toggle details fold collapse zhediekuai zdk zhedie", icon: iconToggle, tint: "indigo"},
	{name: "分栏", kind: "columns", search: "columns grid fenlan fl shuanglan", icon: iconColumns, tint: "indigo"},
	{name: "公式", kind: "math", search: "math formula equation latex tex gongshi gs", icon: iconSigma, tint: "teal", md: "$$", hint: "$$"},
	{name: "流程图", kind: "mermaid-flow", search: "mermaid flowchart graph diagram liuchengtu lct", icon: iconWorkflow, tint: "teal", md: "```mermaid", category: "diagrams"},
	{name: "时序图", kind: "mermaid-seq", search: "mermaid sequence diagram shixutu sxt", icon: iconSequence, tint: "teal", category: "diagrams"},
	{name: "状态图", kind: "mermaid-state", search: "mermaid state statediagram diagram zhuangtaitu ztt", icon: iconState, tint: "teal", category: "diagrams"},
	{name: "时间线图", kind: "mermaid-timeline", search: "mermaid timeline diagram shijianxian sjx shijianxiantu sjxt", icon: iconTimeline, tint: "teal", category: "diagrams"},
	{name: "手绘白板", kind: "whiteboard", search: "whiteboard excalidraw sketch canvas draw baiban bb shouhui sh", icon: iconWhiteboard, tint: "indigo", md: "```excalidraw", category: "diagrams"},
	{name: "关联数据库视图", kind: "db-link", search: "database linked view db guanlianshitu glst shujuku sjk", icon: iconDatabase, tint: "blue", md: "<!-- arcmd-db:view -->", category: "database"},
	{name: "内嵌数据库", kind: "db-new", search: "database embed inline db neiqianshujuku nqsjk", icon: iconDatabase, tint: "teal", category: "database"},
	{name: "链接到文档", kind: "wiki", search: "wiki link backlink shuanglian sl lianjie wendang", icon: iconLink, tint: "blue", md: "[[", hint: "[["},
}

type insertionRef struct {
	kind  string
	level int
}

var (
	slashQuickRefs = []insertionRef{
		{kind: "heading", level: 1},
		{kind: "heading", level: 2},
		{kind: "heading", level: 3},
		{kind: "heading", level: 4},
		{kind: "heading", level: 5},
		{kind: "numbered"},
		{kind: "bullet"},
		{kind: "task"},
		{kind: "code"},
		{kind: "quote"},
		{kind: "callout"},
		{kind: "rule"},
	}
	slashDirectRefs = []insertionRef{
		{kind: "table"},
		{kind: "toggle"},
		{kind: "columns"},
		{kind: "math"},
		{kind: "wiki"},
	}
	slashSubmenuRefs = map[string][]insertionRef{
		"media": {
			{kind: "image"},
			{kind: "pdf"},
			{kind: "epub"},
			{kind: "html"},
			{kind: "card"},
		},
		"diagrams": {
			{kind: "mermaid-flow"},
			{kind: "mermaid-seq"},
			{kind: "mermaid-state"},
			{kind: "mermaid-timeline"},
			{kind: "whiteboard"},
		},
		"database": {
			{kind: "db-link"},
			{kind: "db-new"},
		},
	}
)

func insertionByRef(ref insertionRef) (insertion, bool) {
	for _, it := range insertions {
		if it.kind == ref.kind && (ref.kind != "heading" || it.level == ref.level) {
			return it, true
		}
	}
	return insertion{}, false
}

// label is the item's name in the language shown.
func (it insertion) label() string { return i18n.T(it.name) }

// tooltip returns the hover tooltip for icon-only buttons, appending the
// Markdown shortcut when any.
func (it insertion) tooltip() string {
	if it.md == "" {
		return it.label()
	}
	return it.label() + "\n" + i18n.T("Markdown：") + i18n.T(it.md)
}

// rowTooltip returns a tooltip for text menu rows only when there is a
// Markdown shortcut to reveal, matching bodyContextMenu's Insert submenu.
func (it insertion) rowTooltip() string {
	if it.md == "" {
		return ""
	}
	return it.tooltip()
}

// slashSubmenu holds a cascading category in the default "/" menu.
type slashSubmenu struct {
	id    string
	title string
	icon  *ui.SVG
	items []insertion
}

func (s *slashSubmenu) label() string { return i18n.T(s.title) }

// slashEntry is a quick-strip icon, direct row, submenu trigger, or filtered
// result row of the slash menu.
type slashEntry struct {
	item    insertion
	grid    bool
	submenu *slashSubmenu
}

func (e *Editor) slashItemAvailable(it insertion) bool {
	switch it.kind {
	case "image":
		return e.attach != nil
	case "pdf":
		return e.attachPDF != nil
	case "epub":
		return e.attachEPUB != nil
	case "html":
		return e.attachHTML != nil
	case "db-link":
		return e.listDatabases != nil
	case "db-new":
		return e.createDatabase != nil
	case "card":
		return e.pickCard != nil
	default:
		return true
	}
}

func slashCategorySearch(it insertion) string {
	if it.category != "" {
		for _, cat := range slashCategories {
			if cat.id == it.category {
				return i18n.T(cat.title) + " " + cat.search + " 常用 common changyong cy"
			}
		}
	}
	switch it.kind {
	case "table", "toggle", "columns", "math", "wiki":
		return "常用 布局 common layout changyong cy buju"
	default:
		return "基础 basic jichu jc"
	}
}

// slashEntries are the slash menu's items in order: with nothing typed,
// the single-row quick strip, direct high-frequency rows, and categorized
// submenus; else flattened matches across all items, best first —
// name before category, prefix before substring.
func (e *Editor) slashEntries() []slashEntry {
	var out []slashEntry
	q := strings.ToLower(strings.TrimSpace(e.slashQuery))
	if q == "" {
		for _, ref := range slashQuickRefs {
			if it, ok := insertionByRef(ref); ok && e.slashItemAvailable(it) {
				out = append(out, slashEntry{item: it, grid: true})
			}
		}
		for _, ref := range slashDirectRefs {
			if it, ok := insertionByRef(ref); ok && e.slashItemAvailable(it) {
				out = append(out, slashEntry{item: it})
			}
		}
		for _, cat := range slashCategories {
			var items []insertion
			for _, ref := range slashSubmenuRefs[cat.id] {
				if it, ok := insertionByRef(ref); ok && e.slashItemAvailable(it) {
					items = append(items, it)
				}
			}
			if len(items) == 0 {
				continue
			}
			out = append(out, slashEntry{
				submenu: &slashSubmenu{
					id:    cat.id,
					title: cat.title,
					icon:  cat.icon,
					items: items,
				},
			})
		}
		return out
	}
	ranked := [4][]slashEntry{}
	for _, it := range insertions {
		if !e.slashItemAvailable(it) {
			continue
		}
		words := strings.Fields(strings.ToLower(it.label() + " " + it.search))
		group := strings.Fields(strings.ToLower(slashCategorySearch(it)))
		prefix := func(ws []string) bool {
			for _, w := range ws {
				if strings.HasPrefix(w, q) {
					return true
				}
			}
			return false
		}
		contains := func(ws []string) bool { return strings.Contains(strings.Join(ws, " "), q) }
		switch {
		case prefix(words):
			ranked[0] = append(ranked[0], slashEntry{item: it})
		case prefix(group):
			ranked[1] = append(ranked[1], slashEntry{item: it})
		case contains(words):
			ranked[2] = append(ranked[2], slashEntry{item: it})
		case contains(group):
			ranked[3] = append(ranked[3], slashEntry{item: it})
		}
	}
	for _, r := range ranked {
		out = append(out, r...)
	}
	return out
}

// tint is the color of a slash row's icon.
func (e *Editor) tint(name string) mygostyle.Color {
	if c, ok := e.page.Tints[name]; ok {
		return c
	}
	return e.page.Marker
}

var popoverTransition = mygostyle.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Opacity: true, Pose: true}), mygostyle.Enter(mygostyle.Opacity(0.9)))

func slidingPill(match any, fill mygostyle.Color, radius float32) {
	ui.Box().Key("active-pill").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(0), mygostyle.Right(0), mygostyle.Bottom(0), mygostyle.Radius(radius), mygostyle.Background(fill), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 95 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: match})).PassThrough(true)

}

// popover styles a floating panel : a hairline, radius 6, a
// soft drop, and smooth position/size/enter transitions.
func (e *Editor) popover(el ui.Element) ui.Element {
	return el.Style(mygostyle.Background(e.page.Popover)).Style(mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.Border)).Style(mygostyle.Radius(6)).Style(mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: mygostyle.Palette.Text.Alpha(.12)})).Style(popoverTransition).KeepFocus()
}

// menuRow is a 32 tall row: an 18 icon, the label, an optional hint.
func (e *Editor) menuRow(key string, icon *ui.SVG, iconColor mygostyle.Color, label, hint string, on bool) ui.Element {
	row := ui.ButtonBase().Key(key).Style(mygostyle.Height(32), mygostyle.Padding(0, 8, 0, 8), mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).KeepFocus().Label(label)
	row.Style(mygostyle.Hover(mygostyle.Background(e.page.Hover)))
	if on {
		row.Style(mygostyle.Background(e.page.Hover))
	}
	row.Children(func() {
		ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(12), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Icon(icon).Style(mygostyle.FontSize(18), mygostyle.TextColor(iconColor))
			ui.Text(label).Style(mygostyle.FontSize(14), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Grow(1), mygostyle.NoWrap(true))
			switch hint {
			case "":
			case "›":
				ui.Icon(iconChevronRight).Style(mygostyle.FontSize(14), mygostyle.TextColor(e.page.Caption))
			default:
				ui.Text(hint).Style(mygostyle.FontSize(12), mygostyle.TextColor(e.page.Caption), mygostyle.NoWrap(true))
			}
		})
	})
	return row
}

// menuSeparator is a hairline between groups of rows.
func menuSeparator() {
	ui.Box().Style(mygostyle.Height(1), mygostyle.Margin(4, 0), mygostyle.Background(mygostyle.Palette.Border))
}

type glassRowOpts struct {
	subOpen bool
	checked bool
	danger  bool
}

// glassMenuRow is a 32 tall Liquid Glass menu row matching bodyContextMenu:
// 15px Lucide icon, 13px label, optional shortcut/chevron or trailing check,
// accent capsule highlight on hover/active submenu, and red danger capsule.
func (e *Editor) glassMenuRow(key string, icon *ui.SVG, iconTint mygostyle.Color, label, hint string, opts glassRowOpts, pal glassMenuPalette) ui.Element {
	row := ui.ButtonBase().Key(key).Style(mygostyle.Height(32), mygostyle.Padding(0, 10), mygostyle.Radius(contextRowRadius), mygostyle.Cursor(mygostyle.CursorPointer)).KeepFocus().Label(label)
	hover := hoverSignal(row)
	row.Children(func() {
		ui.DynamicOn(hover.Get, func(in bool) {
			hi := opts.subOpen || in
			fg, ic, mut := pal.text, iconTint, pal.muted
			if ic.A == 0 {
				ic = pal.icon
			}
			checkCol := pal.accent
			row.Style(mygostyle.Background(mygostyle.Transparent))
			switch {
			case opts.danger && hi:
				row.Style(mygostyle.Background(pal.dangerFill))
				fg, ic, mut = pal.onDanger, pal.onDanger, pal.onDanger.Alpha(0.84)
			case opts.danger:
				fg, ic = pal.dangerInk, pal.dangerInk
			case hi:
				row.Style(mygostyle.Background(pal.highlight))
				fg, ic, mut, checkCol = pal.onHighlight, pal.onHighlight, pal.onHighlightMuted, pal.onHighlight
			case opts.checked && iconTint.A == 0:
				ic = pal.accent
			}

			ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0)).Children(func() {
				ui.Icon(icon).Style(mygostyle.FontSize(15), mygostyle.TextColor(ic), mygostyle.NoShrink(true))
				ui.Text(label).Style(mygostyle.FontSize(13), mygostyle.TextColor(fg), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
				if opts.checked {
					ui.Icon(iconCheck).Style(mygostyle.FontSize(13.5), mygostyle.TextColor(checkCol), mygostyle.NoShrink(true))
				}
				switch hint {
				case "":
				case "›":
					ui.Icon(iconChevronRight).Style(mygostyle.FontSize(13), mygostyle.TextColor(mut), mygostyle.NoShrink(true))
				default:
					ui.Text(hint).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(mut), mygostyle.NoWrap(true), mygostyle.NoShrink(true))
				}
			})
		})
	})
	return row
}

// gridCell is a 30×28 icon button of the block menus' grids,
// matching bodyContextMenu's quick-format strip geometry and capsule states.
func (e *Editor) gridCell(key string, it insertion, selected, active, pointerAccent bool, pal glassMenuPalette) ui.Element {
	cell := ui.ButtonBase().Key(key).Style(mygostyle.Width(30), mygostyle.Height(28)).Style(mygostyle.Radius(contextRowRadius), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(it.label()).Tooltip(it.tooltip()).KeepFocus()
	hover := hoverSignal(cell)
	cell.Children(func() {
		ui.DynamicOn(hover.Get, func(in bool) {
			cell.Style(mygostyle.Background(mygostyle.Transparent))
			color := pal.icon
			switch {
			case selected:
				cell.Style(mygostyle.Background(pal.highlight))
				color = pal.onHighlight
			case pointerAccent && in:
				cell.Style(mygostyle.Background(pal.highlight))
				color = pal.onHighlight
			case active:
				cell.Style(mygostyle.Background(pal.quickActiveBg))
				color = pal.quickActiveInk
			case in:
				cell.Style(mygostyle.Background(pal.hoverBg))
				color = pal.text
			}

			ui.Icon(it.icon).Style(mygostyle.FontSize(16), mygostyle.TextColor(color))
		})
	})
	return cell
}

// iconGrid lays cells out six to a row, spread across the menu.
func iconGrid[T any](items []T, cell func(i int, item T)) {
	ui.Column().Style(mygostyle.Gap(4), mygostyle.Padding(0, 2, 0, 2), mygostyle.Margin(0, 0, 4, 0)).Children(func() {
		for start := 0; start < len(items); start += gridCols {
			ui.Row().Key(start).Style(mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
				for i := start; i < min(start+gridCols, len(items)); i++ {
					cell(i, items[i])
				}
				for i := len(items); i < start+gridCols; i++ {
					ui.Box().Key(i).Style(mygostyle.Width(30), mygostyle.Height(28))
				}
			})
		}
	})
}

// placeMenu positions a floating menu of size w×h near anchor within the
// window: below by default, flipping above when it would clip the bottom edge,
// keeping strictly to the larger side when neither side fits full height (above
// minSideH) so the anchor stays uncovered, and clamping with maxH so tall menus
// remain reachable via inner scrolling.
func placeMenu(anchor ui.Rect, w, h, gap, windowW, windowH float32) (x, y, maxH float32) {
	const margin = 8
	const minSideH = 180
	windowLimit := max(48, windowH-2*margin)
	x = max(margin, min(anchor.X, windowW-w-12))
	below := anchor.Y + anchor.H + gap
	roomBelow := windowH - margin - below
	roomAbove := anchor.Y - gap - margin
	switch {
	case min(h, windowLimit) <= roomBelow:
		maxH = min(windowLimit, roomBelow)
		y = below
	case min(h, windowLimit) <= roomAbove:
		maxH = min(windowLimit, roomAbove)
		shownH := min(h, maxH)
		y = anchor.Y - shownH - gap
	case max(roomAbove, roomBelow) >= minSideH:
		if roomAbove > roomBelow {
			maxH = min(windowLimit, roomAbove)
			shownH := min(h, maxH)
			y = max(margin, anchor.Y-shownH-gap)
		} else {
			maxH = min(windowLimit, roomBelow)
			y = below
		}
	default:
		maxH = windowLimit
		shownH := min(h, maxH)
		if roomAbove > roomBelow {
			y = max(margin, anchor.Y-shownH-gap)
		} else {
			y = min(below, windowH-margin-shownH)
		}
		y = max(margin, min(y, windowH-margin-shownH))
	}
	return x, y, maxH
}

func slashDefaultMenuHeight(entries []slashEntry) float32 {
	// Outer border (2) + inner vertical padding (12).
	h := float32(14)
	gridCount, directCount, subCount := 0, 0, 0
	for _, en := range entries {
		switch {
		case en.grid:
			gridCount++
		case en.submenu != nil:
			subCount++
		default:
			directCount++
		}
	}
	sections := 0
	if gridCount > 0 {
		rows := (gridCount + gridCols - 1) / gridCols
		h += float32(rows)*28 + float32(rows-1)*2 + 2 // 28 icon cell + 2 row gap + 2 vertical strip padding
		sections++
	}
	if directCount > 0 {
		h += float32(directCount)*contextRowHeight + float32(directCount-1)*2
		sections++
	}
	if subCount > 0 {
		h += float32(subCount)*contextRowHeight + float32(subCount-1)*2
		sections++
	}
	if sections > 1 {
		// Gap(2) + glassMenuSeparator(1+3+3=7) + Gap(2) per section break.
		h += float32(sections-1) * 11
	}
	return h
}

func slashSubmenuHeight(sub *slashSubmenu) float32 {
	if sub == nil || len(sub.items) == 0 {
		return 44
	}
	n := len(sub.items)
	return float32(14) + float32(n)*contextRowHeight + float32(n-1)*2
}

func findSlashSubmenu(entries []slashEntry, id string) (*slashSubmenu, int) {
	if id == "" {
		return nil, -1
	}
	for i, en := range entries {
		if en.submenu != nil && en.submenu.id == id {
			return en.submenu, i
		}
	}
	return nil, -1
}

// slashQuickButton is a 34×28 quick-insert icon button in the slash menu's top
// 2×6 quick strip. The highlight pill is painted behind the strip by
// paintGlassMenuPill.
func (e *Editor) slashQuickButton(key string, it insertion, selected bool, pal glassMenuPalette) ui.Element {
	btn := ui.ButtonBase().Key(key).Style(mygostyle.Width(34), mygostyle.Height(28)).Style(mygostyle.Radius(contextRowRadius), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(it.label()).Tooltip(it.tooltip()).KeepFocus()
	ic := pal.icon
	if selected {
		ic = pal.onHighlight
	}
	btn.Children(func() {
		ui.Icon(it.icon).Style(mygostyle.FontSize(16), mygostyle.TextColor(ic))
	})
	return btn
}

// slashMenuRow is a 30 tall Liquid Glass row matching bodyContextMenu: 15px
// Lucide icon, 13px label, optional muted shortcut hint or submenu chevron.
// Highlight fills are painted behind the row by paintGlassMenuPill.
func (e *Editor) slashMenuRow(key string, icon *ui.SVG, iconTint mygostyle.Color, label, hint, tip string, selected, dimmed, submenu bool, pal glassMenuPalette) ui.Element {
	row := ui.ButtonBase().Key(key).Style(mygostyle.Height(contextRowHeight), mygostyle.Padding(0, 10), mygostyle.Radius(contextRowRadius), mygostyle.Cursor(mygostyle.CursorPointer)).KeepFocus().Label(label)
	if tip != "" {
		row.Tooltip(tip)
	}
	fg, ic, mut := pal.text, iconTint, pal.muted
	if ic.A == 0 {
		ic = pal.icon
	}
	if selected && !dimmed {
		fg, ic, mut = pal.onHighlight, pal.onHighlight, pal.onHighlightMuted
	}
	row.Children(func() {
		ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(10), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0)).Children(func() {
			ui.Icon(icon).Style(mygostyle.FontSize(15), mygostyle.TextColor(ic), mygostyle.NoShrink(true))
			ui.Text(label).Style(mygostyle.FontSize(13), mygostyle.TextColor(fg), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
			if hint != "" {
				ui.Text(hint).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(mut), mygostyle.NoWrap(true), mygostyle.NoShrink(true), mygostyle.MarginStart(12))
			}
			if submenu {
				ui.Icon(iconChevronRight).Style(mygostyle.FontSize(13), mygostyle.TextColor(mut), mygostyle.NoShrink(true))
			}
		})
	})
	return row
}

// slashMenu is the "/" menu at the caret: a compact Liquid Glass panel matching
// bodyContextMenu with a single-row quick-insert strip, direct frequent items,
// cascading side submenus, a sliding highlight pill, and flattened live search.
func (e *Editor) slashMenu(surface ui.Element) {
	c := ui.Current()
	if !e.slashOpen || !e.focused {
		return
	}

	bounds := e.surfaceBounds(surface)
	caret, _, _ := e.BoundsForRange(e.Selection().Range)
	entries := e.slashEntries()
	filtered := strings.TrimSpace(e.slashQuery) != ""
	if len(entries) == 0 {
		e.slashIndex = 0
		e.resetSlashSub()
	} else {
		e.slashIndex = max(0, min(e.slashIndex, len(entries)-1))
	}

	activeSub, _ := findSlashSubmenu(entries, e.slashSub)
	if filtered || activeSub == nil {
		e.resetSlashSub()
		activeSub = nil
	} else if e.slashSubIndex >= len(activeSub.items) {
		e.slashSubIndex = len(activeSub.items) - 1
	}

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	var naturalH float32
	if filtered {
		naturalH = min(float32(slashMaxH), float32(max(1, len(entries)))*(contextRowHeight+2)+12)
	} else {
		naturalH = slashDefaultMenuHeight(entries)
	}
	anchor := ui.Rect{X: bounds.X + caret.X, Y: bounds.Y + caret.Y, W: caret.W, H: caret.H}
	x, y, maxH := placeMenu(anchor, menuWidth, naturalH, 4, windowW, windowH)

	themedOverlay(func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).PassThrough(true).OnPressOutside(func() {
			if e.slashSub != "" {
				e.resetSlashSub()
				e.invalidate()
			}
		}).Children(func() {
			menu := ui.Column().Key("slash-menu").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(x), mygostyle.Top(y), mygostyle.Width(menuWidth))
			mainFrame := &glassMenuPanelFrame{level: 0}
			mainPill := &e.slashMainPill
			subHasHi := activeSub != nil && e.slashSubIndex >= 0

			var pal glassMenuPalette
			panel, pal := e.glassPopover(menu, func(pt *ui.Painter, r ui.Rect) {
				tgt := mainFrame.resolveTarget(r, subHasHi, pal.highlight, pal.dangerFill, pal.parentHover)
				paintGlassMenuPill(pt, r, contextMenuRadius, mainPill, tgt)
			})

			pointMain := func(index int) {
				en := entries[index]
				sub := ""
				if en.submenu != nil {
					sub = en.submenu.id
				}
				if e.slashIndex == index && e.slashSub == sub && e.slashSubIndex == -1 && !e.slashSubKey {
					return
				}
				e.slashIndex = index
				e.slashSub = sub
				e.slashSubIndex = -1
				e.slashSubKey = false
				e.invalidate()
			}
			var subTriggerEl ui.Element
			var subTriggerOffset float32

			panel.Children(func() {
				ui.ScrollView().Key("slash-scroll").Style(mygostyle.MaxHeight(min(float32(slashMaxH), maxH) - 2)).TrackScroll(e.slashScroll.Track()).Children(func() {
					topAnchor := ui.Box().Key("slash-top").Style(mygostyle.Height(0))
					var selectedEl ui.Element
					var hasSelected bool
					ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
						if len(entries) == 0 {
							ui.Row().Style(mygostyle.Height(contextRowHeight), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center)).Children(func() {
								ui.Text(i18n.T("未能找到相关结果")).Style(mygostyle.FontSize(13), mygostyle.TextColor(pal.muted))
							})
							return
						}
						run := func(it insertion) { e.insertItem(it) }
						var grid []int
						for i, en := range entries {
							if en.grid {
								grid = append(grid, i)
							}
						}
						yOff := float32(7) // 1px border + 6px top padding
						if len(grid) > 0 {
							rows := (len(grid) + gridCols - 1) / gridCols
							ui.Column().Key("slash-quick").Style(mygostyle.Gap(2), mygostyle.Padding(1, 2)).Children(func() {
								for start := 0; start < len(grid); start += gridCols {
									ui.Row().Key(start).Style(mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Align(mygostyle.Center)).Children(func() {
										for _, i := range grid[start:min(start+gridCols, len(grid))] {
											it := entries[i].item
											selected := i == e.slashIndex
											btn := e.slashQuickButton("slash:"+it.label(), it, selected, pal)
											if selected {
												mainFrame.hasHi = true
												mainFrame.hiItem = btn
												mainFrame.hiRow = i
												selectedEl, hasSelected = btn, true
											}
											btn.OnPointerMove(func(_, _ float32) { pointMain(i) })
											btn.OnClick(func() {
												run(it)
											})
										}
										for pad := len(grid); pad < start+gridCols; pad++ {
											ui.Box().Key(pad).Style(mygostyle.Width(34), mygostyle.Height(28))
										}
									})
								}
							})
							yOff += float32(rows)*28 + float32(rows-1)*2 + 2
							if len(grid) < len(entries) {
								glassMenuSeparator(pal)
								yOff += 11
							}
						}

						prevSub := false
						seenDirect := false
						for i, en := range entries {
							if en.grid {
								continue
							}
							if en.submenu != nil && !prevSub && seenDirect {
								glassMenuSeparator(pal)
								yOff += 11
							}
							selected := i == e.slashIndex
							var row ui.Element
							if en.submenu != nil {
								prevSub = true
								sub := en.submenu
								dimmed := selected && subHasHi && activeSub != nil && sub.id == activeSub.id
								row = e.slashMenuRow("slash-sub:"+sub.id, sub.icon, mygostyle.Color{}, sub.label(), "", "", selected, dimmed, true, pal)
								if activeSub != nil && sub.id == activeSub.id {
									subTriggerEl = row
									subTriggerOffset = yOff
								}
								row.OnClick(func() {
									e.slashIndex = i
									e.slashSub = sub.id
									e.slashSubIndex = 0
									e.slashSubKey = true
									e.updateAfter(0)
								})
							} else {
								seenDirect = true
								it := en.item
								row = e.slashMenuRow("slash-row:"+it.label(), it.icon, e.tint(it.tint), it.label(), it.hint, it.rowTooltip(), selected, false, false, pal)
								row.OnClick(func() {
									run(it)
								})
							}
							if selected {
								mainFrame.hasHi = true
								mainFrame.hiItem = row
								mainFrame.hiRow = i
								selectedEl, hasSelected = row, true
							}
							row.OnPointerMove(func(_, _ float32) { pointMain(i) })
							yOff += contextRowHeight + 2
						}
					})
					bottomAnchor := ui.Box().Key("slash-bottom").Style(mygostyle.Height(0))
					if e.slashReveal {
						e.slashReveal = false
						if len(entries) > 0 {
							if e.slashIndex == 0 || entries[e.slashIndex].grid {
								topAnchor.ScrollIntoView(ui.ScrollIntoViewOptions{})
							} else if e.slashIndex == len(entries)-1 {
								bottomAnchor.ScrollIntoView(ui.ScrollIntoViewOptions{})
							}
							if hasSelected {
								selectedEl.ScrollIntoView(ui.ScrollIntoViewOptions{})
							}
						}
					}
				})
			})

			var subMenu ui.Element
			if activeSub != nil {
				triggerY := y + subTriggerOffset - e.slashScroll.Y()
				if b := subTriggerEl.LayoutBounds(); b.H > 0 {
					triggerY = b.Y
				}
				sideX := x + menuWidth + 4
				if sideX+slashSubMenuWidth > windowW-8 {
					if x-slashSubMenuWidth-4 >= 8 {
						sideX = x - slashSubMenuWidth - 4
					} else {
						sideX = max(8, windowW-slashSubMenuWidth-8)
					}
				}
				sideMaxH := max(48, windowH-16)
				sideH := min(slashSubmenuHeight(activeSub), sideMaxH)
				alignedY := triggerY - 7
				sideY := max(8, min(alignedY, windowH-8-sideH))

				subMenu = ui.Column().Key("slash-submenu-"+activeSub.id).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(sideX), mygostyle.Top(sideY), mygostyle.Width(slashSubMenuWidth))
				subFrame := &glassMenuPanelFrame{level: 1}
				subPill := &e.slashSubPill
				subPanel, _ := e.glassPopover(subMenu, func(pt *ui.Painter, r ui.Rect) {
					tgt := subFrame.resolveTarget(r, false, pal.highlight, pal.dangerFill, pal.parentHover)
					paintGlassMenuPill(pt, r, contextMenuRadius, subPill, tgt)
				})
				subPanel.Children(func() {
					ui.ScrollView().Key("slash-sub-scroll").Style(mygostyle.MaxHeight(sideMaxH - 2)).Children(func() {
						ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
							for si, it := range activeSub.items {
								selected := si == e.slashSubIndex
								row := e.slashMenuRow("slash-sub-row:"+it.label(), it.icon, e.tint(it.tint), it.label(), it.hint, it.rowTooltip(), selected, false, false, pal)
								if selected {
									subFrame.hasHi = true
									subFrame.hiItem = row
									subFrame.hiRow = si
								}
								row.OnPointerMove(func(_, _ float32) {
									if e.slashSubIndex != si || e.slashSubKey {
										e.slashSubIndex = si
										e.slashSubKey = false
										e.invalidate()
									}
								})
								row.OnClick(func() {
									e.insertItem(it)
								})
							}
						})
					})
				})
			}

		})
	})
}

// slashKeys moves through the slash menu: Left/Right step across the top quick
// strip or open/close cascading submenus (while letting the caret move inside
// a filtered query), Up/Down step across rows, Enter runs or opens, Escape
// closes the active submenu first and then dismisses the menu.
func (e *Editor) slashKeys(ev canvasinput.Event) bool {
	if !e.slashOpen || e.mark != nil || ev.Mods != 0 {
		return false
	}
	entries := e.slashEntries()
	filtered := strings.TrimSpace(e.slashQuery) != ""
	activeSub, _ := findSlashSubmenu(entries, e.slashSub)
	if filtered || activeSub == nil {
		activeSub = nil
	}

	// Keyboard navigation inside an active submenu.
	if activeSub != nil && e.slashSubIndex >= 0 {
		switch ev.Key {
		case ui.KeyEscape, ui.KeyLeft:
			e.resetSlashSub()
		case ui.KeyDown:
			e.slashSubIndex = min(len(activeSub.items)-1, e.slashSubIndex+1)
			e.slashSubKey = true
		case ui.KeyUp:
			e.slashSubIndex = max(0, e.slashSubIndex-1)
			e.slashSubKey = true
		case ui.KeyRight:
			return true
		case ui.KeyEnter:
			idx := max(0, min(e.slashSubIndex, len(activeSub.items)-1))
			e.insertItem(activeSub.items[idx])
		default:
			return false
		}
		return true
	}

	gridCount := 0
	for _, en := range entries {
		if !en.grid {
			break
		}
		gridCount++
	}

	switch ev.Key {
	case ui.KeyEscape:
		e.dismissSlash(e.Engine.LeafAt(e.Caret).Block.ID)
	case ui.KeyDown:
		if len(entries) == 0 {
			return false
		}
		e.resetSlashSub()
		if entries[e.slashIndex].grid {
			if e.slashIndex+gridCols < gridCount {
				e.slashIndex += gridCols
			} else if gridCount < len(entries) {
				e.slashIndex = gridCount
			}
		} else {
			e.slashIndex = min(len(entries)-1, e.slashIndex+1)
		}
		e.slashReveal = true
	case ui.KeyUp:
		if len(entries) == 0 {
			return false
		}
		e.resetSlashSub()
		if entries[e.slashIndex].grid {
			if e.slashIndex >= gridCols {
				e.slashIndex -= gridCols
			} else {
				e.slashIndex = 0
			}
		} else if gridCount > 0 && e.slashIndex == gridCount {
			lastRowStart := ((gridCount - 1) / gridCols) * gridCols
			e.slashIndex = lastRowStart
		} else {
			e.slashIndex = max(0, e.slashIndex-1)
		}
		e.slashReveal = true
	case ui.KeyRight:
		if len(entries) == 0 {
			return false
		}
		if entries[e.slashIndex].grid {
			e.resetSlashSub()
			if e.slashIndex+1 < gridCount {
				e.slashIndex++
			}
			e.slashReveal = true
		} else if entries[e.slashIndex].submenu != nil {
			e.slashSub = entries[e.slashIndex].submenu.id
			e.slashSubIndex = 0
			e.slashSubKey = true
		} else if filtered {
			return false
		}
	case ui.KeyLeft:
		if len(entries) == 0 {
			return false
		}
		if entries[e.slashIndex].grid {
			e.resetSlashSub()
			e.slashIndex = max(0, e.slashIndex-1)
			e.slashReveal = true
		} else if filtered {
			return false
		} else if e.slashSub != "" {
			e.resetSlashSub()
		}
	case ui.KeyEnter:
		if len(entries) == 0 {
			return false
		}
		idx := max(0, min(e.slashIndex, len(entries)-1))
		if entries[idx].submenu != nil {
			e.slashSub = entries[idx].submenu.id
			e.slashSubIndex = 0
			e.slashSubKey = true
			return true
		}
		e.insertItem(entries[idx].item)
	default:
		return false
	}
	return true
}

// turnItems are the block types a block can turn into from its menu:
// none for a table or rule; code and callouts lose the kinds that cannot
// hold them.
func turnItems(b *document.Block) []insertion {
	var out []insertion
	switch b.Kind {
	case "paragraph", "heading", "bullet", "numbered", "task", "quote", "code", "callout":
	default:
		return nil
	}
	for _, it := range insertions {
		switch {
		case it.kind == "rule" || it.kind == "table" || it.kind == "columns" || it.kind == "image" || it.kind == "pdf" || it.kind == "mermaid-flow" || it.kind == "mermaid-seq" || it.kind == "mermaid-state" || it.kind == "mermaid-timeline" || it.kind == "whiteboard" || it.kind == "db-link" || it.kind == "db-new":
		case b.Kind == "code" && it.kind == "callout":
		case b.Kind == "callout" && (it.kind == "code" || it.kind == "quote"):
		default:
			out = append(out, it)
		}
	}
	return out
}

// sameKind reports whether b already is it.
func sameKind(b *document.Block, it insertion) bool {
	return b.Kind == it.kind && (it.kind != "heading" || b.Level == it.level)
}

// blockMenuHeight returns the natural outer height of the block menu for b.
func (e *Editor) blockMenuHeight(b *document.Block) float32 {
	// Border(1) + inner Padding(6), 8 base rows (32) + 3 separators (7) + 10 inner gaps (2).
	h := float32(311)
	if items := turnItems(b); len(items) > 0 {
		rows := (len(items) + gridCols - 1) / gridCols
		h += float32(rows)*32 + 11
	}
	if b.Kind == "callout" {
		h += 34
	}
	if document.AllowsBlockBackground(b.Kind) {
		h += 34
	}
	if b.Kind == "numbered" {
		h += 34
	}
	if b.Kind == "table" && len(b.Widths) > 0 {
		h += 34
	}
	if isNormalCodeBlock(b) {
		h += 68
		if CanFormatCodeLanguage(b.Language) && strings.TrimSpace(b.Text()) != "" {
			h += 34
		}
		if idx, ok := e.rowIDs[b.ID]; ok && !b.Folded && e.indexedRow(idx).codeExpandable {
			h += 34
		}
	}
	if e.bookmarks.toggle != nil {
		h += 34
	}
	return h
}

// blockSideMenuHeight returns the natural outer height of a block menu's side
// submenu panel.
func blockSideMenuHeight(b *document.Block, sub string) float32 {
	if sub == "color" {
		return 72
	}
	if sub == "bg" {
		return 108
	}
	if sub == "listnum" {
		return 114
	}
	h := float32(80)
	if b.Kind != "code" && b.Kind != "callout" && b.Kind != "rule" && b.Kind != "table" && b.Kind != "columns" {
		h += 111
	}
	return h
}

// blockMenu is the menu of the block whose handle was clicked: its type as
// an icon grid, indent and alignment, color, then cut, copy and delete.
func (e *Editor) blockMenu(surface ui.Element) {
	c := ui.Current()
	if !e.menuOpen {
		return
	}
	b := e.blockByID(e.menuID)
	var handle *blockHandle
	for i := range e.handles {
		if e.handles[i].id == e.menuID {
			handle = &e.handles[i]
		}
	}
	if b == nil || handle == nil {
		e.menuOpen = false
		return
	}
	if len(e.blocks.ids) > 1 && e.blockSelected(e.menuID) {
		e.blocksMenu(surface, handle)
		return
	}
	bounds := e.surfaceBounds(surface)
	id := e.menuID
	done := func() { e.menuOpen, e.menuSub = false, ""; e.Focus(); e.sync() }
	act := func(run func()) func() { return func() { run(); done() } }

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	anchor := ui.Rect{
		X: bounds.X + handle.rect.X,
		Y: bounds.Y + handle.rect.Y + e.ownerVisualDY(handle.id),
		W: handle.rect.W,
		H: handle.rect.H,
	}
	x, y, maxH := placeMenu(anchor, menuWidth, e.blockMenuHeight(b), 4, windowW, windowH)
	themedOverlay(func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).PassThrough(true).OnPressOutside(func() { e.menuOpen = false; e.menuSub = ""; e.invalidate() }).Children(func() {
			menu := ui.Column().Key("block-menu").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(x), mygostyle.Top(y), mygostyle.Width(menuWidth))
			panel, pal := e.glassPopover(menu)
			panel.Children(func() {
				ui.ScrollView().Key("block-menu-scroll").Style(mygostyle.MaxHeight(maxH - 2)).TrackScroll(e.menuScroll.Track()).Children(func() {
					ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
						if items := turnItems(b); len(items) > 0 {
							iconGrid(items, func(_ int, it insertion) {
								e.gridCell("turn:"+it.label(), it, false, sameKind(b, it), true, pal).OnClick(func() {
									e.Engine.FocusBlock(id)
									e.sync()
									e.insertItem(it)
									done()
								})
							})
							glassMenuSeparator(pal)
						}
						hover := func(row ui.Element, sub string) ui.Element {
							choose := func() {
								if e.menuSub != sub {
									e.menuSub = sub
									e.invalidate()
								}
							}
							row.OnPointerMove(func(_, _ float32) { choose() })
							if sub != "" {
								row.OnClick(choose)
							}
							return row
						}
						hover(e.glassMenuRow("bm-indent", iconIndent, mygostyle.Color{}, i18n.T("缩进和对齐"), "›", glassRowOpts{subOpen: e.menuSub == "indent"}, pal), "indent")
						if b.Kind == "callout" {
							hover(e.glassMenuRow("bm-color", iconPalette, mygostyle.Color{}, i18n.T("颜色"), "›", glassRowOpts{subOpen: e.menuSub == "color"}, pal), "color")
						}
						if document.AllowsBlockBackground(b.Kind) {
							hover(e.glassMenuRow("bm-bg", iconPaintBucket, mygostyle.Color{}, i18n.T("背景颜色"), "›", glassRowOpts{subOpen: e.menuSub == "bg"}, pal), "bg")
						}
						if b.Kind == "numbered" {
							hover(e.glassMenuRow("bm-listnum", iconOrdered, mygostyle.Color{}, i18n.T("编号设置"), "›", glassRowOpts{subOpen: e.menuSub == "listnum"}, pal), "listnum")
						}
						if b.Kind == "table" && len(b.Widths) > 0 {
							hover(e.glassMenuRow("bm-table-auto-widths", iconRotateCcw, mygostyle.Color{}, i18n.T("恢复自动列宽"), "", glassRowOpts{}, pal), "").OnClick(func() {
								act(func() { e.Engine.SetWidths(id, nil) })()
							})
						}
						if isNormalCodeBlock(b) {
							foldLabel := i18n.T("折叠代码")
							foldIcon := iconChevron
							if b.Folded {
								foldLabel = i18n.T("展开代码")
								foldIcon = iconChevronRight
							}
							hover(e.glassMenuRow("bm-code-fold", foldIcon, mygostyle.Color{}, foldLabel, "", glassRowOpts{}, pal), "").OnClick(func() {
								act(func() { e.ToggleCodeFold(id) })()
							})
							hover(e.glassMenuRow("bm-wrap", iconWrapText, mygostyle.Color{}, i18n.T("自动换行"), "", glassRowOpts{checked: !e.isCodeNoWrap(b)}, pal), "").OnClick(func() {
								act(func() { e.ToggleCodeWrap(id) })()
							})
							if CanFormatCodeLanguage(b.Language) && strings.TrimSpace(b.Text()) != "" {
								hover(e.glassMenuRow("bm-format", iconSparkles, mygostyle.Color{}, i18n.T("格式化代码"), "", glassRowOpts{}, pal), "").OnClick(func() {
									act(func() { e.FormatCodeBlock(id) })()
								})
							}
							if idx, ok := e.rowIDs[id]; ok && !b.Folded && e.indexedRow(idx).codeExpandable {
								label := i18n.T("收起代码")
								if e.indexedRow(idx).codeCompact {
									label = i18n.T("展开完整代码")
								}
								hover(e.glassMenuRow("bm-code-expand", iconChevron, mygostyle.Color{}, label, "", glassRowOpts{}, pal), "").OnClick(func() {
									act(func() { e.ToggleCodeExpand(id) })()
								})
							}
						}
						glassMenuSeparator(pal)
						for _, row := range []struct {
							key, label string
							icon       *ui.SVG
							danger     bool
							run        func()
						}{
							{"bm-cut", i18n.T("剪切"), iconScissors, false, func() { e.copyBlockContent(id); e.Engine.DeleteBlock(id) }},
							{"bm-copy", i18n.T("复制"), iconCopy, false, func() { e.copyBlockContent(id) }},
							{"bm-duplicate", i18n.T("创建副本"), iconDuplicate, false, func() { e.Engine.Duplicate(id) }},
							{"bm-delete", i18n.T("删除"), iconTrash, true, func() { e.Engine.DeleteBlock(id) }},
						} {
							hover(e.glassMenuRow(row.key, row.icon, mygostyle.Color{}, row.label, "", glassRowOpts{danger: row.danger}, pal), "").OnClick(func() {
								act(row.run)()
							})
						}
						glassMenuSeparator(pal)
						for _, row := range []struct {
							key, label string
							icon       *ui.SVG
							delta      int
						}{{"bm-up", i18n.T("上移"), iconArrowUp, -1}, {"bm-down", i18n.T("下移"), iconArrowDown, 1}} {
							hover(e.glassMenuRow(row.key, row.icon, mygostyle.Color{}, row.label, "", glassRowOpts{}, pal), "").OnClick(func() {
								act(func() { e.Engine.ShiftBlocks([]string{id}, row.delta) })()
							})
						}
						glassMenuSeparator(pal)
						if e.bookmarks.toggle != nil {
							bookmarkID := firstBookmarkBlock(b).ID
							_, marked := e.bookmarks.marks[bookmarkID]
							bmIcon := iconBookmark
							bmTint := mygostyle.Color{}
							label := i18n.T("添加书签")
							if marked {
								bmIcon = iconBookmarkFilled
								bmTint = pal.accent
								label = i18n.T("移除书签")
							}
							hover(e.glassMenuRow("bm-bookmark", bmIcon, bmTint, label, e.bookmarks.key, glassRowOpts{}, pal), "").OnClick(func() {
								toggle := e.bookmarks.toggle
								act(func() { toggle(bookmarkID) })()
							})
						}
						hover(e.glassMenuRow("bm-add", iconSquarePlus, mygostyle.Color{}, i18n.T("在下方添加"), "", glassRowOpts{}, pal), "").OnClick(func() {
							e.menuOpen, e.menuSub = false, ""
							e.insertAfter(id)
						})
					})
				})
			})

			// The side panel of a "›" row opens beside the menu, flipping to the
			// opposite side or clamping inside the window when space is tight.
			if e.menuSub != "" {
				rowOffset := float32(7)
				if n := len(turnItems(b)); n > 0 {
					rowOffset += float32((n+gridCols-1)/gridCols)*32 + 11
				}
				if e.menuSub == "color" || e.menuSub == "bg" {
					rowOffset += 34
				} else if e.menuSub == "listnum" {
					rowOffset += 34
					if document.AllowsBlockBackground(b.Kind) {
						rowOffset += 34
					}
				}
				sideX := x + menuWidth + 4
				if sideX+menuWidth > windowW-8 {
					if x-menuWidth-4 >= 8 {
						sideX = x - menuWidth - 4
					} else {
						sideX = max(8, windowW-menuWidth-8)
					}
				}
				sideMaxH := max(48, windowH-16)
				sideH := min(blockSideMenuHeight(b, e.menuSub), sideMaxH)
				alignedY := max(y, y+rowOffset-7-e.menuScroll.Y())
				sideY := max(8, min(alignedY, windowH-8-sideH))
				side := ui.Column().Key("block-menu-side").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(sideX), mygostyle.Top(sideY), mygostyle.Width(menuWidth))
				sidePanel, _ := e.glassPopover(side)
				sidePanel.Children(func() {
					ui.ScrollView().Key("block-menu-side-scroll").Style(mygostyle.MaxHeight(sideMaxH - 2)).Children(func() {
						ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
							switch e.menuSub {
							case "indent":
								if b.Kind != "code" && b.Kind != "callout" && b.Kind != "rule" && b.Kind != "table" && b.Kind != "columns" {
									for _, a := range []struct{ key, label, value string }{{"al-l", i18n.T("左对齐"), "left"}, {"al-c", i18n.T("居中对齐"), "center"}, {"al-r", i18n.T("右对齐"), "right"}} {
										on := b.Align == a.value || a.value == "left" && b.Align == ""
										icon := map[string]*ui.SVG{"left": iconAlignLeft, "center": iconAlignCenter, "right": iconAlignRight}[a.value]
										e.glassMenuRow(a.key, icon, mygostyle.Color{}, a.label, "", glassRowOpts{checked: on}, pal).OnClick(func() {
											act(func() { e.Engine.FocusBlock(id); e.Engine.Align(a.value) })()
										})
									}
									glassMenuSeparator(pal)
								}
								e.glassMenuRow("in-inc", iconIndent, mygostyle.Color{}, i18n.T("增加缩进"), "Tab", glassRowOpts{}, pal).OnClick(func() {
									act(func() { e.Engine.FocusBlock(id); e.Engine.Indent(1) })()
								})
								e.glassMenuRow("in-dec", iconOutdent, mygostyle.Color{}, i18n.T("减少缩进"), "Shift + Tab", glassRowOpts{}, pal).OnClick(func() {
									act(func() { e.Engine.FocusBlock(id); e.Engine.Indent(-1) })()
								})
							case "color":
								ui.Text(i18n.T("高亮块颜色")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(pal.muted), mygostyle.Padding(2, 4, 4, 4))
								e.colorSwatches(id, done)
							case "bg":
								ui.Text(i18n.T("背景颜色")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(pal.muted), mygostyle.Padding(2, 4, 4, 4))
								e.blockBgSwatches(b.Background, func(name string) {
									act(func() { e.Engine.SetBlockBackground(id, name) })()
								})
							case "listnum":
								_, curNum, prevNum, adjacent := e.listNumInfo(id)
								if prevNum > 0 && (!adjacent || b.Start > 0) {
									hint := e.numberedMarkerWithOrdinal(b.ID, b.Indent, prevNum+1)
									e.glassMenuRow("ln-side-continue", iconOrdered, mygostyle.Color{}, i18n.T("继续之前的编号"), hint, glassRowOpts{}, pal).OnClick(func() {
										act(func() { e.Engine.ContinueListNumbering(id) })()
									})
								}
								if curNum > 1 {
									hint := e.numberedMarkerWithOrdinal(b.ID, b.Indent, 1)
									e.glassMenuRow("ln-side-restart", iconSquarePlus, mygostyle.Color{}, i18n.T("开始新列表"), hint, glassRowOpts{}, pal).OnClick(func() {
										act(func() { e.Engine.SetListStart(id, 1) })()
									})
								}
								e.glassMenuRow("ln-side-edit", iconPencil, mygostyle.Color{}, i18n.T("修改编号值…"), "", glassRowOpts{}, pal).OnClick(func() {
									mr := anchor
									if idx, ok := e.rowIDs[id]; ok {
										r := *e.indexedRow(idx)
										if box := e.numberedMarkerRect(r); box.W > 0 {
											dx, dy := e.visualOffset(r)
											box.X += dx
											box.Y += dy
											mr = box
										}
									}
									e.openListNumPopover(id, curNum, mr, true)
								})
							}
						})
					})
				})

			}
		})
	})
}

// copyBlockContent puts block id on the clipboard with ArcMD's structured
// fragment without changing the user's selection.
func (e *Editor) copyBlockContent(id string) {
	start, end := -1, -1
	for _, leaf := range e.Doc.Leaves() {
		if leaf.Block.ID == id || leaf.Owner == id {
			if start < 0 {
				start = leaf.Start
			}
			end = leaf.End
		}
	}

	if start < 0 || e.services == nil {
		return
	}
	anchor, caret := e.Positions()
	explicit := e.Explicit
	e.SetSelection(start, end)
	e.copySelection(e.services.WriteClipboard)
	e.SetSelection(anchor, caret)
	e.Explicit = explicit
}

func (e *Editor) selMenuOpen() bool { return e.selTurnOpen || e.selAlignOpen }

// selectionBar floats over selected text once the pointer lets go:
// block type and alignment menus, the marks, the
// link, then the block's other actions.
func (e *Editor) selectionBar(surface ui.Element) {
	c := ui.Current()
	sel := e.Selection().Range
	menuWasOpen := e.selMenuOpen()
	canFormat := e.canInlineFormat()
	canComment := e.onCommentSelection != nil && e.CanCommentSelection()
	// TeX source has no rich-text marks, and the bar can cover its popover.
	if (!e.focused && !menuWasOpen) || sel.Start == sel.End || e.dragging || e.inlineEditing != "" || e.slashOpen || e.mark != nil || e.menuOpen || e.linkOpen || e.ctxMenuOpen || (!canFormat && !canComment) {
		e.selTurnOpen, e.selAlignOpen = false, false
		e.annotatePanel = false
		return
	}
	if _, _, across := e.cellRange(); across {
		// Cells selected across get the cell toolbar instead.
		e.selTurnOpen, e.selAlignOpen = false, false
		e.annotatePanel = false
		return
	}
	first, _, ok := e.BoundsForRange(ui.TextInputRange{Start: sel.Start, End: sel.Start})
	if !ok {
		return
	}
	last, _, _ := e.BoundsForRange(ui.TextInputRange{Start: sel.End, End: sel.End})
	bounds := surface.Bounds()
	width, height := float32(454), float32(42)
	if !canFormat {
		width = 40
	} else {
		if e.createCard != nil {
			width += 30
		}
		if canComment {
			width += 32
		}
	}

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	x := max(8, min(bounds.X+first.X-12, windowW-width-12))
	if first.Y == last.Y {
		// One line: centered over it, but not left of the text column,
		// which would put it over the sidebar.
		x = max(8, min(max(bounds.X+(first.X+last.X)/2-width/2, bounds.X+e.padding-12), windowW-width-12))
	}
	selectionTop := func() float32 {
		sb := e.surfaceBounds(surface)
		sy := min(max(0, e.Scroll.Y()), e.outlineState.scrollMax)
		// Above the selection's first line while that stays in view, else below
		// its last; a selection taller than the view keeps the bar at the
		// view's top edge rather than off it, over the text it marks.
		top, bottom := sb.Y+sy, sb.Y+sy+e.viewport
		y := sb.Y + first.Y - height - 5
		if y < top+4 {
			y = sb.Y + last.Y + last.H + 5
			if y+height > bottom-4 {
				y = top + 8
			}
		}
		return y
	}
	leaf := e.Engine.LeafAt(e.Caret)
	style := e.Engine.CurrentStyle()
	themedOverlay(func() {
		bar := ui.Row().Key("selection-bar").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(x), mygostyle.Top(selectionTop), mygostyle.Height(height), mygostyle.Padding(0, 8, 0, 8), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center))

		commentTip := fmt.Sprintf("%s (%s)", i18n.T("添加批注"), (Combo{Mods: ui.Cmd | ui.Alt, Key: ui.KeyC}).Label())
		e.popover(bar).Children(func() {
			if !canFormat {
				if canComment {
					markButton(e.page, "float:comment", iconMessageSquareText, commentTip, false).OnClick(func() {
						e.TriggerCommentSelection()
					})
				}
				return
			}
			drop := func(key, tip string, icon *ui.SVG, open *bool, build func(m *PopupMenu)) {
				was := *open
				shown := ui.NewSignal(was)
				parts := ui.MenuBase(shown)
				b := parts.Trigger
				b.Key(key).Style(mygostyle.Width(44), mygostyle.Height(24)).Style(mygostyle.Radius(4), mygostyle.Cursor(mygostyle.CursorPointer)).Label(tip).Tooltip(tip).KeepFocus()
				b.Style(mygostyle.Hover(mygostyle.Background(e.page.Hover)))
				if was {
					b.Style(mygostyle.Background(e.page.Hover))
				}
				opts := GlassPopoverMenuButtonOptions(c.Theme(), e.page, ui.PopoverMenuButtonOptions{Open: shown})
				GlassPopupPage(parts, opts, func() Page { return e.page }, nil, nil, build)
				ui.Watch(shown.Get, func(on, prev bool) {
					*open = on
					if on && !prev {
						DismissNativeIME()
						e.annotatePanel = false
					}
					if !on && prev && !e.focused {
						surface.Focus(ui.FocusOptions{PreventScroll: true})
					}
				})
				b.Children(func() {
					ui.Row().Style(mygostyle.Grow(1), mygostyle.Gap(6), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
						ui.Icon(icon).Style(mygostyle.FontSize(18), mygostyle.TextColor(e.page.CodeText))
						ui.Icon(iconChevron).Style(mygostyle.FontSize(12), mygostyle.TextColor(e.page.Placeholder))
					})
				})
			}
			sep := func() {
				ui.Box().Style(mygostyle.Width(1), mygostyle.Height(20)).Style(mygostyle.Background(mygostyle.Palette.Border))
			}
			drop("float:turn", i18n.T("转换为"), kindIcon(leaf.Block), &e.selTurnOpen, func(m *PopupMenu) {
				for _, it := range turnItems(leaf.Block) {
					GlassChoiceItem(m, it.label(), sameKind(leaf.Block, it)).OnClick(func() {
						e.insertItem(it)
					})
				}
			})
			sep()
			align := map[string]*ui.SVG{"center": iconAlignCenter, "right": iconAlignRight}[leaf.Block.Align]
			if align == nil {
				align = iconAlignLeft
			}
			drop("float:align", i18n.T("对齐方式"), align, &e.selAlignOpen, func(m *PopupMenu) {
				for _, a := range []struct{ name, value string }{{i18n.T("左对齐"), "left"}, {i18n.T("居中对齐"), "center"}, {i18n.T("右对齐"), "right"}} {
					GlassChoiceItem(m, a.name, leaf.Block.Align == a.value || a.value == "left" && leaf.Block.Align == "").OnClick(func() {
						e.Engine.Align(a.value)
						e.Focus()
					})
				}
				if leaf.Block.Kind == "cell" {
					if table, row, col, ok := e.Engine.CellAt(leaf.Block.ID); ok {
						m.Separator()
						cr := document.CellRange{Row0: row, Col0: col, Row1: row, Col1: col}
						for _, va := range []struct{ name, value string }{{i18n.T("顶部对齐"), ""}, {i18n.T("垂直居中"), "middle"}, {i18n.T("底部对齐"), "bottom"}} {
							GlassChoiceItem(m, va.name, normCellVAlign(leaf.Block.VAlign) == va.value).OnClick(func() {
								e.Engine.SetCellVAlign(table.ID, cr, va.value)
								e.sync()
								e.Focus()
							})
						}
					}
				}
			})
			sep()
			mark := func(key string, icon *ui.SVG, tip, marker string, on bool) {
				markButton(e.page, key, icon, tip, on).OnClick(func() {
					e.Wrap(marker)
					e.Focus()
				})
			}
			mark("float:**", iconBold, i18n.T("加粗 (⌘B)\nMarkdown：**文本**"), "**", style.Bold)
			mark("float:~~", iconStrike, i18n.T("删除线 (⇧⌘X)\nMarkdown：~~文本~~"), "~~", style.Strike)
			mark("float:*", iconItalic, i18n.T("倾斜 (⌘I)\nMarkdown：*文本*"), "*", style.Italic)
			mark("float:_", iconUnderline, i18n.T("下划线 (⌘U)"), "_", style.Underline)
			markButton(e.page, "float:link", iconLink, i18n.T("添加链接"), style.Link != "").OnClick(func() {
				e.EditLink()
			})
			mark("float:`", iconCode, i18n.T("行内代码 (⌘E)\nMarkdown：`代码`"), "`", style.Code)
			hlTip := i18n.T("高亮")
			if combo := e.binding("highlight"); combo.Valid() {
				hlTip = fmt.Sprintf("%s (%s)", hlTip, combo.Label())
			}
			hlTip += "\n" + i18n.T("Markdown：==文本==")
			mark("float:==", iconHighlighter, hlTip, "==", style.Highlight != "")
			sep()
			e.annotateSplit()
			clearTip := i18n.T("清除样式")
			if combo := e.binding("clear-format"); combo.Valid() {
				clearTip = fmt.Sprintf("%s (%s)", clearTip, combo.Label())
			}
			clearBtn := markButton(e.page, "float:clear", iconRemoveFormatting, clearTip, false).Label(i18n.T("清除样式"))
			clearBtn.OnClick(func() {
				e.ClearFormatting()
			})
			if e.createCard != nil {
				cardBtn := markButton(e.page, "float:card", iconLayers, i18n.T("创建知识卡片"), false).Label(i18n.T("创建知识卡片"))
				cardBtn.OnClick(func() {
					body, blockID := e.CardSelectionMarkdown()
					e.createCard(body, "", blockID)
				})
			}
			if canComment {
				markButton(e.page, "float:comment", iconMessageSquareText, commentTip, false).OnClick(func() {
					e.TriggerCommentSelection()
				})
			}
		})
		if e.annotatePanel {
			y := selectionTop()
			// Below the bar, or above it when the window ends first.
			py := y + height + 4
			if py+annotationPanelHeight > windowH-8 && y-annotationPanelHeight-4 > 8 {
				py = y - annotationPanelHeight - 4
			}
			px := max(8, min(x+width-annotationPanelWidth, windowW-annotationPanelWidth-8))
			py = max(8, min(py, windowH-annotationPanelHeight-8))
			e.annotationPanel(px, py)
		}
	})
}

// colorNames name the text colors and highlights for people.
var colorNames = map[string]string{
	"gray": "灰色", "red": "红色", "orange": "橙色", "yellow": "黄色", "green": "绿色", "blue": "蓝色", "purple": "紫色",
	"light-gray": "浅灰", "light-red": "浅红", "light-orange": "浅橙", "light-yellow": "浅黄", "light-green": "浅绿",
	"light-blue": "浅蓝", "light-purple": "浅紫", "medium-gray": "中灰",
}

// ColorName names a text color or highlight; strong highlights read as
// "深红" and so on.
func ColorName(name string, highlight bool) string {
	if highlight && !strings.HasPrefix(name, "light-") && name != "medium-gray" {
		return i18n.T("深") + strings.TrimSuffix(i18n.T(colorNames[name]), "色")
	}
	return i18n.T(colorNames[name])
}

// markButton is a 24 button of the selection bar; on marks a format the
// selection has.
func markButton(pg Page, key string, icon *ui.SVG, tip string, on bool) ui.Element {
	label := strings.SplitN(tip, " ", 2)[0]
	label = strings.SplitN(label, "\n", 2)[0]
	b := ui.ButtonBase().Key(key).Style(mygostyle.Width(24), mygostyle.Height(24)).Style(mygostyle.Radius(4), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Cursor(mygostyle.CursorPointer)).Label(label).Tooltip(tip).KeepFocus()
	color := pg.CodeText
	switch {
	case on:
		b.Style(mygostyle.Background(pg.TurnActive))
		color = pg.Marker
	default:
		b.Style(mygostyle.Hover(mygostyle.Background(pg.Hover)))
	}
	b.Children(func() {
		ui.Icon(icon).Style(mygostyle.FontSize(18), mygostyle.TextColor(color))
	})
	return b
}

// kindIcon is the icon of a block's type.
func kindIcon(b *document.Block) *ui.SVG {
	for _, it := range insertions {
		if sameKind(b, it) {
			return it.icon
		}
	}
	return iconParagraph
}

// blocksBackgroundState reports whether any selected top-level block supports
// a background color, and the shared background color if all supported selected
// blocks have the same value (or "__mixed__" if they differ).
func (e *Editor) blocksBackgroundState(ids []string) (supported bool, common string) {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	first := true
	for _, b := range e.Doc.Blocks {
		if !want[b.ID] || !document.AllowsBlockBackground(b.Kind) {
			continue
		}
		supported = true
		if first {
			common = b.Background
			first = false
		} else if b.Background != common {
			common = "__mixed__"
		}
	}
	return supported, common
}

// blocksMenu is the block menu of several selected blocks: the types they
// can all turn into, indent, background color, then cut, copy, duplicate,
// delete and move, each acting on every selected block at once.
func (e *Editor) blocksMenu(surface ui.Element, handle *blockHandle) {
	c := ui.Current()
	ids := e.BlockSelection()
	bounds := e.surfaceBounds(surface)
	done := func() { e.menuOpen, e.menuSub = false, ""; e.Focus(); e.sync() }
	// The types every selected text block can take.
	var items []insertion
	for _, it := range insertions {
		switch it.kind {
		case "paragraph", "heading", "bullet", "numbered", "task", "quote", "toggle":
			items = append(items, it)
		}
	}
	canBg, commonBg := e.blocksBackgroundState(ids)
	allPics := len(ids) >= 2 && len(ids) <= document.MaxColumns
	if allPics {
		for _, id := range ids {
			if !isPictureBlock(e.blockByID(id)) {
				allPics = false
				break
			}
		}
	}
	rows := (len(items) + gridCols - 1) / gridCols
	// Keep compact height so short viewports fit every row without clipping.
	menuH := float32(307 + rows*32)
	if canBg {
		menuH += 34
	}
	if allPics {
		menuH += 34
	}

	windowW, windowH := c.Size().Peek().Width, c.Size().Peek().Height
	anchor := ui.Rect{
		X: bounds.X + handle.rect.X,
		Y: bounds.Y + handle.rect.Y + e.ownerVisualDY(handle.id),
		W: handle.rect.W,
		H: handle.rect.H,
	}
	x, y, maxH := placeMenu(anchor, menuWidth, menuH, 4, windowW, windowH)
	themedOverlay(func() {
		ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).PassThrough(true).OnPressOutside(func() { e.menuOpen = false; e.menuSub = ""; e.invalidate() }).Children(func() {
			menu := ui.Column().Key("blocks-menu").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(x), mygostyle.Top(y), mygostyle.Width(menuWidth))
			panel, pal := e.glassPopover(menu)
			panel.Children(func() {
				ui.ScrollView().Key("blocks-menu-scroll").Style(mygostyle.MaxHeight(maxH - 2)).TrackScroll(e.menuScroll.Track()).Children(func() {
					ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
						ui.Row().Style(mygostyle.Height(26), mygostyle.Padding(0, 10), mygostyle.Align(mygostyle.Center)).Children(func() {
							ui.Textf(i18n.T("已选 %d 个内容块"), len(ids)).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(pal.muted))
						})
						iconGrid(items, func(_ int, it insertion) {
							e.gridCell("turn-all:"+it.label(), it, false, false, true, pal).OnClick(func() {
								e.Engine.SetBlocksKind(ids, it.kind, it.level)
								done()
							})
						})
						glassMenuSeparator(pal)
						hover := func(row ui.Element, sub string) ui.Element {
							choose := func() {
								if e.menuSub != sub {
									e.menuSub = sub
									e.invalidate()
								}
							}
							row.OnPointerMove(func(_, _ float32) { choose() })
							if sub != "" {
								row.OnClick(choose)
							}
							return row
						}
						hover(e.glassMenuRow("bms-indent", iconIndent, mygostyle.Color{}, i18n.T("缩进"), "›", glassRowOpts{subOpen: e.menuSub == "indent"}, pal), "indent")
						if canBg {
							hover(e.glassMenuRow("bms-bg", iconPaintBucket, mygostyle.Color{}, i18n.T("背景颜色"), "›", glassRowOpts{subOpen: e.menuSub == "bg"}, pal), "bg")
						}
						if allPics {
							hover(e.glassMenuRow("bms-gallery", iconColumns, mygostyle.Color{}, i18n.T("并排展示图片"), "", glassRowOpts{}, pal), "").OnClick(func() {
								e.seedImageMotion(nil)
								e.Engine.MergeBlocksIntoColumns(ids)
								e.clearBlocks()
								e.ready = false
								done()
							})
						}
						glassMenuSeparator(pal)
						for _, row := range []struct {
							key, label, hint string
							icon             *ui.SVG
							danger           bool
							run              func()
						}{
							{"bms-cut", i18n.T("剪切"), (Combo{Mods: ui.Cmd, Key: ui.KeyX}).Label(), iconScissors, false, func() {
								e.copyBlocks(ids, e.services.WriteClipboard)
								e.Engine.DeleteBlocks(ids)
								e.clearBlocks()
							}},
							{"bms-copy", i18n.T("复制"), (Combo{Mods: ui.Cmd, Key: ui.KeyC}).Label(), iconCopy, false, func() { e.copyBlocks(ids, e.services.WriteClipboard) }},
							{"bms-duplicate", i18n.T("创建副本"), "", iconDuplicate, false, func() {
								if copies := e.Engine.DuplicateBlocks(ids); len(copies) > 0 {
									// The copies are selected once they are laid out.
									e.blocks.pending = [2]string{copies[0], copies[len(copies)-1]}
								}
							}},
							{"bms-delete", i18n.T("删除"), (Combo{Key: ui.KeyBackspace}).Label(), iconTrash, true, func() { e.Engine.DeleteBlocks(ids); e.clearBlocks() }},
						} {
							hover(e.glassMenuRow(row.key, row.icon, mygostyle.Color{}, row.label, row.hint, glassRowOpts{danger: row.danger}, pal), "").OnClick(func() {
								row.run()
								done()
							})
						}
						glassMenuSeparator(pal)
						for _, row := range []struct {
							key, label, hint string
							icon             *ui.SVG
							delta            int
						}{
							{"bms-up", i18n.T("上移"), (Combo{Mods: ui.Cmd | ui.Shift, Key: ui.KeyUp}).Label(), iconArrowUp, -1},
							{"bms-down", i18n.T("下移"), (Combo{Mods: ui.Cmd | ui.Shift, Key: ui.KeyDown}).Label(), iconArrowDown, 1},
						} {
							hover(e.glassMenuRow(row.key, row.icon, mygostyle.Color{}, row.label, row.hint, glassRowOpts{}, pal), "").OnClick(func() {
								e.Engine.ShiftBlocks(ids, row.delta)
								done()
							})
						}
					})
				})
			})

			if e.menuSub == "indent" || (canBg && e.menuSub == "bg") {
				rowOffset := float32(46 + rows*32)
				sideNaturalH := float32(80)
				if e.menuSub == "bg" {
					rowOffset += 34
					sideNaturalH = 108
				}
				sideX := x + menuWidth + 4
				if sideX+menuWidth > windowW-8 {
					if x-menuWidth-4 >= 8 {
						sideX = x - menuWidth - 4
					} else {
						sideX = max(8, windowW-menuWidth-8)
					}
				}
				sideMaxH := max(48, windowH-16)
				sideH := min(sideNaturalH, sideMaxH)
				alignedY := max(y, y+rowOffset-7-e.menuScroll.Y())
				sideY := max(8, min(alignedY, windowH-8-sideH))
				side := ui.Column().Key("blocks-menu-side").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(sideX), mygostyle.Top(sideY), mygostyle.Width(menuWidth))
				sidePanel, _ := e.glassPopover(side)
				sidePanel.Children(func() {
					ui.ScrollView().Key("blocks-menu-side-scroll").Style(mygostyle.MaxHeight(sideMaxH - 2)).Children(func() {
						ui.Column().Style(mygostyle.Padding(6), mygostyle.Gap(2)).Children(func() {
							switch e.menuSub {
							case "indent":
								e.glassMenuRow("bms-in-inc", iconIndent, mygostyle.Color{}, i18n.T("增加缩进"), "Tab", glassRowOpts{}, pal).OnClick(func() {
									e.Engine.IndentBlocks(ids, 1)
									done()
								})
								e.glassMenuRow("bms-in-dec", iconOutdent, mygostyle.Color{}, i18n.T("减少缩进"), "Shift + Tab", glassRowOpts{}, pal).OnClick(func() {
									e.Engine.IndentBlocks(ids, -1)
									done()
								})
							case "bg":
								ui.Text(i18n.T("背景颜色")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.TextColor(pal.muted), mygostyle.Padding(2, 4, 4, 4))
								e.blockBgSwatches(commonBg, func(name string) {
									e.Engine.SetBlocksBackground(ids, name)
									done()
								})
							}
						})
					})
				})

			}
		})
	})
}
