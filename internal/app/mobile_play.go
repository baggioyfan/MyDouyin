package app

import (
	"context"
	"errors"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/media"
)

// The phone's player. A page hands it a mobilePlayable -- the stream a source's
// client resolved -- and the frame plays it through media.ExposeProxy: the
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
	eps        []mobEpRef
	index      int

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

	eps    []mobEpRef
	ep     int
	drawer bool // the 选集 sheet is up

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

	noAuto    bool // 连播 turned off: an episode that ends stays where it is
	advancing bool // the next episode is being opened, so it opens once
}

// mobileRates are what the 倍速 sheet offers: what a phone's player does,
// so a series watches at the speed it is watched at elsewhere.
var mobileRates = []float64{0.75, 1, 1.25, 1.5, 2, 3}

// mobPlayTick is how often the player's page is built again while a stream
// plays: often enough for the clock and the bar to look like they move, and
// cheap enough to be nothing next to decoding.
const mobPlayTick = 400 * time.Millisecond

// mobileRateLabel writes a rate the way the sheet and its button show it.
func mobileRateLabel(r float64) string {
	return strconv.FormatFloat(r, 'f', -1, 64) + "x"
}

// mobilePlayableFrom is the closure an item carries: it resolves that item's
// stream when a tap asks for it, off the frame.
type mobilePlayableFrom func(ctx context.Context) (*mobilePlayable, error)

// mobilePlayStart is the one entry every play goes through: a feed's tap, a
// grid cell's episode pick, or the next episode as one ends.
func (a *app) mobilePlayStart(resolve mobilePlayableFrom, title, sub string) {
	a.mobilePlayResolve(resolve, title, sub, 0)
}

// mobilePlayResolve opens a stream and lands it at after once it is ready. A
// change of definition comes through here too: same page, same second, new
// gear, which is what a phone's player does instead of starting over.
func (a *app) mobilePlayResolve(resolve mobilePlayableFrom, title, sub string, after time.Duration) {
	switching := after > 0
	mobPlay.mu.Lock()
	mobPlay.gen++
	gen := mobPlay.gen
	oldRelease, oldSurface := mobPlay.release, mobPlay.surface
	mobPlay.release, mobPlay.surface = nil, nil
	mobPlay.open, mobPlay.err = true, ""
	// A switch keeps the page it is on, so it does not show the resolve.
	mobPlay.loading = !switching
	mobPlay.after = after
	mobPlay.url = ""
	mobPlay.title, mobPlay.sub = title, sub
	if !switching {
		mobPlay.cover = ""
		mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
	}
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
				url, release, err = media.ExposeProxy(context.Background(), pl.source, pl.opts, pl.vod)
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
			if pl.eps != nil {
				mobPlay.eps, mobPlay.ep = pl.eps, pl.index
			}
			mobPlay.qualities, mobPlay.quality = pl.qualities, pl.quality
			mobPlay.requal = pl.requal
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
		// A changed definition lands where the old one had got to.
		if after := mobPlay.after; surf != nil && after > 0 {
			mobPlay.after = 0
			if s, ok := surf.(interface{ seek(time.Duration) }); ok {
				s.seek(after)
			}
		}
	}
	mobPlay.mu.Unlock()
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
	mobPlay.mu.Unlock()
	log.Printf("mobPlay quality: %s at %.0fs", label, at.Seconds())
	a.mobilePlayResolve(func(ctx context.Context) (*mobilePlayable, error) {
		return requal(ctx, label)
	}, title, sub, at)
}

// mobilePlayClose ends playback and takes the page away.
func (a *app) mobilePlayClose() {
	mobPlay.mu.Lock()
	release, surf := mobPlay.release, mobPlay.surface
	mobPlay.gen++
	mobPlay.open, mobPlay.loading, mobPlay.err = false, false, ""
	mobPlay.url, mobPlay.release, mobPlay.surface = "", nil, nil
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
	mobPlay.mu.Unlock()
	if release != nil {
		release()
	}
	if surf != nil {
		surf.close()
	}
	a.redraw()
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

// mobileHGPlay starts a series at one of its episodes.
func (a *app) mobileHGPlay(series hg.Series, episodes []hg.Episode, idx int) {
	a.mobilePlayStart(
		a.mobileHGPlayable(series, episodes, idx),
		series.Title, mobileEpisodeLine(episodes[idx], idx),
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
	mobPlay.mu.Lock()
	loading, errMsg, url := mobPlay.loading, mobPlay.err, mobPlay.url
	surf, title, sub := mobPlay.surface, mobPlay.title, mobPlay.sub
	episodes, ep, drawer := mobPlay.eps, mobPlay.ep, mobPlay.drawer
	cover := mobPlay.cover
	mobPlay.mu.Unlock()

	// A phone's player draws its own surface over everything; the frame only
	// needs the clock. The desktop preview draws the video through the app's
	// own layer, which the window composites under the frame's painting, so the
	// poster stays under it and the clock is what shows playback moving.
	at, dur := time.Duration(0), time.Duration(0)
	if surf != nil {
		at, dur = surf.position()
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
	// the next one resolves from opening it again.
	if surf != nil && surf.ended() {
		if next := mobPlayNext(); next >= 0 {
			mobPlay.mu.Lock()
			mobPlay.advancing = true
			play := mobPlay.eps[next].play
			mobPlay.mu.Unlock()
			log.Printf("mobPlay auto-next: %d", next+1)
			go play()
		}
	}

	ui.Box(c.Key("mob-play-page")).Width(mob.w).Grow(1).Clip().
		Children(func() {
			// The poster is under the surface: a phone's player fills over it,
			// and a loading or failed page still has something to show.
			// 暂时只在没有播放面时画封面，验证「封面是否盖住了原生视频视图」。
			if cover != "" && surf == nil {
				mobileCover(c, cover, a.mobileImages())
			}
			// The surface next: a view of the platform is under the frame's
			// painting, so everything below shows over it.
			if surf != nil {
				surf.view(c)
				// The stage is a play/pause switch, as every phone player's is. It
				// comes after the surface so it takes the taps, and before the
				// chrome so that keeps its own.
				mobileTapToPause(c, surf)
			}
			switch {
			case surf != nil:
			case loading:
				a.mobileLoading(c, "正在解析播放地址…")
			case errMsg != "":
				a.mobilePlayFailed(c, errMsg)
			default:
				a.mobileLoading(c, "正在打开…")
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(150).
				Gradient(ui.RGBA(0, 0, 0, 0.55), ui.RGBA(0, 0, 0, 0), 180)
			ui.Row(c.Key("mob-play-top")).Absolute().Top(10).Left(10).Right(10).
				Height(38).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(c.Key("mob-play-back")).Size(36, 36).Radius(18).
					Background(ui.RGBA(0, 0, 0, 0.4)).AlignItems(ui.Center).
					Justify(ui.Center).OnClick(func() {
					a.mobilePlayClose()
				}).Children(func() {
					ui.Icon(c, iconBack).Size(18, 18).TextColor(white)
				})
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(14.5).FontWeight(600).
						TextColor(white).MaxLines(1)
					// Where it is and how long it is are on the bar at the foot,
					// so the sub line keeps what the source said about it.
					if sub != "" {
						ui.Text(c, sub).FontSize(11.5).TextColor(mobDim).MaxLines(1)
					}
				})
				if len(episodes) > 0 {
					ui.Row(c.Key("mob-play-list")).Height(32).Padding(12, 0).Radius(16).
						Background(ui.RGBA(0, 0, 0, 0.42)).AlignItems(ui.Center).
						OnClick(func() {
							mobPlay.mu.Lock()
							mobPlay.drawer = !mobPlay.drawer
							mobPlay.mu.Unlock()
							c.Invalidate()
						}).Children(func() {
						ui.Text(c, "选集").FontSize(12.5).TextColor(white)
					})
				}
			})
			// A held player shows where to start it again, and only then: the
			// surface's own word, read as the page is built, so a mark left on
			// a playing video (what a stale flag did) cannot happen.
			if surf != nil && !surf.playing() && !loading {
				mobilePlayMark(c)
			}
			// The foot a phone's player keeps: where it is, where it goes, the
			// definition it plays in, and how fast. A surface that cannot seek
			// or change speed leaves those out rather than dead buttons.
			if surf != nil {
				a.mobilePlayFoot(c, surf, at, dur)
			}
			if drawer && len(episodes) > 0 {
				a.mobileEpisodeSheet(c, episodes, ep)
			}
			_ = url
		})
}

// mobileTapToPause makes the whole stage a play/pause switch. What the page
// shows of that is the surface's own state, read as the page is built: the
// player reports the change (OnState) and the frame follows, where reading the
// state on the press itself answers with the one before it.
func mobileTapToPause(c *ui.Context, surf mobileSurface) {
	ui.Box(c.Key("mob-play-tap")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		OnClick(func() {
			surf.toggle()
			c.Invalidate()
		})
}

// mobilePlayFoot is the bar every phone's player keeps at its foot: the second
// it is at, the bar that moves it, the definition it plays in, and how fast.
// The bar owns the second it shows while a finger is on it, so the player's
// clock does not drag it back.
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
	eps, noAuto := len(mobPlay.eps), mobPlay.noAuto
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

	// No backing box: the bar, the clock and the switches sit on the picture
	// itself, the way a phone's own player leaves them (#30).
	ui.Row(c.Key("mob-play-foot")).Absolute().Left(14).Right(14).Bottom(foot).Height(44).
		Gap(10).AlignItems(ui.Center).Children(func() {
		if total > 0 {
			ui.Text(c, mobileClock(time.Duration(v*float64(time.Second)))).
				FontSize(11).TextColor(white)
			vv := v
			bar := ui.SliderBase(c, &vv, 0, total).Height(28).Grow(1).PaddingX(9).
				Draw(func(p *ui.Painter, r ui.Rect) {
					y := r.Y + r.H/2 - 1.5
					p.Fill(ui.Rect{X: r.X + 9, Y: y, W: r.W - 18, H: 3},
						ui.RGBA(255, 255, 255, 0.3), 1.5)
					if vv > 0 {
						w := (r.W - 18) * float32(vv/total)
						p.Fill(ui.Rect{X: r.X + 9, Y: y, W: w, H: 3}, pal.accent, 1.5)
						p.Fill(ui.Rect{X: r.X + 9 + w - 5, Y: y - 4, W: 10, H: 11},
							pal.accent, 5)
					}
				})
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
			ui.Text(c, mobileClock(dur)).FontSize(11).TextColor(mobDim)
		} else {
			ui.Box(c).Grow(1)
		}
		// 连播, when there is a next episode to go on to. These read as words
		// beside the bar rather than boxes of their own: a chip per switch
		// looked like a row of buttons over the video.
		if eps > 1 {
			fg := white
			if noAuto {
				fg = mobDim
			}
			ui.Row(c.Key("mob-play-auto")).Height(30).Padding(10, 0).
				AlignItems(ui.Center).OnClick(func() {
				mobPlay.mu.Lock()
				mobPlay.noAuto = !mobPlay.noAuto
				now := mobPlay.noAuto
				mobPlay.mu.Unlock()
				log.Printf("mobPlay auto-next tap: off=%v", now)
				c.Invalidate()
			}).Children(func() {
				ui.Text(c, "连播").FontSize(11.5).TextColor(fg)
			})
		}
		// The definition, when the source offers more than one: a phone's own
		// app switches gear in the middle of a video, so this one does too.
		if len(quals) > 0 {
			label := quality
			if label == "" {
				label = "清晰度"
			}
			ui.Row(c.Key("mob-play-qual")).Height(30).Padding(10, 0).
				AlignItems(ui.Center).
				OnClick(func() {
					mobPlay.mu.Lock()
					mobPlay.qualOpen = !mobPlay.qualOpen
					mobPlay.rateOpen = false
					now := mobPlay.qualOpen
					mobPlay.mu.Unlock()
					log.Printf("mobPlay quality tap: open=%v", now)
					c.Invalidate()
				}).Children(func() {
				ui.Text(c, label).FontSize(11.5).TextColor(white)
			})
		}
		if canRate {
			ui.Row(c.Key("mob-play-rate")).Height(30).Padding(10, 0).
				AlignItems(ui.Center).
				OnClick(func() {
					mobPlay.mu.Lock()
					mobPlay.rateOpen = !mobPlay.rateOpen
					mobPlay.qualOpen = false
					now := mobPlay.rateOpen
					mobPlay.mu.Unlock()
					log.Printf("mobPlay rate tap: open=%v", now)
					c.Invalidate()
				}).Children(func() {
				ui.Text(c, mobileRateLabel(rate)).FontSize(11.5).TextColor(white)
			})
		}
	})

	// The sheets open upwards from the bar, one at a time.
	top := foot + 52
	if qualOpen && len(quals) > 0 {
		ui.Column(c.Key("mob-play-quals")).Absolute().Right(14).Bottom(top).Padding(6).
			Radius(12).Background(ui.RGBA(20, 20, 22, 0.94)).Gap(2).Children(func() {
			for _, q := range quals {
				q := q
				on := q == quality
				ui.Row(c.Key("mob-qual-"+q)).Height(34).Padding(16, 0).Radius(8).
					AlignItems(ui.Center).
					Background(ui.RGBA(255, 255, 255, onOff(on, float32(0.18), float32(0)))).
					OnClick(func() {
						mobPlay.mu.Lock()
						mobPlay.qualOpen = false
						mobPlay.mu.Unlock()
						log.Printf("mobPlay quality pick: %s", q)
						c.Invalidate()
						a.mobilePlayQuality(q)
					}).Children(func() {
					ui.Text(c, q).FontSize(12.5).TextColor(onOff(on, pal.accent, white))
				})
			}
		})
	}
	if rateOpen && canRate {
		ui.Column(c.Key("mob-play-rates")).Absolute().Right(14).Bottom(top).Padding(6).
			Radius(12).Background(ui.RGBA(20, 20, 22, 0.94)).Gap(2).Children(func() {
			for _, r := range mobileRates {
				r := r
				on := mobileRateLabel(r) == mobileRateLabel(rate)
				ui.Row(c.Key("mob-rate-"+mobileRateLabel(r))).Height(34).Padding(16, 0).
					Radius(8).AlignItems(ui.Center).
					Background(ui.RGBA(255, 255, 255, onOff(on, float32(0.18), float32(0)))).
					OnClick(func() {
						mobPlay.mu.Lock()
						mobPlay.rate, mobPlay.rateOpen = r, false
						mobPlay.mu.Unlock()
						log.Printf("mobPlay rate set: %s", mobileRateLabel(r))
						rater.setRate(r)
						c.Invalidate()
					}).Children(func() {
					ui.Text(c, mobileRateLabel(r)).FontSize(12.5).
						TextColor(onOff(on, pal.accent, white))
				})
			}
		})
	}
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

// mobilePlayFailed is a stream that would not resolve, and one way to ask again.
func (a *app) mobilePlayFailed(c *ui.Context, msg string) {
	ui.Column(c.Key("mob-play-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center).Gap(14).Padding(30, 0).Children(func() {
		ui.Text(c, "播放失败").FontSize(15).FontWeight(600).TextColor(white)
		ui.Text(c, msg).FontSize(12).TextColor(mobDim).MaxLines(4).TextAlign(ui.Center)
		ui.Row(c).Padding(20, 9).Radius(10).Background(ui.RGBA(255, 255, 255, 0.14)).
			OnClick(func() {
				a.mobilePlayClose()
			}).Children(func() {
			ui.Text(c, "返回").FontSize(13).TextColor(white)
		})
	})
}

// mobileEpisodeSheet is 选集: the list as a sheet over the player, the one
// playing marked. The entries' words are the source's; the player only draws
// them and hands a tap back.
func (a *app) mobileEpisodeSheet(c *ui.Context, episodes []mobEpRef, cur int) {
	ui.Box(c.Key("mob-ep-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.45)).OnClick(func() {
		mobPlay.mu.Lock()
		mobPlay.drawer = false
		mobPlay.mu.Unlock()
		c.Invalidate()
	})
	h := float32(320)
	if mob.h < 560 {
		h = mob.h * 0.62
	}
	ui.Column(c.Key("mob-ep-sheet")).Absolute().Left(0).Right(0).Bottom(0).Height(h).
		Radius(18).Clip().Background(ui.Hex("#121214")).Padding(16, 12).Gap(10).
		Children(func() {
			ui.Row(c).Height(22).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "选集").FontSize(15).FontWeight(600).TextColor(white).Grow(1)
				ui.Text(c, strconv.Itoa(len(episodes))+" 集").FontSize(12).TextColor(mobDim)
			})
			ui.Scroll(c.Key("mob-ep-list")).Grow(1).Children(func() {
				ui.Row(c).Wrap().Gap(8).Children(func() {
					for i := range episodes {
						idx := i
						on := idx == cur
						ui.Row(c.Key("mob-ep-"+strconv.Itoa(i))).Size(52, 40).Radius(9).
							AlignItems(ui.Center).Justify(ui.Center).
							Background(ui.RGBA(255, 255, 255, onOff(on, float32(0.17), float32(0.06)))).
							Border(1, onOff(on, pal.accent, ui.Transparent)).
							OnClick(func() {
								a.mobilePlayEpisode(idx)
							}).Children(func() {
							label := episodes[i].label
							if label == "" {
								label = strconv.Itoa(i + 1)
							}
							ui.Text(c, label).FontSize(13).
								TextColor(onOff(on, white, mobRail))
						})
					}
				})
			})
		})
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
		label := quality
		if label == "" && len(quals) > 0 {
			label = quals[0]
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
			eps: mobileSeriesRefs(len(episodes), func(i int) {
				a.mobileHGPlay(series, episodes, i)
			}),
			index: idx,
		}, nil
	}
	return func(ctx context.Context) (*mobilePlayable, error) { return at(ctx, "") }
}

// mobileHGQualities is the definitions a service offers a stream in, finest
// first, named the way it names them. A service with one definition returns
// nothing, so the player shows no switch.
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
	if len(all) < 2 {
		return nil
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].rank > all[j].rank })
	labels := make([]string, len(all))
	for i, d := range all {
		labels[i] = d.label
	}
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
