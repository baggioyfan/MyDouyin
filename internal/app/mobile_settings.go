package app

import (
	"fmt"
	"runtime"
	"strconv"

	"github.com/egoist/mygo/ui"

	"douyin/internal/netproxy"
)

// 设置 on the phone: one page every source opens from 我的, so the switches
// that used to sit in scattered corners -- 云同步, 清晰度, 移动网络上限, 平台显示,
// 更新线路 -- have one place to live. It draws only what the phone actually
// does: 弹幕 and 平台锁 have no phone player yet and are left out rather than
// shown as switches that do nothing.

type mobSettingsPage struct {
	open bool
	sub  string // "platforms" for 平台管理; "" is the main page
}

var mobSet mobSettingsPage

func (a *app) mobileSettingsOpen() {
	mobSet.open, mobSet.sub = true, ""
	a.redraw()
}

func (a *app) mobileSettingsView(c *ui.Context) {
	a.mobileBack(c)
	ui.Column(c.Key("mob-set")).Width(mobContentW()).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-set-scroll")).Grow(1).
			Padding(mobS(54), mobS(18), mobS(30), mobS(18)).Gap(mobS(16)).Children(func() {
			if mobSet.sub == "platforms" {
				a.mobileSettingsPlatforms(c)
				return
			}
			a.mobileSettingsHome(c)
		})
	})
}

// mobSetGroup is one titled card of rows.
func mobSetGroup(c *ui.Context, key, title string, body func()) {
	ui.Column(c.Key("mob-set-group-" + key)).Gap(mobS(8)).Children(func() {
		ui.Text(c, title).FontSize(mobS(12)).TextColor(pal.muted).Padding(0, mobS(4))
		ui.Column(c.Key("mob-set-card-" + key)).Radius(mobS(mobRadCard)).
			Background(pal.raised).Clip().Children(body)
	})
}

// mobSetRow is one line of a card: title at the left, value and a chevron at
// the right when it opens something.
func mobSetRow(c *ui.Context, key, title, value string, tap func()) {
	row := ui.Row(c.Key("mob-set-row-"+key)).Height(mobS(48)).Padding(0, mobS(14)).
		AlignItems(ui.Center).Gap(mobS(8))
	if tap != nil {
		row = row.OnClick(tap)
	}
	row.Children(func() {
		ui.Text(c, title).FontSize(mobS(14)).TextColor(pal.strong).MaxLines(1)
		ui.Box(c).Grow(1)
		if value != "" {
			ui.Text(c, value).FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(1)
		}
		if tap != nil {
			ui.Icon(c, iconNext).Size(mobS(14), mobS(14)).TextColor(pal.muted)
		}
	})
}

// mobSetToggleRow is a row that turns a switch on or off.
func mobSetToggleRow(c *ui.Context, key, title string, on, disabled bool, set func(bool)) {
	if disabled {
		on = true
	}
	row := ui.Row(c.Key("mob-set-tog-"+key)).Height(mobS(48)).Padding(0, mobS(14)).
		AlignItems(ui.Center).Gap(mobS(8))
	if !disabled {
		row = row.OnClick(func() {
			set(!on)
			c.Invalidate()
		})
	}
	row.Children(func() {
		ui.Text(c, title).FontSize(mobS(14)).TextColor(onOff(disabled, pal.muted, pal.strong)).MaxLines(1)
		ui.Box(c).Grow(1)
		track := ui.RGBA(255, 255, 255, 0.16)
		if on {
			track = pal.accent
		}
		if disabled {
			track = ui.RGBA(255, 255, 255, 0.10)
		}
		ui.Row(c.Key("mob-set-sw-"+key)).Width(mobS(42)).Height(mobS(24)).Radius(mobS(6)).
			Padding(mobS(3), mobS(3)).AlignItems(ui.Center).
			Justify(onOff(on, ui.End, ui.Start)).Background(track).Children(func() {
			ui.Box(c).Size(mobS(18), mobS(18)).Radius(mobS(4)).Background(white)
		})
	})
}

// mobSetChoiceRow is a row of pills for a setting with a few named choices.
func mobSetChoiceRow(c *ui.Context, key, title string, labels []string, active int, pick func(int)) {
	ui.Column(c.Key("mob-set-ch-"+key)).Gap(mobS(8)).Padding(mobS(10), mobS(14), mobS(6), mobS(14)).Children(func() {
		ui.Row(c).Height(mobS(22)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(mobS(14)).TextColor(pal.strong).MaxLines(1)
		})
		ui.ScrollHorizontal(c.Key("mob-set-chips-" + key)).Height(mobS(34)).
			Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
			for i := range labels {
				i := i
				on := i == active
				ink, bg := pal.strong, ui.RGBA(255, 255, 255, 0.08)
				if on {
					ink, bg = white, pal.accent
				}
				ui.Row(c.Key("mob-set-chip-"+key+"-"+strconv.Itoa(i))).Height(mobS(32)).
					Padding(0, mobS(12)).Radius(mobS(mobRadChip)).Background(bg).
					AlignItems(ui.Center).OnClick(func() {
					pick(i)
					c.Invalidate()
				}).Children(func() {
					ui.Text(c, labels[i]).FontSize(mobS(12.5)).
						FontWeight(onOff(on, 600, 400)).TextColor(ink).SingleLine()
				})
			}
		})
	})
}

func (a *app) mobileSettingsHome(c *ui.Context) {
	ui.Text(c, "设置").FontSize(mobS(22)).FontWeight(600).TextColor(pal.strong)

	mobSetGroup(c, "play", "播放与流量", func() {
		q := a.quality
		if q == "" {
			q = "智能"
		}
		qi := 0
		for i, name := range qualityChoices {
			if name == q {
				qi = i
				break
			}
		}
		mobSetChoiceRow(c, "quality", "默认视频清晰度", qualityChoices, qi, func(i int) {
			a.setQuality(qualityChoices[i])
			a.redraw()
		})
		mobSetChoiceRow(c, "cap", "移动网络清晰度上限", mobileDataCapLabel,
			mobileDataCapIndex(a.mobileDataMaxHeight), func(i int) {
				a.mobileDataMaxHeight = mobileDataCaps[i]
				a.redraw()
			})
		lq := a.liveQuality
		if lq == "" {
			lq = "智能"
		}
		li := 0
		for i, name := range dyLiveQualityChoices {
			if name == lq {
				li = i
				break
			}
		}
		mobSetChoiceRow(c, "live", "直播默认清晰度", dyLiveQualityChoices, li, func(i int) {
			a.setLiveQuality(dyLiveQualityChoices[i])
			a.redraw()
		})
		mobSetToggleRow(c, "autonext", "自动连播", a.autoNext, false, func(v bool) {
			a.autoNext = v
			a.redraw()
		})
	})

	a.ensurePluginRegistry()
	shown, total := len(a.modes.shown()), len(a.modes.ordered())
	mobSetGroup(c, "platforms", "平台与账号", func() {
		mobSetRow(c, "manage", "平台管理", fmt.Sprintf("%d/%d 显示", shown, total), func() {
			mobSet.sub = "platforms"
			a.redraw()
		})
	})

	ui.Text(c, "云同步").FontSize(mobS(12)).TextColor(pal.muted).Padding(0, mobS(4))
	a.mobileSyncSection(c)

	mobSetGroup(c, "update", "更新", func() {
		hosts := append([]string{""}, netproxy.ReleaseSources()...)
		labels := make([]string, len(hosts))
		active := 0
		cur := a.upd.source
		for i, h := range hosts {
			labels[i] = releaseSourceLabel(h)
			if h == cur || (i == 0 && cur == "") {
				active = i
			}
		}
		mobSetChoiceRow(c, "release", "更新线路", labels, active, func(i int) {
			a.setReleaseSource(hosts[i])
			a.redraw()
		})
		mobSetToggleRow(c, "autocheck", "自动检查更新", a.upd.auto, false, func(v bool) {
			a.upd.auto = v
			a.redraw()
		})
	})

	netLabel := "未知"
	if st := mobileNetStatus(); st.Metered {
		netLabel = "移动网络（计费）"
	} else if st.Online {
		netLabel = "Wi-Fi / 有线"
	}
	mobSetGroup(c, "about", "关于与诊断", func() {
		mobSetRow(c, "version", "当前版本", appVersion(), nil)
		mobSetRow(c, "runtime", "运行环境", runtime.GOOS+" / "+runtime.GOARCH, nil)
		mobSetRow(c, "network", "当前网络", netLabel, nil)
	})
}

func (a *app) mobileSettingsPlatforms(c *ui.Context) {
	ui.Text(c, "平台管理").FontSize(mobS(22)).FontWeight(600).TextColor(pal.strong)
	ui.Text(c, "关闭的平台会从来源菜单和底部栏里隐藏，至少保留一个；修改在重启后仍然保留。").
		FontSize(mobS(12.5)).TextColor(pal.muted).MaxLines(3)
	a.ensurePluginRegistry()
	modes := a.modes.ordered()
	last := len(a.modes.shown()) == 1
	mobSetGroup(c, "modes", fmt.Sprintf("全部平台 · %d 个", len(modes)), func() {
		for _, m := range modes {
			m := m
			title := mobileFirst(a.modeTitle(m), m.String())
			shown := !a.modes.isHidden(m)
			mobSetToggleRow(c, "mode-"+m.String(), title, shown, shown && last, func(v bool) {
				a.modes.hide(m, !v)
				a.redraw()
			})
		}
		mobSetRow(c, "reset", "恢复默认排序与显示", "", func() {
			a.modes.reset()
			a.redraw()
		})
	})
}
