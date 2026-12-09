package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/xm"
)

// TestMobileXmGridGivesAWideScreenMoreColumns pins how many covers a row
// holds: two on a phone, three on a tablet held upright, five on the same
// tablet on its side. Two to a row across 1350 points drew 650-point posters
// and pushed every title off the page (2026-12-09).
func TestMobileXmGridGivesAWideScreenMoreColumns(t *testing.T) {
	savedMob := mob
	t.Cleanup(func() { mob = savedMob })
	cases := []struct {
		name string
		w, h float32
		want int
	}{
		{"phone", 412, 892, 2},
		{"small phone", 360, 780, 2},
		{"phone on its side", 892, 412, 5},
		{"tablet upright", 844, 1350, 3},
		{"tablet on its side", 1350, 844, 5},
	}
	for _, tc := range cases {
		mob.w, mob.h = tc.w, tc.h
		if got := mobileXmGridCols(); got != tc.want {
			t.Errorf("%s: %d columns, want %d", tc.name, got, tc.want)
		}
	}
}

// TestMobileXmGridKeepsItsCardsOnThePage draws a row of covers and checks
// they end inside the frame: the point of picking the count from the width.
func TestMobileXmGridKeepsItsCardsOnThePage(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 1350, 844
	a := &app{}
	x := &xmApp{}
	items := make([]xm.Album, 7)
	for i := range items {
		items[i] = xm.Album{ID: string(rune('a' + i)), Title: "专辑" + string(rune('A'+i)), TrackCount: 10}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileXmAlbumGrid(c, x, "g", items)
		})
	}, 1350, 844)
	tt.Frame()
	for _, al := range items {
		r, ok := tt.Find(al.Title)
		if !ok {
			t.Fatalf("album %q is not on the page", al.Title)
		}
		if r.X+r.W > mob.w {
			t.Errorf("album %q runs off the page: %.0f..%.0f of %.0f", al.Title, r.X, r.X+r.W, mob.w)
		}
	}
}

// TestMobileXmShelfFillsAWideScreen pins the shelf's shape where the width
// buys more than a phone's three cards: the albums go in rows that fill the
// page, every card whole and inside it, instead of one phone-sized strip over
// half a page of black (2026-12-09).
func TestMobileXmShelfFillsAWideScreen(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	for _, size := range []struct {
		name string
		w, h float32
	}{{"tablet upright", 844, 1350}, {"tablet on its side", 1350, 844}} {
		mob.w, mob.h = size.w, size.h
		a := &app{}
		x := &xmApp{}
		items := make([]xm.Album, 8)
		for i := range items {
			items[i] = xm.Album{ID: fmt.Sprintf("%d", i), Title: fmt.Sprintf("专辑%d", i), TrackCount: 10}
		}
		cols, cardW := mobileXmShelfCols()
		if cols < 4 {
			t.Fatalf("%s: %d cards across, a wide shelf needs rows", size.name, cols)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileXmShelfRow(c, x, xm.Shelf{ID: "hot", Title: "热门推荐", Items: items})
			})
		}, int(size.w), int(size.h))
		tt.Frame()
		lines := map[float32]bool{}
		for _, al := range items {
			r, ok := tt.Find(al.Title)
			if !ok {
				t.Fatalf("%s: album %q is not on the page", size.name, al.Title)
			}
			if r.X+r.W > mob.w {
				t.Errorf("%s: album %q runs off the page: %.0f..%.0f of %.0f",
					size.name, al.Title, r.X, r.X+r.W, mob.w)
			}
			if r.W > cardW+1 {
				t.Errorf("%s: album %q is %.0f wide, the row gives %0.f", size.name, al.Title, r.W, cardW)
			}
			lines[r.Y] = true
		}
		if want := (len(items) + cols - 1) / cols; len(lines) != want {
			t.Errorf("%s: the shelf takes %d rows, want %d", size.name, len(lines), want)
		}
	}
}

// TestMobileXmShelfLeavesRoomForItsFoot pins the strip's height against the
// card it holds: the 看专辑 button at a card's foot used to be cut in half on
// every screen, a shelf budgeting 74 points for a foot that needs 120
// (2026-12-09).
func TestMobileXmShelfLeavesRoomForItsFoot(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	for _, size := range []struct {
		name string
		w, h float32
	}{{"phone", 412, 892}, {"tablet", 1350, 844}} {
		mob.w, mob.h = size.w, size.h
		a := &app{}
		x := &xmApp{}
		_, cardW := mobileXmShelfCols()
		tt := ui.NewTester(func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileXmAlbumCard(c, x, "c", xm.Album{ID: "1001", Title: "三体全集有声剧", Author: "喜马演播团", TrackCount: 202}, cardW)
			})
		}, int(size.w), int(size.h))
		tt.Frame()
		foot, ok := tt.Find("看专辑")
		if !ok {
			t.Fatalf("%s: the card has no 看专辑", size.name)
		}
		cardH := foot.Y + foot.H
		if strip := mobileXmShelfH(cardW); strip < cardH {
			t.Errorf("%s: strip is %.1f tall, the card draws to %.1f -- its foot is cut",
				size.name, strip, cardH)
		}
	}
}
