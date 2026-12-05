package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// #185: 红果's 外部播放 hands the episode to mpv where the built-in player got
// to, with the options 设置 holds (filled in by a preset),
// through the loopback proxy that decrypts it, and pauses the built-in one.
func TestHGHandoffOpensTheEpisodeInMpv(t *testing.T) {
	t.Parallel()
	const keyHex = "00112233445566778899aabbccddeeff"
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Protected: true, KeyHex: keyHex, Duration: 120 * time.Second, ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams: []hg.Stream{{Definition: "1080p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 1080}},
			}, nil
		},
	}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, 120*time.Second)
	var (
		lmu      sync.Mutex
		exposed  media.StreamOptions
		source   string
		launched []string
	)
	a.exposeStream = func(_ context.Context, src string, opts media.StreamOptions, vod bool) (string, func(), error) {
		lmu.Lock()
		defer lmu.Unlock()
		source, exposed = src, opts
		return "http://127.0.0.1:5000/s/tok/stream.mp4", func() {}, nil
	}
	a.launchExternalPlayer = func(p tvbox.ExternalPlayer, u, title string, _ map[string]string) error {
		_, args, err := tvbox.BuildExternalPlayerArgs(p, u, title, nil)
		lmu.Lock()
		defer lmu.Unlock()
		launched = args
		return err
	}
	a.ext.players, a.ext.scanned = []tvbox.ExternalPlayer{{ID: "mpv", Name: "mpv", Path: "/usr/bin/mpv"}}, true

	a.switchMode(modeHongguo)
	tt.Frame()
	a.hgOpenPlayer(hg.Series{ID: "ser-x", Title: "漫剧", EpisodeCount: 2}, []hg.Episode{
		{ID: "ep-1", Index: 1, Duration: 120 * time.Second},
		{ID: "ep-2", Index: 2, Duration: 120 * time.Second},
	}, 0)
	waitUntil(t, a, tt, "episode playing", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	mu.Lock()
	builtIn := (*opened)[0].player
	mu.Unlock()
	builtIn.setPos(65 * time.Second)

	// 设置 → 红果短剧: the first preset (RTX 超分 on Windows, Anime4K
	// elsewhere) fills 启动参数, which the settings keep.
	a.openSettings(settingsHongguo)
	tt.Frame()
	shot(t, tt, "ext-settings.png")
	rtx := extPresets(runtime.GOOS)[0]
	if err := tt.Click("填入"); err != nil {
		t.Fatalf("no preset to fill in: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if a.ext.args != rtx.args || a.current().ExtPlayerArgs != rtx.args {
		t.Fatalf("启动参数 %q, kept %q; want %q", a.ext.args, a.current().ExtPlayerArgs, rtx.args)
	}
	a.settingsOpen = false
	tt.Move(400, 400)
	tt.Frame()

	shot(t, tt, "ext-bar.png")
	if err := tt.Click("用 mpv 打开"); err != nil {
		t.Fatalf("外部播放: %v; %q", err, tt.Texts())
	}
	waitUntil(t, a, tt, "mpv launched", func() bool {
		lmu.Lock()
		defer lmu.Unlock()
		return launched != nil
	})
	want := append([]string{"--start=65"}, splitArgs(rtx.args)...)
	want = append(want, "--force-media-title=漫剧 第1集", "--", "http://127.0.0.1:5000/s/tok/stream.mp4")
	key, _ := hex.DecodeString(keyHex)
	lmu.Lock()
	defer lmu.Unlock()
	if !slices.Equal(launched, want) {
		t.Fatalf("mpv started with %q\nwant %q", launched, want)
	}
	if source != "https://cdn.example/ep-1.mp4" || !bytes.Equal(exposed.DecryptKey, key) {
		t.Fatalf("proxied %q with key %x", source, exposed.DecryptKey)
	}
	if !a.hg.player.paused || builtIn.Playing() {
		t.Fatal("the built-in player plays on beside mpv")
	}
}

func TestSplitArgsKeepsQuotes(t *testing.T) {
	got := splitArgs(`--glsl-shaders-append="~~/shaders/a b.glsl"  --fs`)
	if want := []string{"--glsl-shaders-append=~~/shaders/a b.glsl", "--fs"}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	if !strings.Contains(extPresets("darwin")[1].args, "/tmp/mpvsocket") {
		t.Fatal("SVP on macOS listens at /tmp/mpvsocket")
	}
}
