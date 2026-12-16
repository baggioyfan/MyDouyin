//go:build windows

// hgframe is a one-off investigation tool: it resolves a Hongguo episode
// anonymously, saves the decrypted MP4 (the CENC proxy's output), decodes it
// with the same Media Foundation HEVC decoder the app uses, and reports the
// top rows of decoded pictures plus a PNG of one of them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"douyin/internal/hg"
	"douyin/internal/media"
)

func main() {
	ep := flag.String("ep", "", "Hongguo episode ID (empty: use a guest Discover episode)")
	dir := flag.String("dir", "", "output directory (empty: a new folder beside the temporary directory)")
	frames := flag.Int("frames", 60, "pictures to decode before the one kept")
	flag.Parse()

	out := *dir
	if out == "" {
		out = filepath.Join(os.TempDir(), fmt.Sprintf("hgframe-%d", time.Now().Unix()))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("mkdir", err)
	}
	fmt.Println("output dir:", out)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	client, err := hg.New(hg.Config{})
	if err != nil {
		fail("hongguo guest client", err)
	}
	stream, key, label, err := resolve(ctx, client, *ep)
	if err != nil {
		fail("resolve", err)
	}
	fmt.Printf("episode: %s rendition=%dx%d bitrate=%d cencKey=%dB\n", label, stream.Width, stream.Height, stream.Bitrate, len(key))

	url, closeRoute, err := media.ExposeProxy(ctx, stream.URL, media.StreamOptions{Client: client.MediaClient(), DecryptKey: key}, true)
	if err != nil {
		fail("cenc proxy", err)
	}
	defer closeRoute()

	mp4 := filepath.Join(out, "episode.mp4")
	size, err := download(ctx, url, mp4)
	if err != nil {
		fail("download decrypted mp4", err)
	}
	fmt.Printf("decrypted mp4: %s (%d bytes)\n", mp4, size)

	f, err := media.Open(mp4)
	if err != nil {
		fail("media.Open", err)
	}
	defer f.Close()
	v, err := f.Video()
	if err != nil {
		fail("file.Video", err)
	}

	var last image.Image
	for i := 0; i <= *frames; i++ {
		fr, err := v.Next()
		if err != nil {
			if i == 0 {
				fail("first picture", err)
			}
			fmt.Printf("decode stopped after %d pictures: %v\n", i, err)
			break
		}
		if fr.Image != nil {
			last = fr.Image
		}
	}
	if last == nil {
		fail("no picture", errors.New("decoder returned no image"))
	}

	b := last.Bounds()
	fmt.Printf("picture: %dx%d\n", b.Dx(), b.Dy())
	reportRows(last)

	fp := filepath.Join(out, "picture.png")
	fh, err := os.Create(fp)
	if err != nil {
		fail("create png", err)
	}
	if err := png.Encode(fh, last); err != nil {
		fail("encode png", err)
	}
	fh.Close()
	fmt.Println("picture saved:", fp)
}

func resolve(ctx context.Context, client *hg.Client, episode string) (hg.Stream, []byte, string, error) {
	var stream hg.Stream
	if episode != "" {
		s, k, err := playable(ctx, client, episode)
		if err == nil {
			return s, k, episode, nil
		}
		fmt.Printf("requested episode unavailable: %v; trying guest Discover\n", err)
	}
	var cursor string
	for ctx.Err() == nil {
		page, err := client.Discover(ctx, "推荐", cursor)
		if err != nil {
			return stream, nil, "", err
		}
		for _, series := range page.Items {
			if series.IsUpcoming() {
				continue
			}
			eps, err := client.ListEpisodes(ctx, series.ID)
			if err != nil {
				continue
			}
			for _, cand := range eps {
				if cand.ID == "" || cand.ID == episode {
					continue
				}
				s, k, err := playable(ctx, client, cand.ID)
				if err == nil {
					return s, k, cand.ID, nil
				}
			}
			if ctx.Err() != nil {
				break
			}
		}
		if !page.HasMore || page.Cursor == "" || page.Cursor == cursor {
			break
		}
		cursor = page.Cursor
	}
	return stream, nil, "", errors.New("no playable guest episode")
}

func playable(ctx context.Context, client *hg.Client, id string) (hg.Stream, []byte, error) {
	pb, err := client.ResolvePlayback(ctx, id)
	if err != nil {
		return hg.Stream{}, nil, err
	}
	key, err := hg.DecodeKeyHex(pb.KeyHex)
	if err != nil || len(key) != 16 {
		return hg.Stream{}, nil, errors.New("no cenc key")
	}
	if strings.TrimSpace(pb.AudioURL) != "" {
		return hg.Stream{}, nil, errors.New("split audio/video")
	}
	for _, s := range hg.OrderedStreams(pb, "", false) {
		if s.HLS || s.Dash || s.URL == "" {
			continue
		}
		return s, key, nil
	}
	return hg.Stream{}, nil, errors.New("no progressive mp4")
}

func download(ctx context.Context, url, path string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %s", resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return io.Copy(f, resp.Body)
}

// reportRows prints, for each run of consecutive rows, how much of the row is a
// green-only band (luma present, chroma missing: R and B near zero while G is
// well above it).
func reportRows(img image.Image) {
	b := img.Bounds()
	type rowStat struct{ green, flat int }
	stats := make([]rowStat, b.Dy())
	for y := 0; y < b.Dy(); y++ {
		var n, green int
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			r8, g8, b8 := int(r>>8), int(g>>8), int(bl>>8)
			n++
			if r8 < 10 && b8 < 10 && g8 > 50 {
				green++
			}
		}
		stats[y] = rowStat{green: green * 100 / max(1, n)}
	}
	start := -1
	var cur rowStat
	for y := 0; y <= len(stats); y++ {
		isGreen := y < len(stats) && stats[y].green > 80
		if isGreen {
			if start < 0 {
				start, cur = y, stats[y]
			}
			continue
		}
		if start >= 0 {
			fmt.Printf("green rows %d..%d (%d rows, %.2f%% of height) coverage~%d%%\n",
				start, y-1, y-start, float64(y-start)*100/float64(b.Dy()), cur.green)
			start = -1
		}
	}
	fmt.Println("row scan done")
}

func fail(stage string, err error) {
	fmt.Fprintf(os.Stderr, "%s failed: %v\n", stage, err)
	os.Exit(1)
}
