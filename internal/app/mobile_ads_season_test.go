package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hg"
)

// TestMobileDYDropAds pins the feed filter 跳过广告带货 keeps: Douyin's own
// ads (is_ads) leave the recommend batch, everything else stays in order.
func TestMobileDYDropAds(t *testing.T) {
	vids := []dy.Video{
		{ID: "v1"}, {ID: "ad1", Ad: true}, {ID: "v2"}, {ID: "ad2", Ad: true}, {ID: "v3"},
	}
	kept := mobileDYDropAds(vids)
	if len(kept) != 3 || kept[0].ID != "v1" || kept[1].ID != "v2" || kept[2].ID != "v3" {
		t.Fatalf("kept = %+v, want v1 v2 v3 in order", kept)
	}
	if n := len(mobileDYDropAds([]dy.Video{{ID: "ad1", Ad: true}})); n != 0 {
		t.Fatalf("an all-ad batch kept %d", n)
	}
}

// TestMobileHGSeasonAdvancePicksNextSeason pins 多季连播: an episode that ends
// on its season's last one resolves the next season's episodes from their
// first one, never an earlier season's, and a last season stays put.
func TestMobileHGSeasonAdvancePicksNextSeason(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	stub := &stubHGService{
		episodesFn: func(_ context.Context, seriesID string) ([]hg.Episode, error) {
			mu.Lock()
			asked = append(asked, seriesID)
			mu.Unlock()
			return []hg.Episode{{ID: seriesID + "-1", Index: 1}, {ID: seriesID + "-2", Index: 2}}, nil
		},
	}
	a := &app{}
	a.hg = &hgApp{svc: stub}
	resetMobPlayForTest(a)

	series := hg.Series{ID: "s1", Title: "逆袭龙王"}
	// The season playing holds one episode, and it just ended. Two seasons
	// follow it in the player's list: the one playing and the next one.
	mobPlay.mu.Lock()
	mobPlay.series = &series
	mobPlay.seasonFor = "s1"
	mobPlay.seasons = []hg.Season{
		{SeriesID: "s1", Title: "第一季"},
		{SeriesID: "s2", Title: "第二季"},
	}
	mobPlay.eps = []mobEpRef{{label: "第1集", play: func() {}}}
	mobPlay.ep = 0
	mobPlay.mu.Unlock()

	// A season not online yet leaves the ended episode where it is.
	mobPlay.mu.Lock()
	mobPlay.seasons[1].ReleaseStatus = hg.ReleaseUpcoming
	mobPlay.mu.Unlock()
	a.mobilePlaySeasonAdvance()
	mu.Lock()
	if n := len(asked); n != 0 {
		t.Fatalf("an upcoming season advanced: asked %v", asked)
	}
	mu.Unlock()

	// The next season online: its episodes are what the resolve asks for.
	mobPlay.mu.Lock()
	mobPlay.seasons[1].ReleaseStatus = hg.ReleaseReleased
	mobPlay.mu.Unlock()
	a.mobilePlaySeasonAdvance()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(asked)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || asked[0] != "s2" {
		t.Fatalf("the resolve asked for %v, want [s2]", asked)
	}
}

// TestMobileHGSeasonAdvanceStaysOnTheLastSeason pins the edge: the one playing
// is the list's last season, and an ended episode stays where it is.
func TestMobileHGSeasonAdvanceStaysOnTheLastSeason(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	stub := &stubHGService{
		episodesFn: func(_ context.Context, seriesID string) ([]hg.Episode, error) {
			mu.Lock()
			asked = append(asked, seriesID)
			mu.Unlock()
			return nil, nil
		},
	}
	a := &app{}
	a.hg = &hgApp{svc: stub}
	resetMobPlayForTest(a)

	series := hg.Series{ID: "s1"}
	mobPlay.mu.Lock()
	mobPlay.series = &series
	mobPlay.seasonFor = "s1"
	mobPlay.seasons = []hg.Season{{SeriesID: "s1"}}
	mobPlay.eps = []mobEpRef{{label: "第1集", play: func() {}}}
	mobPlay.ep = 0
	mobPlay.mu.Unlock()
	a.mobilePlaySeasonAdvance()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 0 {
		t.Fatalf("the last season advanced: asked %v", asked)
	}
}

// resetMobPlayForTest hands the test an empty player: no playback open, no
// leftovers from a previous test in the shared state.
func resetMobPlayForTest(a *app) {
	mobPlay.mu.Lock()
	mobPlay.open = true
	mobPlay.gen++
	mobPlay.noAuto = false
	mobPlay.advancing = false
	mobPlay.seasonBusy = false
	mobPlay.series, mobPlay.seasons, mobPlay.seasonFor = nil, nil, ""
	mobPlay.mu.Unlock()
	tidy := a
	_ = tidy
}
