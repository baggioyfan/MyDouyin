package app

import (
	"strings"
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

// TestMobileFollowRowMarksWhoIsBroadcasting pins 关注's row against what a
// follower looks for there: who is on air now stands first with 直播中 on the
// picture, and an account on air that the row's own list has not caught up
// with is still there -- the row reads the rooms as well as the follows
// (2026-12-05).
func TestMobileFollowRowMarksWhoIsBroadcasting(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 412, 892

	room := dy.Video{ID: "live:1", Author: "丙主播", AuthorID: "u3", Avatar: "x",
		Live: &dy.Live{WebRID: "7001", RoomID: "7001"}}
	a := &app{signedIn: true, follows: []dy.User{
		{ID: "u1", Name: "甲作者"},
		{ID: "u2", Name: "乙作者"},
	}, followLive: []dy.Video{room}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileFollowRow(c)
		})
	}, 412, 892)
	tt.Frame()

	if n := strings.Count(strings.Join(tt.Texts(), "|"), "直播中"); n != 1 {
		t.Fatalf("直播中 drawn %d times, want the one room: %q", n, tt.Texts())
	}
	if !tt.HasText("丙主播") {
		t.Fatalf("the account on air is not on the row: %q", tt.Texts())
	}
	// The room stands first: 直播中 is drawn before the other names.
	var liveAt, plainAt int
	for i, s := range tt.Texts() {
		switch {
		case s == "直播中":
			liveAt = i
		case s == "甲作者":
			plainAt = i
		}
	}
	if liveAt > plainAt {
		t.Fatalf("the account on air is not first: %q", tt.Texts())
	}

	// A room that ended is a profile again, and an account on air once is not
	// drawn twice.
	ended := room
	ended.Live = &dy.Live{WebRID: "7001", RoomID: "7001", Ended: true}
	a.followLive = []dy.Video{ended}
	tt.Frame()
	if tt.HasText("直播中") {
		t.Fatalf("an ended room is marked 直播中: %q", tt.Texts())
	}
	if strings.Count(strings.Join(tt.Texts(), "|"), "丙主播") != 0 {
		t.Fatalf("a room that ended is on the row as an account: %q", tt.Texts())
	}
}

// TestMobileDYItemsOpensARoomAsARoom pins the feed's live tile: it says 直播
// and opens the room, rather than being played as a video with no stream
// (2026-12-05).
func TestMobileDYItemsOpensARoomAsARoom(t *testing.T) {
	savedMob := mob
	t.Cleanup(func() { mob = savedMob })
	a := &app{}
	items := a.mobileDYItems([]dy.Video{
		{ID: "1", Author: "丙主播", Desc: "在播", Cover: "c",
			Live: &dy.Live{WebRID: "7001", RoomID: "7001"}},
		{ID: "2", Author: "甲作者", Desc: "一条视频", PlayURL: "http://x/v.mp4", Duration: 30},
	})
	if len(items) != 2 {
		t.Fatalf("items = %d, want both", len(items))
	}
	if items[0].badge != "直播" || items[0].open == nil {
		t.Fatalf("the room's tile = %+v, want 直播 that opens the room", items[0])
	}
	if items[0].play != nil {
		t.Fatal("the room's tile carries a video resolver")
	}
	if items[1].badge == "直播" {
		t.Fatal("a video is marked 直播")
	}
}

// TestMobileGridCreditsThePoster pins the line under a grid tile: 抖音's lists
// hand a tile a caption and an owner but no second line of their own, so the
// grid drew videos with nobody to credit until the owner stood in for the
// missing line (2026-12-05). A tile that has a line of its own keeps it, and a
// room's who-and-how-many line is not traded for the bare name.
func TestMobileGridCreditsThePoster(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 412, 892

	a := &app{}
	items := a.mobileDYItems([]dy.Video{
		{ID: "1", Author: "甲作者", Desc: "一条视频", PlayURL: "http://x/1.mp4", Duration: 30},
		{ID: "2", Author: "乙主播", Desc: "在播", Cover: "c",
			Live: &dy.Live{WebRID: "7001", RoomID: "7001", Viewers: "1.2万"}},
	})
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			mobileGrid(c, items, nil, nil, mobCovers43)
		})
	}, 412, 892)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if !tt.HasText("@甲作者") {
		t.Fatalf("the video's poster is not credited: %q", texts)
	}
	if n := strings.Count(texts, "@乙主播"); n != 1 {
		t.Fatalf("the room is credited %d times, want its own line once: %q", n, texts)
	}
	if !tt.HasText("直播") {
		t.Fatalf("the room lost its 直播 badge: %q", texts)
	}
}

// TestMobileDYBylineOpensTheOwner pins what the feed's page puts over a video:
// the owner's picture and name, and a tap on them that goes where the owner's
// videos are. A playing video had no owner on it and no way to reach one --
// the gap this fills (2026-12-05).
func TestMobileDYBylineOpensTheOwner(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 412, 892

	a := &app{}
	items := a.mobileDYItems([]dy.Video{{
		ID: "1", Author: "甲作者", AuthorID: "sec-1", Avatar: "http://x/a.jpg",
		Desc: "一条视频", PlayURL: "http://x/1.mp4", Duration: 30,
	}})
	if len(items) != 1 {
		t.Fatalf("items = %d, want one", len(items))
	}
	opened := false
	it := items[0]
	if it.owner == nil {
		t.Fatal("the video's owner is not openable")
	}
	it.owner = func() { opened = true }

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			mobileStreamMeta(c, it, nil)
		})
	}, 412, 892)
	tt.Frame()
	if !tt.HasText("@甲作者") {
		t.Fatalf("the video's owner is not written on the page: %q", tt.Texts())
	}
	if err := tt.Click("@甲作者"); err != nil {
		t.Fatalf("the owner's name takes no tap: %v", err)
	}
	if !opened {
		t.Fatal("a tap on the owner's name does not open the owner")
	}
}

// TestMobilePlayerCreditsTheOwner pins the player's own byline: what plays
// says who it is by, and a tap on that name opens the owner's videos -- the
// thing a playing video could not do at all (2026-12-05).
func TestMobilePlayerCreditsTheOwner(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.loading, mobPlay.err = false, false, ""
		mobPlay.title, mobPlay.sub, mobPlay.author, mobPlay.avatar = "", "", "", ""
		mobPlay.owner, mobPlay.surface, mobPlay.queue = nil, nil, nil
		mobPlay.mu.Unlock()
	})
	mob.w, mob.h = 412, 892

	opened := false
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.title, mobPlay.sub = true, "一条视频", "00:30"
	mobPlay.author, mobPlay.owner = "甲作者", func() { opened = true }
	mobPlay.mu.Unlock()

	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobilePlayerPage(c)
		})
	}, 412, 892)
	tt.Frame()
	if !tt.HasText("@甲作者") {
		t.Fatalf("the player does not say who posted what it plays: %q", tt.Texts())
	}
	if !tt.HasText("00:30") {
		t.Fatalf("the player lost the video's own line: %q", tt.Texts())
	}
	if err := tt.Click("@甲作者"); err != nil {
		t.Fatalf("the player's byline takes no tap: %v", err)
	}
	if !opened {
		t.Fatal("a tap on the player's byline does not open the owner")
	}
}
