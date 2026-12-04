package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// TestMobileGridFootAsksForMoreWhenThePageIsShort pins the rule 关注's paging
// broke: a page whose videos fit the frame never lays out anything to scroll
// (MaxY is zero), so a check that waited for a scroll waited for one that could
// not happen -- first page five videos, and the list ended there (2026-12-04).
func TestMobileGridFootAsksForMoreWhenThePageIsShort(t *testing.T) {
	short := &ui.ScrollState{} // one row of covers: nothing to scroll
	if !mobileGridFoot(short, 900) {
		t.Fatal("a page that does not fill the frame is not asked to fetch its next")
	}
	long := &ui.ScrollState{Y: 0, MaxY: 2000}
	if mobileGridFoot(long, 900) {
		t.Fatal("the top of a long page asks for the next page")
	}
	long.Y = 1000 // most of a screen above the foot
	if mobileGridFoot(long, 900) {
		t.Fatal("a screen above the foot the next page is asked for")
	}
	long.Y = 1600 // within the half-screen lookahead
	if !mobileGridFoot(long, 900) {
		t.Fatal("near the foot of a long page the next page is not asked for")
	}
	if mobileGridFoot(nil, 900) {
		t.Fatal("a grid with no scroll state asks for pages")
	}
}

// TestMobileFollowRowIsTheAccountsFollowed pins 关注's top row: the accounts the
// account follows, by avatar and name, and nothing at all while signed out.
func TestMobileFollowRowIsTheAccountsFollowed(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 412, 892

	a := &app{signedIn: true, follows: []dy.User{
		{ID: "u1", Name: "甲作者"},
		{ID: "u2", Name: "乙作者"},
	}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileFollowRow(c)
		})
	}, 412, 892)
	tt.Frame()
	for _, name := range []string{"甲作者", "乙作者"} {
		if !tt.HasText(name) {
			t.Fatalf("关注's row is missing %q", name)
		}
	}

	// Signed out there is no list to read: the row says nothing rather than
	// showing names that are not the account's.
	a.signedIn, a.follows = false, nil
	tt.Frame()
	if tt.HasText("甲作者") {
		t.Fatal("the row drew accounts while signed out")
	}
}

// TestMobileUserPageIsAnAccountsVideos pins the page the row opens: who it is
// over the videos they post.
func TestMobileUserPageIsAnAccountsVideos(t *testing.T) {
	savedMob, savedPal, savedUser := mob, pal, mobUser
	t.Cleanup(func() {
		mob, pal, mobUser = savedMob, savedPal, savedUser
	})
	mob.w, mob.h = 412, 892
	mobUser = &mobUserPage{user: dy.User{ID: "u1", Name: "甲作者", Handle: "jia"}}
	mobUser.list.mu.Lock()
	mobUser.list.items = []mobileItem{{key: "v1", title: "第一条"}}
	mobUser.list.loaded = true
	mobUser.list.mu.Unlock()

	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileUserView(c)
		})
	}, 412, 892)
	tt.Frame()
	for _, want := range []string{"甲作者", "jia", "第一条"} {
		if !tt.HasText(want) {
			t.Fatalf("the account page is missing %q", want)
		}
	}
}

// TestMobileRatesLeaveOutTheOddSteps pins 倍速's list on a phone: 0.75 and 1.25
// are not offered, the rest of the desktop's steps are, and a preference set to
// one the phone does not offer plays at the step nearest it.
func TestMobileRatesLeaveOutTheOddSteps(t *testing.T) {
	has := func(r float64) bool {
		for _, o := range mobileRates {
			if o == r {
				return true
			}
		}
		return false
	}
	for _, gone := range []float64{0.75, 1.25} {
		if has(gone) {
			t.Fatalf("倍速 still offers %vx", gone)
		}
	}
	for _, kept := range []float64{3, 2.5, 2, 1.75, 1.5, 1} {
		if !has(kept) {
			t.Fatalf("倍速 lost %vx", kept)
		}
	}
	if got := mobileRatePick(0.75); got != 1 {
		t.Fatalf("a stored 0.75x plays at %vx, want 1x", got)
	}
	if got := mobileRatePick(1.25); got != 1 && got != 1.5 {
		t.Fatalf("a stored 1.25x plays at %vx, want the nearest step", got)
	}
	if got := mobileRatePick(2); got != 2 {
		t.Fatalf("a stored 2x plays at %vx", got)
	}
}
