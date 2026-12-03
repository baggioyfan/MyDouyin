package app

import (
	"context"
	"strings"
	"testing"

	"douyin/internal/tvbox"
)

// mobileTVApp builds an app whose MyTV client is fake and whose subscription
// config is already applied, which is the state the phone's pages expect.
func mobileTVApp(t *testing.T, svc *fakeTVService) (*app, *tvApp) {
	t.Helper()
	a, _, _ := newTVTestApp(t, svc)
	a.switchMode(modeTVBox)
	tv := a.ensureTV()
	tv.loaded = svc.cfg
	return a, tv
}

// TestMobileTVResolveFirstEpisode pins what a tap on a poster plays: the first
// line's first episode, through the proxy, with the site's headers kept.
func TestMobileTVResolveFirstEpisode(t *testing.T) {
	svc := newFakeTVService()
	a, tv := mobileTVApp(t, svc)
	site := tvTestSites[1]

	pl, err := a.mobileTVResolveVod(context.Background(), tv, site, tvbox.Vod{ID: "v1", Title: "漫长的季节"}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pl.source != "http://cdn/ep.m3u8" {
		t.Errorf("source = %q, want the site's resolved address", pl.source)
	}
	if !pl.vod {
		t.Error("a series episode must be marked as VOD, not as live")
	}
	if got := pl.opts.Headers["Referer"]; got != "http://nas/" {
		t.Errorf("Referer = %q, want the site's headers kept", got)
	}
	if len(pl.eps) != 2 || pl.index != 0 {
		t.Errorf("eps = %d, index = %d; want 2 episodes at the first", len(pl.eps), pl.index)
	}
	if !strings.Contains(pl.sub, "第1集") || !strings.Contains(pl.sub, "夸克原画") {
		t.Errorf("sub = %q, want the episode and its line", pl.sub)
	}
}

// TestMobileTVResolveSecondEpisode pins that the sheet resolves the episode
// picked, on the same line, rather than reopening the first.
func TestMobileTVResolveSecondEpisode(t *testing.T) {
	svc := newFakeTVService()
	a, tv := mobileTVApp(t, svc)
	d := svc.detail

	pl, err := a.mobileTVResolveEp(context.Background(), tv, tvTestSites[1], d, tvbox.Vod{ID: "v1", Title: "漫长的季节"}, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	_, _, plays, _ := svc.snapshot()
	if len(plays) != 1 || plays[0] != "夸克原画|q2" {
		t.Errorf("play calls = %v, want the second episode's address", plays)
	}
	if pl.index != 1 {
		t.Errorf("index = %d, want 1", pl.index)
	}
	if !strings.Contains(pl.sub, "第2集/2") {
		t.Errorf("sub = %q, want \"第2集/2\"", pl.sub)
	}
}

// TestMobileTVResolveWithoutRoutes pins that a title with nothing to play is an
// error the player shows, not a blank page.
func TestMobileTVResolveWithoutRoutes(t *testing.T) {
	svc := newFakeTVService()
	a, tv := mobileTVApp(t, svc)
	d := &tvbox.VodDetail{Vod: tvbox.Vod{ID: "x", Title: "空"}}

	if _, err := a.mobileTVResolveEp(context.Background(), tv, tvTestSites[1], d, tvbox.Vod{ID: "x"}, 0, 0); err == nil {
		t.Fatal("a title with no line must report an error")
	}
}

// TestMobileTVChannelLines pins a live channel's lines: the first is what plays,
// the rest are the sheet, and a blank in the list is not a line.
func TestMobileTVChannelLines(t *testing.T) {
	ch := tvbox.LiveChannel{Name: "CCTV-1", URLs: []string{"http://a/1.m3u8", "", "http://a/3.m3u8"}}
	pl, err := mobileTVChannelPlayable(ch, 1, "央视")
	if err != nil {
		t.Fatal(err)
	}
	if pl.source != "http://a/3.m3u8" {
		t.Errorf("line 1 = %q, want the third listed address (the second is blank)", pl.source)
	}
	if !strings.Contains(pl.sub, "央视") {
		t.Errorf("sub = %q, want the group", pl.sub)
	}

	if _, err := mobileTVChannelPlayable(tvbox.LiveChannel{Name: "空"}, 0, ""); err == nil {
		t.Fatal("a channel with no address must report an error")
	}
}

// TestMobileTVLineRefs pins the sheet's labels: one per real line.
func TestMobileTVLineRefs(t *testing.T) {
	svc := newFakeTVService()
	a, _ := mobileTVApp(t, svc)
	refs := a.mobileTVLineRefs(tvbox.LiveChannel{URLs: []string{"a", "", "c"}}, "央视")
	if len(refs) != 2 {
		t.Fatalf("refs = %d, want 2 lines", len(refs))
	}
	if refs[0].label != "线路1" || refs[1].label != "线路2" {
		t.Errorf("labels = %q, %q; want 线路1, 线路2", refs[0].label, refs[1].label)
	}
}

// TestMobileTVVodItems maps a site's titles: a title with no id cannot be
// opened, so it is left out rather than drawn as a dead tile.
func TestMobileTVVodItems(t *testing.T) {
	svc := newFakeTVService()
	a, tv := mobileTVApp(t, svc)
	list := []tvbox.Vod{
		{ID: "1", Title: "电影一", Year: "2023", Remarks: "HD", CoverURL: "http://c/1.jpg"},
		{ID: "", Title: "没有 id"},
	}
	items := a.mobileTVVodItems(tv, tvTestSites[1], list)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1 (the id-less title is dropped)", len(items))
	}
	it := items[0]
	if it.title != "电影一" || it.badge != "HD" || it.cover != "http://c/1.jpg" {
		t.Errorf("item = %+v", it)
	}
	if !strings.Contains(it.desc, "2023") {
		t.Errorf("desc = %q, want the year in it", it.desc)
	}
	if it.open == nil {
		t.Error("a title with an id must open")
	}
}

// TestMobileTVEpLabels pins the sheet's words for an episode.
func TestMobileTVEpLabels(t *testing.T) {
	if got := mobileTVEpLabel("第3集", 2); got != "第3集" {
		t.Errorf("label = %q, want the site's own name", got)
	}
	if got := mobileTVEpLabel("  ", 2); got != "3" {
		t.Errorf("label = %q, want the number when the site has no name", got)
	}
	long := "第十二集：他终于在雨中回头看了她一眼"
	if got := mobileTVEpLabel(long, 0); len([]rune(got)) > mobEpLabelMax {
		t.Errorf("label = %q, want it shortened to fit the sheet", got)
	}
	if got := mobileTVEpLabel("第3集", 2); got != "第3集" {
		t.Errorf("label = %q, want the name kept, not cut to its number", got)
	}
}

// TestMobileTVLiveKey pins that two sources with the same name are still told
// apart, so switching one for the other reloads the channels.
func TestMobileTVLiveKey(t *testing.T) {
	a := tvbox.LiveSource{Name: "IPTV", URL: "http://a.m3u"}
	b := tvbox.LiveSource{Name: "IPTV", URL: "http://b.m3u"}
	if mobileTVLiveKey(a) == mobileTVLiveKey(b) {
		t.Error("two sources with one name must not share a key")
	}
}

// TestMobileTVSize pins the sizes a library lists.
func TestMobileTVSize(t *testing.T) {
	cases := map[int64]string{
		0:       "",
		900:     "900B",
		2048:    "2K",
		5 << 20: "5M",
		3 << 30: "3.0G",
	}
	for n, want := range cases {
		if got := mobileTVSize(n); got != want {
			t.Errorf("mobileTVSize(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestMobileTVDrawerHasRoutesAndNames pins the player's panel for a title that
// comes on two routes: one chip per route, the playing one marked, and the
// site's own episode names as the words of the 选集 list.
func TestMobileTVDrawerHasRoutesAndNames(t *testing.T) {
	svc := newFakeTVService()
	a, tv := mobileTVApp(t, svc)
	site := tvTestSites[1]

	pl, err := a.mobileTVResolveVod(context.Background(), tv, site, tvbox.Vod{ID: "v1", Title: "漫长的季节"}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.lines) != 2 {
		t.Fatalf("routes = %d, want the detail's two", len(pl.lines))
	}
	if pl.line != 1 || !pl.lines[1].cur || pl.lines[0].cur {
		t.Errorf("line = %d, cur = %v/%v, want the second one marked", pl.line, pl.lines[0].cur, pl.lines[1].cur)
	}
	if got := pl.lines[0].label; got != "夸克原画" {
		t.Errorf("route label = %q, want the site's own name for it", got)
	}
	if len(pl.eps) != 2 || pl.index != 1 {
		t.Fatalf("episodes = %d at %d, want 2 at the second", len(pl.eps), pl.index)
	}
	if got := pl.eps[0].label; got != "第1集" {
		t.Errorf("episode label = %q, want the site's own name", got)
	}
}

// TestMobileTVResolveHitsFallsToNextSite pins the fallback the desktop's
// player does: the copy a title starts on failing to answer hands the resolve
// to the next one, and the copy that answered still carries every site as its
// 片源 row, with itself marked -- so a dead site costs a moment, not a
// question, and the way off it stays open.
func TestMobileTVResolveHitsFallsToNextSite(t *testing.T) {
	svc := newFakeTVService()
	svc.detailFail = map[string]bool{"alist": true}
	a, tv := mobileTVApp(t, svc)

	hits := []tvbox.Vod{
		{SiteKey: "alist", SiteName: "Alist T4", ID: "v1", Title: "漫长的季节"},
		{SiteKey: "cms", SiteName: "量子CMS", ID: "v1", Title: "漫长的季节"},
	}
	pl, err := a.mobileTVResolveHits(context.Background(), tv, "漫长的季节", hits, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pl.source != "http://cdn/ep.m3u8" {
		t.Errorf("source = %q, want the site that answered", pl.source)
	}
	if len(pl.sites) != 2 {
		t.Fatalf("sites = %d, want both copies carried", len(pl.sites))
	}
	if !pl.sites[1].cur || pl.sites[0].cur {
		t.Errorf("the answering copy must be the marked one: cur = %v/%v", pl.sites[0].cur, pl.sites[1].cur)
	}
	if pl.sites[0].label != "Alist T4" || pl.sites[1].label != "量子CMS" {
		t.Errorf("labels = %q/%q, want the sites' own names", pl.sites[0].label, pl.sites[1].label)
	}
	if pl.altNext == nil {
		t.Error("a multi-site title must offer the next copy when a stream will not play")
	}
}

// TestMobileTVCatChipsDropAll pins what the 片库 row offers: the site's own
// 全部 is not on it -- 推荐 already stands for not picking, and 人人's 分类
// rows carry no such option either.
func TestMobileTVCatChipsDropAll(t *testing.T) {
	labels, ids := mobileTVCatChips([]tvbox.Category{
		{ID: "1", Name: "全部"},
		{ID: "2", Name: "电影"},
		{ID: "3", Name: "电视剧"},
		{ID: "", Name: "全部"},
	})
	want := []string{"推荐", "电影", "电视剧"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %q, want %q", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Fatalf("labels = %q, want %q", labels, want)
		}
	}
	if ids[0] != "" || ids[1] != "2" || ids[2] != "3" {
		t.Fatalf("ids = %q, want the kept categories' own", ids)
	}
}
