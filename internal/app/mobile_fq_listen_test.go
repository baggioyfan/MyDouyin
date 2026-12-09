package app

// The phone fq 听书's own checks: the session's state machine and the page
// furniture it grows in the reader. No network: the reader carries its
// chapters, the resolve errors post back and land on the page as a message.

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

// resetMobFQL puts the listen session back at cold start.
func resetMobFQL(t *testing.T) {
	t.Helper()
	mobFQL.on, mobFQL.open = false, false
	mobFQL.loading, mobFQL.paused, mobFQL.ended = false, false, false
	mobFQL.errMsg, mobFQL.sourceID, mobFQL.bookID = "", "", ""
	mobFQL.title, mobFQL.cover = "", ""
	mobFQL.chapters, mobFQL.cur = nil, 0
	mobFQL.audio, mobFQL.speed, mobFQL.gen = nil, 1.0, 0
	t.Cleanup(func() { a := fqTestApp(); a.mobileFQListenStop() })
}

// fqListenReader pushes a reader with three chapters, the middle one open.
func fqListenReader(t *testing.T) *app {
	t.Helper()
	resetMobileFQ(t)
	resetMobFQL(t)
	a := fqTestApp()
	mobFQBook = &mobFQBookPage{sourceID: "fq", bookID: "b1", title: "书名", cover: "https://c/x.jpg"}
	mobFQRead = &mobFQReadPage{
		sourceID: "fq", bookID: "b1",
		title: "书名", covr: "https://c/x.jpg",
		cur:    1,
		itemID: "i2",
		chapters: []fq.ChapterMeta{
			{ItemID: "i1", Title: "第一章"},
			{ItemID: "i2", Title: "第二章"},
			{ItemID: "i3", Title: "第三章"},
		},
	}
	return a
}

// Start lifts the session off the reader: on, page open, at the reader's
// chapter, resolving the stream.
func TestMobileFQListenStartLiftsSession(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	if !mobFQL.on || !mobFQL.open {
		t.Fatalf("session not lifted: on=%v open=%v", mobFQL.on, mobFQL.open)
	}
	if mobFQL.cur != 1 || len(mobFQL.chapters) != 3 {
		t.Fatalf("session at wrong chapter: cur=%d n=%d", mobFQL.cur, len(mobFQL.chapters))
	}
	if mobFQL.bookID != "b1" || mobFQL.title != "书名" {
		t.Fatalf("session lost the book: %q %q", mobFQL.bookID, mobFQL.title)
	}
	if !mobFQL.loading {
		t.Fatal("session is not resolving the first stream")
	}
	a.mobileFQListenStop()
	if mobFQL.on || mobFQL.open || mobFQL.audio != nil {
		t.Fatalf("stop left the session behind: %+v", mobFQL)
	}
}

// A second start of the same book retakes the session at the reader's new
// chapter instead of stacking another one.
func TestMobileFQListenStartRetakesSameBook(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	oldGen := mobFQL.gen
	mobFQL.cur = 0
	mobFQRead.cur = 2
	mobFQRead.itemID = "i3"
	a.mobileFQListenStart()
	if mobFQL.cur != 2 {
		t.Fatalf("retake did not follow the reader: cur=%d", mobFQL.cur)
	}
	if mobFQL.gen == oldGen {
		t.Fatal("retake did not retire the old resolve")
	}
}

// The step walks one chapter and stops at the ends of the book.
func TestMobileFQListenStepBounds(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	a.mobileFQListenStep(-1)
	if mobFQL.cur != 0 {
		t.Fatalf("prev landed at %d", mobFQL.cur)
	}
	a.mobileFQListenStep(-1) // the book's head: no earlier chapter
	if mobFQL.cur != 0 {
		t.Fatalf("head walk moved to %d", mobFQL.cur)
	}
	a.mobileFQListenStep(1)
	if mobFQL.cur != 1 {
		t.Fatalf("next landed at %d", mobFQL.cur)
	}
}

// The reader page with a live session draws the mini bar and, opened, the
// player slot: the furniture a tap on 听书 promises.
func TestMobileFQListenReaderShowsBarAndPlayer(t *testing.T) {
	a := fqListenReader(t)
	fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	a.mobileFQListenStart()
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("正在听书"); !ok {
		t.Fatal("the player page did not take the reader's body")
	}
	mobFQL.open = false
	mobFQL.loading = false // the bar then shows the chapter's own title
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("第二章"); !ok {
		t.Fatal("the mini bar is missing from the reader")
	}
}

// The 排版 sheet opens over the reader and the paper swatches ride the
// desktop's own settings fields.
func TestMobileFQTypesetSheet(t *testing.T) {
	a := fqListenReader(t)
	mobFQRead.content = &fq.ChapterContent{ItemID: "i2", Title: "第二章", Paragraphs: []string{"夜色落下来。"}}
	mobFQRead.typesetOpen = true
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	for _, want := range []string{"排版", "字号", "行距", "纸张主题", "段落缩进"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("typeset sheet is missing %q", want)
		}
	}
	a.fqPaperTheme = "sepia"
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("羊皮"); !ok {
		t.Fatal("the sepia swatch did not mark itself on")
	}
	// The size stepper walks the desktop's clamped range.
	a.fqFontSize = 13
	a.fqFontSize = clampFQFontSize(a.fqFontSize - fqFontStep)
	if a.fqFontSize != fqMinFontSize {
		t.Fatalf("size clamped to %d, want %d", a.fqFontSize, fqMinFontSize)
	}
}
