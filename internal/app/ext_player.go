package app

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// 外部播放器 (#185) hands 红果's episode to a player that upscales and
// interpolates on its own: mpv with NVIDIA's RTX Video Super Resolution
// (d3d11vpp), Anime4K's shaders or SVP, PotPlayer, IINA, VLC. The built-in
// player can do neither: on Windows Media Foundation converts each decoded
// frame into a texture of its own size (TransferVideoFrame) that MyGo's
// renderer then scales, with no D3D11 video processor to turn NVIDIA's
// stream extension on; on macOS AVPlayerLayer draws the frames itself.
type extPlayback struct {
	id, path, args string // kept in the settings: the player chosen, one picked by hand, its options
	players        []tvbox.ExternalPlayer
	scanned        bool
	argsBox        ui.Handle
	picking        bool
	release        func() // the loopback proxy the last episode handed over plays through
}

// extPreset is options for mpv that a click puts in 启动参数.
type extPreset struct {
	name, note, args string
}

// extPresets are mpv's 超分 and 插帧 on goos. RTX Video Super Resolution is
// Direct3D 11's, Windows alone (mpv's manual, vf d3d11vpp); SVP finds mpv
// through its IPC server (svp-team.com/wiki/SVP:mpv).
func extPresets(goos string) []extPreset {
	svp := "/tmp/mpvsocket"
	if goos == "windows" {
		svp = "mpvpipe"
	}
	var out []extPreset
	if goos == "windows" {
		out = append(out, extPreset{"RTX 超分", "RTX 显卡，NVIDIA 控制面板里打开「RTX 视频增强」",
			"--hwdec=d3d11va --gpu-api=d3d11 --vf=d3d11vpp=scale=2:scaling-mode=nvidia"})
	}
	return append(out,
		extPreset{"Anime4K", "先把 Anime4K 着色器放进 mpv 配置目录的 shaders 文件夹",
			"--glsl-shaders-append=~~/shaders/Anime4K_Clamp_Highlights.glsl --glsl-shaders-append=~~/shaders/Anime4K_Restore_CNN_VL.glsl --glsl-shaders-append=~~/shaders/Anime4K_Upscale_CNN_x2_VL.glsl"},
		extPreset{"SVP 插帧", "开着 SVP 4，用 SVP 带的 mpv",
			"--input-ipc-server=" + svp + " --hwdec=auto-copy --hwdec-codecs=all --hr-seek-framedrop=no"},
	)
}

// splitArgs splits options as a shell would at spaces, keeping what double
// quotes hold together.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted, has = !quoted, true
		case (r == ' ' || r == '\t' || r == '\n') && !quoted:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

// extPlayers are the players found on this computer, looked for once.
func (a *app) extPlayers() []tvbox.ExternalPlayer {
	if !a.ext.scanned {
		a.ext.players, a.ext.scanned = tvbox.DetectExternalPlayers(a.ext.path), true
	}
	return a.ext.players
}

// extPlayer is the player 外部播放 opens, with its options: the one chosen,
// else the first found.
func (a *app) extPlayer() (tvbox.ExternalPlayer, bool) {
	ps := a.extPlayers()
	if len(ps) == 0 {
		return tvbox.ExternalPlayer{}, false
	}
	p := ps[0]
	for _, q := range ps {
		if q.ID == a.ext.id {
			p = q
		}
	}
	p.Args = splitArgs(a.ext.args)
	return p, true
}

// extStartAt has a player of kind start at, where the built-in one was.
func extStartAt(kind string, at time.Duration) []string {
	s := int(at / time.Second)
	if s < 3 {
		return nil
	}
	switch kind {
	case "mpv":
		return []string{fmt.Sprintf("--start=%d", s)}
	case "vlc":
		return []string{fmt.Sprintf("--start-time=%d", s)}
	case "potplayer":
		return []string{fmt.Sprintf("/seek=%02d:%02d:%02d", s/3600, s/60%60, s%60)}
	}
	return nil
}

// hgHandoff, 外部播放, opens 红果's episode in the external player where the
// built-in one got to, pausing it. The stream reaches the player decrypted,
// through the loopback proxy, as the built-in one gets it.
func (a *app) hgHandoff() {
	h := a.hg
	if h == nil || h.svc == nil || h.player == nil {
		return
	}
	hp := h.player
	player, ok := a.extPlayer()
	if !ok {
		a.toast = "没找到 mpv、PotPlayer、IINA 或 VLC：在 设置 → 红果短剧 里点「选择程序」指定"
		return
	}
	var key []byte
	if hp.pb.Protected {
		var err error
		if key, err = hg.DecodeKeyHex(hp.pb.KeyHex); err != nil {
			a.toast = "这一集的密钥读不出来：" + err.Error()
			return
		}
	}
	cands := hgCandidates(hp.pb, hp.quality, key)
	if len(cands) == 0 {
		a.toast = "这一集还没有播放地址，等它开始播放后再试"
		return
	}
	cand := cands[0]
	opts := media.StreamOptions{Client: h.svc.MediaClient(), DASH: cand.dash}
	if cand.dash == nil {
		opts.DecryptKey = key
	}
	title := hp.series.Title
	if _, ok := hp.currentEpisode(); ok {
		title += fmt.Sprintf(" 第%d集", hp.episodeNumber(hp.epIdx))
	}
	player.Args = append(extStartAt(player.Kind(), hp.at()), player.Args...)
	if !hp.paused {
		a.hgTogglePlay() // pauses, keeping where it got to
	}
	launch := a.launchExternalPlayer
	if launch == nil {
		launch = tvbox.LaunchExternalPlayer
	}
	expose := a.exposeStream
	if expose == nil {
		expose = media.ExposeProxy
	}
	a.toast = "正在交给 " + player.Name + "…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		u, release, err := expose(ctx, cand.url, opts, true)
		cancel()
		if err == nil {
			if err = launch(player, u, title, nil); err != nil {
				release()
			}
		}
		a.post(func() {
			if err != nil {
				a.toast = player.Name + " 没打开：" + err.Error()
				return
			}
			if a.ext.release != nil {
				a.ext.release()
			}
			a.ext.release = release
			a.toast = "已用 " + player.Name + " 打开"
		})
	}()
}

// extPlayerButton is 红果's player bar's 外部播放.
func (a *app) extPlayerButton(c *ui.Context) {
	label := "外部播放"
	if p, ok := a.extPlayer(); ok {
		label = "用 " + p.Name + " 打开"
	}
	if iconButton(c.Key("hg-ext"), iconSpark, 16, white, label).Tooltip(label + "（超分、插帧在 设置 → 红果短剧）").Clicked() {
		a.hgHandoff()
	}
}

// extPlayerSettings is 设置 → 红果短剧's 外部播放器: which player, the options
// it starts with, and mpv's 超分 and 插帧 to put there.
func (a *app) extPlayerSettings(c *ui.Context, group func(string, func()), row func(string, string, func())) {
	group("外部播放器（4K 超分 / 插帧）", func() {
		ps := a.extPlayers()
		note := "播放页的「外部播放」用它打开这一集，从内置播放器停下的地方接着播"
		if len(ps) == 0 {
			note = "没找到 mpv、PotPlayer、IINA 或 VLC。装在别处的点「选择程序」指定"
		}
		row("播放器", note, func() {
			if ui.Button(c.Key("ext-pick"), "选择程序").Disabled(a.ext.picking).Clicked() {
				a.extPick()
			}
			if len(ps) == 0 {
				if ui.Button(c.Key("ext-scan"), "重新检测").Clicked() {
					a.ext.scanned = false
				}
				return
			}
			label, labels := ps[0].Name, make([]string, 0, len(ps))
			for _, p := range ps {
				labels = append(labels, p.Name)
				if p.ID == a.ext.id {
					label = p.Name
				}
			}
			if ui.Select(c.Key("ext-player"), &label, labels).Width(140).Label("外部播放器").Changed() {
				for _, p := range ps {
					if p.Name == label {
						a.ext.id = p.ID
					}
				}
			}
		})
		row("启动参数", "交给播放器的选项，对 mpv、VLC、PotPlayer 和自选的程序有效", func() {
			ui.Row(c.Key("ext-args-wrap")).Width(320).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(c.Focused(a.ext.argsBox), pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.TextInputBase(c.Key("ext-args"), &a.ext.args).Bind(&a.ext.argsBox).Grow(1).Placeholder("例如 --fullscreen").FontSize(12.5).Label("外部播放器启动参数")
			})
		})
		for _, pr := range extPresets(runtime.GOOS) {
			row(pr.name+"（mpv）", pr.note, func() {
				on := strings.TrimSpace(a.ext.args) == pr.args
				if ui.Button(c.Key("ext-preset:"+pr.name), onOff(on, "已填入", "填入")).Disabled(on).Clicked() {
					a.ext.args = pr.args
				}
			})
		}
	})
}

// extPick lets the user point at a player detection does not find, as a
// portable mpv, and makes it the one used.
func (a *app) extPick() {
	a.ext.picking = true
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "选择外部播放器"}
	if runtime.GOOS == "windows" {
		opts.Filters = []mygo.FileFilter{{Name: "播放器程序", Extensions: []string{"exe"}}}
	}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		a.post(func() {
			a.ext.picking = false
			if err != nil || len(paths) == 0 {
				return
			}
			a.ext.path, a.ext.id, a.ext.scanned = paths[0], tvbox.CustomPlayerID, false
		})
	}()
}
