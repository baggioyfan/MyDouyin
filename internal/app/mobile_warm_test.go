package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// warmRelease counts the routes a test's make answers with, so a test can pin
// that every route it stops waiting for was closed.
type warmRelease struct {
	n atomic.Int32
}

func (w *warmRelease) once() func() {
	return func() { w.n.Add(1) }
}

// TestMobileWarmPrimeOnceTakeOnce pins the basic life: asking twice for one
// key prepares one route, taking it hands the url out exactly once, and the
// taken route's release belongs to the taker.
func TestMobileWarmPrimeOnceTakeOnce(t *testing.T) {
	mobileWarmReset()
	t.Cleanup(mobileWarmReset)
	var rel warmRelease
	mobileWarmPrime("a", func() (string, func(), error) {
		return "http://loop/a", rel.once(), nil
	})
	mobileWarmPrime("a", func() (string, func(), error) {
		t.Error("a second prime for a key already under way made another route")
		return "", nil, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	url, release, ok := mobileWarmTake(ctx, "a")
	if !ok || url != "http://loop/a" || release == nil {
		t.Fatalf("take: url %q ok %v", url, ok)
	}
	if _, _, ok := mobileWarmTake(ctx, "a"); ok {
		t.Fatal("a taken route was handed out again")
	}
	if rel.n.Load() != 0 {
		t.Fatalf("a taken route was closed behind the taker's back: %d", rel.n.Load())
	}
	release()
	if rel.n.Load() != 1 {
		t.Fatalf("release called %d times for one call", rel.n.Load())
	}
}

// TestMobileWarmTakeWaitsForMake pins that a tap finding a route still under
// way waits for it rather than starting a second one from nothing.
func TestMobileWarmTakeWaitsForMake(t *testing.T) {
	mobileWarmReset()
	t.Cleanup(mobileWarmReset)
	var rel warmRelease
	landed := make(chan struct{})
	var once sync.Once
	mobileWarmPrime("b", func() (string, func(), error) {
		time.Sleep(50 * time.Millisecond)
		once.Do(func() { close(landed) })
		return "http://loop/b", rel.once(), nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	url, _, ok := mobileWarmTake(ctx, "b")
	select {
	case <-landed:
	default:
		t.Fatal("take answered before make landed")
	}
	if !ok || url != "http://loop/b" {
		t.Fatalf("take: url %q ok %v", url, ok)
	}
}

// TestMobileWarmEvictsOldest pins that only the newest routes stay warm, and
// the oldest of three is closed however its landing and the eviction meet.
func TestMobileWarmEvictsOldest(t *testing.T) {
	mobileWarmReset()
	t.Cleanup(mobileWarmReset)
	var rel warmRelease
	mobileWarmPrime("1", func() (string, func(), error) { return "u1", rel.once(), nil })
	mobileWarmPrime("2", func() (string, func(), error) { return "u2", rel.once(), nil })
	mobileWarmPrime("3", func() (string, func(), error) { return "u3", rel.once(), nil })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && rel.n.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if rel.n.Load() != 1 {
		t.Fatalf("the oldest of three routes was closed %d times", rel.n.Load())
	}
	ctx := t.Context()
	if _, _, ok := mobileWarmTake(ctx, "1"); ok {
		t.Fatal("an evicted route was still in the book")
	}
	for _, k := range []string{"2", "3"} {
		if _, _, ok := mobileWarmTake(ctx, k); !ok {
			t.Fatalf("route %s did not survive the eviction", k)
		}
	}
}

// TestMobileWarmStaleClosesOnLanding pins that a route dropped while still
// under way -- evicted, or left by a taker that gave up -- closes as soon as
// its make answers, never sitting half-made.
func TestMobileWarmStaleClosesOnLanding(t *testing.T) {
	mobileWarmReset()
	t.Cleanup(mobileWarmReset)
	var rel warmRelease
	landed := make(chan struct{})
	mobileWarmPrime("s", func() (string, func(), error) {
		<-landed
		return "us", rel.once(), nil
	})
	// Take with a context that gives up first: the caller walked away.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, ok := mobileWarmTake(ctx, "s"); ok {
		t.Fatal("a cancelled take handed a route out")
	}
	close(landed)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && rel.n.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if rel.n.Load() != 1 {
		t.Fatal("a stale route was never closed")
	}
}

// TestMobileWarmFailedMakePinsNoRoute pins that a make that answers with an
// error leaves nothing to take.
func TestMobileWarmFailedMakePinsNoRoute(t *testing.T) {
	mobileWarmReset()
	t.Cleanup(mobileWarmReset)
	mobileWarmPrime("f", func() (string, func(), error) {
		return "", nil, errors.New("没有播放地址")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, ok := mobileWarmTake(ctx, "f"); ok {
		t.Fatal("a failed route was handed out")
	}
}
