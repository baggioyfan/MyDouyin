package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMobileHGDiscoverPullTakesTheNextRun pins 发现's pull: the batch it asks
// for is the one the wall's walk had got to, not the head again. 发现's first
// call carries offset 0 and no seed, so asking for it once more answered the
// same dramas -- the pull looked like it had done nothing (2026-12-06).
func TestMobileHGDiscoverPullTakesTheNextRun(t *testing.T) {
	mobHG.discover.mu.Lock()
	prevItems, prevLoaded := mobHG.discover.items, mobHG.discover.loaded
	prevMore, prevCursor := mobHG.discover.more, mobHG.discover.cursor
	prevLoading := mobHG.discover.loading
	mobHG.discover.items = []mobileItem{{key: "old"}}
	mobHG.discover.loaded, mobHG.discover.more, mobHG.discover.cursor = true, true, "page-2"
	mobHG.discover.loading = false
	mobHG.discover.mu.Unlock()
	prevAt := mobHG.feed.at
	t.Cleanup(func() {
		mobHG.discover.mu.Lock()
		mobHG.discover.items, mobHG.discover.loaded = prevItems, prevLoaded
		mobHG.discover.more, mobHG.discover.cursor = prevMore, prevCursor
		mobHG.discover.loading = prevLoading
		mobHG.discover.mu.Unlock()
		mobHG.feed.at = prevAt
	})

	if cursor, ok := mobileHGDiscoverNextRun(); !ok || cursor != "page-2" {
		t.Fatalf("the pull takes (%q, %v), want the walk's next page", cursor, ok)
	}

	mobHG.feed.at = ui.Point{Y: -900}
	(&app{}).mobileHGDiscoverRefresh()
	if mobHG.feed.at != (ui.Point{}) {
		t.Fatalf("the pages stayed at %v, want their first", mobHG.feed.at)
	}
	// The wall stands while the next run is on its way: a pull that emptied
	// it would flash the spinner and put the same dramas back on a failure.
	if _, _, items, loaded, _, cursor := mobHG.discover.snapshot(); len(items) != 1 || cursor != "page-2" {
		t.Fatalf("the wall was dropped for the pull: items=%d cursor=%q loaded=%v", len(items), cursor, loaded)
	}

	// A walk with no next page has nothing to trade the wall for: the head is
	// what a pull asks for then.
	mobHG.discover.mu.Lock()
	mobHG.discover.more, mobHG.discover.cursor = false, ""
	mobHG.discover.mu.Unlock()
	if cursor, ok := mobileHGDiscoverNextRun(); ok || cursor != "" {
		t.Fatalf("a finished walk offers (%q, %v), want the head", cursor, ok)
	}
}

// TestMobileFetchReplacingSwapsTheWall pins what another run of a wall does
// when it lands: it replaces what the wall shows in one step rather than
// piling onto it, and a run that fails leaves the wall standing.
func TestMobileFetchReplacingSwapsTheWall(t *testing.T) {
	a := &app{}
	var l mobList
	l.items = []mobileItem{{key: "old-1"}, {key: "old-2"}}
	l.loaded, l.more, l.cursor = true, true, "page-2"

	done := make(chan struct{})
	fetch := func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		defer close(done)
		if cursor != "page-2" {
			t.Errorf("the run asked for %q, want the walk's next page", cursor)
		}
		return []mobileItem{{key: "new-1"}, {key: "new-2"}, {key: "new-3"}}, "page-3", true, nil
	}
	mobileFetchReplacing(a, &l, "page-2", fetch)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run never landed")
	}
	waitList(t, &l, func() bool { _, _, items, _, _, _ := l.snapshot(); return len(items) == 3 })

	_, _, items, _, _, cursor := l.snapshot()
	if items[0].key != "new-1" || cursor != "page-3" {
		t.Fatalf("the wall shows %+v at cursor %q, want the new batch", items, cursor)
	}

	// A run that fails keeps what is watchable: no emptied wall, no error
	// page over it.
	boom := make(chan struct{})
	fail := func(context.Context, string) ([]mobileItem, string, bool, error) {
		defer close(boom)
		return nil, "", false, errors.New("网络断了")
	}
	mobileFetchReplacing(a, &l, cursor, fail)
	select {
	case <-boom:
	case <-time.After(5 * time.Second):
		t.Fatal("the failing run never returned")
	}
	waitList(t, &l, func() bool { ok, _, _, _, _, _ := l.snapshot(); return !ok })

	if _, errMsg, items, _, _, cursor := l.snapshot(); errMsg != "" || len(items) != 3 || cursor != "page-3" {
		t.Fatalf("a failed run changed the wall: err=%q items=%d cursor=%q", errMsg, len(items), cursor)
	}
}

// waitList waits for the list's loading to settle in the state asked for.
func waitList(t *testing.T, l *mobList, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("the list never settled")
		}
		time.Sleep(2 * time.Millisecond)
	}
}
