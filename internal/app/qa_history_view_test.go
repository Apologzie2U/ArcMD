package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/space"
	"github.com/egoist/mygo/ui"
)

func openQAPanelForTest(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	if !a.qa.open {
		a.toggleQA()
	}
	tt.Frame()
	tt.Advance(slide)
	tt.Frame()
}

func seedHistorySessions(t *testing.T, a *App, spaceID string, now time.Time) {
	t.Helper()
	a.qa.disablePersist = false
	store, ok := a.qaHistoryStore()
	if !ok {
		t.Fatal("qaHistoryStore unavailable")
	}
	sessions := []*agent.StoredSession{
		{
			SessionID: "sess-older",
			SpaceID:   spaceID,
			Title:     "更早的架构复盘",
			Mode:      agent.ModeAssistant,
			CreatedAt: now.AddDate(0, 0, -45),
			UpdatedAt: now.AddDate(0, 0, -45),
			Turns: []agent.StoredTurn{
				{Question: "复盘一下之前的架构决策", Answer: "## 架构结论\n\n采用纯 Go 原生渲染。"},
			},
		},
		{
			SessionID: "sess-yesterday",
			SpaceID:   spaceID,
			Title:     "昨天讨论的部署方案",
			Mode:      agent.ModeAssistant,
			CreatedAt: now.AddDate(0, 0, -1),
			UpdatedAt: now.AddDate(0, 0, -1),
			Turns: []agent.StoredTurn{
				{Question: "上线前部署清单有哪些？", Answer: "### 部署步骤\n\n1. 交叉编译\n2. 跑全量测试"},
			},
		},
		{
			SessionID: "sess-today",
			SpaceID:   spaceID,
			Title:     "今天的性能排查",
			Mode:      agent.ModeAssistant,
			CreatedAt: now.Add(-10 * time.Minute),
			UpdatedAt: now.Add(-5 * time.Minute),
			Turns: []agent.StoredTurn{
				{Question: "为什么列表滚动掉帧？", Answer: "## 排查结果\n\n开启按行虚拟化后恢复 120Hz。"},
			},
		},
	}
	for i, sess := range sessions {
		setActive := i == len(sessions)-1
		if err := store.SaveSession(sess, setActive); err != nil {
			t.Fatalf("SaveSession(%s): %v", sess.SessionID, err)
		}
	}
	// Reset in-memory caches so qaSession / qaSessionList reload from disk.
	delete(a.qa.sessions, spaceID)
	delete(a.qa.sessionLists, spaceID)
	delete(a.qa.listsLoaded, spaceID)
}

func TestQAHistoryDrawerOpenCloseAndEmptyState(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Resize(1200, 760)
	openQAPanelForTest(t, a, tt)

	// Empty conversation must not render the floating conversation outline.
	if _, ok := tt.Find("对话大纲"); ok {
		t.Fatal("empty conversation should not render 对话大纲")
	}

	// Open history drawer from header button.
	if err := tt.Click("历史对话"); err != nil {
		t.Fatalf("click 历史对话: %v", err)
	}
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if !a.qa.historyOpen {
		t.Fatal("clicking 历史对话 did not open drawer")
	}
	if !tt.HasText("还没有历史对话，从新对话开始吧") {
		t.Fatalf("empty state text missing; texts=%q", tt.Texts())
	}

	// Clicking the right-edge scrim closes the drawer and plays its exit transition.
	scrimRect, ok := tt.Find("关闭历史对话")
	if !ok {
		t.Fatal("scrim not found")
	}
	tt.ClickAt(ui.Point{X: scrimRect.X + scrimRect.W - 10, Y: scrimRect.Y + scrimRect.H/2})
	tt.Frame()
	if a.qa.historyOpen {
		t.Fatal("clicking outside scrim did not close history drawer")
	}
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	if !tt.FrameRequested() {
		t.Fatal("expected exit transition frames while history drawer slides closed")
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("关闭历史对话"); ok {
		t.Fatal("history scrim still present after exit animation completed")
	}

	// Re-open and press Esc to close.
	if err := tt.Click("历史对话"); err != nil {
		t.Fatalf("re-open 历史对话: %v", err)
	}
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if !a.qa.historyOpen {
		t.Fatal("drawer did not reopen")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.qa.historyOpen {
		t.Fatal("Escape did not close history drawer")
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
}

func TestQAHistoryDrawerGroupsSearchPinSwitchAndDelete(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Resize(1280, 800)
	tt.Frame()
	sp := a.state.ActiveSpace()
	seedHistorySessions(t, a, sp.ID, a.now)

	openQAPanelForTest(t, a, tt)

	// Active loaded session has turns, so qaThreadTOC is mounted inside qaBody.
	s := a.qaSession(sp.ID)
	if s.id != "sess-today" || len(s.turns) == 0 {
		t.Fatalf("expected sess-today loaded, got id=%q turns=%d", s.id, len(s.turns))
	}
	if _, ok := tt.Find("对话大纲"); !ok {
		t.Fatal("active conversation with turns did not render 对话大纲 inside qaBody")
	}

	// Open history drawer and verify recency buckets.
	if err := tt.Click("历史对话"); err != nil {
		t.Fatalf("open drawer: %v", err)
	}
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	for _, want := range []string{"今天", "昨天", "更早", "今天的性能排查", "昨天讨论的部署方案", "更早的架构复盘"} {
		if !tt.HasText(want) {
			t.Fatalf("drawer missing %q; texts=%q", want, tt.Texts())
		}
	}

	// Inline search filtering, empty search state, and Esc to exit search without closing drawer.
	if err := tt.Click("搜索对话"); err != nil {
		t.Fatalf("click 搜索对话: %v", err)
	}
	tt.Frame()
	if !a.qa.historySearchOpen {
		t.Fatal("historySearchOpen should be true")
	}
	tt.Type("部署")
	tt.Frame()
	if !tt.HasText("昨天讨论的部署方案") || tt.HasText("更早的架构复盘") {
		t.Fatalf("search did not filter list; texts=%q", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("完全不存在的关键词xyz")
	tt.Frame()
	if !tt.HasText("没有匹配的对话") {
		t.Fatalf("empty search message missing; texts=%q", tt.Texts())
	}

	// First Escape exits search mode and keeps drawer open.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.qa.historySearchOpen || a.qa.historyQuery != "" {
		t.Fatalf("first Esc did not exit search: open=%v query=%q", a.qa.historySearchOpen, a.qa.historyQuery)
	}
	if !a.qa.historyOpen {
		t.Fatal("first Esc should keep drawer open after exiting search")
	}
	if !tt.HasText("更早的架构复盘") {
		t.Fatal("exiting search did not restore full list")
	}

	// Pinning an inactive session moves it to 置顶 without switching active session or closing drawer.
	olderRect, ok := tt.Find("更早的架构复盘")
	if !ok {
		t.Fatal("could not find 更早的架构复盘 row")
	}
	tt.MoveTo(ui.Point{X: olderRect.X + olderRect.W/2, Y: olderRect.Y + olderRect.H/2})
	tt.Frame()
	if err := tt.Click("置顶对话"); err != nil {
		t.Fatalf("click 置顶对话: %v", err)
	}
	tt.Frame()
	if !a.qa.historyOpen {
		t.Fatal("pinning should not close drawer")
	}
	if a.qaSession(sp.ID).id != "sess-today" {
		t.Fatalf("pinning switched active session to %q", a.qaSession(sp.ID).id)
	}
	if !tt.HasText("置顶") {
		t.Fatalf("pinned bucket header missing after pin; texts=%q", tt.Texts())
	}

	// Unpin works without switching session.
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("click 取消置顶: %v", err)
	}
	tt.Frame()
	if a.qaSession(sp.ID).id != "sess-today" {
		t.Fatalf("unpinning switched active session to %q", a.qaSession(sp.ID).id)
	}

	// Clicking another session switches conversation and closes the drawer.
	if err := tt.Click("昨天讨论的部署方案"); err != nil {
		t.Fatalf("click session to switch: %v", err)
	}
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if a.qa.historyOpen {
		t.Fatal("switching session did not close drawer")
	}
	if got := a.qaSession(sp.ID).id; got != "sess-yesterday" {
		t.Fatalf("active session after switch = %q, want sess-yesterday", got)
	}
	if !tt.HasText("上线前部署清单有哪些？") {
		t.Fatalf("switched conversation turns not rendered; texts=%q", tt.Texts())
	}

	// Re-open drawer, trigger delete modal on active session, cancel first.
	if err := tt.Click("历史对话"); err != nil {
		t.Fatalf("re-open drawer for delete: %v", err)
	}
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	yRect, ok := tt.Find("昨天讨论的部署方案")
	if !ok {
		t.Fatal("could not find active session row in drawer")
	}
	tt.MoveTo(ui.Point{X: yRect.X + yRect.W/2, Y: yRect.Y + yRect.H/2})
	tt.Frame()
	if err := tt.Click("删除对话"); err != nil {
		t.Fatalf("click row delete button: %v", err)
	}
	tt.Frame()
	if a.qa.historyDeleteID != "sess-yesterday" {
		t.Fatalf("delete prompt id = %q, want sess-yesterday", a.qa.historyDeleteID)
	}
	if !tt.HasText("删除对话？") {
		t.Fatalf("delete confirmation modal did not render; texts=%q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel delete: %v", err)
	}
	tt.Frame()
	if a.qa.historyDeleteID != "" {
		t.Fatal("cancel did not clear delete prompt")
	}
	if a.qaSession(sp.ID).id != "sess-yesterday" {
		t.Fatal("canceling delete should not remove active session")
	}

	// Trigger delete modal again and confirm deletion: active session resets to a new blank chat.
	yRect, ok = tt.Find("昨天讨论的部署方案")
	if !ok {
		t.Fatal("active session row missing after cancel")
	}
	tt.MoveTo(ui.Point{X: yRect.X + yRect.W/2, Y: yRect.Y + yRect.H/2})
	tt.Frame()
	if err := tt.Click("删除对话"); err != nil {
		t.Fatalf("click row delete button second time: %v", err)
	}
	tt.Frame()
	if err := tt.Click("删除对话"); err != nil {
		t.Fatalf("click modal confirm delete: %v", err)
	}
	tt.Frame()
	if a.qa.historyDeleteID != "" {
		t.Fatal("confirming delete did not close modal")
	}
	if cur := a.qaSession(sp.ID); cur.id != "" || len(cur.turns) != 0 {
		t.Fatalf("deleting active session should switch to blank chat, got id=%q turns=%d", cur.id, len(cur.turns))
	}
	if tt.HasText("昨天讨论的部署方案") {
		t.Fatal("deleted session still shown in drawer")
	}

	// Close drawer via Escape and confirm empty conversation hides 对话大纲.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.qa.historyOpen {
		t.Fatal("Esc did not close drawer")
	}
	if _, ok := tt.Find("对话大纲"); ok {
		t.Fatal("blank session after deleting active chat should not render 对话大纲")
	}
}

func TestQAHistoryDrawerDarkAndLightModes(t *testing.T) {
	a, tt := qaApp(t, &scripted{})
	tt.Resize(1100, 720)
	tt.Frame()
	sp := a.state.ActiveSpace()
	seedHistorySessions(t, a, sp.ID, a.now)
	openQAPanelForTest(t, a, tt)

	// Render light mode with drawer open.
	a.openQAHistory(sp.ID)
	tt.Frame()
	if !tt.HasText("今天的性能排查") {
		t.Fatal("light mode drawer did not render session")
	}

	// Switch space theme to dark mode and render with drawer + delete modal open.
	sp.Theme.Appearance = space.AppearanceDark
	a.modelChanged()
	tt.Frame()
	if !a.look.Dark {
		t.Fatal("expected dark look")
	}
	a.qa.historyDeleteSpace = sp.ID
	a.qa.historyDeleteID = "sess-today"
	a.qa.historyDeleteTitle = "今天的性能排查"
	a.modelChanged()
	tt.Frame()
	if !tt.HasText("删除对话？") {
		t.Fatal("dark mode delete modal did not render")
	}
	a.clearQAHistoryDeletePrompt()
	a.closeQAHistory()
	tt.Frame()
}

func TestQAHistoryAndTOCSnapshot(t *testing.T) {
	dir := snapshotDir(t, "set ARCMD_SNAPSHOT to render QA history drawer and expanded TOC")

	setup := func(t *testing.T, dark bool, w, h int) (*App, *ui.Tester, string) {
		t.Helper()
		a, tt := qaApp(t, &scripted{})
		tt.Resize(float32(w), float32(h))
		if dark {
			tt.SetDark(true)
		}
		tt.Frame()
		sp := a.state.ActiveSpace()
		if dark {
			sp.Theme.Appearance = space.AppearanceDark
		}
		seedHistorySessions(t, a, sp.ID, a.now)
		// Add an extra pinned session and multiple turns on the active session for rich visual coverage.
		store, ok := a.qaHistoryStore()
		if !ok {
			t.Fatal("qaHistoryStore unavailable")
		}
		pinnedSess := &agent.StoredSession{
			SessionID: "sess-pinned",
			SpaceID:   sp.ID,
			Title:     "Q4 产品发布路线与核心里程碑",
			Mode:      agent.ModeAssistant,
			CreatedAt: a.now.AddDate(0, 0, -5),
			UpdatedAt: a.now.AddDate(0, 0, -5),
			Turns: []agent.StoredTurn{
				{Question: "总结 Q4 里程碑", Answer: "## 里程碑\n\n完成离线多会话历史与大纲导航。"},
			},
		}
		if err := store.SaveSession(pinnedSess, false); err != nil {
			t.Fatalf("SaveSession(pinned): %v", err)
		}
		if _, err := store.TogglePin(sp.ID, "sess-pinned"); err != nil {
			t.Fatalf("TogglePin: %v", err)
		}
		delete(a.qa.sessionLists, sp.ID)
		delete(a.qa.listsLoaded, sp.ID)

		openQAPanelForTest(t, a, tt)
		s := a.qaSession(sp.ID)
		s.turns = append(s.turns,
			&qaTurn{
				question: "如何避免长对话里快速定位到之前的回答？",
				answer:   "## 右侧悬浮对话大纲\n\n平时只露出贴边刻度短线，悬停后展开半透明浮卡并支持一键平滑跳转。",
			},
			&qaTurn{
				question: "流式输出中途切换历史会话会不会串写？",
				answer:   "## 会话隔离与竞态防护\n\n切换前取消旧流、拒绝未决审批，并通过单 worker FIFO 持久化队列按 sessionID 隔离写盘。",
			},
		)
		tt.Frame()
		tt.Advance(240 * time.Millisecond)
		tt.Frame()
		return a, tt, sp.ID
	}

	for _, mode := range []string{"light", "dark"} {
		dark := mode == "dark"
		t.Run("drawer-"+mode, func(t *testing.T) {
			a, tt, spID := setup(t, dark, 1280, 800)
			a.openQAHistory(spID)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "qa-history-drawer-"+mode+".png"), tt)
		})
		t.Run("toc-expanded-"+mode, func(t *testing.T) {
			_, tt, _ := setup(t, dark, 1280, 800)
			tocRect, ok := tt.Find("对话大纲")
			if !ok {
				t.Fatal("对话大纲 not found for snapshot")
			}
			tt.MoveTo(ui.Point{X: tocRect.X + tocRect.W/2, Y: tocRect.Y + tocRect.H/2})
			tt.Frame()
			tt.Advance(150 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "qa-toc-mid-"+mode+".png"), tt)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "qa-toc-expanded-"+mode+".png"), tt)
		})
	}

	t.Run("drawer-narrow", func(t *testing.T) {
		a, tt, spID := setup(t, false, 640, 520)
		a.openQAHistory(spID)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "qa-history-drawer-narrow.png"), tt)
	})

	t.Run("drawer-search", func(t *testing.T) {
		a, tt, spID := setup(t, false, 1280, 800)
		a.openQAHistory(spID)
		a.qa.historySearchOpen = true
		tt.Type("部署")
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "qa-history-drawer-search.png"), tt)
	})

	t.Run("delete-modal", func(t *testing.T) {
		a, tt, spID := setup(t, false, 1280, 800)
		a.openQAHistory(spID)
		a.qa.historyDeleteSpace = spID
		a.qa.historyDeleteID = "sess-yesterday"
		a.qa.historyDeleteTitle = "昨天讨论的部署方案"
		a.modelChanged()
		tt.Frame()
		tt.Advance(240 * time.Millisecond)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "qa-history-delete-modal.png"), tt)
	})
}
