package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fuzzy"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/uistate"
	"github.com/Ciao1019/ArcMD/internal/update"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/wiki"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paletteLimit is how many results the command bar shows.
const paletteLimit = 9

// palette is the command bar's state.
type palette struct {
	open      bool
	query     string
	lastQuery string
	index     int
	reveal    bool
	pane      *splitPane // document picker for one split pane
	// bookmarks lists the bookmarks instead (bookmarks.go); renaming is
	// the one being named while renameOn, newLabel what is typed.
	bookmarks     bool
	renaming      space.Bookmark
	renameOn      bool
	renameFocused bool
	newLabel      string
	// confirm is the dangerous command waiting for its second Enter.
	confirm string
}

// action is a result of the command bar.
type action struct {
	kind     string // "文档", "最近", "内容", "空间", "命令", "插件"
	title    string
	hint     string
	keywords string
	run      func()
	// doc is the document a document's action opens, to leave its text hit
	// out; snippet and match show where a text hit found the query.
	doc      place
	snippet  string
	match    [2]int
	findTerm string
	// bookmark is the bookmark a bookmark's action goes to; faded marks one
	// whose block is gone.
	bookmark *space.Bookmark
	faded    bool
	// danger asks for a second Enter or click before running: what it
	// cannot take back, as discarding edits.
	danger bool
}

type palettePillMatch struct{}

func (a *App) openPalette() {
	a.palette = palette{open: true}
	defer a.modelChanged()
	// Other spaces' folders are read again for their documents' names,
	// and the index takes in what changed since.
	active := a.state.ActiveSpace()
	post := a.asyncPost()
	if !a.search.async || post == nil {
		for id := range a.pageTrees {
			if active == nil || id != active.ID {
				delete(a.pageTrees, id)
			}
		}
		a.refreshSearch()
		return
	}
	if a.pageTrees == nil {
		a.pageTrees = map[string]pageTree{}
	}
	type spaceJob struct {
		id       string
		root     string
		external bool
		files    map[string]string
	}
	var jobs []spaceJob
	for _, sp := range a.state.Spaces {
		if active != nil && sp.ID == active.ID {
			continue
		}
		if _, ok := a.pageTrees[sp.ID]; !ok {
			// Seed an empty placeholder so frame 0 opens with zero main-thread
			// directory I/O; the background scan fills it in right after.
			a.pageTrees[sp.ID] = pageTree{}
		}
		jobs = append(jobs, spaceJob{
			id:       sp.ID,
			root:     sp.Root,
			external: sp.IsExternal(),
			files:    maps.Clone(sp.ExternalFiles),
		})
	}
	if len(jobs) > 0 {
		go func() {
			type scanned struct {
				id    string
				nodes []*vault.Node
				err   error
			}
			out := make([]scanned, 0, len(jobs))
			for _, j := range jobs {
				if j.external {
					out = append(out, scanned{id: j.id, nodes: vault.Files(j.files).Tree()})
				} else {
					nodes, err := vault.Tree(j.root)
					out = append(out, scanned{id: j.id, nodes: nodes, err: err})
				}
			}
			post(func() {
				if a.pageTrees == nil {
					a.pageTrees = map[string]pageTree{}
				}
				curActive := a.state.ActiveSpace()
				for _, res := range out {
					if curActive != nil && curActive.ID == res.id {
						continue
					}
					if sp := a.state.Get(res.id); sp != nil {
						nodes := res.nodes
						if res.err == nil {
							nodes = dropTreeFolder(nodes, attachmentFolder(sp))
						}
						arrangeNodes(sp, "", nodes)
						a.pageTrees[res.id] = pageTree{nodes, res.err}
					}
				}
				a.pageTreesGen++
			})
		}()
	}
	a.refreshSearch()
}

// actions lists everything the command bar can do, before filtering.
func (a *App) actions() []action {
	var out []action
	doc := func(id string, n *vault.Node) {
		rel := n.Path
		out = append(out, action{kind: i18n.T("文档"), title: n.Title(), hint: a.docHint(id, rel),
			doc: place{id, rel}, run: func() { a.openAnywhere(id, rel) }})
	}
	active := a.state.ActiveSpace()
	if active != nil {
		for _, n := range a.docs {
			doc(active.ID, n)
		}
	}
	// Then every other space's, so that a document is found wherever it is.
	for _, sp := range a.state.Spaces {
		if active != nil && sp.ID == active.ID {
			continue
		}
		nodes, _ := a.treeOf(sp)
		var walk func([]*vault.Node)
		walk = func(nodes []*vault.Node) {
			for _, n := range nodes {
				if n.Dir {
					walk(n.Children)
				} else {
					doc(sp.ID, n)
				}
			}
		}
		walk(nodes)
	}
	if a.palette.pane != nil {
		return out
	}
	for _, s := range a.state.Spaces {
		if active != nil && s.ID == active.ID {
			continue
		}
		id := s.ID
		out = append(out, action{kind: i18n.T("空间"), title: i18n.T("切换到 ") + s.Name, hint: s.Icon, run: func() { a.switchSpace(id) }})
	}
	cmd := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run})
	}
	danger := func(title, hint string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, run: run, danger: true})
	}
	if group := a.activePickedGroup(); len(group) > 1 {
		sp := a.state.ActiveSpace()
		raw := a.activePickedRaw()
		anyDir := false
		var docPaths []string
		for _, p := range raw {
			node := vault.Find(a.tree, p)
			if node != nil && node.Dir {
				anyDir = true
			} else if vault.IsDocument(p) {
				docPaths = append(docPaths, p)
			}
		}
		if !sp.IsExternal() {
			g := slices.Clone(group)
			cmd(fmt.Sprintf(i18n.T("新建包含这 %d 项的文件夹"), len(g)), "", func() { a.newFolderWithGroup(g) })
			for _, f := range collectFolders(a.tree) {
				invalid := false
				allThere := true
				for _, p := range g {
					if under(f.Path, p) {
						invalid = true
						break
					}
					if parentDir(p) != f.Path || sp.IsPinned(p) {
						allThere = false
					}
				}
				if !invalid && !allThere {
					dst := f.Path
					cmd(fmt.Sprintf(i18n.T("将已选 %d 项移到「%s」"), len(g), folderMenuLabel(dst)), "", func() {
						a.placeEntries(g, dst, len(a.childrenOf(dst)))
					})
				}
			}
		}
		if !anyDir && len(docPaths) >= 2 && len(docPaths) <= splitLimit {
			docs := slices.Clone(docPaths)
			cmd(i18n.T("在分屏中打开已选文档"), "", func() { a.openPickedInSplit(sp, docs) })
		}
		g := slices.Clone(group)
		cmd(fmt.Sprintf(i18n.T("复制已选 %d 项"), len(g)), "", func() { a.copyEntries(sp, g) })
		cmd(fmt.Sprintf(i18n.T("将已选 %d 项移到废纸篓"), len(g)), "", func() { a.trashGroup(g) })
		cmd(i18n.T("取消侧边栏多选"), "Esc", func() { a.clearPicks("") })
	}
	if a.doc != nil {
		cmd(i18n.T("添加分屏"), a.keyLabel("split-add"), a.addSplitPane)
	}
	if a.split != nil {
		cmd(i18n.T("关闭此分屏"), a.keyLabel("split-close"), func() { a.closePane(a.split.active) })
		cmd(i18n.T("切换到下一个分屏"), a.keyLabel("split-next"), a.cyclePane)
		cmd(i18n.T("切换分屏排列方向"), "", func() { a.split.vertical = !a.split.vertical })
		cmd(i18n.T("均分所有分屏"), "", a.equalSplit)
		cmd(i18n.T("从分屏中分离"), "", a.separateSplit)
	}
	dir := a.currentDir()
	cmd(i18n.T("打开文件…"), "", a.chooseExternalFiles)
	if label := a.externalFolderSwitchLabel(active); label != "" {
		cmd(i18n.T(label), "", func() { a.toggleExternalFolder(active) })
	}
	rememberCmd := i18n.T("打开外部文件时自动记入外部空间")
	if a.rememberExternal() {
		rememberCmd = i18n.T("打开外部文件时改为临时打开（不记住）")
	}
	cmd(rememberCmd, "", func() {
		a.prefs.ExternalRemember = !a.prefs.ExternalRemember
		a.savePrefs()
	})
	siblingCmd := i18n.T("打开外部文件时显示同目录文档")
	if a.prefs != nil && a.prefs.ExternalSiblingFolder {
		siblingCmd = i18n.T("打开外部文件时隐藏同目录文档")
	}
	cmd(siblingCmd, "", func() {
		a.prefs.ExternalSiblingFolder = !a.prefs.ExternalSiblingFolder
		a.applyExternalFolderPreference()
	})
	if ext := a.state.Get(space.ExternalID); ext != nil {
		if len(ext.ExternalFiles) > 0 {
			cmd(i18n.T("清理外部空间中不存在的文件"), "", func() { a.cleanMissingExternal(ext) })
		}
		if a.regularSpaceCount() > 0 {
			if len(ext.ExternalFiles) > 0 {
				// Clearing a non-empty collection also drops its history and
				// references, so the command bar asks for a second Enter.
				danger(i18n.T("清空并隐藏外部空间"), "", a.clearAndHideExternal)
			} else {
				cmd(i18n.T("清空并隐藏外部空间"), "", a.clearAndHideExternal)
			}
		}
	}
	cmd(i18n.T("打开 PDF 文件…"), "", a.choosePDFFile)
	cmd(i18n.T("在所有文档中查找和替换…"), a.keyLabel("replace-all"), a.openReplaceAll)
	if !active.IsExternal() {
		cmd(i18n.T("新建文档"), a.keyLabel("new-doc"), func() { a.newDoc(dir) })
		cmd(i18n.T("新建白板"), a.keyLabel("new-board"), func() { a.newWhiteboard(dir) })
		cmd(i18n.T("新建数据库"), a.keyLabel("new-database"), func() { a.newDatabase(dir) })
		cmd(i18n.T("从网页链接导入…"), "", func() { a.openWebClipModal(dir, "") })
		cmd(i18n.T("导入文件夹…"), "", a.pickAndImportFolder)
		cmd(i18n.T("从 CSV 导入数据库…"), "", func() { a.pickAndImportCSV(nil) })
		cmd(i18n.T("从 Notion 导出导入 (ZIP)…"), "", a.pickAndImportNotionZIP)
		cmd(i18n.T("从 Notion 导出导入 (文件夹)…"), "", a.pickAndImportNotionFolder)
		cmd(i18n.T("新建文件夹"), a.keyLabel("new-folder"), func() { a.newFolder(dir) })
		if a.canPasteInto(active, dir) {
			cmd(i18n.T("粘贴到当前文件夹"), "", func() { a.pasteInto(active, dir, "") })
		}
		cmd(i18n.T("今日笔记"), a.keyLabel("daily"), a.openDaily)
		for _, t := range a.spaceTemplates(a.state.ActiveSpace()) {
			cmd(i18n.T("从模板新建：")+t.Name, "", func() { a.newFromTemplate(dir, t) })
		}
		cmd(i18n.T("打开模板文件夹"), "", a.openTemplatesFolder)
	}
	cmd(i18n.T("新建空间…"), "", a.newSpaceForm)
	cmd(i18n.T("打开文件夹作为空间…"), "", a.openFolderAsSpace)
	if a.canPullCloudSpaces() {
		cmd(i18n.T("从云端拉取空间…"), "", a.openCloudSyncPull)
	}
	if active != nil {
		cmd(i18n.T("编辑主题颜色…"), "", func() { a.editSpace(active) })
		cmd(i18n.T("更改空间图标…"), "", func() { a.editSpaceProperty(active, "icon") })
		if !active.IsExternal() {
			cmd(i18n.T("重命名空间…"), "", func() { a.editSpaceProperty(active, "name") })
			cmd(i18n.T("刷新当前空间文件夹"), "", func() { a.refreshSpaceFolder(active, true) })
			cmd(i18n.T("更换当前空间文件夹…"), "", func() { a.relocateSpaceFolder(active) })
			if active.ExternalHistory {
				cmd(i18n.T("将版本历史保留在空间文件夹内"), "", func() { a.setSpaceExternalHistory(active, false) })
			} else {
				cmd(i18n.T("将版本历史移至 ArcMD 数据目录"), "", func() { a.setSpaceExternalHistory(active, true) })
			}
			cmd(i18n.T("选择附件目录…"), "", func() { a.chooseAttachmentsFolder(active) })
			cmd(i18n.T("使用文档旁的 assets/文档名 附件目录"), "", func() { a.setBesideDocSubdirAssets(active) })
			cmd(i18n.T("使用文档同名的 .assets 附件目录"), "", func() { a.setPerDocAssets(active, true) })
			cmd(i18n.T("恢复默认附件目录"), "", func() { a.setAttachmentsFolder(active, "") })
			cmd(i18n.T("自定义默认附件目录名…"), "", func() { a.openAssetsDirNameModal(active) })
			cmd(i18n.T("清理未引用附件…"), "", func() { a.openAttachmentCleanup(active) })
		}
	}
	cmd(i18n.T("切换侧边栏"), a.keyLabel("sidebar"), a.toggleSidebar)
	if a.prefs != nil && a.prefs.SidebarWidth != 0 {
		cmd(i18n.T("侧边栏：恢复默认宽度"), "", a.resetSidebarWidth)
	}
	sidebarAutoPeek := i18n.T("关闭侧边栏自动弹出")
	if !a.sidebarAutoPeekEnabled() {
		sidebarAutoPeek = i18n.T("开启侧边栏自动弹出")
	}
	cmd(sidebarAutoPeek, "", a.toggleSidebarAutoPeek)
	cmd(i18n.T("资料库"), a.keyLabel("library"), a.toggleLibrary)
	cmd(i18n.T("所有空间"), a.keyLabel("overview"), a.toggleOverview)
	if active != nil && !active.IsExternal() {
		cmd(i18n.T("空间书桌"), a.keyLabel("space-home"), a.openSpaceHome)
	}
	focus := i18n.T("进入专注模式")
	if a.focus {
		focus = i18n.T("退出专注模式")
	}
	cmd(focus, a.keyLabel("focus"), a.toggleFocus)
	if a.doc != nil && a.doc.isPDF() && a.doc.loadErr == nil {
		outline := i18n.T("展开缩略图与目录")
		if a.outlineOpen() {
			outline = i18n.T("收起缩略图与目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
	}
	outlineLayoutCmds := func() {
		sideCmd := i18n.T("目录：移到右侧")
		if a.prefs.OutlineOnRight() {
			sideCmd = i18n.T("目录：移到左侧")
		}
		cmd(sideCmd, "", func() {
			if a.prefs.OutlineOnRight() {
				a.prefs.OutlinePosition = ""
			} else {
				a.prefs.OutlinePosition = "right"
			}
			a.savePrefs()
		})
		if a.prefs.OutlineWidth != 0 {
			cmd(i18n.T("目录：恢复默认宽度"), "", func() {
				a.prefs.OutlineWidth = 0
				a.savePrefs()
			})
		}
	}
	if a.doc != nil && a.doc.isBook() && a.doc.loadErr == nil {
		outline := i18n.T("展开目录")
		if a.outlineOpen() {
			outline = i18n.T("收起目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
	}
	if a.doc != nil && a.doc.isMDZ() && a.doc.mdz.hasActivePage() {
		outline := i18n.T("展开目录")
		if a.outlineOpen() {
			outline = i18n.T("收起目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
		if len(a.doc.mdz.pages) <= 1 || !a.doc.mdz.sidebarOpen || a.focus {
			outlineLayoutCmds()
		}
	}
	if a.doc != nil && !a.doc.isWhiteboard() && !a.doc.isPDF() && !a.doc.isBook() && !a.doc.isMDZ() && !a.doc.isDatabase() && a.doc.loadErr == nil && !a.doc.source {
		outline := i18n.T("展开目录")
		if a.outlineOpen() {
			outline = i18n.T("收起目录")
		}
		cmd(outline, a.keyLabel("outline"), a.toggleOutline)
		outlineLayoutCmds()
		mm := i18n.T("展开思维导图")
		if a.doc.mindMap != nil {
			mm = i18n.T("收起思维导图")
		}
		cmd(mm, a.keyLabel("mindmap"), a.toggleActiveDocumentMap)
		if a.doc.mindMap != nil {
			layoutCmd := i18n.T("思维导图：切换为双侧布局")
			if a.prefs.MindMapBothSides {
				layoutCmd = i18n.T("思维导图：切换为单侧布局")
			}
			cmd(layoutCmd, "", func() {
				a.prefs.MindMapBothSides = !a.prefs.MindMapBothSides
				a.savePrefs()
			})
			cmd(i18n.T("思维导图：居中并适应画布"), "", func() {
				if a.doc != nil && a.doc.mindMap != nil {
					a.doc.mindMap.CenterAndFit()
				}
			})
			if a.doc.mindMap.HasFoldable() {
				if a.doc.mindMap.HasFolded() {
					cmd(i18n.T("思维导图：展开全部节点"), "", func() {
						if a.doc != nil && a.doc.mindMap != nil {
							a.doc.mindMap.UnfoldAll()
						}
					})
				} else {
					cmd(i18n.T("思维导图：折叠分支"), "", func() {
						if a.doc != nil && a.doc.mindMap != nil {
							a.doc.mindMap.CollapseBranches()
						}
					})
				}
			}
		}
	}
	typewriter := i18n.T("开启打字机滚动")
	if a.prefs.Typewriter {
		typewriter = i18n.T("关闭打字机滚动")
	}
	cmd(typewriter, "", a.toggleTypewriter)
	dim := i18n.T("专注模式下不淡化其他段落")
	if a.prefs.NoDim {
		dim = i18n.T("专注模式下淡化其他段落")
	}
	cmd(dim, "", a.toggleDim)
	minimap := i18n.T("显示文档小地图")
	if a.prefs.Minimap {
		minimap = i18n.T("隐藏文档小地图")
	}
	cmd(minimap, a.keyLabel("minimap"), a.toggleMinimap)
	backlinksCmd := i18n.T("隐藏底部反向链接")
	if a.prefs.HideBacklinks {
		backlinksCmd = i18n.T("显示底部反向链接")
	}
	cmd(backlinksCmd, "", a.toggleBacklinks)
	petCmd := i18n.T("隐藏小海狸伙伴")
	if a.prefs.PetHidden {
		petCmd = i18n.T("显示小海狸伙伴")
	}
	cmd(petCmd, "", a.togglePet)
	if a.petEnabled() {
		cmd(i18n.T("摸摸小海狸"), "", a.petPokeNow)
		if a.prefs != nil && a.prefs.PetCustomPos {
			cmd(i18n.T("重置小海狸位置"), "", a.resetPetPosition)
		}
	}
	space := i18n.T("开启中英文自动加空格")
	if a.prefs.AutoSpace {
		space = i18n.T("关闭中英文自动加空格")
	}
	cmd(space, "", func() { a.prefs.AutoSpace = !a.prefs.AutoSpace; a.savePrefs() })
	copyPlain := i18n.T("开启默认复制去除 Markdown 格式")
	if a.prefs.CopyPlainText {
		copyPlain = i18n.T("关闭默认复制去除 Markdown 格式")
	}
	cmd(copyPlain, "", func() { a.prefs.CopyPlainText = !a.prefs.CopyPlainText; a.savePrefs() })
	autosave := i18n.T("关闭自动保存")
	if a.prefs.NoAutosave {
		autosave = i18n.T("开启自动保存")
	}
	cmd(autosave, "", a.toggleAutosave)
	if a.doc != nil && a.doc.loadErr == nil {
		cmd(i18n.T("立即保存"), a.keyLabel("save"), a.saveNow)
		if a.prefs.NoAutosave && a.doc.hasUnsavedChanges() {
			danger(i18n.T("放弃未保存的修改"), "", a.discardCurrentEdits)
		}
	}
	cmd(i18n.T("外观设置…"), "", func() { a.openSettings(tabAppearance) })
	curPaperPreset := a.paperPreset()
	for _, opt := range paperPresetChoices {
		presetID := opt.id
		hint := ""
		if curPaperPreset == presetID {
			hint = i18n.T("当前使用")
		}
		cmd(fmt.Sprintf(i18n.T("纸面配色：%s"), i18n.T(opt.label)), hint, func() {
			a.setPaperPreset(presetID)
		})
	}
	cmd(i18n.T("自定义工具栏…"), "", a.openCustomToolbar)
	cmd(i18n.T("打开样式配置文件"), "", a.openStyleConfigFile)
	cmd(i18n.T("重新载入样式配置"), "", a.reloadStyleConfigAction)
	cmdKey := func(title, hint, keywords string, run func()) {
		out = append(out, action{kind: i18n.T("命令"), title: title, hint: hint, keywords: keywords, run: run})
	}
	ask := i18n.T("打开助手")
	if a.qa.open {
		ask = i18n.T("关闭助手")
	}
	cmdKey(ask, a.keyLabel("ask"), "问答 提问 向当前空间提问 关闭问答 ai ask assistant", a.toggleQA)
	cmdKey(i18n.T("助手：新对话"), "", "问答 问答：新对话 新对话 ai ask assistant", func() { a.qa.open = true; a.clearQA() })
	modeHint := i18n.T("当前：助手")
	nextMode := agent.ModeAsk
	if a.qaMode() == agent.ModeAsk {
		modeHint = i18n.T("当前：仅问答")
		nextMode = agent.ModeAssistant
	}
	cmdKey(i18n.T("切换助手 / 仅问答模式"), modeHint, "助手 问答 仅问答 模式 ai ask assistant mode", func() {
		a.qa.open = true
		a.setQAMode(nextMode)
	})
	if a.doc != nil && a.doc.loadErr == nil {
		docTitle := a.doc.title()
		cmdKey(i18n.T("让助手总结当前文档"), "", "助手 总结 摘要 问答 ai ask assistant summarize", func() {
			a.openAssistantWithPrompt(fmt.Sprintf(i18n.T("请总结当前文档《%s》的核心要点和关键结论。"), docTitle), true)
		})
		if ed := a.doc.activeRichEditor(); ed != nil {
			selHint := ""
			if strings.TrimSpace(ed.SelectedText()) == "" {
				selHint = i18n.T("需先选中文本")
			}
			cmdKey(i18n.T("让助手润色当前选区"), selHint, "助手 润色 改写 选区 问答 ai ask assistant polish", func() {
				if a.doc != nil {
					if edNow := a.doc.activeRichEditor(); edNow != nil && strings.TrimSpace(edNow.SelectedText()) != "" {
						a.qaApplySelectionQuickAction("polish")
						return
					}
				}
				a.openAssistantWithPrompt("", false)
				a.notify(i18n.T("请先在文档中选中要润色的文本。"))
			})
		}
	}
	if active != nil {
		cmdKey(i18n.T("让助手整理空间待办"), "", "助手 待办 任务 整理 问答 ai ask assistant tasks todo", func() {
			a.openAssistantWithPrompt(i18n.T("请列出当前空间所有未完成的待办任务，按文档和优先级帮我整理。"), true)
		})
	}
	cmdKey(i18n.T("AI 助手设置…"), "", "AI 问答设置 问答 设置 ai ask assistant settings", func() { a.openSettings(tabAI) })
	cmd(i18n.T("本地 Agent 接入设置…"), "", func() { a.openSettings(tabAI) })
	cmd(i18n.T("安装本地 Agent Skill"), "", a.installAgentSkillsAction)
	cmd(i18n.T("浏览器剪藏设置…"), "", func() { a.openSettings(tabAI) })
	cmd(i18n.T("安装浏览器剪藏连接"), "", a.installClipperHostAction)
	cmd(i18n.T("书签…"), a.keyLabel("bookmarks"), a.openBookmarks)
	if sp := a.state.ActiveSpace(); sp != nil && !sp.IsExternal() {
		cmd(i18n.T("重试恢复评论"), "", a.retryPendingCommentRestores)
	}
	if a.doc != nil && a.doc.supportsComments() {
		cmd(i18n.T("显示/隐藏批注栏"), a.keyLabel("comments"), a.toggleCommentsPanel)
		if a.canStartComment(a.doc) && a.doc.ed.CanCommentSelection() {
			cmd(i18n.T("为选中文本添加批注"), "Cmd+Alt+C", func() {
				a.doc.ed.TriggerCommentSelection()
			})
		}
		if a.doc.comments != nil && a.doc.comments.HasPending() {
			cmd(i18n.T("重试恢复未保存批注"), "", func() {
				a.flushCurrent()
				a.modelChanged()
			})
		}
	}
	cmd(i18n.T("知识卡片库…"), "", a.openCardsLibrary)
	cmd(i18n.T("新建知识卡片…"), "", a.openNewCardModal)
	cmd(i18n.T("按标签浏览"), "#", func() { a.openPalette(); a.palette.query = "#" })
	cmd(i18n.T("最近删除…"), "", a.openTrash)
	if len(a.state.Spaces) > 1 {
		cmd(i18n.T("下一个空间"), a.keyLabel("next-space"), func() { a.stepSpace(1) })
		cmd(i18n.T("上一个空间"), a.keyLabel("prev-space"), func() { a.stepSpace(-1) })
	}
	cmd(i18n.T("插件…"), "", a.openPlugins)
	cmd(i18n.T("变更与冲突 (Git Diff)…"), "", a.openGitChanges)
	cmd(i18n.T("设置…"), a.keyLabel("settings"), func() { a.openSettings(tabGeneral) })
	cmd(i18n.T("键盘快捷键"), "", func() { a.openSettings(tabShortcuts) })
	cmd(i18n.T("关于 ArcMD"), "", func() { a.openSettings(tabAbout) })
	cmd(i18n.T("新手教程"), "", a.startTour)
	cmd(i18n.T("检查更新…"), "", a.checkForUpdates)
	cmd(i18n.T("查看更新日志"), "", func() { a.openWhatsNew(Version) })
	if n := a.updateNotice(); n != nil && n.Kind == update.Ready {
		cmd(i18n.T("重新启动以安装更新"), "", a.installUpdate)
	}
	auto := i18n.T("开启后台自动下载更新")
	if a.prefs.AutoDownloadUpdate {
		auto = i18n.T("关闭后台自动下载更新")
	}
	cmd(auto, "", a.toggleAutoUpdate)
	cmd(i18n.T("刷新文档列表"), "", a.refreshTree)
	if a.canGo(-1) {
		cmd(i18n.T("后退"), "⌘[", func() { a.goHistory(-1) })
	}
	if a.canGo(1) {
		cmd(i18n.T("前进"), "⌘]", func() { a.goHistory(1) })
	}
	if a.doc != nil {
		rel := a.doc.rel
		sp := a.doc.space
		if sp.IsExternal() {
			if sp.IsTemporaryExternal(rel) {
				cmd(i18n.T("将当前临时文档保留到外部空间"), "", func() { a.keepExternal(sp, rel) })
				cmd(i18n.T("关闭并忘记当前临时文档"), "", func() { a.forgetExternal(sp, rel) })
			} else {
				cmd(i18n.T("从外部空间移除"), "", func() { a.forgetExternal(sp, rel) })
			}
		}
		fav := i18n.T("添加到收藏")
		if a.state.IsFavorite(sp.ID, rel) {
			fav = i18n.T("从收藏中移除")
		}
		cmd(fav, "", func() { a.toggleFavorite(sp, rel) })
		pin := i18n.T("置顶文档")
		if sp.IsPinned(rel) {
			pin = i18n.T("取消置顶文档")
		}
		cmd(pin, "", func() { a.togglePin(sp, rel) })
		if d := a.bookmarkable(); d != nil {
			mark := i18n.T("添加书签")
			if a.caretMarked(d) {
				mark = i18n.T("移除书签")
			}
			cmd(mark, a.keyLabel("bookmark"), a.toggleBookmarkAtCaret)
			cmd(i18n.T("上一个书签"), a.keyLabel("prev-bookmark"), func() { a.stepBookmark(-1) })
			cmd(i18n.T("下一个书签"), a.keyLabel("next-bookmark"), func() { a.stepBookmark(1) })
		}
		if inPins(sp, rel) {
			cmd(i18n.T("关闭并保持置顶"), "", func() { a.closeOpen(sp, rel) })
		}
		switch {
		case a.doc.conflict:
			if !a.doc.isWhiteboard() && !a.doc.isDatabase() {
				cmd(i18n.T("三栏合并当前冲突…"), "", func() { a.openMergeForDiskConflict(a.doc) })
			}
			cmd(i18n.T("保留我的修改"), "", a.keepMine)
			danger(i18n.T("使用磁盘上的版本（放弃我的修改）"), "⌘R", a.useDisk)
		case a.doc.missing:
			cmd(i18n.T("重新保存到原位置"), "", a.keepMine)
			danger(i18n.T("放弃修改并关闭"), "", a.useDisk)
		default:
			if cf, ok := a.findConflictForDoc(a.doc); ok {
				cmd(i18n.T("三栏合并当前冲突…"), "", func() { a.openMergeForConflict(cf) })
			}
		}
		if a.doc.isPDF() {
			cmd(i18n.T("在 PDF 中查找…"), a.keyLabel("find"), func() { a.doc.pdf.OpenFind() })
			cmd(i18n.T("PDF：适应宽度"), "⌘0", func() {
				a.doc.pdf.FitMode = editor.PDFFitWidth
				a.doc.pdf.Zoom = 1.0
			})
			cmd(i18n.T("PDF：适应整页"), "", func() { a.doc.pdf.FitMode = editor.PDFFitPage })
			spread := i18n.T("PDF：双页并排视图")
			if a.doc.pdf.TwoPage {
				spread = i18n.T("PDF：单页连续视图")
			}
			cmd(spread, "", func() {
				a.doc.pdf.TwoPage = !a.doc.pdf.TwoPage
				a.doc.pdf.GoToPage(a.doc.pdf.CurrentPage, true)
			})
			cmd(i18n.T("PDF：顺时针旋转 90°"), "", func() { a.doc.pdf.RotateCW() })
		} else if a.doc.isBook() {
			cmd(i18n.T("在文档中查找…"), a.keyLabel("find"), func() { a.doc.book.OpenFind() })
			if a.doc.book.IsEPUB() {
				if a.doc.book.ChapterCount() > 1 {
					cmd(i18n.T("EPUB：上一章"), "", func() { a.doc.book.StepChapter(-1) })
					cmd(i18n.T("EPUB：下一章"), "", func() { a.doc.book.StepChapter(1) })
				}
				cmd(i18n.T("EPUB：将当前章节另存为 Markdown"), "", func() { a.saveBookAsMarkdown(a.doc) })
			} else if a.doc.book.IsHTML() {
				srcLabel := i18n.T("HTML：查看源码")
				if a.doc.book.ShowSource {
					srcLabel = i18n.T("HTML：返回阅读视图")
				}
				cmd(srcLabel, "", func() { a.doc.book.ToggleSource() })
				cmd(i18n.T("HTML：在默认浏览器中打开"), "", func() { a.openBookInBrowserFor(a.doc, "") })
				cmd(i18n.T("HTML：另存为 Markdown 笔记"), "", func() { a.saveBookAsMarkdown(a.doc) })
			}
		} else if a.doc.isMDZ() {
			mdzDoc := a.doc
			if mdzDoc.mdz.hasActivePage() {
				cmd(i18n.T("在文档中查找…"), a.keyLabel("find"), func() {
					if ed := mdzDoc.mdz.activeEditor(); ed != nil {
						ed.OpenFind(false)
					}
				})
				if len(mdzDoc.mdz.pages) > 1 {
					railLabel := i18n.T("MDZip：展开包内文件")
					if mdzDoc.mdz.sidebarOpen {
						railLabel = i18n.T("MDZip：收起包内文件")
					}
					cmd(railLabel, "", func() { mdzDoc.mdz.sidebarOpen = !mdzDoc.mdz.sidebarOpen })
					cmd(i18n.T("MDZip：上一页"), "", func() { mdzDoc.mdz.stepPage(-1) })
					cmd(i18n.T("MDZip：下一页"), "", func() { mdzDoc.mdz.stepPage(1) })
				}
			}
			if mdzDoc.mdz.hasActivePage() {
				if ed := mdzDoc.mdz.activeEditor(); ed != nil {
					cmd(i18n.T("复制为纯文本"), a.keyLabel("copy-plain"), func() { ed.CopyPlainText(); ed.Focus() })
				}
			}
			if mdzDoc.mdz.archive != nil && len(mdzDoc.mdz.pages) > 0 {
				cmd(i18n.T("MDZip：解包另存为文档"), "", func() { a.unpackMDZAsDocument(mdzDoc) })
			}
		} else if a.doc.isWhiteboard() {
			wbDoc := a.doc
			if wbDoc.loadErr == nil {
				cmd(i18n.T("导出 PNG 图片"), "", func() { a.exportWhiteboardPNG(wbDoc) })
				cmd(i18n.T("复制为 PNG 图片"), "", func() { a.copyWhiteboardPNG(wbDoc) })
			}
			cmd(i18n.T("导出 SVG 文件"), "", func() { a.exportWhiteboardSVG(wbDoc) })
			cmd(i18n.T("适应画布"), "", func() { a.doc.board.FitToContent(ui.Rect{}) })
			if !a.doc.boardReadOnly {
				cmd(i18n.T("撤销"), "⌘Z", func() { a.doc.board.Undo() })
				cmd(i18n.T("重做"), "⇧⌘Z", func() { a.doc.board.Redo() })
			}
		} else if a.doc.isDatabase() {
			dbDoc := a.doc
			cmd(i18n.T("导出 CSV 文件"), "", func() { _, _ = a.exportDatabaseCSV(dbDoc) })
			if !sp.IsExternal() {
				cmd(i18n.T("向当前数据库导入 CSV…"), "", func() { a.pickAndImportCSV(dbDoc) })
				cmd(i18n.T("新建记录"), "", func() {
					if rec, err := dbDoc.dbView.Store.CreateRecord(i18n.T("无标题"), nil, ""); err == nil && rec != nil {
						dbDoc.dbDirtySnapshot = true
						a.refreshTree()
						a.refreshSearch()
					}
				})
				cmd(i18n.T("撤销"), "⌘Z", func() {
					if paths, ok := dbDoc.dbView.Store.Undo(); ok {
						a.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, paths)
					}
				})
				cmd(i18n.T("重做"), "⇧⌘Z", func() {
					if paths, ok := dbDoc.dbView.Store.Redo(); ok {
						a.syncDatabaseEditsToDocs(sp, dbDoc, dbDoc.dbView.Store, paths)
					}
				})
			}
		} else {
			d := a.doc
			if d.loadErr == nil && d.mindMap == nil {
				cmd(i18n.T("查找"), a.keyLabel("find"), func() { a.openDocumentFind(d, false) })
				if !d.ed.ReadOnly {
					cmd(i18n.T("查找和替换"), a.keyLabel("replace"), func() { a.openDocumentFind(d, true) })
				}
			}
			mode := i18n.T("Markdown 源码模式")
			if a.doc.source {
				mode = i18n.T("返回富文本编辑")
			}
			cmd(mode, a.keyLabel("source"), a.toggleSource)
			if a.doc.source {
				splitCmd := i18n.T("源码模式：开启分栏预览")
				if a.doc.sourceSplit {
					splitCmd = i18n.T("源码模式：关闭分栏预览")
				}
				docRef := a.doc
				cmd(splitCmd, "", func() { a.toggleSourceSplit(docRef) })
				if a.doc.sourceSplit {
					cmd(i18n.T("源码模式：对调左右分栏"), "", a.swapSourceSplit)
				}
			}
		}
		if !a.doc.isPDF() && !a.doc.isBook() && !a.doc.isMDZ() {
			cmd(i18n.T("版本历史…"), a.keyLabel("history"), a.openVersions)
			if !a.doc.isDatabase() {
				cmd(i18n.T("导出 PDF"), a.keyLabel("export-pdf"), a.exportPDF)
				cmd(i18n.T("打印…"), "", a.printDoc)
			}
		}
		cmd(i18n.T("重命名文档"), "", func() {
			if a.focus || a.library.open || (a.folded() && !a.sidebarAutoPeekEnabled()) {
				a.revealSidebar()
			}
			a.renameIn(sp, rel)
		})
		cmd(i18n.T("复制当前文档"), "", func() { a.copyEntries(sp, []string{rel}) })
		if !sp.IsExternal() {
			cmd(i18n.T("创建当前文档副本"), "", func() { a.duplicateEntry(sp, rel) })
		}
		if a.canAdjustPageWidth(a.doc) {
			if a.prefs.FullWidth() {
				cmd(i18n.T("退出全宽显示"), a.keyLabel("full-width"), a.toggleFullWidth)
			}
			for _, opt := range pageWidthChoices {
				if opt.value == a.prefs.Page {
					continue
				}
				page := opt.value
				key := ""
				if page == "full" {
					key = a.keyLabel("full-width")
				}
				cmd(fmt.Sprintf(i18n.T("页面宽度：%s"), i18n.T(opt.label)), key, func() { a.setPageWidth(page) })
			}
		}
		if a.canZoomPage(a.doc) {
			cmd(i18n.T("放大页面"), a.keyLabel("zoom-in"), func() { a.stepPageZoom(1) })
			cmd(i18n.T("缩小页面"), a.keyLabel("zoom-out"), func() { a.stepPageZoom(-1) })
			if a.pageZoom() != prefs.DefaultPageZoom {
				cmd(i18n.T("重置页面缩放"), a.keyLabel("zoom-reset"), a.resetPageZoom)
			}
		}
		if a.doc.loadErr == nil && !a.doc.source && !a.doc.isWhiteboard() && !a.doc.isPDF() && !a.doc.isBook() && !a.doc.isMDZ() && !a.doc.isDatabase() {
			a.editorActions(cmd)
		}
		if !a.doc.isWhiteboard() && !a.doc.isPDF() && !a.doc.isBook() && !a.doc.isMDZ() && !a.doc.isDatabase() {
			if a.doc.loadErr == nil {
				cmd(i18n.T("导出 Word (.docx)"), "", a.exportDOCX)
				cmd(i18n.T("导出长图片…"), "", a.openLongImageExport)
				cmd(i18n.T("复制为长图片"), "", a.copyLongImage)
			}
			cmd(i18n.T("导出 Markdown 文件"), "", a.exportMarkdown)
			cmd(i18n.T("将当前文档存为模板"), "", a.saveAsTemplate)
			cmd(i18n.T("导出 HTML 网页"), "", a.exportHTML)
			cmd(i18n.T("导出 MDZip (.mdz)"), "", a.exportMDZ)
		}
		cmd(i18n.T("在新窗口中打开当前文档"), "", func() { a.openInWindow(sp, rel) })
		cmd(i18n.RevealDocumentInFileManager(), "", func() { a.revealIn(sp, rel) })
	}
	for _, p := range a.installed {
		if !p.Enabled {
			continue
		}
		pluginPtr := p
		pluginName := i18n.T(pluginPtr.Manifest.Name)
		for _, pc := range pluginPtr.Manifest.Contributes.Commands {
			if pc.Hidden {
				continue
			}
			switch pc.When {
			case "document":
				if a.doc == nil || a.doc.loadErr != nil {
					continue
				}
			case "selection":
				if !pluginRichDoc(a.doc) || a.doc.ed.Composing() {
					continue
				}
				s, e := a.doc.ed.Positions()
				if s == e {
					continue
				}
			}
			cmdID := pc.ID
			out = append(out, action{kind: i18n.T("插件"), title: i18n.T(pc.Title), hint: pluginName, run: func() {
				a.runPluginCommand(pluginPtr, cmdID, nil, false)
			}})
		}
		if len(pluginPtr.Manifest.Contributes.Settings) > 0 {
			out = append(out, action{kind: i18n.T("插件"), title: pluginName + i18n.T("：设置…"), hint: pluginName, run: func() {
				a.openPluginSettings(pluginPtr.Manifest.ID)
			}})
		}
	}
	return out
}

// results filters and ranks the actions by the query. With no query, the
// documents last shown come first, then commands. With one, names match
// fuzzily, active space first among equals, and below them come the
// documents whose text holds the query.
func (a *App) results() []action {
	q := a.palette.query
	if a.palette.bookmarks {
		return a.bookmarkResults(q)
	}
	if strings.TrimSpace(q) == "" {
		return a.idleResults()
	}
	if strings.HasPrefix(strings.TrimSpace(q), "#") {
		return a.tagResults(q)
	}
	type scored struct {
		action
		score int
	}
	var ms []scored
	for _, act := range a.actions() {
		var s int
		var ok bool
		if act.kind == i18n.T("文档") {
			s, ok = fuzzy.ScoreWithHint(q, act.title, act.hint)
		} else {
			s, ok = fuzzy.Score(q, act.title)
			if !ok && act.keywords != "" {
				s, ok = fuzzy.ScoreWithHint(q, act.title, act.keywords)
			}
		}
		if !ok {
			continue
		}
		if act.kind == i18n.T("命令") && slices.Contains(a.prefs.RecentCommands, act.title) {
			s += recentBonus // a command used lately before its peers
		}
		ms = append(ms, scored{act, s})
	}
	slices.SortStableFunc(ms, func(x, y scored) int { return y.score - x.score })
	hits := a.textHits(q)
	limit := paletteLimit
	if len(hits) > 0 {
		limit = paletteLimit - min(len(hits), 3) // room for a few text hits
	}
	out := make([]action, 0, paletteLimit+searchLimit)
	named := map[place]bool{}
	for _, m := range ms[:min(len(ms), limit)] {
		out = append(out, m.action)
		if m.kind == i18n.T("文档") {
			named[m.doc] = true
		}
	}
	query := q
	for _, h := range hits {
		p := place{h.Space, h.Path}
		if named[p] {
			continue // already listed by its name
		}
		hint := a.docHint(h.Space, h.Path)
		if h.Count > 1 {
			hint = strings.TrimPrefix(hint+fmt.Sprintf(i18n.T(" · %d 处"), h.Count), " · ")
		}
		id, rel, term := h.Space, h.Path, h.Term
		out = append(out, action{kind: i18n.T("内容"), title: vault.Title(rel), hint: hint, doc: p,
			snippet: h.Snippet, match: h.Match, findTerm: term, run: func() { a.openAtTextTerm(id, rel, query, term) }})
	}
	return out
}

// recentBonus lifts the commands used lately in the bar's matches, and
// recentCommands is how many it remembers.
const (
	recentBonus    = 12
	recentCommands = 5
)

// rememberCommand keeps title as the command used last.
func (a *App) rememberCommand(title string) {
	list := slices.DeleteFunc(slices.Clone(a.prefs.RecentCommands), func(s string) bool { return s == title })
	list = append([]string{title}, list...)
	a.prefs.RecentCommands = list[:min(len(list), recentCommands)]
	a.savePrefs()
}

// recentLimit is how many documents last shown the idle bar lists.
const recentLimit = 4

// idleResults are the bar's results before anything is typed: the
// documents last shown, then commands, then the rest of the documents.
func (a *App) idleResults() []action {
	var out []action
	for _, p := range a.recentPlaces(recentLimit) {
		id, rel := p.space, p.rel
		out = append(out, action{kind: i18n.T("最近"), title: vault.Title(rel), hint: a.docHint(id, rel), doc: p,
			run: func() { a.openAnywhere(id, rel) }})
	}
	all := a.actions()
	// The commands used last come first.
	recent := map[string]bool{}
	for _, title := range a.prefs.RecentCommands {
		for _, act := range all {
			if act.kind == i18n.T("命令") && act.title == title && !act.danger {
				act.hint = strings.TrimPrefix(act.hint+i18n.T(" · 最近使用"), " · ")
				out = append(out, act)
				recent[title] = true
				break
			}
		}
	}
	for _, act := range all {
		if act.kind == i18n.T("命令") && !recent[act.title] {
			out = append(out, act)
		}
	}
	for _, act := range all {
		if act.kind != i18n.T("命令") {
			out = append(out, act)
		}
	}
	return out[:min(len(out), paletteLimit)]
}

// paletteView is the command bar, over the dimmed window.
func (a *App) paletteView() {
	c := ui.Current()
	p := &a.palette
	if !p.open {
		return
	}

	winW, winH := c.Size().Peek().Width, c.Size().Peek().Height
	width := min(float32(560), winW-80)
	var bounds ui.Rect
	if p.pane != nil && p.pane.bounds.W > 0 {
		bounds = p.pane.bounds
		width = min(width, max(float32(280), bounds.W-64))
	}
	a.spaceModal("palette", &p.open, func(t *ui.Theme) {
		ui.Shortcut(0, ui.KeyDown, func() {
			p.index = min(p.index+1, max(0, len(a.results())-1))
			p.reveal = true
		})
		ui.Shortcut(0, ui.KeyUp, func() {
			p.index = max(0, p.index-1)
			p.reveal = true
		})

		run := func(act action) {
			a.runPaletteAction(act)
		}
		placeholder := i18n.T("搜索文档、内容或执行命令")
		if p.pane != nil {
			placeholder = i18n.T("选择分屏文档")
		}
		if p.bookmarks {
			placeholder = i18n.T("搜索书签")
		}
		ui.Column().Style(style.Width(width), style.Gap(6)).Children(func() {
			input := a.textInput(&p.query).Placeholder(placeholder)
			input.AutoFocus().Label(i18n.T("命令栏")).Style(style.FontSize(16), style.Padding(10, 12))
			input.OnSubmit(func() {
				if res := a.results(); len(res) > 0 {
					run(res[min(p.index, len(res)-1)])
				}
			})
			var paletteScroll uistate.ScrollPosition
			type listState struct {
				query, confirm   string
				index            int
				rename           bool
				indexSource      *search.Index
				bookmarks, trees uint64
			}
			ui.DynamicOn(func() listState {
				a.watchModel()
				return listState{p.query, p.confirm, p.index, p.renameOn, a.search.index, a.bookmarkGen, a.pageTreesGen}
			}, func(listState) {
				res := a.results()
				if p.query != p.lastQuery {
					p.lastQuery, p.index, p.confirm, p.reveal = p.query, 0, "", true
				}
				p.index = max(0, min(p.index, len(res)-1))
				if len(res) == 0 {
					empty := i18n.T("没有匹配的结果")
					switch {
					case p.bookmarks && len(a.state.Bookmarks) == 0:
						empty = i18n.T("还没有书签 · 按 ") + a.firstKey("bookmark") + i18n.T(" 标记当前段落")
					case p.bookmarks:
						empty = i18n.T("没有匹配的书签")
					}
					ui.Text(empty).Style(style.TextColor(t.TextMuted), style.Padding(10, 12))
					return
				}
				ui.ScrollView().Key("palette-results").TrackScroll(paletteScroll.Track()).Style(style.MaxHeight(max(80, winH-190)), style.MinHeight(0)).Children(func() {
					for i, act := range res {
						row := ui.Row().Key(fmt.Sprintf("%s:%s:%d", act.kind, act.title, i)).Style(style.Gap(10), style.Padding(7, 12), style.Radius(7), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(act.title)
						confirming := act.danger && p.confirm == act.title
						renamingMark := act.bookmark != nil && p.renameOn && sameBookmark(p.renaming, *act.bookmark)
						if confirming {
							row.Style(style.Background(t.Danger.Alpha(0.14)))
						} else if i == p.index && renamingMark {
							row.Style(style.Background(t.Accent.Alpha(0.16)))
						} else if i != p.index {
							row.Style(style.Hover(style.Background(t.Text.Alpha(0.06))))
						}
						if act.faded {
							row.Style(ui.LiveOpacity(.55))
						}
						if i == p.index && p.reveal {
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
						if act.bookmark != nil && a.bookmarkRow(row, act) {
							continue
						}
						row.Children(func() {
							if i == p.index && !confirming {
								ui.Box().Key("sel").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(7), style.Background(t.Accent.Alpha(0.16)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 90 * time.Millisecond, Ease: ui.EaseOut}, Position: true, Size: true, Colors: true, Shadow: true, Match: palettePillMatch{}})).PassThrough(true)

							}
							ui.Text(act.kind).Style(style.FontSize(11), style.TextColor(t.TextMuted), style.Width(64), style.NoWrap(true))
							if act.snippet == "" {
								title := ui.Text(act.title).Style(style.Grow(1), style.SingleLine(true), style.MinWidth(0))
								if act.danger {
									title.Style(style.TextColor(t.Danger))
								}
								if confirming {
									ui.Text(i18n.T("再按一次确认，此操作无法撤销")).Style(style.FontSize(12), style.TextColor(t.Danger), style.NoWrap(true))
									return
								}
								if act.hint != "" {
									ui.Text(act.hint).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
								}
								return
							}
							// A text hit: the name over the line it was found on, the
							// match marked as the find box marks it.
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
									ui.Text(act.title).Style(style.Grow(1), style.SingleLine(true), style.MinWidth(0))
									if act.hint != "" {
										ui.Text(act.hint).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
									}
								})
								s, m := act.snippet, act.match
								ui.RichText(func() {
									ui.Text(s[:m[0]])
									ui.Text(s[m[0]:m[1]]).Style(style.TextColor(t.Text), style.FontWeight(600), style.Background(searchMark(t)), style.Radius(3))
									ui.Text(s[m[1]:])
								}).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.SingleLine(true), style.MinWidth(0))
							})
						})
						row.OnClick(func() {
							run(act)
							return
						})
					}
				})
				p.reveal = false
			})
		})
	}, func(panel ui.Element) {
		if bounds.W > 0 {
			panel.Style(style.Position(style.Absolute)).Style(style.Left(min(max(20, bounds.X+(bounds.W-width-40)/2), winW-width-60))).Style(style.Top(max(24, min(bounds.Y+46, winH-260))))
		}
	})
}

// editorActions exposes Markdown operations without permanent formatting UI.
func (a *App) editorActions(cmd func(string, string, func())) {
	ed := a.doc.ed
	after := func(run func()) func() {
		return func() { run(); ed.Focus() }
	}
	lock := i18n.T("锁定文档（只读）")
	if ed.ReadOnly {
		lock = i18n.T("解锁文档")
	}
	cmd(lock, "", func() { ed.SetReadOnly(!ed.ReadOnly) })
	cmd(i18n.T("阅读设置…"), "", func() { a.openSettings(tabAppearance) })
	cmd(i18n.T("跳转脚注 / 返回正文"), "", func() { ed.FollowFootnote() })
	cmd(i18n.T("复制为纯文本"), a.keyLabel("copy-plain"), after(ed.CopyPlainText))
	if ed.ReadOnly {
		return
	}
	numbering := !ed.Doc.HeadingNumbering
	numberingLabel := "开启标题编号"
	if !numbering {
		numberingLabel = "关闭标题编号"
	}
	cmd(i18n.T(numberingLabel), "", after(func() { ed.SetHeadingNumbering(numbering) }))
	listNumbering := !ed.Doc.ListNumbering
	listNumberingLabel := "开启多级列表编号"
	if !listNumbering {
		listNumberingLabel = "关闭多级列表编号"
	}
	cmd(i18n.T(listNumberingLabel), "", after(func() { ed.SetListNumbering(listNumbering) }))
	for _, n := range []int{500, 1000, 2000, 3000, 5000} {
		cmd(fmt.Sprintf(i18n.T("字数目标：%d 字"), n), "", after(func() { ed.SetGoal(n) }))
	}
	if ed.Doc.Goal > 0 {
		cmd(i18n.T("移除字数目标"), "", after(func() { ed.SetGoal(0) }))
	}
	cmd(i18n.T("插入双链…"), "[[", after(ed.StartWikiLink))
	cmd(i18n.T("插入公式"), "", after(ed.InsertMath))
	cmd(i18n.T("插入行内公式"), "", after(ed.InsertInlineMath))
	cmd(i18n.T("插入流程图"), "", after(ed.InsertMermaidFlowchart))
	cmd(i18n.T("插入时序图"), "", after(ed.InsertMermaidSequence))
	cmd(i18n.T("插入状态图"), "", after(ed.InsertMermaidState))
	cmd(i18n.T("插入时间线图"), "", after(ed.InsertMermaidTimeline))
	cmd(i18n.T("插入手绘白板"), "", after(ed.InsertWhiteboard))
	cmd(i18n.T("插入脚注"), "", after(ed.InsertFootnote))
	cmd(i18n.T("上标"), "", after(func() { ed.SetScript("sup") }))
	cmd(i18n.T("下标"), "", after(func() { ed.SetScript("sub") }))
	cmd(i18n.T("键盘按键"), "", after(func() { ed.Wrap("<kbd>") }))
	if ed.Doc.Icon == "" {
		cmd(i18n.T("添加页面图标"), "", ed.EditPageIcon)
	} else {
		cmd(i18n.T("更换页面图标"), "", ed.EditPageIcon)
		cmd(i18n.T("移除页面图标"), "", after(func() { ed.Engine.SetPageIcon("") }))
	}
	if ed.Doc.Cover == "" {
		cmd(i18n.T("添加封面"), "", ed.EditCover)
	} else {
		cmd(i18n.T("更换封面"), "", ed.EditCover)
		cmd(i18n.T("移除封面"), "", after(func() { ed.Engine.SetCover("") }))
	}
	hasDB := false
	if a.doc != nil {
		store, _, _, _ := a.owningDatabaseFor(a.doc)
		hasDB = store != nil
	}
	if !hasDB {
		if strings.TrimSpace(ed.Doc.Frontmatter) == "" {
			cmd(i18n.T("添加元数据"), "", ed.EditFrontmatter)
		} else {
			cmd(i18n.T("编辑元数据"), "", ed.EditFrontmatter)
			cmd(i18n.T("移除元数据"), "", after(func() { ed.Engine.SetFrontmatter("") }))
		}
	}
	cmd(i18n.T("章节上移"), "", after(func() { ed.MoveSectionAtCaret(-1) }))
	cmd(i18n.T("章节下移"), "", after(func() { ed.MoveSectionAtCaret(1) }))
	cmd(i18n.T("折叠/展开当前块"), "", after(ed.ToggleFoldAtCaret))
	cmd(i18n.T("全部展开"), "", after(ed.UnfoldAll))
	cmd(i18n.T("合并选中的单元格"), "", after(ed.MergeSelectedCells))
	cmd(i18n.T("拆分单元格"), "", after(ed.SplitCaretCell))
	cmd(i18n.T("撤销"), "⌘Z", after(ed.Undo))
	cmd(i18n.T("重做"), "⇧⌘Z", after(ed.Redo))
	cmd(i18n.T("加粗"), a.keyLabel("bold"), after(func() { ed.Wrap("**") }))
	cmd(i18n.T("斜体"), a.keyLabel("italic"), after(func() { ed.Wrap("*") }))
	cmd(i18n.T("删除线"), a.keyLabel("strike"), after(func() { ed.Wrap("~~") }))
	cmd(i18n.T("行内代码"), a.keyLabel("code"), after(func() { ed.Wrap("`") }))
	for _, item := range []struct{ name, prefix, key string }{
		{i18n.T("正文"), "", "heading-0"}, {i18n.T("一级标题"), "# ", "heading-1"}, {i18n.T("二级标题"), "## ", "heading-2"}, {i18n.T("三级标题"), "### ", "heading-3"},
		{i18n.T("四级标题"), "#### ", "heading-4"}, {i18n.T("五级标题"), "##### ", "heading-5"}, {i18n.T("六级标题"), "###### ", "heading-6"},
		{i18n.T("引用"), "> ", ""}, {i18n.T("无序列表"), "- ", ""}, {i18n.T("有序列表"), "1. ", ""}, {i18n.T("任务列表"), "- [ ] ", ""},
	} {
		hint := ""
		if item.key != "" {
			hint = a.keyLabel(item.key)
		}
		cmd(i18n.T("转换为")+item.name, hint, after(func() { ed.Prefix(item.prefix) }))
	}
	cmd(i18n.T("在下方新建段落"), a.keyLabel("newline"), after(func() { ed.Engine.Insert(model.NewBlock("paragraph", "")) }))
	cmd(i18n.T("上移行"), a.keyLabel("move-line-up"), after(func() { ed.MoveLines(-1) }))
	cmd(i18n.T("下移行"), a.keyLabel("move-line-down"), after(func() { ed.MoveLines(1) }))
	cmd(i18n.T("插入链接…"), "", ed.EditLink)
	cmd(i18n.T("下划线"), a.keyLabel("underline"), after(func() { ed.Wrap("_") }))
	cmd(i18n.T("高亮"), a.keyLabel("highlight"), after(func() { ed.Wrap("==") }))
	cmd(i18n.T("清除样式"), a.keyLabel("clear-format"), after(ed.ClearFormatting))
	cmd(i18n.T("插入表格"), "", after(func() { ed.Engine.Insert(model.Table(3, 3)) }))
	cmd(i18n.T("插入双栏"), "", after(func() { ed.Engine.Insert(model.Columns()) }))
	cmd(i18n.T("插入折叠块"), "", after(func() { ed.InsertToggle() }))
	for _, item := range []struct{ name, kind string }{{i18n.T("插入代码块"), "code"}, {i18n.T("插入高亮块"), "callout"}, {i18n.T("插入分隔线"), "rule"}} {
		cmd(item.name, "", after(func() { ed.Engine.Insert(model.NewBlock(item.kind, "")) }))
	}
	for _, item := range []struct{ name, align string }{{i18n.T("左对齐"), "left"}, {i18n.T("居中对齐"), "center"}, {i18n.T("右对齐"), "right"}} {
		cmd(item.name, "", after(func() { ed.Engine.Align(item.align) }))
	}
	for _, tone := range model.CalloutColors {
		cmd(i18n.T("高亮块颜色：")+editor.CalloutName(tone), "", after(func() { ed.Engine.SetColor("", tone) }))
	}
	for _, name := range model.TextHighlights {
		bg := name
		cmd(i18n.T("块背景色：")+editor.ColorName(bg, true), "", after(func() { ed.SetBlockBackground(bg) }))
	}
	cmd(i18n.T("清除块背景色"), "", after(func() { ed.SetBlockBackground("") }))
	for _, name := range model.Annotations {
		cmd(i18n.T("手绘标注：")+i18n.T(editor.AnnotationNames[name]), "", after(func() { ed.Annotate(name, "") }))
	}
	cmd(i18n.T("移除手绘标注"), "", after(func() { ed.Annotate("", "") }))
	cmd(i18n.T("增加表格行"), "", after(func() { ed.Engine.ResizeTable(true, 1) }))
	cmd(i18n.T("表格按当前列升序排序"), "", after(func() {
		if !ed.SortCaretColumn(false) {
			a.notify("光标不在可排序的表格里（需要表头以下至少两行，且没有合并单元格）。")
		}
	}))
	cmd(i18n.T("表格按当前列降序排序"), "", after(func() {
		if !ed.SortCaretColumn(true) {
			a.notify("光标不在可排序的表格里（需要表头以下至少两行，且没有合并单元格）。")
		}
	}))
	cmd(i18n.T("将剪贴板粘贴为表格"), "", after(func() {
		if !ed.PasteAsTable() {
			a.notify("剪贴板里没有可以转换为表格的文字（用制表符、逗号或分号分隔，至少两行两列）。")
		}
	}))
	cmd(i18n.T("增加表格列"), "", after(func() { ed.Engine.ResizeTable(false, 1) }))
	cmd(i18n.T("删除表格末行"), "", after(func() { ed.Engine.ResizeTable(true, -1) }))
	cmd(i18n.T("删除表格末列"), "", after(func() { ed.Engine.ResizeTable(false, -1) }))
	for _, item := range []struct {
		name  string
		delta int
	}{{i18n.T("上移内容块"), -1}, {i18n.T("下移内容块"), 1}} {
		cmd(item.name, "", after(func() {
			id := ed.Engine.LeafAt(ed.Caret).Owner
			for i, b := range ed.Doc.Blocks {
				if b.ID == id {
					ed.Engine.MoveBlock(id, i+item.delta)
					break
				}
			}
		}))
	}
	cmd(i18n.T("选择当前内容块"), "Esc", after(func() { ed.SelectCaretBlock() }))
	cmd(i18n.T("选择全部内容块"), "", after(func() { ed.SelectAllBlocks() }))
	cmd(i18n.T("复制内容块"), "", after(func() { ed.Engine.Duplicate(ed.Engine.LeafAt(ed.Caret).Owner) }))
	cmd(i18n.T("删除内容块"), "", after(func() { ed.Engine.DeleteBlock(ed.Engine.LeafAt(ed.Caret).Owner) }))
	cmd(i18n.T("增加缩进"), "", after(func() { ed.Engine.Indent(1) }))
	cmd(i18n.T("减少缩进"), "", after(func() { ed.Engine.Indent(-1) }))
	cmd(i18n.T("插入图片…"), "", a.pickImages)
	cmd(i18n.T("插入 PDF…"), "", a.pickPDFs)
	cmd(i18n.T("插入 EPUB…"), "", a.pickEPUBFiles)
	cmd(i18n.T("插入 HTML…"), "", a.pickHTMLFiles)
	cmd(i18n.T("插入知识卡片…"), "", a.openCardPicker)
	cmd(i18n.T("从选区创建知识卡片…"), "", func() {
		body, blockID := ed.CardSelectionMarkdown()
		a.openCreateCardFromSelection(a.doc, body, "", blockID)
	})
	if b := ed.Engine.LeafAt(ed.Caret).Block; b.Kind == "code" && !strings.EqualFold(strings.TrimSpace(b.Language), "mermaid") {
		cmd(i18n.T("代码块：切换自动换行"), "", after(func() { ed.ToggleCodeWrap(b.ID) }))
	}
	if b := ed.Engine.LeafAt(ed.Caret).Block; b.Kind == "image" && !vault.IsWhiteboard(b.URL) && !editor.IsPDFURL(b.URL) && !editor.IsBookURL(b.URL) {
		if _, _, isSection := wiki.ParseSectionRef(b.URL); !isSection {
			cmd(i18n.T("裁剪图片…"), "", func() { ed.OpenCropper(b.ID) })
		}
	}
}
