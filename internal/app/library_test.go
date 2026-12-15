package app

import (
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
)

// libraryApp is a test app with two more spaces, each holding documents.
func libraryApp(t *testing.T) (*App, *ui.Tester) {
	a, tt := newTestApp(t)
	for i, name := range []string{"Work", "Travel"} {
		root := t.TempDir()
		for _, f := range []string{name + " Plan.md", "Notes/" + name + " Ideas.md"} {
			p := filepath.Join(root, f)
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte("# "+name+"\n\nhello\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s := a.state.Add(name, root)
		s.SetTheme(space.NewTheme(i + 1))
		s.SetIcon([]string{"💼", "✈️"}[i], "")
		s.SetExpanded("Notes", true)
	}
	tt.Frame()
	return a, tt
}

// The button at the sidebar's foot opens the library on its spaces: a
// card for each, and a document opened from one opens in its space and
// closes the library. ⌃⌘S, ⇧⌘L and Escape open and close it.
func TestLibrarySpaces(t *testing.T) {
	a, tt := libraryApp(t)
	if err := tt.Click("资料库"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.library.open || a.library.page != libSpaces {
		t.Fatal("the button did not open the library on its spaces")
	}
	for _, name := range []string{"Personal", "Work", "Travel"} {
		if _, ok := tt.Find("打开空间 " + name); !ok {
			t.Fatalf("no card for %s: %q", name, tt.Texts())
		}
	}
	if w := a.libraryWidth(1200); w <= libraryRail+libraryList {
		t.Fatalf("the spaces page is %v wide; the cards need more", w)
	}
	work := a.state.Spaces[1]
	r, ok := tt.Find("Work Ideas")
	if !ok {
		t.Fatalf("no Ideas row: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if a.library.open || a.state.ActiveSpace() != work || a.doc == nil || a.doc.rel != "Notes/Work Ideas.md" {
		t.Fatalf("open %v, space %v, doc %+v", a.library.open, a.state.ActiveSpace().Name, a.doc)
	}

	tt.Key(ctrlCmd(), ui.KeyS)
	tt.Frame()
	if !a.library.open || a.library.page != libSpaces {
		t.Fatal("overview shortcut did not open the spaces")
	}
	tt.MoveTo(ui.Point{X: 900, Y: 700}) // off the cards: a tooltip would take the first Escape
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.library.open {
		t.Fatal("Escape kept the library open")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyL)
	settle(tt)
	if !a.library.open {
		t.Fatal("⇧⌘L did not open the library")
	}
	if err := tt.Click("退出资料库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.library.open {
		t.Fatal("the back arrow kept the library open")
	}
}

// The rail switches pages, and the library reopens on the page last
// shown; the plugins page lists official plugins; it opens over a
// folded sidebar.
func TestLibraryPages(t *testing.T) {
	a, tt := libraryApp(t)
	wireCloudSyncMock(t, a)
	a.toggleSidebar()
	settle(tt)
	a.toggleLibrary()
	settle(tt)
	if _, ok := tt.Find("最近删除"); !ok {
		t.Fatal("the folded sidebar hides the library")
	}
	if err := tt.Click("插件"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.library.page != libPlugins || !tt.HasText("官方插件") || !tt.HasText("云端同步") {
		t.Fatalf("page %v: %q", a.library.page, tt.Texts())
	}
	if err := tt.Click("最近删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.library.page != libTrash || !tt.HasText("这里什么都没有") {
		t.Fatalf("page %v: %q", a.library.page, tt.Texts())
	}
	a.toggleLibrary()
	a.toggleLibrary()
	tt.Frame()
	if a.library.page != libTrash {
		t.Fatal("the library did not reopen on the page last shown")
	}
}

// The recently deleted page groups by day, filters by the search, and
// forgets ArcMD's copy with the bin.
func TestLibraryTrash(t *testing.T) {
	a, tt := newTestApp(t)
	a.trashFile = os.RemoveAll
	a.trash("Journal/Ideas.md")
	a.trash("Welcome.md")
	a.undos = nil // the toasts name the documents, as the page does
	a.openTrash()
	settle(tt)
	if !tt.HasText("今天") || !tt.HasText("Ideas") || !tt.HasText("Welcome") {
		t.Fatalf("texts %q", tt.Texts())
	}
	a.library.query = "idea"
	a.modelChanged()
	tt.Frame()
	if tt.HasText("Welcome") || !tt.HasText("Ideas") {
		t.Fatal("the search did not filter")
	}
	a.library.query = "zzz"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("没有符合搜索的项目") {
		t.Fatal("no message for a search finding nothing")
	}
	a.library.query = ""
	a.modelChanged()
	tt.Frame()
	if err := tt.Click("从列表移除 Welcome.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if items, _ := a.bin.List(time.Now()); len(items) != 1 || tt.HasText("Welcome") {
		t.Fatalf("%d items left", len(items))
	}
	if !a.library.open {
		t.Fatal("forgetting closed the library")
	}
}

// Restoring a trashed document (from Recently Deleted or Undo) removes the
// duplicate copy placed in the OS trash/recycle bin, while forgetting from the
// list leaves the OS trash untouched.
func TestRestoreDeletedCleansOSTrash(t *testing.T) {
	a, tt := newTestApp(t)
	osTrashDir := t.TempDir()
	seq := 0
	a.trashFileResult = func(p string) (string, error) {
		seq++
		dst := filepath.Join(osTrashDir, filepath.Base(p)+"-"+string(rune('a'+seq)))
		if err := os.Rename(p, dst); err != nil {
			return "", err
		}
		return dst, nil
	}

	// 1. Trash Welcome.md and restore from Recently Deleted -> OS trash copy removed.
	a.trash("Welcome.md")
	entries, err := os.ReadDir(osTrashDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 OS trash item after trash, got %d, %v", len(entries), err)
	}
	trashedPath := filepath.Join(osTrashDir, entries[0].Name())
	a.undos = nil
	a.openTrash()
	settle(tt)
	if err := tt.Click("恢复 Welcome.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Lstat(trashedPath); !os.IsNotExist(err) {
		t.Fatalf("restoring from Recently Deleted left OS trash copy %q: %v", trashedPath, err)
	}
	if items, _ := a.bin.List(time.Now()); len(items) != 0 {
		t.Fatalf("expected empty ArcMD trashbin after restore, got %d", len(items))
	}

	// 2. Trash Welcome.md again and restore via Undo -> OS trash copy removed.
	a.trash("Welcome.md")
	tt.Frame()
	entries, err = os.ReadDir(osTrashDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 OS trash item after second trash, got %d, %v", len(entries), err)
	}
	trashedUndoPath := filepath.Join(osTrashDir, entries[0].Name())
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Lstat(trashedUndoPath); !os.IsNotExist(err) {
		t.Fatalf("restoring via undo left OS trash copy %q: %v", trashedUndoPath, err)
	}

	// 3. Trash Welcome.md and Forget from Recently Deleted -> OS trash copy preserved.
	a.trash("Welcome.md")
	entries, err = os.ReadDir(osTrashDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 OS trash item after third trash, got %d, %v", len(entries), err)
	}
	trashedForgetPath := filepath.Join(osTrashDir, entries[0].Name())
	a.undos = nil
	a.openTrash()
	settle(tt)
	if err := tt.Click("从列表移除 Welcome.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Lstat(trashedForgetPath); err != nil {
		t.Fatalf("forgetting from Recently Deleted must keep OS trash copy %q: %v", trashedForgetPath, err)
	}
}

func TestDayLabel(t *testing.T) {
	now := time.Date(2026, 11, 9, 15, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		now.Add(-time.Hour):      "今天",
		now.Add(-20 * time.Hour): "昨天",
		now.AddDate(0, -1, 0):    "10月9日",
		now.AddDate(-1, 0, 0):    "2025年11月9日",
	} {
		if got := dayLabel(at, now); got != want {
			t.Errorf("dayLabel(%v) = %q, want %q", at, got, want)
		}
	}
}

// TestLibrarySnapshot renders the library's pages, for review.
func TestLibrarySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the library")
	pages := []struct {
		page libraryPage
		name string
	}{
		{libSpaces, "library-spaces"},
		{libCards, "library-cards"},
		{libPlugins, "library-plugins"},
		{libTrash, "library-trash"},
	}
	for _, dark := range []bool{false, true} {
		for _, snapshot := range pages {
			page, name := snapshot.page, snapshot.name
			if dark {
				name += "-dark"
			}
			t.Run(name, func(t *testing.T) {
				a, tt := libraryApp(t)
				tt.Resize(1240, 760)
				tt.SetDark(dark)
				if page == libPlugins {
					wireCloudSyncMock(t, a)
				}
				if page == libTrash {
					a.trashFile = os.RemoveAll
					a.trash("Journal/Ideas.md")
					a.trash("Welcome.md")
				}
				a.openLibrary(page)
				for range 6 {
					tt.Frame()
					tt.Advance(200 * time.Millisecond)
				}
				if page == libTrash {
					if r, ok := tt.Find("Ideas"); ok {
						tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
						tt.Frame()
					}
				}
				file, err := os.Create(filepath.Join(dir, name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				if err := png.Encode(file, tt.Image()); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// Escape leaves the library from its search field too.
func TestLibraryEscapeFromSearch(t *testing.T) {
	a, tt := newTestApp(t)
	settle(tt)
	a.openTrash()
	settle(tt)
	if !tt.Focused("搜索最近删除") {
		t.Fatal("the search does not take the keys")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.library.open {
		t.Fatal("Escape kept the library open")
	}
}

// The paper follows the space's look: a space set to dark has dark paper
// while the system is light, and one set to light has light paper while
// the system is dark.
func TestPaperFollowsSpaceAppearance(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	paper := func() (r, g, b uint8) {
		tt.Frame()
		box, ok := tt.Find("文档")
		if !ok {
			t.Fatal("no document")
		}
		img := tt.Image()
		sx := float32(img.Bounds().Dx()) / 1200
		c := img.At(int((box.X+24)*sx), min(img.Bounds().Max.Y, int((box.Y+box.H)*sx))-24)
		r32, g32, b32, _ := c.RGBA()
		return uint8(r32 >> 8), uint8(g32 >> 8), uint8(b32 >> 8)
	}
	th := space.ThemeOf(sp)
	th.Appearance = space.AppearanceDark
	sp.SetTheme(th)
	a.modelChanged()
	if r, g, b := paper(); int(r)+int(g)+int(b) > 3*80 {
		t.Fatalf("paper %d,%d,%d under a dark space while the system is light", r, g, b)
	}
	th.Appearance = space.AppearanceLight
	sp.SetTheme(th)
	a.modelChanged()
	tt.SetDark(true)
	if r, g, b := paper(); int(r)+int(g)+int(b) < 3*200 {
		t.Fatalf("paper %d,%d,%d under a light space while the system is dark", r, g, b)
	}
}

// A card's grip drags it among the others to reorder the spaces: the card
// follows the pointer, an empty slot opens where it would land, and let go
// the spaces take that order. Escape gives the drag up, and ← → on the
// grip move a space by keyboard.
func TestLibraryCardDrag(t *testing.T) {
	a, tt := libraryApp(t)
	tt.Key(ctrlCmd(), ui.KeyS)
	settle(tt)
	names := func() []string {
		var out []string
		for _, s := range a.state.Spaces {
			out = append(out, s.Name)
		}
		return out
	}
	r, ok := tt.Find("移动空间 Personal")
	if !ok {
		t.Fatalf("no grip: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.MoveTo(ui.Point{X: x + float32(i)*cardStride*1.1/10, Y: y})
		tt.Frame()
	}
	if a.library.move == nil || a.library.move.settling {
		t.Fatal("the grip did not drag the card")
	}
	if _, slot := a.cardOrder(); slot != 1 {
		t.Fatalf("the slot is at %d, want 1", slot)
	}
	tt.Release(ui.Point{X: x + cardStride*1.1, Y: y})
	settle(tt)
	if got := names(); got[0] != "Work" || got[1] != "Personal" {
		t.Fatalf("order %v after the drop", got)
	}
	if a.library.move != nil {
		t.Fatal("the card did not settle")
	}

	// Escape gives up.
	r, _ = tt.Find("移动空间 Personal")
	x, y = r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: x + cardStride, Y: y})
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Release(ui.Point{X: x + cardStride, Y: y})
	settle(tt)
	if got := names(); got[1] != "Personal" || !a.library.open {
		t.Fatalf("order %v after Escape, library open %v", got, a.library.open)
	}

	// The keyboard.
	if err := tt.Click("移动空间 Personal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if got := names(); got[2] != "Personal" {
		t.Fatalf("order %v after →", got)
	}
	st, err := a.store.Load()
	if err != nil || st.Spaces[2].Name != "Personal" {
		t.Fatalf("the order was not saved: %v", err)
	}
}

// TestLibraryDragSnapshot renders a card dragged halfway over the next,
// for review.
func TestLibraryDragSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render the library")
	a, tt := libraryApp(t)
	tt.Resize(1240, 760)
	a.openLibrary(libSpaces)
	settle(tt)
	r, ok := tt.Find("移动空间 Personal")
	if !ok {
		t.Fatal("no grip")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= 8; i++ {
		tt.MoveTo(ui.Point{X: x + float32(i)*cardStride*0.7/8, Y: y - float32(i)*2})
		tt.Frame()
	}
	tt.Advance(time.Second)
	tt.Frame()
	file, err := os.Create(filepath.Join(dir, "library-drag.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// cardBlankPoint returns a point in the empty body area of space name's card.
func cardBlankPoint(t *testing.T, tt *ui.Tester, name string) (float32, float32) {
	t.Helper()
	head, ok := tt.Find("打开空间 " + name)
	if !ok {
		t.Fatalf("no card head for %s", name)
	}
	grip, ok := tt.Find("移动空间 " + name)
	if !ok {
		t.Fatalf("no card grip for %s", name)
	}
	return head.X + head.W/2, grip.Y - 30
}

// Clicking an inactive space card's blank body switches to it and closes the
// library; clicking the active card's blank body keeps the library open, and
// clicking a folder row inside an inactive card toggles that folder alone.
func TestLibraryClickSpaceCard(t *testing.T) {
	a, tt := libraryApp(t)
	personal, work, travel := a.state.Spaces[0], a.state.Spaces[1], a.state.Spaces[2]

	a.openLibrary(libSpaces)
	settle(tt)

	// Clicking an inactive card's blank body switches to Work and closes the library.
	wx, wy := cardBlankPoint(t, tt, "Work")
	tt.ClickAt(ui.Point{X: wx, Y: wy})
	settle(tt)
	if a.library.open || a.state.ActiveSpace() != work {
		t.Fatalf("clicking Work card: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}

	// Clicking Travel's header switches to Travel and closes the library.
	a.openLibrary(libSpaces)
	settle(tt)
	if err := tt.Click("打开空间 Travel"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.library.open || a.state.ActiveSpace() != travel {
		t.Fatalf("clicking Travel head: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}

	// Clicking the active card's blank body does not close the library.
	a.openLibrary(libSpaces)
	settle(tt)
	tx, ty := cardBlankPoint(t, tt, "Travel")
	tt.ClickAt(ui.Point{X: tx, Y: ty})
	settle(tt)
	if !a.library.open || a.state.ActiveSpace() != travel {
		t.Fatalf("clicking active Travel card: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}

	// Clicking a folder row inside Personal (inactive) toggles its expansion without closing or switching.
	wasOpen := personal.IsExpanded("Journal")
	if err := tt.Click("Journal"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !a.library.open || a.state.ActiveSpace() != travel {
		t.Fatalf("clicking folder switched or closed: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}
	if personal.IsExpanded("Journal") == wasOpen {
		t.Fatal("clicking Personal's Journal folder did not toggle it")
	}
}

// Rows inside library space cards drag across spaces (to a card's root or
// into a folder, opening closed folders on hover) and within a space, with
// Escape canceling and external spaces refusing drops.
func TestLibraryDragAcrossSpaces(t *testing.T) {
	a, tt := libraryApp(t)
	personal, work, travel := a.state.Spaces[0], a.state.Spaces[1], a.state.Spaces[2]

	// Give Work and Travel distinct folder names for unambiguous hit targets.
	os.MkdirAll(filepath.Join(work.Root, "WorkBox"), 0o755)
	os.MkdirAll(filepath.Join(travel.Root, "TravelBox"), 0o755)
	os.WriteFile(filepath.Join(travel.Root, "TravelBox/Inside.md"), []byte("# Inside\n"), 0o644)
	travel.SetExpanded("TravelBox", true)

	a.openLibrary(libSpaces)
	settle(tt)

	treeRow := func(label string) (ui.Rect, bool) {
		for _, row := range tt.AccessAll() {
			if row.Name == label && row.Role == ui.RoleTreeItem {
				return row.Bounds, true
			}
		}
		return ui.Rect{}, false
	}

	// 1. Cross-space drop onto Travel card root, then undo.
	planRect, ok := treeRow("Work Plan")
	if !ok {
		t.Fatalf("no Work Plan row: %q", tt.Texts())
	}
	sx, sy := planRect.X+20, planRect.Y+planRect.H/2
	tx, ty := cardBlankPoint(t, tt, "Travel")
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx, Y: sy + 6})
	tt.Frame()
	glide(tt, sx, sy+6, tx, ty)
	if !tt.HasText("移到此空间") {
		t.Fatalf("missing cross-space drop hint: %q", tt.Texts())
	}
	tt.Release(ui.Point{X: tx, Y: ty})
	settle(tt)
	if exists(work, "Work Plan.md") || !exists(travel, "Work Plan.md") {
		t.Fatal("Work Plan.md did not move to Travel root")
	}
	if !a.library.open || vault.Find(a.library.trees[travel.ID], "Work Plan.md") == nil || vault.Find(a.library.trees[work.ID], "Work Plan.md") != nil {
		t.Fatal("library trees did not refresh after cross-space drop")
	}
	if !tt.HasText("已移到空间「Travel」") {
		t.Fatalf("missing undo toast: %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !exists(work, "Work Plan.md") || exists(travel, "Work Plan.md") {
		t.Fatal("undo did not move Work Plan.md back to Work")
	}
	if vault.Find(a.library.trees[work.ID], "Work Plan.md") == nil {
		t.Fatal("library trees did not refresh after undo")
	}

	// 2. Cross-space drop into a target folder row (Work Ideas -> Travel/TravelBox).
	ideasRect, ok := treeRow("Work Ideas")
	if !ok {
		t.Fatal("no Work Ideas row")
	}
	folderRect, ok := treeRow("TravelBox")
	if !ok {
		t.Fatal("no TravelBox folder row")
	}
	ix, iy := ideasRect.X+20, ideasRect.Y+ideasRect.H/2
	fx, fy := folderRect.X+20, folderRect.Y+folderRect.H/2
	tt.Press(ui.Point{X: ix, Y: iy}, 0)
	tt.MoveTo(ui.Point{X: ix, Y: iy + 6})
	tt.Frame()
	glide(tt, ix, iy+6, fx, fy)
	if !tt.HasText("移到文件夹") {
		t.Fatalf("missing folder drop badge: %q", tt.Texts())
	}
	tt.Release(ui.Point{X: fx, Y: fy})
	settle(tt)
	if exists(work, "Notes/Work Ideas.md") || !exists(travel, "TravelBox/Work Ideas.md") {
		t.Fatal("Work Ideas.md did not move into Travel/TravelBox")
	}

	// 3. Cross-space drag of an entire folder (Travel/TravelBox -> Personal root).
	folderRect, ok = treeRow("TravelBox")
	if !ok {
		t.Fatal("no TravelBox row")
	}
	fx, fy = folderRect.X+20, folderRect.Y+folderRect.H/2
	px, py := cardBlankPoint(t, tt, "Personal")
	tt.Press(ui.Point{X: fx, Y: fy}, 0)
	tt.MoveTo(ui.Point{X: fx, Y: fy + 6})
	tt.Frame()
	glide(tt, fx, fy+6, px, py)
	tt.Release(ui.Point{X: px, Y: py})
	settle(tt)
	if exists(travel, "TravelBox") || !exists(personal, "TravelBox/Work Ideas.md") || !exists(personal, "TravelBox/Inside.md") {
		t.Fatal("TravelBox folder did not move to Personal")
	}

	// 4. Hovering over a collapsed folder opens it after springDelay.
	work.SetExpanded("WorkBox", false)
	a.sidebarChanged()
	tt.Frame()
	welcomeRect, ok := treeRow("Welcome")
	if !ok {
		t.Fatal("no Welcome row")
	}
	workBoxRect, ok := treeRow("WorkBox")
	if !ok {
		t.Fatal("no WorkBox row")
	}
	wx0, wy0 := welcomeRect.X+20, welcomeRect.Y+welcomeRect.H/2
	wbx, wby := workBoxRect.X+20, workBoxRect.Y+workBoxRect.H/2
	tt.Press(ui.Point{X: wx0, Y: wy0}, 0)
	tt.MoveTo(ui.Point{X: wx0, Y: wy0 + 6})
	tt.Frame()
	glide(tt, wx0, wy0+6, wbx, wby)
	tt.Advance(springDelay + 100*time.Millisecond)
	tt.Frame()
	if !work.IsExpanded("WorkBox") {
		t.Fatal("hovering collapsed folder did not spring-open WorkBox")
	}

	// 5. Pressing Escape during drag cancels it without closing the library or moving the file.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Release(ui.Point{X: wbx, Y: wby})
	settle(tt)
	if !a.library.open || !exists(personal, "Welcome.md") || exists(work, "WorkBox/Welcome.md") {
		t.Fatalf("Escape did not cancel drag cleanly: open=%v", a.library.open)
	}

	// 6. Same-space drag into folder and back to root.
	welcomeRect, _ = treeRow("Welcome")
	journalRect, ok := treeRow("Journal")
	if !ok {
		t.Fatal("no Journal folder row")
	}
	wx0, wy0 = welcomeRect.X+20, welcomeRect.Y+welcomeRect.H/2
	jx, jy := journalRect.X+20, journalRect.Y+journalRect.H/2
	tt.Press(ui.Point{X: wx0, Y: wy0}, 0)
	tt.MoveTo(ui.Point{X: wx0, Y: wy0 + 6})
	tt.Frame()
	glide(tt, wx0, wy0+6, jx, jy)
	tt.Release(ui.Point{X: jx, Y: jy})
	settle(tt)
	if exists(personal, "Welcome.md") || !exists(personal, "Journal/Welcome.md") {
		t.Fatal("same-space drag into Journal failed")
	}

	welcomeRect, ok = treeRow("Welcome")
	if !ok {
		t.Fatal("no Welcome row in Journal")
	}
	wx0, wy0 = welcomeRect.X+20, welcomeRect.Y+welcomeRect.H/2
	px, py = cardBlankPoint(t, tt, "Personal")
	tt.Press(ui.Point{X: wx0, Y: wy0}, 0)
	tt.MoveTo(ui.Point{X: wx0, Y: wy0 + 6})
	tt.Frame()
	glide(tt, wx0, wy0+6, px, py)
	if !tt.HasText("移到根目录") {
		t.Fatalf("missing same-space root drop hint: %q", tt.Texts())
	}
	tt.Release(ui.Point{X: px, Y: py})
	settle(tt)
	if !exists(personal, "Welcome.md") || exists(personal, "Journal/Welcome.md") {
		t.Fatal("same-space drag back to root failed")
	}

	// 7. External space refuses drops.
	extFile := filepath.Join(t.TempDir(), "ExtDoc.md")
	if err := os.WriteFile(extFile, []byte("# Ext\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.openSystemFile(extFile) {
		t.Fatal("openSystemFile failed")
	}
	ext := a.state.Get("external")
	if ext == nil || !ext.IsExternal() {
		t.Fatal("missing external space")
	}
	a.openLibrary(libSpaces)
	settle(tt)
	tt.Resize(1400, 760)
	tt.Frame()
	planRect, _ = treeRow("Work Plan")
	sx, sy = planRect.X+20, planRect.Y+planRect.H/2
	ex, ey := cardBlankPoint(t, tt, ext.Name)
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx, Y: sy + 6})
	tt.Frame()
	glide(tt, sx, sy+6, ex, ey)
	tt.Release(ui.Point{X: ex, Y: ey})
	settle(tt)
	if !exists(work, "Work Plan.md") {
		t.Fatal("external space accepted a drop")
	}
}

func TestLibrarySpacesSwitchDoesNotCollapseCards(t *testing.T) {
	a, tt := libraryApp(t)
	tt.Resize(1200, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: false, TextScale: 1})

	personal, work := a.state.Spaces[0], a.state.Spaces[1]
	for i, appearance := range []string{space.AppearanceDark, space.AppearanceLight} {
		th := space.ThemeOf(a.state.Spaces[i])
		th.Appearance = appearance
		a.state.Spaces[i].SetTheme(th)
	}
	a.modelChanged()
	tt.Frame()

	cardBounds := func(name string) ui.Rect {
		t.Helper()
		for _, el := range tt.AccessAll() {
			if el.Role == ui.RoleGroup && el.Name == name {
				return el.Bounds
			}
		}
		t.Fatalf("missing space card %q", name)
		return ui.Rect{}
	}

	a.openLibrary(libSpaces)
	tt.Frame()

	// On the opening frame, dock is still animating open from sidebarWidth (230px),
	// so Work (X > 230) is horizontally clipped by dock, while Personal is visible
	// and must already have full height instead of collapsing to 64px.
	minFirstH := float32(760 - 2*libraryInset - 2)
	if r := cardBounds("Personal"); r.H < minFirstH {
		t.Fatalf("first frame Personal card collapsed: rect=%+v (want H >= %.1f)", r, minFirstH)
	}

	settle(tt)
	basePersonal := cardBounds("Personal")
	baseWork := cardBounds("Work")
	if baseWork.H < minFirstH {
		t.Fatalf("settled Work card collapsed: rect=%+v (want H >= %.1f)", baseWork, minFirstH)
	}

	assertStableFrames := func(dir string) {
		t.Helper()
		sawMoving := false
		for frame := range 40 {
			tt.Advance(time.Second / 60)
			tt.Frame()
			if a.pager.moving() {
				sawMoving = true
			}
			for name, base := range map[string]ui.Rect{"Personal": basePersonal, "Work": baseWork} {
				got := cardBounds(name)
				if math.Abs(float64(got.H-base.H)) > 1 || math.Abs(float64(got.Y-base.Y)) > 1 {
					t.Fatalf("%s frame %d: %s card jumped/collapsed: got=%+v base=%+v", dir, frame, name, got, base)
				}
			}
		}
		if !sawMoving {
			t.Fatalf("%s: expected pager spring animation to run", dir)
		}
	}

	// Simulate macOS two-finger swipe forward to Work (dark -> light).
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	assertStableFrames("forward")
	settle(tt)
	if a.state.ActiveSpace() != work {
		t.Fatalf("after KeyForward: active=%s, want Work", a.state.ActiveSpace().Name)
	}

	// Active card click should keep the library open after in-place switch.
	wx, wy := cardBlankPoint(t, tt, "Work")
	tt.ClickAt(ui.Point{X: wx, Y: wy})
	settle(tt)
	if !a.library.open || a.state.ActiveSpace() != work {
		t.Fatalf("clicking active Work card after switch: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}

	// Simulate macOS two-finger swipe back to Personal (light -> dark).
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	assertStableFrames("back")
	settle(tt)
	if a.state.ActiveSpace() != personal {
		t.Fatalf("after KeyBack: active=%s, want Personal", a.state.ActiveSpace().Name)
	}

	// Now-inactive Work card click should switch to Work and close the library.
	wx, wy = cardBlankPoint(t, tt, "Work")
	tt.ClickAt(ui.Point{X: wx, Y: wy})
	settle(tt)
	if a.library.open || a.state.ActiveSpace() != work {
		t.Fatalf("clicking inactive Work card after switch back: open=%v active=%s", a.library.open, a.state.ActiveSpace().Name)
	}
}

func TestLibrarySpacesUpdatesCardOnTimeGradientAndMetadataChange(t *testing.T) {
	origToday := today
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.Local)
	today = func() time.Time { return now }
	t.Cleanup(func() { today = origToday })

	a, tt := libraryApp(t)
	tt.Resize(1200, 760)
	tt.SetDark(false)

	personal, work := a.state.Spaces[0], a.state.Spaces[1]
	personal.SetTheme(space.Theme{TimeGradient: true, Appearance: space.AppearanceAuto})
	work.SetTheme(space.Theme{Colors: []string{"#F29BBB"}, Intensity: 0.4, Appearance: space.AppearanceAuto})
	a.modelChanged()
	a.openLibrary(libSpaces)
	settle(tt)

	lumaAt := func(x, y float32) int {
		img := tt.Image()
		sx := float32(img.Bounds().Dx()) / 1200
		sy := float32(img.Bounds().Dy()) / 760
		c := color.NRGBAModel.Convert(img.At(int(x*sx), int(y*sy))).(color.NRGBA)
		return int(c.R) + int(c.G) + int(c.B)
	}

	px, py := cardBlankPoint(t, tt, "Personal")
	wx, wy := cardBlankPoint(t, tt, "Work")
	dayLuma := lumaAt(px, py)
	if dayLuma < 350 {
		t.Fatalf("expected bright afternoon TimeGradient on Personal card, got luma=%d", dayLuma)
	}

	// Cross from afternoon to night while the library stays open.
	// Active card draws a 22% white highlight overlay on top of the dark night sky,
	// so verify the large luminance drop from afternoon (726 -> ~388) rather than near-black.
	now = time.Date(2026, 6, 15, 23, 0, 0, 0, time.Local)
	a.modelChanged()
	tt.Frame()
	nightLuma := lumaAt(px, py)
	if !a.library.open || dayLuma-nightLuma < 200 || nightLuma >= 450 {
		t.Fatalf("expected dark night TimeGradient on Personal card while library stays open: open=%v luma=%d (day=%d)", a.library.open, nightLuma, dayLuma)
	}

	// Mutate space name and theme directly (as CLI / MCP updates do) while library stays open.
	personal.Name = "RenamedPersonal"
	personal.SetTheme(space.Theme{Colors: []string{"#F8D558"}, Intensity: 0.5, Appearance: space.AppearanceLight})
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("RenamedPersonal") {
		t.Fatalf("expected renamed space card text without reopening library, texts=%q", tt.Texts())
	}
	lightLuma := lumaAt(px, py)
	if lightLuma < 400 {
		t.Fatalf("expected updated light theme on RenamedPersonal card, got luma=%d", lightLuma)
	}

	// Toggle OS dark mode while active space has fixed light appearance and Work uses AppearanceAuto.
	workLightLuma := lumaAt(wx, wy)
	tt.SetDark(true)
	tt.Frame()
	workDarkLuma := lumaAt(wx, wy)
	if !a.library.open || workLightLuma < 350 || workDarkLuma >= 240 {
		t.Fatalf("expected auto-appearance Work card to follow OS dark mode: open=%v light=%d dark=%d", a.library.open, workLightLuma, workDarkLuma)
	}
}

func TestLibrarySpacesNoOpModelUpdatesDoNotRepaint(t *testing.T) {
	a, tt := libraryApp(t)
	tt.Resize(1200, 760)
	a.openLibrary(libSpaces)
	settle(tt)
	tt.Advance(time.Second)
	tt.Frame()

	before := tt.Stats()
	for range 20 {
		a.modelChanged()
		tt.Frame()
	}
	after := tt.Stats()
	if after.Frames != before.Frames || after.Painted != before.Painted {
		t.Fatalf("no-op model updates repainted library: before=%+v after=%+v", before, after)
	}
}

func TestLibrarySpacesTimeGradientTickPreservesDragAndScroll(t *testing.T) {
	origToday := today
	now := time.Date(2026, 6, 15, 16, 30, 0, 0, time.Local)
	today = func() time.Time { return now }
	t.Cleanup(func() { today = origToday })

	a, tt := libraryApp(t)
	tt.Resize(1200, 760)
	personal := a.state.Spaces[0]
	personal.SetTheme(space.Theme{TimeGradient: true, Appearance: space.AppearanceAuto})
	for i := 1; i <= 25; i++ {
		if err := os.WriteFile(filepath.Join(personal.Root, fmt.Sprintf("Doc%02d.md", i)), []byte("# Doc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	a.openLibrary(libSpaces)
	settle(tt)

	doc01Before, ok := tt.Find("Doc01")
	if !ok {
		t.Fatalf("missing Doc01 in Personal card: %q", tt.Texts())
	}
	tt.Scroll(ui.Point{X: doc01Before.X + 20, Y: doc01Before.Y + 40}, 0, 260)
	tt.Frame()
	doc01After, ok := tt.Find("Doc01")
	if ok && doc01After.Y >= doc01Before.Y-50 {
		t.Fatalf("expected Personal card list to scroll down: beforeY=%.1f afterY=%.1f", doc01Before.Y, doc01After.Y)
	}
	doc15, ok := tt.Find("Doc15")
	if !ok || doc15.H == 0 {
		t.Fatalf("expected scrolled Doc15 visible: ok=%v rect=%+v", ok, doc15)
	}
	scrolledY := doc15.Y

	// Per-minute TimeGradient tick (16:30 -> 16:31) must preserve scroll offset.
	now = time.Date(2026, 6, 15, 16, 31, 0, 0, time.Local)
	a.modelChanged()
	tt.Frame()
	doc15AfterTick, ok := tt.Find("Doc15")
	if !ok || math.Abs(float64(doc15AfterTick.Y-scrolledY)) > 1 {
		t.Fatalf("16:30 -> 16:31 TimeGradient tick reset scroll: want Y=%.1f got ok=%v rect=%+v", scrolledY, ok, doc15AfterTick)
	}

	// Crossing into night (23:00, changing Dark) must also keep outer ScrollView offset.
	now = time.Date(2026, 6, 15, 23, 0, 0, 0, time.Local)
	a.modelChanged()
	tt.Frame()
	doc15Night, ok := tt.Find("Doc15")
	if !ok || math.Abs(float64(doc15Night.Y-scrolledY)) > 1 {
		t.Fatalf("23:00 TimeGradient dark flip reset scroll: want Y=%.1f got ok=%v rect=%+v", scrolledY, ok, doc15Night)
	}

	// Mid-drag TimeGradient tick (16:30 -> 16:31) must not break card grip capture or drop saving.
	now = time.Date(2026, 6, 15, 16, 30, 0, 0, time.Local)
	a.modelChanged()
	tt.Frame()

	grip, ok := tt.Find("移动空间 Personal")
	if !ok {
		t.Fatalf("missing grip: %q", tt.Texts())
	}
	gx, gy := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(ui.Point{X: gx, Y: gy}, 0)
	tt.Frame()
	dragX := gx + cardStride + 10
	tt.MoveTo(ui.Point{X: dragX, Y: gy})
	tt.Frame()
	if a.library.move == nil || a.library.move.settling {
		t.Fatal("grip did not start dragging Personal card")
	}

	now = time.Date(2026, 6, 15, 16, 31, 0, 0, time.Local)
	a.modelChanged()
	tt.Frame()

	tt.Release(ui.Point{X: dragX, Y: gy})
	settle(tt)
	if a.library.move != nil {
		t.Fatalf("dragged card stayed stuck floating after release: move=%+v", a.library.move)
	}
	if a.state.Spaces[1].ID != personal.ID {
		t.Fatalf("reordered order not applied: spaces[1]=%s, want Personal", a.state.Spaces[1].Name)
	}
	st, err := a.store.Load()
	if err != nil || st.Spaces[1].ID != personal.ID {
		t.Fatalf("reordered order not saved to disk: err=%v spaces=%+v", err, st)
	}
}
