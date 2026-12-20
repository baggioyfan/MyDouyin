package app

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// The phone's design tokens, following upstream's Kotlin design system
// (ui/designsystem/MyDouyinTokens.kt): a 4dp spacing grid, one radius scale
// and one type scale so every phone screen draws the same shapes, a porcelain
// light and a black-hole dark surface palette, and a contrast-safe accent
// pair per source.
const (
	mobSpaceXS  float32 = 4
	mobSpaceSM  float32 = 8
	mobSpaceMD  float32 = 12
	mobSpaceLG  float32 = 16
	mobSpaceXL  float32 = 20
	mobSpaceXXL float32 = 24
)

// The radius scale, in points at the 414-wide phone it was written for.
//
// Every shape on the phone is a rounded rectangle or a rounded square: the
// scale's steps are picked by what the shape is -- a badge or a small chip,
// a tile, a control, a card, a group, a sheet -- and never by half the
// shape's height, which is what made a capsule or a circle. A pill button and
// a round key take the same control step as the fields and cards around them.
const (
	mobRadBadge   float32 = 6
	mobRadChip    float32 = 8
	mobRadTile    float32 = 10
	mobRadControl float32 = 12
	mobRadCard    float32 = 14
	mobRadGroup   float32 = 16
	mobRadSheet   float32 = 24
	mobRadDock    float32 = 31
)

// The phone type scale: page titles, sheet titles, section heads, body and
// labels, then the smaller caption, meta, badge and dock-label steps.
const (
	mobTypePageTitle  float32 = 26
	mobTypeSheetTitle float32 = 20
	mobTypeSection    float32 = 18
	mobTypeBody       float32 = 15
	mobTypeLabel      float32 = 14
	mobTypeCardTitle  float32 = 14
	mobTypeCaption    float32 = 13
	mobTypeMeta       float32 = 12
	mobTypeBadge      float32 = 11
	mobTypeDockLabel  float32 = 10.5
)

// mobColors is one appearance's surface palette. Black Hole Dark is the
// phone's own -- short-video apps stay dark over their video whatever the
// system theme -- and Porcelain Light is kept beside it for pages that follow
// the app's theme.
type mobColors struct {
	dark            bool
	canvas          ui.Color
	surface         ui.Color
	surfaceElevated ui.Color
	well            ui.Color
	textPrimary     ui.Color
	textSecondary   ui.Color
	textTertiary    ui.Color
	hairline        ui.Color
	hairlineStrong  ui.Color
	scrim           ui.Color
	dockSurface     ui.Color
	dockBorder      ui.Color
	dockTopSpecular ui.Color
}

var (
	mobDark = mobColors{
		dark:            true,
		canvas:          ui.Hex("#000000"),
		surface:         ui.Hex("#15161c"),
		surfaceElevated: ui.Hex("#1f2028"),
		well:            ui.Hex("#181920"),
		textPrimary:     ui.RGBA(255, 255, 255, 0.94),
		textSecondary:   ui.RGBA(255, 255, 255, 0.68),
		textTertiary:    ui.RGBA(255, 255, 255, 0.56),
		hairline:        ui.RGBA(255, 255, 255, 0.10),
		hairlineStrong:  ui.RGBA(255, 255, 255, 0.20),
		scrim:           ui.RGBA(0, 0, 0, 0.65),
		dockSurface:     ui.RGBA(34, 36, 44, 0.80),
		dockBorder:      ui.RGBA(255, 255, 255, 0.17),
		dockTopSpecular: ui.RGBA(255, 255, 255, 0.22),
	}
	mobLight = mobColors{
		canvas:          ui.Hex("#f5f7fb"),
		surface:         ui.Hex("#ffffff"),
		surfaceElevated: ui.Hex("#edf1f7"),
		well:            ui.Hex("#e4e7ee"),
		textPrimary:     ui.RGBA(17, 20, 30, 0.94),
		textSecondary:   ui.RGBA(17, 20, 30, 0.70),
		textTertiary:    ui.RGBA(17, 20, 30, 0.58),
		hairline:        ui.RGBA(15, 23, 42, 0.08),
		hairlineStrong:  ui.RGBA(15, 23, 42, 0.16),
		scrim:           ui.RGBA(15, 23, 42, 0.44),
		dockSurface:     ui.RGBA(255, 255, 255, 0.92),
		dockBorder:      ui.RGBA(15, 23, 42, 0.12),
		dockTopSpecular: ui.RGBA(255, 255, 255, 0.80),
	}
)

// mobTok is the phone's palette for the frame being drawn: dark, as the
// native apps are.
func mobTok() mobColors { return mobDark }

// mobAccentPair is one source's accent in both appearances: the deeper one
// carries on a light ground and the brighter one on a dark ground, each
// chosen to stay readable as text and as a fill.
type mobAccentPair struct{ light, dark ui.Color }

var mobModeAccents = map[appMode]mobAccentPair{
	modeDouyin:   {ui.Hex("#e61f47"), ui.Hex("#fe2c55")},
	modeTikTok:   {ui.Hex("#008a82"), ui.Hex("#25f4ee")},
	modeHongguo:  {ui.Hex("#e23d2d"), ui.Hex("#ff4d3d")},
	modeBili:     {ui.Hex("#d64371"), ui.Hex("#fb7299")},
	modeYouTube:  {ui.Hex("#d9002b"), ui.Hex("#ff284d")},
	modeRenren:   {ui.Hex("#006ce0"), ui.Hex("#0a84ff")},
	modeTVBox:    {ui.Hex("#6242e6"), ui.Hex("#8b6fff")},
	modeFanqie:   {ui.Hex("#dc4410"), ui.Hex("#fa541c")},
	modeLive:     {ui.Hex("#059669"), ui.Hex("#10b981")},
	modeXimalaya: {ui.Hex("#d94e2c"), ui.Hex("#f86442")},
}

// mobAccentFor is the source's accent on a ground: its pair's side, or the
// default pair for a source without one.
func mobAccentFor(mode appMode, dark bool) ui.Color {
	p, ok := mobModeAccents[mode]
	if !ok {
		p = mobAccentPair{ui.Hex("#e61f47"), ui.Hex("#fe2c55")}
	}
	return onOff(dark, p.dark, p.light)
}

// Artwork placeholder: until a cover's picture lands, the box shows one of
// ten atmospheric gradients seeded from the cover's address, a soft sheen
// and the title's first letter, as upstream's ArtworkView does. A picture
// that never loads leaves a card that still looks like a cover.
var mobArtGradients = [][3]ui.Color{
	{ui.Hex("#3b2f63"), ui.Hex("#7b4b94"), ui.Hex("#e0a4b8")},
	{ui.Hex("#12324a"), ui.Hex("#1f6f8b"), ui.Hex("#8fd3c7")},
	{ui.Hex("#4a1f2b"), ui.Hex("#a83a4e"), ui.Hex("#f3b0a3")},
	{ui.Hex("#1c2a1f"), ui.Hex("#3f6b4f"), ui.Hex("#c2d6a4")},
	{ui.Hex("#2a2140"), ui.Hex("#5b4b8a"), ui.Hex("#b8a9e0")},
	{ui.Hex("#3d2a14"), ui.Hex("#9a6a2f"), ui.Hex("#f0cf8e")},
	{ui.Hex("#0f2b33"), ui.Hex("#2b6c78"), ui.Hex("#9fd8dd")},
	{ui.Hex("#3a1a3d"), ui.Hex("#8a3f8f"), ui.Hex("#e3b3e6")},
	{ui.Hex("#1f2a3d"), ui.Hex("#3f5f9a"), ui.Hex("#a9c3f0")},
	{ui.Hex("#402026"), ui.Hex("#8f4a4a"), ui.Hex("#e8b7a0")},
}

// mobArtColors is the gradient seeded for a cover: the same address always
// gets the same colours, so a card does not change its look as it rebuilds.
func mobArtColors(seed string) [3]ui.Color {
	h := uint32(2166136261)
	for i := 0; i < len(seed); i++ {
		h ^= uint32(seed[i])
		h *= 16777619
	}
	return mobArtGradients[h%uint32(len(mobArtGradients))]
}

// mobMonogram is the first letter or digit of a title, the one glyph a
// placeholder shows.
func mobMonogram(title string) string {
	for _, r := range strings.TrimSpace(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return ""
}

// mobileCoverPlaceholder paints the seeded gradient, a radial sheen from the
// top left and the title's monogram behind a cover. font is the monogram's
// size, which the caller takes from the box it sits in.
func mobileCoverPlaceholder(c *ui.Context, seed, title string, font float32) {
	g := mobArtColors(seed)
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		LinearGradient(ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{
			{Color: g[0], At: 0}, {Color: g[1], At: 0.55}, {Color: g[2], At: 1},
		}})
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		RadialGradient(ui.RadialGradient{
			Center: ui.Point{X: 0.26, Y: 0.2},
			Radius: font * 5,
			Stops:  []ui.GradientStop{{Color: ui.RGBA(255, 255, 255, 0.22), At: 0}, {Color: ui.RGBA(255, 255, 255, 0), At: 1}},
		})
	if ch := mobMonogram(title); ch != "" {
		still := func(x, y float32, r ui.Rect) bool { return false }
		ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			AlignItems(ui.Center).Justify(ui.Center).HitTest(still).Children(func() {
			ui.Text(c, ch).FontSize(font).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.5)).SingleLine()
		})
	}
}

// mobileCoverArt is a cover over its placeholder: the gradient and monogram
// stand in until the picture lands, then the picture fades in over them.
func mobileCoverArt(c *ui.Context, url, title string, im *images, font float32) {
	mobileCoverPlaceholder(c, url+"\x00"+title, title, font)
	mobileCover(c, url, im)
}

// mobIconOver draws an icon over video with a baked shadow under it: a dark
// copy one point lower keeps the mark legible on a bright frame, as
// upstream's short-video rail does.
func mobIconOver(c *ui.Context, icon *ui.SVG, size float32, color ui.Color) ui.Element {
	return ui.Box(c).Size(size, size).Children(func() {
		ui.Icon(c, icon).Absolute().Top(mobS(1)).Left(0).Size(size, size).TextColor(ui.RGBA(0, 0, 0, 0.4))
		ui.Icon(c, icon).Size(size, size).TextColor(color)
	})
}
