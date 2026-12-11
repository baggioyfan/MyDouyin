package app

import (
	"context"
	"fmt"
	"image"
	"sync"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/media"
)

// #515: Bilibili left dock offers a direct 稍后再看 entry beside 历史 and 下载列表,
// popping any open sub-page, loading Watch Later directly, and keeping 我的 distinct.
func TestBiliDockWatchLaterEntry(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{MID: 42, Name: "测试号"},
		watchLaterFn: func(context.Context) ([]bili.Video, error) {
			return []bili.Video{{AID: 901, BVID: "BV1wl0000901", Title: "侧栏稍后再看视频", Duration: 3 * time.Minute}}, nil
		},
		historyFn: func(context.Context, bili.HistoryCursor) (bili.HistoryPage, error) {
			return bili.HistoryPage{Items: []bili.HistoryItem{
				{Video: bili.Video{AID: 902, BVID: "BV1hs0000902", Title: "历史里的视频", Duration: 2 * time.Minute}, Business: "archive"},
			}}, nil
		},
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.SetSize(1440, 900)
	tt.Frame()
	waitUntil(t, a, tt, "auth checked", func() bool { return a.bili.authChecked && a.bili.signedIn })
	tt.Frame()

	histBtn, okH := tt.Access("历史")
	wlBtn, okW := tt.Access("稍后再看")
	homeBtn, okHome := tt.Access("首页")
	if !okH || !okW || !okHome {
		t.Fatalf("dock entries missing: 历史=%v 稍后再看=%v 首页=%v", okH, okW, okHome)
	}
	if wlBtn.Bounds.X != histBtn.Bounds.X || !(histBtn.Bounds.Y < wlBtn.Bounds.Y && wlBtn.Bounds.Y < homeBtn.Bounds.Y) {
		t.Fatalf("expected 稍后再看 right under 历史 in dock: hist=%+v wl=%+v home=%+v", histBtn.Bounds, wlBtn.Bounds, homeBtn.Bounds)
	}

	// Clicking 稍后再看 in the dock opens Watch Later directly and loads items.
	if err := tt.Click("稍后再看"); err != nil {
		t.Fatalf("click dock 稍后再看: %v", err)
	}
	waitUntil(t, a, tt, "watch later loaded via dock", func() bool {
		return a.bili.root == biliRootMine && a.bili.mine != nil && a.bili.mine.tab == biliMineTabWatchLater && tt.HasText("侧栏稍后再看视频")
	})

	// Clicking 我的 from 稍后再看 switches off Watch Later to History so the two dock entries stay distinct.
	if err := tt.Click("我的"); err != nil {
		t.Fatalf("click dock 我的: %v", err)
	}
	waitUntil(t, a, tt, "mine switched to history", func() bool {
		return a.bili.root == biliRootMine && a.bili.mine.tab == biliMineTabHistory && tt.HasText("历史里的视频")
	})

	// Pushing a sub-page (UP Space) and clicking the dock's 稍后再看 pops the stack and returns to Watch Later.
	a.biliOpenSpace(99, "某UP", "")
	tt.Frame()
	if len(a.bili.stack) != 1 {
		t.Fatalf("expected space sub-page on stack, got %d", len(a.bili.stack))
	}
	if err := tt.Click("稍后再看"); err != nil {
		t.Fatalf("click dock 稍后再看 from sub-page: %v", err)
	}
	tt.Frame()
	if len(a.bili.stack) != 0 || a.bili.root != biliRootMine || a.bili.mine.tab != biliMineTabWatchLater {
		t.Fatalf("expected stack cleared and Watch Later active, stack=%d root=%v tab=%d", len(a.bili.stack), a.bili.root, a.bili.mine.tab)
	}
}

// #516: in immersive stage mode, bili-stage extends to y = 0 so danmaku with
// 占上方黑边 flies from the window's very top edge while the floating top bar
// auto-hides during active playback and reappears on top hover or pause.
func TestBiliImmersiveDanmakuTopEdge(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	open := a.openBiliStream
	a.openBiliStream = func(ctx context.Context, u string, o media.StreamOptions, f bool) (players, error) {
		p, err := open(ctx, u, o, f)
		p.vp = landscapePlayer{p.vp.(*fakeHGVideoPlayer)}
		return p, err
	}
	bp := a.bili.player
	a.biliLoadStream(bp, bp.currentCID(), 0)
	waitUntil(t, a, tt, "landscape stream ready", func() bool { _, ok := bp.pl.vp.(landscapePlayer); return ok })

	a.biliWatchLayout = "immersive"
	bp.drawerOpen = false
	a.dmOverBars = true
	tt.SetSize(1600, 1000) // 16:10 window with 16:9 video -> black bars above & below picture
	tt.Frame()
	tt.Frame()

	// Move pointer away from top bar and let the floating top bar auto-hide.
	tt.Move(800, 500)
	tt.Advance(biliImmTopBarHideDelay + 300*time.Millisecond)
	tt.Frame()

	// Floating top bar is hidden while actively playing away from top.
	if err := tt.Click("经典布局"); err == nil {
		t.Fatal("expected floating top bar auto-hidden while playing away from top")
	}

	// Fly a bright white top-lane bullet and verify pixels appear right at the
	// window's top edge (y < 30, well above topBarHeight = 56).
	fp := bp.pl.vp.(landscapePlayer).fakeHGVideoPlayer
	fp.mu.Lock()
	fp.pos, fp.playing = 10*time.Second, true
	fp.mu.Unlock()
	bp.paused, bp.dmLoading, bp.dmLoaded = false, false, true
	bp.danmaku = []bili.Danmaku{{At: 9500 * time.Millisecond, Text: "最顶上弹幕测试最顶上弹幕测试", Color: 0xFFFFFF}}
	bp.dm = dmField{}
	tt.Frame()

	minLitY := firstBrightYInBand(tt.Image(), 20, 1580, 0, int(topBarHeight))
	if minLitY < 0 || minLitY >= 30 {
		t.Fatalf("with dmOverBars=true in immersive stage, expected danmaku pixels near y=0 (<30), got first bright y=%d", minLitY)
	}

	// Turning off dmOverBars keeps that same top edge clear of danmaku.
	a.dmOverBars = false
	bp.dm = dmField{}
	tt.Frame()
	if yOff := firstBrightYInBand(tt.Image(), 20, 1580, 0, 30); yOff >= 0 {
		t.Fatalf("with dmOverBars=false, expected top 30px clear of danmaku, got bright pixel at y=%d", yOff)
	}

	// Pausing while pointer is still away from top reveals the floating top bar.
	bp.paused = true
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Access("返回"); !ok {
		t.Fatal("expected floating top bar visible when playback is paused")
	}

	// Resume playback, let it hide again, then hover near the top edge to reveal and switch back to classic.
	bp.paused = false
	tt.Move(800, 500)
	tt.Advance(biliImmTopBarHideDelay + 300*time.Millisecond)
	tt.Frame()
	tt.Move(200, 20)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("经典布局"); err != nil {
		t.Fatalf("expected floating top bar clickable on top hover: %v", err)
	}
	tt.Frame()
	if a.biliImmersiveWatch() {
		t.Fatal("expected classic layout restored via floating top bar")
	}
}

func firstBrightYInBand(img *image.RGBA, x0, x1, y0, y1 int) int {
	if img == nil {
		return -1
	}
	b := img.Bounds()
	x0 = max(b.Min.X, x0)
	x1 = min(b.Max.X, x1)
	y0 = max(b.Min.Y, y0)
	y1 = min(b.Max.Y, y1)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if c.R >= 180 && c.G >= 180 && c.B >= 180 {
				return y
			}
		}
	}
	return -1
}

// #517: 排行榜, 观看历史, and 稍后再看 share an adaptive compact multi-column grid
// that scales to 5+ columns on wide screens (2560px) while keeping cover badges,
// watch progress, and 稍后再看's remove button working without opening the video.
func TestBiliCompactGridMultiColumnAndActions(t *testing.T) {
	t.Parallel()

	if got := biliWideCols(500, biliFeedInset(500)); got != 1 {
		t.Fatalf("biliWideCols(500) = %d, want 1", got)
	}
	if got := biliWideCols(1440, biliFeedInset(1440)); got < 4 {
		t.Fatalf("biliWideCols(1440) = %d, want >= 4", got)
	}
	if got := biliWideCols(2560, biliFeedInset(2560)); got < 5 {
		t.Fatalf("biliWideCols(2560) = %d, want >= 5", got)
	}

	var (
		mu         sync.Mutex
		removedAID int64
	)
	rankVideos := make([]bili.Video, 8)
	histItems := make([]bili.HistoryItem, 7)
	wlVideos := make([]bili.Video, 7)
	for i := range rankVideos {
		rankVideos[i] = bili.Video{
			AID: int64(100 + i), BVID: fmt.Sprintf("BV1rk00000%02d", i),
			Title:    fmt.Sprintf("排行紧凑卡%d", i+1),
			Duration: 3 * time.Minute,
			Owner:    bili.Author{Name: fmt.Sprintf("榜单UP%d", i+1)},
			Stat:     bili.Stat{View: 120000},
		}
	}
	for i := range histItems {
		histItems[i] = bili.HistoryItem{
			Video: bili.Video{
				AID: int64(200 + i), BVID: fmt.Sprintf("BV1hs00000%02d", i), CID: int64(2000 + i),
				Title: fmt.Sprintf("历史紧凑卡%d", i+1), Duration: 10 * time.Minute,
				Owner: bili.Author{Name: fmt.Sprintf("历史UP%d", i+1)},
			},
			Progress: 4 * time.Minute,
			Business: "archive",
		}
	}
	for i := range wlVideos {
		wlVideos[i] = bili.Video{
			AID: int64(300 + i), BVID: fmt.Sprintf("BV1wl00000%02d", i), CID: int64(3000 + i),
			Title: fmt.Sprintf("稍后紧凑卡%d", i+1), Duration: 5 * time.Minute,
			Owner: bili.Author{Name: fmt.Sprintf("稍后UP%d", i+1)},
		}
	}

	svc := &stubBiliService{
		loggedIn: true,
		account:  bili.Account{MID: 42, Name: "测试号"},
		rankingFn: func(context.Context, int) ([]bili.Video, error) {
			return rankVideos, nil
		},
		historyFn: func(context.Context, bili.HistoryCursor) (bili.HistoryPage, error) {
			return bili.HistoryPage{Items: histItems}, nil
		},
		watchLaterFn: func(context.Context) ([]bili.Video, error) {
			return wlVideos, nil
		},
		remWatchLaterFn: func(_ context.Context, aid int64) error {
			mu.Lock()
			removedAID = aid
			mu.Unlock()
			return nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.SetSize(2560, 1440)
	tt.Frame()
	waitUntil(t, a, tt, "auth checked", func() bool { return a.bili.authChecked && a.bili.signedIn })

	// 1. 排行榜 at 2560px places 6 cards across row 0 and wraps the 7th to row 1.
	a.biliSelectRoot(biliRootRank)
	waitUntil(t, a, tt, "rank loaded", func() bool { return a.bili.rankList(0).loaded })
	tt.Frame()
	tt.Frame()
	wantCols := biliWideCols(2560, biliFeedInset(2560))
	if wantCols < 5 {
		t.Fatalf("expected >= 5 columns at 2560px, got %d", wantCols)
	}
	first, ok0 := tt.Access("排行紧凑卡1")
	lastInRow, okLast := tt.Access(fmt.Sprintf("排行紧凑卡%d", wantCols))
	nextRow, okNext := tt.Access(fmt.Sprintf("排行紧凑卡%d", wantCols+1))
	if !ok0 || !okLast || !okNext {
		t.Fatalf("rank compact cards missing: first=%v last=%v next=%v", ok0, okLast, okNext)
	}
	if first.Bounds.Y != lastInRow.Bounds.Y {
		t.Fatalf("expected cards 1..%d on same row: #1=%+v #%d=%+v", wantCols, first.Bounds, wantCols, lastInRow.Bounds)
	}
	if nextRow.Bounds.Y <= first.Bounds.Y {
		t.Fatalf("expected card %d wrapped onto row 2: #1=%+v #%d=%+v", wantCols+1, first.Bounds, wantCols+1, nextRow.Bounds)
	}

	// 2. 观看历史 at 2560px shares the same multi-column compact grid and keeps progress text.
	a.biliOpenMineTab(biliMineTabHistory)
	waitUntil(t, a, tt, "history loaded", func() bool { return a.bili.mine.history.loaded })
	tt.Frame()
	tt.Frame()
	h1, okH1 := tt.Access("历史紧凑卡1")
	h5, okH5 := tt.Access("历史紧凑卡5")
	if !okH1 || !okH5 || h1.Bounds.Y != h5.Bounds.Y {
		t.Fatalf("expected >=5 history cards on first row at 2560px: h1=%+v(%v) h5=%+v(%v)", h1.Bounds, okH1, h5.Bounds, okH5)
	}
	if !tt.HasText("看到 04:00") {
		t.Fatalf("expected history progress text shown: %q", tt.Texts())
	}

	// 3. 稍后再看 at 2560px shares the multi-column compact grid; clicking 移除
	// removes the video without opening the player, while clicking a card opens it.
	a.biliOpenMineTab(biliMineTabWatchLater)
	waitUntil(t, a, tt, "watch later loaded", func() bool { return a.bili.mine.watchLaterLoaded })
	tt.Frame()
	tt.Frame()
	w1, okW1 := tt.Access("稍后紧凑卡1")
	w5, okW5 := tt.Access("稍后紧凑卡5")
	if !okW1 || !okW5 || w1.Bounds.Y != w5.Bounds.Y {
		t.Fatalf("expected >=5 watch-later cards on first row at 2560px: w1=%+v(%v) w5=%+v(%v)", w1.Bounds, okW1, w5.Bounds, okW5)
	}
	if err := tt.Click("从稍后再看移除"); err != nil {
		t.Fatalf("click 从稍后再看移除: %v", err)
	}
	waitUntil(t, a, tt, "watch later item removed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return removedAID == 300
	})
	if a.bili.player != nil {
		t.Fatal("clicking 从稍后再看移除 unexpectedly opened the video player")
	}

	if err := tt.Click("稍后紧凑卡2"); err != nil {
		t.Fatalf("click 稍后紧凑卡2: %v", err)
	}
	tt.Frame()
	if a.bili.player == nil || a.bili.player.video.BVID != "BV1wl0000001" {
		t.Fatalf("expected clicking card 2 to open BV1wl0000001, got %+v", a.bili.player)
	}
}
