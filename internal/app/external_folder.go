package app

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	maxExternalFolderEntries = 2000
	maxExternalFolderDepth   = 8
)

// externalFolderView lists supported documents in an external file's folder
// without adding unopened files to the external collection, search index, or watcher.
type externalFolderView struct {
	dir                                      string
	rows, visible                            []externalFolderRow
	expanded                                 map[string]bool
	cancel                                   context.CancelFunc
	loading, failed, truncated, inCollection bool
}

type externalFolderRow struct {
	rel    string
	depth  int
	folder bool
}

// readExternalDocTree traverses root in preorder up to maxExternalFolderDepth and
// maxExternalFolderEntries, listing folders before supported documents at each level.
func readExternalDocTree(ctx context.Context, root string) (rows []externalFolderRow, truncated bool, err error) {
	count := 0
	var visit func(string, int) error
	visit = func(parent string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > maxExternalFolderDepth {
			return nil
		}
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(parent)))
		if err != nil {
			return err
		}
		var files []externalFolderRow
		for _, entry := range entries {
			if count >= maxExternalFolderEntries {
				truncated = true
				break
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			rel := path.Join(parent, name)
			if entry.IsDir() {
				if name == "node_modules" || name == "assets" || strings.HasSuffix(name, ".assets") {
					continue
				}
				if depth >= maxExternalFolderDepth {
					continue
				}
				start := len(rows)
				rows = append(rows, externalFolderRow{rel: rel, depth: depth, folder: true})
				count++
				if err := visit(rel, depth+1); err != nil && ctx.Err() != nil {
					return ctx.Err()
				}
				if len(rows) == start+1 {
					rows = rows[:start]
					count--
				}
			} else if entry.Type().IsRegular() && vault.IsDocument(name) {
				files = append(files, externalFolderRow{rel: rel, depth: depth, folder: false})
			}
		}
		for _, f := range files {
			if count >= maxExternalFolderEntries {
				truncated = true
				break
			}
			rows = append(rows, f)
			count++
		}
		return nil
	}
	err = visit("", 0)
	return rows, truncated, err
}

func (f *externalFolderView) updateVisible() {
	f.visible = nil
	hiddenBelow := -1
	for _, row := range f.rows {
		if hiddenBelow >= 0 && row.depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		f.visible = append(f.visible, row)
		if row.folder && !f.expanded[row.rel] {
			hiddenBelow = row.depth
		}
	}
}

func (a *App) showExternalFolder(dir string) {
	ctx, cancel := context.WithCancel(context.Background())
	folder := &externalFolderView{dir: dir, loading: true, cancel: cancel, expanded: make(map[string]bool)}
	if previous := a.externalFolder; previous != nil {
		previous.cancel()
		if previous.dir == dir {
			folder.rows, folder.visible, folder.expanded, folder.truncated = previous.rows, previous.visible, previous.expanded, previous.truncated
		}
	}
	a.externalFolder = folder
	a.modelChanged()
	apply := func(rows []externalFolderRow, truncated bool, err error) {
		if a.externalFolder != folder {
			return
		}
		folder.rows, folder.truncated, folder.loading, folder.failed = rows, truncated, false, err != nil
		folder.updateVisible()
		a.modelChanged()
	}
	if win := a.win; win != nil {
		go func() {
			rows, truncated, err := readExternalDocTree(ctx, dir)
			if ctx.Err() == nil {
				win.Update(func() { apply(rows, truncated, err) })
			}
		}()
	} else {
		rows, truncated, err := readExternalDocTree(ctx, dir)
		apply(rows, truncated, err)
	}
}

func (a *App) applyExternalFolderPreference() {
	a.savePrefs()
	if a.prefs == nil || !a.prefs.ExternalSiblingFolder {
		a.closeExternalFolder()
		return
	}
	if d := a.doc; d != nil && d.space.IsExternal() {
		if full := d.space.ExternalFiles[d.rel]; full != "" {
			a.showExternalFolder(filepath.Dir(full))
		}
	}
}

func (a *App) closeExternalFolder() {
	if a.externalFolder != nil {
		a.externalFolder.cancel()
		a.externalFolder = nil
		a.modelChanged()
	}
}

func (a *App) visibleExternalFolder(sp *space.Space) *externalFolderView {
	if f := a.externalFolder; f != nil && !f.inCollection {
		return a.externalFolderFor(sp)
	}
	return nil
}

func (a *App) externalFolderFor(sp *space.Space) *externalFolderView {
	f := a.externalFolder
	if f == nil || a.prefs == nil || !a.prefs.ExternalSiblingFolder || !sp.IsExternal() {
		return nil
	}
	return f
}

func (a *App) externalFolderSwitchLabel(sp *space.Space) string {
	if f := a.externalFolderFor(sp); f != nil {
		if f.inCollection {
			return "返回临时目录"
		}
		return "返回外部空间"
	}
	return ""
}

func (a *App) toggleExternalFolder(sp *space.Space) {
	if f := a.externalFolderFor(sp); f != nil {
		f.inCollection = !f.inCollection
		a.modelChanged()
	}
}

func (a *App) externalFolderSidebar(sp *space.Space, dir string) {
	c := ui.Current()
	theme := func() *ui.Theme { return a.columnTheme(c, sp) }
	ui.Column().Key("external-folder:"+dir).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Row().Style(style.Padding(8, 6, 8, 8), style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				title := func() string {
					a.watchModel()
					if f := a.visibleExternalFolder(sp); f != nil && f.truncated {
						return fmt.Sprintf(i18n.T("同目录文档 · 仅显示前 %d 项"), maxExternalFolderEntries)
					}
					return i18n.T("同目录文档")
				}
				ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				ui.Text(filepath.Base(dir)).Tooltip(dir).Style(style.FontSize(12), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
			})
			ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				btn := func(key string, icon *ui.SVG, label, tip string, run func()) {
					b := ui.ButtonBase().Key(key).Style(style.Width(24), style.Height(24), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
						Label(label).Tooltip(tip)
					over := hoverState(b)
					b.Style(style.Background(func() style.Color {
						if over.Get() {
							return hoverFill(theme())
						}
						return style.Transparent
					}))
					b.Children(func() {
						ui.Icon(icon).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					b.OnClick(run)
				}
				btn("external-folder-refresh", iconRefresh, i18n.T("刷新同目录文档"), i18n.T("刷新同目录文档"), func() {
					a.showExternalFolder(dir)
				})
				btn("external-folder-as-space", iconFolderPlus, i18n.T("作为空间打开"), i18n.T("将此文件夹作为空间打开"), func() {
					a.openFolderPathAsSpace(dir)
				})
			})
		})
		status := func() string {
			a.watchModel()
			f := a.visibleExternalFolder(sp)
			if f == nil || len(f.rows) > 0 {
				return ""
			}
			switch {
			case f.loading:
				return i18n.T("正在读取同目录文档…")
			case f.failed:
				return i18n.T("无法读取同目录文档")
			default:
				return i18n.T("未找到可显示的同目录文档")
			}
		}
		ui.Show(func() bool { return status() != "" }, func() {
			ui.Text(status).Role(ui.RoleStatus).Style(style.Padding(4, 10), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		density := func() string { a.watchModel(); return a.sidebarDensity() }
		ui.DynamicOn(density, func(string) {
			rows := func() []externalFolderRow {
				a.watchModel()
				if f := a.visibleExternalFolder(sp); f != nil {
					return f.visible
				}
				return nil
			}
			ui.List(rows, func(item externalFolderRow) string { return item.rel }, func(item externalFolderRow, _ ui.ListRow) {
				name := path.Base(item.rel)
				full := filepath.Join(dir, filepath.FromSlash(item.rel))
				expanded := func() bool {
					a.watchModel()
					f := a.externalFolder
					return f != nil && f.expanded[item.rel]
				}
				selected := func() bool {
					a.watchModel()
					return a.doc != nil && a.doc.space == sp && sameExternalFilePath(sp.ExternalFiles[a.doc.rel], full)
				}
				row := ui.ButtonBase().Focusable().Label(name).Tooltip(full).Style(style.Direction(style.Horizontal), style.Width(style.Fill),
					style.Height(a.sidebarRowHeight()), style.Padding(0, 10, 0, 10+float32(min(item.depth, 6)*rowIndent)), style.Gap(8), style.Align(style.Center), style.Radius(a.sidebarRowRadius()),
					style.Cursor(style.CursorPointer))
				if item.folder {
					row.Expanded(expanded)
				}
				over := hoverState(row)
				row.Style(style.Background(func() style.Color {
					if selected() {
						return glass(theme())
					}
					if over.Get() {
						return hoverFill(theme())
					}
					return style.Transparent
				}))
				row.Children(func() {
					if item.folder {
						folderGlyph(a.columnLook(sp), expanded(), false, expanded)
						ui.Text(name).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						return
					}
					title := vault.Title(item.rel)
					fileIcon(item.rel, title, 16)
					ui.Text(docName(title)).Style(style.FontSize(13), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				})
				row.OnClick(func() {
					f := a.externalFolder
					if f == nil {
						return
					}
					if item.folder {
						f.expanded[item.rel] = !f.expanded[item.rel]
						f.updateVisible()
						a.modelChanged()
						return
					}
					a.openFileFromFolder(full, f)
				})
			}).RowHeight(a.sidebarRowHeight()).Style(style.Grow(1), style.MinHeight(0))
		})
	})
}

func sameExternalFilePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}
