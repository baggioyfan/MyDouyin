package app

import (
	"math"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMobileEpisodeCellsKeepOneWidth pins what 选集 is a grid of: every cell
// the same box whatever its label says, four to a row upright, and -- held
// sideways -- three of exactly the same width in the panel at the side, since
// that panel is sized from the cell rather than from the screen.
func TestMobileEpisodeCellsKeepOneWidth(t *testing.T) {
	saved := mob
	t.Cleanup(func() { mob = saved })
	eps := mobileSeriesRefs(12, func(int) {})

	pitch := func(w, h float32, cols int, inner float32) float32 {
		mob.w, mob.h = w, h
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				mobileEpGrid(c, "ep", eps, 0, inner, cols, func(int) {})
			})
		}, int(w), int(h))
		tt.Frame()
		// Single-digit labels are one width, so the boxes' own x is the
		// cell's: the step between two neighbours is the cell and its gap.
		var xs []float32
		for i := 1; i <= 4; i++ {
			r, ok := tt.Find(strconv.Itoa(i))
			if !ok {
				t.Fatalf("%vx%v: cell %d is missing", w, h, i)
			}
			xs = append(xs, r.X+r.W/2)
		}
		for i := 1; i < len(xs); i++ {
			if step := xs[i] - xs[i-1]; math.Abs(float64(step-(xs[1]-xs[0]))) > 0.5 {
				t.Fatalf("%vx%v: cells are not one width: steps %v", w, h, xs)
			}
		}
		return xs[1] - xs[0]
	}

	const pad, gap = float32(16), float32(8)
	upright := pitch(360, 800, 4, 360-2*pad)
	// The panel: three cells at the upright width, then the padding around them.
	cell := mobileEpCellW(360)
	land := pitch(800, 360, 3, cell*3+2*gap)
	if math.Abs(float64(upright-land)) > 0.5 {
		t.Fatalf("an episode is %v across upright and %v in the landscape panel", upright, land)
	}
}
