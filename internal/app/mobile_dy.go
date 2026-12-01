package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// The phone's 抖音 roots. 推荐 is the one that matters: Douyin's own feed, one
// video to a screen, swiped up, with the counts the client returned written
// down the rail.
//
// The rest of the bar reads 抖音's lists through the same client the desktop
// uses, so a root added here is a fetch and a map, not a page.

var mobDY struct {
	feed   mobList
	scroll ui.ScrollState

	// 精选, 短剧, 关注 and 朋友 are one list page over four feeds: Douyin's own
	// lists, drawn as the feed is. Each keeps its own state, so going from one
	// to another and back lands where it was.
	picks map[string]*mobPickFeed
}

// mobPickFeed is one tagged list of Douyin's: what arrived, where it was left
// scrolled to, and the pager that takes the next page of it.
type mobPickFeed struct {
	list   mobList
	scroll ui.ScrollState
	pager  dy.Pager[dy.Video]
}

// mobileDYPickFeed is the held state of one list, made on first use.
func mobileDYPickFeed(key string) *mobPickFeed {
	if mobDY.picks == nil {
		mobDY.picks = map[string]*mobPickFeed{}
	}
	p := mobDY.picks[key]
	if p == nil {
		p = &mobPickFeed{}
		mobDY.picks[key] = p
	}
	return p
}

// mobileDYRoot draws the root the bottom bar is on.
func (a *app) mobileDYRoot(c *ui.Context, key string) {
	switch key {
	case "feed":
		a.mobileDYFeed(c)
	case "picks":
		a.mobileDYList(c, "picks", "精选", func() dy.Pager[dy.Video] { return a.c.Picks(0) })
	case "follow":
		a.mobileDYList(c, "follow", "关注", func() dy.Pager[dy.Video] { return a.c.FollowFeed() })
	case "friends":
		a.mobileDYList(c, "friends", "朋友", func() dy.Pager[dy.Video] { return a.c.FriendFeed() })
	case "drama":
		a.mobileDYList(c, "drama", "短剧", func() dy.Pager[dy.Video] { return a.c.Picks(mobileDYDramaTab) })
	default:
		a.mobilePlaceholder(c, "抖音 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileDYDramaTab is 精选's 小剧场, which is the page Douyin itself renders as
// 短剧: the desktop reads it as that tag of the same module feed.
const mobileDYDramaTab = 300214

// mobileDYFeed is 推荐: Douyin's feed, the video's own poster filling the frame
// until playback lands here.
func (a *app) mobileDYFeed(c *ui.Context) {
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobDY.feed.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobDY.feed, "", a.mobileDYFeedPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobDY.feed.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载推荐…")
		return
	}
	if more && !loading && cursor != "" && mobDY.scroll.Y > 0 {
		_, h := mob.w, mob.h-mobileChromeH()
		if int(mobDY.scroll.Y/h) >= len(items)-3 {
			mobileFetch(a, &mobDY.feed, cursor, a.mobileDYFeedPage)
		}
	}
	mobileStreamFeed(c, items, im, &mobDY.scroll)
}

func (a *app) mobileDYFeedPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	if a.c == nil {
		return nil, "", false, fmt.Errorf("抖音客户端未就绪")
	}
	// Feed takes no cursor: each call is a fresh pull of the recommend list.
	vids, err := a.c.Feed()
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileDYItems(vids), "next", true, nil
}

// mobileDYList is 精选, 短剧, 关注 and 朋友: the lists the desktop reads through
// the same client, drawn as the feed is drawn and played on the tap.
func (a *app) mobileDYList(c *ui.Context, key, what string, mk func() dy.Pager[dy.Video]) {
	im := a.mobileImages()
	pl := mobileDYPickFeed(key)
	loading, errMsg, items, loaded, more, cursor := pl.list.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &pl.list, "", a.mobileDYListPage(pl, mk))
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			pl.list.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载"+what+"…")
		return
	}
	if more && !loading && cursor != "" && pl.scroll.Y > 0 {
		_, h := mob.w, mob.h-mobileChromeH()
		if int(pl.scroll.Y/h) >= len(items)-3 {
			mobileFetch(a, &pl.list, cursor, a.mobileDYListPage(pl, mk))
		}
	}
	mobileStreamFeed(c, items, im, &pl.scroll)
}

// mobileDYListPage takes one page of a list. The pager counts its own pages, so
// it is kept with the list: "" starts the list over, and every later page is the
// next one of that same walk.
func (a *app) mobileDYListPage(pl *mobPickFeed, mk func() dy.Pager[dy.Video]) func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	return func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		if a.c == nil {
			return nil, "", false, fmt.Errorf("抖音客户端未就绪")
		}
		if cursor == "" || pl.pager == nil {
			pl.pager = mk()
		}
		vids, err := pl.pager()
		if err != nil {
			return nil, "", false, err
		}
		// An empty page is the end of the list: the pager says nothing of that,
		// so the page it returned is the word.
		return a.mobileDYItems(vids), "next", len(vids) > 0, nil
	}
}

// mobileDYItems maps the client's videos to what a feed draws. A post with no
// stream and no room is a photo or an ad, and the feed has nothing to play.
func (a *app) mobileDYItems(vids []dy.Video) []mobileItem {
	items := make([]mobileItem, 0, len(vids))
	for i := range vids {
		v := vids[i]
		if v.PlayURL == "" && v.Live == nil {
			continue
		}
		cover := v.Poster
		if cover == "" {
			cover = v.Cover
		}
		author := ""
		if v.Author != "" {
			author = "@" + v.Author
		}
		badge := ""
		if v.Duration > 0 {
			badge = mobileClock(v.Duration)
		}
		items = append(items, mobileItem{
			key:      v.ID + "-" + strconv.Itoa(i),
			cover:    cover,
			title:    v.Desc,
			badge:    badge,
			author:   author,
			likes:    v.Likes,
			comments: v.Comments,
			collects: v.Collects,
			shares:   v.Shares,
			open:     a.mobileDYPlayTap(v),
		})
	}
	return items
}

// mobileDYPlayTap plays one video of the feed. Douyin's feed plays on the tap
// itself, which is the one thing a phone feed must do.
func (a *app) mobileDYPlayTap(v dy.Video) func() {
	return func() {
		sub := ""
		if v.Duration > 0 {
			sub = mobileClock(v.Duration)
		}
		a.mobilePlayStart(a.mobileDYPlayable(v), v.Desc, sub)
	}
}

// mobileDYPlayable resolves a video's stream: the URL the client returned, and
// the headers its CDN wants, which the proxy folds in so the phone's player
// sees a plain URL. Douyin hands back every definition the video comes in, so
// the player can switch gear without leaving the video; 智能 is Douyin's own
// pick, and what the feed plays when nothing is chosen.
func (a *app) mobileDYPlayable(v dy.Video) mobilePlayableFrom {
	var at func(quality string) (*mobilePlayable, error)
	at = func(quality string) (*mobilePlayable, error) {
		url := v.PlayURL
		if q := videoQuality(v, quality).URL; q != "" {
			url = q
		}
		if url == "" {
			return nil, errors.New("这条视频没有播放地址")
		}
		sub := ""
		if v.Duration > 0 {
			sub = mobileClock(v.Duration)
		}
		cover := v.Poster
		if cover == "" {
			cover = v.Cover
		}
		label := quality
		if label == "" || label == "智能" {
			label = "智能"
		}
		quals := mobileDYQualities(v)
		return &mobilePlayable{
			source:    url,
			opts:      a.videoOptions(v),
			vod:       true,
			title:     v.Desc,
			sub:       sub,
			cover:     cover,
			qualities: quals,
			quality:   label,
			requal:    func(ctx context.Context, q string) (*mobilePlayable, error) { return at(q) },
		}, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) { return at("") }
}

// mobileDYQualities is the definitions a video comes in as Douyin names them,
// with 智能 first. One definition means nothing to choose, so it says so by
// returning nothing.
func mobileDYQualities(v dy.Video) []string {
	out := []string{"智能"}
	seen := map[string]bool{"智能": true}
	for _, q := range v.Qualities {
		name := strings.TrimSpace(q.Name)
		if name == "" || q.URL == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

func mobileClock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d", int(d/time.Minute), int(d/time.Second)%60)
}
