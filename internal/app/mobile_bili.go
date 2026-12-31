package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hub"
	"douyin/internal/media"
)

// The phone's B站 roots. 首页 is the recommendation feed, 热门 the popular
// list, 排行榜 the whole-site board; all three are grids, because B站's own
// phone draws them that way -- two covers a row with the UP and the play count
// under each.
//
// 动态 needs a session, 番剧 narrows the index by its own categories, and 直播
// is the same two-column wall B站's own phone draws.

var mobBili struct {
	home mobList
	pop  mobList
	rank mobList
	dyn  mobList
	pgc  mobList
	live mobList

	homeScroll, popScroll, rankScroll ui.ScrollState
	dynScroll, pgcScroll, liveScroll  ui.ScrollState
	batch                             int // Recommend's fresh_idx, so the list moves on
	pgcType                           int // index into bili.PGCCategories
}

const mobileBiliRankRID = 0 // 0 is the whole-site board

func (a *app) mobileBiliRoot(c *ui.Context, key string) {
	switch key {
	case "home":
		a.mobilePagedGrid(c, &mobBili.home, &mobBili.homeScroll, "正在加载首页…", a.mobileBiliHomePage)
	case "popular":
		a.mobilePagedGrid(c, &mobBili.pop, &mobBili.popScroll, "正在加载热门…", a.mobileBiliPopPage)
	case "rank":
		a.mobilePagedGrid(c, &mobBili.rank, &mobBili.rankScroll, "正在加载排行榜…", a.mobileBiliRankPage)
	case "dynamic":
		a.mobileBiliDynamic(c)
	case "pgc":
		a.mobileBiliPGC(c)
	case "live":
		a.mobilePagedGrid(c, &mobBili.live, &mobBili.liveScroll, "正在看看谁在直播…", a.mobileBiliLivePage)
	default:
		a.mobilePlaceholder(c, "B站 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileBiliDynamic is 动态: the videos the UPs this account follows posted.
// B站 answers nothing without a session, so a phone that is not signed in is
// offered the way in rather than an empty grid.
func (a *app) mobileBiliDynamic(c *ui.Context) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		a.mobileError(c, "B站客户端还没就绪", func() { a.redraw() })
		return
	}
	if !b.svc.LoggedIn() {
		a.mobileNeedLogin(c, "要看动态，先登录 B站", "动态是关注的人发的东西，B站只给登录的账号看。")
		return
	}
	a.mobilePagedGrid(c, &mobBili.dyn, &mobBili.dynScroll, "正在加载动态…", a.mobileBiliDynPage)
}

func (a *app) mobileBiliDynPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, errors.New("B站客户端未就绪")
	}
	p, err := b.svc.DynamicVideos(ctx, bili.DynamicQuery{Offset: cursor})
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileBiliItems(p.Items), p.NextOffset, p.HasMore, nil
}

// mobileBiliPGC is 番剧: the index, narrowed by the categories B站 itself puts
// on the tab -- 番剧/国创/纪录片/电影/电视剧/综艺.
func (a *app) mobileBiliPGC(c *ui.Context) {
	if mobBili.pgcType < 0 || mobBili.pgcType >= len(bili.PGCCategories) {
		mobBili.pgcType = 0
	}
	ui.Column(c.Key("mob-bili-pgc")).Grow(1).Children(func() {
		labels := make([]string, len(bili.PGCCategories))
		for i, cat := range bili.PGCCategories {
			labels[i] = cat.Name
		}
		a.mobilePillRow(c, "bili-pgc", labels, mobBili.pgcType, func(i int) {
			if i == mobBili.pgcType || i >= len(bili.PGCCategories) {
				return
			}
			mobBili.pgcType = i
			mobBili.pgc.reset()
			a.redraw()
		})
		a.mobilePagedGrid(c, &mobBili.pgc, &mobBili.pgcScroll, "正在加载番剧…", a.mobileBiliPGCPage)
	})
}

func (a *app) mobileBiliPGCPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, errors.New("B站客户端未就绪")
	}
	page := 1
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		page = n
	}
	list, more, err := b.svc.PGCIndex(ctx, bili.PGCCategories[mobBili.pgcType].ID, page)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileBiliPGCItems(list), strconv.Itoa(page + 1), more, nil
}

// mobileBiliPGCItems maps the index's seasons to tiles: the badge is what B站
// writes on the poster (集数 or a 完结 mark), the line under it the score.
func (a *app) mobileBiliPGCItems(list []bili.PGCSeason) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		s := list[i]
		desc := s.IndexShow
		if desc == "" {
			desc = s.Areas
		}
		if s.Score != "" {
			if desc != "" {
				desc += " · "
			}
			desc += s.Score + " 分"
		}
		items = append(items, mobileItem{
			key:   "pgc-" + strconv.FormatInt(s.SeasonID, 10) + "-" + strconv.Itoa(i),
			cover: s.Cover,
			title: s.Title,
			desc:  desc,
			badge: s.Badge,
			open:  a.mobileBiliPGCOpen(s),
		})
	}
	return items
}

// mobileBiliPGCOpen shows a season's episodes. The index card usually carries
// none of them, so the page asks for the season itself.
func (a *app) mobileBiliPGCOpen(s bili.PGCSeason) func() {
	return func() {
		sub := s.IndexShow
		if sub == "" {
			sub = s.Areas
		}
		a.mobilePickOpen(s.Title, sub, s.Cover, func(ctx context.Context) ([]mobEpRef, error) {
			b := a.ensureBili()
			if b == nil || b.svc == nil {
				return nil, errors.New("B站客户端未就绪")
			}
			d, err := b.svc.PGCSeasonDetail(ctx, s.SeasonID, 0)
			if err != nil {
				return nil, err
			}
			if len(d.Episodes) == 0 {
				return nil, errors.New("这部还没有可看的集")
			}
			refs := make([]mobEpRef, len(d.Episodes))
			for i := range d.Episodes {
				ep := d.Episodes[i]
				label := ep.Title
				if label == "" {
					label = strconv.Itoa(i + 1)
				}
				refs[i] = mobEpRef{label: label, play: func() {
					a.mobileBiliPGCPlay(s, d.Episodes, i)
				}}
			}
			return refs, nil
		})
	}
}

// mobileBiliPGCPlay plays the season's episode at idx. An episode the season's
// timeline entry was left at picks up the second it stopped on (#302, as 番剧
// do); any other one starts over.
func (a *app) mobileBiliPGCPlay(s bili.PGCSeason, eps []bili.PGCEpisode, idx int) {
	ep := eps[idx]
	after := time.Duration(0)
	if it, ok := a.hub.Get(hub.Bili, biliSeasonID(s.SeasonID)); ok &&
		(it.Episode == idx+1 || it.Ref == ep.EPID) {
		if _, at, ok := biliVideoResume(it); ok {
			after = at
		}
	}
	a.mobilePlayStartAt(a.mobileBiliPGCPlayable(s, eps, ep, idx), s.Title, ep.Title, after)
}

// mobileBiliPGCPlayable resolves one PGC episode. It is the same stream B站
// hands a video, so it goes through the same proxy. The record carries the
// season's own ID, the episode's EPID and its place, the way the desktop's
// player and B站's own history name them, so every end picks up the same spot.
// The whole season rides along as the player's 选集, so the swipe, the arrows
// and 连播 all walk it as B站's own app does.
func (a *app) mobileBiliPGCPlayable(s bili.PGCSeason, eps []bili.PGCEpisode, ep bili.PGCEpisode, idx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		b := a.ensureBili()
		if b == nil || b.svc == nil {
			return nil, errors.New("B站客户端未就绪")
		}
		pb, err := b.svc.PGCPlayURL(ctx, ep.EPID, ep.CID, a.mobileStartQN())
		if err != nil {
			return nil, err
		}
		title := ep.Title
		if title == "" {
			title = s.Title
		}
		pl, err := a.mobileBiliStream(b.svc, pb, title, s.Title, ep.Cover, hub.Item{
			Source: hub.Bili, ID: biliSeasonID(s.SeasonID),
			Ref: ep.EPID, Episode: idx + 1,
			Title: title, Cover: ep.Cover, Duration: ep.Duration,
		})
		if err == nil && pl != nil && len(eps) > 1 {
			pl.eps, pl.index = a.mobileBiliPGCRefs(s, eps), idx
		}
		return pl, err
	}
}

// mobileBiliPGCRefs wires the season's episodes as the player's 选集: a swipe
// up or down plays the episode before or after, named the way the sheet names
// it, so the phone walks a 番剧 like its own app does.
func (a *app) mobileBiliPGCRefs(s bili.PGCSeason, eps []bili.PGCEpisode) []mobEpRef {
	refs := make([]mobEpRef, len(eps))
	for i := range eps {
		e := eps[i]
		label := e.Title
		if label == "" {
			label = strconv.Itoa(i + 1)
		}
		refs[i] = mobEpRef{label: label, play: func() {
			a.mobileBiliPGCPlay(s, eps, i)
		}}
	}
	return refs
}

// mobileBiliLivePage is 直播: B站's recommended rooms, a page at a time.
func (a *app) mobileBiliLivePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	b := a.ensureBili()
	if b == nil || b.svc == nil {
		return nil, "", false, errors.New("B站客户端未就绪")
	}
	page := 1
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		page = n
	}
	rooms, more, err := b.svc.LiveRecommend(ctx, page)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileBiliLiveItems(rooms), strconv.Itoa(page + 1), more, nil
}

// mobileBiliLiveItems maps the rooms to tiles. An offline room is not on the
// wall: it has nothing to show, and tapping it would only fail.
func (a *app) mobileBiliLiveItems(rooms []bili.LiveRoom) []mobileItem {
	items := make([]mobileItem, 0, len(rooms))
	for i := range rooms {
		r := rooms[i]
		if r.LiveStatus == 0 {
			continue
		}
		desc := ""
		if r.UName != "" {
			desc = "@" + r.UName
		}
		if r.Online > 0 {
			if desc != "" {
				desc += " · "
			}
			desc += mobileCount(int(r.Online)) + " 在看"
		}
		items = append(items, mobileItem{
			key:   "blive-" + strconv.FormatInt(r.RoomID, 10) + "-" + strconv.Itoa(i),
			cover: r.Cover,
			title: r.Title,
			desc:  desc,
			badge: mobileFirst(r.AreaName, "直播"),
			open:  a.mobileBiliLivePlay(r),
		})
	}
	return items
}

// mobileBiliLivePlay opens a room. The address is resolved at the tap, not
// when the wall was fetched: B站's live URLs are signed and short-lived.
func (a *app) mobileBiliLivePlay(r bili.LiveRoom) func() {
	return func() {
		var reachOnce sync.Once
		var reachQN int
		// reachOf is the highest definition this room and account really get.
		// playurl lists every tier the room owns in accept_qn, whoever asks, and
		// quietly hands a lower one instead (an account that is not signed in
		// stops at 超清, one without 大会员 at 原画). Asking once for the top tier
		// answers with the ceiling, so the menu offers only what a pick lands on.
		reachOf := func(ctx context.Context, b *biliApp, pb bili.LivePlayback) int {
			reachOnce.Do(func() {
				reachQN = pb.Quality
				top := mobileBiliLiveTopQN(pb)
				if top <= reachQN {
					return
				}
				probe, err := b.svc.LivePlayURL(ctx, r.RoomID, top)
				if err == nil && probe.Quality > 0 {
					reachQN = probe.Quality
				}
				log.Printf("live quality reach: top=%d auto=%d probe=%d err=%v", top, pb.Quality, probe.Quality, err)
			})
			return reachQN
		}
		var at func(ctx context.Context, qn int) (*mobilePlayable, error)
		at = func(ctx context.Context, qn int) (*mobilePlayable, error) {
			b := a.ensureBili()
			if b == nil || b.svc == nil {
				return nil, errors.New("B站客户端未就绪")
			}
			pb, err := b.svc.LivePlayURL(ctx, r.RoomID, qn)
			if err != nil {
				return nil, err
			}
			if len(pb.URLs) == 0 {
				return nil, errors.New("这个直播间暂时没有可用的流")
			}
			reach := reachOf(ctx, b, pb)
			pl := &mobilePlayable{
				source: pb.URLs[0],
				opts:   media.StreamOptions{Headers: pb.MediaHeaders, Client: b.svc.MediaClient()},
				vod:    false,
				title:  mobileFirst(pb.Title, r.Title),
				sub:    "直播 · " + mobileFirst(pb.UName, r.UName),
				cover:  mobileFirst(pb.Face, r.Cover),
				hist: hub.Item{
					Source: hub.Bili, ID: strconv.FormatInt(r.RoomID, 10),
					Title: mobileFirst(pb.Title, r.Title), Cover: mobileFirst(pb.Face, r.Cover), Live: true,
				},
			}
			labels, cur, qnOf := mobileBiliLiveQualityMenu(pb, reach)
			pl.quality = cur
			if len(labels) > 1 {
				pl.qualities = labels
				pl.requal = func(ctx context.Context, label string) (*mobilePlayable, error) {
					want, ok := qnOf[label]
					if !ok {
						return nil, errors.New("没有这一清晰度")
					}
					return at(ctx, want)
				}
			}
			return pl, nil
		}
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) { return at(ctx, 0) }, r.Title, "直播")
	}
}

// mobileBiliLiveQualityMenu is the 清晰度 menu of a live room: the definitions
// playurl offers that this account can actually be given (qn no higher than
// reach, see mobileBiliLivePlay), titled as B站 titles them, and the one
// playing now. A room that offers only one is left without a switch.
func mobileBiliLiveQualityMenu(pb bili.LivePlayback, reach int) (labels []string, cur string, qnOf map[string]int) {
	cur = strings.TrimSpace(pb.QualityLabel)
	qnOf = map[string]int{}
	add := func(qn int, label string) {
		label = strings.TrimSpace(label)
		if qn <= 0 || label == "" {
			return
		}
		if reach > 0 && qn > reach {
			return
		}
		if _, dup := qnOf[label]; dup {
			return
		}
		qnOf[label] = qn
		labels = append(labels, label)
	}
	for _, opt := range pb.AcceptQualities {
		add(opt.QN, opt.Label)
	}
	if cur != "" {
		if _, ok := qnOf[cur]; !ok && (reach <= 0 || pb.Quality <= reach) {
			qnOf[cur] = pb.Quality
			labels = append([]string{cur}, labels...)
		}
	}
	return labels, cur, qnOf
}

// mobileBiliLiveTopQN is the highest tier playurl advertises for a room.
func mobileBiliLiveTopQN(pb bili.LivePlayback) int {
	top := pb.Quality
	for _, opt := range pb.AcceptQualities {
		if opt.QN > top {
			top = opt.QN
		}
	}
	return top
}

// mobilePagedGrid is the shape every paged root shares: fetch, then a grid.
func (a *app) mobilePagedGrid(c *ui.Context, l *mobList, st *ui.ScrollState, loadingMsg string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error), draw ...func(*ui.Context, []mobileItem, *images, *ui.ScrollState)) {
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
		// The next page comes as the foot of the grid comes into view, which
		// is how far the content actually is -- st.MaxY, as the frame laid it
		// out -- rather than a guess at 1400 a page. The guess sat past the
		// bottom of a first page on a tablet, so the grid never asked for a
		// second one: 首页, 热门, 排行榜 and 番剧 all stopped at what they
		// first loaded (2026-12-06).
		if more && !loading && cursor != "" && mobileGridFoot(st, mob.h-mobileChromeH()) {
			mobileFetch(a, l, cursor, fetch)
		}
		// A source may hand its own wall in: the shape of the grid is its
		// business (红果's posters are 3:4, a cover's 4:3), and so is a
		// layout switch over it (#689).
		if len(draw) > 0 && draw[0] != nil {
			draw[0](c, items, im, st)
		} else {
			mobileGrid(c, items, im, st, mobCovers43)
		}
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
	return a.mobileBiliItems(vids), strconv.Itoa(mobBili.batch), true, nil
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
	return a.mobileBiliItems(vids), strconv.Itoa(page + 1), more, nil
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
	return a.mobileBiliItems(vids), "next", false, nil
}

// mobileBiliItems maps B站's videos to the page's tiles: the duration on the
// poster, the UP and the play count under it.
func (a *app) mobileBiliItems(list []bili.Video) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		v := list[i]
		badge := ""
		if v.Duration > 0 {
			badge = mobileClock(v.Duration)
		}
		items = append(items, mobileItem{
			key:   v.BVID + "-" + strconv.Itoa(i),
			cover: v.Cover,
			title: v.Title,
			desc:  mobileBiliDesc(v),
			badge: badge,
			open:  a.mobileBiliOpen(v),
		})
	}
	return items
}

// mobileBiliDesc is the line under a video: the UP and how many saw it.
func mobileBiliDesc(v bili.Video) string {
	desc := v.Owner.Name
	if n := v.Stat.View; n > 0 {
		if desc != "" {
			desc += " · "
		}
		desc += mobileCount(int(n)) + " 播放"
	}
	return desc
}

// mobileBiliOpen is what a tap on a B站 tile does: resolve the video and play
// it. The resolve runs off the frame, so the tap is immediate. A video the
// timeline has a spot for picks up where it was left, part and second (#360).
func (a *app) mobileBiliOpen(v bili.Video) func() {
	return func() {
		if v.BVID != "" && v.CID <= 0 {
			if it, ok := a.hub.Get(hub.Bili, v.BVID); ok {
				if cid, at, ok := biliVideoResume(it); ok && cid > 0 {
					v.CID = cid
					a.mobilePlayStartAt(a.mobileBiliPlayable(v), v.Title, mobileBiliDesc(v), at)
					return
				}
			}
		}
		a.mobilePlayStart(a.mobileBiliPlayable(v), v.Title, mobileBiliDesc(v))
	}
}

// mobileBiliPlayable resolves one B站 video. The client answers with either a
// split DASH pair (a signed-in session) or a single-file durl (a guest); both
// go to the proxy -- DASH through its split-track bridge, durl as a plain URL
// -- so the phone's player only ever reads a loopback stream and never learns
// what B站 is.
func (a *app) mobileBiliPlayable(v bili.Video) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		b := a.ensureBili()
		if b == nil || b.svc == nil {
			return nil, errors.New("B站客户端未就绪")
		}
		cid := v.CID
		var pages []bili.Page
		if cid <= 0 {
			d, err := b.svc.VideoDetail(ctx, v.BVID)
			if err != nil {
				return nil, err
			}
			cid = d.CID
			if cid <= 0 && len(d.Pages) > 0 {
				cid = d.Pages[0].CID
			}
			if len(d.Pages) > 1 {
				pages = d.Pages
			}
		}
		if cid <= 0 {
			return nil, errors.New("这条视频没有可播放的分P")
		}
		return a.mobileBiliPlayer(b.svc, v.BVID, cid, v.Title, mobileBiliDesc(v), v.Cover, hub.Item{
			Source: hub.Bili, ID: v.BVID, Title: v.Title, Cover: v.Cover,
			Ref: cid, // the part, which picks up where it was left (#360)
		}, func(pl *mobilePlayable) {
			// A multi-part video carries its parts as the player's 选集, so the
			// swipe and the arrows walk them the way B站's own player does.
			if len(pages) > 1 {
				pl.eps = a.mobileBiliParts(v, pages)
				for i := range pages {
					if pages[i].CID == cid {
						pl.index = i
						break
					}
				}
			}
		})(ctx)
	}
}

// mobileBiliPlayer resolves one part at a definition and attaches the
// definitions playurl offers beside it: the player's 清晰度 menu, switching
// gear in place through requal. decorate adds what belongs to the video
// rather than the stream (分P as 选集), on the first resolve and on every
// switch alike.
func (a *app) mobileBiliPlayer(svc bili.Service, bvid string, cid int64, title, sub, cover string, hist hub.Item, decorate func(*mobilePlayable)) mobilePlayableFrom {
	var at func(ctx context.Context, qn int) (*mobilePlayable, error)
	at = func(ctx context.Context, qn int) (*mobilePlayable, error) {
		pb, err := svc.PlayURL(ctx, bvid, cid, qn)
		if err != nil {
			return nil, err
		}
		pl, err := a.mobileBiliStream(svc, pb, title, sub, cover, hist)
		if err != nil || pl == nil {
			return pl, err
		}
		labels, cur, qnOf := mobileBiliQualityMenu(pb)
		pl.qualities, pl.quality = labels, cur
		if len(labels) > 1 {
			pl.requal = func(ctx context.Context, label string) (*mobilePlayable, error) {
				want, ok := qnOf[label]
				if !ok {
					return nil, errors.New("没有这一清晰度")
				}
				return at(ctx, want)
			}
		}
		if decorate != nil {
			decorate(pl)
		}
		return pl, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) { return at(ctx, a.mobileStartQN()) }
}

// mobileBiliQualityMenu is the 清晰度 menu of a video: playurl's definitions
// that a phone can play as it is -- the ones asking for a login or 大会员 are
// left out, a phone has nowhere to answer that -- best first, named as B站
// names them, with the playing one among them.
func mobileBiliQualityMenu(pb bili.Playback) (labels []string, cur string, qnOf map[string]int) {
	cur = strings.TrimSpace(pb.QualityLabel)
	if cur == "" && pb.Quality > 0 {
		cur = bili.QualityLabel(pb.Quality)
	}
	qnOf = map[string]int{}
	add := func(qn int, label string) {
		label = strings.TrimSpace(label)
		if label == "" && qn > 0 {
			label = bili.QualityLabel(qn)
		}
		if label == "" {
			return
		}
		if _, dup := qnOf[label]; dup {
			return
		}
		qnOf[label] = qn
		labels = append(labels, label)
	}
	for _, opt := range pb.AcceptQualities {
		if opt.NeedLogin || opt.NeedVIP {
			continue
		}
		add(opt.QN, opt.Label)
	}
	if cur != "" {
		if _, ok := qnOf[cur]; !ok {
			// B站 names the playing definition twice: playurl's short name
			// ("1080P") and the option's own ("高清 1080P"). When the option
			// for that qn is on the menu, keep its name instead of listing the
			// same definition twice.
			for _, opt := range pb.AcceptQualities {
				if opt.QN == pb.Quality && !opt.NeedLogin && !opt.NeedVIP && strings.TrimSpace(opt.Label) != "" {
					if _, dup := qnOf[strings.TrimSpace(opt.Label)]; dup {
						cur = strings.TrimSpace(opt.Label)
						break
					}
				}
			}
		}
		if _, ok := qnOf[cur]; !ok {
			qnOf[cur] = pb.Quality
			labels = append([]string{cur}, labels...)
		}
	}
	return labels, cur, qnOf
}

// mobileBiliParts wires a video's 分P as the player's 选集: a swipe up or down
// plays the part before or after, named what the part calls itself, so the
// phone walks a multi-part video like B站's own player does.
func (a *app) mobileBiliParts(v bili.Video, pages []bili.Page) []mobEpRef {
	refs := make([]mobEpRef, len(pages))
	for i := range pages {
		p := pages[i]
		refs[i] = mobEpRef{label: mobileBiliPartLabel(p, i), play: func() {
			a.mobilePlayStart(a.mobileBiliPartPlayable(v, pages, i), v.Title, mobileBiliPartLabel(p, i))
		}}
	}
	return refs
}

// mobileBiliPartLabel is what the player shows for one 分P: its own name, or
// P1, P2… when the uploader left it nameless.
func mobileBiliPartLabel(p bili.Page, i int) string {
	if t := strings.TrimSpace(p.Part); t != "" {
		return t
	}
	return "P" + strconv.Itoa(i+1)
}

// mobileBiliPartPlayable resolves one 分P of a video, carrying the whole part
// list so the next swipe keeps walking.
func (a *app) mobileBiliPartPlayable(v bili.Video, pages []bili.Page, idx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		if idx < 0 || idx >= len(pages) {
			return nil, errors.New("没有这一分P")
		}
		b := a.ensureBili()
		if b == nil || b.svc == nil {
			return nil, errors.New("B站客户端未就绪")
		}
		p := pages[idx]
		return a.mobileBiliPlayer(b.svc, v.BVID, p.CID, v.Title,
			mobileFirst(mobileBiliPartLabel(p, idx), mobileBiliDesc(v)), v.Cover, hub.Item{
				Source: hub.Bili, ID: v.BVID, Ref: p.CID, Episode: idx + 1,
				Title: v.Title, Cover: v.Cover, Duration: p.Duration,
			}, func(pl *mobilePlayable) {
				if len(pages) > 1 {
					pl.eps, pl.index = a.mobileBiliParts(v, pages), idx
				}
			})(ctx)
	}
}

// mobileBiliStream turns what playurl answers into the page's stream: a split
// DASH pair goes through the proxy's track bridge, a durl as it is. Both a
// video and a PGC episode come back in this shape, so they share the path.
func (a *app) mobileBiliStream(svc bili.Service, pb bili.Playback, title, sub, cover string, hist hub.Item) (*mobilePlayable, error) {
	pl := &mobilePlayable{vod: true, title: title, sub: sub, cover: cover, hist: hist}
	if cand := mobileBiliDASH(pb); cand != nil {
		ds := toMediaDASH(cand)
		ds.Duration = pb.Duration
		if runtime.GOOS == "android" {
			// Android's MediaPlayer has no #EXT-X-MAP (fMP4 HLS) and no split
			// audio renditions: its bridge has to be a single MPEG-TS stream.
			ds.ForceMPEGTS = true
		}
		pl.source = cand.Video.URLs[0]
		pl.opts = media.StreamOptions{
			Headers: pb.MediaHeaders,
			Client:  svc.MediaClient(),
			DASH:    ds,
		}
		return pl, nil
	}
	primary, backups := pb.URL, pb.BackupURLs
	if pb.DurlURL != "" {
		primary, backups = pb.DurlURL, pb.DurlBackupURLs
	}
	urls := biliOrderedMediaURLs(primary, backups)
	if len(urls) == 0 {
		return nil, errors.New("没有可用的播放地址")
	}
	pl.source = urls[0]
	pl.opts = media.StreamOptions{Headers: pb.MediaHeaders, Client: svc.MediaClient()}
	return pl, nil
}

// mobileBiliDASH picks the track to play: playurl's own when it has URLs, else
// the first fallback codec that does -- a phone has no codec menu.
func mobileBiliDASH(pb bili.Playback) *bili.DASHStream {
	if pb.DASH != nil && toMediaDASH(pb.DASH) != nil {
		return pb.DASH
	}
	for _, cand := range pb.FallbackDASH {
		if toMediaDASH(cand) != nil {
			return cand
		}
	}
	return nil
}
