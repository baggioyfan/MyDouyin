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
	livepkg "douyin/internal/live"
	"douyin/internal/media"
)

// The phone's MyLive. The desktop's ninth mode is a wall of four panes over a
// pointer; a phone plays one room at a time, so the source keeps the desktop's
// pieces the phone can use -- the shared hub's search across the four
// platforms, the follow store they both write, and the stream resolver the
// cells play through -- and drops the panes. What is left is a search page,
// a follow page, and a room that plays through the same player every other
// phone source uses.
//
// Rooms are anonymous, but the logins that lift huya's and douyu's quality
// caps are not: 我的 opens the same four platforms the desktop's dialog holds,
// each with its own code or page (mobile_live_auth.go, 2026-12-09).
//
// A room is not a video: the timeline records nothing for it, the way the
// phone's douyin and bili live rooms already do.

var mobLive struct {
	disc     mobList // the search run's state, rebuilt per run
	query    string  // the field's text
	input    ui.Handle
	keyword  string           // the submitted keyword
	pform    livepkg.Platform // the pill's platform, "" = all four
	res      []livepkg.SearchRoom
	discSC   ui.ScrollState
	followSC ui.ScrollState

	statuses map[string]livepkg.RoomStatus
	checking bool
	checked  time.Time

	trackEdit bool   // 关注's manage mode: a tap on a row deletes it
	addQuery  string // the paste-a-room field's text
	addInput  ui.Handle
	adding    bool
	msg       string    // the last follow-page feedback
	msgAt     time.Time // shown for a few seconds after it landed

	// The account sheet: which platform's login covers the frame, if one is.
	authOpen bool
	authPlat livepkg.Platform
}

// mobileLivePlatforms is the pill row under the search field, index 0 being
// every platform at once.
var mobileLivePlatforms = []livepkg.Platform{"", livepkg.PlatformHuya, livepkg.PlatformDouyu, livepkg.PlatformBili, livepkg.PlatformDouyin}

// mobileLivePlatformLabels is the pill row's words, index 0 being every
// platform at once.
func mobileLivePlatformLabels() []string {
	out := make([]string, 0, len(mobileLivePlatforms))
	for _, p := range mobileLivePlatforms {
		out = append(out, onOff(p == "", "全部", livePlatformLabel(p)))
	}
	return out
}

// mobileLiveStatusKey is how a follow's status is named, the desktop's own
// keying, so statuses the desktop gathered still read here.
func mobileLiveStatusKey(ch livepkg.Channel) string {
	if ch.ID != "" {
		return ch.ID
	}
	return string(ch.Platform) + ":" + strings.TrimSpace(ch.RoomID)
}

// mobileLiveStreamPick chooses the address a phone plays a room through. The
// phone's player takes HLS natively, so it goes first; FLV is what most of
// huya and douyu hand out, and Android's own demuxer carries it the rest of
// the way. The desktop prefers FLV outright, which a phone does not.
func mobileLiveStreamPick(plan livepkg.StreamPlan) (string, string) {
	if u := strings.TrimSpace(plan.HlsURL); u != "" {
		return u, "HLS"
	}
	if u := strings.TrimSpace(plan.FlvURL); u != "" {
		return u, "FLV"
	}
	if u := strings.TrimSpace(plan.FlvFallbackURL); u != "" {
		return u, "FLV"
	}
	var flv string
	for _, ln := range plan.Lines {
		if !ln.Active || ln.URL == "" {
			continue
		}
		if strings.Contains(strings.ToLower(ln.URL), ".m3u8") {
			return ln.URL, "HLS"
		}
		if flv == "" {
			flv = ln.URL
		}
	}
	if flv != "" {
		return flv, "FLV"
	}
	return "", ""
}

// mobileLiveQualityLabels maps the plan's definitions to the player's
// 清晰度 row: the labels it shows, the one resolved at, and the id behind
// each label so a switch can ask for it again.
func mobileLiveQualityLabels(plan livepkg.StreamPlan) (labels []string, current string, idOf map[string]string) {
	for _, q := range plan.Qualities {
		if q.Locked || q.Label == "" {
			continue
		}
		labels = append(labels, q.Label)
		if idOf == nil {
			idOf = map[string]string{}
		}
		idOf[q.Label] = q.ID
		if q.Active || current == "" {
			current = q.Label
		}
	}
	return labels, current, idOf
}

// mobileLIVERoot is the 直播 source's page dispatcher.
func (a *app) mobileLIVERoot(c *ui.Context, key string) {
	switch key {
	case "discover":
		a.mobileLIVEDiscover(c)
	case "follow":
		a.mobileLIVEFollow(c)
	default:
		a.mobilePlaceholder(c, "直播 · "+key, "这一页还没有手机的样子")
	}
}

// mobileLIVEDiscover is 发现: a search field over the four platforms, a pill
// to narrow one, and the rooms that answered -- who is on, how many watch,
// and a 订阅 that files the room under 关注.
func (a *app) mobileLIVEDiscover(c *ui.Context) {
	loading, errMsg, _, loaded, _, _ := mobLive.disc.snapshot()
	ui.Column(c.Key("mob-live-disc")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c.Key("mob-live-field")).Width(mobContentW()).Height(mobS(40)).
			Padding(0, mobS(16)).Gap(mobS(8)).AlignItems(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0.09)).Children(func() {
			ui.Icon(c, iconSearch).Size(mobS(14), mobS(14)).TextColor(mobDim)
			in := ui.TextInputBase(c.Key("mob-live-query"), &mobLive.query).
				Bind(&mobLive.input).Grow(1).MinWidth(0).
				Placeholder("搜房间、主播，四平台一起搜").FontSize(mobS(13.5)).Label("搜索直播")
			if in.Submitted() {
				a.mobileLIVESearch()
			}
			ui.Box(c.Key("mob-live-go")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.mobileLIVESearch()
			}).Children(func() {
				ui.Text(c, "搜索").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail)
			})
		})
		a.mobilePillRow(c, "mob-live-plat", mobileLivePlatformLabels(), mobileLivePformIndex(), func(i int) {
			if i < len(mobileLivePlatforms) {
				mobLive.pform = mobileLivePlatforms[i]
				if mobLive.keyword != "" {
					a.mobileLIVESearch() // the same words, one platform
				}
			}
			a.redraw()
		})

		switch {
		case errMsg != "":
			a.mobileError(c, errMsg, func() {
				mobLive.disc.reset()
				a.redraw()
			})
		case len(mobLive.res) == 0 && loading:
			a.mobileLoading(c, "正在搜…")
		case len(mobLive.res) == 0 && mobLive.keyword == "":
			a.mobilePlaceholder(c, "搜个直播间", "虎牙、斗鱼、B站、抖音一起搜；喜欢就订阅到关注")
		case len(mobLive.res) == 0 && loaded:
			a.mobileLoading(c, "没有搜到「"+mobLive.keyword+"」的直播间")
		default:
			ui.Scroll(c.Key("mob-live-res")).Grow(1).Padding(0, mobS(16), mobS(20)+mobDockClear(), mobS(16)).
				Gap(mobS(10)).TrackScroll(&mobLive.discSC).Children(func() {
				for i := range mobLive.res {
					a.mobileLIVERow(c, fmt.Sprintf("mob-live-r-%d", i), mobLive.res[i], true)
				}
			})
		}
	})
}

// mobileLIVESearch runs the field's words through the hub, all four platforms
// or the pill's one, off the frame. A run that some platform failed still
// shows what the others answered, the desktop's discover doing the same.
func (a *app) mobileLIVESearch() {
	kw := strings.TrimSpace(mobLive.query)
	if kw == "" {
		return
	}
	if mobLive.disc.busyHeld() {
		return
	}
	mobLive.keyword = kw
	pform := mobLive.pform
	mobileFetchReplacing(a, &mobLive.disc, "", func(ctx context.Context, _ string) ([]mobileItem, string, bool, error) {
		l := a.ensureLive()
		if l == nil || l.hub == nil {
			return nil, "", false, errors.New("直播还没就绪，稍后再试")
		}
		res, err := l.hub.Search(ctx, kw, pform)
		a.post(func() {
			mobLive.res = res
			a.redraw()
		})
		if err != nil && len(res) == 0 {
			return nil, "", false, err
		}
		return nil, "", false, nil
	})
}

// busyHeld is whether a fetch is on the rails right now, read without the
// snapshot's copies: mobileFetchMode refuses a second one anyway, and this is
// only the tap that asks for it.
func (l *mobList) busyHeld() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.loading
}

// mobileLivePformIndex is where the pill's platform sits in the row, 0 when
// it is the every-platform head.
func mobileLivePformIndex() int {
	for i, p := range mobileLivePlatforms {
		if p == mobLive.pform {
			return i
		}
	}
	return 0
}

// mobileLIVEItems maps search answers to grid tiles, the shape the global
// search page takes: a tap plays the room. 发现 draws rows instead, which
// carry the 订阅 a tile cannot.
func (a *app) mobileLIVEItems(res []livepkg.SearchRoom) []mobileItem {
	items := make([]mobileItem, 0, len(res))
	for i := range res {
		rm := res[i]
		if rm.RoomID == "" {
			continue
		}
		p, rid := rm.Platform, rm.RoomID
		items = append(items, mobileItem{
			key:   "live-" + string(p) + "-" + rid + "-" + strconv.Itoa(i),
			cover: rm.Cover,
			title: firstNonEmptyStr(rm.Title, rm.Anchor),
			desc:  strings.TrimSpace(rm.Anchor + " · " + liveOnlineText(rm)),
			badge: livePlatformLabel(p),
			open:  a.mobileLIVEPlay(p, rid, rm.Title, rm.Cover),
		})
	}
	return items
}

// mobileLIVERow is one room on 发现: the cover, who and how many, the platform
// it is on, and the 订阅 beside them. A tap on the room opens it; a tap on
// 订阅 files it -- two siblings, as the desktop's own row has it, so one tap
// never means both.
func (a *app) mobileLIVERow(c *ui.Context, key string, rm livepkg.SearchRoom, subscribe bool) {
	im := a.mobileImages()
	ui.Row(c.Key(key)).Width(mobContentW()-mobS(32)).Height(mobS(76)).
		Radius(mobS(12)).Background(pal.raised).Padding(0, mobS(10)).
		AlignItems(ui.Center).Gap(mobS(10)).Children(func() {
		ui.Row(c.Key(key + "-open")).Grow(1).MinWidth(0).Height(mobS(66)).
			AlignItems(ui.Center).Gap(mobS(10)).OnClick(func() {
			a.mobileLIVEPlay(rm.Platform, rm.RoomID, rm.Title, rm.Cover)()
		}).Children(func() {
			ui.Box(c.Key(key+"-cv")).Size(mobS(118), mobS(66)).Radius(mobS(mobRadBadge)).Clip().
				Background(pal.well).Children(func() {
				mobileCoverArt(c, rm.Cover, firstNonEmptyStr(rm.Title, rm.Anchor), im, mobS(24))
			})
			ui.Column(c.Key(key + "-tx")).Grow(1).Gap(mobS(4)).Children(func() {
				ui.Text(c, firstNonEmptyStr(rm.Title, rm.Anchor)).FontSize(mobS(13.5)).
					FontWeight(600).TextColor(pal.strong).MaxLines(1)
				ui.Text(c, strings.TrimSpace(rm.Anchor+" · "+liveOnlineText(rm))).FontSize(mobS(11.5)).
					TextColor(pal.muted).MaxLines(1)
				ui.Text(c, livePlatformLabel(rm.Platform)).FontSize(mobS(10.5)).FontWeight(600).
					TextColor(pal.faint).MaxLines(1)
			})
		})
		if subscribe {
			ui.Box(c.Key(key+"-sub")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).
				Background(ui.RGBA(255, 255, 255, 0.08)).OnClick(func() {
				a.mobileLIVESubscribe(rm)
			}).Children(func() {
				ui.Text(c, "订阅").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail)
			})
		}
	})
}

// liveOnlineText is a room's audience, the way the desktop's discover shows it.
func liveOnlineText(rm livepkg.SearchRoom) string {
	if rm.OnlineText != "" {
		return rm.OnlineText + " 在看"
	}
	if rm.Online > 0 {
		return strconv.FormatInt(rm.Online, 10) + " 在看"
	}
	return ""
}

// mobileLIVESubscribe files a searched room under 关注, the desktop's
// discover doing the same through its own row.
func (a *app) mobileLIVESubscribe(rm livepkg.SearchRoom) {
	l := a.ensureLive()
	if l == nil || l.follows == nil || !livepkg.IsLivePlatform(rm.Platform) || strings.TrimSpace(rm.RoomID) == "" {
		return
	}
	name := firstNonEmptyStr(rm.Anchor, rm.Title, livePlatformLabel(rm.Platform)+" "+rm.RoomID)
	_, added, err := l.follows.Add(livepkg.Channel{
		Platform: rm.Platform,
		RoomID:   strings.TrimSpace(rm.RoomID),
		Name:     name,
		Group:    "全部",
		URL:      livepkg.CanonicalURL(rm.Platform, rm.RoomID),
	})
	mobLive.msg = onOff(err != nil, "订阅失败："+err.Error(), onOff(added, "已订阅到关注", "关注里已经有了"))
	mobLive.msgAt = time.Now()
	a.redraw()
}

// mobileLIVEFollow is 关注: the rooms this device files, their state checked
// every couple of minutes, a paste-to-add field for a room the search did not
// find, and a 管理 that turns a row's tap into its removal.
func (a *app) mobileLIVEFollow(c *ui.Context) {
	l := a.ensureLive()
	ui.Column(c.Key("mob-live-follow")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c.Key("mob-live-add")).Width(mobContentW()).Height(mobS(40)).
			Padding(0, mobS(16)).Gap(mobS(8)).AlignItems(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0.09)).Children(func() {
			ui.TextInputBase(c.Key("mob-live-add-in"), &mobLive.addQuery).
				Bind(&mobLive.addInput).Grow(1).MinWidth(0).
				Placeholder("粘贴房间链接或房间号，加进关注").FontSize(mobS(13.5)).Label("添加房间")
			doing := mobLive.adding
			ui.Box(c.Key("mob-live-add-go")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				if !doing {
					a.mobileLIVEAdd()
				}
			}).Children(func() {
				ui.Text(c, onOff(doing, "添加中…", "添加")).FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail)
			})
		})
		ui.Row(c.Key("mob-live-follow-head")).Width(mobContentW()).Padding(0, mobS(16)).
			Height(mobS(36)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-live-manage")).Height(mobS(28)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).
				Background(onOff(mobLive.trackEdit, mobRail, ui.RGBA(255, 255, 255, 0.08))).
				OnClick(func() {
					mobLive.trackEdit = !mobLive.trackEdit
					a.redraw()
				}).Children(func() {
				ui.Text(c, onOff(mobLive.trackEdit, "完成", "管理")).FontSize(mobS(12)).FontWeight(600).
					TextColor(onOff(mobLive.trackEdit, mobInk, mobRail))
			})
			ui.Box(c).Grow(1)
			if mobLive.msg != "" && time.Since(mobLive.msgAt) < 4*time.Second {
				ui.Text(c, mobLive.msg).FontSize(mobS(11.5)).TextColor(pal.muted).MaxLines(1)
			}
		})

		if l == nil || l.follows == nil {
			a.mobileError(c, "直播还没就绪，稍后再试", func() { a.redraw() })
			return
		}
		chans := l.follows.List()
		switch {
		case len(chans) == 0:
			a.mobilePlaceholder(c, "关注里还没有房间", "去发现搜一个，或把房间链接粘到上面")
		default:
			a.mobileLIVERefreshStatuses(false)
			ui.Scroll(c.Key("mob-live-follow-list")).Grow(1).Padding(0, mobS(16), mobS(20)+mobDockClear(), mobS(16)).
				Gap(mobS(10)).TrackScroll(&mobLive.followSC).Children(func() {
				for i := range chans {
					a.mobileLIVEFollowRow(c, fmt.Sprintf("mob-live-f-%d", i), chans[i])
				}
			})
		}
	})
}

// mobileLIVEFollowRow is one followed room: the state dot says 在播 or not,
// the title is what the room answered with when it last did. In the manage
// mode a tap deletes the follow, as 追剧's rows delete a record.
func (a *app) mobileLIVEFollowRow(c *ui.Context, key string, ch livepkg.Channel) {
	st, ok := mobLive.statuses[mobileLiveStatusKey(ch)]
	title, anchor := st.Title, st.Anchor
	if !ok || title == "" {
		title, anchor = ch.Name, ""
	}
	on := ok && st.State == livepkg.StateLive
	im := a.mobileImages()
	ui.Row(c.Key(key)).Width(mobContentW()-mobS(32)).Height(mobS(76)).
		Radius(mobS(12)).Background(pal.raised).Padding(0, mobS(10)).
		AlignItems(ui.Center).Gap(mobS(10)).OnClick(func() {
		if mobLive.trackEdit {
			if fl := a.ensureLive(); fl != nil && fl.follows != nil {
				fl.follows.Remove(ch.ID)
				mobLive.msg, mobLive.msgAt = "已取消关注 "+ch.Name, time.Now()
				delete(mobLive.statuses, mobileLiveStatusKey(ch))
			}
			a.redraw()
			return
		}
		a.mobileLIVEPlay(ch.Platform, ch.RoomID, ch.Name, st.Cover)()
	}).Children(func() {
		ui.Box(c.Key(key+"-cv")).Size(mobS(118), mobS(66)).Radius(mobS(mobRadBadge)).Clip().
			Background(pal.well).Children(func() {
			mobileCoverArt(c, st.Cover, title, im, mobS(24))
			if on {
				ui.Box(c.Key(key+"-live")).Absolute().Top(mobS(6)).Left(mobS(6)).
					Height(mobS(18)).Padding(0, mobS(6)).Radius(mobS(4)).
					Background(ui.RGBA(230, 57, 70, 0.92)).
					AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, "直播").FontSize(mobS(10)).FontWeight(600).TextColor(white)
				})
			}
		})
		ui.Column(c.Key(key + "-tx")).Grow(1).Gap(mobS(4)).Children(func() {
			ui.Text(c, ch.Name).FontSize(mobS(13.5)).FontWeight(600).TextColor(pal.strong).MaxLines(1)
			if anchor != "" && title != ch.Name {
				ui.Text(c, title).FontSize(mobS(11.5)).TextColor(pal.muted).MaxLines(1)
			}
			state := onOff(on, "正在直播", onOff(ok, "没在播", "还没查到"))
			ui.Text(c, livePlatformLabel(ch.Platform)+" · "+state).FontSize(mobS(11)).
				TextColor(onOff(on, mobRail, pal.faint)).MaxLines(1)
		})
		if mobLive.trackEdit {
			ui.Box(c.Key(key+"-del")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).
				Background(ui.RGBA(230, 57, 70, 0.18)).Children(func() {
				ui.Text(c, "删除").FontSize(mobS(12.5)).FontWeight(600).TextColor(ui.RGBA(230, 57, 70, 0.95))
			})
		}
	})
}

// mobileLIVEAdd pastes a room in: whatever ResolveInput makes of the field's
// words -- a page link, a short host, a bare id -- lands as a follow.
func (a *app) mobileLIVEAdd() {
	raw := strings.TrimSpace(mobLive.addQuery)
	if raw == "" || mobLive.adding {
		return
	}
	l := a.ensureLive()
	if l == nil || l.hub == nil {
		mobLive.msg, mobLive.msgAt = "直播还没就绪，稍后再试", time.Now()
		return
	}
	mobLive.adding = true
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		in, err := l.hub.ResolveInput(ctx, raw, "")
		a.post(func() {
			mobLive.adding = false
			switch {
			case err != nil:
				mobLive.msg, mobLive.msgAt = "没认出来："+err.Error(), time.Now()
			case l.follows == nil:
				mobLive.msg, mobLive.msgAt = "关注还没就绪", time.Now()
			default:
				name := firstNonEmptyStr(in.SuggestedName, in.RoomID, raw)
				_, added, ferr := l.follows.Add(livepkg.Channel{
					Platform: in.Platform,
					RoomID:   strings.TrimSpace(in.RoomID),
					Name:     name,
					Group:    "全部",
					URL:      livepkg.CanonicalURL(in.Platform, in.RoomID),
				})
				mobLive.msg = onOff(ferr != nil, "添加失败："+ferr.Error(), onOff(added, "已添加到关注", "关注里已经有了"))
				mobLive.msgAt = time.Now()
				if added {
					mobLive.addQuery = ""
					mobLive.checked = time.Time{} // the new room asks for a check
				}
			}
			a.redraw()
		})
	}()
}

// mobileLIVERefreshStatuses asks the hub what the followed rooms are doing,
// on the quiet: at most once every two minutes, and never twice at once.
func (a *app) mobileLIVERefreshStatuses(force bool) {
	if mobLive.checking {
		return
	}
	if !force && !mobLive.checked.IsZero() && time.Since(mobLive.checked) < 2*time.Minute {
		return
	}
	l := a.ensureLive()
	if l == nil || l.hub == nil || l.follows == nil {
		return
	}
	chans := l.follows.List()
	if len(chans) == 0 {
		return
	}
	mobLive.checking = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		m := l.hub.CheckStatuses(ctx, chans)
		a.post(func() {
			mobLive.checking = false
			mobLive.checked = time.Now()
			if len(m) > 0 {
				mobLive.statuses = m
			}
			a.redraw()
		})
	}()
}

// mobileLIVEPlay opens a room in the phone's own player: the hub resolves the
// room to a stream, the pick takes the address a phone can play, and the
// quality row offers what the room answers with.
func (a *app) mobileLIVEPlay(p livepkg.Platform, roomID, fallbackTitle, cover string) func() {
	return func() {
		title := firstNonEmptyStr(strings.TrimSpace(fallbackTitle), livePlatformLabel(p)+" "+roomID)
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			l := a.ensureLive()
			if l == nil || l.hub == nil {
				return nil, errors.New("直播还没就绪，稍后再试")
			}
			// resolve asks the room for its stream, at a definition when one is
			// named; each playable it returns carries the requal that asks the
			// next definition, so the row keeps working after a switch.
			var resolve func(ctx context.Context, qualityID string) (*mobilePlayable, error)
			resolve = func(ctx context.Context, qualityID string) (*mobilePlayable, error) {
				plan, err := l.hub.ResolveStream(ctx, livepkg.StreamRequest{
					Platform: p, RoomID: roomID, QualityID: qualityID,
					AutoHighest: qualityID == "",
				})
				if err != nil {
					return nil, err
				}
				if plan.State == livepkg.StateOffline {
					return nil, errors.New("这场直播已经下播")
				}
				url, proto := mobileLiveStreamPick(plan)
				if url == "" {
					return nil, errors.New("这个房间暂时没有能播的流")
				}
				headers := make(map[string]string, len(plan.Headers)+2)
				for k, v := range plan.Headers {
					headers[k] = v
				}
				if plan.Referer != "" && headers["Referer"] == "" {
					headers["Referer"] = plan.Referer
				}
				if headers["User-Agent"] == "" {
					headers["User-Agent"] = livepkg.DesktopUA
				}
				labels, current, idOf := mobileLiveQualityLabels(plan)
				pl := &mobilePlayable{
					source:    url,
					opts:      media.StreamOptions{Headers: headers},
					vod:       false,
					title:     firstNonEmptyStr(strings.TrimSpace(plan.Title), title),
					sub:       livePlatformLabel(p) + "直播 · " + proto,
					cover:     cover,
					hist:      hub.Item{}, // a room is not on the timeline
					qualities: labels,
					quality:   current,
				}
				if len(labels) > 0 && idOf != nil {
					pl.requal = func(ctx context.Context, quality string) (*mobilePlayable, error) {
						return resolve(ctx, idOf[quality])
					}
				}
				return pl, nil
			}
			return resolve(ctx, "")
		}, title, "直播")
	}
}
