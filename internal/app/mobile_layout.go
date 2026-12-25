package app

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// The root frame every source shares: the top line over a home root, the page
// under it and the bottom dock over both, with the source menu and login sheet
// floating over all three. The dock stays at the bottom on every screen size --
// a wide window keeps the same phone frame instead of moving the roots sideways.

// mobSidePadBase is the dock's inset from the frame's edges and its own inside
// padding.
const mobSidePadBase float32 = 8

// mobDockClear is the space a scrolling page keeps under its content so its
// last row can come clear of the floating dock, which sits over the page.
func mobDockClear() float32 {
	return mobS(mobTabH)
}

// mobGlassRim is liquid glass's hairline rim: lit from above, faint through
// the middle and catching a little light again at the foot, as the native
// app's LiquidGlass draws it.
func mobGlassRim() ui.LinearGradient {
	if pal.dark {
		return ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.45), At: 0},
			{Color: ui.RGBA(255, 255, 255, 0.08), At: 0.5},
			{Color: ui.RGBA(255, 255, 255, 0.22), At: 1},
		}}
	}
	return ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(255, 255, 255, 0.95), At: 0},
		{Color: ui.RGBA(15, 23, 42, 0.10), At: 0.5},
		{Color: ui.RGBA(15, 23, 42, 0.18), At: 1},
	}}
}

// mobGlassSheen is the white light across the top half of a glass pane.
func mobGlassSheen() ui.Color {
	if pal.dark {
		return ui.RGBA(255, 255, 255, 0.14)
	}
	return ui.RGBA(255, 255, 255, 0.50)
}

// mobGlass makes a rounded pane liquid glass: the material bends and frosts
// what is under it, and a lit hairline frames it.
func mobGlass(el ui.Element) ui.Element {
	return mobGlassLook(el, glassLook())
}

// mobGlassLook is mobGlass in a chosen material.
func mobGlassLook(el ui.Element, g glass.Glass) ui.Element {
	return el.Material(g).Border(1, ui.Color{}).BorderLinearGradient(mobGlassRim())
}

// mobGlassSheenOn lays the top sheen over a glass pane: the first child of a
// clipped glass container, under the pane's own content.
func mobGlassSheenOn(c *ui.Context, h float32) {
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(h * 0.55).PassThrough().
		LinearGradient(ui.LinearGradient{Angle: 180, From: mobGlassSheen(), To: ui.Transparent})
}

// mobileRootChrome draws the roots under the frame: the top line, the page and
// the bottom dock, then the sheets that float over them.
func (a *app) mobileRootChrome(c *ui.Context) {
	if mob.root == 0 {
		a.mobileTopBar(c)
	}
	a.mobileBody(c)
	a.mobileTabBar(c)
	a.mobileSourceMenu(c)
	a.mobileLoginSheet(c)
}
