package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMobilePipKeepsThePictureAlone pins what the player page draws in
// picture in picture: the small window is the video alone -- no title bar,
// no foot, no pause mark, no sheets -- while the foot still offers 小窗 on
// the phone's frame, and the key takes a tap.
func TestMobilePipKeepsThePictureAlone(t *testing.T) {
	defer swipeStart(852)()
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.surface, mobPlay.title, mobPlay.sub = false, nil, "", ""
		mobPlay.drawer, mobPlay.rateOpen, mobPlay.qualOpen = false, false, false
		mobPlay.mu.Unlock()
	})
	mob.w, mob.h = 393, 852

	surf := &shotSurface{at: 10 * time.Second, dur: 60 * time.Second, plays: false}
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.surface = true, surf
	mobPlay.title, mobPlay.sub = "一条视频", "00:30"
	mobPlay.mu.Unlock()

	pip := false
	a := &app{mobilePipFn: func() bool { return pip }}
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() {
			a.mobilePlayerPage(c)
		})
	}, 393, 852)

	// Not in picture in picture: the paused player shows its chrome, the
	// foot with 小窗 among its keys, and the key takes a tap.
	tt.Frame()
	if !tt.HasText("小窗") {
		t.Fatalf("the foot has no 小窗 key: %q", tt.Texts())
	}
	if !tt.HasText("锁屏") {
		t.Fatalf("the foot is missing without picture in picture: %q", tt.Texts())
	}
	if err := tt.Click("小窗"); err != nil {
		t.Fatalf("the 小窗 key takes no tap: %v", err)
	}

	// In picture in picture the page is the picture alone.
	pip = true
	tt.Frame()
	for _, gone := range []string{"小窗", "锁屏", "一条视频", "00:30"} {
		if tt.HasText(gone) {
			t.Errorf("picture in picture still shows %q: %q", gone, tt.Texts())
		}
	}
}
