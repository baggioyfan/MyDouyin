package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMobilePlayerShot renders the player's chrome -- its 选集 sheet, its 倍速
// menu and the page that lists a series' episodes -- upright and on its side,
// for a look by eye. It runs only with DY_MOB_SHOT=dir, as the hub's shots do:
// there is no handset in a test, and the surfaces here are painted boxes.
func TestMobilePlayerShot(t *testing.T) {
	dir := os.Getenv("DY_MOB_SHOT")
	if dir == "" {
		t.Skip("no DY_MOB_SHOT")
	}
	savedMob, savedPal := mob, pal
	t.Cleanup(func() {
		mob, pal = savedMob, savedPal
		mobPlay.mu.Lock()
		mobPlay.open, mobPlay.surface, mobPlay.url = false, nil, ""
		mobPlay.eps, mobPlay.ep, mobPlay.drawer = nil, 0, false
		mobPlay.rateOpen, mobPlay.qualOpen = false, false
		mobPlay.mu.Unlock()
		mobPick = nil
	})
	a := &app{mode: modeHongguo}
	a.posted = make(chan func(), 64)

	eps := mobileSeriesRefs(24, func(int) {})
	surf := &shotSurface{at: 42 * time.Second, dur: 6 * time.Minute, plays: true}
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.surface = true, surf
	mobPlay.url = "loopback"
	mobPlay.title, mobPlay.sub = "总裁的替嫁新娘", "第 12 集 · 06:00"
	mobPlay.eps, mobPlay.ep, mobPlay.drawer = eps, 11, true
	mobPlay.chrome, mobPlay.chromeAt = true, time.Now()
	mobPlay.rate, mobPlay.rateOpen = 1.5, false
	mobPlay.mu.Unlock()

	page := func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() { a.mobilePlayerPage(c) })
	}
	shot := func(name string, w, h float32) {
		mob.w, mob.h = w, h
		tt := ui.NewTester(page, int(w), int(h))
		tt.Frame()
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	shot("mob-player-upright.png", 414, 896)
	shot("mob-player-landscape.png", 896, 414)

	// 倍速 open, for the sheet above it to be compared with: the two are one
	// menu family.
	mobPlay.mu.Lock()
	mobPlay.drawer, mobPlay.rateOpen = false, true
	mobPlay.mu.Unlock()
	shot("mob-player-rates.png", 414, 896)

	// 选集 on a page of its own, as a series' page draws it.
	mobPlay.mu.Lock()
	mobPlay.open, mobPlay.rateOpen = false, false
	mobPlay.mu.Unlock()
	mobPick = &mobPickPage{title: "总裁的替嫁新娘", sub: "2024 · 都市 · 105 集", eps: eps}
	t.Cleanup(func() { mobPick = nil })
	mob.w, mob.h = 414, 896
	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(mobInk).Children(func() { a.mobilePickView(c, mobPick) })
	}, 414, 896)
	tt.Frame()
	out, err := os.Create(filepath.Join(dir, "mob-pick-page.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// shotSurface is a player that paints a box: the phone's surface is the
// platform's, which a test cannot build.
type shotSurface struct {
	at, dur time.Duration
	plays   bool
}

func (s *shotSurface) view(c *ui.Context) ui.Element {
	return ui.Box(c).Fill().Background(ui.Hex("#1b1b20"))
}
func (s *shotSurface) toggle()                                  {}
func (s *shotSurface) playing() bool                            { return s.plays }
func (s *shotSurface) ended() bool                              { return false }
func (s *shotSurface) position() (time.Duration, time.Duration) { return s.at, s.dur }
func (s *shotSurface) seek(time.Duration)                       {}
func (s *shotSurface) setRate(float64)                          {}
func (s *shotSurface) close()                                   {}
