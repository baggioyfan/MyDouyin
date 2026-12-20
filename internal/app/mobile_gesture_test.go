package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// gestureSurface is a player that records what the stage's gestures asked of
// it: the speed a hold put on and took back, and where a double tap jumped.
type gestureSurface struct {
	shotSurface
	rate    float64
	applied int
	seekTo  time.Duration
	seeks   int
}

func (s *gestureSurface) toggle()           { s.plays = !s.plays }
func (s *gestureSurface) setRate(r float64) { s.rate, s.applied = r, s.applied+1 }
func (s *gestureSurface) seek(to time.Duration) {
	s.seekTo, s.seeks, s.at = to, s.seeks+1, to
}

// gestureStart puts a playing surface with a chosen speed behind the stage, so
// the hold and the double tap have a player to act on, and hands back what to
// restore.
func gestureStart(t *testing.T, surf *gestureSurface) func() {
	t.Helper()
	resetMobileFrame(t)
	restore := swipeStart(852)
	mobPlay.mu.Lock()
	prevSurface, prevRate, prevSub := mobPlay.surface, mobPlay.rate, mobPlay.sub
	mobPlay.surface, mobPlay.rate, mobPlay.sub = surf, 1.5, ""
	mobPlay.mu.Unlock()
	return func() {
		mobPlay.mu.Lock()
		mobPlay.surface, mobPlay.rate, mobPlay.sub = prevSurface, prevRate, prevSub
		mobPlay.mu.Unlock()
		restore()
	}
}

// TestMobileHoldPlaysAtTwice pins the hold: a finger that stays on the picture
// half a second plays the video at 2x with a badge saying so, and letting go
// puts back the speed it had and is no tap -- the video does not pause.
func TestMobileHoldPlaysAtTwice(t *testing.T) {
	surf := &gestureSurface{shotSurface: shotSurface{at: 30 * time.Second, dur: 5 * time.Minute, plays: true}}
	defer gestureStart(t, surf)()

	var toggled int
	tt := ui.NewTester(swipeView(&toggled), 393, 852)
	tt.Frame()

	tt.FingerDown(196, 500)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if surf.applied != 0 {
		t.Fatalf("a press of 200ms already changed the speed: %vx", surf.rate)
	}

	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if surf.applied != 1 || surf.rate != 2 {
		t.Fatalf("a hold left the surface at %vx after %d setRate calls, want 2x once", surf.rate, surf.applied)
	}
	if !tt.HasText("倍速播放中") {
		t.Fatalf("the hold shows no badge; texts: %q", tt.Texts())
	}

	tt.FingerUp(196, 500)
	tt.Frame()
	if surf.applied != 2 || surf.rate != 1.5 {
		t.Fatalf("letting go left the surface at %vx after %d setRate calls, want the chosen 1.5x back", surf.rate, surf.applied)
	}
	if toggled != 0 {
		t.Fatalf("letting go of a hold was taken as a tap (%d)", toggled)
	}
	if tt.HasText("倍速播放中") {
		t.Fatalf("the badge stayed after the hold ended; texts: %q", tt.Texts())
	}
}

// TestMobileDoubleTapJumpsTenSeconds pins the double tap: the right half jumps
// forward ten seconds, the left half back, the ripple says which and fades,
// and the pair leaves the video playing rather than paused by its first tap.
func TestMobileDoubleTapJumpsTenSeconds(t *testing.T) {
	surf := &gestureSurface{shotSurface: shotSurface{at: 40 * time.Second, dur: 5 * time.Minute, plays: true}}
	defer gestureStart(t, surf)()

	toggled := 0
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			(&app{}).mobileSwipeStage(c, func() { surf.toggle(); toggled++ })
		})
	}
	tt := ui.NewTester(view, 393, 852)
	tt.Frame()

	// Right half: on ten seconds, playing, with the ripple and its word.
	tt.ClickAt(300, 400)
	tt.ClickAt(300, 400)
	tt.Frame()
	if surf.seeks != 1 || surf.seekTo != 50*time.Second {
		t.Fatalf("a double tap on the right sought %v in %d calls, want 50s once", surf.seekTo, surf.seeks)
	}
	if !surf.plays {
		t.Fatalf("a double tap left the video paused")
	}
	if !tt.HasText("快进 10 秒") {
		t.Fatalf("the double tap shows no word for its jump; texts: %q", tt.Texts())
	}
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if tt.HasText("快进 10 秒") {
		t.Fatalf("the ripple stayed past its life; texts: %q", tt.Texts())
	}

	// Left half: back ten seconds.
	tt.ClickAt(100, 400)
	tt.ClickAt(100, 400)
	tt.Frame()
	if surf.seeks != 2 || surf.seekTo != 40*time.Second {
		t.Fatalf("a double tap on the left sought %v in %d calls, want 40s", surf.seekTo, surf.seeks)
	}
	if !surf.plays {
		t.Fatalf("a double tap on the left left the video paused")
	}
	if !tt.HasText("后退 10 秒") {
		t.Fatalf("the left double tap shows no word for its jump; texts: %q", tt.Texts())
	}
}

// TestMobileDoubleTapStopsAtTheEnds pins the clamp: a jump never seeks before
// the start or past the end of the video.
func TestMobileDoubleTapStopsAtTheEnds(t *testing.T) {
	surf := &gestureSurface{shotSurface: shotSurface{at: 4 * time.Second, dur: 20 * time.Second, plays: true}}
	defer gestureStart(t, surf)()

	tt := ui.NewTester(swipeView(new(int)), 393, 852)
	tt.Frame()

	tt.ClickAt(100, 400)
	tt.ClickAt(100, 400)
	if surf.seeks != 1 || surf.seekTo != 0 {
		t.Fatalf("a jump back from 4s sought %v, want the start", surf.seekTo)
	}
	surf.at = 18 * time.Second
	tt.Advance(700 * time.Millisecond)
	tt.ClickAt(300, 400)
	tt.ClickAt(300, 400)
	if surf.seekTo != 20*time.Second {
		t.Fatalf("a jump forward from 18s sought %v, want the end", surf.seekTo)
	}
}

// TestMobileLockSwallowsGesturesAndUnlocks pins the screen lock: a locked
// stage takes every touch -- a swipe neither walks the feed nor pauses -- a tap
// raises the unlock key for its three seconds, and only the key lets go.
func TestMobileLockSwallowsGesturesAndUnlocks(t *testing.T) {
	resetMobileFrame(t)
	defer swipeStart(852)()
	mobLock.on = true

	var toggled int
	tt := ui.NewTester(swipeView(&toggled), 393, 852)
	tt.Frame()

	tt.FingerDown(196, 600)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 600-float32(i)*45)
		tt.Frame()
	}
	tt.FingerUp(196, 330)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if mobSwipe.want != 0 {
		t.Fatalf("a swipe on a locked player asked for %d, want nothing", mobSwipe.want)
	}
	if toggled != 0 {
		t.Fatalf("a swipe on a locked player was taken as a tap")
	}
	if tt.HasText("点击解锁") {
		t.Fatalf("a swipe raised the unlock key, want only a tap to")
	}

	// A tap raises the key, and it puts itself away after its three seconds.
	tt.ClickAt(196, 400)
	tt.Frame()
	if !tt.HasText("点击解锁") {
		t.Fatalf("a tap on a locked player raised no unlock key; texts: %q", tt.Texts())
	}
	tt.Advance(3100 * time.Millisecond)
	tt.Frame()
	if tt.HasText("点击解锁") {
		t.Fatalf("the unlock key stayed past its three seconds; texts: %q", tt.Texts())
	}

	// Raised again, a tap on the key unlocks; a tap elsewhere only keeps it up.
	tt.ClickAt(196, 400)
	tt.Frame()
	tt.ClickAt(196, 300)
	tt.Frame()
	if !mobLock.on {
		t.Fatalf("a tap away from the unlock key unlocked the player")
	}
	tt.ClickAt(196, 712)
	tt.Frame()
	if mobLock.on {
		t.Fatalf("a tap on the unlock key left the player locked")
	}
	if tt.HasText("点击解锁") {
		t.Fatalf("the unlock key stayed after unlocking; texts: %q", tt.Texts())
	}

	// Unlocked, a tap is the play/pause switch again.
	tt.ClickAt(196, 400)
	if toggled != 1 {
		t.Fatalf("a tap after unlocking switched %d times, want 1", toggled)
	}
}

// TestMobileLockKeyLocksThePlayer pins the way in: the lock key on the foot
// locks the player and puts its sheets away.
func TestMobileLockKeyLocksThePlayer(t *testing.T) {
	resetMobileFrame(t)
	defer swipeStart(852)()
	mobPlay.mu.Lock()
	mobPlay.drawer, mobPlay.rateOpen = true, true
	mobPlay.mu.Unlock()

	surf := &gestureSurface{shotSurface: shotSurface{at: 10 * time.Second, dur: 60 * time.Second, plays: true}}
	tt := ui.NewTester(func(c *ui.Context) {
		a := &app{}
		a.mobileTheme(c)
		ui.Column(c).Fill().Children(func() {
			a.mobilePlayFoot(c, surf, 10*time.Second, 60*time.Second)
		})
	}, 393, 852)
	tt.Frame()
	if err := tt.Click("锁屏"); err != nil {
		t.Fatalf("the foot has no lock key: %v", err)
	}
	if !mobLock.on {
		t.Fatalf("the lock key did not lock the player")
	}
	mobPlay.mu.Lock()
	drawer, rateOpen := mobPlay.drawer, mobPlay.rateOpen
	mobPlay.mu.Unlock()
	if drawer || rateOpen {
		t.Fatalf("locking left a sheet open: drawer=%v rate=%v", drawer, rateOpen)
	}
}

// TestMobileBackUnlocksBeforeLeavingThePlayer pins the back key on a locked
// player: it unlocks first, and only the next press closes the video.
func TestMobileBackUnlocksBeforeLeavingThePlayer(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})
	mobPlay.mu.Lock()
	mobPlay.open = true
	mobPlay.surface = &shotSurface{}
	mobPlay.mu.Unlock()
	mobLock.on, mobLock.shown = true, true

	pressBack(a)
	if mobLock.on {
		t.Fatalf("back left the player locked")
	}
	if !mobPlay.open {
		t.Fatalf("back closed a locked player instead of unlocking it")
	}
	pressBack(a)
	if mobPlay.open {
		t.Fatalf("a second back left the player open")
	}
}

// TestMobileSideBrightnessReachesZero pins the bottom of the brightness drag:
// pulling the left side down to the end puts the value at 0, not at the 1% the
// drag used to stop at, and the indicator says 0% -- and the step to the last
// percent is sent even though it is smaller than the drag's 2% one.
func TestMobileSideBrightnessReachesZero(t *testing.T) {
	resetMobileFrame(t)
	defer swipeStart(852)()
	prev := mobSide
	defer func() { mobSide = prev }()
	// The phone has answered: the drag starts from half brightness.
	mobSide = mobSideState{read: true, bright: 0.5, baseB: 0.5, appliedB: 0.5, live: 0.5, fresh: false}
	mobSide.held = -1

	a := &app{}
	// A full page down would be -1; -0.6 puts the target under zero.
	a.mobSideDrag(-1, -600, 852)
	if mobSide.live != 0 {
		t.Fatalf("the brightness drag stopped at %v, want 0", mobSide.live)
	}
	if mobSide.appliedB != 0 {
		t.Fatalf("the phone was left at %v instead of 0: the last step under 2%% was skipped", mobSide.appliedB)
	}
	if got := int(math.Round(mobSide.live * 100)); got != 0 {
		t.Fatalf("the indicator reads %d%%, want 0%%", got)
	}

	// The other end is still 1.
	a.mobSideDrag(-1, 600, 852)
	if mobSide.live != 1 || mobSide.appliedB != 1 {
		t.Fatalf("dragging up stopped at live=%v applied=%v, want 1/1", mobSide.live, mobSide.appliedB)
	}
	// A drag that starts 1.5% above zero reaches 0 by a step under the 2% one:
	// the endpoint is sent anyway rather than stalling at 1.5%.
	mobSide = mobSideState{read: true, bright: 0.015, baseB: 0.5, appliedB: 0.015, live: 0.015, fresh: false}
	a.mobSideDrag(-1, -430, 852)
	if mobSide.live != 0 || mobSide.appliedB != 0 {
		t.Fatalf("the last step ended at live=%v applied=%v, want 0/0", mobSide.live, mobSide.appliedB)
	}
}

// TestMobileSideDragStartsFromTheCurrentValue pins where a drag begins: after
// a drag has taken the brightness down and let go, the next drag starts from
// that value -- not from the value the phone read before the first drag began,
// which made every drag jump back to the same starting point.
func TestMobileSideDragStartsFromTheCurrentValue(t *testing.T) {
	resetMobileFrame(t)
	defer swipeStart(852)()
	prev := mobSide
	defer func() { mobSide = prev }()

	a := &app{}
	// The phone answered 50% when the first drag began.
	mobSide = mobSideState{read: true, bright: 0.5, baseB: 0.5, appliedB: 0.5, live: 0.5, fresh: true}

	a.mobSideBegin(-1, time.Now())
	a.mobSideDrag(-1, -0.3*852, 852) // down a third of a page: 50% -> 20%
	if math.Abs(mobSide.live-0.2) > 0.001 {
		t.Fatalf("first drag ended at %v, want 0.2", mobSide.live)
	}
	a.mobSideEnd(-1, time.Now())

	a.mobSideBegin(-1, time.Now())
	a.mobSideDrag(-1, -0.05*852, 852) // a little further down: 20% -> 15%
	if math.Abs(mobSide.live-0.15) > 0.001 {
		t.Fatalf("second drag started from %v, want 0.15 (the current value 0.2 less 0.05)", mobSide.live)
	}
	a.mobSideEnd(-1, time.Now())

	// The volume drags the same way: from where the last one left it.
	mobSide = mobSideState{read: true, vol: 9, volMax: 15, baseV: 9, appliedV: 9, liveV: 9, fresh: true}
	a.mobSideBegin(1, time.Now())
	a.mobSideDrag(1, -0.2*852, 852) // down a fifth: 9 -> 6
	if mobSide.liveV != 6 {
		t.Fatalf("first volume drag ended at %d, want 6", mobSide.liveV)
	}
	a.mobSideEnd(1, time.Now())
	a.mobSideBegin(1, time.Now())
	a.mobSideDrag(1, -0.1*852, 852) // 6 -> 4.5 rounds to 5 or 4
	if mobSide.liveV != 5 && mobSide.liveV != 4 {
		t.Fatalf("second volume drag started from %d, want 5 or 4 (the current value 6 less 1.5)", mobSide.liveV)
	}
}
