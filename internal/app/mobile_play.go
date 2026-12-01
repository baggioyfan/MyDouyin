package app

import (
	"context"
	"errors"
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
// needs to fetch it, and what the player writes over it. episodes and index are
// a series', whose player offers 选集; a single video leaves them empty and the
// drawer does not show.
type mobilePlayable struct {
	source string
	opts   media.StreamOptions
	vod    bool

	title, sub string
	cover      string
	series     hg.Series
	episodes   []hg.Episode
	index      int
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

	series   hg.Series
	episodes []hg.Episode
	ep       int
	drawer   bool // the 选集 sheet is up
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
	mobPlay.episodes, mobPlay.ep, mobPlay.drawer = nil, 0, false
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
			mobPlay.series = pl.series
			mobPlay.episodes, mobPlay.ep = pl.episodes, pl.index
			mobPlay.mu.Unlock()
			mobileMakeSurface(a, url, media.StreamOptions{}, gen)
		})
	}()
}

// mobilePlayAdopt takes the surface a platform made, or the reason it could
// not. It runs on the frame's goroutine, so the page is rebuilt right after.
func (a *app) mobilePlayAdopt(gen int, surf mobileSurface, err error) {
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
	mobPlay.episodes, mobPlay.ep, mobPlay.drawer = nil, 0, false
	mobPlay.mu.Unlock()
	if release != nil {
		release()
	}
	if surf != nil {
		surf.close()
	}
	a.redraw()
}

// mobilePlayEpisode steps a series to another episode, resolving it afresh:
// each one is its own playback, with its own key and its own expiry.
func (a *app) mobilePlayEpisode(idx int) {
	mobPlay.mu.Lock()
	episodes, series := mobPlay.episodes, mobPlay.series
	mobPlay.drawer = false
	mobPlay.mu.Unlock()
	if idx < 0 || idx >= len(episodes) {
		return
	}
	ep := episodes[idx]
	a.mobilePlayStart(
		a.mobileHGPlayable(series, episodes, idx),
		series.Title, mobileEpisodeLine(ep, idx),
	)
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
	episodes, ep, drawer := mobPlay.episodes, mobPlay.ep, mobPlay.drawer
	cover := mobPlay.cover
	mobPlay.mu.Unlock()

	// A phone's player draws its own surface over everything; the frame only
	// needs the clock. The desktop preview draws the video through the app's
	// own layer, which the window composites under the frame's painting, so the
	// poster stays under it and the clock is what shows playback moving.
	at, dur := time.Duration(0), time.Duration(0)
	if surf != nil {
		at, dur = surf.position()
		if !mobileDevice() {
			c.AnimationFrame()
		}
	}

	ui.Box(c.Key("mob-play-page")).Width(mob.w).Grow(1).Clip().
		Children(func() {
			// The poster is under the surface: a phone's player fills over it,
			// and a loading or failed page still has something to show.
			if cover != "" {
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
					line := sub
					if surf != nil && dur > 0 {
						line += "   " + mobileClock(at) + " / " + mobileClock(dur)
					}
					if line != "" {
						ui.Text(c, line).FontSize(11.5).TextColor(mobDim).MaxLines(1)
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

// mobileEpisodeSheet is 选集: the series' episodes as a sheet over the player,
// the one playing marked.
func (a *app) mobileEpisodeSheet(c *ui.Context, episodes []hg.Episode, cur int) {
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
							ui.Text(c, strconv.Itoa(i+1)).FontSize(13).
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
			source:   candidates[0],
			opts:     opts,
			vod:      true,
			title:    series.Title,
			sub:      mobileEpisodeLine(ep, idx),
			cover:    series.CoverURL,
			series:   series,
			episodes: episodes,
			index:    idx,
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
