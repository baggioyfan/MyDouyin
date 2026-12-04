//go:build android || (!darwin && !windows && !linux)

package media

// SABRSupportsAV1 reports whether a YouTube SABR stream in AV1 plays: the
// platforms without a probe of their own say no, so the qualities that need
// it -- YouTube's 2K and 4K -- never appear, and the stream stays on the
// H.264 path every one of them plays.
func SABRSupportsAV1() bool { return false }
