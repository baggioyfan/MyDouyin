package tvbox

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	paired "douyin/internal/companion"
)

// A TV whose type-3 engine is a paired desktop's plays the desktop-loopback
// URL the engine hands out (#298): the request goes through the desktop's
// relay, which serves it only once the engine has handed that port out.
func TestLoopbackMediaGoesThroughTheDesktopRelay(t *testing.T) {
	movie := bytes.Repeat([]byte("0123456789"), 100)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chunk" || r.URL.Query().Get("id") != "fd37" || r.Header.Get("Referer") != "https://site.example/" {
			http.Error(w, "unexpected "+r.URL.String(), http.StatusTeapot)
			return
		}
		http.ServeContent(w, r, "movie.mp4", time.Time{}, bytes.NewReader(movie))
	}))
	defer media.Close()
	chunkURL := media.URL + "/chunk?id=fd37&thread=16&chunk=1024"

	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Spider JSON nested in a string, slashes escaped, as the engine sends it.
		io.WriteString(w, `{"code":0,"data":"{\"parse\":0,\"url\":\"`+strings.ReplaceAll(chunkURL, "/", `\\\/`)+`\"}"}`)
	}))
	defer engine.Close()

	srv := paired.NewServer(paired.ServerConfig{StateDir: t.TempDir(), Name: "书房电脑"}, paired.Handlers{
		EngineURL: func(context.Context) (string, error) { return engine.URL, nil },
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	tv := paired.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv-1", "客厅电视")
	code, _ := srv.NewCode()
	if _, err := tv.Pair(context.Background(), "127.0.0.1", srv.Port(), code); err != nil {
		t.Fatal(err)
	}

	// The TV knows the desktop by its LAN name; this test's LAN is loopback.
	c := New(Config{})
	c.directTr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, port, _ := net.SplitHostPort(addr); host == "desk.lan" {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	c.ConfigureCompanion("", "", strings.Replace(tv.EngineURL(), "127.0.0.1", "desk.lan", 1))

	get := func() *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, chunkURL, nil)
		req.Header.Set("Range", "bytes=10-19")
		req.Header.Set("Referer", "https://site.example/")
		resp, err := c.MediaClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := get()
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("before the engine handed the port out = %d, want 403 from the desktop relay", resp.StatusCode)
	}

	call, err := http.Post(tv.EngineURL()+"/spider/call", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, call.Body)
	call.Body.Close()

	resp = get()
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != string(movie[10:20]) {
		t.Fatalf("relayed range = %d %q, want 206 %q", resp.StatusCode, body, movie[10:20])
	}
	if resp.Request.URL.String() != chunkURL {
		t.Fatalf("response request = %s, want the engine's URL", resp.Request.URL)
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret") }))
	defer other.Close()
	resp, err = c.MediaClient().Get(other.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a desktop loopback port the engine never handed out = %d, want 403", resp.StatusCode)
	}
}
