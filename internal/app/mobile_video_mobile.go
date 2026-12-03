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
	// The page is built from the player's state, and the player is the only one
	// that knows when that state changes: it prepared, it started, it hit the
	// end. A device draws nothing on its own, so each report asks for a frame --
	// without this the page keeps the one it was built with before the surface
	// existed, which has no clock on it and never learns the episode ended.
	p.OnState(func(videoplayer.State) { a.redraw() })
	a.mobilePlayAdopt(gen, &mobilePhoneSurface{p: p}, nil)
}

type mobilePhoneSurface struct {
	p *videoplayer.Player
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
	if st.Ready && st.Position > 0 {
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
// player can jump anywhere in it.
func (s *mobilePhoneSurface) seek(to time.Duration) { s.p.Seek(to) }

// setRate plays it faster or slower, as the source's own app lets it.
func (s *mobilePhoneSurface) setRate(r float64) { s.p.SetRate(r) }

func (s *mobilePhoneSurface) close() { s.p.Destroy() }
