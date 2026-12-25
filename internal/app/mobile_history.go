package app

import (
	"context"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

// The phone's 观看历史: the cross-mode timeline the desktop's 历史 panel draws,
// under the bottom bar's 历史 tab. One page serves every source, as the account page
// does: what a phone watched -- a short video played through, a series'
// episode, a TVBox film -- lands on the same timeline the desktop records
// (markWatched, the players' recordItem), and what the signed-in sources
// report on top joins it, merged newest first.
//
// A tap resumes in its own source, the way the desktop's panel does: the
// phone's players are the ones the sources already own, so each case hands
// the item to the open the source's pages use.

type mobHistPage struct {
	mu       sync.Mutex
	hubItems []hub.Item   // the merged timeline, unfiltered
	items    []mobileItem // hubItems under filter
	loading  bool
	filter   hub.Source // "" lists every source, the chip row sets it
}

// mobHist is the page on screen, or nil. Like mob and mobPick, it is a package
// variable: app's own fields are the ones upstream edits, and this is the
// phone's.
var mobHist *mobHistPage

func (p *mobHistPage) snapshot() (loading bool, items []mobileItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loading, p.items
}

// mobileHistoryOpen puts 观看历史 over the frame and reads the timeline off
// the frame: the local log answers at once, the sources' server histories get
// the desktop panel's twelve seconds to join.
func (a *app) mobileHistoryOpen() {
	// The desktop's panel checkpoints the active reader first; the phone's
	// 番茄 reader rides the same shelf entry, so its spot saves too.
	a.mobileFQCheckpoint(mobFQRead)
	p := &mobHistPage{loading: true}
	mobHist = p
	a.redraw()
	// The desktop's panel merges server histories with providers captured
	// before launch, and Hongguo's signed-in cloud history joins the same
	// way: a watch on the phone shows on the desktop and back.
	if a.hub == nil {
		a.openHubLog()
	}
	a.hubEnsureWatched()
	a.hgRestoreAuth()
	a.hgRefreshHistory()
	providers := a.hubProviders()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		hubItems := a.mobileHistoryNow(ctx, providers)
		a.post(func() {
			if mobHist != p { // the page was left while this was in flight
				return
			}
			p.mu.Lock()
			p.hubItems, p.loading = hubItems, false
			p.mu.Unlock()
			a.mobileHistoryApply(p)
			a.redraw()
		})
	}()
}

// mobileHistoryApply re-lays the page's grid under its filter, the way the
// desktop's hubTimeline keeps only the chosen chip's source. Filter and
// load both land on the main thread, so hubItems reads without the lock.
func (a *app) mobileHistoryApply(p *mobHistPage) {
	shown := p.hubItems
	if p.filter != "" {
		shown = make([]hub.Item, 0, len(p.hubItems))
		for _, it := range p.hubItems {
			if it.Source == p.filter {
				shown = append(shown, it)
			}
		}
	}
	p.mu.Lock()
	p.items = a.mobileHistoryItems(shown)
	p.mu.Unlock()
}

// mobileHistoryNow is the desktop's hubHistoryNow on the phone: the sources
// whose history the timeline mentions were brought up first before launch, as
// the panel does, so a watch on the desktop shows on the phone.
func (a *app) mobileHistoryNow(ctx context.Context, providers []hub.Provider) []hub.Item {
	return a.hubHistoryNow(ctx, providers)
}

// mobileHistoryItems maps timeline entries to what a grid draws.
func (a *app) mobileHistoryItems(items []hub.Item) []mobileItem {
	out := make([]mobileItem, 0, len(items))
	for i := range items {
		it := items[i]
		title := it.Title
		if title == "" {
			title = it.Author
		}
		if title == "" {
			title = mobileHistorySource(it.Source)
		}
		out = append(out, mobileItem{
			key:   it.Key() + "-" + strconv.Itoa(i),
			cover: it.Cover,
			title: title,
			desc:  mobileHistoryMeta(it),
			badge: mobileHistoryBadge(it),
			open:  a.mobileHistoryTap(it),
		})
	}
	return out
}

// mobileHistorySource is a source's own word, as the source pills spell it.
func mobileHistorySource(src hub.Source) string {
	switch src {
	case hub.Hongguo:
		return "红果"
	case hub.TikTok:
		return "TikTok"
	case hub.Bili:
		return "B站"
	case hub.YouTube:
		return "YouTube"
	case hub.Renren:
		return "人人"
	case hub.TVBox:
		return "TVBox"
	case hub.Fanqie:
		return "番茄"
	case hub.Ximalaya:
		return "喜马拉雅"
	}
	return "抖音"
}

// mobileHistoryMeta is the line under a title: whose it is, where it came
// from, and when it was watched.
func mobileHistoryMeta(it hub.Item) string {
	parts := []string{mobileHistorySource(it.Source)}
	if it.Author != "" {
		parts = append(parts, it.Author)
	}
	if !it.WatchedAt.IsZero() {
		parts = append(parts, it.WatchedAt.Format("01-02 15:04"))
	}
	return strings.Join(parts, " · ")
}

// mobileHistoryBadge is how far a series got, or where a video stopped: the
// words the 追剧 page and the player's own bar use.
func mobileHistoryBadge(it hub.Item) string {
	if it.Episode > 0 {
		unit := "集"
		if it.Source == hub.Fanqie {
			unit = "章"
		}
		return "看到第 " + strconv.Itoa(it.Episode) + " " + unit
	}
	if it.Progress > 0 && it.Duration > 0 && !it.Finished() {
		return "看到 " + mobileClock(it.Progress)
	}
	return ""
}

// mobileHistoryTap is what a tap on an entry does, per source: the open that
// source's own pages hand out. nil for an entry the phone cannot open -- it
// stays a cell that reads, as the desktop's do.
func (a *app) mobileHistoryTap(it hub.Item) func() {
	if it.ID == "" {
		return nil
	}
	switch it.Source {
	case hub.TikTok, hub.Douyin:
		if it.Live { // a live room has no history to resume
			return nil
		}
		return a.mobileHistoryPlayShort(it.Source, it.ID)
	case hub.Hongguo:
		return a.mobileSeriesOpener(hg.Series{ID: it.ID, Title: it.Title, CoverURL: it.Cover})
	case hub.Bili:
		if biliSeasonOf(it.ID) > 0 {
			// A 番剧/影视 season: the phone's PGC page wants the season's own
			// object, which an ID alone does not carry -- land in B站, where a
			// search finds it, until an open by ID exists.
			return func() {
				a.switchMode(modeBili)
				a.redraw()
			}
		}
		return a.mobileBiliOpen(bili.Video{BVID: it.ID, Title: it.Title, Cover: it.Cover, Duration: it.Duration})
	case hub.YouTube:
		return a.mobileYTOpen(yt.Video{ID: it.ID, Title: it.Title, Author: it.Author, Cover: it.Cover})
	case hub.Renren:
		return a.mobileRROpen(rr.Drama{ID: it.ID, Title: it.Title, CoverURL: it.Cover})
	case hub.Fanqie:
		// A book opens its page: the reader picks the chapter up from the
		// spot the shelf keeps, which the timeline's Episode points at too.
		return func() {
			sourceID, bookID := fq.ParseBookRef(it.ID)
			if bookID == "" {
				return
			}
			if a.mode != modeFanqie {
				a.switchMode(modeFanqie)
			}
			a.mobileFQOpenBookPage(sourceID, bookID, it.Title, it.Cover)
		}
	case hub.Ximalaya:
		return func() {
			if a.mode != modeXimalaya {
				a.switchMode(modeXimalaya)
			}
			a.xmHubOpen(it)
			a.redraw()
		}
	case hub.TVBox:
		return func() {
			t := a.ensureTV()
			siteKey, vodID, ok := tvHubDecodeID(it.ID)
			if t == nil || !ok {
				return
			}
			site, ok := t.site(siteKey)
			if !ok {
				return
			}
			a.mobileTVOpenVod(t, site, tvbox.Vod{SiteKey: siteKey, ID: vodID, Title: it.Title, CoverURL: it.Cover})()
		}
	}
	return nil
}

// mobileHistoryPlayShort plays a short video the timeline knows only by ID:
// ask the source for the video, then hand it to the source's own play. The
// key is empty -- a history play pays the cold start a search's does.
func (a *app) mobileHistoryPlayShort(src hub.Source, id string) func() {
	return func() {
		go func() {
			var fetch func(string) (dy.Video, error)
			switch src {
			case hub.TikTok:
				if tt := a.ensureTikTokClient(); tt != nil {
					fetch = tt.Video
				}
			default:
				if a.c != nil {
					fetch = a.c.Video
				}
			}
			if fetch == nil {
				return
			}
			v, err := fetch(id)
			a.post(func() {
				if err != nil {
					log.Printf("douyin: mobile history %s %s: %v", src, id, err)
					return
				}
				if src == hub.TikTok {
					a.mobilePlayStart(a.mobileTTPlayable("", v), v.Desc, mobileClock(v.Duration))
					return
				}
				a.mobilePlayStart(a.mobileDYPlayable("", v), v.Desc, mobileClock(v.Duration))
			})
		}()
	}
}

// mobileHistoryFilters is the desktop panel's chip row on the phone's
// horizontal scroll: 全部 and each source the timeline mentions, in hub
// order, spelled the way the phone's own words spell them. A tap narrows
// the grid to that source.
func (a *app) mobileHistoryFilters(c *ui.Context, items []hub.Item) {
	seen := map[hub.Source]bool{}
	for _, it := range items {
		seen[it.Source] = true
	}
	labels := []string{"全部"}
	srcs := []hub.Source{""}
	for _, src := range hub.Sources() {
		if seen[src] {
			labels = append(labels, mobileHistorySource(src))
			srcs = append(srcs, src)
		}
	}
	if len(labels) == 1 {
		return
	}
	active := 0
	for i, src := range srcs {
		if src == mobHist.filter {
			active = i
		}
	}
	a.mobilePillRow(c, "mob-hist-src", labels, active, func(i int) {
		mobHist.filter = srcs[i]
		a.mobileHistoryApply(mobHist)
		a.redraw()
	})
}

// mobileHistoryRoot is the page itself, drawn as a root under the bottom bar:
// every source keeps a 历史 tab beside 我的, so the timeline is one tap away
// rather than an overlay opened from the account page.
func (a *app) mobileHistoryRoot(c *ui.Context) {
	if mobHist == nil {
		a.mobilePlaceholder(c, "观看历史", "正在读取观看记录…")
		return
	}
	im := a.mobileImages()
	loading, items := mobHist.snapshot()
	ui.Box(c.Key("mob-hist")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-hist-scroll")).Grow(1).
			Padding(mobS(18), mobS(18), mobS(26)+mobDockClear(), mobS(18)).Gap(mobS(14)).Children(func() {
			ui.Text(c, "观看历史").FontSize(mobS(22)).FontWeight(600).TextColor(pal.strong)
			switch {
			case loading && len(items) == 0:
				a.mobileLoading(c, "正在读取观看历史…")
			case len(items) == 0:
				a.mobilePlaceholder(c, "还没有观看记录", "看过的视频和剧集会出现在这里")
			default:
				a.mobileHistoryFilters(c, mobHist.hubItems)
				mobileGrid(c, items, im, nil, mobCovers34)
			}
		})
	})
}
