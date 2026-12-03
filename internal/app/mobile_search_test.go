package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/tvbox"
)

// resetMobileSearch puts the field back to closed and empty, so one test's word
// is not the next one's.
func resetMobileSearch(t *testing.T) {
	t.Helper()
	clear := func() {
		mobSearch.open = false
		mobSearch.query = ""
		mobSearch.pager = nil
		mobSearch.list.reset()
		mobTVSearch.reset()
	}
	clear()
	t.Cleanup(clear)
}

// TestMobileSearchAsksTheSourceAndShowsWhatItFound pins the whole way through:
// the page opens with nothing typed, the word reaches the source the field was
// opened on, and what comes back is drawn as the grid.
func TestMobileSearchAsksTheSourceAndShowsWhatItFound(t *testing.T) {
	resetMobileFrame(t)
	resetMobileSearch(t)
	savedW, savedH := mob.w, mob.h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	mob.w, mob.h = 414, 800

	var asked string
	svc := &stubBiliService{searchFn: func(_ context.Context, keyword string, page int) ([]bili.Video, bool, error) {
		asked = keyword
		if page != 1 {
			t.Errorf("first page = %d, want 1", page)
		}
		return []bili.Video{{
			BVID:  "BV1xx",
			Title: "守护解放西 第三季",
			Owner: bili.Author{Name: "纪录片之家"},
		}}, false, nil
	}}
	a := biliOnly(svc)
	mobSearch.mode, mobSearch.open = modeBili, true

	tt := ui.NewTester(func(c *ui.Context) { a.mobileSearchView(c) }, 414, 800)
	tt.Frame()
	if !mobileTextHas(tt, "搜索B站") {
		t.Fatalf("an empty field does not name the source it will search: %v", tt.Texts())
	}

	mobSearch.query = "守护解放西"
	a.mobileSearchRun()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, items, _, _, _ := mobSearch.list.snapshot(); len(items) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the source answered nothing within two seconds")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if asked != "守护解放西" {
		t.Errorf("the source was asked %q, want the field's word", asked)
	}

	tt.Frame()
	if !mobileTextHas(tt, "守护解放西 第三季") {
		t.Fatalf("the result is not on the page: %v", tt.Texts())
	}
}

// TestMobileSearchSecondWordStartsOver pins that a new word replaces the last
// one's results instead of appending to them, which is what the list would do
// if it were only fetched again.
func TestMobileSearchSecondWordStartsOver(t *testing.T) {
	resetMobileSearch(t)
	savedW, savedH := mob.w, mob.h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	mob.w, mob.h = 414, 800

	svc := &stubBiliService{searchFn: func(_ context.Context, keyword string, _ int) ([]bili.Video, bool, error) {
		return []bili.Video{{BVID: "BV-" + keyword, Title: "结果 " + keyword}}, false, nil
	}}
	a := biliOnly(svc)
	mobSearch.mode, mobSearch.open = modeBili, true

	mobSearch.query = "甲"
	a.mobileSearchRun()
	waitMobileSearchItems(t, 1)

	mobSearch.query = "乙"
	a.mobileSearchRun()
	waitMobileSearchItems(t, 1)

	_, _, items, _, _, _ := mobSearch.list.snapshot()
	if len(items) != 1 {
		t.Fatalf("after the second word the list holds %d items, want only the new one", len(items))
	}
	if items[0].title != "结果 乙" {
		t.Errorf("the list holds %q, want the second word's result", items[0].title)
	}
}

// TestMobileSearchBackClosesTheField pins the key: the field is a page, so back
// takes it before anything under it.
func TestMobileSearchBackClosesTheField(t *testing.T) {
	resetMobileFrame(t)
	resetMobileSearch(t)

	a := biliOnly(&stubBiliService{})
	mobSearch.open = true
	if !a.mobileCanPop() {
		t.Fatal("the field is open, so back must be declared")
	}

	tt := ui.NewTester(func(c *ui.Context) { a.mobilePop(c) }, 414, 800)
	tt.Frame()
	if mobSearch.open {
		t.Error("back left the field open, want it closed")
	}
}

// TestMobileTVSearchMergesSites pins the phone's MyTV search: the field asks
// every searchable site at once, and one series sold by two sites is one
// poster carrying the count rather than two rows selling the same thing.
func TestMobileTVSearchMergesSites(t *testing.T) {
	resetMobileFrame(t)
	resetMobileSearch(t)
	savedW, savedH := mob.w, mob.h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	mob.w, mob.h = 414, 800

	svc := newFakeTVService()
	svc.hits = []tvbox.SearchHit{
		{SiteKey: "alist", SiteName: "Alist T4", Items: []tvbox.Vod{{ID: "1", Title: "漫长的季节", Year: "2023"}}},
		{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{
			{ID: "9", Title: "漫长的季节", Year: "2023"},
			{ID: "2", Title: "狂飙"},
		}},
	}
	a, _ := mobileTVApp(t, svc)
	mobSearch.mode, mobSearch.open = modeTVBox, true
	mobSearch.query = "漫长的季节"

	a.mobileSearchRun()

	deadline := time.Now().Add(2 * time.Second)
	for {
		// The answers land on the app's own queue, which a test has to turn
		// itself: a window would.
		for drained := false; !drained; {
			select {
			case fn := <-a.posted:
				fn()
			default:
				drained = true
			}
		}
		if !mobTVSearch.run && len(mobTVSearch.hits) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the subscription's sites were never asked: err=%q total=%d hits=%d run=%v",
				mobTVSearch.err, mobTVSearch.total, len(mobTVSearch.hits), mobTVSearch.run)
		}
		time.Sleep(5 * time.Millisecond)
	}

	items := a.mobileTVSearchItems()
	if len(items) != 2 {
		t.Fatalf("posters = %d, want 2: one per title", len(items))
	}
	if items[0].title != "漫长的季节" {
		t.Errorf("first poster = %q, want the series both sites had", items[0].title)
	}
	if !strings.Contains(items[0].desc, "2 个源") {
		t.Errorf("desc = %q, want the count of sites that had it", items[0].desc)
	}
	if items[0].open == nil {
		t.Error("a poster without a tap plays nothing")
	}

	tt := ui.NewTester(func(c *ui.Context) { a.mobileSearchView(c) }, 414, 800)
	tt.Frame()
	if !mobileTextHas(tt, "2 个站") {
		t.Fatalf("the page does not say how many sites answered: %v", tt.Texts())
	}
	if !mobileTextHas(tt, "漫长的季节") {
		t.Fatalf("the poster is not on the page: %v", tt.Texts())
	}
}

// TestMobileSearchableBySource pins which sources offer the field. TVBox has
// one, but it runs through its own aggregation (mobileTVSearchStart) rather
// than a paged call, so every source offers it.
func TestMobileSearchableBySource(t *testing.T) {
	for _, src := range mobileSources {
		if got := mobileSearchable(src.mode); !got {
			t.Errorf("%s offers search = %v, want true", src.label, got)
		}
	}
}

func mobileTextHas(tt *ui.Tester, want string) bool {
	for _, text := range tt.Texts() {
		if strings.Contains(text, want) {
			return true
		}
	}
	return false
}

func waitMobileSearchItems(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, items, _, _, _ := mobSearch.list.snapshot(); len(items) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the list never held %d items", want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestMobileTVMergedPosterPlaysWithoutAsking pins what a tap on a poster with
// two sites does: it plays, the way the desktop's tap does. The desktop picks
// one copy -- the one watched before, else the fastest, else the first -- and
// keeps the rest as the player's 片源; the phone used to stop the tap with a
// list asking which site, a question a viewer cannot answer before hearing
// which one answers.
func TestMobileTVMergedPosterPlaysWithoutAsking(t *testing.T) {
	resetMobileFrame(t)
	resetMobileSearch(t)
	savedW, savedH := mob.w, mob.h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	mob.w, mob.h = 414, 800

	svc := newFakeTVService()
	svc.hits = []tvbox.SearchHit{
		{SiteKey: "alist", SiteName: "Alist T4", Items: []tvbox.Vod{{ID: "1", Title: "沙丘"}}},
		{SiteKey: "cms", SiteName: "量子CMS", Items: []tvbox.Vod{{ID: "2", Title: "沙丘"}}},
	}
	a, tv := mobileTVApp(t, svc)
	mobSearch.mode, mobSearch.open = modeTVBox, true
	mobSearch.query = "沙丘"

	a.mobileSearchRun()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for drained := false; !drained; {
			select {
			case fn := <-a.posted:
				fn()
			default:
				drained = true
			}
		}
		if !mobTVSearch.run && len(mobTVSearch.hits) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sites never answered: %q", mobTVSearch.err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	items := a.mobileTVSearchItems()
	if len(items) != 1 {
		t.Fatalf("posters = %d, want the two sites' copies merged into one", len(items))
	}
	if pick := mobileTVPickHit(tv, []tvbox.Vod{
		{SiteKey: "alist", ID: "1"}, {SiteKey: "cms", ID: "2"},
	}); pick != 0 {
		t.Fatalf("pick = %d, want the first copy with no history and no probe", pick)
	}
	if err := tv.store.SaveHistory(tvbox.HistoryEntry{
		SiteKey: "cms", VodID: "2", Title: "沙丘",
	}); err != nil {
		t.Fatal(err)
	}
	if pick := mobileTVPickHit(tv, []tvbox.Vod{
		{SiteKey: "alist", ID: "1"}, {SiteKey: "cms", ID: "2"},
	}); pick != 1 {
		t.Fatalf("pick = %d, want the copy watched before", pick)
	}

	items[0].open()
	mobPlay.mu.Lock()
	open := mobPlay.open
	mobPlay.mu.Unlock()
	if !open {
		t.Fatal("a tap on a poster must start the player, not ask which site first")
	}
}
