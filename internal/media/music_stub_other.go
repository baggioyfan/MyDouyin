//go:build !darwin && !windows && !linux && !android

package media

// Music is a 图文 post's music (album.go). Windows and macOS play it through
// their own audio stack and android through AudioTrack (music_android.go);
// these leftovers answer no and the slideshow shows silent.
import "context"
import "time"

type Music struct{}

func OpenMusic(context.Context, string, StreamOptions, time.Duration, time.Duration) (*Music, error) {
	return nil, ErrNoSystemPlayer
}

// OpenAudio and OpenLiveAudio are the desktop's file and live-stream players;
// these leftovers have neither, and say so rather than fail to build.
func OpenAudio(context.Context, string, StreamOptions) (*Music, error) {
	return nil, ErrNoSystemPlayer
}

func OpenLiveAudio(context.Context, string, StreamOptions) (*Music, error) {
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
