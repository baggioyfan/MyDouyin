package app

import (
	"context"
	"errors"
	"log"
	"strconv"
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
	paused     bool

	eps    []mobEpRef
	ep     int
	drawer bool // the 选集 sheet is up

	rate     float64   // how fast it plays, 0 until one is picked: 1 is normal
	rateOpen bool      // the 倍速 sheet is up
	scrub    float64   // the second the seek bar shows
	scrubAt  time.Time // when a drag on that bar last set it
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
	mobPlay.mu.Lock()
	mobPlay.gen++
	gen := mobPlay.gen
	oldRelease, oldSurface := mobPlay.release, mobPlay.surface
	mobPlay.release, mobPlay.surface = nil, nil
	mobPlay.open, mobPlay.loading, mobPlay.err = true, true, ""
	mobPlay.url, mobPlay.title, mobPlay.sub = "", title, sub
	mobPlay.cover = ""
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
	mobPlay.paused = false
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
		cancel()
		var url string
		var release func()
		if err == nil {
			// Background, not the resolve's context: the route outlives the
			// call that made it, and release is what ends it.
			url, release, err = media.ExposeProxy(context.Background(), pl.source, pl.opts, pl.vod)
			if err != nil {
				release = nil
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
			mobPlay.title, mobPlay.sub, mobPlay.cover = pl.title, pl.sub, pl.cover
			mobPlay.eps, mobPlay.ep = pl.eps, pl.index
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
	}
	mobPlay.mu.Unlock()
	a.redraw()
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
	surf, title, sub, paused := mobPlay.surface, mobPlay.title, mobPlay.sub, mobPlay.paused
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
		// none, so a still page goes idle, as the system's own players do.
		if surf.playing() {
			c.After(mobPlayTick)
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
			if surf != nil && paused {
				mobilePlayMark(c)
			}
			// The chrome a phone's player keeps at its foot: where it is,
			// where it goes, and how fast. A surface that cannot seek or
			// change speed leaves them out rather than showing dead buttons.
			if surf != nil && dur > 0 {
				if _, ok := surf.(interface{ seek(time.Duration) }); ok {
					mobilePlayScrubber(c, surf, at, dur)
				}
			}
			if surf != nil {
				if _, ok := surf.(interface{ setRate(float64) }); ok {
					mobilePlayRate(c, surf)
				}
			}
			if drawer && len(episodes) > 0 {
				a.mobileEpisodeSheet(c, episodes, ep)
			}
			_ = url
		})
}

// mobileTapToPause makes the whole stage a play/pause switch.
func mobileTapToPause(c *ui.Context, surf mobileSurface) {
	ui.Box(c.Key("mob-play-tap")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		OnClick(func() {
			surf.toggle()
			mobPlay.mu.Lock()
			mobPlay.paused = !surf.playing()
			mobPlay.mu.Unlock()
			c.Invalidate()
		})
}

// mobilePlayScrubber is the search bar every phone player keeps at its foot:
// drag it, and the player goes where it points. The bar owns the second it
// shows while a finger is on it, so the player's clock does not drag it back.
func mobilePlayScrubber(c *ui.Context, surf mobileSurface, at, dur time.Duration) {
	total := dur.Seconds()
	if total <= 0 {
		return
	}
	mobPlay.mu.Lock()
	v := mobPlay.scrub
	held := !mobPlay.scrubAt.IsZero() && time.Since(mobPlay.scrubAt) < 800*time.Millisecond
	mobPlay.mu.Unlock()
	if !held {
		v = at.Seconds()
		if v > total {
			v = total
		}
		mobPlay.mu.Lock()
		mobPlay.scrub = v
		mobPlay.mu.Unlock()
	}
	// The bar sits above the system's own bottom bar, and off the edge where
	// its swipe-up lives, so a drag on it is a seek and not a trip home.
	_, _, inset, _ := c.SafeArea()
	foot := 14 + inset
	ui.Row(c.Key("mob-play-scrub")).Absolute().Left(14).Right(14).Bottom(foot).Height(38).
		Padding(12, 0).Radius(12).Background(ui.RGBA(0, 0, 0, 0.34)).
		Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, mobileClock(time.Duration(v*float64(time.Second)))).
			FontSize(11).TextColor(white)
		bar := ui.SliderBase(c, &v, 0, total).Height(26).Grow(1).PaddingX(9).
			Draw(func(p *ui.Painter, r ui.Rect) {
				y := r.Y + r.H/2 - 1.5
				p.Fill(ui.Rect{X: r.X + 9, Y: y, W: r.W - 18, H: 3},
					ui.RGBA(255, 255, 255, 0.3), 1.5)
				if v > 0 {
					w := (r.W - 18) * float32(v/total)
					p.Fill(ui.Rect{X: r.X + 9, Y: y, W: w, H: 3}, pal.accent, 1.5)
					p.Fill(ui.Rect{X: r.X + 9 + w - 5, Y: y - 4, W: 10, H: 11},
						pal.accent, 5)
				}
			})
		if bar.Changed() {
			mobPlay.mu.Lock()
			mobPlay.scrub, mobPlay.scrubAt = v, time.Now()
			mobPlay.mu.Unlock()
			log.Printf("mobPlay seek: %.1fs of %.0fs", v, total)
			if s, ok := surf.(interface{ seek(time.Duration) }); ok {
				s.seek(time.Duration(v * float64(time.Second)))
			}
			c.Invalidate()
		}
		ui.Text(c, mobileClock(dur)).FontSize(11).TextColor(mobDim)
	})
}

// mobilePlayRate is the 倍速 button and its sheet: a phone watches a series
// at the speed it wants, as the source's own app does.
func mobilePlayRate(c *ui.Context, surf mobileSurface) {
	mobPlay.mu.Lock()
	rate, open := mobPlay.rate, mobPlay.rateOpen
	mobPlay.mu.Unlock()
	if rate <= 0 {
		rate = 1
	}
	// Over the search bar, and as far in from the edge as it is.
	_, _, inset, _ := c.SafeArea()
	foot := 14 + inset + 46
	ui.Row(c.Key("mob-play-rate")).Absolute().Right(14).Bottom(foot).Height(44).
		Padding(20, 0).Radius(22).Background(ui.RGBA(0, 0, 0, 0.5)).
		AlignItems(ui.Center).OnClick(func() {
		mobPlay.mu.Lock()
		mobPlay.rateOpen = !mobPlay.rateOpen
		now := mobPlay.rateOpen
		mobPlay.mu.Unlock()
		log.Printf("mobPlay rate tap: open=%v", now)
		c.Invalidate()
	}).Children(func() {
		ui.Text(c, mobileRateLabel(rate)).FontSize(13).TextColor(white)
	})
	if !open {
		return
	}
	ui.Column(c.Key("mob-play-rates")).Absolute().Right(14).Bottom(foot + 50).Padding(6).
		Radius(12).Background(ui.RGBA(20, 20, 22, 0.94)).Gap(2).Children(func() {
		for _, r := range mobileRates {
			r := r
			on := mobileRateLabel(r) == mobileRateLabel(rate)
			ui.Row(c.Key("mob-rate-"+mobileRateLabel(r))).Height(30).Padding(16, 0).
				Radius(8).AlignItems(ui.Center).
				Background(ui.RGBA(255, 255, 255, onOff(on, float32(0.18), float32(0)))).
				OnClick(func() {
					mobPlay.mu.Lock()
					mobPlay.rate, mobPlay.rateOpen = r, false
					mobPlay.mu.Unlock()
					log.Printf("mobPlay rate set: %s", mobileRateLabel(r))
					if s, ok := surf.(interface{ setRate(float64) }); ok {
						s.setRate(r)
					}
					c.Invalidate()
				}).Children(func() {
				ui.Text(c, mobileRateLabel(r)).FontSize(12.5).
					TextColor(onOff(on, pal.accent, white))
			})
		}
	})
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
// go to ExposeProxy, so nothing here deals with CENC.
func (a *app) mobileHGPlayable(series hg.Series, episodes []hg.Episode, idx int) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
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
		_, candidates := hg.SelectStream(pb, "", media.PreferH264)
		if len(candidates) == 0 {
			return nil, errors.New("没有可用的播放地址")
		}
		return &mobilePlayable{
			source: candidates[0],
			opts:   opts,
			vod:    true,
			title:  series.Title,
			sub:    mobileEpisodeLine(ep, idx),
			cover:  series.CoverURL,
			eps: mobileSeriesRefs(len(episodes), func(i int) {
				a.mobileHGPlay(series, episodes, i)
			}),
			index: idx,
		}, nil
	}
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
