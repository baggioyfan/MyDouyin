package app

import (
	"bytes"
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// 云同步 on a phone: the watch timeline and the recent searches travel through
// a WebDAV folder every device fills in the same -- no desktop to pair with,
// no shared network, nothing but a 群晖、坚果云、Alist account. One device
// uploads the hub's log when it changes, the others pull and merge it the way
// the desktop's 伴侣 link merges: each watch keeps its latest play, each
// search its latest time, so two devices syncing in either order agree.
//
// The folder and account are the 云备份's own (webdav.json), so a device that
// already backs its settings up needs no second typing.

// mobSyncFileName is the file the folder holds. It is not the settings
// backup's file: the two come and go on their own.
const mobSyncFileName = "mydouyin-sync.json"

var mobSync struct {
	busy  string      // the work running now, "" when none
	msg   string      // the last outcome, "" before the first
	at    time.Time   // when the last round finished
	timer *time.Timer // the debounced round after a change
	open  bool        // the form is unfolded on the account page
	url   ui.Handle
	user  ui.Handle
	pass  ui.Handle
}

// syncGet is download for a file of this device's choosing: the folder's
// answer of nothing there is not an error -- it is a first run. The cap is
// generous: the hub log and the fanqie shelf both stay far under it, and a
// bigger file means something wrote through the folder that is not ours.
func (d davClient) syncGet(ctx context.Context, name string) ([]byte, bool, error) {
	dav := d.dav()
	dir, err := dav.Collection(ctx, false)
	if err != nil {
		return nil, false, err
	}
	return dav.GetOptional(ctx, dir.JoinPath(name), 16<<20)
}

// syncPut is upload for a file of this device's choosing.
func (d davClient) syncPut(ctx context.Context, name string, data []byte) error {
	dav := d.dav()
	dir, err := dav.Collection(ctx, true)
	if err != nil {
		return err
	}
	return dav.Put(ctx, dir.JoinPath(name), data)
}

// syncNeedsPut says whether the folder's copy differs from what this device
// would upload. A nil remote (the file is not there yet) always needs one.
func syncNeedsPut(remote, local []byte) bool {
	return remote == nil || !bytes.Equal(remote, local)
}

// mobileSyncAuto is the quiet round: a pull shortly after the app runs, then
// one every 15 minutes, so a device that only watches still picks up what the
// others recorded. Every round re-reads the account, so filling one in later
// needs no restart. It only sets timers; the rounds themselves run on the UI
// goroutine like everything else that touches a.backup.
func (a *app) mobileSyncAuto() {
	time.AfterFunc(5*time.Second, func() { a.post(func() { a.mobileSyncNow("") }) })
	time.AfterFunc(15*time.Minute, func() { a.post(func() { a.mobileSyncAuto() }) })
}

// mobileSyncQueue debounces the round after a change: a burst of watches and
// searches lands as one pull-and-push ten seconds later.
func (a *app) mobileSyncQueue() {
	if mobSync.timer != nil {
		mobSync.timer.Stop()
	}
	mobSync.timer = time.AfterFunc(10*time.Second, func() {
		a.post(func() { a.mobileSyncNow("") })
	})
}

// mobileSyncNow is one round: the fields save (webdavRun does), then off the
// UI goroutine it pulls what the other devices put in the folder and merges
// it, and puts this one's merged view back. A missing file is a first run,
// not a failure.
func (a *app) mobileSyncNow(reason string) {
	if mobSync.busy != "" || a.hub == nil {
		return
	}
	if err := a.saveWebDAV(); err != nil {
		if reason != "" {
			mobSync.msg = err.Error()
			a.redraw()
		}
		return
	}
	if a.backup.dav.URL == "" {
		if reason != "" {
			mobSync.msg, mobSync.open = "先填 WebDAV 地址", true
			a.redraw()
		}
		return
	}
	mobSync.busy = reason
	if reason != "" {
		a.redraw()
	}
	d := davClient{cfg: a.backup.dav}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), webdavTimeout)
		defer cancel()
		err := func() error {
			// Pull first: what the others recorded merges in here before
			// this device speaks, so the file it leaves is the merged view.
			// What the folder holds is kept to skip a PUT that would write
			// the same bytes back -- every upload counts against 坚果云's
			// monthly quota, and a 15-minute round that changed nothing
			// used to spend it.
			var remoteSync []byte
			if data, ok, err := d.syncGet(ctx, mobSyncFileName); err != nil {
				return err
			} else if ok {
				remoteSync = data
				if _, err := a.hub.ImportMerge(data); err != nil {
					return err
				}
			}
			// The MyFanqie shelf rides along (0.2.96's WebDAV sync): the same
			// file the desktop's 云备份 writes, merged on restore, so a shelf
			// kept on any device shows up here.
			var remoteShelf []byte
			if data, ok, err := d.syncGet(ctx, webdavFQShelfName); err != nil {
				return err
			} else if ok {
				remoteShelf = data
				if err := a.restoreFQBackup(data, nil); err != nil {
					return err
				}
			}
			payload, err := a.hub.Export()
			if err != nil {
				return err
			}
			if syncNeedsPut(remoteSync, payload) {
				if err := d.syncPut(ctx, mobSyncFileName, payload); err != nil {
					return err
				}
			}
			// This shelf, and any custom sources, go back for the others.
			shelf, sources, err := a.fqBackupPayloads()
			if err != nil {
				return err
			}
			if shelf != nil && syncNeedsPut(remoteShelf, shelf) {
				if err := d.syncPut(ctx, webdavFQShelfName, shelf); err != nil {
					return err
				}
			}
			if sources != nil {
				return d.syncPut(ctx, webdavFQSourcesName, sources)
			}
			return nil
		}()
		a.post(func() {
			mobSync.busy = ""
			if err != nil {
				mobSync.msg = "同步失败：" + err.Error()
			} else {
				mobSync.msg = "已同步"
			}
			mobSync.at = time.Now()
			a.redraw()
		})
	}()
}

// mobileSyncSection is the 云同步 block of the account page: a line that
// folds the form open, the three fields the folder and account take, and the
// buttons. The fields write where the 云备份's do, so one account serves both.
func (a *app) mobileSyncSection(c *ui.Context) {
	d := &a.backup.dav
	status := "未配置"
	if d.URL != "" {
		switch {
		case mobSync.busy != "":
			status = "同步中…"
		case mobSync.msg != "":
			status = mobSync.msg
		default:
			status = "已配置，看过搜过会自动同步"
		}
	}
	ui.Column(c.Key("mob-sync")).Gap(mobS(8)).Children(func() {
		ui.Row(c.Key("mob-sync-head")).Height(mobS(40)).Radius(mobS(12)).
			Background(pal.raised).Padding(0, mobS(14)).AlignItems(ui.Center).
			OnClick(func() {
				mobSync.open = !mobSync.open
				a.redraw()
			}).Children(func() {
			ui.Text(c, "云同步").FontSize(mobS(14)).FontWeight(600).TextColor(pal.strong)
			ui.Box(c.Key("mob-sync-gap")).Grow(1)
			ui.Text(c, status).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(1)
		})
		if !mobSync.open {
			return
		}
		ui.Column(c.Key("mob-sync-form")).Gap(mobS(8)).Children(func() {
			mobSyncField(c, "mob-sync-url", &mobSync.url, &d.URL, "WebDAV 地址，如 https://dav.jianguoyun.com/dav/MyDouyin/", "WebDAV 地址", false)
			mobSyncField(c, "mob-sync-user", &mobSync.user, &d.User, "用户名", "WebDAV 用户名", false)
			mobSyncField(c, "mob-sync-pass", &mobSync.pass, &d.Password, "密码（坚果云填第三方应用密码）", "WebDAV 密码", true)
			ui.Row(c.Key("mob-sync-actions")).Gap(mobS(8)).Children(func() {
				mobSyncButton(c, "mob-sync-test", "测试连接", "连接中…", func() { a.webdavTest() })
				mobSyncButton(c, "mob-sync-run", "立即同步", "同步中…", func() { a.mobileSyncNow("run") })
			})
			ui.Text(c, "两台设备填同一个 WebDAV，观看历史和搜索记录就会互相同步；看过或搜过约 10 秒后自动传一次，每 15 分钟也拉一次。密码只存在这台设备上。").
				FontSize(mobS(11.5)).TextColor(pal.muted).MaxLines(4)
		})
	})
}

// mobSyncField is one WebDAV field, the search field's shape.
func mobSyncField(c *ui.Context, key string, h *ui.Handle, text *string, placeholder, label string, password bool) {
	ui.Row(c.Key(key+"-wrap")).Height(mobS(38)).Padding(0, mobS(12)).Radius(mobS(10)).
		AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.09)).Children(func() {
		in := ui.TextInputBase(c.Key(key), text).Bind(h).Grow(1).
			Placeholder(placeholder).FontSize(mobS(13)).Label(label)
		if password {
			in.Password()
		}
	})
}

// mobSyncButton is one of the form's buttons, disabled while any sync runs.
func mobSyncButton(c *ui.Context, key, label, doing string, tap func()) {
	text, enabled := label, true
	if mobSync.busy != "" {
		text, enabled = doing, false
	}
	ink := mobDim
	if enabled {
		ink = mobRail
	}
	ui.Row(c.Key(key)).Grow(1).Height(mobS(38)).Radius(mobS(10)).
		Background(ui.RGBA(255, 255, 255, 0.08)).AlignItems(ui.Center).
		Justify(ui.Center).OnClick(func() {
		if enabled {
			tap()
		}
	}).Children(func() {
		ui.Text(c, text).FontSize(mobS(13)).FontWeight(600).TextColor(ink)
	})
}
