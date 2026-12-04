package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/hub"
)

// resumeFixture is a three-episode serial and the history store behind its
// page: the same pair a real page reads, without a client or a window.
func resumeFixture(t *testing.T) (*app, hg.Series, []hg.Episode) {
	t.Helper()
	store, err := hg.NewHistoryStore("")
	if err != nil {
		t.Fatalf("no history store: %v", err)
	}
	series := hg.Series{ID: "s1", Title: "某剧", CoverURL: "cover"}
	eps := []hg.Episode{
		{ID: "e1", Index: 1, Title: "第 1 集", Duration: 40 * time.Minute},
		{ID: "e2", Index: 2, Title: "第 2 集", Duration: 40 * time.Minute},
		{ID: "e3", Index: 3, Title: "第 3 集", Duration: 40 * time.Minute},
	}
	a := &app{}
	a.hg = &hgApp{hist: store}
	return a, series, eps
}

// TestMobileDetailResumeLandsWhereWatchingStopped pins 继续播放's reading: the
// episode the history names and the second inside it, not the title's first
// frame. A title never opened has nothing to resume, and says so rather than
// offering a key that would start from the top.
func TestMobileDetailResumeLandsWhereWatchingStopped(t *testing.T) {
	a, series, eps := resumeFixture(t)
	if _, _, ok := a.mobileDetailResume(&series, eps); ok {
		t.Fatal("a title never opened offered 继续播放")
	}

	if err := a.hg.hist.RecordProgress(series, eps[1], 12*time.Minute+34*time.Second); err != nil {
		t.Fatalf("cannot record: %v", err)
	}
	idx, at, ok := a.mobileDetailResume(&series, eps)
	if !ok {
		t.Fatal("a title half watched offered no 继续播放")
	}
	if idx != 1 {
		t.Fatalf("resumed at episode %d, want the second entry", idx)
	}
	if at != 12*time.Minute+34*time.Second {
		t.Fatalf("resumed at %v, want 12m34s", at)
	}
}

// TestMobileDetailResumeGoesOnWhenTheEpisodeIsOut pins what a finished episode
// means: the viewer is at the start of the next one, so the key must open that
// rather than replaying a title that has run out. The last episode has nothing
// after it and starts over instead.
func TestMobileDetailResumeGoesOnWhenTheEpisodeIsOut(t *testing.T) {
	a, series, eps := resumeFixture(t)
	// Written off the very end, as a player that stops on the last frame does.
	at := eps[0].Duration - 500*time.Millisecond
	if err := a.hg.hist.RecordProgress(series, eps[0], at); err != nil {
		t.Fatalf("cannot record: %v", err)
	}
	idx, pos, ok := a.mobileDetailResume(&series, eps)
	if !ok {
		t.Fatal("a series with one episode watched through offered no 继续播放")
	}
	if idx != 1 || pos != 0 {
		t.Fatalf("resumed at entry %d %v, want the second entry from its start", idx, pos)
	}

	if err := a.hg.hist.RecordProgress(series, eps[2], at); err != nil {
		t.Fatalf("cannot record: %v", err)
	}
	idx, pos, ok = a.mobileDetailResume(&series, eps)
	if !ok {
		t.Fatal("a series watched through offered no 继续播放")
	}
	if idx != 2 || pos != 0 {
		t.Fatalf("resumed at entry %d %v, want the last entry from its start", idx, pos)
	}
}

// TestMobileDetailResumeIgnoresAnotherSeasonsEntry pins the season the page is
// not on: the history of the title one season over names an episode this page
// does not have, and the key must stay away rather than landing on whichever
// entry happens to sit at that number.
func TestMobileDetailResumeIgnoresAnotherSeasonsEntry(t *testing.T) {
	a, series, eps := resumeFixture(t)
	other := hg.Series{ID: "s2", Title: "某剧 第2季"}
	if err := a.hg.hist.RecordProgress(other, hg.Episode{ID: "x7", Index: 7}, time.Minute); err != nil {
		t.Fatalf("cannot record: %v", err)
	}
	if _, _, ok := a.mobileDetailResume(&series, eps); ok {
		t.Fatal("another season's entry was taken for this one's")
	}
}

// TestMobileDetailResumeReadsTheTimelinesMark pins where a phone's own watching
// is written: the player records into the hub timeline, not into 红果's history
// (that one is the desktop player's), so a title watched only on the phone must
// still offer 继续播放. This is the case that had no key at all.
func TestMobileDetailResumeReadsTheTimelinesMark(t *testing.T) {
	a, series, eps := resumeFixture(t)
	log, err := hub.OpenLog("")
	if err != nil {
		t.Fatalf("no hub log: %v", err)
	}
	a.hub = log
	log.Record(hub.Item{
		Source: hub.Hongguo, ID: series.ID, Title: series.Title,
		Episode: 3, Progress: 12 * time.Minute, Duration: 40 * time.Minute,
		WatchedAt: time.Now(),
	})
	idx, at, ok := a.mobileDetailResume(&series, eps)
	if !ok {
		t.Fatal("a title watched on the phone offered no 继续播放")
	}
	if idx != 2 || at != 12*time.Minute {
		t.Fatalf("resumed at entry %d %v, want the third entry at 12m", idx, at)
	}

	// The same timeline entry for another title is not this one's.
	other := hg.Series{ID: "s9", Title: "别的剧"}
	if _, _, ok := a.mobileDetailResume(&other, eps); ok {
		t.Fatal("another title's timeline entry was taken for this one's")
	}
}

// TestMobileDetailPageOffersContinueWatching pins the key on the page itself:
// 继续播放, the episode, and the second, above 选集.
func TestMobileDetailPageOffersContinueWatching(t *testing.T) {
	savedMob, savedPal := mob, pal
	savedFor, savedEps, savedGroup := mobHG.detailFor, mobHG.detailEps, mobHG.detailGroup
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobHG.detailFor, mobHG.detailEps, mobHG.detailGroup = savedFor, savedEps, savedGroup
	})
	mob.w, mob.h, mob.tablet = 412, 892, false

	a, series, eps := resumeFixture(t)
	if err := a.hg.hist.RecordProgress(series, eps[1], 12*time.Minute+34*time.Second); err != nil {
		t.Fatalf("cannot record: %v", err)
	}
	mobHG.detailFor, mobHG.detailEps, mobHG.detailGroup = series.ID, eps, 0
	mob.detail = &series

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileDetailPage(c, &series)
		})
	}, 412, 892)
	tt.Frame()

	const want = "继续播放 · 第 2 集 · 12:34"
	if _, ok := tt.Find(want); !ok {
		t.Fatalf("the page has no %q", want)
	}
	// Above 选集: a viewer coming back to a title lands on the key first.
	resume, ok := tt.Find(want)
	if !ok {
		t.Fatal("the key is gone")
	}
	head, ok := tt.Find("选集")
	if ok && head.Y < resume.Y {
		t.Fatalf("继续播放 sits at %v under 选集 at %v", resume.Y, head.Y)
	}
}

// TestMobileDetailResumeKeyStartsTheEpisodeAtTheSecond pins what the key does:
// the press opens that episode at that second through the player's resolve,
// which is where 继续播放 differs from picking the same cell in 选集.
func TestMobileDetailResumeKeyStartsTheEpisodeAtTheSecond(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.after, mobPlay.loading = false, 0, false
		mobPlay.mu.Unlock()
	})
	mob.w, mob.h, mob.tablet = 412, 892, false

	a, series, eps := resumeFixture(t)
	mob.detail = &series
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobileDetailResumeKey(c, &series, eps, 1, 12*time.Minute)
		})
	}, 412, 892)
	tt.Frame()
	if err := tt.Click("继续播放 · 第 2 集 · 12:00"); err != nil {
		t.Fatalf("the key cannot be pressed: %v", err)
	}

	mobPlay.mu.Lock()
	after, sub, open := mobPlay.after, mobPlay.sub, mobPlay.open
	mobPlay.mu.Unlock()
	if after != 12*time.Minute {
		t.Fatalf("the key opened at %v, want 12m", after)
	}
	if sub != "第 2 集 · 40:00" {
		t.Fatalf("the key opened %q, want the second episode", sub)
	}
	if !open {
		t.Fatal("the player did not open")
	}
}
