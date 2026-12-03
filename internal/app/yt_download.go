package app

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

// ytDownload saves yp's video, its sound muxed in, to Downloads (#58), from
// a SABR session of its own beside the one playing, in the definition
// playing: in H.264, which any player opens, up to 1080p, and in AV1 for 2K
// and 4K, where this computer decodes it.
func (a *app) ytDownload(yp *ytPlayer) {
	y := a.yt
	ws := yp.session
	if y == nil || y.svc == nil || ws == nil || a.ytSaving[yp.video.ID] {
		return
	}
	toast := func(id, title string, timeout time.Duration) {
		a.saveToasts = append(a.saveToasts, ui.Toast{ID: id, Title: title, Timeout: timeout})
	}
	if ws.IsLive {
		toast("yt-save:"+ws.VideoID, "直播没有终点，下载不了", 0)
		return
	}
	if ws.ServerABRURL == "" || len(ws.UstreamerConfig) == 0 {
		toast("yt-save:"+ws.VideoID, "这个视频拿不到下载用的视频流（可能受 DRM 保护或是会员视频）", 0)
		return
	}
	want := yp.curHeight
	if want <= 0 {
		want = 1080
	}
	av1 := want > 1080 && y.cfg.AllowAV1
	vFmt, aFmt := yt.PickFormats(ws.Formats, want, !av1, av1)
	if vFmt == nil {
		toast("yt-save:"+ws.VideoID, "这个视频没有能下载的画质", 0)
		return
	}
	dir, err := downloadsDir()
	if err != nil {
		toast("yt-save:"+ws.VideoID, "下载失败："+err.Error(), 0)
		return
	}
	dst := filepath.Join(dir, fileName("YouTube", dy.Video{Author: ytFirstNonEmpty(ws.Detail.Author, yp.video.Author), ID: ws.VideoID}))
	id := "yt-save:" + dst
	if a.ytSaving == nil {
		a.ytSaving = map[string]bool{}
	}
	a.ytSaving[ws.VideoID] = true
	toast(id, "下载中…", -1)

	svc := y.svc
	prep := a.prepareYTSABR
	if prep == nil {
		a.ytWeb.a = a
		prep = func(c context.Context, s yt.Service, w *yt.WatchSession) (string, []byte, error) {
			return a.ytWeb.PrepareSABR(c, s, w)
		}
	}
	save := a.saveYTSABR
	if save == nil {
		save = media.DownloadSABR
	}
	go func() {
		start := time.Now()
		ctx := context.Background() // goes on when the player closes; ends with the app
		err := func() error {
			solved, po, err := prep(ctx, svc, ws)
			if err != nil {
				return err
			}
			src := a.ytSABRSource(svc, ws, vFmt, aFmt, solved, po, prep, func(wait time.Duration) {
				a.post(func() { toast(id, fmt.Sprintf("YouTube 让先等 %.0f 秒…", wait.Seconds()), -1) })
			})
			shown := ""
			return save(ctx, svc.MediaClient(), svc.MediaHeaders(), *src, dst, func(done, total time.Duration) {
				title := "下载中…"
				if total > 0 {
					title = fmt.Sprintf("下载中 %d%%", done*100/total)
				}
				if title != shown {
					shown = title
					a.post(func() { toast(id, title, -1) })
				}
			})
		}()
		log.Printf("youtube: saved %s (%dp itag %d) in %v: %v", ws.VideoID, vFmt.Res(), vFmt.Itag, time.Since(start).Round(time.Millisecond), err)
		a.post(func() {
			delete(a.ytSaving, ws.VideoID)
			if err != nil {
				toast(id, "下载失败："+err.Error(), 0)
				return
			}
			toast(id, "已存到 下载/"+filepath.Base(dst), 0)
		})
	}()
}
