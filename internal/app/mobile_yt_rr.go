package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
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
			open:  a.mobileYTOpen(v),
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
	return a.mobileRRItems(list), strconv.Itoa(page + 1), hp.HasMore, nil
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
	return a.mobileRRItems(p.Items), "next", false, nil
}

// mobileRRItems maps 人人's dramas to the page's tiles: the score on the poster
// and the year and area under the title. A tap asks the drama what it is made
// of, since 人人's lists are dramas rather than episodes.
func (a *app) mobileRRItems(list []rr.Drama) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		d := list[i]
		badge := d.Score
		if badge == "" {
			badge = d.CornerMark
		}
		items = append(items, mobileItem{
			key:   d.ID + "-" + strconv.Itoa(i),
			cover: d.CoverURL,
			title: d.Title,
			desc:  mobileRRDesc(d),
			badge: badge,
			open:  a.mobileRROpen(d),
		})
	}
	return items
}

// mobileRRDesc is the line under a drama: its year and its area.
func mobileRRDesc(d rr.Drama) string {
	desc := d.Year
	if d.Area != "" {
		if desc != "" {
			desc += " · "
		}
		desc += d.Area
	}
	return desc
}

// mobileRROpen is what a tap on a drama does: read its episodes and show them
// as a page of parts, or play it straight away when there is only one.
func (a *app) mobileRROpen(d rr.Drama) func() {
	return func() {
		a.mobilePickOpen(d.Title, mobileRRDesc(d), d.CoverURL, func(ctx context.Context) ([]mobEpRef, error) {
			r := a.ensureRR()
			if r == nil || r.svc == nil {
				return nil, errors.New("人人客户端未就绪")
			}
			detail, err := r.svc.DramaPage(ctx, d.ID, "", false)
			if err != nil {
				return nil, err
			}
			eps := detail.Episodes
			if len(eps) == 0 {
				// A film comes back with its one stream and no list; that
				// stream is the whole thing, so the page holds one part.
				if pb := detail.InitialPlay; pb != nil {
					return []mobEpRef{{label: "播放", play: func() {
						a.mobilePlayStart(a.mobileRRPlayResolved(d, *pb), d.Title, mobileRRDesc(d))
					}}}, nil
				}
				return nil, errors.New("这部剧没有可播放的剧集")
			}
			return mobileSeriesRefs(len(eps), func(i int) { a.mobileRRPlay(d, eps, i) }), nil
		})
	}
}

// mobileRRPlay starts a drama at one of its episodes.
func (a *app) mobileRRPlay(d rr.Drama, eps []rr.Episode, idx int) {
	if idx < 0 || idx >= len(eps) {
		return
	}
	a.mobilePlayStart(a.mobileRRPlayable(d, eps, idx), d.Title, mobileRREpLine(eps[idx], idx))
}

// mobileRREpLine is what the player writes under a drama's title.
func mobileRREpLine(ep rr.Episode, idx int) string {
	line := "第 " + strconv.Itoa(idx+1) + " 集"
	if ep.Title != "" && ep.Title != line {
		line = ep.Title
	}
	return line
}

// mobileRRPlayable resolves one episode. 人人 hands back a plain MP4 URL plus
// the headers its CDN wants; the proxy folds both in, so the phone's player
// reads an ordinary stream.
func (a *app) mobileRRPlayable(d rr.Drama, eps []rr.Episode, idx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		r := a.ensureRR()
		if r == nil || r.svc == nil {
			return nil, errors.New("人人客户端未就绪")
		}
		ep := eps[idx]
		pb, err := r.svc.ResolvePlay(ctx, d.ID, ep.SID, "", false)
		if err != nil {
			return nil, err
		}
		pl, err := a.mobileRRPlayableFrom(r, d, pb, mobileRREpLine(ep, idx))
		if err != nil {
			return nil, err
		}
		pl.eps = mobileSeriesRefs(len(eps), func(i int) { a.mobileRRPlay(d, eps, i) })
		pl.index = idx
		return pl, nil
	}
}

// mobileRRPlayResolved wraps a stream the drama page already returned, so an
// opening tap does not ask again for what it was just given.
func (a *app) mobileRRPlayResolved(d rr.Drama, pb rr.Playback) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		r := a.ensureRR()
		if r == nil || r.svc == nil {
			return nil, errors.New("人人客户端未就绪")
		}
		return a.mobileRRPlayableFrom(r, d, pb, mobileRRDesc(d))
	}
}

// mobileRRPlayableFrom turns a resolved 人人 stream into the player's input,
// with the one refusal 人人 can send: a drama it will not play for this account.
func (a *app) mobileRRPlayableFrom(r *rrApp, d rr.Drama, pb rr.Playback, sub string) (*mobilePlayable, error) {
	if pb.PlayRestricted > 1 {
		return nil, rr.ErrPlayRestricted
	}
	if strings.TrimSpace(pb.URL) == "" {
		return nil, errors.New("未返回可播放的视频地址")
	}
	return &mobilePlayable{
		source: pb.URL,
		opts:   media.StreamOptions{Headers: pb.Headers, Client: r.svc.MediaClient()},
		vod:    true,
		title:  d.Title,
		sub:    sub,
		cover:  d.CoverURL,
	}, nil
}
