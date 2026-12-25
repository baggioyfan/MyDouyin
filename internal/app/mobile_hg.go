package app

import (
	"context"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/hg"
)

// The phone's 红果 roots. Each one fetches through the same hg.Service the
// desktop does and maps what comes back to mobileItem -- the layout is
// mobileGrid's or mobileStreamFeed's, never one of its own.
//
// They keep their own list state rather than reading the desktop's (hgApp's
// discPages/rankItems/...): those are bound to the desktop's columns and
// scroll positions, and sharing a cursor between a 1280-wide window and a
// phone would make the two fight over what page comes next.

const mobileHGChannel = "推荐"

// mobHGState is 红果's page state on the phone.
type mobHGState struct {
	discover              mobList
	rank                  mobList
	newRel                mobList
	track                 mobList
	filter                mobList
	feed                  mobPager
	rankScroll, newScroll ui.ScrollState
	filtScroll            ui.ScrollState

	rankContent, rankBoard string
	newDate                string
	trackFavs              bool // true: 我的追剧, false: 最近观看
	trackEdit              bool // 管理: a tap on a 最近观看 card removes it

	// The player drawer's 简介 (#356): the series the pane holds, read once
	// per series off the frame.
	infoTab  bool
	infoFor  string
	info     hg.Series
	infoBusy bool
	infoErr  string

	// 分类: the dimensions 红果 offers, what is picked in each, and the results.
	// The panel is read once and kept: 红果's own filter page does the same,
	// and reading it again per genre only swaps one list of pills for another
	// while the results keep coming.
	filtRows   []hg.FilterRow
	filtSel    map[string]string
	filtOn     bool
	filtLoaded bool
	filtErr    string

	// The series page's episodes: kept for the one series open, so a rebuild
	// does not ask again and a second series does not read the first's list.
	// detailSeasons are the seasons the title comes in, and detailGroup which
	// thirty-episode range its page shows -- the desktop's分页, on a phone.
	detailFor     string
	detailEps     []hg.Episode
	detailSeasons []hg.Season
	detailGroup   int
	detailLoading bool
	detailErr     string
}

var mobHG mobHGState

// detailSnapshot is the series page's episodes, for the series asked about. A
// page for another series reads as empty, so it asks for its own.
func (h *mobHGState) detailSnapshot(id string) ([]hg.Episode, bool, string) {
	if h.detailFor != id {
		return nil, false, ""
	}
	return h.detailEps, h.detailLoading, h.detailErr
}

// mobileHGDetailLoad reads a series' episodes for its page, once per series,
// with the seasons the title comes in: the page shows 第几季 above the
// episodes, so the two arrive together.
func (a *app) mobileHGDetailLoad(s hg.Series) {
	if mobHG.detailFor == s.ID && (mobHG.detailLoading || len(mobHG.detailEps) > 0) {
		return
	}
	if mobHG.detailFor != s.ID {
		// Another title: its own seasons and its own ranges, not the last one's.
		mobHG.detailSeasons, mobHG.detailGroup = nil, 0
	}
	mobHG.detailFor, mobHG.detailLoading = s.ID, true
	mobHG.detailEps, mobHG.detailErr = nil, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		eps, err := a.mobileHGEpisodes(ctx, s)
		seasons, _ := a.mobileHGSeasons(ctx, s)
		a.post(func() {
			if mobHG.detailFor != s.ID {
				return
			}
			mobHG.detailLoading = false
			// A season's own id answers with the one season it is, where the
			// title answered with all of them: a list of one is no choice, so
			// what the page already has of them stays.
			if len(seasons) > 1 {
				mobHG.detailSeasons = seasons
			}
			if err != nil {
				mobHG.detailErr = err.Error()
			} else {
				mobHG.detailEps = eps
				// The page opens its 选集 where the watching was: a title half
				// watched says 继续播放 第 34 集 at the top, and a grid sitting
				// on another range under it would be a contradiction. Only the
				// first read does this -- a range picked by hand is kept.
				if mobHG.detailGroup == 0 {
					if i, _, ok := a.mobileDetailResume(&s, eps); ok {
						mobHG.detailGroup = i / mobHGDetailGroupSize
					}
				}
			}
			a.redraw()
		})
	}()
}

// mobileHGSeasons is the seasons a title comes in, or nothing when the service
// keeps no such list. The error is for the caller that shows a row of them: one
// that failed to read is asked again later rather than looking like a title of
// a single season.
func (a *app) mobileHGSeasons(ctx context.Context, s hg.Series) ([]hg.Season, error) {
	h := a.ensureHG()
	if h == nil || h.svc == nil {
		return nil, mobileHGNotReady(h)
	}
	return h.svc.Seasons(ctx, s.ID)
}

// mobileHGSeasonSwitch moves the page to another season of the same title: a
// series id of its own, the shelf page otherwise unchanged.
func (a *app) mobileHGSeasonSwitch(s *hg.Series, sn hg.Season) {
	next := hg.Series{
		ID:            sn.SeriesID,
		Title:         hgFirstNonEmpty(sn.Title, s.Title),
		CoverURL:      hgFirstNonEmpty(sn.CoverURL, s.CoverURL),
		EpisodeCount:  sn.EpisodeCount,
		ReleaseStatus: sn.ReleaseStatus,
		StatusText:    sn.StatusText,
	}
	mob.detail = &next
	mobHG.detailGroup = 0
	a.mobileHGDetailLoad(next)
	a.redraw()
}

// mobileHGRoot draws the root the bottom bar is on.
func (a *app) mobileHGRoot(c *ui.Context, key string) {
	switch key {
	case "discover":
		a.mobileHGFeed(c)
	case "rank":
		a.mobileHGRank(c)
	case "new":
		a.mobileHGNew(c)
	case "track":
		a.mobileHGTrack(c)
	case "filter":
		a.mobileHGFilter(c)
	default:
		a.mobilePlaceholder(c, "红果 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileHGWallToggle is the 列表/网格 switch the poster walls keep (#689):
// what the pill says is where a tap goes, and the choice is kept in the
// settings, so the next launch opens the wall the way it was left.
func (a *app) mobileHGWallToggle(c *ui.Context) {
	ui.Row(c.Key("mob-hg-wall-bar")).Width(mobContentW()-mobS(32)).Padding(mobS(4), mobS(16)).
		Justify(ui.End).Children(func() {
		ui.Row(c.Key("mob-hg-wall-toggle")).Height(mobS(28)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
			AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.08)).OnClick(func() {
			a.hgCompactList = !a.hgCompactList
			a.saveSettings()
			a.redraw()
		}).Children(func() {
			label := "列表"
			if a.hgCompactList {
				label = "网格"
			}
			ui.Text(c, label).FontSize(mobS(12)).TextColor(mobRail)
		})
	})
}

// mobileHGWall is 榜单, 上新 and 筛选's series wall: the grid of 3:4 posters,
// or the compact list the switch (#689) asks for. The shape is the posters'
// own either way -- the list keeps the same 3:4 at a fixed width.
func (a *app) mobileHGWall(c *ui.Context, items []mobileItem, im *images, st *ui.ScrollState) {
	if a.hgCompactList {
		mobileGridList(c, items, im, st, mobCovers34)
		return
	}
	mobileGrid(c, items, im, st, mobCovers34)
}

// mobileHGFilter is 分类: one pill row per dimension 红果 offers, over the
// series that match. 红果 builds the panel per genre, so picking a genre is
// what asks for the rest of the dimensions again.
func (a *app) mobileHGFilter(c *ui.Context) {
	h := a.ensureHG()
	if h.svc == nil {
		a.mobileError(c, mobileHGNotReady(h).Error(), func() { a.redraw() })
		return
	}
	ui.Column(c.Key("mob-hg-filter")).Grow(1).Children(func() {
		switch {
		case mobHG.filtErr != "" && len(mobHG.filtRows) == 0:
			a.mobileError(c, mobHG.filtErr, func() {
				mobHG.filtErr, mobHG.filtOn = "", false
				a.redraw()
			})
			return
		case !mobHG.filtLoaded:
			a.mobileLoading(c, "正在加载分类…")
			a.mobileHGLoadFilterPanel(h)
			return
		}
		for i := range mobHG.filtRows {
			row := mobHG.filtRows[i]
			opts := row.Options
			// The panel leads each row with its no-choice pill (全部主题, value
			// empty -- mapFilterRows puts it there). The phone writes the row's
			// own name in front instead, so that pill is left out: with none of
			// the dimension's chips picked the list is its 全部.
			if len(opts) > 0 && opts[0].Value == "" {
				opts = opts[1:]
			}
			if len(opts) == 0 {
				continue
			}
			labels := make([]string, len(opts))
			active := -1
			for j, opt := range opts {
				labels[j] = opt.Name
				if v, ok := mobHG.filtSel[row.Key]; ok && v != "" && v == opt.Value {
					active = j
				}
			}
			name := strings.TrimPrefix(row.Name, "全部")
			if name == "" {
				name = row.Name
			}
			key, dim := "hg-"+row.Key, row.Key
			a.mobileFilterRow(c, key, name, labels, active, func(j int) {
				if j < 0 || j >= len(opts) {
					return
				}
				if mobHG.filtSel[dim] == opts[j].Value {
					// A second tap on the picked chip takes the row back to 全部.
					mobHG.filtSel[dim] = ""
				} else {
					mobHG.filtSel[dim] = opts[j].Value
				}
				mobHG.filter.reset()
				a.redraw()
			})
		}
		a.mobileHGWallToggle(c)
		a.mobilePagedGrid(c, &mobHG.filter, &mobHG.filtScroll, "正在加载…", a.mobileHGFilterPage, a.mobileHGWall)
	})
}

// mobileHGLoadFilterPanel reads the dimensions once. filtOn keeps a frame that
// is still waiting from asking again.
func (a *app) mobileHGLoadFilterPanel(h *hgApp) {
	if mobHG.filtOn {
		return
	}
	mobHG.filtOn = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rows, err := h.svc.ShortFilterPanel(ctx, "")
		a.post(func() {
			mobHG.filtOn = false
			if err != nil {
				mobHG.filtErr = err.Error()
				a.redraw()
				return
			}
			mobHG.filtLoaded = true
			mobHG.filtRows = rows
			if mobHG.filtSel == nil {
				mobHG.filtSel = map[string]string{}
			}
			for _, row := range rows {
				if _, ok := mobHG.filtSel[row.Key]; ok {
					continue
				}
				for _, opt := range row.Options {
					if opt.Selected {
						mobHG.filtSel[row.Key] = opt.Value
						break
					}
				}
			}
			a.redraw()
		})
	}()
}

func (a *app) mobileHGFilterPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	h := a.ensureHG()
	if h.svc == nil {
		return nil, "", false, mobileHGNotReady(h)
	}
	p, err := h.svc.ShortFilter(ctx, mobHG.filtSel["genre"], maps.Clone(mobHG.filtSel), cursor)
	if err != nil {
		return nil, "", false, err
	}
	return a.mobileHGItems(p.Items), p.Cursor, p.HasMore, nil
}

// mobileHGFeed is 发现: the full-screen swipe feed over Discover's pages.
func (a *app) mobileHGFeed(c *ui.Context) {
	im := a.mobileImages()
	loading, errMsg, items, loaded, more, cursor := mobHG.discover.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobHG.discover, "", a.mobileHGDiscoverPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobHG.discover.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载推荐…")
		return
	}
	// 发现 is a wall of dramas, each opening its own page: nothing plays where
	// it stands, so the pager has no feed to walk (nil). A pull on its first
	// page asks for another run of the wall: a recommendation has no end to
	// walk to, so without this the same dramas stayed on it for good.
	if idx := a.mobileStreamFeed(c, items, im, &mobHG.feed, nil, a.mobileHGDiscoverRefresh); more && !loading && cursor != "" &&
		idx >= len(items)-3 {
		mobileFetch(a, &mobHG.discover, cursor, a.mobileHGDiscoverPage)
	}
}

// mobileHGDiscoverRefresh is what a pull on 发现's first page does: another
// batch, in place of the one it shows.
//
// 发现's head is fixed: the first call carries offset 0 and no seed of any
// kind, so asking for it again answers the same dramas -- a pull that started
// over looked like it had done nothing at all (2026-12-06, 刷新出一样的视频).
// Another batch therefore comes from the walk the wall had already got to: the
// cursor the last page left is the next run of the recommendation, and taking
// it as the wall's new head is what 换一批 means here.
func (a *app) mobileHGDiscoverRefresh() {
	if cursor, ok := mobileHGDiscoverNextRun(); ok {
		mobileFetchReplacing(a, &mobHG.discover, cursor, a.mobileHGDiscoverMore)
	} else {
		// The walk ran out: the head is all that is left to show.
		mobHG.discover.reset()
	}
	mobHG.feed.at = ui.Point{}
	a.redraw()
}

// mobileHGDiscoverNextRun is the batch a pull takes: the cursor the wall's last
// page left behind. ok is false when the recommendation has no next page, which
// leaves the head as the only run to show.
func mobileHGDiscoverNextRun() (cursor string, ok bool) {
	_, _, _, _, more, cursor := mobHG.discover.snapshot()
	return cursor, more && cursor != ""
}

// mobileHGDiscoverMore takes another batch for the wall, and, at the end of the
// recommendation, the head again rather than nothing: an empty answer would
// leave the wall empty with no way back to it.
func (a *app) mobileHGDiscoverMore(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	items, next, more, err := a.mobileHGDiscoverPage(ctx, cursor)
	if err == nil && len(items) == 0 && cursor != "" {
		return a.mobileHGDiscoverPage(ctx, "")
	}
	return items, next, more, err
}

func (a *app) mobileHGDiscoverPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	h := a.ensureHG()
	if h.svc == nil {
		return nil, "", false, mobileHGNotReady(h)
	}
	p, err := h.svc.Discover(ctx, mobileHGChannel, cursor)
	if err != nil {
		return nil, "", false, err
	}
	items := a.mobileHGItems(p.Items)
	// 发现 plays on the tap: the native feed starts the drama there, and
	// opening a page first is the desktop's shape, not a phone's.
	for i := range items {
		if i < len(p.Items) {
			items[i].open = a.mobileHGFeedTap(p.Items[i])
		}
	}
	return items, p.Cursor, p.HasMore, nil
}

// mobileHGFeedTap plays a drama from its first episode.
func (a *app) mobileHGFeedTap(s hg.Series) func() {
	return func() {
		a.mobilePlayStart(a.mobileHGFeedPlay(s), s.Title, "")
	}
}

// mobileHGRank is 榜单: the rank board's series as a grid, the place each one
// holds written on its poster.
func (a *app) mobileHGRank(c *ui.Context) {
	im := a.mobileImages()
	loading, errMsg, items, loaded, _, _ := mobHG.rank.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobHG.rank, "", a.mobileHGRankPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobHG.rank.reset()
			a.redraw()
		})
	case len(items) == 0:
		a.mobileLoading(c, "正在加载榜单…")
	default:
		ui.Column(c.Key("mob-hg-rank")).Grow(1).Children(func() {
			a.mobileHGWallToggle(c)
			a.mobileHGWall(c, items, im, &mobHG.rankScroll)
		})
	}
}

func (a *app) mobileHGRankPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	h := a.ensureHG()
	if h.svc == nil {
		return nil, "", false, mobileHGNotReady(h)
	}
	p, err := h.svc.ShortRank(ctx, mobHG.rankContent, mobHG.rankBoard, cursor)
	if err != nil {
		return nil, "", false, err
	}
	// The board the client picked is the one its next page belongs to.
	if p.Content != "" {
		mobHG.rankContent = p.Content
	}
	if p.Board != "" {
		mobHG.rankBoard = p.Board
	}
	items := make([]mobileItem, 0, len(p.Items))
	for i, it := range p.Items {
		s := hg.Series{
			ID: it.SeriesID, Title: it.Title, CoverURL: it.CoverURL,
			Score: it.Score, EpisodeCount: it.EpisodeCount, Abstract: it.Intro,
		}
		badge := strconv.Itoa(it.Position)
		if it.EpisodeCount > 0 {
			badge = strconv.Itoa(it.Position) + " · " + strconv.Itoa(it.EpisodeCount) + " 集"
		}
		items = append(items, mobileItem{
			key:   it.SeriesID + "-" + strconv.Itoa(i),
			cover: it.CoverURL,
			title: it.Title,
			desc:  it.Actor,
			badge: badge,
			open:  a.mobileSeriesOpener(s),
		})
	}
	return items, p.Cursor, p.HasMore, nil
}

// mobileHGNew is 上新: the day's new series. The client answers with the days
// it offers, so the first call takes today's from that list and asks again.
func (a *app) mobileHGNew(c *ui.Context) {
	im := a.mobileImages()
	loading, errMsg, items, loaded, _, _ := mobHG.newRel.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobHG.newRel, "", a.mobileHGNewPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobHG.newRel.reset()
			a.redraw()
		})
	case len(items) == 0:
		a.mobileLoading(c, "正在加载上新…")
	default:
		ui.Column(c.Key("mob-hg-new")).Grow(1).Children(func() {
			a.mobileHGWallToggle(c)
			a.mobileHGWall(c, items, im, &mobHG.newScroll)
		})
	}
}

func (a *app) mobileHGNewPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	h := a.ensureHG()
	if h.svc == nil {
		return nil, "", false, mobileHGNotReady(h)
	}
	p, err := h.svc.NewReleases(ctx, mobHG.newDate, cursor)
	if err != nil {
		return nil, "", false, err
	}
	if cursor == "" && len(p.Items) == 0 && len(p.Days) > 0 {
		// No date given: the client lists the days first, so take the first.
		next := p.Days[0].Date
		if next != "" && next != mobHG.newDate {
			mobHG.newDate = next
			q, err := h.svc.NewReleases(ctx, next, "")
			if err != nil {
				return nil, "", false, err
			}
			p = q
		}
	}
	return a.mobileHGItems(p.Items), p.Cursor, p.HasMore, nil
}

// mobileHGTrack is 追剧: what this phone has watched and kept, from the same
// history store the desktop writes.
func (a *app) mobileHGTrack(c *ui.Context) {
	im := a.mobileImages()
	h := a.ensureHG()
	var entries []hg.WatchEntry
	if h.hist != nil {
		if mobHG.trackFavs {
			entries = h.hist.Favorites()
		} else {
			entries = h.hist.Recent()
		}
	}
	if len(entries) == 0 {
		a.mobilePlaceholder(c, "还没有追剧", "看过的剧集会出现在这里")
		return
	}
	ui.Column(c.Key("mob-hg-track")).Width(mobContentW()).Grow(1).Gap(mobS(10)).Children(func() {
		// 管理: a tap on a 最近观看 card then takes the record out of the
		// list (the way the desktop's 删除记录 does), instead of opening it.
		if !mobHG.trackFavs {
			ui.Row(c).Width(mobContentW()).AlignItems(ui.Center).Children(func() {
				ui.Box(c.Key("mob-hg-track-gap")).Grow(1)
				ui.Row(c.Key("mob-hg-track-edit")).Height(mobS(30)).Padding(0, mobS(14)).
					Radius(mobS(mobRadChip)).AlignItems(ui.Center).Background(pal.raised).
					OnClick(func() {
						mobHG.trackEdit = !mobHG.trackEdit
						a.redraw()
					}).Children(func() {
					ui.Text(c, onOff(mobHG.trackEdit, "完成", "管理")).FontSize(mobS(12.5)).TextColor(pal.strong)
				})
			})
		}
		items := make([]mobileItem, 0, len(entries))
		for i := range entries {
			e := entries[i]
			s := hg.Series{ID: e.SeriesID, Title: e.Title, CoverURL: e.CoverURL, EpisodeCount: e.EpisodeCount}
			badge := ""
			switch {
			case !mobHG.trackFavs && hgSeriesDone(e):
				badge = "已看完"
			case e.EpisodeIndex > 0:
				badge = "看到第 " + strconv.Itoa(e.EpisodeIndex) + " 集"
			}
			desc := e.UpdatedAt.Format("01-02 15:04")
			open := a.mobileSeriesOpener(s)
			if !mobHG.trackFavs && mobHG.trackEdit {
				desc, open = "点按删除这条记录", a.mobileHGHistoryRemover(e.SeriesID)
			}
			items = append(items, mobileItem{
				key:   e.SeriesID + "-" + strconv.Itoa(i),
				cover: e.CoverURL,
				title: e.Title,
				desc:  desc,
				badge: badge,
				open:  open,
			})
		}
		mobileGrid(c, items, im, nil, mobCovers34)
	})
}

// mobileHGHistoryRemover takes a series out of 最近观看 on this phone (#348,
// as the desktop's 删除记录): the local record is gone, a followed series
// stays followed, and playing it again lists it anew.
func (a *app) mobileHGHistoryRemover(seriesID string) func() {
	return func() {
		a.hgRemoveHistory(seriesID, false)
		a.redraw()
	}
}

// mobileHGShownSeries is the series with what the full detail read added: the
// card a feed handed in is shallow, so the 简介, score and 番茄原著 link come
// from the series GetSeries answered.
func (a *app) mobileHGShownSeries(s hg.Series) hg.Series {
	if mobHG.info.ID == s.ID {
		return mergeHGSeries(s, mobHG.info)
	}
	return s
}

// mobileHGOpenNovel jumps from a video's 番茄原著 to the book in MyFanqie:
// the phone's own book page is pushed over 番茄's roots, and the video detail
// under it is put away so back from the book lands on MyFanqie's shelf.
func (a *app) mobileHGOpenNovel(n *hg.RelatedNovel, fallbackTitle string) {
	if n == nil {
		return
	}
	bookID := strings.TrimSpace(n.BookID)
	if bookID == "" {
		return
	}
	title := hgFirstNonEmpty(n.Title, n.ShortTitle, fallbackTitle)
	cover := strings.TrimSpace(n.CoverURL)
	if mobPlay.open {
		a.mobilePlayClose()
	}
	mob.detail = nil
	a.switchMode(modeFanqie)
	a.mobileFQOpenBookPage(fq.BuiltinSourceID, bookID, title, cover)
	a.redraw()
}

// mobileHGNovelCard is the 番茄原著 card a video's detail page and 简介 pane
// carry: the novel's cover, title, status/tags and the way into MyFanqie where
// it is actually read. No novel linked to the series means no card at all.
func (a *app) mobileHGNovelCard(c *ui.Context, novel *hg.RelatedNovel, fallbackTitle string, width float32) {
	if novel == nil {
		return
	}
	bookID := strings.TrimSpace(novel.BookID)
	if bookID == "" {
		return
	}
	title := hgFirstNonEmpty(novel.ShortTitle, novel.Title, fallbackTitle)
	fullTitle := hgFirstNonEmpty(novel.Title, novel.ShortTitle, fallbackTitle)
	var meta []string
	if st := hgNovelStatusText(novel.Status); st != "" {
		meta = append(meta, st)
	}
	if novel.Reads > 0 {
		meta = append(meta, mobileCount(int(novel.Reads)))
	}
	for i, tag := range novel.Tags {
		if i >= 3 {
			break
		}
		if t := strings.TrimSpace(tag); t != "" {
			meta = append(meta, t)
		}
	}
	ui.Row(c.Key("mob-hg-novel")).Width(width).Padding(mobS(10), mobS(10)).
		Gap(mobS(10)).Radius(mobS(mobRadTile)).AlignItems(ui.Center).
		Background(pal.raised).Border(1, pal.hairline).
		OnClick(func() { a.mobileHGOpenNovel(novel, fullTitle) }).Children(func() {
		ui.Box(c).Size(mobS(38), mobS(50)).Radius(mobS(mobRadBadge)).Clip().
			Background(fanqieAccent.Alpha(0.12)).Children(func() {
			mobileCoverArt(c, novel.CoverURL, fullTitle, a.mobileImages(), mobS(18))
		})
		ui.Column(c).Grow(1).Gap(mobS(3)).Children(func() {
			ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Height(mobS(18)).Padding(0, mobS(6)).Radius(mobS(mobRadBadge)).
					Background(fanqieAccent.Alpha(0.16)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "番茄原著").FontSize(mobS(10.5)).FontWeight(600).
						TextColor(fanqieAccent).SingleLine()
				})
				ui.Text(c, title).FontSize(mobS(13.5)).FontWeight(600).
					TextColor(pal.strong).SingleLine()
			})
			if len(meta) > 0 {
				ui.Text(c, strings.Join(meta, " · ")).FontSize(mobS(11.5)).
					TextColor(pal.muted).SingleLine()
			}
		})
		ui.Row(c).Height(mobS(30)).Padding(0, mobS(10)).Radius(mobS(mobRadChip)).
			Background(fanqieAccent.Alpha(0.14)).Border(1, fanqieAccent.Alpha(0.35)).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, "阅读原著").FontSize(mobS(12)).FontWeight(600).
				TextColor(fanqieAccent).SingleLine()
		})
	})
}

// mobileHGInfoEnsure reads a series' 简介 once, for the pane the player's
// drawer shows. A play from a feed card or a season carries a shallow series,
// so the synopsis, score, tags and cast ask the service for the whole of it.
func (a *app) mobileHGInfoEnsure(id string) {
	if id == "" || mobHG.infoFor == id {
		return
	}
	h := a.ensureHG()
	if h == nil || h.svc == nil {
		return
	}
	mobHG.infoFor, mobHG.infoBusy, mobHG.infoErr, mobHG.info = id, true, "", hg.Series{}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		s, err := h.svc.GetSeries(ctx, id)
		a.post(func() {
			mobHG.infoBusy = false
			if err != nil {
				mobHG.infoErr = err.Error()
			} else {
				mobHG.info = s
			}
			a.redraw()
		})
	}()
}

// mobileHGInfoBody is the drawer's 简介 pane, the 基本信息 of Hongguo's
// detail page on a phone's sheet: the three stats, the synopsis in full, the
// tags and the cast, in the sheet's own dark palette.
func (a *app) mobileHGInfoBody(c *ui.Context, s hg.Series) {
	ui.Scroll(c.Key("mob-hg-info")).Grow(1).Gap(mobS(12)).Children(func() {
		switch {
		case mobHG.infoBusy && mobHG.info.ID == "":
			ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "正在读取简介…").FontSize(mobS(13)).TextColor(mobDim)
			})
		case mobHG.infoErr != "" && mobHG.info.ID == "":
			ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "简介读取失败："+mobHG.infoErr).FontSize(mobS(13)).TextColor(mobDim).MaxLines(3).TextAlign(ui.Center)
			})
		default:
			if mobHG.info.ID == s.ID {
				s = mobHG.info
			}
			ui.Row(c).Gap(mobS(8)).Children(func() {
				stat := func(value, label string) {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(mobS(10), mobS(6)).Gap(mobS(3)).
						Radius(mobS(10)).AlignItems(ui.Center).Background(mobileMenuPlate).Children(func() {
						ui.Text(c, value).FontSize(mobS(15)).FontWeight(700).TextColor(white).SingleLine()
						ui.Text(c, label).FontSize(mobS(11.5)).TextColor(mobDim).SingleLine()
					})
				}
				stat(hgFirstNonEmpty(s.Score, "暂无"), "评分")
				stat(onOff(s.FollowCount > 0, mobileCount(int(s.FollowCount)), "—"), "追剧")
				stat(hgFirstNonEmpty(s.DisplayStatus(), "—"), "集数")
			})
			ui.Text(c, "基本信息").FontSize(mobS(13.5)).FontWeight(600).TextColor(white)
			ui.Text(c, hgFirstNonEmpty(strings.TrimSpace(s.Abstract), "暂无简介")).
				FontSize(mobS(13)).TextColor(onOff(s.Abstract != "", white, mobDim))
			if tags := hgSeriesTags(s); len(tags) > 0 {
				ui.ScrollHorizontal(c.Key("mob-hg-info-tags")).Height(mobS(30)).Gap(mobS(6)).
					AlignItems(ui.Center).Children(func() {
					for _, tag := range tags {
						ui.Row(c).Height(mobS(24)).Padding(0, mobS(10)).Radius(mobS(mobRadChip)).
							AlignItems(ui.Center).Background(mobileMenuPlate).Children(func() {
							ui.Text(c, tag).FontSize(mobS(11.5)).TextColor(mobDim).SingleLine()
						})
					}
				})
			}
			if len(s.Actors) > 0 {
				ui.Text(c, "主演："+strings.Join(s.Actors, "、")).FontSize(mobS(12.5)).TextColor(mobDim)
			}
			if novel := s.RelatedNovel; novel != nil {
				a.mobileHGNovelCard(c, novel, s.Title, mobContentW()-mobS(32))
			}
		}
	})
}

// mobileSeriesOpener is what a tap on a series does: open its page over the
// frame. It reads a.redraw rather than the build's context so the fetchers,
// which run off the frame's goroutine, can make one too.
func (a *app) mobileSeriesOpener(s hg.Series) func() {
	return func() {
		open := s
		mob.detail = &open
		a.redraw()
	}
}

// mobileHGItems maps the series a client returns to the page's items.
func (a *app) mobileHGItems(list []hg.Series) []mobileItem {
	items := make([]mobileItem, 0, len(list))
	for i := range list {
		s := list[i]
		badge := ""
		if s.EpisodeCount > 0 {
			badge = strconv.Itoa(s.EpisodeCount) + " 集"
		}
		author := ""
		if s.Category != "" {
			author = "@" + s.Category
		} else if len(s.Actors) > 0 {
			author = "@" + s.Actors[0]
		}
		items = append(items, mobileItem{
			key:    s.ID,
			cover:  s.CoverURL,
			title:  s.Title,
			desc:   s.Abstract,
			badge:  badge,
			author: author,
			open:   a.mobileSeriesOpener(s),
		})
	}
	return items
}

// mobileHGNotReady is the error a 红果 root reports when its client failed to
// come up: the reason hgApp carries, or a plain one.
func mobileHGNotReady(h *hgApp) error {
	if h != nil && h.err != "" {
		return fmt.Errorf("%s", h.err)
	}
	return fmt.Errorf("红果客户端未就绪")
}
