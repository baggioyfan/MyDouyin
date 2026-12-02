package app

import (
	"testing"

	"douyin/internal/dy"
)

// TestMobileTTItemsSkipsRooms pins that the feed's list drops a room: a room
// carries no file, and a page that kept it would open a player with nothing in
// it.
func TestMobileTTItemsSkipsRooms(t *testing.T) {
	a := &app{}
	got := a.mobileTTItems([]dy.Video{
		{ID: "1", PlayURL: "https://example.test/a.mp4", Desc: "视频"},
		{ID: "live:2", Desc: "直播", Live: &dy.Live{RoomID: "2", HLS: "https://example.test/live.m3u8"}},
		{ID: "3", Desc: "没有播放地址"},
	})
	if len(got) != 1 {
		t.Fatalf("kept %d items, want 1 (only the video with a stream): %+v", len(got), got)
	}
	if got[0].title != "视频" {
		t.Errorf("kept %q, want the one video", got[0].title)
	}
	if got[0].open == nil {
		t.Error("a feed item with a stream must be tappable")
	}
}

// TestMobileTTLiveItems pins what the room wall shows and drops: an ended room
// is not on the wall, and a room's tile says who is on and how many watch.
func TestMobileTTLiveItems(t *testing.T) {
	a := &app{}
	got := a.mobileTTLiveItems([]dy.Video{
		{ID: "live:1", Desc: "在播的", Author: "someone", Cover: "https://example.test/c.jpg",
			Live: &dy.Live{RoomID: "1", Viewers: "1.2万"}},
		{ID: "live:2", Desc: "结束了的", Live: &dy.Live{RoomID: "2", Ended: true}},
	})
	if len(got) != 1 {
		t.Fatalf("kept %d rooms, want 1 (the ended one is off the wall)", len(got))
	}
	it := got[0]
	if it.cover != "https://example.test/c.jpg" {
		t.Errorf("cover = %q, want the room's", it.cover)
	}
	if it.desc != "@someone · 1.2万 在看" {
		t.Errorf("desc = %q, want the author and the viewers", it.desc)
	}
	if it.open == nil {
		t.Error("a room on the wall must be tappable")
	}
}

// TestMobileTTLiveURL pins the order a room's stream is picked in: H.264
// first, because that is what the phone's own player takes without question.
func TestMobileTTLiveURL(t *testing.T) {
	cases := []struct {
		name string
		v    dy.Video
		want string
	}{
		{"h264 variant", dy.Video{Live: &dy.Live{
			HLS: "hls", H264HLS: "h264",
			Streams: []dy.LiveStream{{URL: "first"}},
		}}, "h264"},
		{"h264 stream", dy.Video{Live: &dy.Live{
			HLS:     "hls",
			Streams: []dy.LiveStream{{URL: "hevc"}, {URL: "avc", H264: true}},
		}}, "avc"},
		{"plain hls", dy.Video{Live: &dy.Live{HLS: "hls"}}, "hls"},
		{"first stream", dy.Video{Live: &dy.Live{
			Streams: []dy.LiveStream{{URL: "only"}},
		}}, "only"},
		{"nothing", dy.Video{Live: &dy.Live{}}, ""},
	}
	for _, c := range cases {
		if got := mobileTTLiveURL(c.v); got != c.want {
			t.Errorf("%s: mobileTTLiveURL = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestMobileTTRoomRef pins what a room is asked for by: the handle when the
// list had one, since it survives a room that moved, else the numeric id.
func TestMobileTTRoomRef(t *testing.T) {
	if got := mobileTTRoomRef(dy.Video{Live: &dy.Live{RoomID: "700", WebRID: "someone"}}); got != "someone" {
		t.Errorf("mobileTTRoomRef = %q, want the handle", got)
	}
	if got := mobileTTRoomRef(dy.Video{Live: &dy.Live{RoomID: "700"}}); got != "700" {
		t.Errorf("mobileTTRoomRef = %q, want the room id", got)
	}
	if got := mobileTTRoomRef(dy.Video{}); got != "" {
		t.Errorf("mobileTTRoomRef on a non-room = %q, want empty", got)
	}
}

// TestMobileTTQualities pins that a single definition offers no switch: 自动 is
// not itself a definition, so one gear plus 自动 is still one choice, and the
// page would otherwise draw a 清晰度 button that cannot do anything.
func TestMobileTTQualities(t *testing.T) {
	one := mobileTTQualities(dy.Video{Qualities: []dy.Quality{{Name: "720p", URL: "u"}}})
	if one != nil {
		t.Errorf("one definition = %v, want nil so no switch is drawn", one)
	}
	two := mobileTTQualities(dy.Video{Qualities: []dy.Quality{
		{Name: "720p", URL: "a"},
		{Name: "1080p", URL: "b"},
	}})
	if len(two) != 3 || two[0] != mobileTTAuto {
		t.Errorf("two definitions = %v, want 自动 first and then both", two)
	}
}

// TestMobileTTPlayableEmptyURL pins that a video with no address is an error
// the player shows, not a blank page.
func TestMobileTTPlayableEmptyURL(t *testing.T) {
	a := &app{}
	if _, err := a.mobileTTPlayable("k", dy.Video{})(t.Context()); err == nil {
		t.Fatal("a video with no address must report an error")
	}
}

// TestMobileTTPlayableKeepsSourceURL pins that a tap on the feed resolves the
// URL the client returned, at the definition the client called 智能 -- i.e.
// that picking no gear does not drop the stream.
func TestMobileTTPlayableKeepsSourceURL(t *testing.T) {
	a := &app{}
	pl, err := a.mobileTTPlayable("k", dy.Video{
		PlayURL: "https://example.test/v.mp4",
		Desc:    "标题",
		Cover:   "https://example.test/c.jpg",
	})(t.Context())
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if pl.source != "https://example.test/v.mp4" {
		t.Errorf("source = %q, want the client's own address", pl.source)
	}
	if !pl.vod {
		t.Error("a video must be a VOD: the player draws a bar and an end only for one")
	}
	if pl.title != "标题" || pl.cover != "https://example.test/c.jpg" {
		t.Errorf("title/cover = %q/%q, want the video's", pl.title, pl.cover)
	}
}
