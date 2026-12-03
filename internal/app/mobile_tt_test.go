package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// TestMobileTTDescTranslation pins the feed's 查看翻译: the toggle goes only
// on words the source says are foreign, the first tap trades the words for
// their Chinese in place, the next trades them back without asking the
// service again, and one answer is kept -- a swipe away and back shows the
// translation it already got, as the desktop's caption keeps its own.
func TestMobileTTDescTranslation(t *testing.T) {
	a := &app{posted: make(chan func(), 8)}
	asks := 0
	a.translateText = func(text, target string) (string, error) {
		asks++
		return "译：" + text, nil
	}
	pump := func() {
		for done := false; !done; {
			select {
			case fn := <-a.posted:
				fn()
			default:
				done = true
			}
		}
	}
	state := func(key string) (show bool, words string) {
		w := mobDescWordsAt(key)
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.show, w.words
	}
	waitFor := func(cond func() bool, what string) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			pump()
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("%s never happened", what)
	}

	got := a.mobileTTItems([]dy.Video{
		{ID: "1", PlayURL: "https://example.test/a.mp4", Desc: "hello world"},
		{ID: "2", PlayURL: "https://example.test/b.mp4", Desc: "中文文案"},
	})
	if got[0].trans == nil {
		t.Fatal("foreign words must carry the 查看翻译 toggle")
	}
	if got[1].trans != nil {
		t.Fatal("Chinese words must not carry the toggle")
	}

	got[0].trans()
	waitFor(func() bool {
		show, words := state(got[0].key)
		return show && words == "译：hello world"
	}, "the translation")
	if asks != 1 {
		t.Fatalf("the service was asked %d times, want 1", asks)
	}

	// 查看原文 trades back for the original, and does not ask again.
	got[0].trans()
	pump()
	if show, _ := state(got[0].key); show {
		t.Fatal("the second tap must show the original")
	}
	// And back to the Chinese, still without a second ask.
	got[0].trans()
	pump()
	if show, words := state(got[0].key); !show || words != "译：hello world" || asks != 1 {
		t.Fatalf("third tap: show=%v asks=%d, want the kept translation shown again", show, asks)
	}
}

// TestMobileTTDescTranslationRendering pins what the meta shows: the toggle
// under the words it serves, the Chinese standing in for the original while
// it is shown, and the label spelling out what it is doing while it waits.
func TestMobileTTDescTranslationRendering(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	mob.w, mob.h = 414, 800

	it := mobileItem{key: "tt-9-0", title: "hello world", author: "@there"}
	it.trans = func() {}

	draw := func() []string {
		tt := ui.NewTester(func(c *ui.Context) {
			mobileStreamMeta(c, it)
		}, 414, 800)
		return tt.Texts()
	}
	texts := draw()
	if !slices.Contains(texts, "查看翻译") {
		t.Fatalf("want the toggle on foreign words, got %q", texts)
	}

	w := mobDescWordsAt(it.key)
	w.mu.Lock()
	w.busy = true
	w.mu.Unlock()
	if texts := draw(); !slices.Contains(texts, "翻译中…") {
		t.Fatalf("while waiting the label must say so, got %q", texts)
	}
	w.mu.Lock()
	w.busy, w.words, w.show = false, "译：hello world", true
	w.mu.Unlock()
	texts = draw()
	if !slices.Contains(texts, "译：hello world") || slices.Contains(texts, "hello world") {
		t.Fatalf("the Chinese must stand in for the original, got %q", texts)
	}
	if !slices.Contains(texts, "查看原文") {
		t.Fatalf("want 查看原文 once translated, got %q", texts)
	}
}
