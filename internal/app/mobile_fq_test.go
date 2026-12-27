package app

import (
	"fmt"
	"math"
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
	if len(keys) != 4 || keys[0] != "shelf" || keys[1] != "mall" || keys[2] != "history" || keys[3] != "me" {
		t.Fatalf("roots = %v, want shelf/mall/history/me", keys)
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

// TestMobileFQBookPageListsTheAppDirectoryNotSSRLocks pins the book page's
// 目录 source: BookDetail's SSR chapter list marks paid chapters locked behind
// the web wall (paid_publication), while the app directory reads them whole.
// Once the directory arrives it is the list the page shows, with no 锁.
func TestMobileFQBookPageListsTheAppDirectoryNotSSRLocks(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	mobFQBook = &mobFQBookPage{
		sourceID: fq.BuiltinSourceID,
		bookID:   "b1",
		title:    "三体全集",
		detail: &fq.BookDetail{
			BookSummary: fq.BookSummary{BookID: "b1", Title: "三体全集", ChapterCount: 2},
			Chapters: []fq.ChapterMeta{
				{ItemID: "c1", Title: "第一章", Locked: true, LockReason: fq.LockReasonPaid},
				{ItemID: "c2", Title: "第二章", Locked: true, LockReason: fq.LockReasonPaid},
			},
		},
		dir: &fq.Directory{
			Chapters: []fq.ChapterMeta{
				{ItemID: "c1", Title: "第一章"},
				{ItemID: "c2", Title: "第二章"},
			},
		},
	}
	if got := mobFQBook.chapters(); len(got) != 2 || got[0].Locked || got[1].Locked {
		t.Fatalf("chapters = %+v, want the unlocked app directory list", got)
	}
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQView(c) }, 414, 800)
	if !mobileTextHas(tt, "第一章") || !mobileTextHas(tt, "第二章") {
		t.Fatalf("directory list missing from the book page: %v", tt.Texts())
	}
	if mobileTextHas(tt, "锁") {
		t.Fatalf("book page still paints 锁 over the app directory: %v", tt.Texts())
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
	}
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 414, 800)
	for _, want := range []string{"夜的命名术", "第二章", "夜色落下来。", "他抬起手。", "上一章", "下一章", "目录", "排版", "听书"} {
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

// mobFQTestParas is a chapter body of twenty distinct paragraphs.
func mobFQTestParas(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("第%d段：夜色落下来，他抬起手，路灯把影子拉得很长，一直伸到街的尽头。", i+1)
	}
	return out
}

// TestMobileFQArmResumeAndCheckpoint pins the paragraph-accurate spot the
// reader keeps: a reopen of the chapter the shelf sits on arms the pending
// restore, and a checkpoint writes paragraph index and scroll ratio into the
// same shelf entry the desktop reader reads back.
func TestMobileFQArmResumeAndCheckpoint(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	if _, notReady := a.mobileFQSvc(); notReady != "" {
		t.Fatalf("service not ready: %s", notReady)
	}
	svc := a.fq.svc

	// A reopen of the saved chapter arms the restore; a fresh chapter does not.
	r := &mobFQReadPage{sourceID: fq.BuiltinSourceID, bookID: "b1"}
	if p, rt := mobileFQArmResume(r, fq.ShelfItem{LastItemID: "c2", ParagraphIndex: 5, ScrollOffset: 0.63}, "c1"); p != 0 || rt != 0 {
		t.Fatalf("another chapter's spot armed the reader: %d/%v", p, rt)
	}
	if p, rt := mobileFQArmResume(r, fq.ShelfItem{LastItemID: "c1", ParagraphIndex: 5, ScrollOffset: 0.63}, "c1"); p != 5 || rt != 0.63 ||
		r.pendingPara != 5 || r.pendingRestoreRatio != 0.63 {
		t.Fatalf("arm = %d/%v, pending %d/%v", p, rt, r.pendingPara, r.pendingRestoreRatio)
	}

	// The checkpoint writes the paragraph the page sits at.
	r.itemID = "c1"
	r.content = &fq.ChapterContent{ItemID: "c1", Title: "第一章", Order: 1, Paragraphs: mobFQTestParas(20)}
	r.paraY = make([]float32, 20)
	for i := range r.paraY {
		r.paraY[i] = float32(i) * 100
	}
	r.paraMeasured = true
	r.scroll = ui.ScrollState{Y: 450, MaxY: 2000}
	r.dirtyProgress = true
	r.pendingPara, r.pendingRestoreRatio = -1, -1
	a.mobileFQCheckpoint(r)
	saved, ok := svc.GetShelfItem(fq.BuiltinSourceID, "b1")
	if !ok {
		t.Fatal("the checkpoint wrote no shelf entry")
	}
	if saved.LastItemID != "c1" || saved.ParagraphIndex != 4 {
		t.Fatalf("saved spot = %s para %d, want c1 para 4", saved.LastItemID, saved.ParagraphIndex)
	}
	if math.Abs(saved.ScrollOffset-0.225) > 0.001 {
		t.Fatalf("saved ratio = %v, want 0.225", saved.ScrollOffset)
	}
}

// TestMobileFQReaderRestoresPendingOnFrame pins the restore: a reader opened
// on the chapter the shelf sits at lands on the saved paragraph once the
// frame has laid the page out, and the pending spot is spent.
func TestMobileFQReaderRestoresPendingOnFrame(t *testing.T) {
	resetMobileFQ(t)
	a := fqTestApp()
	if _, notReady := a.mobileFQSvc(); notReady != "" {
		t.Fatalf("service not ready: %s", notReady)
	}
	_, _ = a.fq.svc.SetProgress(fq.ShelfItem{
		BookID: "b1", SourceID: fq.BuiltinSourceID,
		LastItemID: "c1", LastTitle: "第一章", LastOrder: 1,
		ParagraphIndex: 10, ScrollOffset: 0,
	})
	r := &mobFQReadPage{
		sourceID: fq.BuiltinSourceID, bookID: "b1", itemID: "c1",
		title:   "书名",
		content: &fq.ChapterContent{ItemID: "c1", Title: "第一章", Order: 1, Paragraphs: mobFQTestParas(30)},
	}
	mobFQRead = r
	mobileFQArmResume(r, fq.ShelfItem{LastItemID: "c1", ParagraphIndex: 10, ScrollOffset: 0}, "c1")
	if r.pendingPara != 10 {
		t.Fatalf("pending = %d, want 10", r.pendingPara)
	}

	for i := 0; i < 8 && r.pendingPara >= 0; i++ {
		fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 414, 800)
	}
	if r.pendingPara >= 0 {
		t.Fatal("the pending restore was never spent")
	}
	if r.scroll.Y <= 0 {
		t.Fatalf("the page never moved: Y=%v MaxY=%v measured=%v", r.scroll.Y, r.scroll.MaxY, r.paraMeasured)
	}
}
