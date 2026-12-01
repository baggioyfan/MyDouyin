package app

import (
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
)

// mobileSurface is what a stream plays through on the frame's platform. The
// player above it (mobile_play.go) hands it a loopback URL from ExposeProxy and
// from then on only asks it to play, pause and report.
//
// Two implementations, one per kind of platform: the system's own player on a
// phone (MediaPlayer on Android, AVPlayer on iOS), and the app's own decoder on
// a desktop, where the same URL goes through internal/media and back as frames.
// That is what makes the chain checkable without a handset.
type mobileSurface interface {
	// view is the surface in the frame. It fills its parent.
	view(c *ui.Context) ui.Element
	// toggle plays it, or holds it where it is.
	toggle()
	// playing tells whether it moves on.
	playing() bool
	// ended tells whether it reached its end and stopped there.
	ended() bool
	// position is where it is, and how long what it plays runs.
	position() (time.Duration, time.Duration)
	// close stops it and takes its resources away.
	close()
}

// errNoMobilePlayer is what a platform without a player reports.
var errNoMobilePlayer = errors.New("这个平台的播放器还没接")
