//go:build !darwin && !android && !ios

package app

import "douyin/internal/media"

// mobileMakeSurface reports that this platform has no player yet: Windows would
// go through Media Foundation, as media/mf_windows.go does for the desktop, and
// Linux has no backend at all.
func mobileMakeSurface(a *app, url string, opts media.StreamOptions, gen int) {
	a.mobilePlayAdopt(gen, nil, errNoMobilePlayer)
}
