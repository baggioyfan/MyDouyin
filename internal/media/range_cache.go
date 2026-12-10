package media

import (
	"io"
	"sync"
)

// rangeWindow is how many bytes one fetch asks for. The audio decoders read a
// packet at a time -- an Opus packet is 20 ms, a few hundred bytes -- and every
// packet at its own offset went out as its own Range request. One round trip
// per packet cannot keep up with the clock even at 1x, and at 3x the voice
// starved: the mixer fills the gap with silence, which the ear hears as a
// stutter. A quarter megabyte holds half a minute of speech, and the whole of
// a chapter's gaps comes down to a handful of requests -- each small enough to
// come back well inside what the stream decodes ahead of the voice.
const rangeWindow = 256 << 10

// rangeCache reads a range-shaped source through one read-ahead window, and
// answers io.ReaderAt from it: the MP4 demuxer asks for each packet at its own
// offset, in order, so a sequential window serves them all from memory.
// Sources without ReaderAt would otherwise be wrapped by the demuxer itself
// and seeked per packet.
type rangeCache struct {
	mu   sync.Mutex
	src  io.ReadSeeker
	size int64
	pos  int64 // where Read is

	base int64 // the file offset of data[0]; -1 while empty
	data []byte
}

func newRangeCache(src io.ReadSeeker) (*rangeCache, error) {
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return &rangeCache{src: src, size: size, base: -1}, nil
}

// fill makes the window hold off. A read just past the window's end -- the
// usual case, the next packet -- moves it on by one window, fetched whole.
func (r *rangeCache) fill(off int64) error {
	if r.base >= 0 && off >= r.base && off < r.base+int64(len(r.data)) {
		return nil
	}
	if off >= r.size {
		return io.EOF
	}
	n := int64(rangeWindow)
	if rest := r.size - off; rest < n {
		n = rest
	}
	if _, err := r.src.Seek(off, io.SeekStart); err != nil {
		return err
	}
	if int64(cap(r.data)) < n {
		r.data = make([]byte, n)
	}
	r.data = r.data[:n]
	got, err := io.ReadFull(r.src, r.data)
	r.base, r.data = off, r.data[:got]
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		r.base = -1
		return err
	}
	if got == 0 {
		return io.EOF
	}
	return nil
}

// readAt is ReadAt without the lock.
func (r *rangeCache) readAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	got := 0
	for got < len(p) {
		at := off + int64(got)
		if err := r.fill(at); err != nil {
			if err == io.EOF {
				return got, io.EOF
			}
			return got, err
		}
		n := copy(p[got:], r.data[at-r.base:])
		got += n
	}
	return got, nil
}

func (r *rangeCache) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	n, err := r.readAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *rangeCache) ReadAt(p []byte, off int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if off < 0 {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	return r.readAt(p, off)
}

func (r *rangeCache) Seek(offset int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch whence {
	case io.SeekStart:
		r.pos = offset
	case io.SeekCurrent:
		r.pos += offset
	case io.SeekEnd:
		r.pos = r.size + offset
	}
	if r.pos < 0 {
		r.pos = 0
	}
	if r.pos > r.size {
		r.pos = r.size
	}
	return r.pos, nil
}
