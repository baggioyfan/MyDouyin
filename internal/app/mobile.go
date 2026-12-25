package app

import (
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/hub"
)

// The phone build draws the pages in this file and the mobile_*.go ones.
// Desktop keeps view (ui.go) untouched; the only change there is the branch at
// its top. Everything below reads the same clients and player state the
// desktop uses, so upstream's business fixes reach the phone for free -- what
// it does not reach is layout, which is why the layout lives here.
//
// The frame keeps what the desktop already has and moves it where a phone puts
// it, rather than inventing a structure of its own:
//
//	top     the seven sources, a row of pills to switch between
//	middle  the chosen source's page, one screen tall
//	bottom  that source's left dock, laid along the foot of the frame
//
// The desktop's floating dock is a column of roots down the left edge; a phone
// has no left edge to spare, so the same roots become the bottom bar, in the
// same order, with the same marks. mobileRoots below is the one place that
// lists them: it is data copied from each source's dock, not layout, so an
// upstream root added there is one line to add here.

// mobilePlatform reports whether this build runs the phone's frame.
//
// DY_FORCE_MOBILE=1 takes the phone path on a desktop build, which is how the
// tree gets looked at without flashing a phone first.
func mobilePlatform() bool {
	return mobileDevice() || os.Getenv("DY_FORCE_MOBILE") != ""
}

// mobileDevice tells a phone from the desktop preview: the preview draws a
// phone-sized frame in a window, a phone fills its screen.
func mobileDevice() bool {
	if os.Getenv("DY_FORCE_MOBILE") != "" {
		return false
	}
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// mobileRoot is one entry of a source's dock, as the phone's bottom bar shows
// it: the mark, the word, and the key this file dispatches on.
type mobileRoot struct {
	key   string
	icon  *ui.SVG
	label string
}

// mobileSource is one of the seven surfaces the app can show, with its docks.
// The roots copy each source's dock in the desktop's order; "history" sits
// above a divider there and is left out here, since the phone opens it from
// 「我的」.
var mobileSources = []struct {
	mode  appMode
	label string
	roots []mobileRoot
}{
	// The desktop's 引力场 is its search hub, drawn around a pointer; a phone
	// opens on its feed instead, so the feed heads each bar and 引力场 is left
	// to the desktop.
	{modeDouyin, "抖音", []mobileRoot{
		{"feed", iconSpark, "推荐"},
		{"picks", iconCompass, "精选"},
		{"follow", iconFollow, "关注"},
		{"live", iconLive, "直播"},
		{"drama", iconDrama, "短剧"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	{modeHongguo, "红果", []mobileRoot{
		{"discover", iconCompass, "发现"},
		{"rank", iconTrend, "榜单"},
		{"filter", iconGrid, "分类"},
		{"new", iconSpark, "上新"},
		{"track", iconDrama, "追剧"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	{modeTikTok, "TikTok", []mobileRoot{
		{"feed", iconSpark, "推荐"},
		{"follow", iconFollow, "关注"},
		{"live", iconLive, "直播"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	{modeBili, "B站", []mobileRoot{
		{"home", iconCompass, "首页"},
		{"dynamic", iconFollow, "动态"},
		{"popular", iconSpark, "热门"},
		{"rank", iconTrend, "排行榜"},
		{"pgc", iconDrama, "番剧"},
		{"live", iconLive, "直播"},
		{"history", iconHistory, "历史"},
		{"mine", iconUser, "我的"},
	}},
	{modeYouTube, "YouTube", []mobileRoot{
		{"home", iconCompass, "首页"},
		{"explore", iconSpark, "探索"},
		{"subs", iconFollow, "订阅"},
		{"live", iconLive, "直播"},
		{"history", iconHistory, "历史"},
		{"mine", iconUser, "我的"},
	}},
	{modeRenren, "人人", []mobileRoot{
		{"home", iconCompass, "首页"},
		{"filter", iconGrid, "分类"},
		{"rank", iconTrend, "榜单"},
		{"history", iconHistory, "历史"},
		{"mine", iconUser, "我的"},
	}},
	{modeTVBox, "TVBox", []mobileRoot{
		{"discover", iconCompass, "发现"},
		{"vod", iconGrid, "片库"},
		{"remote", iconFolder, "网盘"},
		{"live", iconLive, "直播"},
		{"history", iconHistory, "历史"},
		{"mine", iconUser, "我的"},
	}},
	{modeFanqie, "番茄", []mobileRoot{
		{"shelf", iconLater, "书架"},
		{"mall", iconCompass, "书城"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	{modeLive, "直播", []mobileRoot{
		{"discover", iconCompass, "发现"},
		{"follow", iconFollow, "关注"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	{modeXimalaya, "喜马拉雅", []mobileRoot{
		{"home", iconCompass, "首页"},
		{"discover", iconGrid, "发现"},
		{"history", iconHistory, "历史"},
		{"mine", iconUser, "我的"},
	}},
	// 懂片帝 is the built-in plugin: the app's eleventh source, and the only one
	// whose pages come from a plugin rather than a client of ours.
	{modePlugin, "懂片帝", []mobileRoot{
		{"home", iconCompass, "推荐"},
		{"catalog", iconGrid, "影视库"},
		{"short", iconDrama, "短剧"},
		{"calendar", iconLater, "追剧周表"},
		{"ai", iconSpark, "AI 找片"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
	// MyComic is the other plugin on the phone: same novel-source stack as
	// the desktop's MyComic, with the manifest's channels as roots plus the
	// 漫源 management page and the shared 我的.
	{pluginMode("comic"), "MyComic", []mobileRoot{
		{"shelf", iconLater, "书架"},
		{"explore", iconCompass, "发现"},
		{"category", iconGrid, "分类"},
		{"sources", iconLayers, "漫源"},
		{"history", iconHistory, "历史"},
		{"me", iconUser, "我的"},
	}},
}

// The frame's fixed measures in DIPs: the source row, the bottom bar, and the
// width a desktop preview draws so the frame is seen at phone size rather than
// stretched across a 1280 window.
const (
	mobSourceH  float32 = 46
	mobTabH     float32 = 56
	mobPreviewW float32 = 414
	mobMinBodyH float32 = 200
)

// The frame is written in phone measures -- what fits a 414-wide phone -- but
// it is drawn on whatever screen the build runs on: a 1440x900 tablet draws a
// 12-point label at the size of a picture caption. mobS carries a measure from
// the phone it was written for to the frame in use, so the words, the marks
// and the boxes around them keep the proportions the desktop's layout has.
//
// The scale stops at mobScaleMax: past it a phone's own apps stop growing too,
// and a page that zoomed further would trade content for empty margin.
const mobScaleMax float32 = 1.5

// mobS measures against the frame's short side, not its width: a phone held
// sideways is still a phone, and the 414 it was written for is the side it is
// shortest across. Measuring the width scaled a landscape player's chrome up
// 1.5 times, which is what a tablet needs and a turned phone does not.
func mobS(v float32) float32 {
	short := mob.w
	if mob.h > 0 && mob.h < short {
		short = mob.h
	}
	if short <= mobPreviewW {
		return v
	}
	k := short / mobPreviewW
	if k > mobScaleMax {
		k = mobScaleMax
	}
	return v * k
}

// mobContentW is the width the page draws in: the whole frame on a phone,
// and the frame less the sidebar while a wide root shows one.
func mobContentW() float32 {
	if mob.sideW > 0 {
		return mob.w - mob.sideW
	}
	return mob.w
}

var (
	// mobInk is what the frame draws on. The native short-video apps stay dark
	// over their video whatever the system theme, so this is not in the
	// palette: the source row and the bottom bar are chrome over content.
	mobInk  = ui.Hex("#0A0A0B")
	mobDim  = ui.RGBA(255, 255, 255, 0.45)
	mobRail = ui.RGBA(255, 255, 255, 0.92)
)

// mob is the phone's own state. A package variable rather than an app field:
// app lives in app.go, and adding a field there is one more line to reconcile
// against upstream on every merge.
var mob struct {
	src     int // index into mobileSources, derived from a.mode
	root    int // index into that source's roots
	srcOpen bool
	detail  *hg.Series
	w, h    float32 // the frame's size, set by mobileView
	feed    ui.ScrollState

	// land is the screen turned on its side: the player's 横屏 switch asks the
	// platform for it, and mobileView draws the preview turned when it is on.
	land bool
	// oriented says the phone has been asked to stay upright once. A frame
	// with no player on it is drawn portrait, as every short-video app is.
	oriented bool
	// tablet says the screen is big enough to hold this frame sideways, so the
	// turn is the device's and there is no switch to offer. Set by mobileView.
	tablet bool
	// sideW is the left sidebar's width plus its gutters while a wide root
	// page draws it; 0 on the phone's bottom bar and on every full-screen
	// page. mobContentW reads it so pages keep a readable column.
	sideW float32
}

// mobileTabletShort is the shorter side, in points, a screen needs before it
// counts as a tablet. A phone's short side sits around 400 whether it is held
// upright or across, a 10-inch tablet's is 800 and up: nothing lands between.
const mobileTabletShort = 600

// mobileShort is the shorter of the frame's two sides.
func mobileShort(w, h float32) float32 {
	if h < w {
		return h
	}
	return w
}

// mobileSetLandscape turns the screen on its side, or back upright: what the
// player's 横屏 switch does. On a phone it asks the platform, which turns the
// screen without rebuilding the app -- the manifest takes the configuration
// change, so the player and its stream survive the turn. A desktop has no
// screen to turn; there the preview draws the frame turned instead.
func mobileSetLandscape(on bool) {
	// A tablet turns with the device: mobileView takes the turn from the
	// window's shape every frame, so asking the platform for one would fight
	// the hand holding it, and there is no state here to keep.
	if mob.tablet {
		return
	}
	mob.land = on
	if !mobileDevice() {
		return
	}
	if on {
		mygo.SetOrientations(mygo.OrientationLandscape)
		return
	}
	mygo.SetOrientations(mygo.OrientationPortrait)
}

// mobileSourceIndex is where m sits in mobileSources, or 0 if it is not there.
func mobileSourceIndex(m appMode) int {
	if i := mobileSourceIndexOf(m); i >= 0 {
		return i
	}
	return 0
}

// mobileSourceIndexOf is mobileSourceIndex without the fallback: -1 says the
// phone has no page for that mode, which is what the source menu needs to know
// before it draws a source.
func mobileSourceIndexOf(m appMode) int {
	for i, s := range mobileSources {
		if s.mode == m {
			return i
		}
	}
	return -1
}

// mobileView is the phone's root. It never reads a layout meant for a
// 1280-wide window, so nothing here can regress when the desktop is reflowed.
// mobBars is whether the phone's system bars have been asked to stay hidden:
// the host keeps the setting, one ask is enough.
var mobBars bool

// mobSuspend is whether the app has asked to hear its own going away, which it
// does once: the listener is the process's, not the frame's.
var mobSuspend bool

func (a *app) mobileView(c *ui.Context) {
	// Every frame arms the settings save, as the desktop view does: a phone
	// changes settings in place (倍速, 画质, toggles) and never runs the
	// desktop view, so without this nothing but the few handlers that call
	// saveSettings themselves reached settings.json -- a speed picked in the
	// player was forgotten as soon as the app was restarted (2026-12-19).
	defer a.saveSettings()
	mobileNetworkEnsure()
	a.mobileTheme(c)
	// The phone's back gesture walks the app's own stack before the app is
	// left, as a native app does.
	a.mobileKeys(c)
	// The window's one presentation slot, which the desktop's stage also uses.
	// A phone has a single picture at a time and it is the player's, or none.
	a.mainVideo.begin(a.win)
	defer a.mainVideo.end()
	a.mainVideo.off = !mobPlay.open
	// The source the app is on is the truth; the local index follows it, and a
	// switch through the pills moves that index through switchMode.
	if i := mobileSourceIndex(a.mode); i != mob.src {
		mob.src, mob.root = i, 0
	}
	// A phone's own app draws the whole screen and keeps the system's bars out
	// of the way: the status bar over a video is the one thing no player shows.
	// Asked once; the host keeps the setting.
	if !mobBars {
		mobBars = true
		mygo.SystemBars.SetHidden(true)
	}
	// A phone that goes to the background takes the picture with it, sound and
	// all: the platform's player keeps decoding in a view nobody sees, so the
	// sound went on over whatever the user had opened (2026-12-06). Asked
	// once, on a handset -- the preview's window is not a phone's session.
	if !mobSuspend && mobileDevice() && a.win != nil {
		mobSuspend = true
		mygo.Power.OnSuspend(a.mobilePauseInBackground)
	}
	// The frame is drawn upright and stays upright, as a short-video app's is:
	// the player's 横屏 switch is the one thing that turns it, and that asks
	// for the turn itself. Asked once, when the frame is first built. A tablet
	// is left to the device -- turning it is how its player goes full screen,
	// and holding a 10-inch screen upright would letterbox it into a column.
	w, h := c.Size()
	mob.tablet = mobileDevice() && mobileShort(w, h) >= mobileTabletShort
	if !mob.oriented {
		mob.oriented = true
		if mobileDevice() && !mob.tablet {
			mygo.SetOrientations(mygo.OrientationPortrait)
		}
	}
	// The frame is the whole screen. What mygo pads the root by -- the
	// cutout, and any bar that is up -- is drawn over rather than reserved:
	// the window's content starts below the notch and a phone's pictures do
	// not, so the frame is laid back over that padding and takes the size of
	// the window itself. Without it the top bar stood a notch too low and the
	// page ended a notch above the screen's bottom.
	top, _, bottom, left := c.SafeArea()
	mob.w, mob.h = w, h
	// The preview is a window on a desktop, where those bars are the desktop's
	// and the phone inside it keeps clear of them.
	if !mobileDevice() {
		mob.h = h - top - bottom
	}
	if !mobileDevice() {
		switch {
		case mobPlay.open && mob.land:
			// A turned phone in the preview: the frame takes the phone's short
			// side for its height and the window's for its width, so what is
			// drawn is the shape the picture plays in on a handset.
			if mob.h > w {
				mob.h = w
			}
			mob.w, mob.h = mob.h, mobPreviewW
		case w > 560:
			mob.w = mobPreviewW // the preview's phone, centered in the window
		}
	}
	if mobileDevice() && mob.tablet {
		// The frame is the window, so the shape it is drawn in is the shape the
		// device is held: a tablet on its side gets the player's landscape
		// layout, and turning it back upright gets the column again.
		mob.land = mob.w > mob.h
	}
	ui.Column(c.Key("mob-root")).Fill().
		Background(onOff(mobPlay.open, ui.Transparent, mobInk)).
		AlignItems(ui.Center).Children(func() {
		frame := ui.Column(c.Key("mob-frame")).Width(mob.w).Height(mob.h).Clip().
			Background(onOff(mobPlay.open, ui.Transparent, mobInk))
		if mobileDevice() {
			frame.Absolute().Top(-top).Left(-left)
		}
		frame.Children(func() {
			// The player covers everything: a video on a phone is the whole
			// screen, its own back mark the only way out.
			if mobPlay.open {
				a.mobilePlayerPage(c)
				return
			}
			if r := mobFQRead; r != nil {
				a.mobileFQReadView(c)
				return
			}
			if b := mobFQBook; b != nil {
				a.mobileFQView(c)
				return
			}
			if s := mob.detail; s != nil {
				a.mobileDetailPage(c, s)
				return
			}
			// 懂片帝's title page stands over its roots the same way: back
			// takes it down to the wall it came from.
			if mobDP.open {
				a.mobileDPDetailPage(c)
				return
			}
			// MyComic's detail and reader pages live on the plugin's own
			// stack, so the desktop and the phone open them the same way.
			if a.mobileComicStackPage(c) {
				return
			}
			if p := mobPick; p != nil {
				a.mobilePickView(c, p)
				return
			}
			if mobUser != nil {
				a.mobileUserView(c)
				return
			}
			// The field is a page of its own: it covers the frame the way a
			// native app's search does, so what is under it is not drawn twice.
			if mobSearch.open {
				a.mobileSearchView(c)
				return
			}
			a.mobileRootChrome(c)
		})
	})
}

// mobileKeys wires the phone's back key to the app's own stack. Android's back
// arrives as Escape and then Back; a page that takes one keeps the app open,
// where nothing taking it leaves the app, as it did before.
//
// The shortcut is only declared when there is something to go back to, because
// declaring one is what takes the key: a frame with nothing to pop would eat
// back and keep the app in front, where the platform would have put it behind
// the launcher.
func (a *app) mobileKeys(c *ui.Context) {
	if !a.mobileCanPop() {
		return
	}
	pop := func() { a.mobilePop(c) }
	c.OnWindowShortcut(0, ui.KeyEscape, pop)
	c.OnWindowShortcut(0, ui.KeyBack, pop)
}

// mobileCanPop says whether back has somewhere to go on this frame.
func (a *app) mobileCanPop() bool {
	if a.mobileLoginOn() || mobPlay.open || mobSearch.open {
		return true
	}
	return mobFQRead != nil || mobFQBook != nil || mob.detail != nil || mobDP.open || a.mobileComicCanPop() || mobPick != nil || mobUser != nil ||
		mob.srcOpen || mob.root != 0
}

// mobilePop takes one step back through what the phone shows: the sheet in
// front, the 选集 list, the player, a detail page, a pick, the source menu, a
// deeper root, and the source's home at the bottom of it.
func (a *app) mobilePop(c *ui.Context) {
	switch {
	case a.mobileLoginOn():
		// The sheet covers the frame; back closes it before anything under it.
		a.mobileLoginOff()
	case mobSearch.open:
		// The field is over the frame: back puts it away first.
		a.mobileSearchHide()
	case mobPlay.open && mobPlay.drawer:
		// 选集 is over the video: back steps out of the list, not the film.
		mobPlay.mu.Lock()
		mobPlay.drawer = false
		mobPlay.mu.Unlock()
	case mobPlay.open && mobLock.on:
		// A locked player takes back as its unlock: the key that puts the
		// phone away should not end the video a pocket asked to keep.
		a.mobileUnlock()
	case mobPlay.open:
		a.mobilePlayClose()
	case a.mode == modeXimalaya && a.xm != nil && mobXm.playerOpen:
		// The player stands over the roots: back puts it away before the
		// page under it moves.
		mobXm.playerOpen = false
	case a.mode == modeXimalaya && a.xm != nil && a.xmPop():
		// A search or an album page sits on the desktop's own stack; xmPop
		// takes the top off and loads what is under it.
	case mobFQL.pickOpen:
		// 音色 stands over the player too: back returns to it.
		mobFQL.pickOpen = false
	case mobFQL.settingsOpen:
		// 朗读设置 stands over the player: back returns to the player.
		mobFQL.settingsOpen = false
	case mobFQL.open:
		// The player folds down to the bar under the text it reads.
		mobFQL.open = false
	case mobFQRead != nil:
		// The reader closes over the book page: the spot it read -- paragraph
		// and scroll ratio -- lands in the shelf first, where the desktop's
		// reader picks it up.
		a.mobileFQCheckpoint(mobFQRead)
		mobFQRead = nil
	case mobFQBook != nil:
		mobFQBook = nil
	case mob.detail != nil:
		mob.detail = nil
		a.mobilePickClose()
	case mobPick != nil:
		a.mobilePickClose()
	case mobDP.open:
		a.mobileDPClose()
	case a.mobileComicCanPop():
		a.mobileComicPop()
	case mobUser != nil:
		mobUser = nil
	case mob.srcOpen:
		mob.srcOpen = false
	case mob.root != 0:
		mob.root = 0
	}
	c.Invalidate()
}

// mobileTopBar is the line the native apps keep over a home page: the source
// in use, and a chevron saying another is a tap away. It shows on a source's
// home root only -- a deeper root is a place inside that source, where
// switching away would be the odd thing to offer.
func (a *app) mobileTopBar(c *ui.Context) {
	src := mobileSources[mob.src]
	tok := mobTok()
	ui.Row(c.Key("mob-topbar")).Width(mobContentW()).Height(mobS(mobSourceH)).
		Padding(0, mobS(mobSpaceMD)).Gap(mobS(mobSpaceSM)).
		AlignItems(ui.Center).Children(func() {
		// The active source as a pane of Liquid Glass -- rounded rectangle,
		// as the rest of this phone draws, not upstream's capsule -- with an
		// accent dot, name and a chevron saying another is a tap away.
		pick := ui.Row(c.Key("mob-topbar-pick")).Height(mobS(34)).Padding(0, mobS(9), 0, mobS(7)).
			Gap(mobS(6)).Radius(mobS(mobRadControl)).AlignItems(ui.Center)
		mobGlass(pick).OnClick(func() {
			mob.srcOpen = !mob.srcOpen
			c.Invalidate()
		}).Children(func() {
			mobGlassSheenOn(c, mobS(34))
			ui.Box(c).Size(mobS(6), mobS(6)).Radius(mobS(2)).Background(pal.accent)
			ui.Text(c, src.label).FontSize(mobS(mobTypeLabel)).FontWeight(600).TextColor(tok.textPrimary)
			ui.Icon(c, iconChevronDown).Size(mobS(14), mobS(14)).TextColor(tok.textSecondary)
		})
		ui.Box(c).Grow(1)
		// 搜索 sits at the far end of the line, where the native apps keep it.
		// TVBox has one too: it asks every site of its subscription at once.
		if mobileSearchable(src.mode) {
			search := ui.Box(c.Key("mob-topbar-search")).Size(mobS(34), mobS(34)).
				Radius(mobS(mobRadControl)).AlignItems(ui.Center).Justify(ui.Center)
			mobGlass(search).OnClick(func() {
				a.mobileSearchShow()
			}).Children(func() {
				mobGlassSheenOn(c, mobS(34))
				ui.Icon(c, iconSearch).Size(mobS(16), mobS(16)).TextColor(tok.textPrimary)
			})
		}
	})
}

// mobileSourceMenu is the dropdown the chevron opens. The sources come in the
// six groups the desktop's brand menu uses -- 短视频 / 红果短剧 / 视频社区 /
// 影视剧集 / 聚合直播 / 阅读听书 -- each a row with its sources laid out
// sideways, which is how eleven of them fit a phone's width without a column to
// scroll.
//
// The backdrop comes first so a tap anywhere else closes it, as a phone's menu
// does, and the panel over it so its rows keep their own taps.
func (a *app) mobileSourceMenu(c *ui.Context) {
	if !mob.srcOpen {
		return
	}
	ui.Box(c.Key("mob-src-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.35)).
		OnClick(func() {
			mob.srcOpen = false
			c.Invalidate()
		})
	ui.Column(c.Key("mob-src-menu")).Absolute().Top(mobS(mobSourceH+4)).Left(mobS(10)).
		Width(mob.w-mobS(20)).Padding(mobS(10), mobS(8)).Radius(mobS(14)).Gap(mobS(6)).Clip().
		Background(ui.Hex("#1B1B1F")).Border(1, ui.RGBA(255, 255, 255, 0.08)).
		Shadow(0, 18, 40, -10, ui.RGBA(0, 0, 0, 0.55)).Children(func() {
		// The same seven groups and the same order the desktop's brand menu
		// draws: every source sits in the group it has there, plugins included.
		for _, g := range a.visibleModeGroups() {
			group := g
			var modes []appMode
			for _, m := range group.modes {
				if mobileSourceIndexOf(m) >= 0 {
					modes = append(modes, m)
				}
			}
			if len(modes) == 0 {
				continue
			}
			ui.Row(c.Key("mob-src-group-" + group.id.String())).Gap(mobS(6)).
				AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(mobS(52)).Children(func() {
					ui.Text(c, group.name).FontSize(mobS(11)).
						TextColor(mobDim).MaxLines(1)
				})
				ui.ScrollHorizontal(c.Key("mob-src-group-row-" + group.id.String())).
					Grow(1).Height(mobS(38)).Gap(mobS(6)).Children(func() {
					for _, m := range modes {
						mode, idx := m, mobileSourceIndexOf(m)
						on := idx == mob.src
						ui.Row(c.Key("mob-src-pick-"+strconv.Itoa(idx))).Height(mobS(34)).
							Padding(0, mobS(12)).Gap(mobS(5)).Radius(mobS(9)).
							AlignItems(ui.Center).
							Background(onOff(on, ui.RGBA(255, 255, 255, 0.12), ui.RGBA(255, 255, 255, 0.04))).
							OnClick(func() {
								mob.srcOpen = false
								if idx != mob.src {
									mob.src, mob.root = idx, 0
									a.switchMode(mode)
								}
								c.Invalidate()
							}).Children(func() {
							ui.Text(c, mobileSources[idx].label).FontSize(mobS(13.5)).
								TextColor(onOff(on, white, mobRail)).
								FontWeight(onOff(on, 600, 400))
						})
					}
				})
			})
		}
	})
}

// mobileChromeH is what the frame's own chrome takes: the bottom bar always,
// the source line on a home root only.
func mobileChromeH() float32 {
	if mob.sideW > 0 {
		// A wide root has a sidebar instead of the bottom bar; only the top
		// line and the sidebar's gutters stand outside the page.
		if mob.root == 0 {
			return mobS(mobSourceH) + 2*mobS(mobSidePadBase)
		}
		return 2 * mobS(mobSidePadBase)
	}
	if mob.root == 0 {
		return mobS(mobSourceH + mobTabH)
	}
	return mobS(mobTabH)
}

func (a *app) mobileBody(c *ui.Context) {
	src := mobileSources[mob.src]
	if mob.root < 0 || mob.root >= len(src.roots) {
		mob.root = 0
	}
	root := src.roots[mob.root]
	ui.Box(c.Key("mob-body")).Width(mobContentW()).Grow(1).Children(func() {
		// 历史 is one page for every source, laid out as a root under the
		// bottom bar rather than an overlay opened from 我的.
		if root.key == "history" {
			a.mobileHistoryRoot(c)
			return
		}
		// MyComic draws its own pages, 我的 included (its 漫源 entry and the
		// shelf count), so it comes before the shared account page.
		if src.mode.isPlugin() && src.mode.pluginID() == "comic" {
			a.mobileComicRoot(c, root.key)
			return
		}
		// 我的 is one page for all seven: what it says is the source's account,
		// read from the state that source already keeps.
		if root.key == "me" || root.key == "mine" {
			a.mobileAccountPage(c)
			return
		}
		switch src.mode {
		case modeHongguo:
			a.mobileHGRoot(c, root.key)
		case modeDouyin:
			a.mobileDYRoot(c, root.key)
		case modeBili:
			a.mobileBiliRoot(c, root.key)
		case modeYouTube:
			a.mobileYTRoot(c, root.key)
		case modeRenren:
			a.mobileRRRoot(c, root.key)
		case modeTikTok:
			a.mobileTTRoot(c, root.key)
		case modeTVBox:
			a.mobileTVRoot(c, root.key)
		case modeFanqie:
			a.mobileFQRoot(c, root.key)
		case modeLive:
			a.mobileLIVERoot(c, root.key)
		case modeXimalaya:
			a.mobileXmRoot(c, root.key)
		case modePlugin:
			a.mobileDPRoot(c, root.key)
		default:
			a.mobilePlaceholder(c, src.label+" · "+root.label, "待接 "+src.mode.String()+"/"+root.key)
		}
	})
}

// mobileRootLabel is a root's own word for itself, which is what a placeholder
// page writes: the key is for dispatch, not for the frame.
func mobileRootLabel(key string) string {
	for _, r := range mobileSources[mob.src].roots {
		if r.key == key {
			return r.label
		}
	}
	return key
}

// mobileRootNote says what a root that has no phone page yet will draw.
// mobileTabBar is the floating dock: it sits over the page, not in a strip of
// its own, so the glass has the page to blur and bend -- as the native app's
// floating dock does. A veil fades the page into the dock's foot, and root
// pages keep mobDockClear under their content so the last row still scrolls
// clear of it.
func (a *app) mobileTabBar(c *ui.Context) {
	pad := mobS(mobSidePadBase)
	innerH := mobS(mobTabH) - 2*pad
	w := mobContentW() - 2*pad
	veilH := mobS(mobTabH + 28)
	ui.Column(c.Key("mob-tabs")).Absolute().Bottom(0).Left(0).Width(mobContentW()).
		Height(veilH).PassThrough().Children(func() {
		ui.Box(c.Key("mob-tabs-veil")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().
			LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: mobInk.Alpha(0), At: 0},
				{Color: mobInk.Alpha(0.04), At: 0.35},
				{Color: mobInk.Alpha(0.22), At: 1},
			}})
		dock := ui.Column(c.Key("mob-tabs-dock")).Absolute().Bottom(pad).Left(pad).
			Width(w).Height(innerH).Radius(mobS(mobRadCard)).Clip()
		mobGlass(dock).Shadow(0, 12, 26, -10, ui.RGBA(0, 0, 0, 0.50)).Children(func() {
			mobGlassSheenOn(c, innerH)
			ui.Row(c.Key("mob-tabs-row")).Width(w).Height(innerH).
				AlignItems(ui.Center).Children(func() { a.mobileTabItems(c) })
		})
	})
}

// mobileTabItems draws the bottom bar's entries: one dock root each, its mark
// over its word, marked when it is the one shown.
func (a *app) mobileTabItems(c *ui.Context) {
	src := mobileSources[mob.src]
	tok := mobTok()
	for i, r := range src.roots {
		idx := i
		on := idx == mob.root
		// The tab in use takes the source's accent, as the native docks do.
		ink := onOff(on, pal.accent, tok.textSecondary)
		ui.Column(c.Key("mob-tab-" + strconv.Itoa(i))).Height(mobS(mobTabH) - 2*mobS(mobSidePadBase)).
			Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(3)).
			OnClick(func() {
				moved := mob.root != idx
				mob.root = idx
				if moved && r.key == "history" {
					a.mobileHistoryOpen()
				}
				c.Invalidate()
			}).Children(func() {
			ui.Icon(c, r.icon).Size(mobS(21), mobS(21)).TextColor(ink)
			ui.Text(c, r.label).FontSize(mobS(mobTypeDockLabel)).TextColor(ink).
				FontWeight(onOff(on, 600, 400)).MaxLines(1)
		})
	}
}

// mobileDetailPage is the series page: cover, title, and the episode list. A
// tap on an episode plays it, with the rest in the player's 选集 sheet.
func (a *app) mobileDetailPage(c *ui.Context, s *hg.Series) {
	im := a.mobileImages()
	eps, loading, errMsg := mobHG.detailSnapshot(s.ID)
	if len(eps) == 0 && !loading && errMsg == "" {
		a.mobileHGDetailLoad(*s)
	}
	// The page runs the frame's whole width: 18 points of margin at each side,
	// and clear of the back mark at the top, which floats over it. It used to
	// keep 62 at each side for that mark, which left a column in the middle of
	// a phone's page.
	// The 简介 read also carries the series' 番茄原著 link; it is asked for
	// here too, since a feed card's series is a shallow one without it.
	a.mobileHGInfoEnsure(s.ID)
	shown := a.mobileHGShownSeries(*s)
	ui.Box(c.Key("mob-detail-page")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-detail")).Grow(1).Padding(mobS(54), mobS(18), mobS(26), mobS(18)).Gap(mobS(14)).Children(func() {
			ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(mobS(96), mobS(128)).Radius(mobS(mobRadTile)).Clip().Background(pal.well).Children(func() {
					mobileCoverArt(c, s.CoverURL, s.Title, im, mobS(34))
				})
				ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
					ui.Text(c, s.Title).FontSize(mobS(19)).FontWeight(600).TextColor(pal.strong).MaxLines(2)
					if s.Score != "" {
						ui.Text(c, "评分 "+s.Score).FontSize(mobS(12)).TextColor(pal.faint)
					}
					if s.EpisodeCount > 0 {
						ui.Text(c, strconv.Itoa(s.EpisodeCount)+" 集").FontSize(mobS(12)).TextColor(pal.muted)
					}
					if s.DisplayStatus() != "" {
						ui.Text(c, s.DisplayStatus()).FontSize(mobS(12)).TextColor(pal.muted)
					}
				})
			})
			if s.Abstract != "" {
				ui.Text(c, s.Abstract).FontSize(mobS(13)).TextColor(pal.muted).MaxLines(8)
			}
			// 继续播放 stands above 选集: the one thing a viewer coming back
			// to a title wants is the episode they were on, and picking another
			// one is what they do only when that is not it.
			if idx, at, ok := a.mobileDetailResume(s, eps); ok {
				a.mobileDetailResumeKey(c, s, eps, idx, at)
			}
			// 番茄原著: the novel this title adapts, read in MyFanqie.
			if novel := shown.RelatedNovel; novel != nil {
				a.mobileHGNovelCard(c, novel, shown.Title, mobContentW()-mobS(36))
			}
			switch {
			case loading:
				ui.Text(c, "正在读取选集…").FontSize(mobS(12)).TextColor(pal.faint)
			case errMsg != "":
				ui.Text(c, errMsg).FontSize(mobS(12)).TextColor(pal.accent).MaxLines(3)
			case len(eps) > 0:
				a.mobileHGDetailEps(c, s, eps)
			}
		})
		a.mobileBack(c)
	})
}

// mobResumeMark is where a title stopped: the episode it was on and how far
// into it. Two stores answer that question and each misses what the other has
// -- the hub timeline is what a phone's player writes (and what the desktop
// writes too), while 红果's own history is only ever written by the desktop's
// 红果 player, and is the only one that knows the second inside an episode or
// the ids of the episodes behind it.
type mobResumeMark struct {
	epID  string
	index int // 集号, as 红果 numbers them
	at    time.Duration
	dur   time.Duration
	when  time.Time
}

// mobileDetailResume is where this title left off, and which of the page's
// episodes that is. ok is false when there is nothing to resume, or when the
// page has not read the episodes yet -- a key with no entry to land on is a key
// that would open the first episode and call it a resume.
func (a *app) mobileDetailResume(s *hg.Series, eps []hg.Episode) (idx int, at time.Duration, ok bool) {
	if s == nil || s.ID == "" || len(eps) == 0 {
		return 0, 0, false
	}
	mark, has := a.mobileResumeMark(s.ID)
	if !has {
		return 0, 0, false
	}
	idx = -1
	if mark.epID != "" {
		for i := range eps {
			if eps[i].ID == mark.epID {
				idx = i
				break
			}
		}
	}
	// A mark written before the id was kept has the number alone.
	if idx < 0 && mark.index > 0 {
		for i := range eps {
			if eps[i].Index == mark.index {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return 0, 0, false
	}
	at = mark.at
	// Watched through is not a point to resume at: the next episode is where
	// the viewer actually is. The last one played out starts over, since there
	// is nothing after it.
	dur := eps[idx].Duration
	if dur <= 0 {
		dur = mark.dur
	}
	if at > 0 && dur > 0 && at >= dur-mobResumeMargin {
		if idx+1 < len(eps) {
			return idx + 1, 0, true
		}
		return idx, 0, true
	}
	if at < 0 {
		at = 0
	}
	return idx, at, true
}

// mobileResumeMark reads where a title stopped, from the newer of the two
// stores that keep it. a.hg and not ensureHG: a page reached without 红果 ever
// having been opened has no history to read, and building the client there
// would be a network start for nothing.
func (a *app) mobileResumeMark(seriesID string) (mobResumeMark, bool) {
	var mark mobResumeMark
	found := false
	if a.hub != nil {
		if it, ok := a.hub.Get(hub.Hongguo, seriesID); ok && it.ID != "" {
			if !it.Live && (it.Episode > 0 || it.Progress > 0) {
				mark = mobResumeMark{index: it.Episode, at: it.Progress, dur: it.Duration, when: it.WatchedAt}
				found = true
			}
		}
	}
	if h := a.hg; h != nil && h.hist != nil {
		if e, ok := hgMergedProgress(h, seriesID); ok && (!found || e.UpdatedAt.After(mark.when)) {
			at := e.Position
			if p, seen := e.Positions[e.EpisodeID]; seen && p > 0 && e.EpisodeID != "" {
				at = p
			}
			mark = mobResumeMark{epID: e.EpisodeID, index: e.EpisodeIndex, at: at, dur: e.Duration, when: e.UpdatedAt}
			found = true
		}
	}
	return mark, found
}

// mobResumeMargin is how close to the end counts as watched through, the same
// margin the timeline's Finished reads with.
const mobResumeMargin = 3 * time.Second

// mobileDetailResumeKey is 继续播放: the episode number and the second it stopped
// at, on a key the width of the page. It reads as one line -- "继续播放 · 第 12 集
// · 03:41" -- because on a phone the whole row is one target.
func (a *app) mobileDetailResumeKey(c *ui.Context, s *hg.Series, eps []hg.Episode, idx int, at time.Duration) {
	ep := eps[idx]
	n := idx + 1
	if ep.Index > 0 {
		n = ep.Index
	}
	line := "继续播放 · 第 " + strconv.Itoa(n) + " 集"
	if at > 0 {
		line += " · " + mobileClock(at)
	}
	ui.Row(c.Key("mob-detail-resume")).Height(mobS(44)).Radius(mobS(10)).
		AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(7)).
		Background(pal.accent).
		OnClick(func() { a.mobileHGPlayAt(*s, eps, idx, at) }).Children(func() {
		ui.Icon(c, iconPlay).Size(mobS(13), mobS(13)).TextColor(white)
		ui.Text(c, line).FontSize(mobS(14)).FontWeight(600).TextColor(white).SingleLine()
	})
}

// mobHGDetailGroupSize is how many episodes a range of 选集 holds on the detail
// page. Sixty, where the desktop and the player's sheet group by thirty: a page
// is read with a thumb rather than paged through, and most serials come in one
// season of that length, so the range row disappears and the whole season is on
// the page at once instead of half of it and a tap away from the rest. A long
// serial still gets ranges, just fewer and larger ones.
const mobHGDetailGroupSize = 60

// mobileHGDetailEps is 选集 on a series' page: the seasons the title comes in,
// the range of episodes in view, and the episodes themselves. It is the
// desktop's series page in a phone's measure -- sixty to a range
// (mobHGDetailGroupSize), and as many to a row as the measure holds, every cell
// as wide as its own word -- so a hundred-episode serial reads as a keypad
// rather than a column of numbers.
func (a *app) mobileHGDetailEps(c *ui.Context, s *hg.Series, eps []hg.Episode) {
	head := func(text string) {
		ui.Text(c, text).FontSize(mobS(14)).FontWeight(600).TextColor(pal.strong)
	}
	if seasons := mobHG.detailSeasons; len(seasons) > 1 {
		ui.ScrollHorizontal(c.Key("mob-detail-seasons")).Height(mobS(40)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			for i := range seasons {
				i := i
				sn := seasons[i]
				on := sn.SeriesID == s.ID || sn.Current
				label := hgSeasonBaseLabel(sn, i)
				if sn.IsUpcoming() {
					label += " · 待上线"
				}
				// 待上线 is a season nothing plays yet: it is drawn, dim, and
				// a tap does nothing, as the desktop's own pill does.
				mobilePageChip(c, "mob-detail-season-"+strconv.Itoa(i), label, on, sn.IsUpcoming(), func() {
					if sn.IsUpcoming() || sn.SeriesID == "" || on {
						return
					}
					a.mobileHGSeasonSwitch(s, sn)
				})
			}
		})
	}
	groups := (len(eps) + mobHGDetailGroupSize - 1) / mobHGDetailGroupSize
	g := mobHG.detailGroup
	if g < 0 || g >= groups {
		g, mobHG.detailGroup = 0, 0
	}
	head("选集")
	if groups > 1 {
		ui.ScrollHorizontal(c.Key("mob-detail-ranges")).Height(mobS(40)).Gap(mobS(8)).
			AlignItems(ui.Center).Children(func() {
			for i := 0; i < groups; i++ {
				i := i
				lo := i*mobHGDetailGroupSize + 1
				hi := min(len(eps), (i+1)*mobHGDetailGroupSize)
				mobilePageChip(c, "mob-detail-range-"+strconv.Itoa(i),
					strconv.Itoa(lo)+"-"+strconv.Itoa(hi), i == g, false, func() {
						mobHG.detailGroup = i
						c.Invalidate()
					})
			}
		})
	}
	start, end := g*mobHGDetailGroupSize, min(len(eps), (g+1)*mobHGDetailGroupSize)
	refs := make([]mobEpRef, 0, end-start)
	for i := start; i < end; i++ {
		idx, ep := i, eps[i]
		label := strconv.Itoa(ep.Index)
		if ep.Index <= 0 {
			label = strconv.Itoa(i + 1)
		}
		refs = append(refs, mobEpRef{label: label, play: func() { a.mobileHGPlay(*s, eps, idx) }})
	}
	mobilePageEpGrid(c, "mob-detail-ep", refs, -1, func(i int) { refs[i].play() })
}

// mobileBack floats the back mark over a full-bleed page, as the native apps
// do, instead of taking a row off the top of the frame. It sits where the
// status bar was: the frame runs to the screen's edge, so the top corner is
// the first place a thumb looks.
func (a *app) mobileBack(c *ui.Context) {
	ui.Row(c.Key("mob-back")).Absolute().Top(mobS(6)).Left(mobS(14)).Size(mobS(34), mobS(34)).
		Radius(mobS(mobRadControl)).Background(ui.RGBA(0, 0, 0, 0.42)).
		AlignItems(ui.Center).Justify(ui.Center).
		OnClick(func() {
			// The mark sits on whichever page is on top (detail, pick,
			// history), so it pops exactly what the back key pops.
			a.mobilePop(c)
		}).Children(func() {
		ui.Icon(c, iconBack).Size(mobS(18), mobS(18)).TextColor(white)
	})
}

// mobilePlaceholder is scaffolding for the roots not wired yet.
func (a *app) mobilePlaceholder(c *ui.Context, title, sub string) {
	ui.Column(c.Key("mob-ph")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(8)).Padding(24, 0).Children(func() {
		ui.Text(c, title).FontSize(mobS(19)).FontWeight(600).TextColor(pal.strong).MaxLines(2).TextAlign(ui.Center)
		ui.Text(c, sub).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(2).TextAlign(ui.Center)
	})
}

// mobileTheme paints the phone dark, as the native short-video apps stay over
// their video whatever the system theme. The palette is the app's, so the
// accent and the series pages keep their own colors.
func (a *app) mobileTheme(c *ui.Context) {
	pal = paletteFor(true, a.mode)
	// The phone's accent is its own contrast-safe pair, the brighter colour on
	// the dark frame (mobile_design.go); the palette's accent stays the
	// desktop's, which the rest of the app is drawn in.
	pal.accent = mobAccentFor(a.mode, true)
	t := baseDark
	t.Background, t.Text, t.TextMuted = mobInk, pal.text, pal.muted
	t.Accent, t.AccentText = pal.accent, white
	t.Font = appFont
	c.SetTheme(&t)
}
