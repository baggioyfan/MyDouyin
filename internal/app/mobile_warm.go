package app

import (
	"context"
	"sync"
	"time"

	"douyin/internal/media"
)

// A feed that plays on the tap used to start every video from zero: the
// resolve, the proxy's reach check and its head fetch -- seconds on a phone's
// network -- all ran after the finger came down, and only then did the player
// begin. The desktop never pays this, because it preloads the next video
// ahead of the tap. These routes are the phone's way of the same: while a
// feed page rests, its stream route is prepared in the background, and the
// tap takes what is ready instead of making it.

// mobWarmKeep is how many routes are kept ready: the page that rests and the
// one a swipe would land on.
const mobWarmKeep = 2

// mobWarmRoute is one stream route prepared ahead of a tap. done closes once
// the worker answered, one way or the other; url and release are the route
// when it succeeded, written before done closes.
//
// dropped says the route lost its reason while it was still under way --
// evicted by age, left by the tests -- and the worker closes it as it lands.
// A route a taker claimed is neither in the book nor dropped: its release
// belongs to the taker, and a taker that walks away closes it itself.
type mobWarmRoute struct {
	done    chan struct{}
	url     string
	release func()
	dropped bool
}

// drop closes the route when it has landed, and marks it for the worker to
// close when it has not. Caller holds the lock. release is idempotent, so a
// route both paths reach closes once.
func (e *mobWarmRoute) drop() {
	if e.release != nil {
		e.release()
		return
	}
	e.dropped = true
}

var mobWarm = struct {
	mu    sync.Mutex
	order []string // by age, oldest first
	by    map[string]*mobWarmRoute
}{by: map[string]*mobWarmRoute{}}

// mobileWarmStart is the closure a feed item carries in warm: it primes this
// item's proxy route while its page rests -- the resolve, the proxy's reach
// check and the head of the stream fetched and cached, the very work a tap
// would otherwise stand and wait for.
func (a *app) mobileWarmStart(key string, resolve mobilePlayableFrom) func() {
	return func() {
		mobileWarmPrime(key, func() (string, func(), error) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			pl, err := resolve(ctx)
			if err != nil {
				return "", nil, err
			}
			return media.ExposePlayerProxy(context.Background(), pl.source, pl.opts, pl.vod)
		})
	}
}

// mobileWarmPrime prepares key's route in the background. One route per key:
// asking again while one is under way or ready costs a map lookup. The oldest
// beyond mobWarmKeep is dropped from the book and closed, whether it landed
// already or lands later.
func mobileWarmPrime(key string, makeRoute func() (string, func(), error)) {
	mobWarm.mu.Lock()
	if _, ok := mobWarm.by[key]; ok {
		mobWarm.mu.Unlock()
		return
	}
	e := &mobWarmRoute{done: make(chan struct{})}
	mobWarm.by[key] = e
	mobWarm.order = append(mobWarm.order, key)
	for len(mobWarm.order) > mobWarmKeep {
		old := mobWarm.order[0]
		mobWarm.order = mobWarm.order[1:]
		if e2 := mobWarm.by[old]; e2 != nil && e2 != e {
			delete(mobWarm.by, old)
			e2.drop()
		}
	}
	mobWarm.mu.Unlock()

	go func() {
		url, release, _ := makeRoute()
		mobWarm.mu.Lock()
		e.url, e.release = url, release
		landed := e.dropped
		mobWarm.mu.Unlock()
		if landed && release != nil {
			release()
		}
		close(e.done)
	}()
}

// mobileWarmTake hands over the route prepared for key, if there is one and
// it succeeded. The handover is the one read: the caller's release ends the
// route when playback moves on, as any exposed route's would. A taker
// that gives up while the preparation is still running marks the route for
// the worker to close as it lands.
func mobileWarmTake(ctx context.Context, key string) (string, func(), bool) {
	mobWarm.mu.Lock()
	e, ok := mobWarm.by[key]
	if ok {
		delete(mobWarm.by, key)
		for i, k := range mobWarm.order {
			if k == key {
				mobWarm.order = append(mobWarm.order[:i], mobWarm.order[i+1:]...)
				break
			}
		}
	}
	mobWarm.mu.Unlock()
	if !ok {
		return "", nil, false
	}
	select {
	case <-ctx.Done():
		mobWarm.mu.Lock()
		e.drop()
		mobWarm.mu.Unlock()
		return "", nil, false
	case <-e.done:
	}
	if e.url == "" {
		return "", nil, false
	}
	return e.url, e.release, true
}

// mobileWarmReset drops the book, for the tests; every route it held closes,
// the landed ones at once and the running ones when their worker lands.
func mobileWarmReset() {
	mobWarm.mu.Lock()
	for _, e := range mobWarm.by {
		e.drop()
	}
	mobWarm.by = map[string]*mobWarmRoute{}
	mobWarm.order = nil
	mobWarm.mu.Unlock()
}
