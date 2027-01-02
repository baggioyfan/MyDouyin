package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/plugin"
	"douyin/internal/tvbox"
)

// 手机搜索：当前源里的关键词搜索。
//
// The desktop's 引力场 is a search hub drawn around a pointer -- covers orbit
// the field and every source answers at once. A phone has no pointer and one
// column, so this is the page native apps draw instead: a field at the top, the
// source's own results under it, two covers a row, a tap plays.
//
// The service calls are the desktop's, unchanged: the phone only adds the field
// that was missing.
var mobSearch struct {
	open   bool
	query  string
	input  ui.Handle
	list   mobList
	scroll ui.ScrollState
	mode   appMode // the source it was opened on, so switching cannot move it

	// focus asks for the keyboard once per opening. AutoFocus on every build
	// would take the field back whenever a tap moved focus elsewhere.
	focus bool

	// 抖音 and TikTok search through a pager that walks its own pages, so the
	// walk is kept here: "" starts it over, every later page is its next step.
	pager dy.Pager[dy.Video]
}

// TVBox asks its subscription at once: one word goes to every site that can
// search, and each answer goes up as it arrives. That is not a page the list
// can hold -- it is a stream -- so it has its own state and the grid is built
// from it, merged by title so five sites selling the same series are one poster.
type mobTVSearchState struct {
	gen   int
	q     string
	hits  []tvbox.SearchHit
	run   bool
	done  int
	total int
	err   string

	// merged is MergeSearchHits over hits, rebuilt when hits or q changed.
	merged    []tvbox.MergedVod
	mergedFor int
	mergedQ   string
}

var mobTVSearch mobTVSearchState

// reset drops what a search found and stops its callbacks: gen moves on, so
// answers still in flight land on nobody.
func (s *mobTVSearchState) reset() {
	*s = mobTVSearchState{gen: s.gen + 1}
}

// mobileSearchShow opens the field on the source in use, empty.
func (a *app) mobileSearchShow() {
	mobSearch.open = true
	mobSearch.mode = a.mode
	mobSearch.query = ""
	mobSearch.pager = nil
	mobSearch.focus = true
	mobSearch.list.reset()
	mobSearch.scroll = ui.ScrollState{}
	mobTVSearch.reset()
	a.redraw()
}

// mobileSearchHide drops the page and what it found.
func (a *app) mobileSearchHide() {
	mobSearch.open = false
	mobSearch.pager = nil
	mobSearch.list.reset()
	mobTVSearch.reset()
}

// mobileSearchRun asks the source for what the field says. The list starts over
// so a second word does not append to the first one's results.
func (a *app) mobileSearchRun() {
	q := strings.TrimSpace(mobSearch.query)
	mobSearch.pager = nil
	mobSearch.list.reset()
	if q == "" {
		a.redraw()
		return
	}
	// Whatever the source, a search lands in the log; the cloud round takes
	// it on its 15-minute or exit pass, not one request per word.
	a.mobileSyncChanged()
	if mobSearch.mode == modeTVBox {
		a.mobileTVSearchStart(q)
		a.redraw()
		return
	}
	// Every mobile search lands in the hub's recent-search log -- TVBox
	// records its own inside mobileTVSearchStart, the rest record here --
	// so the history the field shows empty is the same one everywhere.
	if a.hub != nil {
		a.hub.RecordSearch(q, modeHubSource(mobSearch.mode))
	}
	mobileFetch(a, &mobSearch.list, "", a.mobileSearchPage(q))
	a.redraw()
}

// mobileTVSearchStart asks every searchable site of the subscription at once.
// Answers arrive per site, so the frame is redrawn as they do rather than
// waiting for the slowest one.
func (a *app) mobileTVSearchStart(q string) {
	mobTVSearch.reset()
	gen := mobTVSearch.gen
	mobTVSearch.q = q

	t := a.ensureTV()
	if t == nil || t.svc == nil || t.loaded == nil {
		if t != nil {
			a.tvEnsureActiveLoaded()
		}
		mobTVSearch.err = "订阅还没载入完，等片源出来再搜一次"
		return
	}
	sites := t.searchSites(tvSearchMaxSites)
	if len(sites) == 0 {
		mobTVSearch.err = "这个订阅里没有能搜索的站"
		return
	}
	mobTVSearch.total = len(sites)
	mobTVSearch.run = true
	if a.hub != nil {
		a.hub.RecordSearch(q, hub.TVBox)
	}
	svc := t.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), tvSearchTimeout)
		defer cancel()
		svc.SearchSites(ctx, sites, q, func(h tvbox.SearchHit) {
			a.post(func() {
				if mobTVSearch.gen != gen {
					return
				}
				mobTVSearch.done++
				if len(h.Items) > 0 {
					h.Items = tvTagSite(h.Items, tvbox.Site{Key: h.SiteKey, Name: h.SiteName})
					mobTVSearch.hits = append(mobTVSearch.hits, h)
				}
				a.redraw()
			})
		})
		a.post(func() {
			if mobTVSearch.gen == gen {
				mobTVSearch.run = false
				a.redraw()
			}
		})
	}()
}

// mobileSearchPage is one page of the source's answer to q, in the shape every
// paged grid already takes.
func (a *app) mobileSearchPage(q string) func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	mode := mobSearch.mode
	return func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		if mode.isPlugin() && mode.pluginID() == "comic" {
			return a.mobileComicSearchPage(q)(ctx, cursor)
		}
		switch mode {
		case modePlugin:
			// 懂片帝 answers from its catalog call: the plugin's own search is
			// a browse with a query, one page at a time.
			p := a.ensureActivePlugin()
			if p == nil || p.inst == nil {
				return nil, "", false, errMobileDPNoPlugin
			}
			page := 1
			if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
				page = n
			}
			res, err := p.inst.BrowseCatalog(ctx, plugin.BrowseQuery{
				Query: q, Page: page, Limit: 24,
			})
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileDPItems(res.Cards), strconv.Itoa(page + 1), res.HasMore, nil

		case modeXimalaya:
			return a.mobileXmSearchInGlobal(ctx, q)

		case modeLive:
			l := a.ensureLive()
			if l == nil || l.hub == nil {
				return nil, "", false, fmt.Errorf("直播还没就绪")
			}
			// The rooms answer in one page: a search across four platforms has
			// no cursor, and a re-run is what refreshes it.
			res, err := l.hub.Search(ctx, q, "")
			if err != nil && len(res) == 0 {
				return nil, "", false, err
			}
			return a.mobileLIVEItems(res), "", false, nil

		case modeDouyin:
			if a.c == nil {
				return nil, "", false, fmt.Errorf("抖音客户端未就绪")
			}
			if cursor == "" || mobSearch.pager == nil {
				mobSearch.pager = a.c.Search(q, dy.SearchFilter{})
			}
			vids, err := mobSearch.pager()
			if err != nil {
				return nil, "", false, err
			}
			// An empty page is the end of the list: the pager keeps no word of it.
			return a.mobileDYItems(vids), "next", len(vids) > 0, nil

		case modeTikTok:
			if a.tt == nil {
				return nil, "", false, fmt.Errorf("TikTok 客户端未就绪")
			}
			if cursor == "" || mobSearch.pager == nil {
				mobSearch.pager = a.tt.Search(q)
			}
			vids, err := mobSearch.pager()
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileTTItems(vids), "next", len(vids) > 0, nil

		case modeBili:
			b := a.ensureBili()
			if b == nil || b.svc == nil {
				return nil, "", false, fmt.Errorf("B站客户端未就绪")
			}
			page := 1
			if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
				page = n
			}
			vids, more, err := b.svc.Search(ctx, q, page)
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileBiliItems(vids), strconv.Itoa(page + 1), more, nil

		case modeYouTube:
			y := a.ensureYT()
			if y == nil || y.svc == nil {
				return nil, "", false, fmt.Errorf("YouTube 客户端未就绪")
			}
			p, err := y.svc.Search(ctx, q, cursor)
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileYTItems(p), p.Continuation, p.HasMore, nil

		case modeHongguo:
			h := a.ensureHG()
			if h == nil || h.svc == nil {
				return nil, "", false, fmt.Errorf("红果客户端未就绪")
			}
			p, err := h.svc.Search(ctx, q, cursor, hg.SearchAll)
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileHGItems(p.Items), p.Cursor, p.HasMore, nil

		case modeRenren:
			r := a.ensureRR()
			if r == nil || r.svc == nil {
				return nil, "", false, fmt.Errorf("人人客户端未就绪")
			}
			p, err := r.svc.Search(ctx, q, cursor, 20)
			if err != nil {
				return nil, "", false, err
			}
			return a.mobileRRItems(p.Items), p.NextCursor, p.HasMore, nil

		case modeFanqie:
			svc, notReady := a.mobileFQSvc()
			if svc == nil {
				return nil, "", false, fmt.Errorf("%s", notReady)
			}
			off := 0
			if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
				off = n
			}
			p, err := svc.Search(ctx, q, off, 20)
			if err != nil {
				return nil, "", false, err
			}
			if p == nil {
				return nil, "", false, nil
			}
			next := ""
			if p.HasMore && len(p.Items) > 0 {
				next = strconv.Itoa(off + len(p.Items))
			}
			return a.mobileFQItems(p.Items), next, p.HasMore, nil
		}
		return nil, "", false, fmt.Errorf("%s 没有搜索", mode.String())
	}
}

// mobileSearchable says whether the source in use has a search to open. TVBox
// has one, but it is not a page call: it asks every site of the subscription
// at once, which mobileTVSearchStart does.
func mobileSearchable(mode appMode) bool {
	if mode.isPlugin() {
		return true
	}
	switch mode {
	case modeDouyin, modeTikTok, modeBili, modeYouTube, modeHongguo, modeRenren, modeTVBox, modeFanqie, modeLive, modeXimalaya:
		return true
	}
	return false
}

// mobileSearchView is the page: the field over the source's answers.
func (a *app) mobileSearchView(c *ui.Context) {
	src := mobileSources[mobileSourceIndex(mobSearch.mode)]
	ui.Column(c.Key("mob-search")).Width(mobContentW()).Height(mob.h).
		Background(mobInk).Children(func() {
		ui.Row(c.Key("mob-search-bar")).Width(mobContentW()).Height(mobS(58)).
			Padding(8, 10).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-search-back")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.mobileSearchHide()
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconBack).Size(mobS(16), mobS(16)).TextColor(mobRail)
			})
			ui.Row(c.Key("mob-search-field")).Grow(1).Height(mobS(36)).Radius(mobS(mobRadControl)).
				Padding(12, 0, 6, 0).Gap(mobS(6)).AlignItems(ui.Center).
				Background(ui.RGBA(255, 255, 255, 0.09)).Children(func() {
				ui.Icon(c, iconSearch).Size(mobS(14), mobS(14)).TextColor(mobDim)
				hint := "搜索" + src.label
				if mobSearch.mode == modeTVBox {
					hint = "搜索片名"
				}
				in := ui.TextInputBase(c.Key("mob-search-input"), &mobSearch.query).
					Bind(&mobSearch.input).Grow(1).MinWidth(0).
					Placeholder(hint).FontSize(mobS(14)).Label("搜索")
				if mobSearch.focus {
					// The field is asking for the keyboard on the frame it
					// opened, and stops asking once it has it.
					in = in.AutoFocus()
					mobSearch.focus = false
				}
				if in.Submitted() {
					a.mobileSearchRun()
				}
				if mobSearch.query != "" {
					ui.Box(c.Key("mob-search-clear")).Size(mobS(24), mobS(24)).Radius(mobS(mobRadChip)).
						AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
						mobSearch.query = ""
						mobSearch.list.reset()
						a.redraw()
					}).Children(func() {
						ui.Icon(c, iconClose).Size(mobS(12), mobS(12)).TextColor(mobDim)
					})
				}
			})
			if mobSearch.query != "" {
				ui.Box(c.Key("mob-search-go")).Height(mobS(34)).Padding(0, 10).Radius(mobS(mobRadControl)).
					AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
					a.mobileSearchRun()
				}).Children(func() {
					ui.Text(c, "搜索").FontSize(mobS(13.5)).FontWeight(600).TextColor(white)
				})
			}
		})
		a.mobileSearchResults(c, src.label)
	})
}

// mobileSearchHistory is what the search page shows while the field is empty:
// the latest 20 searches, newest first, as chips flowing across each row and
// wrapping onto the next, shared by every source -- the same log the desktop's
// 引力场 reads. A tap fills the field and runs the search; the ✕ forgets one
// word; 清空 forgets them all. With nothing searched yet the page keeps the
// hint it has always shown.
func (a *app) mobileSearchHistory(c *ui.Context, source string) {
	var qs []hub.Query
	if a.hub != nil {
		qs = a.hub.Searches(20)
	}
	if len(qs) == 0 {
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(mobS(8)).Padding(0, 28).Children(func() {
			ui.Icon(c, iconSearch).Size(mobS(34), mobS(34)).TextColor(mobDim)
			ui.Text(c, "搜索"+source).FontSize(mobS(15)).FontWeight(600).TextColor(mobRail)
			ui.Text(c, "输入关键词，结果会按两列铺开，点开就播。").
				FontSize(mobS(12)).TextColor(mobDim).TextAlign(ui.Center).MaxLines(3)
		})
		return
	}
	tok := mobTok()
	ui.Column(c).Grow(1).Padding(mobS(12), 0, 0, 0).Gap(0).Children(func() {
		ui.Row(c.Key("mob-search-hist-head")).Width(mobContentW()).Height(mobS(30)).
			Padding(0, 18).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHistory).Size(mobS(13), mobS(13)).TextColor(mobDim)
			ui.Text(c, "搜索历史").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobDim)
			ui.Box(c.Key("mob-search-hist-spacer")).Grow(1)
			ui.Box(c.Key("mob-search-hist-clear")).Height(mobS(26)).Padding(0, 8).
				Radius(mobS(mobRadChip)).AlignItems(ui.Center).Justify(ui.Center).
				OnClick(func() {
					a.hub.ForgetSearch("")
					a.redraw()
				}).Children(func() {
				ui.Text(c, "清空").FontSize(mobS(11.5)).TextColor(mobDim)
			})
		})
		ui.Scroll(c.Key("mob-search-hist-scroll")).Grow(1).Children(func() {
			// Chips flow left to right and wrap: a phone's search history is a
			// cloud of words, not a list of full-width rows.
			ui.Row(c.Key("mob-search-hist-flow")).Width(mobContentW()-mobS(12)).
				Padding(0, mobS(18), mobS(18), mobS(18)).Gap(mobS(8)).Wrap().
				AlignItems(ui.Center).Children(func() {
				for i, q := range qs {
					i, q := i, q
					ui.Row(c.Key(fmt.Sprintf("mob-search-hist-%d", i))).
						Height(mobS(34)).Padding(0, mobS(4)).Radius(mobS(mobRadChip)).
						Background(tok.surface).Border(1, tok.hairline).
						AlignItems(ui.Center).Gap(mobS(2)).Children(func() {
						ui.Row(c.Key("mob-search-hist-word")).Height(mobS(34)).
							Padding(0, mobS(8)).AlignItems(ui.Center).OnClick(func() {
							mobSearch.query = q.Text
							a.mobileSearchRun()
						}).Children(func() {
							ui.Text(c, q.Text).FontSize(mobS(13)).TextColor(tok.textPrimary).
								MaxLines(1).MaxWidth(mobContentW() - mobS(110))
						})
						ui.Box(c.Key("mob-search-hist-drop")).Size(mobS(26), mobS(26)).
							Radius(mobS(mobRadBadge)).AlignItems(ui.Center).Justify(ui.Center).
							OnClick(func() {
								a.hub.ForgetSearch(q.Text)
								a.redraw()
							}).Children(func() {
							ui.Icon(c, iconClose).Size(mobS(11), mobS(11)).TextColor(tok.textTertiary)
						})
					})
				}
			})
		})
	})
}

// mobileTVOpenMerged is what a tap on a poster does. The desktop answers the
// same tap by picking a copy and playing it -- the one watched before, else
// the fastest site its probe measured, else the first -- and keeps the rest
// as the player's 片源 row, where a site that answers badly is one tap away.
// The phone did the picking first, which stopped a tap to ask a question the
// desktop never asks, and offered no way back in if the pick refused to play.
func (a *app) mobileTVOpenMerged(t *tvApp, g tvbox.MergedVod) func() {
	return func() {
		if len(g.Hits) == 0 {
			return
		}
		a.mobileTVPlayHits(t, tvFirst(g.Title, ""), g.Hits, -1)
	}
}

// mobileSearchResults draws what the source answered: the two-column grid the
// rest of the phone draws, or the word for why there is none.
func (a *app) mobileSearchResults(c *ui.Context, source string) {
	if mobSearch.mode == modeTVBox {
		a.mobileTVSearchResults(c)
		return
	}
	loading, errMsg, items, _, more, cursor := mobSearch.list.snapshot()
	q := strings.TrimSpace(mobSearch.query)
	switch {
	case q == "":
		a.mobileSearchHistory(c, source)
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobSearch.list.reset()
			a.mobileSearchRun()
		})
	case len(items) == 0:
		a.mobileLoading(c, "正在搜索…")
	default:
		// The grid lays two or three cards a row, so the old "item index
		// against a row height" test never asked for page 2: a page of 15
		// comics stopped at 15 for ever. Ask the scroll itself whether the
		// foot of what was drawn has come into view.
		if more && !loading && cursor != "" &&
			mobileGridFoot(&mobSearch.scroll, mob.h-mobS(58)) {
			mobileFetch(a, &mobSearch.list, cursor, a.mobileSearchPage(q))
		}
		mobileGrid(c, items, a.mobileImages(), &mobSearch.scroll, mobileShapeFor(a.mode))
	}
}

// mobileTVSearchResults is TVBox's page: the posters its sites answered with,
// merged by title, over a line that says how far the sweep got. A subscription
// is searched site by site, so the line matters while the slow ones are still
// out and the grid keeps growing under it.
func (a *app) mobileTVSearchResults(c *ui.Context) {
	items := a.mobileTVSearchItems()
	q := strings.TrimSpace(mobTVSearch.q)
	switch {
	case q == "":
		a.mobileSearchHistory(c, "片源")
	case mobTVSearch.err != "":
		a.mobileError(c, mobTVSearch.err, func() { a.mobileSearchRun() })
	case len(items) == 0:
		if mobTVSearch.run {
			a.mobileLoading(c, fmt.Sprintf("正在搜 %d/%d 个站…", mobTVSearch.done, mobTVSearch.total))
			return
		}
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(mobS(8)).Padding(0, 28).Children(func() {
			ui.Icon(c, iconSearch).Size(mobS(34), mobS(34)).TextColor(mobDim)
			ui.Text(c, "没有找到「"+q+"」").FontSize(mobS(15)).FontWeight(600).TextColor(mobRail)
			ui.Text(c, fmt.Sprintf("%d 个站都问过了，换个片名或到桌面端换个订阅。", mobTVSearch.total)).
				FontSize(mobS(12)).TextColor(mobDim).TextAlign(ui.Center).MaxLines(3)
		})
	default:
		ui.Row(c).Width(mobContentW()).Height(mobS(26)).Padding(0, 18).AlignItems(ui.Center).Children(func() {
			line := fmt.Sprintf("%d 个站 · %d 部", mobTVSearch.total, len(items))
			if mobTVSearch.run {
				line = fmt.Sprintf("已搜 %d/%d 个站 · %d 部", mobTVSearch.done, mobTVSearch.total, len(items))
			}
			ui.Text(c, line).FontSize(mobS(11.5)).TextColor(mobDim)
		})
		mobileGrid(c, items, a.mobileImages(), &mobSearch.scroll, mobileShapeFor(mobSearch.mode))
	}
}

// mobileTVSearchItems turns the sites' answers into posters: one per title,
// the first site that had it as the one a tap plays, the rest counted in the
// line under it.
func (a *app) mobileTVSearchItems() []mobileItem {
	if mobTVSearch.mergedFor != len(mobTVSearch.hits) || mobTVSearch.mergedQ != mobTVSearch.q {
		mobTVSearch.merged = tvbox.MergeSearchHits(mobTVSearch.q, mobTVSearch.hits)
		mobTVSearch.mergedFor = len(mobTVSearch.hits)
		mobTVSearch.mergedQ = mobTVSearch.q
	}
	t := a.ensureTV()
	items := make([]mobileItem, 0, len(mobTVSearch.merged))
	for _, g := range mobTVSearch.merged {
		if g.Key == "" || len(g.Hits) == 0 {
			continue
		}
		v := g.Hits[0]
		if _, ok := t.site(v.SiteKey); !ok {
			continue
		}
		items = append(items, mobileItem{
			key:   "tvs-" + g.Key,
			cover: g.CoverURL,
			title: tvFirst(g.Title, "未命名"),
			desc:  mobileTVJoin(g.Year, g.Area, mobileTVSourceCount(len(g.Hits))),
			badge: g.Remarks,
			open:  a.mobileTVOpenMerged(t, g),
		})
	}
	return items
}

// mobileTVSourceCount is the "3 个源" tail of a poster's line, empty for one.
func mobileTVSourceCount(n int) string {
	if n <= 1 {
		return ""
	}
	return strconv.Itoa(n) + " 个源"
}
