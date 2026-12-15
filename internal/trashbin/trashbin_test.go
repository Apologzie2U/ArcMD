package trashbin

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAddListRestore(t *testing.T) {
	root := t.TempDir()
	bin := Bin{Dir: t.TempDir()}
	write(t, root, "Notes/Plan.arcmd", "plan")
	write(t, root, "Trips/Rome.arcmd", "rome")
	write(t, root, "Trips/assets/a.png", "png")
	now := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	doc, err := bin.Add("s1", "Personal", root, "Notes/Plan.arcmd", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bin.Add("s1", "Personal", root, "Trips", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := bin.Add("s1", "Personal", root, "../x", now); err == nil {
		t.Error("added outside the space")
	}
	items, err := bin.List(now.Add(time.Hour))
	if err != nil || len(items) != 2 || items[0].Path != "Trips" || !items[0].Dir || items[1].Name() != "Plan.arcmd" {
		t.Fatalf("items %+v %v", items, err)
	}
	// The original went to the trash; a new file took the name meanwhile.
	os.RemoveAll(filepath.Join(root, "Notes"))
	os.RemoveAll(filepath.Join(root, "Trips"))
	write(t, root, "Notes/Plan.arcmd", "new")
	rel, err := bin.Restore(items[1], root)
	if err != nil || rel != "Notes/Plan 2.arcmd" {
		t.Fatalf("restored to %q %v", rel, err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Notes/Plan 2.arcmd")); string(data) != "plan" {
		t.Errorf("restored %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Notes/Plan.arcmd")); string(data) != "new" {
		t.Error("restore overwrote a file")
	}
	rel, err = bin.Restore(items[0], root)
	if err != nil || rel != "Trips" {
		t.Fatal(rel, err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Trips/assets/a.png")); string(data) != "png" {
		t.Error("folder not restored whole")
	}
	if items, _ := bin.List(now); len(items) != 0 {
		t.Errorf("restored items still listed: %+v", items)
	}
	_ = doc
}

func TestExpiryAndForget(t *testing.T) {
	root := t.TempDir()
	bin := Bin{Dir: t.TempDir()}
	write(t, root, "a.arcmd", "a")
	write(t, root, "b.arcmd", "b")
	now := time.Now()
	old, _ := bin.Add("s", "S", root, "a.arcmd", now.Add(-Keep-time.Hour))
	it, _ := bin.Add("s", "S", root, "b.arcmd", now)
	items, _ := bin.List(now)
	if len(items) != 1 || items[0].Path != "b.arcmd" {
		t.Fatalf("items %+v", items)
	}
	if _, err := os.Stat(filepath.Join(bin.Dir, old.ID)); !os.IsNotExist(err) {
		t.Error("expired copy kept")
	}
	if err := bin.Forget(it); err != nil {
		t.Fatal(err)
	}
	if items, _ := bin.List(now); len(items) != 0 {
		t.Error("forgotten item listed")
	}
	if err := bin.Forget(Item{ID: "../x"}); err == nil {
		t.Error("forgot outside the bin")
	}
}

func TestRestoreCleansUpPartialTargetOnFailure(t *testing.T) {
	origCopy := copyStream
	t.Cleanup(func() { copyStream = origCopy })

	root := t.TempDir()
	bin := Bin{Dir: t.TempDir()}
	write(t, root, "Trips/a.arcmd", "first file")
	write(t, root, "Trips/z.arcmd", "second file")
	write(t, root, "Single.arcmd", "single body")

	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	dirItem, err := bin.Add("s1", "Personal", root, "Trips", now)
	if err != nil {
		t.Fatal(err)
	}
	fileItem, err := bin.Add("s1", "Personal", root, "Single.arcmd", now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "Trips")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "Single.arcmd")); err != nil {
		t.Fatal(err)
	}

	// Fail partway through restoring a multi-file directory (after first file copied).
	calls := 0
	copyStream = func(dst io.Writer, src io.Reader) (int64, error) {
		calls++
		if calls == 2 {
			_, _ = dst.Write([]byte("corrupt half"))
			return 12, errors.New("simulated disk full")
		}
		return io.Copy(dst, src)
	}
	if _, err := bin.Restore(dirItem, root); err == nil {
		t.Fatal("expected folder restore to fail on simulated disk error")
	}
	if _, err := os.Lstat(filepath.Join(root, "Trips")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial directory left in space after failed Restore: stat err = %v", err)
	}

	// Fail partway through restoring a single file.
	copyStream = func(dst io.Writer, _ io.Reader) (int64, error) {
		_, _ = dst.Write([]byte("half"))
		return 4, errors.New("simulated disk full")
	}
	if _, err := bin.Restore(fileItem, root); err == nil {
		t.Fatal("expected file restore to fail on simulated disk error")
	}
	if _, err := os.Lstat(filepath.Join(root, "Single.arcmd")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file left in space after failed Restore: stat err = %v", err)
	}

	// Backup copies remain intact in the bin and succeed once the error clears.
	copyStream = origCopy
	if rel, err := bin.Restore(dirItem, root); err != nil || rel != "Trips" {
		t.Fatalf("retry folder restore = %q, %v", rel, err)
	}
	if rel, err := bin.Restore(fileItem, root); err != nil || rel != "Single.arcmd" {
		t.Fatalf("retry file restore = %q, %v", rel, err)
	}
}

func TestAddAndRestoreExclusiveDocAssets(t *testing.T) {
	root := t.TempDir()
	bin := Bin{Dir: filepath.Join(t.TempDir(), "trash")}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	if err := os.MkdirAll(filepath.Join(root, "notes", "Plan.assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "Plan.md"), []byte("# Plan\n\n![](Plan.assets/pic.png)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "Plan.assets", "pic.png"), []byte("pngbytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	it, err := bin.Add("sp1", "Work", root, "notes/Plan.md", now)
	if err != nil || !it.Assets {
		t.Fatalf("Add with exclusive .assets = %+v, %v", it, err)
	}
	_ = os.Remove(filepath.Join(root, "notes", "Plan.md"))
	_ = os.RemoveAll(filepath.Join(root, "notes", "Plan.assets"))

	// Create a new Plan.md AND a stray Plan 2.assets directory so Restore must pick Plan 3.md + Plan 3.assets.
	if err := os.WriteFile(filepath.Join(root, "notes", "Plan.md"), []byte("# New\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "notes", "Plan 2.assets"), 0o755); err != nil {
		t.Fatal(err)
	}

	restoredRel, err := bin.Restore(it, root)
	if err != nil || restoredRel != "notes/Plan 3.md" {
		t.Fatalf("Restore = %q, %v; want notes/Plan 3.md", restoredRel, err)
	}
	gotPic, err := os.ReadFile(filepath.Join(root, "notes", "Plan 3.assets", "pic.png"))
	if err != nil || string(gotPic) != "pngbytes" {
		t.Fatalf("restored Plan 3.assets/pic.png = %q, %v", gotPic, err)
	}
}

func TestAddAndRestoreExclusiveDocSubdirAssets(t *testing.T) {
	root := t.TempDir()
	bin := Bin{Dir: filepath.Join(t.TempDir(), "trash")}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	if err := os.MkdirAll(filepath.Join(root, "notes", "assets", "Plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "Plan.md"), []byte("# Plan\n\n![](assets/Plan/pic.png)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "assets", "Plan", "pic.png"), []byte("subdir-png"), 0o644); err != nil {
		t.Fatal(err)
	}

	it, err := bin.AddWithAssets("sp1", "Work", root, "notes/Plan.md", "notes/assets/Plan", now)
	if err != nil || !it.Assets || it.AssetsRel != "notes/assets/Plan" {
		t.Fatalf("AddWithAssets = %+v, %v", it, err)
	}
	_ = os.Remove(filepath.Join(root, "notes", "Plan.md"))
	_ = os.RemoveAll(filepath.Join(root, "notes", "assets"))

	// Restore when original name is free (also recreates notes/assets parent dir).
	restoredRel, err := bin.Restore(it, root)
	if err != nil || restoredRel != "notes/Plan.md" {
		t.Fatalf("Restore = %q, %v; want notes/Plan.md", restoredRel, err)
	}
	gotPic, err := os.ReadFile(filepath.Join(root, "notes", "assets", "Plan", "pic.png"))
	if err != nil || string(gotPic) != "subdir-png" {
		t.Fatalf("restored notes/assets/Plan/pic.png = %q, %v", gotPic, err)
	}

	// Delete again, then create conflicting Plan.md and notes/assets/Plan 2 so Restore picks Plan 3 + assets/Plan 3.
	it2, err := bin.AddWithAssets("sp1", "Work", root, "notes/Plan.md", "notes/assets/Plan", now)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(root, "notes", "Plan.md"))
	_ = os.RemoveAll(filepath.Join(root, "notes", "assets", "Plan"))
	if err := os.WriteFile(filepath.Join(root, "notes", "Plan.md"), []byte("# New\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "notes", "assets", "Plan 2"), 0o755); err != nil {
		t.Fatal(err)
	}
	restored2, err := bin.Restore(it2, root)
	if err != nil || restored2 != "notes/Plan 3.md" {
		t.Fatalf("Restore conflict = %q, %v; want notes/Plan 3.md", restored2, err)
	}
	gotPic2, err := os.ReadFile(filepath.Join(root, "notes", "assets", "Plan 3", "pic.png"))
	if err != nil || string(gotPic2) != "subdir-png" {
		t.Fatalf("restored notes/assets/Plan 3/pic.png = %q, %v", gotPic2, err)
	}
}

func TestRemoveOSTrashPath(t *testing.T) {
	base := t.TempDir()

	// macOS style: plain file inside Trash.
	macFile := filepath.Join(base, "Trash", "Note.md")
	if err := os.MkdirAll(filepath.Dir(macFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(macFile, []byte("mac"), 0o644); err != nil {
		t.Fatal(err)
	}
	RemoveOSTrashPath(macFile)
	if _, err := os.Lstat(macFile); !os.IsNotExist(err) {
		t.Fatalf("macFile still exists: %v", err)
	}

	// Windows style: $R data file paired with $I metadata file inside $Recycle.Bin.
	winDir := filepath.Join(base, "$Recycle.Bin", "S-1-5-21-1001")
	if err := os.MkdirAll(winDir, 0o755); err != nil {
		t.Fatal(err)
	}
	winR := filepath.Join(winDir, "$R123ABC.md")
	winI := filepath.Join(winDir, "$I123ABC.md")
	if err := os.WriteFile(winR, []byte("win-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(winI, []byte("win-meta"), 0o644); err != nil {
		t.Fatal(err)
	}
	RemoveOSTrashPath(winR)
	if _, err := os.Lstat(winR); !os.IsNotExist(err) {
		t.Fatalf("winR still exists: %v", err)
	}
	if _, err := os.Lstat(winI); !os.IsNotExist(err) {
		t.Fatalf("winI companion still exists: %v", err)
	}

	// Linux freedesktop.org style: files/<name> paired with info/<name>.trashinfo.
	linuxFiles := filepath.Join(base, "linux-trash", "files")
	linuxInfo := filepath.Join(base, "linux-trash", "info")
	if err := os.MkdirAll(linuxFiles, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linuxInfo, 0o755); err != nil {
		t.Fatal(err)
	}
	linuxData := filepath.Join(linuxFiles, "Doc.md")
	linuxMeta := filepath.Join(linuxInfo, "Doc.md.trashinfo")
	if err := os.WriteFile(linuxData, []byte("linux-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(linuxMeta, []byte("[Trash Info]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	RemoveOSTrashPath(linuxData)
	if _, err := os.Lstat(linuxData); !os.IsNotExist(err) {
		t.Fatalf("linuxData still exists: %v", err)
	}
	if _, err := os.Lstat(linuxMeta); !os.IsNotExist(err) {
		t.Fatalf("linuxMeta companion still exists: %v", err)
	}
}

func TestSetOSTrashPathsRestoreVsForget(t *testing.T) {
	root := t.TempDir()
	bin := Bin{Dir: filepath.Join(t.TempDir(), "bin")}
	osTrash := t.TempDir()
	now := time.Now()

	// 1. Restore removes the OS trash copy.
	if err := os.WriteFile(filepath.Join(root, "A.md"), []byte("# A"), 0o644); err != nil {
		t.Fatal(err)
	}
	it, err := bin.Add("sp1", "Work", root, "A.md", now)
	if err != nil {
		t.Fatal(err)
	}
	trashedA := filepath.Join(osTrash, "A.md")
	if err := os.Rename(filepath.Join(root, "A.md"), trashedA); err != nil {
		t.Fatal(err)
	}
	if _, err := bin.SetOSTrashPaths(it, trashedA, ""); err != nil {
		t.Fatal(err)
	}
	// Intentionally pass the pre-update `it` to verify restoreImpl reloads item.json.
	if _, err := bin.Restore(it, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(trashedA); !os.IsNotExist(err) {
		t.Fatalf("Restore left OS trash copy behind: %v", err)
	}

	// 2. Forget keeps the OS trash copy untouched.
	if err := os.WriteFile(filepath.Join(root, "B.md"), []byte("# B"), 0o644); err != nil {
		t.Fatal(err)
	}
	itB, err := bin.Add("sp1", "Work", root, "B.md", now)
	if err != nil {
		t.Fatal(err)
	}
	trashedB := filepath.Join(osTrash, "B.md")
	if err := os.Rename(filepath.Join(root, "B.md"), trashedB); err != nil {
		t.Fatal(err)
	}
	itB, err = bin.SetOSTrashPaths(itB, trashedB, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := bin.Forget(itB); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(trashedB); err != nil {
		t.Fatalf("Forget must not remove OS trash copy: %v", err)
	}
}
