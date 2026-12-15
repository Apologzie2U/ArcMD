package app

import (
	"math"
	"time"

	"github.com/Ciao1019/ArcMD/internal/editor"
	"github.com/Ciao1019/ArcMD/internal/i18n"
	"github.com/Ciao1019/ArcMD/internal/textlayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	petDisplaySize = float32(72)
	petMargin      = float32(16)
	petHitPadX     = float32(20)

	petSleepDelay      = 35 * time.Second
	petWriteActiveDur  = 24 * time.Second
	petStartActKeys    = 10
	petDeleteWindow    = 1500 * time.Millisecond
	petDeleteThreshold = 6
	petDeleteCooldown  = 8 * time.Second
	petDeleteOopsDur   = 280 * time.Millisecond
	petHappyDur        = 1300 * time.Millisecond
	petAIDoneDur       = 2600 * time.Millisecond
	petAIErrorDur      = 3000 * time.Millisecond
	petBubbleDur       = 2400 * time.Millisecond
	petDoubleClickGap  = 350 * time.Millisecond

	petYarnIntroDur   = 290 * time.Millisecond
	petYarnOutroDur   = 290 * time.Millisecond
	petYarnDur        = petYarnIntroDur + 5440*time.Millisecond + petYarnOutroDur
	petStrollStandDur = 280 * time.Millisecond
	petStrollLegDur   = 2600 * time.Millisecond
	petStrollPause    = 1100 * time.Millisecond
	petStrollDur      = petStrollStandDur + petStrollLegDur + petStrollPause + petStrollLegDur + petStrollStandDur
	petSleepIntroDur  = 520 * time.Millisecond
	// Let the renderer release idle frame buffers once the sleep animation
	// settles, while still giving a natural drowsy window before going still.
	petDeepSleepDelay = 15 * time.Second
	petWakeDur        = 380 * time.Millisecond
	petRestDur        = 18 * time.Second
	petViewSyncSlice  = 320 * time.Millisecond
)

type petMood uint8

const (
	petIdle petMood = iota
	petPlaying
	petWalking
	petSleeping
	petHappy
	petStartled
	petThinking
	petStreaming
	petCelebrating
	petConcerned
	petCarried
)

type petActivity uint8

const (
	petActNone petActivity = iota
	petActYarn
	petActRest
	petActStroll
)

type petParticleKind uint8

const (
	petParticleHeart petParticleKind = iota
	petParticleZ
	petParticleConfetti
	petParticleDot
)

type petParticle struct {
	kind    petParticleKind
	born    time.Time
	life    time.Duration
	x, y    float32
	vx, vy  float32
	size    float32
	phase   float64
	colorID uint8
	text    string
}

type beaverPet struct {
	viewCtx           *ui.Context
	wakeCanvas        func()
	lastActivityAt    time.Time
	lastWriteAt       time.Time
	lastPaintNow      time.Time
	lastPokeAt        time.Time
	lastClickAt       time.Time
	pokeCount         int
	deleteBurst       []time.Time
	lastDeleteOopsAt  time.Time
	lastDeleteTrigger time.Time
	lastAIDoneAt      time.Time
	lastAIErrorAt     time.Time
	lastWakeAt        time.Time
	wasSleeping       bool

	act             petActivity
	actStarted      time.Time
	actDur          time.Duration
	actCycle        int
	playRequestedAt time.Time
	lastMotionTick  time.Time
	held            bool
	writeStreak     int

	strollFrom, strollTarget, strollOffset, strollVel float32
	walkPhase                                         float64

	animation petAnimator

	bubbleText       string
	bubbleAt         time.Time
	bubbleDur        time.Duration
	cachedBubbleText string
	cachedBubbleLay  *textlayout.TextLayout

	dragging      bool
	dragCurX      float32
	dragCurY      float32
	dragMoved     float32
	dragTilt      float32
	dragTiltStart float32
	lastDragMove  time.Time

	particles        []petParticle
	lastSleepSpawnAt time.Time
	lastThinkSpawnAt time.Time
}

var petPokePhrases = []string{
	"今天也要加油呀！",
	"在认真陪你写字哦~",
	"灵感正在悄悄冒头！",
	"啃一口木头，继续出发！",
	"写累了就伸个懒腰吧~",
	"你敲键盘的样子超酷！",
}

func (a *App) petEnabled() bool {
	return a.prefs == nil || !a.prefs.PetHidden
}

func (a *App) petNow() time.Time {
	if a.pet.viewCtx != nil {
		return a.pet.viewCtx.Now()
	}
	if a.mainCtx != nil {
		return a.mainCtx.Now()
	}
	if a.pet.lastPaintNow.After(a.now) {
		return a.pet.lastPaintNow
	}
	if !a.now.IsZero() {
		return a.now
	}
	return time.Now()
}

func (a *App) togglePet() {
	if a.prefs == nil {
		return
	}
	a.prefs.PetHidden = !a.prefs.PetHidden
	if a.prefs.PetHidden {
		a.pet = beaverPet{}
	} else {
		now := a.petNow()
		a.pet.lastActivityAt = now
		a.pet.wasSleeping = false
		a.petShowBubble(now, "今天也要加油呀！", petBubbleDur)
	}
	a.savePrefs()
}

func (a *App) resetPetPosition() {
	if a.prefs == nil {
		return
	}
	a.prefs.PetCustomPos = false
	a.prefs.PetPosX = 0
	a.prefs.PetPosY = 0
	a.pet.dragging = false
	a.pet.dragTilt = 0
	a.pet.clearActivity()
	a.petShowBubble(a.petNow(), "回到角落啦", 1800*time.Millisecond)
	a.savePrefs()
}

func (p *beaverPet) clearActivity() {
	p.act = petActNone
	p.actStarted = time.Time{}
	p.actDur = 0
	p.strollOffset = 0
	p.strollFrom, p.strollTarget, p.strollVel, p.walkPhase = 0, 0, 0, 0
	p.playRequestedAt = time.Time{}
	p.held = false
}

func (a *App) petShowBubble(now time.Time, msgKey string, dur time.Duration) {
	if msgKey == "" {
		return
	}
	if dur <= 0 {
		dur = petBubbleDur
	}
	a.pet.bubbleText = i18n.T(msgKey)
	a.pet.bubbleAt = now
	a.pet.bubbleDur = dur
	a.modelChanged()
}

func (a *App) petWakeIfSleeping(now time.Time, showBubble bool) {
	p := &a.pet
	if p.wasSleeping {
		p.wasSleeping = false
		p.lastWakeAt = now
		if showBubble {
			a.petShowBubble(now, "唔…醒来继续干活！", 2000*time.Millisecond)
		}
	}
}

func (a *App) petOnActivity(kind editor.InputActivity) {
	if !a.petEnabled() {
		return
	}
	defer a.modelChanged()
	now := a.petNow()
	p := &a.pet
	wasSleeping := !p.lastActivityAt.IsZero() && now.Sub(p.lastActivityAt) >= petSleepDelay
	if wasSleeping {
		p.wasSleeping = true
	}
	p.lastActivityAt = now
	if p.lastWriteAt.IsZero() || now.Sub(p.lastWriteAt) >= petWriteActiveDur {
		p.writeStreak = 0
	}
	p.lastWriteAt = now
	a.petWakeIfSleeping(now, true)

	switch kind {
	case editor.ActivityDelete:
		cutoff := now.Add(-petDeleteWindow)
		kept := p.deleteBurst[:0]
		for _, ts := range p.deleteBurst {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		kept = append(kept, now)
		if len(kept) > 12 {
			kept = kept[len(kept)-12:]
		}
		p.deleteBurst = kept
		if len(p.deleteBurst) >= petDeleteThreshold {
			if p.lastDeleteTrigger.IsZero() || now.Sub(p.lastDeleteTrigger) >= petDeleteCooldown {
				p.lastDeleteTrigger = now
				p.lastDeleteOopsAt = now
			}
		}
	case editor.ActivityType, editor.ActivityEnter:
		p.writeStreak++
		if p.act == petActNone && p.writeStreak >= petStartActKeys && p.playRequestedAt.IsZero() {
			p.playRequestedAt = now
			if p.wakeCanvas != nil && windowAwake(p.viewCtx) {
				p.wakeCanvas()
			}
		}
	}
}

func (a *App) petPokeNow() {
	if !a.petEnabled() {
		return
	}
	a.petPoke(a.petNow())
}

func (a *App) petPoke(now time.Time) {
	p := &a.pet
	p.lastActivityAt = now
	p.wasSleeping = false
	p.lastPokeAt = now
	if !p.held && p.act != petActNone {
		p.held = true
		p.lastMotionTick = now
	}
	a.modelChanged()
	phrase := petPokePhrases[p.pokeCount%len(petPokePhrases)]
	p.pokeCount++
	a.petShowBubble(now, phrase, petBubbleDur)
	if !a.reduceMotion {
		a.petSpawnHearts(now)
	}
}

func (a *App) petOnAIDone() {
	if !a.petEnabled() {
		return
	}
	now := a.petNow()
	p := &a.pet
	p.lastActivityAt = now
	p.wasSleeping = false
	p.lastAIDoneAt = now
	p.lastAIErrorAt = time.Time{}
	a.petShowBubble(now, "搞定啦！", 2400*time.Millisecond)
	if !a.reduceMotion {
		a.petSpawnConfetti(now)
	}
}

func (a *App) petOnAIError() {
	if !a.petEnabled() {
		return
	}
	now := a.petNow()
	p := &a.pet
	p.lastActivityAt = now
	p.wasSleeping = false
	p.lastAIErrorAt = now
	p.lastAIDoneAt = time.Time{}
	a.petShowBubble(now, "哎呀，好像卡住了…", 2600*time.Millisecond)
}

func (a *App) petLiveAIState() (thinking, streaming bool) {
	sp := a.state.ActiveSpace()
	if sp == nil || a.qa.sessions == nil {
		return false, false
	}
	s := a.qa.sessions[sp.ID]
	if s == nil || len(s.turns) == 0 {
		return false, false
	}
	t := s.turns[len(s.turns)-1]
	if !t.running && !t.revealing {
		return false, false
	}
	if t.answer != "" && !t.thinking && !t.retrying {
		return false, true
	}
	return true, false
}

func petStrollRange(minX, maxX, homeX float32) (minOff, maxOff float32) {
	if maxX <= minX {
		return 0, 0
	}
	var lo, hi float32
	if maxX-homeX < 28 {
		lo = max(minX, homeX-88)
		hi = min(maxX, homeX+16)
	} else {
		lo = max(minX, homeX-68)
		hi = min(maxX, homeX+68)
	}
	return lo - homeX, hi - homeX
}

func (a *App) petStartNextActivity(now time.Time, minX, maxX, homeX float32, forceYarn bool) {
	p := &a.pet
	var next petActivity
	if forceYarn {
		p.actCycle = 0
		next = petActYarn
	} else {
		p.actCycle = (p.actCycle + 1) % 4
		switch p.actCycle {
		case 0:
			next = petActYarn
		case 2:
			if a.reduceMotion || maxX-minX < 28 {
				next = petActRest
			} else {
				next = petActStroll
			}
		default:
			next = petActRest
		}
	}

	p.act = next
	p.actStarted = now
	p.strollVel = 0
	switch next {
	case petActYarn:
		p.actDur = petYarnDur
	case petActStroll:
		p.actDur = petStrollDur
		minOff, maxOff := petStrollRange(minX, maxX, homeX)
		p.strollFrom = p.strollOffset
		p.strollTarget = petPickNextStrollTarget(p.strollFrom, minOff, maxOff)
	case petActRest:
		p.actDur = petRestDur
	default:
		p.actDur = 0
	}
}

func petPickNextStrollTarget(cur, minOff, maxOff float32) float32 {
	if maxOff <= minOff {
		return cur
	}
	leftSpan := cur - minOff
	rightSpan := maxOff - cur
	if cur > 12 || (leftSpan >= rightSpan && leftSpan >= 28) {
		return cur - min(leftSpan, 68)
	}
	return cur + min(rightSpan, 68)
}

func (a *App) petSafeBounds(winW, winH float32) (minX, maxX, minY, maxY float32) {
	c := ui.Current()
	minX = petMargin
	maxX = max(minX, winW-petDisplaySize-petMargin)
	topInset := max(c.TitleBar().Get().Height, float32(46))
	if a.focus {
		topInset = c.TitleBar().Get().Height
	}
	minY = topInset + 8
	maxY = max(minY, winH-petDisplaySize-petMargin)
	return minX, maxX, minY, maxY
}

func (a *App) petBasePos(winW, winH float32) (x, y float32) {
	minX, maxX, minY, maxY := a.petSafeBounds(winW, winH)
	if a.prefs != nil && a.prefs.PetCustomPos {
		x = minX + a.prefs.PetPosX*(maxX-minX)
		y = minY + a.prefs.PetPosY*(maxY-minY)
		return min(max(x, minX), maxX), min(max(y, minY), maxY)
	}
	x = maxX - a.qa.shown
	if x < minX {
		x = minX
	}
	if x > maxX {
		x = maxX
	}
	return x, maxY
}

func (a *App) petSpawnHearts(now time.Time) {
	offsets := []struct {
		dx, vx, vy, size float32
		delay            time.Duration
	}{
		{-12, -10, -34, 9, 0},
		{10, 11, -38, 10, 90 * time.Millisecond},
		{0, 2, -44, 8.5, 190 * time.Millisecond},
	}
	for i, o := range offsets {
		a.pet.particles = append(a.pet.particles, petParticle{
			kind:  petParticleHeart,
			born:  now.Add(o.delay),
			life:  950 * time.Millisecond,
			x:     petDisplaySize/2 + o.dx,
			y:     10,
			vx:    o.vx,
			vy:    o.vy,
			size:  o.size,
			phase: float64(i) * 1.4,
		})
	}
}

func (a *App) petSpawnConfetti(now time.Time) {
	for i := range 7 {
		ang := -math.Pi*0.85 + float64(i)*math.Pi*0.7/6.0
		spd := 34.0 + float64((i%3)*12)
		a.pet.particles = append(a.pet.particles, petParticle{
			kind:    petParticleConfetti,
			born:    now.Add(time.Duration(i%2) * 50 * time.Millisecond),
			life:    1050 * time.Millisecond,
			x:       petDisplaySize/2 + float32((i-3)*5),
			y:       16,
			vx:      float32(math.Cos(ang) * spd),
			vy:      float32(math.Sin(ang) * spd),
			size:    4.5,
			colorID: uint8(i % 4),
		})
	}
}

func (a *App) petSpawnSleepZ(now time.Time) {
	label := "z"
	size := float32(11)
	if (len(a.pet.particles)+int(now.Unix()))%2 == 0 {
		label = "Z"
		size = 13
	}
	a.pet.particles = append(a.pet.particles, petParticle{
		kind:  petParticleZ,
		born:  now,
		life:  1750 * time.Millisecond,
		x:     petDisplaySize*0.68 + 4,
		y:     18,
		vx:    10,
		vy:    -22,
		size:  size,
		phase: float64(now.UnixNano()%7) * 0.7,
		text:  label,
	})
}

func (a *App) petSpawnThinkDot(now time.Time) {
	a.pet.particles = append(a.pet.particles, petParticle{
		kind:  petParticleDot,
		born:  now,
		life:  1200 * time.Millisecond,
		x:     petDisplaySize * 0.64,
		y:     6,
		vx:    4,
		vy:    -14,
		size:  3.8,
		phase: float64(now.UnixNano()%5) * 0.9,
	})
}

func (a *App) petUpdateParticles(now time.Time, mood petMood) {
	p := &a.pet
	if a.reduceMotion {
		p.particles = p.particles[:0]
		return
	}
	alive := p.particles[:0]
	for _, pt := range p.particles {
		if now.Sub(pt.born) < pt.life {
			alive = append(alive, pt)
		}
	}
	p.particles = alive

	switch mood {
	case petSleeping:
		sleepAge := now.Sub(p.animation.entered)
		if sleepAge >= petSleepIntroDur && sleepAge < petDeepSleepDelay &&
			(p.lastSleepSpawnAt.IsZero() || now.Sub(p.lastSleepSpawnAt) >= 1350*time.Millisecond) {
			p.lastSleepSpawnAt = now
			a.petSpawnSleepZ(now)
		}
	case petThinking:
		if p.lastThinkSpawnAt.IsZero() || now.Sub(p.lastThinkSpawnAt) >= 700*time.Millisecond {
			p.lastThinkSpawnAt = now
			a.petSpawnThinkDot(now)
		}
	}
}

func (a *App) petBubbleAlpha(now time.Time) (string, float32, bool) {
	p := &a.pet
	if p.bubbleText == "" || p.bubbleAt.IsZero() {
		return "", 0, false
	}
	el := now.Sub(p.bubbleAt)
	if el < 0 || el >= p.bubbleDur {
		p.bubbleText = ""
		p.bubbleAt = time.Time{}
		return "", 0, false
	}
	if a.reduceMotion {
		return p.bubbleText, 1, false
	}
	const fadeIn = 150 * time.Millisecond
	const fadeOut = 320 * time.Millisecond
	switch {
	case el < fadeIn:
		return p.bubbleText, 0.06 + 0.94*(float32(el)/float32(fadeIn)), true
	case el > p.bubbleDur-fadeOut:
		rem := p.bubbleDur - el
		return p.bubbleText, max(0, float32(rem)/float32(fadeOut)), true
	default:
		return p.bubbleText, 1, false
	}
}

func (p *beaverPet) bubbleLayout(msg string) *textlayout.TextLayout {
	if p.cachedBubbleText != msg || p.cachedBubbleLay == nil {
		p.cachedBubbleText = msg
		p.cachedBubbleLay = textlayout.ShapeText(msg, style.Of(style.FontSize(12), style.FontWeight(500)), 0)
	}
	return p.cachedBubbleLay
}

// petView draws the built-in beaver companion overlay above the document card
// and below modals/command palette, without stealing focus from the editor.
// Paint-only frames advance sprite playback between layout updates.
func (a *App) petView() {
	c := ui.Current()
	if !a.petEnabled() || a.tour.open {
		return
	}

	var winW, winH, minX, maxX, minY, maxY, homeX, baseY, layoutPetX, layoutPetY float32
	var now time.Time
	p := &a.pet
	p.viewCtx = c
	ui.OnCleanup(func() {
		if p.viewCtx == c {
			p.viewCtx = nil
		}
	})
	if !ui.Untrack(func() bool {
		winW, winH = c.Size().Get().Width, c.Size().Get().Height
		if winW < 360 || winH < 240 {
			return false
		}
		now = c.Now()
		if p.lastActivityAt.IsZero() {
			p.lastActivityAt = now
		}
		if p.lastPaintNow.Before(now) {
			p.lastPaintNow = now
		}

		minX, maxX, minY, maxY = a.petSafeBounds(winW, winH)
		homeX, baseY = a.petBasePos(winW, winH)
		a.petAdvance(now, minX, maxX, homeX)
		layoutPetX = min(max(homeX+p.strollOffset, minX), maxX)
		layoutPetY = baseY
		if p.dragging {
			layoutPetX, layoutPetY = p.dragCurX, p.dragCurY
		}
		return true
	}) {
		return
	}

	ui.Overlay(func() {
		// The padded layout box contains the moving hit target between builds.
		hitW := petDisplaySize + petHitPadX*2
		box := ui.Box().Key("beaver-pet").Style(style.Position(style.Absolute)).Style(style.Width(hitW), style.Height(petDisplaySize)).
			KeepFocus().Label(i18n.T("小海狸伙伴"))

		var last ui.Point
		box.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 0 {
				return
			}
			now := c.Now()
			dx, dy := float32(0), float32(0)
			switch ev.Kind {
			case ui.PointerPress:
				last = ev.Window
			case ui.PointerMove:
				if !p.dragging {
					return
				}
				dx, dy = ev.Window.X-last.X, ev.Window.Y-last.Y
				last = ev.Window
			}
			pressed := ev.Kind == ui.PointerMove || ev.Kind == ui.PointerPress
			switch {
			case pressed:
				if !p.dragging {
					p.dragging = true
					p.dragTilt, p.dragTiltStart = 0, 0
					p.lastDragMove = now
					p.dragCurX = layoutPetX
					p.dragCurY = layoutPetY
					p.dragMoved = 0
				}
				if dx != 0 || dy != 0 {
					p.dragCurX = min(max(p.dragCurX+dx, minX), maxX)
					p.dragCurY = min(max(p.dragCurY+dy, minY), maxY)
					p.dragMoved += float32(math.Hypot(float64(dx), float64(dy)))
					if p.dragMoved >= 5 {
						p.lastActivityAt = now
						p.strollOffset = 0
						p.act = petActNone
						p.playRequestedAt = time.Time{}
					}
					if !a.reduceMotion {
						p.dragTiltStart = p.carryTilt(now)
						dt := max(1.0/120, now.Sub(p.lastDragMove).Seconds())
						p.dragTilt = min(max(dx/float32(dt)*0.045, -15), 15)
						p.lastDragMove = now
					}
				}
				layoutPetX, layoutPetY = p.dragCurX, p.dragCurY
			case p.dragging:
				moved := p.dragMoved
				finalX := min(max(p.dragCurX, minX), maxX)
				finalY := min(max(p.dragCurY, minY), maxY)
				p.dragging = false
				if ev.Kind != ui.PointerCancel && moved >= 5 && a.prefs != nil {
					var nx, ny float32
					if maxX > minX {
						nx = (finalX - minX) / (maxX - minX)
					}
					if maxY > minY {
						ny = (finalY - minY) / (maxY - minY)
					}
					a.prefs.PetCustomPos = true
					a.prefs.PetPosX = nx
					a.prefs.PetPosY = ny
					p.clearActivity()
					a.savePrefs()
					layoutPetX, layoutPetY = finalX, finalY
				} else {
					layoutPetX = min(max(homeX+p.strollOffset, minX), maxX)
					layoutPetY = baseY
				}
			}

			box.Style(style.Left(min(max(layoutPetX-petHitPadX, 0), max(0, winW-hitW))), style.Top(layoutPetY))
			a.modelChanged()
		})
		box.OnClick(func() {
			now := c.Now()
			if p.dragMoved < 5 {
				if !p.lastClickAt.IsZero() && now.Sub(p.lastClickAt) <= petDoubleClickGap && a.prefs != nil && a.prefs.PetCustomPos {
					p.lastClickAt = time.Time{}
					a.resetPetPosition()
					homeX, baseY = a.petBasePos(winW, winH)
					layoutPetX, layoutPetY = homeX, baseY
				} else {
					p.lastClickAt = now
					a.petPoke(now)
				}
			}
		})

		box.Style(style.Cursor(func() style.CursorShape {
			a.watchModel()
			if p.dragging {
				return style.CursorGrabbing
			}
			return style.CursorPointer
		}))

		boxLeft := min(max(layoutPetX-petHitPadX, 0), max(0, winW-hitW))
		box.Style(style.Left(boxLeft)).Style(style.Top(layoutPetY)).HitTest(func(x, y float32, r ui.Rect) bool {
			liveX := min(max(homeX+p.strollOffset, minX), maxX)
			if p.dragging {
				liveX = p.dragCurX
			}
			return x >= liveX && x <= liveX+petDisplaySize && y >= r.Y && y <= r.Y+r.H
		})

		a.contextMenu(box, func(m *editor.PopupMenu) {
			menuItem(m, iconHeart, i18n.T("摸摸小海狸")).OnClick(func() {
				a.petPoke(a.petNow())
			})
			if a.prefs != nil && a.prefs.PetCustomPos {
				menuItem(m, iconRefresh, i18n.T("回到默认位置")).OnClick(func() {
					a.resetPetPosition()
				})
			}
			m.Separator()
			menuItem(m, iconX, i18n.T("隐藏小海狸")).OnClick(func() {
				a.togglePet()
			})
		})

		// Accessible / test-discoverable transparent bubble text anchor (only mounted
		// while a bubble is active). Visual bubble draws smoothly inside canvas below.
		ui.DynamicOn(func() string {
			a.watchModel()
			msg, alpha, _ := a.petBubbleAlpha(c.Now())
			if alpha > 0 {
				return msg
			}
			return ""
		}, func(msg string) {
			if msg != "" {
				ui.Text(msg).Key("beaver-pet-bubble-a11y").Style(style.Position(style.Absolute), style.Left(layoutPetX), style.Top(max(minY, layoutPetY-28)), style.TextColor(style.Transparent)).PassThrough(true)
			}
		})
		// Cover the patrol and the longest bubble, including a bubble flipped
		// below the pet near the title bar. Keep the overlay local on large documents.
		patrolL, patrolR := petStrollRange(minX, maxX, homeX)
		canvasL := max(float32(0), min(homeX+patrolL, layoutPetX)-132)
		canvasR := min(winW, max(homeX+patrolR, layoutPetX)+petDisplaySize+132)
		canvasT := max(float32(0), layoutPetY-72)
		canvasB := min(winH, layoutPetY+petDisplaySize+60)
		canvas := ui.Box().Key("beaver-pet-canvas").Style(style.Position(style.Absolute), style.Left(canvasL), style.Top(canvasT)).
			Style(style.Width(max(1, canvasR-canvasL)), style.Height(max(1, canvasB-canvasT))).
			PassThrough(true)
		p.wakeCanvas = canvas.Repaint
		ui.OnCleanup(func() { p.wakeCanvas = nil })

		winActive := c.WindowActive()
		winHidden := c.WindowHidden()
		ui.Effect(func() {
			a.watchModel()
			paused := !winActive.Get() || winHidden.Get()
			size := c.Size().Get()
			winW, winH = size.Width, size.Height
			minX, maxX, minY, maxY = a.petSafeBounds(winW, winH)
			homeX, baseY = a.petBasePos(winW, winH)
			now = c.Now()
			a.petAdvance(now, minX, maxX, homeX)
			layoutPetX, layoutPetY = min(max(homeX+p.strollOffset, minX), maxX), baseY
			if p.dragging {
				layoutPetX, layoutPetY = p.dragCurX, p.dragCurY
			}
			box.Style(style.Left(min(max(layoutPetX-petHitPadX, 0), max(0, winW-hitW))), style.Top(layoutPetY))
			patrolL, patrolR := petStrollRange(minX, maxX, homeX)
			canvasL = max(0, min(homeX+patrolL, layoutPetX)-132)
			canvasR = min(winW, max(homeX+patrolR, layoutPetX)+petDisplaySize+132)
			canvasT = max(0, layoutPetY-72)
			canvasB = min(winH, layoutPetY+petDisplaySize+60)
			canvas.Style(style.Left(canvasL), style.Top(canvasT), style.Width(max(1, canvasR-canvasL)), style.Height(max(1, canvasB-canvasT)))
			if paused {
				return
			}
			canvas.Repaint()
			a.petScheduleViewSync(now)
		})
		canvas.Draw(func(pt *ui.Painter, _ ui.Rect) {
			paused := !winActive.Peek() || winHidden.Peek()
			colors := petColors(a.paperDark)
			pNow := pt.Now()
			if pNow.Before(now) {
				pNow = now
			}
			p.lastPaintNow = pNow

			a.petAdvance(pNow, minX, maxX, homeX)
			petX := min(max(homeX+p.strollOffset, minX), maxX)
			petY := baseY
			if p.dragging {
				petX, petY = p.dragCurX, p.dragCurY
			}
			mood := a.petMoodAt(pNow)
			p.wasSleeping = mood == petSleeping
			pose := a.petPoseAt(pNow, mood)
			if !paused {
				a.petUpdateParticles(pNow, mood)
			}

			shadowScale := float32(1)
			if pose.bob < 0 {
				shadowScale = max(0.7, 1+pose.bob/60)
			}
			sw := petDisplaySize * 0.50 * shadowScale
			sh := float32(5.0) * shadowScale
			shadowColor := black.Alpha(0.075)
			if a.paperDark {
				shadowColor = black.Alpha(0.26)
			}
			pt.Fill(ui.Rect{
				X: petX + (petDisplaySize-sw)/2,
				Y: petY + petDisplaySize - 8.5,
				W: sw,
				H: sh,
			}, shadowColor, sh/2)

			petArt().draw(pt, petX, petY, pose, colors.fur)

			if len(p.particles) > 0 && !a.reduceMotion {
				petDrawParticles(pt, petX, petY, pNow, p.particles, colors.text)
			}

			msg, bAlpha, bubbleAnim := a.petBubbleAlpha(pNow)
			if bAlpha > 0 && msg != "" {
				tl := p.bubbleLayout(msg)
				tw, th := tl.Size()
				bw := min(float32(236), float32(math.Ceil(float64(tw)))+24)
				bh := float32(math.Ceil(float64(th))) + 12
				bx := min(max(petX+petDisplaySize/2-bw/2, 8), max(8, winW-bw-8))
				by := petY - bh - 6
				if by < minY {
					by = min(winH-bh-8, petY+petDisplaySize+6)
				}
				bRect := ui.Rect{X: bx, Y: by, W: bw, H: bh}
				pt.Shadow(bRect, 10, 0, 3, 10, -2, colors.shadow.Alpha(bAlpha))
				pt.Fill(bRect, colors.bubble.Alpha(bAlpha), 10)
				pt.Border(bRect, colors.rim.Alpha(bAlpha), 1, 10)
				tl.Draw(pt, bx+(bw-tw)/2, by+(bh-th)/2, colors.text.Alpha(bAlpha))
			}

			if !a.reduceMotion && !paused {
				// Pace the pet's canvas locally so scrolling can use every display refresh.
				switch {
				case mood == petIdle && !bubbleAnim && len(p.particles) == 0 && !p.animation.blending(pNow):
					pt.RepaintAfter(a.petIdleNextDelay(pNow))
				case mood == petSleeping && !bubbleAnim && !p.animation.blending(pNow):
					if pNow.Sub(p.animation.entered) < petDeepSleepDelay || len(p.particles) > 0 {
						pt.RepaintAfter(time.Second / 12)
					}
				case mood == petPlaying && !bubbleAnim && len(p.particles) == 0 && !p.animation.blending(pNow):
					pt.RepaintAfter(time.Second / 24)
				default:
					pt.RepaintNext()
				}
			}
		})

	})
}

func (a *App) petScheduleViewSync(now time.Time) {
	ctx := a.pet.viewCtx
	if ctx == nil {
		ctx = a.mainCtx
	}
	if ctx == nil {
		ctx = ui.Current()
	}
	if !windowAwake(ctx) {
		return
	}
	p := &a.pet
	soonest := time.Hour
	consider := func(d time.Duration) {
		if d > 0 && d < soonest {
			soonest = d
		}
	}
	if p.bubbleText != "" && !p.bubbleAt.IsZero() {
		consider(p.bubbleDur - now.Sub(p.bubbleAt))
	}
	if p.act == petActStroll && !a.reduceMotion {
		consider(petViewSyncSlice)
	}
	// Activity boundaries can start or end a stroll whose moving hit target
	// needs layout alignment.
	if p.act != petActNone && !p.held {
		consider(p.actDur - now.Sub(p.actStarted))
	}
	if a.reduceMotion {
		for _, end := range [...]time.Time{
			p.lastPokeAt.Add(petHappyDur), p.lastDeleteOopsAt.Add(petDeleteOopsDur),
			p.lastAIErrorAt.Add(petAIErrorDur), p.lastAIDoneAt.Add(petAIDoneDur),
		} {
			consider(end.Sub(now))
		}
	}
	consider(petSleepDelay - now.Sub(p.lastActivityAt))
	if soonest < time.Hour {
		a.wakeModelAfter(max(16*time.Millisecond, soonest))
	}
}

func petDrawParticles(pt *ui.Painter, ox, oy float32, now time.Time, particles []petParticle, textInk style.Color) {
	for _, ptc := range particles {
		el := now.Sub(ptc.born)
		if el < 0 || el >= ptc.life {
			continue
		}
		u := float32(el) / float32(ptc.life)
		alpha := float32(1)
		if u < 0.15 {
			alpha = u / 0.15
		} else if u > 0.65 {
			alpha = max(0, (1-u)/0.35)
		}
		sec := float32(el.Seconds())
		px := ox + ptc.x + ptc.vx*sec + float32(math.Sin(float64(sec)*5+ptc.phase))*3.5
		py := oy + ptc.y + ptc.vy*sec

		switch ptc.kind {
		case petParticleHeart:
			col := petHeartInk.Alpha(alpha)
			s := ptc.size * (0.85 + 0.25*u)
			path := new(ui.Path)
			path.MoveTo(px, py+s*0.35)
			path.CubeTo(px-s*0.65, py-s*0.15, px-s*0.55, py-s*0.75, px, py-s*0.28)
			path.CubeTo(px+s*0.55, py-s*0.75, px+s*0.65, py-s*0.15, px, py+s*0.35)
			path.Close()
			pt.FillPath(path, col)
		case petParticleZ:
			col := textInk.Alpha(0.55 * alpha)
			pt.Text(pt.ShapeText(ptc.text, style.FontSize(ptc.size), 0), px, py, col)
		case petParticleConfetti:
			py += 28 * sec * sec
			col := petConfetti[ptc.colorID%4].Alpha(alpha)
			r := ptc.size
			pt.Fill(ui.Rect{X: px - r/2, Y: py - r/2, W: r, H: r}, col, r/2)
		case petParticleDot:
			col := textInk.Alpha(0.45 * alpha)
			r := ptc.size * (0.8 + 0.3*u)
			pt.Fill(ui.Rect{X: px - r/2, Y: py - r/2, W: r, H: r}, col, r/2)
		}
	}
}
