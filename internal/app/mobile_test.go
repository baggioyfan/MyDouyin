package app

import (
	"runtime"
	"testing"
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
