package app

import (
	"context"
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// The phone's B站 roots. 首页 is the recommendation feed, 热门 the popular
// list, 排行榜 the whole-site board; all three are grids, because B站's own
// phone draws them that way -- two covers a row with the UP and the play count
// under each.
//
// The rest of the bar (动态/番剧/直播/我的) needs a session or a player the
// phone has not got yet, so they say so rather than showing a desktop page.

var mobBili struct {
	home mobList
	pop  mobList
	rank mobList

	homeScroll, popScroll, rankScroll ui.ScrollState
	batch                             int // Recommend's fresh_idx, so the list moves on
}

const mobileBiliRankRID = 0 // 0 is the whole-site board

func (a *app) mobileBiliRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobileBiliList(c, &mobBili.home, &mobBili.homeScroll, "正在加载首页…", a.mobileBiliHomePage)
	case "popular":
		a.mobileBiliList(c, &mobBili.pop, &mobBili.popScroll, "正在加载热门…", a.mobileBiliPopPage)
	case "rank":
		a.mobileBiliList(c, &mobBili.rank, &mobBili.rankScroll, "正在加载排行榜…", a.mobileBiliRankPage)
	default:
		a.mobilePlaceholder(c, "B站 · "+mobileRootLabel(key), "该根页待接（需登录态或播放器）")
	}
}

// mobileBiliList is the shape all three share: fetch, then a grid.
func (a *app) mobileBiliList(c *ui.Context, l *mobList, st *ui.ScrollState, loadingMsg string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := l.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, l, "", fetch)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			l.reset()
			a.redraw()
		})
	case len(items) == 0:
		a.mobileLoading(c, loadingMsg)
	default:
		if more && !loading && st != nil && st.Y > float32(l.pages)*1400 {
			mobileFetch(a, l, cursor, fetch)
		}
		mobileGrid(c, items, im, st)
	}
}

func (a *app) mobileBiliHomePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, fmt.Errorf("B站客户端未就绪")
	}
	vids, err := b.svc.Recommend(ctx, mobBili.batch)
	if err != nil {
		return nil, "", false, err
	}
	mobBili.batch++
	return mobileBiliItems(vids), strconv.Itoa(mobBili.batch), true, nil
}

func (a *app) mobileBiliPopPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, fmt.Errorf("B站客户端未就绪")
	}
	page := 1
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		page = n
	}
	vids, more, err := b.svc.Popular(ctx, page)
	if err != nil {
		return nil, "", false, err
	}
	return mobileBiliItems(vids), strconv.Itoa(page + 1), more, nil
}

func (a *app) mobileBiliRankPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, fmt.Errorf("B站客户端未就绪")
	}
	vids, err := b.svc.Ranking(ctx, mobileBiliRankRID)
	if err != nil {
		return nil, "", false, err
	}
	return mobileBiliItems(vids), "next", false, nil
}

// mobileBiliItems maps B站's videos to the page's tiles: the duration on the
// poster, the UP and the play count under it.
func mobileBiliItems(list []bili.Video) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		v := list[i]
		badge := ""
		if v.Duration > 0 {
			badge = mobileClock(v.Duration)
		}
		desc := v.Owner.Name
		if n := v.Stat.View; n > 0 {
			if desc != "" {
				desc += " · "
			}
			desc += mobileCount(int(n)) + " 播放"
		}
		items = append(items, mobileItem{
			key:   v.BVID + "-" + strconv.Itoa(i),
			cover: v.Cover,
			title: v.Title,
			desc:  desc,
			badge: badge,
		})
	}
	return items
}
