package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"douyin/internal/hg"
)

// 移动网络清晰度上限: the phone picks a cap in 设置 and any play that would
// otherwise start at the source's own best definition starts at the cap
// instead while the connection is metered. It is the phone's version of the
// desktop's request-level max height -- the sources are called directly here,
// so the cap is folded into the definition each play asks for.
//
// 0 is 不限制, as before the setting existed. The labels are the three tiers
// the phone offers; each source maps a tier to its own name (抖音's 540P is
// its lowest named definition, B站's 480P is QN 32, YouTube takes the height).
var (
	mobileDataCaps     = []int{0, 1080, 720, 480}
	mobileDataCapLabel = []string{"不限制", "1080P", "720P", "480P"}
)

// mobileDataCapValid returns the cap when it is one the phone offers, else 0.
func mobileDataCapValid(v int) int {
	for _, c := range mobileDataCaps {
		if v == c {
			return v
		}
	}
	return 0
}

// mobileDataCapIndex is the chip index of a cap in 设置.
func mobileDataCapIndex(v int) int {
	v = mobileDataCapValid(v)
	for i, c := range mobileDataCaps {
		if c == v {
			return i
		}
	}
	return 0
}

// The network state is watched once and read from this cache: mygo's
// Status waits on the app's main loop, which never runs in tests or before
// the app starts, so the value arrives from a watcher instead of a blocking
// call made while a frame is drawn.
var (
	mobNetMu    sync.Mutex
	mobNetCur   mygo.NetworkStatus
	mobNetWatch sync.Once
)

func mobileNetworkEnsure() {
	mobNetWatch.Do(func() {
		mygo.Network.OnChanged(func(s mygo.NetworkStatus) {
			mobNetMu.Lock()
			mobNetCur = s
			mobNetMu.Unlock()
		})
		go func() {
			s := mygo.Network.Status()
			mobNetMu.Lock()
			mobNetCur = s
			mobNetMu.Unlock()
		}()
	})
}

// mobileNetStatus reads the last network state the watcher saw. A frame
// drawn before the app runs sees the zero value, which is unmetered.
func mobileNetStatus() mygo.NetworkStatus {
	mobNetMu.Lock()
	defer mobNetMu.Unlock()
	return mobNetCur
}

// mobileDataCap is the cap in effect for a play starting now: none when the
// setting is 不限制 or the connection is not metered.
func (a *app) mobileDataCap() int {
	if a.mobileDataMaxHeight <= 0 || !mobileNetStatus().Metered {
		return 0
	}
	return mobileDataCapValid(a.mobileDataMaxHeight)
}

// mobileStartQuality names the cap as 抖音/红果 write quality labels. 480P
// becomes 抖音's 540P, the lowest name its own list has.
func (a *app) mobileStartQuality() string {
	switch a.mobileDataCap() {
	case 1080:
		return "1080P"
	case 720:
		return "720P"
	case 480:
		return "540P"
	}
	return ""
}

// mobileStartQN is the cap as a B站 quality number (qn): 1080P 80, 720P 64,
// 480P 32; 0 leaves the source's own pick.
func (a *app) mobileStartQN() int {
	switch a.mobileDataCap() {
	case 1080:
		return 80
	case 720:
		return 64
	case 480:
		return 32
	}
	return 0
}

// mobileYTHeight is the cap as a YouTube height, 0 for the source's own pick.
func (a *app) mobileYTHeight() int {
	return a.mobileDataCap()
}

// mobileHGStartQuality picks the 红果 definition at or below the cap: the
// highest stream that fits, else the smallest above it when the service has
// nothing that low. The labels are whatever the service named them, so the
// choice is made from the streams' heights, not a fixed word.
func (a *app) mobileHGStartQuality(pb hg.Playback) string {
	cap := a.mobileDataCap()
	if cap <= 0 {
		return ""
	}
	best, bestH, fallback, fallbackH := "", 0, "", 0
	for _, s := range pb.Streams {
		name := strings.TrimSpace(s.Definition)
		if name == "" {
			name = strings.TrimSpace(s.Quality)
		}
		if name == "" {
			continue
		}
		h := s.Height
		if h <= 0 {
			h = leadingHeight(name)
		}
		if h <= 0 {
			continue
		}
		if h <= cap {
			if h > bestH {
				best, bestH = name, h
			}
		} else if fallbackH == 0 || h < fallbackH {
			fallback, fallbackH = name, h
		}
	}
	if best != "" {
		return best
	}
	return fallback
}

// leadingHeight is the digits a label opens with, as 720P's 720.
func leadingHeight(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}
