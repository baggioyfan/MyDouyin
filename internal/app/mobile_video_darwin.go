//go:build darwin

package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
)

// mobileMakeSurface opens the stream for AVPlayerLayer, as the desktop's stage
// does (OpenNative + newNativePlayer), and not through the pixel path: these
// streams decode for a layer but send the app no frames, so the pixel path
// sits waiting for a picture that never comes.
//
// The URL is the proxy's, with the source's headers, its HLS rewrite and its
// CENC decryption already folded in -- exactly what the phone's MediaPlayer
// reads, so what plays here is what plays on a handset.
//
// Waiting for the item to be ready takes seconds, and doing it on the frame's
// goroutine froze the whole window on 正在解析播放地址, so this returns at once
// and the surface comes back through mobilePlayAdopt.
func mobileMakeSurface(a *app, url string, opts media.StreamOptions, gen int) {
	if a.win == nil {
		a.mobilePlayAdopt(gen, nil, errNoMobilePlayer)
		return
	}
	go func() {
		live, err := media.OpenNativeWithOptions(context.Background(), url, opts, true)
		if err != nil {
			a.post(func() { a.mobilePlayAdopt(gen, nil, err) })
			return
		}
		p, err := newNativePlayer(live, false)
		if err != nil {
			live.Close()
			a.post(func() { a.mobilePlayAdopt(gen, nil, err) })
			return
		}
		p.Play()
		a.post(func() { a.mobilePlayAdopt(gen, &mobileDeskSurface{a: a, p: p}, nil) })
	}()
}

type mobileDeskSurface struct {
	a *app
	p *streamPlayer
}

func (s *mobileDeskSurface) view(c *ui.Context) ui.Element {
	return s.a.mainVideo.video(c, s.p, true, ui.Element{}, 0).Fill()
}

func (s *mobileDeskSurface) toggle() {
	if s.p.Playing() {
		s.p.Pause()
		return
	}
	s.p.Play()
}

func (s *mobileDeskSurface) playing() bool { return s.p.Playing() }

// ended is where a stream that has played to its last frame sits: the preview
// has no flag of its own, so the clock says it.
func (s *mobileDeskSurface) ended() bool {
	d := s.p.live.Duration()
	if d <= 0 || s.p.Playing() {
		return false
	}
	return s.p.live.Position() >= d-300*time.Millisecond
}

func (s *mobileDeskSurface) position() (time.Duration, time.Duration) {
	return s.p.live.Position(), s.p.live.Duration()
}

// seek goes to a position, as the desktop's stage does: 继续播放 lands on the
// second the last watch stopped at, and a changed definition lands where the
// one before it had got to. The preview plays through the native player, which
// seeks by itself.
func (s *mobileDeskSurface) seek(to time.Duration) {
	if s.p.live != nil && to > 0 {
		s.p.live.Seek(to)
	}
}

func (s *mobileDeskSurface) close() { s.p.Close() }
