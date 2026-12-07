package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

// resetMobileFQ puts 番茄's phone state back at cold start, so one test's book
// is not the next one's.
func resetMobileFQ(t *testing.T) {
	t.Helper()
	clear := func() {
		mobFQ = mobFQState{}
		mobFQBook, mobFQRead = nil, nil
	}
	clear()
	t.Cleanup(clear)
}

// fqDraw draws one page directly, the way the frame would with it on top.
func fqDraw(a *app, draw func(*ui.Context), w, h float32) *ui.Tester {
	savedW, savedH := mob.w, mob.h
	mob.w, mob.h = w, h
	tt := ui.NewTester(func(c *ui.Context) { draw(c) }, int(w), int(h))
	tt.Frame()
	mob.w, mob.h = savedW, savedH
	return tt
}

// fqTestApp is the phone's app for 番茄's pages: an app whose service never
// touches the network, so a page's own loads fail fast instead of hanging.
func fqTestApp() *app {
	return &app{posted: make(chan func(), 64), newFQService: newOfflineFQService}
}

// TestMobileFanqieSourceRegistered pins the source bar's shape: 番茄 is one of
// the phone's sources, its bar naming the shelf and the mall, 我的 shared.
func TestMobileFanqieSourceRegistered(t *testing.T) {
	i := mobileSourceIndex(modeFanqie)
	if i <= 0 {
		t.Fatalf("modeFanqie is not among the phone's sources")
	}
	src := mobileSources[i]
	if src.label != "番茄" {
		t.Fatalf("source label = %q, want 番茄", src.label)
	}
	var keys []string
	for _, r := range src.roots {
		keys = append(keys, r.key)
	}
	if len(keys) != 3 || keys[0] != "shelf" || keys[1] != "mall" || keys[2] != "me" {
		t.Fatalf("roots = %v, want shelf/mall/me", keys)
	}
}

// TestMobileFQItemsMapToWallCells pins the mapping from a book summary to the
// wall's cell: cover, words, whose book it is, and a tap that opens the book's
// own page.
func TestMobileFQItemsMapToWallCells(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	items := a.mobileFQItems([]fq.BookSummary{{
		BookID:   "7143038691944959011",
		SourceID: "",
		Title:    "夜的命名术",
		Author:   "会说话的肘子",
		Abstract: "蓝星，多地球。",
		Category: "都市",
		CoverURL: "https://example.test/cover.jpg",
	}})
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	it := items[0]
	if it.title != "夜的命名术" || it.author != "会说话的肘子" {
		t.Fatalf("title/author = %q/%q", it.title, it.author)
	}
	if !strings.Contains(it.desc, "都市") {
		t.Fatalf("category is not on the cell: %q", it.desc)
	}
	if it.key != "fq-fanqie-7143038691944959011" {
		t.Fatalf("key = %q", it.key)
	}
	if it.open == nil {
		t.Fatalf("a book cell has no open")
	}
	// A tap opens the book page without waiting on the service: the page asks
	// for its detail itself, and an offline service answers with an error the
	// page shows rather than a hang.
	it.open()
	if mobFQBook == nil || mobFQBook.bookID != "7143038691944959011" || mobFQBook.title != "夜的命名术" {
		t.Fatalf("tap did not open the book page: %+v", mobFQBook)
	}
}

// TestMobileFQBookViewPinsThePage pins the book page's words: the book's own
// lines, the shelf button, the read button, and the 目录 with its count.
func TestMobileFQBookViewPinsThePage(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	mobFQBook = &mobFQBookPage{
		sourceID: fq.BuiltinSourceID,
		bookID:   "b1",
		title:    "夜的命名术",
		detail: &fq.BookDetail{
			BookSummary: fq.BookSummary{BookID: "b1", Title: "夜的命名术", Author: "会说话的肘子", ChapterCount: 2, WordCount: 123456},
			Chapters:    []fq.ChapterMeta{{ItemID: "c1", Title: "第一章"}, {ItemID: "c2", Title: "第二章"}},
		},
	}
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQView(c) }, 414, 800)
	for _, want := range []string{"夜的命名术", "会说话的肘子", "2 章", "加入书架", "开始阅读", "目录 · 共 2 章", "第一章", "第二章"} {
		if !mobileTextHas(tt, want) {
			t.Fatalf("book page is missing %q: %v", want, tt.Texts())
		}
	}
}

// TestMobileFQReadViewPinsTheReader pins the reader's words and its page turns:
// the chapter read, its paragraphs, the bar's buttons, and 下一章/上一章 moving
// through the chapters the reader holds.
func TestMobileFQReadViewPinsTheReader(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	mobFQRead = &mobFQReadPage{
		sourceID: fq.BuiltinSourceID,
		bookID:   "b1",
		title:    "夜的命名术",
		chapters: []fq.ChapterMeta{{ItemID: "c1", Title: "第一章"}, {ItemID: "c2", Title: "第二章"}, {ItemID: "c3", Title: "第三章"}},
		cur:      1,
		itemID:   "c2",
		content: &fq.ChapterContent{
			Title:      "第二章",
			BookName:   "夜的命名术",
			Paragraphs: []string{"夜色落下来。", "他抬起手。"},
		},
		font: mobFQReadDef,
	}
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 414, 800)
	for _, want := range []string{"夜的命名术", "第二章", "夜色落下来。", "他抬起手。", "上一章", "下一章", "目录", "A+", "A-"} {
		if !mobileTextHas(tt, want) {
			t.Fatalf("reader is missing %q: %v", want, tt.Texts())
		}
	}
	// The page turns: forward to the last chapter, then it stops there. A turn
	// asks the service for the chapter, which the offline one answers with an
	// error posted back -- drained below so the queue never overflows.
	a.mobileFQStep(1)
	if mobFQRead.cur != 2 || mobFQRead.itemID != "c3" {
		t.Fatalf("下一章 moved to cur=%d itemID=%q, want 2/c3", mobFQRead.cur, mobFQRead.itemID)
	}
	a.mobileFQStep(1)
	if mobFQRead.cur != 2 {
		t.Fatalf("the last chapter's 下一章 moved to %d", mobFQRead.cur)
	}
	a.mobileFQStep(-1)
	if mobFQRead.cur != 1 {
		t.Fatalf("上一章 moved to %d, want 1", mobFQRead.cur)
	}
	// The posted answers (an offline chapter load errors and posts back) come
	// out of the queue so a later page's draw starts clean.
	for done := false; !done; {
		select {
		case fn := <-a.posted:
			fn()
		default:
			done = true
		}
	}
	// Back closes the reader and keeps the book page under it. The pop runs
	// once, as a key press does: the tester may build the tree again, and a
	// second pop would take the book page too.
	if mobFQBook == nil {
		mobFQBook = &mobFQBookPage{bookID: "b1"}
	}
	done := false
	tt = ui.NewTester(func(c *ui.Context) {
		if !done {
			done = true
			a.mobilePop(c)
		}
	}, int(414), int(800))
	tt.Frame()
	if mobFQRead != nil {
		t.Fatalf("back did not close the reader")
	}
	if mobFQBook == nil || mobFQBook.bookID != "b1" {
		t.Fatalf("back took the book page with it: %+v", mobFQBook)
	}
}

// TestMobileFQShelfEmptyPinsItsWords pins the shelf's empty words, read
// through the offline service the test app builds.
func TestMobileFQShelfEmptyPinsItsWords(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQRoot(c, "shelf") }, 414, 800)
	if !mobileTextHas(tt, "书架还是空的") {
		t.Fatalf("an empty shelf does not say so: %v", tt.Texts())
	}
}
