package app

import (
	"testing"

	"douyin/internal/fq"
)

// TestMobileFQCacheBook pins the book page's 批量缓存 wiring: the guards the
// desktop's start keeps (a disabled cache, another book running), the job it
// starts naming this book, and the tap that cancels the running one, with
// progress and the result living in f.batch where the page renders them.
func TestMobileFQCacheBook(t *testing.T) {
	a, _ := newFQTestApp(t, nil)
	resetMobileFQ(t)
	mobFQBook = &mobFQBookPage{
		sourceID: fq.BuiltinSourceID, bookID: "b1", title: "长夜行",
		detail: &fq.BookDetail{BookSummary: fq.BookSummary{BookID: "b1", Title: "长夜行"},
			Chapters: []fq.ChapterMeta{{ItemID: "101", Title: "第一章"}}},
	}
	other := &mobFQBookPage{sourceID: fq.BuiltinSourceID, bookID: "b2", title: "另一本",
		detail: &fq.BookDetail{BookSummary: fq.BookSummary{BookID: "b2", Title: "另一本"},
			Chapters: []fq.ChapterMeta{{ItemID: "201", Title: "第一章"}}}}

	// A disabled cache refuses to start with a word on the page.
	a.fqSetCacheLimitMB(0)
	a.mobileFQCacheBook(mobFQBook)
	if a.fq.batch.running || mobFQBook.msg == "" {
		t.Fatalf("a disabled cache started: running=%v msg=%q", a.fq.batch.running, mobFQBook.msg)
	}

	// Another book is refused while one runs: the guard reads f.batch, the
	// state the page renders, whatever job is behind it.
	a.fq.batch.running, a.fq.batch.bookKey = true, fqBookKey(fq.BuiltinSourceID, "b9")
	a.mobileFQCacheBook(other)
	if other.msg == "" {
		t.Fatal("a second job started without a word")
	}

	// The book the row names is the one a tap cancels: the running job is
	// this book's, and the tap spends its cancel.
	cancel := func() {}
	a.fq.batch.running, a.fq.batch.bookKey = true, fqBookKey(fq.BuiltinSourceID, "b1")
	a.fq.batch.cancel = func() { cancel() }
	a.mobileFQCacheBook(mobFQBook)
	if a.fq.batch.cancel != nil {
		t.Fatal("the tap never cancelled the job")
	}
	a.fq.batch.running = false

	// With a limit, a real start names this book and carries its cancel.
	a.fqSetCacheLimitMB(1)
	a.mobileFQCacheBook(mobFQBook)
	if !a.fq.batch.running || a.fq.batch.cancel == nil {
		t.Fatalf("the cache job never started: running=%v", a.fq.batch.running)
	}
	if a.fq.batch.bookKey != fqBookKey(fq.BuiltinSourceID, "b1") {
		t.Fatalf("job = %s, want this book's key", a.fq.batch.bookKey)
	}
	a.fqCancelBatchCache()
}
