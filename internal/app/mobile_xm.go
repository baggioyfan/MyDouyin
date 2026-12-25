package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/xm"
)

// The phone's MyXimalaya. The desktop's tenth mode is a pointer's four roots
// and a dock; a phone holds the same xmApp -- the client, the player, the
// checkpoint ledger, the listen-time reports -- and drops the window furniture.
// Every load and every playback call here is the desktop's own: the phone
// draws different boxes around the same state, so a subscription made on the
// desk and a spot saved on the bus are the same records.
//
// The sound plays through media.OpenAudio, whose phone build streams the
// file over Range reads into mygo/audio and AudioTrack. The desktop's own
// loudness tap and engine are theirs; the phone keeps the stream's level.
//
// Back walks the same page stack the desktop pops with Esc: a search or an
// album page pushes onto xmApp.stack, and the frame's back button calls
// xmPop on it before anything under it moves.

var mobXm struct {
	rankOn      bool // 发现: 榜单 vs 分类
	playerOpen  bool // the full player page stands over the roots
	searchQ     string
	searchInput ui.Handle

	seekV     float64 // the seek bar's seconds while a drag moves it
	seekDirty bool
	seekAt    float64 // where the drag rested, applied the frame it rests

	discSC ui.ScrollState
	mineSC ui.ScrollState
	pageSC ui.ScrollState
}

// mobileXmRoot is the source's one entry: the frame hands it the tab's key
// every frame. A stack page (search, album) covers the roots; a playing
// track keeps a bar above the tab row, and a tap on it opens the full player.
func (a *app) mobileXmRoot(c *ui.Context, root string) {
	x := a.ensureXM()
	if x == nil || x.svc == nil {
		a.mobilePlaceholder(c, "喜马拉雅 · "+root, "听书还没就绪")
		return
	}
	x.signedIn = x.svc.LoggedIn()
	x.session = x.svc.CurrentSession()
	a.xmEnsureActiveLoaded()

	ui.Column(c.Key("mob-xm")).Width(mobContentW()).Grow(1).Background(mobInk).Children(func() {
		if mobXm.playerOpen {
			a.mobileXmPlayer(c, x)
			return
		}
		if top := x.top(); top != nil {
			a.mobileXmStackPage(c, x, top)
			a.mobileXmMiniBar(c, x)
			return
		}
		var want xmRootKind
		switch root {
		case "discover":
			want = onOff(mobXm.rankOn, xmRootRank, xmRootCategory)
		case "mine":
			want = xmRootSub
		default:
			want = xmRootRecommend
		}
		if x.root != want {
			a.xmSelectRoot(want)
		}
		switch x.root {
		case xmRootCategory:
			a.mobileXmCategory(c, x)
		case xmRootRank:
			a.mobileXmRank(c, x)
		case xmRootSub:
			a.mobileXmMine(c, x)
		default:
			a.mobileXmHome(c, x)
		}
		a.mobileXmMiniBar(c, x)
	})
}

// mobileXmAlbumCard is an album as a phone grid cell: the cover, its title,
// who reads it, and what it is. A tap opens the album page.
func (a *app) mobileXmAlbumCard(c *ui.Context, x *xmApp, key string, al xm.Album, w float32) {
	ui.Column(c.Key(key)).Width(w).Gap(mobS(6)).Children(func() {
		ui.Box(c.Key(key+"-cv")).Size(w, w*1.33).Radius(mobS(10)).Clip().
			Background(ui.RGBA(255, 255, 255, 0.06)).Children(func() {
			a.xmCoverImage(c, x, al.CoverURL, al.Title, thumbEdge)
		})
		ui.Text(c, firstNonEmptyStr(al.Title, al.ID)).FontSize(mobS(13)).FontWeight(600).
			TextColor(mobRail).MaxLines(2)
		ui.Text(c, strings.TrimSpace(al.Author)).FontSize(mobS(11)).TextColor(mobDim).
			MaxLines(1).SingleLine()
		ui.Text(c, mobileXmAlbumMeta(al)).FontSize(mobS(10.5)).TextColor(mobDim).SingleLine()
		ui.Box(c.Key(key + "-open")).FillWidth().Height(mobS(30)).Radius(mobS(mobRadChip)).
			AlignItems(ui.Center).Justify(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0.08)).Children(func() {
			ui.Row(c).Gap(mobS(4)).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconPlay).Size(mobS(10), mobS(10)).TextColor(mobRail)
				ui.Text(c, "看专辑").FontSize(mobS(11.5)).FontWeight(600).TextColor(mobRail).SingleLine()
			})
		})
	}).OnClick(func() {
		a.xmOpenAlbum(al)
		a.redraw()
	})
}

// mobileXmAlbumMeta is one line of what an album is: how long, how well liked.
func mobileXmAlbumMeta(al xm.Album) string {
	parts := []string{}
	if al.TrackCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 集", al.TrackCount))
	}
	if al.IsFinished {
		parts = append(parts, "完结")
	}
	if al.Score > 0 {
		parts = append(parts, fmt.Sprintf("%.1f 分", al.Score))
	}
	return strings.Join(parts, " · ")
}

// mobileXmGridCols is how many albums one row holds: two on a phone, and as
// many more as the width buys. Covers keep their size instead of stretching --
// two to a tablet's row were posters, and everything under them was pushed off
// the page (2026-12-09).
func mobileXmGridCols() int {
	gap := mobS(12)
	target := mobS(150)
	n := int((mobContentW() - mobS(32) + gap) / (target + gap))
	if n < 2 {
		n = 2
	}
	if n > 8 {
		n = 8
	}
	return n
}

// mobileXmAlbumGrid lays albums out as many to a row as the screen holds, the
// shape a grid of covers wants: taller than wide, and never wider than a
// phone's two.
func (a *app) mobileXmAlbumGrid(c *ui.Context, x *xmApp, key string, items []xm.Album) {
	if len(items) == 0 {
		return
	}
	gap := mobS(12)
	cols := mobileXmGridCols()
	w := (mobContentW() - mobS(32) - gap*float32(cols-1)) / float32(cols)
	for row := 0; row*cols < len(items); row++ {
		at := row
		ui.Row(c.Key(fmt.Sprintf("%s-r%d", key, at))).Width(mobContentW() - mobS(32)).Gap(gap).Children(func() {
			for k := 0; k < cols; k++ {
				i := at*cols + k
				if i >= len(items) {
					return
				}
				a.mobileXmAlbumCard(c, x, fmt.Sprintf("%s-a%d", key, i), items[i], w)
			}
		})
	}
}

// mobileXmErrorRow is a failed page section: what went wrong, one way back.
// mobileError fills the frame; a root's section only owns a strip of it.
func (a *app) mobileXmErrorRow(c *ui.Context, key, msg string, retry func()) {
	ui.Column(c.Key(key)).Width(mobContentW() - mobS(32)).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msg).FontSize(mobS(12)).TextColor(mobDim).MaxLines(3).TextAlign(ui.Center)
		ui.Box(c.Key(key + "-retry")).Height(mobS(30)).PaddingX(mobS(14)).Radius(mobS(mobRadChip)).
			AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
			retry()
			a.redraw()
		}).Background(ui.RGBA(255, 255, 255, 0.08)).Children(func() {
			ui.Text(c, "重试").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail).SingleLine()
		})
	})
}

// mobileXmHome is 推荐: the search field over the day's shelves, the feed's
// channel pills narrowing what the home service hands out.
func (a *app) mobileXmHome(c *ui.Context, x *xmApp) {
	a.xmEnsureHotWords()
	hint := "搜专辑、声音"
	if len(x.hotWords) > 0 {
		hint = "大家都在搜：" + x.hotWords[0]
	}
	ui.Column(c.Key("mob-xm-home")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c.Key("mob-xm-field")).Width(mobContentW()).Height(mobS(40)).
			Padding(0, mobS(16)).Gap(mobS(8)).AlignItems(ui.Center).
			Background(ui.RGBA(255, 255, 255, 0.09)).Children(func() {
			ui.Icon(c, iconSearch).Size(mobS(14), mobS(14)).TextColor(mobDim)
			in := ui.TextInputBase(c.Key("mob-xm-query"), &mobXm.searchQ).
				Bind(&mobXm.searchInput).Grow(1).MinWidth(0).
				Placeholder(hint).FontSize(mobS(13.5)).Label("搜索喜马拉雅")
			if in.Submitted() {
				a.xmSearch(mobXm.searchQ)
				mobXm.searchQ = ""
				a.redraw()
			}
			ui.Box(c.Key("mob-xm-go")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmSearch(mobXm.searchQ)
				mobXm.searchQ = ""
				a.redraw()
			}).Children(func() {
				ui.Text(c, "搜索").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail).SingleLine()
			})
		})
		if x.feedErr != "" {
			ui.Box(c).Padding(mobS(10), mobS(16)).Children(func() {
				a.mobileXmErrorRow(c, "mob-xm-feed-err", x.feedErr, func() { a.xmLoadHomeFeed(true) })
			})
		}
		if len(x.channels) > 1 {
			labels := make([]string, 0, len(x.channels))
			for _, ch := range x.channels {
				labels = append(labels, ch.Title)
			}
			ui.Box(c).Padding(0, mobS(16)).Children(func() {
				a.mobilePillRow(c, "mob-xm-ch", labels, x.channelIdx, func(i int) {
					if x.channelIdx != i {
						x.channelIdx = i
						a.xmLoadHomeFeed(true)
						a.redraw()
					}
				})
			})
		}
		ui.Scroll(c.Key("mob-xm-feed")).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
			Gap(mobS(14)).TrackScroll(&mobXm.discSC).Children(func() {
			shown := map[string]bool{}
			for _, sh := range x.feed.Shelves {
				if len(sh.Items) == 0 {
					continue
				}
				ui.Text(c, sh.Title).FontSize(mobS(15)).FontWeight(700).TextColor(mobRail).SingleLine()
				a.mobileXmShelfRow(c, x, sh)
				for _, al := range sh.Items {
					shown[al.ID] = true
				}
			}
			rest := make([]xm.Album, 0, len(x.feed.Items))
			for _, al := range x.feed.Items {
				if !shown[al.ID] {
					rest = append(rest, al)
				}
			}
			if len(rest) > 0 {
				if len(x.feed.Shelves) > 0 {
					ui.Text(c, "更多推荐").FontSize(mobS(15)).FontWeight(700).TextColor(mobRail).SingleLine()
				}
				a.mobileXmAlbumGrid(c, x, "mob-xm-feed-g", rest)
			}
			if x.feedLoading && len(x.feed.Items) == 0 {
				ui.Spinner(c).TextColor(mobDim)
			}
		})
	})
}

// mobileXmShelfCols is how many cards a shelf shows across, and how wide each
// one is. The phone's own three, and one more for every card the width buys.
// Counting whole cards instead of dividing the width by a fixed measure is
// what keeps the last one whole: the strip used to show three and a half on a
// tablet, the half hanging off the edge over an empty page (2026-12-09).
func mobileXmShelfCols() (cols int, cardW float32) {
	gap := mobS(10)
	avail := mobContentW() - mobS(32)
	cols = int((avail + gap) / (mobS(108) + gap))
	if cols < 3 {
		cols = 3
	}
	if cols > 8 {
		cols = 8
	}
	return cols, (avail - gap*float32(cols-1)) / float32(cols)
}

// mobileXmShelfH is a strip's height: the cover plus every line the card draws
// under it, two title lines included, so the 看专辑 button at its foot is
// drawn rather than cut in half -- the strip used to budget 74 for a foot that
// needs a hundred and twenty (2026-12-09).
func mobileXmShelfH(cardW float32) float32 {
	const line = 1.18 // what mygo gives a line of text, per point of font size
	return cardW*1.33 + mobS(6) +
		mobS(13)*line*2 + mobS(6) + mobS(11)*line + mobS(6) + mobS(10.5)*line +
		mobS(6) + mobS(30)
}

// mobileXmShelfRow is a shelf's albums: one sideways strip on a phone, and on
// a screen wide enough for four across, rows that fill the page. The strip is
// the phone's own shape -- it slides, so three cards go a long way -- but a
// tablet got the same three over half a page of black, with the shelves under
// them left below the fold (2026-12-09).
func (a *app) mobileXmShelfRow(c *ui.Context, x *xmApp, sh xm.Shelf) {
	cols, cardW := mobileXmShelfCols()
	if cols > 3 {
		for row := 0; row*cols < len(sh.Items); row++ {
			at := row
			ui.Row(c.Key(fmt.Sprintf("mob-xm-shelf:%s-r%d", sh.ID, at))).
				Width(mobContentW() - mobS(32)).Gap(mobS(10)).Children(func() {
				for k := 0; k < cols; k++ {
					i := at*cols + k
					if i >= len(sh.Items) {
						return
					}
					a.mobileXmAlbumCard(c, x, fmt.Sprintf("mob-xm-sh:%s-%d", sh.ID, i), sh.Items[i], cardW)
				}
			})
		}
		return
	}
	ui.Scroll(c.Key("mob-xm-shelf:" + sh.ID)).Width(mobContentW() - mobS(32)).Height(mobileXmShelfH(cardW)).
		Gap(mobS(10)).Children(func() {
		ui.Row(c).Gap(mobS(10)).Children(func() {
			for i, al := range sh.Items {
				a.mobileXmAlbumCard(c, x, fmt.Sprintf("mob-xm-sh:%s-%d", sh.ID, i), al, cardW)
			}
		})
	})
}

// mobileXmDiscover is 分类, with a pill that turns it into 榜单.
func (a *app) mobileXmCategory(c *ui.Context, x *xmApp) {
	a.xmEnsureCategoryLoaded()
	ui.Column(c.Key("mob-xm-cat")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Box(c).Padding(mobS(10), mobS(16), 0, mobS(16)).Children(func() {
			a.mobilePillRow(c, "mob-xm-root", []string{"分类", "榜单"}, 0, func(i int) {
				mobXm.rankOn = i == 1
				a.redraw()
			})
		})
		ui.Box(c).Padding(0, mobS(16)).Children(func() {
			labels := make([]string, 0, len(xmCategorySorts))
			for _, srt := range xmCategorySorts {
				labels = append(labels, srt.label)
			}
			active := 0
			for i, srt := range xmCategorySorts {
				if srt.code == x.catSort {
					active = i
				}
			}
			a.mobilePillRow(c, "mob-xm-sort", labels, active, func(i int) {
				if code := xmCategorySorts[i].code; x.catSort != code {
					x.catSort = code
					a.xmLoadCategoryAlbums(true)
					a.redraw()
				}
			})
		})
		a.mobileXmCatPills(c, x)
		if x.catsErr != "" {
			ui.Box(c).Padding(mobS(6), mobS(16)).Children(func() {
				a.mobileXmErrorRow(c, "mob-xm-cats", x.catsErr, func() { a.xmEnsureCategoryLoaded() })
			})
		}
		a.mobileXmAlbumPage(c, x, "mob-xm-cat-list", x.catAlbums,
			func() { a.xmLoadCategoryAlbums(false) })
	})
}

// mobileXmCatPills is the category row: one tap narrows the list under it.
func (a *app) mobileXmCatPills(c *ui.Context, x *xmApp) {
	if len(x.cats) == 0 {
		return
	}
	labels := make([]string, 0, len(x.cats))
	active := 0
	for i, cat := range x.cats {
		labels = append(labels, xmFirstNonEmpty(cat.Title, cat.Name, fmt.Sprintf("#%d", cat.ID)))
		if cat.ID == x.catID {
			active = i
		}
	}
	ui.Box(c).Padding(0, mobS(16)).Children(func() {
		a.mobilePillRow(c, "mob-xm-cats", labels, active, func(i int) {
			if cid := x.cats[i].ID; x.catID != cid {
				x.catID = cid
				a.xmLoadCategoryAlbums(true)
				a.redraw()
			}
		})
	})
}

// mobileXmRank is 榜单: the boards as pills, the board's albums under them.
func (a *app) mobileXmRank(c *ui.Context, x *xmApp) {
	a.xmEnsureRankLoaded(false)
	ui.Column(c.Key("mob-xm-rank")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Box(c).Padding(mobS(10), mobS(16), 0, mobS(16)).Children(func() {
			a.mobilePillRow(c, "mob-xm-root", []string{"分类", "榜单"}, 1, func(i int) {
				mobXm.rankOn = i == 1
				a.redraw()
			})
		})
		if len(x.boards) > 0 {
			labels := make([]string, 0, len(x.boards))
			for _, bd := range x.boards {
				labels = append(labels, bd.Title)
			}
			ui.Box(c).Padding(0, mobS(16)).Children(func() {
				a.mobilePillRow(c, "mob-xm-boards", labels, x.boardIdx, func(i int) {
					if x.boardIdx != i {
						x.boardIdx = i
						a.xmLoadRankAlbums(true)
						a.redraw()
					}
				})
			})
		}
		if x.rankErr != "" {
			ui.Box(c).Padding(mobS(6), mobS(16)).Children(func() {
				a.mobileXmErrorRow(c, "mob-xm-rank", x.rankErr, func() { a.xmLoadRankAlbums(true) })
			})
		}
		ui.Scroll(c.Key("mob-xm-rank-list")).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
			Gap(mobS(12)).TrackScroll(&mobXm.mineSC).Children(func() {
			a.mobileXmAlbumGrid(c, x, "mob-xm-rank-g", x.rankAlbums)
			if x.rankLoading && len(x.rankAlbums) == 0 {
				ui.Spinner(c).TextColor(mobDim)
			}
		})
	})
}

// mobileXmMine is 我的: the subscriptions, and the listening history the
// desktop merges into the timeline.
func (a *app) mobileXmMine(c *ui.Context, x *xmApp) {
	a.xmEnsureSubLoaded(x.subTab == xmSubHistory)
	ui.Column(c.Key("mob-xm-mine")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Box(c).Padding(mobS(10), mobS(16), 0, mobS(16)).Children(func() {
			a.mobilePillRow(c, "mob-xm-mine-tab", []string{"订阅", "收听历史"},
				onOff(x.subTab == xmSubHistory, 1, 0), func(i int) {
					tab := xmSubAlbums
					if i == 1 {
						tab = xmSubHistory
					}
					if x.subTab != tab {
						x.subTab = tab
						a.xmEnsureSubLoaded(true)
						a.redraw()
					}
				})
		})
		ui.Scroll(c.Key("mob-xm-mine-list")).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
			Gap(mobS(12)).TrackScroll(&mobXm.mineSC).Children(func() {
			if x.subTab == xmSubHistory {
				a.mobileXmHistory(c, x)
				return
			}
			if x.subsErr != "" {
				a.mobileXmErrorRow(c, "mob-xm-subs", x.subsErr, func() { a.xmEnsureSubLoaded(true) })
			}
			a.mobileXmAlbumGrid(c, x, "mob-xm-subs", x.subs)
			if x.subsLoading && len(x.subs) == 0 {
				ui.Spinner(c).TextColor(mobDim)
			}
		})
	})
}

// mobileXmHistory is 收听历史: where the listening stopped, one tap picking
// the album and the spot up together.
func (a *app) mobileXmHistory(c *ui.Context, x *xmApp) {
	if x.histErr != "" {
		a.mobileXmErrorRow(c, "mob-xm-hist", x.histErr, func() { a.xmEnsureSubLoaded(true) })
	}
	if x.histLoading && len(x.hist) == 0 {
		ui.Spinner(c).TextColor(mobDim)
		return
	}
	if len(x.hist) == 0 {
		ui.Text(c, "还没有收听记录").FontSize(mobS(12.5)).TextColor(mobDim)
		return
	}
	for i, h := range x.hist {
		a.mobileXmHistoryRow(c, x, fmt.Sprintf("mob-xm-h%d", i), h)
	}
}

func (a *app) mobileXmHistoryRow(c *ui.Context, x *xmApp, key string, h xm.HistoryEntry) {
	ui.Row(c.Key(key)).Width(mobContentW() - mobS(32)).Radius(mobS(12)).
		Background(ui.RGBA(255, 255, 255, 0.05)).Padding(mobS(10)).Gap(mobS(10)).
		AlignItems(ui.Center).OnClick(func() {
		al := xm.Album{ID: h.AlbumID, Title: h.AlbumTitle, Author: h.Author, CoverURL: h.CoverURL}
		a.xmOpenAlbum(al)
		if h.TrackID != "" {
			a.xmPlayAlbumTrackByID(al, h.TrackID, h.TrackTitle, h.OrderNo, time.Duration(h.PositionSec)*time.Second)
		} else {
			a.xmPlayFirstAlbumTrack(al, max(1, h.OrderNo), time.Duration(h.PositionSec)*time.Second)
		}
		a.redraw()
	}).Children(func() {
		ui.Box(c.Key(key+"-cv")).Size(mobS(52), mobS(52)).Radius(mobS(8)).Clip().
			Background(ui.RGBA(255, 255, 255, 0.07)).Shrink(0).Children(func() {
			a.xmCoverImage(c, x, h.CoverURL, h.AlbumTitle, thumbEdge)
		})
		ui.Column(c.Key(key + "-tx")).Grow(1).Gap(mobS(3)).Children(func() {
			ui.Text(c, firstNonEmptyStr(h.AlbumTitle, h.TrackTitle, h.AlbumID)).FontSize(mobS(13.5)).
				FontWeight(600).TextColor(mobRail).MaxLines(1).SingleLine()
			line := ""
			if h.OrderNo > 0 {
				line += fmt.Sprintf("第 %d 集", h.OrderNo)
			}
			if h.TrackTitle != "" {
				if line != "" {
					line += " · "
				}
				line += h.TrackTitle
			}
			if line != "" {
				ui.Text(c, line).FontSize(mobS(11.5)).TextColor(mobDim).MaxLines(1).SingleLine()
			}
			if h.PositionSec > 0 {
				prog := xmDurationClock(h.PositionSec)
				if h.DurationSec > 0 {
					prog += " / " + xmDurationClock(h.DurationSec)
				}
				ui.Text(c, "收听至 "+prog).FontSize(mobS(10.5)).TextColor(mobDim).SingleLine()
			}
		})
		ui.Icon(c, iconPlay).Size(mobS(16), mobS(16)).TextColor(mobRail).Shrink(0)
	})
}

// mobileXmStackPage draws what a push put on the desktop's page stack: a
// search, or an album. The back button is xmPop itself.
func (a *app) mobileXmStackPage(c *ui.Context, x *xmApp, top *xmPage) {
	ui.Column(c.Key("mob-xm-page")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Row(c.Key("mob-xm-page-bar")).Width(mobContentW()).Height(mobS(48)).
			Padding(0, mobS(12)).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-xm-back")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmPop()
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconBack).Size(mobS(16), mobS(16)).TextColor(mobRail)
			})
			ui.Text(c, firstNonEmptyStr(top.title, "喜马拉雅")).FontSize(mobS(15.5)).FontWeight(700).
				TextColor(mobRail).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		})
		if top.kind == xmPageSearch {
			a.mobileXmSearch(c, x, top.search)
			return
		}
		a.mobileXmAlbum(c, x, top.detail)
	})
}

// mobileXmSearch is the search answer page: 专辑 and 声音 as pills over their
// lists, the loads more the same calls the desktop's grid foot makes.
func (a *app) mobileXmSearch(c *ui.Context, x *xmApp, st *xmSearchState) {
	if st == nil {
		return
	}
	ui.Column(c.Key("mob-xm-search")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Box(c).Padding(0, mobS(16)).Children(func() {
			a.mobilePillRow(c, "mob-xm-stab", []string{"专辑", "声音"},
				onOff(st.tab == xmSearchTabTracks, 1, 0), func(i int) {
					tab := xmSearchTabAlbums
					if i == 1 {
						tab = xmSearchTabTracks
					}
					if st.tab != tab {
						st.tab = tab
						a.xmEnsureSearchLoaded(st)
						a.redraw()
					}
				})
		})
		ui.Scroll(c.Key("mob-xm-sres")).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
			Gap(mobS(12)).TrackScroll(&mobXm.pageSC).Children(func() {
			if st.tab == xmSearchTabAlbums {
				l := st.albums
				if l.err != "" {
					a.mobileXmErrorRow(c, "mob-xm-salb", l.err, func() { a.xmLoadSearchAlbums(st, false) })
				}
				a.mobileXmAlbumGrid(c, x, "mob-xm-salb-g", l.items)
				a.mobileXmMoreRow(c, "mob-xm-salb-more", l.loading, l.hasMore, len(l.items), "未找到相关专辑",
					func() { a.xmLoadSearchAlbums(st, false) })
				return
			}
			l := st.tracks
			if l.err != "" {
				a.mobileXmErrorRow(c, "mob-xm-str", l.err, func() { a.xmLoadSearchTracks(st, false) })
			}
			for i, tr := range l.items {
				a.mobileXmTrackLine(c, x, fmt.Sprintf("mob-xm-str%d", i), tr, firstNonEmptyStr(tr.AlbumTitle, tr.Author))
			}
			a.mobileXmMoreRow(c, "mob-xm-str-more", l.loading, l.hasMore, len(l.items), "未找到相关声音",
				func() { a.xmLoadSearchTracks(st, false) })
		})
	})
}

// mobileXmAlbumPage draws an album list that pages: what 分类 and 榜单 hand
// back, with the 加载更多 the list's own state asks for.
func (a *app) mobileXmAlbumPage(c *ui.Context, x *xmApp, key string, l *xmAlbumList, load func()) {
	ui.Scroll(c.Key(key)).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
		Gap(mobS(12)).TrackScroll(&mobXm.discSC).Children(func() {
		if l.err != "" {
			a.mobileXmErrorRow(c, key+"-err", l.err, load)
		}
		a.mobileXmAlbumGrid(c, x, key+"-g", l.items)
		a.mobileXmMoreRow(c, key+"-more", l.loading, l.hasMore, len(l.items), "该分类下暂无专辑", load)
	})
}

// mobileXmTrackLine is one track of a list that is not an album page: the
// cover, the title, what it belongs to. A tap plays it where it stands.
func (a *app) mobileXmTrackLine(c *ui.Context, x *xmApp, key string, tr xm.Track, sub string) {
	isPlaying := x.player.active && x.player.track.ID == tr.ID
	ui.Row(c.Key(key)).Width(mobContentW() - mobS(32)).Radius(mobS(12)).
		Background(ui.RGBA(255, 255, 255, 0.05)).Padding(mobS(10)).Gap(mobS(10)).
		AlignItems(ui.Center).OnClick(func() {
		a.xmPlayStandaloneTrack(tr, 0)
		a.redraw()
	}).Children(func() {
		ui.Box(c.Key(key+"-cv")).Size(mobS(40), mobS(40)).Radius(mobS(7)).Clip().
			Background(ui.RGBA(255, 255, 255, 0.07)).Shrink(0).Children(func() {
			a.xmCoverImage(c, x, tr.CoverURL, tr.Title, thumbEdge)
		})
		ui.Column(c.Key(key + "-tx")).Grow(1).Gap(mobS(2)).Children(func() {
			ui.Text(c, firstNonEmptyStr(tr.Title, tr.ID)).FontSize(mobS(13.5)).
				FontWeight(onOff(isPlaying, 600, 400)).TextColor(onOff(isPlaying, ui.Hex("#7C9EF5"), mobRail)).
				MaxLines(1).SingleLine()
			if sub := strings.TrimSpace(sub); sub != "" {
				ui.Text(c, sub).FontSize(mobS(11)).TextColor(mobDim).MaxLines(1).SingleLine()
			}
		})
		if tr.IsPaid && !tr.IsAuthorized {
			ui.Box(c).Height(mobS(19)).PaddingX(mobS(6)).Radius(mobS(5)).AlignItems(ui.Center).
				Background(ui.Hex("#e6a23c").Alpha(0.16)).Shrink(0).Children(func() {
				ui.Text(c, "VIP").FontSize(mobS(10.5)).FontWeight(700).TextColor(ui.Hex("#e6a23c")).SingleLine()
			})
		}
		if tr.DurationSec > 0 {
			ui.Text(c, xmDurationClock(tr.DurationSec)).FontSize(mobS(11)).TextColor(mobDim).SingleLine()
		}
	})
}

// mobileXmAlbum is the album page: what it is, 订阅, and its tracks in the
// order the page's pill asks for.
func (a *app) mobileXmAlbum(c *ui.Context, x *xmApp, d *xmDetailState) {
	if d == nil {
		return
	}
	a.xmEnsureDetailLoaded(d)
	al := d.album
	ui.Scroll(c.Key("mob-xm-alb")).Grow(1).Padding(mobS(12), mobS(16), mobS(20)+mobDockClear(), mobS(16)).
		Gap(mobS(12)).TrackScroll(&mobXm.pageSC).Children(func() {
		ui.Row(c.Key("mob-xm-alb-hero")).Width(mobContentW() - mobS(32)).Gap(mobS(12)).AlignItems(ui.Center).Children(func() {
			hero := max(mobS(96), min(mobContentW()*0.12, mobS(170)))
			ui.Box(c.Key("mob-xm-alb-cv")).Size(hero, hero).Radius(mobS(12)).Clip().
				Background(ui.RGBA(255, 255, 255, 0.06)).Shrink(0).Children(func() {
				a.xmCoverImage(c, x, al.CoverURL, al.Title, thumbEdge)
			})
			ui.Column(c.Key("mob-xm-alb-tx")).Grow(1).Gap(mobS(4)).Children(func() {
				ui.Text(c, firstNonEmptyStr(al.Title, al.ID)).FontSize(mobS(16)).FontWeight(700).
					TextColor(mobRail).MaxLines(2)
				if au := strings.TrimSpace(al.Author); au != "" {
					ui.Text(c, au).FontSize(mobS(12)).TextColor(mobDim).SingleLine()
				}
				if meta := mobileXmAlbumMeta(al); meta != "" {
					ui.Text(c, meta).FontSize(mobS(11)).TextColor(mobDim).SingleLine()
				}
			})
		})
		// 播放 and 订阅 keep a phone's measure even when the screen is a
		// tablet's: two buttons across 1350 points read as banners, not taps
		// (2026-12-09).
		opsW := min(mobContentW()-mobS(32), mobS(520))
		ui.Row(c.Key("mob-xm-alb-ops")).Width(opsW).Gap(mobS(10)).Children(func() {
			playW := (opsW - mobS(10)) * 2 / 3
			ui.Box(c.Key("mob-xm-alb-play")).Width(playW).Height(mobS(38)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmStartOrResumeDetail(d)
				mobXm.playerOpen = true
				a.redraw()
			}).Background(ui.Hex("#7C9EF5")).Children(func() {
				ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconPlay).Size(mobS(13), mobS(13)).TextColor(white)
					ui.Text(c, "播放").FontSize(mobS(14)).FontWeight(700).TextColor(white).SingleLine()
				})
			})
			ui.Box(c.Key("mob-xm-alb-sub")).Grow(1).Height(mobS(38)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmToggleSubscribed(d)
				a.redraw()
			}).Background(ui.RGBA(255, 255, 255, 0.08)).Children(func() {
				subs := x.svc != nil && x.svc.IsSubscribed(al.ID)
				ui.Row(c).Gap(mobS(5)).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconStar).Size(mobS(12), mobS(12)).
						TextColor(onOff(subs, ui.Hex("#F5C26B"), mobRail))
					ui.Text(c, onOff(subs, "已订阅", "订阅")).FontSize(mobS(13)).FontWeight(600).
						TextColor(mobRail).SingleLine()
				})
			})
		})
		ui.Row(c.Key("mob-xm-alb-order")).Width(mobContentW() - mobS(32)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("共 %d 集", max(d.totalTracks, al.TrackCount))).FontSize(mobS(12)).
				TextColor(mobDim).Grow(1).SingleLine()
			ui.Box(c.Key("mob-xm-alb-order-btn")).Height(mobS(28)).PaddingX(mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmToggleDetailOrder(d)
				a.redraw()
			}).Background(ui.RGBA(255, 255, 255, 0.08)).Children(func() {
				ui.Text(c, onOff(d.ascending, "正序", "倒序")).FontSize(mobS(12)).FontWeight(600).
					TextColor(mobRail).SingleLine()
			})
		})
		if d.tracksErr != "" {
			a.mobileXmErrorRow(c, "mob-xm-tracks", d.tracksErr, func() { a.xmLoadAlbumTracks(d, d.page, true) })
		}
		for i, tr := range d.tracks {
			a.mobileXmDetailTrack(c, x, d, i, tr)
		}
		if d.tracksLoading && len(d.tracks) == 0 {
			ui.Spinner(c).TextColor(mobDim)
		}
		a.mobileXmMoreRow(c, "mob-xm-alb-more", d.tracksLoading, d.page < d.maxPage, len(d.tracks),
			"", func() { a.xmLoadAlbumTracks(d, d.page+1, false) })
	})
}

// mobileXmDetailTrack is one track of the album page, the desktop's row with
// the phone's colors: the current one glows, a tap on it toggles.
func (a *app) mobileXmDetailTrack(c *ui.Context, x *xmApp, d *xmDetailState, idx int, tr xm.Track) {
	isCurrent := x.player.active && x.player.track.ID != "" && x.player.track.ID == tr.ID
	orderNo := tr.OrderNo
	if orderNo <= 0 {
		offset := (max(1, d.page)-1)*xmTrackPageSize + idx
		if !d.ascending && max(d.totalTracks, d.album.TrackCount) > 0 {
			orderNo = max(1, max(d.totalTracks, d.album.TrackCount)-offset)
		} else {
			orderNo = offset + 1
		}
	}
	key := "mob-xm-dtr:" + tr.ID
	ui.Row(c.Key(key)).Width(mobContentW()-mobS(32)).Radius(mobS(10)).Height(mobS(46)).
		Background(onOff(isCurrent, ui.Hex("#7C9EF5").Alpha(0.15), ui.RGBA(255, 255, 255, 0.04))).
		Padding(0, mobS(10)).Gap(mobS(10)).AlignItems(ui.Center).OnClick(func() {
		if isCurrent {
			a.xmTogglePlay()
		} else {
			a.xmPlayFromDetail(d, idx, 0)
		}
		a.redraw()
	}).Children(func() {
		if isCurrent {
			ui.Icon(c, onOff(x.player.paused, iconPause, iconPlay)).Size(mobS(12), mobS(12)).
				TextColor(ui.Hex("#7C9EF5")).Shrink(0)
		} else {
			ui.Text(c, fmt.Sprintf("%d", orderNo)).FontSize(mobS(12)).TextColor(mobDim).
				Width(mobS(26)).SingleLine()
		}
		ui.Text(c, firstNonEmptyStr(tr.Title, tr.ID)).FontSize(mobS(13.5)).
			FontWeight(onOff(isCurrent, 600, 400)).
			TextColor(onOff(isCurrent, ui.Hex("#7C9EF5"), mobRail)).
			MaxLines(1).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if isCurrent && x.player.loading {
			ui.Text(c, "加载中…").FontSize(mobS(10.5)).TextColor(ui.Hex("#7C9EF5")).SingleLine()
		}
		if tr.IsPaid && !tr.IsAuthorized {
			ui.Box(c).Height(mobS(19)).PaddingX(mobS(6)).Radius(mobS(5)).AlignItems(ui.Center).
				Background(ui.Hex("#e6a23c").Alpha(0.16)).Shrink(0).Children(func() {
				ui.Text(c, "VIP").FontSize(mobS(10.5)).FontWeight(700).TextColor(ui.Hex("#e6a23c")).SingleLine()
			})
		}
		if tr.DurationSec > 0 {
			ui.Text(c, xmDurationClock(tr.DurationSec)).FontSize(mobS(11)).TextColor(mobDim).SingleLine()
		}
	})
}

// mobileXmMiniBar is the strip above the tab row while a track plays: what is
// on, whether it runs, and a tap that opens the player.
func (a *app) mobileXmMiniBar(c *ui.Context, x *xmApp) {
	pl := &x.player
	if !pl.active || pl.track.ID == "" {
		return
	}
	ui.Box(c.Key("mob-xm-bar")).Width(mobContentW()).Height(mobS(56)).Background(mobInk).Children(func() {
		ui.Box(c).Height(1).Background(ui.RGBA(255, 255, 255, 0.07))
		ui.Row(c.Key("mob-xm-bar-r")).Width(mobContentW()).Height(mobS(55)).Padding(0, mobS(12)).
			Gap(mobS(10)).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("mob-xm-bar-open")).Grow(1).MinWidth(0).Height(mobS(46)).
				AlignItems(ui.Center).Gap(mobS(10)).OnClick(func() {
				mobXm.playerOpen = true
				a.redraw()
			}).Children(func() {
				ui.Box(c.Key("mob-xm-bar-cv")).Size(mobS(38), mobS(38)).Radius(mobS(8)).Clip().
					Background(ui.RGBA(255, 255, 255, 0.07)).Shrink(0).Children(func() {
					a.xmCoverImage(c, x, pl.track.CoverURL, pl.album.Title, thumbEdge)
				})
				ui.Column(c.Key("mob-xm-bar-tx")).Grow(1).Gap(mobS(2)).Children(func() {
					ui.Text(c, firstNonEmptyStr(pl.track.Title, pl.album.Title)).FontSize(mobS(13)).
						FontWeight(600).TextColor(mobRail).MaxLines(1).SingleLine()
					line := pl.album.Title
					if pl.loading {
						line = "加载中…"
					} else if msg := strings.TrimSpace(pl.errMsg); msg != "" {
						line = msg
					} else if src := pl.source; src.IsTrial {
						line += " · 试听"
					}
					if line != "" {
						ui.Text(c, line).FontSize(mobS(11)).TextColor(mobDim).MaxLines(1).SingleLine()
					}
				})
			})
			ui.Box(c.Key("mob-xm-bar-pp")).Size(mobS(38), mobS(38)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.xmTogglePlay()
				a.redraw()
			}).Background(ui.Hex("#7C9EF5")).Children(func() {
				ui.Icon(c, onOff(pl.paused, iconPlay, iconPause)).Size(mobS(15), mobS(15)).TextColor(white)
			})
		})
	})
}

// mobileXmPlayer is the full player page: the cover, the spot in the track,
// the run of it, and how fast the voice goes.
func (a *app) mobileXmPlayer(c *ui.Context, x *xmApp) {
	pl := &x.player
	ui.Column(c.Key("mob-xm-player")).Width(mobContentW()).Grow(1).Padding(mobS(8), mobS(16), mobS(16), mobS(16)).
		Gap(mobS(12)).Background(mobInk).Children(func() {
		ui.Row(c.Key("mob-xm-player-bar")).Width(mobContentW() - mobS(32)).Height(mobS(40)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-xm-player-back")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				mobXm.playerOpen = false
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconChevronDown).Size(mobS(18), mobS(18)).TextColor(mobRail)
			})
			ui.Text(c, "正在播放").FontSize(mobS(13)).TextColor(mobDim).Grow(1).TextAlign(ui.Center).SingleLine()
			ui.Box(c).Size(mobS(34), mobS(34))
		})
		// The cover is square and as wide as the frame allows -- except on a
		// screen wider than it is tall, where the width alone would push the
		// controls under the page. There it gives way to the height left over
		// (2026-12-09).
		side := mobContentW() - mobS(64)
		if byHeight := (mob.h - mobS(340)) * 0.92; byHeight < side {
			side = byHeight
		}
		if side < mobS(120) {
			side = mobS(120)
		}
		ui.Box(c.Key("mob-xm-player-cv")).Size(side, side).Radius(mobS(18)).Clip().
			AlignItems(ui.Center).Justify(ui.Center).Background(ui.RGBA(255, 255, 255, 0.05)).Children(func() {
			a.xmCoverImage(c, x, firstNonEmptyStr(pl.track.CoverURL, pl.album.CoverURL), pl.album.Title, 600)
		})
		ui.Column(c.Key("mob-xm-player-tx")).Gap(mobS(4)).Children(func() {
			ui.Text(c, firstNonEmptyStr(pl.track.Title, pl.album.Title)).FontSize(mobS(17)).FontWeight(700).
				TextColor(mobRail).MaxLines(2)
			ui.Text(c, strings.TrimSpace(pl.album.Title+" · "+pl.album.Author)).FontSize(mobS(12.5)).
				TextColor(mobDim).MaxLines(1).SingleLine()
		})
		if msg := strings.TrimSpace(pl.errMsg); msg != "" {
			ui.Text(c, msg).FontSize(mobS(12)).TextColor(ui.Hex("#e6a23c")).MaxLines(2)
		}
		a.mobileXmSeekRow(c, x)
		ui.Row(c.Key("mob-xm-player-ctl")).Width(mobContentW() - mobS(32)).Height(mobS(64)).
			AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(36)).Children(func() {
			ui.Box(c.Key("mob-xm-prev")).Size(mobS(44), mobS(44)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.xmStepTrack(-1)
				a.redraw()
			}).Children(func() {
				ui.Icon(c, xmIconPrevTrack).Size(mobS(20), mobS(20)).
					TextColor(onOff(pl.canStep(-1), mobRail, mobDim))
			})
			ui.Box(c.Key("mob-xm-pp")).Size(mobS(64), mobS(64)).Radius(mobS(mobRadGroup)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.xmTogglePlay()
				a.redraw()
			}).Background(ui.Hex("#7C9EF5")).Children(func() {
				ui.Icon(c, onOff(pl.paused, iconPlay, iconPause)).Size(mobS(26), mobS(26)).TextColor(white)
			})
			ui.Box(c.Key("mob-xm-next")).Size(mobS(44), mobS(44)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.xmStepTrack(1)
				a.redraw()
			}).Children(func() {
				ui.Icon(c, xmIconNextTrack).Size(mobS(20), mobS(20)).
					TextColor(onOff(pl.canStep(1), mobRail, mobDim))
			})
		})
		// Speed: the presets in a row, the one in use filled. The voice slows
		// and quickens without dropping its pitch, which the player sets.
		ui.Row(c.Key("mob-xm-speeds")).Width(mobContentW() - mobS(32)).Gap(mobS(8)).Children(func() {
			for _, rate := range xmSpeedPresets {
				r := rate
				on := a.speedOf(modeXimalaya) == rate
				ui.Box(c.Key(fmt.Sprintf("mob-xm-spd-%.2f", r))).Grow(1).Height(mobS(32)).Radius(mobS(mobRadControl)).
					AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
					a.xmSetSpeed(r)
					a.redraw()
				}).Background(onOff(on, ui.Hex("#7C9EF5").Alpha(0.2), ui.RGBA(255, 255, 255, 0.06))).Children(func() {
					ui.Text(c, xmFormatSpeed(r)).FontSize(mobS(12)).FontWeight(onOff(on, 700, 500)).
						TextColor(onOff(on, ui.Hex("#7C9EF5"), mobRail)).SingleLine()
				})
			}
		})
	})
}

// mobileXmSeekRow is the progress line: where the track stands, and a bar a
// finger drags. The drag writes its seconds as it moves and the seek lands
// the frame the finger rests -- a request per movement would be one per
// pixel.
func (a *app) mobileXmSeekRow(c *ui.Context, x *xmApp) {
	pl := &x.player
	pos := pl.position().Seconds()
	dur := pl.duration().Seconds()
	if !mobXm.seekDirty {
		mobXm.seekV = pos
	}
	hi := max(dur, 1)
	ui.Column(c.Key("mob-xm-seek")).Width(mobContentW() - mobS(32)).Gap(mobS(2)).Children(func() {
		ui.Row(c.Key("mob-xm-seek-times")).Width(mobContentW() - mobS(32)).Children(func() {
			ui.Text(c, xmDurationClock(int(pos))).FontSize(mobS(11)).TextColor(mobDim).SingleLine()
			ui.Spacer(c)
			ui.Text(c, xmDurationClock(int(dur))).FontSize(mobS(11)).TextColor(mobDim).SingleLine()
		})
		if pl.loading {
			ui.Spinner(c).TextColor(mobDim)
			return
		}
		if ui.Slider(c.Key("mob-xm-seek-bar"), &mobXm.seekV, 0, hi).Step(1).FillWidth().
			Label("播放进度").Changed() {
			mobXm.seekDirty = true
			mobXm.seekAt = mobXm.seekV
		} else if mobXm.seekDirty {
			mobXm.seekDirty = false
			a.xmSeek(time.Duration(mobXm.seekAt) * time.Second)
		}
	})
}

// mobileXmMoreRow is the foot of a list a tap loads more of, the phone's
// stand-in for the desktop grid's auto foot.
func (a *app) mobileXmMoreRow(c *ui.Context, key string, loading, hasMore bool, have int, empty string, load func()) {
	if loading {
		ui.Row(c.Key(key + "-load")).Width(mobContentW() - mobS(32)).Justify(ui.Center).Children(func() {
			ui.Spinner(c).TextColor(mobDim)
		})
		return
	}
	if have == 0 && !hasMore {
		if empty != "" {
			ui.Text(c, empty).FontSize(mobS(12.5)).TextColor(mobDim).TextAlign(ui.Center).Grow(1)
		}
		return
	}
	if !hasMore {
		return
	}
	ui.Box(c.Key(key)).Width(mobContentW() - mobS(32)).Height(mobS(36)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
		Justify(ui.Center).OnClick(load).Background(ui.RGBA(255, 255, 255, 0.06)).Children(func() {
		ui.Text(c, "加载更多").FontSize(mobS(12.5)).FontWeight(600).TextColor(mobRail).SingleLine()
	})
}

// mobileXmSearchInGlobal is the global search page's answers for this source:
// albums a tap opens on the album page, tracks that play where they stand.
func (a *app) mobileXmSearchInGlobal(ctx context.Context, q string) ([]mobileItem, string, bool, error) {
	x := a.ensureXM()
	if x == nil || x.svc == nil {
		return nil, "", false, fmt.Errorf("喜马拉雅还没就绪")
	}
	p, err := x.svc.SearchAlbums(ctx, q, 1, 20)
	if err != nil {
		return nil, "", false, err
	}
	items := make([]mobileItem, 0, len(p.Items))
	for _, al := range p.Items {
		al := al
		items = append(items, mobileItem{
			key:   "xm:" + al.ID,
			cover: xm.NormalizeImageURL(al.CoverURL),
			title: firstNonEmptyStr(al.Title, al.ID),
			desc:  strings.TrimSpace(al.Author + " · " + mobileXmAlbumMeta(al)),
			badge: onOff(al.IsFinished, "完结", ""),
			open: func() {
				a.mobileSearchHide()
				a.xmOpenAlbum(al)
				a.redraw()
			},
		})
	}
	return items, "", p.HasMore, nil
}
