package app

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// The phone's two page shapes. Every source's roots are drawn by one of them,
// so a new source is a file that fetches and maps, not a new layout:
//
//	mobileStreamFeed  one screen to an item, swiped up -- 推荐, 发现, 首页 feeds
//	mobileGrid        two posters to a row -- 榜单, 上新, 片库, 收藏 and the like
//
// Both read mobileItem: the fetch side fills it from whatever that source's
// client returns, and neither knows which source it came from. That is what
// keeps seven sources one layout, and what keeps upstream's business code out
// of the phone's frames.

// mobileItem is one thing a page shows: a poster, two lines about it, a badge,
// and what a tap does.
type mobileItem struct {
	key   string
	cover string
	title string
	desc  string
	badge string

	// The feed's own marks; zero hides the count, as a series has no likes.
	author                            string
	likes, comments, collects, shares int

	// open is what a tap does. A series' cell opens its episode list; a feed's
	// page plays it, as the native feeds do.
	open func()
}

// mobList is a page's held data: what arrived, whether more is coming, and the
// cursor for the next call. One per root, kept in the source's own file.
type mobList struct {
	mu      sync.Mutex
	loading bool
	err     string
	items   []mobileItem
	cursor  string
	more    bool
	loaded  bool
	pages   int // pages taken, which a grid uses to pace its next call
}

// snapshot copies what a build needs, so the frame is drawn without the lock.
func (l *mobList) snapshot() (loading bool, errMsg string, items []mobileItem, loaded, more bool, cursor string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.loading, l.err, l.items, l.loaded, l.more, l.cursor
}

// reset drops everything, for a retry or a filter change.
func (l *mobList) reset() {
	l.mu.Lock()
	l.err, l.items, l.loaded, l.more, l.cursor, l.pages = "", nil, false, false, "", 0
	l.mu.Unlock()
}

// mobileFetch loads one page into l in the background and redraws when it
// lands. fetch takes the cursor and returns the items, the next cursor, whether
// more follow, and any error. cursor "" starts over.
//
// A later page's failure keeps what is already shown: the feed goes on with
// what it has rather than emptying itself over one timeout.
func mobileFetch(a *app, l *mobList, cursor string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
	l.mu.Lock()
	if l.loading {
		l.mu.Unlock()
		return
	}
	l.loading = true
	l.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		items, next, more, err := fetch(ctx, cursor)

		l.mu.Lock()
		l.loading = false
		switch {
		case err != nil:
			if cursor == "" || len(l.items) == 0 {
				l.err = err.Error()
			}
		default:
			if cursor == "" {
				l.items = items
			} else {
				l.items = append(l.items, items...)
			}
			l.cursor, l.more, l.loaded, l.err = next, more, true, ""
			l.pages++
		}
		l.mu.Unlock()

		a.post(func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
}

// mobileGrid draws items two to a row, the last row padded so its poster keeps
// the width the others have.
func mobileGrid(c *ui.Context, items []mobileItem, im *images, st *ui.ScrollState) {
	grid := ui.Scroll(c.Key("mob-grid")).Grow(1).Padding(14, 14).Gap(14)
	if st != nil {
		grid = grid.TrackScroll(st)
	}
	grid.Children(func() {
		for i := 0; i < len(items); i += 2 {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				for j := i; j < i+2; j++ {
					if j < len(items) {
						mobileGridCell(c, items[j], im)
						continue
					}
					ui.Box(c).Grow(1)
				}
			})
		}
	})
}

func mobileGridCell(c *ui.Context, it mobileItem, im *images) {
	ui.Column(c.Key("mob-cell-" + it.key)).Grow(1).Gap(6).OnClick(func() {
		if it.open != nil {
			it.open()
		}
	}).Children(func() {
		ui.Box(c).Height(210).Radius(10).Clip().Background(pal.well).Children(func() {
			mobileCover(c, it.cover, im)
			if it.badge != "" {
				ui.Row(c).Absolute().Right(6).Bottom(6).Padding(6, 2).Radius(6).
					Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					ui.Text(c, it.badge).FontSize(10.5).TextColor(mobRail)
				})
			}
		})
		ui.Text(c, it.title).FontSize(13.5).FontWeight(500).TextColor(pal.strong).MaxLines(2)
		if it.desc != "" {
			ui.Text(c, it.desc).FontSize(11.5).TextColor(pal.faint).MaxLines(1)
		}
	})
}

// mobileCover fills its parent with the cover once the image client has it.
func mobileCover(c *ui.Context, url string, im *images) {
	if im == nil || url == "" {
		return
	}
	bmp := im.getSized(url, coverEdge)
	if bmp == nil {
		return
	}
	ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Fit(ui.Cover).Transition(coverFade)
}

// feedLoggedH remembers the page height last logged, so the diagnostic below
// says its line once per size rather than once a frame.
var feedLoggedH float32

// mobileStreamFeed is the pager a feed root draws: one item to a screen, the
// container snapping to one per swipe, and the next page asked for as the end
// comes into view.
func mobileStreamFeed(c *ui.Context, items []mobileItem, im *images, st *ui.ScrollState) {
	w, h := mob.w, mob.h-mobileChromeH()
	if h < mobMinBodyH {
		h = mobMinBodyH
	}
	// Temporary: the pager lands between two items on a phone, so what the page
	// and the frame each measure is worth a line until it is fixed.
	if h != feedLoggedH {
		feedLoggedH = h
		log.Printf("feed page: page h=%v, frame %vx%v, chrome %v", h, mob.w, mob.h, mobileChromeH())
	}
	ui.Scroll(c.Key("mob-feed")).Width(w).Height(h).Grow(1).
		ScrollSnap(ui.SnapMandatory).TrackScroll(st).Children(func() {
		for i := range items {
			mobileStreamPage(c, items[i], w, h, im)
		}
	})
}

// mobileStreamPage is one screen: the stage, the scrims that make the text
// over it readable, and the overlays the native feed puts there. The overlays
// come after the stage so they take the taps, and after one another in the
// order they stack.
func mobileStreamPage(c *ui.Context, it mobileItem, w, h float32, im *images) {
	ui.Box(c.Key("mob-stream-" + it.key)).Width(w).Height(h).Shrink(0).
		SnapAlign(ui.Start).Clip().Background(mobInk).
		OnClick(func() {
			if it.open != nil {
				it.open()
			}
		}).Children(func() {
		// The video's slot: the cover fills it until playback lands here.
		ui.Box(c.Key("mob-stage-" + it.key)).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			Background(ui.Hex("#141416")).Children(func() {
			mobileCover(c, it.cover, im)
		})
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(h*0.52).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.82), 180)
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(140).
			Gradient(ui.RGBA(0, 0, 0, 0.42), ui.RGBA(0, 0, 0, 0), 180)
		mobilePlayMark(c)
		mobileRail(c, it)
		mobileStreamMeta(c, it)
	})
}

// mobilePlayMark sits where the native player's own mark shows before it
// starts, and is what a tap on the frame answers with until the video plays.
func mobilePlayMark(c *ui.Context) {
	ui.Column(c.Key("mob-play-mark")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Row(c).Size(62, 62).Radius(31).Background(ui.RGBA(0, 0, 0, 0.36)).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, iconPlay).Size(26, 26).TextColor(mobRail)
		})
	})
}

// mobileRail is the column the native feed puts down the right: like, comment,
// collect, share, each with its count when the source knows one.
func mobileRail(c *ui.Context, it mobileItem) {
	marks := []struct {
		icon  *ui.SVG
		count int
	}{
		{iconHeart, it.likes},
		{iconComment, it.comments},
		{iconStar, it.collects},
		{iconShare, it.shares},
	}
	ui.Column(c.Key("mob-rail-" + it.key)).Absolute().Right(8).Bottom(112).Gap(16).
		AlignItems(ui.Center).Children(func() {
		for i, m := range marks {
			ui.Column(c.Key("mob-rail-" + it.key + "-" + strconv.Itoa(i))).Gap(2).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, m.icon).Size(28, 28).TextColor(mobRail)
				if m.count > 0 {
					ui.Text(c, mobileCount(m.count)).FontSize(10.5).TextColor(mobRail)
				}
			})
		}
	})
}

// mobileStreamMeta is what the native feed writes over the bottom left: who
// posted it, the title, the description and the badges.
func mobileStreamMeta(c *ui.Context, it mobileItem) {
	ui.Column(c.Key("mob-meta-" + it.key)).Absolute().Left(16).Right(64).Bottom(22).
		Gap(8).Children(func() {
		if it.author != "" {
			ui.Text(c, it.author).FontSize(14).FontWeight(600).TextColor(mobRail).SingleLine()
		}
		ui.Text(c, it.title).FontSize(18).FontWeight(600).TextColor(white).MaxLines(2)
		if it.desc != "" {
			ui.Text(c, it.desc).FontSize(13).TextColor(mobDim).MaxLines(2)
		}
		if it.badge != "" {
			mobileChip(c, it.badge)
		}
	})
}

func mobileChip(c *ui.Context, text string) {
	ui.Row(c).Padding(10, 5).Radius(13).Background(ui.RGBA(255, 255, 255, 0.14)).
		Children(func() {
			ui.Text(c, text).FontSize(11.5).TextColor(mobRail)
		})
}

// mobileCount writes a count the way the native apps do: 1.2万, 3.4亿, or the
// number itself while it is small.
func mobileCount(n int) string {
	switch {
	case n >= 100_000_000:
		return strconv.FormatFloat(float64(n)/100_000_000, 'f', 1, 64) + "亿"
	case n >= 10_000:
		return strconv.FormatFloat(float64(n)/10_000, 'f', 1, 64) + "万"
	}
	return strconv.Itoa(n)
}

// mobileImages is the cover client of the source in use. Each source fetches
// its own covers, with its own headers and cache: a YouTube thumbnail does not
// come back through 红果's client, and asking 红果's for one would both fail and
// start a client the frame is not showing.
func (a *app) mobileImages() *images {
	switch a.mode {
	case modeHongguo:
		if a.hg != nil {
			return a.hg.img
		}
	case modeBili:
		if a.bili != nil {
			return a.bili.img
		}
	case modeYouTube:
		if a.yt != nil {
			return a.yt.img
		}
	case modeRenren:
		if a.rr != nil {
			return a.rr.img
		}
	case modeTVBox:
		if a.tv != nil {
			return a.tv.img
		}
	}
	return a.img
}

// mobilePillRow is the row of pills that narrows a page: the sites of a
// subscription, a site's categories, the shelves, the live sources, B站's PGC
// tabs, YouTube's topics, a source's filter dimensions.
func (a *app) mobilePillRow(c *ui.Context, key string, labels []string, active int, pick func(int)) {
	ui.ScrollHorizontal(c.Key("mob-pill-" + key)).Height(38).Gap(8).
		AlignItems(ui.Center).Children(func() {
		for i := range labels {
			i := i
			on := i == active
			bg := pal.well
			fg := pal.muted
			if on {
				bg, fg = pal.accent, white
			}
			ui.Row(c.Key("mob-pill-"+key+"-"+strconv.Itoa(i))).Padding(13, 6).Radius(14).
				Background(bg).OnClick(func() { pick(i) }).Children(func() {
				ui.Text(c, labels[i]).FontSize(12.5).TextColor(fg).SingleLine()
			})
		}
	})
}

// mobileFilterRow is mobilePillRow with the dimension's name in front, which is
// what a page of filters needs: several rows of pills in a row are one list of
// words until each says what it narrows.
func (a *app) mobileFilterRow(c *ui.Context, key, name string, labels []string, active int, pick func(int)) {
	ui.ScrollHorizontal(c.Key("mob-filter-" + key)).Height(38).Gap(8).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).FontSize(11.5).TextColor(pal.muted).SingleLine()
		for i := range labels {
			i := i
			on := i == active
			bg := pal.well
			fg := pal.muted
			if on {
				bg, fg = pal.accent, white
			}
			ui.Row(c.Key("mob-filter-"+key+"-"+strconv.Itoa(i))).Padding(13, 6).Radius(14).
				Background(bg).OnClick(func() { pick(i) }).Children(func() {
				ui.Text(c, labels[i]).FontSize(12.5).TextColor(fg).SingleLine()
			})
		}
	})
}

// mobileNeedLogin is the page a root shows when its data is behind a session:
// what it is, why it needs one, and the way in.
func (a *app) mobileNeedLogin(c *ui.Context, title, note string) {
	au := a.mobileAuthOf(a.mode)
	ui.Column(c.Key("mob-need-login")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(12).Padding(34, 0).Children(func() {
		ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(pal.strong).
			TextAlign(ui.Center).MaxLines(2).Width(mob.w - 68)
		// Same as the TVBox intro: without a width the note runs past the
		// padding instead of wrapping inside it.
		ui.Text(c, note).FontSize(12.5).TextColor(pal.muted).MaxLines(4).
			TextAlign(ui.Center).Width(mob.w - 68)
		if au.open == nil {
			return
		}
		ui.Row(c).Padding(24, 11).Radius(10).Background(pal.accent).OnClick(func() {
			au.open()
			a.redraw()
		}).Children(func() {
			ui.Text(c, "登录").FontSize(13.5).TextColor(white)
		})
	})
}

// mobileLoading is a one-line message centred in the body while a page fetches.
func (a *app) mobileLoading(c *ui.Context, msg string) {
	ui.Column(c.Key("mob-loading")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Children(func() {
			ui.Text(c, msg).FontSize(13).TextColor(pal.muted)
		})
}

// mobileError is a failed page: what went wrong, and one way back.
func (a *app) mobileError(c *ui.Context, msg string, retry func()) {
	ui.Column(c.Key("mob-error")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(12).Padding(30, 0).Children(func() {
		ui.Text(c, "加载失败").FontSize(16).FontWeight(500).TextColor(pal.strong)
		ui.Text(c, msg).FontSize(12).TextColor(pal.muted).MaxLines(4).TextAlign(ui.Center)
		ui.Row(c).Padding(20, 9).Radius(10).Background(pal.accent).
			OnClick(func() {
				retry()
			}).Children(func() {
			ui.Text(c, "重试").FontSize(13).TextColor(white)
		})
	})
}
