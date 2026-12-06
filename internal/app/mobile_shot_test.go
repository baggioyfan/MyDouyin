package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hg"
)

// TestMobilePlayerShot renders the player's chrome -- its 选集 sheet, its 倍速
// menu and the page that lists a series' episodes -- upright and on its side,
// for a look by eye. It runs only with DY_MOB_SHOT=dir, as the hub's shots do:
// there is no handset in a test, and the surfaces here are painted boxes.
func TestMobilePlayerShot(t *testing.T) {
	dir := os.Getenv("DY_MOB_SHOT")
	if dir == "" {
		t.Skip("no DY_MOB_SHOT")
	}
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.surface, mobPlay.url = false, nil, ""
		mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
		mobPlay.lines, mobPlay.sites, mobPlay.altNext = nil, nil, nil
		mobPlay.rateOpen, mobPlay.qualOpen = false, false
		mobPlay.mu.Unlock()
		mobPick = nil
	})
	a := &app{mode: modeHongguo}
	a.posted = make(chan func(), 64)

	eps := mobileSeriesRefs(24, func(int) {})
	// Two other sites carried the same title: the 片源 row the desktop's
	// player keeps, and the phone now does too.
	sites := []mobLineRef{
		{label: "量子资源", cur: true, play: func() {}},
		{label: "光速资源", play: func() {}},
		{label: "红牛资源", play: func() {}},
	}
	surf := &shotSurface{at: 42 * time.Second, dur: 6 * time.Minute, plays: true}
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.surface = true, surf
	mobPlay.url = "loopback"
	mobPlay.title, mobPlay.sub = "总裁的替嫁新娘", "第 12 集 · 06:00"
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = eps, 11, true
	mobPlay.sites = sites
	mobPlay.chrome, mobPlay.chromeAt = true, time.Now()
	mobPlay.rate, mobPlay.rateOpen = 1.5, false
	mobPlay.mu.Unlock()

	page := func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() { a.mobilePlayerPage(c) })
	}
	shot := func(name string, w, h float32) {
		mob.w, mob.h = w, h
		tt := ui.NewTester(page, int(w), int(h))
		tt.Frame()
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	// The foot first, closed: the two lines of keys are what is being looked at.
	mobPlay.mu.Lock()
	mobPlay.drawer = false
	mobPlay.mu.Unlock()
	shot("mob-player-upright.png", 414, 896)
	shot("mob-player-landscape.png", 896, 414)

	// 选集 over it, the panel the 选集 key opens.
	mobPlay.mu.Lock()
	mobPlay.drawer = true
	mobPlay.mu.Unlock()
	shot("mob-player-sheet.png", 414, 896)

	// The same sheet on a serial of seventy-eight episodes that comes in three
	// seasons: the ranges and 第几季 the series page has, in the player's panel.
	long := mobileSeriesRefs(78, func(int) {})
	mobPlay.mu.Lock()
	mobPlay.eps, mobPlay.ep = long, 34
	mobPlay.epGroup = 34 / hgEpisodeGroupSize
	mobPlay.series = &hg.Series{ID: "s1", Title: "总裁的替嫁新娘"}
	mobPlay.seasons = []hg.Season{
		{SeriesID: "s1", Label: "第1季"},
		{SeriesID: "s2", Label: "第2季"},
		{SeriesID: "s3", Label: "第3季", ReleaseStatus: hg.ReleaseUpcoming},
	}
	mobPlay.seasonFor = "s1"
	mobPlay.mu.Unlock()
	shot("mob-player-sheet-long.png", 414, 896)
	shot("mob-player-sheet-long-landscape.png", 1440, 900)
	mobPlay.mu.Lock()
	mobPlay.eps, mobPlay.ep = eps, 11
	mobPlay.series, mobPlay.seasons, mobPlay.seasonFor = nil, nil, ""
	mobPlay.mu.Unlock()

	// 倍速 open, for the sheet above it to be compared with: the two are one
	// menu family.
	mobPlay.mu.Lock()
	mobPlay.drawer, mobPlay.rateOpen = false, true
	mobPlay.mu.Unlock()
	shot("mob-player-rates.png", 414, 896)

	// 选集 on a page of its own, as a series' page draws it.
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.rateOpen = false, false
	mobPlay.mu.Unlock()
	mobPick = &mobPickPage{title: "总裁的替嫁新娘", sub: "2024 · 都市 · 105 集", eps: eps}
	t.Cleanup(func() { mobPick = nil })
	mob.w, mob.h = 414, 896
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() { a.mobilePickView(c, mobPick) })
	}, 414, 896)
	tt.Frame()
	out, err := os.Create(filepath.Join(dir, "mob-pick-page.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, tt.Image()); err != nil {
		t.Fatal(err)
	}

	// 红果's series page: its seasons, its ranges and its grid.
	series := hg.Series{ID: "s1", Title: "总裁的替嫁新娘", EpisodeCount: 78, Score: "9.2"}
	episodes := make([]hg.Episode, 78)
	for i := range episodes {
		episodes[i] = hg.Episode{Index: i + 1, ID: "e" + strconv.Itoa(i+1)}
	}
	savedEp, savedSn := mobHG.detailEps, mobHG.detailSeasons
	t.Cleanup(func() { mobHG.detailEps, mobHG.detailSeasons = savedEp, savedSn })
	mobHG.detailFor, mobHG.detailEps = "s1", episodes
	mobHG.detailSeasons = []hg.Season{
		{SeriesID: "s1", Label: "第1季"},
		{SeriesID: "s2", Label: "第2季", ReleaseStatus: hg.ReleaseUpcoming},
	}
	// Half way into episode 34, so the page has a 继续播放 to draw: the reading
	// is the history store's, and a test wants the store, not a client.
	store, err := hg.NewHistoryStore("")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordProgress(series, episodes[33], 12*time.Minute); err != nil {
		t.Fatal(err)
	}
	savedHG := a.hg
	t.Cleanup(func() { a.hg = savedHG })
	a.hg = &hgApp{hist: store}
	// The range the resume lands in, as the page's first read of the episodes
	// sets it: 继续播放 第 34 集 over a grid sitting on 1-60.
	mobHG.detailGroup = 33 / mobHGDetailGroupSize
	mob.w, mob.h = 414, 896
	dt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() { a.mobileDetailPage(c, &series) })
	}, 414, 896)
	dt.Frame()
	dout, err := os.Create(filepath.Join(dir, "mob-series-page.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer dout.Close()
	if err := png.Encode(dout, dt.Image()); err != nil {
		t.Fatal(err)
	}
}

// shotSurface is a player that paints a box: the phone's surface is the
// platform's, which a test cannot build.
type shotSurface struct {
	at, dur time.Duration
	plays   bool
}

func (s *shotSurface) view(c *ui.Context) ui.Element {
	return ui.Box(c).Fill().Background(ui.Hex("#1b1b20"))
}
func (s *shotSurface) toggle()                                  {}
func (s *shotSurface) playing() bool                            { return s.plays }
func (s *shotSurface) ended() bool                              { return false }
func (s *shotSurface) position() (time.Duration, time.Duration) { return s.at, s.dur }
func (s *shotSurface) seek(time.Duration)                       {}
func (s *shotSurface) setRate(float64)                          {}
func (s *shotSurface) close()                                   {}

// TestMobileFollowShot renders 关注 the way the phone lays it: the accounts
// followed across the top, their videos under them. Dy_MOB_SHOT only, as the
// player's shots are.
func TestMobileFollowShot(t *testing.T) {
	dir := os.Getenv("DY_MOB_SHOT")
	if dir == "" {
		t.Skip("no DY_MOB_SHOT")
	}
	savedMob, savedPal := mob, pal
	savedPicks := mobDY.picks
	t.Cleanup(func() { mob, pal, mobDY.picks = savedMob, savedPal, savedPicks })

	us := []dy.User{
		{ID: "u1", Name: "小满同学"}, {ID: "u2", Name: "阿哲"},
		{ID: "u3", Name: "山野记"}, {ID: "u4", Name: "老陈说剧"},
		{ID: "u5", Name: "一只柚子"}, {ID: "u6", Name: "海边的人"},
		{ID: "u7", Name: "深夜食堂"}, {ID: "u8", Name: "北方以南"},
	}
	// Two of them are on air: the row stands them first and marks them, as
	// the desktop's row does.
	rooms := []dy.Video{
		{ID: "live:1", Author: "阿哲", AuthorID: "u2", Live: &dy.Live{WebRID: "7001", RoomID: "7001"}},
		{ID: "live:2", Author: "北方以南", AuthorID: "u8", Live: &dy.Live{WebRID: "7002", RoomID: "7002"}},
	}
	a := &app{signedIn: true, follows: us, followLive: rooms}
	pl := mobileDYPickFeed("follow")
	pl.list.mu.Lock()
	for i := 0; i < 12; i++ {
		pl.list.items = append(pl.list.items, mobileItem{
			key: "v" + strconv.Itoa(i), title: "关注的人发的视频 " + strconv.Itoa(i+1),
			author: "@作者" + strconv.Itoa(i+1), badge: "0" + strconv.Itoa(i%9+1) + ":12",
		})
	}
	pl.list.loaded = true
	pl.list.mu.Unlock()

	for _, size := range []struct {
		name string
		w, h float32
	}{{"mob-follow-upright.png", 414, 896}, {"mob-follow-tablet.png", 1440, 900}} {
		mob.w, mob.h = size.w, size.h
		tt := ui.NewTester(func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileFollowRow(c)
				a.mobileDYGrid(c, "follow", "关注", func() dy.Pager[dy.Video] { return nil })
			})
		}, int(size.w), int(size.h))
		tt.Frame()
		out, err := os.Create(filepath.Join(dir, size.name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(out, tt.Image()); err != nil {
			out.Close()
			t.Fatal(err)
		}
		out.Close()
	}
}
