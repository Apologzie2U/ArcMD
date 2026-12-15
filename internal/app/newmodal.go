package app

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/clipper"
	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/Ciao1019/ArcMD/internal/fuzzy"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	uiglass "github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type newModalState struct {
	open      bool
	dir       string
	query     string
	lastQuery string
	index     int
	reveal    bool
}

type newModalTagTone uint8

const (
	tagToneNeutral newModalTagTone = iota
	tagToneBlue
	tagToneAmber
)

type newModalItem struct {
	id         string
	icon       *ui.SVG
	iconAccent bool
	title      string
	detail     string
	tag        string
	tagTone    newModalTagTone
	actionText string
	visitHint  string
	keywords   string
	run        func()
}

func (a *App) openNewModal(dir string) {
	defer a.modelChanged()
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	if sp.IsExternal() {
		a.chooseExternalFiles()
		return
	}
	a.newModal = newModalState{
		open: true,
		dir:  dir,
	}
}

// newDatabaseNamed creates a new amphibious .db.md database with title (or the
// default untitled database name when empty) and expands its sidebar view tree.
func (a *App) newDatabaseNamed(dir, title string) {
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	if sp.IsExternal() {
		a.notify("请在普通空间中新建数据库。")
		return
	}
	if !a.confirmNavigation(func() { a.newDatabaseNamed(dir, title) }) {
		return
	}
	baseTitle := strings.TrimSpace(title)
	if baseTitle == "" {
		baseTitle = i18n.T(untitledDatabase)
	}
	db := database.NewDefault(baseTitle, database.SourceConfig{Type: database.SourceFolder})
	content, err := database.EncodeDatabaseMarkdownRelative(dir, db, nil)
	if err != nil {
		a.notify("新建数据库失败。%v", err)
		return
	}
	rel, err := vault.CreateFile(sp.Root, dir, baseTitle, vault.ExtDatabase, content)
	if err != nil {
		a.notify("新建数据库失败。%v", err)
		return
	}
	a.telemetryInc(telemetry.FeatDBCreate)
	actualTitle := vault.Title(rel)
	if actualTitle != "" && actualTitle != db.Title {
		db.Title = actualTitle
		if updated, encErr := database.EncodeDatabaseMarkdownRelative(dir, db, nil); encErr == nil {
			_ = writeFile(sp, rel, updated)
		}
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	sp.SetExpanded(rel, true)
	a.saveState()
	a.clearLibraryState()
	a.clearPicks("")
	a.refreshTree()
	a.refreshSearch()
	a.open(rel)
	if d := a.doc; d != nil && d.rel == rel && d.isDatabase() {
		d.dbView.Focus()
	}
}

// newWhiteboardNamed creates a new whiteboard with title (or the default
// untitled whiteboard name when empty).
func (a *App) newWhiteboardNamed(dir, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = untitledBoard
	}
	sp := a.state.ActiveSpace()
	if sp == nil {
		return
	}
	if sp.IsExternal() {
		a.notify("请在普通空间中新建白板。")
		return
	}
	if !a.confirmNavigation(func() { a.newWhiteboardNamed(dir, title) }) {
		return
	}
	content, err := whiteboard.ExportEmbeddedSVG(whiteboard.NewScene(), whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		a.notify("新建白板失败。%v", err)
		return
	}
	rel, err := vault.CreateFile(sp.Root, dir, title, vault.ExtWhiteboard, content)
	if err != nil {
		a.notify("新建白板失败。%v", err)
		return
	}
	a.telemetryInc(telemetry.FeatBoardCreate)
	if dir != "" {
		sp.SetExpanded(dir, true)
		a.saveState()
	}
	a.clearLibraryState()
	a.clearPicks("")
	a.refreshTree()
	a.open(rel)
	if d := a.doc; d != nil && d.rel == rel && d.board != nil {
		d.board.Focus()
	}
}

// newFolderNamed creates a folder named title in dir (or falls back to
// newFolder with inline rename when title is empty).
func (a *App) newFolderNamed(dir, title string) {
	title = strings.TrimSpace(title)
	if title == "" {
		a.newFolder(dir)
		return
	}
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	rel, err := vault.Mkdir(sp.Root, dir, title)
	if err != nil {
		a.notify("新建文件夹失败。%v", err)
		return
	}
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	sp.SetExpanded(rel, true)
	a.saveState()
	a.clearPicks("")
	a.refreshTree()
}

func (a *App) newModalItems(dir, rawQuery string) []newModalItem {
	q := strings.TrimSpace(rawQuery)
	buildCore := func(named string) []newModalItem {
		labelFor := func(base string) string {
			if named != "" {
				return fmt.Sprintf(i18n.T("%s「%s」"), base, named)
			}
			return base
		}
		visitOrKey := func(cmdID string) string {
			if k := a.keyLabel(cmdID); k != "" {
				return k
			}
			return i18n.T("创建") + " →"
		}
		return []newModalItem{
			{
				id:         "doc",
				icon:       iconFile,
				iconAccent: true,
				title:      labelFor(i18n.T("新建文档")),
				detail:     i18n.T("Markdown 富文本文档"),
				tag:        "Markdown",
				tagTone:    tagToneBlue,
				actionText: i18n.T("创建"),
				visitHint:  visitOrKey("new-doc"),
				keywords:   "doc document markdown md note wendang biji 文档 笔记",
				run: func() {
					if named == "" {
						a.newDoc(dir)
					} else {
						a.newDocNamed(dir, named)
					}
				},
			},
			{
				id:         "db",
				icon:       iconDatabase,
				title:      labelFor(i18n.T("新建数据库")),
				detail:     i18n.T("多维表格 · 表格、甘特、看板等 9 种视图"),
				tag:        i18n.T("多维表格"),
				tagTone:    tagToneAmber,
				actionText: i18n.T("创建"),
				visitHint:  visitOrKey("new-database"),
				keywords:   "db database table gantt shujuku biaoge gante duoweibiaoge 数据库 多维表格 表格 甘特",
				run:        func() { a.newDatabaseNamed(dir, named) },
			},
			{
				id:         "board",
				icon:       iconWhiteboard,
				title:      labelFor(i18n.T("新建白板")),
				detail:     i18n.T("Excalidraw 手绘白板"),
				tag:        "Excalidraw",
				tagTone:    tagToneNeutral,
				actionText: i18n.T("创建"),
				visitHint:  visitOrKey("new-board"),
				keywords:   "board whiteboard excalidraw sketch draw baiban huaban 白板 画板",
				run:        func() { a.newWhiteboardNamed(dir, named) },
			},
			{
				id:         "folder",
				icon:       iconFolderPlus,
				title:      labelFor(i18n.T("新建文件夹")),
				detail:     i18n.T("在当前空间新建文件夹"),
				tag:        i18n.T("文件夹"),
				tagTone:    tagToneNeutral,
				actionText: i18n.T("创建"),
				visitHint:  visitOrKey("new-folder"),
				keywords:   "folder directory dir wenjianjia mulu 文件夹 目录",
				run:        func() { a.newFolderNamed(dir, named) },
			},
		}
	}

	all := buildCore("")
	for _, tpl := range a.spaceTemplates(a.state.ActiveSpace()) {
		t := tpl
		all = append(all, newModalItem{
			id:         "tpl:" + t.Name,
			icon:       iconSparkles,
			title:      t.Name,
			detail:     i18n.T("从模板新建文档"),
			tag:        i18n.T("模板"),
			tagTone:    tagToneBlue,
			actionText: i18n.T("使用模板"),
			visitHint:  i18n.T("使用模板") + " →",
			keywords:   t.Name + " template moban 模板",
			run:        func() { a.newFromTemplate(dir, t) },
		})
	}
	all = append(all,
		newModalItem{
			id:         "import-web",
			icon:       iconLink,
			title:      i18n.T("从网页链接导入…"),
			detail:     i18n.T("输入或粘贴网页链接，提取正文并下载配图"),
			tag:        i18n.T("网页"),
			tagTone:    tagToneBlue,
			actionText: i18n.T("导入"),
			visitHint:  i18n.T("导入") + " →",
			keywords:   "web clip url link import wangye lianjie jiancang daoru 网页 链接 剪藏 导入",
			run:        func() { a.openWebClipModal(dir, "") },
		},
		newModalItem{
			id:         "import-csv",
			icon:       iconDatabase,
			title:      i18n.T("从 CSV 导入数据库…"),
			detail:     i18n.T("将表格文件转换为数据库"),
			tag:        "CSV",
			tagTone:    tagToneNeutral,
			actionText: i18n.T("导入"),
			visitHint:  i18n.T("导入") + " →",
			keywords:   "csv import daoru 导入",
			run:        func() { a.pickAndImportCSV(nil) },
		},
	)

	if q == "" {
		return all
	}

	if extracted := clipper.ExtractFirstURL(q); strings.HasPrefix(strings.ToLower(extracted), "http://") || strings.HasPrefix(strings.ToLower(extracted), "https://") {
		if _, err := clipper.ParseClipURL(extracted); err == nil {
			webTop := newModalItem{
				id:         "import-web-url",
				icon:       iconLink,
				iconAccent: true,
				title:      i18n.T("从链接导入"),
				detail:     extracted,
				tag:        i18n.T("网页"),
				tagTone:    tagToneBlue,
				actionText: i18n.T("导入"),
				visitHint:  i18n.T("导入") + " →",
				run:        func() { a.openWebClipModal(dir, extracted) },
			}
			return append([]newModalItem{webTop}, buildCore("")...)
		}
	}

	type scored struct {
		item  newModalItem
		score int
		idx   int
	}
	var matched []scored
	for i, it := range all {
		if sc, ok := fuzzy.ScoreWithHint(q, it.title, it.detail+" "+it.keywords); ok {
			matched = append(matched, scored{item: it, score: sc, idx: i})
		}
	}
	if len(matched) > 0 {
		sort.SliceStable(matched, func(i, j int) bool {
			if matched[i].score != matched[j].score {
				return matched[i].score > matched[j].score
			}
			return matched[i].idx < matched[j].idx
		})
		out := make([]newModalItem, len(matched))
		for i, m := range matched {
			out[i] = m.item
		}
		return out
	}

	// No type keyword matched: treat query as the desired name for any core type.
	return buildCore(q)
}

func renderQuickModalKbd(key string, pal quickModalPalette) {
	ui.Box().Style(s.MinWidth(18), s.Height(18), s.Padding(0, 5), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.kbdBg), s.BorderWidth(1), s.BorderColor(pal.kbdBorder), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: pal.kbdShadow})).Children(func() {
		ui.Text(key).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.subtle), s.NoWrap(true))
	})
}

// newModalView renders the Lumno / Petrichor QuickAsk-style frosted-glass
// floating creation bar opened by "+ 新建".
func (a *App) newModalView() {
	c := ui.Current()
	m := &a.newModal
	if !m.open {
		return
	}

	winW, winH := c.Size().Peek().Width, c.Size().Peek().Height
	width := min(float32(520), max(float32(340), min(winW-48, winW*0.48)))
	topPad := min(winH*0.29, max(float32(48), (winH-324)*0.46))
	topPad = min(topPad, max(float32(36), winH-348))
	pal := quickModalColors(a.paperDark)
	dt := documentTheme(a.paperDark)
	const radius float32 = 22

	a.dialog("new-modal", &m.open, func() { m.open = false }, func(backdrop, panel ui.Element) {
		styleModalBackdrop(backdrop, c.Theme(), a.look)
		backdrop.Style(s.Align(s.Center)).Style(s.Justify(s.Start)).
			Style(s.Padding(topPad, 24, 24, 24))
		panel.Style(s.Width(width)).Style(s.Background(s.Transparent)).Style(s.Radius(radius)).
			Material(uiglass.Blur{Radius: 28}).
			Style(s.BorderWidth(1)).Style(ui.BorderGradient(quickModalRimGradient(pal))).
			Style(s.Shadow(s.BoxShadow{X: 0, Y: 22, Blur: 48, Spread: -10, Color: pal.shadow})).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				paintQuickModalGlass(pt, r, radius, pal)
			}).Style(s.Overflow(s.Clip))
		panel.Children(func() {
			ui.Themed(dt).Key("new-modal-theme").Style(s.Width(width), s.Background(s.Transparent)).Children(func() {
				results := func() []newModalItem { return a.newModalItems(m.dir, m.query) }
				ui.Shortcut(0, ui.KeyDown, func() {
					if items := results(); len(items) > 0 {
						m.index = (m.index + 1) % len(items)
						m.reveal = true
					}
				})
				ui.Shortcut(0, ui.KeyUp, func() {
					if items := results(); len(items) > 0 {
						m.index = (m.index - 1 + len(items)) % len(items)
						m.reveal = true
					}
				})
				execItem := func(it newModalItem) {
					m.open = false
					a.newDocPulse = c.Now()
					if it.run != nil {
						it.run()
					}
				}

				ui.Column().Style(s.Width(width)).Children(func() {
					// 1. Top input bar (50px height, 16px search icon, right space chip, 18px inset hairline).
					ui.Row().Key("new-modal-head").Style(s.Height(50), s.Padding(0, 12, 0, 18), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Icon(iconSearch).Style(s.FontSize(16), s.TextColor(pal.muted))
						in := a.textInput(&m.query).Placeholder(i18n.T("输入名称，或选择要新建的类型…"))
						in.AutoFocus().Label(i18n.T("新建")).Style(s.FontSize(15), s.FontWeight(500), s.TextColor(pal.text), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(5, 0), s.Grow(1), s.MinWidth(0))
						in.OnSubmit(func() {
							if items := results(); len(items) > 0 {
								execItem(items[min(m.index, len(items)-1)])
							}
						})
						if sp := a.state.ActiveSpace(); sp != nil {
							chipText := sp.Name
							if m.dir != "" {
								chipText = path.Base(m.dir)
							}
							ui.Row().Key("new-modal-chip").Style(s.Height(28), s.Padding(0, 9, 0, 5), s.Radius(9), s.Gap(5), s.Align(s.Center), s.NoShrink(true), s.Background(pal.chipBg)).Children(func() {
								ui.Box().Style(s.Width(18), s.Height(18)).Style(s.Radius(5), s.Background(pal.chipMarkBg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
									if sp.Icon != "" {
										ui.Text(sp.Icon).Style(s.FontSize(10.5), s.NoWrap(true))
									} else {
										ui.Icon(iconFolder).Style(s.FontSize(10.5), s.TextColor(pal.chipMarkInk))
									}
								})
								ui.Text(chipText).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.accent), s.SingleLine(true))
							})
						}
					})

					// Inset 18px divider matching .quick-ask-divider.
					ui.Box().Style(s.Height(1), s.Margin(0, 18), s.Background(pal.line))

					ui.DynamicOn(func() string { a.watchModel(); return m.query }, func(string) {
						items := results()
						if m.query != m.lastQuery {
							m.lastQuery, m.index, m.reveal = m.query, 0, true
						}
						m.index = max(0, min(m.index, len(items)-1))
						// 2. Results list (padding 8px 10px, gap 3px, 42px rows, radius 11px, soft translucent active pill).
						ui.ScrollView().Key("new-modal-list").Style(s.MaxHeight(min(float32(340), max(120, winH-topPad-140))), s.MinHeight(0), s.Padding(8, 10)).Children(func() {
							ui.Column().Style(s.Gap(3)).Children(func() {
								for i, it := range items {
									item := it
									idx := i
									selected := func() bool {
										a.watchModel()
										return idx == max(0, min(m.index, len(items)-1))
									}
									// Use RoleButton (never RoleOption+Selected) so MyGo does not paint
									// a harsh solid blue system listbox highlight over our glass pill.
									row := ui.Row().Key("nm:"+item.id).Style(s.Height(42), s.Padding(0, 12), s.Radius(11), s.Gap(10), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Background(func() s.Color {
										if selected() {
											return pal.rowActive
										}
										return s.Transparent
									})).Role(ui.RoleButton).Label(item.title)
									row.OnPointerMove(func(_, _ float32) {
										if m.index != idx {
											m.index = idx
											m.reveal = false
											a.modelChanged()
										}
									})
									ui.Effect(func() {
										if selected() && m.reveal {
											row.ScrollIntoView(ui.ScrollIntoViewOptions{})
										}
									})
									row.Children(func() {
										// Left 24x24 rounded-7 icon tile (luminous glass tile when active).
										iconBox := ui.Box().Style(s.Width(24), s.Height(24)).Style(s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(func() s.Color {
											if selected() {
												return pal.iconActiveBg
											}
											return s.Transparent
										}))
										iconInk := func() s.Color {
											if item.iconAccent {
												return pal.accent
											}
											if selected() {
												return pal.text
											}
											return pal.muted
										}
										iconBox.Children(func() {
											ui.Icon(item.icon).Style(s.FontSize(14), s.TextColor(iconInk))
										})

										// Middle single-line text flow: Title + subtle detail + colored tag pill.
										ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(7), s.Align(s.Center)).Children(func() {
											ui.Text(item.title).Style(s.FontSize(13.5), s.TextColor(pal.text), s.SingleLine(true), s.FontWeight(func() s.Weight {
												if selected() {
													return s.Weight(600)
												}
												return s.Weight(400)
											}))
											if item.detail != "" {
												ui.Text(item.detail).Style(s.FontSize(11.5), s.TextColor(pal.subtle), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
											}
											if item.tag != "" {
												tagBg, tagInk := pal.tagBg, pal.tagText
												switch item.tagTone {
												case tagToneBlue:
													tagBg, tagInk = pal.tagBlueBg, pal.tagBlueText
												case tagToneAmber:
													tagBg, tagInk = pal.tagAmberBg, pal.tagAmberText
												}
												ui.Box().Style(s.Padding(2, 6), s.Radius(6), s.Background(tagBg), s.NoShrink(true)).Children(func() {
													ui.Text(item.tag).Style(s.FontSize(10), s.TextColor(tagInk), s.NoWrap(true))
												})
											}
										})

										// Right action pill (active) or muted hint (inactive).
										ui.Show(selected, func() {
											ui.Box().Style(s.Padding(3, 8), s.Radius(7), s.Background(pal.actionBg), s.NoShrink(true)).Children(func() {
												ui.Text(item.actionText).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(pal.actionText), s.NoWrap(true))
											})
										}, func() {
											if item.visitHint != "" {
												ui.Text(item.visitHint).Style(s.FontSize(11.5), s.TextColor(pal.muted), s.NoWrap(true))
											}
										})
									})
									row.OnClick(func() {
										execItem(item)
										return
									})
								}
							})
						})
						m.reveal = false

						// 3. Bottom keyboard-hint footer bar (34px height, right-aligned <kbd> keycaps).
						activeVerb := i18n.T("创建")
						if len(items) > 0 && m.index < len(items) && items[m.index].actionText != "" {
							activeVerb = items[m.index].actionText
						}
						ui.Row().Key("new-modal-footer").Style(s.Height(34), s.Padding(6, 16, 7, 16), s.Gap(14), s.Justify(s.End), s.Align(s.Center), s.BorderColor(pal.line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								renderQuickModalKbd("↑", pal)
								renderQuickModalKbd("↓", pal)
								ui.Text(i18n.T("选择")).Style(s.FontSize(11.5), s.TextColor(pal.subtle), s.NoWrap(true))
							})
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								renderQuickModalKbd("↵", pal)
								ui.Text(activeVerb).Style(s.FontSize(11.5), s.TextColor(pal.subtle), s.NoWrap(true))
							})
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								renderQuickModalKbd("esc", pal)
								ui.Text(i18n.T("关闭")).Style(s.FontSize(11.5), s.TextColor(pal.subtle), s.NoWrap(true))
							})
						})
					})
				})
			})
		})
	})

}
