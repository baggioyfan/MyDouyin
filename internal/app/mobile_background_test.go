package app

import "testing"

// pauseSurface is a player that can be told to hold where it is, and counts
// how often it was: the phone's own cannot be built off a handset.
type pauseSurface struct {
	shotSurface
	toggles int
}

func (s *pauseSurface) toggle() {
	s.toggles++
	s.plays = !s.plays
}

// TestMobilePauseInBackground pins what a phone does with a picture when the
// user leaves the app: the platform's player keeps decoding in a view nobody
// sees, so it is paused where it is -- and only when it was playing, since a
// video the user paused stays paused. It is paused, not closed: coming back
// finds the same video at the same second (2026-12-06).
func TestMobilePauseInBackground(t *testing.T) {
	resetMobileFrame(t)
	a := &app{}

	// A video playing: one pause, and the player is still the page's.
	surf := &pauseSurface{shotSurface: shotSurface{plays: true}}
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.surface = true, surf
	mobPlay.mu.Unlock()

	a.mobilePauseInBackground()
	if surf.toggles != 1 || surf.plays {
		t.Fatalf("a playing video was toggled %d times, playing=%v: want it paused once", surf.toggles, surf.plays)
	}
	mobPlay.mu.Lock()
	kept := mobPlay.surface == surf
	mobPlay.mu.Unlock()
	if !kept {
		t.Fatal("the video was closed, not held where it was")
	}

	// Already paused by the user: leaving the app is no second tap.
	surf.toggles = 0
	a.mobilePauseInBackground()
	if surf.toggles != 0 {
		t.Fatalf("a paused video was toggled %d times, want none", surf.toggles)
	}

	// Nothing playing at all: a wall of covers has no sound to stop.
	mobPlay.mu.Lock()
	mobPlay.surface = nil
	mobPlay.mu.Unlock()
	a.mobilePauseInBackground()
}
