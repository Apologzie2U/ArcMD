// Package trashbin keeps what ArcMD moved to the system's trash, so that
// it can be put back from ArcMD: the system's trash cannot be listed or
// restored from on every platform. Before a document or folder goes to the
// trash, a copy goes in the bin, with where it was; restoring writes the
// copy back, never over a file. Copies older than Keep are let go. The
// package has no dependency on the window.
package trashbin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/document"
	"github.com/Ciao1019/ArcMD/internal/fsutil"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// Keep is how long the bin keeps a copy; MaxSize the largest file or
// folder it copies, beyond which only the system's trash has it.
const (
	Keep    = 30 * 24 * time.Hour
	MaxSize = 200 << 20
)

// Bin is the folder holding the copies, one folder each.
type Bin struct {
	Dir string
	// A host may keep companion files outside the bin. Clean them up
	// before forgetting an item and sweep unpaired backups on list.
	BeforeForget func(Item) error
	AfterList    func(time.Time, []Item) error
}

// Item is something deleted.
type Item struct {
	ID string `json:"-"`
	// Space is the ID of the space it was in, SpaceName its name then, and
	// Path where it was in the space's folder.
	Space             string    `json:"space"`
	SpaceName         string    `json:"spaceName"`
	Path              string    `json:"path"`
	Dir               bool      `json:"dir,omitempty"`
	Assets            bool      `json:"assets,omitempty"`
	AssetsRel         string    `json:"assetsRel,omitempty"`
	RestoredPath      string    `json:"restoredPath,omitempty"`
	OSTrashPath       string    `json:"osTrashPath,omitempty"`
	OSAssetsTrashPath string    `json:"osAssetsTrashPath,omitempty"`
	Deleted           time.Time `json:"deleted"`
}

// Name is the item's file or folder name.
func (it Item) Name() string { return path.Base(it.Path) }

// errTooLarge says a file or folder is too large to copy.
var errTooLarge = errors.New("trashbin: too large to keep")

// Add copies the file or folder at rel of the space's folder root into the
// bin, before it goes to the trash. A file or folder larger than MaxSize
// is not copied, and errTooLarge says so: the trash still has it.
func (b Bin) Add(space, spaceName, root, rel string, now time.Time) (Item, error) {
	return b.AddWithAssets(space, spaceName, root, rel, "", now)
}

// AddWithAssets behaves like Add, backing up an explicit exclusive assets
// directory assetsRel alongside rel when non-empty (instead of only checking
// sibling <stem>.assets).
func (b Bin) AddWithAssets(space, spaceName, root, rel, assetsRel string, now time.Time) (Item, error) {
	return b.add(space, spaceName, root, rel, assetsRel, now, true)
}

// AddFile backs up only the file when its attachments remain in the space,
// as when merging several documents into one that still uses their images.
func (b Bin) AddFile(space, spaceName, root, rel string, now time.Time) (Item, error) {
	return b.add(space, spaceName, root, rel, "", now, false)
}

func (b Bin) add(space, spaceName, root, rel, assetsRel string, now time.Time, withAssets bool) (Item, error) {
	src, err := vault.Resolve(root, rel)
	if err != nil {
		return Item{}, err
	}
	info, err := os.Stat(src)
	if err != nil {
		return Item{}, err
	}
	total := size(src)
	var assetsSrc, storedAssetsRel string
	if withAssets && !info.IsDir() {
		if cleanAssets := strings.TrimSpace(filepath.ToSlash(assetsRel)); cleanAssets != "" {
			cleanAssets = path.Clean(cleanAssets)
			afull, rErr := vault.Resolve(root, cleanAssets)
			if rErr != nil {
				return Item{}, rErr
			}
			if afi, stErr := os.Lstat(afull); stErr == nil && afi.IsDir() {
				assetsSrc = afull
				storedAssetsRel = cleanAssets
			}
		} else if _, afull, ok := vault.ExclusiveDocAssets(root, rel); ok {
			assetsSrc = afull
		}
		if assetsSrc != "" && total <= MaxSize {
			total += size(assetsSrc)
		}
	}
	if total > MaxSize {
		return Item{}, errTooLarge
	}
	it := Item{
		ID:        document.NewID()[:16],
		Space:     space,
		SpaceName: spaceName,
		Path:      rel,
		Dir:       info.IsDir(),
		Assets:    assetsSrc != "",
		AssetsRel: storedAssetsRel,
		Deleted:   now,
	}
	dir := filepath.Join(b.Dir, it.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Item{}, err
	}
	if err := copyAll(src, filepath.Join(dir, "item")); err != nil {
		os.RemoveAll(dir)
		return Item{}, err
	}
	if assetsSrc != "" {
		if err := copyAll(assetsSrc, filepath.Join(dir, "assets")); err != nil {
			os.RemoveAll(dir)
			return Item{}, err
		}
	}
	meta, _ := json.MarshalIndent(it, "", "  ")
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, "item.json"), meta, 0o644); err != nil {
		os.RemoveAll(dir)
		return Item{}, err
	}
	return it, nil
}

// size is the bytes of a file or folder, more than MaxSize once it passes
// it.
func size(p string) int64 {
	var total int64
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			total += info.Size()
		}
		if total > MaxSize {
			return filepath.SkipAll
		}
		return nil
	})
	return total
}

var copyStream = io.Copy

// copyAll copies a file, or a folder with what it holds, leaving out
// symbolic links.
func copyAll(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return nil
		case d.IsDir():
			if p == src {
				return os.Mkdir(target, 0o755)
			}
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if _, err := copyStream(out, in); err != nil {
			_ = out.Close()
			_ = os.Remove(target)
			return err
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(target)
			return err
		}
		return nil
	})
}

// List returns what the bin keeps, last deleted first, letting go of what
// is older than Keep.
func (b Bin) List(now time.Time) ([]Item, error) {
	entries, err := os.ReadDir(b.Dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var out []Item
	var cleanupErr error
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.Dir, e.Name(), "item.json"))
		if err != nil {
			continue
		}
		var it Item
		if json.Unmarshal(data, &it) != nil {
			continue
		}
		it.ID = e.Name()
		// An unfinished restore is still needed for recovery.
		if it.RestoredPath == "" && now.Sub(it.Deleted) > Keep {
			if err := b.Forget(it); err == nil {
				continue
			} else {
				cleanupErr = errors.Join(cleanupErr, err)
			}
		}
		out = append(out, it)
	}
	slices.SortFunc(out, func(x, y Item) int { return y.Deleted.Compare(x.Deleted) })
	if b.AfterList != nil {
		cleanupErr = errors.Join(cleanupErr, b.AfterList(now, out))
	}
	return out, cleanupErr
}

func (b Bin) itemDir(it Item) (string, error) {
	if it.ID == "" || strings.ContainsAny(it.ID, `/\.`) {
		return "", errors.New("trashbin: invalid item")
	}
	return filepath.Join(b.Dir, it.ID), nil
}

// Restore writes the item back where it was in the space's folder root,
// numbered when the name is taken ("Plan 2.arcmd"), and lets the bin's
// copy go. It returns the path it was written to.
func (b Bin) Restore(it Item, root string) (string, error) {
	_, rel, _, err := b.restoreImpl(it, root, false)
	return rel, err
}

// RestorePreservingItem restores the document/folder body to root while keeping
// the trash item (with RestoredPath recorded) until caller finishes post-restore
// work (such as restoring sidecar comments) and calls Forget.
// bodyCopied is true when a new copy was written to disk during this call.
func (b Bin) RestorePreservingItem(it Item, root string) (updated Item, rel string, bodyCopied bool, err error) {
	return b.restoreImpl(it, root, true)
}

// SetOSTrashPaths records where the operating system's trash placed the
// original item (and its exclusive assets directory, if any), so restoring the
// item from ArcMD can remove the duplicate left in the system trash/recycle bin.
func (b Bin) SetOSTrashPaths(it Item, itemPath, assetsPath string) (Item, error) {
	itemPath = strings.TrimSpace(itemPath)
	assetsPath = strings.TrimSpace(assetsPath)
	if itemPath == "" && assetsPath == "" {
		return it, nil
	}
	dir, err := b.itemDir(it)
	if err != nil {
		return it, err
	}
	it.OSTrashPath = itemPath
	it.OSAssetsTrashPath = assetsPath
	meta, err := json.MarshalIndent(it, "", "  ")
	if err != nil {
		return it, err
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, "item.json"), meta, 0o644); err != nil {
		return it, err
	}
	return it, nil
}

// RemoveOSTrashPath removes a previously trashed item from the OS trash/recycle
// bin along with platform companion metadata (Windows $I file, Linux .trashinfo).
// Missing files or errors are ignored so a manually emptied trash never blocks restore.
func RemoveOSTrashPath(p string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}
	_ = os.RemoveAll(p)

	// Windows Recycle Bin: data files are named $R<id>[.ext] paired with $I<id>[.ext]
	// inside a $Recycle.Bin directory. Removing only $R leaves a broken entry in the UI.
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	if len(base) >= 2 && (base[0] == '$' && (base[1] == 'R' || base[1] == 'r')) &&
		strings.Contains(strings.ToLower(dir), "$recycle.bin") {
		infoName := "$I" + base[2:]
		_ = os.Remove(filepath.Join(dir, infoName))
	}

	// Linux freedesktop.org Trash: <trashDir>/files/<name> paired with
	// <trashDir>/info/<name>.trashinfo.
	if filepath.Base(dir) == "files" {
		infoPath := filepath.Join(filepath.Dir(dir), "info", base+".trashinfo")
		_ = os.Remove(infoPath)
	}
}

func (b Bin) restoreImpl(it Item, root string, keepItem bool) (Item, string, bool, error) {
	if dir, err := b.itemDir(it); err == nil && it.OSTrashPath == "" && it.OSAssetsTrashPath == "" {
		if data, rErr := os.ReadFile(filepath.Join(dir, "item.json")); rErr == nil {
			var stored Item
			if json.Unmarshal(data, &stored) == nil {
				it.OSTrashPath = stored.OSTrashPath
				it.OSAssetsTrashPath = stored.OSAssetsTrashPath
			}
		}
	}
	origIt := it
	if it.RestoredPath != "" {
		if target, rErr := vault.Resolve(root, it.RestoredPath); rErr == nil {
			if _, stErr := os.Lstat(target); stErr == nil {
				return it, it.RestoredPath, false, nil
			}
		}
		// Previously restored target no longer exists; clear RestoredPath and
		// restore the body from the trash item again instead of forgetting the backup.
		it.RestoredPath = ""
	}
	dir, err := b.itemDir(it)
	if err != nil {
		return it, "", false, err
	}
	if _, err := vault.Resolve(root, it.Path); err != nil {
		return it, "", false, err
	}
	parent := path.Dir(it.Path)
	if parent == "." {
		parent = ""
	}
	if parent != "" {
		full, _ := vault.Resolve(root, parent)
		if err := os.MkdirAll(full, 0o755); err != nil {
			return it, "", false, err
		}
	}
	name := path.Base(it.Path)
	ext := vault.FileExt(name)
	if it.Dir {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n < 1000; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s %d%s", stem, n, ext)
		}
		rel := path.Join(parent, candidate)
		target, err := vault.Resolve(root, rel)
		if err != nil {
			return it, "", false, err
		}
		if _, err := os.Lstat(target); err == nil {
			continue
		}
		var assetsTarget string
		hasSavedAssets := false
		if it.Assets && !it.Dir {
			savedAssets := filepath.Join(dir, "assets")
			if st, stErr := os.Stat(savedAssets); stErr == nil && st.IsDir() {
				hasSavedAssets = true
				aTarget, rErr := vault.Resolve(root, restoredAssetsRel(it, rel))
				if rErr != nil {
					return it, "", false, rErr
				}
				if _, lErr := os.Lstat(aTarget); lErr == nil {
					continue
				}
				assetsTarget = aTarget
			}
		}
		if err := copyAll(filepath.Join(dir, "item"), target); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			_ = os.RemoveAll(target)
			return it, "", false, err
		}
		if hasSavedAssets {
			if err := os.MkdirAll(filepath.Dir(assetsTarget), 0o755); err != nil {
				_ = os.RemoveAll(target)
				return it, "", false, err
			}
			if err := copyAll(filepath.Join(dir, "assets"), assetsTarget); err != nil {
				_ = os.RemoveAll(target)
				_ = os.RemoveAll(assetsTarget)
				if errors.Is(err, fs.ErrExist) {
					continue
				}
				return it, "", false, err
			}
		}
		if keepItem {
			it.RestoredPath = rel
			meta, mErr := json.MarshalIndent(it, "", "  ")
			if mErr != nil {
				_ = os.RemoveAll(target)
				if hasSavedAssets {
					_ = os.RemoveAll(assetsTarget)
				}
				return origIt, "", false, mErr
			}
			if wErr := fsutil.WriteFileAtomic(filepath.Join(dir, "item.json"), meta, 0o644); wErr != nil {
				_ = os.RemoveAll(target)
				if hasSavedAssets {
					_ = os.RemoveAll(assetsTarget)
				}
				return origIt, "", false, wErr
			}
			return it, rel, true, nil
		}
		RemoveOSTrashPath(it.OSTrashPath)
		RemoveOSTrashPath(it.OSAssetsTrashPath)
		os.RemoveAll(dir)
		return it, rel, true, nil
	}
	return it, "", false, errors.New("trashbin: no free name")
}

// Forget lets the bin's copy of the item go; the system's trash keeps the
// original.
func (b Bin) Forget(it Item) error {
	dir, err := b.itemDir(it)
	if err != nil {
		return err
	}
	if b.BeforeForget != nil {
		if err := b.BeforeForget(it); err != nil {
			return err
		}
	}
	return os.RemoveAll(dir)
}

// TooLarge reports whether Add declined to copy for the size.
func TooLarge(err error) bool { return errors.Is(err, errTooLarge) }

// RestoredAssetsRel computes the space-relative target directory when an item
// with backed-up assets is restored to newRel.
func RestoredAssetsRel(it Item, newRel string) string {
	return restoredAssetsRel(it, newRel)
}

func restoredAssetsRel(it Item, newRel string) string {
	if it.AssetsRel == "" {
		return vault.DocAssetsRel(newRel)
	}
	oldDoc := path.Clean(filepath.ToSlash(it.Path))
	oldAssets := path.Clean(filepath.ToSlash(it.AssetsRel))
	if oldAssets == vault.DocAssetsRel(oldDoc) {
		return vault.DocAssetsRel(newRel)
	}
	oldDocDir := path.Dir(oldDoc)
	if oldDocDir == "." {
		oldDocDir = ""
	}
	oldStem := vault.DocAssetSubdirName(oldDoc)
	assetsParent := path.Dir(oldAssets)
	if assetsParent == "." {
		assetsParent = ""
	}
	if oldStem != "" && path.Base(oldAssets) == oldStem && assetsParent != "" {
		aname := ""
		if oldDocDir == "" {
			if !strings.Contains(assetsParent, "/") {
				aname = assetsParent
			}
		} else if strings.HasPrefix(assetsParent, oldDocDir+"/") {
			rest := strings.TrimPrefix(assetsParent, oldDocDir+"/")
			if !strings.Contains(rest, "/") {
				aname = rest
			}
		}
		if aname != "" {
			return vault.DocSubdirAssetsRel(newRel, aname)
		}
	}
	if newRel == oldDoc {
		return oldAssets
	}
	if newStem := vault.DocAssetSubdirName(newRel); newStem != "" && assetsParent != "" {
		return path.Join(assetsParent, newStem)
	}
	return oldAssets
}
