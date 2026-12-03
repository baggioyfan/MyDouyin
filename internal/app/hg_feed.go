package app

import (
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// 刷剧 (#47) plays one drama after another, picked at random from 发现's
// channels, as 抖音's feed plays videos: the wheel and ↑/↓ move to another
// drama instead of another episode. h.feed is the dramas shown in order, so
// that ↑ goes back to the one before; h.feed[h.feedIdx] is the one playing.

// hgFeedMinFresh is how many unseen dramas the pool keeps ahead before it
// loads the next page of a channel.
const hgFeedMinFresh = 6

// hgFeedEnsure starts 刷剧 on the drama it was on, or on a random one once
// 发现 has some; it loads them first.
func (a *app) hgFeedEnsure() {
	h := a.hg
	if h.top() != nil {
		return
	}
	if h.feedIdx < len(h.feed) {
		a.hgFeedOpen(h.feed[h.feedIdx])
		return
	}
	if s, ok := a.hgFeedPick(); ok {
		h.feed = append(h.feed, s)
		h.feedIdx = len(h.feed) - 1
		a.hgFeedOpen(s)
	}
}

// hgFeedPick takes a random drama 刷剧 has not shown, preferring those never
// watched, and loads more of 发现 when few are left. Once 发现 has no more,
// dramas shown before come round again.
func (a *app) hgFeedPick() (hg.Series, bool) {
	h := a.hg
	var fresh, watched []hg.Series
	for _, ch := range hgDiscoverChannels {
		for _, s := range h.discoverList(ch).items {
			if h.feedSeen[s.ID] || s.ID == "" || s.IsUpcoming() {
				continue
			}
			if _, ok := hgMergedProgress(h, s.ID); ok {
				watched = append(watched, s)
			} else {
				fresh = append(fresh, s)
			}
		}
	}
	if len(fresh) < hgFeedMinFresh {
		a.hgFeedLoadMore()
	}
	pool := fresh
	if len(pool) == 0 {
		pool = watched
	}
	if len(pool) == 0 {
		if !a.hgFeedLoading() && len(h.feedSeen) > 1 {
			cur := ""
			if h.feedIdx < len(h.feed) {
				cur = h.feed[h.feedIdx].ID
			}
			h.feedSeen = map[string]bool{cur: true}
			return a.hgFeedPick()
		}
		return hg.Series{}, false
	}
	s := pool[rand.IntN(len(pool))]
	h.feedSeen[s.ID] = true
	return s, true
}

// hgFeedLoadMore loads the next page of the first channel that has one.
func (a *app) hgFeedLoadMore() {
	h := a.hg
	for _, ch := range hgDiscoverChannels {
		l := h.discoverList(ch)
		switch {
		case l.loading:
			return
		case l.err.Kind != hg.ErrKindNone:
			continue
		case !l.loaded:
			a.hgLoadDiscover(ch, len(l.items) == 0)
			return
		case l.hasMore:
			a.hgLoadDiscover(ch, false)
			return
		}
	}
}

func (a *app) hgFeedLoading() bool {
	for _, ch := range hgDiscoverChannels {
		if a.hg.discoverList(ch).loading {
			return true
		}
	}
	return false
}

// hgFeedOpen plays s in place of the drama playing.
func (a *app) hgFeedOpen(s hg.Series) {
	h := a.hg
	a.hgStopPlayer()
	h.closeStackPrefetch()
	h.stack = nil
	a.hgOpenPlayer(s, nil, 0)
	h.player.feed = true
}

// hgFeedStep moves 刷剧 to the drama after (delta 1) or before (-1).
func (a *app) hgFeedStep(delta int) {
	h := a.hg
	hp := h.player
	now := time.Now()
	if now.Sub(h.feedNav) < 400*time.Millisecond { // each drama gets a player of its own
		return
	}
	next := h.feedIdx + delta
	if next < 0 {
		a.indicate("已经是第一部了", "")
		return
	}
	if next >= len(h.feed) {
		s, ok := a.hgFeedPick()
		if !ok {
			a.indicate("正在找更多短剧…", "")
			return
		}
		h.feed = append(h.feed, s)
	}
	h.feedNav = now
	to := h.feed[next]
	a.slides++
	a.slide = &slide{n: a.slides, from: hp.coverOf(hp.epIdx), to: to.ID + ":0", dir: delta}
	h.feedIdx = next
	a.hgFeedOpen(to)
}

// hgSwipe is what the wheel and ↑/↓ do over the episode player: another
// episode, or in 刷剧 another drama.
func (a *app) hgSwipe(delta int) {
	if hp := a.hg.player; hp != nil && hp.feed {
		a.hgFeedStep(delta)
		return
	}
	a.hgStepEpisode(delta)
}

// hgFeedView is 刷剧 before a drama plays: 发现 loading, or failing.
func (a *app) hgFeedView(c *ui.Context, h *hgApp) {
	ui.Column(c.Key("hg-feed-wait")).Grow(1).Center().Padding(24).Children(func() {
		for _, ch := range hgDiscoverChannels {
			if l := h.discoverList(ch); l.err.Kind != hg.ErrKindNone && !a.hgFeedLoading() {
				a.hgErrorBanner(c, "hg-feed", l.err, func() { a.hgLoadDiscover(ch, len(l.items) == 0) })
				return
			}
		}
		ui.Text(c, "正在挑短剧…").FontSize(13).TextColor(pal.faint)
	})
}
