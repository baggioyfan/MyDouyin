package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

// listenLayoutFixture arms one live-looking listen session with its chapter
// text already loaded, so the two page shapes can be drawn without a network.
func listenLayoutFixture(t *testing.T) *app {
	t.Helper()
	saved := mobFQL
	t.Cleanup(func() { mobFQL = saved })
	a := fqTestApp()
	mobFQL.on, mobFQL.open = true, true
	mobFQL.loading, mobFQL.paused = false, true
	mobFQL.mode = "smart"
	mobFQL.sourceID, mobFQL.bookID = fq.BuiltinSourceID, "b1"
	mobFQL.title = "夜的命名术"
	mobFQL.chapters = []fq.ChapterMeta{{ItemID: "c1", Title: "第一章 出发"}, {ItemID: "c2", Title: "第二章 抵达"}}
	mobFQL.cur = 0
	mobFQL.textItem = "c1"
	mobFQL.text = []string{"第一段正文，风从窗口灌进来。", "第二段正文，列车还没停稳。", "第三段正文，远处亮起了灯。"}
	mobFQL.textAt, mobFQL.textSnap = -1, true
	mobFQL.textScroll = ui.ScrollState{}
	mobFQL.audio = nil
	return a
}

func drawListenFrames(t *testing.T, a *app, w, h float32) *ui.Tester {
	t.Helper()
	savedW, savedH := mob.w, mob.h
	mob.w, mob.h = w, h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileFQListenView(c, ui.RGBA(0x16, 0x14, 0x12, 1), ui.RGBA(0x8A, 0x86, 0x7E, 1))
	}, int(w), int(h))
	for range 4 {
		tt.Frame()
	}
	return tt
}

// Portrait: cover and chapter at the top, the following text in the middle,
// the console at the foot.
func TestMobileFQListenPortraitStacksTopTextBottom(t *testing.T) {
	resetMobileFQ(t)
	a := listenLayoutFixture(t)
	tt := drawListenFrames(t, a, 414, 900)

	for _, want := range []string{"正在听书", "第一章 出发", "第一段正文", "第三段正文", "智能朗读", "TTS 朗读", "倍速"} {
		if !tt.HasText(want) {
			t.Fatalf("portrait listen page is missing %q: %v", want, tt.Texts())
		}
	}
	ch, ok1 := tt.Find("第一章 出发")
	txt, ok2 := tt.Find("第一段正文，风从窗口灌进来。")
	ctl, ok3 := tt.Find("倍速")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing rects: chapter=%v text=%v control=%v", ok1, ok2, ok3)
	}
	if !(ch.Y < txt.Y && txt.Y < ctl.Y) {
		t.Fatalf("portrait order wrong: chapter.Y=%v text.Y=%v 倍速.Y=%v", ch.Y, txt.Y, ctl.Y)
	}
	if txt.X < 16 || txt.X+txt.W > 414 {
		t.Fatalf("text sits outside the page: %+v", txt)
	}
}

// Landscape: a narrow console down the left, the following text to its right.
func TestMobileFQListenLandscapeControlsLeftTextRight(t *testing.T) {
	resetMobileFQ(t)
	a := listenLayoutFixture(t)
	const w, h float32 = 900, 420
	tt := drawListenFrames(t, a, w, h)

	if !tt.HasText("正在听书") || !tt.HasText("第一段正文，风从窗口灌进来。") {
		t.Fatalf("landscape listen page is missing its parts: %v", tt.Texts())
	}
	ctl, ok1 := tt.Find("倍速")
	txt, ok2 := tt.Find("第一段正文，风从窗口灌进来。")
	if !ok1 || !ok2 {
		t.Fatalf("missing rects: control=%v text=%v", ok1, ok2)
	}
	if ctl.X+ctl.W > w*0.45 {
		t.Fatalf("console is not narrow on the left: %+v (want right edge <= %v)", ctl, w*0.45)
	}
	if txt.X < w*0.30 {
		t.Fatalf("text is not in the right pane: %+v", txt)
	}
	if txt.X < ctl.X+ctl.W-1 {
		t.Fatalf("text overlaps the console: text.X=%v console right=%v", txt.X, ctl.X+ctl.W)
	}
}

// The following cursor weighs paragraphs by characters and lands on the
// paragraph at the clock's share of the chapter; the local voice is exact.
func TestMobileFQListenTextCursor(t *testing.T) {
	text := []string{"1234567890", "1234567890", "1234567890", "1234567890"}
	cases := []struct {
		frac float64
		want int
	}{{0, 0}, {0.24, 0}, {0.26, 1}, {0.51, 2}, {0.99, 3}, {1, 3}}
	for _, c := range cases {
		if got := fqListenTextAt(c.frac, text); got != c.want {
			t.Fatalf("fqListenTextAt(%v) = %d, want %d", c.frac, got, c.want)
		}
	}

	saved := mobFQL
	t.Cleanup(func() { mobFQL = saved })
	mobFQL.mode, mobFQL.audio = "tts", nil
	mobFQL.text = text
	mobFQL.paraIdx = 2
	if got := fqListenTextCursor(); got != 2 {
		t.Fatalf("tts cursor = %d, want the exact paragraph 2", got)
	}
}

// The open listen page owns the reader: the reader's chapter line and its
// 上一章/目录/排版 bar step aside so the player is the whole page.
func TestMobileFQListenOpenOwnsTheWholeReaderPage(t *testing.T) {
	resetMobileFQ(t)
	a := listenLayoutFixture(t)
	mobFQRead = &mobFQReadPage{
		sourceID: fq.BuiltinSourceID,
		bookID:   "b1",
		title:    "夜的命名术",
		chapters: mobFQL.chapters,
		cur:      0,
		itemID:   "c1",
		content:  &fq.ChapterContent{Title: "第一章 出发", Paragraphs: []string{"第一段正文。"}},
	}
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 414, 900)
	if tt.HasText("排版") || tt.HasText("上一章") || tt.HasText("下一章") {
		t.Fatalf("reader chrome still drawn under the listen page: %v", tt.Texts())
	}
	if !tt.HasText("正在听书") {
		t.Fatalf("listen page not drawn: %v", tt.Texts())
	}
}
