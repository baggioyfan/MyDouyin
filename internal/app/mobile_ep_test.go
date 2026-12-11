package app

import (
	"math"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// TestMobileEpisodeCellsFollowTheirWord pins what 选集 is a run of: keys cut to
// their own label between the floor and the ceiling of mobCellBounds, never to an
// equal share of the row. The share is what put three enormous boxes across a
// tablet's landscape panel, each the width of a quarter of its long side, so the
// check is that a one- or two-digit key keeps the floor, a long label takes more
// room, and neither passes the ceiling.
func TestMobileEpisodeCellsFollowTheirWord(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	eps := []mobEpRef{{label: "1"}, {label: "12"}, {label: "第12集 上"}}

	for _, scr := range []struct {
		name string
		w, h float32
	}{
		{"phone upright", 412, 892},
		{"tablet landscape", 1440, 900},
	} {
		mob.w, mob.h = scr.w, scr.h
		inner := mob.w - 2*mobS(16)
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(inner).Children(func() {
				mobileEpGrid(c, "ep", eps, 0, inner, func(int) {})
			})
		}, int(scr.w), int(scr.h))
		tt.Frame()

		gap := mobS(8)
		// The tester finds a label, not the box around it, so a cell's width
		// is read off the pitch of the run: two cells of a width w sit w+gap
		// apart centre to centre, and the third is as far again plus whatever
		// half of the two widths differs.
		center := func(label string) float32 {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("%s: cell %q is missing", scr.name, label)
			}
			return r.X + r.W/2
		}
		floor, ceil := mobCellBounds(inner)
		short := center("12") - center("1") - gap
		if short != floor {
			t.Fatalf("%s: a one- or two-digit key is %v wide, want the floor %v",
				scr.name, short, floor)
		}
		long := 2*(center("第12集 上")-center("12")-gap) - short
		if long <= floor || long > ceil {
			t.Fatalf("%s: a long label is %v wide, want between %v and %v",
				scr.name, long, floor, ceil)
		}
	}
}

// TestMobileEpisodeCellsStayKeysOnATablet pins the number that was wrong: on a
// tablet held sideways the panel is cut into lanes of a key, not into shares of
// the long side, so a row holds four or more one-digit episodes and the panel
// stays clear of half the screen. This is the case that read as three boxes.
func TestMobileEpisodeCellsStayKeysOnATablet(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	mob.w, mob.h = 1440, 900

	gap := mobS(8)
	inner, panelW := mobileEpPanel(gap)
	if panelW >= mob.w/2 {
		t.Fatalf("the landscape panel is %v of %v wide, want under half", panelW, mob.w)
	}
	eps := mobileSeriesRefs(24, func(int) {})
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(inner).Children(func() {
			mobileEpGrid(c, "ep", eps, 0, inner, func(int) {})
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	// The keys of the first line: everything at the top row's y.
	top := map[float32]int{}
	for i := 1; i <= 8; i++ {
		r, ok := tt.Find(strconv.Itoa(i))
		if !ok {
			t.Fatalf("cell %d is missing", i)
		}
		top[r.Y]++
	}
	firstLine := 0
	for _, n := range top {
		firstLine = max(firstLine, n)
	}
	if firstLine < 4 {
		t.Fatalf("only %d episodes on the first line of %v, want at least 4", firstLine, inner)
	}
	if firstLine > 8 {
		t.Fatalf("%d episodes on the first line of %v, want the panel to hold them", firstLine, inner)
	}
}

// TestMobileCellWidthGrowsWithTheWord pins the two bounds of a cell's width: a
// short label keeps the floor, a long one takes the room it needs, and one longer
// than the row stops at the row instead of running past it.
func TestMobileCellWidthGrowsWithTheWord(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	mob.w, mob.h = 400, 800
	const lo, hi = 68, 364
	got := map[string]float32{}
	ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			for _, s := range []string{"1", "78", "第12集 上", "第1024季第100集特别篇加长标题第二十三季第一百零一集完结合集"} {
				got[s] = mobCellWidth(c, s, lo, hi)
			}
		})
	}, 400, 800).Frame()
	for _, s := range []string{"1", "78"} {
		if got[s] != lo {
			t.Fatalf("%q is %v wide, want the row's own width %v", s, got[s], lo)
		}
	}
	if got["第12集 上"] <= lo {
		t.Fatalf("第12集 上 is %v wide, want more than %v", got["第12集 上"], lo)
	}
	if got["第1024季第100集特别篇加长标题第二十三季第一百零一集完结合集"] != hi {
		t.Fatalf("a word longer than the row is %v wide, want it held at %v",
			got["第1024季第100集特别篇加长标题第二十三季第一百零一集完结合集"], hi)
	}
}

// TestMobileSheetSplitsLongListsIntoRanges pins the sheet's 分页: a serial of
// seventy-eight episodes is a row of ranges over thirty cells, not a column of
// seventy-eight to scroll through. The range holding the playing episode is the
// one in view, tapping another swaps the cells, and a cell still plays the entry
// it holds in the whole list rather than the one it holds in the range.
func TestMobileSheetSplitsLongListsIntoRanges(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.eps, mobPlay.ep, mobPlay.epGroup, mobPlay.drawer = nil, 0, 0, false
		mobPlay.mu.Unlock()
	})
	mob.w, mob.h = 412, 892
	a := &app{}
	var played []int
	eps := mobileSeriesRefs(78, func(i int) { played = append(played, i) })
	mobPlay.mu.Lock()
	mobPlay.eps, mobPlay.ep, mobPlay.epGroup, mobPlay.drawer = eps, 0, 0, true
	mobPlay.mu.Unlock()

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileEpisodeSheet(c, eps, 0, nil, nil)
		})
	}, 412, 892)
	tt.Frame()

	for _, label := range []string{"1-30", "31-60", "61-78"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("the sheet has no range %q", label)
		}
	}
	if _, ok := tt.Find("30"); !ok {
		t.Fatal("the last episode of the first range is missing")
	}
	if _, ok := tt.Find("31"); ok {
		t.Fatal("the sheet drew an episode from a range that is not in view")
	}

	if err := tt.Click("61-78"); err != nil {
		t.Fatalf("the last range cannot be tapped: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("1"); ok {
		t.Fatal("the first range stayed in view after the last one was picked")
	}
	if _, ok := tt.Find("61"); !ok {
		t.Fatal("the last range was picked and its first episode is not there")
	}
	if err := tt.Click("78"); err != nil {
		t.Fatalf("an episode of the last range cannot be tapped: %v", err)
	}
	if len(played) != 1 || played[0] != 77 {
		t.Fatalf("tapping cell 78 played %v, want the entry at 77", played)
	}
}

// TestMobileSheetOffersTheSeasonsOfASeries pins 第几季 in the 选集 panel: the
// seasons the title comes in are listed over the episodes, the one playing is
// drawn as the one in hand, and a season that has not started says so instead of
// looking like one that would play.
func TestMobileSheetOffersTheSeasonsOfASeries(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
		mobPlay.series, mobPlay.seasons, mobPlay.seasonFor = nil, nil, ""
		mobPlay.mu.Unlock()
	})
	mob.w, mob.h = 412, 892
	a := &app{}
	eps := mobileSeriesRefs(12, func(int) {})
	mobPlay.mu.Lock()
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = eps, 0, true
	mobPlay.series = &hg.Series{ID: "s1", Title: "某剧"}
	mobPlay.seasons = []hg.Season{
		{SeriesID: "s1", Label: "第1季"},
		{SeriesID: "s2", Label: "第2季"},
		{SeriesID: "s3", Label: "第3季", ReleaseStatus: hg.ReleaseUpcoming},
	}
	// Already read: the sheet must draw it rather than ask for it again.
	mobPlay.seasonFor = "s1"
	mobPlay.mu.Unlock()

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileEpisodeSheet(c, eps, 0, nil, nil)
		})
	}, 412, 892)
	tt.Frame()

	if _, ok := tt.Find("第几季"); !ok {
		t.Fatal("the sheet has no 第几季 row")
	}
	for _, label := range []string{"第1季", "第2季", "第3季 · 待上线"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("the sheet has no season %q", label)
		}
	}
}

// TestMobileEpisodeRowsShareOneLeftEdge pins how the grid sits in its panel: the
// block is centred, and the lines inside it all start at the same edge. Centring
// each line instead stepped the short last one in under the full ones -- thirty
// episodes came out as four rows of seven and two keys sitting in the middle --
// which reads as a pyramid rather than as a keypad.
func TestMobileEpisodeRowsShareOneLeftEdge(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	mob.w, mob.h = 412, 892
	inner := mob.w - 2*mobS(16)
	eps := mobileSeriesRefs(30, func(int) {})
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(inner).Children(func() {
			mobileEpGrid(c, "ep", eps, -1, inner, func(int) {})
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	// The tester finds a label's ink, not the box around it, and a single
	// digit sits mid-box: the box's centre is what two lines share when they
	// start at the same edge.
	center := func(label string) float32 {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("cell %q is missing", label)
		}
		return r.X + r.W/2
	}
	first := center("1")
	if last := center("29"); last != first {
		t.Fatalf("the last line starts at %v where the first starts at %v: the rows are not one column", last, first)
	}
	if second := center("8"); second != first {
		t.Fatalf("the second line starts at %v where the first starts at %v", second, first)
	}
	// Centred, not flush: the block is narrower than the panel's measure, and
	// the slack left over sits on both sides of it.
	if half := mobS(mobCellMinW) / 2; first <= half {
		t.Fatalf("the block is flush against the panel at %v: it is not centred", first)
	}
}

// TestMobilePageEpGridIsCentred pins 选集 on a page of its own: the block sits
// in the middle of the page's measure with the lines inside it on one left
// edge, as the player's own 选集 panel does. Left flush, the episodes read as
// a column of numbers hanging off the side of a tablet's page (2026-12-06).
func TestMobilePageEpGridIsCentred(t *testing.T) {
	saved, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = saved, savedPal })
	mob.w, mob.h = 675, 1080

	pad := mobS(18) // the page's own margin either side, as mobileDetailPage lays it
	eps := mobileSeriesRefs(30, func(int) {})
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(mob.w).Padding(0, pad, 0, pad).Children(func() {
			mobilePageEpGrid(c, "page-ep", eps, -1, func(int) {})
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("cell %q is missing", label)
		}
		return r
	}
	center := func(label string) float32 {
		r := find(label)
		return r.X + r.W/2
	}
	// A cell is as wide as its word plus its padding, and two cells of the
	// same line sit that width and one gap apart, centre to centre.
	cellW := center("2") - center("1") - mobS(8)
	first := center("1")
	if second := center("8"); second != first {
		t.Fatalf("the second line starts at %v where the first starts at %v", second, first)
	}
	if last := center("29"); last != first {
		t.Fatalf("the last line starts at %v where the first starts at %v", last, first)
	}

	// The first line is filled, so its edges are the block's; centred, the
	// page's measure is shared out the same either side of it.
	left := first - cellW/2
	right := left
	for i := 1; i <= len(eps); i++ {
		r := find(strconv.Itoa(i))
		if r.Y != find("1").Y {
			continue
		}
		right = max(right, r.X+r.W/2+cellW/2)
	}
	l, r := left-pad, (mob.w-right)-pad
	if math.Abs(float64(l-r)) > 1 {
		t.Fatalf("the block's margins are %v and %v: it is not centred", l, r)
	}
}

// TestMobileDetailGroupsSixtyToARange pins how many episodes a page of 选集
// holds: sixty on the detail page, where the desktop and the player's 选集
// sheet group by thirty. A season of sixty is then the whole page, no range row
// above it; a longer serial keeps ranges, just larger ones (2026-12-06).
func TestMobileDetailGroupsSixtyToARange(t *testing.T) {
	savedMob, savedPal := mob, pal
	savedGroup, savedSeasons := mobHG.detailGroup, mobHG.detailSeasons
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobHG.detailGroup, mobHG.detailSeasons = savedGroup, savedSeasons
	})
	mob.w, mob.h = 412, 892
	mobHG.detailGroup, mobHG.detailSeasons = 0, nil

	a := &app{}
	eps := make([]hg.Episode, 130)
	for i := range eps {
		eps[i] = hg.Episode{Index: i + 1, ID: "e" + strconv.Itoa(i+1)}
	}
	s := &hg.Series{ID: "s1", Title: "总裁的替嫁新娘", EpisodeCount: len(eps)}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileHGDetailEps(c, s, eps)
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	for _, label := range []string{"1-60", "61-120", "121-130"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("the page has no range %q", label)
		}
	}
	if _, ok := tt.Find("60"); !ok {
		t.Fatal("the last episode of the first range is missing")
	}
	if _, ok := tt.Find("61"); ok {
		t.Fatal("the page drew an episode from a range that is not in view")
	}

	if err := tt.Click("61-120"); err != nil {
		t.Fatalf("the second range cannot be tapped: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("61"); !ok {
		t.Fatal("the second range was picked and its first episode is not there")
	}
	if _, ok := tt.Find("121"); ok {
		t.Fatal("the page drew an episode from the third range")
	}
}

// TestMobileDetailOfOneSeasonNeedsNoRanges pins the point of the sixty: a
// serial that comes in one season of that length is one range, so the page
// draws no range row at all and every episode is on it.
func TestMobileDetailOfOneSeasonNeedsNoRanges(t *testing.T) {
	savedMob, savedPal := mob, pal
	savedGroup, savedSeasons := mobHG.detailGroup, mobHG.detailSeasons
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobHG.detailGroup, mobHG.detailSeasons = savedGroup, savedSeasons
	})
	mob.w, mob.h = 412, 892
	mobHG.detailGroup, mobHG.detailSeasons = 0, nil

	a := &app{}
	eps := make([]hg.Episode, 60)
	for i := range eps {
		eps[i] = hg.Episode{Index: i + 1, ID: "e" + strconv.Itoa(i+1)}
	}
	s := &hg.Series{ID: "s1", Title: "全城热恋", EpisodeCount: len(eps)}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileHGDetailEps(c, s, eps)
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	if _, ok := tt.Find("1-60"); ok {
		t.Fatal("a single range of sixty still drew a range row")
	}
	for _, label := range []string{"1", "60"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("episode %q is missing from a page that holds the whole season", label)
		}
	}
}

// TestMobileEpGridWideGivesASentenceItsRoom pins the one grid a 懂片帝 title with
// a single kind of episode gets: its cells carry the plugin's own title, whole.
// The keypad's ceiling (mobCellMaxW) is right for 第12集 上 and wrong for
// 20261010第1期上·捣蛋鱼医生纯享 -- capped, that name came out 20261010第1期…
// on the tablet. Wide mode has no ceiling, so a cell is as wide as its name and
// the line is the only thing that ends it.
func TestMobileEpGridWideGivesASentenceItsRoom(t *testing.T) {
	saved, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = saved, savedPal })
	mob.w, mob.h = 675, 1080

	long := "20261010第1期上·捣蛋鱼医生纯享"

	var capped, wide, nameW float32
	measure := mob.w - 2*mobS(18)
	tt := ui.NewTester(func(c *ui.Context) {
		lo, hi := mobCellBounds(measure)
		nameW = mobCellWidth(c, long, 0, measure)
		capped = mobCellWidth(c, long, lo, hi)
		wide = mobCellWidth(c, long, lo, measure)
	}, int(mob.w), int(mob.h))
	tt.Frame()

	if capped != mobS(mobCellMaxW) {
		t.Fatalf("a keypad cell = %v, want the ceiling %v", capped, mobS(mobCellMaxW))
	}
	if wide <= capped {
		t.Fatalf("wide cell = %v, capped cell = %v: the name still has no room", wide, capped)
	}
	if wide < nameW {
		t.Fatalf("wide cell = %v, narrower than the name %v: it would be cut", wide, nameW)
	}
	if wide > measure {
		t.Fatalf("wide cell = %v, wider than the line %v", wide, measure)
	}
}
