package media

import "context"

// ExposePlayerProxy exposes a stream for one of our own players -- the phone's
// MediaPlayer or AVPlayer -- rather than for an external one.
//
// ExposeProxy now hands the source's bytes over as they are (passthrough),
// which is what IINA, mpv, PotPlayer and VLC want: they play Dolby Vision,
// TrueHD and ASS subtitles that a remux would drop. A phone's own player is
// the opposite case: Android plays neither MKV nor an hev1-tagged HEVC track,
// so the route has to keep the MKV/HEVC-TS remux and the hev1 rename that
// passthrough skips. Same route, no passthrough.
func ExposePlayerProxy(ctx context.Context, source string, opts StreamOptions, vod bool) (string, func(), error) {
	return localProxy.registerOptions(ctx, source, opts, vod)
}
