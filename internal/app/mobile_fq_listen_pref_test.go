package app

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/fq"
)

// 听书的倍速与智能朗读音色记在设置里：下一次打开听书仍然是上次的倍速与音色，
// 没有记过的设置从 1x 与默认音色起步。
func TestMobileFQListenSpeedAndTonePersist(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	if a.listenSpeed != 1 || a.listenTone != "" {
		t.Fatalf("defaults: speed=%v tone=%q", a.listenSpeed, a.listenTone)
	}
	a.listenSpeed = 1.75
	a.listenTone = "7"
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.listenSpeed != 1.75 || next.listenTone != "7" {
		t.Fatalf("read back: speed=%v tone=%q", next.listenSpeed, next.listenTone)
	}
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), `"listenSpeed": 1.75`) || !strings.Contains(string(raw), `"listenTone": "7"`) {
		t.Fatalf("written: %s, %v", raw, err)
	}
	if got := next.current().ListenSpeed; got != 1.75 {
		t.Fatalf("current speed = %v, want 1.75", got)
	}

	// 越界与坏值夹回滑块的量程，0 读回默认 1x。
	for _, c := range []struct{ in, want float64 }{
		{0, fqListenSpeedDefault}, {math.NaN(), fqListenSpeedDefault},
		{-2, fqListenSpeedDefault},
		{0.1, fqListenSpeedMin},
		{9, fqListenSpeedMax},
		{1.6, 1.6},
	} {
		if got := normalizeListenSpeed(c.in); got != c.want {
			t.Fatalf("normalizeListenSpeed(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// 每次打开听书，会话取出设置里存下的倍速与音色；改倍速、换音色时记回设置。
func TestMobileFQListenSessionUsesSavedSpeedAndTone(t *testing.T) {
	resetMobileFQ(t)
	a := listenLayoutFixture(t)
	a.listenSpeed, a.listenTone = 1.6, "3"
	savedRead := mobFQRead
	mobFQRead = &mobFQReadPage{
		sourceID: fq.BuiltinSourceID,
		bookID:   "b1",
		title:    "夜的命名术",
		chapters: mobFQL.chapters,
		cur:      0,
	}
	t.Cleanup(func() { mobFQRead = savedRead })

	mobFQL.on, mobFQL.open = false, false
	a.mobileFQListenStart()
	if mobFQL.speed != 1.6 || mobFQL.tone != "3" {
		t.Fatalf("session took speed=%v tone=%q, want 1.6 / 3", mobFQL.speed, mobFQL.tone)
	}

	a.mobileFQListenSetSpeed(2.0)
	if mobFQL.speed != 2.0 || a.listenSpeed != 2.0 {
		t.Fatalf("speed not remembered: session=%v settings=%v", mobFQL.speed, a.listenSpeed)
	}
	a.mobileFQListenUseTone("5")
	if a.listenTone != "5" || mobFQL.tone != "5" {
		t.Fatalf("tone not remembered: session=%q settings=%q", mobFQL.tone, a.listenTone)
	}
}

// 横屏的左侧控制台能上下滚动：矮屏幕上倍速落在折叠之下，滚动后进入视野。
func TestMobileFQListenLandscapeConsoleScrolls(t *testing.T) {
	resetMobileFQ(t)
	a := listenLayoutFixture(t)
	const w, h float32 = 900, 260
	tt := drawListenFrames(t, a, w, h)

	before, ok := tt.Find("倍速")
	if !ok {
		t.Fatalf("console missing 倍速: %v", tt.Texts())
	}
	if before.Y+before.H <= h {
		t.Fatalf("short screen did not push 倍速 below the fold: %+v (h=%v)", before, h)
	}
	tt.Move(w*0.15, h/2)
	tt.Frame()
	tt.Scroll(w*0.15, h/2, 0, 120)
	for range 4 {
		tt.Frame()
	}
	if mobFQL.ctlScroll.Y <= 0 {
		t.Fatalf("console did not take the scroll: %+v", mobFQL.ctlScroll)
	}
	after, ok := tt.Find("倍速")
	if !ok {
		t.Fatalf("console lost 倍速 after scrolling: %v", tt.Texts())
	}
	if !(after.Y < before.Y) || after.Y+after.H > h+1 {
		t.Fatalf("console did not scroll 倍速 into view: before=%+v after=%+v h=%v", before, after, h)
	}
}
