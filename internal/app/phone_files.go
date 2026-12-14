package app

import (
	"os"
	"path/filepath"
	"time"

	"github.com/Ciao1019/ArcMD/internal/comments"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo"
)

// The Android picker hands us a temporary copy. Import it under an unused
// name inside the space before opening it or updating LastOpen.
func (p *phoneUI) pickMarkdown() {
	p.dismissSheets()
	if p.win == nil {
		return
	}
	sp := p.state.ActiveSpace()
	root, win := sp.Root, p.win
	options := mygo.OpenDialogOptions{Title: i18n.T("导入 Markdown"), Parent: win, Filters: []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md", "markdown", "mdx"}, MIMETypes: []string{"text/markdown", "text/plain"}}}}
	go func() {
		files, err := mygo.Dialog.Open(options)
		var rel string
		if err == nil && len(files) > 0 {
			if !vault.IsMarkdown(files[0]) {
				win.Update(func() { p.notify("请选择 Markdown 文件") })
				return
			}
			rel, err = vault.ImportFile(files[0], root, "")
		}
		win.Update(func() {
			if err != nil {
				p.notify("导入失败。%v", err)
				return
			}
			if rel == "" {
				return
			}
			delete(p.pageTrees, sp.ID)
			p.refreshTree()
			p.showDocument(place{sp.ID, rel})
		})
	}()
}

func (p *phoneUI) exportFile(d *document) {
	if p.win == nil || p.doc != d || !p.savePhoneSession() {
		return
	}
	p.dismissSheets()
	src, err := resolveFile(d.space, d.rel)
	if err != nil {
		p.notify("导出失败。%v", err)
		return
	}
	name, win := filepath.Base(d.rel), p.win
	go func() {
		_, err := mygo.Dialog.SaveCopy(src, name)
		if err != nil {
			win.Update(func() { p.notify("导出失败。%v", err) })
		}
	}()
}

// Android has no desktop system Trash. A private document can only be
// removed after the existing recovery store has accepted a complete copy.
// Leave sibling attachments alone, including ones shared by other notes.
func (p *phoneUI) trashDocument() {
	at, sp := p.target, p.state.ActiveSpace()
	if sp == nil || at.space != sp.ID || sp.IsExternal() || !vault.IsDocument(at.rel) || !p.savePhoneSession() {
		return
	}
	full, err := resolveFile(sp, at.rel)
	if err != nil {
		p.notify("将 %s 移到废纸篓失败。%v", at.rel, err)
		return
	}
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() {
		p.notify("无法将文档移到最近删除")
		return
	}
	it, err := p.bin.AddFile(sp.ID, sp.Name, sp.Root, at.rel, time.Now())
	if err != nil {
		p.notify("将 %s 移到废纸篓失败。%v", at.rel, err)
		return
	}
	if err = comments.BackupTrash(sp.Root, at.rel, it.ID); err == nil {
		err = os.Remove(full)
	}
	if err != nil {
		p.bin.Forget(it)
		p.notify("将 %s 移到废纸篓失败。%v", at.rel, err)
		return
	}
	if err := comments.DeleteDoc(sp.Root, at.rel); err != nil {
		p.notify("清理「%s」的评论存储失败：%v", at.rel, err)
	}
	p.forgetRemovedFile(sp, at.rel)
	p.invalidateConflictsCache()
	p.saveState()
	p.refreshTree()
	p.refreshSearch()
	p.hapticWarning()
	p.writing.Set(false)
	p.dismissSheets()
	p.offerUndo(i18n.T("移到最近删除"), vault.Title(at.rel), func() { p.restoreDeleted(it) })
}
