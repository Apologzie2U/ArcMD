package app

// Templates and the daily note (internal/templates): a space's templates
// are documents in its hidden .arcmd/templates folder, which the command
// bar and the folder menus make new documents from; the daily note is
// today's document in the space's 日记 folder, opened or made by ⌥⌘T.

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
)

// today is the clock the daily note and templates read; tests set it.
var today = time.Now

// spaceTemplates lists the templates of sp, telling the user when the
// folder cannot be read.
func (a *App) spaceTemplates(sp *space.Space) []templates.Template {
	if sp == nil || sp.IsExternal() {
		return nil
	}
	list, err := templates.List(sp.Root)
	if err != nil {
		a.notify("读取模板失败。%v", err)
	}
	return list
}

// readTemplate reads and decodes a template of sp.
func readTemplate(sp *space.Space, t templates.Template) (*model.Document, error) {
	text, err := vault.Read(sp.Root, t.Path)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(path.Ext(t.Path), ".arcmd") {
		return model.Decode(text)
	}
	return editor.ImportMarkdown(text), nil
}

// newFromTemplate makes a document from the template t in the folder dir
// of the active space and opens it, the caret at the end of its title. The
// file is untitled until its title names it, as a new document's is.
func (a *App) newFromTemplate(dir string, t templates.Template) {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() || !a.confirmNavigation(func() { a.newFromTemplate(dir, t) }) {
		return
	}
	tmpl, err := readTemplate(sp, t)
	if err != nil {
		a.notify("模板「%s」无法读取。%v", t.Name, err)
		return
	}
	doc := templates.Instantiate(tmpl, today(), "")
	if err := doc.Validate(); err != nil {
		a.notify("模板「%s」无法使用。%v", t.Name, err)
		return
	}
	text := a.exportNewMarkdown(doc)
	rel, err := vault.CreateFile(sp.Root, dir, untitled, ".md", text)
	if err != nil {
		a.notify("从模板新建文档失败。%v", err)
		return
	}
	a.telemetryInc(telemetry.FeatTemplateApply)
	if dir != "" {
		sp.SetExpanded(dir, true)
	}
	a.refreshTree()
	a.open(rel)
	if d := a.doc; d != nil && d.rel == rel && d.loadErr == nil {
		d.ensureBodyParagraph()
		leaves := d.ed.Doc.Leaves()
		d.ed.SetSelection(leaves[0].End, leaves[0].End)
		d.ed.Focus()
	}
}

// saveAsTemplate keeps a copy of the open document as a template of its
// space, named by its title.
func (a *App) saveAsTemplate() {
	d := a.doc
	if d == nil || d.space.IsExternal() || d.loadErr != nil || d.isWhiteboard() || d.isPDF() || d.isBook() || d.isMDZ() || d.isDatabase() {
		return
	}
	doc := d.committedForRead().Clone()
	doc.ImportSource = ""
	err := doc.Validate()
	if err == nil {
		text := a.exportNewMarkdown(doc)
		name := docTitle(doc)
		if name == "" {
			name = vault.Title(d.rel)
		}
		var rel string
		if rel, err = vault.CreateFile(d.space.Root, templates.Dir, name, ".md", text); err == nil {
			a.notify("已存为模板「%s」", vault.Title(rel))
			return
		}
	}
	a.notify("存为模板失败。%v", err)
}

// openTemplatesFolder shows the active space's templates folder in the
// file manager, making it first.
func (a *App) openTemplatesFolder() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	dir := filepath.Join(sp.Root, filepath.FromSlash(templates.Dir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.notify("无法创建模板文件夹。%v", err)
		return
	}
	mygo.Shell.ShowItemInFolder(dir)
}

// openDaily opens today's note in the active space, making it — from the
// space's 日记 template when it has one — the first time.
func (a *App) openDaily() {
	sp := a.state.ActiveSpace()
	if sp == nil || sp.IsExternal() {
		return
	}
	now := today()
	if _, exists := a.dailyNotePath(sp, now); !exists && !a.confirmNavigation(a.openDaily) {
		return
	}
	rel, _, err := a.ensureDailyNote(sp, now, "")
	if err != nil {
		a.notify("打开今日笔记失败。%v", err)
		return
	}
	a.telemetryInc(telemetry.FeatTemplateDaily)
	a.openIn(sp, rel, func(d *document) {
		sp.SetExpanded(templates.Folder(), true)
		a.clearLibraryState()
		a.refreshTree()
		if d.loadErr == nil {
			d.ensureBodyParagraph()
			end := d.ed.Len()
			d.ed.SetSelection(end, end)
			d.ed.Focus()
		}
	})
}

// ensureDailyNote resolves the same canonical journal for the editor and the desk.
// Include the initial capture in the exclusive creation so another creator can win safely.
func (a *App) ensureDailyNote(sp *space.Space, now time.Time, entry string) (rel string, created bool, err error) {
	templates.English = i18n.English()
	templates.Traditional = i18n.Traditional()
	rel = templates.PathFor(now)
	for _, candidate := range []string{rel, strings.TrimSuffix(rel, ".md") + ".arcmd"} {
		full, err := vault.Resolve(sp.Root, candidate)
		if err != nil {
			return "", false, err
		}
		info, err := os.Stat(full)
		if err == nil {
			if !info.Mode().IsRegular() {
				return "", false, &os.PathError{Op: "open", Path: full, Err: fs.ErrInvalid}
			}
			return candidate, false, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, err
		}
		if a.residentDocument(sp.ID, candidate) != nil {
			return "", false, errMissing
		}
	}
	var tmpl *model.Document
	if t, ok := templates.FindDaily(a.spaceTemplates(sp)); ok {
		if tmpl, err = readTemplate(sp, t); err != nil {
			a.notify("模板「%s」无法读取，今日笔记从空白开始。%v", t.Name, err)
			tmpl = nil
		}
	}
	doc := templates.Daily(tmpl, now)
	if err := doc.Validate(); err != nil {
		return "", false, err
	}
	body := editor.ExportMarkdown(doc)
	if entry != "" {
		body = strings.TrimRight(body, "\r\n") + "\n\n" + entry + "\n"
	}
	created, err = a.createCaptureFile(sp, rel, body)
	return rel, created, err
}

func (a *App) createCaptureFile(sp *space.Space, rel, body string) (bool, error) {
	full, err := vault.Resolve(sp.Root, rel)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(full)
	if err == nil {
		if !info.Mode().IsRegular() {
			return false, &os.PathError{Op: "open", Path: full, Err: fs.ErrInvalid}
		}
		return false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if a.residentDocument(sp.ID, rel) != nil {
		return false, errMissing
	}
	err = fsutil.CreateFileAtomic(full, []byte(a.formatNewMarkdown(body)), 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	return err == nil, err
}

// templateMenu adds 从模板新建 ▸ to a menu: the active space's templates,
// to make a document in dir, then where to keep them.
func (a *App) templateMenu(m *editor.PopupMenu, dir string) {
	list := a.spaceTemplates(a.state.ActiveSpace())
	submenuItem(m, iconLayoutTemplate, i18n.T("从模板新建"), func(sub *editor.PopupMenu) {
		for _, t := range list {
			menuItem(sub, iconFile, t.Name).OnClick(func() {
				a.newFromTemplate(dir, t)
			})
		}
		if len(list) > 0 {
			sub.Separator()
		}
		menuItem(sub, iconFolderOpen, i18n.T("打开模板文件夹")).OnClick(func() {
			a.openTemplatesFolder()
		})
	})
}

// starterName is the page a new, empty space starts with.
const starterName = "从这里开始.md"

// starterFile is its name in the language shown.
func starterFile() string {
	switch {
	case i18n.English():
		return "Start here.md"
	case i18n.Traditional():
		return "從這裡開始.md"
	}
	return starterName
}

// starter is that page: the ways of writing worth knowing first, each
// tried where it is said.
const starter = `# 从这里开始

这个空间还没有其他文档。下面是几种常用的写法，可以直接在这一页试试。

- 输入「/」插入标题、列表、表格、折叠块和公式
- 输入「[[」链接到其他文档，被链接的文档底部会列出反向链接
- 输入「:」加英文名插入表情，例如 :tada:；输入「@」插入日期
- 按 ⌘D 给当前段落加书签，⌃⌘↑ / ⌃⌘↓ 在书签之间跳转
- 按 Esc 选中整块，再按 ⇧↑ / ⇧↓ 选中多块，可以一起移动、转换或删除
- 按 ⌥⌘T 打开今日笔记，按 ⌘K 打开命令栏找到所有功能

<details>
<summary>整理文档的小技巧</summary>

把文档拖到收藏或置顶区，常用的就在手边；文件夹右键可以按名称或修改时间排序，也可以从模板新建文档。

</details>

> [!TIP]
> 读完可以删掉这一页，它只是一个示例。
`

// starterHant is the starter page for an interface in Traditional Chinese.
const starterHant = `# 從這裡開始

這個空間還沒有其他文件。下面是幾種常用的寫法，可以直接在這一頁試試。

- 輸入「/」插入標題、清單、表格、摺疊區塊和公式
- 輸入「[[」連結到其他文件，被連結的文件底部會列出反向連結
- 輸入「:」加英文名稱插入表情符號，例如 :tada:；輸入「@」插入日期
- 按 ⌘D 為目前段落加上書籤，⌃⌘↑ / ⌃⌘↓ 在書籤之間跳轉
- 按 Esc 選取整個區塊，再按 ⇧↑ / ⇧↓ 選取多個區塊，可以一起移動、轉換或刪除
- 按 ⌥⌘T 開啟今日筆記，按 ⌘K 開啟命令列找到所有功能

<details>
<summary>整理文件的小技巧</summary>

把文件拖到收藏或置頂區，常用的就在手邊；在資料夾上按右鍵可以依名稱或修改時間排序，也可以從範本新增文件。

</details>

> [!TIP]
> 讀完可以刪掉這一頁，它只是一個範例。
`

// starterEnglish is the starter page for an interface in English.
const starterEnglish = `# Start here

This space has no other documents yet. Here are the ways of writing worth knowing first; try them on this page.

- Type “/” to insert headings, lists, tables, toggles and formulas
- Type “[[” to link to another document; the linked one lists its backlinks at the bottom
- Type “:” and an English name for emoji, as :tada:; type “@” for a date
- Press ⌘D to bookmark the paragraph, ⌃⌘↑ / ⌃⌘↓ to go between bookmarks
- Press Esc to select the block, then ⇧↑ / ⇧↓ for more, to move, turn or delete them together
- Press ⌥⌘T for today's note, and ⌘K for the command bar, which has everything

<details>
<summary>Keeping documents in order</summary>

Drag documents into favorites or the pinned section to keep them at hand; right-click a folder to sort it by name or date, or to make a document from a template.

</details>

> [!TIP]
> Delete this page once you've read it; it is only an example.
`

// writeStarter writes the starter page at rel of the folder root.
func (a *App) writeStarter(root, rel string) error {
	if a.cfg.Phone {
		return vault.Write(root, rel, a.formatNewMarkdown(phoneStarter()))
	}
	text := starter
	switch {
	case i18n.English():
		text = starterEnglish
	case i18n.Traditional():
		text = starterHant
	}
	return vault.Write(root, rel, a.formatNewMarkdown(text))
}
