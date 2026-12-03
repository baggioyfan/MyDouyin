package app

import "testing"

// rateSurface is a surface that records the speed it was told to play at: the
// phone's own cannot be built off a handset.
type rateSurface struct {
	shotSurface
	rate    float64
	applied int
}

func (s *rateSurface) setRate(r float64) {
	s.rate = r
	s.applied++
}

// TestMobilePlayRateFollowsTheNextEpisode pins the speed to the surface that
// took over: 连播 opens the next episode with a new player, and a new player
// starts at 1x, so the chosen 1.5x has to be handed to it -- otherwise a drama
// watched at 1.5x drops back to normal the moment it goes on by itself.
func TestMobilePlayRateFollowsTheNextEpisode(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})

	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.rate = true, 1.5
	mobPlay.after = 0
	gen := mobPlay.gen
	mobPlay.mu.Unlock()

	next := &rateSurface{}
	a.mobilePlayAdopt(gen, next, nil)

	if next.rate != 1.5 || next.applied != 1 {
		t.Fatalf("new surface plays at %vx after %d setRate calls, want 1.5x once",
			next.rate, next.applied)
	}
	if mobPlay.surface != next {
		t.Fatal("the new surface is not the one the player shows")
	}
}

// TestMobilePlayRateLeftAloneWhenUnpicked is the other half: a video opened
// without a speed chosen keeps the platform's own 1x, rather than being told
// about a rate nobody asked for.
func TestMobilePlayRateLeftAloneWhenUnpicked(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})

	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.rate = true, 0
	mobPlay.after = 0
	gen := mobPlay.gen
	mobPlay.mu.Unlock()

	first := &rateSurface{}
	a.mobilePlayAdopt(gen, first, nil)

	if first.applied != 0 {
		t.Fatalf("surface got %d setRate calls with no speed picked, want none",
			first.applied)
	}
}
