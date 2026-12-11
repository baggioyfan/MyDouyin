package app

// 懂片帝 (dongpian) on the phone: the plugin's own pages in plugin_ui.go are
// laid out for a window, so a handset draws them here in the phone's measures
// the way mobile_hg.go draws 红果's. What it reads is the same pluginApp state
// the desktop reads -- home sections, the catalog list, episodes, the stream --
// so a fix that lands in the plugin reaches the phone without a second copy of
// it.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/plugin"
)

var (
	errMobileDPNoPlugin  = errors.New("懂片帝插件还没就绪")
	errMobileDPNoEpisode = errors.New("没有这一集")
	errMobileDPNoStream  = errors.New("这个地址没有可播放的流")
)

// mobDP is the phone's 懂片帝 state: the title its detail page shows, and which
// page it came from so back goes there.
var mobDP struct {
	card    plugin.CatalogCard
	detail  plugin.WorkDetail
	eps     []plugin.EpisodeItem
	open    bool
	loading bool
	err     string
	gen     int
	day     int // 追剧周表: which day is shown
	scroll  ui.ScrollState
}

// mobileDPRootKind maps a bottom-bar key onto the plugin root it draws, which
// is what pluginEnsureLoadedFor dispatches on.
func mobileDPRootKind(key string) (pluginRootKind, bool) {
	switch key {
	case "home":
		return pluginRootHome, true
	case "catalog":
		return pluginRootCatalog, true
	case "short":
		return pluginRootShortDrama, true
	case "calendar":
		return pluginRootCalendar, true
	case "ai":
		return pluginRootAISearch, true
	}
	return pluginRootHome, false
}

// mobileDPRoot is 懂片帝's page for one bottom-bar root.
func (a *app) mobileDPRoot(c *ui.Context, key string) {
	p := a.ensureActivePlugin()
	if p == nil || p.inst == nil {
		a.mobilePlaceholder(c, "懂片帝", "插件还没就绪")
		return
	}
	if kind, ok := mobileDPRootKind(key); ok {
		p.root = kind
		a.pluginEnsureLoadedFor(p)
	}
	switch key {
	case "home":
		a.mobileDPHome(c, p)
	case "catalog":
		a.mobileDPCatalog(c, p)
	case "short":
		a.mobileDPShort(c, p)
	case "calendar":
		a.mobileDPCalendar(c, p)
	case "ai":
		a.mobilePlaceholder(c, "懂片帝 · AI 找片", "该页待接")
	case "me", "mine":
		a.mobileAccountPage(c)
	default:
		a.mobilePlaceholder(c, "懂片帝 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileDPHome is 推荐: the plugin's sections, each a heading over a wall of
// posters. The plugin answers sections of its own shape, so the phone keeps the
// heading and lays the cards out its way rather than copying the desktop grid.
func (a *app) mobileDPHome(c *ui.Context, p *pluginApp) {
	if p.homeErr != "" && len(p.homeSections) == 0 {
		a.mobileError(c, p.homeErr, func() {
			p.homeErr = ""
			a.pluginLoadHomeFor(p, false)
		})
		return
	}
	if len(p.homeSections) == 0 {
		a.mobileLoading(c, "正在加载懂片帝推荐…")
		return
	}
	ui.Scroll(c.Key("mob-dp-home")).Width(mob.w).Grow(1).
		Padding(mobS(18), mobS(16), mobS(26), mobS(16)).Gap(mobS(20)).Children(func() {
		for i, sec := range p.homeSections {
			section := sec
			ui.Column(c.Key("mob-dp-sec-" + strconv.Itoa(i))).Gap(mobS(10)).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
					ui.Text(c, section.Title).FontSize(mobS(16)).FontWeight(700).TextColor(pal.strong)
					if section.Subtitle != "" {
						ui.Text(c, section.Subtitle).FontSize(mobS(11.5)).TextColor(pal.faint).MaxLines(1)
					}
				})
				a.mobileDPWrap(c, a.mobileDPItems(section.Cards))
			})
		}
		if p.homeHasMore && !p.homeLoading {
			mobileDPMore(c, "mob-dp-home-more", "加载更多", func() { a.pluginLoadHomeFor(p, true) })
		}
		if p.homeLoading && len(p.homeSections) > 0 {
			ui.Text(c, "正在加载更多…").FontSize(mobS(12)).TextColor(pal.faint)
		}
	})
}

// mobileDPCatalog is 影视库: the plugin's filter groups over its wall. A group
// is a row of chips the finger scrolls sideways, the way a native app shows a
// dozen categories without a menu.
func (a *app) mobileDPCatalog(c *ui.Context, p *pluginApp) {
	im := a.mobileImages()
	ui.Column(c.Key("mob-dp-cat")).Width(mob.w).Grow(1).Children(func() {
		if fgs := p.catalogFilterGroups(); len(fgs) > 0 {
			ui.ScrollHorizontal(c.Key("mob-dp-cat-filters")).Height(mobS(42)).Gap(mobS(8)).
				Padding(mobS(6), mobS(12)).Children(func() {
				for _, fg := range fgs {
					group := fg
					for _, opt := range group.Options {
						o := opt
						on := p.catFilters[group.Key] == o.Value
						mobilePageChip(c, "mob-dp-f:"+group.Key+":"+o.Value, o.Label, on, false, func() {
							if p.catFilters[group.Key] == o.Value {
								return
							}
							p.catFilters[group.Key] = o.Value
							p.catalog.reset()
							a.pluginLoadCatalogFor(p, false)
						})
					}
				}
			})
		}
		switch {
		case p.catalog.err != "" && len(p.catalog.items) == 0:
			a.mobileError(c, p.catalog.err, func() {
				p.catalog.err = ""
				a.pluginLoadCatalogFor(p, false)
			})
		case len(p.catalog.items) == 0:
			a.mobileLoading(c, "正在检索影视库…")
		default:
			mobileGrid(c, a.mobileDPItems(p.catalog.items), im, &p.catalog.scroll, mobCovers34)
			if p.catalog.hasMore && !p.catalog.loading && mobileGridFoot(&p.catalog.scroll, mob.h) {
				a.pluginLoadCatalogFor(p, true)
			}
		}
	})
}

// mobileDPShort is 短剧: the plugin's short feed, whose entries play where they
// stand -- a short drama has one thing to do with a tap.
func (a *app) mobileDPShort(c *ui.Context, p *pluginApp) {
	im := a.mobileImages()
	if p.shortErr != "" && len(p.shortItems) == 0 {
		a.mobileError(c, p.shortErr, func() {
			p.shortErr = ""
			a.pluginLoadShortDramaFor(p, false)
		})
		return
	}
	if len(p.shortItems) == 0 {
		a.mobileLoading(c, "正在加载懂片帝短剧…")
		return
	}
	items := make([]mobileItem, 0, len(p.shortItems))
	for i, it := range p.shortItems {
		item := it
		title := item.Card.Title
		items = append(items, mobileItem{
			key:   mobileDPCardKey(item.Card, i),
			cover: item.Card.PosterURL,
			title: title,
			desc:  mobileDPCardSub(item.Card),
			badge: strings.TrimSpace(item.Card.Remarks),
			open:  func() { a.mobileDPPlayShort(p, item) },
		})
	}
	mobileGrid(c, items, im, &p.shortScroll, mobCovers34)
}

// mobileDPCalendar is 追剧周表: the week as chips, the picked day's titles under
// them.
func (a *app) mobileDPCalendar(c *ui.Context, p *pluginApp) {
	im := a.mobileImages()
	if p.calErr != "" && len(p.calDays) == 0 {
		a.mobileError(c, p.calErr, func() {
			p.calErr = ""
			a.pluginLoadCalendarFor(p, true)
		})
		return
	}
	if len(p.calDays) == 0 {
		a.mobileLoading(c, "正在加载追剧周表…")
		return
	}
	if mobDP.day < 0 || mobDP.day >= len(p.calDays) {
		mobDP.day = 0
	}
	day := p.calDays[mobDP.day]
	ui.Column(c.Key("mob-dp-cal")).Width(mob.w).Grow(1).Children(func() {
		ui.ScrollHorizontal(c.Key("mob-dp-cal-days")).Height(mobS(42)).Gap(mobS(8)).
			Padding(mobS(6), mobS(12)).Children(func() {
			for i, d := range p.calDays {
				idx := i
				label := d.Label
				if label == "" {
					label = d.Day
				}
				mobilePageChip(c, "mob-dp-cal-"+strconv.Itoa(i), label, idx == mobDP.day, false, func() {
					mobDP.day = idx
					a.redraw()
				})
			}
		})
		if len(day.Cards) == 0 {
			a.mobileLoading(c, "这一天还没有更新的剧")
			return
		}
		mobileGrid(c, a.mobileDPItems(day.Cards), im, &mobDP.scroll, mobCovers34)
	})
}

// mobileDPWrap lays a section's cards as rows of three, the way the plugin's
// own home does on a narrow window.
func (a *app) mobileDPWrap(c *ui.Context, items []mobileItem) {
	const cols = 3
	im := a.mobileImages()
	gap := mobS(12)
	inner := mob.w - mobS(32)
	colW := (inner - gap*float32(cols-1)) / float32(cols)
	for i := 0; i < len(items); i += cols {
		ui.Row(c).Gap(gap).AlignItems(ui.Start).Children(func() {
			for j := i; j < i+cols; j++ {
				if j >= len(items) {
					ui.Box(c).Width(colW)
					continue
				}
				item := items[j]
				ui.Column(c).Width(colW).Children(func() {
					mobileGridCell(c, item, im, colW, mobCovers34)
				})
			}
		})
	}
}

// mobileDPCardKey is a card's key in the frame: the plugin's ids repeat across
// sections, so the index keeps them apart.
func mobileDPCardKey(card plugin.CatalogCard, i int) string {
	id := strings.TrimSpace(card.ID)
	if id == "" {
		id = strconv.Itoa(i)
	}
	return "dp-" + id + "-" + strconv.Itoa(i)
}

// mobileDPCardSub is the line under a poster: the plugin's own remarks, or what
// it says the title is.
func mobileDPCardSub(card plugin.CatalogCard) string {
	if s := strings.TrimSpace(card.Remarks); s != "" {
		return s
	}
	var parts []string
	if card.Year > 0 {
		parts = append(parts, strconv.Itoa(card.Year))
	}
	if card.Area != "" {
		parts = append(parts, card.Area)
	}
	if len(card.Genres) > 0 {
		parts = append(parts, strings.Join(card.Genres[:min(2, len(card.Genres))], "·"))
	}
	return strings.Join(parts, " · ")
}

// mobileDPMore is a wall's foot: the button that asks the plugin for its next
// page.
func mobileDPMore(c *ui.Context, key, label string, tap func()) {
	ui.Box(c.Key(key)).Height(mobS(44)).Radius(mobS(10)).
		Background(ui.RGBA(255, 255, 255, 0.06)).AlignItems(ui.Center).Justify(ui.Center).
		OnClick(tap).Children(func() {
		ui.Text(c, label).FontSize(mobS(13.5)).TextColor(pal.muted)
	})
}

// mobileDPItems turns the plugin's cards into the phone's cells.
func (a *app) mobileDPItems(cards []plugin.CatalogCard) []mobileItem {
	out := make([]mobileItem, 0, len(cards))
	for i, card := range cards {
		cd := card
		out = append(out, mobileItem{
			key:   mobileDPCardKey(cd, i),
			cover: cd.PosterURL,
			title: cd.Title,
			desc:  mobileDPCardSub(cd),
			badge: strings.TrimSpace(cd.Remarks),
			open:  func() { a.mobileDPOpen(cd) },
		})
	}
	return out
}

// mobileDPOpen reads a title's detail and episodes and shows its page. The read
// runs off the frame; a second tap replaces the first and the older answer is
// dropped by the generation it carries.
func (a *app) mobileDPOpen(card plugin.CatalogCard) {
	p := a.ensureActivePlugin()
	if p == nil || p.inst == nil {
		return
	}
	mobDP.card, mobDP.detail, mobDP.eps = card, plugin.WorkDetail{}, nil
	mobDP.open, mobDP.loading, mobDP.err = true, true, ""
	mobDP.gen++
	gen := mobDP.gen
	inst, variantID := p.inst, card.ID
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		detail, err := inst.Detail(ctx, variantID)
		var eps []plugin.EpisodeItem
		if err == nil {
			eps, _ = inst.AllEpisodes(ctx, variantID)
		}
		a.post(func() {
			if mobDP.gen != gen || !mobDP.open {
				return
			}
			mobDP.loading = false
			if err != nil {
				mobDP.err = err.Error()
				a.redraw()
				return
			}
			mobDP.detail, mobDP.eps = detail, eps
			if detail.Card.Title != "" {
				mobDP.card = detail.Card
			}
			a.redraw()
		})
	}()
}

// mobileDPClose puts the detail page away.
func (a *app) mobileDPClose() {
	mobDP.open, mobDP.loading, mobDP.err = false, false, ""
	a.redraw()
}

// mobileDPDetailPage is a title: its poster, what the plugin says about it, and
// 选集.
func (a *app) mobileDPDetailPage(c *ui.Context) {
	im := a.mobileImages()
	card, detail := mobDP.card, mobDP.detail
	ui.Box(c.Key("mob-dp-detail")).Width(mob.w).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-dp-detail-scroll")).Grow(1).
			Padding(mobS(54), mobS(18), mobS(26), mobS(18)).Gap(mobS(14)).Children(func() {
			ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(mobS(96), mobS(128)).Radius(mobS(10)).Clip().
					Background(pal.well).Children(func() {
					mobileCover(c, card.PosterURL, im)
				})
				ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
					ui.Text(c, card.Title).FontSize(mobS(19)).FontWeight(600).
						TextColor(pal.strong).MaxLines(3)
					if card.Score != "" {
						ui.Text(c, "评分 "+card.Score).FontSize(mobS(12)).TextColor(pal.faint)
					}
					if detail.CurrentEpisodeCount > 0 || detail.TotalEpisodeCount > 0 {
						line := "更新至 " + strconv.Itoa(detail.CurrentEpisodeCount) + " 集"
						if detail.TotalEpisodeCount > 0 {
							line += " / 共 " + strconv.Itoa(detail.TotalEpisodeCount) + " 集"
						}
						ui.Text(c, line).FontSize(mobS(12)).TextColor(pal.muted)
					}
					if sub := mobileDPCardSub(card); sub != "" {
						ui.Text(c, sub).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(2)
					}
				})
			})
			if desc := pluginFirstNonEmpty(detail.Description, card.Description); desc != "" {
				ui.Text(c, desc).FontSize(mobS(13)).TextColor(pal.muted).MaxLines(8)
			}
			switch {
			case mobDP.loading:
				ui.Text(c, "正在读取选集…").FontSize(mobS(12)).TextColor(pal.faint)
			case mobDP.err != "":
				ui.Text(c, "选集没读到："+mobDP.err).FontSize(mobS(12)).
					TextColor(pal.accent).MaxLines(3)
			case len(mobDP.eps) == 0:
				ui.Text(c, "这部剧还没有可播放的集").FontSize(mobS(12)).TextColor(pal.faint)
			default:
				refs := make([]mobEpRef, len(mobDP.eps))
				for i, ep := range mobDP.eps {
					idx := i
					label := strconv.Itoa(idx + 1)
					if ep.Number > 0 {
						label = strconv.Itoa(ep.Number)
					}
					refs[idx] = mobEpRef{label: label, play: func() { a.mobileDPPlay(idx) }}
				}
				ui.Text(c, "选集 · 共 "+strconv.Itoa(len(refs))+" 集").FontSize(mobS(14)).
					FontWeight(600).TextColor(pal.strong)
				mobilePageEpGrid(c, "mob-dp-eps", refs, -1, func(i int) {
					if i >= 0 && i < len(refs) {
						refs[i].play()
					}
				})
			}
		})
		a.mobileBack(c)
	})
}

// mobileDPPlay opens one episode of the title its detail page shows.
func (a *app) mobileDPPlay(idx int) {
	p := a.ensureActivePlugin()
	if p == nil || p.inst == nil {
		return
	}
	if idx < 0 || idx >= len(mobDP.eps) {
		return
	}
	card := mobDP.card
	title := pluginFirstNonEmpty(card.Title, "懂片帝")
	sub := ""
	if n := mobDP.eps[idx].Number; n > 0 {
		sub = "第 " + strconv.Itoa(n) + " 集"
	}
	a.mobilePlayStart(a.mobileDPPlayable(p, card, idx), title, sub)
}

// mobileDPPlayShort plays a 短剧 entry where it stands: the feed's own entry
// names the episode, so the page is the player rather than a title to pick from.
func (a *app) mobileDPPlayShort(p *pluginApp, item plugin.ShortDramaItem) {
	if p == nil || p.inst == nil {
		return
	}
	card := item.Card
	token := strings.TrimSpace(item.Entry.Token)
	if token == "" {
		a.mobileDPOpen(card)
		return
	}
	title := pluginFirstNonEmpty(card.Title, "懂片帝")
	sub := ""
	if item.Entry.EpisodeNumber > 0 {
		sub = "第 " + strconv.Itoa(item.Entry.EpisodeNumber) + " 集"
	}
	a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
		return a.mobileDPStream(ctx, p, card, token, "", title, sub, nil, 0)
	}, title, sub)
}

// mobileDPPlayable resolves episode idx of the title its detail page shows, and
// carries the whole 选集 and 播放源 so the player's drawer can move inside the
// title without going back to the page.
func (a *app) mobileDPPlayable(p *pluginApp, card plugin.CatalogCard, idx int) mobilePlayableFrom {
	eps := mobDP.eps
	return func(ctx context.Context) (*mobilePlayable, error) {
		if idx < 0 || idx >= len(eps) {
			return nil, errMobileDPNoEpisode
		}
		ep := eps[idx]
		title := pluginFirstNonEmpty(card.Title, "懂片帝")
		sub := ""
		if ep.Number > 0 {
			sub = "第 " + strconv.Itoa(ep.Number) + " 集"
		}
		refs := make([]mobEpRef, len(eps))
		for i := range eps {
			at := i
			refs[i] = mobEpRef{label: mobileDPEpisodeLabel(eps[at], at), play: func() { a.mobileDPPlay(at) }}
		}
		return a.mobileDPStream(ctx, p, card, ep.Token, "", title, sub, refs, idx)
	}
}

// mobileDPStream turns what the plugin resolved into the phone's stream. The
// plugin hands back a URL and the headers it needs; the proxy takes it from
// there, as it does for 红果's own streams.
func (a *app) mobileDPStream(ctx context.Context, p *pluginApp, card plugin.CatalogCard, token, providerID, title, sub string, eps []mobEpRef, idx int) (*mobilePlayable, error) {
	if p == nil || p.inst == nil {
		return nil, errMobileDPNoPlugin
	}
	if strings.TrimSpace(token) == "" {
		return nil, errMobileDPNoEpisode
	}
	res, err := p.inst.ResolvePlayable(ctx, token, providerID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(res.StreamURL) == "" {
		return nil, errMobileDPNoStream
	}
	live := res.IsLive || plugin.IsLiveURLKind(res.URLKind)
	audio := res.IsLive == false && plugin.IsAudioURLKind(res.URLKind)
	pl := &mobilePlayable{
		source: res.StreamURL,
		opts: media.StreamOptions{
			Headers:   res.Headers,
			Client:    p.inst.MediaClient(),
			FilterAds: !live && !audio,
		},
		vod:   !live,
		title: title,
		sub:   sub,
		cover: card.PosterURL,
		hist: hub.Item{
			Source:  p.hubSource(),
			ID:      pluginFirstNonEmpty(card.WorkID, card.ID),
			Episode: idx + 1,
			Title:   title,
			Cover:   card.PosterURL,
		},
	}
	if eps != nil {
		pl.eps, pl.index = eps, idx
	}
	if lines := res.Lines; len(lines) > 1 {
		refs := make([]mobLineRef, 0, len(lines))
		for _, line := range lines {
			l := line
			if !l.ResolveRequired && strings.TrimSpace(l.URL) == "" {
				continue
			}
			refs = append(refs, mobLineRef{
				label: pluginFirstNonEmpty(l.Label, l.Quality, l.ProviderID),
				cur:   l.ProviderID == res.ProviderID,
				play:  func() { a.mobileDPPlayToken(p, card, token, title, sub, l.ProviderID, idx) },
			})
		}
		if len(refs) > 1 {
			pl.lines = refs
			for i, r := range refs {
				if r.cur {
					pl.line = i
					break
				}
			}
		}
	}
	return pl, nil
}

// mobileDPPlayToken plays the same episode on another route of the title.
func (a *app) mobileDPPlayToken(p *pluginApp, card plugin.CatalogCard, token, title, sub, providerID string, idx int) {
	if p == nil || p.inst == nil {
		return
	}
	eps := mobDP.eps
	a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
		refs := make([]mobEpRef, len(eps))
		for i := range eps {
			at := i
			refs[i] = mobEpRef{label: mobileDPEpisodeLabel(eps[at], at), play: func() { a.mobileDPPlay(at) }}
		}
		return a.mobileDPStream(ctx, p, card, token, providerID, title, sub, refs, idx)
	}, title, sub)
}

// mobileDPEpisodeLabel is what a 选集 cell writes.
func mobileDPEpisodeLabel(ep plugin.EpisodeItem, i int) string {
	if ep.Number > 0 {
		return strconv.Itoa(ep.Number)
	}
	return strconv.Itoa(i + 1)
}
