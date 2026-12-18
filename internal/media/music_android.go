//go:build android

package media

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	// The formats 喜马拉雅 hands out: MP3 (32/64) and MP4/AAC in an M4A
	// wrapper. FLAC and Ogg Vorbis register in their own packages and pull
	// their own modules; the streams never are either, so they stay away.
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
)

// A phone plays sound-only streams straight: mygo/audio decodes the file's
// bytes and feeds AudioTrack, no engine, no window, no proxy. The bytes come
// over the network as HTTP Range reads, so a seek asks the server for the
// part it needs instead of reading the file from its start -- the same deal
// the desktop's players get from their engines, built out of the two calls a
// CDN answers anyway.

// Music is the phone's sound-only player, the type 喜马拉雅's audio plays
// through. It mirrors the desktop Music's surface, which xmAudioPlayer asks
// for.
type Music struct {
	mu     sync.Mutex
	p      *audio.Player
	vol    float64
	muted  bool
	closed bool
}

// musicRangeReader is an io.ReadSeeker over an HTTP URL: every read lands at
// wherever the last seek put it, as a Range request. The size is learned from
// the first answer that says it (Content-Range on a ranged probe, or
// Content-Length on a plain one) and stands in for a Seek to the end, which
// the decoders ask for to find a file's tail.
type musicRangeReader struct {
	url    string
	header http.Header
	client *http.Client

	pos  int64
	size int64 // -1 until the server says
}

func newMusicRangeReader(ctx context.Context, source string, headers map[string]string, client *http.Client) (*musicRangeReader, error) {
	r := &musicRangeReader{url: source, header: http.Header{}, client: client, size: -1}
	for k, v := range headers {
		r.header.Set(k, v)
	}
	// One ranged probe: it answers the size and says whether the server
	// seeks at all. A server without Range still plays -- reads start from
	// the top -- but a seek to its end cannot learn a size, so decoders that
	// size the file that way give up, and the error says so.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	req.Header = r.header.Clone()
	req.Header.Set("Range", "bytes=0-0")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusPartialContent {
		if total, ok := contentRangeTotal(resp.Header.Get("Content-Range")); ok {
			r.size = total
		}
	} else if n := resp.ContentLength; n > 0 {
		r.size = n
	}
	return r, nil
}

// contentRangeTotal reads the size out of "bytes 0-0/12034".
func contentRangeTotal(v string) (int64, bool) {
	if i := strings.LastIndexByte(v, '/'); i >= 0 {
		if n, err := strconv.ParseInt(strings.TrimSpace(v[i+1:]), 10, 64); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

func (r *musicRangeReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.size >= 0 && r.pos >= r.size {
		return 0, io.EOF
	}
	req, err := http.NewRequest(http.MethodGet, r.url, nil)
	if err != nil {
		return 0, err
	}
	req.Header = r.header.Clone()
	req.Header.Set("Range", "bytes="+strconv.FormatInt(r.pos, 10)+"-")
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, errors.New("media: the audio server answered " + resp.Status)
	}
	total := 0
	for total < len(p) {
		n, rerr := resp.Body.Read(p[total:])
		total += n
		if rerr != nil {
			if rerr != io.EOF {
				err = rerr
			}
			break
		}
	}
	if total == 0 && err == nil {
		// The body answered nothing without an error: one more read of it
		// settles whether the stream is over.
		n, rerr := resp.Body.Read(p)
		total = n
		if rerr != nil && rerr != io.EOF {
			err = rerr
		}
	}
	r.pos += int64(total)
	if err == nil && r.size < 0 {
		// A plain 200 body ends when the connection does: the read that came
		// up short was the end, and the position now is the size.
		err = io.EOF
		r.size = r.pos
	}
	if err == io.EOF && r.size < 0 {
		r.size = r.pos
	}
	return total, err
}

func (r *musicRangeReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		r.pos = offset
	case io.SeekCurrent:
		r.pos += offset
	case io.SeekEnd:
		if r.size < 0 {
			if err := r.probeSize(); err != nil {
				return r.pos, err
			}
		}
		r.pos = r.size + offset
	}
	if r.pos < 0 {
		r.pos = 0
	}
	if r.size >= 0 && r.pos > r.size {
		r.pos = r.size
	}
	return r.pos, nil
}

// probeSize asks the first byte for the size, the way the opening probe did,
// for a seek to the end that arrives before any read said how long the file
// is.
func (r *musicRangeReader) probeSize() error {
	req, err := http.NewRequest(http.MethodGet, r.url, nil)
	if err != nil {
		return err
	}
	req.Header = r.header.Clone()
	req.Header.Set("Range", "bytes=0-0")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusPartialContent {
		if total, ok := contentRangeTotal(resp.Header.Get("Content-Range")); ok {
			r.size = total
			return nil
		}
	}
	if n := resp.ContentLength; n > 0 {
		r.size = n
		return nil
	}
	return errors.New("media: the audio server does not say how long the file is")
}

// OpenAudio plays a sound-only stream on a phone: the bytes stream in over
// Range reads, mygo/audio decodes them, and AudioTrack plays the PCM.
// OpenMusic is a 图文 post's scored slideshow. The desktop trims a segment
// out of the file; a phone keeps to the whole-stream player below and gives
// the slideshow nothing -- the same silent answer the stub made before the
// real AudioTrack backend existed.
func OpenMusic(context.Context, string, StreamOptions, time.Duration, time.Duration) (*Music, error) {
	return nil, ErrNoSystemPlayer
}

func OpenAudio(ctx context.Context, source string, opts StreamOptions) (*Music, error) {
	if source == "" {
		return nil, errors.New("media: empty music address")
	}
	client := opts.Client
	if client == nil {
		client = http.DefaultClient
	}
	r, err := newMusicRangeReader(ctx, source, opts.Headers, client)
	if err != nil {
		return nil, err
	}
	// One Range request per packet cannot feed the clock; a window can.
	rc, err := newRangeCache(r)
	if err != nil {
		return nil, err
	}
	p, err := audio.OpenStream(rc)
	if err != nil {
		return nil, err
	}
	p.SetLoop(false)
	p.SetPreservesPitch(true) // a speed change keeps the voice it speeds up
	return &Music{p: p, vol: 1}, nil
}

// OpenLiveAudio is the desktop's live radio (internet-radio MP3/AAC, live
// HLS), and the phone answers no: mygo/audio's decoders are built over an
// io.ReadSeeker -- the MP4 one seeks to the end for its size, the MP3 one
// seeks frame by frame -- so a stream with no length and no rewind has
// nothing they can stand on. Playing it here would need a sequential demuxer
// of our own, which the phone's 我的 views have no entry for yet. The callers
// treat ErrNoSystemPlayer as "this platform has no player", which is exactly
// what it is.
func OpenLiveAudio(context.Context, string, StreamOptions) (*Music, error) {
	return nil, ErrNoSystemPlayer
}

func (m *Music) apply() {
	if m.closed || m.p == nil {
		return
	}
	v := m.vol
	if m.muted {
		v = 0
	}
	m.p.SetVolume(v)
}

func (m *Music) Play() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return
	}
	m.apply()
	m.p.Play()
}

func (m *Music) Pause() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return
	}
	m.p.Pause()
}

func (m *Music) SetMuted(muted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.muted = muted
	m.apply()
}

func (m *Music) SetVolume(v float64) {
	if v != v || v > 1e308 || v < -1e308 { // NaN or inf
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vol = max(0, min(1, v))
	m.apply()
}

// SetLoudnessNorm is a no-op on the phone, as on Linux: the loudness tap
// rides the desktop's decoders, and 喜马拉雅's streams carry their own level.
func (m *Music) SetLoudnessNorm(on bool) {}

func (m *Music) Position() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return 0
	}
	return m.p.Position()
}

func (m *Music) Duration() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return 0
	}
	return m.p.Duration()
}

func (m *Music) Playing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return false
	}
	return m.p.Playing()
}

func (m *Music) Seek(at time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return
	}
	m.p.Seek(max(0, at))
}

func (m *Music) SetSpeed(rate float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return
	}
	m.p.SetSpeed(rate)
}

func (m *Music) Ended() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return false
	}
	return !m.p.Playing() && m.p.Position() >= m.p.Duration() && m.p.Duration() > 0
}

func (m *Music) Err() error {
	return audio.Err()
}

func (m *Music) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.p == nil {
		return
	}
	m.closed = true
	m.p.Close()
}
