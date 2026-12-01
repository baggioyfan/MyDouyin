package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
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
}

// mobileDYRoot draws the root the bottom bar is on.
func (a *app) mobileDYRoot(c *ui.Context, key string) {
	switch key {
	case "feed":
		a.mobileDYFeed(c)
	default:
		a.mobilePlaceholder(c, "抖音 · "+mobileRootLabel(key), "该根页待接")
	}
}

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
	items := make([]mobileItem, 0, len(vids))
	for i := range vids {
		v := vids[i]
		if v.PlayURL == "" && v.Live == nil {
			continue // a photo post, or a row the feed keeps for ads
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
		})
	}
	return items, "next", true, nil
}

func mobileClock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d", int(d/time.Minute), int(d/time.Second)%60)
}
