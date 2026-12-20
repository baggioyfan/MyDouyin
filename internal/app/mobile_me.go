package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

// 我的 on a phone: who the source in use is signed in as, and the way in or out.
// The login itself is the source's own -- Douyin's scanned page, Bilibili's
// code, TikTok's web view -- so this file draws the state those flows already
// keep (a.login, biliApp.qrBmp, rrApp.qrBmp, ttWeb) in a phone-shaped sheet
// instead of writing a second login of its own.
//
// That is the same split as the pages: the flow is upstream's, the frame is
// this fork's.

// mobileAuth is one source's account, as the frame needs it.
type mobileAuth struct {
	signedIn bool
	name     string
	detail   string
	avatar   string

	// open starts the source's own login; close drops it.
	open  func()
	close func()

	// A source logs in through a code it draws, or through a page.
	qr      *ui.Bitmap
	status  string
	web     bool // a page is showing: ui.WebView of webView()
	webView func(c *ui.Context) ui.Element

	// what to say when the source has no account at all
	note string
}

// mobileAuthOf reads the account of the source in use from the app's own state.
func (a *app) mobileAuthOf(mode appMode) mobileAuth {
	switch mode {
	case modeDouyin, modeTikTok:
		name := "抖音"
		if mode == modeTikTok {
			name = "TikTok"
		}
		au := mobileAuth{
			open: func() {
				if mode == modeTikTok {
					a.openTikTokLogin()
					return
				}
				a.openLogin()
			},
			close: func() {
				if mode == modeTikTok {
					a.ttWeb.layout, a.ttWeb.login = false, false
					return
				}
				a.loginOpen = false
				a.login.verify = false
			},
			name: name,
		}
		// The source in use keeps its account in the app's own state. dySnap
		// holds Douyin's only while TikTok is the one in use (ttSnap the
		// other way), so reading it here made a Douyin login show as signed
		// out on a phone (2026-12-04).
		au.signedIn = a.signedIn
		if au.signedIn {
			au.name = mobileFirst(a.me.Name, name)
			au.avatar = a.me.Avatar
			au.detail = mobileJoin(a.me.Handle, a.me.Place)
		}
		if mode == modeTikTok {
			if a.ttWeb.v != nil && a.ttWeb.layout {
				au.web = true
				au.webView = func(c *ui.Context) ui.Element {
					return ui.WebView(c.Key("mob-tt-web"), a.ttWeb.v).Grow(1)
				}
			}
		} else {
			au.qr, au.status = a.login.qr, a.login.status
			// A phone cannot scan a code on its own screen, yet a tablet's
			// code is scanned by another phone: Douyin's login page is asked
			// for the desktop one and the code drawn here, with the page a
			// tap away for 短信、密码 (mobileLoginSheet).
			if a.web.v != nil {
				au.web = true
				au.webView = func(c *ui.Context) ui.Element {
					return ui.WebView(c.Key("mob-dy-web"), a.web.v).Grow(1)
				}
			}
		}
		return au
	case modeBili:
		au := mobileAuth{
			open:  a.biliOpenLogin,
			close: a.biliCloseLogin,
			name:  "B站",
			note:  "登录后才有 1080P+/4K、动态和我的",
		}
		if a.bili != nil {
			acc := a.bili.account
			au.signedIn = acc.MID != 0
			if au.signedIn {
				au.name = biliFirstNonEmpty(acc.Name, "B 站用户")
				au.avatar = acc.Avatar
				if acc.Level > 0 {
					au.detail = "LV" + strconv.Itoa(acc.Level)
					if acc.IsVIP() {
						au.detail += " · " + biliFirstNonEmpty(acc.VIPLabel, "大会员")
					}
				}
			}
			au.qr, au.status = a.bili.qrBmp, biliFirstNonEmpty(a.bili.qrMsg, "等待扫码…")
		}
		return au
	case modeRenren:
		au := mobileAuth{
			open:  a.rrOpenLogin,
			close: a.rrCloseLogin,
			name:  "人人",
			note:  "登录后可以看会员剧集与收藏",
		}
		if a.rr != nil {
			acc := a.rr.account
			au.signedIn = a.rr.signedIn
			if au.signedIn {
				au.name = mobileFirst(acc.Nickname, "人人用户")
				au.avatar = acc.Avatar
				if acc.IsVIP {
					au.detail = "会员"
				}
			}
			au.qr, au.status = a.rr.qrBmp, mobileFirst(a.rr.qrMsg, "等待扫码…")
		}
		return au
	case modeHongguo:
		return mobileAuth{
			name: "红果",
			note: "红果不用账号：这台设备本身就是一个匿名身份，看得见的都能看",
		}
	case modeFanqie:
		// The account page reads what the service already verified: nickname,
		// picture, VIP -- the same the desktop's MyFanqie shows. The login
		// itself stays a desktop affair, so open is nil either way.
		au := mobileAuth{name: "番茄"}
		note := "未登录：免费章节直接读，登录后可读书架同步和付费章节"
		if f := a.fq; f != nil && f.svc != nil {
			if st := f.svc.AuthStatus(); st.Authenticated {
				au.signedIn = true
				au.name = mobileFirst(st.Nickname, "番茄用户")
				au.avatar = st.AvatarURL
				if st.IsVIP {
					au.detail = "会员"
				}
				note = "已登录" + onOff(st.Expired, "（会话过期，去桌面端重新登录）", "")
			}
		}
		au.note = note + "；番茄的网页登录在桌面端的 MyFanqie 里做"
		return au
	case modeYouTube:
		return mobileAuth{
			name: "YouTube",
			note: "YouTube 的登录要过 Google 的账号验证，手机端还没接；桌面端可以登",
		}
	case modeTVBox:
		return mobileAuth{
			name: "网盘",
			note: "网盘登录要在桌面端的设置里添加",
		}
	case modeLive:
		// Four platforms, not one account: mobileAccountPage hands this mode
		// to mobileLIVEMe, and the login it opens is mobileLIVEAuthSheet.
		return mobileAuth{name: "直播"}
	case modeXimalaya:
		au := mobileAuth{
			open:  a.xmOpenLogin,
			close: a.xmCloseLogin,
			name:  "喜马拉雅",
			note:  "登录后收听历史和订阅跟着账号走，免费内容不登录也能听",
		}
		if x := a.xm; x != nil && x.svc != nil {
			au.signedIn = x.svc.LoggedIn()
			if au.signedIn {
				sess := x.svc.CurrentSession()
				au.name = "喜马拉雅"
				au.detail = firstNonEmptyStr(sess.Nickname, "已登录")
				au.avatar = sess.AvatarURL
				if sess.IsVIP {
					au.detail += " · VIP"
				}
			}
			if x.auth.open {
				au.qr, au.status = x.auth.qrBmp, firstNonEmptyStr(x.auth.qrMsg, x.auth.qrErr, "等待扫码…")
			}
		}
		return au
	}
	return mobileAuth{name: "账号"}
}

// mobileAccountPage is 我的: the account of the source in use, the way in, and
// the 追剧 the phone keeps for 红果.
func (a *app) mobileAccountPage(c *ui.Context) {
	// 直播 is not one account but four: the desktop's 直播平台账号管理, folded
	// into the page every source shares.
	if a.mode == modeLive {
		a.mobileLIVEMe(c)
		return
	}
	// The desktop asks for the account anew as its card opens (accountCard's
	// hover); a phone's 我的 page is the card, so it asks as it draws. The
	// gate keeps it to one fetch per cooldown: a login whose profile read
	// failed once -- a phone's first moments offline -- fills here instead of
	// standing 已登录 with no name and no avatar (2026-12-09).
	if (a.mode == modeDouyin || a.mode == modeTikTok) && a.signedIn {
		a.refreshMe()
	}
	au := a.mobileAuthOf(a.mode)
	ui.Scroll(c.Key("mob-me")).Grow(1).Padding(mobS(18), mobS(64)).Gap(mobS(16)).Children(func() {
		ui.Row(c).Gap(mobS(14)).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(mobS(56), mobS(56)).Radius(mobS(mobRadGroup)).Clip().Background(pal.raised).
				Children(func() {
					if au.avatar != "" {
						mobileCover(c, au.avatar, a.mobileImages())
					}
				})
			ui.Column(c).Grow(1).Gap(mobS(4)).Children(func() {
				ui.Text(c, au.name).FontSize(mobS(17)).FontWeight(600).
					TextColor(pal.strong).MaxLines(1)
				line := "免登录"
				if au.open != nil {
					line = "未登录"
				}
				if au.signedIn {
					line = "已登录"
					if au.detail != "" {
						line += " · " + au.detail
					}
				}
				ui.Text(c, line).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(1)
			})
		})
		// 观看历史 sits above the account: it is every source's own page, and
		// it reads whether the account is signed in or not.
		mobileAction(c, "观看历史", false, func() { a.mobileHistoryOpen() })
		a.mobileSyncSection(c)
		if au.open == nil {
			ui.Text(c, au.note).FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(4)
			return
		}
		if au.signedIn {
			mobileAction(c, "退出登录", false, func() {
				switch a.mode {
				case modeDouyin:
					a.logout()
				case modeTikTok:
					a.logout()
				case modeBili:
					a.biliLogout()
				case modeRenren:
					a.rrLogout()
				}
				a.redraw()
			})
			return
		}
		if au.note != "" {
			ui.Text(c, au.note).FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(3)
		}
		mobileAction(c, "登录", true, func() {
			au.open()
			a.redraw()
		})
	})
}

// mobileAction is a full-width button of the account page.
func mobileAction(c *ui.Context, label string, primary bool, tap func()) {
	bg, ink := pal.raised, pal.strong
	if primary {
		bg, ink = pal.accent, white
	}
	ui.Row(c.Key("mob-act-" + label)).Height(mobS(44)).Radius(mobS(12)).Background(bg).
		AlignItems(ui.Center).Justify(ui.Center).OnClick(tap).Children(func() {
		ui.Text(c, label).FontSize(mobS(14)).FontWeight(600).TextColor(ink)
	})
}

// mobileLoginSheet is the source's own login, full frame: the code it draws, or
// the page it opens, with the one line that says what it waits for.
// mobileLoginOn says whether a source's login sheet covers the frame. Each
// source keeps its own switch, so this is the one place that reads all four.
func (a *app) mobileLoginOn() bool {
	switch a.mode {
	case modeDouyin:
		return a.loginOpen
	case modeTikTok:
		return a.ttWeb.layout && a.ttWeb.login
	case modeBili:
		return a.bili != nil && a.bili.loginOpen
	case modeRenren:
		return a.rr != nil && a.rr.loginOpen
	case modeXimalaya:
		return a.xm != nil && a.xm.auth.open
	case modeLive:
		return mobLive.authOpen
	}
	return false
}

// mobileLoginOff drops it, the way the sheet's own close mark does.
func (a *app) mobileLoginOff() {
	if a.mode == modeLive {
		a.mobileLIVEAuthClose()
		return
	}
	if au := a.mobileAuthOf(a.mode); au.close != nil {
		au.close()
	}
}

func (a *app) mobileLoginSheet(c *ui.Context) {
	if a.mode == modeLive {
		if mobLive.authOpen {
			a.mobileLIVEAuthSheet(c)
		}
		return
	}
	au := a.mobileAuthOf(a.mode)
	if au.open == nil {
		return
	}
	if !a.mobileLoginOn() {
		return
	}
	// Douyin hands a phone's page no code to scan, so its login asks for the
	// desktop page and draws the code itself: a tablet's code is scanned by
	// the phone in the user's hand. The page shows instead while Douyin asks
	// to verify more than the scan, when the code is slow to come, or when
	// the user asks for 短信、密码.
	code := a.mode == modeDouyin
	page := a.mobileLoginPage(au.web)
	ui.Column(c.Key("mob-login")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.Hex("#0C0C0E")).Children(func() {
		ui.Row(c).Height(mobS(52)).Padding(0, 10).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("mob-login-close")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
				Background(ui.RGBA(255, 255, 255, 0.08)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				if au.close != nil {
					au.close()
				}
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconClose).Size(mobS(15), mobS(15)).TextColor(mobRail)
			})
			ui.Text(c, "登录 "+au.name).FontSize(mobS(15)).FontWeight(600).
				TextColor(white).Grow(1)
			if code && au.web {
				label := "网页登录"
				if page {
					label = "扫码登录"
				}
				ui.Row(c.Key("mob-login-switch")).Height(mobS(30)).Padding(0, mobS(12)).
					Radius(mobS(mobRadChip)).Background(ui.RGBA(255, 255, 255, 0.08)).
					AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
					a.login.webAsl = !a.login.webAsl
					a.redraw()
				}).Children(func() {
					ui.Text(c, label).FontSize(mobS(12.5)).TextColor(mobRail)
				})
			}
		})
		if page {
			au.webView(c)
			return
		}
		ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).
			Gap(mobS(14)).Padding(0, 24).Children(func() {
			ui.Box(c).Size(mobS(232), mobS(232)).Padding(14).Radius(mobS(16)).Background(white).
				Center().Children(func() {
				if au.qr != nil {
					ui.Image(c, au.qr).Size(mobS(204), mobS(204)).Fit(ui.Contain)
				} else {
					ui.Spinner(c).TextColor(ui.Hex("#6b7280"))
				}
			})
			ui.Text(c, au.status).FontSize(mobS(13)).TextColor(mobRail).
				TextAlign(ui.Center).MaxLines(3)
		})
	})
}

// mobileLoginPage says whether the login sheet shows the source's page rather
// than a code it draws. For the sources that log in by code, web says the page
// is there at all; Douyin's is kept for the cases the code cannot serve --
// Douyin asking to verify more than the scan, the code not coming, or the user
// picking 短信、密码 -- so a tablet shows its code first, as the desktop does.
func (a *app) mobileLoginPage(web bool) bool {
	if a.mode != modeDouyin || !web {
		return web
	}
	return a.login.verify || a.login.webAsl || a.login.qr == nil && a.login.qrSlow
}

// mobileFirst is mobile's own first-non-empty: bili's helper returns a default,
// this one returns "" so the caller keeps its own words.
func mobileFirst(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// mobileJoin writes the two halves of a profile line, the one there is.
func mobileJoin(a, b string) string {
	switch {
	case a != "" && b != "":
		return a + " · " + b
	case a != "":
		return a
	}
	return b
}
