package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Ciao1019/ArcMD/internal/fontlib"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Font enumeration is lazy: opening a document never scans the system's font
// catalog. Imported faces are restored before the first document is laid out.
type fontState struct {
	assets                     []fontlib.Asset
	families                   []ui.FontFamily
	loaded, loading, importing bool
	revision                   uint64
	// Tests supply deterministic catalogs and a file picker without a window.
	list     func() []ui.FontFamily
	pick     func() ([]string, error)
	register func([]byte, string) error
}

func (a *App) fontStore() fontlib.Store {
	return fontlib.Store{Dir: filepath.Join(a.cfg.ConfigDir, "fonts")}
}

func (a *App) registerFontAsset(asset fontlib.Asset) error {
	register := a.fonts.register
	if register == nil {
		register = ui.RegisterFont
	}
	// Keep collections' individual family names. For a single-family file an
	// explicit name makes the imported face agree with the searchable label.
	family := ""
	if names := asset.Families(); len(names) == 1 {
		family = names[0]
	}
	return register(asset.Data, family)
}

func (a *App) loadImportedFonts() {
	assets, err := a.fontStore().Load()
	if err != nil {
		a.notifyDeferred("部分导入字体无法载入。%v", err)
	}
	for _, asset := range assets {
		if err := a.registerFontAsset(asset); err != nil {
			a.notifyDeferred("载入字体 %s 失败。%v", strings.Join(asset.Families(), " / "), err)
			continue
		}
		a.fonts.assets = append(a.fonts.assets, asset)
	}
}

// fontTask keeps filesystem and native catalog work off the window thread;
// headless tests use the same completion path synchronously.
func (a *App) fontTask(work func() func()) {
	post := a.runAsync
	if post == nil && a.win != nil {
		post = a.win.Update
	}
	if post == nil {
		work()()
		a.modelChanged()
		return
	}
	go func() {
		finish := work()
		post(func() { finish(); a.modelChanged() })
	}()
}

func (a *App) ensureFontCatalog() {
	if a.fonts.loaded || a.fonts.loading {
		return
	}
	a.fonts.loading = true
	list := a.fonts.list
	if list == nil {
		list = ui.FontFamilies
	}
	a.fontTask(func() func() {
		families := list()
		return func() {
			a.fonts.families = families
			a.fonts.loaded, a.fonts.loading = true, false
			a.fonts.revision++
		}
	})
}

func (a *App) chooseFontFiles() {
	if a.fonts.importing {
		return
	}
	win := a.win
	pick := a.fonts.pick
	if pick == nil {
		if win == nil {
			return
		}
		pick = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win,
				Title: i18n.T("导入字体"), Multiple: true,
				Filters: []mygo.FileFilter{{Name: i18n.T("字体文件"), Extensions: []string{"ttf", "otf", "ttc", "otc"}}}})
		}
	}
	a.fonts.importing = true
	a.modelChanged()
	store := a.fontStore()
	// Capture the registrar on the window thread before background IO starts.
	register := a.fonts.register
	if register == nil {
		register = ui.RegisterFont
	}
	a.fontTask(func() func() {
		files, err := pick()
		var imported []fontlib.Asset
		var failures []string
		added := 0
		if err != nil {
			failures = append(failures, err.Error())
		}
		for _, file := range files {
			asset, fresh, err := store.Import(file, func(asset fontlib.Asset) error {
				family := ""
				if names := asset.Families(); len(names) == 1 {
					family = names[0]
				}
				return register(asset.Data, family)
			})
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", filepath.Base(file), err))
				continue
			}
			if fresh {
				added++
			}
			imported = append(imported, asset)
		}
		return func() {
			a.fonts.importing = false
			for _, asset := range imported {
				if !slices.ContainsFunc(a.fonts.assets, func(other fontlib.Asset) bool { return asset.ID == other.ID }) {
					a.fonts.assets = append(a.fonts.assets, asset)
				}
			}
			a.fonts.revision++
			if len(imported) > 0 {
				// Registration invalidates native layouts; rebuild retained editor
				// geometry too, including an already selected system family.
				a.optionsRevision++
				if added > 0 {
					a.notify("已导入 %d 个字体文件。", added)
				} else {
					a.notify("所选字体已在字体库中。")
				}
			}
			if len(failures) > 0 {
				a.notify("部分字体导入失败：%s", strings.Join(failures, "; "))
			}
		}
	})
}

func (a *App) removeFontAsset(id string) {
	i := slices.IndexFunc(a.fonts.assets, func(asset fontlib.Asset) bool { return asset.ID == id })
	if i < 0 {
		return
	}
	if err := a.fontStore().Remove(id); err != nil {
		a.notify("移除字体失败。%v", err)
		return
	}
	families := a.fonts.assets[i].Families()
	a.fonts.assets = slices.Delete(a.fonts.assets, i, i+1)
	for _, family := range families {
		stillImported := slices.ContainsFunc(a.fonts.assets, func(asset fontlib.Asset) bool { return slices.Contains(asset.Families(), family) })
		if stillImported {
			continue
		}
		if a.prefs.UIFontFamily == family {
			a.prefs.UIFontFamily = ""
		}
		if a.prefs.FontFamily == family {
			a.prefs.FontFamily, a.prefs.Font = "", ""
		}
		if a.prefs.LatinFontFamily == family {
			a.prefs.LatinFontFamily = ""
		}
		if a.prefs.CodeFontFamily == family {
			a.prefs.CodeFontFamily = ""
		}
	}
	a.fonts.revision++
	a.savePrefs()
}
