package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/tiktok"
)

// The phone's TikTok roots. 推荐 and 关注 are the two video walls and 直播 is
// the room wall; 我的 is the shared account page (mobile_me.go), so no file
// here draws it.
//
// The pages keep 抖音's shapes -- one video to a screen, two covers to a row --
// because both clients answer with the same dy.Video, and a phone should not be
// able to tell which source it is looking at. What differs is who fetches:
// a.tt, whose calls carry TikTok's own headers and the overseas proxy.

var mobTT struct {
	feed  mobList
	pager mobPager

	// 关注 and 直播 hold their own pager: each counts the pages it has taken,
	// so leaving for another root and coming back must not restart the walk.
	follow      mobList
	followPager mobPager
	followPage  dy.Pager[dy.Video]

	live     mobList
	liveSC   ui.ScrollState
	livePage dy.Pager[dy.Video]
}

func (a *app) mobileTTRoot(c *ui.Context, key string) {
	switch key {
	case "feed":
		a.mobileTTFeed(c)
	case "follow":
		a.mobileTTFollow(c)
	case "live":
		a.mobileTTLive(c)
	default:
		a.mobilePlaceholder(c, "TikTok · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileTTUnavailable is TikTok before its client exists. mode.go builds it on
// the way into the mode, so this is a start-up race rather than a state a page
// sits in -- the tap is the retry.
func (a *app) mobileTTUnavailable(c *ui.Context) {
	a.mobileError(c, "TikTok 客户端还没就绪", func() {
		a.ensureTikTokClient()
		a.redraw()
	})
}

// mobileTTFeed is 推荐: For You, the video's own poster filling the frame
// until playback lands on it.
func (a *app) mobileTTFeed(c *ui.Context) {
	if a.tt == nil {
		a.mobileTTUnavailable(c)
		return
	}
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobTT.feed.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobTT.feed, "", a.mobileTTFeedPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobTT.feed.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载 TikTok 推荐…")
		return
	}
	if idx := a.mobileStreamFeed(c, items, im, &mobTT.pager, &mobFeed{
		list: &mobTT.feed,
		grow: a.mobileFeedGrow(&mobTT.feed, a.mobileTTFeedPage),
	}, nil); more && !loading && cursor != "" && idx >= len(items)-3 {
		mobileFetch(a, &mobTT.feed, cursor, a.mobileTTFeedPage)
	}
}

// mobileTTFeedPage takes one pull of For You. Like 抖音's feed, each call is a
// fresh list rather than a page of one: TikTok's recommend endpoint takes no
// cursor, and the list it answers with is what the wall shows.
func (a *app) mobileTTFeedPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	if a.tt == nil {
		return nil, "", false, fmt.Errorf("TikTok 客户端未就绪")
	}
	vids, err := a.tt.Feed()
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileTTItems(vids), "next", len(vids) > 0, nil
}

// mobileTTFollow is 关注. TikTok answers this endpoint with 400 "login
// required" when there is no session, which reads as a broken page on a phone;
// saying what it is, with the way in, is the honest page.
func (a *app) mobileTTFollow(c *ui.Context) {
	tt := a.tt
	if tt == nil {
		a.mobileTTUnavailable(c)
		return
	}
	if !tt.HasSession() {
		a.mobileTTLogin(c, "关注里是你在 TikTok 上关注的账号发的视频，登录后才有的看。")
		return
	}
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobTT.follow.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobTT.follow, "", a.mobileTTFollowPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobTT.follow.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载关注…")
		return
	}
	if idx := a.mobileStreamFeed(c, items, im, &mobTT.followPager, &mobFeed{
		list: &mobTT.follow,
		grow: a.mobileFeedGrow(&mobTT.follow, a.mobileTTFollowPage),
	}, nil); more && !loading && cursor != "" && idx >= len(items)-3 {
		mobileFetch(a, &mobTT.follow, cursor, a.mobileTTFollowPage)
	}
}

func (a *app) mobileTTFollowPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	if a.tt == nil {
		return nil, "", false, fmt.Errorf("TikTok 客户端未就绪")
	}
	if cursor == "" || mobTT.followPage == nil {
		mobTT.followPage = a.tt.FollowFeed()
	}
	vids, err := mobTT.followPage()
	if err != nil {
		return nil, "", false, err
	}
	// An empty page is the end of the list: the pager says nothing of that, so
	// what it returned is the word.
	return a.mobileTTItems(vids), "next", len(vids) > 0, nil
}

// mobileTTLive is 直播: who is broadcasting now, two covers to a row, the
// viewer count under each. A tap opens the room in the player.
func (a *app) mobileTTLive(c *ui.Context) {
	if a.tt == nil {
		a.mobileTTUnavailable(c)
		return
	}
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobTT.live.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobTT.live, "", a.mobileTTLivePage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobTT.live.reset()
			a.redraw()
		})
	case len(items) == 0 && !loading:
		a.mobileLoading(c, "现在没有人在直播，或者没能取到列表")
	case len(items) == 0:
		a.mobileLoading(c, "正在看看谁在直播…")
	default:
		if more && !loading && mobTT.liveSC.Y > float32(mobTT.live.pages)*1400 {
			mobileFetch(a, &mobTT.live, cursor, a.mobileTTLivePage)
		}
		mobileGrid(c, items, im, &mobTT.liveSC, mobCovers169)
	}
}

func (a *app) mobileTTLivePage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	if a.tt == nil {
		return nil, "", false, fmt.Errorf("TikTok 客户端未就绪")
	}
	if cursor == "" || mobTT.livePage == nil {
		mobTT.livePage = a.tt.LiveRooms()
	}
	vids, err := mobTT.livePage()
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileTTLiveItems(vids), "next", len(vids) > 0, nil
}

// mobileTTItems maps the client's videos to what a feed draws. A room in the
// list has no file to play, so the feed leaves it to 直播. The words a TikTok
// video carries are the feed's title, and where they are not Chinese they get
// the 翻译 toggle -- the desktop's caption keeps the same pair under the
// same words.
func (a *app) mobileTTItems(vids []dy.Video) []mobileItem {
	items := make([]mobileItem, 0, len(vids))
	for i := range vids {
		v := vids[i]
		if v.PlayURL == "" {
			continue
		}
		badge := ""
		if v.Duration > 0 {
			badge = mobileClock(v.Duration)
		}
		ttKey := "tt-" + v.ID + "-" + strconv.Itoa(i)
		play := a.mobileTTPlayable(ttKey, v)
		var trans func()
		if strings.TrimSpace(v.Desc) != "" && !tiktok.IsMostlyChinese(v.Desc) {
			id, words := v.ID, v.Desc
			trans = func() { a.mobileTTTranslate(ttKey, id, words) }
		}
		items = append(items, mobileItem{
			key:    ttKey,
			cover:  mobileTTCover(v),
			title:  v.Desc,
			badge:  badge,
			author: mobileTTHandle(v.Author),
			open:   a.mobileTTTap(ttKey, v),
			play:   play,
			warm:   a.mobileWarmStart(ttKey, play),
			trans:  trans,
		})
	}
	return items
}

// mobileTTTranslate is the feed's 文案翻译: the first tap asks TikTok's
// service for Chinese and shows what came back in place of the words, the
// next trades them back for the original without asking again -- the desktop
// caption's own toggle, one answer kept for the item's life. A word the
// service would not take goes back to the start, so a tap can retry it.
func (a *app) mobileTTTranslate(key, itemID, desc string) {
	w := mobDescWordsAt(key)
	w.mu.Lock()
	switch {
	case w.busy:
		w.mu.Unlock()
		return
	case w.words != "":
		w.show = !w.show
		w.mu.Unlock()
		a.post(func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		})
		return
	}
	w.busy = true
	w.mu.Unlock()

	fn := a.translateText
	if fn == nil && a.tt != nil {
		fn = func(text, target string) (string, error) {
			return a.tt.TranslateDescription(itemID, text, target)
		}
	}
	if fn == nil {
		w.mu.Lock()
		w.busy = false
		w.mu.Unlock()
		return
	}
	go func() {
		words, err := fn(desc, "zh")
		a.post(func() {
			w.mu.Lock()
			w.busy = false
			if err == nil && strings.TrimSpace(words) != "" {
				w.words, w.show = words, true
			}
			w.mu.Unlock()
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
}

// mobileTTLiveItems maps the rooms to tiles: the cover, who is on, and how many
// are watching -- the three things the room wall shows.
func (a *app) mobileTTLiveItems(vids []dy.Video) []mobileItem {
	items := make([]mobileItem, 0, len(vids))
	for i := range vids {
		v := vids[i]
		if v.Live == nil || v.Live.Ended {
			continue
		}
		desc := mobileTTHandle(v.Author)
		if v.Live.Viewers != "" {
			if desc != "" {
				desc += " · "
			}
			desc += v.Live.Viewers + " 在看"
		}
		items = append(items, mobileItem{
			key:   "ttlive-" + v.ID + "-" + strconv.Itoa(i),
			cover: mobileTTCover(v),
			title: v.Desc,
			desc:  desc,
			badge: "直播",
			open:  a.mobileTTLivePlay(v),
		})
	}
	return items
}

// mobileTTTap plays one video of the feed.
func (a *app) mobileTTTap(key string, v dy.Video) func() {
	return func() {
		sub := ""
		if v.Duration > 0 {
			sub = mobileClock(v.Duration)
		}
		a.mobilePlayStart(a.mobileTTPlayable(key, v), v.Desc, sub)
	}
}

// mobileTTPlayable resolves one video's stream. videoOptions is what makes the
// request TikTok's and not Douyin's: it carries the client's own headers and
// the proxy those headers need. TikTok answers with every definition the video
// comes in, so the player can switch gear without leaving the video.
func (a *app) mobileTTPlayable(key string, v dy.Video) mobilePlayableFrom {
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
		label := quality
		if label == "" {
			label = mobileTTAuto
		}
		return &mobilePlayable{
			source:    url,
			opts:      a.videoOptions(v),
			vod:       true,
			title:     v.Desc,
			sub:       sub,
			cover:     mobileTTCover(v),
			qualities: mobileTTQualities(v),
			quality:   label,
			hist:      hub.Item{Source: hub.TikTok, ID: v.ID, Title: v.Desc, Cover: mobileTTCover(v)},
			requal:    func(ctx context.Context, q string) (*mobilePlayable, error) { return at(q) },
		}, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) {
		pl, err := at(a.mobileStartQuality())
		if err != nil {
			return nil, err
		}
		// The feed item this came from: the handle to a route its page warmed
		// while it rested.
		pl.key = key
		return pl, nil
	}
}

// mobileTTAuto is the definition the feed plays when none is picked: TikTok's
// own choice, the file its endpoint calls the play address.
const mobileTTAuto = "自动"

// mobileTTQualities is what the video comes in, 自动 first. One definition means
// nothing to choose, so it says so by returning nothing and the page shows no
// switch.
func mobileTTQualities(v dy.Video) []string {
	out := []string{mobileTTAuto}
	seen := map[string]bool{mobileTTAuto: true}
	for _, q := range v.Qualities {
		name := strings.TrimSpace(q.Name)
		if name == "" || q.URL == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	// 自动 first, then each definition. Fewer than two real definitions means
	// there is nothing to switch between -- 自动 is not one of them -- and a
	// button that cannot move the stream is worse than no button.
	if len(out) < 3 {
		return nil
	}
	return out
}

// mobileTTLivePlay opens a room. The list's entry carries a stream, but it is
// as old as the list: asking for the room again is what keeps a wall left open
// for a few minutes from playing an address that has since moved, and what
// tells an ended room from a broken one.
func (a *app) mobileTTLivePlay(v dy.Video) func() {
	return func() {
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			fresh := v
			if rid := mobileTTRoomRef(v); rid != "" && a.tt != nil {
				fv, err := a.tt.LiveRoom(ctx, rid)
				switch {
				case errors.Is(err, dy.ErrLiveEnded):
					return nil, errors.New("这场直播已经结束")
				case err == nil:
					fresh = fv
				}
			}
			url := mobileTTLiveURL(fresh)
			if url == "" {
				return nil, errors.New("这场直播暂时没有可用的流")
			}
			return &mobilePlayable{
				source: url,
				opts:   a.liveOptions(),
				vod:    false,
				title:  fresh.Desc,
				sub:    "直播",
				cover:  mobileTTCover(fresh),
				hist:   hub.Item{Source: hub.TikTok, ID: fresh.ID, Title: fresh.Desc, Cover: mobileTTCover(fresh), Live: true},
			}, nil
		}, v.Desc, "直播")
	}
}

// mobileTTRoomRef is what LiveRoom takes: TikTok's room endpoint reads a
// uniqueId as readily as a roomId, and the handle survives a room that moved.
func mobileTTRoomRef(v dy.Video) string {
	if v.Live == nil {
		return ""
	}
	return mobileFirst(v.Live.WebRID, v.Live.RoomID)
}

// mobileTTLiveURL picks the stream a room plays through: H.264 first, because
// the phone's own player takes it without asking anything of the codec.
func mobileTTLiveURL(v dy.Video) string {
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

// mobileTTCover is the picture a tile shows before anything plays: the video's
// own poster when the list carried one, else the cropped cover.
func mobileTTCover(v dy.Video) string {
	return mobileFirst(v.Poster, v.Cover)
}

// mobileTTHandle writes an author the way TikTok does: with the @ a handle
// carries, and nothing when the list only had a nickname.
func mobileTTHandle(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, "@") {
		return name
	}
	return "@" + name
}

// mobileTTLogin is a root that needs an account: what it would show, and the
// one tap that opens TikTok's own web login -- the same flow 我的 uses, not a
// second one of the phone's own.
func (a *app) mobileTTLogin(c *ui.Context, what string) {
	ui.Column(c.Key("mob-tt-login")).Grow(1).AlignItems(ui.Center).
		Justify(ui.Center).Gap(mobS(14)).Padding(0, 30).Children(func() {
		ui.Text(c, "还没登录 TikTok").FontSize(mobS(16)).FontWeight(600).TextColor(pal.strong)
		ui.Text(c, what).FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(3).TextAlign(ui.Center)
		ui.Row(c).Padding(mobS(22), mobS(10)).Radius(mobS(11)).Background(pal.accent).
			OnClick(func() {
				a.openTikTokLogin()
				a.redraw()
			}).Children(func() {
			ui.Text(c, "登录").FontSize(mobS(13.5)).FontWeight(600).TextColor(white)
		})
	})
}
