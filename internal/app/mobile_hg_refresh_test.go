package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMobileHGDiscoverRefreshStartsOver pins 发现's pull: the run the wall
// holds is dropped, the pages go back to their first, and the next frame asks
// for a fresh run from the top. Without it the wall kept the same dramas for
// the life of the process -- there was no way to ask for another one.
func TestMobileHGDiscoverRefreshStartsOver(t *testing.T) {
	mobHG.discover.mu.Lock()
	prevItems, prevLoaded := mobHG.discover.items, mobHG.discover.loaded
	prevMore, prevCursor := mobHG.discover.more, mobHG.discover.cursor
	mobHG.discover.items = []mobileItem{{key: "old"}}
	mobHG.discover.loaded, mobHG.discover.more, mobHG.discover.cursor = true, true, "next"
	mobHG.discover.mu.Unlock()
	prevAt := mobHG.feed.at
	t.Cleanup(func() {
		mobHG.discover.mu.Lock()
		mobHG.discover.items, mobHG.discover.loaded = prevItems, prevLoaded
		mobHG.discover.more, mobHG.discover.cursor = prevMore, prevCursor
		mobHG.discover.mu.Unlock()
		mobHG.feed.at = prevAt
	})

	mobHG.feed.at = ui.Point{Y: -900}
	(&app{}).mobileHGDiscoverRefresh()

	_, _, items, loaded, more, cursor := mobHG.discover.snapshot()
	if loaded || more || cursor != "" || len(items) != 0 {
		t.Fatalf("the wall kept its run: loaded=%v more=%v cursor=%q items=%d",
			loaded, more, cursor, len(items))
	}
	if mobHG.feed.at != (ui.Point{}) {
		t.Fatalf("the pages stayed at %v, want their first", mobHG.feed.at)
	}
}
