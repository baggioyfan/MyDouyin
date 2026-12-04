package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMobileFootMenuHoldsItsLongestRow pins the panel's width against the case
// that was reported: a source names a definition 1080p 高码率, and at the old
// fixed width of 84 the row was cut down to "108…", so the menu could not say
// which definition was in hand. The panel is measured from its rows now, and the
// check is that every row fits inside it with its own padding.
func TestMobileFootMenuHoldsItsLongestRow(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	mob.w, mob.h = 1440, 900 // the tablet this was seen on

	labels := []string{"1080p 高码率", "720p", "540p", "480p", "360p"}
	var short, long float32
	ui.NewTester(func(c *ui.Context) {
		short = mobileMenuWidth(c, []string{"720p", "360p"})
		long = mobileMenuWidth(c, labels)
		rowPad := 2 * mobS(10)
		panelPad := 2 * mobS(mobileMenuP)
		for _, l := range labels {
			tw, _ := c.MeasureText(0, ui.Span{Text: l, Size: mobS(13), Weight: 500})
			if need := tw + rowPad + panelPad; need > long {
				t.Fatalf("%q needs %v but the panel is %v wide", l, need, long)
			}
		}
	}, int(mob.w), int(mob.h)).Frame()

	if short != mobS(mobileMenuW) {
		t.Fatalf("a menu of short rows is %v wide, want its own %v", short, mobS(mobileMenuW))
	}
	if long <= short {
		t.Fatalf("a menu with a long row is %v wide, no wider than the short one's %v", long, short)
	}
	if long > mob.w/2 {
		t.Fatalf("the panel is %v wide, more than half the %v screen", long, mob.w)
	}
}
