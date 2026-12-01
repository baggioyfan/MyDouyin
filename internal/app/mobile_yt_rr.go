package app

import (
	"context"
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"douyin/internal/rr"
	"douyin/internal/yt"
)

// The phone's YouTube and 人人 roots. Both draw grids: YouTube's home is a
// column of videos on a phone as it is on the desktop, and 人人's channels are
// shelves of posters.
//
// Each keeps one list per root it has a phone page for; a root whose data
// needs a sign-in or a site config the phone has not got says so instead.

var mobYT struct {
	home   mobList
	scroll ui.ScrollState
}

func (a *app) mobileYTRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobileYTList(c, &mobYT.home, &mobYT.scroll, "正在加载首页…", a.mobileYTHomePage)
	default:
		a.mobilePlaceholder(c, "YouTube · "+mobileRootLabel(key), "该根页待接（需登录态）")
	}
}

func (a *app) mobileYTList(c *ui.Context, l *mobList, st *ui.ScrollState, loadingMsg string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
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

func (a *app) mobileYTHomePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return nil, "", false, fmt.Errorf("YouTube 客户端未就绪")
	}
	p, err := y.svc.Home(ctx, cursor)
	if err != nil {
		return nil, "", false, err
	}
	items := make([]mobileItem, 0, len(p.Items))
	for i := range p.Items {
		v := p.Items[i]
		items = append(items, mobileItem{
			key:   v.ID + "-" + strconv.Itoa(i),
			cover: v.Cover,
			title: v.Title,
			desc:  ytSub(v),
			badge: v.DurationText,
		})
	}
	return items, p.Continuation, p.HasMore, nil
}

// ytSub is the line under a video: who posted it and how many saw it, as the
// phone's own app writes it.
func ytSub(v yt.Video) string {
	out := v.Author
	switch {
	case v.ViewText != "" && out != "":
		out += " · " + v.ViewText
	case v.ViewText != "":
		out = v.ViewText
	}
	return out
}

var mobRR struct {
	home mobList
	rank mobList

	homeScroll, rankScroll ui.ScrollState

	flow rr.InfoFlow
	pos  int
}

func (a *app) mobileRRRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobileYTList(c, &mobRR.home, &mobRR.homeScroll, "正在加载首页…", a.mobileRRHomePage)
	case "rank":
		a.mobileYTList(c, &mobRR.rank, &mobRR.rankScroll, "正在加载榜单…", a.mobileRRRankPage)
	default:
		a.mobilePlaceholder(c, "人人 · "+mobileRootLabel(key), "该根页待接")
	}
}

func (a *app) mobileRRHomePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	r := a.ensureRR()
	if r == nil || r.svc == nil {
		return nil, "", false, fmt.Errorf("人人客户端未就绪")
	}
	page := 1
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		page = n
	}
	hp, err := r.svc.HomePage(ctx, "", page)
	if err != nil {
		return nil, "", false, err
	}
	var list []rr.Drama
	for _, s := range hp.Sections {
		list = append(list, s.Items...)
	}
	// The page closes with a 猜你喜欢 shelf whose dramas come from the flow.
	if hp.Flow != nil {
		mobRR.flow = *hp.Flow
	}
	return mobileRRItems(list), strconv.Itoa(page + 1), hp.HasMore, nil
}

func (a *app) mobileRRRankPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	r := a.ensureRR()
	if r == nil || r.svc == nil {
		return nil, "", false, fmt.Errorf("人人客户端未就绪")
	}
	containers, err := r.svc.RankHome(ctx)
	if err != nil {
		return nil, "", false, err
	}
	if len(containers) == 0 {
		return nil, "", false, nil
	}
	top := containers[0]
	p, err := r.svc.RankList(ctx, top.ID, 1, 40)
	if err != nil {
		return nil, "", false, err
	}
	return mobileRRItems(p.Items), "next", false, nil
}

// mobileRRItems maps 人人's dramas to the page's tiles: the score on the poster
// and the year and area under the title.
func mobileRRItems(list []rr.Drama) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		d := list[i]
		badge := d.Score
		if badge == "" {
			badge = d.CornerMark
		}
		desc := d.Year
		if d.Area != "" {
			if desc != "" {
				desc += " · "
			}
			desc += d.Area
		}
		items = append(items, mobileItem{
			key:   d.ID + "-" + strconv.Itoa(i),
			cover: d.CoverURL,
			title: d.Title,
			desc:  desc,
			badge: badge,
		})
	}
	return items
}
