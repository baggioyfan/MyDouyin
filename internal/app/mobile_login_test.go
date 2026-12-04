package app

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMobileLoginDrawsTheCodeBeforeThePage pins what a phone's 登录 shows: the
// code, not the page. A phone's own Douyin page has none to scan -- the app
// that would scan it is the one showing the page -- so the login asks for the
// desktop page and draws the code itself; a tablet's code is scanned by the
// phone in the user's hand. The page is kept for the cases the code cannot
// serve, and comes back on its own when the code is slow.
func TestMobileLoginDrawsTheCodeBeforeThePage(t *testing.T) {
	a := &app{mode: modeDouyin}
	if a.mobileLoginPage(true) {
		t.Fatal("the page shows before the code, which is the one a tablet needs")
	}
	if a.mobileLoginPage(false) {
		t.Fatal("the sheet asks for a page there is none of")
	}

	a.login.qr = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 21, 21)))
	if a.mobileLoginPage(true) {
		t.Fatal("the page covers a code that is there")
	}

	// A code on its way is not a reason to give up on it; one that has not
	// come after the wait is.
	a.login.qr = nil
	if a.mobileLoginPage(true) {
		t.Fatal("the page shows while the code is merely loading")
	}
	a.login.qrSlow = true
	if !a.mobileLoginPage(true) {
		t.Fatal("the code never came and the page is not offered")
	}

	// 短信、密码: what the user asked for.
	a.login.webAsl = true
	if !a.mobileLoginPage(true) {
		t.Fatal("网页登录 was asked for and the code is still shown")
	}

	// Douyin asks more than the scan: its own page is the only way through.
	a.login = login{verify: true}
	if !a.mobileLoginPage(true) {
		t.Fatal("a verification is pending and the code is shown instead")
	}

	// Other sources lay their own state out: a page they have is the page.
	a.mode = modeBili
	if !a.mobileLoginPage(true) {
		t.Fatal("another source's page was taken for a code to draw")
	}
	if a.mobileLoginPage(false) {
		t.Fatal("another source has no page and one is shown")
	}
}

// TestMobileLoginSheetShowsTheCode pins the sheet itself: the code and the one
// line about it, with no page laid over them, and the way back to 短信、密码
// only where a page exists to go back to.
func TestMobileLoginSheetShowsTheCode(t *testing.T) {
	savedMob, savedPal := mob, pal
	t.Cleanup(func() { mob, pal = savedMob, savedPal })
	mob.w, mob.h = 1440, 900 // the tablet this was reported on

	a := &app{mode: modeDouyin}
	a.loginOpen = true
	a.login = login{
		qr:     ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 21, 21))),
		status: "打开抖音 App，点左上角的扫一扫",
	}

	tt := ui.NewTester(func(c *ui.Context) {
		a.mobileTheme(c)
		ui.Column(c).Fill().Background(ui.Hex("#0C0C0E")).Children(func() {
			a.mobileLoginSheet(c)
		})
	}, int(mob.w), int(mob.h))
	tt.Frame()

	if !tt.HasText("登录 抖音") {
		t.Fatal("the sheet does not name the source it logs in")
	}
	if !tt.HasText("打开抖音 App，点左上角的扫一扫") {
		t.Fatal("the sheet says nothing about the code it draws")
	}
	if tt.HasText("网页登录") || tt.HasText("扫码登录") {
		t.Fatal("the sheet offers a page where there is none to show")
	}
}
