package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestMobilePlayReopensAfterAPlatformBreak pins the answer to a platform
// player's own error: the page opens the same episode again at the second the
// picture stopped, instead of sitting on a dead player (2026-12-11: MediaPlayer
// went to IDLE under the page -- error (-38, 0) on every call -- and the play
// key did nothing).
func TestMobilePlayReopensAfterAPlatformBreak(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})

	const broke = 33 * time.Minute
	stub := func(context.Context) (*mobilePlayable, error) { return nil, errors.New("stub") }
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.err = true, ""
	mobPlay.recoverTries, mobPlay.recoveredAt = 0, time.Time{}
	mobPlay.lastAt, mobPlay.after = broke, 0
	mobPlay.resolve = stub
	gen := mobPlay.gen
	mobPlay.mu.Unlock()

	a.mobilePlayRecover(gen, "MediaPlayer error -38/0")

	mobPlay.mu.Lock()
	next, after, tries := mobPlay.gen, mobPlay.after, mobPlay.recoverTries
	mobPlay.mu.Unlock()
	if next != gen+1 {
		t.Fatalf("generation = %d after the break, want %d: the stream was not reopened", next, gen+1)
	}
	if after != broke {
		t.Fatalf("the reopened stream lands at %v, want %v: the picture restarts instead of resuming", after, broke)
	}
	if tries != 1 {
		t.Fatalf("recover tries = %d, want 1", tries)
	}

	// A second error on the same broken player must not open another stream:
	// the gap is what keeps a source that fails from being asked in a loop.
	a.mobilePlayRecover(next, "MediaPlayer error -38/0")
	mobPlay.mu.Lock()
	again, tries := mobPlay.gen, mobPlay.recoverTries
	mobPlay.mu.Unlock()
	if again != next {
		t.Fatalf("a second report in the gap reopened the stream (%d -> %d)", next, again)
	}
	if tries != 1 {
		t.Fatalf("recover tries = %d after a report in the gap, want 1", tries)
	}
}

// TestMobilePlayReportsAStreamThatAlwaysBreaks is the other end: the third
// failure in a row is a failure page, not a fourth attempt.
func TestMobilePlayReportsAStreamThatAlwaysBreaks(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})

	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.err = true, ""
	mobPlay.recoverTries, mobPlay.recoveredAt = mobPlayRecoverTries, time.Time{}
	mobPlay.lastAt = time.Minute
	mobPlay.resolve = func(context.Context) (*mobilePlayable, error) { return nil, errors.New("stub") }
	gen := mobPlay.gen
	mobPlay.mu.Unlock()

	a.mobilePlayRecover(gen, "MediaPlayer error 1/-1004")

	mobPlay.mu.Lock()
	msg, tries, shown := mobPlay.err, mobPlay.recoverTries, mobPlay.gen
	mobPlay.mu.Unlock()
	if msg == "" {
		t.Fatal("a player that broke three times in a row left no failure on the page")
	}
	if tries != mobPlayRecoverTries {
		t.Fatalf("recover tries = %d, want the cap %d", tries, mobPlayRecoverTries)
	}
	if shown != gen {
		t.Fatalf("the page opened another stream after the cap (%d -> %d)", gen, shown)
	}
}

// TestMobilePlayHealedClearsTheCount keeps the cap about consecutive breaks: a
// player that plays again has not been breaking repeatedly.
func TestMobilePlayHealedClearsTheCount(t *testing.T) {
	resetMobileFrame(t)
	a := biliOnly(&stubBiliService{})

	mobPlay.mu.Lock()
	mobPlay.recoverTries = 2
	mobPlay.mu.Unlock()
	a.mobilePlayHealed()
	mobPlay.mu.Lock()
	tries := mobPlay.recoverTries
	mobPlay.mu.Unlock()
	if tries != 0 {
		t.Fatalf("recover tries = %d after the player played again, want 0", tries)
	}
}
