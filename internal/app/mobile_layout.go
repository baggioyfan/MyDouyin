package app

import (
	"strconv"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// 平板 and 横屏: the same phone pages, with the bottom bar turned into a
// sidebar when the frame is wide enough to hold one. A phone's frame is 414
// wide, so nothing changes there; a tablet (or a landscape window) gets a
// frosted left rail of the source's roots beside a content column that keeps
// the phone's proportions instead of stretching a 414-wide page across 1350.
const (
	mobWideMinW    float32 = 640
	mobSidePadBase float32 = 8
	mobSideBaseW   float32 = 186
)

// mobDockClear is the space a scrolling page keeps under its content so its
// last row can come clear of the floating dock, which sits over the page.
func mobDockClear() float32 {
	if mob.sideW > 0 {
		return 0
	}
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

// mobGlassLook is mobGlass in a chosen material, as the sidebar's clear pane.
func mobGlassLook(el ui.Element, g glass.Glass) ui.Element {
	return el.Material(g).Border(1, ui.Color{}).BorderLinearGradient(mobGlassRim())
}

// mobGlassSheenOn lays the top sheen over a glass pane: the first child of a
// clipped glass container, under the pane's own content.
func mobGlassSheenOn(c *ui.Context, h float32) {
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(h * 0.55).PassThrough().
		LinearGradient(ui.LinearGradient{Angle: 180, From: mobGlassSheen(), To: ui.Transparent})
}

// mobileWideChrome says whether the root frame is drawn with the sidebar.
func mobileWideChrome() bool {
	return mob.w >= mobWideMinW
}

// mobileRootChrome draws the roots under the frame: the bottom bar and top
// line on a phone, the sidebar and content column on a wide frame, then the
// sheets that float over either.
func (a *app) mobileRootChrome(c *ui.Context) {
	if mobileWideChrome() {
		pad := mobS(mobSidePadBase)
		sideW := mobS(mobSideBaseW)
		if max := mob.w * 0.34; sideW > max {
			sideW = max
		}
		mob.sideW = sideW + 3*pad
		ui.Row(c.Key("mob-wide")).Width(mob.w).Height(mob.h).Padding(pad, pad).Gap(pad).Children(func() {
			a.mobileSidebar(c, sideW, mob.h-2*pad)
			ui.Column(c.Key("mob-wide-main")).Grow(1).Height(mob.h - 2*pad).Children(func() {
				if mob.root == 0 {
					a.mobileTopBar(c)
				}
				a.mobileBody(c)
			})
		})
		mob.sideW = 0
	} else {
		if mob.root == 0 {
			a.mobileTopBar(c)
		}
		a.mobileBody(c)
		a.mobileTabBar(c)
	}
	a.mobileSourceMenu(c)
	a.mobileLoginSheet(c)
}

// mobileSidebar is the left rail of a wide root: the source in use over the
// same roots the phone's bottom bar lists, each with its mark and word, the
// one shown taking the accent and a lifted plate, under Liquid Glass.
func (a *app) mobileSidebar(c *ui.Context, width, height float32) {
	src := mobileSources[mob.src]
	tok := mobTok()
	side := ui.Column(c.Key("mob-side")).Width(width).Height(height).
		Padding(mobS(14), mobS(10)).Gap(mobS(4)).Radius(mobS(mobRadCard)).Clip()
	mobGlassLook(side, mobileClearGlass()).Shadow(0, 14, 32, -10, ui.RGBA(0, 0, 0, 0.55)).Children(func() {
		mobGlassSheenOn(c, height)
		ui.Row(c.Key("mob-side-brand")).Height(mobS(44)).Padding(0, mobS(8)).
			Gap(mobS(8)).AlignItems(ui.Center).OnClick(func() {
			mob.srcOpen = !mob.srcOpen
			c.Invalidate()
		}).Children(func() {
			ui.Box(c).Size(mobS(8), mobS(8)).Radius(mobS(3)).Background(pal.accent)
			ui.Text(c, src.label).FontSize(mobS(15)).FontWeight(600).
				TextColor(tok.textPrimary).MaxLines(1)
			ui.Box(c).Grow(1)
			ui.Icon(c, iconChevronDown).Size(mobS(14), mobS(14)).TextColor(tok.textSecondary)
		})
		ui.Box(c).Height(1).Background(tok.hairline)
		ui.Column(c.Key("mob-side-roots")).Grow(1).Gap(mobS(4)).Children(func() {
			for i, r := range src.roots {
				idx, root := i, r
				on := idx == mob.root
				ink := onOff(on, pal.accent, tok.textSecondary)
				bg := ui.Transparent
				if on {
					bg = ui.RGBA(255, 255, 255, 0.10)
				}
				ui.Row(c.Key("mob-side-root-"+strconv.Itoa(i))).Height(mobS(42)).
					Padding(0, mobS(10)).Radius(mobS(12)).Gap(mobS(10)).
					AlignItems(ui.Center).Background(bg).OnClick(func() {
					moved := mob.root != idx
					mob.root = idx
					if moved && root.key == "history" {
						a.mobileHistoryOpen()
					}
					c.Invalidate()
				}).Children(func() {
					ui.Icon(c, root.icon).Size(mobS(19), mobS(19)).TextColor(ink)
					ui.Text(c, root.label).FontSize(mobS(13.5)).
						FontWeight(onOff(on, 600, 400)).
						TextColor(onOff(on, pal.strong, tok.textSecondary)).MaxLines(1)
				})
			}
		})
	})
}
