package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// The phone's 直播 account page, and the login it opens. The desktop keeps a
// 直播平台账号管理 dialog: a rail of the four platforms with a dot on the ones
// signed in, a count under them, and that platform's code or account on the
// right. A phone has no dialog furniture, so the same four live on the 我的
// page every source shares, and a tap opens one platform's login full frame.
//
// The flows are the desktop's own -- 虎牙's native code, 斗鱼's web page and
// the code it draws, B站's and 抖音's code -- and so are the cookies they
// write; only the boxes around them are this fork's (2026-12-09).
//
// It matters more here than on a desk: 虎牙 and 斗鱼 answer a stranger with a
// capped definition, so an anonymous phone never sees 原画.

// mobileLiveAuthPlatforms are the platforms the phone's 直播 account page and
// login sheet handle: the four whose QR or web logins this sheet draws.
// MyLive also lists overseas platforms on the desktop, which have no login
// flow here yet.
var mobileLiveAuthPlatforms = mobileLivePlatforms[1:]

// mobileLiveLoggedInCount counts the phone's four platforms that are signed in.
func (a *app) mobileLiveLoggedInCount(l *liveApp) int {
	n := 0
	for _, p := range mobileLiveAuthPlatforms {
		if a.livePlatformLoggedIn(l, p) {
			n++
		}
	}
	return n
}

// mobileLiveAuthLogin is what the 我的 page says a platform is for.
func mobileLiveAuthNote(p livepkg.Platform) string {
	switch p {
	case livepkg.PlatformBili:
		return "已解锁原画蓝光与弹幕发送"
	case livepkg.PlatformDouyin:
		return "已解锁高码率直播流与纯净弹幕"
	default:
		return "已解锁高码率原画直播"
	}
}

// mobileLIVEMe is 我的 for this source: who is signed in across the four
// platforms, the way into each, and the pages every source shares.
func (a *app) mobileLIVEMe(c *ui.Context) {
	l := a.ensureLive()
	ui.Scroll(c.Key("mob-live-me")).Grow(1).Padding(mobS(18), mobS(16), mobS(18)+mobDockClear(), mobS(16)).Gap(mobS(14)).Children(func() {
		ui.Column(c.Key("mob-live-me-head")).Width(mobContentW() - mobS(32)).Gap(mobS(4)).Children(func() {
			ui.Text(c, "直播平台账号").FontSize(mobS(17)).FontWeight(700).TextColor(mobRail).SingleLine()
			loggedCnt := 0
			if l != nil {
				loggedCnt = a.mobileLiveLoggedInCount(l)
			}
			ui.Text(c, onOff(loggedCnt > 0,
				fmt.Sprintf("已登录 %d/4 平台 · 扫码解锁原画码率与弹幕互动", loggedCnt),
				"尚未登录平台 · 扫码解锁原画码率与弹幕互动")).
				FontSize(mobS(12)).TextColor(mobDim).MaxLines(2)
		})
		if l == nil {
			a.mobileXmErrorRow(c, "mob-live-me-err", "直播还没就绪，稍后再试", func() { a.redraw() })
		} else {
			for _, p := range mobileLiveAuthPlatforms {
				a.mobileLIVEPlatRow(c, l, "mob-live-plat:"+string(p), p)
			}
		}
		a.mobileSettingsSections(c)
	})
}

// mobileLIVEPlatRow is one platform on the account page: its dot, whether it
// is signed in, and what that unlocked. A tap opens its login, or, when it is
// already signed in, the page that says so and offers 退出登录.
func (a *app) mobileLIVEPlatRow(c *ui.Context, l *liveApp, key string, p livepkg.Platform) {
	logged := a.livePlatformLoggedIn(l, p)
	ui.Row(c.Key(key)).Width(mobContentW()-mobS(32)).Height(mobS(60)).Radius(mobS(12)).
		Background(pal.raised).Padding(0, mobS(14)).Gap(mobS(10)).AlignItems(ui.Center).
		OnClick(func() {
			a.mobileLIVEAuthStart(p)
			a.redraw()
		}).Children(func() {
		ui.Box(c.Key(key+"-badge")).Size(mobS(30), mobS(30)).Radius(mobS(mobRadChip)).
			Background(livePlatformColor(p).Alpha(0.16)).AlignItems(ui.Center).
			Justify(ui.Center).Children(func() {
			ui.Box(c).Size(mobS(10), mobS(10)).Radius(mobS(3)).Background(livePlatformColor(p))
		})
		ui.Column(c.Key(key + "-tx")).Grow(1).Gap(mobS(3)).Children(func() {
			ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, livePlatformLabel(p)).FontSize(mobS(14.5)).FontWeight(600).TextColor(pal.strong).SingleLine()
				ui.Box(c).Size(mobS(6), mobS(6)).Radius(mobS(2)).
					Background(onOff(logged, ui.Hex("#10b981"), pal.faint.Alpha(0.45)))
			})
			ui.Text(c, onOff(logged, mobileLiveAuthNote(p), "未登录 · 点这里扫码")).
				FontSize(mobS(11.5)).TextColor(onOff(logged, ui.Hex("#10b981"), pal.muted)).MaxLines(1)
		})
		ui.Text(c, onOff(logged, "管理", "登录")).FontSize(mobS(12.5)).FontWeight(600).
			TextColor(onOff(logged, pal.muted, mobRail)).SingleLine()
		ui.Text(c, "›").FontSize(mobS(16)).TextColor(pal.faint).SingleLine()
	})
}

// mobileLIVEAuthStart covers the frame with one platform's login. The flows
// read l.auth.open as "a login is on screen" -- their polls stop when it
// drops -- so it goes up here rather than only on the desktop's dialog.
func (a *app) mobileLIVEAuthStart(p livepkg.Platform) {
	l := a.ensureLive()
	if !livepkg.IsLivePlatform(p) {
		p = livepkg.PlatformHuya
	}
	mobLive.authOpen, mobLive.authPlat = true, p
	l.auth.open = true
	// Not direct: a direct dialog shuts itself as soon as the platform signs
	// in, and this sheet is where the phone reads that it did.
	l.auth.direct = false
	a.liveSelectAuthPlatform(p)
}

// mobileLIVEAuthClose drops the sheet and everything it started.
func (a *app) mobileLIVEAuthClose() {
	mobLive.authOpen = false
	if a.ml == nil {
		return
	}
	a.liveStopHuyaQR()
	a.liveDestroyAuthWebView()
	a.liveStopInlineDouyinLogin()
	if a.bili != nil && !a.bili.loginOpen && a.bili.qrCancel != nil {
		a.bili.qrCancel()
		a.bili.qrCancel = nil
		a.bili.qrLoading = false
	}
	a.ml.auth.open = false
	a.ml.auth.showFullWeb = false
	a.ml.auth.pasteOpen = false
	a.ml.auth.errMsg = ""
}

// mobileLIVEAuthSheet is one platform's login, full frame: the code it draws
// or the page it hands over, the count it is part of, and the way out. The
// columns keep a phone's measure on a tablet's screen -- a 1350-point code
// and two buttons the width of the frame read as a page, not a login
// (2026-12-09).
func (a *app) mobileLIVEAuthSheet(c *ui.Context) {
	l := a.ensureLive()
	if l == nil {
		mobLive.authOpen = false
		return
	}
	plat := mobLive.authPlat
	if !livepkg.IsLivePlatform(plat) {
		plat = livepkg.PlatformHuya
	}
	logged := a.livePlatformLoggedIn(l, plat)
	fullWeb := (plat == livepkg.PlatformHuya || plat == livepkg.PlatformDouyu) && l.auth.showFullWeb && l.auth.wv != nil
	v := a.liveLoginViewOf(l, plat)
	tint := livePlatformColor(plat)

	colW := mobContentW()
	if !fullWeb && colW > mobS(440) {
		colW = mobS(440)
	}

	ui.Column(c.Key("mob-live-auth")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.Hex("#0C0C0E")).AlignItems(ui.Center).Children(func() {
		ui.Column(c.Key("mob-live-auth-col")).Width(colW).Grow(1).Children(func() {
			ui.Row(c.Key("mob-live-auth-bar")).Width(colW).Height(mobS(52)).Padding(0, mobS(12)).
				Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
				ui.Row(c.Key("mob-live-auth-close")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
					Background(ui.RGBA(255, 255, 255, 0.08)).AlignItems(ui.Center).
					Justify(ui.Center).OnClick(func() {
					a.mobileLIVEAuthClose()
					a.redraw()
				}).Children(func() {
					ui.Icon(c, iconClose).Size(mobS(15), mobS(15)).TextColor(mobRail)
				})
				ui.Column(c).Grow(1).Gap(mobS(1)).Children(func() {
					ui.Text(c, "登录 "+livePlatformLabel(plat)).FontSize(mobS(15)).FontWeight(600).
						TextColor(white).SingleLine()
					ui.Text(c, fmt.Sprintf("已登录 %d/4 平台", a.mobileLiveLoggedInCount(l))).
						FontSize(mobS(11)).TextColor(mobDim).SingleLine()
				})
			})
			ui.Box(c).Width(colW).Padding(0, mobS(16)).Children(func() {
				labels := make([]string, 0, len(mobileLiveAuthPlatforms))
				idx := 0
				for i, p := range mobileLiveAuthPlatforms {
					labels = append(labels, livePlatformLabel(p))
					if p == plat {
						idx = i
					}
				}
				a.mobilePillRow(c, "mob-live-auth-pills", labels, idx, func(i int) {
					if i < len(mobileLiveAuthPlatforms) && mobileLiveAuthPlatforms[i] != plat {
						a.mobileLIVEAuthStart(mobileLiveAuthPlatforms[i])
						a.redraw()
					}
				})
			})

			if fullWeb {
				ui.Row(c.Key("mob-live-auth-wvbar")).Width(colW).Height(mobS(40)).Padding(0, mobS(12)).
					Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "登录后自动保存状态").FontSize(mobS(11.5)).TextColor(mobDim).Grow(1).SingleLine()
					ui.Box(c.Key("mob-live-auth-wvdone")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
						Background(ui.RGBA(255, 255, 255, 0.1)).AlignItems(ui.Center).Justify(ui.Center).
						OnClick(func() {
							a.liveFinishWebLoginNow(plat)
							a.redraw()
						}).Children(func() {
						ui.Text(c, "完成并保存").FontSize(mobS(12)).FontWeight(600).TextColor(mobRail)
					})
					ui.Box(c.Key("mob-live-auth-wvqr")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
						Background(ui.RGBA(255, 255, 255, 0.06)).AlignItems(ui.Center).Justify(ui.Center).
						OnClick(func() {
							l.auth.showFullWeb = false
							a.redraw()
						}).Children(func() {
						ui.Text(c, "返回二维码").FontSize(mobS(12)).FontWeight(600).TextColor(mobRail)
					})
				})
				ui.WebView(c.Key("mob-live-auth-wv"), l.auth.wv).Grow(1)
				return
			}

			ui.Scroll(c.Key("mob-live-auth-body")).Width(colW).Grow(1).
				Padding(0, mobS(16), mobS(20), mobS(16)).Gap(mobS(14)).Children(func() {
				if logged {
					a.mobileLIVEAuthLogged(c, plat)
					return
				}
				side := colW - mobS(120)
				if side > mobS(232) {
					side = mobS(232)
				}
				ui.Box(c.Key("mob-live-auth-qr")).Size(side, side).Radius(mobS(14)).Padding(mobS(12)).
					Background(white).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					switch {
					case v.bmp != nil:
						ui.Image(c, v.bmp).Size(side-mobS(24), side-mobS(24)).Fit(ui.Contain).
							Opacity(onOff(v.scanned || v.expired, float32(0.24), 1))
						if v.expired {
							ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
								Background(ui.RGBA(255, 255, 255, 0.86)).AlignItems(ui.Center).
								Justify(ui.Center).Gap(mobS(8)).Children(func() {
								ui.Text(c, "二维码已过期").FontSize(mobS(12.5)).FontWeight(600).
									TextColor(ui.Hex("#111827"))
							})
						} else if v.scanned {
							ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
								Background(ui.RGBA(255, 255, 255, 0.86)).AlignItems(ui.Center).
								Justify(ui.Center).Gap(mobS(6)).Children(func() {
								ui.Text(c, "扫码成功").FontSize(mobS(13.5)).FontWeight(700).
									TextColor(ui.Hex("#059669"))
								ui.Text(c, "请在手机上点击确认").FontSize(mobS(11.5)).
									TextColor(ui.Hex("#374151"))
							})
						}
					case v.loading:
						ui.Spinner(c).Size(mobS(24), mobS(24)).TextColor(tint).
							Label("正在加载二维码")
					default:
						ui.Text(c, "没拿到二维码").FontSize(mobS(12.5)).TextColor(ui.Hex("#111827"))
					}
				})
				ui.Text(c, v.status).FontSize(mobS(12.5)).FontWeight(onOff(v.scanned, 600, 400)).
					TextColor(onOff(v.scanned, ui.Hex("#10b981"), mobDim)).TextAlign(ui.Center).MaxLines(3)
				ui.Row(c.Key("mob-live-auth-ops")).Width(colW - mobS(32)).Gap(mobS(8)).Children(func() {
					if v.refresh != nil {
						a.mobileLIVEAuthButton(c, "mob-live-auth-refresh", "刷新二维码", tint, true, func() {
							v.refresh()
							a.redraw()
						})
					}
					if plat == livepkg.PlatformHuya || plat == livepkg.PlatformDouyu {
						a.mobileLIVEAuthButton(c, "mob-live-auth-web", "网页密码登录", ui.Color{}, false, func() {
							if l.auth.wv == nil || l.auth.wvPlatform != plat {
								a.liveStartWebLogin(plat)
							}
							l.auth.showFullWeb = l.auth.wv != nil
							a.redraw()
						})
					}
				})
				ui.Text(c, "扫码后自动登录并解锁高码率；手机上用 虎牙 / 斗鱼 App 扫这一屏").
					FontSize(mobS(11)).TextColor(pal.faint).MaxLines(2)
			})
		})
	})
}

// mobileLIVEAuthLogged is the card a signed-in platform shows: which one it
// is, what that unlocked, and the way out. It fills the sheet's column, not
// the frame: the column keeps a phone's measure on a tablet, and a row sized
// to the frame ran its 退出登录 off the right edge (2026-12-09).
func (a *app) mobileLIVEAuthLogged(c *ui.Context, plat livepkg.Platform) {
	ui.Column(c.Key("mob-live-auth-done")).FillWidth().Gap(mobS(10)).
		AlignItems(ui.Center).Padding(mobS(24), 0).Children(func() {
		ui.Box(c).Size(mobS(46), mobS(46)).Radius(mobS(mobRadControl)).
			Background(livePlatformColor(plat).Alpha(0.18)).AlignItems(ui.Center).
			Justify(ui.Center).Children(func() {
			ui.Icon(c, iconCheck).Size(mobS(22), mobS(22)).TextColor(livePlatformColor(plat))
		})
		ui.Row(c).Gap(mobS(6)).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(mobS(8), mobS(8)).Radius(mobS(2)).Background(ui.Hex("#10b981"))
			ui.Text(c, livePlatformLabel(plat)+" 已登录").FontSize(mobS(15)).FontWeight(700).
				TextColor(white).SingleLine()
		})
		ui.Text(c, mobileLiveAuthNote(plat)).FontSize(mobS(12.5)).TextColor(mobDim).
			TextAlign(ui.Center).MaxLines(2)
		ui.Row(c).FillWidth().Gap(mobS(8)).Padding(mobS(4), 0).Children(func() {
			a.mobileLIVEAuthButton(c, "mob-live-auth-relogin", "重新登录", ui.Color{}, false, func() {
				a.mobileLIVEAuthStart(plat)
				a.redraw()
			})
			a.mobileLIVEAuthButton(c, "mob-live-auth-logout", "退出登录", ui.RGBA(230, 57, 70, 0.9), true, func() {
				a.liveLogoutPlatform(plat)
				a.redraw()
			})
		})
	})
}

// mobileLIVEAuthButton is one button of the sheet: equal shares of the row,
// the one carrying the platform's colour filled with it.
func (a *app) mobileLIVEAuthButton(c *ui.Context, key, label string, tint ui.Color, filled bool, tap func()) {
	bg := ui.RGBA(255, 255, 255, 0.08)
	ink := mobRail
	if filled {
		bg, ink = tint, white
	}
	ui.Box(c.Key(key)).Grow(1).Height(mobS(38)).Radius(mobS(mobRadControl)).
		AlignItems(ui.Center).Justify(ui.Center).Background(bg).OnClick(tap).Children(func() {
		ui.Text(c, label).FontSize(mobS(13)).FontWeight(600).TextColor(ink).SingleLine()
	})
}
