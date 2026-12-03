//go:build !darwin && !windows

package media

import (
	"context"
	"errors"
	"image"
	"time"

	"github.com/egoist/mygo/ui"
)

// The platforms this file is for -- a phone -- build none of the desktop's
// decoders. What a phone plays through is its own player: internal/app hands
// the loopback URL that ExposeProxy returns to Android's MediaPlayer / iOS's
// AVPlayer (mobile_video_mobile.go), and only the proxy part of this package
// runs there. That proxy is platform-neutral, which is the whole point of the
// split -- the 17k lines of DASH/CENC/SABR bridging above run unchanged.
//
// Everything below exists so that the app's shared code, which is written
// against the desktop's API, compiles on a phone without dragging AVFoundation
// or Media Foundation in. Every entry point says so rather than pretending:
// a caller that reaches one has asked the wrong layer for a picture.
//
// The two constants are the ones that carry meaning:
//
//	NativeAvailable  false -- never ask for a layer or a pixel stream; the
//	                 phone's player owns the screen, not this package.
//	PreferH264       true  -- phone hardware decodes H.264 everywhere; the
//	                 stream pickers upstream read this and comply.

const (
	// NativeAvailable is false: no native layer exists to draw into.
	NativeAvailable = false
	// PreferH264 asks the stream pickers for H.264, which every phone decodes.
	PreferH264 = true

	// How a live FLV's first HLS playlist starts (flv_fmp4.go, #41). The two
	// desktop players need different answers -- AVPlayer wants 2 s held after
	// the start point, Media Foundation wants 3 s of segments behind it -- and
	// a phone is not one of them: Android's HLS reader wants a few segments to
	// fill its buffer and can start at the edge, so it takes Media
	// Foundation's numbers, which is also the lower latency of the two.
	fragStartBack = 3000 // ms: start 3 s behind the newest keyframe
	fragStartHold = 0    // ms: publish as soon as there is a fragment
)

// ErrNoSystemPlayer is what every decoder here answers with.
var ErrNoSystemPlayer = errors.New("media: this platform plays video through its own player, not through internal/media")

// SupportsHEVCHardware and SupportsAV1Hardware are what the stream pickers ask
// before offering a codec at all. This package cannot probe a phone's decoders
// -- it does not own the player -- and PreferH264 above already asks for H.264,
// which every phone decodes: answer no rather than guess yes.
func SupportsHEVCHardware() bool { return false }
func SupportsAV1Hardware() bool  { return false }

// Live is the desktop player's handle. On a phone nothing opens one.
type Live struct{}

func OpenLiveWithOptions(context.Context, string, StreamOptions) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func OpenVideo(context.Context, string, map[string]string) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func OpenNative(context.Context, string, map[string]string, bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func OpenVideoWithOptions(context.Context, string, StreamOptions) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func OpenNativeWithOptions(context.Context, string, StreamOptions, bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func (l *Live) Play()                          {}
func (l *Live) Pause()                         {}
func (l *Live) SetSpeed(float64)               {}
func (l *Live) SetMuted(bool)                  {}
func (l *Live) SetVolume(float64)              {}
func (l *Live) SetLoop(bool)                   {}
func (l *Live) Sync()                          {}
func (l *Live) Player() *ui.VideoPlayer        { return nil }
func (l *Live) Position() time.Duration        { return 0 }
func (l *Live) Duration() time.Duration        { return 0 }
func (l *Live) UntilEnd() time.Duration        { return 0 }
func (l *Live) Seeking() bool                  { return false }
func (l *Live) Seek(time.Duration)             {}
func (l *Live) Rewind() error                  { return ErrNoSystemPlayer }
func (l *Live) UsePixels() error               { return ErrNoSystemPlayer }
func (l *Live) NewLayer() (*Layer, error)      { return nil, ErrNoSystemPlayer }
func (l *Live) WaitReady() (int, int, error)   { return 0, 0, ErrNoSystemPlayer }
func (l *Live) Frame() (ui.VideoFrame, error)  { return ui.VideoFrame{}, ErrNoSystemPlayer }
func (l *Live) Next() (ui.VideoFrame, error)   { return ui.VideoFrame{}, ErrNoSystemPlayer }
func (l *Live) Snapshot() (*image.RGBA, error) { return nil, ErrNoSystemPlayer }
func (l *Live) Close() error                   { return nil }

// Loudness levelling (issue #21) is driven by the desktop engine that plays the
// sound. On a phone the URL goes to MediaPlayer, which mixes its own audio, so
// there is nothing here to level -- the calls are taken and ignored.
func (l *Live) SetLoudnessNorm(bool)         {}
func (l *Live) SetLoudnessMeta(LoudnessMeta) {}

// Layer is a native view placed in the window; a phone's player draws itself.
type Layer struct{}

func (v *Layer) Place(uintptr, float64, float64, float64, float64, bool) error {
	return ErrNoSystemPlayer
}

func (v *Layer) PlaceIn(uintptr, ui.Rect, ui.Rect, bool, float32) error {
	return ErrNoSystemPlayer
}

func (v *Layer) Ready() bool             { return false }
func (v *Layer) VisibleIn(uintptr) bool  { return false }
func (v *Layer) AttachedTo(uintptr) bool { return false }
func (v *Layer) Hidden() bool            { return true }
func (v *Layer) Hide(uintptr)            {}
func (v *Layer) Close()                  {}

// File is a local file the desktop decodes itself.
type File struct{}

func Open(string) (*File, error) { return nil, ErrNoSystemPlayer }

func (f *File) Close()                        {}
func (f *File) Video() (*VideoDecoder, error) { return nil, ErrNoSystemPlayer }
func (f *File) Audio() (*AudioDecoder, error) { return nil, ErrNoSystemPlayer }

// VideoDecoder is a frame source off a local file.
type VideoDecoder struct{}

func (v *VideoDecoder) Rewind() error                { return ErrNoSystemPlayer }
func (v *VideoDecoder) RewindTo(time.Duration) error { return ErrNoSystemPlayer }
func (v *VideoDecoder) Next() (ui.VideoFrame, error) { return ui.VideoFrame{}, ErrNoSystemPlayer }
func (v *VideoDecoder) Close() error                 { return nil }

// AudioDecoder is a sample source off a local file.
type AudioDecoder struct{}

func (a *AudioDecoder) SampleRate() int             { return 48000 }
func (a *AudioDecoder) Channels() int               { return 2 }
func (a *AudioDecoder) Len() int64                  { return 0 }
func (a *AudioDecoder) SetPosition(int64) error     { return ErrNoSystemPlayer }
func (a *AudioDecoder) Read([]float32) (int, error) { return 0, ErrNoSystemPlayer }
func (a *AudioDecoder) Close() error                { return nil }

// Music is a 图文 post's music (album.go). Windows and macOS play it through
// their own audio stack; a phone's player would own it, but nothing here has
// one, so opening it says so and the slideshow shows silent.
type Music struct{}

func OpenMusic(context.Context, string, StreamOptions, time.Duration, time.Duration) (*Music, error) {
	return nil, ErrNoSystemPlayer
}

func (m *Music) Play()                   {}
func (m *Music) Pause()                  {}
func (m *Music) Playing() bool           { return false }
func (m *Music) SetMuted(bool)           {}
func (m *Music) SetVolume(float64)       {}
func (m *Music) SetLoudnessNorm(bool)    {}
func (m *Music) Position() time.Duration { return 0 }
func (m *Music) Duration() time.Duration { return 0 }
func (m *Music) Err() error              { return ErrNoSystemPlayer }
func (m *Music) Close()                  {}

// WarmVideo is a stream preloaded ahead of a tap. The phone's player does its
// own buffering, so this keeps the call shape and nothing else.
type WarmVideo struct {
	source string
	opts   StreamOptions
}

func PreloadVideo(source string, headers map[string]string) *WarmVideo {
	return &WarmVideo{source: source, opts: StreamOptions{Headers: headers}}
}

func PreloadStream(_ context.Context, source string, opts StreamOptions) *WarmVideo {
	return &WarmVideo{source: source, opts: opts}
}

func (w *WarmVideo) Open() (*Live, error) { return nil, ErrNoSystemPlayer }

func (w *WarmVideo) OpenContext(context.Context, bool) (*Live, error) {
	return nil, ErrNoSystemPlayer
}

func (w *WarmVideo) Close() {}
