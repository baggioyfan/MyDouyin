package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hg"
	"douyin/internal/rr"
	"douyin/internal/yt"
)

// biliOnly is an app whose B站 client is a stub, which is all a page needs to
// be built in a test: ensureBili hands back what is already there.
func biliOnly(svc *stubBiliService) *app {
	return &app{mode: modeBili, bili: &biliApp{svc: svc}}
}

// TestMobileBiliLiveItems pins what B站's room wall keeps: a room that is not
// live has nothing to show, and a tile writes the host and the viewers.
func TestMobileBiliLiveItems(t *testing.T) {
	a := &app{}
	got := a.mobileBiliLiveItems([]bili.LiveRoom{
		{RoomID: 1, Title: "在播的", UName: "主播", AreaName: "游戏", Online: 12345, LiveStatus: 1},
		{RoomID: 2, Title: "下播了", LiveStatus: 0},
		{RoomID: 3, Title: "回放", UName: "另一个", LiveStatus: 2},
	})
	if len(got) != 2 {
		t.Fatalf("kept %d tiles, want 2 (an offline room is not on the wall): %+v", len(got), got)
	}
	if got[0].desc != "@主播 · 1.2万 在看" {
		t.Errorf("desc = %q, want the host and the viewer count", got[0].desc)
	}
	if got[0].badge != "游戏" {
		t.Errorf("badge = %q, want the room's area", got[0].badge)
	}
	if got[0].open == nil {
		t.Error("a room on the wall must be tappable")
	}
}

// TestMobileBiliLivePageCarriesTheNextPage pins that the wall asks the next
// page by number, so scrolling on does not re-read the first.
func TestMobileBiliLivePageCarriesTheNextPage(t *testing.T) {
	var asked []int
	svc := &stubBiliService{liveRecFn: func(_ context.Context, page int) ([]bili.LiveRoom, bool, error) {
		asked = append(asked, page)
		return []bili.LiveRoom{{RoomID: 1, LiveStatus: 1}}, page < 3, nil
	}}
	a := biliOnly(svc)

	items, cursor, more, err := a.mobileBiliLivePage(context.Background(), "2")
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != 2 {
		t.Fatalf("asked pages %v, want [2]", asked)
	}
	if len(items) != 1 || cursor != "3" || !more {
		t.Errorf("items=%d cursor=%q more=%v, want 1 tile, \"3\", more", len(items), cursor, more)
	}
}

// TestMobileBiliPGCItems pins what a 番剧 tile carries: the badge B站 writes on
// the poster and the score under the title.
func TestMobileBiliPGCItems(t *testing.T) {
	a := &app{}
	got := a.mobileBiliPGCItems([]bili.PGCSeason{
		{SeasonID: 7, Title: "某番", Cover: "c", Badge: "全12话", IndexShow: "更新至第12话", Score: "9.6"},
	})
	if len(got) != 1 {
		t.Fatalf("got %d tiles, want 1", len(got))
	}
	if got[0].badge != "全12话" {
		t.Errorf("badge = %q, want the poster's own mark", got[0].badge)
	}
	if got[0].desc != "更新至第12话 · 9.6 分" {
		t.Errorf("desc = %q, want the progress and the score", got[0].desc)
	}
	if got[0].open == nil {
		t.Error("a season must open its episodes")
	}
}

// TestMobileBiliPGCPlayableUsesTheEpisode pins that an episode plays its own
// id and cid, not the season's first: the sheet and the stream would otherwise
// disagree about what is on screen.
func TestMobileBiliPGCPlayableUsesTheEpisode(t *testing.T) {
	var epID, cid int64
	svc := &stubBiliService{pgcPlayURLFn: func(_ context.Context, ep, c int64, _ int) (bili.Playback, error) {
		epID, cid = ep, c
		return bili.Playback{
			DurlURL:      "http://cdn/ep.mp4",
			MediaHeaders: map[string]string{"Referer": "https://www.bilibili.com"},
		}, nil
	}}
	a := biliOnly(svc)

	season := bili.PGCSeason{Title: "某番"}
	seasonEps := []bili.PGCEpisode{
		{EPID: 40, CID: 80, Title: "第1话"},
		{EPID: 41, CID: 83, Title: "第2话"},
		{EPID: 42, CID: 84, Title: "第3话"},
	}
	pl, err := a.mobileBiliPGCPlayable(season, seasonEps, seasonEps[2], 2)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if epID != 42 || cid != 84 {
		t.Errorf("asked for ep=%d cid=%d, want the episode's own 42/84", epID, cid)
	}
	if pl.source != "http://cdn/ep.mp4" || !pl.vod {
		t.Errorf("source=%q vod=%v, want the episode's stream as VOD", pl.source, pl.vod)
	}
	if pl.opts.Headers["Referer"] == "" {
		t.Error("the CDN's headers must be kept, or the stream is refused")
	}
	if len(pl.eps) != 3 || pl.index != 2 {
		t.Errorf("eps = %d index = %d, want the season's 3 and 2", len(pl.eps), pl.index)
	}
}

// TestMobileBiliDynPageCarriesTheOffset pins that 动态 pages by the offset B站
// answers with, since that is the only cursor it takes.
func TestMobileBiliDynPageCarriesTheOffset(t *testing.T) {
	var got string
	svc := &stubBiliService{dynamicFn: func(_ context.Context, q bili.DynamicQuery) (bili.DynamicPage, error) {
		got = q.Offset
		return bili.DynamicPage{
			Items:      []bili.Video{{BVID: "BV1", Title: "新投稿"}},
			NextOffset: "off-2",
			HasMore:    true,
		}, nil
	}}
	a := biliOnly(svc)

	items, cursor, more, err := a.mobileBiliDynPage(context.Background(), "off-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "off-1" {
		t.Errorf("asked offset %q, want the one passed in", got)
	}
	if len(items) != 1 || cursor != "off-2" || !more {
		t.Errorf("items=%d cursor=%q more=%v, want 1, \"off-2\", more", len(items), cursor, more)
	}
}

// TestMobileBiliDynamicAsksForLogin pins that 动态 without a session offers the
// way in rather than an empty grid: B站 answers nothing to a guest here.
func TestMobileBiliDynamicAsksForLogin(t *testing.T) {
	a := biliOnly(&stubBiliService{loggedIn: false})
	tt := ui.NewTester(func(c *ui.Context) { a.mobileBiliDynamic(c) }, 414, 700)
	tt.Frame()
	if !tt.HasText("先登录") {
		t.Fatalf("signed-out 动态 shows %q, want it to ask for a login", tt.Texts())
	}
}

// TestMobileRRFilterQueryMapsDimensions pins the bridge from the panel's row
// names to the fields 人人's search takes: a row named "dramaType" is the type
// filter, not a label the API ignores.
func TestMobileRRFilterQueryMapsDimensions(t *testing.T) {
	saved := mobRR.filtSel
	t.Cleanup(func() { mobRR.filtSel = saved })
	mobRR.filtSel = map[string]string{
		"dramaType":    "2",
		"area":         "内地",
		"year":         "2024",
		"plotType":     "悬疑",
		"sort":         "hot",
		"contentLabel": "会员",
		"unknown":      "x",
	}
	q := mobileRRFilterQuery(0)
	if q.DramaType != "2" || q.Area != "内地" || q.Year != "2024" ||
		q.PlotType != "悬疑" || q.Sort != "hot" || q.ContentLabel != "会员" {
		t.Errorf("query = %+v, want every dimension mapped to its own field", q)
	}
	if q.Page != 1 || q.Rows != rrFilterPageSize {
		t.Errorf("page=%d rows=%d, want 1 and %d", q.Page, q.Rows, rrFilterPageSize)
	}
}

// TestMobileYTTopicsLeavesLiveOut pins that 探索 does not repeat 直播: the bar
// has a 直播 tab, and two doors to the same feed is one too many.
func TestMobileYTTopicsLeavesLiveOut(t *testing.T) {
	if len(mobileYTTopics) != len(yt.ExploreChannels)-1 {
		t.Fatalf("topics = %d, want %d", len(mobileYTTopics), len(yt.ExploreChannels)-1)
	}
	for _, ch := range mobileYTTopics {
		if ch.ID == yt.LiveChannelID {
			t.Fatal("探索 still lists the live channel")
		}
	}
}

// TestMobileYTItemsMapsFeed pins what a YouTube tile carries: who posted it and
// how many saw it under the title, the duration on the poster.
func TestMobileYTItemsMapsFeed(t *testing.T) {
	a := &app{}
	got := a.mobileYTItems(yt.FeedPage{Items: []yt.Video{
		{ID: "v1", Title: "标题", Author: "频道", ViewText: "1.2万次观看", DurationText: "12:03", Cover: "c"},
	}})
	if len(got) != 1 {
		t.Fatalf("got %d tiles, want 1", len(got))
	}
	if got[0].desc != "频道 · 1.2万次观看" {
		t.Errorf("desc = %q, want the channel and the view count", got[0].desc)
	}
	if got[0].badge != "12:03" {
		t.Errorf("badge = %q, want the duration", got[0].badge)
	}
}

// TestMobileRRFilterPageAsksForThePage pins that 分类 pages by number and maps
// what comes back to the grid, so scrolling past the first page works.
func TestMobileRRFilterPageAsksForThePage(t *testing.T) {
	var q rr.FilterQuery
	svc := &stubRRService{filterSearchFn: func(_ context.Context, query rr.FilterQuery) (rr.Page[rr.Drama], error) {
		q = query
		return rr.Page[rr.Drama]{
			Items:   []rr.Drama{{ID: "d1", Title: "某剧", Year: "2023"}},
			HasMore: true,
		}, nil
	}}
	a := &app{mode: modeRenren, rr: &rrApp{svc: svc}}

	items, cursor, more, err := a.mobileRRFilterPage(context.Background(), "3")
	if err != nil {
		t.Fatal(err)
	}
	if q.Page != 3 {
		t.Errorf("asked page %d, want 3", q.Page)
	}
	if len(items) != 1 || cursor != "4" || !more {
		t.Errorf("items=%d cursor=%q more=%v, want 1, \"4\", more", len(items), cursor, more)
	}
}

// filterHG answers 红果's filter panel with dimensions a test can name, and
// records what the page sent to the search.
type filterHG struct {
	*fakeHGService
	rows []hg.FilterRow
	sel  map[string]string
}

func (f *filterHG) ShortFilterPanel(context.Context, string) ([]hg.FilterRow, error) {
	return f.rows, nil
}

func (f *filterHG) ShortFilter(_ context.Context, genre string, sel map[string]string, _ string) (hg.Page[hg.Series], error) {
	f.sel = map[string]string{"genre": genre}
	for k, v := range sel {
		f.sel[k] = v
	}
	return hg.Page[hg.Series]{Items: []hg.Series{{ID: "s1", Title: "某短剧", CoverURL: "c"}}}, nil
}

// TestMobileHGFilterDrawsItsDimensions pins that 分类 puts every dimension 红果
// offers on screen with its name, and that the search it starts carries the
// genre the panel picked as its default. The panel's own no-choice pill
// (全部类型, value empty) is not drawn: the row's name stands in front of it
// without the 全部 prefix, and none of a dimension's chips picked means 全部.
func TestMobileHGFilterDrawsItsDimensions(t *testing.T) {
	svc := &filterHG{
		fakeHGService: &fakeHGService{},
		rows: []hg.FilterRow{
			{Key: "genre", Name: "全部类型", Options: []hg.FilterOption{
				{Name: "全部类型", Value: ""},
				{Name: "都市", Value: "dushi", Selected: true},
			}},
			{Key: "year", Name: "全部年份", Options: []hg.FilterOption{
				{Name: "2024", Value: "2024"},
			}},
		},
	}
	savedSel, savedRows := mobHG.filtSel, mobHG.filtRows
	t.Cleanup(func() {
		mobHG.filtSel, mobHG.filtRows = savedSel, savedRows
		mobHG.filtLoaded, mobHG.filtOn, mobHG.filtErr = false, false, ""
		mobHG.filter.reset()
	})
	a := &app{mode: modeHongguo, hg: &hgApp{svc: svc}}
	a.posted = make(chan func(), 64)

	tt := ui.NewTester(func(c *ui.Context) { a.mobileHGFilter(c) }, 414, 700)
	waitTV(t, a, tt, "分类面板", func() bool { return mobHG.filtLoaded })
	tt.Frame()
	for _, want := range []string{"类型", "年份", "都市", "2024"} {
		if !tt.HasText(want) {
			t.Fatalf("分类 page is missing %q: %s", want, strings.Join(tt.Texts(), " | "))
		}
	}
	for _, got := range tt.Texts() {
		if strings.Contains(got, "全部") {
			t.Errorf("分类 page still shows %q; the 全部 prefix and its pill are gone", got)
		}
	}

	waitTV(t, a, tt, "分类结果", func() bool { return svc.sel != nil })
	if got := svc.sel["genre"]; got != "dushi" {
		t.Errorf("search genre = %q, want the option the panel marked selected", got)
	}

	// Picking a chip sends its value; a second tap on the same chip takes the
	// dimension back to 全部 (no value).
	if err := tt.Click("2024"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "年份筛选", func() bool { return svc.sel != nil && svc.sel["year"] == "2024" })
	if err := tt.Click("2024"); err != nil {
		t.Fatal(err)
	}
	waitTV(t, a, tt, "年份回到全部", func() bool { return svc.sel != nil && svc.sel["year"] == "" })
}

// TestMobileEveryRootIsWired walks every root of every source this test can
// stand up with a stub, and pins that none of them lands on the "待接"
// placeholder: the bar's tabs must lead somewhere.
func TestMobileEveryRootIsWired(t *testing.T) {
	cases := []struct {
		mode appMode
		wire func(a *app)
	}{
		{modeHongguo, func(a *app) { a.hg = &hgApp{svc: &fakeHGService{}} }},
		{modeBili, func(a *app) { a.bili = &biliApp{svc: &stubBiliService{}} }},
		{modeYouTube, func(a *app) { a.yt = &ytApp{svc: &stubYTService{}} }},
		{modeRenren, func(a *app) { a.rr = &rrApp{svc: &stubRRService{}} }},
	}
	savedW, savedH := mob.w, mob.h
	t.Cleanup(func() { mob.w, mob.h = savedW, savedH })
	mob.w, mob.h = 414, 800

	for _, c := range cases {
		for _, src := range mobileSources {
			if src.mode != c.mode {
				continue
			}
			for i, root := range src.roots {
				a := &app{mode: c.mode}
				c.wire(a)
				a.posted = make(chan func(), 64)
				mob.src, mob.root = mobileSourceIndex(c.mode), i
				tt := ui.NewTester(func(ctx *ui.Context) { a.mobileBody(ctx) }, 414, 800)
				tt.Frame()
				for _, text := range tt.Texts() {
					if strings.Contains(text, "待接") {
						t.Errorf("%s/%s shows %q; every tab must lead somewhere", c.mode, root.key, text)
					}
				}
			}
		}
	}
}
