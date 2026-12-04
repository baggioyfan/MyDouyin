package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/rr"
	"douyin/internal/yt"
)

// The phone's YouTube and 人人 roots. Both draw grids: YouTube's home is a
// column of videos on a phone as it is on the desktop, and 人人's channels are
// shelves of posters.
//
// YouTube's 探索 is a pill row of its topic channels over one grid, 订阅 the
// same feed under a session, 直播 the live topic. 人人's 分类 is a page of
// filter dimensions over its result grid.

var mobYT struct {
	home    mobList
	explore mobList
	subs    mobList
	live    mobList

	homeScroll, exploreScroll, subsScroll, liveScroll ui.ScrollState
	topic                                             int // index into yt.ExploreChannels
}

// mobileYTTopics is what 探索 offers: the topic channels, minus 直播, which has
// a tab of its own in the bar.
var mobileYTTopics = func() []yt.TopicChannel {
	out := make([]yt.TopicChannel, 0, len(yt.ExploreChannels))
	for _, ch := range yt.ExploreChannels {
		if ch.ID == yt.LiveChannelID {
			continue
		}
		out = append(out, ch)
	}
	return out
}()

func (a *app) mobileYTRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobileYTList(c, &mobYT.home, &mobYT.homeScroll, "正在加载首页…", a.mobileYTHomePage)
	case "explore":
		a.mobileYTExplore(c)
	case "subs":
		a.mobileYTSubs(c)
	case "live":
		a.mobileYTList(c, &mobYT.live, &mobYT.liveScroll, "正在看看谁在直播…", a.mobileYTLivePage)
	default:
		a.mobilePlaceholder(c, "YouTube · "+mobileRootLabel(key), "该根页待接（需登录态）")
	}
}

// mobileYTExplore is 探索: one topic's feed at a time, the topics as a pill row.
func (a *app) mobileYTExplore(c *ui.Context) {
	if mobYT.topic < 0 || mobYT.topic >= len(mobileYTTopics) {
		mobYT.topic = 0
	}
	ui.Column(c.Key("mob-yt-explore")).Grow(1).Children(func() {
		labels := make([]string, len(mobileYTTopics))
		for i, ch := range mobileYTTopics {
			labels[i] = ch.Name
		}
		a.mobilePillRow(c, "yt-topics", labels, mobYT.topic, func(i int) {
			if i == mobYT.topic || i >= len(mobileYTTopics) {
				return
			}
			mobYT.topic = i
			mobYT.explore.reset()
			a.redraw()
		})
		a.mobileYTList(c, &mobYT.explore, &mobYT.exploreScroll, "正在加载…", a.mobileYTTopicPage)
	})
}

// mobileYTSubs is 订阅: the channels this account follows. It is behind a
// Google session, which the phone cannot start, so it says where to sign in.
func (a *app) mobileYTSubs(c *ui.Context) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		a.mobileError(c, "YouTube 客户端还没就绪", func() { a.redraw() })
		return
	}
	if !y.svc.HasSession() {
		a.mobilePlaceholder(c, "订阅要登录 YouTube", "YouTube 的登录要过 Google 的账号验证，手机端还没接；在桌面端登录后，这里跟桌面共用同一个账号。")
		return
	}
	a.mobileYTList(c, &mobYT.subs, &mobYT.subsScroll, "正在加载订阅…", a.mobileYTSubsPage)
}

func (a *app) mobileYTTopicPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return nil, "", false, fmt.Errorf("YouTube 客户端未就绪")
	}
	if mobYT.topic < 0 || mobYT.topic >= len(mobileYTTopics) {
		return nil, "", false, fmt.Errorf("没有这个频道")
	}
	p, err := y.svc.TopicFeed(ctx, mobileYTTopics[mobYT.topic].ID, cursor)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileYTItems(p), p.Continuation, p.HasMore, nil
}

func (a *app) mobileYTSubsPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return nil, "", false, fmt.Errorf("YouTube 客户端未就绪")
	}
	p, err := y.svc.Subscriptions(ctx, cursor)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileYTItems(p), p.Continuation, p.HasMore, nil
}

func (a *app) mobileYTLivePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return nil, "", false, fmt.Errorf("YouTube 客户端未就绪")
	}
	p, err := y.svc.TopicFeed(ctx, yt.LiveChannelID, cursor)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileYTItems(p), p.Continuation, p.HasMore, nil
}

// mobileYTItems maps a YouTube feed page to the page's tiles.
func (a *app) mobileYTItems(p yt.FeedPage) []mobileItem {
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
	return items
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
		mobileGrid(c, items, im, st, mobileShapeFor(a.mode))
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
	return a.mobileYTItems(p), p.Continuation, p.HasMore, nil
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

	// 分类: the dimensions 人人 offers, what is picked in each, and the results.
	filtList   mobList
	filtScroll ui.ScrollState
	filtRows   []rr.FilterRow
	filtSel    map[string]string
	filtOn     bool
	filtLoaded bool
	filtErr    string
}

func (a *app) mobileRRRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobileYTList(c, &mobRR.home, &mobRR.homeScroll, "正在加载首页…", a.mobileRRHomePage)
	case "rank":
		a.mobileYTList(c, &mobRR.rank, &mobRR.rankScroll, "正在加载榜单…", a.mobileRRRankPage)
	case "filter":
		a.mobileRRFilter(c)
	default:
		a.mobilePlaceholder(c, "人人 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileRRFilter is 分类: one pill row per dimension 人人 offers, over the
// dramas that match. Picking an option starts the results over.
func (a *app) mobileRRFilter(c *ui.Context) {
	r := a.ensureRR()
	if r == nil || r.svc == nil {
		a.mobileError(c, "人人客户端还没就绪", func() { a.redraw() })
		return
	}
	ui.Column(c.Key("mob-rr-filter")).Grow(1).Children(func() {
		switch {
		case mobRR.filtErr != "" && len(mobRR.filtRows) == 0:
			a.mobileError(c, mobRR.filtErr, func() {
				mobRR.filtErr, mobRR.filtOn = "", false
				a.redraw()
			})
			return
		case !mobRR.filtLoaded:
			a.mobileLoading(c, "正在加载分类…")
			a.mobileRRLoadFilterPanel(r)
			return
		}
		for i := range mobRR.filtRows {
			row := mobRR.filtRows[i]
			if len(row.Options) == 0 {
				continue
			}
			labels := make([]string, len(row.Options))
			active := 0
			for j, opt := range row.Options {
				labels[j] = opt.Name
				if v, ok := mobRR.filtSel[row.Type]; ok && v == opt.Value {
					active = j
				}
			}
			key, typ := "rr-"+row.Type, row.Type
			opts := row.Options
			a.mobileFilterRow(c, key, row.Name, labels, active, func(j int) {
				if j < 0 || j >= len(opts) || mobRR.filtSel[typ] == opts[j].Value {
					return
				}
				mobRR.filtSel[typ] = opts[j].Value
				mobRR.filtList.reset()
				a.redraw()
			})
		}
		a.mobilePagedGrid(c, &mobRR.filtList, &mobRR.filtScroll, "正在加载…", a.mobileRRFilterPage)
	})
}

// mobileRRLoadFilterPanel reads the dimensions once; filtOn keeps a frame that
// is still waiting from asking again.
func (a *app) mobileRRLoadFilterPanel(r *rrApp) {
	if mobRR.filtOn {
		return
	}
	mobRR.filtOn = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rows, err := r.svc.FilterPanel(ctx)
		a.post(func() {
			mobRR.filtOn = false
			if err != nil {
				mobRR.filtErr = err.Error()
				a.redraw()
				return
			}
			mobRR.filtLoaded = true
			mobRR.filtRows = rows
			if mobRR.filtSel == nil {
				mobRR.filtSel = map[string]string{}
			}
			for _, row := range rows {
				if _, ok := mobRR.filtSel[row.Type]; !ok && len(row.Options) > 0 {
					mobRR.filtSel[row.Type] = row.Options[0].Value
				}
			}
			a.redraw()
		})
	}()
}

func (a *app) mobileRRFilterPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	r := a.ensureRR()
	if r == nil || r.svc == nil {
		return nil, "", false, fmt.Errorf("人人客户端未就绪")
	}
	page := 1
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		page = n
	}
	pg, err := r.svc.FilterSearch(ctx, mobileRRFilterQuery(page))
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileRRItems(pg.Items), strconv.Itoa(page + 1), pg.HasMore, nil
}

// mobileRRFilterQuery turns the picked pills into 人人's query, the same way
// the desktop's rrBuildFilterQuery does: the panel names its dimensions, and
// the API takes one field per dimension.
func mobileRRFilterQuery(page int) rr.FilterQuery {
	q := rr.FilterQuery{Page: max(1, page), Rows: rrFilterPageSize}
	for k, v := range mobRR.filtSel {
		if v == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "dramatype", "type":
			q.DramaType = v
		case "area", "region":
			q.Area = v
		case "year":
			q.Year = v
		case "plottype", "plot":
			q.PlotType = v
		case "sort", "order":
			q.Sort = v
		case "contentlabel", "label":
			q.ContentLabel = v
		}
	}
	return q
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
		hist:   hub.Item{Source: hub.Renren, ID: d.ID, Title: d.Title, Cover: d.CoverURL},
	}, nil
}
