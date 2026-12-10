package media

import (
	"bytes"
	"io"
	"testing"
)

// windowCountReader is an io.ReadSeeker over bytes that counts the fetches its
// reads make: one per Seek-then-read run, as the range sources make one
// request per run.
type windowCountReader struct {
	b     []byte
	pos   int64
	fetch int
}

func (r *windowCountReader) Read(p []byte) (int, error) {
	if r.pos >= int64(len(r.b)) {
		return 0, io.EOF
	}
	r.fetch++
	n := copy(p, r.b[r.pos:])
	r.pos += int64(n)
	return n, nil
}

func (r *windowCountReader) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		r.pos = off
	case io.SeekCurrent:
		r.pos += off
	case io.SeekEnd:
		r.pos = int64(len(r.b)) + off
	}
	return r.pos, nil
}

func testData(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	return b
}

// A chapter's worth of packet-sized reads must not cost a fetch each: the
// window serves them from one.
func TestRangeCacheFetchesOncePerWindow(t *testing.T) {
	data := testData(4 * rangeWindow)
	src := &windowCountReader{b: data}
	c, err := newRangeCache(src)
	if err != nil {
		t.Fatal(err)
	}
	// Three windows of 20 ms Opus packets, 300 bytes each: three fetches.
	packet := make([]byte, 300)
	for off := int64(0); off+300 <= 3*rangeWindow; off += 300 {
		if _, err := c.ReadAt(packet, off); err != nil {
			t.Fatalf("ReadAt(%d): %v", off, err)
		}
		want := data[off : off+300]
		if !bytes.Equal(packet, want) {
			t.Fatalf("ReadAt(%d) gave wrong bytes", off)
		}
	}
	if src.fetch != 3 {
		t.Fatalf("fetches = %d, want 3 (one per window)", src.fetch)
	}
}

// The demuxer also seeks around the file: a read inside the window costs
// nothing, one outside moves the window there.
func TestRangeCacheReadAtBackAndForth(t *testing.T) {
	data := testData(2*rangeWindow + 100)
	src := &windowCountReader{b: data}
	c, err := newRangeCache(src)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	if _, err := c.ReadAt(buf, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadAt(buf, 5000); err != nil {
		t.Fatal(err)
	}
	if src.fetch != 1 {
		t.Fatalf("fetches within one window = %d, want 1", src.fetch)
	}
	if _, err := c.ReadAt(buf, rangeWindow+1234); err != nil {
		t.Fatal(err)
	}
	if src.fetch != 2 {
		t.Fatalf("fetches after crossing = %d, want 2", src.fetch)
	}
	if !bytes.Equal(buf, data[rangeWindow+1234:rangeWindow+1234+64]) {
		t.Fatal("bytes after the window moved are wrong")
	}
}

// A short file fills its window short, and the end reads as io.EOF.
func TestRangeCacheEndsShort(t *testing.T) {
	data := testData(1000)
	c, err := newRangeCache(&windowCountReader{b: data})
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 400)
	if _, err := c.ReadAt(buf, 800); err != io.EOF {
		t.Fatalf("ReadAt past the end: err = %v, want io.EOF", err)
	}
	if !bytes.Equal(buf[:200], data[800:]) {
		t.Fatal("ReadAt past the end did not return the short read")
	}
	if _, err := c.ReadAt(buf, 1000); err != io.EOF {
		t.Fatalf("ReadAt at the end: err = %v, want io.EOF", err)
	}
}

// Read walks the file from its position, and Seek moves it.
func TestRangeCacheReadAndSeek(t *testing.T) {
	data := testData(3 * rangeWindow)
	c, err := newRangeCache(&windowCountReader{b: data})
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 100)
	if _, err := c.Read(buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf, data[:100]) {
		t.Fatal("Read at the start gave wrong bytes")
	}
	if _, err := c.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if n, err := c.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("Read at the end: n=%d err=%v, want 0, io.EOF", n, err)
	}
	if at, err := c.Seek(rangeWindow+7, io.SeekStart); err != nil || at != rangeWindow+7 {
		t.Fatalf("Seek = %d, %v", at, err)
	}
	if _, err := c.Read(buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf, data[rangeWindow+7:rangeWindow+7+100]) {
		t.Fatal("Read after Seek gave wrong bytes")
	}
}
