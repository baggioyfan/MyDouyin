package app

import (
	"testing"

	"github.com/egoist/mygo"

	"douyin/internal/hg"
)

// 移动网络清晰度上限: the chip row's tiers, and that a cap only changes the
// start quality while the connection is metered.
func TestMobileDataCap(t *testing.T) {
	for _, v := range []int{0, 1080, 720, 480} {
		if got := mobileDataCapValid(v); got != v {
			t.Fatalf("mobileDataCapValid(%d) = %d, want %d", v, got, v)
		}
	}
	if got := mobileDataCapValid(360); got != 0 {
		t.Fatalf("mobileDataCapValid(360) = %d, want 0", got)
	}
	if got := mobileDataCapIndex(720); got != 2 {
		t.Fatalf("mobileDataCapIndex(720) = %d, want 2", got)
	}

	setNet := func(metered bool) {
		mobNetMu.Lock()
		mobNetCur = mygo.NetworkStatus{Online: true, Metered: metered}
		mobNetMu.Unlock()
	}
	defer setNet(false)

	a := &app{mobileDataMaxHeight: 720}
	setNet(false)
	if a.mobileDataCap() != 0 || a.mobileStartQuality() != "" || a.mobileStartQN() != 0 {
		t.Fatal("a cap applied on an unmetered connection")
	}

	setNet(true)
	if a.mobileStartQuality() != "720P" || a.mobileStartQN() != 64 || a.mobileYTHeight() != 720 {
		t.Fatalf("metered 720 cap: dy=%q bili=%d yt=%d", a.mobileStartQuality(), a.mobileStartQN(), a.mobileYTHeight())
	}
	pb := hg.Playback{Streams: []hg.Stream{
		{Definition: "1080P", Height: 1080},
		{Definition: "720P", Height: 720},
		{Definition: "540P", Height: 540},
	}}
	if got := a.mobileHGStartQuality(pb); got != "720P" {
		t.Fatalf("mobileHGStartQuality = %q, want 720P", got)
	}
	a.mobileDataMaxHeight = 480
	if got := a.mobileStartQuality(); got != "540P" {
		t.Fatalf("480 cap dy quality = %q, want 540P", got)
	}
	if got := a.mobileHGStartQuality(pb); got != "540P" {
		t.Fatalf("mobileHGStartQuality under 480 = %q, want 540P", got)
	}
	a.mobileDataMaxHeight = 0
	if got := a.mobileDataCap(); got != 0 {
		t.Fatalf("不限 cap = %d, want 0", got)
	}
}
