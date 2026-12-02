package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// resetMobileFrame puts the phone's page stack back at a source's home, so a
// test starts from the state a cold start has.
func resetMobileFrame(t *testing.T) {
	t.Helper()
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.drawer = false, false
	mobPlay.surface, mobPlay.eps, mobPlay.ep = nil, nil, 0
	mobPlay.mu.Unlock()
	mob.detail, mobPick = nil, nil
	mob.srcOpen, mob.root = false, 0
	t.Cleanup(func() {
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.drawer = false, false
		mobPlay.surface, mobPlay.eps, mobPlay.ep = nil, nil, 0
		mobPlay.mu.Unlock()
		mob.detail, mobPick = nil, nil
		mob.srcOpen, mob.root = false, 0
	})
}

// pressBack builds one frame and pops once inside it, which is what a single
// press of the key does: the page tree is rebuilt as it goes.
func pressBack(a *app) {
	done := false
	tt := ui.NewTester(func(c *ui.Context) {
		if !done {
			done = true
			a.mobilePop(c)
		}
	}, 414, 800)
	tt.Frame()
}

// TestMobileBackStepsThroughWhatIsInFront pins the order a phone's back key
// unwinds the frame: the login sheet over everything, the 选集 list over the
// video, the video itself, then the pages under it.
func TestMobileBackStepsThroughWhatIsInFront(t *testing.T) {
	resetMobileFrame(t)

	a := biliOnly(&stubBiliService{})
	a.bili.loginOpen = true
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.drawer = true, true
	mobPlay.mu.Unlock()

	if !a.mobileCanPop() {
		t.Fatal("back has things to pop, so the key must be declared")
	}

	pressBack(a)
	if a.bili.loginOpen {
		t.Error("back leaves the login sheet open, want it closed first")
	}
	if !mobPlay.open || !mobPlay.drawer {
		t.Fatalf("back took the video as well: open=%v drawer=%v, want the sheet only",
			mobPlay.open, mobPlay.drawer)
	}

	pressBack(a)
	if mobPlay.drawer {
		t.Error("back leaves 选集 open, want the list closed before the video")
	}
	if !mobPlay.open {
		t.Error("back closed the video as well, want 选集 only")
	}

	pressBack(a)
	if mobPlay.open {
		t.Error("back leaves the player open after 选集 is gone")
	}

	if a.mobileCanPop() {
		t.Error("at the source's home there is nothing left to pop")
	}
}

// TestMobileBackIsSilentAtHome pins the other half: with nothing to pop the app
// declares no shortcut, because declaring one is what takes the key -- and a
// key taken with nothing to do keeps the app in front of the launcher.
func TestMobileBackIsSilentAtHome(t *testing.T) {
	resetMobileFrame(t)

	a := biliOnly(&stubBiliService{})
	if a.mobileCanPop() {
		t.Fatal("a source's home has nothing to go back to")
	}
	ui.NewTester(func(c *ui.Context) { a.mobileKeys(c) }, 414, 800).Frame()
}
