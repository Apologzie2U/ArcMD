package app

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fuzzy"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

func phoneTallPanel(panel string) bool {
	return panel == "search" || panel == "icon" || panel == "card"
}

func (p *phoneUI) present(panel string) {
	if panel == "search" {
		p.refreshSearch()
	}
	if phoneTallPanel(panel) {
		p.panelTall.Set(panel)
		p.shownCompact.Set(false)
		p.shownTall.Set(true)
	} else {
		p.panelCompact.Set(panel)
		p.shownTall.Set(false)
		p.shownCompact.Set(true)
	}
}

func (p *phoneUI) actions(at place) {
	p.target = at
	p.present("actions")
}

func (p *phoneUI) sheets() {
	ui.Watch(p.shownTall.Get, func(shown, was bool) {
		if !was || shown {
			return
		}
		switch p.panelTall.Peek() {
		case "icon":
			if p.spaceForm.open && p.spaceForm.edit == "icon" {
				p.cancelSpaceForm()
			}
		case "card":
			p.cardModal = cardModalState{}
		}
	})
	renderSheetContent := func(panelSig *ui.Signal[string]) {
		ui.Column().Style(s.Padding(8, 18, 16, 18), s.Grow(1), s.MinHeight(0), s.MaxWidth(740), s.Width(s.Fill), s.AlignSelf(s.Center), s.Gap(10)).Children(func() {
			ui.DynamicOn(panelSig.Get, func(panel string) {
				if panel == "" {
					return
				}
				title := map[string]string{"search": "搜索文档", "spaces": "空间", "space": "新建空间", "folder": "新建文件夹", "icon": "选择空间图标", "rename-space": "重命名空间", "rename": "重命名", "card": "知识卡片", "create": "新建", "trash": "确认移除文档", "menu": "空间菜单", "actions": "文档操作"}[panel]
				ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if panel == "actions" {
						phoneTitle(vault.Title(p.target.rel), 20)
					} else {
						phoneTitle(i18n.T(title), 20)
					}
					ui.Spacer()
					phoneIcon("close", "关闭", iconX, p.dismissSheets)
				})
				switch panel {
				case "search":
					p.searchSheet()
					return
				case "icon":
					p.iconsSheet()
					return
				case "card":
					p.editCardSheet()
					return
				}
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(6)).Children(func() {
					switch panel {
					case "spaces":
						p.spaceChoices()
					case "space", "folder", "rename", "rename-space":
						p.nameForm(panel)
					case "create":
						p.option("new", "新建文档", iconFilePlus, func() { p.createDocument("") })
						p.extraDocuments()
						p.option("folder", "新建文件夹", iconFolderPlus, func() { p.present("folder") })
						p.option("space", "新建空间", iconSpaces, func() { p.present("space") })
					case "trash":
						phoneTitle(vault.Title(p.target.rel), 17)
						ui.Text(i18n.T("文档将在最近删除中保留 30 天。")).Style(s.TextColor(s.Palette.TextMuted))
						p.button("confirm-trash", i18n.T("移到最近删除"), sbtnDanger, false).Style(s.Height(48)).OnClick(p.trashDocument)
					case "menu":
						p.option("theme", "编辑主题", iconPalette, p.editTheme)
						p.option("icon", "更改空间图标", iconSmile, p.editIcon)
						p.option("rename-space", "重命名空间", iconPencil, func() { p.present("rename-space") })
						p.option("folder", "新建文件夹", iconFolderPlus, func() { p.present("folder") })
						p.option("space", "新建空间", iconLayers, func() { p.present("space") })
						p.extraDocuments()
						p.option("import", "导入 Markdown", iconUpload, p.pickMarkdown)
						p.option("library", "资料库", iconLayers, func() { p.dismissSheets(); p.openLibrary(p.library.page) })
					case "actions":
						p.documentActions(p.target)
					}
				})
			})
		})
	}
	ui.Themed(func() *ui.Theme { p.watchModel(); return p.documentTheme(p.paperDark) }).Style(s.Position(s.Absolute), s.Width(0), s.Height(0)).Children(func() {
		mobile.Sheet(p.shownCompact, mobile.SheetOptions{Detents: []float32{.56, .90}, Label: "ArcMD"}, func() {
			renderSheetContent(p.panelCompact)
		})
		mobile.Sheet(p.shownTall, mobile.SheetOptions{Detents: []float32{.82, .95}, Label: "ArcMD"}, func() {
			renderSheetContent(p.panelTall)
		})
	})
}

func (p *phoneUI) option(key, label string, icon *ui.SVG, run func()) {
	el := phoneButton(ui.Row(), "phone-option:"+key, i18n.T(label), run).
		Style(s.Height(54), s.NoShrink(true), s.Gap(14), s.Padding(0, 14), s.Background(s.Palette.Text.Alpha(.045)))
	phoneRipple(el, true, p.reduceMotion)
	el.Children(func() {
		ui.Icon(icon).Style(s.FontSize(19), s.TextColor(s.Palette.Text))
		phoneTitle(i18n.T(label), 15)
	})
}

func (p *phoneUI) dangerOption(key, label string, icon *ui.SVG, run func()) {
	el := phoneButton(ui.Row(), "phone-option:"+key, i18n.T(label), run).
		Style(s.Height(54), s.NoShrink(true), s.Gap(14), s.Padding(0, 14), s.Background(s.Palette.Danger.Alpha(.10)))
	phoneRipple(el, true, p.reduceMotion)
	el.Children(func() {
		ui.Icon(icon).Style(s.FontSize(19), s.TextColor(s.Palette.Danger))
		ui.Text(i18n.T(label)).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Danger), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
	})
}

func (p *phoneUI) documentActions(at place) {
	sp := p.state.Get(at.space)
	if sp == nil {
		return
	}
	d := p.doc
	active := p.writing.Peek() && d != nil && d.space == sp && d.rel == at.rel && d.loadErr == nil
	tree, _ := p.treeOf(sp)
	n := vault.Find(tree, at.rel)
	dir := n != nil && n.Dir
	if dir {
		p.option("new", "在其中新建文档", iconFilePlus, func() { p.createDocument(at.rel) })
	} else if !active {
		p.option("open", "打开", iconBookOpen, func() { p.showDocument(at) })
	} else if phoneTextDocument(d.rel) && d.ed != nil {
		if d.ed.CanRedo() && !d.source && !d.ed.ReadOnly {
			p.option("redo", "重做", iconForward, func() { d.ed.Redo(); p.dismissSheets(); p.modelChanged() })
		}
		if vault.IsMarkdown(d.rel) && (!d.ed.ReadOnly || d.source) {
			mode := "源码"
			if d.source {
				mode = "富文本"
			}
			p.option("source", mode, iconCode, func() { p.toggleSource(); p.dismissSheets() })
		}
		if !d.source {
			label, icon := "锁定文档（只读）", iconLock
			if d.ed.ReadOnly {
				label, icon = "解锁文档", iconUnlock
			}
			p.option("read", label, icon, func() {
				if p.savePhoneSession() {
					d.ed.SetReadOnly(!d.ed.ReadOnly)
					p.hapticLight()
					p.modelChanged()
					p.dismissSheets()
				}
			})
		}
	}
	if !dir {
		label, icon := "添加到收藏", iconStar
		if p.state.IsFavorite(at.space, at.rel) {
			label, icon = "从收藏中移除", iconStarOff
		}
		p.option("favorite", label, icon, func() {
			p.toggleFavorite(sp, at.rel)
			p.hapticLight()
			p.dismissSheets()
		})
	}
	if sp == p.state.ActiveSpace() {
		label, icon := "置顶", iconPin
		if sp.IsPinned(at.rel) {
			label, icon = "取消置顶", iconPinOff
		}
		p.option("pin", label, icon, func() { p.togglePin(sp, at.rel); p.hapticLight(); p.dismissSheets() })
	}
	p.option("rename", "重命名", iconPencil, func() { p.present("rename") })
	p.option("copy", "创建副本", iconCopyPlus, func() {
		p.duplicateEntry(sp, at.rel)
		if p.renaming != "" {
			p.finishRename(false)
		}
		p.dismissSheets()
	})
	if !dir && sp == p.state.ActiveSpace() && !sp.IsExternal() {
		p.dangerOption("trash", "移到最近删除", iconTrash, func() { p.present("trash") })
	}
	if active && vault.IsMarkdown(d.rel) {
		p.option("export", "导出 Markdown", iconDownload, func() { p.exportFile(d) })
	}
}

func (p *phoneUI) spaceChoices() {
	for i, sp := range p.state.Spaces {
		t := spaceTheme(p.docTheme, lookOf(space.ThemeOf(sp), p.docTheme.Dark))
		phoneButton(ui.Row(), "phone-switch:"+sp.ID, sp.Name, func() {
			p.switchSpaceAt(i)
			if p.state.ActiveSpace() == sp {
				p.dismissSheets()
			}
		}).Style(s.Height(60), s.Padding(0, 12), s.Gap(12), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(40), s.Height(40), s.Radius(14), s.Align(s.Center), s.Justify(s.Center)).Draw(func(pt *ui.Painter, r ui.Rect) {
				lookOf(space.ThemeOf(sp), p.docTheme.Dark).paint(pt, r, 14, false)
			}).Children(func() { spaceGlyph(sp.Icon, sp.Symbol, sp.Name, 20, t.Text) })
			phoneTitle(sp.Name, 16)
			ui.Spacer()
			if sp == p.state.ActiveSpace() {
				ui.Icon(iconCheck).Style(s.FontSize(19))
			}
		})
	}
	p.option("space", "新建空间", iconPlus, func() { p.present("space") })
}

func (p *phoneUI) nameForm(kind string) {
	label, initial := "新建文件夹", ""
	switch kind {
	case "space":
		label = "空间名称"
	case "rename-space":
		label, initial = "空间名称", p.state.ActiveSpace().Name
	case "rename":
		label, initial = "重命名", vault.Title(p.target.rel)
		if n := vault.Find(p.tree, p.target.rel); n != nil && n.Dir {
			initial = n.Name
		}
	}
	name := ui.NewSignal(initial)
	valid := func() bool {
		v := strings.TrimSpace(name.Get())
		return v != "" && v != "." && v != ".." && !strings.ContainsAny(v, "/\\")
	}
	submit := func() {
		if !valid() {
			return
		}
		v := strings.TrimSpace(name.Peek())
		switch kind {
		case "rename-space":
			p.editSpaceProperty(p.state.ActiveSpace(), "name")
			p.spaceForm.name = v
			p.submitSpace()
		case "rename":
			p.renameIn(p.state.Get(p.target.space), p.target.rel)
			p.newName = v
			p.commitRename()
		case "space":
			p.newSpaceForm()
			p.spaceForm.theme = phoneTheme(len(p.state.Spaces))
			p.spaceForm.name = v
			p.submitSpace()
			if p.spaceForm.open {
				p.cancelSpaceForm()
				return
			}
		default:
			sp := p.state.ActiveSpace()
			rel, err := vault.Mkdir(sp.Root, "", v)
			if err != nil {
				p.notify("新建文件夹失败。%v", err)
				return
			}
			sp.SetExpanded(rel, true)
			p.refreshTree()
			p.saveState()
		}
		p.dismissSheets()
	}
	ui.TextInput(name).Placeholder(i18n.T(label)).SetTextSelection(0, len([]rune(initial))).OnSubmit(submit).ReturnKey(ui.ReturnDone).
		Key("phone-name").Label(i18n.T(label)).AutoFocus().Style(s.Height(52), s.FontSize(17), s.Padding(0, 14), s.Radius(14))
	action := "创建"
	if strings.HasPrefix(kind, "rename") {
		action = "保存"
	}
	p.button("phone-create", i18n.T(action), sbtnPrimary, false).Style(s.Height(48)).Disabled(func() bool { return !valid() }).OnClick(submit)
	if kind == "space" {
		p.button("phone-draft-theme", i18n.T("编辑主题"), sbtnSecondary, false).Style(s.Height(48)).Disabled(func() bool { return !valid() }).OnClick(func() {
			p.newSpaceForm()
			p.spaceForm.name = strings.TrimSpace(name.Peek())
			p.spaceForm.theme = phoneTheme(len(p.state.Spaces))
			p.dismissSheets()
			p.editing.Set(true)
		})
	}
}

func (p *phoneUI) extraDocuments() {
	create := func(run func(string)) {
		old := p.doc
		run("")
		if p.doc != nil && p.doc != old {
			p.dismissSheets()
			p.writing.Set(true)
		}
	}
	p.option("board", "新建白板", iconWhiteboard, func() { create(p.newWhiteboard) })
	p.option("database", "新建数据库", iconDatabase, func() { create(p.newDatabase) })
}

type phoneResult struct {
	at    place
	hint  string
	score int
}

func (p *phoneUI) results(query string) []phoneResult {
	var out []phoneResult
	seen := map[place]bool{}
	add := func(at place, hint string, score int) {
		if !seen[at] && vault.IsDocument(at.rel) && p.state.Get(at.space) != nil {
			seen[at] = true
			out = append(out, phoneResult{at, hint, score})
		}
	}
	query = strings.TrimSpace(query)
	if query == "" {
		if d := p.doc; d != nil {
			add(place{d.space.ID, d.rel}, d.space.Name, 0)
		}
		for _, at := range p.recentPlaces(8) {
			add(at, p.docHint(at.space, at.rel), 0)
		}
		for _, f := range p.state.Favorites {
			add(place{f.Space, f.Path}, i18n.T("收藏"), 0)
		}
		return out
	}
	p.eachDoc(func(sp *space.Space, n *vault.Node) bool {
		loc := filepath.Join(sp.Name, parentDir(n.Path))
		if score, ok := fuzzy.ScoreWithHint(query, n.Title(), loc); ok {
			add(place{sp.ID, n.Path}, loc, score)
		}
		return true
	})
	slices.SortStableFunc(out, func(x, y phoneResult) int { return cmp.Compare(y.score, x.score) })
	for _, h := range p.textHits(query) {
		add(place{h.Space, h.Path}, h.Snippet, 0)
	}
	return out[:min(50, len(out))]
}

func (p *phoneUI) searchSheet() {
	query := ui.NewSignal("")
	var results []phoneResult
	input := ui.TextInput(query).Search().Placeholder(i18n.T("标题或正文")).OnSubmit(func() {
		if len(results) > 0 {
			p.showDocument(results[0].at)
		}
	})
	input.ReturnKey(ui.ReturnSearch).Key("phone-query").AutoFocus().Label(i18n.T("搜索文档")).
		Style(s.Height(52), s.Padding(0, 12), s.FontSize(16), s.Radius(16), s.NoShrink(true))
	type stamp struct {
		query string
		index *search.Index
		busy  bool
	}
	ui.DynamicOn(func() stamp { p.watchModel(); return stamp{query.Get(), p.search.index, p.search.busy} }, func(st stamp) {
		results = p.results(st.query)
		if len(results) == 0 {
			if st.busy {
				phoneCaption(i18n.T("正在搜索…"))
			} else {
				phoneCaption(i18n.T("没有匹配的文档"))
			}
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			for _, res := range results {
				title := vault.Title(res.at.rel)
				phoneButton(ui.Row(), "phone-hit:"+res.at.space+"/"+res.at.rel, title, func() { p.showDocument(res.at) }).
					Style(s.Height(60), s.Gap(12), s.Padding(0, 10), s.NoShrink(true)).Children(func() {
					fileIcon(res.at.rel, title, 20)
					ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
						phoneTitle(docName(title), 16)
						if res.hint != "" {
							phoneCaption(res.hint)
						}
					})
				})
			}
		})
	})
}
