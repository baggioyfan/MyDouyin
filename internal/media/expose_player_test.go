package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A phone's own player needs what an external player's route now skips: Android
// plays neither MKV nor an hev1-tagged HEVC track, so the MKV/HEVC-TS remux and
// the hev1 rename have to stay on the phone's route. ExposeProxy is the external
// player's door and hands the bytes over as they are (upstream #30); this pins
// that ExposePlayerProxy, the phone's door, does not.
func TestExposePlayerProxyKeepsRemux(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "8")
		w.Header().Set("Accept-Ranges", "bytes")
		_, _ = w.Write(make([]byte, 8))
	}))
	defer srv.Close()

	route := func(t *testing.T, expose func(context.Context, string, StreamOptions, bool) (string, func(), error)) *proxyRoute {
		t.Helper()
		u, release, err := expose(context.Background(), srv.URL+"/clip.mp4", StreamOptions{}, true)
		if err != nil {
			t.Fatalf("expose: %v", err)
		}
		t.Cleanup(release)
		parsed, err := url.Parse(u)
		if err != nil {
			t.Fatalf("parse %q: %v", u, err)
		}
		// http://host/s/<token>/stream.mp4
		parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
		if len(parts) < 2 || parts[0] != "s" {
			t.Fatalf("unexpected route path in %q", u)
		}
		localProxy.mu.RLock()
		r := localProxy.routes[parts[1]]
		localProxy.mu.RUnlock()
		if r == nil {
			t.Fatalf("no route registered for %q", u)
		}
		return r
	}

	if r := route(t, ExposeProxy); !r.passthrough {
		t.Fatal("ExposeProxy is for external players: the bytes should go over as they are")
	}
	if r := route(t, ExposePlayerProxy); r.passthrough {
		t.Fatal("ExposePlayerProxy is for our own players: the route must keep the remux")
	}
}
