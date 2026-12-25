package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// TestMobileDouyinBarDropsFriends pins the bar as reported: 抖音's phone bar
// carries 推荐, 精选, 关注, 直播, 短剧 and 我的, and 朋友 is gone -- the page is
// Douyin's own, and its feed is 关注's with the people one already knows.
func TestMobileDouyinBarDropsFriends(t *testing.T) {
	var keys []string
	for _, r := range mobileSources[mobileSourceIndex(modeDouyin)].roots {
		keys = append(keys, r.key)
	}
	for _, k := range keys {
		if k == "friends" {
			t.Fatalf("the bar still has 朋友: %v", keys)
		}
	}
	want := []string{"feed", "picks", "follow", "live", "drama", "history", "me"}
	if len(keys) != len(want) {
		t.Fatalf("the bar is %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("the bar is %v, want %v", keys, want)
		}
	}
}

// TestMobileDYPicksMarksTheDesktopsTab pins 精选's row to the desktop's table:
// the same tabs in the same order, and the one in hand marked. A phone that
// kept a table of its own would drift from the desktop's the first time
// Douyin added a tab.
func TestMobileDYPicksMarksTheDesktopsTab(t *testing.T) {
	saved := mobDY.tab
	t.Cleanup(func() { mobDY.tab = saved })

	mobDY.tab = 0
	labels, active := mobileDYTabs()
	if len(labels) != len(dy.Tabs) {
		t.Fatalf("the row has %d tabs, the desktop's table %d", len(labels), len(dy.Tabs))
	}
	for i := range dy.Tabs {
		if labels[i] != dy.Tabs[i].Name {
			t.Fatalf("tab %d is %q, want %q", i, labels[i], dy.Tabs[i].Name)
		}
	}
	if active != 0 {
		t.Fatalf("tab 0 is in hand and %d is marked", active)
	}
	if len(dy.Tabs) > 3 {
		mobDY.tab = dy.Tabs[3].ID
		if _, active := mobileDYTabs(); active != 3 {
			t.Fatalf("tab %d is in hand and %d is marked", dy.Tabs[3].ID, active)
		}
	}
}

// TestMobileDYListDrawsAGrid pins the shape of 关注 and 精选 on a phone: the
// covers in rows, as the desktop draws them, not the one-screen-a-time stream
// that made 关注 read as 推荐.
func TestMobileDYListDrawsAGrid(t *testing.T) {
	savedMob, savedPal, savedPicks := mob, pal, mobDY.picks
	t.Cleanup(func() {
		mob, pal, mobDY.picks = savedMob, savedPal, savedPicks
	})
	mob.w, mob.h = 1440, 900 // the tablet
	mobDY.picks = nil

	// Already loaded: the frame must draw what arrived, not fetch.
	pl := mobileDYPickFeed("follow")
	pl.list.items = []mobileItem{
		{key: "a", title: "关注的第一个", author: "@甲"},
		{key: "b", title: "关注的第二个", author: "@乙"},
	}
	pl.list.loaded = true

	a := &app{mode: modeDouyin}
	a.c = &dy.Client{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Children(func() { a.mobileDYGrid(c, "follow", "关注", nil) })
	}, int(mob.w), int(mob.h))
	tt.Frame()

	// The two covers share a row: a grid, not the one-screen-a-time stream.
	first, ok := tt.Find("关注的第一个")
	second, ok2 := tt.Find("关注的第二个")
	if !ok || !ok2 {
		t.Fatal("the page is missing a cover of the list")
	}
	if first.Y != second.Y || first.X == second.X {
		t.Fatalf("the covers are not two to a row: %v and %v", first, second)
	}
	if tt.HasText("正在加载关注…") {
		t.Fatal("the page asks to load what it already has")
	}
}
