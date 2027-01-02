package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/screen"
)

// The phone's player. A page hands it a mobilePlayable -- the stream a source's
// client resolved -- and the frame plays it through media.ExposePlayerProxy: the
// proxy rewrites the source's headers, its HLS playlists and its CENC
// decryption into a loopback URL that a plain player can read, so the surface
// below it needs to know nothing about any source.
//
// That is the point of the split. The Go side of playback is the 17k lines of
// DASH/CENC/SABR already in internal/media, and it runs on a phone unchanged.
// What a phone plays through is the platform's own decoder (MediaPlayer on
// Android), which is mobile_video_android.go. On the desktop that same URL goes
// through the app's own decoder instead, so the chain is checkable without a
// handset -- which is how it was built.

// mobilePlayable is what a tap resolves to: where the stream is, what the proxy
// needs to fetch it, and what the player writes over it. eps and index are the
// 选集 list, when the thing playing has one; a single video leaves them empty
// and the drawer does not show.
type mobilePlayable struct {
	source string
	opts   media.StreamOptions
	vod    bool

	title, sub string
	cover      string

	// Who posted it, when the source names an owner: the player writes the
	// picture and the name under the title, and a tap on them opens what the
	// owner posts -- 抖音's own player does the same, and without it a video
	// playing here had no way to its owner at all (2026-12-05).
	author       string
	authorAvatar string
	owner        func()

	// hist is who this playback is, as the cross-mode timeline names it: the
	// source and id the source's builder knows when it resolves. An empty id
	// records nothing.
	hist  hub.Item
	eps   []mobEpRef
	index int

	// series is the 红果 title this is, when it is one: the sheet reads its
	// 第几季 from it the first time it opens, as the series page lists them.
	// A source that keeps no seasons leaves it nil, and the sheet draws no
	// season row rather than an empty one.
	series *hg.Series

	// lines are the routes the same title is offered on -- 量子m3u8, 光速, the
	// site's own -- when there is more than one, and line is the one playing.
	// A source that offers a single route leaves both empty, and the drawer
	// shows no switch rather than one that cannot do anything.
	lines []mobLineRef
	line  int

	// sites are the other copies of this title on other TVBox sites, the
	// desktop player's 片源 row: a copy that answers badly is one tap away
	// rather than a trip back to the poster that started it.
	sites []mobLineRef

	// altNext is what to try when the stream that was opened will not play:
	// the next copy's resolve, which walks its own candidates in turn. nil
	// for a title with one copy.
	altNext func()

	// qualities are the definitions this stream is offered in, the best first,
	// and quality is the one it was resolved at. requal resolves the same thing
	// at another definition, so the player switches gear without leaving the
	// page. A source that offers one definition leaves both empty and the page
	// shows no switch, rather than a button that cannot do anything.
	qualities []string
	quality   string
	requal    func(ctx context.Context, quality string) (*mobilePlayable, error)

	// key is the feed item this came from, when one did: it is the handle to
	// a route warmed while the item's page rested. exposed and releaseWarm are
	// that route, once taken; a play that starts from them skips the proxy's
	// reach check and head fetch, which is the seconds a cold start costs.
	key         string
	exposed     string
	releaseWarm func()
}

// mobEpRef is one entry of a 选集 list: the word the player writes and what a
// tap plays. Each source fills it from its own episode type -- 红果's series,
// 人人's drama, B站's pages -- so the player and its drawer stay source-blind,
// and a source gains 选集 by filling a list, not by teaching the player about
// itself.
type mobEpRef struct {
	label string
	play  func()
}

// mobLineRef is one entry of a 播放源 list: the route's own name and what a tap
// plays, which is the episode in hand resolved on that route. A source with
// several routes fills one of these per route; the drawer draws them as the
// same row of chips it draws episodes with.
type mobLineRef struct {
	label string
	cur   bool // the route playing now
	play  func()
}

// mobileSeriesRefs is the common case: a list of episodes of one series, each
// a label and the call that starts it.
func mobileSeriesRefs(n int, play func(idx int)) []mobEpRef {
	refs := make([]mobEpRef, n)
	for i := 0; i < n; i++ {
		idx := i
		refs[i] = mobEpRef{label: strconv.Itoa(idx + 1), play: func() { play(idx) }}
	}
	return refs
}

// mobPlay is the one thing the frame plays. A phone has one screen and one
// player; the desktop's own players (players in app.go) are left untouched,
// which is why this does not reuse them.
var mobPlay struct {
	mu      sync.Mutex
	gen     int  // bumped on every open, so a late resolve cannot take over
	open    bool // the player page covers the frame
	loading bool
	err     string

	title, sub string
	cover      string
	url        string // the loopback URL the surface reads
	release    func() // ends the proxy route
	surface    mobileSurface
	awake      func() // keeps the screen on while the video plays; nil when not playing

	// Who posted what is playing, and what a tap on that name does -- the
	// player's own way to the owner's other videos. Empty for a source that
	// names nobody: a series has no one poster to credit.
	author, avatar string
	owner          func()

	eps    []mobEpRef
	ep     int
	lines  []mobLineRef
	line   int
	sites  []mobLineRef // 片源: the title's other copies on other sites
	drawer bool         // the 选集 sheet is up

	// 第几季: the series playing, when it is one that may come in several,
	// the seasons read for it, and the id the read was for. They are read
	// when the sheet first opens rather than with the stream, so a play that
	// never opens 选集 asks for nothing.
	series     *hg.Series
	seasons    []hg.Season
	seasonFor  string
	seasonBusy bool

	// epGroup is the range of the list the sheet shows: the one the playing
	// episode is in when it opens, and whichever range was tapped after, so a
	// hundred-episode serial is a keypad of ranges rather than a column to
	// scroll through.
	epGroup int

	// altNext is the next copy to try when this one will not play, kept so a
	// failed stream hands itself to the next site rather than dead-ending.
	altNext func()

	// hist is what the playback records to the watch history: set from the
	// playable once it resolves, recorded when playback lands and again when
	// it leaves, with where it stopped.
	hist hub.Item

	// queue is the feed the video was opened from, when one was: a swipe on
	// the video walks it. A single video played from a page of its own leaves
	// it nil and the swipe has nothing to go to.
	queue *mobQueue
	qidx  int

	// resolve is what opened the video, kept so a failed one is one tap from
	// another try rather than a page to back out of.
	resolve mobilePlayableFrom

	rate     float64   // how fast it plays, 0 until one is picked: 1 is normal
	rateOpen bool      // the 倍速 sheet is up
	scrub    float64   // the second the seek bar shows
	scrubAt  time.Time // when a drag on that bar last set it

	// A drag on the bar moves the second it shows on every frame, but asks the
	// player to jump only now and then: a finger crossing the bar in half a
	// second is forty moves, and forty seeks make it stutter instead of land.
	seeking  bool      // a finger is on the bar
	seekAt   time.Time // when the player was last asked to jump
	seekPend bool      // the finger let go: land it on the last second shown

	qualities []string // the definitions the stream is offered in, best first
	quality   string   // the one it plays in now
	qualOpen  bool     // the 清晰度 sheet is up
	requal    func(ctx context.Context, quality string) (*mobilePlayable, error)
	after     time.Duration // where to land once a switched stream is ready

	// Where the picture was on the last frame, and how a platform player that
	// broke is answered: the page opens the stream again where it stopped,
	// once every mobPlayRecoverGap, and gives up after mobPlayRecoverTries --
	// a source that breaks its own player on arrival asks for a failure page,
	// not for a loop of retries.
	lastAt       time.Duration
	recoveredAt  time.Time
	recoverTries int

	noAuto    bool // 连播 turned off: an episode that ends stays where it is
	advancing bool // the next episode is being opened, so it opens once

	// chrome is whether the player's own bar and title are up, and chromeAt
	// when they were last raised: a video that plays untouched puts them away
	// after mobChromeIdle, as every player does, and a tap brings them back.
	chrome   bool
	chromeAt time.Time

	// keepPanel asks the next resolve to leave the drawer and the lists it
	// shows alone: switching 播放源 is another stream of the same episode, and
	// the panel that asked for it should still be up when it lands.
	keepPanel bool
}

// mobileRates are what the 倍速 sheet offers: the desktop player's speeds,
// fastest first, less the two steps a phone's bar leaves out -- 0.75 and 1.25,
// which are too small a change to reach for on a screen that is mostly video
// (2026-12-04). The rest are the same choices in the same order, so a video
// watched on either end goes as fast.
var mobileRates = mobileRatesFrom(speeds)

// mobileRatesFrom drops 0.75 and 1.25 from a list of speeds.
func mobileRatesFrom(all []float64) []float64 {
	out := make([]float64, 0, len(all))
	for _, r := range all {
		if r == 0.75 || r == 1.25 {
			continue
		}
		out = append(out, r)
	}
	return out
}

// mobileRatePick is the offered step nearest a stored preference. A speed the
// phone does not offer (0.75, chosen on the desktop) would otherwise play with
// no step marked as the one in hand.
func mobileRatePick(r float64) float64 {
	best, gap := r, -1.0
	for _, o := range mobileRates {
		d := o - r
		if d < 0 {
			d = -d
		}
		if gap < 0 || d < gap {
			best, gap = o, d
		}
	}
	return best
}

// mobQueue is the feed an open video came from: the list itself, where in it
// the video sits, and how to ask for another page of it. The player walks the
// list, so a finger that swipes the video goes to the next one as the native
// feeds do -- the one gesture a short-video feed is.
type mobQueue struct {
	list *mobList
	at   int
	grow func() // asks for the list's next page; nil for a feed that does not page
}

// near is the playable item delta steps from the video, and its place in the
// list. A cell with nothing to play -- an ad, a photo -- is stepped over: a
// swipe should land on a video, not on a hole.
func (q *mobQueue) near(delta int) (mobileItem, int, bool) {
	if q == nil || q.list == nil || delta == 0 {
		return mobileItem{}, 0, false
	}
	_, _, items, _, _, _ := q.list.snapshot()
	for i := q.at + delta; i >= 0 && i < len(items); i += delta {
		if items[i].play != nil {
			return items[i], i, true
		}
	}
	return mobileItem{}, 0, false
}

// mobSwipe is the player's own pager, three pages tall: the video playing in
// the middle, the feed's previous and next either side. A finger drags it and
// lets go on a neighbour, and that video opens; a press that does not move is
// the play/pause switch.
//
// The offset is driven by the stage's one gesture reader (mobTouch), which
// tells a drag from a tap, a hold or a double tap, so a swipe cannot land on
// the play/pause switch and pause the video instead of going on to the next.
var mobSwipe struct {
	at   ui.Point // where the pages rest: -h is the middle, the video
	h    float32  // the page height the offset was measured at
	gen  int      // the playback that offset belongs to
	want int      // the step the last let-go asked for, taken once
}

// mobileSwipeSettle takes the step a let-go asked for and puts the pages back
// on the video playing. It runs before the frame is built, so what is drawn is
// the video being opened rather than the one that was swiped away.
func (a *app) mobileSwipeSettle() {
	if d := mobSwipe.want; d != 0 {
		mobSwipe.want = 0
		a.mobileSwipeGo(d)
	}
	mobPlay.mu.Lock()
	gen := mobPlay.gen
	mobPlay.mu.Unlock()
	if mobSwipe.gen != gen || mobSwipe.h != mob.h {
		mobSwipe.gen, mobSwipe.h = gen, mob.h
		mobSwipe.at = ui.Point{Y: -mob.h}
		// A press in hand belongs to the playback that just went: the hold's
		// speed goes back to the surface it was put on, and the press starts
		// over on the next one.
		a.mobBoostStop()
		mobTouch.down, mobTouch.mode, mobTouch.holdTry = false, 0, false
	}
}

// mobileSwipeGo takes the step a let-go asked for and goes there: a playback
// that belongs to a series -- 选集 in hand, no feed under it -- walks its
// episodes, so a swipe is 上一集/下一集; a feed's video walks the feed it came
// from, as the native feeds do.
func (a *app) mobileSwipeGo(delta int) {
	mobPlay.mu.Lock()
	feed := mobPlay.queue != nil
	mobPlay.mu.Unlock()
	if feed {
		a.mobilePlayStep(delta)
		return
	}
	a.mobilePlayEpStep(delta)
}

// mobSwipeFace is one page's face either side of the video: its cover and the
// word the page says about it, when it has one.
type mobSwipeFace struct {
	cover string
	tag   string
}

// mobileSwipeFace reads the page delta steps away. A feed's video is its own
// poster; a series' episode is the series' cover carrying the episode's name,
// so a finger sees which 集 it is pulling in.
func (a *app) mobileSwipeFace(delta int) (mobSwipeFace, bool) {
	mobPlay.mu.Lock()
	feed, eps, ep, cover := mobPlay.queue != nil, mobPlay.eps, mobPlay.ep, mobPlay.cover
	mobPlay.mu.Unlock()
	if feed {
		if it, ok := a.mobilePlayNeighbour(delta); ok {
			return mobSwipeFace{cover: it.cover}, true
		}
		return mobSwipeFace{}, false
	}
	i := ep + delta
	if i < 0 || i >= len(eps) {
		return mobSwipeFace{}, false
	}
	return mobSwipeFace{cover: cover, tag: eps[i].label}, true
}

// mobPlayTick is how often the player's page is built again while a stream
// plays: often enough for the clock and the bar to look like they move, and
// cheap enough to be nothing next to decoding.
const mobPlayTick = 400 * time.Millisecond

// mobChromeIdle is how long a playing video keeps its title and its bar up
// without being touched. The page is rebuilt every mobPlayTick while the stream
// plays, so the clock that hides them is the same one that draws the bar.
const mobChromeIdle = 3500 * time.Millisecond

// mobileChromeUp says whether the player's title and bar are up now: while the
// video is held, while a sheet is open, and otherwise for a few seconds after
// the last tap.
func (a *app) mobileChromeUp(playing, sheet bool) bool {
	if !playing || sheet {
		return true
	}
	mobPlay.mu.Lock()
	defer mobPlay.mu.Unlock()
	return mobPlay.chrome && time.Since(mobPlay.chromeAt) < mobChromeIdle
}

// mobileRaiseChrome notes a tap and says whether it landed on a hidden page,
// which is the tap that only brings the chrome back rather than acting.
func (a *app) mobileRaiseChrome() bool {
	mobPlay.mu.Lock()
	defer mobPlay.mu.Unlock()
	wasUp := mobPlay.chrome && time.Since(mobPlay.chromeAt) < mobChromeIdle
	mobPlay.chrome, mobPlay.chromeAt = true, time.Now()
	return !wasUp
}

// mobileRateLabel writes a rate the way the sheet and its button show it.
func mobileRateLabel(r float64) string {
	return strconv.FormatFloat(r, 'f', -1, 64) + "x"
}

// mobilePlayableFrom is the closure an item carries: it resolves that item's
// stream when a tap asks for it, off the frame.
type mobilePlayableFrom func(ctx context.Context) (*mobilePlayable, error)

// mobilePlayStart is the one entry every play goes through: a grid cell's
// episode pick, a search result, or the next episode as one ends. It drops the
// feed the player was walking, since what it opens is not one of its videos.
func (a *app) mobilePlayStart(resolve mobilePlayableFrom, title, sub string) {
	mobPlay.mu.Lock()
	mobPlay.queue, mobPlay.qidx = nil, 0
	mobPlay.mu.Unlock()
	a.mobilePlayResolve(resolve, title, sub, 0)
}

// mobilePlayStartAt is mobilePlayStart landing the picture at a spot the
// timeline kept: 断点续播 opens at the part and second it was last left at.
func (a *app) mobilePlayStartAt(resolve mobilePlayableFrom, title, sub string, after time.Duration) {
	mobPlay.mu.Lock()
	mobPlay.queue, mobPlay.qidx = nil, 0
	mobPlay.mu.Unlock()
	a.mobilePlayResolve(resolve, title, sub, after)
}

// mobilePlayFeed opens a video a feed's page offered, with the list it came
// from: the player then walks that list, so a swipe on the video goes to the
// next one. It is mobilePlayStart with the queue kept, which is the whole
// difference between a feed and everything else.
func (a *app) mobilePlayFeed(q *mobQueue, it mobileItem) {
	mobPlay.mu.Lock()
	mobPlay.queue, mobPlay.qidx = q, q.at
	mobPlay.mu.Unlock()
	a.mobilePlayResolve(it.play, it.title, mobileItemSub(it), 0)
	mobilePlayPoster(it.cover)
}

// mobilePlayPoster puts the video's poster under the resolve, so a swipe shows
// what it is going to while the stream opens, instead of a black frame.
func mobilePlayPoster(cover string) {
	if cover == "" {
		return
	}
	mobPlay.mu.Lock()
	mobPlay.cover = cover
	mobPlay.mu.Unlock()
}

// mobilePlayStep goes delta videos along the feed the open one came from: +1 is
// the next, as a swipe up asks, and -1 the one before.
func (a *app) mobilePlayStep(delta int) {
	mobPlay.mu.Lock()
	q := mobPlay.queue
	mobPlay.mu.Unlock()
	it, at, ok := q.near(delta)
	if !ok {
		// The list ran out under the swipe: ask for the next page, so the
		// swipe after this one goes on where this one could not.
		if q != nil && delta > 0 && q.grow != nil {
			q.grow()
		}
		return
	}
	q.at = at
	mobPlay.mu.Lock()
	mobPlay.qidx = at
	mobPlay.mu.Unlock()
	log.Printf("mobPlay swipe: %+d to %d", delta, at)
	a.mobilePlayResolve(it.play, it.title, mobileItemSub(it), 0)
	mobilePlayPoster(it.cover)
}

// mobileItemSub is what the player writes under a video's title: the duration
// the feed put on its badge, or the cell's own line when it has none.
func mobileItemSub(it mobileItem) string {
	if it.badge != "" && it.badge != "直播" {
		return it.badge
	}
	return it.desc
}

// mobilePlayNeighbour is the video delta steps along the queue, when the feed
// has one: what the page either side of the video shows.
func (a *app) mobilePlayNeighbour(delta int) (mobileItem, bool) {
	mobPlay.mu.Lock()
	q := mobPlay.queue
	mobPlay.mu.Unlock()
	it, _, ok := q.near(delta)
	return it, ok
}

// mobilePlayResolve opens a stream and lands it at after once it is ready. A
// change of definition comes through here too: same page, same second, new
// gear, which is what a phone's player does instead of starting over.
func (a *app) mobilePlayResolve(resolve mobilePlayableFrom, title, sub string, after time.Duration) {
	// A second to land on is not by itself a switch: 继续播放 opens a title the
	// player does not have and lands it where the last watch stopped, so it is
	// a title opening -- its page shows the resolve, its drawer starts empty.
	// Only what comes in over a player already open (another definition,
	// another route) keeps the page it is on.
	mobLock.on, mobLock.shown = false, false
	mobPlay.mu.Lock()
	switching := after > 0 && mobPlay.open
	// 连播: the next episode the player opens on its own goes on with the
	// controls away, as one that has been playing untouched does -- the
	// episode before it ended, and the panel coming back would cover the
	// picture the user is already watching. A tap brings it back.
	autoNext := mobPlay.advancing
	if mobPlay.keepPanel {
		// A line switch asked for the panel to stay: it is not a new title.
		switching, mobPlay.keepPanel = true, false
	}
	mobPlay.gen++
	gen := mobPlay.gen
	oldRelease, oldSurface := mobPlay.release, mobPlay.surface
	mobPlay.release, mobPlay.surface = nil, nil
	mobPlay.open, mobPlay.err = true, ""
	// 屏幕常亮：视频开着就别让屏幕自己黑（mygo.Power 在安卓上是
	// FLAG_KEEP_SCREEN_ON，翻回桌面或锁屏仍然照常生效）。真 app 才申请：
	// 测试与桌面预览没有主循环，onMain 会等不到人。
	if mobPlay.awake == nil && a.win != nil {
		mobPlay.awake = mygo.Power.KeepAwake("播放视频", true)
	}
	// 倍速是存进设置的一份偏好（桌面端一直照它播），手机端开局跟上：
	// 重开 App 还接着上次的 1.5x，而不是又回到 1x。
	if mobPlay.rate <= 0 {
		if s := a.playSpeed(); s != 1 {
			mobPlay.rate = mobileRatePick(s)
		}
	}
	// A video opens with its title and bar up, as a player's does: they are
	// what say what is playing before the picture settles. 自动连播 is the
	// exception: it opens the next episode the user is already waiting for.
	mobPlay.chrome, mobPlay.chromeAt = true, time.Now()
	if autoNext {
		mobPlay.chrome = false
	}
	// A switch keeps the page it is on, so it does not show the resolve.
	mobPlay.loading = !switching
	mobPlay.after = after
	mobPlay.url = ""
	mobPlay.resolve = resolve
	mobPlay.title, mobPlay.sub = title, sub
	if !switching {
		mobPlay.cover = ""
		// The owner rides with the video, not the page: a swipe to the next
		// one must credit the next one's owner, never the one left behind.
		mobPlay.author, mobPlay.avatar, mobPlay.owner = "", "", nil
		mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
		mobPlay.epGroup = 0
		mobPlay.series, mobPlay.seasons = nil, nil
		mobPlay.seasonFor, mobPlay.seasonBusy = "", false
		mobPlay.lines, mobPlay.line = nil, 0
	}
	// The next copy, if any, rides with the resolve that answers: an older
	// one belongs to the playback that just ended.
	mobPlay.sites, mobPlay.altNext = nil, nil
	mobPlay.qualOpen, mobPlay.rateOpen = false, false
	mobPlay.advancing = false
	mobPlay.mu.Unlock()
	if oldRelease != nil {
		oldRelease()
	}
	if oldSurface != nil {
		oldSurface.close()
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		pl, err := resolve(ctx)
		if err == nil && pl.key != "" {
			// A feed item's route may already be warm: the page rested, and
			// the proxy's reach check and head fetch ran while it did. Taking
			// it waits only for the tail of that work, which is never longer
			// than doing it again from nothing.
			tctx, tcancel := context.WithTimeout(context.Background(), 10*time.Second)
			if wurl, wrel, ok := mobileWarmTake(tctx, pl.key); ok {
				pl.exposed, pl.releaseWarm = wurl, wrel
			}
			tcancel()
		}
		cancel()
		var url string
		var release func()
		if err == nil {
			if pl.exposed != "" {
				url, release = pl.exposed, pl.releaseWarm
			} else {
				// Background, not the resolve's context: the route outlives the
				// call that made it, and release is what ends it.
				url, release, err = media.ExposePlayerProxy(context.Background(), pl.source, pl.opts, pl.vod)
				if err != nil {
					release = nil
				}
			}
		}
		a.post(func() {
			mobPlay.mu.Lock()
			if mobPlay.gen != gen {
				mobPlay.mu.Unlock()
				if release != nil {
					release()
				}
				return
			}
			mobPlay.loading = false
			if err != nil {
				mobPlay.err = err.Error()
				mobPlay.mu.Unlock()
				a.redraw()
				return
			}
			mobPlay.url, mobPlay.release = url, release
			if pl.title != "" {
				mobPlay.title = pl.title
			}
			mobPlay.sub, mobPlay.cover = pl.sub, pl.cover
			mobPlay.author, mobPlay.avatar, mobPlay.owner = pl.author, pl.authorAvatar, pl.owner
			if pl.eps != nil {
				mobPlay.eps, mobPlay.ep = pl.eps, pl.index
				mobPlay.epGroup = pl.index / hgEpisodeGroupSize
			}
			mobPlay.series = pl.series
			if pl.series == nil {
				// Nothing to list 第几季 from: a read still in flight for the
				// last title is dropped by its own id check.
				mobPlay.seasons, mobPlay.seasonFor, mobPlay.seasonBusy = nil, "", false
			}
			if pl.lines != nil {
				mobPlay.lines, mobPlay.line = pl.lines, pl.line
			}
			mobPlay.sites, mobPlay.altNext = pl.sites, pl.altNext
			mobPlay.qualities, mobPlay.quality = pl.qualities, pl.quality
			mobPlay.requal = pl.requal
			mobPlay.hist = pl.hist
			mobPlay.mu.Unlock()
			mobileMakeSurface(a, url, media.StreamOptions{}, gen)
		})
	}()
}

// mobilePlayAdopt takes the surface a platform made, or the reason it could
// not. It runs on the frame's goroutine, so the page is rebuilt right after.
func (a *app) mobilePlayAdopt(gen int, surf mobileSurface, err error) {
	log.Printf("mobPlay adopt gen=%d surf=%v err=%v", gen, surf != nil, err)
	mobPlay.mu.Lock()
	if mobPlay.gen != gen {
		mobPlay.mu.Unlock()
		if surf != nil {
			surf.close()
		}
		return
	}
	if err != nil {
		mobPlay.err = err.Error()
	} else {
		mobPlay.surface = surf
		if surf != nil {
			after := mobPlay.after
			// 倍速跟着走：连播的下一集、续播、换集、换清晰度都新建一个
			// surface，平台的 player 一律从 1x 起，不补一次就退回原速 ——
			// 选了 1.5x 看完一集，下一集自己开播却慢回去了。
			if r, ok := surf.(interface{ setRate(float64) }); ok && mobPlay.rate > 0 {
				r.setRate(mobPlay.rate)
			}
			// A changed definition lands where the old one had got to.
			if after > 0 {
				mobPlay.after = 0
				if s, ok := surf.(interface{ seek(time.Duration) }); ok {
					s.seek(after)
				}
			}
			// 观看历史落地：与桌面同一条跨模式时间线，续播从停下的位置起。
			if it := mobPlay.hist; it.ID != "" {
				it.Title = mobileFirst(mobPlay.title, it.Title)
				it.Cover = mobileFirst(mobPlay.cover, it.Cover)
				it.Progress = after
				a.recordItem(it)
			}
		}
	}
	mobPlay.mu.Unlock()
	a.redraw()
}

// mobilePlaySeasonAdvance is 多季连播 (#189): an episode that ends on its
// season's last one goes on to the next season's first episode, as the
// desktop's player does, and never back to an earlier season or round again.
// The seasons are usually read for the 选集 sheet; a play that never opened
// it reads them here, once, and the next ended frame finds the season in
// them. The ended episode stays put when the setting is off, the read is
// still coming, the next season is not online yet, or this was the last one.
func (a *app) mobilePlaySeasonAdvance() {
	mobPlay.mu.Lock()
	series, seasons, eps, ep := mobPlay.series, mobPlay.seasons, mobPlay.eps, mobPlay.ep
	forID, busy := mobPlay.seasonFor, mobPlay.advancing || mobPlay.seasonBusy
	mobPlay.mu.Unlock()
	if a.hgNextSeasonOff || busy || series == nil || ep+1 < len(eps) {
		return
	}
	if len(seasons) == 0 || forID != series.ID {
		mobPlay.mu.Lock()
		if mobPlay.seasonBusy {
			mobPlay.mu.Unlock()
			return
		}
		mobPlay.seasonBusy = true
		s := *series
		mobPlay.mu.Unlock()
		log.Printf("mobPlay season advance: reading seasons of %s", s.ID)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			list, _ := a.mobileHGSeasons(ctx, s)
			mobPlay.mu.Lock()
			if mobPlay.series != nil && mobPlay.series.ID == s.ID {
				mobPlay.seasons, mobPlay.seasonFor = list, s.ID
			}
			mobPlay.seasonBusy = false
			mobPlay.mu.Unlock()
			a.redraw()
		}()
		return
	}
	sn, _, ok := hgNextSeason(seasons, series.ID)
	if !ok || sn.IsUpcoming() {
		return // the last season, or a next one not online yet: stay put
	}
	s := hg.Series{
		ID:            sn.SeriesID,
		Title:         hgFirstNonEmpty(sn.Title, series.Title),
		CoverURL:      hgFirstNonEmpty(sn.CoverURL, series.CoverURL),
		EpisodeCount:  sn.EpisodeCount,
		ReleaseStatus: sn.ReleaseStatus,
		StatusText:    sn.StatusText,
	}
	mobPlay.mu.Lock()
	mobPlay.advancing = true
	mobPlay.mu.Unlock()
	log.Printf("mobPlay season advance: %s -> %s", series.ID, s.ID)
	a.mobilePlayLineSwitch(func(ctx context.Context) (*mobilePlayable, error) {
		list, err := a.mobileHGEpisodes(ctx, s)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("下一季还没有可播的剧集")
		}
		// The next season plays from its first episode, not from where the
		// history of that season left off, as the desktop's does.
		return a.mobileHGPlayable(s, list, 0)(ctx)
	}, s.Title, "")
}

// mobilePlayWatchWhole is 看完整 (#251): the feed's playback stops on the
// drama playing and its 详情 opens in its place, to watch from any episode;
// back from there comes back to the feed on the same drama.
func (a *app) mobilePlayWatchWhole(s hg.Series) {
	a.mobilePlayClose()
	open := s
	mob.detail = &open
	a.redraw()
}

// mobPlayNext is the episode 连播 would go on to, or -1 when there is none or
// it was turned off.
func mobPlayNext() int {
	mobPlay.mu.Lock()
	defer mobPlay.mu.Unlock()
	if mobPlay.noAuto || mobPlay.advancing || mobPlay.ep+1 >= len(mobPlay.eps) {
		return -1
	}
	return mobPlay.ep + 1
}

// mobilePlayQuality plays what is playing at another definition, keeping the
// second it had reached: a phone's player switches gear in place.
func (a *app) mobilePlayQuality(label string) {
	mobPlay.mu.Lock()
	if !mobPlay.open || mobPlay.requal == nil || label == "" || label == mobPlay.quality {
		mobPlay.mu.Unlock()
		return
	}
	requal, title, sub := mobPlay.requal, mobPlay.title, mobPlay.sub
	at := time.Duration(mobPlay.scrub * float64(time.Second))
	if mobPlay.hist.Live {
		at = 0 // a live room has no second to land on
	}
	mobPlay.mu.Unlock()
	log.Printf("mobPlay quality: %s at %.0fs", label, at.Seconds())
	a.mobilePlayResolve(func(ctx context.Context) (*mobilePlayable, error) {
		return requal(ctx, label)
	}, title, sub, at)
}

// mobilePauseInBackground holds the picture where it is as the phone leaves the
// app: the platform's player goes on decoding a view no one sees, and its sound
// went on over whatever the user opened instead. It pauses, it does not close:
// coming back finds the same video at the same second, and it stays paused
// until the user asks for it -- a phone that starts playing by itself on the
// way back is not what a player does.
func (a *app) mobilePauseInBackground() {
	mobPlay.mu.Lock()
	surf := mobPlay.surface
	mobPlay.mu.Unlock()
	if surf == nil || !surf.playing() {
		return
	}
	surf.toggle()
	a.redraw()
}

// mobilePlayClose ends playback and takes the page away.
func (a *app) mobilePlayClose() {
	// Leaving the player puts the phone back upright: the feed under it is a
	// column of full-screen videos, and a turned one would draw it sideways.
	// A tablet is not held anywhere -- it turns with the hand, and the feed
	// under the player takes whatever shape that is.
	if mob.land && !mob.tablet {
		mobileSetLandscape(false)
	}
	mobLock.on, mobLock.shown = false, false
	// The video is over: leaving the app no longer moves it to a small
	// window, and the next one arms it again as it plays.
	a.mobilePip(false, 0, 0)
	mobPlay.mu.Lock()
	release, surf := mobPlay.release, mobPlay.surface
	hist := mobPlay.hist
	mobPlay.gen++
	mobPlay.open, mobPlay.loading, mobPlay.err = false, false, ""
	mobPlay.url, mobPlay.release, mobPlay.surface = "", nil, nil
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
	mobPlay.lines, mobPlay.line = nil, 0
	mobPlay.queue, mobPlay.qidx = nil, 0
	mobPlay.hist = hub.Item{}
	awake := mobPlay.awake
	mobPlay.awake = nil
	mobPlay.mu.Unlock()
	if awake != nil {
		awake() // the video is over: let the screen sleep again
	}
	// 离开播放器时把停下的位置记进历史，覆盖开播时记的那次。
	if surf != nil && hist.ID != "" && !hist.Live {
		at, dur := surf.position()
		hist.Progress, hist.Duration = at, dur
		a.recordItem(hist)
	}
	// The history just written goes up now, once per exit instead of once per
	// episode; the 15-minute fallback covers a player never closed.
	a.mobileSyncOnExit()
	if release != nil {
		release()
	}
	if surf != nil {
		surf.close()
	}
	// The side gestures may have taken the screen's brightness away from the
	// system's own: a player that leaves owes it back, or the phone stays dim
	// with the app closed.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = screen.Restore(ctx)
	}()
	a.redraw()
}

// mobilePlayLineSwitch resolves another route of the title playing and keeps
// the drawer it was asked from: the panel stays up while the stream changes, so
// a line and then an episode are two taps in the same place.
func (a *app) mobilePlayLineSwitch(resolve mobilePlayableFrom, title, sub string) {
	mobPlay.mu.Lock()
	mobPlay.keepPanel = true
	mobPlay.mu.Unlock()
	a.mobilePlayResolve(resolve, title, sub, 0)
}

// mobilePlayEpisode steps to another entry of the 选集 list, resolving it
// afresh: each one is its own playback, with its own key and its own expiry.
// What the entry plays was decided by the source that filled the list, so this
// works the same for a 红果 drama, an 人人 drama and a multi-part B站 video.
func (a *app) mobilePlayEpisode(idx int) {
	mobPlay.mu.Lock()
	eps := mobPlay.eps
	mobPlay.drawer = false
	// A step replaces the playback, and whatever refusal it meets belongs to
	// the old one, not this: mobilePlayStart clears it.
	play := func() {}
	if idx >= 0 && idx < len(eps) && eps[idx].play != nil {
		play = eps[idx].play
	}
	mobPlay.mu.Unlock()
	play()
}

// mobilePlayLine switches to another 播放源 of the same title, the episode it
// had reached going with it: a route is another copy of the same series, not
// another series.
func (a *app) mobilePlayLine(idx int) {
	mobPlay.mu.Lock()
	lines := mobPlay.lines
	play := func() {}
	if idx >= 0 && idx < len(lines) && lines[idx].play != nil {
		play = lines[idx].play
	}
	mobPlay.mu.Unlock()
	play()
}

// mobileHGPlay starts a series at one of its episodes.
func (a *app) mobileHGPlay(series hg.Series, episodes []hg.Episode, idx int) {
	a.mobilePlayStart(
		a.mobileHGPlayable(series, episodes, idx),
		series.Title, mobileEpisodeLine(episodes[idx], idx),
	)
}

// mobileHGPlayAt starts an episode at a point inside it: 继续播放 opens the
// episode the title stopped on and lands it at the second it stopped at, rather
// than at the first frame. It is mobileHGPlay with the position kept, which is
// the whole difference between resuming and starting over.
func (a *app) mobileHGPlayAt(series hg.Series, episodes []hg.Episode, idx int, at time.Duration) {
	if idx < 0 || idx >= len(episodes) {
		return
	}
	mobPlay.mu.Lock()
	mobPlay.queue, mobPlay.qidx = nil, 0
	mobPlay.mu.Unlock()
	a.mobilePlayResolve(
		a.mobileHGPlayable(series, episodes, idx),
		series.Title, mobileEpisodeLine(episodes[idx], idx), at,
	)
}

// mobileEpisodeLine is what the player writes under a title: which episode, and
// how long it runs.
func mobileEpisodeLine(ep hg.Episode, idx int) string {
	line := "第 " + strconv.Itoa(idx+1) + " 集"
	if ep.Title != "" && ep.Title != line {
		line = ep.Title
	}
	if ep.Duration > 0 {
		line += " · " + mobileClock(ep.Duration)
	}
	return line
}

// mobilePlayerPage is the video, whole-frame, as the native players show it:
// the stream under the chrome, the title over it, and the 选集 sheet a series
// opens.
func (a *app) mobilePlayerPage(c *ui.Context) {
	// A let-go pager asked for the next video; take it before anything is
	// read, so this frame draws the video being opened.
	a.mobileSwipeSettle()
	mobPlay.mu.Lock()
	loading, errMsg, url := mobPlay.loading, mobPlay.err, mobPlay.url
	surf, title, sub := mobPlay.surface, mobPlay.title, mobPlay.sub
	author, avatar, owner := mobPlay.author, mobPlay.avatar, mobPlay.owner
	episodes, ep, drawer := mobPlay.eps, mobPlay.ep, mobPlay.drawer
	lines, sites, altNext := mobPlay.lines, mobPlay.sites, mobPlay.altNext
	sheet := mobPlay.qualOpen || mobPlay.rateOpen
	cover := mobPlay.cover
	series := mobPlay.series
	mobPlay.mu.Unlock()

	// A playing video keeps its title and bar for a moment and then gets out of
	// its own way; the player's apps do the same, and a tap brings them back.
	playing := surf != nil && surf.playing()
	// In picture in picture the small window is the picture alone: no chrome,
	// no gestures, no sheets.
	pip := a.mobilePipOn()
	// Locked, the controls are gone whatever the clock says: the lock is a
	// hand that must not press a key by accident.
	showChrome := !pip && !mobLock.on && a.mobileChromeUp(playing, sheet || drawer)

	// A phone's player draws its own surface over everything; the frame only
	// needs the clock. The desktop preview draws the video through the app's
	// own layer, which the window composites under the frame's painting, so the
	// poster stays under it and the clock is what shows playback moving.
	at, dur := time.Duration(0), time.Duration(0)
	if surf != nil {
		at, dur = surf.position()
		// The second held for a recovery: a platform player that breaks stops
		// reporting, and where it broke is the last frame that said so.
		if at > 0 && at != mobPlay.lastAt {
			mobPlay.mu.Lock()
			mobPlay.lastAt = at
			mobPlay.mu.Unlock()
		}
		// The player's clock, and the bar that follows it, are the only things
		// that change while it plays. A device draws nothing on its own, so ask
		// for the next frame: without it the page is built once, with at=0 and
		// dur=0, and the scrubber never appears at all. A held player asks for
		// none, so a still page goes idle, as the system's own players do. The
		// end asks for one more, because that is a moment to act on.
		switch {
		case surf.playing():
			c.After(mobPlayTick)
		case surf.ended() && mobPlayNext() >= 0:
			c.After(mobPlayTick)
		}
	}

	// 连播: an episode that ends goes on to the next, as the source's own app
	// does, unless it was turned off. The flag keeps the build that lands while
	// the next one resolves from opening it again. A season's last one goes on
	// to the next season's first, the way the desktop player does (#189).
	if surf != nil && surf.ended() {
		if next := mobPlayNext(); next >= 0 {
			mobPlay.mu.Lock()
			mobPlay.advancing = true
			play := mobPlay.eps[next].play
			mobPlay.mu.Unlock()
			log.Printf("mobPlay auto-next: %d", next+1)
			go play()
		} else {
			a.mobilePlaySeasonAdvance()
		}
	}

	ui.Box(c.Key("mob-play-page")).Width(mobContentW()).Grow(1).Clip().
		Children(func() {
			// The poster is under the surface: a phone's player fills over it,
			// and a loading or failed page still has something to show.
			// 暂时只在没有播放面时画封面，验证「封面是否盖住了原生视频视图」。
			if cover != "" && surf == nil {
				mobileCoverArt(c, cover, title, a.mobileImages(), mobS(64))
			}
			// The surface next: a view of the platform is under the frame's
			// painting, so everything below shows over it.
			if surf != nil {
				surf.view(c)
				// The stage is the player's grip: a tap holds it, a swipe goes
				// to the video either side. It comes after the surface so it
				// takes the presses, and before the chrome so that keeps its
				// own. In picture in picture the system's own small window
				// takes the presses, and the stage stays out of its way.
				if !pip {
					a.mobileSwipeStage(c, func() {
						// A tap on a hidden page only brings the chrome back: the
						// press that finds the bar is not the press that holds the
						// video. While paused the chrome is up whatever the flag
						// says -- the bar never hides on a held video -- so such a
						// tap can only mean resume; raising chrome then would eat
						// it and leave the mark on the video dead.
						if playing && a.mobileRaiseChrome() {
							c.Invalidate()
							return
						}
						surf.toggle()
						c.Invalidate()
					})
				}
			}
			switch {
			case surf != nil:
			case loading:
				a.mobileLoading(c, "正在解析播放地址…")
			case errMsg != "":
				a.mobilePlayFailed(c, errMsg, altNext)
			default:
				a.mobileLoading(c, "正在打开…")
			}
			if showChrome {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(mobS(150)).
					Gradient(ui.RGBA(0, 0, 0, 0.55), ui.RGBA(0, 0, 0, 0), 180)
				ui.Row(c.Key("mob-play-top")).Absolute().Top(mobS(10)).Left(mobS(10)).Right(mobS(10)).
					Height(mobS(48)).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
					ui.Row(c.Key("mob-play-back")).Size(mobS(44), mobS(44)).Radius(mobS(mobRadControl)).
						Background(ui.RGBA(0, 0, 0, 0.4)).AlignItems(ui.Center).
						Justify(ui.Center).OnClick(func() {
						log.Printf("mobPlay back tap")
						a.mobilePlayClose()
					}).Children(func() {
						mobIconOver(c, iconBack, mobS(19), white)
					})
					ui.Column(c).Grow(1).Gap(mobS(3)).Children(func() {
						ui.Text(c, title).FontSize(mobS(14.5)).FontWeight(600).
							TextColor(white).MaxLines(1)
						// Where it is and how long it is are on the bar at the foot,
						// so the sub line keeps what the source said about it.
						if author != "" || sub != "" {
							ui.Row(c).Gap(mobS(7)).AlignItems(ui.Center).Children(func() {
								// Who posted it, over the video and under its
								// name: the same byline the native player
								// writes, and the way from a playing video to
								// everything its owner posted.
								if author != "" {
									who := ui.Row(c.Key("mob-play-who")).Gap(mobS(5)).
										AlignItems(ui.Center)
									if owner != nil {
										who = who.OnClick(owner)
									}
									who.Children(func() {
										ui.Box(c).Size(mobS(19), mobS(19)).Radius(mobS(mobRadBadge)).Clip().
											Background(ui.RGBA(255, 255, 255, 0.2)).Children(func() {
											mobileCover(c, avatar, a.mobileImages())
										})
										ui.Text(c, "@"+author).FontSize(mobS(11.5)).
											TextColor(mobRail).SingleLine()
									})
								}
								if sub != "" {
									ui.Text(c, sub).FontSize(mobS(11.5)).TextColor(mobDim).MaxLines(1)
								}
							})
						}
					})
					// 看完整: a drama playing out of the feed leaves it for its
					// own page, where any episode plays. 红果 is the only
					// source whose playback carries its series along.
					if series != nil {
						ui.Row(c.Key("mob-play-whole")).Height(mobS(30)).Radius(mobS(mobRadChip)).
							Background(ui.RGBA(255, 255, 255, 0.22)).Padding(0, mobS(12)).
							AlignItems(ui.Center).OnClick(func() {
							log.Printf("mobPlay watch whole: %s", series.ID)
							a.mobilePlayWatchWhole(*series)
						}).Children(func() {
							ui.Text(c, "看完整").FontSize(mobS(12)).FontWeight(600).TextColor(white)
						})
					}
					// The chrome over the video is the title and the way out. The
					// switches -- 选集, 横竖屏 -- are keys on the foot's line,
					// where a thumb already is; a top row put them out of reach
					// on the largest phone this runs on.
				})
			}
			// A held player shows where to start it again, and only then: the
			// surface's own word, read as the page is built, so a mark left on
			// a playing video (what a stale flag did) cannot happen.
			// With the chrome hidden, a hairline along the very bottom still
			// says how far in the video is (upstream #1124), so a long video
			// left playing does not go blind until the next tap.
			if !showChrome && !pip && !mobLock.on && surf != nil && dur > 0 {
				frac := float32(at.Seconds() / dur.Seconds())
				if frac < 0 {
					frac = 0
				} else if frac > 1 {
					frac = 1
				}
				still := func(x, y float32, r ui.Rect) bool { return false }
				ui.Box(c.Key("mob-play-peek")).Absolute().Left(0).Right(0).Bottom(0).Height(2).
					HitTest(still).Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(r, ui.RGBA(255, 255, 255, 0.16), 0)
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, ui.RGBA(255, 255, 255, 0.9), 0)
				})
			}
			if surf != nil && !surf.playing() && !loading && !mobLock.on && !pip {
				mobilePlayMark(c)
			}
			// The foot a phone's player keeps: where it is, where it goes, the
			// definition it plays in, and how fast. A surface that cannot seek
			// or change speed leaves those out rather than dead buttons.
			if surf != nil && showChrome {
				a.mobilePlayFoot(c, surf, at, dur)
			}
			if drawer && !pip && (len(episodes) > 0 || len(lines) > 1 || len(sites) > 1) {
				a.mobileEpisodeSheet(c, episodes, ep, lines, sites)
			}
			_ = url
		})
}

// mobLock is the player's screen lock: a hand holding the phone while it plays
// should not pause or leave the video by brushing the glass. Locked, the stage
// takes every touch and the controls are gone; a tap raises the unlock key and
// a word for a few seconds, and the key (or back) lets go.
type mobLockState struct {
	on     bool
	shown  bool      // the unlock key is up
	hintAt time.Time // when the key was last raised, on the window's clock
}

var mobLock mobLockState

// mobUnlockHint is how long the unlock key stays up after a tap on a locked
// player before the picture is clean again.
const mobUnlockHint = 3 * time.Second

// mobileLockLayer covers a locked stage. Every touch stays here; a tap is the
// one thing it takes -- it raises the unlock key, and a tap on the key unlocks.
func (a *app) mobileLockLayer(c *ui.Context, h float32) {
	now := c.Now()
	showKey := false
	if mobLock.shown {
		if age := now.Sub(mobLock.hintAt); age >= 0 && age < mobUnlockHint {
			showKey = true
			c.After(mobUnlockHint - age)
		} else {
			mobLock.shown = false
		}
	}
	cx, cy := mobContentW()/2, h-mobS(140)
	box := ui.Box(c.Key("mob-lock")).Absolute().Top(0).Left(0).Width(mobContentW()).Height(h).
		HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputPointerDown:
				mobTouch.x0, mobTouch.y0 = ev.X, ev.Y
			case ui.InputPointerUp:
				if ev.Canceled {
					return true
				}
				dx, dy := ev.X-mobTouch.x0, ev.Y-mobTouch.y0
				if dx > -mobS(16) && dx < mobS(16) && dy > -mobS(16) && dy < mobS(16) {
					if showKey && math.Hypot(float64(ev.X-cx), float64(ev.Y-cy)) <= float64(mobS(46)) {
						a.mobileUnlock()
					} else {
						mobLock.shown, mobLock.hintAt = true, ev.Time
					}
				}
			}
			return true
		})
	// A finger on the lock is a drag of its own, as on the stage: without this
	// the touch layer takes the press for a pan and lets it go.
	box.PressedPointer()
	if showKey {
		// The key and its word are the box's own children: over it as
		// siblings they would be the topmost hit and the box under them would
		// hear no press at all.
		box.Children(func() {
			ui.Column(c.Key("mob-lock-hint")).Absolute().Left(0).Width(mobContentW()).
				Top(cy - mobS(36)).AlignItems(ui.Center).Gap(mobS(10)).Children(func() {
				ui.Row(c).Size(mobS(72), mobS(72)).Radius(mobS(mobRadGroup)).
					Background(ui.RGBA(0, 0, 0, 0.55)).AlignItems(ui.Center).Justify(ui.Center).
					Children(func() {
						mobIconOver(c, iconUnlock, mobS(28), white)
					})
				ui.Text(c, "点击解锁").FontSize(mobS(mobTypeLabel)).FontWeight(600).
					TextColor(ui.RGBA(255, 255, 255, 0.92))
			})
		})
	}
}

// mobileUnlock lets a locked player go and raises its controls for a moment, as
// a tap on an unlocked video does.
func (a *app) mobileUnlock() {
	mobLock.on, mobLock.shown = false, false
	mobPlay.mu.Lock()
	mobPlay.chrome, mobPlay.chromeAt = true, time.Now()
	mobPlay.mu.Unlock()
}

// mobileSwipeStage is the grip over the video. It is three pages tall and rests
// on the middle one, which is the video and draws nothing: the pages either
// side are the feed's neighbours, their posters, so a finger sees what it is
// pulling in. Letting go on one opens it; a press that does not move is the
// play/pause switch.
//
// One input handler reads the whole stage rather than a Draggable and a pair
// of zones over it: a tap, a double tap, a hold, a drag up or down and a drag
// on either side all start the same way, and which one it is is decided by
// what the finger does next (#1070).
func (a *app) mobileSwipeStage(c *ui.Context, toggle func()) {
	h := mob.h
	if h <= 0 {
		h = mobS(mobMinBodyH)
	}
	if mobLock.on {
		a.mobileLockLayer(c, h)
		return
	}
	prev, hasPrev := a.mobileSwipeFace(-1)
	next, hasNext := a.mobileSwipeFace(1)
	// The words the ends say: a series' ends are its own first and last 集.
	mobPlay.mu.Lock()
	feed, hasEps := mobPlay.queue != nil, len(mobPlay.eps) > 0
	mobPlay.mu.Unlock()
	endPrev, endNext := "已经是第一个", "已经是最后一个"
	if !feed && hasEps {
		endPrev, endNext = "已经是第一集", "已经是最后一集"
	}
	// The pages follow the finger the gesture layer drags them by, not a
	// Draggable of their own: one layer reads the whole stage so a tap, a
	// double tap, a hold and a drag cannot fight over the same press.
	col := ui.Column(c.Key("mob-play-swipe")).Absolute().Top(0).Left(0).
		Width(mobContentW()).Height(3*h).Translate(0, mobSwipe.at.Y)
	// A drag too short to be a wish springs back to the video's page.
	if !mobTouch.down && mobSwipe.want == 0 && mobSwipe.at.Y != -h {
		if d := -h - mobSwipe.at.Y; d > -1 && d < 1 {
			mobSwipe.at.Y = -h
		} else {
			mobSwipe.at.Y += d * 0.35
			c.After(16 * time.Millisecond)
		}
	}
	col.Children(func() {
		a.mobileSwipePage(c, prev, hasPrev, h, endPrev)
		// The page playing: an empty box, so the surface under it shows.
		ui.Box(c).Width(mobContentW()).Height(h).Shrink(0)
		a.mobileSwipePage(c, next, hasNext, h, endNext)
	})
	// The sides' pill, the layer that reads every press on the stage, and what
	// the gestures leave over the picture.
	a.mobileSideIndicator(c, h)
	a.mobileStageGestures(c, h, toggle)
	a.mobileStageOverlay(c, h)
}

// mobTouch is the stage's one gesture reader. A press starts undecided; what
// it becomes -- a tap, a double tap, a hold at 2x, a drag of the pages or a
// drag of one side's brightness or volume -- is decided once the finger has
// moved past the slop or stayed long enough to be a hold.
type mobTouchState struct {
	down    bool
	mode    uint8 // 0 undecided, 1 pager, 2 side, 3 nothing
	x0, y0  float32
	at      time.Time // when the press began, on the window's clock
	clicks  int
	side    int
	holdAt  time.Time // when an unmoved press turns into a hold
	holdTry bool      // the hold was tried: a let-go is no tap
	holding bool      // the hold's speed is on
	boost   mobileSurface
	prev    float64 // the speed to hand back when the hold ends

	// The ripple a double tap leaves over the picture, and how far it went.
	rippleAt    time.Time
	rippleUntil time.Time
	rippleDelta int
	rippleX     float32
	rippleY     float32
}

var mobTouch mobTouchState

const (
	mobTouchSlop  = float32(10) // dp a press moves before it is a drag
	mobHoldDelay  = 500 * time.Millisecond
	mobBoostRate  = 2.0
	mobRippleLife = 650 * time.Millisecond
	mobSeekStep   = 10 // seconds a double tap jumps
	mobSidePill   = 900 * time.Millisecond
)

// mobileStageGestures puts the layer that reads the stage's presses over it and
// keeps the hold's clock. The layer is one element for the whole stage, so the
// tap, the hold and the drags cannot land on different elements and fight.
func (a *app) mobileStageGestures(c *ui.Context, h float32, toggle func()) {
	if mobTouch.down && mobTouch.mode == 0 && !mobTouch.holdTry {
		if now := c.Now(); now.Before(mobTouch.holdAt) {
			c.After(mobTouch.holdAt.Sub(now))
		} else {
			a.mobBoostStart()
		}
	}
	box := ui.Box(c.Key("mob-play-gestures")).Absolute().Top(0).Left(0).
		Width(mobContentW()).Height(h).HandleInput(a.mobileStageInput(h, toggle))
	// A press that follows the pointer is a drag of its own: without this a
	// finger that moves past the slop is taken for a pan and the press ends
	// before the stage hears the drag.
	box.PressedPointer()
}

// mobileStageInput reads every press on the stage. Returning true takes the
// press from everything under it, so the whole gesture is this one state
// machine's.
func (a *app) mobileStageInput(h float32, toggle func()) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			mobTouch.down = true
			mobTouch.mode = 0
			mobTouch.x0, mobTouch.y0 = ev.X, ev.Y
			mobTouch.at = ev.Time
			mobTouch.clicks = ev.Clicks
			mobTouch.side = 0
			mobTouch.holdAt = ev.Time.Add(mobHoldDelay)
			mobTouch.holdTry, mobTouch.holding = false, false
			return true
		case ui.InputPointerMove:
			if !mobTouch.down {
				return false
			}
			if mobTouch.holding {
				return true
			}
			dx, dy := ev.X-mobTouch.x0, ev.Y-mobTouch.y0
			if mobTouch.mode == 0 {
				slop := mobS(mobTouchSlop)
				adx, ady := math.Abs(float64(dx)), math.Abs(float64(dy))
				if adx < float64(slop) && ady < float64(slop) {
					return true
				}
				// The way the finger first goes says what the press is: a
				// vertical drag on a side is that side's brightness or volume,
				// one in the middle drags the pages, and a sideways one is
				// nothing rather than a page pulled the wrong way.
				switch {
				case ady < adx:
					mobTouch.mode = 3
				case mobTouch.x0 < mobContentW()/3:
					mobTouch.mode, mobTouch.side = 2, -1
				case mobTouch.x0 > 2*mobContentW()/3:
					mobTouch.mode, mobTouch.side = 2, 1
				default:
					mobTouch.mode = 1
				}
				if mobTouch.mode == 2 {
					a.mobSideBegin(mobTouch.side, ev.Time)
				}
			}
			switch mobTouch.mode {
			case 1:
				y := -h + dy
				if y > 0 {
					y = 0
				}
				if y < -2*h {
					y = -2 * h
				}
				mobSwipe.at.Y = y
			case 2:
				a.mobSideDrag(mobTouch.side, -dy, h)
			}
			return true
		case ui.InputPointerUp:
			if !mobTouch.down {
				return false
			}
			mobTouch.down = false
			mode := mobTouch.mode
			mobTouch.mode = 0
			if mobTouch.holding {
				a.mobBoostStop()
			}
			switch {
			case ev.Canceled:
				if mode == 2 {
					a.mobSideEnd(mobTouch.side, ev.Time)
				}
			case mode == 0:
				if mobTouch.holdTry {
					break // a hold is its own gesture; letting go only ends it
				}
				if mobTouch.clicks >= 2 {
					a.mobDoubleTap(mobTouch.x0, ev.Time)
				} else {
					toggle()
				}
			case mode == 1:
				// A tenth of a page is a wish; anything less springs back.
				if d := mobileSwipeStep(mobSwipe.at.Y, h); d != 0 {
					if off := mobSwipe.at.Y + h; off <= -h/10 || off >= h/10 {
						mobSwipe.want = d
					}
				}
				mobSwipe.at.Y = -h
			case mode == 2:
				a.mobSideEnd(mobTouch.side, ev.Time)
			}
			return true
		}
		return false
	}
}

// mobileStageOverlay draws what the gestures say over the picture: the hold's
// 2x badge, and the ripple and the seconds a double tap jumps by.
func (a *app) mobileStageOverlay(c *ui.Context, h float32) {
	// Every element of it is PassThrough: over the stage, an element that
	// took the pointer would be the topmost hit and the stage under it would
	// hear no press while the badge or the ripple was up.
	if mobTouch.holding {
		ui.Column(c.Key("mob-boost")).Absolute().Top(mobS(64)).Left(0).Width(mobContentW()).
			AlignItems(ui.Center).PassThrough().Children(func() {
			ui.Row(c).Radius(mobS(mobRadChip)).Padding(mobS(7), mobS(14)).Gap(mobS(6)).
				Background(ui.RGBA(0, 0, 0, 0.55)).AlignItems(ui.Center).PassThrough().Children(func() {
				ui.Text(c, "2×").FontSize(mobS(15)).FontWeight(700).TextColor(pal.accent).PassThrough()
				ui.Text(c, "倍速播放中").FontSize(mobS(13)).TextColor(white).PassThrough()
			})
		})
	}
	if mobTouch.rippleUntil.IsZero() {
		return
	}
	now := c.Now()
	if !now.Before(mobTouch.rippleUntil) {
		mobTouch.rippleAt, mobTouch.rippleUntil = time.Time{}, time.Time{}
		return
	}
	f := float32(now.Sub(mobTouch.rippleAt)) / float32(mobRippleLife)
	if f < 0 {
		f = 0
	} else if f > 1 {
		f = 1
	}
	c.After(mobTouch.rippleUntil.Sub(now))
	const maxR = float32(96) // dp
	ui.Box(c.Key("mob-ripple")).Absolute().
		Left(mobTouch.rippleX-mobS(maxR)).Top(mobTouch.rippleY-mobS(maxR)).
		Size(2*mobS(maxR), 2*mobS(maxR)).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			rad := mobS(18) + (mobS(maxR)-mobS(18))*f
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			// A rounded square spreading out, not a disc: the phone's shapes
			// are all rounded rectangles.
			box := ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}
			corner := rad * 0.3
			alpha := 1 - f
			p.Fill(box, ui.RGBA(255, 255, 255, 0.12*alpha), corner)
			p.Stroke(box, ui.RGBA(255, 255, 255, 0.40*alpha), corner, mobS(2))
		})
	label := fmt.Sprintf("快进 %d 秒", mobTouch.rippleDelta)
	if mobTouch.rippleDelta < 0 {
		label = fmt.Sprintf("后退 %d 秒", -mobTouch.rippleDelta)
	}
	ui.Column(c.Key("mob-ripple-word")).Absolute().Left(mobTouch.rippleX - mobS(80)).
		Top(mobTouch.rippleY + mobS(38)).Width(mobS(160)).AlignItems(ui.Center).
		PassThrough().Children(func() {
		ui.Row(c).Radius(mobS(mobRadChip)).Padding(mobS(4), mobS(10)).
			Background(ui.RGBA(0, 0, 0, 0.55)).PassThrough().Children(func() {
			ui.Text(c, label).FontSize(mobS(12.5)).TextColor(white).PassThrough()
		})
	})
}

// mobDoubleTap jumps a step either way, the way the native players take a
// double tap: the right half goes on, the left goes back, and the jump leaves
// a ripple where the finger was. The first tap of the pair has already paused
// the video (or raised the chrome); the pause is taken back here so a double
// tap never leaves a playing video stopped.
func (a *app) mobDoubleTap(x float32, at time.Time) {
	delta := -mobSeekStep
	if x > mobContentW()/2 {
		delta = mobSeekStep
	}
	mobTouch.rippleAt, mobTouch.rippleUntil = at, at.Add(mobRippleLife)
	mobTouch.rippleX, mobTouch.rippleY = x, mobTouch.y0
	mobTouch.rippleDelta = delta
	surf := mobPlaySurfaceNow()
	if surf == nil {
		return
	}
	if !surf.playing() {
		surf.toggle()
	}
	seeker, ok := surf.(interface{ seek(time.Duration) })
	if !ok {
		return
	}
	pos, dur := surf.position()
	if dur <= 0 {
		return
	}
	to := pos + time.Duration(delta)*time.Second
	if to < 0 {
		to = 0
	} else if to > dur {
		to = dur
	}
	seeker.seek(to)
}

// mobBoostStart is the hold: while the finger stays on the picture the video
// plays at 2x, and letting go puts back the speed it was at. A live stream and
// a surface that cannot change speed leave the hold with nothing to do.
func (a *app) mobBoostStart() {
	mobTouch.holdTry = true
	if mobPlayIsLive() {
		return
	}
	surf := mobPlaySurfaceNow()
	r, ok := surf.(interface{ setRate(float64) })
	if surf == nil || !ok {
		return
	}
	mobPlay.mu.Lock()
	prev := mobPlay.rate
	mobPlay.mu.Unlock()
	if prev <= 0 {
		prev = 1
	}
	mobTouch.boost, mobTouch.prev = surf, prev
	mobTouch.holding = true
	r.setRate(mobBoostRate)
}

// mobBoostStop hands the surface back the speed it played at before the hold.
func (a *app) mobBoostStop() {
	if !mobTouch.holding {
		return
	}
	if r, ok := mobTouch.boost.(interface{ setRate(float64) }); ok {
		r.setRate(mobTouch.prev)
	}
	mobTouch.holding, mobTouch.boost, mobTouch.prev = false, nil, 0
}

// mobPlaySurfaceNow is the surface playing now, read under the lock the player
// keeps it behind.
func mobPlaySurfaceNow() mobileSurface {
	mobPlay.mu.Lock()
	defer mobPlay.mu.Unlock()
	return mobPlay.surface
}

// mobPlayIsLive says whether the player is on a live room, whose speed means
// nothing.
func mobPlayIsLive() bool {
	mobPlay.mu.Lock()
	defer mobPlay.mu.Unlock()
	return strings.Contains(mobPlay.sub, "直播")
}

// mobSideState is the side gestures' state: the values as they now stand, the
// drag in hand, and when the indicator last moved. Each drag's start asks the
// phone again -- a player that left gave the system its brightness back, and
// volume moves by the side buttons too -- but the cache is kept in step with
// every value sent, so a drag starts from where the last one left off rather
// than from whatever the phone said before it.
type mobSideState struct {
	bright   float64 // the screen's brightness, 0..1, as it now stands
	appliedB float64 // the brightness last asked of the phone
	live     float64 // the brightness the drag in hand is on now
	vol      int     // the media volume, as it now stands
	volMax   int     // how far it goes
	appliedV int     // the volume last asked of the phone
	liveV    int     // the volume the drag in hand is on now
	read     bool    // the phone has answered once
	baseB    float64 // the brightness the drag in hand started from
	baseV    int     // the volume it started from
	fresh    bool    // the drag in hand has not taken its base yet
	moved    bool    // the drag in hand has already moved the value
	off      float64 // how far the finger has travelled, in page heights (negative down)
	held     int     // the side held: 0 none, -1 left, +1 right
	showSide int     // the side the pill belongs to, which outlives the drag
	showAt   time.Time
}

// fresh starts true so even the very first drag takes a base instead of
// computing from the zero values.
var mobSide = mobSideState{fresh: true}

// mobSideBegin takes a side's drag in hand: the base it moves from is read
// from the phone once, and the pill is the side's until it has been let go.
func (a *app) mobSideBegin(side int, at time.Time) {
	mobSide.held, mobSide.showSide, mobSide.showAt = side, side, at
	if mobSide.fresh {
		mobSide.fresh, mobSide.moved, mobSide.off = false, false, 0
		mobSide.baseB, mobSide.baseV = mobSide.bright, mobSide.vol
		mobSide.live, mobSide.liveV = mobSide.bright, mobSide.vol
		// Ask the phone on every drag's start: the cached values go stale
		// whenever anything outside this drag moved them -- the player's own
		// Restore on close, the side buttons, another app. The answer lands a
		// frame or two in: a drag that has not moved yet takes it as its base,
		// one already in hand is re-based under the finger's travel
		// (screenRead), so a late answer never makes the value jump.
		a.screenRead()
	}
}

// mobSideDrag moves a side's value by how far the finger went up, a page's
// height at a time -- brightness on the left, media volume on the right. The
// phone is asked only when the value has moved a step of its own, so a drag
// costs a handful of round trips, not one a frame.
func (a *app) mobSideDrag(side int, up, h float32) {
	if !mobSide.read || h <= 0 {
		return
	}
	mobSide.moved = true
	mobSide.off = float64(up) / float64(h)
	if side < 0 {
		// The bottom is 0, not 1%: dragging to the end of the side puts the
		// screen at its darkest, and the pill says 0%. The endpoints are
		// always sent even when the step to reach them is under the 2% one,
		// or the drag would stall at 1% and never arrive.
		v := min(max(mobSide.baseB+mobSide.off, 0), 1)
		// The cache follows the drag: the next drag starts from here, not
		// from the value the phone held when this one began.
		mobSide.live, mobSide.bright = v, v
		d := v - mobSide.appliedB
		if d >= 0.02 || d <= -0.02 || (v == 0 && mobSide.appliedB != 0) || (v == 1 && mobSide.appliedB != 1) {
			mobSide.appliedB = v
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = screen.SetBrightness(ctx, v)
			}()
		}
		return
	}
	mx := mobSide.volMax
	if mx <= 0 {
		mx = 15
	}
	v := min(max(int(math.Round(float64(mobSide.baseV)+mobSide.off*float64(mx))), 0), mx)
	mobSide.liveV, mobSide.vol = v, v
	if v != mobSide.appliedV {
		mobSide.appliedV = v
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = screen.SetVolume(ctx, v)
		}()
	}
}

// mobSideEnd lets a side's drag go: the pill stays a moment longer so a drag
// that ends still says where it left the value.
func (a *app) mobSideEnd(side int, at time.Time) {
	if mobSide.held == side {
		mobSide.held = 0
		mobSide.fresh = true
		// The drag stops at the value the pill showed, which may be a step
		// under the 2% one that sends: hand the phone that last value too, so
		// it and the cache agree with where this drag left off.
		if side < 0 && mobSide.live != mobSide.appliedB {
			v := mobSide.live
			mobSide.appliedB = v
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = screen.SetBrightness(ctx, v)
			}()
		}
		if side > 0 && mobSide.liveV != mobSide.appliedV {
			v := mobSide.liveV
			mobSide.appliedV = v
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = screen.SetVolume(ctx, v)
			}()
		}
	}
	mobSide.showSide, mobSide.showAt = side, at
}

// mobileSideIndicator is the pill a side's drag shows while the finger is down
// and a moment after it lifted.
func (a *app) mobileSideIndicator(c *ui.Context, h float32) {
	side := mobSide.held
	if side == 0 {
		if mobSide.showSide == 0 {
			return
		}
		if age := c.Now().Sub(mobSide.showAt); age >= 0 && age < mobSidePill {
			side = mobSide.showSide
			c.After(mobSidePill - age)
		} else {
			return
		}
	}
	left := float32(0)
	if side > 0 {
		left = 2 * (mobContentW() / 3)
	}
	label := ""
	if side < 0 {
		label = fmt.Sprintf("亮度 %d%%", int(math.Round(mobSide.live*100)))
	} else {
		mx := mobSide.volMax
		if mx <= 0 {
			mx = 15
		}
		label = fmt.Sprintf("音量 %d/%d", mobSide.liveV, mx)
	}
	ui.Column(c.Key("mob-side-ind")).Absolute().Left(left).Width(mobContentW() / 3).
		Top(h/2 - mobS(60)).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Radius(mobS(mobRadChip)).Padding(mobS(6), mobS(12)).
			Background(ui.RGBA(0, 0, 0, 0.6)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(mobS(13)).TextColor(white)
		})
	})
}

// screenRead asks the phone what its brightness and volume are, once, so the
// first drag starts from where the phone actually is rather than from a guess.
func (a *app) screenRead() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		b, errB := screen.Brightness(ctx)
		v, errV := screen.Volume(ctx)
		a.post(func() {
			// A drag already in hand has moved from the cached value: the
			// phone's answer is where that value stood when the drag began, so
			// the base goes under the finger's travel rather than on top of it
			// and the pill does not jump. A drag that has not moved yet simply
			// takes the answer as its base.
			if errB == nil && b.Value >= 0 {
				if mobSide.held != 0 && mobSide.moved {
					mobSide.baseB = min(max(b.Value-mobSide.off, 0), 1)
					mobSide.live, mobSide.appliedB = b.Value, b.Value
				} else {
					mobSide.live, mobSide.appliedB, mobSide.baseB = b.Value, b.Value, b.Value
				}
				mobSide.bright = b.Value
			}
			if errV == nil && v.Max > 0 {
				mobSide.volMax = v.Max
				if mobSide.held != 0 && mobSide.moved {
					mobSide.baseV = v.Value - int(math.Round(mobSide.off*float64(v.Max)))
					mobSide.liveV, mobSide.appliedV = v.Value, v.Value
				} else {
					mobSide.liveV, mobSide.appliedV, mobSide.baseV = v.Value, v.Value, v.Value
				}
				mobSide.vol = v.Value
			}
			mobSide.read = errB == nil || errV == nil
			a.redraw()
		})
	}()
}

// mobileSwipeStep is the video a pager offset asks for at a page height: +1 for
// the one further on, -1 for the one before, and 0 while it rests on the video
// playing.
func mobileSwipeStep(at, h float32) int {
	switch {
	case h <= 0:
		return 0
	case at < -h:
		return 1
	case at > -h:
		return -1
	}
	return 0
}

// mobileSwipePage is one of the pages either side of the video: the
// neighbour's cover -- a feed's own poster, a series' cover with the episode's
// name on it -- or the end of the walk saying so rather than a black screen.
func (a *app) mobileSwipePage(c *ui.Context, f mobSwipeFace, ok bool, h float32, end string) {
	ui.Box(c).Width(mobContentW()).Height(h).Shrink(0).Clip().Background(mobInk).
		Children(func() {
			if !ok {
				ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).
					Children(func() {
						ui.Text(c, end).FontSize(mobS(13)).TextColor(mobDim)
					})
				return
			}
			mobileCoverArt(c, f.cover, f.tag, a.mobileImages(), mobS(56))
			if f.tag != "" {
				ui.Column(c).Absolute().Left(0).Right(0).Bottom(mobS(72)).
					AlignItems(ui.Center).Children(func() {
					ui.Text(c, f.tag).FontSize(mobS(14)).FontWeight(600).TextColor(white)
				})
			}
		})
}

// mobilePlayFoot is the foot every phone's player keeps: the second it is at on
// one line, and on the next the keys that move it -- 播放 or 暂停, the episode
// either side, the definition, the speed, 选集, and which way up the picture
// goes. The bar owns the second it shows while a finger is on it, so the
// player's clock does not drag it back.
func (a *app) mobilePlayFoot(c *ui.Context, surf mobileSurface, at, dur time.Duration) {
	seeker, canSeek := surf.(interface{ seek(time.Duration) })
	rater, canRate := surf.(interface{ setRate(float64) })

	total := dur.Seconds()
	if !canSeek {
		total = 0
	}
	mobPlay.mu.Lock()
	v := mobPlay.scrub
	held := !mobPlay.scrubAt.IsZero() && time.Since(mobPlay.scrubAt) < 800*time.Millisecond
	quals, quality, qualOpen := mobPlay.qualities, mobPlay.quality, mobPlay.qualOpen
	rate, rateOpen := mobPlay.rate, mobPlay.rateOpen
	eps, epIdx, linesRef := len(mobPlay.eps), mobPlay.ep, len(mobPlay.lines)
	mobPlay.mu.Unlock()
	if rate <= 0 {
		rate = 1
	}
	if total > 0 && !held {
		v = at.Seconds()
		if v > total {
			v = total
		}
		if v < 0 {
			v = 0
		}
		mobPlay.mu.Lock()
		mobPlay.scrub = v
		mobPlay.mu.Unlock()
	}

	// Above the system's own bottom bar, and off the edge where its swipe-up
	// lives: a drag on the bar is a seek, not a trip home.
	_, _, inset, _ := c.SafeArea()
	foot := 14 + inset

	// Two lines, as the desktop keeps them: where it is on one, and the keys
	// that move it on the other. One line could hold either the bar or the
	// keys on a phone's width, not both, and the keys are the ones a thumb
	// reaches for -- play, the episode either side, then what it plays at and
	// where it goes next.
	//
	// The bar is a hairline at rest and grows under a finger, with the clock
	// pill above it saying where the finger is taking it (upstream #1124).
	scrubbing, scrubTarget := false, 0.0
	ui.Column(c.Key("mob-play-foot")).Absolute().Left(mobS(14)).Right(mobS(14)).
		Bottom(foot).Gap(mobS(2)).Children(func() {
		ui.Row(c.Key("mob-play-progress")).Height(mobS(32)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			if total > 0 {
				ui.Text(c, mobileClock(time.Duration(v*float64(time.Second)))).
					FontSize(mobS(mobTypeBadge)).TextColor(white)
				vv := v
				dragging := false
				bar := ui.SliderBase(c, &vv, 0, total).Height(mobS(32)).Grow(1).PaddingX(10).
					Draw(func(p *ui.Painter, r ui.Rect) {
						pad := mobS(10)
						x0, w := r.X+pad, r.W-2*pad
						h := mobS(2)
						if dragging {
							h = mobS(4)
						}
						y := r.Y + r.H/2 - h/2
						// Square ends and a square thumb with rounded corners: the
						// phone's shapes are all rounded rectangles, no capsules
						// or circles.
						corner := mobS(1)
						p.Fill(ui.Rect{X: x0, Y: y, W: w, H: h}, ui.RGBA(255, 255, 255, 0.28), corner)
						if vv > 0 {
							pw := w * float32(vv/total)
							p.Fill(ui.Rect{X: x0, Y: y, W: pw, H: h}, pal.accent, corner)
							if dragging {
								side := mobS(12)
								p.Fill(ui.Rect{X: x0 + pw - side/2, Y: r.Y + r.H/2 - side/2, W: side, H: side},
									white, mobS(mobRadBadge/2))
							}
						}
					})
				dragging = bar.Pressed()
				if dragging {
					scrubbing, scrubTarget = true, vv
				}
				if bar.Changed() {
					now := time.Now()
					mobPlay.mu.Lock()
					mobPlay.scrub, mobPlay.scrubAt = vv, now
					// The bar follows the finger on every frame; the player is asked
					// to jump a few times during the drag and once more as it ends.
					ask := now.Sub(mobPlay.seekAt) >= 250*time.Millisecond
					if ask {
						mobPlay.seekAt = now
					}
					if !bar.Pressed() { // let go on this frame: land it here
						ask, mobPlay.seekPend = true, false
					} else if ask {
						mobPlay.seekPend = true
					}
					mobPlay.mu.Unlock()
					if ask {
						log.Printf("mobPlay seek: %.1fs of %.0fs", vv, total)
						seeker.seek(time.Duration(vv * float64(time.Second)))
					}
					c.Invalidate()
				} else if land, ok := mobileSeekLanded(bar); ok {
					log.Printf("mobPlay seek: %.1fs of %.0fs", land, total)
					seeker.seek(time.Duration(land * float64(time.Second)))
					c.Invalidate()
				}
				ui.Text(c, mobileClock(dur)).FontSize(mobS(mobTypeBadge)).TextColor(mobDim)
			}
		})

		// The keys, left to right as the desktop's bar reads: 播放 or 暂停, the
		// episode either side of it, then the switches, and 横竖屏 last where a
		// desktop keeps 全屏. 连播 has no key: an episode that ends goes on to
		// the next unless there is none, which is the whole of what it did.
		ui.Row(c.Key("mob-play-keys")).Height(mobS(44)).AlignItems(ui.Center).
			Children(func() {
				playing := surf.playing()
				mobileKeyMark(c, "mob-play-toggle", onOff(playing, iconPause, iconPlay), 20,
					onOff(playing, "暂停", "播放"), false, func() {
						surf.toggle()
						c.Invalidate()
					})
				mobileKeyMark(c, "mob-play-prev", iconBack, 19, "上一集", epIdx <= 0, func() {
					a.mobilePlayEpStep(-1)
				})
				mobileKeyMark(c, "mob-play-next", iconNext, 19, "下一集", epIdx+1 >= eps, func() {
					a.mobilePlayEpStep(1)
				})
				ui.Box(c).Grow(1)
				// The definition, when the source offers more than one: a
				// phone's own app switches gear in the middle of a video, so
				// this one does too.
				if len(quals) > 0 {
					label := quality
					if label == "" {
						label = "清晰度"
					}
					mobileKeyWord(c, "mob-play-qual", label, func() {
						mobPlay.mu.Lock()
						mobPlay.qualOpen = !mobPlay.qualOpen
						mobPlay.rateOpen = false
						now := mobPlay.qualOpen
						mobPlay.mu.Unlock()
						log.Printf("mobPlay quality tap: open=%v quals=%v", now, quals)
						c.Invalidate()
					})
				}
				if canRate {
					mobileKeyWord(c, "mob-play-rate", mobileRateLabel(rate), func() {
						mobPlay.mu.Lock()
						mobPlay.rateOpen = !mobPlay.rateOpen
						mobPlay.qualOpen = false
						now := mobPlay.rateOpen
						mobPlay.mu.Unlock()
						log.Printf("mobPlay rate tap: open=%v", now)
						c.Invalidate()
					})
				}
				if eps > 1 || linesRef > 1 {
					// The panel holds whichever lists this title has: the
					// routes it is offered on, and its episodes.
					word := "选集"
					if eps <= 1 {
						word = "播放源"
					}
					mobileKeyWord(c, "mob-play-list", word, func() {
						mobPlay.mu.Lock()
						mobPlay.drawer = !mobPlay.drawer
						if mobPlay.drawer {
							// The panel opens on the episode playing, not on
							// whichever range was left open last time.
							mobPlay.epGroup = mobPlay.ep / hgEpisodeGroupSize
						}
						mobPlay.mu.Unlock()
						c.Invalidate()
					})
				}
				// A tablet has no switch to offer: its screen turns with the
				// hand, and the landscape layout follows the window by itself.
				if !mob.tablet {
					mobileKeyMark(c, "mob-play-land", iconRotate, 22,
						onOff(mob.land, "竖屏播放", "横屏播放"), false, func() {
							log.Printf("mobPlay landscape tap: on=%v", !mob.land)
							mobileSetLandscape(!mob.land)
							c.Invalidate()
						})
				}
				// 锁屏 last, where a thumb reaching across the bar finds it:
				// it puts every control and every gesture away, so a hand
				// holding the phone cannot pause or leave the video.
				mobileKeyMark(c, "mob-play-lock", iconLock, 18, "锁屏", false, func() {
					mobPlay.mu.Lock()
					mobPlay.drawer, mobPlay.rateOpen, mobPlay.qualOpen = false, false, false
					mobPlay.mu.Unlock()
					mobLock.on, mobLock.shown = true, false
					log.Printf("mobPlay lock: on")
					c.Invalidate()
				})
			})
	})

	// The scrub pill: where the finger on the bar is taking the video, the
	// whole length and how far from where it was (upstream's ScrubClockPill).
	if scrubbing && total > 0 {
		delta := int(math.Round(scrubTarget - at.Seconds()))
		sign := "+"
		if delta < 0 {
			sign = "-"
			delta = -delta
		}
		text := mobileClock(time.Duration(scrubTarget*float64(time.Second))) + " / " +
			mobileClock(dur) + " " + sign + strconv.Itoa(delta) + "s"
		still := func(x, y float32, r ui.Rect) bool { return false }
		ui.Column(c.Key("mob-play-scrub-pill")).Absolute().Left(0).Right(0).
			Bottom(foot + 82).AlignItems(ui.Center).HitTest(still).Children(func() {
			ui.Row(c).Padding(mobS(7), mobS(14)).Radius(mobS(mobRadGroup)).
				Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
				ui.Text(c, text).FontSize(mobS(mobTypeLabel)).FontWeight(600).
					TextColor(white).SingleLine()
			})
		})
	}

	// The sheets open upwards from the keys, one at a time, in the same panel
	// the desktop player opens its menus in, and over the key that opened them
	// rather than over the row's right edge: a panel of the menu's width hung
	// off that edge would sit over 选集 and 横竖屏 instead of over its own key.
	top := foot + 84
	landW := float32(40) // the marks are a thumb's width square
	listW, rateW := float32(0), float32(0)
	if eps > 1 || linesRef > 1 {
		listW = mobKeyWordW(c, onOff(eps <= 1, "播放源", "选集"))
	}
	if canRate {
		rateW = mobKeyWordW(c, mobileRateLabel(rate))
	}
	lockW := float32(40) // the lock key sits at the far right of the row
	rateRight := lockW + landW + listW
	qualRight := rateRight + rateW
	if qualOpen && len(quals) > 0 {
		mobileFootMenu(c, "mob-play-quals", top, qualRight, mobileMenuWidth(c, quals), func() {
			for _, q := range quals {
				q := q
				mobileFootChoice(c, "mob-qual-"+q, q, q == quality, func() {
					mobPlay.mu.Lock()
					mobPlay.qualOpen = false
					mobPlay.mu.Unlock()
					log.Printf("mobPlay quality pick: %s", q)
					c.Invalidate()
					a.mobilePlayQuality(q)
				})
			}
		})
	}
	if rateOpen && canRate {
		rates := make([]string, len(mobileRates))
		for i, r := range mobileRates {
			rates[i] = mobileRateLabel(r)
		}
		mobileFootMenu(c, "mob-play-rates", top, rateRight, mobileMenuWidth(c, rates), func() {
			for _, r := range mobileRates {
				r := r
				mobileFootChoice(c, "mob-rate-"+mobileRateLabel(r), mobileRateLabel(r),
					mobileRateLabel(r) == mobileRateLabel(rate), func() {
						mobPlay.mu.Lock()
						mobPlay.rate, mobPlay.rateOpen = r, false
						mobPlay.mu.Unlock()
						log.Printf("mobPlay rate set: %s", mobileRateLabel(r))
						// 选过的倍速也存进设置：桌面端和中途重开 App 都照它。
						a.setSpeed(a.mode, r)
						rater.setRate(r)
						c.Invalidate()
					})
			}
		})
	}
}

// mobileKeyMark is one mark on the foot's key line: 播放/暂停 and the two
// episode arrows. A square of a thumb's width, drawn at the size the mark
// wants, and faded rather than dropped when there is nowhere to go -- a key
// that vanishes moves its neighbours under a finger already on the way.
func mobileKeyMark(c *ui.Context, key string, mark *ui.SVG, size float32, label string, dim bool, tap func()) {
	fg := white
	if dim {
		fg = ui.RGBA(255, 255, 255, 0.28)
	}
	row := ui.Row(c.Key(key)).Size(mobS(40), mobS(44)).
		AlignItems(ui.Center).Justify(ui.Center).Label(label)
	if !dim {
		row.OnClick(tap)
	}
	row.Children(func() {
		mobIconOver(c, mark, mobS(size), fg)
	})
}

// mobileKeyWord is the same key spelled out, which is what 清晰度, 倍速,
// 选集 and 播放源 are: a phone has no room for a mark and a word for each.
func mobileKeyWord(c *ui.Context, key, word string, tap func()) {
	ui.Row(c.Key(key)).Height(mobS(44)).Padding(0, mobS(7)).
		AlignItems(ui.Center).Justify(ui.Center).OnClick(tap).Children(func() {
		ui.Text(c, word).FontSize(mobS(11.5)).TextColor(white).SingleLine()
	})
}

// mobKeyWordW is how wide that key is when it does not stretch, which is what
// the menus need to find the key that opened them.
func mobKeyWordW(c *ui.Context, word string) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: word, Size: mobS(11.5), Weight: 500})
	return w + 2*mobS(7)
}

// mobilePlayEpStep plays the episode before or after the one in hand, which is
// what the two arrows beside 播放 are for and what a swipe on a series asks
// for: the feed's pager walks a feed's videos, and a series' pager walks the
// episodes it belongs to.
func (a *app) mobilePlayEpStep(delta int) {
	mobPlay.mu.Lock()
	i := mobPlay.ep + delta
	if !mobPlay.open || i < 0 || i >= len(mobPlay.eps) {
		mobPlay.mu.Unlock()
		return
	}
	play := mobPlay.eps[i].play
	mobPlay.mu.Unlock()
	log.Printf("mobPlay episode step: %+d to %d", delta, i)
	if play != nil {
		play()
	}
}

// The foot's menus are the desktop player's bar menus, as they look there: a
// fixed-width column, its rows all the same height and its labels centred, so
// 清晰度 and 倍速 read the same on a phone as on the desktop. Sizes come from
// that menu (width 84 at the least, rows 30, radius 10 and 7, type 13) rather
// than being chosen again here.
const (
	mobileMenuW = 84 // the panel's narrowest, for rows that fit it
	mobileMenuH = 30 // a row's height
	mobileMenuP = 5  // the panel's padding, and so the gap to its edge
)

// mobileMenuPlate is that menu's plate, and the plate every list opened from
// the player's bar is drawn on: 选集 is the same menu as 倍速, with more rows.
var mobileMenuPlate = ui.Hex("#2b2b2e")

// mobileMenuWidth is how wide a panel has to be to hold its rows whole: the
// widest word plus the row's own padding and the panel's. A source names its
// definitions things like 1080p 高码率, which a fixed 84 cut down to "108…" --
// the row is the word, so the panel is measured from the rows rather than from
// the menu's old width, and only falls back to it when every row is short. It
// never takes more than half the screen, and a word still too long for that is
// left to the row's own ellipsis rather than pushing the panel off the edge.
func mobileMenuWidth(c *ui.Context, labels []string) float32 {
	w := mobS(mobileMenuW)
	for _, l := range labels {
		tw, _ := c.MeasureText(0, ui.Span{Text: l, Size: mobS(13), Weight: 500})
		w = max(w, tw+2*mobS(10)+2*mobS(mobileMenuP))
	}
	return min(w, mobContentW()/2)
}

// mobileFootMenu is the panel: a dark plate that rises over the picture.
func mobileFootMenu(c *ui.Context, key string, bottom, right, width float32, items func()) {
	ui.Column(c.Key(key)).Absolute().Right(mobS(14)+right).
		Bottom(bottom).
		Width(max(width, mobS(mobileMenuW))).
		Padding(mobileMenuP).Gap(1).Radius(mobS(10)).
		Background(mobileMenuPlate).
		Border(0.5, ui.RGBA(255, 255, 255, 0.14)).
		Children(items)
}

// mobileFootChoice is one row of it: the label centred, the one in force in
// the accent and a shade heavier, as the desktop marks its own.
func mobileFootChoice(c *ui.Context, key, label string, on bool, pick func()) {
	mobileMenuRow(c, key, label, on).OnClick(pick)
}

// mobileMenuRow is the shape a row of those menus has, and the shape every
// list the player opens uses: the menu's plate and radius, its height, and its
// word centred at the same type -- marked the same way too, the one in force
// in the accent and a shade heavier.
func mobileMenuRow(c *ui.Context, key, label string, on bool) ui.Element {
	row := ui.Row(c.Key(key)).Height(mobileMenuH).Padding(0, 10).Radius(mobS(7)).
		AlignItems(ui.Center).Justify(ui.Center).Background(mobileMenuPlate)
	if row.Pressed() {
		row.Background(ui.RGBA(255, 255, 255, 0.08))
	}
	return row.Children(func() {
		ui.Text(c, label).FontSize(mobS(13)).FontWeight(onOff(on, 700, 500)).
			TextColor(onOff(on, pal.accent, white)).SingleLine()
	})
}

// mobileMenuChip is a row of a panel's chip line -- 第几季, a range of episodes
// -- at the measure of the menu's own rows: same plate, same height, same
// radius, same type. dim is one that is drawn and cannot be picked, which a
// season that has not started needs to say rather than looking dead by accident.
func mobileMenuChip(c *ui.Context, key, label string, on, dim bool, tap func()) {
	bg, fg := mobileMenuPlate, white
	if dim {
		bg, fg = ui.Transparent, mobDim
	}
	row := ui.Row(c.Key(key)).Height(mobileMenuH).Padding(0, mobS(10)).Radius(mobS(7)).
		AlignItems(ui.Center).Justify(ui.Center).Background(bg)
	if row.Pressed() {
		row.Background(ui.RGBA(255, 255, 255, 0.08))
	}
	row.OnClick(tap).Children(func() {
		ui.Text(c, label).FontSize(mobS(13)).FontWeight(onOff(on && !dim, 700, 500)).
			TextColor(onOff(on && !dim, pal.accent, fg)).SingleLine()
	})
}

// mobileEpGrid is 选集 as a grid of cells. A cell is as wide as its own word
// between the bounds of mobCellBounds, so a three-digit episode gets the room it
// needs while one-digit ones stay keys rather than being padded out to a share
// of the row -- which on a tablet meant three enormous boxes across the panel.
// Each cell is a row of the 倍速 menu -- same plate, same height, same radius,
// same centred type -- since both are lists the player's own bar opens. inner is
// the measure the lines wrap inside.
//
// The block is centred in that measure and the lines inside it start at the same
// left edge. Centring each line instead would step a short last line in under
// the full ones -- thirty episodes came out as five rows of five and a sixth of
// two, centred, which reads as a pyramid rather than as a keypad. The slack
// belongs on both sides of the block, not inside it.
func mobileEpGrid(c *ui.Context, key string, eps []mobEpRef, cur int, inner float32, tap func(int)) {
	gap := mobS(8)
	lo, hi := mobCellBounds(inner)
	labels, widths, lines, block := mobCellLines(c, eps, lo, hi, gap, inner)
	ui.Row(c.Key(key)).Width(inner).Justify(ui.Center).Children(func() {
		ui.Column(c.Key(key + "-block")).Width(block).Gap(gap).Children(func() {
			for li := range lines {
				li := li
				ui.Row(c.Key(key + "-line-" + strconv.Itoa(li))).Gap(gap).Children(func() {
					for _, idx := range lines[li] {
						idx := idx
						on := idx == cur
						cell := mobileMenuRow(c, key+"-"+strconv.Itoa(idx), labels[idx], on).
							Width(widths[idx])
						cell.OnClick(func() { tap(idx) })
					}
				})
			}
		})
	})
}

// mobileEpPanel is the measure of the 选集 panel a landscape player opens: four
// lanes as wide as a comfortable key, and the panel that holds them and its
// padding. Four lanes rather than four shares of the screen, because a share of
// a tablet's long side is a couple of hundred points -- that is what put three
// oversized boxes on a line -- while a lane of a key is the same box whether the
// screen is a phone or a tablet. The row of cells inside still wraps on its own
// words, so a row of one-digit episodes comes out wider than four.
func mobileEpPanel(gap float32) (inner, panelW float32) {
	const lanes = 4
	inner = mobS(mobCellLaneW)*lanes + gap*(lanes-1)
	return inner, inner + 2*mobS(16)
}

// mobileSeekLanded reports the second a drag on the bar ended at, when the
// finger let go after a jump that the bar did not ask the player for: the drag
// moves the second it shows on every frame, and the player lands on the last
// one once it is let go.
func mobileSeekLanded(bar ui.Element) (float64, bool) {
	mobPlay.mu.Lock()
	pend, at := mobPlay.seekPend, mobPlay.scrub
	mobPlay.mu.Unlock()
	if !pend || bar.Pressed() {
		return 0, false
	}
	mobPlay.mu.Lock()
	mobPlay.seekPend = false
	mobPlay.mu.Unlock()
	return at, true
}

// mobilePlayFailed is a stream that would not resolve, and the two ways out:
// ask again, or leave.
// mobilePlayFailed is a stream that would not open, and the ways out: the
// same one again, the title's next copy when it has one, or out of the
// player. 换片源 is the desktop's auto-fallback, one tap later: it starts the
// next copy's resolve, which walks its own candidates in turn, so the tap
// does not stop to ask which site -- the question the tap on the poster no
// longer asks either.
func (a *app) mobilePlayFailed(c *ui.Context, msg string, altNext func()) {
	ui.Column(c.Key("mob-play-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(14)).Padding(0, 30).Children(func() {
		ui.Text(c, "播放失败").FontSize(mobS(15)).FontWeight(600).TextColor(white)
		ui.Text(c, msg).FontSize(mobS(12)).TextColor(mobDim).MaxLines(4).TextAlign(ui.Center)
		ui.Row(c).Gap(mobS(10)).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Padding(mobS(20), mobS(9)).Radius(mobS(10)).Background(pal.accent).
				OnClick(func() {
					a.mobilePlayRetry()
				}).Children(func() {
				ui.Text(c, "重试").FontSize(mobS(13)).TextColor(white)
			})
			if altNext != nil {
				next := altNext
				ui.Row(c).Padding(mobS(20), mobS(9)).Radius(mobS(10)).
					Background(ui.RGBA(255, 255, 255, 0.14)).OnClick(func() {
					next()
				}).Children(func() {
					ui.Text(c, "换片源").FontSize(mobS(13)).TextColor(white)
				})
			}
			ui.Row(c).Padding(mobS(20), mobS(9)).Radius(mobS(10)).Background(ui.RGBA(255, 255, 255, 0.14)).
				OnClick(func() {
					a.mobilePlayClose()
				}).Children(func() {
				ui.Text(c, "返回").FontSize(mobS(13)).TextColor(white)
			})
		})
	})
}

// mobPlayRecoverGap is how long a broken platform player waits before the page
// opens its stream again, and mobPlayRecoverTries how often it does that before
// showing the failure instead: a source that breaks every player it hands a
// playlist to is a failure to report, not a loop to keep.
const (
	mobPlayRecoverGap   = 20 * time.Second
	mobPlayRecoverTries = 3
)

// mobilePlayBroke answers the platform's own error. A MediaPlayer whose view
// was taken away, or whose resource the platform reclaimed, answers every call
// with error (-38, 0) and never plays again -- the page then sat on that dead
// instance with a still frame and a play key that did nothing. The stream is
// opened again on the same episode, at the second it stopped, instead of
// leaving the viewer to back out and find it again.
func (a *app) mobilePlayBroke(gen int, why string) {
	if why == "" {
		return
	}
	// The report comes from the platform player's own state callback: the
	// page's rebuild goes to the frame, so this never recurses into the
	// player that just spoke.
	a.post(func() { a.mobilePlayRecover(gen, why) })
}

func (a *app) mobilePlayRecover(gen int, why string) {
	mobPlay.mu.Lock()
	if mobPlay.gen != gen || !mobPlay.open || mobPlay.advancing {
		mobPlay.mu.Unlock()
		return
	}
	if time.Since(mobPlay.recoveredAt) < mobPlayRecoverGap {
		mobPlay.mu.Unlock()
		return
	}
	if mobPlay.recoverTries >= mobPlayRecoverTries {
		mobPlay.err = "播放器报错：" + why
		mobPlay.mu.Unlock()
		log.Printf("mobPlay broken for good: %s", why)
		a.redraw()
		return
	}
	mobPlay.recoveredAt = time.Now()
	mobPlay.recoverTries++
	tries := mobPlay.recoverTries
	at := mobPlay.lastAt
	if at <= 0 {
		at = mobPlay.hist.Progress
	}
	if mobPlay.hist.Live {
		// A live room has no second to land on: reopening the stream is
		// enough, seeking a live playlist only breaks the player again.
		at = 0
	}
	resolve, title, sub := mobPlay.resolve, mobPlay.title, mobPlay.sub
	mobPlay.mu.Unlock()
	if resolve == nil {
		return
	}
	log.Printf("mobPlay recover %d/%d at %v: %s", tries, mobPlayRecoverTries, at, why)
	a.mobilePlayResolve(resolve, title, sub, at)
}

// mobilePlayHealed clears the count once the player is playing again: three
// breaks in a row is a failure, three over an evening is not.
func (a *app) mobilePlayHealed() {
	mobPlay.mu.Lock()
	mobPlay.recoverTries = 0
	mobPlay.mu.Unlock()
}

// mobilePlayRetry opens the same video again. A stream a source revoked under
// the player, or one its CDN refused once, is a tap from playing rather than a
// page to back out of and find again.
func (a *app) mobilePlayRetry() {
	mobPlay.mu.Lock()
	resolve, title, sub := mobPlay.resolve, mobPlay.title, mobPlay.sub
	mobPlay.mu.Unlock()
	if resolve == nil {
		a.mobilePlayClose()
		return
	}
	log.Printf("mobPlay retry: %s", title)
	a.mobilePlayResolve(resolve, title, sub, 0)
}

// mobileEpisodeSheet is what a player's 选集 mark opens: the routes the title
// is offered on and its episodes, in one panel over the video, with the route
// and the episode playing marked. The words are the source's -- a site's own
// episode names, a line's own name -- and the player only draws them and hands
// a tap back, so a source gains both by filling a list.
func (a *app) mobileEpisodeSheet(c *ui.Context, episodes []mobEpRef, cur int, lines, sites []mobLineRef) {
	// 第几季 and the range in view are the sheet's own, so they are read here
	// rather than handed in with the list: a season is asked for the first
	// time the sheet opens, and the range follows the episode playing until
	// another one is tapped.
	a.mobilePlaySeasons()
	mobPlay.mu.Lock()
	seasons, series, epGroup := mobPlay.seasons, mobPlay.series, mobPlay.epGroup
	mobPlay.mu.Unlock()

	ui.Box(c.Key("mob-ep-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.45)).OnClick(func() {
		mobPlay.mu.Lock()
		mobPlay.drawer = false
		mobPlay.mu.Unlock()
		c.Invalidate()
	})
	// The panel is as tall as what it holds, up to a share of the screen: five
	// episodes leave a sheet of five, not a sheet of empty.
	//
	// Held sideways, it is a panel down the right edge instead: a sheet that
	// rises from the foot would take the whole height of a landscape picture,
	// where a column at the side leaves the video in view while an episode is
	// picked. Its width is cut into four lanes as wide as a comfortable key,
	// not into four shares of the screen: a share of a tablet's width is a
	// couple of hundred points, which is what put three oversized boxes on a
	// line. The cells themselves are as wide as their own word, so the lanes
	// are a measure to wrap inside rather than a fixed count.
	side := mobContentW() > mob.h
	pad := mobS(16)
	gap := mobS(8)
	inner := mobContentW() - 2*pad
	panelW := float32(0)
	panel := ui.Column(c.Key("mob-ep-sheet"))
	switch {
	case side:
		inner, panelW = mobileEpPanel(gap)
		panel.Absolute().Top(mobS(10)).Right(mobS(10)).Bottom(mobS(10)).Width(panelW)
	default:
		panel.Absolute().Left(0).Right(0).Bottom(0).MaxHeight(mob.h * 0.62)
	}
	panel.Radius(mobS(18)).Clip().Background(ui.Hex("#121214")).Padding(pad, mobS(12)).Gap(mobS(10)).
		Children(func() {
			// A 红果 play carries its series: the sheet then splits into 选集
			// and 简介 (#356, as the desktop's drawer does). The rest of the
			// sources keep the single 选集 head they always had.
			if series != nil {
				tab := func(key, label string, on bool, tap func()) {
					row := ui.Row(c.Key(key)).Height(mobS(30)).Padding(0, mobS(14)).
						Radius(mobS(mobRadChip)).AlignItems(ui.Center).Background(mobileMenuPlate)
					if row.Pressed() {
						row.Background(ui.RGBA(255, 255, 255, 0.08))
					}
					row.OnClick(tap).Children(func() {
						ui.Text(c, label).FontSize(mobS(13.5)).
							FontWeight(onOff(on, 700, 500)).SingleLine().
							TextColor(onOff(on, pal.accent, white))
					})
				}
				ui.Row(c).Height(mobS(30)).AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
					tab("mob-ep-tab-eps", "选集", !mobHG.infoTab, func() {
						mobHG.infoTab = false
						a.redraw()
					})
					tab("mob-ep-tab-info", "简介", mobHG.infoTab, func() {
						mobHG.infoTab = true
						a.mobileHGInfoEnsure(series.ID)
						a.redraw()
					})
					ui.Box(c.Key("mob-ep-tab-gap")).Grow(1)
					if !mobHG.infoTab && len(episodes) > 0 {
						ui.Text(c, strconv.Itoa(len(episodes))+" 集").FontSize(mobS(12)).TextColor(mobDim)
					}
				})
				if mobHG.infoTab {
					a.mobileHGInfoBody(c, a.mobileHGShownSeries(*series))
					return
				}
			} else {
				ui.Row(c).Height(mobS(22)).AlignItems(ui.Center).Children(func() {
					title := "选集"
					if len(episodes) == 0 {
						title = "播放源"
					}
					ui.Text(c, title).FontSize(mobS(15)).FontWeight(600).TextColor(white).Grow(1)
					if len(episodes) > 0 {
						ui.Text(c, strconv.Itoa(len(episodes))+" 集").FontSize(mobS(12)).TextColor(mobDim)
					}
				})
			}
			// 第几季 above the episodes, as the series page lists them: the
			// season playing marked, and a tap on another one takes the player
			// there with the same episode number. One season is no choice, so
			// the row is left out rather than drawn as a single dead chip.
			if series != nil && len(seasons) > 1 {
				a.mobilePlaySeasonRow(c, series, seasons)
			}
			// 片源: the same title's other copies on other TVBox sites, the
			// desktop player's row of them. A copy that answers badly is one
			// tap away, not a trip back to the poster that started this.
			if len(sites) > 1 {
				ui.Row(c).Height(mobS(18)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("片源 (%d)", len(sites))).FontSize(mobS(12)).TextColor(mobDim)
				})
				ui.ScrollHorizontal(c.Key("mob-site-row")).Height(mobileMenuH + 6).Gap(mobS(8)).
					AlignItems(ui.Center).Children(func() {
					for i := range sites {
						idx := i
						on := sites[i].cur
						label := sites[i].label
						if label == "" {
							label = "来源 " + strconv.Itoa(i+1)
						}
						row := ui.Row(c.Key("mob-site-"+strconv.Itoa(i))).Height(mobileMenuH).
							Padding(0, mobS(12)).Radius(mobS(7)).AlignItems(ui.Center).
							Background(mobileMenuPlate)
						if row.Pressed() {
							row.Background(ui.RGBA(255, 255, 255, 0.08))
						}
						row.OnClick(func() {
							if on {
								return
							}
							if p := sites[idx].play; p != nil {
								p()
							}
						}).Children(func() {
							ui.Text(c, label).FontSize(mobS(13)).
								FontWeight(onOff(on, 700, 500)).SingleLine().
								TextColor(onOff(on, pal.accent, white))
						})
					}
				})
			}
			// 播放源: the routes the same title comes on. One route is no
			// choice, so it is left out rather than drawn as a single dead chip.
			// The rows are the menu's own, scrolled sideways: a line names
			// itself, and the name is what the row is wide.
			if len(lines) > 1 {
				ui.Row(c).Height(mobS(18)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "播放源").FontSize(mobS(12)).TextColor(mobDim)
				})
				ui.ScrollHorizontal(c.Key("mob-line-row")).Height(mobileMenuH + 6).Gap(mobS(8)).
					AlignItems(ui.Center).Children(func() {
					for i := range lines {
						idx := i
						on := lines[i].cur
						label := lines[i].label
						if label == "" {
							label = "线路 " + strconv.Itoa(i+1)
						}
						row := ui.Row(c.Key("mob-line-"+strconv.Itoa(i))).Height(mobileMenuH).
							Padding(0, mobS(12)).Radius(mobS(7)).AlignItems(ui.Center).
							Background(mobileMenuPlate)
						if row.Pressed() {
							row.Background(ui.RGBA(255, 255, 255, 0.08))
						}
						row.OnClick(func() {
							if on {
								return
							}
							a.mobilePlayLine(idx)
						}).Children(func() {
							ui.Text(c, label).FontSize(mobS(13)).
								FontWeight(onOff(on, 700, 500)).SingleLine().
								TextColor(onOff(on, pal.accent, white))
						})
					}
				})
			}
			if len(episodes) == 0 {
				return
			}
			// 第几到第几: a serial of a hundred episodes is a row of ranges
			// above a keypad of thirty, the series page's 分页 in the same
			// panel. A list that fits one range draws no row and is the list
			// it always was.
			groups := (len(episodes) + hgEpisodeGroupSize - 1) / hgEpisodeGroupSize
			g := epGroup
			if g < 0 || g >= groups {
				g = 0
			}
			if groups > 1 {
				ui.ScrollHorizontal(c.Key("mob-ep-ranges")).Height(mobileMenuH + 6).Gap(mobS(8)).
					AlignItems(ui.Center).Children(func() {
					for i := 0; i < groups; i++ {
						i := i
						lo := i*hgEpisodeGroupSize + 1
						hi := min(len(episodes), (i+1)*hgEpisodeGroupSize)
						mobileMenuChip(c, "mob-ep-range-"+strconv.Itoa(i),
							strconv.Itoa(lo)+"-"+strconv.Itoa(hi), i == g, false, func() {
								mobPlay.mu.Lock()
								mobPlay.epGroup = i
								mobPlay.mu.Unlock()
								c.Invalidate()
							})
					}
				})
			}
			view, base := episodes, 0
			if groups > 1 {
				base = g * hgEpisodeGroupSize
				view = episodes[base:min(len(episodes), base+hgEpisodeGroupSize)]
			}
			// The episode playing is marked in the range it belongs to, and
			// tapping a cell plays the entry it holds in the whole list.
			mark := -1
			if cur >= base && cur < base+len(view) {
				mark = cur - base
			}
			list := ui.Scroll(c.Key("mob-ep-list"))
			if side {
				list = list.Grow(1)
			} else {
				list = list.MaxHeight(mob.h * 0.44)
			}
			list.Children(func() {
				mobileEpGrid(c, "mob-ep", view, mark, inner, func(i int) {
					a.mobilePlayEpisode(base + i)
				})
			})
		})
}

// mobilePlaySeasonRow is 第几季 over the episodes, the series page's own row in
// the sheet: the season playing marked, the ones that have not started drawn
// dim and dead, and a tap on another one taking the player there.
func (a *app) mobilePlaySeasonRow(c *ui.Context, series *hg.Series, seasons []hg.Season) {
	ui.Row(c).Height(mobS(18)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "第几季").FontSize(mobS(12)).TextColor(mobDim)
	})
	ui.ScrollHorizontal(c.Key("mob-ep-seasons")).Height(mobileMenuH + 6).Gap(mobS(8)).
		AlignItems(ui.Center).Children(func() {
		for i := range seasons {
			i := i
			sn := seasons[i]
			on := sn.SeriesID == series.ID
			label := hgSeasonBaseLabel(sn, i)
			if sn.IsUpcoming() {
				label += " · 待上线"
			}
			mobileMenuChip(c, "mob-ep-season-"+strconv.Itoa(i), label, on, sn.IsUpcoming(), func() {
				if on || sn.IsUpcoming() || sn.SeriesID == "" {
					return
				}
				a.mobilePlaySeason(*series, sn)
			})
		}
	})
}

// mobilePlaySeasons reads the seasons of the series playing, once per series
// and only when the sheet opens: a play that never opens 选集 asks for nothing.
// The list arrives on a later frame, which redraws the sheet over the picture.
func (a *app) mobilePlaySeasons() {
	mobPlay.mu.Lock()
	src := mobPlay.series
	if src == nil || mobPlay.seasonBusy || mobPlay.seasonFor == src.ID {
		mobPlay.mu.Unlock()
		return
	}
	series := *src
	mobPlay.seasonBusy, mobPlay.seasonFor = true, series.ID
	mobPlay.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		seasons, err := a.mobileHGSeasons(ctx, series)
		a.post(func() {
			mobPlay.mu.Lock()
			if mobPlay.series == nil || mobPlay.series.ID != series.ID {
				// Another title is up: this list is not its, and the read
				// that took its place owns the flag now.
				mobPlay.mu.Unlock()
				return
			}
			mobPlay.seasonBusy = false
			if err != nil {
				// Nothing read: the next open asks again rather than the row
				// staying away for the rest of the play.
				mobPlay.seasonFor = ""
				mobPlay.mu.Unlock()
				return
			}
			mobPlay.seasons = seasons
			mobPlay.mu.Unlock()
			a.redraw()
		})
	}()
}

// mobilePlaySeason takes the player to another season of the title in hand, at
// the episode it had reached where that season runs that long. The sheet stays
// open across it, as it does across a change of line: another season is the
// same title, and the list it comes with is what the panel is for.
func (a *app) mobilePlaySeason(series hg.Series, sn hg.Season) {
	next := hg.Series{
		ID:            sn.SeriesID,
		Title:         hgFirstNonEmpty(sn.Title, series.Title),
		CoverURL:      hgFirstNonEmpty(sn.CoverURL, series.CoverURL),
		EpisodeCount:  sn.EpisodeCount,
		ReleaseStatus: sn.ReleaseStatus,
		StatusText:    sn.StatusText,
	}
	mobPlay.mu.Lock()
	at := mobPlay.ep
	mobPlay.mu.Unlock()
	a.mobilePlayLineSwitch(func(ctx context.Context) (*mobilePlayable, error) {
		eps, err := a.mobileHGEpisodes(ctx, next)
		if err != nil {
			return nil, err
		}
		if at < 0 {
			at = 0
		}
		if at >= len(eps) {
			at = len(eps) - 1
		}
		return a.mobileHGPlayable(next, eps, at)(ctx)
	}, next.Title, "")
}

// mobileHGPlayable resolves one episode of a series. The client hands back the
// stream URLs and, for a protected one, the key the proxy decrypts with; both
// go to ExposeProxy, so nothing here deals with CENC. A series comes in several
// definitions, so the player can switch gear without leaving the episode.
func (a *app) mobileHGPlayable(series hg.Series, episodes []hg.Episode, idx int) mobilePlayableFrom {
	var at func(ctx context.Context, quality string) (*mobilePlayable, error)
	at = func(ctx context.Context, quality string) (*mobilePlayable, error) {
		if idx < 0 || idx >= len(episodes) {
			return nil, errors.New("没有这一集")
		}
		h := a.ensureHG()
		if h == nil || h.svc == nil {
			return nil, mobileHGNotReady(h)
		}
		ep := episodes[idx]
		pb, err := h.svc.ResolvePlayback(ctx, ep.ID)
		if err != nil {
			return nil, err
		}
		if pb.AudioURL != "" {
			return nil, errors.New("这一集只有音轨，手机端暂不支持")
		}
		if quality == "" {
			quality = a.mobileHGStartQuality(pb)
		}
		opts := media.StreamOptions{Client: h.svc.MediaClient()}
		if pb.Protected {
			key, err := hg.DecodeKeyHex(pb.KeyHex)
			if err != nil {
				return nil, err
			}
			opts.DecryptKey = key
		}
		_, candidates := hg.SelectStream(pb, quality, media.PreferH264)
		if len(candidates) == 0 {
			return nil, errors.New("没有可用的播放地址")
		}
		quals := mobileHGQualities(pb)
		// 智能 is the desktop's own first gear: hg.SelectStream reads it, ""
		// and 智能 alike, as its best pick, so the label is what the menu
		// marks rather than a resolution of its own.
		label := quality
		if label == "" {
			label = "智能"
		}
		return &mobilePlayable{
			source:    candidates[0],
			opts:      opts,
			vod:       true,
			title:     series.Title,
			sub:       mobileEpisodeLine(ep, idx),
			cover:     series.CoverURL,
			qualities: quals,
			quality:   label,
			requal:    at,
			hist: hub.Item{
				Source: hub.Hongguo, ID: series.ID, Episode: ep.Index,
				Title: series.Title, Cover: series.CoverURL,
				Duration: ep.Duration,
			},
			eps: mobileSeriesRefs(len(episodes), func(i int) {
				a.mobileHGPlay(series, episodes, i)
			}),
			index:  idx,
			series: &series,
		}, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) { return at(ctx, "") }
}

// mobileHGQualities is the definitions a service offers a stream in, finest
// first, named the way it names them, with 智能 leading them as the desktop's
// menu does: hg.SelectStream reads it, as it reads "", as its own best pick.
// A source with nothing to choose returns nothing, so the player shows no
// switch.
func mobileHGQualities(pb hg.Playback) []string {
	type def struct {
		label string
		rank  int
	}
	var all []def
	seen := map[string]bool{}
	for _, s := range pb.Streams {
		label := strings.TrimSpace(s.Definition)
		if label == "" {
			label = strings.TrimSpace(s.Quality)
		}
		if label == "" && s.Height > 0 {
			label = strconv.Itoa(s.Height) + "P"
		}
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		rank := s.Height
		if rank <= 0 {
			rank = s.Width
		}
		if rank <= 0 {
			rank = mobileLeadingDigits(label)
		}
		all = append(all, def{label: label, rank: rank})
	}
	if len(all) == 0 {
		return nil
	}
	for _, s := range pb.Streams {
		log.Printf("mobHG stream: def=%q quality=%q %dx%d codec=%s", s.Definition, s.Quality, s.Width, s.Height, s.Codec)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].rank > all[j].rank })
	labels := make([]string, 0, len(all)+1)
	labels = append(labels, "智能")
	for _, d := range all {
		labels = append(labels, d.label)
	}
	log.Printf("mobHG quals sorted: %v", labels)
	return labels
}

// mobileLeadingDigits reads the height out of a name like "720P".
func mobileLeadingDigits(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// mobileHGEpisodes loads a series' episodes.
func (a *app) mobileHGEpisodes(ctx context.Context, series hg.Series) ([]hg.Episode, error) {
	h := a.ensureHG()
	if h == nil || h.svc == nil {
		return nil, mobileHGNotReady(h)
	}
	eps, err := h.svc.ListEpisodes(ctx, series.ID)
	if err != nil {
		return nil, err
	}
	if len(eps) == 0 {
		return nil, errors.New("这部剧没有可播放的剧集")
	}
	return eps, nil
}

// mobileHGFeedPlay is what a feed's tap does: list the series' episodes, then
// play the first, with the rest in the drawer. The native 红果 feed starts a
// drama on the tap itself rather than opening a page of its own.
func (a *app) mobileHGFeedPlay(series hg.Series) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		eps, err := a.mobileHGEpisodes(ctx, series)
		if err != nil {
			return nil, err
		}
		return a.mobileHGPlayable(series, eps, 0)(ctx)
	}
}
