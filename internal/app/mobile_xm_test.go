package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hub"
	"douyin/internal/xm"
)

// TestMobileXmAlbumMeta pins the one-line "what an album is" the cards and
// the album page carry: the count, whether it finished, the score, joined
// with middots -- and nothing when the album says none of it.
func TestMobileXmAlbumMeta(t *testing.T) {
	cases := []struct {
		name string
		al   xm.Album
		want string
	}{
		{"everything", xm.Album{TrackCount: 12, IsFinished: true, Score: 9.2}, "12 集 · 完结 · 9.2 分"},
		{"no finish", xm.Album{TrackCount: 3, Score: 8.5}, "3 集 · 8.5 分"},
		{"count only", xm.Album{TrackCount: 7}, "7 集"},
		{"nothing", xm.Album{}, ""},
	}
	for _, tc := range cases {
		if got := mobileXmAlbumMeta(tc.al); got != tc.want {
			t.Errorf("%s: meta = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestMobileXmGlobalSearchItems pins the global search page's answers for
// this source: one page of albums, each keyed to the album and opening on
// the album page, with no cursor -- a search answers whole, it does not
// page.
func TestMobileXmGlobalSearchItems(t *testing.T) {
	a, _, _, _ := newXMTestApp(t, nil)
	items, next, hasMore, err := a.mobileXmSearchInGlobal(context.Background(), "三体")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if hasMore || next != "" {
		t.Errorf("hasMore = %v, next = %q; a search page has no cursor", hasMore, next)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	for _, it := range items {
		if len(it.key) < 4 || it.key[:3] != "xm:" {
			t.Errorf("key = %q, want an xm: prefix", it.key)
		}
		if it.cover == "" || it.title == "" {
			t.Errorf("item %q lost its cover or title", it.key)
		}
		if it.open == nil {
			t.Errorf("item %q has no open", it.key)
		}
	}
}

// TestMobileXmHistoryTapResumesTrack pins what a tap on a timeline entry
// does: the album page opens on the desktop's own stack, and the track the
// entry points at starts playing from where it stopped -- Ref is the track
// id the hub record keeps, Episode its order, Progress the seconds in.
func TestMobileXmHistoryTapResumesTrack(t *testing.T) {
	a, tt, _, tracker := newXMTestApp(t, nil)
	a.mode = modeXimalaya

	tap := a.mobileHistoryTap(hub.Item{
		ID:       "1001",
		Source:   hub.Ximalaya,
		Title:    "三体",
		Ref:      9001,
		Episode:  1,
		Progress: 30 * time.Second,
	})
	if tap == nil {
		t.Fatal("mobileHistoryTap(ximalaya) = nil, want an open")
	}
	tap()
	waitXM(t, a, tt, "the history track to play", func() bool {
		x := a.xm
		return x != nil && x.player.active && x.player.track.ID == "9001" &&
			len(tracker.players) > 0
	})
	x := a.xm
	if got := x.player.album.ID; got != "1001" {
		t.Errorf("album = %q, want 1001", got)
	}
	if got := x.player.resume; got != 30*time.Second {
		t.Errorf("resume = %v, want 30s", got)
	}
	if a.xm.root != xmRootRecommend && len(x.stack) == 0 {
		t.Logf("note: no stack page after tap; root=%v", x.root)
	}
	if len(x.stack) == 0 || x.top().kind != xmPageDetail {
		t.Fatalf("no album page on the stack after the tap")
	}
}
