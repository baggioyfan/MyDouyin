package app

import (
	"context"
	"math"
	"strconv"
	"strings"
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

	// Who posted it, when the source says.
	author string

	// The owner's account, and what a tap on the byline does with it: 抖音's
	// own feed and player write the owner over the picture, and a tap on that
	// name is the way from a video to everything its owner posted.
	authorID     string
	authorAvatar string
	owner        func()

	// trans is TikTok's 文案翻译 on the feed: the first tap asks for Chinese
	// and shows what came back in place of the title, the next trades them
	// back for the original. nil everywhere but a TikTok feed's foreign
	// words, where the desktop draws the same toggle under the caption; the
	// answer is kept for the item, as the desktop's slot keeps its own.
	trans func()

	// open is what a tap does. A series' cell opens its episode list; a feed's
	// page plays it, as the native feeds do.
	open func()

	// play is the stream behind the cell, for the items a feed plays where
	// they stand: the player keeps the list they came from, so a swipe on the
	// video goes to the next item instead of leaving to the wall and back.
	// A cell that opens a page instead leaves it nil.
	play mobilePlayableFrom

	// warm primes this item's stream route while its page rests, so the tap
	// finds the proxy's reach check and the head of the stream already done.
	// Only a feed that plays on the tap carries one; nil elsewhere.
	warm func()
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
	mobileFetchMode(a, l, cursor, false, fetch)
}

// mobileFetchReplacing is mobileFetch for a wall that takes another run as a
// whole: what lands replaces what is shown, in one step, and a run that fails
// leaves the wall standing rather than emptying it over one timeout. A pull on
// a recommendation asks for another batch, not for more of the same one.
func mobileFetchReplacing(a *app, l *mobList, cursor string, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
	mobileFetchMode(a, l, cursor, true, fetch)
}

func mobileFetchMode(a *app, l *mobList, cursor string, replace bool, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) {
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
			// A failed run keeps the wall it found: a pull that times out is
			// no reason to take the shows away, and nothing shows an error
			// over what is still watchable. With nothing behind it, the error
			// is the page.
			if len(l.items) == 0 || (!replace && cursor == "") {
				l.err = err.Error()
			}
		default:
			if replace || cursor == "" {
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

// mobileFeedGrow is the call that takes a feed's next page, kept for the
// player's swipes: the cursor is read when a swipe needs it, so a page that
// landed after the tap still moves the walk on instead of stalling at what
// the tap saw.
func (a *app) mobileFeedGrow(l *mobList, fetch func(ctx context.Context, cursor string) ([]mobileItem, string, bool, error)) func() {
	return func() {
		_, _, _, _, more, cursor := l.snapshot()
		if more && cursor != "" {
			mobileFetch(a, l, cursor, fetch)
		}
	}
}

// mobileGrid is the desktop's grid, on a phone: the same covers cut in the
// same shapes, as many columns as fit, the same gaps -- only the frame it is
// laid in is narrower.
//
// mobShape is that shape, and the three are the desktop's (coverShape): a
// video's own cover is 4:3, a drama's poster 3:4, a live room 16:9. Each brings
// the width below which it stops being readable, and that is what decides how
// many fit on a row.
type mobShape int

const (
	mobCovers43  mobShape = iota // 4:3, a video's cover
	mobCovers34                  // 3:4, a drama's poster
	mobCovers169                 // 16:9, a live room
)

// ratio is a card's picture, width over height, as the desktop draws it.
func (s mobShape) ratio() float32 {
	switch s {
	case mobCovers34:
		return 3.0 / 4
	case mobCovers169:
		return 16.0 / 9
	}
	return 4.0 / 3
}

// minWidth is a card's narrowest: an upright one shows as much as a wide one
// does narrower, so more of them fit on a row.
func (s mobShape) minWidth() float32 {
	if s == mobCovers34 {
		return 200
	}
	return 260
}

// mobileShapeFor is the shape a source's cards take: what its own art is.
func mobileShapeFor(mode appMode) mobShape {
	switch mode {
	case modeDouyin, modeTikTok:
		return mobCovers169 // the live rooms these pages list
	case modeBili, modeYouTube:
		return mobCovers43
	}
	return mobCovers34
}

// mobileGridFoot says a grid has come to where its next page is wanted: at its
// foot, or -- the case that stalled 关注 -- not filling the frame at all. A
// page of five videos laid as one row has no foot to reach (MaxY is zero), and
// waiting for a scroll that cannot happen left the page on that one page for
// ever (2026-12-04). The lookahead asks for the next page half a screen early,
// so the finger arrives at what it fetched rather than at a wait.
func mobileGridFoot(st *ui.ScrollState, view float32) bool {
	if st == nil {
		return false
	}
	if st.MaxY <= 0 {
		return true
	}
	return st.Y >= st.MaxY-view*0.5
}

func mobileGrid(c *ui.Context, items []mobileItem, im *images, st *ui.ScrollState, shape mobShape) {
	// The desktop's numbers: 24 of padding on the left of a row and 16 on its
	// right, 16 between cards, 26 under a row. Kept as they are so a phone and
	// the desktop show the same picture of a page.
	pad, gap := mobS(16), mobS(16)
	inner := mobContentW() - 2*pad
	cols := max(2, int((inner+gap)/(shape.minWidth()+gap)))
	colW := (inner - gap*float32(cols-1)) / float32(cols)
	grid := ui.Scroll(c.Key("mob-grid")).Grow(1).Padding(pad, pad, pad+mobDockClear(), pad).Gap(mobS(16))
	if st != nil {
		grid = grid.TrackScroll(st)
	}
	grid.Children(func() {
		for i := 0; i < len(items); i += cols {
			ui.Row(c).Gap(gap).AlignItems(ui.Start).Children(func() {
				for j := i; j < i+cols; j++ {
					if j < len(items) {
						mobileGridCell(c, items[j], im, colW, shape)
						continue
					}
					ui.Box(c).Grow(1)
				}
			})
		}
	})
}

func mobileGridCell(c *ui.Context, it mobileItem, im *images, colW float32, shape mobShape) {
	ui.Column(c.Key("mob-cell-" + it.key)).Grow(1).Gap(mobS(8)).OnClick(func() {
		if it.open != nil {
			it.open()
		}
	}).Children(func() {
		ui.Box(c).Height(colW / shape.ratio()).Radius(mobS(mobRadTile)).Clip().Background(pal.well).Children(func() {
			mobileCoverArt(c, it.cover, it.title, im, colW*0.34)
			if it.badge != "" {
				ui.Row(c).Absolute().Right(mobS(6)).Bottom(mobS(6)).Padding(mobS(2), mobS(6)).Radius(mobS(6)).
					Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					ui.Text(c, it.badge).FontSize(mobS(10.5)).TextColor(mobRail)
				})
			}
		})
		ui.Text(c, it.title).FontSize(mobS(14)).TextColor(pal.text).MaxLines(2)
		// The line under the words is what the source said about it, and who
		// posted it when the source said nothing else: 抖音's lists give a
		// poster a caption and an owner and no second line of their own, so
		// the grid read as anonymous -- 关注's videos with no one to credit
		// (2026-12-05). A room's own line (who, how many watching) stays as
		// it is; only the empty one falls back.
		below := it.desc
		if below == "" {
			below = it.author
		}
		if below != "" {
			ui.Text(c, below).FontSize(mobS(12)).TextColor(pal.faint).MaxLines(1)
		}
	})
}

// mobileGridList is the compact list a poster wall may take in place of the
// grid (#689): one drama a row, its cover at a fixed width on the left and
// what the poster alone cannot say -- badge, who made it, the score -- beside
// it. A phone scrolling a wall of dramas reads a list faster than it scans a
// grid, which is why the native apps keep the switch.
func mobileGridList(c *ui.Context, items []mobileItem, im *images, st *ui.ScrollState, shape mobShape) {
	pad := mobS(16)
	cw := mobS(66)
	scroll := ui.Scroll(c.Key("mob-grid-list")).Grow(1).Padding(pad, pad, pad+mobDockClear(), pad).Gap(mobS(4))
	if st != nil {
		scroll = scroll.TrackScroll(st)
	}
	scroll.Children(func() {
		for i := range items {
			it := items[i]
			ui.Row(c.Key("mob-listrow-" + it.key)).Width(mobContentW() - 2*pad).Height(cw / shape.ratio()).
				Gap(mobS(12)).AlignItems(ui.Center).OnClick(func() {
				if it.open != nil {
					it.open()
				}
			}).Children(func() {
				ui.Box(c).Width(cw).Height(cw / shape.ratio()).Radius(mobS(mobRadBadge)).Clip().Background(pal.well).Children(func() {
					mobileCoverArt(c, it.cover, it.title, im, mobS(26))
				})
				ui.Column(c).Grow(1).Gap(mobS(4)).Children(func() {
					ui.Text(c, it.title).FontSize(mobS(14.5)).TextColor(pal.text).MaxLines(2)
					parts := make([]string, 0, 3)
					if it.badge != "" {
						parts = append(parts, it.badge)
					}
					if it.author != "" {
						parts = append(parts, it.author)
					}
					if it.desc != "" {
						parts = append(parts, it.desc)
					}
					if len(parts) > 0 {
						ui.Text(c, strings.Join(parts, " · ")).FontSize(mobS(12)).TextColor(pal.faint).MaxLines(1)
					}
				})
			})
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

// mobPager is where a full-screen feed rests: the offset the pages sit at, and
// the page that offset is on. Each feed keeps its own, so leaving a root and
// coming back lands where it was.
//
// A finger is not a wheel. The engine's scroll snapping (ScrollSnap) comes to
// rest at a place when a touchpad settles, a wheel notch turns it, or a scroll
// bar is let go -- but a finger that pans a Scroll only flings and stops where
// it stops. That is why a feed drawn with a snapping Scroll paged by eye on the
// desktop and never on a phone. A pager is a Draggable instead: the pages are
// one tall column the finger moves, and let go it goes to the nearest page, the
// throw deciding which.
type mobPager struct {
	at ui.Point // the pages' offset: Y is -page * page height
}

// fit keeps the pager on a page that exists: a list can shrink (a retry), a
// frame can change size (a rotation), and neither may leave the feed between
// two videos, or past its end.
func (p *mobPager) fit(n int, h float32) {
	if n <= 0 || h <= 0 {
		p.at = ui.Point{}
		return
	}
	if lo := -float32(n-1) * h; p.at.Y < lo {
		p.at.Y = lo
	}
	if p.at.Y > 0 {
		p.at.Y = 0
	}
}

// page is the page the pager rests on at a page height: the one a throw lands
// on, the one a tap plays, and how far through the list the feed is. Read after
// the drag, so it answers with where the pages came to rest in this frame
// rather than where they were when the frame started.
func (p *mobPager) page(h float32) int {
	if h <= 0 {
		return 0
	}
	i := int(math.Round(float64(-p.at.Y / h)))
	if i < 0 {
		return 0
	}
	return i
}

// places are the offsets the pager comes to rest at, one per page: what
// ui.Nearest snaps a let-go throw to.
func (p *mobPager) places(n int, h float32) []ui.Point {
	pts := make([]ui.Point, n)
	for i := range pts {
		pts[i] = ui.Point{Y: -float32(i) * h}
	}
	return pts
}

// mobFeed is what a feed page hands its pager: the list the pages came from,
// and the call that takes its next one. The player walks that same list when a
// finger swipes the video it opened, so a swipe goes on into the videos that
// arrive after the tap rather than stopping at the list the tap saw. A wall
// whose cells open a page each passes nil.
type mobFeed struct {
	list *mobList
	grow func()
}

// mobileStreamFeed is the pager a feed root draws: one item to a screen, the
// column of pages dragged by the finger and coming to rest on one page, and the
// page a tap plays handed back as the index it rests on -- which is also how far
// through the list the feed is, so the next page is asked for as the end comes
// into view. f is the feed behind the pages; nil for a wall that plays nothing
// in place. refresh, when set, is what a pull on the first page asks for: the
// wall is a recommendation, so asking again is another run of it. nil for a
// feed that only ever grows (a timeline, a following list) -- there is nothing
// above its first page to pull down.
func (a *app) mobileStreamFeed(c *ui.Context, items []mobileItem, im *images, p *mobPager, f *mobFeed, refresh func()) int {
	w, h := mobContentW(), mob.h-mobileChromeH()
	if h < mobS(mobMinBodyH) {
		h = mobS(mobMinBodyH)
	}
	n := len(items)
	if n == 0 {
		return 0
	}
	// How far the finger has pulled the wall past its first page, read before
	// fit puts the pages back at rest: a positive offset is the rubber band
	// above the top, which only a feed that takes a refresh has a use for.
	var pulled float32
	if refresh != nil && p.at.Y > 0 {
		pulled = p.at.Y
	}
	p.fit(n, h)
	idx := p.page(h)
	// The resting page and the one after it warm their stream routes while
	// they sit: the reach check and the head of the stream cost seconds on a
	// phone's network, and a tap should not pay for them. Prime is keyed, so
	// every rebuild asks for the same route once.
	for _, i := range []int{idx, idx + 1} {
		if i >= 0 && i < n && items[i].warm != nil {
			items[i].warm()
		}
	}
	ui.Box(c.Key("mob-feed")).Width(w).Height(h).Grow(1).Clip().Children(func() {
		pages := ui.Column(c.Key("mob-feed-pages")).Absolute().Top(0).Left(0).
			Width(w).Height(float32(n)*h).
			Draggable(&p.at, ui.DraggableOptions{
				Axis: ui.Vertical,
				// Every page is a place, and the first is where it starts.
				Bounds: &ui.Rect{Y: -float32(n-1) * h, H: float32(n-1) * h},
				Snap:   ui.Nearest(p.places(n, h)...),
			})
		pages.OnClick(func() {
			// A press that moved the pages is no click (Draggable), so this is
			// a tap: it plays the page the pager rests on.
			i := p.page(h)
			if i < 0 || i >= len(items) {
				return
			}
			// A feed's page plays where it stands, and the player keeps the
			// list it came from: that list is what a swipe on the video walks.
			if f != nil && f.list != nil && items[i].play != nil {
				a.mobilePlayFeed(&mobQueue{list: f.list, at: i, grow: f.grow}, items[i])
				return
			}
			if items[i].open != nil {
				items[i].open()
			}
		})
		pages.Children(func() {
			for i := range items {
				mobileStreamPage(c, items[i], w, h, im)
			}
		})
		// The pull's own answer: the hint says how far it has to go, and a
		// finger let go past the mark is the ask. Painted, never taken -- the
		// press has to keep reaching the pages under it.
		if pulled > 0.5 {
			label := "下拉刷新"
			if pulled >= mobS(mobPullRefresh) {
				label = "松开刷新"
			}
			still := func(x, y float32, r ui.Rect) bool { return false }
			ui.Row(c.Key("mob-pull-hint")).Absolute().Top(mobS(12)).Left(0).Width(w).Height(mobS(28)).
				Justify(ui.Center).HitTest(still).Children(func() {
				ui.Row(c).Height(mobS(28)).Radius(mobS(mobRadChip)).
					Padding(0, mobS(13), 0, mobS(13)).AlignItems(ui.Center).
					Background(ui.RGBA(0, 0, 0, 0.58)).Children(func() {
					ui.Text(c, label).FontSize(mobS(12.5)).TextColor(white).SingleLine()
				})
			})
		}
		if _, _, letGo := pages.DragEnded(); letGo && pulled >= mobS(mobPullRefresh) {
			refresh()
		}
	})
	return idx
}

// mobileStreamPage is one screen: the stage, the scrims that make the text
// over it readable, and the overlays the native feed puts there. The overlays
// come after the stage so they take the taps, and after one another in the
// order they stack.
//
// The page itself takes no tap: the pager around it owns the press, so that a
// swipe moves the pages and a tap plays the one it rests on, which is the pair
// a phone feed is.
func mobileStreamPage(c *ui.Context, it mobileItem, w, h float32, im *images) {
	ui.Box(c.Key("mob-stream-" + it.key)).Width(w).Height(h).Shrink(0).
		Clip().Background(mobInk).Children(func() {
		// The video's slot: the cover fills it until playback lands here.
		ui.Box(c.Key("mob-stage-" + it.key)).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			Background(mobTok().well).Children(func() {
			mobileCoverArt(c, it.cover, it.title, im, mobS(72))
		})
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(h*0.52).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.82), 180)
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(mobS(140)).
			Gradient(ui.RGBA(0, 0, 0, 0.42), ui.RGBA(0, 0, 0, 0), 180)
		mobilePlayMark(c)
		mobileStreamMeta(c, it, im)
	})
}

// mobilePlayMark sits where the native player's own mark shows before it
// starts, and is what a tap on the frame answers with until the video plays.
func mobilePlayMark(c *ui.Context) {
	// Painted, never taken. The mark covers the whole stage, and a box that
	// takes the pointer swallows the very tap that would resume playback:
	// pause once and nothing plays again. HitTest(false) keeps it a picture,
	// so the press falls through to the stage and the video goes on.
	still := func(x, y float32, r ui.Rect) bool { return false }
	ui.Column(c.Key("mob-play-mark")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center).HitTest(still).Children(func() {
		ui.Row(c).Size(mobS(62), mobS(62)).Radius(mobS(mobRadGroup)).Background(ui.RGBA(0, 0, 0, 0.36)).
			AlignItems(ui.Center).Justify(ui.Center).HitTest(still).Children(func() {
			mobIconOver(c, iconPlay, mobS(26), mobRail)
		})
	})
}

// mobileStreamMeta is what the native feed writes over the bottom left: who
// posted it, the title, the description and the badges.
// mobDescWords is what TikTok's translation answered for one feed page's
// words, kept past the swipe: the Chinese it gave, whether they stand in for
// the original now, and whether an answer is still owed. Swiping back shows
// the translation it already got instead of asking the service again, which
// is what the desktop's slot does by keeping its own.
type mobDescWords struct {
	mu    sync.Mutex
	words string
	show  bool
	busy  bool
}

var mobDescTrans struct {
	mu sync.Mutex
	m  map[string]*mobDescWords
}

func mobDescWordsAt(key string) *mobDescWords {
	mobDescTrans.mu.Lock()
	defer mobDescTrans.mu.Unlock()
	if mobDescTrans.m == nil {
		mobDescTrans.m = map[string]*mobDescWords{}
	}
	w := mobDescTrans.m[key]
	if w == nil {
		w = &mobDescWords{}
		mobDescTrans.m[key] = w
	}
	return w
}

func mobileStreamMeta(c *ui.Context, it mobileItem, im *images) {
	w := mobDescWordsAt(it.key)
	w.mu.Lock()
	shown, busy, words := w.show, w.busy, w.words
	w.mu.Unlock()
	title := it.title
	if shown && words != "" {
		title = words
	}
	ui.Column(c.Key("mob-meta-" + it.key)).Absolute().Left(mobS(16)).Right(mobS(20)).Bottom(mobS(22)).
		Gap(mobS(8)).Children(func() {
		if it.author != "" {
			// The owner, as the native feed writes them: their picture and
			// their name over the video, and a tap on either opens what they
			// post -- the way from a video to its owner's other videos.
			who := ui.Row(c.Key("mob-meta-who-" + it.key)).Gap(mobS(7)).
				AlignItems(ui.Center).AlignSelf(ui.Start)
			if it.owner != nil {
				who = who.OnClick(it.owner)
			}
			who.Children(func() {
				ui.Box(c).Size(mobS(26), mobS(26)).Radius(mobS(mobRadChip)).Clip().
					Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
					mobileCover(c, it.authorAvatar, im)
				})
				ui.Text(c, it.author).FontSize(mobS(14)).FontWeight(600).
					TextColor(mobRail).SingleLine()
			})
		}
		ui.Text(c, title).FontSize(mobS(18)).FontWeight(600).TextColor(white).MaxLines(2)
		// The toggle keeps two letters wide: 中 offers the Chinese, 原 trades
		// it back for the original, 翻译中 spells out what it is doing while
		// it waits. It stands under the words it serves, and shows only where
		// the source said the words are foreign.
		if it.trans != nil {
			label := "中"
			switch {
			case busy:
				label = "翻译中"
			case shown && words != "":
				label = "原"
			}
			ui.Row(c.Key("mob-trans-" + it.key)).AlignSelf(ui.Start).OnClick(it.trans).Children(func() {
				ui.Text(c, label).FontSize(mobS(12)).FontWeight(500).TextColor(mobRail)
			})
		}
		if it.desc != "" {
			ui.Text(c, it.desc).FontSize(mobS(13)).TextColor(mobDim).MaxLines(2)
		}
		if it.badge != "" {
			mobileChip(c, it.badge)
		}
	})
}

func mobileChip(c *ui.Context, text string) {
	// As wide as its word: the column it sits in stretches its children, which
	// drew a timer as a bar across the foot of the video.
	ui.Row(c).Padding(mobS(5), mobS(10)).Radius(mobS(mobRadChip)).Background(ui.RGBA(255, 255, 255, 0.14)).
		AlignSelf(ui.Start).Children(func() {
		ui.Text(c, text).FontSize(mobS(11.5)).TextColor(mobRail)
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
	if a.mode.isPlugin() {
		if p := a.activePlugin(); p != nil && p.img != nil {
			return p.img
		}
	}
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
	case modeFanqie:
		if a.fq != nil {
			return a.fq.img
		}
	case modeXimalaya:
		if x := a.ensureXM(); x != nil {
			return x.img
		}
	}
	return a.img
}

// The measure of a box on a page of the phone: an episode, a season, a range of
// episodes. One height, one radius, one type -- every one of them is drawn from
// these, and a row of them is a row of the same box holding different words.
const (
	mobCellH    = 38
	mobCellR    = 10
	mobCellFont = 13
	// The two bounds of such a box's width: a cell is as wide as its own word
	// between them. Below the floor a two-digit number would not sit in its
	// padding; past the ceiling the box is no longer a key but a bar, so a
	// longer label wraps onto its own line instead.
	mobCellMinW = 46
	mobCellMaxW = 112
	// A comfortable key, which is what a panel is measured in: four lanes of
	// this hold a row of episodes at a size that still reads at arm's length,
	// where a share of a tablet's width holds three that do not.
	mobCellLaneW = 64
)

// mobPullRefresh is how far a finger drags a feed's first page down before the
// let-go asks for a fresh run of it: far enough that a swipe back to the page
// above it never fires it, near enough that the pull is one gesture and not a
// hunt.
const mobPullRefresh float32 = 72

// mobCellInk is how such a box is painted: the raised plate with a hairline when
// it is not in hand, a wash of the accent with a rim of it when it is, and a
// faded hairline for one that is drawn but cannot be picked.
//
// Everything on a page reads from this one place. The seasons, the ranges and
// the episodes used to carry their own colour, radius and padding, and drifted:
// a selected range came out with a heavier rim and narrower ends than the ranges
// beside it, on a page where the three rows are meant to be the same keypad.
func mobCellInk(on, dim bool, off ui.Color) (bg, edge, fg ui.Color) {
	bg, edge, fg = off, pal.hairline, pal.text
	switch {
	case dim:
		bg, edge, fg = ui.Transparent, pal.hairline, pal.faint
	case on:
		bg, edge, fg = pal.accent.Alpha(0.14), pal.accent.Alpha(0.5), pal.accent
	}
	return
}

// mobilePill is one pill of a narrowing row, drawn the way the desktop draws
// its own (hgPill, biliPill): a hairline edge over the page, and the one in
// force in the accent over a wash of it. The phone used to paint the chosen
// pill as a solid accent block with white type, which no page of the desktop
// does -- the two would look like two apps' idea of "selected".
//
// The radius is the chip step, not half the height: the phone draws rounded
// rectangles only, and a capsule's rounded ends eat the width a short label
// has none to spare, which left 第1季 and 1-30 touching their own edge.
func mobilePill(c *ui.Context, key, label string, on bool, tap func()) {
	mobileChipBox(c, key, label, on, false, ui.Transparent, 34, mobCellFont, tap)
}

// mobilePageChip is the same box at the measure of a page's cells, so a chip
// and a cell of the same page are one material, one radius, one height and one
// marking, and differ only in what they hold.
func mobilePageChip(c *ui.Context, key, label string, on, dim bool, tap func()) {
	mobileChipBox(c, key, label, on, dim, pal.raised, mobCellH, mobCellFont, tap)
}

// mobileChipBox is the one chip: the radius, the padding and the marking every
// row of them shares, so the pills of a page cannot drift apart. h and fs are
// measures, not styles: a filter row's chips stand on their own, a page's sit
// in the grid of its cells. dim is drawn and cannot be picked -- a season that
// has not started, which says so rather than looking like one that would work.
func mobileChipBox(c *ui.Context, key, label string, on, dim bool, off ui.Color, h, fs float32, tap func()) {
	bg, edge, fg := mobCellInk(on, dim, off)
	row := ui.Row(c.Key(key)).Height(mobS(h)).Padding(0, mobS(14)).Radius(mobS(mobRadChip)).
		AlignItems(ui.Center).Background(bg).Border(1, edge)
	row.OnClick(tap).Children(func() {
		ui.Text(c, label).FontSize(mobS(fs)).FontWeight(onOff(on && !dim, 700, 500)).
			TextColor(fg).SingleLine()
	})
}

// mobilePillRow is the row of pills that narrows a page: the sites of a
// subscription, a site's categories, the shelves, the live sources, B站's PGC
// tabs, YouTube's topics, a source's filter dimensions.
func (a *app) mobilePillRow(c *ui.Context, key string, labels []string, active int, pick func(int)) {
	ui.ScrollHorizontal(c.Key("mob-pill-" + key)).Height(mobS(40)).Gap(mobS(8)).
		AlignItems(ui.Center).Children(func() {
		for i := range labels {
			i := i
			mobilePill(c, "mob-pill-"+key+"-"+strconv.Itoa(i), labels[i], i == active,
				func() { pick(i) })
		}
	})
}

// mobileFilterRow is mobilePillRow with the dimension's name in front, which is
// what a page of filters needs: several rows of pills in a row are one list of
// words until each says what it narrows.
func (a *app) mobileFilterRow(c *ui.Context, key, name string, labels []string, active int, pick func(int)) {
	ui.ScrollHorizontal(c.Key("mob-filter-" + key)).Height(mobS(40)).Gap(mobS(8)).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).FontSize(mobS(11.5)).TextColor(pal.muted).SingleLine()
		for i := range labels {
			i := i
			mobilePill(c, "mob-filter-"+key+"-"+strconv.Itoa(i), labels[i], i == active,
				func() { pick(i) })
		}
	})
}

// mobCellBounds is the range a box's width may take on a row this wide. The
// floor keeps a one- or two-digit number from being squeezed into its own
// padding, the ceiling keeps a key from growing into a bar, and the row itself
// is the last word: on a page narrower than the floor's own two bounds both
// collapse onto the row, so a label is never clipped by the box that holds it.
func mobCellBounds(inner float32) (lo, hi float32) {
	lo, hi = min(mobS(mobCellMinW), inner), min(mobS(mobCellMaxW), inner)
	if hi < lo {
		hi = lo
	}
	return lo, hi
}

// mobCellWidth is how wide a box of a page is: as wide as the word it holds
// plus the padding a chip keeps, so a three-digit episode or 第12集 上 gets the
// room it needs instead of being clipped. It is held between lo and hi -- see
// mobCellBounds -- so a run of one-digit episodes still reads as a row of keys
// rather than a ragged line, and a word too long for a key wraps onto a line of
// its own instead of running past the page.
//
// The word is measured at weight 700 whatever the cell's own weight: a picked
// cell is drawn heavier, and measuring at the weight it is drawn would make it a
// hair wider than its neighbours the moment it is picked, nudging the row.
func mobCellWidth(c *ui.Context, label string, lo, hi float32) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: label, Size: mobS(mobCellFont), Weight: 700})
	return min(max(w+2*mobS(14), lo), hi)
}

// mobCellLines cuts a run of cells into the lines that fit measure, each cell
// as wide as its own word between the bounds of mobCellBounds, and answers the
// lines and the width of the widest -- the block a centred grid puts its slack
// around. The lines are cut by what fits rather than by a count: a cell is as
// wide as its word, so a line of one-digit keys holds more than one of 第12集 上.
func mobCellLines(c *ui.Context, eps []mobEpRef, lo, hi, gap, measure float32) (labels []string, widths []float32, lines [][]int, block float32) {
	labels = make([]string, len(eps))
	widths = make([]float32, len(eps))
	for i := range eps {
		label := eps[i].label
		if label == "" {
			label = strconv.Itoa(i + 1)
		}
		labels[i] = label
		widths[i] = mobCellWidth(c, label, lo, hi)
	}
	for i := 0; i < len(eps); {
		line, w := []int{i}, widths[i]
		j := i + 1
		for j < len(eps) && w+gap+widths[j] <= measure {
			w += gap + widths[j]
			line = append(line, j)
			j++
		}
		lines = append(lines, line)
		block = max(block, w)
		i = j
	}
	return labels, widths, lines, block
}

// mobilePageEpGrid is 选集 on a page of its own: a series' page, or a poster's
// list of parts. It is the desktop's series page, cell for cell -- 38 high with
// radius 10, on the raised plate with a hairline border, and the episode in
// hand marked in the accent -- each cell as wide as its own word between the
// bounds of mobCellBounds: the equal share of the row is not a floor, so a
// tablet's wide page does not stretch a two-digit episode across half of it,
// and a long label still gets its room.
//
// The block is centred in the page's measure and the lines inside it start at
// the same left edge -- what the player's own 选集 panel does with
// mobileEpGrid, since a page of episodes that hangs off one side reads as a
// column of numbers rather than as the keypad both are.
func mobilePageEpGrid(c *ui.Context, key string, eps []mobEpRef, cur int, tap func(int)) {
	mobileEpGridIn(c, key, eps, cur, tap, mobContentW()-2*mobS(18), mobS(mobCellMaxW))
}

// mobilePageEpGridWide is the same keypad for a 集表 that names its episodes in
// sentences instead of numbers -- 2026-11-08 第5期 下 氛围感聊天传声筒纯享. The
// ceiling of a key (mobCellMaxW) is what keeps 第12集 上 from becoming a bar; a
// title has no such short form, so its cell is as wide as the title itself and
// only the line ends it. measure is the room the caller's own padding leaves.
func mobilePageEpGridWide(c *ui.Context, key string, eps []mobEpRef, cur int, tap func(int), measure float32) {
	mobileEpGridIn(c, key, eps, cur, tap, measure, 0)
}

// mobileEpGridIn lays a grid of episodes out in a box measure wide; a cap of 0
// lets every cell take the room its own name asks for, up to the line.
func mobileEpGridIn(c *ui.Context, key string, eps []mobEpRef, cur int, tap func(int), measure, cap float32) {
	gap := mobS(8)
	inner := measure
	lo, hi := mobCellBounds(inner)
	if cap > 0 {
		hi = min(max(cap, lo), inner)
	} else {
		hi = inner
	}
	labels, widths, lines, block := mobCellLines(c, eps, lo, hi, gap, inner)
	// The slack is padding, not a centred row: a row whose child carries its
	// own width keeps that width and puts what is left on one side, which is
	// how a block of episodes ended up hanging left on a tablet's page.
	slack := max(0, (inner-block)/2)
	ui.Column(c.Key(key)).Width(inner).Padding(0, 0, 0, slack).Gap(gap).Children(func() {
		for li := range lines {
			li := li
			ui.Row(c.Key(key + "-line-" + strconv.Itoa(li))).Gap(gap).Children(func() {
				for _, idx := range lines[li] {
					idx := idx
					on := idx == cur
					cell := ui.Row(c.Key(key + "-" + strconv.Itoa(idx))).
						Width(widths[idx]).Height(mobS(mobCellH)).
						Radius(mobS(mobCellR)).AlignItems(ui.Center).Justify(ui.Center)
					bg, edge, fg := mobCellInk(on, false, pal.raised)
					cell.Background(bg).Border(1, edge)
					cell.OnClick(func() { tap(idx) }).Children(func() {
						ui.Text(c, labels[idx]).FontSize(mobS(mobCellFont)).SingleLine().
							FontWeight(onOff(on, 700, 500)).TextColor(fg)
					})
				}
			})
		}
	})
}

// mobileNeedLogin is the page a root shows when its data is behind a session:
// what it is, why it needs one, and the way in.
func (a *app) mobileNeedLogin(c *ui.Context, title, note string) {
	au := a.mobileAuthOf(a.mode)
	ui.Column(c.Key("mob-need-login")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(mobS(12)).Padding(0, 34).Children(func() {
		ui.Text(c, title).FontSize(mobS(17)).FontWeight(600).TextColor(pal.strong).
			TextAlign(ui.Center).MaxLines(2).Width(mobContentW() - 68)
		// Same as the TVBox intro: without a width the note runs past the
		// padding instead of wrapping inside it.
		ui.Text(c, note).FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(4).
			TextAlign(ui.Center).Width(mobContentW() - 68)
		if au.open == nil {
			return
		}
		ui.Row(c).Padding(mobS(24), mobS(11)).Radius(mobS(10)).Background(pal.accent).OnClick(func() {
			au.open()
			a.redraw()
		}).Children(func() {
			ui.Text(c, "登录").FontSize(mobS(13.5)).TextColor(white)
		})
	})
}

// mobileLoading is a one-line message centred in the body while a page fetches.
func (a *app) mobileLoading(c *ui.Context, msg string) {
	ui.Column(c.Key("mob-loading")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Children(func() {
			ui.Text(c, msg).FontSize(mobS(13)).TextColor(pal.muted)
		})
}

// mobileError is a failed page: what went wrong, and one way back.
func (a *app) mobileError(c *ui.Context, msg string, retry func()) {
	ui.Column(c.Key("mob-error")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
		Gap(mobS(12)).Padding(0, 30).Children(func() {
		ui.Text(c, "加载失败").FontSize(mobS(16)).FontWeight(500).TextColor(pal.strong)
		ui.Text(c, msg).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(4).TextAlign(ui.Center)
		ui.Row(c).Padding(mobS(20), mobS(9)).Radius(mobS(10)).Background(pal.accent).
			OnClick(func() {
				retry()
			}).Children(func() {
			ui.Text(c, "重试").FontSize(mobS(13)).TextColor(white)
		})
	})
}
