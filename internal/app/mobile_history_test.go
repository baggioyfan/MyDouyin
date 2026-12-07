package app

import (
	"strings"
	"testing"
	"time"

	"douyin/internal/hub"
	"github.com/egoist/mygo/ui"
)

// resetMobileHist puts the phone's history page back at cold start, so one
// test's page is not the next one's.
func resetMobileHist(t *testing.T) {
	t.Helper()
	clear := func() { mobHist = nil }
	clear()
	t.Cleanup(clear)
}

// histTestItems is a timeline that mentions three sources, two entries each.
func histTestItems() []hub.Item {
	day := "2026-12-07 12:00"
	return []hub.Item{
		{Source: hub.Douyin, ID: "d1", Title: "抖音一", WatchedAt: parseDay(day)},
		{Source: hub.Douyin, ID: "d2", Title: "抖音二", WatchedAt: parseDay(day)},
		{Source: hub.Bili, ID: "b1", Title: "B站一", WatchedAt: parseDay(day)},
		{Source: hub.Bili, ID: "b2", Title: "B站二", WatchedAt: parseDay(day)},
		{Source: hub.Hongguo, ID: "h1", Title: "红果一", WatchedAt: parseDay(day)},
		{Source: hub.Hongguo, ID: "h2", Title: "红果二", WatchedAt: parseDay(day)},
	}
}

func parseDay(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

// TestMobileHistoryApplyNarrowsBySource pins the filter: a chip's source is
// the only one the grid keeps, 全部 lays every entry out again.
func TestMobileHistoryApplyNarrowsBySource(t *testing.T) {
	resetMobileHist(t)
	a := fqTestApp()
	mobHist = &mobHistPage{hubItems: histTestItems()}

	a.mobileHistoryApply(mobHist)
	if loading, items := mobHist.snapshot(); loading || len(items) != 6 {
		t.Fatalf("unfiltered items = %d (loading %v), want 6", len(items), loading)
	}

	mobHist.filter = hub.Bili
	a.mobileHistoryApply(mobHist)
	loading, items := mobHist.snapshot()
	if loading || len(items) != 2 {
		t.Fatalf("bili-filtered items = %d (loading %v), want 2", len(items), loading)
	}
	for _, it := range items {
		if !strings.Contains(it.desc, "B站") {
			t.Fatalf("cell under the B站 chip is another source's: %q", it.desc)
		}
	}

	mobHist.filter = ""
	a.mobileHistoryApply(mobHist)
	if _, items := mobHist.snapshot(); len(items) != 6 {
		t.Fatalf("back to 全部, items = %d, want 6", len(items))
	}
}

// TestMobileHistoryFilterRow pins the chip row the page draws: one 全部 and
// one chip per source the timeline mentions, in hub order, and a tap that
// narrows the grid.
func TestMobileHistoryFilterRow(t *testing.T) {
	resetMobileHist(t)
	a := fqTestApp()
	mobHist = &mobHistPage{hubItems: histTestItems()}
	a.mobileHistoryApply(mobHist)

	savedW, savedH := mob.w, mob.h
	mob.w, mob.h = 390, 844
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileHistoryView(c)
		})
	}, 390, 844)
	tt.Frame()
	for _, want := range []string{"全部", "抖音", "红果", "B站"} {
		if !tt.HasText(want) {
			t.Fatalf("filter row lacks %q", want)
		}
	}
	if tt.HasText("TVBox") || tt.HasText("番茄") {
		t.Fatalf("a chip lists a source the timeline never mentions")
	}

	// Tapping the 红果 chip leaves that source's two entries on the grid.
	if err := tt.Click("红果"); err != nil {
		t.Fatalf("tap 红果: %v", err)
	}
	tt.Frame()
	if _, items := mobHist.snapshot(); len(items) != 2 {
		t.Fatalf("after the tap, items = %d, want 2", len(items))
	}
	if !tt.HasText("红果一") || tt.HasText("抖音一") {
		t.Fatalf("the grid did not narrow to 红果")
	}
}
