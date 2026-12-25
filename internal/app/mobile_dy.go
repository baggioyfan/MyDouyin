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
	"douyin/internal/hub"
)

// The phone's 抖音 roots. 推荐 is the one that matters: Douyin's own feed, one
// video to a screen, swiped up, with the counts the client returned written
// down the rail.
//
// The rest of the bar reads 抖音's lists through the same client the desktop
// uses, so a root added here is a fetch and a map, not a page.

var mobDY struct {
	feed  mobList
	pager mobPager

	// 精选, 短剧, 关注 are one list page over four feeds: Douyin's own
	// lists, drawn as the feed is. Each keeps its own state, so going from one
	// to another and back lands where it was.
	picks map[string]*mobPickFeed

	// tab is 精选's tab in hand, a dy.Tabs ID: the desktop's, so both read the
	// same list.
	tab int

	// 直播 is a wall of rooms rather than a list of videos: two covers a row,
	// with the room's own pager kept so leaving and coming back does not
	// restart the walk.
	live     mobList
	liveSC   ui.ScrollState
	livePage dy.Pager[dy.Video]
}

// mobPickFeed is one tagged list of Douyin's: what arrived, where it was left
// scrolled to, and the pager that takes the next page of it.
type mobPickFeed struct {
	list  mobList
	pager mobPager           // where the feed's pages rest
	walk  dy.Pager[dy.Video] // the list's own walk, which counts its pages
	grid  ui.ScrollState     // where the list was left, in the grid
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
		a.mobileDYPicks(c)
	case "follow":
		a.mobileDYFollow(c)
	case "drama":
		a.mobileDYList(c, "drama", "短剧", func() dy.Pager[dy.Video] { return a.c.Picks(mobileDYDramaTab) })
	case "live":
		a.mobileDYLive(c)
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
	case len(items) == 0 && !loaded:
		a.mobileLoading(c, "正在加载推荐…")
		return
	case len(items) == 0:
		// The pages came back, and what they held the feed drops: ads. Say so
		// instead of spinning the loader forever.
		a.mobilePlaceholder(c, "接连几批都是广告带货", "已停止拉取。退出推荐再进来可恢复")
		return
	}
	if idx := a.mobileStreamFeed(c, items, im, &mobDY.pager, &mobFeed{
		list: &mobDY.feed,
		grow: a.mobileFeedGrow(&mobDY.feed, a.mobileDYFeedPage),
	}, nil); more && !loading && cursor != "" && idx >= len(items)-3 {
		mobileFetch(a, &mobDY.feed, cursor, a.mobileDYFeedPage)
	}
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
	// The phone drops Douyin's ads from the recommend feed outright (带货
	// among them): no toggle, as on a phone the feed is all there is. The
	// same scope as the desktop's setting keeps -- an author's page, a search
	// and a video opened by itself show what they are.
	vids = mobileDYDropAds(vids)
	if len(vids) == 0 {
		// The whole batch was ads: stop the growth here rather than pulling
		// again right away.
		return nil, "", false, nil
	}
	return a.mobileDYItems(vids), "next", true, nil
}

// mobileDYDropAds takes Douyin's own ads (is_ads: 千川's 带货 promotions and
// the rest) out of a recommend batch.
func mobileDYDropAds(vids []dy.Video) []dy.Video {
	kept := vids[:0]
	for _, v := range vids {
		if !v.Ad {
			kept = append(kept, v)
		}
	}
	return kept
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
	if idx := a.mobileStreamFeed(c, items, im, &pl.pager, &mobFeed{
		list: &pl.list,
		grow: a.mobileFeedGrow(&pl.list, a.mobileDYListPage(pl, mk)),
	}, nil); more && !loading && cursor != "" && idx >= len(items)-3 {
		mobileFetch(a, &pl.list, cursor, a.mobileDYListPage(pl, mk))
	}
}

// mobileDYPicks is 精选 as the desktop draws it: Douyin's tabs across the top,
// the tab's videos under them as a grid. The tab in hand is the desktop's own
// (mobDY.tab), so the two show the same list, and each tab keeps its page.
func (a *app) mobileDYPicks(c *ui.Context) {
	labels, active := mobileDYTabs()
	a.mobilePillRow(c, "dy-picks", labels, active, func(i int) {
		if dy.Tabs[i].ID == mobDY.tab {
			return
		}
		mobDY.tab = dy.Tabs[i].ID
		a.redraw()
	})
	a.mobileDYGrid(c, "picks:"+strconv.Itoa(mobDY.tab), "精选", func() dy.Pager[dy.Video] {
		return a.c.Picks(mobDY.tab)
	})
}

// mobileDYTabs is 精选's row: the desktop's tabs (dy.Tabs) and the one in
// hand. Empty when Douyin's table is.
func mobileDYTabs() (labels []string, active int) {
	labels = make([]string, len(dy.Tabs))
	for i, t := range dy.Tabs {
		labels[i] = t.Name
		if t.ID == mobDY.tab {
			active = i
		}
	}
	return labels, active
}

// mobileDYGrid is one of Douyin's lists the way the desktop draws it: covers
// in rows, a tap to play. 精选 and 关注 are lists of what is there, not a feed
// of what is next, so a phone keeps their shape too -- the full-screen stream
// read as 推荐 whatever the list held.
func (a *app) mobileDYGrid(c *ui.Context, key, what string, mk func() dy.Pager[dy.Video]) {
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
	if more && !loading && cursor != "" && mobileGridFoot(&pl.grid, mob.h-mobileChromeH()) {
		mobileFetch(a, &pl.list, cursor, a.mobileDYListPage(pl, mk))
	}
	mobileGrid(c, items, im, &pl.grid, mobCovers43)
}

// mobileDYFollow is 关注 the way the desktop draws it: the accounts the
// signed-in user follows across the top, the list's videos under them. Tapping
// an account opens what it posts, which is what the desktop's row does.
func (a *app) mobileDYFollow(c *ui.Context) {
	if a.signedIn {
		// Who is followed changes on the web, on the phone and on the desktop:
		// entered again, the row is read again. The sync gate is what paces it
		// -- a page redrawn every frame asks the client no more than once in
		// its cooldown.
		a.refreshFollows()
		// Who is broadcasting now changes by the minute, and the row marks
		// it; the same gate keeps that one request, not one a frame.
		if a.c != nil {
			a.refreshFollowLive()
			if !a.followLiveSync.busy {
				c.After(max(time.Second, time.Until(a.followLiveSync.at.Add(accountCooldown))))
			}
		}
	}
	a.mobileFollowRow(c)
	a.mobileDYGrid(c, "follow", "关注", func() dy.Pager[dy.Video] { return a.c.FollowFeed() })
}

// mobileFollowRow is 关注's row of accounts: an avatar over its name, scrolling
// sideways. It is the desktop's usersRow at a thumb's size, and it reads the
// same list (a.follows), so an unfollow made on either end leaves the row.
// Accounts broadcasting now stand first and carry 直播中, and their tap opens
// the room rather than the profile -- the desktop's avatar does the same, and
// a follower looking at the row is looking for what is on now.
func (a *app) mobileFollowRow(c *ui.Context) {
	if !a.signedIn {
		return
	}
	im := a.mobileImages()
	visible := func(id string) bool {
		st, changed := a.followState[id]
		return !changed || st > 0 || a.followBusy[id]
	}
	type entry struct {
		user dy.User
		live *dy.Video
	}
	var row []entry
	onRow := make(map[string]bool, len(a.follows))
	for i := range a.followLive {
		v := a.followLive[i]
		if v.Live == nil || v.Live.Ended || v.AuthorID == "" || !visible(v.AuthorID) {
			continue
		}
		row = append(row, entry{user: dy.User{ID: v.AuthorID, Name: v.Author, Avatar: v.Avatar}, live: &a.followLive[i]})
		onRow[v.AuthorID] = true
	}
	for _, u := range a.follows {
		if u.ID == "" || onRow[u.ID] || !visible(u.ID) {
			continue
		}
		row = append(row, entry{user: u})
	}
	if len(row) == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key("mob-follow-users")).Height(mobS(94)).
		Padding(mobS(10), mobS(16), mobS(6), mobS(16)).Gap(mobS(6)).
		AlignItems(ui.Center).Children(func() {
		for _, e := range row {
			e := e
			u, live := e.user, e.live
			ui.Column(c.Key("mob-fu-" + u.ID)).Width(mobS(64)).Gap(mobS(6)).
				AlignItems(ui.Center).OnClick(func() {
				if live != nil {
					a.mobileDYLivePlay(*live)()
					return
				}
				a.mobileUserOpen(u)
			}).
				Children(func() {
					// A ring says the account is there to be opened, and
					// the picture sits inside it as the desktop's does. A
					// broadcaster's plate sits over the bottom of the
					// picture, as the desktop's does: clipped to the rounded
					// square the words would be cut, since the corner is
					// narrower than they are at that height.
					ui.Box(c).Size(mobS(56), mobS(56)).Center().Children(func() {
						ring := ui.Box(c).Size(mobS(54), mobS(54)).Radius(mobS(mobRadGroup)).
							Clip().Background(pal.well).Center()
						if live != nil {
							ring = ring.Border(2, pal.accent)
						}
						ring.Children(func() { mobileCover(c, u.Avatar, im) })
						if live != nil {
							ui.Box(c).Absolute().Left(mobS(3)).Right(mobS(3)).Bottom(0).
								Height(mobS(15)).Radius(mobS(5)).Background(pal.accent).Center().Children(func() {
								ui.Text(c, "直播中").FontSize(mobS(9)).FontWeight(700).
									TextColor(white).SingleLine()
							})
						}
					})
					ui.Text(c, u.Name).FontSize(mobS(11)).TextColor(pal.muted).
						SingleLine().MaxWidth(mobS(62))
				})
		}
	})
}

// mobUser is 关注's row's account page: whose it is, and the videos it posts.
// Like mobHist, it is a package variable -- the phone's own state, out of the
// fields upstream edits.
type mobUserPage struct {
	user dy.User
	list mobList
	grid ui.ScrollState
	walk dy.Pager[dy.Video]
}

var mobUser *mobUserPage

// mobileUserOpen puts an account's videos over the frame, from the top.
func (a *app) mobileUserOpen(u dy.User) {
	if u.ID == "" || a.c == nil {
		return
	}
	if p := mobUser; p != nil && p.user.ID == u.ID {
		return
	}
	p := &mobUserPage{user: u, walk: a.c.Posts(u.ID)}
	mobUser = p
	mobileFetch(a, &p.list, "", a.mobileUserPage)
	a.redraw()
}

// mobileUserPage takes one page of an account's posts.
func (a *app) mobileUserPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	p := mobUser
	if p == nil || p.walk == nil {
		return nil, "", false, fmt.Errorf("没有可看的作者")
	}
	vids, err := p.walk()
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileDYItems(vids), "next", len(vids) > 0, nil
}

// mobileUserView is the page itself: who it is, over the grid of what they
// post, with the back mark floating over both. nil once it has been left.
func (a *app) mobileUserView(c *ui.Context) {
	p := mobUser
	if p == nil {
		return
	}
	im := a.mobileImages()
	loading, errMsg, items, _, more, cursor := p.list.snapshot()
	ui.Column(c.Key("mob-user")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c).Width(mobContentW()).Padding(mobS(54), mobS(18), mobS(12), mobS(18)).
			Gap(mobS(12)).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(mobS(54), mobS(54)).Radius(mobS(mobRadGroup)).Clip().
				Background(pal.well).Center().Children(func() {
				mobileCover(c, p.user.Avatar, im)
			})
			ui.Column(c).Grow(1).Gap(mobS(4)).Children(func() {
				ui.Text(c, p.user.Name).FontSize(mobS(17)).FontWeight(600).
					TextColor(pal.strong).SingleLine()
				line := p.user.Handle
				if line == "" {
					line = "TA 的作品"
				}
				ui.Text(c, line).FontSize(mobS(12)).TextColor(pal.muted).SingleLine()
			})
		})
		switch {
		case errMsg != "":
			a.mobileError(c, errMsg, func() {
				p.list.reset()
				a.redraw()
			})
		case len(items) == 0:
			a.mobileLoading(c, "正在加载 TA 的作品…")
		default:
			if more && !loading && cursor != "" && mobileGridFoot(&p.grid, mob.h-mobileChromeH()) {
				mobileFetch(a, &p.list, cursor, a.mobileUserPage)
			}
			mobileGrid(c, items, im, &p.grid, mobCovers43)
		}
	})
	a.mobileBack(c)
}

// mobileDYListPage takes one page of a list. The pager counts its own pages, so
// it is kept with the list: "" starts the list over, and every later page is the
// next one of that same walk.
func (a *app) mobileDYListPage(pl *mobPickFeed, mk func() dy.Pager[dy.Video]) func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	return func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		if a.c == nil {
			return nil, "", false, fmt.Errorf("抖音客户端未就绪")
		}
		if cursor == "" || pl.walk == nil {
			pl.walk = mk()
		}
		vids, err := pl.walk()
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
		key := v.ID + "-" + strconv.Itoa(i)
		// A follower broadcasting now is on the feed as its room, with no
		// video stream behind it: the tile says 直播 and opens the room, since
		// playing it as a video would answer 没有播放地址 (2026-12-05).
		if v.Live != nil && !v.Live.Ended {
			items = append(items, mobileItem{
				key:          key,
				cover:        cover,
				title:        v.Desc,
				desc:         author,
				badge:        "直播",
				author:       author,
				authorID:     v.AuthorID,
				authorAvatar: v.Avatar,
				owner:        a.mobileDYOwner(v.AuthorID, v.Author, v.Avatar),
				open:         a.mobileDYLivePlay(v),
			})
			continue
		}
		play := a.mobileDYPlayable(key, v)
		items = append(items, mobileItem{
			key:          key,
			cover:        cover,
			title:        v.Desc,
			badge:        badge,
			author:       author,
			authorID:     v.AuthorID,
			authorAvatar: v.Avatar,
			owner:        a.mobileDYOwner(v.AuthorID, v.Author, v.Avatar),
			open:         a.mobileDYPlayTap(key, v),
			play:         play,
			warm:         a.mobileWarmStart(key, play),
		})
	}
	return items
}

// mobileDYOwner is a tap on a video's owner: what they post, over the frame.
// A phone has one screen, so the player is closed on the way -- the owner's
// page is a page, and a video playing under it would be a second one.
func (a *app) mobileDYOwner(id, name, avatar string) func() {
	if id == "" {
		return nil
	}
	return func() {
		a.mobilePlayClose()
		a.mobileUserOpen(dy.User{ID: id, Name: name, Avatar: avatar})
	}
}

// mobileDYPlayTap plays one video of the feed. Douyin's feed plays on the tap
// itself, which is the one thing a phone feed must do.
func (a *app) mobileDYPlayTap(key string, v dy.Video) func() {
	return func() {
		sub := ""
		if v.Duration > 0 {
			sub = mobileClock(v.Duration)
		}
		a.mobilePlayStart(a.mobileDYPlayable(key, v), v.Desc, sub)
	}
}

// mobileDYPlayable resolves a video's stream: the URL the client returned, and
// the headers its CDN wants, which the proxy folds in so the phone's player
// sees a plain URL. Douyin hands back every definition the video comes in, so
// the player can switch gear without leaving the video; 智能 is Douyin's own
// pick, and what the feed plays when nothing is chosen.
func (a *app) mobileDYPlayable(key string, v dy.Video) mobilePlayableFrom {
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
			source:       url,
			opts:         a.videoOptions(v),
			vod:          true,
			title:        v.Desc,
			sub:          sub,
			cover:        cover,
			author:       v.Author,
			authorAvatar: v.Avatar,
			owner:        a.mobileDYOwner(v.AuthorID, v.Author, v.Avatar),
			qualities:    quals,
			quality:      label,
			requal:       func(ctx context.Context, q string) (*mobilePlayable, error) { return at(q) },
			hist:         hub.Item{Source: hub.Douyin, ID: v.ID, Title: v.Desc, Cover: cover},
		}, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) {
		pl, err := at(a.mobileStartQuality())
		if err != nil {
			return nil, err
		}
		// The feed item this came from: the handle to a route its page warmed
		// while it rested. A play started elsewhere (an episode list, a search)
		// carries no key and pays the full cold start.
		pl.key = key
		return pl, nil
	}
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

// mobileDYLive is 直播: the rooms broadcasting now, two covers to a row, who is
// on and how many watch under each -- what Douyin's own phone draws for it.
func (a *app) mobileDYLive(c *ui.Context) {
	if a.c == nil {
		a.mobileError(c, "抖音客户端还没就绪", func() { a.redraw() })
		return
	}
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobDY.live.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobDY.live, "", a.mobileDYLivePage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobDY.live.reset()
			a.redraw()
		})
	case len(items) == 0 && !loading:
		a.mobileLoading(c, "现在没有人在直播，或者没能取到列表")
	case len(items) == 0:
		a.mobileLoading(c, "正在看看谁在直播…")
	default:
		// The wall's next page used to be guessed at in pixels -- a count of
		// pages against a fixed 1400 -- which no real frame matches. The grid's
		// own scroll says where its foot is, as every other grid's does.
		if more && !loading && cursor != "" && mobileGridFoot(&mobDY.liveSC, mob.h-mobileChromeH()) {
			mobileFetch(a, &mobDY.live, cursor, a.mobileDYLivePage)
		}
		mobileGrid(c, items, im, &mobDY.liveSC, mobCovers169)
	}
}

func (a *app) mobileDYLivePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	if a.c == nil {
		return nil, "", false, fmt.Errorf("抖音客户端未就绪")
	}
	if cursor == "" || mobDY.livePage == nil {
		mobDY.livePage = a.c.LiveRooms()
	}
	vids, err := mobDY.livePage()
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileDYLiveItems(vids), "next", len(vids) > 0, nil
}

// mobileDYLiveItems maps the rooms to tiles. An ended room is not on the wall,
// and the list's own entry carries the host and the viewer count.
func (a *app) mobileDYLiveItems(vids []dy.Video) []mobileItem {
	items := make([]mobileItem, 0, len(vids))
	for i := range vids {
		v := vids[i]
		if v.Live == nil || v.Live.Ended {
			continue
		}
		desc := ""
		if v.Author != "" {
			desc = "@" + v.Author
		}
		if v.Live.Viewers != "" {
			if desc != "" {
				desc += " · "
			}
			desc += v.Live.Viewers + " 在看"
		}
		items = append(items, mobileItem{
			key:   "dylive-" + v.ID + "-" + strconv.Itoa(i),
			cover: mobileFirst(v.Poster, v.Cover),
			title: v.Desc,
			desc:  desc,
			badge: "直播",
			open:  a.mobileDYLivePlay(v),
		})
	}
	return items
}

// mobileDYLivePlay opens a room. The wall's entry carries the stream it had
// when the list was fetched; asking the room again is what keeps a wall left
// open from playing an address that has since moved, and what tells an ended
// room from a broken one.
func (a *app) mobileDYLivePlay(v dy.Video) func() {
	return func() {
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			fresh := v
			if rid := mobileDYRoomRef(v); rid != "" && a.c != nil {
				fv, err := a.c.LiveRoom(ctx, rid)
				switch {
				case errors.Is(err, dy.ErrLiveEnded):
					return nil, errors.New("这场直播已经结束")
				case err == nil:
					fresh = fv
				}
			}
			url := mobileDYLiveURL(fresh)
			if url == "" {
				return nil, errors.New("这场直播暂时没有可用的流")
			}
			return &mobilePlayable{
				source:       url,
				opts:         a.liveOptions(),
				vod:          false,
				title:        fresh.Desc,
				sub:          "直播",
				cover:        mobileFirst(fresh.Poster, fresh.Cover),
				author:       fresh.Author,
				authorAvatar: fresh.Avatar,
				owner:        a.mobileDYOwner(fresh.AuthorID, fresh.Author, fresh.Avatar),
				hist:         hub.Item{Source: hub.Douyin, ID: fresh.ID, Title: fresh.Desc, Cover: mobileFirst(fresh.Poster, fresh.Cover), Live: true},
			}, nil
		}, v.Desc, "直播")
	}
}

// mobileDYRoomRef is the room's address on live.douyin.com, which is what
// LiveRoom takes; the numeric id is the fallback when the list had no web id.
func mobileDYRoomRef(v dy.Video) string {
	if v.Live == nil {
		return ""
	}
	return mobileFirst(v.Live.WebRID, v.Live.RoomID)
}

// mobileDYLiveURL picks the stream a room plays through: H.264 first, because
// the phone's own player takes it without being asked about codecs. The same
// order the desktop prefers, minus its fallback chain -- one URL per room here,
// since a phone cannot quietly switch candidates mid-stream.
func mobileDYLiveURL(v dy.Video) string {
	if v.Live == nil {
		return v.PlayURL
	}
	if v.Live.H264HLS != "" {
		return v.Live.H264HLS
	}
	for _, st := range v.Live.Streams {
		if st.H264 && st.URL != "" {
			return st.URL
		}
	}
	if v.Live.HLS != "" {
		return v.Live.HLS
	}
	for _, st := range v.Live.Streams {
		if st.URL != "" {
			return st.URL
		}
	}
	return ""
}

func mobileClock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%d:%02d", int(d/time.Minute), int(d/time.Second)%60)
}
