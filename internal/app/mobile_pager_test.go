package app

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// pagerView is a feed in a window the size of a phone's, with the chrome a home
// root keeps stood in for by two boxes, so the feed gets exactly the height the
// real frame gives it. opened records which page's video a tap played.
func pagerView(items []mobileItem, p *mobPager, opened *int) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).Width(mob.w).Height(mobSourceH)
			(&app{}).mobileStreamFeed(c, items, nil, p, nil, nil)
			ui.Box(c).Width(mob.w).Height(mobTabH)
		})
	}
}

func pagerItems(n int, opened *int) []mobileItem {
	items := make([]mobileItem, n)
	for i := range items {
		items[i] = mobileItem{
			key:   fmt.Sprintf("pager-%d", i),
			title: fmt.Sprintf("第 %d 页", i+1),
			open:  func() { *opened = i },
		}
	}
	return items
}

func pagerStart(t *testing.T) (restore func()) {
	prev := mob
	return func() { mob = prev }
}

// TestMobileFeedPagerDragsToAPage pins what a finger does to the feed: it drags
// the pages and lets go, and the feed comes to rest on a page -- never between
// two of them, which is what a snapping Scroll did, its snapping answering a
// touchpad and a wheel but not a finger.
func TestMobileFeedPagerDragsToAPage(t *testing.T) {
	defer pagerStart(t)()
	mob.w, mob.h, mob.root = 393, 852, 0

	var opened int
	items := pagerItems(6, &opened)
	var p mobPager
	tt := ui.NewTester(pagerView(items, &p, &opened), 393, 852)
	tt.Frame()

	h := mob.h - mobileChromeH() // one page's height: the feed's own share
	if h <= 0 {
		t.Fatalf("page height %v", h)
	}

	// A drag well past half a page, slow, and held still before the finger
	// lifts: no throw, so it must go on to the next page and no further.
	tt.FingerDown(196, 700)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 700-float32(i)*90)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.FingerUp(196, 100)
	tt.Advance(2 * time.Second)
	tt.Frame()

	page := float64(-p.at.Y / h)
	if math.Abs(page-math.Round(page)) > 1e-3 {
		t.Fatalf("the feed rested at %.3f of a page (%v): between two videos", page, p.at.Y)
	}
	if p.at.Y < -float32(6-1)*h || p.at.Y > 0 {
		t.Fatalf("the feed rested at %v, past its own end", p.at.Y)
	}
}

// TestMobileFeedPagerTapPlaysTheRestingPage pins that a tap is a tap: it plays
// the page the feed rests on, wherever the finger put it, and a drag that moved
// the pages plays nothing.
func TestMobileFeedPagerTapPlaysTheRestingPage(t *testing.T) {
	defer pagerStart(t)()
	mob.w, mob.h, mob.root = 393, 852, 0

	var opened int
	items := pagerItems(6, &opened)
	var p mobPager
	tt := ui.NewTester(pagerView(items, &p, &opened), 393, 852)
	tt.Frame()

	h := mob.h - mobileChromeH()

	// A tap on the first page plays it.
	tt.ClickAt(196, 400)
	if opened != 0 {
		t.Fatalf("a tap on the first page played %d, want 0", opened)
	}

	// A drag to the next page is not a tap: nothing plays while the pages move.
	opened = -1
	tt.FingerDown(196, 700)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 700-float32(i)*90)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.FingerUp(196, 100)
	tt.Advance(2 * time.Second)
	tt.Frame()
	if opened != -1 {
		t.Fatalf("a drag played page %d: the move ended as a click", opened)
	}

	// And a tap where it landed plays the page it landed on.
	tt.ClickAt(196, 400)
	if want := p.page(h); opened != want {
		t.Fatalf("a tap where the feed rested played %d, want %d", opened, want)
	}
}

// TestMobileFeedPagerFit pins the pager's own arithmetic: it rests on a page
// that exists, however the list or the frame changed under it.
func TestMobileFeedPagerFit(t *testing.T) {
	var p mobPager
	const h = float32(750)

	// A list that shrank under a pager left on its last page.
	p.at = ui.Point{Y: -99999}
	p.fit(3, h)
	if p.at.Y != -2*h {
		t.Fatalf("fit left the pager at %v, want %v", p.at.Y, -2*h)
	}
	if got := p.page(h); got != 2 {
		t.Fatalf("page = %d, want 2", got)
	}

	// Dragged above the top, it sits back at the first.
	p.at = ui.Point{Y: 40}
	p.fit(3, h)
	if p.at.Y != 0 || p.page(h) != 0 {
		t.Fatalf("fit left the pager at %v, want the first page", p.at.Y)
	}

	// No list, no height: nowhere to go, and nothing to divide by.
	p.at = ui.Point{Y: -100}
	p.fit(0, h)
	if p.at.Y != 0 || p.page(h) != 0 {
		t.Fatalf("an empty feed left the pager at %v", p.at.Y)
	}
	p.fit(3, 0)
	if p.page(0) != 0 {
		t.Fatalf("a pageless feed said page %d", p.page(0))
	}
}

// TestMobileFeedPagerPullsToRefresh pins what a wall that takes a refresh owes
// a finger: a pull down on its first page says how far it has to go, and a
// let-go past the mark asks for another run of it. A pull short of the mark is
// no ask -- a scroll back up is not a refresh -- and a page further down pulls
// nothing at all.
func TestMobileFeedPagerPullsToRefresh(t *testing.T) {
	defer pagerStart(t)()
	mob.w, mob.h, mob.root = 393, 852, 0

	var opened, refreshed int
	items := pagerItems(6, &opened)
	var p mobPager
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c).Width(mob.w).Height(mobSourceH)
			(&app{}).mobileStreamFeed(c, items, nil, &p, nil, func() { refreshed++ })
			ui.Box(c).Width(mob.w).Height(mobTabH)
		})
	}
	tt := ui.NewTester(view, 393, 852)
	tt.Frame()

	pull := func(dist float32) {
		const steps = 8
		tt.FingerDown(196, 300)
		for i := 1; i <= steps; i++ {
			tt.Advance(50 * time.Millisecond)
			tt.FingerMove(196, 300+dist*float32(i)/steps)
			tt.Frame()
		}
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		if !tt.HasText("松开刷新") && !tt.HasText("下拉刷新") {
			t.Fatalf("a pull of %v says nothing about refreshing: %q", dist, tt.Texts())
		}
		tt.FingerUp(196, 300+dist)
		tt.Advance(time.Second)
		tt.Frame()
	}

	// Short of the mark: it says 下拉刷新, and letting go asks for nothing.
	pull(mobS(mobPullRefresh) * 0.8)
	if refreshed != 0 {
		t.Fatalf("a pull short of the mark asked for a refresh")
	}
	// Past the mark: it says 松开刷新, and letting go asks once.
	pull(mobS(mobPullRefresh) * 6)
	if refreshed != 1 {
		t.Fatalf("a pull past the mark asked %d times, want once", refreshed)
	}
	// Further down the wall there is nothing above to pull: the second page
	// drags within the pages and asks for nothing.
	tt.FingerDown(196, 700)
	for i := 1; i <= 6; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.FingerMove(196, 700-float32(i)*90)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.FingerUp(196, 100)
	tt.Advance(2 * time.Second)
	tt.Frame()
	if refreshed != 1 {
		t.Fatalf("a drag on the wall asked for a refresh: %d", refreshed)
	}
}
