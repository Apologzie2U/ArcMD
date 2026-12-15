package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode"
	"unsafe"
	"weak"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/search"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/Ciao1019/ArcMD/internal/templates"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/Ciao1019/ArcMD/internal/whiteboard"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSpaceHomeNavigationAndBack(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	tt.Frame()

	if a.doc == nil || a.doc.rel != "Welcome.md" {
		t.Fatalf("expected Welcome.md open initially, got %+v", a.doc)
	}

	// Click toolbar Space Desk button to leave document and view Space Desk.
	if err := tt.Click("空间书桌"); err != nil {
		t.Fatalf("click Space Desk toolbar button: %v", err)
	}
	tt.Frame()

	if a.doc != nil {
		t.Fatalf("expected a.doc == nil on Space Desk, got %+v", a.doc)
	}
	for _, want := range []string{"最近编辑", "文件夹近况", "记一笔"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q on Space Desk: %v", want, tt.Texts())
		}
	}
	if tt.HasText("文档更新日历") {
		t.Fatalf("footprint calendar should be collapsed by default: %v", tt.Texts())
	}

	// Clicking Back returns to Welcome.md.
	if err := tt.Click("后退"); err != nil {
		t.Fatalf("click Back: %v", err)
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Welcome.md" {
		t.Fatalf("expected Back to restore Welcome.md, got %+v", a.doc)
	}

	// Shortcut returns to Space Desk.
	tt.Key(ctrlCmd(), ui.KeyH)
	tt.Frame()
	if a.doc != nil {
		t.Fatalf("expected shortcut to open Space Desk, got %+v", a.doc)
	}

	// Recent Documents section has a Welcome card, separate from sidebar favorites.
	heading, _ := tt.Find("最近编辑")
	var matches []ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "Welcome" && node.Bounds.Y > heading.Y {
			matches = append(matches, node.Bounds)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected one Welcome card under 最近编辑, got %v", matches)
	}
	card := matches[0]
	tt.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	tt.Frame()
	if a.doc == nil || a.doc.rel != "Welcome.md" {
		t.Fatal("home doc pill did not open Welcome.md")
	}
}

func TestSpaceHomeActionMorphLifecycle(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	a.openSpaceHome()
	tt.Frame()

	// 1. Expand FAB -> Menu.
	if err := tt.Click("记一笔"); err != nil {
		t.Fatalf("click FAB: %v", err)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"新建与速记", "随手速记", "新建文档", "新建白板", "问问空间"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in ActionMorph menu: %v", want, tt.Texts())
		}
	}

	// 2. Select Quick Note -> Composer.
	if err := tt.Click("随手速记"); err != nil {
		t.Fatalf("click Quick Note: %v", err)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()

	// Empty submit triggers inline validation without closing.
	if err := tt.Click("记下"); err != nil {
		t.Fatalf("click empty Save: %v", err)
	}
	tt.Frame()
	if !tt.HasText("先写下一句内容再保存") {
		t.Fatalf("expected empty validation hint, got: %v", tt.Texts())
	}

	// Type draft, navigate Back to Menu, and verify draft persists when re-entering.
	const noteLine = "把空间书桌的四个面压进同一块弹簧容器里。"
	tt.Type(noteLine)
	tt.Frame()

	if err := tt.Click("返回动作菜单"); err != nil {
		t.Fatalf("click Back to actions: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.home.morphView != homeMorphMenu {
		t.Fatalf("expected menu state, got %v", a.home.morphView)
	}

	if err := tt.Click("随手速记"); err != nil {
		t.Fatalf("re-open Quick Note: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !strings.Contains(a.session(a.state.ActiveSpace().ID).morphDrafts[homeActNote].text, noteLine) {
		t.Fatalf("expected draft preserved, got %q", a.session(a.state.ActiveSpace().ID).morphDrafts[homeActNote].text)
	}

	// Shift+Enter inserts a newline, and Enter while IME composing does not submit.
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	tt.Frame()
	spID := a.state.ActiveSpace().ID
	if a.home.morphView != homeMorphComposer || a.session(spID).morphDrafts[homeActNote].text != noteLine+"\n第二行" {
		t.Fatalf("Shift+Enter did not insert newline: view=%v draft=%q", a.home.morphView, a.session(spID).morphDrafts[homeActNote].text)
	}
	tt.Compose("ce", 2)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.home.morphView != homeMorphComposer {
		t.Fatalf("Enter while IME composing submitted Quick Note: view=%v", a.home.morphView)
	}
	tt.Type("测")

	// Submit Quick Note with bare Enter -> writes to today's daily note without leaving Space Desk.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.doc != nil {
		t.Fatalf("Quick Note must keep user on Space Desk, got %+v", a.doc)
	}
	if !tt.HasText("已记下") {
		t.Fatalf("expected success state '已记下', got: %v", tt.Texts())
	}

	dailyRel := templates.PathFor(today())
	saved, err := vault.Read(root(a), dailyRel)
	if err != nil {
		t.Fatalf("expected daily note %q created: %v", dailyRel, err)
	}
	if !strings.Contains(saved, noteLine+"\n第二行测") {
		t.Fatalf("daily note missing captured text: %q", saved)
	}

	// Advance past 1600ms reset -> folds back to resting FAB.
	tt.Advance(2 * time.Second)
	tt.Frame()
	if a.home.morphView != homeMorphFAB || !tt.HasText("记一笔") {
		t.Fatalf("expected morph surface reset to FAB, view=%v", a.home.morphView)
	}

	// 3. Create Markdown document via ActionMorph.
	if err := tt.Click("记一笔"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("新建文档"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Type("架构思考手稿")
	tt.Frame()
	if err := tt.Click("创建文稿"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := vault.Read(root(a), "架构思考手稿.md"); err != nil {
		t.Fatalf("expected 架构思考手稿.md created: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()

	// 4. Create Whiteboard via ActionMorph.
	if err := tt.Click("记一笔"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("新建白板"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Type("系统拓扑草图")
	tt.Frame()
	if err := tt.Click("创建白板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := vault.Read(root(a), "系统拓扑草图.excalidraw.svg"); err != nil {
		t.Fatalf("expected 系统拓扑草图.excalidraw.svg created: %v", err)
	}
	tt.Advance(2 * time.Second)
	tt.Frame()

	// 5. Ask Space opens Q&A panel with prefilled query.
	if err := tt.Click("记一笔"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("问问空间"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Type("最近写了哪些架构想法？")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.qa.open || !strings.Contains(a.qa.input, "最近写了哪些架构想法？") {
		t.Fatalf("expected QA panel open with prefilled input, open=%v input=%q", a.qa.open, a.qa.input)
	}
}

func TestSpaceHomeComposerChoiceSelectionUpdatesImmediately(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	a.openSpaceHome()
	tt.Frame()

	tt.Key(0, ui.KeyN)
	settle(tt)

	choiceChecked := func(name string) bool {
		t.Helper()
		info, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("missing composer choice %q", name)
		}
		return info.Checked
	}

	if !choiceChecked("今日笔记") || choiceChecked("灵感摘录") {
		t.Fatalf("expected initial choice 今日笔记 checked, got 今日笔记=%v 灵感摘录=%v", choiceChecked("今日笔记"), choiceChecked("灵感摘录"))
	}

	if err := tt.Click("灵感摘录"); err != nil {
		t.Fatalf("click 灵感摘录: %v", err)
	}
	tt.Frame()

	spID := a.state.ActiveSpace().ID
	if got := a.session(spID).morphDrafts[homeActNote].choice; got != 1 {
		t.Fatalf("expected draft.choice=1, got %d", got)
	}
	if choiceChecked("今日笔记") || !choiceChecked("灵感摘录") {
		t.Fatalf("choice checked state did not update immediately after click: 今日笔记=%v 灵感摘录=%v", choiceChecked("今日笔记"), choiceChecked("灵感摘录"))
	}

	tt.Type("灵光一现")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	saved, err := vault.Read(root(a), "灵感摘录.md")
	if err != nil {
		t.Fatalf("expected 灵感摘录.md created: %v", err)
	}
	if !strings.Contains(saved, "灵光一现") {
		t.Fatalf("expected captured text in 灵感摘录.md, got %q", saved)
	}
}

func TestSpaceHomeActionMorphMenuHighlightUpdatesOnHoverAndKeys(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	a.openSpaceHome()
	tt.Frame()

	if err := tt.Click("记一笔"); err != nil {
		t.Fatalf("click FAB: %v", err)
	}
	settle(tt)

	if a.home.morphView != homeMorphMenu || a.home.morphMenuIdx != 0 {
		t.Fatalf("expected menu open at idx=0, got view=%v idx=%d", a.home.morphView, a.home.morphMenuIdx)
	}

	labels := []string{"随手速记", "新建文档", "新建白板", "问问空间"}
	kbdLabels := []string{"N", "D", "B", "A"}
	rowRects := make([]ui.Rect, len(labels))
	kbdRects := make([]ui.Rect, len(kbdLabels))
	for i := range labels {
		r, ok := tt.Find(labels[i])
		if !ok {
			t.Fatalf("missing menu item %q", labels[i])
		}
		rowRects[i] = r
		kr, ok := tt.Find(kbdLabels[i])
		if !ok {
			t.Fatalf("missing menu shortcut badge %q", kbdLabels[i])
		}
		kbdRects[i] = kr
	}

	pillPt := func(i int) (int, int) {
		r := rowRects[i]
		// Top 4px margin is clear of the 34px-tall centered icon, text, and badge.
		return int(r.X + r.W/2), int(r.Y + 4)
	}
	kbdPt := func(i int) (int, int) {
		kr := kbdRects[i]
		// Left 7px padding inside the badge box is clear of the shortcut glyph.
		return int(kr.X - 3), int(kr.Y + kr.H/2)
	}

	img0 := tt.Image()
	row0Active := img0.RGBAAt(pillPt(0))
	row1Idle := img0.RGBAAt(pillPt(1))
	row2Idle := img0.RGBAAt(pillPt(2))
	row3Idle := img0.RGBAAt(pillPt(3))
	kbd0Active := img0.RGBAAt(kbdPt(0))
	kbd1Idle := img0.RGBAAt(kbdPt(1))
	kbd2Idle := img0.RGBAAt(kbdPt(2))
	kbd3Idle := img0.RGBAAt(kbdPt(3))

	// Hovering row 1 updates the local highlight and repaints immediately
	// without triggering a global modelChanged() broadcast.
	revBefore := a.modelRevision.Peek()
	tt.MoveTo(rowRects[1].Center())
	if a.home.morphMenuIdx != 1 {
		t.Fatalf("expected hover to set morphMenuIdx=1, got %d", a.home.morphMenuIdx)
	}
	if a.modelRevision.Peek() != revBefore {
		t.Fatalf("expected hover not to bump global modelRevision (%d -> %d)", revBefore, a.modelRevision.Peek())
	}

	tt.Advance(24 * time.Millisecond)
	imgMid := tt.Image()
	if got := imgMid.RGBAAt(pillPt(0)); got == row0Active {
		t.Fatalf("expected pill to start leaving row 0 within 24ms without external redraw (pixel stayed %+v)", got)
	}
	if got := imgMid.RGBAAt(kbdPt(0)); got == kbd0Active {
		t.Fatalf("expected row 0 shortcut badge to deactivate immediately on hover (pixel stayed %+v)", got)
	}
	if got := imgMid.RGBAAt(kbdPt(1)); got == kbd1Idle {
		t.Fatalf("expected row 1 shortcut badge to activate immediately on hover (pixel stayed %+v)", got)
	}

	settle(tt)
	img1 := tt.Image()
	row0Idle := img1.RGBAAt(pillPt(0))
	row1Active := img1.RGBAAt(pillPt(1))
	kbd0Idle := img1.RGBAAt(kbdPt(0))
	kbd1Active := img1.RGBAAt(kbdPt(1))
	if row0Idle == row0Active {
		t.Fatalf("expected row 0 pill background to clear after hover to row 1 (%+v)", row0Idle)
	}
	if row1Active == row1Idle {
		t.Fatalf("expected row 1 pill background to highlight after hover (%+v)", row1Active)
	}
	if kbd0Idle == kbd0Active || kbd1Active == kbd1Idle {
		t.Fatalf("expected shortcut badge swap on hover: kbd0 %+v->%+v, kbd1 %+v->%+v", kbd0Active, kbd0Idle, kbd1Idle, kbd1Active)
	}

	// Keyboard navigation updates both highlight pill and shortcut badges.
	tt.Key(0, ui.KeyDown)
	settle(tt)
	if a.home.morphMenuIdx != 2 {
		t.Fatalf("expected KeyDown to move to idx=2, got %d", a.home.morphMenuIdx)
	}
	img2 := tt.Image()
	if got := img2.RGBAAt(pillPt(1)); got != row1Idle {
		t.Fatalf("expected row 1 pill cleared on KeyDown, got %+v want %+v", got, row1Idle)
	}
	if got := img2.RGBAAt(pillPt(2)); got == row2Idle {
		t.Fatalf("expected row 2 pill highlighted on KeyDown, stayed %+v", got)
	}
	if got := img2.RGBAAt(kbdPt(1)); got != kbd1Idle {
		t.Fatalf("expected row 1 badge deactivated on KeyDown, got %+v want %+v", got, kbd1Idle)
	}
	if got := img2.RGBAAt(kbdPt(2)); got == kbd2Idle {
		t.Fatalf("expected row 2 badge activated on KeyDown, stayed %+v", got)
	}

	tt.Key(0, ui.KeyEnd)
	settle(tt)
	if a.home.morphMenuIdx != 3 {
		t.Fatalf("expected KeyEnd to move to idx=3, got %d", a.home.morphMenuIdx)
	}
	img3 := tt.Image()
	if got := img3.RGBAAt(pillPt(2)); got != row2Idle {
		t.Fatalf("expected row 2 pill cleared on KeyEnd, got %+v want %+v", got, row2Idle)
	}
	if got := img3.RGBAAt(pillPt(3)); got == row3Idle {
		t.Fatalf("expected row 3 pill highlighted on KeyEnd, stayed %+v", got)
	}
	if got := img3.RGBAAt(kbdPt(3)); got == kbd3Idle {
		t.Fatalf("expected row 3 badge activated on KeyEnd, stayed %+v", got)
	}

	tt.Key(0, ui.KeyHome)
	settle(tt)
	if a.home.morphMenuIdx != 0 {
		t.Fatalf("expected KeyHome to move to idx=0, got %d", a.home.morphMenuIdx)
	}
	imgHome := tt.Image()
	if got := imgHome.RGBAAt(pillPt(0)); got != row0Active {
		t.Fatalf("expected row 0 pill restored on KeyHome, got %+v want %+v", got, row0Active)
	}
	if got := imgHome.RGBAAt(pillPt(3)); got != row3Idle {
		t.Fatalf("expected row 3 pill cleared on KeyHome, got %+v want %+v", got, row3Idle)
	}
	if got := imgHome.RGBAAt(kbdPt(0)); got != kbd0Active {
		t.Fatalf("expected row 0 badge restored on KeyHome, got %+v want %+v", got, kbd0Active)
	}
	if got := imgHome.RGBAAt(kbdPt(3)); got != kbd3Idle {
		t.Fatalf("expected row 3 badge cleared on KeyHome, got %+v want %+v", got, kbd3Idle)
	}
}

func TestSpaceHomeRhythmUnlinkedAndEnglish(t *testing.T) {
	a, tt := newTestApp(t)
	t.Cleanup(func() { i18n.SetLanguage("zh-Hans") })
	tt.Resize(1360, 860)

	// Add a doc with an uncreated wikilink and a tag using ASCII identifiers so
	// English-mode check can assert zero Chinese UI characters remain.
	if err := vault.Write(root(a), "Notes.md", "# Notes\n\nExploring [[ConceptCard]] with #design tag.\n"); err != nil {
		t.Fatal(err)
	}
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	a.openSpaceHome()
	tt.Frame()

	// Footprint heatmap is collapsed by default; expand via the header pulse toggle.
	if a.home.footprintOpen {
		t.Fatal("expected footprint collapsed by default")
	}
	if err := tt.Click("写作足迹"); err != nil {
		t.Fatalf("click footprint toggle: %v", err)
	}
	settle(tt)
	if !a.home.footprintOpen || !tt.HasText("少") || !tt.HasText("多") {
		t.Fatalf("expected expanded footprint heatmap calendar legend, open=%v texts=%v", a.home.footprintOpen, tt.Texts())
	}
	calendar, ok := tt.Find("文档更新日历")
	if !ok {
		t.Fatal("missing calendar")
	}
	cx, cy := calendar.X+26, calendar.Y+calendar.H-5
	tt.MoveTo(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if a.home.hoverCalIdx != 6 {
		t.Fatalf("hovering Saturday in the first week selected %d", a.home.hoverCalIdx)
	}
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if a.home.selectedDay.IsZero() {
		t.Fatal("clicking heatmap cell did not select day")
	}
	if err := tt.Click("取消选中日期"); err != nil {
		t.Fatalf("clear selected day: %v", err)
	}
	tt.Frame()
	if !a.home.selectedDay.IsZero() {
		t.Fatal("clear-day chip did not clear selectedDay")
	}

	// Escape collapses the expanded footprint cleanly.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.home.footprintOpen || a.home.footprintShown {
		t.Fatalf("expected Escape to collapse footprint, open=%v shown=%v", a.home.footprintOpen, a.home.footprintShown)
	}

	// Open uncreated wikilinks popover and create [[ConceptCard]].
	if err := tt.Click("1 个双链待创建文档 →"); err != nil {
		t.Fatalf("click unlinked trigger: %v", err)
	}
	tt.Frame()
	if !tt.HasText("尚未创建文档的双链") || !tt.HasText("[[ConceptCard]]") {
		t.Fatalf("expected uncreated wikilinks popover, got %v", tt.Texts())
	}
	if err := tt.Click("新建 ConceptCard"); err != nil {
		t.Fatalf("click create ConceptCard: %v", err)
	}
	tt.Frame()
	if a.doc == nil || a.doc.rel != "ConceptCard.md" {
		t.Fatalf("expected ConceptCard.md opened, got %+v", a.doc)
	}

	// Return to Space Desk and switch interface language to English.
	a.openSpaceHome()
	i18n.SetLanguage("en")
	tt.SetLocale("en")
	tt.Frame()

	for _, want := range []string{"Recent Documents", "Recent Folders", "Capture"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English label %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Writing Footprint"); err != nil {
		t.Fatalf("click English footprint toggle: %v", err)
	}
	settle(tt)
	if !tt.HasText("Footprint") {
		t.Fatalf("expected English Footprint card, got %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("untranslated Chinese text visible in English mode: %q", s)
			}
		}
	}
}

func TestSpaceHomeFolderExpandAndOpenDoc(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 880)
	seedRichSpaceDesk(t, a)
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	a.openSpaceHome()
	tt.Frame()

	for _, folder := range []string{"思考", "架构", "书单", "日记"} {
		if !tt.HasText(folder) {
			t.Fatalf("expected folder card %q in %v", folder, tt.Texts())
		}
	}

	heading, ok := tt.Find("文件夹近况")
	if !ok {
		t.Fatal("missing 文件夹近况 heading")
	}
	clickFolderCard := func(name string) {
		t.Helper()
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleButton && node.Name == name && node.Bounds.Y > heading.Y {
				tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
				settle(tt)
				return
			}
		}
		t.Fatalf("missing folder card %q below 文件夹近况", name)
	}
	clickFolderCard("思考")
	if a.home.openFolder != "思考" {
		t.Fatalf("expected openFolder=思考, got %q", a.home.openFolder)
	}
	if !tt.HasText("原生界面的安静感") {
		t.Fatalf("expected doc tile 原生界面的安静感 inside drawer: %v", tt.Texts())
	}

	// Click the document tile inside the drawer to open it directly in editor.
	heading, _ = tt.Find("文件夹近况")
	var docRect ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "原生界面的安静感" && node.Bounds.Y > heading.Y {
			docRect = node.Bounds
			break
		}
	}
	if docRect.W <= 0 {
		t.Fatalf("missing 原生界面的安静感 tile inside expanded drawer (scrollY=%v maxY=%v revealActive=%v heading=%+v)", a.home.scroll.Y(), a.home.scroll.MaxY(), a.home.revealActive, heading)
	}
	tt.ClickAt(ui.Point{X: docRect.X + docRect.W/2, Y: docRect.Y + docRect.H/2})
	tt.Frame()
	if a.doc == nil || a.doc.rel != "思考/原生界面的安静感.md" {
		t.Fatalf("expected 思考/原生界面的安静感.md opened, got %+v", a.doc)
	}

	// Return home, drawer remembers open folder or reopen it and test New Document inside drawer.
	a.openSpaceHome()
	tt.Frame()
	if a.home.openFolder != "思考" {
		clickFolderCard("思考")
	}
	if err := tt.Click("新建文稿"); err != nil {
		t.Fatalf("click 新建文稿 in drawer: %v", err)
	}
	tt.Frame()
	if a.doc == nil || !strings.HasPrefix(a.doc.rel, "思考/") {
		t.Fatalf("expected new doc created inside 思考/, got %+v", a.doc)
	}

	a.openSpaceHome()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.home.openFolder != "" {
		t.Fatalf("expected Escape to close folder drawer, got %q", a.home.openFolder)
	}
}

func TestSpaceHomeFolderDrawerSmoothExpandSwitchAndCollapse(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 880)
	seedRichSpaceDesk(t, a)
	a.search.writeSeq++
	a.refreshTree()
	a.refreshSearch()
	a.openSpaceHome()
	tt.Frame()

	heading, ok := tt.Find("文件夹近况")
	if !ok {
		t.Fatal("missing 文件夹近况 heading")
	}
	findFolderCenter := func(name string) (float32, float32) {
		t.Helper()
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleButton && node.Name == name && node.Bounds.Y > heading.Y {
				return node.Bounds.X + node.Bounds.W/2, node.Bounds.Y + node.Bounds.H/2
			}
		}
		t.Fatalf("missing folder card %q below 文件夹近况", name)
		return 0, 0
	}

	// 1. Click first folder card: drawer enters smoothly before settling.
	x1, y1 := findFolderCenter("思考")
	tt.ClickAt(ui.Point{X: x1, Y: y1})
	tt.Advance(80 * time.Millisecond)
	tt.Frame()
	if a.home.openFolder != "思考" {
		t.Fatalf("expected openFolder=思考, got %q", a.home.openFolder)
	}
	if !a.home.drawerAnimating || a.home.rowShown[0] != "思考" {
		t.Fatalf("expected drawer animating open at 80ms (animating=%v rowShown=%q)", a.home.drawerAnimating, a.home.rowShown[0])
	}
	settle(tt)
	if a.home.drawerAnimating {
		t.Fatal("expected drawer to settle after expand")
	}
	if !tt.HasText("原生界面的安静感") {
		t.Fatalf("expected drawer content visible after settle: %v", tt.Texts())
	}

	// 2. Manual scroll cancels active reveal glide immediately.
	a.home.revealActive = true
	a.home.revealPending = false
	a.home.revealLastY = a.home.scroll.Y()
	if a.home.scroll.Y() >= 12 {
		a.home.scroll.SetY(a.home.scroll.Y() - 12)
	} else {
		a.home.scroll.SetY(min(a.home.scroll.MaxY(), a.home.scroll.Y()+12))
	}
	tt.Frame()
	if a.home.revealActive {
		t.Fatal("expected manual scroll to cancel revealActive")
	}

	// 3. Switch to another folder in the same row: no extra reveal scroll triggered.
	if hNow, ok := tt.Find("文件夹近况"); ok {
		heading = hNow
	}
	x2, y2 := findFolderCenter("架构")
	a.home.revealActive = false
	tt.ClickAt(ui.Point{X: x2, Y: y2})
	tt.Frame()
	if a.home.openFolder != "架构" {
		t.Fatalf("expected openFolder=架构, got %q", a.home.openFolder)
	}
	if a.home.revealActive {
		t.Fatal("switching folders in the same row should not trigger reveal scroll")
	}
	settle(tt)
	if !tt.HasText("空间书桌交互流") {
		t.Fatalf("expected 架构 doc tile visible: %v", tt.Texts())
	}

	// 4. Click active folder again to collapse: rowShown persists while collapsing, then clears cleanly.
	if hNow, ok := tt.Find("文件夹近况"); ok {
		heading = hNow
	}
	x2, y2 = findFolderCenter("架构")
	tt.ClickAt(ui.Point{X: x2, Y: y2})
	tt.Advance(80 * time.Millisecond)
	tt.Frame()
	if a.home.openFolder != "" {
		t.Fatalf("expected openFolder empty immediately on collapse click, got %q", a.home.openFolder)
	}
	if !a.home.drawerAnimating || a.home.rowShown[0] != "架构" {
		t.Fatalf("expected smooth collapse in progress at 80ms (animating=%v rowShown=%q)", a.home.drawerAnimating, a.home.rowShown[0])
	}
	settle(tt)
	if a.home.drawerAnimating || a.home.rowShown[0] != "" {
		t.Fatalf("expected collapse settled cleanly (animating=%v rowShown=%q)", a.home.drawerAnimating, a.home.rowShown[0])
	}
	if _, ok := tt.Find("关闭展开面板"); ok {
		t.Fatalf("expected collapsed drawer closed after settle: %v", tt.Texts())
	}
}

func TestSpaceHomeCaptureButtonFollowsDeskAppearance(t *testing.T) {
	a, tt := newTestApp(t)
	a.openSpaceHome()
	for _, appearance := range []string{space.AppearanceDark, space.AppearanceLight} {
		tt.SetDark(appearance == space.AppearanceLight)
		a.state.ActiveSpace().SetTheme(space.Theme{
			Colors: []string{"#F29BBB"}, Intensity: 0.8, Appearance: appearance,
		})
		tt.Frame()
		r, ok := tt.Find("记一笔")
		if !ok {
			t.Fatal("missing desk capture button")
		}
		img := tt.Image()
		pixel := func(x, y int) style.Color {
			col := img.RGBAAt(x, y)
			return style.RGB(col.R, col.G, col.B)
		}
		// Compare the rendered label to the padding above it, leaving out the icon and keycap.
		x, y := int(r.X), int(r.Y)
		bg := pixel(x+int(r.W/2), y+4)
		contrast := 1.0
		for py := y + 7; py < y+int(r.H)-7; py++ {
			for px := x + 28; px < x+int(r.W)-31; px++ {
				contrast = max(contrast, contrastRatio(pixel(px, py), bg))
			}
		}
		if contrast < 4.5 {
			t.Fatalf("%s desk capture text contrast %.2f", appearance, contrast)
		}
	}
}

func TestSpaceHomeTagFills(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 860)
	if err := vault.Write(root(a), "Tags.md", "# Tags\n\n#设计\n"); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.refreshSearch()
	a.openSpaceHome()
	for _, appearance := range []string{space.AppearanceLight, space.AppearanceDark} {
		a.state.ActiveSpace().SetTheme(space.Theme{Colors: []string{"#7DAED5"}, Intensity: 1, Appearance: appearance})
		a.modelChanged()
		tt.MoveTo(ui.Point{X: 0, Y: 0})
		tt.Frame()
		r, ok := tt.Find("#设计")
		if !ok {
			t.Fatal("missing home tag")
		}
		badge := a.tagBadge("设计", appearance == space.AppearanceDark)
		for i, want := range []style.Color{badge.Fill, badge.HoverFill} {
			if i == 1 {
				tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				tt.Frame()
			}
			// Sample the padding above the label, clear of text and rounded corners.
			col := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+3))
			if got := style.RGB(col.R, col.G, col.B); got != want {
				t.Fatalf("%s home tag fill = %v, want %v", appearance, got, want)
			}
		}
	}
}

func seedRichSpaceDesk(t *testing.T, a *App) {
	t.Helper()
	r := root(a)
	_ = os.Remove(filepath.Join(r, "Welcome.md"))
	_ = os.RemoveAll(filepath.Join(r, "Journal"))

	now := today()
	writeAged := func(rel, content string, daysAgo int, hour, min int) {
		if err := vault.Write(r, rel, content); err != nil {
			t.Fatal(err)
		}
		full, err := vault.Resolve(r, rel)
		if err != nil {
			t.Fatal(err)
		}
		d := now.AddDate(0, 0, -daysAgo)
		ts := time.Date(d.Year(), d.Month(), d.Day(), hour, min, 0, 0, now.Location())
		if err := os.Chtimes(full, ts, ts); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Active Markdown essay with [[wikilinks]] and #tags.
	writeAged("思考/原生界面的安静感.md", `# 原生界面的安静感

工具不该催促写作者。好的工作台像一张收拾干净的书桌，摊开昨天没写完的那几页手稿，[[视觉留白规范]] 与 [[双链图谱推演]] 自然相连。

当没有文档打开时，纸面保持克制的呼吸感，随时响应下一次落墨。#产品思考 #界面设计 #写作工具
`, 0, 10, 24)

	// 2. Excalidraw Whiteboard with starter hand-drawn shapes.
	boardSVG, err := whiteboard.ExportEmbeddedSVG(whiteboard.StarterScene(), whiteboardSVGPalette(pageStyle(false).Whiteboard))
	if err != nil {
		t.Fatal(err)
	}
	writeAged("架构/空间书桌交互流.excalidraw.svg", boardSVG, 0, 9, 15)

	// 3. Amphibious .db.md Database with snapshot rows.
	dbContent := `---
arcmd_db:
  version: 1
  views:
    - id: v1
      name: 全部阅读
      type: table
---

<!-- arcmd-db:snapshot:start -->
| 条目 | 状态 |
| --- | --- |
| [[设计心理学]] | 在读 |
| [[文字设计的秘密]] | 已读 |
| [[卡片笔记写作法]] | 待读 |
<!-- arcmd-db:snapshot:end -->
`
	writeAged("书单/年度阅读书单.db.md", dbContent, 1, 21, 40)

	// 4. Daily note from two days ago + additional past notes to populate 7d & 26w charts.
	writeAged("日记/本周随笔摘录.md", "# 本周随笔摘录\n\n安静地把复杂交互收进一个胶囊里，需要时再轻轻展开。#随笔 #产品思考\n\n"+strings.Repeat("这是一段用于模拟真实空间日常写作字数分布的正文段落。", 18), 2, 19, 10)
	writeAged("归档/阅读札记一.md", "# 阅读札记一\n\n#阅读笔记 "+strings.Repeat("记录下每一天的思考轨迹与灵感片段，积累成自己的知识库。", 28), 4, 20, 0)
	writeAged("归档/阅读札记二.md", "# 阅读札记二\n\n#阅读笔记 "+strings.Repeat("清晰的结构比繁复的装饰更耐看，也更经得起长久使用。", 16), 6, 18, 30)
	writeAged("归档/月度回顾一.md", "# 月度回顾一\n\n"+strings.Repeat("回顾过去几周的写作节奏，保持稳定的输出。", 34), 13, 21, 0)
	writeAged("归档/月度回顾二.md", "# 月度回顾二\n\n"+strings.Repeat("每一次整理笔记都是在重新梳理思路。", 25), 27, 20, 15)
	writeAged("归档/季度整编.md", "# 季度整编\n\n"+strings.Repeat("长周期的知识沉淀让零散的卡片逐渐长成完整的文章。", 42), 48, 17, 45)

	a.search.writeSeq++
	a.syncTree()
	a.refreshSearch()
}

func TestSpaceHomeSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Space Desk snapshots")

	cases := []string{
		"desk-light",
		"desk-pink-glass",
		"desk-morph-menu",
		"desk-morph-composer",
		"desk-morph-success",
		"desk-dark-composer",
		"desk-folder-open",
		"desk-dark-folder-open",
		"desk-compact",
		"desk-narrow",
		"desk-empty",
	}

	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			a, tt := newTestApp(t)
			tt.Resize(1440, 900)

			if name == "desk-empty" {
				_ = os.Remove(filepath.Join(root(a), "Welcome.md"))
				_ = os.RemoveAll(filepath.Join(root(a), "Journal"))
				a.search.writeSeq++
				a.syncTree()
				a.refreshSearch()
			} else {
				seedRichSpaceDesk(t, a)
			}

			a.openSpaceHome()
			tt.Frame()
			tt.Frame()

			switch name {
			case "desk-pink-glass":
				if sp := a.state.ActiveSpace(); sp != nil {
					sp.Color = "#F29BBB"
					sp.Theme = &space.Theme{Colors: []string{"#F29BBB"}, Intensity: 0.8, Noise: 0.25}
				}
				tt.Frame()

			case "desk-morph-menu":
				_ = tt.Click("记一笔")
				tt.Advance(500 * time.Millisecond)
				tt.Frame()

			case "desk-morph-composer":
				_ = tt.Click("记一笔")
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
				_ = tt.Click("随手速记")
				tt.Advance(500 * time.Millisecond)
				tt.Frame()
				tt.Type("灵光一闪：把工具栏多余的卡片收进同一个弹簧胶囊里。")
				tt.Frame()

			case "desk-morph-success":
				_ = tt.Click("记一笔")
				tt.Advance(350 * time.Millisecond)
				tt.Frame()
				_ = tt.Click("随手速记")
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
				tt.Type("记下一条今日灵感")
				tt.Frame()
				_ = tt.Click("记下")
				tt.Advance(360 * time.Millisecond)
				tt.Frame()

			case "desk-dark-composer":
				if sp := a.state.ActiveSpace(); sp != nil {
					sp.Color = "#F29BBB"
					sp.Theme = &space.Theme{Colors: []string{"#F29BBB", "#7C5CFF"}, Intensity: 0.85, Noise: 0.25}
				}
				tt.SetDark(true)
				tt.Frame()
				_ = tt.Click("记一笔")
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
				_ = tt.Click("随手速记")
				tt.Advance(500 * time.Millisecond)
				tt.Frame()
				tt.Type("深色飞书纸面上的弹簧变形速记面板。")
				tt.Frame()

			case "desk-folder-open":
				if heading, ok := tt.Find("文件夹近况"); ok {
					for _, node := range tt.AccessAll() {
						if node.Role == ui.RoleButton && node.Name == "思考" && node.Bounds.Y > heading.Y {
							tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
							settle(tt)
							break
						}
					}
				}

			case "desk-dark-folder-open":
				if sp := a.state.ActiveSpace(); sp != nil {
					sp.Theme = &space.Theme{Colors: []string{"#5B6478", "#3D4454"}, Intensity: 0.75, Appearance: space.AppearanceDark}
				}
				tt.SetDark(true)
				tt.Frame()
				if heading, ok := tt.Find("文件夹近况"); ok {
					for _, node := range tt.AccessAll() {
						if node.Role == ui.RoleButton && node.Name == "思考" && node.Bounds.Y > heading.Y {
							tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
							settle(tt)
							break
						}
					}
				}

			case "desk-compact":
				tt.Resize(1120, 760)
				tt.Frame()
			case "desk-narrow":
				tt.Resize(800, 960)
				tt.Frame()
			}

			savePNG(t, filepath.Join(dir, name+".png"), tt)
		})
	}
}

func TestDefaultSpaceUsesSunCycleUntilCustomized(t *testing.T) {
	origToday := today
	t.Cleanup(func() { today = origToday })

	today = func() time.Time { return time.Date(2026, 12, 3, 5, 12, 0, 0, time.Local) }
	dir := t.TempDir()
	a, err := New(Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")})
	if err != nil {
		t.Fatal(err)
	}
	a.tour = tour{}
	a.tourSeen()
	t.Cleanup(a.closePlugins)
	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetDark(true) // even when OS is in dark mode, 05:12–20:05 keeps white document paper
	tt.Frame()

	sp := a.state.ActiveSpace()
	if sp == nil || sp.Theme == nil || !sp.Theme.IsTimeGradient() || sp.Theme.Intensity != 1 || sp.Theme.Noise != 1 {
		t.Fatalf("expected default Personal space to start with TimeGradient and max intensity/noise, got %+v", sp)
	}
	if len(a.look.stops) != 4 || a.look.stops[0] != style.Hex("#1B1F4B") || a.look.stops[3] != style.Hex("#F6B98A") {
		t.Fatalf("expected 05:12 Dawn 4-stop gradient, got %+v", a.look.stops)
	}
	if a.paperDark {
		t.Fatalf("expected white paper starting at 05:12 even under system dark mode")
	}

	// Advancing clock to 15:20 Afternoon updates look to Afternoon sky and keeps white paper.
	today = func() time.Time { return time.Date(2026, 12, 3, 15, 20, 0, 0, time.Local) }
	tt.Advance(time.Minute) // Fire the clock-driven theme update.
	if a.look.stops[0] != style.Hex("#3A8FDB") || a.look.stops[3] != style.Hex("#F7E9C9") || a.look.Dark || a.paperDark {
		t.Fatalf("expected 15:20 Afternoon gradient with white paper, got stops=%v lookDark=%v paperDark=%v", a.look.stops, a.look.Dark, a.paperDark)
	}

	// At 20:05 paper is still white; at 20:06 (past 20:05) paper turns dark; at 05:11 still dark.
	today = func() time.Time { return time.Date(2026, 12, 3, 20, 5, 0, 0, time.Local) }
	tt.Advance(time.Minute) // Fire the clock-driven theme update.
	if a.paperDark {
		t.Fatalf("expected white paper at 20:05")
	}
	today = func() time.Time { return time.Date(2026, 12, 3, 20, 6, 0, 0, time.Local) }
	tt.Advance(time.Minute) // Fire the clock-driven theme update.
	if !a.paperDark {
		t.Fatalf("expected dark paper past 20:05 (20:06)")
	}
	today = func() time.Time { return time.Date(2026, 12, 4, 5, 11, 0, 0, time.Local) }
	tt.Advance(time.Minute) // Fire the clock-driven theme update.
	if !a.paperDark {
		t.Fatalf("expected dark paper at 05:11 before 05:12")
	}

	// Customizing color via theme editor disables TimeGradient and persists custom color.
	a.editSpace(sp)
	settle(tt)
	if err := tt.Click("将空间颜色设为 Brand 2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if space.ThemeOf(sp).IsTimeGradient() {
		t.Fatalf("expected customizing swatch to disable TimeGradient: %+v", sp.Theme)
	}

	// Clicking Sun Cycle mode restores TimeGradient.
	a.editSpace(sp)
	settle(tt)
	if err := tt.Click("随时间流转"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if !space.ThemeOf(sp).IsTimeGradient() || len(a.look.stops) != 4 {
		t.Fatalf("expected Sun Cycle restored, got %+v stops=%d", sp.Theme, len(a.look.stops))
	}
}

func TestSunCycleContrastAcross24Hours(t *testing.T) {
	contrast := func(fg, bg style.Color) float64 {
		l1 := relLuminance(fg.Over(bg))
		l2 := relLuminance(bg)
		if l1 < l2 {
			l1, l2 = l2, l1
		}
		return (l1 + 0.05) / (l2 + 0.05)
	}
	gradAt := func(stops []style.Color, y float32) style.Color {
		pos := y * float32(len(stops)-1)
		i := min(len(stops)-2, int(pos))
		return mixColor(stops[i], stops[i+1], pos-float32(i))
	}

	var a App
	base := ui.LightTheme()
	for _, intensity := range []float64{1.0, 0.5} {
		th := space.Theme{Appearance: space.AppearanceAuto, TimeGradient: true, Intensity: intensity, Noise: 1}
		for m := 0; m < 24*60; m++ {
			at := time.Date(2026, 12, 3, m/60, m%60, 0, 0, time.Local)
			l := sunLookOf(th, false, at)
			if l.darkness != 0 && l.darkness != 1 {
				t.Fatalf("intensity=%.1f %02d:%02d darkness=%v, want 0 or 1", intensity, m/60, m%60, l.darkness)
			}
			for _, y := range []float32{0.0, 0.20} {
				bg := gradAt(l.stops, y)
				if c := contrast(l.text, bg); c < 3.3 {
					t.Fatalf("intensity=%.1f %02d:%02d y=%.2f text contrast=%.2f (< 3.3) dark=%v",
						intensity, m/60, m%60, y, c, l.Dark)
				}
				if c := contrast(l.muted, bg); c < 2.2 {
					t.Fatalf("intensity=%.1f %02d:%02d y=%.2f muted contrast=%.2f (< 2.2) dark=%v",
						intensity, m/60, m%60, y, c, l.Dark)
				}
			}
			desk := spaceDeskColors(l.Dark, l)
			deskLum := relLuminance(desk.ink)
			if l.Dark && deskLum <= 0.75 {
				t.Fatalf("intensity=%.1f %02d:%02d dark desk ink luminance=%.3f (<= 0.75)", intensity, m/60, m%60, deskLum)
			}
			if !l.Dark && deskLum >= 0.05 {
				t.Fatalf("intensity=%.1f %02d:%02d light desk ink luminance=%.3f (>= 0.05)", intensity, m/60, m%60, deskLum)
			}

			a.look = l
			barTheme := a.spaceBarTheme(spaceTheme(base, l))
			if c := contrast(barTheme.Text, l.stops[len(l.stops)-1]); c < 2.5 {
				t.Fatalf("intensity=%.1f %02d:%02d bottom bar text contrast=%.2f (< 2.5)", intensity, m/60, m%60, c)
			}
		}
	}
}

func TestSunCycleSnapshots(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render Sun Cycle snapshots")
	origToday := today
	t.Cleanup(func() { today = origToday })

	skies := []struct {
		name      string
		hour, min int
		themeCard bool
	}{
		{"sun-01-0512-dawn", 5, 12, false},
		{"sun-02-0604-sunrise", 6, 4, false},
		{"sun-02b-0640-sunrise-mid", 6, 40, false},
		{"sun-03-0730-earlylight", 7, 30, false},
		{"sun-04-0915-morning", 9, 15, false},
		{"sun-05-1200-noon", 12, 0, false},
		{"sun-06-1520-afternoon", 15, 20, false},
		{"sun-07-1740-golden", 17, 40, false},
		{"sun-07b-1807-sunset-mid", 18, 7, false},
		{"sun-08-1835-sunset", 18, 35, false},
		{"sun-09-1910-dusk", 19, 10, false},
		{"sun-10-2005-bluehour", 20, 5, false},
	}

	for _, sc := range skies {
		t.Run(sc.name, func(t *testing.T) {
			today = func() time.Time { return time.Date(2026, 12, 3, sc.hour, sc.min, 0, 0, time.Local) }
			a, tt := newTestApp(t)
			a.state.ActiveSpace().Theme.TimeGradient = true
			tt.Resize(1440, 900)
			seedRichSpaceDesk(t, a)
			a.openSpaceHome()
			tt.Frame()
			tt.Frame()
			if sc.themeCard {
				a.editSpace(a.state.ActiveSpace())
				tt.Frame()
			}
			savePNG(t, filepath.Join(dir, sc.name+".png"), tt)
		})
	}
}

func TestSpaceHomeCaptureTargetsOnlyItsJournal(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.prefs.NoAutosave = true
	other := a.doc
	a.togglePin(sp, other.rel)
	before := other.diskText
	other.ed.SetSelection(2, 2)
	other.ed.ReplaceText(nil, "pending")
	a.openSpaceHome()

	at := today()
	templates.English = i18n.English()
	legacy := strings.TrimSuffix(templates.PathFor(at), ".md") + ".arcmd"
	if err := writeNative(sp.Root, legacy, "# Journal\n\nEarlier entry"); err != nil {
		t.Fatal(err)
	}
	a.open(legacy)
	journal := a.doc
	a.togglePin(sp, legacy)
	journal.ed.SetSelection(1, 1)
	a.openSpaceHome()

	rel, err := a.appendQuickCapture(sp, "new entry", 0, at)
	if err != nil || rel != legacy {
		t.Fatalf("capture path = %q, %v", rel, err)
	}
	if _, err := vault.Read(sp.Root, templates.PathFor(at)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected second daily note: %v", err)
	}
	if d := a.residentDocument(sp.ID, legacy); d != journal || !a.isOpen(sp, legacy) {
		t.Fatal("capture evicted the pinned editor")
	}
	if anchor, caret := journal.ed.Positions(); anchor != 1 || caret != 1 {
		t.Fatalf("capture moved the selection to %d,%d", anchor, caret)
	}
	if !strings.Contains(journal.ed.Text(), "new entry") {
		t.Fatal("open journal did not receive the capture")
	}
	journal.ed.Engine.Undo()
	if strings.Contains(journal.ed.Text(), "new entry") || !strings.Contains(journal.ed.Text(), "Earlier entry") {
		t.Fatal("capture was not one undoable edit")
	}
	a.prefs.LineEnding = "crlf"
	rel, err = a.createDeskDoc(sp, "Another", 1)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := vault.Read(sp.Root, rel)
	if err != nil {
		t.Fatal(err)
	}
	assertDiskLineEnding(t, raw, editor.LineEndingCRLF)
	rel, err = a.createDeskBoard(sp, "Blank", 1)
	if err != nil {
		t.Fatal(err)
	}
	a.open(rel)
	if a.doc.board.ShowGrid {
		t.Fatal("blank board opened with a grid")
	}
	raw, err = vault.Read(sp.Root, other.rel)
	if err != nil || raw != before || !other.dirty() {
		t.Fatalf("unrelated pinned edit was saved: %v", err)
	}
}

func TestSpaceHomeCapturePreservesInbox(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	rel := "灵感摘录.md"
	const original = "# Inbox\r\n\r\nEarlier entry\r\n"
	if err := vault.Write(sp.Root, rel, original); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(sp.Root, rel)
	if err := os.Chmod(full, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(full, 0o600) })
	if _, readErr := os.ReadFile(full); errors.Is(readErr, os.ErrPermission) {
		if _, err := a.appendQuickCapture(sp, "failed capture", 1, today()); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("unreadable inbox: %v", err)
		}
	}
	if err := os.Chmod(full, 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := vault.Read(sp.Root, rel)
	if err != nil || raw != original {
		t.Fatalf("inbox changed after failed capture: %q, %v", raw, err)
	}
	if _, err := a.appendQuickCapture(sp, "next", 1, today()); err != nil {
		t.Fatal(err)
	}
	raw, err = vault.Read(sp.Root, rel)
	if err != nil || !strings.HasPrefix(raw, original) || strings.Count(raw, "next") != 1 {
		t.Fatalf("append: %q, %v", raw, err)
	}
	assertDiskLineEnding(t, raw, editor.LineEndingCRLF)
}

func TestSpaceHomeCaptureRespectsSourceEditsAndLock(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	a.prefs.NoAutosave = true
	a.openDaily()
	d := a.doc
	a.togglePin(sp, d.rel)
	a.toggleSource()
	d.preview += "\n<!-- keep formatting -->\n"
	pending, original := d.preview, d.diskText
	d.ed.SetReadOnly(true)
	a.openSpaceHome()
	capture := func() error { return a.appendDeskEntry(sp, d.rel, "capture", "\n\n") }
	if err := capture(); err == nil {
		t.Fatal("capture accepted a read-only journal")
	}
	if raw, err := vault.Read(sp.Root, d.rel); err != nil || raw != original || d.preview != pending {
		t.Fatal("read-only capture changed the journal or its pending source edits")
	}

	d.ed.SetReadOnly(false)
	const external = "# Changed on disk\n"
	if err := vault.Write(sp.Root, d.rel, external); err != nil {
		t.Fatal(err)
	}
	if err := capture(); !errors.Is(err, errConflict) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if raw, err := vault.Read(sp.Root, d.rel); err != nil || raw != external || d.preview != pending {
		t.Fatal("conflicting capture changed the disk content or source buffer")
	}

	if err := vault.Write(sp.Root, d.rel, original); err != nil {
		t.Fatal(err)
	}
	if err := capture(); err != nil {
		t.Fatal(err)
	}
	raw, err := vault.Read(sp.Root, d.rel)
	if err != nil || raw != pending+"\ncapture\n" || d.preview != raw || d.dirty() {
		t.Fatalf("captured source differs from the saved journal: %q, %v", raw, err)
	}
}

func TestSpaceHomeExcerptLimitsLongParagraphs(t *testing.T) {
	text := "# Heading\n\nShort\n" + strings.Repeat("文", 5000)
	if got := cleanHomeExcerpt(text, "Heading"); got != "Short "+strings.Repeat("文", 134) {
		t.Fatalf("expected a 140-character excerpt, got %d bytes", len(got))
	}
}

func TestSpaceHomeDraftsFollowTheirSpace(t *testing.T) {
	a, tt := newTestApp(t)
	first := a.state.ActiveSpace()
	second := a.state.Add("Second", t.TempDir())
	a.openSpaceHome()
	openComposer := func() {
		tt.Frame()
		tt.Key(0, ui.KeyN)
		tt.Frame()
		if a.home.morphView != homeMorphComposer {
			t.Fatal("composer did not open")
		}
	}
	openComposer()
	tt.Type("First space only")
	tt.Frame()
	a.switchSpace(second.ID)
	openComposer()
	if tt.HasText("First space only") || a.session(second.ID).morphDrafts[homeActNote].text != "" {
		t.Fatal("the second space inherited the first draft")
	}
	a.switchSpace(first.ID)
	openComposer()
	if a.session(first.ID).morphDrafts[homeActNote].text != "First space only" {
		t.Fatal("the first space lost its draft")
	}
}

func TestSpaceHomeUpdatesActivityAndPreview(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.Add("Notes", t.TempDir())
	for _, rel := range []string{"Older.md", "Latest.md"} {
		if err := vault.Write(sp.Root, rel, "# Note\n\n"+strings.Repeat("word ", 100)); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)
	setTime := func(rel string, stamp time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(sp.Root, rel), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	setTime("Older.md", at.AddDate(0, 0, -1))
	setTime("Latest.md", at)
	a.switchSpace(sp.ID)
	a.home.justCaptured = "Older.md"
	a.refreshSearch()
	data := a.ensureSpaceHomeData(sp, at)
	if len(data.cards) != 2 || data.cards[0].rel != "Latest.md" || data.todayTouched != 1 || data.days7[5] != 1 || data.days7[6] != 1 {
		t.Fatalf("recent cards %v, activity %v", data.cards, data.days7)
	}
	if err := vault.Write(sp.Root, "Latest.md", "# Note\n\nExternal edit #updated"); err != nil {
		t.Fatal(err)
	}
	setTime("Latest.md", at)
	a.filesChanged(sp.ID, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "Latest.md"}})
	data = a.ensureSpaceHomeData(sp, at)
	if len(data.tags) != 1 || data.tags[0].Name != "updated" || data.days7[6] != 1 {
		t.Fatalf("stale tags or activity %v, %v", data.tags, data.days7)
	}
}

func TestSpaceHomeBackgroundResultsFollowNavigation(t *testing.T) {
	a, _ := newTestApp(t)
	first := a.state.ActiveSpace()
	second := a.state.Add("Empty", t.TempDir())
	a.openSpaceHome()
	a.refreshSearch()
	done := make(chan func(), 1)
	a.search.async = true
	a.runAsync = func(update func()) { done <- update }
	now := today()
	if !a.ensureSpaceHomeData(first, now).loading {
		t.Fatal("first build blocked the UI")
	}
	a.switchSpace(second.ID)
	if !a.ensureSpaceHomeData(second, now).loading {
		t.Fatal("another space's data was displayed")
	}
	(<-done)()
	if !a.ensureSpaceHomeData(second, now).loading {
		t.Fatal("stale build replaced the empty space")
	}
	(<-done)()
	data := a.ensureSpaceHomeData(second, now)
	if data.loading || data.err != nil || data.totalDocs != 0 || a.home.cacheKey.spaceID != second.ID {
		t.Fatal("current space never received its own result")
	}
}

func TestSpaceHomeCacheReleasesIndexedText(t *testing.T) {
	sp := &space.Space{ID: "notes", Root: t.TempDir()}
	if err := vault.Write(sp.Root, "entry.md", "#Topic [[Missing]]\n\n"+strings.Repeat("note ", 8000)); err != nil {
		t.Fatal(err)
	}
	var a App
	a.search.index = search.Refresh(nil, []search.Root{{Space: sp.ID, Path: sp.Root}}, extractText)
	previous := weak.Make(a.liveIndex())
	text, ok := a.search.index.TextOf(sp.ID, "entry.md")
	data := a.ensureSpaceHomeData(sp, today())
	if !ok || len(data.tags) != 1 || data.tags[0].Name != "Topic" || len(data.unlinked) != 1 || data.unlinked[0] != "Missing" {
		t.Fatalf("expected cached tag and missing link, got %v, %v", data.tags, data.unlinked)
	}
	// Use an inline index so we can compare the underlying text allocation.
	// With disk-backed indexes each TextOf call creates a new page buffer.
	for _, name := range []string{data.tags[0].Name, data.unlinked[0]} {
		if at := strings.Index(text, name); at < 0 || unsafe.StringData(name) == unsafe.StringData(text[at:]) {
			t.Fatalf("%q was not detached from the indexed page", name)
		}
	}
	a.search = searchState{}
	runGC()
	if previous.Value() != nil {
		t.Fatal("space home cache retained the previous search index")
	}
	runtime.KeepAlive(&a)
}

func TestSpaceHomeDatabasePreviewReadsOnlySnapshot(t *testing.T) {
	const source = "| Unrelated | Table |\n| --- | --- |\n| Other | Other |\n\n" +
		"<!-- arcmd-db:snapshot:start -->\n| Book | Status |\n| --- | --- |\n" +
		"| [My book](Book.md) | Done |\n<!-- arcmd-db:snapshot:end -->"
	rows := extractHomeDBRows(t.TempDir(), "Books.db.md", source)
	if len(rows) != 1 || rows[0].title != "My book" || rows[0].status != "Done" {
		t.Fatalf("snapshot preview rows: %+v", rows)
	}
}

func TestSpaceHomeHeatPaletteAdaptsToSpaceTheme(t *testing.T) {
	// 1. Neutral / white / zero-intensity Space uses classic GitHub green & crisp neutral grid.
	neutralLook := lookOf(space.Theme{Colors: []string{"#FFFFFF"}, Intensity: 0, Appearance: space.AppearanceLight}, false)
	neutralPal := spaceDeskColors(false, neutralLook)
	if neutralPal.heat[0] != style.Hex("#EBEDF0") {
		t.Fatalf("expected crisp #EBEDF0 empty cell on white/neutral light theme, got %+v", neutralPal.heat[0])
	}
	if neutralPal.heatBorder.A == 0 || neutralPal.heat[1] != style.Hex("#9BE9A8") || neutralPal.heat[4] != style.Hex("#216E39") {
		t.Fatalf("expected GitHub green ramp and visible border, got heat=%+v border=%+v", neutralPal.heat, neutralPal.heatBorder)
	}

	neutralDark := spaceDeskColors(true, lookOf(space.Theme{Colors: []string{"#222222"}, Intensity: 0, Appearance: space.AppearanceDark}, true))
	if neutralDark.heat[0] != style.Hex("#2A2E37") || neutralDark.heat[4] != style.Hex("#39D353") || neutralDark.heatBorder.A == 0 {
		t.Fatalf("unexpected dark neutral heat palette: %+v border=%+v", neutralDark.heat, neutralDark.heatBorder)
	}

	// 2. Chromatic Spaces adapt heat hue to their own palette while keeping distinct non-white empty cells.
	pinkPal := spaceDeskColors(false, lookOf(space.Theme{Colors: []string{"#F29BBB"}, Intensity: 0.9, Appearance: space.AppearanceLight}, false))
	bluePal := spaceDeskColors(false, lookOf(space.Theme{Colors: []string{"#5B8DEF"}, Intensity: 0.9, Appearance: space.AppearanceLight}, false))
	if pinkPal.heatBorder.A == 0 || bluePal.heatBorder.A == 0 {
		t.Fatal("expected non-zero heatBorder for chromatic spaces")
	}
	if pinkPal.heat[0] == white || pinkPal.heat[0] == bluePal.heat[0] {
		t.Fatalf("expected tinted non-white empty cell adapting to space hue: pink=%+v blue=%+v", pinkPal.heat[0], bluePal.heat[0])
	}
	if pinkPal.heat[4] == bluePal.heat[4] {
		t.Fatalf("expected distinct peak heat colors between pink and blue spaces: %+v vs %+v", pinkPal.heat[4], bluePal.heat[4])
	}
	pinkDark := spaceDeskColors(true, lookOf(space.Theme{Colors: []string{"#F29BBB"}, Intensity: 0.9, Appearance: space.AppearanceDark}, true))
	if pinkDark.heat[0] == pinkDark.heat[4] || pinkDark.heatBorder.A == 0 {
		t.Fatalf("unexpected dark chromatic heat palette: %+v border=%+v", pinkDark.heat, pinkDark.heatBorder)
	}
}

func TestSpaceHomeSingleFolderKeepsGridColumnWidth(t *testing.T) {
	a, tt := newTestApp(t)
	tt.Resize(1360, 880)
	// Remove Welcome.md so Journal is the only folder and there are no root docs creating extra noise.
	_ = os.Remove(filepath.Join(root(a), "Welcome.md"))
	a.search.writeSeq++
	a.syncTree()
	a.refreshSearch()
	a.openSpaceHome()
	tt.Frame()

	heading, ok := tt.Find("文件夹近况")
	if !ok {
		t.Fatal("missing 文件夹近况 heading")
	}
	var cardRect ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "Journal" && node.Bounds.Y > heading.Y {
			cardRect = node.Bounds
			break
		}
	}
	if cardRect.W <= 150 || cardRect.W >= 320 {
		t.Fatalf("expected single folder card to keep 4-column width (150 < W < 320), got %+v", cardRect)
	}

	tt.ClickAt(ui.Point{X: cardRect.X + cardRect.W/2, Y: cardRect.Y + cardRect.H/2})
	settle(tt)
	if a.home.openFolder != "Journal" || !tt.HasText("Ideas") {
		t.Fatalf("expected Journal drawer opened cleanly, openFolder=%q texts=%v", a.home.openFolder, tt.Texts())
	}
}

func TestSpaceHomeShortcutsDoNotSwallowTyping(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{ConfigDir: filepath.Join(dir, "config"), DocumentsDir: filepath.Join(dir, "docs")})
	if err != nil {
		t.Fatal(err)
	}
	a.tour = tour{}
	a.tourSeen()
	if sp := a.state.ActiveSpace(); sp != nil && sp.Theme != nil {
		sp.Theme.TimeGradient = false
		sp.Theme.Noise = 0
	}
	if a.prefs != nil {
		a.prefs.PetHidden = true
	}
	a.pluginsUI.sync = true
	t.Cleanup(a.closePlugins)

	// Register fallback single-key shortcuts BEFORE a.View(). MyGo checks
	// shortcuts from last-mounted to first-mounted, so these canaries fire if
	// and only if spaceHomeView did NOT claim the bare letter key.
	passed := map[ui.Key]int{}
	tt := ui.NewTester(func() {
		for _, k := range []ui.Key{ui.KeyN, ui.KeyC, ui.KeyD, ui.KeyB, ui.KeyA} {
			key := k
			ui.Shortcut(0, key, func() { passed[key]++ })
		}
		a.View()
	}, 1200, 760)
	tt.SetLocale("zh-Hans")
	tt.SetTitleBar(ui.TitleBar{Height: 46, Left: 78})

	a.openSpaceHome()
	tt.Frame()

	// 1. Resting FAB: bare N opens the Quick-Note composer and is claimed by Space Home.
	tt.Key(0, ui.KeyN)
	tt.Frame()
	if a.home.morphView != homeMorphComposer || a.home.morphAction != homeActNote {
		t.Fatalf("bare N did not open quick-note composer: view=%v act=%v", a.home.morphView, a.home.morphAction)
	}
	if passed[ui.KeyN] != 0 {
		t.Fatalf("expected Space Home to claim N in resting FAB, canary=%d", passed[ui.KeyN])
	}

	// 2. Inside every morph composer (Note, Doc, Board, Ask), bare n and c must
	// not be claimed by Space Home's window shortcuts (Issue #292).
	for _, act := range []homeMorphAction{homeActNote, homeActDoc, homeActBoard, homeActAsk} {
		a.setMorphView(homeMorphComposer, act)
		a.modelChanged()
		tt.Frame()
		beforeN, beforeC := passed[ui.KeyN], passed[ui.KeyC]
		tt.Key(0, ui.KeyN)
		tt.Key(0, ui.KeyC)
		tt.Frame()
		if passed[ui.KeyN] != beforeN+1 || passed[ui.KeyC] != beforeC+1 {
			t.Fatalf("composer action=%v swallowed n/c: passedN=%d->%d passedC=%d->%d",
				act, beforeN, passed[ui.KeyN], beforeC, passed[ui.KeyC])
		}
		if a.home.morphView != homeMorphComposer || a.home.morphAction != act {
			t.Fatalf("typing n/c changed composer state: view=%v act=%v", a.home.morphView, a.home.morphAction)
		}
	}

	// 3. Back to resting FAB: bare C opens the action menu, then N picks Quick Note.
	a.setMorphView(homeMorphFAB, homeActNote)
	a.modelChanged()
	tt.Frame()
	beforeC := passed[ui.KeyC]
	tt.Key(0, ui.KeyC)
	tt.Frame()
	if a.home.morphView != homeMorphMenu || passed[ui.KeyC] != beforeC {
		t.Fatalf("bare C in resting FAB: view=%v passedC=%d->%d", a.home.morphView, beforeC, passed[ui.KeyC])
	}
	beforeN := passed[ui.KeyN]
	tt.Key(0, ui.KeyN)
	tt.Frame()
	if a.home.morphView != homeMorphComposer || a.home.morphAction != homeActNote || passed[ui.KeyN] != beforeN {
		t.Fatalf("bare N in action menu: view=%v act=%v passedN=%d->%d", a.home.morphView, a.home.morphAction, beforeN, passed[ui.KeyN])
	}

	// 4. Opening AI Assistant beside Space Home focuses the QA input; immediate
	// bare n and c must not be swallowed, and blurring back to Space Home
	// restores N shortcut.
	a.setMorphView(homeMorphFAB, homeActNote)
	a.modelChanged()
	tt.Frame()
	a.toggleQA()
	tt.Frame()
	beforeN, beforeC = passed[ui.KeyN], passed[ui.KeyC]
	tt.Key(0, ui.KeyN)
	tt.Key(0, ui.KeyC)
	tt.Frame()
	if passed[ui.KeyN] != beforeN+1 || passed[ui.KeyC] != beforeC+1 || a.home.morphView != homeMorphFAB {
		t.Fatalf("QA input beside Space Home had n/c swallowed: passedN=%d->%d passedC=%d->%d view=%v",
			beforeN, passed[ui.KeyN], beforeC, passed[ui.KeyC], a.home.morphView)
	}

	// 5. Even if homeMorphMenu is open while QA input has focus, N/D/B/A must not hijack typing.
	a.home.morphView = homeMorphMenu
	a.modelChanged()
	tt.Frame()
	for _, k := range []ui.Key{ui.KeyN, ui.KeyD, ui.KeyB, ui.KeyA} {
		before := passed[k]
		tt.Key(0, k)
		tt.Frame()
		if passed[k] != before+1 || a.home.morphView != homeMorphMenu {
			t.Fatalf("homeMorphMenu hijacked key %v while QA input focused: passed=%d->%d view=%v",
				k, before, passed[k], a.home.morphView)
		}
	}

	// Closing QA returns focus away from text input so resting N works again.
	a.home.morphView = homeMorphFAB
	a.toggleQA()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	beforeN = passed[ui.KeyN]
	tt.Key(0, ui.KeyN)
	tt.Frame()
	if a.home.morphView != homeMorphComposer || passed[ui.KeyN] != beforeN {
		t.Fatalf("bare N after closing QA did not restore Space Home shortcut: view=%v passedN=%d->%d",
			a.home.morphView, beforeN, passed[ui.KeyN])
	}

	// 6. Space Home Esc does not shadow global Esc when no folder/footprint is open,
	// yet still dismisses footprint when open.
	a.setMorphView(homeMorphFAB, homeActNote)
	a.picks = map[string]bool{"Welcome.md": true}
	a.picksSpace = a.state.ActiveSpace().ID
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(a.picks) != 0 {
		t.Fatalf("Space Home shadowed global Escape when no drawer/footprint was open: picks=%v", a.picks)
	}
	a.home.footprintOpen = true
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.home.footprintOpen {
		t.Fatal("Escape did not close Space Home footprint panel")
	}

	// 7. Arrow navigation + Enter in homeMorphMenu confirms the highlighted action.
	a.setMorphView(homeMorphMenu, homeActNote)
	a.home.morphMenuIdx = 0
	a.modelChanged()
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.home.morphView != homeMorphComposer || a.home.morphAction != homeActDoc {
		t.Fatalf("Enter in homeMorphMenu did not open highlighted action: view=%v action=%v",
			a.home.morphView, a.home.morphAction)
	}
}
