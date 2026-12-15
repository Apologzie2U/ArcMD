package app

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	model "github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/history"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/telemetry"
	"github.com/Ciao1019/ArcMD/internal/uimenu"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Version history (package history): saving a document takes a version of
// it, at most one per ten minutes of editing, and the first save of a
// session keeps the version the document had before. The history window
// lists them, shows what each differs from the document now, and brings one
// back as one step of the editor's history.

// versionsState is the history window's.
type versionsState struct {
	open     bool
	err      error
	versions []history.Version
	sel      int
	// for is the document the versions are of; shown the version whose
	// difference diff holds.
	for_           *document
	shown          string
	doc            *model.Document
	boardScene     *whiteboard.Scene
	dbText         string
	diff           []history.Line
	added          int
	gone           int
	milestonesOnly bool
	creating       bool
	createLabel    string
	createFocused  bool
	renamingFile   string
	renameLabel    string
	renameFocused  bool
}

// recordVersion takes a version of the document as just written; before
// its first write this session, the version it had on disk is kept.
func (d *document) recordVersion(before string) {
	if d.historyOff {
		return
	}
	root := d.historyBase()
	if !d.historyStarted && before != "" {
		d.historyStarted = true
		at := time.Now().Add(-time.Second)
		if info, err := os.Stat(d.fullPath()); err == nil && info.ModTime().Before(at) {
			at = info.ModTime()
		}
		_ = history.Record(root, d.rel, before, at, true)
	}
	d.historyStarted = true
	_ = history.Record(root, d.rel, d.diskText, time.Now(), false)
}

// fullPath is the document's file.
func (d *document) fullPath() string {
	p, _ := resolveFile(d.space, d.rel)
	return p
}

// openVersions shows the history of the open document.
func (a *App) openVersions() {
	defer a.modelChanged()
	d := a.doc
	if d == nil || d.loadErr != nil || d.isPDF() || d.isBook() || d.isMDZ() {
		a.notify("这篇文档还没有版本历史。")
		return
	}
	a.flush()
	v := &a.versions
	*v = versionsState{open: true, for_: d}
	v.versions, v.err = history.List(a.historyRoot(d.space), d.rel)
}

// selectVersion reads the version at i and compares it with the document
// as it is.
func (a *App) selectVersion(i int) {
	v := &a.versions
	if i < 0 || i >= len(v.versions) || v.for_ == nil {
		return
	}
	defer a.modelChanged()
	v.sel = i
	ver := v.versions[i]
	if v.shown == ver.File {
		return
	}
	v.shown, v.doc, v.boardScene, v.dbText, v.diff, v.err = ver.File, nil, nil, "", nil, nil
	text, err := history.Read(a.historyRoot(v.for_.space), v.for_.rel, ver)
	if err != nil {
		v.err = err
		return
	}
	var nowText, thenText string
	if vault.IsWhiteboard(ver.File) || v.for_.isWhiteboard() {
		scene, decErr := whiteboard.Decode(text)
		if decErr != nil {
			v.err = decErr
			return
		}
		v.boardScene = scene
		if v.for_.isWhiteboard() {
			nowText = v.for_.board.Scene.PlainText()
		}
		thenText = scene.PlainText()
	} else if vault.IsDatabase(ver.File) || v.for_.isDatabase() {
		v.dbText = text
		if v.for_.isDatabase() {
			nowText = extractDatabaseSearchText(v.for_.rel, v.for_.text()).Text
		}
		thenText = extractDatabaseSearchText(ver.File, text).Text
	} else {
		if strings.EqualFold(path.Ext(ver.File), ".arcmd") {
			v.doc, err = model.Decode(text)
		} else {
			v.doc = editor.ImportMarkdown(text)
		}
		if err != nil {
			v.err = err
			return
		}
		nowText = v.for_.committedForRead().PlainText()
		thenText = v.doc.PlainText()
	}
	now := strings.Split(nowText, "\n")
	then := strings.Split(thenText, "\n")
	v.diff = history.Diff(now, then)
	v.added, v.gone = 0, 0
	for _, l := range v.diff {
		switch l.Op {
		case history.Added:
			v.added++
		case history.Removed:
			v.gone++
		}
	}
}

// restoreVersion puts the version shown in place of the document, as one
// step of the editor's history.
func (a *App) restoreVersion() {
	v := &a.versions
	if v.for_ != a.doc || (v.doc == nil && v.boardScene == nil && v.dbText == "") {
		return
	}
	a.telemetryInc(telemetry.FeatHistoryRestore)
	at := v.versions[v.sel].Time
	if v.boardScene != nil && a.doc.isWhiteboard() {
		a.doc.board.ReplaceScene(v.boardScene.Clone(), true)
		a.doc.board.Focus()
		v.open = false
		_ = a.doc.write(true)
		a.notify("已恢复到 %s 的版本，可用 ⌘Z 撤销。", versionTime(at, time.Now()))
		return
	}
	if v.dbText != "" && a.doc.isDatabase() {
		reloaded := openDatabaseDocument(a.doc.space, a.doc.rel, v.dbText)
		if reloaded.loadErr != nil {
			a.notify("恢复版本失败。%v", reloaded.loadErr)
			return
		}
		a.doc.dbView = reloaded.dbView
		a.doc.dbView.Focus()
		a.doc.dbDirtySnapshot = true
		v.open = false
		_ = a.doc.write(true)
		a.invalidatePageDBCache(a.doc.space.ID)
		a.notify("已恢复到 %s 的版本。", versionTime(at, time.Now()))
		return
	}
	a.doc.ed.Engine.ReplaceDocument(v.doc)
	if a.doc.source {
		a.doc.refreshSourceFromModel()
		a.doc.sourceFocusPending = true
	} else {
		a.doc.ed.Focus()
	}
	v.open = false
	a.notify("已恢复到 %s 的版本，可用 ⌘Z 撤销。", versionTime(at, time.Now()))
}

func (a *App) createMilestone() {
	v := &a.versions
	d := v.for_
	label := strings.TrimSpace(v.createLabel)
	if d == nil || label == "" {
		return
	}
	if d.dirty() {
		a.flush()
	}
	content := d.diskText
	if content == "" {
		if d.isWhiteboard() {
			content, _ = encodeWhiteboardFile(d.rel, d.board.SceneSnapshot())
		} else if d.isDatabase() {
			content = d.text()
		} else {
			committed := d.ed.Committed()
			if strings.EqualFold(path.Ext(d.rel), ".arcmd") {
				content, _ = committed.Encode()
			} else {
				content = editor.ExportMarkdown(committed)
			}
		}
	}
	histRoot := a.historyRoot(d.space)
	saved, err := history.SaveMilestone(histRoot, d.rel, content, label, time.Now())
	if err != nil {
		v.err = err
		return
	}
	v.creating, v.createLabel, v.createFocused = false, "", false
	v.versions, v.err = history.List(histRoot, d.rel)
	v.shown = ""
	for i, ver := range v.versions {
		if ver.File == saved.File {
			a.selectVersion(i)
			break
		}
	}
	a.notify("已保存里程碑「%s」", label)
}

func (a *App) renameMilestone(file string) {
	v := &a.versions
	if v.for_ == nil || file == "" {
		return
	}
	label := strings.TrimSpace(v.renameLabel)
	v.renamingFile, v.renameLabel, v.renameFocused = "", "", false
	histRoot := a.historyRoot(v.for_.space)
	if err := history.SetLabel(histRoot, v.for_.rel, file, label); err != nil {
		v.err = err
		return
	}
	v.versions, v.err = history.List(histRoot, v.for_.rel)
}

func (a *App) toggleMilestonesFilter(only bool) {
	v := &a.versions
	v.milestonesOnly = only
	if !only || len(v.versions) == 0 {
		return
	}
	if v.sel >= 0 && v.sel < len(v.versions) && v.versions[v.sel].Label != "" {
		return
	}
	for i, ver := range v.versions {
		if ver.Label != "" {
			a.selectVersion(i)
			return
		}
	}
}

// versionTime says when a version was taken, as people say it.
func versionTime(at, now time.Time) string {
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return i18n.T("今天 ") + at.Format("15:04")
	case y1 == y2 && m1 == m2 && d1 == d2-1:
		return i18n.T("昨天 ") + at.Format("15:04")
	case y1 == y2:
		return fmt.Sprintf(i18n.T("%d月%d日 %s"), m1, d1, at.Format("15:04"))
	}
	return fmt.Sprintf(i18n.T("%d年%d月%d日 %s"), y1, m1, d1, at.Format("15:04"))
}

// versionsView is the history window.
func (a *App) versionsView() {
	v := &a.versions
	if v.open && v.for_ != a.doc {
		v.open = false
	}
	if !v.open {
		return
	}
	if len(v.versions) > 0 && v.shown == "" {
		a.selectVersion(0)
	}
	ui.OnCleanup(func() {
		if !v.open || v.for_ != a.doc {
			old := v.for_
			*v = versionsState{}
			a.retireClosedDocuments(old)
		}
	})
	a.spaceModal("versions", &v.open, func(t *ui.Theme) {
		type versionList struct {
			shown, renaming, label string
			count                  int
			creating, filtered     bool
			err                    error
		}
		ui.DynamicOn(func() versionList {
			a.watchModel()
			label := ""
			if v.sel >= 0 && v.sel < len(v.versions) {
				label = v.versions[v.sel].Label
			}
			return versionList{v.shown, v.renamingFile, label, len(v.versions), v.creating, v.milestonesOnly, v.err}
		}, func(versionList) { a.versionContents(t) })
	})
}

func (a *App) versionContents(t *ui.Theme) {
	v := &a.versions
	ui.Column().Key("versions-body").Style(s.Width(760), s.Height(500)).Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(iconHistory).Style(s.FontSize(16), s.TextColor(t.TextMuted))
			ui.Text(i18n.T("版本历史 · ")+v.for_.title()).Style(s.FontSize(16), s.FontWeight(600), s.Grow(1), s.SingleLine(true), s.MinWidth(0))
			a.button("version-milestone-new", i18n.T("保存里程碑…"), sbtnSecondary, false).OnClick(func() {
				v.creating = !v.creating
				v.createLabel = ""
				v.createFocused = false
			})
			if v.doc != nil || v.boardScene != nil {
				a.button("version-restore", i18n.T("恢复此版本"), sbtnPrimary, false).OnClick(func() {
					a.restoreVersion()
				})
			}
		})
		if v.creating {
			ui.Row().Key("version-milestone-bar").Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				in := a.textInput(&v.createLabel).Placeholder(i18n.T("里程碑名称（如：定稿 v1）"))
				in.Label(i18n.T("里程碑名称（如：定稿 v1）")).Style(s.Background(field(t)), s.Grow(1), s.MinWidth(0), s.Padding(6, 10))
				if !v.createFocused {
					in.Focus()
				}
				if in.Focused() {
					v.createFocused = true
				}
				in.OnSubmit(func() {
					a.createMilestone()
				})
				saveBtn := a.button("version-milestone-save", i18n.T("保存"), sbtnPrimary, false).Disabled(func() bool { a.watchModel(); return strings.TrimSpace(v.createLabel) == "" })
				saveBtn.OnClick(func() {
					a.createMilestone()
				})
				a.button("version-milestone-cancel", i18n.T("取消"), sbtnSecondary, false).OnClick(func() {
					v.creating, v.createLabel, v.createFocused = false, "", false
				})
			})
		}
		if len(v.versions) == 0 {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				switch {
				case v.err != nil:
					ui.Text(i18n.T("读取版本历史失败。") + v.err.Error()).Style(s.TextColor(t.Danger))
				default:
					ui.Text(i18n.T("还没有历史版本")).Style(s.FontSize(15))
					hint := i18n.T("编辑并保存后，ArcMD 会自动保留版本（每 10 分钟至多一个，最多 100 个），保存在空间文件夹的 .arcmd/history 里。")
					if v.for_ != nil && v.for_.space != nil && v.for_.space.ExternalHistory {
						hint = i18n.T("编辑并保存后，ArcMD 会自动保留版本（每 10 分钟至多一个，最多 100 个），保存在 ArcMD 数据目录中，不会写入空间文件夹。")
					}
					ui.Text(hint).
						Style(s.FontSize(12), s.TextColor(t.TextMuted), s.MaxWidth(420), s.TextAlign(s.Center))
				}
			})
			return
		}
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(12), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Width(210), s.MinHeight(0), s.Gap(8)).Children(func() {
				ui.Row().Key("version-filter").Style(s.Gap(4), s.Padding(2), s.Radius(8), s.Background(t.Text.Alpha(0.05))).Children(func() {
					filterBtn := func(key, label string, active bool, onClick func()) {
						b := ui.ButtonBase().Key(key).Style(s.Grow(1), s.Radius(6), s.Padding(4, 8), s.Cursor(s.CursorPointer))
						if active {
							b.Style(s.Background(t.Background))
						} else {
							b.Style(s.Hover(s.Background(hoverFill(t))))
						}
						col := t.TextMuted
						if active {
							col = t.Text
						}
						b.Children(func() {
							ui.Text(i18n.T(label)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(col))
						})
						b.OnClick(func() {
							onClick()
						})
					}
					filterBtn("filter-all", "全部", !v.milestonesOnly, func() { a.toggleMilestonesFilter(false) })
					filterBtn("filter-milestones", "里程碑", v.milestonesOnly, func() { a.toggleMilestonesFilter(true) })
				})
				ui.ScrollView().Key("version-list").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					now := time.Now()
					shownCount := 0
					for i, ver := range v.versions {
						if v.milestonesOnly && ver.Label == "" {
							continue
						}
						shownCount++
						if v.renamingFile == ver.File {
							ui.Row().Key("version-rename-row:" + ver.File).Style(s.Padding(4, 6)).Children(func() {
								in := uimenu.InlineInput(&v.renameLabel, func() { a.renameMilestone(ver.File) }, func() { v.renamingFile = "" }, nil)
								in.Placeholder(i18n.T("里程碑名称（如：定稿 v1）")).AutoFocus().Key("milestone-name").
									Label(i18n.T("命名里程碑…")).Style(s.Background(field(t)), s.Grow(1), s.MinWidth(0), s.Padding(4, 8))
							})
							continue
						}
						on := i == v.sel
						rowWrap := ui.Row().Key("version-row:"+ver.File).Style(s.Align(s.Center), s.Radius(8), s.Gap(4), s.Padding(2, 4))
						switch {
						case on:
							rowWrap.Style(s.Background(t.Accent.Alpha(0.14)))
						default:
							rowWrap.Style(s.Hover(s.Background(hoverFill(t))))
						}
						a.contextMenu(rowWrap, func(m *editor.PopupMenu) {
							menuItem(m, iconPencil, i18n.T("命名里程碑…")).OnClick(func() {
								v.renamingFile, v.renameLabel, v.renameFocused = ver.File, ver.Label, false
								a.modelChanged()
							})
						})
						rowWrap.Children(func() {
							row := ui.ButtonBase().Key("version:"+ver.File).Style(s.Grow(1), s.MinWidth(0), s.Padding(6, 6), s.Radius(6), s.Gap(2), s.Cursor(s.CursorPointer), s.Justify(s.Start)).Label(i18n.T("版本 ") + versionTime(ver.Time, now))
							row.Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3), s.Align(s.Start)).Children(func() {
									if ver.Label != "" {
										ui.Row().Key("version-badge:"+ver.File).Style(s.Align(s.Center), s.Gap(4), s.Padding(2, 6), s.Radius(5), s.Background(t.Accent.Alpha(0.12))).Children(func() {
											ui.Icon(iconStar).Style(s.FontSize(11), s.TextColor(t.Accent))
											ui.Text(ver.Label).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(t.Accent), s.SingleLine(true), s.MinWidth(0))
										})
									}
									ui.Text(versionTime(ver.Time, now)).Style(s.FontSize(13), s.FontWeight(500))
									note := strings.TrimSpace(ago(ver.Time, now))
									if ver.Kept && ver.Label == "" {
										note += i18n.T(" · 打开时的版本")
									}
									ui.Text(note).Style(s.FontSize(11), s.TextColor(t.TextMuted))
								})
							})
							row.OnClick(func() {
								a.selectVersion(i)
							})
							over := hoverState(rowWrap)
							ui.Show(func() bool { return on || over.Get() }, func() {
								editBtn := ui.ButtonBase().Key("version-rename-btn:"+ver.File).Style(s.Padding(4), s.Radius(6), s.Cursor(s.CursorPointer)).Tooltip(i18n.T("命名里程碑…"))
								if on {
									editBtn.Label(i18n.T("命名里程碑…"))
								}
								editBtn.Style(s.Hover(s.Background(hoverFill(t))))
								editBtn.Children(func() {
									ui.Icon(iconPencil).Style(s.FontSize(12), s.TextColor(t.TextMuted))
								})
								editBtn.OnClick(func() {
									v.renamingFile, v.renameLabel, v.renameFocused = ver.File, ver.Label, false
								})
							})
						})
					}
					if v.milestonesOnly && shownCount == 0 {
						ui.Column().Key("version-milestones-empty").Style(s.Padding(24, 8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(i18n.T("还没有命名的里程碑")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.TextAlign(s.Center))
						})
					}
				})
			})
			ui.Box().Style(s.Width(1), s.Background(t.Text.Alpha(0.08)))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
				switch {
				case v.err != nil:
					ui.Text(i18n.T("无法读取这个版本。") + v.err.Error()).Style(s.TextColor(t.Danger))
					return
				case v.doc == nil && v.boardScene == nil:
					return
				case v.added == 0 && v.gone == 0:
					ui.Text(i18n.T("与当前内容相同。")).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				default:
					ui.Textf(i18n.T("与当前内容相比：恢复后增加 %d 行、删除 %d 行"), v.added, v.gone).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				}
				pg := pageStyle(a.paperDark)
				ui.ScrollView().Key("version-diff:"+v.shown).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Gap(1)).Children(func() {
						for i, l := range v.diff {
							if l.Op == history.Same && !nearChange(v.diff, i) {
								continue
							}
							row := ui.Row().Key(i).Style(s.Padding(3, 8), s.Radius(4), s.Gap(8))
							sign, color := " ", t.Text
							switch l.Op {
							case history.Added:
								sign, color = "+", t.Text
								row.Style(s.Background(pg.Callouts["green"].Fill))
							case history.Removed:
								sign, color = "−", t.TextMuted
								row.Style(s.Background(pg.Callouts["red"].Fill))
							default:
								color = t.TextMuted
							}
							row.Children(func() {
								ui.Text(sign).Style(s.FontSize(13), s.TextColor(t.TextMuted), s.Width(10))
								if len(l.Spans) > 0 {
									uiSpans := make([]ui.Span, 0, len(l.Spans))
									for _, sp := range l.Spans {
										us := ui.Span{
											Text: sp.Text,
											Style: s.Of(s.TextColor(color),
												s.Strikethrough(l.Op == history.Removed)),
										}
										if sp.Changed {
											us.Style = s.Of(us.Style, s.Background(versionDiffHighlight(a.paperDark, l.Op == history.Added)))
											us.Style = s.Of(us.Style, s.Radius(3))
											if l.Op == history.Added {
												us.Style = s.Of(us.Style, s.FontWeight(s.Weight(500)))
											}
										}
										uiSpans = append(uiSpans, us)
									}
									ui.Spans(uiSpans).Key("diff-rich:"+strconv.Itoa(i)).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0))
								} else {
									text := l.Text
									if text == "" {
										text = " "
									}
									line := ui.Text(text).Style(s.FontSize(13), s.TextColor(color), s.Grow(1), s.MinWidth(0))
									if l.Op == history.Removed {
										line.Style(s.Strikethrough(true))
									}
								}
							})
						}
					})
				})
			})
		})
	})
}

// nearChange reports whether a line is within two lines of a change, the
// context the difference shows around changes.
func nearChange(diff []history.Line, i int) bool {
	for j := max(0, i-2); j <= min(len(diff)-1, i+2); j++ {
		if diff[j].Op != history.Same {
			return true
		}
	}
	return false
}

func (a *App) releaseClosedModals() {
	v := &a.versions
	if !v.open {
		if v.for_ != nil || v.doc != nil || v.boardScene != nil || v.diff != nil || v.versions != nil {
			old := v.for_
			*v = versionsState{}
			a.retireClosedDocuments(old)
		}
	}
	if !a.gitChanges.open {
		a.gitChanges.items = nil
	}
	ms := &a.mergeUI
	if !ms.open && (ms.session != nil || ms.diskConflictDoc != nil || ms.rawResult != "") {
		old := ms.diskConflictDoc
		*ms = threeWayMergeState{}
		a.retireClosedDocuments(old)
	}
}
