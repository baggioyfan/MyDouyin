package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// liveAccountTester draws 直播's 我的 page at phone size, with the live app
// already in place: the platforms' cookies are what the page reads, and a
// test sets them rather than logging in to 虎牙 (2026-12-09).
func liveAccountTester(a *app) *ui.Tester {
	mob.w, mob.h = 412, 892
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileAccountPage(c)
			a.mobileLoginSheet(c) // the frame draws it over the page, as the view does
		})
	}, 412, 892)
	tt.Frame()
	return tt
}

// TestMobileLiveAccountCountsThePlatforms pins the line the desktop's rail
// carries: how many of the four are signed in, over the four rows that say
// which. A phone that never saw it had no way to tell a signed-in 虎牙 from a
// stranger's.
func TestMobileLiveAccountCountsThePlatforms(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobLive.authOpen, mobLive.authPlat = false, ""
	})
	a := &app{mode: modeLive, posted: make(chan func(), 8)}
	a.ml = &liveApp{liveCookies: &liveCookies{overseas: map[livepkg.Platform][]dy.Cookie{}}}
	a.ml.huyaLoggedIn = true
	a.ml.douyuLoggedIn = true

	tt := liveAccountTester(a)
	if !tt.HasText("已登录 2/4 平台 · 扫码解锁原画码率与弹幕互动") {
		t.Fatalf("the page does not count the platforms; texts=%q", tt.Texts())
	}
	for _, label := range []string{"虎牙", "斗鱼", "B站", "抖音"} {
		if !tt.HasText(label) {
			t.Errorf("the page has no row for %s; texts=%q", label, tt.Texts())
		}
	}
	if !tt.HasText("退出登录") && !tt.HasText("管理") {
		t.Errorf("a signed-in platform has no way out; texts=%q", tt.Texts())
	}

	// One platform signed in, the count follows.
	a.ml.douyuLoggedIn = false
	tt = liveAccountTester(a)
	if !tt.HasText("已登录 1/4 平台 · 扫码解锁原画码率与弹幕互动") {
		t.Fatalf("the count did not follow the platforms; texts=%q", tt.Texts())
	}
	// And none: the page says so rather than claiming a login.
	a.ml.huyaLoggedIn = false
	tt = liveAccountTester(a)
	if !tt.HasText("尚未登录平台 · 扫码解锁原画码率与弹幕互动") {
		t.Fatalf("an empty account still claims a login; texts=%q", tt.Texts())
	}
}

// TestMobileLiveAccountOpensTheLogin pins the way in: a tap on 虎牙 opens its
// own login over the frame, with the count still on it, and the back key --
// which asks the sheet first -- drops it again.
func TestMobileLiveAccountOpensTheLogin(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobLive.authOpen, mobLive.authPlat = false, ""
	})
	a := &app{mode: modeLive, posted: make(chan func(), 8)}
	a.ml = &liveApp{liveCookies: &liveCookies{overseas: map[livepkg.Platform][]dy.Cookie{}}}
	t.Cleanup(func() { a.ml.auth.huya.loading = false })
	// The code is fetched off a network this test has none of; asking for it
	// is the poll's business, not the page's.
	a.ml.auth.huya.loading = true

	tt := liveAccountTester(a)
	if err := tt.Click("虎牙"); err != nil {
		t.Fatalf("the 虎牙 row cannot be tapped: %v", err)
	}
	tt.Frame()
	if !mobLive.authOpen || mobLive.authPlat != livepkg.PlatformHuya {
		t.Fatalf("tap = open %v, platform %q; want 虎牙's login", mobLive.authOpen, mobLive.authPlat)
	}
	if !a.ml.auth.open {
		t.Fatal("the flows were not told a login is on screen")
	}
	if !tt.HasText("登录 虎牙") {
		t.Fatalf("the sheet does not name the platform; texts=%q", tt.Texts())
	}
	if !tt.HasText("已登录 0/4 平台") {
		t.Fatalf("the sheet lost the count; texts=%q", tt.Texts())
	}
	if !tt.HasText("刷新二维码") {
		t.Fatalf("the sheet has no way to ask for another code; texts=%q", tt.Texts())
	}
	// 虎牙 and 斗鱼 both answer with a web page when the code is not enough.
	if !tt.HasText("网页密码登录") {
		t.Fatalf("the sheet has no web login; texts=%q", tt.Texts())
	}

	if !a.mobileLoginOn() {
		t.Fatal("the sheet does not claim the frame, so back would leave the source")
	}
	a.mobileLoginOff()
	tt.Frame()
	if mobLive.authOpen || a.ml.auth.open {
		t.Fatalf("back left the login up: sheet %v, flows %v", mobLive.authOpen, a.ml.auth.open)
	}
}

// TestMobileLiveLoggedCardFitsTheFrame pins 退出登录 inside the frame. The
// card sized itself with the frame's width while the sheet keeps a phone's
// column on a tablet, so the way out ran off the right edge (2026-12-09).
func TestMobileLiveLoggedCardFitsTheFrame(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobLive.authOpen, mobLive.authPlat = false, ""
	})
	for _, size := range []struct {
		name string
		w, h float32
	}{
		{"phone", 412, 892},
		{"tablet upright", 844, 1350},
		{"tablet on its side", 1350, 844},
	} {
		mob.w, mob.h = size.w, size.h
		a := &app{mode: modeLive, posted: make(chan func(), 8), signedIn: true}
		a.ml = &liveApp{liveCookies: &liveCookies{overseas: map[livepkg.Platform][]dy.Cookie{}}}
		mobLive.authOpen, mobLive.authPlat = true, livepkg.PlatformDouyin
		a.ml.auth.open = true

		tt := ui.NewTester(func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileLIVEAuthSheet(c)
			})
		}, int(size.w), int(size.h))
		tt.Frame()
		if !tt.HasText("抖音 已登录") {
			t.Fatalf("%s: a signed-in platform drew no card; texts=%q", size.name, tt.Texts())
		}
		out, ok := tt.Find("退出登录")
		if !ok {
			t.Fatalf("%s: the card has no way out; texts=%q", size.name, tt.Texts())
		}
		if out.X < 0 || out.X+out.W > mob.w {
			t.Errorf("%s: 退出登录 runs from %.0f to %.0f, the frame is %.0f wide",
				size.name, out.X, out.X+out.W, mob.w)
		}
	}
}

// TestMobileLiveLoggedPlatformShowsItself pins the card a platform already
// signed in shows: it says which one it is and what that unlocked, and offers
// 退出登录 -- the desktop's own card, in a phone's box.
func TestMobileLiveLoggedPlatformShowsItself(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobLive.authOpen, mobLive.authPlat = false, ""
	})
	a := &app{mode: modeLive, posted: make(chan func(), 8)}
	a.ml = &liveApp{liveCookies: &liveCookies{overseas: map[livepkg.Platform][]dy.Cookie{}}}
	a.ml.huyaLoggedIn = true
	// Opening a platform that is already signed in starts no flow at all.
	mobLive.authOpen, mobLive.authPlat = true, livepkg.PlatformHuya
	a.ml.auth.open = true

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileLIVEAuthSheet(c)
		})
	}, 412, 892)
	tt.Frame()
	if !tt.HasText("虎牙 已登录") {
		t.Fatalf("a signed-in platform drew no card; texts=%q", tt.Texts())
	}
	if !tt.HasText("已解锁高码率原画直播") {
		t.Fatalf("the card does not say what the login unlocked; texts=%q", tt.Texts())
	}
	if !tt.HasText("退出登录") {
		t.Fatalf("the card has no way out; texts=%q", tt.Texts())
	}
	for _, leaked := range []string{"刷新二维码", "网页密码登录"} {
		if tt.HasText(leaked) {
			t.Errorf("a signed-in platform still offers %q", leaked)
		}
	}
	if got := tt.Texts(); len(got) == 0 || !strings.Contains(strings.Join(got, "|"), "已登录 1/4 平台") {
		t.Fatalf("the sheet lost the count; texts=%q", got)
	}
}
