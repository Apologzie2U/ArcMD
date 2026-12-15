package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/prefs"
	"github.com/Ciao1019/ArcMD/internal/uitest"
	"github.com/Ciao1019/ArcMD/internal/vault"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func newPetTestApp(t testing.TB) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTestApp(t)
	a.prefs.PetHidden = false
	a.modelChanged()
	tt.Frame()
	return a, tt
}

func openWritingDocForPet(t testing.TB, a *App, tt *ui.Tester, md string) {
	t.Helper()
	if err := vault.Write(root(a), "PetNote.md", md); err != nil {
		t.Fatal(err)
	}
	a.refreshTree()
	a.open("PetNote.md")
	focusDocument(a, tt)
}

func TestPetDefaultEnabledOnNewApp(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{
		ConfigDir:    filepath.Join(dir, "config"),
		DocumentsDir: filepath.Join(dir, "docs"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.closePlugins)
	if a.prefs.PetHidden {
		t.Fatalf("expected PetHidden to be false by default on new App")
	}
}

func TestPetIdleSmoothHeadTurn(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 环顾四周\n\n")
	epoch := a.pet.animation.epoch
	if epoch.IsZero() {
		t.Fatal("expected initialized animation epoch")
	}

	var seq []uint8
	prev := uint8(255)
	for el := 9800 * time.Millisecond; el <= 20400*time.Millisecond; el += 40 * time.Millisecond {
		now := epoch.Add(el)
		cell := a.petPoseAt(now, petIdle).cell
		if cell != prev {
			seq = append(seq, cell)
			prev = cell
		}
	}

	want := []uint8{
		petCellIdle,
		petCellTurnL1, petCellTurnL2, petCellTurnL1, petCellIdle,
		petCellBlink, petCellIdle,
		petCellTurnR1, petCellTurnR2, petCellTurnR1, petCellIdle,
	}
	if len(seq) != len(want) {
		t.Fatalf("idle head-turn sequence mismatch: got %v, want %v", seq, want)
	}
	for i := range want {
		if seq[i] != want[i] {
			t.Fatalf("idle head-turn step %d mismatch: got %v, want %v", i, seq, want)
		}
	}
}

func TestPetCalmPerKeyAndAutonomousYarnAndStroll(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 笔记\n\n")

	// Individual typing inputs keep the pet quietly idle without twitching or bubbles.
	for _, fn := range []func(){
		func() { tt.Type("a") },
		func() { tt.Key(0, ui.KeyEnter) },
		func() { tt.Key(0, ui.KeyBackspace) },
	} {
		fn()
		tt.Frame()
		if got := a.petMoodAt(a.petNow()); got != petIdle {
			t.Fatalf("individual input should stay calm petIdle, got %v", got)
		}
		pose := a.pet.animation.shown
		if pose.bob != 0 || pose.lean != 0 || pose.squash != 0 {
			t.Fatalf("idle pose should have zero synthetic distortion, got %+v", pose)
		}
	}

	// Sustained writing reaches petStartActKeys (10) and quietly starts seated yarn play.
	for range petStartActKeys - 2 {
		tt.Type("b")
	}
	tt.Frame()
	if a.pet.act != petActYarn {
		t.Fatalf("expected petActYarn after %d writing inputs, got act=%v", petStartActKeys, a.pet.act)
	}
	if a.pet.bubbleText != "" {
		t.Fatalf("expected calm seated yarn play without auto bubble spam, got %q", a.pet.bubbleText)
	}

	// Keep writing past yarn duration -> long calm rest -> slow stroll.
	tt.Advance(petYarnDur)
	tt.Type("c")
	tt.Frame()
	if a.pet.act != petActRest {
		t.Fatalf("expected petActRest after yarn, got %v", a.pet.act)
	}

	tt.Advance(petRestDur)
	tt.Type("d")
	tt.Frame()
	if a.pet.act != petActStroll {
		t.Fatalf("expected petActStroll after rest, got %v", a.pet.act)
	}
	if a.pet.bubbleText != "" {
		t.Fatalf("expected stroll without auto bubble spam, got %q", a.pet.bubbleText)
	}
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	fs := a.petMoodAt(a.petNow())
	if fs != petWalking {
		t.Fatalf("expected a walking pose while strolling, got %v", fs)
	}
	if a.pet.strollOffset == 0 || a.pet.strollVel == 0 {
		t.Fatalf("expected non-zero smooth strollOffset and strollVel while strolling, got off=%v vel=%v", a.pet.strollOffset, a.pet.strollVel)
	}
	if a.pet.animation.shown.facing >= 0 {
		t.Fatalf("expected smooth pose to turn left (< 0), got %v", a.pet.animation.shown.facing)
	}

	// Burst delete (>= 6 deletes within 1.5s) briefly shows startled expression.
	for range petDeleteThreshold {
		tt.Advance(40 * time.Millisecond)
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petStartled {
		t.Fatalf("expected petStartled after burst delete, got %v", got)
	}

	// Source mode typing also activates writing companion activity.
	tt.Advance(petDeleteOopsDur + 100*time.Millisecond)
	a.pet.clearActivity()
	a.pet.writeStreak = 0
	a.toggleSource()
	tt.Frame()
	if a.doc == nil || !a.doc.source {
		t.Fatalf("expected source mode active")
	}
	if r, ok := tt.Find("Markdown 源码编辑器"); ok {
		tt.ClickAt(ui.Point{X: r.X + 40, Y: r.Y + 40})
	}
	tt.Frame()
	for range petStartActKeys {
		tt.Type("x")
	}
	tt.Frame()
	if a.pet.act != petActYarn {
		t.Fatalf("expected source mode typing to start yarn-play, got %v", a.pet.act)
	}
}

func TestPetPokeKeepsEditorFocusedAndSpawnsHearts(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 焦点测试\n\nhello ")

	if err := tt.Click("小海狸伙伴"); err != nil {
		t.Fatalf("click pet: %v", err)
	}
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petHappy {
		t.Fatalf("expected petHappy after click, got %v", got)
	}
	if a.pet.bubbleText == "" {
		t.Fatalf("expected non-empty bubble text after poke")
	}
	hasHeart := false
	for _, pt := range a.pet.particles {
		if pt.kind == petParticleHeart {
			hasHeart = true
			break
		}
	}
	if !hasHeart {
		t.Fatalf("expected heart particles after poke")
	}

	// Clicking the beaver must NOT steal focus from the editor.
	tt.Type("world")
	tt.Frame()
	md := editor.ExportMarkdown(a.doc.ed.Committed())
	if !strings.Contains(md, "world") {
		t.Fatalf("expected editor to keep focus and receive typed text, got %q", md)
	}
}

func TestPetDragPersistsAndDoubleClickResets(t *testing.T) {
	a, tt := newPetTestApp(t)
	info, ok := tt.AccessNamed("小海狸伙伴")
	if !ok {
		t.Fatalf("pet access element not found")
	}
	startX := info.Bounds.X + info.Bounds.W/2
	startY := info.Bounds.Y + info.Bounds.H/2

	tt.Press(ui.Point{X: startX, Y: startY}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: startX - 140, Y: startY - 120})
	tt.Frame()
	tt.Release(ui.Point{X: startX - 140, Y: startY - 120})
	tt.Frame()

	if !a.prefs.PetCustomPos {
		t.Fatalf("expected PetCustomPos true after drag")
	}
	savedX, savedY := a.prefs.PetPosX, a.prefs.PetPosY
	if savedX >= 0.99 || savedY >= 0.99 {
		t.Fatalf("expected custom normalized position away from bottom-right, got (%v, %v)", savedX, savedY)
	}

	// Verify persisted to prefs.json.
	reloaded, err := a.prefStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.PetCustomPos || reloaded.PetPosX != savedX || reloaded.PetPosY != savedY {
		t.Fatalf("persisted prefs mismatch: got (%v, %v, %v), want (true, %v, %v)",
			reloaded.PetCustomPos, reloaded.PetPosX, reloaded.PetPosY, savedX, savedY)
	}

	// Double-click resets back to default corner.
	movedInfo, ok := tt.AccessNamed("小海狸伙伴")
	if !ok {
		t.Fatalf("pet access element not found after move")
	}
	cx := movedInfo.Bounds.X + movedInfo.Bounds.W/2
	cy := movedInfo.Bounds.Y + movedInfo.Bounds.H/2
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Advance(100 * time.Millisecond)
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.Frame()
	if a.prefs.PetCustomPos {
		t.Fatalf("expected double-click to reset PetCustomPos to false")
	}
	if !tt.HasText("回到角落啦") {
		t.Fatalf("expected reset bubble text, texts=%q", tt.Texts())
	}

	// Also verify resetPetPosition resets a custom position.
	a.prefs.PetCustomPos = true
	a.prefs.PetPosX = 0.25
	a.prefs.PetPosY = 0.30
	a.resetPetPosition()
	if a.prefs.PetCustomPos || a.prefs.PetPosX != 0 || a.prefs.PetPosY != 0 {
		t.Fatalf("resetPetPosition did not clear custom pos")
	}
}

func TestPetSleepAndWakeOnTyping(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 小憩\n\n")

	// Just entering sleep passes through drowsy sitting and half-curled transition frames.
	untilSleep := petSleepDelay - a.petNow().Sub(a.pet.lastActivityAt)
	tt.Advance(untilSleep + 80*time.Millisecond)
	tt.Frame()
	if got := a.pet.animation.shown.cell; got != petCellTransSleep0 {
		t.Fatalf("expected petCellTransSleep0 when starting to doze off, got %d", got)
	}
	for _, pt := range a.pet.particles {
		if pt.kind == petParticleZ {
			t.Fatalf("did not expect Zzz particle before curling down")
		}
	}

	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if got := a.pet.animation.shown.cell; got != petCellTransSleep1 {
		t.Fatalf("expected petCellTransSleep1 halfway curling down, got %d", got)
	}

	tt.Advance(600 * time.Millisecond)
	tt.Frame()

	f := a.petMoodAt(a.petNow())
	if f != petSleeping {
		t.Fatalf("expected sleep frame after >35.5s idle, got %v", f)
	}
	if c := a.pet.animation.shown.cell; c != petCellSleep1 && c != petCellSleep2 {
		t.Fatalf("expected curled sleeping sprite cell (%d or %d), got %d", petCellSleep1, petCellSleep2, c)
	}
	if petCellSleep1 != 12 || petCellYarn5 != 23 || petCellWalk5 != 29 || petCellConcerned != 32 {
		t.Fatalf("sprite cell enum indices invalid: sleep=%d yarn5=%d walk5=%d concerned=%d",
			petCellSleep1, petCellYarn5, petCellWalk5, petCellConcerned)
	}
	hasZ := false
	for _, pt := range a.pet.particles {
		if pt.kind == petParticleZ {
			hasZ = true
			break
		}
	}
	if !hasZ {
		t.Fatalf("expected Zzz sleep particle after curling down")
	}

	// Typing wakes through TransSleep1 -> TransSleep0 -> Idle.
	tt.Type("hi")
	tt.Frame()
	if a.pet.wasSleeping {
		t.Fatalf("expected typing to wake beaver from sleep")
	}
	if !tt.HasText("唔…醒来继续干活！") {
		t.Fatalf("expected wake bubble text, texts=%q", tt.Texts())
	}
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if got := a.pet.animation.shown.cell; got != petCellTransSleep1 {
		t.Fatalf("expected wake transition start at petCellTransSleep1, got %d", got)
	}
	tt.Advance(190 * time.Millisecond)
	tt.Frame()
	if got := a.pet.animation.shown.cell; got != petCellTransSleep0 {
		t.Fatalf("expected wake transition mid at petCellTransSleep0, got %d", got)
	}
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	if got := a.pet.animation.shown.cell; got != petCellIdle {
		t.Fatalf("expected wake transition to settle at petCellIdle, got %d", got)
	}
}

func TestPetAIStates(t *testing.T) {
	a, tt := newPetTestApp(t)
	sp := a.state.ActiveSpace()
	s := a.qaSession(sp.ID)
	turn := &qaTurn{question: "总结一下", running: true, thinking: true}
	s.turns = []*qaTurn{turn}
	a.modelChanged()
	tt.Frame()

	if got := a.petMoodAt(a.petNow()); got != petThinking {
		t.Fatalf("expected petThinking, got %v", got)
	}

	turn.thinking = false
	turn.answer = "正在为你整理"
	turn.revealing = true
	a.modelChanged()
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petStreaming {
		t.Fatalf("expected petStreaming, got %v", got)
	}

	turn.revealing = false
	a.finishQA(s, turn, nil, nil)
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petCelebrating {
		t.Fatalf("expected petCelebrating, got %v", got)
	}

	turn2 := &qaTurn{question: "失败测试", running: true}
	s.turns = append(s.turns, turn2)
	a.finishQA(s, turn2, nil, errors.New("network error"))
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petConcerned {
		t.Fatalf("expected petConcerned, got %v", got)
	}
}

func TestPetTogglesSettingsContextMenuAndPalette(t *testing.T) {
	a, tt := newPetTestApp(t)

	// Right-click menu hides beaver.
	if err := tt.RightClick("小海狸伙伴"); err != nil {
		t.Fatalf("right click pet: %v", err)
	}
	tt.Frame()
	if err := uitest.ChooseMenuItem(tt, "隐藏小海狸"); err != nil {
		t.Fatalf("choose 隐藏小海狸: %v", err)
	}
	tt.Frame()
	if !a.prefs.PetHidden {
		t.Fatalf("expected PetHidden true after context menu hide")
	}

	// Settings general tab toggle brings it back.
	a.openSettings(tabGeneral)
	scrollSettingsTo(t, tt, "显示小海狸伙伴")
	if err := tt.Click("显示小海狸伙伴"); err != nil {
		t.Fatalf("click settings toggle: %v", err)
	}
	tt.Frame()
	if a.prefs.PetHidden {
		t.Fatalf("expected PetHidden false after settings toggle")
	}
	a.settingsOpen = false
	tt.Frame()

	// Command palette commands work.
	a.openPalette()
	tt.Frame()
	tt.Type("摸摸小海狸")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petHappy {
		t.Fatalf("expected petHappy from palette, got %v", got)
	}

	a.openPalette()
	tt.Frame()
	tt.Type("隐藏小海狸伙伴")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.prefs.PetHidden {
		t.Fatalf("expected PetHidden true after palette hide")
	}
}

func TestPetReduceMotionSkipsMotionStrollAndParticles(t *testing.T) {
	a, tt := newPetTestApp(t)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if err := tt.Click("小海狸伙伴"); err != nil {
		t.Fatalf("click pet under reduce motion: %v", err)
	}
	tt.Frame()

	if got := a.petMoodAt(a.petNow()); got != petHappy {
		t.Fatalf("expected static frame petHappy under reduce motion, got %v", got)
	}
	if len(a.pet.particles) != 0 {
		t.Fatalf("expected zero particles under reduce motion, got %d", len(a.pet.particles))
	}
	pose := a.pet.animation.shown
	tt.Advance(340 * time.Millisecond)
	if got := a.pet.animation.shown; got != pose {
		t.Fatalf("reduced motion changed pose: %+v -> %+v", pose, got)
	}

	// ReduceMotion skips strolling.
	a.pet.actCycle = 1
	a.petStartNextActivity(a.petNow(), 16, 800, 750, false)
	if a.pet.act != petActRest || a.pet.strollOffset != 0 {
		t.Fatalf("expected ReduceMotion to turn stroll into rest with 0 offset, got act=%v off=%v", a.pet.act, a.pet.strollOffset)
	}
}

func TestPrefsNormalizePetPos(t *testing.T) {
	p := &prefs.Prefs{PetCustomPos: true, PetPosX: -0.5, PetPosY: 2.0}
	s := prefs.Store{Path: filepath.Join(t.TempDir(), "prefs.json")}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.PetPosX != 0 || got.PetPosY != 1 {
		t.Fatalf("expected clamped pos (0,1), got (%v,%v)", got.PetPosX, got.PetPosY)
	}
}

// Compare the normal paint path with duplicate layout/paint samples and a
// missed refresh. Neither walk distance nor frame playback may drift.
func TestPetMotionIndependentOfRefresh(t *testing.T) {
	a, _ := newPetTestApp(t)
	start := a.services.Now()
	type sample struct {
		offset, speed float32
		pose          petPose
	}
	run := func(act petActivity, step time.Duration, duplicate bool) sample {
		a.pet = beaverPet{lastActivityAt: start, lastWriteAt: start}
		if act == petActStroll {
			a.pet.actCycle = 1
		}
		a.petStartNextActivity(start, 16, 850, 800, act == petActYarn)
		paint := func(el time.Duration) sample {
			now := start.Add(el)
			a.petAdvance(now, 16, 850, 800)
			pose := a.petPoseAt(now, a.petMoodAt(now))
			return sample{a.pet.strollOffset, a.pet.strollVel, pose}
		}
		const end = 1620 * time.Millisecond
		for el := time.Duration(0); el < end; el += step {
			if duplicate && el > time.Second && el < 1240*time.Millisecond {
				continue
			}
			first := paint(el)
			if duplicate && paint(el) != first {
				t.Fatalf("extra paint changed %v at %v", act, el)
			}
		}
		return paint(end)
	}
	for _, act := range []petActivity{petActYarn, petActStroll} {
		want := run(act, time.Second/60, false)
		for _, step := range []time.Duration{time.Second / 30, time.Second / 120, 73 * time.Millisecond} {
			if got := run(act, step, true); got != want {
				t.Fatalf("%v at cadence %v: got %+v, want %+v", act, step, got, want)
			}
		}
	}
}

func TestPetInterruptedPlayAndRepeatedPokes(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# Writing\n\n")
	for range petStartActKeys {
		tt.Type("a")
	}
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	before := a.pet.animation.shown
	yarnElapsed := a.petNow().Sub(a.pet.actStarted)

	a.petPoke(a.petNow())
	tt.Frame()
	if got := a.pet.animation.shown; got != before {
		t.Fatalf("poke jumped from %+v to %+v", before, got)
	}
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	between := a.pet.animation.shown
	if between == before || a.petNow().Sub(a.pet.actStarted) != yarnElapsed {
		t.Fatalf("interrupted play: pose %+v, yarn elapsed %v -> %v", between, yarnElapsed, a.petNow().Sub(a.pet.actStarted))
	}

	a.petPoke(a.petNow())
	tt.Frame()
	if a.pet.animation.shown != between {
		t.Fatal("second poke snapped to the start of the hop")
	}
	tt.Advance(petHappyDur + 350*time.Millisecond)
	tt.Frame()
	if a.petMoodAt(a.petNow()) != petPlaying || a.petNow().Sub(a.pet.actStarted) <= yarnElapsed {
		t.Fatal("play did not resume after the second poke")
	}
}

func TestPetSeatedYarnCyclesAllSixFramesAndStaysGrounded(t *testing.T) {
	a, tt := newPetTestApp(t)
	tt.Resize(480, 360)
	for _, x := range []float32{0, 1} {
		a.pet.clearActivity()
		a.prefs.PetCustomPos, a.prefs.PetPosX = true, x
		a.pet.writeStreak = 0
		for range petStartActKeys {
			a.petOnActivity(editor.ActivityType)
		}
		tt.Frame()
		start := a.pet.actStarted

		// Entry bridge: TransYarn0 -> TransYarn1.
		a.petAdvance(start.Add(60*time.Millisecond), 16, 392, 16+x*376)
		if c := a.petPoseAt(start.Add(60*time.Millisecond), petPlaying).cell; c != petCellTransYarn0 {
			t.Fatalf("edge x=%v expected petCellTransYarn0 entry, got %d", x, c)
		}
		a.petAdvance(start.Add(200*time.Millisecond), 16, 392, 16+x*376)
		if c := a.petPoseAt(start.Add(200*time.Millisecond), petPlaying).cell; c != petCellTransYarn1 {
			t.Fatalf("edge x=%v expected petCellTransYarn1 entry, got %d", x, c)
		}

		// Core 6-frame loop stays grounded with zero distortion.
		seen := map[uint8]bool{}
		for el := petYarnIntroDur; el < petYarnIntroDur+1360*time.Millisecond; el += 40 * time.Millisecond {
			now := start.Add(el)
			a.petAdvance(now, 16, 392, 16+x*376)
			pose := a.petPoseAt(now, petPlaying)
			if a.pet.strollOffset != 0 {
				t.Fatalf("seated yarn play moved pet horizontally: off=%v", a.pet.strollOffset)
			}
			if pose.bob != 0 || pose.lean != 0 || pose.squash != 0 || pose.shiftX != 0 || pose.flipX {
				t.Fatalf("seated yarn play had unwanted distortion or flip at %v: %+v", el, pose)
			}
			seen[pose.cell] = true
		}
		for c := petCellYarn0; c <= petCellYarn5; c++ {
			if !seen[c] {
				t.Fatalf("at edge x=%v missed seated yarn frame %d; seen=%v", x, c, seen)
			}
		}

		// Exit bridge: TransYarn1 -> TransYarn0.
		if c := a.petPoseAt(start.Add(petYarnDur-200*time.Millisecond), petPlaying).cell; c != petCellTransYarn1 {
			t.Fatalf("edge x=%v expected petCellTransYarn1 exit, got %d", x, c)
		}
		if c := a.petPoseAt(start.Add(petYarnDur-60*time.Millisecond), petPlaying).cell; c != petCellTransYarn0 {
			t.Fatalf("edge x=%v expected petCellTransYarn0 exit, got %d", x, c)
		}
	}

	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	pose := a.petPoseAt(a.petNow(), petPlaying)
	if pose.cell != petCellYarn0 {
		t.Fatalf("expected ReduceMotion seated yarn play to hold petCellYarn0, got %d", pose.cell)
	}
}

func TestPetDisplayFramesLeaveLayoutAtRest(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.PetHidden = false
	builds := 0
	tt := ui.NewTester(func() {
		builds++
		ui.Box().Style(style.Grow(1))
		a.petView()
	}, 760, 460)
	for range petStartActKeys {
		a.petOnActivity(editor.ActivityType)
	}
	tt.Frame()
	before, cell := builds, a.pet.animation.shown.cell
	tt.Advance(200 * time.Millisecond)
	if builds != before || a.pet.animation.shown.cell == cell || a.pet.animation.shown == (petPose{}) {
		t.Fatalf("paint-only motion: builds %v -> %v, cell %v -> %v", before, builds, cell, a.pet.animation.shown.cell)
	}
}

func TestPetWalkCycleAndTurnaround(t *testing.T) {
	a, _ := newPetTestApp(t)
	start := a.services.Now()
	a.pet = beaverPet{lastActivityAt: start, lastWriteAt: start, actCycle: 1}
	a.petStartNextActivity(start, 16, 850, 800, false)

	// 1. Stand-up bridge: TransStand0 (front) -> TransStand1 (facing left).
	for _, tc := range []struct {
		el   time.Duration
		cell uint8
		flip bool
	}{
		{60 * time.Millisecond, petCellTransStand0, false},
		{200 * time.Millisecond, petCellTransStand1, true},
	} {
		now := start.Add(tc.el)
		a.petAdvance(now, 16, 850, 800)
		p := a.petPoseAt(now, petWalking)
		if p.cell != tc.cell || p.flipX != tc.flip || a.pet.strollOffset != 0 {
			t.Fatalf("stand-up at %v: got cell=%d flipX=%v off=%v, want cell=%d flipX=%v off=0",
				tc.el, p.cell, p.flipX, a.pet.strollOffset, tc.cell, tc.flip)
		}
	}

	// 2. Outbound leg walking left cycles cleanly through all 6 walk frames with zero synthetic warp.
	seen := map[uint8]bool{}
	stand := petStrollStandDur
	leg := petStrollLegDur
	for el := stand + 100*time.Millisecond; el < stand+leg-100*time.Millisecond; el += 70 * time.Millisecond {
		now := start.Add(el)
		a.petAdvance(now, 16, 850, 800)
		pose := a.petPoseAt(now, petWalking)
		if !pose.flipX || pose.facing >= 0 {
			t.Fatalf("outbound stroll at %v should face left (flipX=true, facing<0), got facing=%v flipX=%v", el, pose.facing, pose.flipX)
		}
		if pose.bob != 0 || pose.lean != 0 || pose.squash != 0 {
			t.Fatalf("6-frame walk should use sprite frames without synthetic distortion, got %+v", pose)
		}
		seen[pose.cell] = true
	}
	for c := petCellWalk0; c <= petCellWalk5; c++ {
		if !seen[c] {
			t.Fatalf("expected walk cycle to visit all 6 frames, missing %d; seen=%v", c, seen)
		}
	}

	// 3. Standing turnaround pause stays upright (TransStand1) and turns smoothly from left to right.
	pauseStart := stand + leg
	for _, tc := range []struct {
		el   time.Duration
		flip bool
	}{
		{pauseStart + 200*time.Millisecond, true},
		{pauseStart + petStrollPause - 200*time.Millisecond, false},
	} {
		now := start.Add(tc.el)
		a.petAdvance(now, 16, 850, 800)
		pausePose := a.petPoseAt(now, petWalking)
		if pausePose.cell != petCellTransStand1 || pausePose.flipX != tc.flip {
			t.Fatalf("standing pause at %v: got %+v, want TransStand1 flipX=%v", tc.el, pausePose, tc.flip)
		}
	}

	// 4. Return leg walks right with flipX == false and positive facing.
	retTime := start.Add(stand + leg + petStrollPause + 800*time.Millisecond)
	a.petAdvance(retTime, 16, 850, 800)
	retPose := a.petPoseAt(retTime, petWalking)
	if retPose.flipX || retPose.facing <= 0 {
		t.Fatalf("return stroll should face right (flipX=false, facing>0), got %+v", retPose)
	}

	// 5. Sit-down bridge at the end: TransStand1 (facing right) -> TransStand0 (front).
	for _, tc := range []struct {
		el   time.Duration
		cell uint8
		flip bool
	}{
		{petStrollDur - 200*time.Millisecond, petCellTransStand1, false},
		{petStrollDur - 60*time.Millisecond, petCellTransStand0, false},
	} {
		now := start.Add(tc.el)
		a.petAdvance(now, 16, 850, 800)
		p := a.petPoseAt(now, petWalking)
		if p.cell != tc.cell || p.flipX != tc.flip {
			t.Fatalf("sit-down at %v: got cell=%d flipX=%v, want cell=%d flipX=%v",
				tc.el, p.cell, p.flipX, tc.cell, tc.flip)
		}
	}
}

func TestAppZeroRepaintsWhenWindowInactiveAndHidden(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 静默测试\n\nHello")

	assertQuiescent := func(phase string, revBefore uint64) {
		t.Helper()
		for _, step := range []time.Duration{
			500 * time.Millisecond,
			time.Second,
			1500 * time.Millisecond,
			2 * time.Second,
			2 * time.Second,
			3 * time.Second,
		} {
			tt.Advance(step)
			if got := a.modelRevision.Peek(); got != revBefore {
				t.Fatalf("%s: modelRevision changed %d -> %d after +%v", phase, revBefore, got, step)
			}
			if tt.FrameRequested() {
				t.Fatalf("%s: unexpected FrameRequested after +%v", phase, step)
			}
		}
	}

	// 1. Inactive (unfocused) window stops all periodic model wakeups and frame requests.
	tt.SetWindowActive(false)
	tt.SetFocused(false)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("inactive window still requested frame after blur flush")
	}
	assertQuiescent("inactive", a.modelRevision.Peek())

	// 2. Reactivating resumes editor, pet, and style.json polling.
	tt.SetWindowActive(true)
	tt.SetFocused(true)
	tt.Frame()
	if err := os.WriteFile(a.styleConfigPath(), []byte(`{"light":{"paper":"#FAF8F5"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(a.styleConfigPath(), ts, ts); err != nil {
		t.Fatal(err)
	}
	revActive := a.modelRevision.Peek()
	tt.Advance(styleConfigPollInterval + 50*time.Millisecond)
	tt.Frame()
	if a.modelRevision.Peek() <= revActive {
		t.Fatalf("expected reactivated window to resume style.json polling")
	}

	// 3. Hidden window stops all periodic model wakeups and frame requests.
	tt.SetWindowHidden(true)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("hidden window still requested frame after hide flush")
	}
	assertQuiescent("hidden", a.modelRevision.Peek())

	// Unhiding resumes cleanly.
	tt.SetWindowHidden(false)
	tt.Frame()
}

func TestPetAnimationDuringDocumentScroll(t *testing.T) {
	for _, tc := range []struct {
		name string
		mood petMood
	}{
		{"playing", petPlaying},
		{"sleeping", petSleeping},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newPetTestApp(t)
			openWritingDocForPet(t, a, tt, strings.Repeat("正文段落。\n\n", 120))
			if tc.mood == petPlaying {
				for range petStartActKeys {
					tt.Type("x")
				}
				tt.Advance(time.Second)
			} else {
				tt.Advance(petSleepDelay + time.Second)
			}
			if mood := a.petMoodAt(a.petNow()); mood != tc.mood {
				t.Fatalf("pet mood = %v, want %v", mood, tc.mood)
			}
			// Both pacing APIs use timers. MyGo's Tester does not expose the
			// frame rate sent to its surface, which is what limits scrolling.
			surfaceRate := reflect.ValueOf(tt).Elem().FieldByName("h").Elem().FieldByName("frameRate")
			if hz := surfaceRate.Float(); hz != 0 {
				t.Fatalf("pet requested a window refresh rate of %g Hz before scrolling", hz)
			}
			at := ui.Point{X: 750, Y: 350}
			for _, dy := range []float32{12, 12, -12, -12} {
				before := a.doc.ed.Scroll.Y()
				tt.Scroll(at, 0, dy)
				if hz := surfaceRate.Float(); hz != 0 {
					t.Fatalf("pet requested a window refresh rate of %g Hz during scrolling", hz)
				}
				if got := a.doc.ed.Scroll.Y() - before; got != dy {
					t.Fatalf("scroll delta = %v, want %v", got, dy)
				}
			}
			lastPaint := a.pet.lastPaintNow
			tt.Advance(100 * time.Millisecond)
			if !a.pet.lastPaintNow.After(lastPaint) || tt.FrameRequested() {
				t.Fatalf("pet paint %v -> %v, next frame requested = %v", lastPaint, a.pet.lastPaintNow, tt.FrameRequested())
			}
		})
	}
}

func TestPetDeepSleepStopsRepaintingWhileWindowActive(t *testing.T) {
	a, tt := newPetTestApp(t)
	openWritingDocForPet(t, a, tt, "# 深度睡眠\n\n")
	a.doc.ed.Focus()
	a.modelChanged()
	tt.Frame()

	untilSleep := petSleepDelay - a.petNow().Sub(a.pet.lastActivityAt)
	tt.Advance(untilSleep + time.Second)
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petSleeping {
		t.Fatalf("expected petSleeping after idle delay, got %v", got)
	}
	if len(a.pet.particles) == 0 {
		t.Fatalf("expected active sleep Zzz particles before deep sleep")
	}

	// After petDeepSleepDelay + particle lifetime (1750ms), sleep settles
	// quietly at 0 FPS so the active window can release its GPU buffers.
	tt.Advance(petDeepSleepDelay + 3*time.Second)
	if len(a.pet.particles) != 0 {
		t.Fatalf("expected zero particles in deep sleep, got %d", len(a.pet.particles))
	}
	if got := a.pet.animation.shown.cell; got != petCellSleep1 {
		t.Fatalf("expected resting cell petCellSleep1 (%d) in deep sleep, got %d", petCellSleep1, got)
	}
	if tt.FrameRequested() {
		t.Fatalf("expected zero FrameRequested in deep sleep")
	}

	beforeFrames := tt.Stats().Frames
	rev := a.modelRevision.Peek()
	if !a.doc.ed.Focused() || a.doc.ed.ReadOnly {
		t.Fatal("expected a focused writing surface in deep sleep")
	}
	for range 5 {
		tt.Advance(2 * time.Second)
		if tt.Stats().Frames != beforeFrames {
			t.Fatalf("expected zero painted frames during active deep sleep, got %d extra", tt.Stats().Frames-beforeFrames)
		}
		if got := a.modelRevision.Peek(); got != rev {
			t.Fatalf("expected unchanged modelRevision (%d) during deep sleep, got %d", rev, got)
		}
		if tt.FrameRequested() {
			t.Fatalf("unexpected FrameRequested during active deep sleep")
		}
	}

	// Poking wakes the beaver immediately back into animated reaction.
	a.petPoke(a.petNow())
	tt.Frame()
	if got := a.petMoodAt(a.petNow()); got != petHappy {
		t.Fatalf("expected petHappy after poking deep-sleeping beaver, got %v", got)
	}
	if !tt.FrameRequested() {
		t.Fatalf("expected FrameRequested after waking deep-sleeping beaver")
	}
}
