package app

// MyComic on the phone: the same comic.Manager and plugin state the desktop's
// MyComic reads -- sources, shelf, explore feeds, category filters, chapter
// pages and progress -- drawn in the phone's measures. The plugin's own detail
// and reader pages are pushed on the plugin stack by the desktop's open
// functions, so the two layouts share one reading position and one shelf.

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/comic"
	"douyin/internal/plugin"
)

var mobComic struct {
	shelfScroll   ui.ScrollState
	exploreScroll ui.ScrollState
}

// mobileComicPlugin returns the MyComic plugin app and its manager, nil when
// the plugin is not the one in use or has no manager.
func (a *app) mobileComicPlugin() (*pluginApp, *comic.Manager) {
	p := a.ensureActivePlugin()
	if p == nil || p.inst == nil {
		return nil, nil
	}
	return p, pluginComicManager(p)
}

// mobileComicRoot is MyComic's page for one bottom-bar root.
func (a *app) mobileComicRoot(c *ui.Context, key string) {
	p := a.ensureActivePlugin()
	if p == nil || p.inst == nil {
		a.mobilePlaceholder(c, "MyComic", "插件还没就绪")
		return
	}
	switch key {
	case "shelf":
		a.mobileComicShelf(c, p)
	case "explore":
		p.root = pluginRootHome
		a.pluginEnsureLoadedFor(p)
		a.mobileComicExplore(c, p)
	case "category":
		a.mobileComicCategory(c, p)
	case "sources":
		a.mobileComicSources(c, p)
	case "me", "mine":
		a.mobileComicMine(c, p)
	default:
		a.mobilePlaceholder(c, "MyComic · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileComicGotoRoot moves the bottom bar to one of the current source's
// roots, which is how an empty shelf sends the viewer to 漫源管理.
func (a *app) mobileComicGotoRoot(key string) {
	src := mobileSources[mobileSourceIndex(a.mode)]
	for i, r := range src.roots {
		if r.key == key {
			mob.root = i
			break
		}
	}
	a.redraw()
}

// mobileComicCanPop says a comic detail or reader page is on the plugin stack:
// back takes it down to the root behind it.
func (a *app) mobileComicCanPop() bool {
	if a.mode.isPlugin() && a.mode.pluginID() == "comic" {
		if p := a.activePlugin(); p != nil && len(p.stack) > 0 {
			return true
		}
	}
	return false
}

// mobileComicPop takes the top comic page off the stack, saving the reading
// position when it is a reader.
func (a *app) mobileComicPop() {
	p := a.activePlugin()
	a.pluginPopFor(p)
	a.redraw()
}

// mobileComicStackPage draws the top comic detail or reader page when one is
// open, and says whether it did.
func (a *app) mobileComicStackPage(c *ui.Context) bool {
	if !a.mode.isPlugin() || a.mode.pluginID() != "comic" {
		return false
	}
	p := a.activePlugin()
	if p == nil {
		return false
	}
	top := p.top()
	if top == nil {
		return false
	}
	switch top.kind {
	case pluginPageComicDetail:
		a.mobileComicDetailPage(c, p, top)
		return true
	case pluginPageComicReader:
		a.mobileComicReaderPage(c, p, top)
		return true
	}
	return false
}

// mobileComicCards turns the plugin's catalog cards into the phone's cells.
// A tap pushes the comic's detail page the same way the desktop's grid does.
func (a *app) mobileComicCards(p *pluginApp, cards []plugin.CatalogCard) []mobileItem {
	out := make([]mobileItem, 0, len(cards))
	seen := make(map[string]bool, len(cards))
	for i, card := range cards {
		cd := card
		desc := strings.TrimSpace(cd.Remarks)
		if desc == "" {
			parts := make([]string, 0, 2)
			if len(cd.Actors) > 0 && strings.TrimSpace(cd.Actors[0]) != "" {
				parts = append(parts, strings.TrimSpace(cd.Actors[0]))
			}
			if len(cd.Genres) > 0 {
				parts = append(parts, strings.Join(cd.Genres[:min(2, len(cd.Genres))], "·"))
			}
			desc = strings.Join(parts, " · ")
		}
		key := strings.TrimSpace(cd.ID)
		if key == "" {
			key = strconv.Itoa(i)
		}
		// The key is the comic's own id, not its row in this page, so a
		// search that walks to page 2 can tell it has seen a comic before.
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, mobileItem{
			key:   "comic-" + key,
			cover: cd.PosterURL,
			title: cd.Title,
			desc:  desc,
			open: func() {
				a.pluginOpenComicDetail(p, cd)
				a.redraw()
			},
		})
	}
	return out
}

// mobileComicEmpty is the page a viewer sees before any source is installed,
// with the one tap that opens 漫源管理.
func (a *app) mobileComicEmpty(c *ui.Context, mgr *comic.Manager) {
	title := "尚未安装漫源"
	if mgr != nil && len(mgr.Sources()) > 0 {
		if len(mgr.EnabledSources()) == 0 {
			title = "暂无已启用的漫源"
		} else {
			title = "暂无漫画内容"
		}
	}
	ui.Column(c.Key("mob-comic-empty")).Width(mobContentW()).Grow(1).AlignItems(ui.Center).
		Justify(ui.Center).Gap(mobS(12)).Padding(0, mobS(30)).Children(func() {
		ui.Icon(c, iconLayers).Size(mobS(30), mobS(30)).TextColor(pal.accent)
		ui.Text(c, title).FontSize(mobS(17)).FontWeight(700).TextColor(pal.strong)
		ui.Text(c, "添加 Venera 漫源仓库（index.json）或直接安装 .js 漫源脚本，即可聚合搜索、追更与阅读漫画。").
			FontSize(mobS(12.5)).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(4).
			Width(mobContentW() - mobS(64))
		ui.Row(c.Key("mob-comic-empty-cta")).Height(mobS(40)).Padding(0, mobS(18)).Radius(mobS(10)).
			Background(pal.accent).AlignItems(ui.Center).OnClick(func() {
			a.mobileComicGotoRoot("sources")
		}).Children(func() {
			ui.Text(c, "打开漫源管理").FontSize(mobS(13.5)).FontWeight(600).TextColor(white)
		})
	})
}

// mobileComicShelf is 书架: every comic followed, its last chapter under the
// title, with 检查更新 on top.
func (a *app) mobileComicShelf(c *ui.Context, p *pluginApp) {
	mgr := pluginComicManager(p)
	if mgr == nil {
		a.mobilePlaceholder(c, "MyComic · 书架", "漫画管理器未就绪")
		return
	}
	if len(mgr.EnabledSources()) == 0 {
		a.mobileComicEmpty(c, mgr)
		return
	}
	st := &p.comic.sources
	entries := mgr.Shelf()
	ui.Column(c.Key("mob-comic-shelf")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c.Key("mob-comic-shelf-head")).Width(mobContentW()).Height(mobS(46)).
			Padding(0, mobS(16)).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
			ui.Text(c, "书架 · "+strconv.Itoa(len(entries))+" 部").FontSize(mobS(14)).
				FontWeight(600).TextColor(pal.strong)
			ui.Box(c).Grow(1)
			ui.Row(c.Key("mob-comic-check")).Height(mobS(30)).Padding(0, mobS(12)).
				Radius(mobS(mobRadChip)).Background(ui.RGBA(255, 255, 255, 0.08)).
				AlignItems(ui.Center).OnClick(func() {
				if p.comic.checkingUpdates {
					return
				}
				a.pluginComicCheckShelfUpdates(p)
				a.redraw()
			}).Children(func() {
				label := "检查更新"
				if p.comic.checkingUpdates {
					label = "检查中…"
				}
				ui.Text(c, label).FontSize(mobS(12)).TextColor(pal.muted)
			})
		})
		if st.statusErr != "" || st.statusMsg != "" {
			line := st.statusMsg
			ink := pal.muted
			if st.statusErr != "" {
				line, ink = st.statusErr, pal.accent
			}
			ui.Box(c.Key("mob-comic-shelf-note")).Width(mobContentW()-mobS(32)).Margin(0, mobS(16)).
				Padding(mobS(8), mobS(12)).Radius(mobS(10)).
				Background(ui.RGBA(255, 255, 255, 0.06)).Children(func() {
				ui.Text(c, line).FontSize(mobS(12)).TextColor(ink).MaxLines(3)
			})
		}
		if len(entries) == 0 {
			ui.Column(c.Key("mob-comic-shelf-empty")).Width(mobContentW()).Grow(1).AlignItems(ui.Center).
				Justify(ui.Center).Gap(mobS(10)).Padding(0, mobS(30)).Children(func() {
				ui.Text(c, "书架还是空的").FontSize(mobS(15)).FontWeight(600).TextColor(pal.strong)
				ui.Text(c, "去发现里找一部漫画，点开它的页面加入书架；看过的位置会记在这里。").
					FontSize(mobS(12)).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(3).
					Width(mobContentW() - mobS(64))
				ui.Row(c.Key("mob-comic-shelf-go")).Height(mobS(38)).Padding(0, mobS(18)).
					Radius(mobS(10)).Background(pal.accent).AlignItems(ui.Center).OnClick(func() {
					a.mobileComicGotoRoot("explore")
				}).Children(func() {
					ui.Text(c, "去发现看看").FontSize(mobS(13)).FontWeight(600).TextColor(white)
				})
			})
			return
		}
		cards := make([]plugin.CatalogCard, 0, len(entries))
		for _, e := range entries {
			cards = append(cards, comicShelfToCatalogCard(e))
		}
		mobileGrid(c, a.mobileComicCards(p, cards), a.mobileImages(), &mobComic.shelfScroll, mobCovers34)
	})
}

// mobileComicExplore is 发现: the source and channel pills over the shelves the
// source answered, with the follow shelf left to 书架.
func (a *app) mobileComicExplore(c *ui.Context, p *pluginApp) {
	mgr := pluginComicManager(p)
	if mgr == nil {
		a.mobilePlaceholder(c, "MyComic · 发现", "漫画管理器未就绪")
		return
	}
	if len(mgr.EnabledSources()) == 0 {
		a.mobileComicEmpty(c, mgr)
		return
	}
	sources := comicExploreSources(mgr)
	if len(sources) == 0 {
		a.mobilePlaceholder(c, "MyComic · 发现", "当前漫源没有发现页，去分类里找找")
		return
	}
	active := sources[0]
	for _, s := range sources {
		if s.Key == p.comic.explore.sourceKey {
			active = s
			break
		}
	}
	activeTab := comicResolveExploreTabIndex(active, p.comic.explore.tabIdx)
	if p.homeErr != "" && len(p.homeSections) == 0 {
		a.mobileError(c, p.homeErr, func() {
			p.homeErr = ""
			a.pluginLoadHomeFor(p, false)
			a.redraw()
		})
		return
	}
	im := a.mobileImages()
	ui.Column(c.Key("mob-comic-explore")).Width(mobContentW()).Grow(1).Children(func() {
		// Pills first, fixed under the top bar: the source row and the channel
		// row scroll sideways, the way native category bars do.
		if len(sources) > 1 {
			ui.ScrollHorizontal(c.Key("mob-comic-exp-src")).Height(mobS(42)).Gap(mobS(8)).
				Padding(0, mobS(12)).Children(func() {
				for _, s := range sources {
					src := s
					lbl := pluginFirstNonEmpty(src.Name, src.Key)
					mobilePageChip(c, "mob-comic-exp-src-"+src.Key, lbl, active.Key == src.Key, false, func() {
						if active.Key == src.Key {
							return
						}
						a.pluginComicSelectExploreSource(p, src.Key)
						a.redraw()
					})
				}
			})
		}
		if len(active.ExploreTabs) > 1 {
			ui.ScrollHorizontal(c.Key("mob-comic-exp-tabs")).Height(mobS(42)).Gap(mobS(8)).
				Padding(0, mobS(12)).Children(func() {
				for i, tab := range active.ExploreTabs {
					tIdx := tab.Index
					if tIdx < 0 {
						tIdx = i
					}
					lbl := strings.TrimSpace(tab.Title)
					if lbl == "" {
						lbl = "分页 " + strconv.Itoa(i+1)
					}
					idx := tIdx
					mobilePageChip(c, "mob-comic-exp-tab-"+active.Key+"-"+strconv.Itoa(idx), lbl, activeTab == idx, false, func() {
						if activeTab == idx && p.homeLoaded {
							return
						}
						p.comic.explore.sourceKey = active.Key
						a.pluginComicSelectExploreTab(p, idx)
						a.redraw()
					})
				}
			})
		}
		if len(p.homeSections) == 0 {
			if p.homeLoading {
				a.mobileLoading(c, "正在加载 MyComic 发现…")
			} else {
				a.mobileLoading(c, "正在加载 MyComic 发现…")
				a.pluginLoadHomeFor(p, false)
			}
			return
		}
		ui.Scroll(c.Key("mob-comic-exp-scroll")).Grow(1).TrackScroll(&mobComic.exploreScroll).
			Padding(mobS(14), mobS(12), mobS(26)+mobDockClear(), mobS(12)).Gap(mobS(18)).Children(func() {
			for si, sec := range p.homeSections {
				section := sec
				if strings.TrimSpace(section.ID) == "shelf" {
					// The follow shelf is 书架's own page on the phone.
					continue
				}
				ui.Column(c.Key("mob-comic-exp-sec-" + strconv.Itoa(si))).Gap(mobS(10)).Children(func() {
					ui.Text(c, section.Title).FontSize(mobS(15.5)).FontWeight(700).TextColor(pal.strong)
					a.mobileComicRows(c, a.mobileComicCards(p, section.Cards), im)
				})
			}
			if p.homeHasMore && !p.homeLoading {
				mobileDPMore(c, "mob-comic-exp-more", "加载更多", func() {
					a.pluginLoadHomeFor(p, true)
					a.redraw()
				})
			}
			if p.homeLoading && len(p.homeSections) > 0 {
				ui.Text(c, "正在加载更多…").FontSize(mobS(12)).TextColor(pal.faint).
					Width(mobContentW() - mobS(24)).TextAlign(ui.Center)
			}
		})
	})
}

// mobileComicRows lays cards as rows of three under a section heading.
func (a *app) mobileComicRows(c *ui.Context, items []mobileItem, im *images) {
	const cols = 3
	gap := mobS(12)
	inner := mobContentW() - mobS(24)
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

// mobileComicCategory is 分类: sources, categories and their filter rows over
// the grid of matching comics.
func (a *app) mobileComicCategory(c *ui.Context, p *pluginApp) {
	mgr := pluginComicManager(p)
	if mgr == nil {
		a.mobilePlaceholder(c, "MyComic · 分类", "漫画管理器未就绪")
		return
	}
	if len(mgr.EnabledSources()) == 0 {
		a.mobileComicEmpty(c, mgr)
		return
	}
	catSources := comicCategorySources(mgr)
	if len(catSources) == 0 {
		a.mobilePlaceholder(c, "MyComic · 分类", "当前已启用的漫源暂不支持分类浏览")
		return
	}
	cat := &p.comic.cat
	active := catSources[0].Key
	for _, s := range catSources {
		if s.Key == cat.sourceKey {
			active = s.Key
			break
		}
	}
	if !p.catalog.loaded && !p.catalog.loading && p.catalog.err == "" && cat.loadingSource == "" && cat.err == "" {
		a.pluginComicLoadCatalog(p, mgr, false)
	}
	cached, hasCached := cat.cache[active]
	im := a.mobileImages()
	ui.Column(c.Key("mob-comic-cat")).Width(mobContentW()).Grow(1).Children(func() {
		// Filter area scrolls sideways in rows, fixed above the grid.
		if len(catSources) > 1 {
			ui.ScrollHorizontal(c.Key("mob-comic-cat-src")).Height(mobS(42)).Gap(mobS(8)).
				Padding(0, mobS(12)).Children(func() {
				for _, s := range catSources {
					src := s
					lbl := pluginFirstNonEmpty(src.Name, src.Key)
					mobilePageChip(c, "mob-comic-cat-src-"+src.Key, lbl, active == src.Key, false, func() {
						if active == src.Key {
							return
						}
						p.catalog.scroll = ui.ScrollState{}
						a.pluginComicSelectCategorySource(p, src.Key)
						a.redraw()
					})
				}
			})
		}
		if hasCached && len(cached.flat) > 0 {
			ui.ScrollHorizontal(c.Key("mob-comic-cat-items")).Height(mobS(42)).Gap(mobS(8)).
				Padding(0, mobS(12)).Children(func() {
				for i, fc := range cached.flat {
					item := fc
					mobilePageChip(c, "mob-comic-cat-item-"+active+"-"+strconv.Itoa(i), item.Label,
						cat.category == item.Category, false, func() {
							if cat.category == item.Category {
								return
							}
							p.catalog.scroll = ui.ScrollState{}
							a.pluginComicSelectCategory(p, item)
							a.redraw()
						})
				}
			})
		}
		visibleFilters := comicVisibleCategoryFilters(cached.page.Filters, cat.category)
		resolvedOpts := comicResolveCategoryOptions(visibleFilters, cat.optValues)
		if len(visibleFilters) > 0 {
			ui.Scroll(c.Key("mob-comic-cat-filters")).MaxHeight(mobS(46) * float32(len(visibleFilters))).
				Gap(0).Children(func() {
				for fi, f := range visibleFilters {
					filterIdx := fi
					filter := f
					curVal := resolvedOpts[filterIdx]
					label := strings.TrimSpace(filter.Label)
					if label == "" {
						label = "筛选 " + strconv.Itoa(filterIdx+1)
					}
					ui.Row(c.Key("mob-comic-cat-filter-"+active+"-"+strconv.Itoa(filterIdx))).
						Height(mobS(42)).Gap(mobS(8)).Padding(0, mobS(12)).
						AlignItems(ui.Center).Children(func() {
						ui.Text(c, label).FontSize(mobS(11.5)).TextColor(pal.faint).MaxLines(1)
						ui.ScrollHorizontal(c.Key("mob-comic-cat-opts-" + active + "-" + strconv.Itoa(filterIdx))).
							Grow(1).Height(mobS(38)).Gap(mobS(8)).Children(func() {
							for oi, opt := range filter.Options {
								o := opt
								optLabel := pluginFirstNonEmpty(o.Text, o.Value)
								if optLabel == "" {
									optLabel = "全部"
								}
								mobilePageChip(c, "mob-comic-cat-opt-"+active+"-"+strconv.Itoa(filterIdx)+"-"+strconv.Itoa(oi),
									optLabel, curVal == o.Value, false, func() {
										if curVal == o.Value {
											return
										}
										p.catalog.scroll = ui.ScrollState{}
										a.pluginComicSelectCategoryOption(p, filterIdx, o.Value)
										a.redraw()
									})
							}
						})
					})
				}
			})
		}
		switch {
		case cat.err != "" && len(p.catalog.items) == 0:
			a.mobileError(c, cat.err, func() {
				a.pluginComicLoadCategories(p, active, true)
				a.redraw()
			})
		case p.catalog.err != "" && len(p.catalog.items) == 0:
			a.mobileError(c, p.catalog.err, func() {
				a.pluginComicLoadCatalog(p, mgr, false)
				a.redraw()
			})
		case len(p.catalog.items) == 0:
			if p.catalog.loading || cat.loadingSource != "" || !p.catalog.loaded {
				a.mobileLoading(c, "正在加载漫画分类…")
			} else {
				ui.Column(c.Key("mob-comic-cat-empty")).Width(mobContentW()).Grow(1).
					AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, "没有符合筛选条件的漫画").FontSize(mobS(13.5)).TextColor(pal.muted)
				})
			}
		default:
			mobileGrid(c, a.mobileComicCards(p, p.catalog.items), im, &p.catalog.scroll, mobCovers34)
			if p.catalog.hasMore && !p.catalog.loading && mobileGridFoot(&p.catalog.scroll, mob.h) {
				a.pluginComicLoadCatalog(p, mgr, true)
			}
		}
	})
}

// mobileComicSources is 漫源管理 on the phone: subscribe a repository, install
// a .js source by address, and enable, disable or remove what is installed.
func (a *app) mobileComicSources(c *ui.Context, p *pluginApp) {
	mgr := pluginComicManager(p)
	st := &p.comic.sources
	ui.Scroll(c.Key("mob-comic-sources")).Width(mobContentW()).Grow(1).TrackScroll(&st.scroll).
		Padding(mobS(14), mobS(14), mobS(26)+mobDockClear(), mobS(14)).Gap(mobS(14)).Children(func() {
		var sources []comic.SourceMeta
		var repos []comic.RepoSubscription
		installedKeys := map[string]bool{}
		if mgr != nil {
			sources = mgr.Sources()
			repos = mgr.Repos()
			for _, s := range sources {
				installedKeys[s.Key] = true
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
			ui.Text(c, "漫源管理").FontSize(mobS(18)).FontWeight(700).TextColor(pal.strong)
			ui.Text(c, "已安装 "+strconv.Itoa(len(sources))+" 个漫源").FontSize(mobS(11.5)).
				TextColor(pal.muted)
		})
		if st.statusErr != "" || st.statusMsg != "" {
			line, ink := st.statusMsg, pal.muted
			if st.statusErr != "" {
				line, ink = st.statusErr, pal.accent
			}
			ui.Box(c.Key("mob-comic-src-status")).Width(mobContentW()-mobS(28)).Padding(mobS(8), mobS(12)).
				Radius(mobS(10)).Background(ui.RGBA(255, 255, 255, 0.06)).Children(func() {
				ui.Text(c, line).FontSize(mobS(12)).TextColor(ink).MaxLines(3)
			})
		}
		if mgr == nil {
			ui.Text(c, "漫画管理器未就绪").FontSize(mobS(12.5)).TextColor(pal.muted)
			return
		}

		// 1. Repository subscription.
		mobileComicSection(c, "订阅漫源仓库 (index.json)", func() {
			ui.Row(c).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c.Key("mob-comic-repo-url"), &st.repoURLDraft).
					Bind(&st.repoURLBox).Grow(1).MinWidth(0).Height(mobS(38)).
					Placeholder("Venera 仓库 index.json 地址…").FontSize(mobS(12.5)).Label("漫源仓库地址")
				if in.Submitted() && !st.repoBusy {
					a.pluginComicAddRepo(p, st.repoURLDraft)
					a.redraw()
				}
				mobileComicBtn(c, "mob-comic-repo-add", onOff(st.repoBusy, "添加中…", "添加"), st.repoBusy, pal.accent, white, func() {
					a.pluginComicAddRepo(p, st.repoURLDraft)
					a.redraw()
				})
			})
			for ri, repo := range repos {
				rp := repo
				expanded := st.expandedRepos[rp.URL]
				refreshing := st.repoRefreshing == rp.URL
				ui.Column(c.Key("mob-comic-repo-"+strconv.Itoa(ri))).Padding(mobS(10), mobS(12)).
					Gap(mobS(8)).Radius(mobS(10)).Background(ui.RGBA(255, 255, 255, 0.05)).
					Children(func() {
						ui.Text(c, pluginFirstNonEmpty(rp.Name, rp.URL)).FontSize(mobS(13.5)).
							FontWeight(600).TextColor(pal.strong).MaxLines(1)
						ui.Text(c, rp.URL).FontSize(mobS(11)).TextColor(pal.faint).MaxLines(2)
						ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
							ui.Text(c, strconv.Itoa(len(rp.Sources))+" 个漫源").FontSize(mobS(11.5)).
								TextColor(pal.muted).Grow(1)
							mobileComicBtn(c, "mob-comic-repo-exp-"+strconv.Itoa(ri), onOff(expanded, "收起", "展开"), false,
								ui.RGBA(255, 255, 255, 0.08), pal.muted, func() {
									if st.expandedRepos == nil {
										st.expandedRepos = map[string]bool{}
									}
									st.expandedRepos[rp.URL] = !expanded
									a.redraw()
								})
							mobileComicBtn(c, "mob-comic-repo-ref-"+strconv.Itoa(ri), onOff(refreshing, "刷新中…", "刷新"), refreshing,
								ui.RGBA(255, 255, 255, 0.08), pal.muted, func() {
									a.pluginComicRefreshRepo(p, rp.URL)
									a.redraw()
								})
							mobileComicBtn(c, "mob-comic-repo-del-"+strconv.Itoa(ri), "删除", false,
								ui.RGBA(255, 255, 255, 0.08), pal.accent, func() {
									a.pluginComicRemoveRepo(p, rp.URL)
									a.redraw()
								})
						})
						if expanded {
							for si, entry := range rp.Sources {
								ent := entry
								busy := st.installBusyKey == ent.Key
								installed := installedKeys[ent.Key]
								ui.Row(c.Key("mob-comic-rent-"+strconv.Itoa(ri)+"-"+strconv.Itoa(si))).
									Padding(mobS(8), mobS(10)).Gap(mobS(8)).Radius(mobS(8)).
									AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.04)).Children(func() {
									ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(mobS(2)).Children(func() {
										name := pluginFirstNonEmpty(ent.Name, ent.Key)
										if ent.Version != "" {
											name += "  v" + ent.Version
										}
										ui.Text(c, name).FontSize(mobS(12.5)).FontWeight(600).
											TextColor(pal.text).MaxLines(1)
										if ent.Description != "" {
											ui.Text(c, ent.Description).FontSize(mobS(11)).
												TextColor(pal.muted).MaxLines(1)
										}
									})
									btnLbl := "安装"
									if busy {
										btnLbl = "安装中…"
									} else if installed {
										btnLbl = "已安装"
									}
									mobileComicBtn(c, "mob-comic-rent-inst-"+strconv.Itoa(ri)+"-"+strconv.Itoa(si),
										btnLbl, busy || st.installBusyKey != "", pal.accent, white, func() {
											if installed || st.installBusyKey != "" {
												return
											}
											a.pluginComicInstallSourceURL(p, ent.URL, rp.URL, false, ent.Key)
											a.redraw()
										})
								})
							}
						}
					})
			}
		})

		// 2. Direct .js install.
		mobileComicSection(c, "直接安装 .js 漫源脚本", func() {
			ui.Row(c).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c.Key("mob-comic-js-url"), &st.jsURLDraft).
					Bind(&st.jsURLBox).Grow(1).MinWidth(0).Height(mobS(38)).
					Placeholder(".js 漫源脚本地址…").FontSize(mobS(12.5)).Label("漫源脚本地址")
				if in.Submitted() && st.installBusyKey == "" {
					a.pluginComicInstallSourceURL(p, st.jsURLDraft, "", st.jsAllowLocal, st.jsURLDraft)
					a.redraw()
				}
				installing := st.installBusyKey != "" && st.installBusyKey == st.jsURLDraft
				mobileComicBtn(c, "mob-comic-js-install", onOff(installing, "安装中…", "安装"), st.installBusyKey != "",
					pal.accent, white, func() {
						if st.installBusyKey != "" {
							return
						}
						a.pluginComicInstallSourceURL(p, st.jsURLDraft, "", st.jsAllowLocal, st.jsURLDraft)
						a.redraw()
					})
			})
			ui.Checkbox(c.Key("mob-comic-js-local"), &st.jsAllowLocal, "允许访问局域网 (Komga/Kavita)")
		})

		// 3. Installed sources.
		mobileComicSection(c, "已安装漫源", func() {
			if len(sources) == 0 {
				ui.Text(c, "暂未安装任何漫源，请先订阅仓库或输入 .js 脚本地址安装").
					FontSize(mobS(12)).TextColor(pal.muted).MaxLines(3)
				return
			}
			for idx, src := range sources {
				s := src
				ui.Column(c.Key("mob-comic-src-"+strconv.Itoa(idx)+"-"+s.Key)).Padding(mobS(10), mobS(12)).
					Gap(mobS(8)).Radius(mobS(10)).Background(ui.RGBA(255, 255, 255, 0.05)).
					Children(func() {
						ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
							name := pluginFirstNonEmpty(s.Name, s.Key)
							if s.Version != "" {
								name += "  v" + s.Version
							}
							ui.Text(c, name).FontSize(mobS(13.5)).FontWeight(600).TextColor(pal.strong).
								MaxLines(1).Grow(1).Shrink(1).MinWidth(0)
							if s.SignedIn {
								ui.Text(c, "已登录").FontSize(mobS(10.5)).FontWeight(600).TextColor(pal.accent)
							}
						})
						if s.Description != "" {
							ui.Text(c, s.Description).FontSize(mobS(11.5)).TextColor(pal.muted).MaxLines(2)
						}
						ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
							status := "已停用"
							if s.Enabled {
								status = "已启用"
							}
							mobileComicBtn(c, "mob-comic-src-en-"+s.Key, status, false,
								onOff(s.Enabled, pal.accent.Alpha(0.22), ui.RGBA(255, 255, 255, 0.08)),
								onOff(s.Enabled, pal.accent, pal.muted), func() {
									if err := mgr.SetSourceEnabled(s.Key, !s.Enabled); err != nil {
										st.statusErr = err.Error()
									} else {
										a.pluginComicRefreshViews(p)
									}
									a.redraw()
								})
							localLbl := "局域网: 关"
							if s.AllowLocal {
								localLbl = "局域网: 开"
							}
							mobileComicBtn(c, "mob-comic-src-local-"+s.Key, localLbl, false,
								ui.RGBA(255, 255, 255, 0.08), pal.muted, func() {
									if err := mgr.SetSourceAllowLocal(s.Key, !s.AllowLocal); err != nil {
										st.statusErr = err.Error()
									}
									a.redraw()
								})
							ui.Box(c).Grow(1)
							mobileComicBtn(c, "mob-comic-src-rm-"+s.Key, "卸载", false,
								ui.RGBA(255, 255, 255, 0.08), pal.accent, func() {
									a.pluginComicRemoveSource(p, s.Key)
									a.redraw()
								})
						})
					})
			}
		})

		if mgr != nil && len(sources) > 0 {
			mobileComicBtn(c, "mob-comic-check-updates", onOff(p.comic.checkingUpdates, "检查中…", "检查书架更新"),
				p.comic.checkingUpdates, ui.RGBA(255, 255, 255, 0.08), pal.muted, func() {
					if p.comic.checkingUpdates {
						return
					}
					a.pluginComicCheckShelfUpdates(p)
					a.redraw()
				})
		}
	})
}

// mobileComicSection is one rounded card of 漫源管理.
func mobileComicSection(c *ui.Context, title string, body func()) {
	ui.Column(c.Key("mob-comic-sec-"+title)).Width(mobContentW()-mobS(28)).Padding(mobS(12), mobS(14)).
		Gap(mobS(10)).Radius(mobS(12)).Background(pal.raised).
		Border(1, pal.hairline).Children(func() {
		ui.Text(c, title).FontSize(mobS(14)).FontWeight(700).TextColor(pal.strong)
		body()
	})
}

// mobileComicBtn is a compact rounded button of MyComic's phone pages.
func mobileComicBtn(c *ui.Context, key, label string, disabled bool, bg ui.Color, ink ui.Color, tap func()) {
	ui.Row(c.Key(key)).Height(mobS(32)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
		Background(bg).AlignItems(ui.Center).OnClick(func() {
		if !disabled {
			tap()
		}
	}).Children(func() {
		ui.Text(c, label).FontSize(mobS(12)).FontWeight(600).TextColor(ink).MaxLines(1)
	})
}

// mobileComicMine is 我的 for MyComic: the shelf and source counts, the way into
// 漫源管理 and the shared watch history.
func (a *app) mobileComicMine(c *ui.Context, p *pluginApp) {
	mgr := pluginComicManager(p)
	shelf, enabled, total := 0, 0, 0
	if mgr != nil {
		shelf = len(mgr.Shelf())
		total = len(mgr.Sources())
		enabled = len(mgr.EnabledSources())
	}
	ui.Scroll(c.Key("mob-comic-mine")).Width(mobContentW()).Grow(1).
		Padding(mobS(18), mobS(64), mobS(18)+mobDockClear(), mobS(64)).Gap(mobS(14)).Children(func() {
		ui.Text(c, "MyComic").FontSize(mobS(20)).FontWeight(700).TextColor(pal.strong)
		ui.Text(c, "书架 "+strconv.Itoa(shelf)+" 部 · 已启用漫源 "+strconv.Itoa(enabled)+" / "+strconv.Itoa(total)).
			FontSize(mobS(12)).TextColor(pal.muted)
		mobileAction(c, "漫源管理", true, func() { a.mobileComicGotoRoot("sources") })
		if shelf > 0 {
			mobileAction(c, "检查书架更新", false, func() {
				if !p.comic.checkingUpdates {
					a.pluginComicCheckShelfUpdates(p)
					a.redraw()
				}
			})
		}
		ui.Text(c, "漫画来自你订阅的 Venera 漫源仓库与 .js 脚本；书架和阅读进度保存在本机，桌面端同样可读。").
			FontSize(mobS(12)).TextColor(pal.muted).MaxLines(4)
		a.mobileSettingsSections(c)
	})
}

// mobileComicDetailPage is a comic's page on the phone: cover, title, byline,
// tags, description, the read and shelf buttons, and the chapter list.
func (a *app) mobileComicDetailPage(c *ui.Context, p *pluginApp, pg *pluginPage) {
	st := pg.comicDetail
	if st == nil {
		return
	}
	im := a.mobileImages()
	card := st.card
	if st.loaded {
		detailCard := st.detail.Card
		if detailCard.Title == "" {
			detailCard.Title = card.Title
		}
		if detailCard.PosterURL == "" {
			detailCard.PosterURL = card.PosterURL
		}
		card = detailCard
	}
	ui.Box(c.Key("mob-comic-detail")).Width(mobContentW()).Grow(1).Children(func() {
		switch {
		case !st.loaded && st.loading:
			a.mobileLoading(c, "正在读取漫画信息…")
		case st.err != "" && !st.loaded:
			a.mobileError(c, st.err, func() {
				st.err = ""
				a.pluginComicLoadDetail(p, pg)
				a.redraw()
			})
		default:
			ui.Scroll(c.Key("mob-comic-detail-scroll")).Grow(1).TrackScroll(&st.scroll).
				Padding(mobS(54), mobS(18), mobS(26), mobS(18)).Gap(mobS(14)).Children(func() {
				ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(mobS(104), mobS(138)).Radius(mobS(mobRadTile)).Clip().
						Background(pal.well).Children(func() {
						mobileCoverArt(c, card.PosterURL, card.Title, im, mobS(34))
					})
					ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
						title := pluginFirstNonEmpty(card.Title, st.card.Title, st.comicID)
						ui.Text(c, title).FontSize(mobS(19)).FontWeight(600).
							TextColor(pal.strong).MaxLines(3)
						if len(card.Actors) > 0 && strings.TrimSpace(card.Actors[0]) != "" {
							ui.Text(c, strings.Join(card.Actors, " / ")).FontSize(mobS(12)).
								TextColor(pal.muted).MaxLines(2)
						}
						if len(st.episodes) > 0 {
							ui.Text(c, "共 "+strconv.Itoa(len(st.episodes))+" 话").FontSize(mobS(12)).
								TextColor(pal.muted)
						}
						if prog := strings.TrimSpace(st.detail.EpisodeProgressText); prog != "" {
							ui.Text(c, prog).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(2)
						}
						if st.hasProgress && st.progress.ChapterTitle != "" {
							ui.Text(c, "读到 "+st.progress.ChapterTitle).FontSize(mobS(12)).
								TextColor(pal.faint).MaxLines(1)
						}
					})
				})
				if len(card.Genres) > 0 {
					ui.ScrollHorizontal(c.Key("mob-comic-detail-tags")).Height(mobS(34)).
						Gap(mobS(6)).Children(func() {
						for i, g := range card.Genres {
							if i >= 10 {
								break
							}
							ui.Row(c.Key("mob-comic-tag-"+strconv.Itoa(i))).Height(mobS(26)).
								Padding(0, mobS(8)).Radius(mobS(mobRadChip)).
								Background(ui.RGBA(255, 255, 255, 0.07)).AlignItems(ui.Center).
								Children(func() {
									ui.Text(c, g).FontSize(mobS(11)).TextColor(pal.muted)
								})
						}
					})
				}
				if desc := pluginFirstNonEmpty(st.detail.Description, card.Description); desc != "" {
					ui.Text(c, desc).FontSize(mobS(13)).TextColor(pal.muted).MaxLines(12)
				}
				ui.Row(c).Gap(mobS(10)).AlignItems(ui.Center).Children(func() {
					readLbl := "开始阅读"
					chID := ""
					startPage := comicStartPageSaved
					if st.hasProgress && st.progress.ChapterID != "" {
						readLbl = "继续阅读"
						chID = st.progress.ChapterID
						startPage = st.progress.PageIndex
					} else if len(st.episodes) > 0 {
						chID = pluginFirstNonEmpty(st.episodes[0].ID, st.episodes[0].Token)
						startPage = 0
					}
					ui.Row(c.Key("mob-comic-read")).Grow(1).Height(mobS(44)).Radius(mobS(12)).
						Background(pal.accent).AlignItems(ui.Center).Justify(ui.Center).
						OnClick(func() {
							if chID == "" {
								a.toast = "这部漫画还没有可读的章节"
								a.redraw()
								return
							}
							if pluginComicReader(p) == nil {
								a.toast = "漫画阅读器未就绪"
								a.redraw()
								return
							}
							a.pluginOpenComicReader(p, st, chID, startPage)
							a.redraw()
						}).Children(func() {
						ui.Text(c, readLbl).FontSize(mobS(14)).FontWeight(600).TextColor(white)
					})
					shelfLbl := "加入书架"
					if st.inShelf {
						shelfLbl = "已在书架"
					}
					ui.Row(c.Key("mob-comic-shelf-btn")).Height(mobS(44)).Padding(0, mobS(16)).
						Radius(mobS(12)).Background(ui.RGBA(255, 255, 255, 0.09)).
						AlignItems(ui.Center).OnClick(func() {
						a.pluginComicToggleShelf(p, st)
						a.redraw()
					}).Children(func() {
						ui.Text(c, shelfLbl).FontSize(mobS(13)).FontWeight(600).TextColor(pal.strong)
					})
				})
				if st.loading && st.loaded {
					ui.Text(c, "正在刷新…").FontSize(mobS(12)).TextColor(pal.faint)
				}
				if len(st.episodes) == 0 {
					if st.loaded {
						ui.Text(c, "这部漫画还没有章节").FontSize(mobS(12)).TextColor(pal.faint)
					}
					return
				}
				if len(st.groups) > 1 {
					ui.ScrollHorizontal(c.Key("mob-comic-groups")).Height(mobS(42)).
						Gap(mobS(8)).Children(func() {
						for i, g := range st.groups {
							idx := i
							mobilePageChip(c, "mob-comic-group-"+strconv.Itoa(i), g, st.activeGroup == idx, false, func() {
								if st.activeGroup == idx {
									return
								}
								st.activeGroup = idx
								a.redraw()
							})
						}
					})
				}
				ui.Row(c).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
					ui.Text(c, "章节目录 · "+strconv.Itoa(len(st.visibleEpisodes()))+" 话").
						FontSize(mobS(14)).FontWeight(600).TextColor(pal.strong).Grow(1)
					orderLbl := "正序"
					if st.reverseSort {
						orderLbl = "倒序"
					}
					mobileComicBtn(c, "mob-comic-order", orderLbl, false,
						ui.RGBA(255, 255, 255, 0.08), pal.muted, func() {
							st.reverseSort = !st.reverseSort
							a.redraw()
						})
				})
				for _, ep := range st.visibleEpisodes() {
					chapter := ep
					label := mobileComicEpisodeLabel(chapter, st.episodes)
					chID := pluginFirstNonEmpty(chapter.ID, chapter.Token)
					isCur := st.hasProgress && st.progress.ChapterID == chID
					ink := pal.muted
					if isCur {
						ink = pal.accent
					}
					ui.Row(c.Key("mob-comic-ch-"+chID)).Width(mobContentW()-mobS(36)).Height(mobS(42)).
						Padding(0, mobS(12)).Radius(mobS(10)).
						Background(ui.RGBA(255, 255, 255, 0.04)).AlignItems(ui.Center).Gap(mobS(8)).
						OnClick(func() {
							if chID == "" {
								return
							}
							if pluginComicReader(p) == nil {
								a.toast = "漫画阅读器未就绪"
								a.redraw()
								return
							}
							start := 0
							if isCur && st.progress.PageIndex > 0 {
								start = st.progress.PageIndex
							}
							a.pluginOpenComicReader(p, st, chID, start)
							a.redraw()
						}).Children(func() {
						ui.Text(c, label).FontSize(mobS(13)).TextColor(ink).MaxLines(1).Grow(1).Shrink(1).MinWidth(0)
						if isCur {
							ui.Text(c, "读到 P"+strconv.Itoa(st.progress.PageIndex+1)).FontSize(mobS(10.5)).
								TextColor(pal.faint)
						}
					})
				}
			})
		}
		a.mobileBack(c)
	})
}

// mobileComicEpisodeLabel is a chapter's name, numbered by its place in the
// full chapter list so grouped lists keep the source's numbering.
func mobileComicEpisodeLabel(ep plugin.EpisodeItem, all []plugin.EpisodeItem) string {
	idx := 0
	for i, e := range all {
		if e.ID == ep.ID && e.Token == ep.Token {
			idx = i
			break
		}
	}
	return pluginEpisodeLabel(ep, idx)
}

// mobileComicReaderPage is the phone's reader: a vertical strip for 条漫, or
// one/two pages a screen, with a collapsible toolbar and a chapter drawer.
func (a *app) mobileComicReaderPage(c *ui.Context, p *pluginApp, pg *pluginPage) {
	r := pg.comicReader
	if r == nil {
		return
	}
	ui.Box(c.Key("mob-comic-reader")).Width(mobContentW()).Height(mob.h).
		Background(ui.Hex("#0d0f14")).Children(func() {
		switch {
		case r.loading && len(r.chapter.Pages) == 0:
			ui.Column(c).Width(mobContentW()).Height(mob.h).AlignItems(ui.Center).
				Justify(ui.Center).Children(func() {
				ui.Text(c, "正在加载漫画章节…").FontSize(mobS(14)).
					TextColor(ui.RGBA(255, 255, 255, 0.78))
			})
		case r.err != "" && len(r.chapter.Pages) == 0:
			a.mobileError(c, r.err, func() {
				r.err = ""
				a.pluginComicLoadChapter(p, r, r.chapter.ChapterID, r.pendingPage)
				a.redraw()
			})
		case len(r.chapter.Pages) == 0:
			ui.Column(c).Width(mobContentW()).Height(mob.h).AlignItems(ui.Center).
				Justify(ui.Center).Children(func() {
				ui.Text(c, "本话暂无可显示的图片").FontSize(mobS(14)).
					TextColor(ui.RGBA(255, 255, 255, 0.72))
			})
		default:
			switch p.comic.readMode {
			case comicReadSingle:
				a.mobileComicSingleCanvas(c, p, r)
			case comicReadDual:
				a.mobileComicDualCanvas(c, p, r)
			default:
				a.mobileComicWebtoonCanvas(c, p, r)
			}
		}
		if r.tocOpen {
			a.mobileComicTOC(c, p, r)
		} else if r.toolbarVisible {
			a.mobileComicToolbar(c, p, r)
		} else {
			ui.Row(c.Key("mob-comic-show-tb")).Absolute().Top(mobS(10)).Right(mobS(12)).
				Height(mobS(30)).Padding(0, mobS(10)).Radius(mobS(mobRadChip)).
				Background(ui.RGBA(15, 17, 24, 0.82)).Border(1, ui.RGBA(255, 255, 255, 0.14)).
				AlignItems(ui.Center).Gap(mobS(6)).OnClick(func() {
				r.toolbarVisible = true
				a.redraw()
			}).Children(func() {
				ui.Text(c, strconv.Itoa(r.pageIdx+1)+" / "+strconv.Itoa(max(1, len(r.chapter.Pages)))).
					FontSize(mobS(11.5)).FontWeight(600).TextColor(white)
				ui.Text(c, "工具栏").FontSize(mobS(11.5)).TextColor(ui.RGBA(255, 255, 255, 0.82))
			})
		}
	})
}

// mobileComicWebtoonCanvas is 条漫: the chapter's pages in one vertical strip,
// with the current page tracked from the scroll offset and progress saved as
// the viewer moves.
func (a *app) mobileComicWebtoonCanvas(c *ui.Context, p *pluginApp, r *pluginComicReaderState) {
	pages := r.chapter.Pages
	if len(r.pageHeights) != len(pages) {
		r.pageHeights = make([]float32, len(pages))
	}
	colW := mobContentW()
	topPad := float32(0)
	if r.toolbarVisible {
		topPad = mobS(52)
	}
	if r.jumpToPage > 0 && r.jumpToPage < len(r.pageHeights) {
		var y float32
		ready := true
		for i := 0; i < r.jumpToPage; i++ {
			if r.pageHeights[i] <= 0 {
				ready = false
				break
			}
			y += r.pageHeights[i]
		}
		if ready {
			r.scroll.ScrollTo(0, y, ui.Animation{})
			r.jumpToPage = -1
		}
	}
	if len(r.pageHeights) == len(pages) {
		var acc float32
		visIdx := 0
		midY := r.scroll.Y + mob.h*0.35
		for i, h := range r.pageHeights {
			if h <= 0 {
				h = colW * 1.4
			}
			if midY < acc+h || i == len(pages)-1 {
				visIdx = i
				break
			}
			acc += h
		}
		if visIdx != r.pageIdx {
			r.pageIdx = visIdx
			if r.lastSavedChapter != r.chapter.ChapterID || r.lastSavedPage != visIdx {
				if time.Since(r.lastSaveAt) >= 1200*time.Millisecond {
					a.pluginComicSaveProgress(p, r)
				}
			}
		}
	}
	comicWarmPages(p, pages, r.pageIdx, 3)
	ui.Scroll(c.Key("mob-comic-wt:"+r.chapter.ChapterID)).Width(mobContentW()).Height(mob.h).
		Padding(topPad, 0, mobS(32), 0).Gap(0).AlignItems(ui.Center).
		TrackScroll(&r.scroll).Children(func() {
		if r.chapter.PrevID != "" {
			ui.Row(c.Key("mob-comic-wt-prev-wrap")).Width(colW).Padding(mobS(12), mobS(12)).
				Justify(ui.Center).Children(func() {
				mobileComicBtn(c, "mob-comic-wt-prev", "载入上一话", false,
					ui.RGBA(255, 255, 255, 0.08), white, func() {
						a.pluginComicLoadChapter(p, r, r.chapter.PrevID, 0)
						a.redraw()
					})
			})
		}
		ui.Column(c.Key("mob-comic-wt-col")).Width(colW).Gap(0).Children(func() {
			for i, pg := range pages {
				var bmp *ui.Bitmap
				if p.img != nil && pg.URL != "" {
					bmp = p.img.getReadable(pg.URL)
				}
				sliceH := colW * 1.4
				if bmp != nil {
					if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
						sliceH = colW * float32(bh) / float32(bw)
					}
				} else if pg.Width > 0 && pg.Height > 0 {
					sliceH = colW * float32(pg.Height) / float32(pg.Width)
				}
				r.pageHeights[i] = sliceH
				slot := ui.Box(c.Key("mob-comic-wt-p-" + strconv.Itoa(i))).Width(colW).
					Height(sliceH).Center().Background(ui.Hex("#141720"))
				slot.Children(func() {
					if bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain)
					} else if p.img != nil && p.img.failedAt("@read:"+pg.URL) {
						ui.Text(c, "图片加载失败").FontSize(mobS(12.5)).
							TextColor(ui.RGBA(255, 255, 255, 0.55))
					} else {
						ui.Text(c, "P"+strconv.Itoa(i+1)).FontSize(mobS(13)).
							TextColor(ui.RGBA(255, 255, 255, 0.45))
					}
				})
			}
		})
		ui.Row(c.Key("mob-comic-wt-next-wrap")).Width(colW).Padding(mobS(20), mobS(12), mobS(36), mobS(12)).
			Gap(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			if r.chapter.PrevID != "" {
				mobileComicBtn(c, "mob-comic-wt-end-prev", "上一话", false,
					ui.RGBA(255, 255, 255, 0.08), white, func() {
						a.pluginComicLoadChapter(p, r, r.chapter.PrevID, 0)
						a.redraw()
					})
			}
			if r.chapter.NextID != "" {
				mobileComicBtn(c, "mob-comic-wt-end-next", "继续阅读下一话", false, pal.accent, white, func() {
					a.pluginComicLoadChapter(p, r, r.chapter.NextID, 0)
					a.redraw()
				})
			} else {
				ui.Text(c, "已是最新一话").FontSize(mobS(12.5)).
					TextColor(ui.RGBA(255, 255, 255, 0.6))
			}
		})
	})
}

// mobileComicSingleCanvas is 页漫单页: one page fitted to the frame, tap zones
// on the left and right to turn, the middle to toggle the toolbar.
func (a *app) mobileComicSingleCanvas(c *ui.Context, p *pluginApp, r *pluginComicReaderState) {
	pages := r.chapter.Pages
	idx := max(0, min(len(pages)-1, r.pageIdx))
	comicWarmPages(p, pages, idx, 2)
	ui.Box(c.Key("mob-comic-single")).Width(mobContentW()).Height(mob.h).AlignItems(ui.Center).
		Justify(ui.Center).Children(func() {
		pg := pages[idx]
		var bmp *ui.Bitmap
		if p.img != nil && pg.URL != "" {
			bmp = p.img.getReadable(pg.URL)
		}
		if bmp != nil {
			ui.Image(c, bmp).Width(mobContentW()).Height(mob.h - mobS(52)).Fit(ui.Contain)
		} else if p.img != nil && p.img.failedAt("@read:"+pg.URL) {
			ui.Text(c, "图片加载失败").FontSize(mobS(13)).TextColor(ui.RGBA(255, 255, 255, 0.6))
		} else {
			ui.Text(c, "P"+strconv.Itoa(idx+1)).FontSize(mobS(13)).TextColor(ui.RGBA(255, 255, 255, 0.5))
		}
		a.mobileComicZones(c, p, r, "mob-comic-single")
	})
}

// mobileComicDualCanvas is 宽屏双页: two pages side by side in the reading
// direction, with the same tap zones.
func (a *app) mobileComicDualCanvas(c *ui.Context, p *pluginApp, r *pluginComicReaderState) {
	pages := r.chapter.Pages
	leftIdx, rightIdx := comicDualSpreadIndices(max(0, min(len(pages)-1, r.pageIdx)), len(pages), p.comic.readDir)
	if r.pageIdx+1 < len(pages) {
		comicWarmPages(p, pages, r.pageIdx, 3)
	}
	slotW := mobContentW() / 2
	ui.Row(c.Key("mob-comic-dual")).Width(mobContentW()).Height(mob.h).AlignItems(ui.Center).Children(func() {
		for _, idx := range []int{leftIdx, rightIdx} {
			if idx < 0 || idx >= len(pages) {
				ui.Box(c).Width(slotW).Height(mob.h)
				continue
			}
			pg := pages[idx]
			ui.Box(c).Width(slotW).Height(mob.h).AlignItems(ui.Center).Justify(ui.Center).
				Children(func() {
					if p.img != nil && pg.URL != "" {
						if bmp := p.img.getReadable(pg.URL); bmp != nil {
							ui.Image(c, bmp).Width(slotW).Height(mob.h - mobS(52)).Fit(ui.Contain)
							return
						}
					}
					ui.Text(c, "P"+strconv.Itoa(idx+1)).FontSize(mobS(12)).
						TextColor(ui.RGBA(255, 255, 255, 0.45))
				})
		}
		a.mobileComicZones(c, p, r, "mob-comic-dual")
	})
}

// mobileComicZones lays the three invisible tap zones of a paged reader under
// the toolbar: left turns back, right forwards, middle toggles the toolbar.
func (a *app) mobileComicZones(c *ui.Context, p *pluginApp, r *pluginComicReaderState, key string) {
	ui.Row(c.Key(key + "-zones")).Absolute().Top(mobS(52)).Left(0).Right(0).Bottom(0).Children(func() {
		ui.Box(c.Key(key + "-zone-left")).Grow(1).FillHeight().OnClick(func() {
			a.pluginComicTurnByArrow(p, r, -1)
			a.redraw()
		})
		ui.Box(c.Key(key + "-zone-mid")).Grow(1).FillHeight().OnClick(func() {
			r.toolbarVisible = !r.toolbarVisible
			a.redraw()
		})
		ui.Box(c.Key(key + "-zone-right")).Grow(1).FillHeight().OnClick(func() {
			a.pluginComicTurnByArrow(p, r, 1)
			a.redraw()
		})
	})
}

// mobileComicToolbar is the reader's top bar: back, chapter title, the chapter
// drawer, the page mode, and prev/next chapter while they exist.
func (a *app) mobileComicToolbar(c *ui.Context, p *pluginApp, r *pluginComicReaderState) {
	ui.Column(c.Key("mob-comic-toolbar")).Absolute().Top(0).Left(0).Right(0).
		Background(ui.Hex("#0d0f14").Alpha(0.92)).Children(func() {
		ui.Row(c.Key("mob-comic-toolbar-row")).Width(mobContentW()).Height(mobS(48)).
			Padding(0, mobS(8)).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-comic-tb-back")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.mobilePop(c)
			}).Children(func() {
				ui.Icon(c, iconBack).Size(mobS(16), mobS(16)).TextColor(white)
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(mobS(1)).Children(func() {
				title := pluginFirstNonEmpty(r.chapter.Title, r.bookTitle)
				ui.Text(c, title).FontSize(mobS(12.5)).FontWeight(600).TextColor(white).
					MaxLines(1)
				ui.Text(c, strconv.Itoa(r.pageIdx+1)+" / "+strconv.Itoa(max(1, len(r.chapter.Pages)))).
					FontSize(mobS(10.5)).TextColor(ui.RGBA(255, 255, 255, 0.6))
			})
			modeLbl := "条漫"
			nextMode := comicReadSingle
			switch p.comic.readMode {
			case comicReadSingle:
				modeLbl, nextMode = "单页", comicReadDual
			case comicReadDual:
				modeLbl, nextMode = "双页", comicReadWebtoon
			}
			ui.Row(c.Key("mob-comic-tb-mode")).Height(mobS(30)).Padding(0, mobS(10)).
				Radius(mobS(mobRadChip)).Background(ui.RGBA(255, 255, 255, 0.12)).
				AlignItems(ui.Center).OnClick(func() {
				p.comic.readMode = nextMode
				if nextMode != comicReadWebtoon {
					// A paged mode jumps to the first page of the spread the
					// viewer was on, as the desktop's mode switch does.
					if nextMode == comicReadDual && r.pageIdx%2 == 1 {
						r.pageIdx--
					}
				}
				a.redraw()
			}).Children(func() {
				ui.Text(c, modeLbl).FontSize(mobS(11)).FontWeight(600).TextColor(white)
			})
			ui.Row(c.Key("mob-comic-tb-toc")).Height(mobS(30)).Padding(0, mobS(10)).
				Radius(mobS(mobRadChip)).Background(ui.RGBA(255, 255, 255, 0.12)).
				AlignItems(ui.Center).OnClick(func() {
				r.tocOpen = true
				a.redraw()
			}).Children(func() {
				ui.Text(c, "目录").FontSize(mobS(11)).FontWeight(600).TextColor(white)
			})
		})
		if r.loading {
			ui.Row(c.Key("mob-comic-tb-loading")).Width(mobContentW()).Height(mobS(26)).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "正在加载章节…").FontSize(mobS(11)).
					TextColor(ui.RGBA(255, 255, 255, 0.66))
			})
		}
	})
}

// mobileComicTOC is the chapter drawer of the reader: the episode list on the
// right, the current chapter marked, a tap loads it.
func (a *app) mobileComicTOC(c *ui.Context, p *pluginApp, r *pluginComicReaderState) {
	ui.Box(c.Key("mob-comic-toc-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.45)).OnClick(func() {
		r.tocOpen = false
		a.redraw()
	})
	panelW := min(mobContentW()*mobS(0.76), mobS(320))
	ui.Column(c.Key("mob-comic-toc")).Absolute().Top(0).Right(0).Bottom(0).Width(panelW).
		Padding(mobS(14), mobS(12)).Gap(mobS(8)).Background(ui.Hex("#14161c")).
		Border(1, ui.RGBA(255, 255, 255, 0.1)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
			ui.Text(c, "目录 · "+strconv.Itoa(len(r.episodes))+" 话").FontSize(mobS(14)).
				FontWeight(700).TextColor(white).Grow(1)
			ui.Box(c.Key("mob-comic-toc-close")).Size(mobS(30), mobS(30)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				r.tocOpen = false
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconClose).Size(mobS(13), mobS(13)).TextColor(mobRail)
			})
		})
		ui.Scroll(c.Key("mob-comic-toc-scroll")).Grow(1).TrackScroll(&r.tocScroll).Children(func() {
			ui.Column(c).Gap(mobS(4)).Children(func() {
				for _, ep := range r.episodes {
					chapter := ep
					chID := pluginFirstNonEmpty(chapter.ID, chapter.Token)
					label := mobileComicEpisodeLabel(chapter, r.episodes)
					on := chID != "" && chID == r.chapter.ChapterID
					ink := mobRail
					if on {
						ink = pal.accent
					}
					ui.Row(c.Key("mob-comic-toc-"+chID)).Width(panelW-mobS(24)).Height(mobS(40)).
						Padding(0, mobS(10)).Radius(mobS(8)).
						Background(onOff(on, pal.accent.Alpha(0.16), ui.Transparent)).
						AlignItems(ui.Center).OnClick(func() {
						if chID == "" {
							return
						}
						r.tocOpen = false
						a.pluginComicLoadChapter(p, r, chID, 0)
						a.redraw()
					}).Children(func() {
						ui.Text(c, label).FontSize(mobS(12.5)).TextColor(ink).
							FontWeight(onOff(on, 600, 400)).MaxLines(1)
					})
				}
			})
		})
	})
}

// mobileComicSearchPage is MyComic's answer to the phone's search field: the
// source manager's own aggregate search over the installed sources.
func (a *app) mobileComicSearchPage(q string) func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	return func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
		p := a.ensureActivePlugin()
		mgr := pluginComicManager(p)
		if p == nil || mgr == nil {
			return nil, "", false, errMobileDPNoPlugin
		}
		page := 1
		if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
			page = n
		}
		res, err := mgr.Search(ctx, q, "", page)
		if err != nil {
			return nil, "", false, err
		}
		cards := comicSummariesToCatalogCards(res.Items, "")
		// An empty page is the end even when a source keeps claiming another
		// page: asking again would loop on nothing.
		more := len(cards) > 0 && (res.HasMore || (res.MaxPage > 0 && page < res.MaxPage))
		items := a.mobileComicCards(p, cards)
		if page > 1 {
			// A source that does not honour the page number repeats its first
			// page for ever; keep only what is new and stop once a page brings
			// nothing but comics already on screen.
			_, _, existing, _, _, _ := mobSearch.list.snapshot()
			seen := make(map[string]bool, len(existing))
			for _, it := range existing {
				seen[it.key] = true
			}
			fresh := make([]mobileItem, 0, len(items))
			for _, it := range items {
				if seen[it.key] {
					continue
				}
				seen[it.key] = true
				fresh = append(fresh, it)
			}
			if len(fresh) == 0 {
				return nil, "", false, nil
			}
			items = fresh
		}
		next := ""
		if more {
			next = strconv.Itoa(page + 1)
		}
		return items, next, more, nil
	}
}
