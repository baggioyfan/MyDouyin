//go:build android || (!darwin && !windows && !linux)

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
// The constants that carry meaning:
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
)

// ErrNoSystemPlayer is what every decoder here answers with.
var ErrNoSystemPlayer = errors.New("media: this platform plays video through its own player, not through internal/media")

// The live-FLV fragStart numbers, SupportsHEVCHardware and SupportsAV1Hardware
// live in platform_other.go: one stub per concern, so a fork tweak touches
// exactly one file.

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
func (l *Live) StoodStill() time.Duration      { return 0 }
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

// MKVTracks and MKVSubtitleAt answer empty: the stub player never decodes an
// MKV's embedded tracks, so tv_player's provider finds neither a track list
// nor subtitle text. The real players take the pair from mkv_live.go /
// mkv_tracks.go.
func (l *Live) MKVTracks() ([]AudioTrack, uint64, []SubtitleTrack) { return nil, 0, nil }

func (l *Live) MKVSubtitleAt(uint64, time.Duration) string { return "" }

// MKVSubtitlePicture answers nothing, as MKVSubtitleAt does: the stub player
// never decodes a PGS picture track.
func (l *Live) MKVSubtitlePicture(uint64, time.Duration) (*SubtitlePicture, time.Duration, bool) {
	return nil, 0, false
}

// MKVSubtitleCues answers empty like MKVSubtitleAt: the stub player never
// decodes an MKV's embedded subtitle track, so nothing is queued here.
func (l *Live) MKVSubtitleCues(uint64) []SubtitleCue { return nil }

// BytesProgress reports nothing downloaded: a phone's player streams its own
// URL and the desktop byte meter has no counterpart here.
func (l *Live) BytesProgress() (int64, time.Time) { return 0, time.Time{} }

// Ended answers false: the stub player never reports completion.
func (l *Live) Ended() bool { return false }

// DelayBuffering answers false: the playback delay (live_delay) lives in the
// desktop loopback engine, and a phone's stub player never buffers behind the
// live edge.
func (l *Live) DelayBuffering() bool { return false }

// Window answers 0, 0: DVR rewinding lives in the desktop loopback engine
// (live_delay_desktop.go), and the stub player has no seekable window.
func (l *Live) Window() (start, end time.Duration) { return 0, 0 }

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

func (v *Layer) PlaceIn(uintptr, ui.Rect, ui.Rect, bool, float32, int) error {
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

// 0.3.13's playback asks its engine how it really is: whether a preloaded
// head can still be handed over, whether it came through the Source Reader,
// and whether the loopback proxy is being quietly blocked. The phone's engine
// is the platform's own player, so none of these exist here and every answer
// is the flat one.
func (l *Live) CanPreload(time.Duration, time.Duration) bool    { return false }
func (l *Live) UsedSourceReader() bool                          { return false }
func (l *Live) LoopbackMediaUnreached() bool                    { return false }
func (l *Live) LoopbackStallDiagnostic(string) (string, string) { return "", "" }
func (l *Live) SourcePlayer() *SourcePlayer                     { return nil }
func (w *WarmVideo) Ready() bool                                { return false }

// SourcePlayer is the Source Reader's engine, a desktop decoder. The phone
// never has one, but the engine's type switch still names the type and takes
// a nil from SourcePlayer above, so a shell that can never exist stands in
// for it.
type SourcePlayer struct{}

func (p *SourcePlayer) Draw(c *ui.Context) ui.Element { return ui.Box(c) }
func (p *SourcePlayer) Play()                         {}
func (p *SourcePlayer) Pause()                        {}
func (p *SourcePlayer) Playing() bool                 { return false }
func (p *SourcePlayer) Close()                        {}
func (p *SourcePlayer) Err() error                    { return nil }
func (p *SourcePlayer) Size() (int, int)              { return 0, 0 }
func (p *SourcePlayer) Position() time.Duration       { return 0 }
func (p *SourcePlayer) Duration() time.Duration       { return 0 }
func (p *SourcePlayer) PictureCount() uint64          { return 0 }
func (p *SourcePlayer) Ready() bool                   { return false }
func (p *SourcePlayer) Ended() bool                   { return false }
func (p *SourcePlayer) Buffering() bool               { return false }
func (p *SourcePlayer) Muted() bool                   { return false }
func (p *SourcePlayer) Seek(at time.Duration)         {}
func (p *SourcePlayer) CurrentImage() *image.RGBA     { return nil }
