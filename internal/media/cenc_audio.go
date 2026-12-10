//go:build android

package media

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/egoist/mygo/audio"
)

// cencSeekReader turns a cencPlan -- an HTTP CENC source whose moov is
// parsed and whose bytes decrypt per sample span -- into the io.ReadSeeker
// the phone's audio decoder wants. Every read opens the plan's in-process
// decrypted range (the same serve path the desktop proxy uses) and pulls it
// through a pipe, so the demuxer sees a plain progressive MP4.
type cencSeekReader struct {
	ctx  context.Context
	plan *cencPlan
	pos  int64
}

func (r *cencSeekReader) Read(p []byte) (int, error) {
	total := r.plan.totalSize
	if r.pos >= total {
		return 0, io.EOF
	}
	end := r.pos + int64(len(p)) - 1
	if end >= total {
		end = total - 1
	}
	rc, err := r.plan.openRange(r.ctx, r.pos, end)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	want := int(end - r.pos + 1)
	n, err := io.ReadFull(rc, p[:want])
	r.pos += int64(n)
	if err == io.ErrUnexpectedEOF {
		err = nil
	}
	if err == nil && r.pos >= total {
		err = io.EOF
	}
	if n == 0 && err == nil {
		err = io.EOF
	}
	return n, err
}

func (r *cencSeekReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		r.pos = offset
	case io.SeekCurrent:
		r.pos += offset
	case io.SeekEnd:
		r.pos = r.plan.totalSize + offset
	}
	if r.pos < 0 {
		r.pos = 0
	}
	if r.pos > r.plan.totalSize {
		r.pos = r.plan.totalSize
	}
	return r.pos, nil
}

// OpenAudioCENC plays a CENC-encrypted progressive MP4 stream on a phone:
// the same AudioTrack pipeline as OpenAudio, with the decryption plan laid
// over the HTTP source so the decoder receives clear bytes. key is the
// 16-byte AES content key (the fq spade envelope expansion).
func OpenAudioCENC(ctx context.Context, source string, opts StreamOptions, key []byte) (*Music, error) {
	if source == "" {
		return nil, errors.New("media: empty music address")
	}
	if len(key) != 16 {
		return nil, errors.New("media: CENC key must be 16 bytes")
	}
	client := opts.Client
	if client == nil {
		client = http.DefaultClient
	}
	plan, err := newCENCPlan(ctx, client, source, opts.Headers, key)
	if err != nil {
		return nil, err
	}
	// The decrypted range opens once a window, not once a packet: the demuxer
	// reads an Opus packet per offset, and a fetch each starves the mixer at
	// any speed above 1x.
	rc, err := newRangeCache(&cencSeekReader{ctx: context.Background(), plan: plan})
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
