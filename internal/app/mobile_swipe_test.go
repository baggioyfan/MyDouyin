package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// swipeView is the player's grip alone, in a window the size of a phone's: the
// surface under it is the platform's and cannot be built in a test, and the
// grip is what a finger meets anyway.
func swipeView(toggled *int) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			(&app{}).mobileSwipeStage(c, func() { *toggled++ })
		})
	}
}

// swipeStart sets the frame the grip measures itself against and puts the pager
// on the video, then hands back what to restore.
func swipeStart(h float32) func() {
	prevMob, prevSwipe := mob, mobSwipe
	mob.w, mob.h = 393, h
	mobSwipe.h, mobSwipe.gen, mobSwipe.want = h, 0, 0
	mobSwipe.at = ui.Point{Y: -h}
	return func() { mob, mobSwipe = prevMob, prevSwipe }
}

// TestMobilePlayerSwipeAsksForTheNextVideo pins what a finger on the video
// does: it drags the pages, and letting go past a fifth of one asks for the
// video either side -- without the press landing on the play/pause switch,
// which is what a swipe used to do (the video paused and would not go on).
func TestMobilePlayerSwipeAsksForTheNextVideo(t *testing.T) {
	defer swipeStart(852)()
	mob.root = 0

	var toggled int
	tt := ui.NewTester(swipeView(&toggled), 393, 852)
	tt.Frame()

	// Up a third of a page, held still before the finger lifts: no throw, just
	// a wish, and the wish is the next video.
	tt.FingerDown(196, 600)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 600-float32(i)*45)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.FingerUp(196, 330)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if toggled != 0 {
		t.Fatalf("a swipe was taken as a tap: the video paused instead of moving on")
	}
	if mobSwipe.want != 1 {
		t.Fatalf("a swipe up asked for %d, want 1 (the next video)", mobSwipe.want)
	}
	if mobSwipe.at.Y != -mob.h {
		t.Fatalf("the pager rested at %v, want the video's page %v", mobSwipe.at.Y, -mob.h)
	}

	// A press that does not move is the play/pause switch.
	toggled = 0
	tt.ClickAt(196, 400)
	if toggled != 1 {
		t.Fatalf("a tap switched %d times, want 1", toggled)
	}
}

// TestMobilePlayerSwipeDownGoesBack pins the other direction, which is the
// same drag mirrored: down is the video before.
func TestMobilePlayerSwipeDownGoesBack(t *testing.T) {
	defer swipeStart(852)()

	var toggled int
	tt := ui.NewTester(swipeView(&toggled), 393, 852)
	tt.Frame()

	tt.FingerDown(196, 300)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 300+float32(i)*45)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.FingerUp(196, 570)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if mobSwipe.want != -1 {
		t.Fatalf("a swipe down asked for %d, want -1 (the video before)", mobSwipe.want)
	}
	if toggled != 0 {
		t.Fatalf("a swipe down switched play/pause %d times", toggled)
	}
}

// TestMobileSwipeStep pins the arithmetic the drag lands on: the middle page is
// the video, and anything snapped off it is a wish either way.
func TestMobileSwipeStep(t *testing.T) {
	const h = float32(800)
	cases := []struct {
		at   float32
		want int
	}{
		{-h, 0},
		{-h - h/5, 1},
		{-2 * h, 1},
		{-h + h/5, -1},
		{0, -1},
	}
	for _, c := range cases {
		if got := mobileSwipeStep(c.at, h); got != c.want {
			t.Errorf("mobileSwipeStep(%v, %v) = %d, want %d", c.at, h, got, c.want)
		}
	}
	if got := mobileSwipeStep(-10, 0); got != 0 {
		t.Errorf("a pageless swipe asked for %d", got)
	}
}

// TestMobileQueueSkipsWhatCannotPlay pins the walk a swipe takes: it lands on
// the next video, stepping over the cells that have nothing to play, and it
// stops at the ends of the list rather than wrapping round it.
func TestMobileQueueSkipsWhatCannotPlay(t *testing.T) {
	play := func(ctx context.Context) (*mobilePlayable, error) { return nil, nil }
	l := &mobList{items: []mobileItem{
		{key: "ad"},                // nothing to play
		{key: "one", play: play},   // the video open
		{key: "two", play: play},   // the next one a swipe finds
		{key: "photo"},             // nothing to play
		{key: "three", play: play}, // the one after that
	}}
	q := &mobQueue{list: l, at: 1}

	if it, at, ok := q.near(1); !ok || it.key != "two" || at != 2 {
		t.Fatalf("a swipe on found %q at %d (ok=%v), want two at 2", it.key, at, ok)
	}
	q.at = 2
	if it, at, ok := q.near(1); !ok || it.key != "three" || at != 4 {
		t.Fatalf("a swipe on past a hole found %q at %d (ok=%v), want three at 4", it.key, at, ok)
	}
	q.at = 2
	if it, at, ok := q.near(-1); !ok || it.key != "one" || at != 1 {
		t.Fatalf("a swipe back found %q at %d (ok=%v), want one at 1", it.key, at, ok)
	}

	// The ends of the list: nothing further, so the player stays where it is.
	q.at = 4
	if _, _, ok := q.near(1); ok {
		t.Fatalf("a swipe past the last video landed somewhere")
	}
	q.at = 1
	if _, _, ok := q.near(-1); ok {
		t.Fatalf("a swipe back from the first video landed somewhere")
	}
}
