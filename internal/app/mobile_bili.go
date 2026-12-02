package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/media"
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
		a.mobilePagedGrid(c, &mobBili.home, &mobBili.homeScroll, "正在加载首页…", a.mobileBiliHomePage)
	case "popular":
		a.mobilePagedGrid(c, &mobBili.pop, &mobBili.popScroll, "正在加载热门…", a.mobileBiliPopPage)
	case "rank":
		a.mobilePagedGrid(c, &mobBili.rank, &mobBili.rankScroll, "正在加载排行榜…", a.mobileBiliRankPage)
	default:
		a.mobilePlaceholder(c, "B站 · "+mobileRootLabel(key), "该根页待接（需登录态或播放器）")
	}
}

// mobilePagedGrid is the shape every paged root shares: fetch, then a grid.
func (a *app) mobilePagedGrid(c *ui.Context, l *mobList, st *ui.ScrollState, loadingMsg string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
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
// it. The resolve runs off the frame, so the tap is immediate.
func (a *app) mobileBiliOpen(v bili.Video) func() {
	return func() {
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
		if cid <= 0 {
			d, err := b.svc.VideoDetail(ctx, v.BVID)
			if err != nil {
				return nil, err
			}
			cid = d.CID
			if cid <= 0 && len(d.Pages) > 0 {
				cid = d.Pages[0].CID
			}
		}
		if cid <= 0 {
			return nil, errors.New("这条视频没有可播放的分P")
		}
		pb, err := b.svc.PlayURL(ctx, v.BVID, cid, 0)
		if err != nil {
			return nil, err
		}
		pl := &mobilePlayable{
			vod:   true,
			title: v.Title,
			sub:   mobileBiliDesc(v),
			cover: v.Cover,
		}
		if cand := mobileBiliDASH(pb); cand != nil {
			ds := toMediaDASH(cand)
			ds.Duration = pb.Duration
			pl.source = cand.Video.URLs[0]
			pl.opts = media.StreamOptions{
				Headers: pb.MediaHeaders,
				Client:  b.svc.MediaClient(),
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
		pl.opts = media.StreamOptions{Headers: pb.MediaHeaders, Client: b.svc.MediaClient()}
		return pl, nil
	}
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
