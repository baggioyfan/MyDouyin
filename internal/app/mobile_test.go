package app

import (
	"runtime"
	"strings"
	"testing"

	"douyin/internal/dy"
)

// TestMobilePlatform pins the one decision the fork adds to view(): which page
// tree a build takes. If this ever inverts, the desktop would silently start
// drawing the phone layout.
func TestMobilePlatform(t *testing.T) {
	t.Setenv("DY_FORCE_MOBILE", "")
	want := runtime.GOOS == "android" || runtime.GOOS == "ios"
	if got := mobilePlatform(); got != want {
		t.Fatalf("mobilePlatform() = %v on %s, want %v", got, runtime.GOOS, want)
	}

	t.Setenv("DY_FORCE_MOBILE", "1")
	if !mobilePlatform() {
		t.Fatal("DY_FORCE_MOBILE=1 must take the phone path")
	}
}

// TestMobileSources pins the frame's two bars: every source has a home, the
// keys inside one source are distinct (they key the bottom bar's taps), and
// every source the app can be put in has a bar to show.
func TestMobileSources(t *testing.T) {
	seenSource := map[appMode]bool{}
	for _, s := range mobileSources {
		if seenSource[s.mode] {
			t.Errorf("%s is listed twice in mobileSources", s.mode)
		}
		seenSource[s.mode] = true
		if len(s.roots) == 0 {
			t.Errorf("%s has no roots, so its frame would have an empty bottom bar", s.mode)
		}
		if len(s.roots) > 7 {
			t.Errorf("%s has %d roots; the bottom bar fits seven", s.mode, len(s.roots))
		}
		seenRoot := map[string]bool{}
		for _, r := range s.roots {
			if r.label == "" || r.icon == nil || r.key == "" {
				t.Errorf("%s has an incomplete root %+v", s.mode, r)
			}
			if seenRoot[r.key] {
				t.Errorf("%s lists %q twice", s.mode, r.key)
			}
			seenRoot[r.key] = true
		}
	}
	for _, m := range []appMode{modeDouyin, modeHongguo, modeTikTok, modeBili, modeYouTube, modeRenren, modeTVBox} {
		if !seenSource[m] {
			t.Errorf("%s has no entry in mobileSources, so the pills would miss it", m)
		}
	}
}

// TestMobileSourceIndex pins the lookup that keeps the pills on the source the
// app is actually on, including the fallback for a mode the table omits.
func TestMobileSourceIndex(t *testing.T) {
	for i, s := range mobileSources {
		if got := mobileSourceIndex(s.mode); got != i {
			t.Errorf("mobileSourceIndex(%s) = %d, want %d", s.mode, got, i)
		}
	}
	if got := mobileSourceIndex(appMode(200)); got != 0 {
		t.Errorf("mobileSourceIndex(unknown) = %d, want 0", got)
	}
}

// TestMobileChromeH pins that the source line is taken off the page's height
// on a home root only: if it were always reserved, the feed would leave a gap
// on every other root, and if never, the feed would run under its own top bar.
func TestMobileChromeH(t *testing.T) {
	prev := mob
	defer func() { mob = prev }()

	mob.root = 0
	if got := mobileChromeH(); got != mobSourceH+mobTabH {
		t.Errorf("home chrome = %v, want %v", got, mobSourceH+mobTabH)
	}
	mob.root = 1
	if got := mobileChromeH(); got != mobTabH {
		t.Errorf("inner chrome = %v, want %v", got, mobTabH)
	}
}

// TestMobileEverySourceHasMine pins that 我的 is reachable from every bar: it is
// where the account and the way in live, and the native apps all keep it.
func TestMobileEverySourceHasMine(t *testing.T) {
	for _, s := range mobileSources {
		found := false
		for _, r := range s.roots {
			if r.key == "me" || r.key == "mine" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s has no 我的 root, so its account is unreachable", s.mode)
		}
	}
}

// TestMobileAuthOf pins what 我的 says about each source: a way in where the
// app has a login, and words instead of a dead button where it has not.
func TestMobileAuthOf(t *testing.T) {
	a := &app{}
	cases := []struct {
		mode   appMode
		open   bool
		wantAt string
	}{
		{modeDouyin, true, ""},
		{modeBili, true, ""},
		{modeRenren, true, ""},
		{modeHongguo, false, "匿名身份"},
		{modeYouTube, false, "Google"},
		{modeTVBox, false, "桌面端"},
	}
	for _, c := range cases {
		a.mode = c.mode
		au := a.mobileAuthOf(c.mode)
		if got := au.open != nil; got != c.open {
			t.Errorf("%s: opens a login = %v, want %v", c.mode, got, c.open)
		}
		if !c.open && !strings.Contains(au.note, c.wantAt) {
			t.Errorf("%s: note %q does not explain itself with %q", c.mode, au.note, c.wantAt)
		}
		if au.name == "" {
			t.Errorf("%s: the account page would have no name", c.mode)
		}
	}
}

// TestMobileAuthOfReadsTheLiveAccount pins where 我的 takes the account from:
// the app's own state, which is the source in use's. dySnap holds Douyin's
// only while TikTok is in use, so a phone that logged in to Douyin and never
// switched read the empty snapshot and said 未登录 (2026-12-04).
func TestMobileAuthOfReadsTheLiveAccount(t *testing.T) {
	a := &app{
		mode:     modeDouyin,
		signedIn: true,
		me:       dy.User{Name: "老张", Handle: "dz", Place: "温州"},
	}
	au := a.mobileAuthOf(modeDouyin)
	if !au.signedIn {
		t.Fatal("a signed-in Douyin shows as signed out")
	}
	if au.name != "老张" || au.detail != "dz · 温州" {
		t.Fatalf("name = %q, detail = %q, want the live account", au.name, au.detail)
	}

	// The snapshot is Douyin put aside for TikTok: it alone is no login.
	a = &app{mode: modeDouyin, dySnap: &platformSnapshot{signedIn: true}}
	if au := a.mobileAuthOf(modeDouyin); au.signedIn {
		t.Fatal("the snapshot was taken for the live login")
	}

	// TikTok in use reads its own live state the same way.
	a = &app{mode: modeTikTok, signedIn: true, me: dy.User{Name: "tt"}}
	if au := a.mobileAuthOf(modeTikTok); !au.signedIn || au.name != "tt" {
		t.Fatalf("TikTok shows %+v, want its live account", au)
	}
}

// TestMobilePlayableEmptyURL pins that a resolver which answers nothing is an
// error the player shows, not a blank page.
func TestMobilePlayableEmptyURL(t *testing.T) {
	a := &app{}
	drain := a.mobileDYPlayable("k", dy.Video{})
	if _, err := drain(t.Context()); err == nil {
		t.Fatal("a video with no address must report an error")
	}
}

// TestMobileDYLiveItems pins what 抖音's room wall keeps and drops: an ended
// room is off the wall, and a tile names the host and the viewers the list
// returned.
func TestMobileDYLiveItems(t *testing.T) {
	a := &app{}
	got := a.mobileDYLiveItems([]dy.Video{
		{ID: "1", Desc: "在播的", Author: "someone", Cover: "https://example.test/c.jpg",
			Live: &dy.Live{RoomID: "1", Viewers: "41"}},
		{ID: "2", Desc: "结束了的", Live: &dy.Live{RoomID: "2", Ended: true}},
		{ID: "3", Desc: "不是直播"},
	})
	if len(got) != 1 {
		t.Fatalf("kept %d tiles, want 1: %+v", len(got), got)
	}
	if got[0].desc != "@someone · 41 在看" {
		t.Errorf("desc = %q, want the host and the viewer count", got[0].desc)
	}
	if got[0].open == nil {
		t.Error("a room on the wall must be tappable")
	}
}

// TestMobileDYLiveURL pins the order 抖音's room stream is picked in, the same
// one TikTok's wall uses: H.264 before anything the phone might not decode.
func TestMobileDYLiveURL(t *testing.T) {
	v := dy.Video{Live: &dy.Live{
		HLS:     "hls",
		Streams: []dy.LiveStream{{URL: "hevc"}, {URL: "avc", H264: true}},
	}}
	if got := mobileDYLiveURL(v); got != "avc" {
		t.Errorf("mobileDYLiveURL = %q, want the H.264 stream", got)
	}
	if got := mobileDYLiveURL(dy.Video{Live: &dy.Live{}}); got != "" {
		t.Errorf("a room with no stream = %q, want empty so the player says so", got)
	}
}
