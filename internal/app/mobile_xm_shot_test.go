package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/xm"
)

// TestMobileXmShots renders 喜马拉雅's phone roots at the sizes a handset is
// held in: a phone upright, a small phone, and the tablet on its side. It runs
// only with DY_MOB_SHOT_XM=dir, as the other shot tests do -- there is no
// service in a test, only the fake one, and the covers are never fetched.
func TestMobileXmShots(t *testing.T) {
	dir := os.Getenv("DY_MOB_SHOT_XM")
	if dir == "" {
		t.Skip("no DY_MOB_SHOT_XM")
	}
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })

	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 256),
		settingsFile: filepath.Join(t.TempDir(), "Douyin", "settings.json"),
		volume:       0.8,
		newXMService: func(xm.Config) xm.Service {
			f := newFakeXMService()
			// The service hands out ten to a shelf; the fake's two would hide
			// what a shelf looks like once the width holds a row of them.
			items := make([]xm.Album, 0, 10)
			for i := 0; i < 10; i++ {
				items = append(items, xm.Album{
					ID:         fmt.Sprintf("90%02d", i),
					Title:      fmt.Sprintf("示例专辑 %d", i+1),
					Author:     "喜马主播",
					TrackCount: 100 + i,
					Score:      8.6,
				})
			}
			f.feed.Shelves = []xm.Shelf{{ID: "s1", Title: "精品必听", Items: items}}
			return f
		},
		openXMAudio: (&fakeXMAudioTracker{}).open,
	})
	a.mode = modeXimalaya
	a.openHubLog()
	t.Cleanup(func() {
		a.xmClose()
		if a.hub != nil {
			_ = a.hub.Flush()
		}
	})

	shot := func(name, root string, w, h float32) {
		mob.w, mob.h = w, h
		page := func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileXmRoot(c, root)
			})
		}
		tt := ui.NewTester(page, int(w), int(h))
		// The fake service answers off the frame: take what it posts back
		// until the pages have settled, then draw.
		deadline := time.Now().Add(3 * time.Second)
		for i := 0; i < 6 && time.Now().Before(deadline); i++ {
			tt.Frame()
			select {
			case fn := <-a.posted:
				fn()
				i = 0
			case <-time.After(120 * time.Millisecond):
			}
		}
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

	shotPlayer := func(tag string, w, h float32) {
		x := a.ensureXM()
		x.player.active = true
		x.player.album = xm.Album{Title: "三体全集有声剧", Author: "喜马演播团"}
		x.player.track = xm.Track{ID: "9001", Title: "第1集 宇宙闪烁", AlbumTitle: "三体全集有声剧"}
		x.player.paused = false
		x.player.lastDur = 10 * time.Minute
		x.player.lastPos = 2 * time.Minute
		mobXm.playerOpen = true
		mob.w, mob.h = w, h
		page := func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileXmRoot(c, "home")
			})
		}
		tt := ui.NewTester(page, int(w), int(h))
		tt.Frame()
		out, err := os.Create(filepath.Join(dir, "xm-player-"+tag+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
		mobXm.playerOpen = false
		x.player.active = false
	}

	shotAlbum := func(tag string, w, h float32) {
		a.xmOpenAlbum(xm.Album{ID: "1001", Title: "三体全集有声剧", Author: "喜马演播团", TrackCount: 202, Score: 9.8, IsFinished: true})
		mob.w, mob.h = w, h
		page := func(c *ui.Context) {
			a.mobileTheme(c)
			ui.Column(c).Fill().Background(mobInk).Children(func() {
				a.mobileXmRoot(c, "home")
			})
		}
		tt := ui.NewTester(page, int(w), int(h))
		deadline := time.Now().Add(3 * time.Second)
		for i := 0; i < 6 && time.Now().Before(deadline); i++ {
			tt.Frame()
			select {
			case fn := <-a.posted:
				fn()
				i = 0
			case <-time.After(120 * time.Millisecond):
			}
		}
		tt.Frame()
		out, err := os.Create(filepath.Join(dir, "xm-album-"+tag+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, tt.Image()); err != nil {
			t.Fatal(err)
		}
		a.xmPop()
	}

	sizes := []struct {
		tag  string
		w, h float32
	}{
		{"phone", 412, 892},
		{"small", 360, 780},
		{"tablet", 1350, 844},
		{"tabletp", 844, 1350},
		{"phonel", 892, 412},
	}
	for _, s := range sizes {
		shot("xm-home-"+s.tag+".png", "home", s.w, s.h)
		shot("xm-discover-"+s.tag+".png", "discover", s.w, s.h)
		shot("xm-mine-"+s.tag+".png", "mine", s.w, s.h)
		shotPlayer(s.tag, s.w, s.h)
		shotAlbum(s.tag, s.w, s.h)
	}
}
