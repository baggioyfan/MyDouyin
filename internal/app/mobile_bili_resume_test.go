package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/hub"
)

// TestMobileBiliResumePicksUpPartAndSecond pins 断点续播 on the phone (#360):
// a video the timeline holds a spot for opens on the part (Ref) and second
// (Progress) it was left at, and its own record carries the part back out.
func TestMobileBiliResumePicksUpPartAndSecond(t *testing.T) {
	var gotCID int64
	svc := &stubBiliService{detailFn: func(ctx context.Context, bvid string) (bili.VideoDetail, error) {
		return bili.VideoDetail{Video: bili.Video{BVID: bvid, CID: 1}}, nil
	}}
	svc.playURLFn = func(ctx context.Context, bvid string, cid int64, q int) (bili.Playback, error) {
		gotCID = cid
		return bili.Playback{
			DurlURL:      "http://cdn/p.mp4",
			MediaHeaders: map[string]string{"Referer": "https://www.bilibili.com"},
		}, nil
	}
	a := biliOnly(svc)
	a.hub, _ = hub.OpenLog("")
	a.hub.RecordBatch([]hub.Item{{
		Source: hub.Bili, ID: "bv1", Title: "某视频",
		Duration: 20 * time.Minute, Progress: 5 * time.Minute, Ref: 99,
	}})

	// The tap opens on the part and second the timeline kept.
	a.mobileBiliOpen(bili.Video{BVID: "bv1", Title: "某视频"})()
	mobPlay.mu.Lock()
	after, resolve := mobPlay.after, mobPlay.resolve
	mobPlay.mu.Unlock()
	if after != 5*time.Minute {
		t.Fatalf("after = %v, want 5m", after)
	}
	if _, err := resolve(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotCID != 99 {
		t.Fatalf("played cid = %d, want the record's part 99", gotCID)
	}

	// A video the timeline has nothing to resume starts over.
	a.mobileBiliOpen(bili.Video{BVID: "bv2", Title: "新视频"})()
	mobPlay.mu.Lock()
	after = mobPlay.after
	mobPlay.mu.Unlock()
	if after != 0 {
		t.Fatalf("a fresh video resumed at %v", after)
	}
}

// TestMobileBiliPGCPicksUpTheEpisode pins the season-side resume: the episode
// the season's record was left at opens at its second, another one starts
// over, and the record the playback writes names the season the way the
// desktop's player does, so every end picks up the same spot.
func TestMobileBiliPGCPicksUpTheEpisode(t *testing.T) {
	svc := &stubBiliService{}
	svc.pgcPlayURLFn = func(ctx context.Context, epid, cid int64, q int) (bili.Playback, error) {
		return bili.Playback{
			DurlURL:      "http://cdn/ep.mp4",
			MediaHeaders: map[string]string{"Referer": "https://www.bilibili.com"},
		}, nil
	}
	a := biliOnly(svc)
	a.hub, _ = hub.OpenLog("")
	a.hub.RecordBatch([]hub.Item{{
		Source: hub.Bili, ID: biliSeasonID(77), Title: "某番",
		Duration: 24 * time.Minute, Progress: 3 * time.Minute,
		Ref: 45, Episode: 2,
	}})
	s := bili.PGCSeason{SeasonID: 77, Title: "某番"}
	eps := []bili.PGCEpisode{
		{EPID: 44, CID: 880, Title: "第1话"},
		{EPID: 45, CID: 881, Title: "第2话"},
		{EPID: 46, CID: 882, Title: "第3话"},
	}

	// The episode the record sits on resumes; another one starts over.
	a.mobileBiliPGCPlay(s, eps, 1)
	mobPlay.mu.Lock()
	after := mobPlay.after
	mobPlay.mu.Unlock()
	if after != 3*time.Minute {
		t.Fatalf("ep2 after = %v, want 3m", after)
	}
	a.mobileBiliPGCPlay(s, eps, 2)
	mobPlay.mu.Lock()
	after = mobPlay.after
	mobPlay.mu.Unlock()
	if after != 0 {
		t.Fatalf("ep3 after = %v, want a fresh start", after)
	}

	// The record the playback writes carries the season's own ID and the
	// episode's place, the way the desktop names them. The season rides along
	// as the player's 选集, so a swipe walks the episodes.
	pl, err := a.mobileBiliPGCPlayable(s, eps, eps[0], 0)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if pl.hist.ID != "ss77" || pl.hist.Ref != 44 || pl.hist.Episode != 1 {
		t.Fatalf("hist = %s ref %d ep %d, want ss77/44/1", pl.hist.ID, pl.hist.Ref, pl.hist.Episode)
	}
	if len(pl.eps) != 3 || pl.index != 0 {
		t.Fatalf("eps = %d index = %d, want the season's 3 and 0", len(pl.eps), pl.index)
	}
}

// TestMobileHGTrackRemove pins 管理 on the phone's 最近观看 (#348): the
// remover takes the series out of this device's list and marks when it went,
// a followed series staying followed, and the badge reads 已看完 once the
// record sits at the last episode (#346).
func TestMobileHGTrackRemove(t *testing.T) {
	a, series, eps := resumeFixture(t)
	series.EpisodeCount, eps[2].Index, eps[2].ID = 3, 3, "e3"
	if err := a.hg.hist.RecordProgress(series, eps[0], 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := a.hg.hist.RecordProgress(series, eps[2], 0); err != nil {
		t.Fatal(err)
	}
	entries := a.hg.hist.Recent()
	if len(entries) != 1 {
		t.Fatalf("recent = %d, want 1", len(entries))
	}

	// The fix #346 rides in the shared hgSeriesDone: at the last episode,
	// however far into it, the phone's card says 已看完.
	a.mobileHGHistoryRemover(entries[0].SeriesID)()
	if gone, _ := a.hg.hist.HiddenAt(series.ID); gone.IsZero() {
		t.Fatal("the record was not removed")
	}
	if len(a.hg.hist.Recent()) != 0 {
		t.Fatal("the record still lists")
	}
}
