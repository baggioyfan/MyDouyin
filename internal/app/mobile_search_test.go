package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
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

// TestMobileSearchableBySource pins which sources offer the field. TVBox asks
// its sites one at a time and needs a pick first, so it must not offer one.
func TestMobileSearchableBySource(t *testing.T) {
	for _, src := range mobileSources {
		want := src.mode != modeTVBox
		if got := mobileSearchable(src.mode); got != want {
			t.Errorf("%s offers search = %v, want %v", src.label, got, want)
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
