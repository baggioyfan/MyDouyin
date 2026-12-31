//go:build android || ios

package app

import (
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo/plugins/videoplayer"
	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
)

// mobileMakeSurface plays the proxy's URL with the system's own player. That is
// the whole reason the phone build exists: MediaPlayer decodes H.264/HEVC in
// hardware from an HLS playlist, and the proxy has already made the source into
// one -- headers folded in, segments rewritten, CENC decrypted.
//
// It shows through ui.WebView, which paints a hole in the frame for a view of
// the platform; the player's chrome paints over it. New makes the view at once,
// so this stays on the frame's goroutine, where a view of the platform belongs.
func mobileMakeSurface(a *app, url string, opts media.StreamOptions, gen int) {
	if a.win == nil {
		a.mobilePlayAdopt(gen, nil, errors.New("窗口未就绪"))
		return
	}
	p, err := videoplayer.New(a.win, url, videoplayer.Options{AutoPlay: true})
	if err != nil {
		a.mobilePlayAdopt(gen, nil, err)
		return
	}
	mobPlay.mu.Lock()
	live := mobPlay.hist.Live
	mobPlay.mu.Unlock()
	surf := &mobilePhoneSurface{p: p, live: live}
	// The page is built from the player's state, and the player is the only one
	// that knows when that state changes: it prepared, it started, it hit the
	// end. A device draws nothing on its own, so each report asks for a frame --
	// without this the page keeps the one it was built with before the surface
	// existed, which has no clock on it and never learns the episode ended.
	// 平台只在 play() 之后才收倍速（VideoPlayerPlugin.kt 的 if (v.ready)），
	// 所以每次状态变化都补一次：连播的下一集、续播、开局就带着设置里的
	// 1.5x 时，都要等它就绪才真正生效。
	p.OnState(func(st videoplayer.State) {
		surf.syncSeek()
		surf.syncRate()
		// Picture in picture: the small window takes the video's shape, and
		// leaving the app moves a playing video there.
		a.mobilePip(st.Playing, st.Width, st.Height)
		// The platform's own error is the one thing the page cannot do
		// anything about by itself: a player that released under it (its
		// view gone, its resource reclaimed) answers every call with error
		// (-38, 0) and never plays again. Reopening the stream is the way
		// back, and the count that caps it lives in the page.
		// The error rides on every state report while it lasts, a few times
		// a second: only the first report of it is news, or the page would
		// keep hearing it and reopen the stream over and over.
		if st.Error != "" {
			if st.Error != surf.lastErr {
				surf.lastErr = st.Error
				a.mobilePlayBroke(gen, st.Error)
			}
		} else if st.Playing {
			surf.lastErr = ""
			a.mobilePlayHealed()
		}
		a.redraw()
	})
	a.mobilePlayAdopt(gen, surf, nil)
}

type mobilePhoneSurface struct {
	p *videoplayer.Player
	// live is a room's stream: it has no timeline to jump in (its duration
	// is unknown and seeking it errors the platform player), so it never
	// seeks -- not on resume, not on a changed definition, not on a retry.
	live bool
	// lastErr is the error last reported to the page, so one that stays
	// reported is acted on once.
	lastErr string
	// rate is what it should play at, and applied the rate it now plays at.
	// A rate asked for while loading is kept, not dropped: the platform takes
	// one only once ready, so it waits here until then.
	rate    float64
	applied float64
	// want is a position asked for before the platform had prepared: 继续播放
	// opens a stream at the second the last watch stopped, and that ask lands
	// while the playlist is still being read -- handed to the platform that
	// early it is dropped, and the episode starts over. It waits here and goes
	// in on the first report that says ready.
	want time.Duration
}

func (s *mobilePhoneSurface) view(c *ui.Context) ui.Element {
	return ui.WebView(c, s.p).Fill()
}

func (s *mobilePhoneSurface) toggle() {
	st := s.p.State()
	log.Printf("mobPlay toggle: playing=%v ready=%v pos=%v", st.Playing, st.Ready, st.Position)
	if st.Playing {
		s.p.Pause()
		return
	}
	// A playlist that sat paused has no buffer where it stopped, and Play()
	// alone does not make the platform fetch that place again: it waits, looks
	// playing, and the picture never moves -- what a pause looked like it had
	// broken for good. Asking for the second it stopped at makes it fetch.
	if st.Ready && st.Position > 0 && !s.live {
		s.p.Seek(st.Position)
	}
	s.p.Play()
}

func (s *mobilePhoneSurface) playing() bool { return s.p.State().Playing }

// ended is the platform's own report: it plays to the last frame and stops, and
// the page can take that as the moment to go on to the next one. A finger that
// drags the bar to the end is the same wish, but the platform seeks there and
// stops without calling it a completion, so the last half second counts too.
func (s *mobilePhoneSurface) ended() bool {
	st := s.p.State()
	if st.Ended {
		return true
	}
	return st.Ready && !st.Playing && st.Duration > 0 &&
		st.Position >= st.Duration-500*time.Millisecond
}

func (s *mobilePhoneSurface) position() (time.Duration, time.Duration) {
	st := s.p.State()
	return st.Position, st.Duration
}

// seek goes to a position: the proxy serves a VOD playlist, so the platform
// player can jump anywhere in it. Before it is ready the ask is kept, not
// dropped -- see want.
func (s *mobilePhoneSurface) seek(to time.Duration) {
	if to <= 0 || s.live {
		return
	}
	if !s.p.State().Ready {
		s.want = to
		return
	}
	s.p.Seek(to)
}

// syncSeek hands the platform the position asked for while it was loading, once
// it can take one.
func (s *mobilePhoneSurface) syncSeek() {
	if s.want <= 0 || !s.p.State().Ready {
		return
	}
	to := s.want
	s.want = 0
	s.p.Seek(to)
	log.Printf("mobPlay seek applied: %v", to)
}

// setRate plays it faster or slower, as the source's own app lets it.
func (s *mobilePhoneSurface) setRate(r float64) {
	if r <= 0 {
		return
	}
	s.rate = r
	s.syncRate()
}

// syncRate hands the platform the rate it should play at, once it can take it.
func (s *mobilePhoneSurface) syncRate() {
	if s.rate <= 0 || s.rate == s.applied || !s.p.State().Ready {
		return
	}
	s.p.SetRate(s.rate)
	s.applied = s.rate
	log.Printf("mobPlay rate applied: %gx", s.rate)
}

func (s *mobilePhoneSurface) close() { s.p.Destroy() }
