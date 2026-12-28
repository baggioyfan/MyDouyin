package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/yt"
)

// The phone plays YouTube the way the desktop does: not as a URL but as a SABR
// session, which internal/media bridges to an HLS stream the platform's player
// can read. That bridge is the only reason this source works at all -- YouTube
// hands out no plain progressive URL any more -- and it is why nothing here
// looks like the other sources' playables.
//
// A live broadcast is the exception: it arrives as an ordinary HLS manifest and
// goes straight through the proxy as one.
//
// The SABR bridge needs the video's watch session and a page-side solve for its
// ciphered stream (PoToken, n-sig). Both come from the clients the desktop
// already keeps, so none of that is rebuilt here.

// mobileYTOpen is what a tap on a YouTube tile does.
func (a *app) mobileYTOpen(v yt.Video) func() {
	return func() {
		a.mobilePlayStart(a.mobileYTPlayable(v), v.Title, ytSub(v))
	}
}

// mobileYTPlayable resolves one video into a stream the phone can play.
func (a *app) mobileYTPlayable(v yt.Video) mobilePlayableFrom {
	return func(ctx context.Context) (*mobilePlayable, error) {
		y := a.ensureYT()
		if y == nil || y.svc == nil {
			return nil, errors.New("YouTube 客户端未就绪")
		}
		svc := y.svc
		ws, err := svc.Watch(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		title, sub, cover := v.Title, ytSub(v), v.Cover
		if ws.Detail.Title != "" {
			title = ws.Detail.Title
		}
		if ws.PlayabilityErr != "" {
			return nil, errors.New(ws.PlayabilityErr)
		}
		if ws.IsLive && ws.HLSManifestURL != "" {
			return &mobilePlayable{
				source: ws.HLSManifestURL,
				opts:   media.StreamOptions{Headers: svc.MediaHeaders(), Client: svc.MediaClient()},
				vod:    false,
				title:  title,
				sub:    sub,
				cover:  cover,
				hist:   hub.Item{Source: hub.YouTube, ID: v.ID, Title: title, Author: v.Author, Cover: cover, Live: true},
			}, nil
		}
		if ws.ServerABRURL == "" || len(ws.UstreamerConfig) == 0 {
			return nil, errors.New("未获取到 SABR 播放流（可能是受 DRM 保护或受限视频）")
		}
		allowAV1 := y.cfg.AllowAV1
		preferH264 := y.cfg.PreferH264 || !allowAV1
		vFmt, aFmt := yt.PickFormats(ws.Formats, a.mobileYTHeight(), preferH264, allowAV1)
		if vFmt == nil {
			return nil, errors.New("未找到可硬件解码的视频轨")
		}
		a.ytWeb.a = a
		solved, poToken, err := a.ytWeb.PrepareSABR(ctx, svc, ws)
		if err != nil {
			return nil, err
		}
		videoID := ws.VideoID
		if videoID == "" {
			videoID = v.ID
		}
		var curMu sync.Mutex
		cur := ws
		src := &media.SABRSource{
			VideoID:         videoID,
			StreamingURL:    solved,
			UstreamerConfig: ws.UstreamerConfig,
			PoToken:         poToken,
			ClientNameID:    1,
			ClientVersion:   ws.ClientVersion,
			Video:           ytFormatToSABR(*vFmt),
			Duration:        time.Duration(ws.Detail.DurationSec) * time.Second,
			Live:            ws.IsLive,
			OnMintPo: func(mctx context.Context) ([]byte, error) {
				a.ytWeb.a = a
				return a.ytWeb.MintPoToken(mctx, svc, videoID)
			},
			OnSolveN: func(sctx context.Context, origN string) (string, error) {
				if ws.PlayerJSURL == "" {
					return origN, nil
				}
				a.ytWeb.a = a
				return a.ytWeb.SolveN(sctx, svc, ws.PlayerJSURL, origN)
			},
			// A stream that expires mid-film is renewed the way the desktop
			// renews it: a fresh watch session and a fresh solve.
			OnReload: func(rctx context.Context, rejected bool) (media.SABRReloadResult, error) {
				curMu.Lock()
				old := cur
				curMu.Unlock()
				nws, rerr := yt.Renew(rctx, svc, old, rejected)
				if rerr != nil {
					return media.SABRReloadResult{}, rerr
				}
				nsolved, npo, perr := a.ytWeb.PrepareSABR(rctx, svc, nws)
				if perr != nil {
					return media.SABRReloadResult{}, perr
				}
				if nws.PlayerJSURL == "" {
					nws.PlayerJSURL = old.PlayerJSURL
				}
				curMu.Lock()
				cur = nws
				curMu.Unlock()
				return media.SABRReloadResult{
					StreamingURL:    nsolved,
					UstreamerConfig: nws.UstreamerConfig,
					PoToken:         npo,
					ClientNameID:    nws.SABRClient(),
					ClientVersion:   nws.ClientVersion,
				}, nil
			},
		}
		if aFmt != nil {
			at := ytFormatToSABR(*aFmt)
			src.Audio = &at
		}
		return &mobilePlayable{
			opts: media.StreamOptions{
				Headers: svc.MediaHeaders(),
				Client:  svc.MediaClient(),
				SABR:    src,
			},
			vod:   !ws.IsLive,
			title: title,
			sub:   sub,
			cover: cover,
			hist:  hub.Item{Source: hub.YouTube, ID: v.ID, Title: title, Author: v.Author, Cover: cover},
		}, nil
	}
}
