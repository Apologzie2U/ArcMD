package app

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

func phoneTest(t *testing.T, width, height float32) (*App, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "spaces"), Phone: true}
	// New creates the localized starter files before the tester sets its locale.
	store := prefs.Store{Path: filepath.Join(cfg.ConfigDir, "prefs.json")}
	if err := store.Save(&prefs.Prefs{Language: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans"); a.closePlugins(); mobile.SetLook(mobile.Automatic) })
	mobile.SetLook(mobile.Material)
	tt := ui.NewTester(a.phoneView, width, height)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	return a, tt
}

func phoneTap(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	tt.Frame()
	r, ok := tt.Find(key)
	if !ok {
		t.Fatalf("missing %s", key)
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.FingerDown(pt)
	tt.FingerUp(pt)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
}

func TestPhoneNewDocument(t *testing.T) {
	a, tt := phoneTest(t, 360, 760)
	phoneTap(t, tt, "新建文档")
	if a.doc == nil || !isUntitled(a.doc.title()) {
		t.Fatal("new document did not open")
	}
	tt.Type("旅行计划")
	tt.Key(0, ui.KeyEnter)
	tt.Type("出发前")
	tt.Frame()
	phoneTap(t, tt, "任务列表")
	tt.Type("查天气")
	phoneTap(t, tt, "返回")
	raw, err := vault.Read(root(a), "旅行计划.md")
	if err != nil || !strings.Contains(raw, "- [ ] 出发前查天气") {
		t.Fatalf("saved %q, %v • doc %s", raw, err, a.doc.text())
	}
	phoneTap(t, tt, "搜索文档")
	tt.Type("查天气")
	tt.Frame()
	phoneTap(t, tt, "旅行计划")
	if _, ok := tt.Find("文档操作"); !ok {
		t.Fatal("result did not open")
	}
}

func TestPhoneSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for native phone views")
	a, tt := phoneTest(t, 393, 826)
	shot := func(name string) {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "android-"+name+".png"), tt)
	}
	shot("start")
	for _, rel := range []string{"写作/留一点空白.md", "待读清单.md", "周末徒步.md", "灵感收集.md"} {
		if err := vault.Write(root(a), rel, writingSample); err != nil {
			t.Fatal(err)
		}
	}
	sp := a.state.ActiveSpace()
	a.refreshTree()
	a.open("写作/留一点空白.md")
	sp.SetExpanded("写作", false)
	a.toggleFavorite(sp, "灵感收集.md")
	a.toggleFavorite(sp, "待读清单.md")
	a.togglePin(sp, "周末徒步.md")
	shot("home")
	phoneTap(t, tt, "留一点空白")
	shot("editor")
	phoneTap(t, tt, "文档操作")
	shot("actions")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	phoneTap(t, tt, "返回")
	tt.SetDark(true)
	tt.Resize(320, 664)
	shot("narrow-dark")
	phoneTap(t, tt, "搜索文档")
	tt.Type("留一点")
	shot("search")
}

func TestPhoneSpaceSwipeAndTheme(t *testing.T) {
	a, tt := phoneTest(t, 375, 760)
	first := a.state.ActiveSpace()
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, "新建空间")
	tt.Type("旅途")
	phoneTap(t, tt, "创建")
	sp := a.state.ActiveSpace()
	if sp == first || sp.Name != "旅途" || len(a.state.Spaces) != 2 {
		t.Fatalf("space not created: %v", tt.Texts())
	}
	// Swipe right to go back to the first space.
	swipe := func(start, end float32) {
		tt.FingerDown(ui.Point{X: start, Y: 153})
		for i := 1; i <= 8; i++ {
			tt.FingerMove(ui.Point{X: start + (end-start)*float32(i)/8, Y: 154})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: end, Y: 154})
		tt.Advance(time.Second)
		tt.Frame()
	}
	swipe(44, 336)
	if a.state.ActiveSpace() != first {
		t.Fatal("swiping right did not select first space")
	}
	swipe(315, 40)
	if a.state.ActiveSpace() != sp {
		t.Fatal("swiping left did not return to second space")
	}
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, first.Name)
	if a.state.ActiveSpace() != first {
		t.Fatal("space switcher did not switch")
	}
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "下一页预设颜色")
	phoneTap(t, tt, "将空间颜色设为 Brand pairs 3")
	phoneTap(t, tt, "深色")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	state, err := a.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	th := state.ActiveSpace().Theme
	if !a.paperDark || th.Appearance != "dark" || !slices.Equal(th.Colors, space.PresetPages[1].Swatches[2]) {
		t.Fatalf("theme not saved or displayed: %+v", th)
	}
}

func TestPhoneLongPressAndPin(t *testing.T) {
	a, tt := phoneTest(t, 390, 810)
	d := a.doc
	r, ok := tt.Find(d.title())
	if !ok {
		t.Fatal("missing preview")
	}
	pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.FingerDown(pt)
	tt.Advance(650 * time.Millisecond)
	tt.FingerUp(pt)
	tt.Frame()
	tt.Advance(time.Second)
	phoneTap(t, tt, "添加到收藏")
	if !a.state.IsFavorite(d.space.ID, d.rel) || tt.HasText("返回") {
		t.Fatal("long press should only favorite the document")
	}
	phoneTap(t, tt, d.title())
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "置顶")
	if !d.space.IsPinned(d.rel) || a.state.IsFavorite(d.space.ID, d.rel) {
		t.Fatal("pin must remove the favorite")
	}
	phoneTap(t, tt, "锁定文档（只读）")
	if !a.doc.ed.ReadOnly {
		t.Fatal("not locked")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "解锁文档")
	if a.doc.ed.ReadOnly {
		t.Fatal("still locked")
	}
	tt.Key(0, ui.KeyBack)
	tt.Advance(time.Second)
	if !tt.HasText("搜索文档") {
		t.Fatal("back did not return to space")
	}
}

func TestPhoneInputAndSuspend(t *testing.T) {
	a, tt := phoneTest(t, 320, 670)
	tt.SetInsets(30, 0, 24, 0)
	phoneTap(t, tt, "新建文档")
	tt.Compose("zhong", 5)
	tt.SetInsets(30, 0, 280, 0)
	if !a.doc.ed.Composing() {
		t.Fatal("keyboard interrupted composition")
	}
	tt.Type("中文")
	tt.Key(0, ui.KeyEnter)
	tt.Type("自动保存")
	tt.Frame()
	tt.Advance(autosaveDelay + time.Second)
	tt.Frame()
	if s, err := vault.Read(root(a), "中文.md"); err != nil || !strings.Contains(s, "自动保存") {
		t.Fatalf("autosave: %q %v", s, err)
	}
	for _, key := range []string{"返回", "文档操作", "撤销", "加粗", "斜体", "无序列表", "任务列表", "锁定文档（只读）"} {
		r, ok := tt.Find(key)
		if !ok || r.Y < 30 || r.X < 0 || r.X+r.W > 320 || r.Y+r.H > 390 {
			t.Errorf("%s outside safe area: %v", key, r)
		}
	}
	tt.Type("与后台保存")
	if !a.savePhoneSession() {
		t.Fatal("suspend failed")
	}
	s, err := vault.Read(root(a), a.doc.rel)
	if err != nil || !strings.Contains(s, "自动保存与后台保存") {
		t.Fatalf("suspend: %q %v", s, err)
	}
}

func TestPhoneFoldersAndDaily(t *testing.T) {
	a, tt := phoneTest(t, 390, 824)
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "新建文件夹")
	tt.Type("旅行")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	phoneTap(t, tt, "在其中新建文档")
	if !strings.HasPrefix(a.doc.rel, "旅行/") {
		t.Fatalf("wrong folder %q", a.doc.rel)
	}
	phoneTap(t, tt, "返回")
	phoneTap(t, tt, "旅行")
	if a.state.ActiveSpace().IsExpanded("旅行") {
		t.Fatal("folder still expanded")
	}
	phoneTap(t, tt, "今日笔记")
	if todayRel, ok := a.dailyNotePath(a.state.ActiveSpace(), today()); !ok || a.doc.rel != todayRel || !tt.HasText("返回") {
		t.Fatal("daily note did not open")
	}
}

func phoneAddSpaces(t *testing.T, a *App, names ...string) {
	t.Helper()
	for _, name := range names {
		a.newSpaceForm()
		a.spaceForm.name = name
		a.spaceForm.theme = phoneTheme(len(a.state.Spaces))
		a.submitSpace()
		if a.state.ActiveSpace().Name != name {
			t.Fatal("failed to add", name)
		}
	}
	a.switchSpaceAt(0)
}

func TestPhoneSpaceProgress(t *testing.T) {
	a, tt := phoneTest(t, 390, 840)
	phoneAddSpaces(t, a, "旅行", "工作")
	tt.Advance(time.Second)
	tt.Frame()
	from := a.state.ActiveSpace()
	to := a.state.Spaces[1]
	start := ui.Point{X: 320, Y: 260}
	half := ui.Point{X: 125, Y: 260}
	tt.FingerDown(start)
	tt.FingerMove(half)
	tt.Advance(time.Second)
	tt.Frame()
	if math.Abs(a.pagerShown(a.now)-.5) > .02 || a.state.ActiveSpace() != from || a.pager.spring != nil {
		t.Fatalf("finger hold: width %v, offset %+v", a.pager.width, a.pager)
	}
	want := mixLooks(lookOf(space.ThemeOf(from), false), lookOf(space.ThemeOf(to), false), .5)
	if !looksEqual(a.look, want) {
		t.Fatalf("halfway look %+v, want %+v", a.look, want)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-mid-swipe.png"), tt)
	}
	tt.FingerMove(ui.Point{X: 300, Y: 260})
	tt.Advance(200 * time.Millisecond)
	tt.FingerUp(ui.Point{X: 300, Y: 260})
	tt.Advance(time.Second)
	if a.pager.moving() || a.state.ActiveSpace() != from {
		t.Fatal("reversing swipe should return home")
	}
	phoneTap(t, tt, "切换到 工作")
	tt.Advance(time.Second)
	if a.state.ActiveSpace().Name != "工作" {
		t.Fatal("direct tap did not jump")
	}
	tt.SetReduceMotion(true)
	tt.Frame()
	phoneTap(t, tt, "切换到 旅行")
	if a.pager.moving() || a.state.ActiveSpace() != to {
		t.Fatal("reduce motion did not settle immediately")
	}
}

func TestPhoneSpaceGestures(t *testing.T) {
	a, tt := phoneTest(t, 390, 824)
	phoneAddSpaces(t, a, "旅行", "工作")
	check := func(step string, index int) {
		t.Helper()
		tt.Advance(time.Second)
		tt.Frame()
		if a.activeIndex() != index || a.pager.moving() {
			t.Fatalf("%s: got index %d, pager %+v", step, a.activeIndex(), a.pager)
		}
	}
	check("initial position", 0)
	left, right := ui.Point{X: 40, Y: 350}, ui.Point{X: 350, Y: 350}
	tt.FingerDown(right)
	tt.FingerMove(left)
	tt.FingerCancel()
	check("system cancelled the swipe", 0)
	tt.FingerDown(left)
	tt.FingerMove(right)
	tt.Frame()
	if pos := a.pagerShown(a.now); pos >= 0 || pos < -.25 {
		t.Fatalf("expected resistance at first page, got %v", pos)
	}
	tt.FingerUp(right)
	check("release at edge", 0)
	// A fast flick moves just one page even before the halfway point.
	tt.FingerDown(right)
	for i := 1; i <= 4; i++ {
		tt.FingerMove(ui.Point{X: right.X - float32(i*20), Y: right.Y})
		tt.Advance(12 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: right.X - 80, Y: right.Y})
	check("short flick", 1)
	tt.Drag(right, left)
	check("desktop preview mouse drag", 2)
	tt.Scroll(left, -254, 2)
	if pos := a.pagerShown(a.now); pos >= 1.5 || pos <= 1 || a.activeIndex() != 2 {
		t.Fatalf("trackpad didn't follow gesture, got position %v", pos)
	}
	tt.Advance(swipeLift + time.Millisecond)
	tt.Frame()
	check("desktop preview trackpad", 1)
	tt.Scroll(left, 12, 300)
	check("vertical scroll", 1)
}

func TestPhoneLibraryThemeAndRecents(t *testing.T) {
	a, tt := phoneTest(t, 360, 728)
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "新建空间")
	tt.Type("旅途")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "深色")
	phoneTap(t, tt, "创建")
	if sp := a.state.ActiveSpace(); sp.Name != "旅途" || sp.Theme.Appearance != "dark" || a.library.open {
		t.Fatalf("library didn't create space with its theme: %s, %+v", sp.Name, sp.Theme)
	}
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "上一个空间")
	phoneTap(t, tt, "编辑主题")
	phoneTap(t, tt, "浅色")
	phoneTap(t, tt, "完成")
	if a.activeIndex() != 0 || a.state.ActiveSpace().Theme.Appearance != "light" || a.state.Spaces[1].Theme.Appearance != "dark" {
		t.Fatal("theme was applied to the wrong space")
	}
	phoneTap(t, tt, "灵感收集")
	phoneTap(t, tt, "返回")
	phoneTap(t, tt, "继续写作")
	phoneTap(t, tt, "灵感收集")
	if a.doc == nil || a.doc.title() != "灵感收集" || !tt.HasText("返回") {
		t.Fatalf("recent card didn't resume the document: %v", tt.Texts())
	}
}

func TestPhoneDarkSpaceWithLightSystem(t *testing.T) {
	a, tt := phoneTest(t, 390, 840)
	tt.SetInsets(24, 0, 48, 0)
	phoneAddSpaces(t, a, "夜读")
	night := a.state.Spaces[1]
	theme := space.ThemeOf(night)
	theme.Appearance = "dark"
	night.SetTheme(theme)
	tt.Advance(time.Second)
	phoneTap(t, tt, "切换到 夜读")
	tt.Advance(time.Second)
	tt.Frame()
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-dark-space.png"), tt)
	}
	img := tt.Image()
	for _, y := range []int{3, 836} {
		if px := img.RGBAAt(10, y); px.R > 100 || px.G > 100 || px.B > 100 {
			t.Errorf("space stopped before the system bar at y=%d: %v", y, px)
		}
	}
	// The + is drawn in the dock's text color. A light system must not
	// leave dark controls against the newly selected dark space.
	r, ok := tt.Find("新建文档")
	if !ok || r.Y+r.H > 840-48 {
		t.Fatal("missing or obscured add button", r)
	}
	var bright uint8
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			bright = max(bright, img.RGBAAt(x, y).R)
		}
	}
	if bright < 150 {
		t.Fatal("dark dock failed to switch ink", bright)
	}
}

func TestPhoneLibraryOverview(t *testing.T) {
	a, tt := phoneTest(t, 390, 640)
	phoneAddSpaces(t, a, "旅行", "工作")
	tt.Advance(time.Second)
	for _, name := range "ABCDEFGHIJKLMNO" {
		rel := string(name) + ".md"
		if err := vault.Write(root(a), rel, "# "+rel); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTree()
	first := a.state.ActiveSpace()
	a.togglePin(first, "D.md")
	phoneTap(t, tt, "资料库")
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		return r
	}
	header, row := bounds(first.Name), bounds("C")
	if bounds("D").Y >= bounds("A").Y || row.Y >= bounds("空间").Y {
		t.Fatalf("expected pinned documents first, then all files: %v", tt.Texts())
	}
	swipe := func(from, to ui.Point) {
		tt.FingerDown(from)
		for i := 1; i <= 8; i++ {
			f := float32(i) / 8
			tt.FingerMove(ui.Point{X: from.X + (to.X-from.X)*f, Y: from.Y + (to.Y-from.Y)*f})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(to)
		tt.Advance(time.Second)
		tt.Frame()
	}
	swipe(row.Center(), ui.Point{X: row.Center().X - 3, Y: 180})
	if bounds("C").Y >= row.Y || bounds(first.Name) != header || !a.library.open {
		t.Fatal("scrolling the file list should leave the header in place")
	}
	check := func(name string) {
		t.Helper()
		r := bounds(name)
		if r.X < 0 || r.X+r.W > 390 || !a.library.open || a.state.ActiveSpace() != first {
			t.Fatalf("expected to preview %q without opening it, header %v, active %s", name, r, a.state.ActiveSpace().Name)
		}
	}
	left, right := ui.Point{X: 55, Y: 215}, ui.Point{X: 310, Y: 212}
	swipe(right, left)
	check("旅行")
	swipe(right, left)
	check("工作")
	swipe(right, left)
	check("工作")
	swipe(left, right)
	check("旅行")
	phoneTap(t, tt, "卡片")
	phoneTap(t, tt, "空间")
	check("旅行")
	phoneTap(t, tt, "旅行")
	if a.library.open || a.activeIndex() != 1 {
		t.Fatal("tapping the preview header should open that space")
	}
}

func TestPhoneLibraryTabs(t *testing.T) {
	a, tt := phoneTest(t, 320, 670)
	tt.SetInsets(24, 0, 24, 0)
	phoneTap(t, tt, "资料库")
	tab := func(idx libraryPage) ui.Rect {
		t.Helper()
		b, ok := tt.Find(libraryPages[idx].title)
		if !ok || b.H < 48 || b.W < 48 {
			t.Fatalf("bad touch target %d: %v", idx, b)
		}
		return b
	}
	check := func(want libraryPage) {
		t.Helper()
		tt.Frame()
		if a.library.page != want || !a.library.open {
			t.Fatalf("library on %v, want %v", a.library.page, want)
		}
		for _, pg := range libraryPages {
			if tt.Checked(pg.title) != (pg.page == want) {
				t.Fatalf("incorrect selection on %q, page %v", pg.title, want)
			}
		}
	}
	start, end := tab(libSpaces).Center(), tab(libTrash).Center()
	tt.FingerDown(start)
	tt.FingerMove(tab(libCards).Center())
	tt.FingerMove(tab(libPlugins).Center())
	check(libSpaces)
	tt.FingerMove(end)
	tt.FingerUp(end)
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerCancel()
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerUp(ui.Point{X: start.X, Y: start.Y - 80})
	check(libTrash)
	tt.FingerDown(end)
	tt.FingerMove(start)
	tt.FingerUp(start)
	check(libSpaces)
	for i, page := range []libraryPage{libPlugins, libCards, libTrash, libSpaces, libTrash, libCards} {
		r := tab(page)
		if r.W != tab(libSpaces).W || r.Y != tab(libSpaces).Y {
			t.Fatalf("uneven tab %v: %v", page, r)
		}
		pt := ui.Point{X: r.Center().X, Y: r.Y + 12 + float32(i%2)*34}
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		check(page)
	}
	phoneTap(t, tt, "全部空间")
	if !a.cardUI.allSpaces || !tt.Checked("全部空间") {
		t.Fatal("card scope did not change")
	}
	phoneTap(t, tt, "搜索卡片")
	tt.SetInsets(24, 0, 280, 0)
	tt.Frame()
	if r := tab(libTrash); r.Y+r.H > 390 {
		t.Fatal("keyboard overlaps library tabs", r)
	}
	if r, ok := tt.Find("还没有知识卡片"); !ok || r.Y+r.H > tab(libCards).Y {
		t.Fatal("empty state overlaps library tabs", r)
	}
	phoneTap(t, tt, "空间")
	check(libSpaces)
	tt.SetInsets(24, 0, 24, 0)
	tt.Resize(670, 320)
	tt.Frame()
	if r := tab(libSpaces); r.Y+r.H > 296 {
		t.Fatal("landscape tabs outside safe area", r)
	}
	if err := tt.Focus("空间"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	check(libCards)
	tt.Key(0, ui.KeyEnd)
	check(libTrash)
	tt.Key(0, ui.KeyHome)
	check(libSpaces)
}

func TestPhoneLibraryManySpaces(t *testing.T) {
	a, tt := phoneTest(t, 320, 665)
	phoneAddSpaces(t, a, "旅行", "工作", "写作", "阅读", "运动", "美食", "日记", "摄影", "生活")
	tt.SetDark(true)
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	phoneTap(t, tt, "资料库")
	for range 9 {
		tt.Key(ui.Alt, ui.KeyRight)
		tt.Frame()
	}
	if !tt.HasText("10 / 10") || a.activeIndex() != 0 {
		t.Fatalf("expected the last preview, got %v", tt.Texts())
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	tt.Frame()
	if r, ok := tt.Find("摄影"); !ok || r.X < 0 || r.X+r.W > 320 || !tt.HasText("9 / 10") {
		t.Fatal("reduced motion should show the previous space immediately", r)
	}
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-library-dark.png"), tt)
	}
}

func TestPhoneThemePad(t *testing.T) {
	a, tt := phoneTest(t, 320, 665)
	original := space.ThemeOf(a.state.ActiveSpace())
	phoneTap(t, tt, "空间主题")
	phoneTap(t, tt, "减少颜色")
	if len(a.spaceForm.theme.Colors) != 2 {
		t.Fatalf("colors: %+v", a.spaceForm.theme)
	}
	phoneTap(t, tt, "增加颜色")
	touch := func(label string, x, y float32) {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 320 || r.Y+r.H > 665 {
			t.Fatalf("%s out of bounds %v", label, r)
		}
		point := ui.Point{X: r.X + r.W*x, Y: r.Y + r.H*y}
		tt.FingerDown(ui.Point{X: r.X + r.W*.5, Y: r.Y + r.H*.5})
		tt.FingerMove(point)
		tt.FingerUp(point)
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}
	touch("空间颜色", .84, .45)
	touch("强度", .3, .5)
	touch("颗粒", .5, .9)
	th := a.spaceForm.theme
	if len(th.Colors) != 3 || slices.Equal(th.Colors, original.Colors) || math.Abs(th.Intensity-.3) > .06 || math.Abs(th.Noise-.5) > .03 {
		t.Fatalf("pad: %+v", th)
	}
	phoneTap(t, tt, "随时间流转")
	if !a.spaceForm.theme.IsTimeGradient() {
		t.Fatal("sun cycle unavailable")
	}
	phoneTap(t, tt, "取消")
	if !slices.Equal(original.Colors, space.ThemeOf(a.state.ActiveSpace()).Colors) || a.spaceForm.open {
		t.Fatal("cancel persisted")
	}
}

func TestPhoneLibrary(t *testing.T) {
	a, tt := phoneTest(t, 375, 812)
	phoneTap(t, tt, "资料库")
	if !a.library.open {
		t.Fatal("library did not open")
	}
	for _, tab := range libraryPages {
		if _, ok := tt.Find(tab.title); !ok {
			t.Fatalf("missing %s", tab.title)
		}
	}
	phoneTap(t, tt, "卡片")
	phoneTap(t, tt, "新建卡片")
	tt.Type("捕捉灵感")
	if err := tt.Click("内容"); err != nil {
		t.Fatal(err)
	}
	tt.Type("有风的下午")
	phoneTap(t, tt, "保存")
	if !tt.HasText("有风的下午") {
		t.Fatalf("card was not saved: %v", tt.Texts())
	}
	phoneTap(t, tt, "插件")
	if _, ok := tt.Find("搜索插件"); !ok {
		t.Fatal("plugin library missing")
	}
	phoneTap(t, tt, "最近删除")
	if !tt.HasText("这里什么都没有") {
		t.Fatal(tt.Texts())
	}
	phoneTap(t, tt, "关闭资料库")
	phoneTap(t, tt, "资料库")
	if a.library.page != libTrash {
		t.Fatal("last tab not kept")
	}
	phoneTap(t, tt, "空间")
	phoneTap(t, tt, "灵感收集")
	if a.library.open || a.doc.title() != "灵感收集" {
		t.Fatal("document did not open from library")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "移到最近删除")
	phoneTap(t, tt, "移到最近删除")
	tt.Advance(time.Second)
	if _, err := vault.Read(root(a), "灵感收集.md"); !os.IsNotExist(err) {
		t.Fatalf("expected trashed file, got %v %v", err, tt.Texts())
	}
	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "最近删除")
	phoneTap(t, tt, "恢复 灵感收集.md")
	if _, err := vault.Read(root(a), "灵感收集.md"); err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
}

func TestPhonePluginInstallScroll(t *testing.T) {
	a, tt := phoneTest(t, 360, 760)
	openCloudSyncInstallConfirm(t, a, tt)
	tt.Resize(320, 390)
	settle(tt)

	// On a short screen the actions are below the list of permissions.
	tt.FingerDown(ui.Point{X: 160, Y: 276})
	tt.FingerMove(ui.Point{X: 160, Y: 250})
	tt.FingerMove(ui.Point{X: 160, Y: 80})
	tt.FingerUp(ui.Point{X: 160, Y: 80})
	settle(tt)
	if r, ok := tt.Find("下载并安装"); !ok || r.X < 0 || r.X+r.W > 320 || r.Y < 0 || r.Y+r.H > 390 {
		t.Fatalf("install button outside the phone screen after scrolling: %+v", r)
	}
	phoneTap(t, tt, "取消")
	if a.pluginsUI.install.open || len(a.installed) != 0 {
		t.Fatal("cancel did not dismiss the confirmation without installing the plugin")
	}
}

func TestPhoneLibrarySnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT for the library and color editor")
	a, tt := phoneTest(t, 393, 826)
	shot := func(name string) {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "android-"+name+".png"), tt)
	}
	phoneAddSpaces(t, a, "旅行", "工作")
	shot("multi")
	phoneTap(t, tt, "资料库")
	shot("library")
	phoneTap(t, tt, "下一个空间")
	shot("library-next")
	phoneTap(t, tt, "卡片")
	shot("cards")
	tt.Resize(320, 670)
	tt.SetInsets(24, 0, 280, 0)
	shot("cards-keyboard")
	tt.SetInsets(0, 0, 0, 0)
	tt.Resize(393, 826)
	phoneTap(t, tt, "插件")
	shot("plugins")
	phoneTap(t, tt, "最近删除")
	shot("trash")
	phoneTap(t, tt, "关闭资料库")
	phoneTap(t, tt, "空间主题")
	shot("theme")
	phoneTap(t, tt, "深色")
	shot("theme-dark")
	phoneTap(t, tt, "完成")
	phoneTap(t, tt, "继续写作")
	shot("recent")
	phoneTap(t, tt, "关闭")
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "更改空间图标")
	shot("icons")
}

func TestPhoneToolsAndSource(t *testing.T) {
	a, tt := phoneTest(t, 360, 790)
	phoneTap(t, tt, "新建文档")
	tt.Type("芦苇")
	tt.Key(0, ui.KeyEnter)
	tt.Type("水边")
	tt.Frame()
	phoneTap(t, tt, "更多快捷工具")
	if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
		savePNG(t, filepath.Join(dir, "android-format.png"), tt)
	}
	phoneTap(t, tt, "插入表格")
	if !strings.Contains(a.doc.text(), "|") {
		t.Fatalf("missing table: %s", a.doc.text())
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "源码")
	if !a.doc.source {
		t.Fatal("source did not open")
	}
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "富文本")
	if a.doc.source || !strings.Contains(a.doc.text(), "水边") {
		t.Fatal("did not return from source")
	}
}

func TestPhoneOtherDocumentTypes(t *testing.T) {
	for _, label := range []string{"新建白板", "新建数据库"} {
		t.Run(label, func(t *testing.T) {
			a, tt := phoneTest(t, 390, 820)
			phoneTap(t, tt, "空间菜单")
			phoneTap(t, tt, label)
			if a.doc == nil || (!a.doc.isDatabase() && !a.doc.isWhiteboard()) || !tt.HasText("返回") {
				t.Fatalf("did not open document %v", tt.Texts())
			}
			if dir := os.Getenv("ARCMD_SNAPSHOT"); dir != "" {
				savePNG(t, filepath.Join(dir, "android-"+label+".png"), tt)
			}
			phoneTap(t, tt, "返回")
			if !tt.HasText("空间菜单") {
				t.Fatal("did not return home")
			}
		})
	}
}

func TestPhoneFormatNoBlankAndCenteredTitle(t *testing.T) {
	_, tt := phoneTest(t, 393, 826)
	phoneTap(t, tt, "灵感收集")
	if r, ok := tt.Find("灵感收集"); !ok {
		t.Fatal("missing editor title")
	} else if math.Abs(float64(r.Center().X)-393.0/2.0) > 2 {
		t.Fatalf("title not centered: centerX=%v, want ~196.5", r.Center().X)
	}
	phoneTap(t, tt, "更多快捷工具")
	if _, ok := tt.Find("可重复添加，用竖线给工具分组"); ok {
		t.Fatal("separator button should not appear in expanded format bar")
	}
	if !tt.HasText("表格") || !tt.HasText("代码块") {
		t.Fatalf("missing tool labels in expanded format bar: %v", tt.Texts())
	}
}

func TestPhoneSheetDetentsAndUnsavedBounds(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "搜索文档")
	tallClose, ok := tt.Find("关闭")
	if !ok {
		t.Fatal("missing close button on tall search sheet")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)

	phoneTap(t, tt, a.doc.title())
	phoneTap(t, tt, "文档操作")
	compactClose, ok := tt.Find("关闭")
	if !ok {
		t.Fatal("missing close button on compact actions sheet")
	}
	if compactClose.Y <= tallClose.Y+100 {
		t.Fatalf("expected compact sheet (%v) to open notably lower than tall sheet (%v)", compactClose.Y, tallClose.Y)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)

	tt.Resize(320, 670)
	a.unsaved = unsavedPrompt{open: true, docs: []*document{a.doc}}
	a.modelChanged()
	tt.Frame()
	for _, label := range []string{"不保存", "取消", "保存"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q in unsaved prompt", label)
		}
		if r.X < 0 || r.X+r.W > 320 || r.Y < 0 || r.Y+r.H > 670 {
			t.Fatalf("%q overflows 320x670 screen: %+v", label, r)
		}
	}
}

func TestPhoneEdgeSwipeBack(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, a.doc.title())
	if !tt.HasText("返回") {
		t.Fatal("did not enter editor")
	}
	drag := func(fromX, toX, y float32) {
		tt.FingerDown(ui.Point{X: fromX, Y: y})
		for i := 1; i <= 6; i++ {
			tt.FingerMove(ui.Point{X: fromX + (toX-fromX)*float32(i)/6, Y: y})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: toX, Y: y})
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
	}
	// Swiping from the middle of the page must not dismiss the editor.
	drag(140, 300, 320)
	if !tt.HasText("返回") {
		t.Fatal("middle swipe unexpectedly dismissed editor")
	}
	// Swiping from the left edge returns home.
	drag(12, 240, 320)
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe did not return home: %v", tt.Texts())
	}
}

func TestPhoneTrashSwipeActions(t *testing.T) {
	_, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "灵感收集")
	phoneTap(t, tt, "文档操作")
	phoneTap(t, tt, "移到最近删除")
	phoneTap(t, tt, "移到最近删除")
	tt.Advance(500 * time.Millisecond)

	phoneTap(t, tt, "资料库")
	phoneTap(t, tt, "最近删除")
	swipeOpen := func() {
		r, ok := tt.Find("恢复 灵感收集.md")
		if !ok {
			t.Fatalf("missing trash row restore button: %v", tt.Texts())
		}
		y := r.Center().Y
		tt.FingerDown(ui.Point{X: 330, Y: y})
		for i := 1; i <= 6; i++ {
			tt.FingerMove(ui.Point{X: 330 - float32(i)*35, Y: y})
			tt.Advance(16 * time.Millisecond)
		}
		tt.FingerUp(ui.Point{X: 120, Y: y})
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
	}

	// Swiping open and tapping the row body must close the swipe menu instead of restoring.
	swipeOpen()
	rowTitle, ok := tt.Find("灵感收集")
	if !ok {
		t.Fatalf("missing trash row title: %v", tt.Texts())
	}
	tt.FingerDown(rowTitle.Center())
	tt.FingerUp(rowTitle.Center())
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if _, stillInTrash := tt.Find("恢复 灵感收集.md"); !stillInTrash {
		t.Fatalf("tapping row body while swipe actions were open unexpectedly restored item: %v", tt.Texts())
	}

	swipeOpen()
	phoneTap(t, tt, "移除")
	tt.Advance(500 * time.Millisecond)
	if !tt.HasText("这里什么都没有") {
		t.Fatalf("expected item to be forgotten from trash: %v", tt.Texts())
	}
}

func TestPhoneWideLandscapeEdgeSwipeAndBottomLeftUndo(t *testing.T) {
	// 1. Width > 740 centers phone-document; left-edge swipe on paper must still return home.
	a, tt := phoneTest(t, 844, 390)
	phoneTap(t, tt, a.doc.title())
	paper, ok := tt.Find("文档")
	if !ok {
		t.Fatalf("missing document surface: %v", tt.Texts())
	}
	if paper.X < 40 {
		t.Fatalf("expected document surface to be horizontally centered on 844px screen, got X=%v", paper.X)
	}
	y := paper.Center().Y
	fromX, toX := paper.X+2, paper.X+280
	tt.FingerDown(ui.Point{X: fromX, Y: y})
	for i := 1; i <= 6; i++ {
		tt.FingerMove(ui.Point{X: fromX + (toX-fromX)*float32(i)/6, Y: y})
		tt.Advance(16 * time.Millisecond)
	}
	tt.FingerUp(ui.Point{X: toX, Y: y})
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("空间菜单") {
		t.Fatalf("left-edge swipe on centered wide screen did not return home: %v", tt.Texts())
	}

	// 2. Narrow screen: left-edge swipe strip must not block tapping the bottom-left undo button.
	tt.Resize(320, 670)
	tt.Frame()
	phoneTap(t, tt, a.doc.title())
	before := a.doc.text()
	a.doc.ed.Focus()
	tt.Frame()
	tt.Type("edit-marker")
	tt.Frame()
	if a.doc.text() == before {
		t.Fatal("failed to insert text for undo test")
	}
	undoBtn, ok := tt.Find("撤销")
	if !ok {
		t.Fatalf("missing bottom undo button: %v", tt.Texts())
	}
	tapPt := ui.Point{X: undoBtn.X + 4, Y: undoBtn.Center().Y}
	tt.FingerDown(tapPt)
	tt.FingerUp(tapPt)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if a.doc.text() != before {
		t.Fatalf("bottom-left undo tap was blocked (text=%q, want=%q)", a.doc.text(), before)
	}
}

func TestPhoneCompactToTallSheetSwitchAndCleanup(t *testing.T) {
	a, tt := phoneTest(t, 390, 820)
	phoneTap(t, tt, "空间菜单")
	phoneTap(t, tt, "更改空间图标")
	if !a.spaceForm.open || a.spaceForm.edit != "icon" {
		t.Fatalf("expected spaceForm icon editor to be open, got %+v", a.spaceForm)
	}
	if !tt.HasText("表情符号") {
		t.Fatalf("expected icon picker sheet content, got %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if a.spaceForm.open {
		t.Fatal("expected spaceForm to be canceled when tall icon sheet closes")
	}
}
