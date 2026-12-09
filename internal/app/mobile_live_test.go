package app

import (
	"testing"

	livepkg "douyin/internal/live"
)

// TestMobileLiveStreamPickPrefersHLS pins the phone's order of a room's
// addresses: the plan's HLS goes first -- the phone's player takes it without
// being asked -- then the two FLV answers, then an active line, HLS lines
// before FLV ones. The desktop prefers FLV outright, which a phone does not.
func TestMobileLiveStreamPickPrefersHLS(t *testing.T) {
	cases := []struct {
		name  string
		plan  livepkg.StreamPlan
		url   string
		proto string
	}{
		{"hls first", livepkg.StreamPlan{HlsURL: "https://h/hls.m3u8", FlvURL: "https://f/a.flv"}, "https://h/hls.m3u8", "HLS"},
		{"flv when no hls", livepkg.StreamPlan{FlvURL: "https://f/a.flv", FlvFallbackURL: "https://f/b.flv"}, "https://f/a.flv", "FLV"},
		{"flv fallback", livepkg.StreamPlan{FlvFallbackURL: "https://f/b.flv"}, "https://f/b.flv", "FLV"},
		{"hls line beats flv line", livepkg.StreamPlan{Lines: []livepkg.Line{
			{Active: true, URL: "https://f/a.flv"},
			{Active: true, URL: "https://h/x.m3u8"},
		}}, "https://h/x.m3u8", "HLS"},
		{"flv line as the last resort", livepkg.StreamPlan{Lines: []livepkg.Line{
			{Active: true, URL: "https://f/a.flv"},
		}}, "https://f/a.flv", "FLV"},
		{"inactive lines ignored", livepkg.StreamPlan{Lines: []livepkg.Line{
			{Active: false, URL: "https://h/x.m3u8"},
		}}, "", ""},
		{"nothing", livepkg.StreamPlan{}, "", ""},
	}
	for _, tc := range cases {
		url, proto := mobileLiveStreamPick(tc.plan)
		if url != tc.url || proto != tc.proto {
			t.Errorf("%s: pick = (%q, %q), want (%q, %q)", tc.name, url, proto, tc.url, tc.proto)
		}
	}
}

// TestMobileLiveQualityLabels pins the 清晰度 row: locked definitions stay off
// the row, the active one is what shows as resolved, and an answer with no
// active one still names its first unlocked definition rather than nothing.
func TestMobileLiveQualityLabels(t *testing.T) {
	plan := livepkg.StreamPlan{Qualities: []livepkg.Quality{
		{ID: "q1", Label: "原画", Active: true},
		{ID: "q2", Label: "超清"},
		{ID: "q3", Label: "蓝光8M", Locked: true},
	}}
	labels, current, idOf := mobileLiveQualityLabels(plan)
	if len(labels) != 2 || labels[0] != "原画" || labels[1] != "超清" {
		t.Errorf("labels = %v, want [原画 超清]", labels)
	}
	if current != "原画" {
		t.Errorf("current = %q, want 原画", current)
	}
	if idOf["超清"] != "q2" {
		t.Errorf("idOf[超清] = %q, want q2", idOf["超清"])
	}
	if _, ok := idOf["蓝光8M"]; ok {
		t.Errorf("locked definition leaked into the row")
	}

	labels, current, idOf = mobileLiveQualityLabels(livepkg.StreamPlan{Qualities: []livepkg.Quality{
		{ID: "q2", Label: "超清"},
	}})
	if current != "超清" || len(labels) != 1 || idOf["超清"] != "q2" {
		t.Errorf("no-active plan = (%v, %q), want 超清", labels, current)
	}
}

// TestMobileLiveStatusKey pins the follow's status keying: a channel with its
// own id is keyed by it, one without by platform and room -- the desktop's
// own keying, so statuses the desktop gathered still read here.
func TestMobileLiveStatusKey(t *testing.T) {
	if got := mobileLiveStatusKey(livepkg.Channel{ID: "c1", Platform: livepkg.PlatformHuya, RoomID: "9"}); got != "c1" {
		t.Errorf("keyed = %q, want c1", got)
	}
	if got := mobileLiveStatusKey(livepkg.Channel{Platform: livepkg.PlatformDouyu, RoomID: "42"}); got != "douyu:42" {
		t.Errorf("keyed = %q, want douyu:42", got)
	}
}
