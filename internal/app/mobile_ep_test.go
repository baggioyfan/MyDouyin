package app

import (
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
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
