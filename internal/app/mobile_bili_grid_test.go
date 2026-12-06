package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMobilePagedGridAsksForTheNextPageAtTheFoot pins how a paged root grows:
// the foot of the grid coming into view asks for the next page, measured by
// where the content actually ends (st.MaxY) rather than by a guess at 1400 a
// page. That guess sat past the bottom of a first page on a tablet, so 首页,
// 热门, 排行榜 and 番剧 stopped at what they first loaded and no amount of
// scrolling asked for more (2026-12-06).
func TestMobilePagedGridAsksForTheNextPageAtTheFoot(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h, mob.root = 675, 1080, 0

	items := make([]mobileItem, 20)
	for i := range items {
		items[i] = mobileItem{key: fmt.Sprintf("c%d", i), title: "一个视频"}
	}
	l := &mobList{items: items, loaded: true, more: true, cursor: "2", pages: 1}
	st := &ui.ScrollState{}

	var asked int32
	fetch := func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		// A real page brings videos: the grid grows, and the row the finger
		// was on is no longer its foot.
		n := atomic.AddInt32(&asked, 1)
		more := make([]mobileItem, 20)
		for i := range more {
			more[i] = mobileItem{key: fmt.Sprintf("p%d-%d", n, i), title: "又一个视频"}
		}
		return more, "3", true, nil
	}
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Children(func() {
			a.mobilePagedGrid(c, l, st, "正在加载…", fetch)
		})
	}, 675, 1080)
	wait := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if atomic.LoadInt32(&asked) == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("the grid asked %d times, want %d", atomic.LoadInt32(&asked), want)
	}

	// The first frame cannot know how tall the content is yet (MaxY is 0),
	// and a grid that does not fill its screen has reached its foot: one
	// page is asked for, which is what keeps a short page from going quiet.
	tt.Frame()
	wait(1)

	// At the top of a page that does fill its screen, nothing more is asked.
	before := atomic.LoadInt32(&asked)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if got := atomic.LoadInt32(&asked); got != before {
		t.Fatalf("the top of the grid asked %d more times", got-before)
	}

	// The foot coming into view is the ask. A frame may lay the page out
	// twice, so what is pinned is that the ask happened, not how many times
	// the same frame managed to make it.
	st.Y = st.MaxY
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(&asked) < before+1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&asked); got < before+1 {
		t.Fatalf("the foot of the grid asked %d times, want at least %d", got, before+1)
	}
}
