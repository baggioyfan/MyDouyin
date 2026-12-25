package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/tvbox"

	"github.com/egoist/mygo/ui"
)

// TVBox on a phone is four surfaces over one client: 发现 browses a shelf of
// 豆瓣/TMDB titles, 片库 browses one site of the subscription by category, 直播
// draws a live source's channels, 网盘 walks a configured library. Each is
// chips for what narrows it and then a grid, so they share the phone's two
// page shapes with the other six sources rather than growing their own.
//
// The subscription's config, its sites and a site's categories all come from
// the same client the desktop uses; nothing here knows what a MacCMS API is.
var mobTV struct {
	// 片库: the site of the subscription, its categories, and the page.
	siteIdx int
	catID   string
	cats    []tvbox.Category
	catsKey string // the site those categories came from
	catsGen int
	catsOn  bool
	catsErr string
	scroll  ui.ScrollState
	grid    mobList

	// 发现: the shelf, and the page of it.
	discCat    string
	discScroll ui.ScrollState
	disc       mobList

	// 直播: the live source, what it answered with, and the group shown.
	liveSrc    int
	liveKey    string // the source those groups came from
	liveGen    int
	liveOn     bool
	liveLoaded bool
	liveErr    string
	groups     []tvbox.LiveGroup
	groupIdx   int
	liveScroll ui.ScrollState

	// 网盘: the library, where in it, and what that folder held.
	libIdx    int
	path      string
	remote    string // library id and path the held entries belong to
	remGen    int
	remOn     bool
	remErr    string
	remList   []mobileItem
	remScroll ui.ScrollState
}

func (a *app) mobileTVRoot(c *ui.Context, key string) {
	t := a.ensureTV()
	if t.loaded == nil {
		a.tvEnsureActiveLoaded()
	}
	if t.loaded == nil {
		a.mobileTVBoot(c, t)
		return
	}
	switch key {
	case "discover":
		a.mobileTVDiscover(c, t)
	case "vod":
		a.mobileTVVod(c, t)
	case "remote":
		a.mobileTVRemote(c, t)
	case "live":
		a.mobileTVLive(c, t)
	default:
		a.mobilePlaceholder(c, "TVBox · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileTVBoot is what shows until the active subscription is in hand: the
// one-tap built-in pack when there is none at all, the load when there is, and
// what went wrong when it failed.
func (a *app) mobileTVBoot(c *ui.Context, t *tvApp) {
	switch {
	case t.configErr != "":
		a.mobileError(c, t.configErr, func() {
			a.tvRefreshConfig()
			a.redraw()
		})
	case t.configLoading || t.subSubmitting:
		a.mobileLoading(c, "正在载入订阅…")
	case len(t.state.Subscriptions) == 0 && len(t.state.Libraries) == 0:
		a.mobileTVIntro(c)
	default:
		// Saved but neither loading nor loaded: the load never started, which
		// a retry fixes. Building it here would fetch once per frame.
		a.mobileLoading(c, "正在载入订阅…")
	}
}

// mobileTVIntro offers the built-in 11-site pack: on a phone there is no field
// to paste a subscription into, and a phone with no source has nothing to show.
func (a *app) mobileTVIntro(c *ui.Context) {
	ui.Column(c.Key("mob-tv-intro")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(mobS(14)).Padding(0, 34).Children(func() {
		ui.Text(c, "还没有片源").FontSize(mobS(19)).FontWeight(600).TextColor(pal.strong)
		// A sentence this long only wraps if it is given the width the padding
		// leaves: a centred column hands its children the room they ask for, and
		// a text asks for one line.
		ui.Text(c, "接入内置的 11 个免费站源就能直接看；想换订阅，在桌面端的 MyTV 里添加。").
			FontSize(mobS(12)).TextColor(pal.muted).MaxLines(4).TextAlign(ui.Center).
			Width(mobContentW() - 68)
		ui.Row(c).Padding(mobS(24), mobS(11)).Radius(mobS(10)).Background(pal.accent).OnClick(func() {
			a.tvUseBuiltinCineFlow()
			a.redraw()
		}).Children(func() {
			ui.Text(c, "接入内置片源").FontSize(mobS(13.5)).TextColor(white)
		})
	})
}

// --- 片库 ---

func (a *app) mobileTVVod(c *ui.Context, t *tvApp) {
	sites := t.sites()
	if len(sites) == 0 {
		a.mobilePlaceholder(c, "这个订阅没有可用的站源", "换一个订阅，或在桌面版的 MyTV 里添加片源")
		return
	}
	if mobTV.siteIdx < 0 || mobTV.siteIdx >= len(sites) {
		mobTV.siteIdx = 0
	}
	site := sites[mobTV.siteIdx]

	if len(sites) > 1 {
		names := make([]string, len(sites))
		for i, s := range sites {
			names[i] = tvFirst(s.Name, s.Key)
		}
		a.mobilePillRow(c, "sites", names, mobTV.siteIdx, func(i int) {
			if i == mobTV.siteIdx || i >= len(sites) {
				return
			}
			mobTV.siteIdx, mobTV.catID = i, ""
			mobTV.cats, mobTV.catsKey, mobTV.catsErr, mobTV.catsOn = nil, "", "", false
			mobTV.grid.reset()
			a.redraw()
		})
	}

	if mobTV.catsKey != site.Key && !mobTV.catsOn {
		a.mobileTVLoadCats(t, site)
	}

	// 推荐 heads the row: it is the site's home, which is what a visitor sees
	// before they pick anything. A site's own 全部 is left out of what
	// follows -- the row opens on 推荐, which already stands for not picking,
	// and 人人's 分类 rows carry no such option either, so a chip that
	// repeats the row's start is one the phone does not keep.
	labels, ids := mobileTVCatChips(mobTV.cats)
	active := 0
	for i, id := range ids {
		if id == mobTV.catID {
			active = i
		}
	}
	a.mobilePillRow(c, "cats", labels, active, func(i int) {
		if i >= len(ids) || ids[i] == mobTV.catID {
			return
		}
		mobTV.catID = ids[i]
		mobTV.grid.reset()
		a.redraw()
	})

	if mobTV.catsErr != "" && len(mobTV.cats) == 0 {
		a.mobileError(c, mobTV.catsErr, func() {
			mobTV.catsKey = ""
			a.redraw()
		})
		return
	}
	a.mobilePagedGrid(c, &mobTV.grid, &mobTV.scroll, "正在载入…", a.mobileTVVodPage(t, site, mobTV.catID))
}

// mobileTVCatChips is what the 片库 row offers: 推荐 first, then the site's
// categories, its 全部 left out -- 推荐 already stands for not picking, and
// 人人's 分类 rows carry no such option either, so a chip that repeats the
// row's start is one the phone does not keep.
func mobileTVCatChips(cats []tvbox.Category) ([]string, []string) {
	labels, ids := []string{"推荐"}, []string{""}
	for _, cat := range cats {
		if strings.TrimSpace(cat.Name) == "全部" {
			continue
		}
		labels, ids = append(labels, cat.Name), append(ids, cat.ID)
	}
	return labels, ids
}

// mobileTVLoadCats fetches one site's categories, which the 片库 row offers
// above its grid. The site key is recorded before the call, so a failing site
// is asked once rather than on every frame.
func (a *app) mobileTVLoadCats(t *tvApp, site tvbox.Site) {
	if t.svc == nil {
		return
	}
	mobTV.catsKey, mobTV.catsOn, mobTV.catsErr = site.Key, true, ""
	mobTV.catsGen++
	gen := mobTV.catsGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		home, err := t.svc.Home(ctx, site)
		a.post(func() {
			if mobTV.catsGen != gen {
				return
			}
			mobTV.catsOn = false
			if err != nil {
				mobTV.catsErr = err.Error()
				a.redraw()
				return
			}
			if home != nil {
				mobTV.cats = home.Categories
			}
			a.redraw()
		})
	}()
}

// mobileTVVodPage is one page of a site: its home for 推荐, else a category.
func (a *app) mobileTVVodPage(t *tvApp, site tvbox.Site, catID string) func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	return func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		if t.svc == nil {
			return nil, "", false, errors.New("片源客户端未就绪")
		}
		if catID == "" {
			home, err := t.svc.Home(ctx, site)
			if err != nil {
				return nil, "", false, err
			}
			if home == nil {
				return nil, "", false, nil
			}
			return a.mobileTVVodItems(t, site, home.Items), "", false, nil
		}
		page := 1
		if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
			page = n
		}
		pr, err := t.svc.Category(ctx, site, catID, page, nil)
		if err != nil {
			return nil, "", false, err
		}
		if pr == nil {
			return nil, "", false, nil
		}
		next := ""
		if pr.HasMore {
			next = strconv.Itoa(page + 1)
		}
		return a.mobileTVVodItems(t, site, pr.Items), next, pr.HasMore, nil
	}
}

// mobileTVVodItems maps a site's titles to tiles: the year and the note the
// site puts on the poster, the leading actors under it.
func (a *app) mobileTVVodItems(t *tvApp, site tvbox.Site, list []tvbox.Vod) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		v := list[i]
		if v.ID == "" {
			continue
		}
		items = append(items, mobileItem{
			key:   "tv-" + site.Key + "-" + v.ID,
			cover: v.CoverURL,
			title: tvFirst(v.Title, "未命名"),
			desc:  mobileTVJoin(v.Year, v.TypeName, v.Actor),
			badge: v.Remarks,
			open:  a.mobileTVOpenVod(t, site, v),
		})
	}
	return items
}

func (a *app) mobileTVOpenVod(t *tvApp, site tvbox.Site, v tvbox.Vod) func() {
	return func() {
		// routeIdx -1: the detail answers with the routes and the client picks
		// one, the way the desktop's player does -- not blind route 0, which a
		// site can fill with a dead or parse-only line.
		a.mobilePlayStart(a.mobileTVPlayableVod(t, site, v, -1, 0), v.Title, mobileTVJoin(v.TypeName, v.Year))
	}
}

// --- 片源：one title on several sites ---

// mobileTVPlayHits plays one title found on several sites, starting from the
// copy a caller asked for or, with start -1, from the desktop's own pick. The
// other copies ride along as the player's 片源, and a copy that will not
// resolve hands the resolve to the next one, so a tap plays something rather
// than asking which something first.
func (a *app) mobileTVPlayHits(t *tvApp, title string, hits []tvbox.Vod, start int) {
	pick := start
	if pick < 0 || pick >= len(hits) {
		pick = mobileTVPickHit(t, hits)
	}
	if title == "" {
		title = tvFirst(hits[pick].Title, "播放")
	}
	a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
		return a.mobileTVResolveHits(ctx, t, title, hits, pick)
	}, title, "")
}

// mobileTVPickHit is the desktop's rule, copied: the copy watched before,
// else the fastest site the one-tap probe measured, else the first.
func mobileTVPickHit(t *tvApp, hits []tvbox.Vod) int {
	pick := -1
	if t.store != nil {
		for i, v := range hits {
			if _, ok := t.store.LookupHistory(v.SiteKey, v.ID); ok {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		pick = max(0, t.fastestProbe(hits))
	}
	return pick
}

// mobileTVResolveHits resolves one copy of the title and, when it will not,
// walks the rest in turn -- the fallback the desktop's player does on a dead
// stream, done at resolve time where a phone's play starts. The copy that
// answered carries the other sites as its 片源 row.
func (a *app) mobileTVResolveHits(ctx context.Context, t *tvApp, title string, hits []tvbox.Vod, start int) (*mobilePlayable, error) {
	if t == nil || t.svc == nil {
		return nil, errors.New("片源客户端未就绪")
	}
	n := len(hits)
	if start < 0 || start >= n {
		start = 0
	}
	var lastErr error
	for off := 0; off < n; off++ {
		i := (start + off) % n
		v := hits[i]
		site, ok := t.site(v.SiteKey)
		if !ok {
			lastErr = fmt.Errorf("片源「%s」已不在订阅里", tvFirst(v.SiteName, v.SiteKey))
			continue
		}
		pl, err := a.mobileTVResolveVod(ctx, t, site, v, -1, 0)
		if err != nil {
			lastErr = err
			continue
		}
		// The second line names the site too: a title on five sites is five
		// streams that all say 第 3 集, and the site is what tells them apart.
		pl.sub = mobileTVJoin(pl.sub, tvFirst(site.Name, site.Key))
		pl.sites = a.mobileTVHitSites(t, title, hits, i)
		if n > 1 {
			next := (i + 1) % n
			pl.altNext = func() { a.mobileTVPlayHits(t, title, hits, next) }
		}
		return pl, nil
	}
	if lastErr == nil {
		lastErr = errors.New("这些片源都没给出可播放的地址")
	}
	return nil, lastErr
}

// mobileTVHitSites is the 片源 row: the same title's other copies, one tap
// away at the same episode, the copy playing now marked. A site listed twice
// keeps the remark it printed on its poster to tell its two entries apart,
// which is what the desktop's row writes too.
func (a *app) mobileTVHitSites(t *tvApp, title string, hits []tvbox.Vod, cur int) []mobLineRef {
	if len(hits) < 2 {
		return nil
	}
	counts := make(map[string]int, len(hits))
	for _, v := range hits {
		counts[v.SiteKey]++
	}
	seen := make(map[string]int, len(hits))
	refs := make([]mobLineRef, len(hits))
	for i, v := range hits {
		idx := i
		label := tvFirst(v.SiteName, v.SiteKey)
		if counts[v.SiteKey] > 1 {
			seen[v.SiteKey]++
			suffix := strings.TrimSpace(v.Remarks)
			if suffix == "" || len([]rune(suffix)) > 8 {
				suffix = strconv.Itoa(seen[v.SiteKey])
			}
			label += " · " + suffix
		}
		refs[i] = mobLineRef{label: label, cur: i == cur, play: func() {
			a.mobilePlayLineSwitch(func(ctx context.Context) (*mobilePlayable, error) {
				return a.mobileTVResolveHits(ctx, t, title, hits, idx)
			}, title, "")
		}}
	}
	return refs
}

// --- 发现 ---

func (a *app) mobileTVDiscover(c *ui.Context, t *tvApp) {
	cine := t.cine()
	if cine == nil {
		a.mobilePlaceholder(c, "这个客户端没有发现页", "")
		return
	}
	if cats := tvbox.DiscoverCategories(); len(cats) > 0 {
		if mobTV.discCat == "" {
			mobTV.discCat = cats[0].ID
		}
		labels, ids := make([]string, len(cats)), make([]string, len(cats))
		active := 0
		for i, cat := range cats {
			labels[i], ids[i] = cat.Name, cat.ID
			if cat.ID == mobTV.discCat {
				active = i
			}
		}
		a.mobilePillRow(c, "disc", labels, active, func(i int) {
			if i >= len(ids) || ids[i] == mobTV.discCat {
				return
			}
			mobTV.discCat = ids[i]
			mobTV.disc.reset()
			a.redraw()
		})
	}
	a.mobilePagedGrid(c, &mobTV.disc, &mobTV.discScroll, "正在载入片单…", func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		page := 1
		if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
			page = n
		}
		list, more, err := cine.Discover(ctx, mobTV.discCat, page, t.state.TMDBKey)
		if err != nil {
			return nil, "", false, err
		}
		items := make([]mobileItem, 0, len(list))
		for i, it := range list {
			items = append(items, mobileItem{
				key:   fmt.Sprintf("tv-d-%d-%d", page, i),
				cover: it.CoverURL,
				title: it.Title,
				desc:  mobileTVJoin(it.Year, it.Area, strings.Join(it.Genres, "/")),
				badge: it.Score,
				open:  a.mobileTVOpenDiscover(t, it),
			})
		}
		next := ""
		if more {
			next = strconv.Itoa(page + 1)
		}
		return items, next, more, nil
	})
}

// mobileTVOpenDiscover searches the subscription for a shelf title and plays
// the first site that has it: a poster stands for a title, not a file.
func (a *app) mobileTVOpenDiscover(t *tvApp, it tvbox.DiscoverItem) func() {
	return func() {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			return
		}
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			for _, site := range t.searchSites(6) {
				pr, err := t.svc.Search(ctx, site, title, 1)
				if err != nil || pr == nil || len(pr.Items) == 0 {
					continue
				}
				return a.mobileTVResolveVod(ctx, t, site, pr.Items[0], -1, 0)
			}
			return nil, errors.New("订阅里的片源都没搜到「" + title + "」")
		}, title, mobileTVJoin(it.Year, it.Area))
	}
}

// --- 直播 ---

func (a *app) mobileTVLive(c *ui.Context, t *tvApp) {
	lives := t.loaded.Lives
	if len(lives) == 0 {
		a.mobilePlaceholder(c, "这个订阅没有直播源", "在桌面版的 MyTV 里添加一个 M3U / TXT 直播地址")
		return
	}
	if mobTV.liveSrc < 0 || mobTV.liveSrc >= len(lives) {
		mobTV.liveSrc = 0
	}
	if len(lives) > 1 {
		labels := make([]string, len(lives))
		for i, src := range lives {
			labels[i] = tvFirst(src.Name, fmt.Sprintf("直播源 %d", i+1))
		}
		a.mobilePillRow(c, "lives", labels, mobTV.liveSrc, func(i int) {
			if i == mobTV.liveSrc || i >= len(lives) {
				return
			}
			mobTV.liveSrc, mobTV.groups, mobTV.liveOn, mobTV.liveErr = i, nil, false, ""
			mobTV.liveKey, mobTV.liveLoaded, mobTV.groupIdx = "", false, 0
			a.redraw()
		})
	}
	if key := mobileTVLiveKey(lives[mobTV.liveSrc]); !mobTV.liveOn && mobTV.liveErr == "" && mobTV.liveKey != key {
		a.mobileTVLoadLive(t, lives[mobTV.liveSrc])
	}
	switch {
	case mobTV.liveErr != "":
		a.mobileError(c, mobTV.liveErr, func() {
			mobTV.liveErr = ""
			mobTV.liveOn = false
			a.redraw()
		})
		return
	case len(mobTV.groups) == 0:
		if mobTV.liveLoaded {
			a.mobilePlaceholder(c, "这个直播源没有频道", "换一个直播源，或在桌面版换一份节目单")
		} else {
			a.mobileLoading(c, "正在载入直播频道…")
		}
		return
	}

	groups := mobTV.groups
	if mobTV.groupIdx < 0 || mobTV.groupIdx >= len(groups) {
		mobTV.groupIdx = 0
	}
	if len(groups) > 1 {
		labels := make([]string, len(groups))
		for i, g := range groups {
			labels[i] = tvFirst(g.Name, fmt.Sprintf("分组 %d", i+1))
		}
		a.mobilePillRow(c, "groups", labels, mobTV.groupIdx, func(i int) {
			if i == mobTV.groupIdx || i >= len(groups) {
				return
			}
			mobTV.groupIdx = i
			a.redraw()
		})
	}
	g := groups[mobTV.groupIdx]
	src := lives[mobTV.liveSrc]
	items := make([]mobileItem, 0, len(g.Channels))
	for i, ch := range g.Channels {
		items = append(items, mobileItem{
			key:   fmt.Sprintf("tv-ch-%d-%d", mobTV.groupIdx, i),
			cover: ch.Logo,
			title: tvFirst(ch.Name, fmt.Sprintf("频道 %d", i+1)),
			desc:  tvFirst(ch.Group, g.Name),
			open:  a.mobileTVOpenChannel(src, g, ch),
		})
	}
	if len(items) == 0 {
		a.mobilePlaceholder(c, "这个分组没有频道", "")
		return
	}
	mobileGrid(c, items, a.mobileImages(), &mobTV.liveScroll, mobCovers169)
}

// mobileTVLiveKey names a live source, so a page remembers which one it holds.
func mobileTVLiveKey(src tvbox.LiveSource) string {
	return tvFirst(src.Name, "") + "|" + src.URL
}

func (a *app) mobileTVLoadLive(t *tvApp, src tvbox.LiveSource) {
	if t.svc == nil {
		return
	}
	mobTV.liveOn, mobTV.liveErr, mobTV.liveLoaded = true, "", false
	mobTV.liveKey = mobileTVLiveKey(src)
	mobTV.liveGen++
	gen := mobTV.liveGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		groups, err := t.svc.LoadLive(ctx, src)
		a.post(func() {
			if mobTV.liveGen != gen {
				return
			}
			mobTV.liveOn, mobTV.liveLoaded = false, true
			if err != nil {
				mobTV.liveErr = err.Error()
				a.redraw()
				return
			}
			mobTV.groups = groups
			a.redraw()
		})
	}()
}

// mobileTVOpenChannel plays a channel's first line, and offers its other lines
// as 选集 when it has more than one: a source lists a channel once per line, and
// the first one is not always the one that answers.
func (a *app) mobileTVOpenChannel(src tvbox.LiveSource, g tvbox.LiveGroup, ch tvbox.LiveChannel) func() {
	return func() {
		sub := tvFirst(g.Name, src.Name)
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			pl, err := mobileTVChannelPlayable(ch, 0, sub)
			if err != nil {
				return nil, err
			}
			if n := len(mobileTVLines(ch.URLs)); n > 1 {
				pl.eps, pl.index = a.mobileTVLineRefs(ch, sub), 0
			}
			return pl, nil
		}, ch.Name, sub)
	}
}

// mobileTVLineRefs is the 选集 sheet of a live channel: one entry per line.
func (a *app) mobileTVLineRefs(ch tvbox.LiveChannel, sub string) []mobEpRef {
	n := len(mobileTVLines(ch.URLs))
	refs := make([]mobEpRef, n)
	for i := 0; i < n; i++ {
		line := i
		refs[i] = mobEpRef{label: "线路" + strconv.Itoa(line+1), play: func() {
			a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
				pl, err := mobileTVChannelPlayable(ch, line, sub)
				if err != nil {
					return nil, err
				}
				pl.eps, pl.index = a.mobileTVLineRefs(ch, sub), line
				return pl, nil
			}, ch.Name, sub)
		}}
	}
	return refs
}

// mobileTVChannelPlayable is one line of a channel. Live has no definitions to
// switch, so the lines are kept as episodes: the sheet lists them, and picking
// one reopens the stream at that line.
func mobileTVChannelPlayable(ch tvbox.LiveChannel, line int, sub string) (*mobilePlayable, error) {
	lines := mobileTVLines(ch.URLs)
	if len(lines) == 0 {
		return nil, errors.New("这个频道没有可用的流")
	}
	if line < 0 || line >= len(lines) {
		line = 0
	}
	url := ch.URLs[lines[line]]
	pl := &mobilePlayable{
		source: url,
		opts:   media.StreamOptions{Headers: ch.Headers},
		title:  ch.Name,
		sub:    sub,
		cover:  ch.Logo,
	}
	return pl, nil
}

// mobileTVLines are the lines a channel really has: a source that leaves a
// blank in its list has not offered one there.
func mobileTVLines(urls []string) []int {
	var out []int
	for i, u := range urls {
		if strings.TrimSpace(u) != "" {
			out = append(out, i)
		}
	}
	return out
}

// --- 网盘 ---

func (a *app) mobileTVRemote(c *ui.Context, t *tvApp) {
	libs := t.state.Libraries
	if len(libs) == 0 {
		a.mobilePlaceholder(c, "还没有网盘库", "在桌面版的 MyTV 里添加 Alist / WebDAV 库后，这里就能浏览")
		return
	}
	if mobTV.libIdx < 0 || mobTV.libIdx >= len(libs) {
		mobTV.libIdx = 0
	}
	lib := libs[mobTV.libIdx]
	if len(libs) > 1 {
		labels := make([]string, len(libs))
		for i, l := range libs {
			labels[i] = tvFirst(l.Name, l.ID)
		}
		a.mobilePillRow(c, "libs", labels, mobTV.libIdx, func(i int) {
			if i == mobTV.libIdx || i >= len(libs) {
				return
			}
			mobTV.libIdx, mobTV.path, mobTV.remote = i, "", ""
			mobTV.remList = nil
			a.redraw()
		})
	}
	if key := lib.ID + "|" + mobTV.path; mobTV.remote != key && !mobTV.remOn {
		a.mobileTVBrowse(t, lib)
	}
	switch {
	case mobTV.remErr != "":
		a.mobileError(c, mobTV.remErr, func() {
			mobTV.remote = ""
			a.redraw()
		})
		return
	case len(mobTV.remList) == 0:
		a.mobileLoading(c, "正在读取目录…")
		return
	}
	mobileGrid(c, mobTV.remList, a.mobileImages(), &mobTV.remScroll, mobCovers34)
}

func (a *app) mobileTVBrowse(t *tvApp, lib tvbox.RemoteLibrary) {
	cine := t.cine()
	if cine == nil {
		mobTV.remErr = "这个客户端不支持网盘"
		return
	}
	mobTV.remote, mobTV.remOn, mobTV.remErr = lib.ID+"|"+mobTV.path, true, ""
	mobTV.remGen++
	gen := mobTV.remGen
	path := mobTV.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		entries, err := cine.BrowseRemote(ctx, lib, path)
		a.post(func() {
			if mobTV.remGen != gen {
				return
			}
			mobTV.remOn = false
			if err != nil {
				mobTV.remErr = err.Error()
				a.redraw()
				return
			}
			mobTV.remList = a.mobileTVRemoteItems(t, lib, entries)
			a.redraw()
		})
	}()
}

func (a *app) mobileTVRemoteItems(t *tvApp, lib tvbox.RemoteLibrary, entries []tvbox.RemoteEntry) []mobileItem {
	items := make([]mobileItem, 0, len(entries))
	for _, e := range entries {
		e := e
		if e.IsDir {
			items = append(items, mobileItem{
				key:   "tv-dir-" + e.Path,
				cover: e.CoverURL,
				title: e.Name,
				desc:  "文件夹",
				badge: "目录",
				open: func() {
					mobTV.path = e.Path
					mobTV.remote = ""
					mobTV.remList = nil
					a.redraw()
				},
			})
			continue
		}
		items = append(items, mobileItem{
			key:   "tv-file-" + e.Path,
			cover: e.CoverURL,
			title: e.Name,
			desc:  mobileTVSize(e.Size),
			open:  a.mobileTVOpenRemote(t, lib, e),
		})
	}
	return items
}

func (a *app) mobileTVOpenRemote(t *tvApp, lib tvbox.RemoteLibrary, e tvbox.RemoteEntry) func() {
	return func() {
		a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
			cine := t.cine()
			if cine == nil {
				return nil, errors.New("这个客户端不支持网盘")
			}
			res, err := cine.PlayRemote(ctx, lib, e.Path)
			if err != nil {
				return nil, err
			}
			if res == nil || strings.TrimSpace(res.URL) == "" {
				if res != nil && res.NeedExternalHint != "" {
					return nil, errors.New(res.NeedExternalHint)
				}
				return nil, errors.New("这个文件没有给出播放地址")
			}
			return &mobilePlayable{
				source: res.URL,
				opts:   media.StreamOptions{Headers: res.Headers},
				vod:    true,
				title:  e.Name,
				sub:    tvFirst(lib.Name, lib.ID),
				cover:  e.CoverURL,
			}, nil
		}, e.Name, tvFirst(lib.Name, lib.ID))
	}
}

// --- 播放 ---

func (a *app) mobileTVPlayableVod(t *tvApp, site tvbox.Site, v tvbox.Vod, routeIdx, epIdx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		return a.mobileTVResolveVod(ctx, t, site, v, routeIdx, epIdx)
	}
}

// mobileTVResolveVod asks a site for one title's detail and then resolves an
// episode of it, which is what a poster stands for. routeIdx -1 is the
// desktop's pick: the route it remembered for this title, else the first
// direct m3u8 one, else the first route that answered with episodes.
func (a *app) mobileTVResolveVod(ctx context.Context, t *tvApp, site tvbox.Site, v tvbox.Vod, routeIdx, epIdx int) (*mobilePlayable, error) {
	if t == nil || t.svc == nil {
		return nil, errors.New("片源客户端未就绪")
	}
	d, err := t.svc.Detail(ctx, site, v.ID)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errors.New("这个片源没有给出详情")
	}
	if routeIdx < 0 {
		routeIdx = tvbox.PickDefaultRoute(d.Routes, "")
	}
	return a.mobileTVResolveEp(ctx, t, site, d, v, routeIdx, epIdx)
}

// mobileTVResolveEp plays one episode of a detail already in hand. The first
// line and the first episode are what a tap on a poster opens; the sheet then
// re-enters here per episode, so the detail is asked for once.
func (a *app) mobileTVResolveEp(ctx context.Context, t *tvApp, site tvbox.Site, d *tvbox.VodDetail, orig tvbox.Vod, routeIdx, epIdx int) (*mobilePlayable, error) {
	if routeIdx < 0 || routeIdx >= len(d.Routes) {
		return nil, errors.New("这部片没有可播放的线路")
	}
	route := d.Routes[routeIdx]
	if epIdx < 0 || epIdx >= len(route.Episodes) {
		return nil, errors.New("这一集不存在")
	}
	res, err := t.svc.Play(ctx, site, route.Flag, route.Episodes[epIdx].URL)
	if err != nil {
		return nil, err
	}
	if res == nil || strings.TrimSpace(res.URL) == "" {
		if res != nil && res.Message != "" {
			return nil, errors.New(res.Message)
		}
		return nil, errors.New("这个片源没有给出播放地址")
	}
	pl := &mobilePlayable{
		source: res.URL,
		opts:   media.StreamOptions{Headers: res.Headers, Client: t.svc.MediaClient()},
		vod:    true,
		title:  tvFirst(d.Vod.Title, orig.Title),
		sub:    mobileTVEpLine(route.Episodes, epIdx, route.Flag),
		cover:  tvFirst(d.Vod.CoverURL, orig.CoverURL),
		hist: hub.Item{
			Source: hub.TVBox, ID: tvHubEncodeID(site.Key, d.Vod.ID), Episode: epIdx + 1,
			Title: tvFirst(d.Vod.Title, orig.Title), Cover: tvFirst(d.Vod.CoverURL, orig.CoverURL),
		},
	}
	if len(route.Episodes) > 1 {
		pl.eps = a.mobileTVEpRefs(t, site, d, orig, routeIdx)
		pl.index = epIdx
	}
	// The site's other routes are the same title on another line. They are
	// offered from the player's own panel, so a line that fails to open is one
	// chip away from another rather than a trip back to the poster.
	if len(d.Routes) > 1 {
		pl.lines = a.mobileTVSourceRefs(t, site, d, orig, routeIdx, epIdx)
		pl.line = routeIdx
	}
	return pl, nil
}

// mobileTVSourceRefs fills the 播放源 row: one chip per route of the detail in
// hand, the one playing marked. A tap resolves the same episode on that route,
// and the panel stays up so the episode can be picked next.
func (a *app) mobileTVSourceRefs(t *tvApp, site tvbox.Site, d *tvbox.VodDetail, orig tvbox.Vod, routeIdx, epIdx int) []mobLineRef {
	title := tvFirst(d.Vod.Title, orig.Title)
	refs := make([]mobLineRef, len(d.Routes))
	for j := range d.Routes {
		idx, route := j, d.Routes[j]
		// Routes of one site rarely agree on how many episodes they carry, so
		// the second watched on one route may be the last on another.
		ep := epIdx
		if ep >= len(route.Episodes) {
			ep = len(route.Episodes) - 1
		}
		if ep < 0 {
			ep = 0
		}
		refs[j] = mobLineRef{
			label: mobileTVLineName(route.Flag, j),
			cur:   j == routeIdx,
			play: func() {
				a.mobilePlayLineSwitch(func(ctx context.Context) (*mobilePlayable, error) {
					return a.mobileTVResolveEp(ctx, t, site, d, orig, idx, ep)
				}, title, mobileTVEpLine(route.Episodes, ep, route.Flag))
			},
		}
	}
	return refs
}

// mobileTVLineName is what a 播放源 chip writes: the site's own name for the
// route, or its number when it has none.
func mobileTVLineName(flag string, idx int) string {
	if s := strings.TrimSpace(flag); s != "" {
		return s
	}
	return "线路 " + strconv.Itoa(idx+1)
}

func (a *app) mobileTVEpRefs(t *tvApp, site tvbox.Site, d *tvbox.VodDetail, orig tvbox.Vod, routeIdx int) []mobEpRef {
	eps := d.Routes[routeIdx].Episodes
	flag := d.Routes[routeIdx].Flag
	refs := make([]mobEpRef, len(eps))
	for i := range eps {
		idx := i
		refs[i] = mobEpRef{label: mobileTVEpLabel(eps[i].Name, i), play: func() {
			a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
				return a.mobileTVResolveEp(ctx, t, site, d, orig, routeIdx, idx)
			}, tvFirst(d.Vod.Title, orig.Title), mobileTVEpLine(eps, idx, flag))
		}}
	}
	return refs
}

// mobileTVEpLabel is what the 选集 sheet writes for one episode: the site's own
// name when it has one, else its number.
func mobileTVEpLabel(name string, idx int) string {
	if s := strings.TrimSpace(name); s != "" {
		return mobileTEpilogueShort(s)
	}
	return strconv.Itoa(idx + 1)
}

// mobileTVEpLine is the player's second line: which episode, and the line it
// comes from, which is what tells two routes of one series apart.
func mobileTVEpLine(eps []tvbox.Episode, idx int, flag string) string {
	label := strconv.Itoa(idx + 1)
	if idx >= 0 && idx < len(eps) && strings.TrimSpace(eps[idx].Name) != "" {
		label = strings.TrimSpace(eps[idx].Name)
	}
	if len(eps) > 1 {
		label += "/" + strconv.Itoa(len(eps))
	}
	return mobileTVJoin(label, flag)
}

// mobEpLabelMax is how many characters of a site's episode name the 选集 chip
// shows. The chip is as wide as its word, so this is only what keeps a site
// that writes a whole synopsis from making one chip wider than the sheet.
const mobEpLabelMax = 16

func mobileTEpilogueShort(s string) string {
	if len([]rune(s)) > mobEpLabelMax {
		return string([]rune(s)[:mobEpLabelMax])
	}
	return s
}

func mobileTVJoin(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

func mobileTVSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1<<30:
		return fmt.Sprintf("%.1fG", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0fM", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0fK", float64(n)/(1<<10))
	}
	return strconv.FormatInt(n, 10) + "B"
}
