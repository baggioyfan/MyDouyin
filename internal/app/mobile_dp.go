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
	"sort"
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

// mobDPEpGroup is one card of the 选集 board: a kind of episode the plugin tags
// (正片, 纯享/加更/花絮…) and the episodes of that kind in broadcast order.
//
// 懂片帝 hands a variety show back as a single flat list -- the 正片 next to the
// 纯享, 加更 and 回顾 clips -- and numbers every one of them by its 期数, so
// 第2期 上 and 第2期 下 both say 2 and a clip often carries no number at all.
// Drawn as one grid that list reads as a run of repeated numbers (on a handset:
// 1…12 then 1,1,1,1,1,1,19,20,1,1,23…, 2026-12-11). The plugin's own tag is the
// split that makes it legible; each card then counts what it holds.
type mobDPEpGroup struct {
	track string   // the plugin's tag: "main", "extras", …
	label string   // 正片 / 纯享 · 加更
	note  string   // 共 22 集 / 共 101 条
	eps   []int    // indices into mobDP.eps, in play order
	words []string // the cell word of each, aligned to eps
}

// mobDP is the phone's 懂片帝 state: the title its detail page shows, and which
// page it came from so back goes there.
var mobDP struct {
	card     plugin.CatalogCard
	detail   plugin.WorkDetail
	eps      []plugin.EpisodeItem
	groups   []mobDPEpGroup // the 选集 board, one card per kind
	open     bool
	loading  bool
	err      string
	gen      int
	day      int                 // 追剧周表: which day is shown
	prov     string              // the 播放源 the viewer picked for this title; the next 集 keeps it
	lines    []plugin.LineOption // 播放源 of one 集, for the detail page
	linesAt  int                 // which 集 those came from, for the note
	linesErr string
	scroll   ui.ScrollState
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
	ui.Scroll(c.Key("mob-dp-home")).Width(mobContentW()).Grow(1).
		Padding(mobS(18), mobS(16), mobS(26)+mobDockClear(), mobS(16)).Gap(mobS(20)).Children(func() {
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
	ui.Column(c.Key("mob-dp-cat")).Width(mobContentW()).Grow(1).Children(func() {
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
	ui.Column(c.Key("mob-dp-cal")).Width(mobContentW()).Grow(1).Children(func() {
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
	inner := mobContentW() - mobS(32)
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
	mobDP.groups = nil
	mobDP.prov, mobDP.lines, mobDP.linesAt, mobDP.linesErr = "", nil, 0, ""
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
		groups := mobileDPBoard(eps)
		// The detail page names the 播放源 before you press play, so one 集 is
		// resolved here: 线路 is per-集 (the plugin hands each its own set), and
		// the board's first cell -- 正片's opening episode -- is the one a viewer
		// starts on. Choosing one on the page only sets the preference; the
		// player still asks the plugin per 集, which falls back on its own when
		// that 集 has no such line.
		var lines []plugin.LineOption
		linesAt, linesErr := 0, ""
		if at := mobileDPLineEp(eps, groups); at >= 0 {
			linesAt = at
			if res, rerr := inst.ResolveEpisode(ctx, eps[at].Token); rerr == nil {
				lines = res.Lines
			} else {
				linesErr = rerr.Error()
			}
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
			mobDP.groups = groups
			mobDP.lines, mobDP.linesAt, mobDP.linesErr = lines, linesAt, linesErr
			if detail.Card.Title != "" {
				mobDP.card = detail.Card
			}
			a.redraw()
		})
	}()
}

// mobileDPLineEp is the 集 whose 播放源 the detail page lists: the first cell of
// the board, or the first entry when the board is empty; -1 when there is none.
func mobileDPLineEp(eps []plugin.EpisodeItem, groups []mobDPEpGroup) int {
	for _, g := range groups {
		if len(g.eps) > 0 {
			return g.eps[0]
		}
	}
	if len(eps) > 0 {
		return 0
	}
	return -1
}

// mobileDPClose puts the detail page away.
func (a *app) mobileDPClose() {
	mobDP.open, mobDP.loading, mobDP.err = false, false, ""
	mobDP.groups = nil
	a.redraw()
}

// mobileDPGroupCard is one card of the board: its heading with what it holds,
// then that kind's cells. The page's grid is as wide as the page, so the card
// keeps its padding vertical and the cells line up with every other row here.
func (a *app) mobileDPGroupCard(c *ui.Context, g mobDPEpGroup) {
	key := "mob-dp-ep-" + g.track
	refs := mobileDPGroupRefs(g, a.mobileDPPlay)
	ui.Column(c.Key(key)).Width(mobContentW()-2*mobS(18)).Radius(mobS(12)).
		Background(pal.raised).Border(1, pal.hairline).
		Padding(mobS(12), 0, mobS(12), 0).Gap(mobS(10)).Children(func() {
		ui.Row(c.Key(key+"-head")).Padding(0, mobS(12)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, g.label).FontSize(mobS(13.5)).FontWeight(600).TextColor(pal.strong)
			ui.Text(c, g.note).FontSize(mobS(11.5)).TextColor(pal.faint)
		})
		mobilePageEpGridWide(c, key+"-grid", refs, -1, func(i int) {
			if i >= 0 && i < len(refs) {
				refs[i].play()
			}
		}, mobContentW()-2*mobS(18)-2*mobS(12))
	})
}

// mobileDPGroupRefs turns one card into what the player's drawer takes: a label
// and the tap that starts it.
func mobileDPGroupRefs(g mobDPEpGroup, play func(int)) []mobEpRef {
	refs := make([]mobEpRef, len(g.eps))
	for i, idx := range g.eps {
		idx := idx
		refs[i] = mobEpRef{label: g.words[i], play: func() { play(idx) }}
	}
	return refs
}

// mobileDPRefs is the drawer's 选集 list -- every card's cells in card order --
// and where episode idx of mobDP.eps sits in it.
func (a *app) mobileDPRefs(idx int) ([]mobEpRef, int) {
	var refs []mobEpRef
	at := 0
	for _, g := range mobDP.groups {
		for i, ep := range g.eps {
			if ep == idx {
				at = len(refs) + i
			}
		}
		refs = append(refs, mobileDPGroupRefs(g, a.mobileDPPlay)...)
	}
	return refs, at
}

// mobileDPBoardLine is what the title's page says about its episodes when they
// come in more than one kind: 正片 22 集 · 纯享 · 加更 101 条. A title of one
// kind keeps the plugin's own 更新至 N 集 line instead, so nothing changes for a
// drama.
func mobileDPBoardLine(groups []mobDPEpGroup) string {
	if len(groups) < 2 {
		return ""
	}
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		parts = append(parts, g.label+" "+strings.TrimPrefix(g.note, "共 "))
	}
	return strings.Join(parts, " · ")
}

// mobileDPBoard reads the plugin's flat episode list into the phone's 选集
// board: one card per kind of episode the plugin tags, each card's cells in
// broadcast order and no two cells reading the same.
func mobileDPBoard(eps []plugin.EpisodeItem) []mobDPEpGroup {
	if len(eps) == 0 {
		return nil
	}
	order := make([]int, len(eps))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool {
		return mobileDPEpBefore(eps[order[x]], eps[order[y]])
	})
	at := make(map[string]int, 3)
	groups := make([]mobDPEpGroup, 0, 3)
	for _, i := range order {
		track := mobileDPEpTrack(eps[i])
		gi, ok := at[track]
		if !ok {
			gi = len(groups)
			at[track] = gi
			groups = append(groups, mobDPEpGroup{
				track: track,
				label: mobileDPEpTrackLabel(track),
			})
		}
		groups[gi].eps = append(groups[gi].eps, i)
	}
	for gi := range groups {
		g := &groups[gi]
		words := make([]string, len(g.eps))
		for i, idx := range g.eps {
			words[i] = mobileDPEpWord(eps[idx])
		}
		g.words = words
		unit := "集"
		if g.track != "main" {
			unit = "条"
		}
		g.note = "共 " + strconv.Itoa(len(g.eps)) + " " + unit
	}
	// 正片 first: it is what a viewer came for, the clips follow.
	sort.SliceStable(groups, func(x, y int) bool {
		return mobileDPEpRank(groups[x].track) < mobileDPEpRank(groups[y].track)
	})
	return groups
}

// mobileDPEpTrack is the kind the plugin tags an episode with. A source that
// tags nothing is handing back one kind, which reads as 正片.
func mobileDPEpTrack(ep plugin.EpisodeItem) string {
	if t := strings.ToLower(strings.TrimSpace(ep.Track)); t != "" {
		return t
	}
	return "main"
}

// mobileDPEpRank orders the board: 正片, then every other kind in the order the
// plugin first named it.
func mobileDPEpRank(track string) int {
	if track == "main" {
		return 0
	}
	return 1
}

// mobileDPEpTrackLabel is the heading a kind is drawn under.
func mobileDPEpTrackLabel(track string) string {
	switch track {
	case "main":
		return "正片"
	case "extras", "extra", "clip", "clips":
		return "纯享 · 加更"
	}
	return track
}

// mobileDPEpWord is what one cell says: the episode's own title, exactly as the
// plugin wrote it. 懂片帝 has no short form to fall back on -- the same 集表
// mixes "2026-10-10 第1期 上 正片", "20261024" and
// "20261010第1期上·捣蛋鱼医生纯享" -- so a cell carries the name and the grid
// gives it the width the name needs, rather than inventing a 期数 that the
// plugin did not send.
func mobileDPEpWord(ep plugin.EpisodeItem) string {
	return strings.TrimSpace(ep.Title)
}

// mobileDPEpBefore orders a card's episodes the way they aired: by the date the
// title opens with, by 期数 when a title carries none, then by title.
func mobileDPEpBefore(a, b plugin.EpisodeItem) bool {
	da, db := mobileDPEpDayKey(a.Title), mobileDPEpDayKey(b.Title)
	switch {
	case da != "" && db != "":
		if da != db {
			return da < db
		}
	case da != "":
		if a.Number > 0 && b.Number > 0 && a.Number != b.Number {
			return a.Number < b.Number
		}
		return true // a dated episode ahead of one that names only its 期
	case db != "":
		if a.Number > 0 && b.Number > 0 && a.Number != b.Number {
			return a.Number < b.Number
		}
		return false
	}
	if a.Number != b.Number {
		return a.Number < b.Number
	}
	return a.Title < b.Title
}

// mobileDPEpDayKey is the day a title opens with, as YYYYMMDD, which sorts as
// it reads -- 懂片帝 writes "2026-09-05 回顾特辑" and sometimes "20261024", and
// either way the day is what puts a 集表 back in the order it aired.
func mobileDPEpDayKey(title string) string {
	t := strings.TrimSpace(title)
	if len(t) >= 10 && t[4] == '-' && t[7] == '-' &&
		mobileDPEpDigits(t[0:4]) && mobileDPEpDigits(t[5:7]) && mobileDPEpDigits(t[8:10]) {
		return t[0:4] + t[5:7] + t[8:10]
	}
	if len(t) >= 8 && mobileDPEpDigits(t[0:8]) {
		return t[0:8]
	}
	return ""
}

func mobileDPEpDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// mobileDPLinesCard lists the 播放源 of one 集 on the detail page, so the route
// can be chosen before pressing play. 线路 is per-集 -- the plugin hands each its
// own set, 32 on the first 集 and 10 on the last -- so the card says which 集 it
// speaks for; a pick carries into every 集 after it (mobDP.prov), and the plugin
// falls back on its own when a later 集 has no such line.
func (a *app) mobileDPLinesCard(c *ui.Context) {
	chips := mobileDPLineChips(mobDP.lines)
	if len(chips) == 0 {
		return
	}
	note := "共 " + strconv.Itoa(len(chips)) + " 条"
	if mobDP.linesAt >= 0 && mobDP.linesAt < len(mobDP.eps) {
		if sub := mobileDPEpSub(mobDP.eps[mobDP.linesAt]); sub != "" {
			note = sub + " · " + note
		}
	}
	active := mobileDPLineActive(chips)
	ui.Column(c.Key("mob-dp-lines")).Width(mobContentW()-2*mobS(18)).Radius(mobS(12)).
		Background(pal.raised).Border(1, pal.hairline).
		Padding(mobS(12), 0, mobS(12), 0).Gap(mobS(8)).Children(func() {
		ui.Row(c.Key("mob-dp-lines-head")).Padding(0, mobS(12)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, "播放源").FontSize(mobS(13.5)).FontWeight(600).TextColor(pal.strong)
			ui.Text(c, note).FontSize(mobS(11.5)).TextColor(pal.faint).SingleLine()
		})
		ui.ScrollHorizontal(c.Key("mob-dp-lines-row")).Height(mobS(40)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			for i, l := range chips {
				i, l := i, l
				mobilePill(c, "mob-dp-line-"+strconv.Itoa(i),
					pluginFirstNonEmpty(l.Label, l.Quality, l.ProviderID), i == active,
					func() {
						mobDP.prov = l.ProviderID
						a.redraw()
					})
			}
		})
	})
}

// mobileDPLineChips is what the card draws: one chip per route. The plugin can
// list one provider and label twice (两条同名的金鹰资源), which is one route to
// the viewer, so those fold into a chip.
func mobileDPLineChips(lines []plugin.LineOption) []plugin.LineOption {
	seen := make(map[string]bool, len(lines))
	out := make([]plugin.LineOption, 0, len(lines))
	for _, l := range lines {
		key := strings.ToLower(strings.TrimSpace(l.ProviderID)) + "\x00" +
			strings.ToLower(strings.TrimSpace(pluginFirstNonEmpty(l.Label, l.Quality)))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, l)
	}
	return out
}

// mobileDPLineActive is the chip to mark: the viewer's pick when this 集 has it,
// otherwise the plugin's own default -- the first line, since the plugin sorts
// them by preference. A pick missing here is not an error: it is the 集 the
// title does not carry that route on, and playback falls back.
func mobileDPLineActive(chips []plugin.LineOption) int {
	if prov := strings.TrimSpace(mobDP.prov); prov != "" {
		for i, l := range chips {
			if strings.EqualFold(strings.TrimSpace(l.ProviderID), prov) {
				return i
			}
		}
	}
	// The plugin sorts the lines by preference and the first is the one it
	// plays when nothing is asked for.
	return 0
}

// mobileDPDetailPage is a title: its poster, what the plugin says about it, and
// 选集.
func (a *app) mobileDPDetailPage(c *ui.Context) {
	im := a.mobileImages()
	card, detail := mobDP.card, mobDP.detail
	ui.Box(c.Key("mob-dp-detail")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-dp-detail-scroll")).Grow(1).
			Padding(mobS(54), mobS(18), mobS(26), mobS(18)).Gap(mobS(14)).Children(func() {
			ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(mobS(96), mobS(128)).Radius(mobS(mobRadTile)).Clip().
					Background(pal.well).Children(func() {
					mobileCoverArt(c, card.PosterURL, card.Title, im, mobS(34))
				})
				ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
					ui.Text(c, card.Title).FontSize(mobS(19)).FontWeight(600).
						TextColor(pal.strong).MaxLines(3)
					if card.Score != "" {
						ui.Text(c, "评分 "+card.Score).FontSize(mobS(12)).TextColor(pal.faint)
					}
					if line := mobileDPBoardLine(mobDP.groups); line != "" {
						ui.Text(c, line).FontSize(mobS(12)).TextColor(pal.muted)
					} else if detail.CurrentEpisodeCount > 0 || detail.TotalEpisodeCount > 0 {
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
			if len(mobDP.lines) > 0 {
				a.mobileDPLinesCard(c)
			} else if mobDP.linesErr != "" && !mobDP.loading {
				ui.Text(c, "播放源没读到："+mobDP.linesErr).FontSize(mobS(12)).
					TextColor(pal.faint).MaxLines(2)
			}
			switch {
			case mobDP.loading:
				ui.Text(c, "正在读取选集…").FontSize(mobS(12)).TextColor(pal.faint)
			case mobDP.err != "":
				ui.Text(c, "选集没读到："+mobDP.err).FontSize(mobS(12)).
					TextColor(pal.accent).MaxLines(3)
			case len(mobDP.groups) == 0:
				ui.Text(c, "这部剧还没有可播放的集").FontSize(mobS(12)).TextColor(pal.faint)
			default:
				// One card per kind, each with its own cells underneath: a
				// variety show's 正片, its 纯享/加更, never one run of numbers
				// that repeats. A title of a single kind keeps the page it
				// always had: one heading, one grid -- but its cells still
				// size themselves to the plugin's own names, since those are
				// sentences here too (20261010第1期上·捣蛋鱼医生纯享), not
				// the 第12集 a keypad's cap was written for.
				groups := mobDP.groups
				if len(groups) == 1 {
					ui.Text(c, "选集 · "+groups[0].note).FontSize(mobS(14)).
						FontWeight(600).TextColor(pal.strong)
					refs := mobileDPGroupRefs(groups[0], a.mobileDPPlay)
					mobilePageEpGridWide(c, "mob-dp-eps", refs, -1, func(i int) {
						if i >= 0 && i < len(refs) {
							refs[i].play()
						}
					}, mobContentW()-2*mobS(18))
				} else {
					for _, g := range groups {
						a.mobileDPGroupCard(c, g)
					}
				}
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
	sub := mobileDPEpSub(mobDP.eps[idx])
	a.mobilePlayStart(a.mobileDPPlayable(p, card, idx), title, sub)
}

// mobileDPPlayShort plays a 短剧 entry where it stands: the feed's own entry
// names the episode, so the page is the player rather than a title to pick from.
// The drama's whole list is asked for in the resolve, so the player walks it --
// a swipe goes to the 集 before or after, as the drama's own app does. A list
// that fails to read plays the one 集 the feed named.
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
		eps, err := p.inst.AllEpisodes(ctx, card.ID)
		if err != nil || len(eps) < 2 {
			return a.mobileDPStream(ctx, p, card, token, "", title, sub, nil, 0, 0)
		}
		at := 0
		for i := range eps {
			if strings.TrimSpace(eps[i].Token) == token {
				at = i
				break
			}
		}
		return a.mobileDPShortPlayable(p, card, eps, at)(ctx)
	}, title, sub)
}

// mobileDPShortRefs wires a short drama's flat episode list as the player's
// 选集: a swipe up or down plays the 集 before or after, named what the plugin
// names it.
func (a *app) mobileDPShortRefs(p *pluginApp, card plugin.CatalogCard, eps []plugin.EpisodeItem) []mobEpRef {
	refs := make([]mobEpRef, len(eps))
	for i := range eps {
		ep := eps[i]
		refs[i] = mobEpRef{label: mobileDPEpSub(ep), play: func() {
			a.mobileDPShortPlay(p, card, eps, i)
		}}
	}
	return refs
}

// mobileDPShortPlay opens the drama's episode at idx, keeping the list so the
// next swipe keeps walking.
func (a *app) mobileDPShortPlay(p *pluginApp, card plugin.CatalogCard, eps []plugin.EpisodeItem, idx int) {
	if p == nil || p.inst == nil || idx < 0 || idx >= len(eps) {
		return
	}
	title := pluginFirstNonEmpty(card.Title, "懂片帝")
	a.mobilePlayStart(a.mobileDPShortPlayable(p, card, eps, idx), title, mobileDPEpSub(eps[idx]))
}

// mobileDPShortPlayable resolves one episode of a short drama read off its
// feed, carrying the whole list.
func (a *app) mobileDPShortPlayable(p *pluginApp, card plugin.CatalogCard, eps []plugin.EpisodeItem, idx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		if p == nil || p.inst == nil || idx < 0 || idx >= len(eps) {
			return nil, errMobileDPNoEpisode
		}
		ep := eps[idx]
		title := pluginFirstNonEmpty(card.Title, "懂片帝")
		return a.mobileDPStream(ctx, p, card, ep.Token, "", title, mobileDPEpSub(ep),
			a.mobileDPShortRefs(p, card, eps), idx, idx)
	}
}

// mobileDPPlayable resolves episode idx of the title its detail page shows, and
// carries the whole 选集 and 播放源 so the player's drawer can move inside the
// title without going back to the page. The drawer's list is the page's board
// flattened -- 正片's cells first -- so the numbers a viewer tapped are the
// numbers the drawer repeats.
func (a *app) mobileDPPlayable(p *pluginApp, card plugin.CatalogCard, idx int) mobilePlayableFrom {
	eps := mobDP.eps
	return func(ctx context.Context) (*mobilePlayable, error) {
		if idx < 0 || idx >= len(eps) {
			return nil, errMobileDPNoEpisode
		}
		ep := eps[idx]
		title := pluginFirstNonEmpty(card.Title, "懂片帝")
		sub := mobileDPEpSub(ep)
		refs, pos := a.mobileDPRefs(idx)
		// 线路 is not a property of the title's 集表 -- the plugin hands each 集
		// its own set of 播放源 (32 on the first, 10 on 第4期 下) -- but the one
		// the viewer picked should still carry over: the plugin prefers it and
		// falls back on its own when this 集 has no such line.
		return a.mobileDPStream(ctx, p, card, ep.Token, mobDP.prov, title, sub, refs, pos, idx)
	}
}

// mobileDPStream turns what the plugin resolved into the phone's stream. The
// plugin hands back a URL and the headers it needs; the proxy takes it from
// there, as it does for 红果's own streams. refs is the drawer's 选集 and pos
// where this episode sits in it; idx is its place in mobDP.eps, which the 播放源
// switch needs to keep playing the same one.
func (a *app) mobileDPStream(ctx context.Context, p *pluginApp, card plugin.CatalogCard, token, providerID, title, sub string, refs []mobEpRef, pos, idx int) (*mobilePlayable, error) {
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
	if refs != nil {
		pl.eps, pl.index = refs, pos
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
	mobDP.prov = providerID
	a.mobilePlayStart(func(ctx context.Context) (*mobilePlayable, error) {
		refs, pos := a.mobileDPRefs(idx)
		return a.mobileDPStream(ctx, p, card, token, providerID, title, sub, refs, pos, idx)
	}, title, sub)
}

// mobileDPEpSub is what the player writes under the title: the episode's own
// title, as the plugin wrote it -- the same words the cell that opened it read,
// so tapping 2026-11-08 第5期 下 氛围感聊天传声筒纯享 plays exactly that. Only a
// title the plugin left empty falls back to 第 N 集.
func mobileDPEpSub(ep plugin.EpisodeItem) string {
	if t := strings.TrimSpace(ep.Title); t != "" {
		return t
	}
	if ep.Number > 0 {
		return "第 " + strconv.Itoa(ep.Number) + " 集"
	}
	return ""
}
