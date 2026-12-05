package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDAV is a WebDAV server with one account: folders and files in memory.
type fakeDAV struct {
	mu      sync.Mutex
	dirs    map[string]bool
	files   map[string][]byte
	methods []string
}

func (f *fakeDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "me" || p != "dav-pass" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.methods = append(f.methods, r.Method+" "+r.URL.Path)
	switch r.Method {
	case "PROPFIND":
		if !f.dirs[r.URL.Path] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
	case "MKCOL":
		if f.dirs[r.URL.Path] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.dirs[r.URL.Path] = true
		w.WriteHeader(http.StatusCreated)
	case http.MethodPut:
		if !f.dirs[path.Dir(r.URL.Path)+"/"] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.files[r.URL.Path], _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		b, ok := f.files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(b)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func settingsApp(t *testing.T, json string) *app {
	t.Helper()
	file := filepath.Join(t.TempDir(), "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	return a
}

// One computer uploads its settings to a WebDAV folder it makes; another
// restores them, but keeps its own secrets, proxy and machine settings, and
// neither the backup nor settings.json carries the WebDAV password (#189).
func TestSettingsBackupThroughWebDAV(t *testing.T) {
	t.Parallel()
	dav := &fakeDAV{dirs: map[string]bool{"/dav/": true}, files: map[string][]byte{}}
	srv := httptest.NewServer(dav)
	defer srv.Close()
	ctx := context.Background()

	from := settingsApp(t, `{"autoNext":true,"danmaku":false,"danmakuBlock":["剧透"],"volume":0.5,
		"hgSignerToken":"from-token","proxyUrl":"http://127.0.0.1:7890","companion":true,
		"aiSub":{"baseUrl":"https://asr.example","apiKey":"sk-from","model":"whisper"}}`)
	from.backup.dav = webdavConfig{URL: srv.URL + "/dav/MyDouyin", User: "me", Password: "dav-pass"}
	if err := from.saveWebDAV(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(webdavFile(from.settingsFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("webdav.json: %v, mode %v", err, st.Mode())
	}
	d := davClient{cfg: from.backup.dav, http: srv.Client()}
	if _, err := d.download(ctx); err == nil || !strings.Contains(err.Error(), "云端还没有备份") {
		t.Fatalf("download before any upload: %v", err)
	}
	data, err := from.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := d.upload(ctx, data); err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	made := slices.Contains(dav.methods, "MKCOL /dav/MyDouyin/")
	uploaded := string(dav.files["/dav/MyDouyin/"+webdavBackupName])
	dav.mu.Unlock()
	if !made || uploaded == "" {
		t.Fatalf("the folder was not made or the backup not put: %v", dav.methods)
	}
	saved, _ := os.ReadFile(from.settingsFile)
	for _, secret := range []string{"from-token", "sk-from", "127.0.0.1:7890", "dav-pass"} {
		if strings.Contains(uploaded, secret) {
			t.Fatalf("the backup carries %q:\n%s", secret, uploaded)
		}
		if secret == "dav-pass" && strings.Contains(string(saved), secret) {
			t.Fatal("settings.json carries the WebDAV password")
		}
	}

	to := settingsApp(t, `{"autoNext":false,"danmaku":true,"volume":1,"hgSignerToken":"to-token",
		"proxyUrl":"socks5://10.0.0.1:1080","aiSub":{"apiKey":"sk-to"}}`)
	got, err := davClient{cfg: from.backup.dav, http: srv.Client()}.download(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := to.restoreSettings(got); err != nil {
		t.Fatal(err)
	}
	again := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	again.loadSettings(to.settingsFile) // as after a restart
	for _, b := range []*app{to, again} {
		s := b.current()
		if !s.AutoNext || s.Danmaku || s.Volume != 0.5 || !slices.Equal(s.DanmakuBlock, []string{"剧透"}) {
			t.Fatalf("restored settings: %+v", s)
		}
		if s.HGSignerToken != "to-token" || s.ProxyURL != "socks5://10.0.0.1:1080" || s.Companion {
			t.Fatalf("this computer's own settings changed: token=%q proxy=%q companion=%v", s.HGSignerToken, s.ProxyURL, s.Companion)
		}
		if s.AISub == nil || s.AISub.BaseURL != "https://asr.example" || s.AISub.Model != "whisper" || s.AISub.APIKey != "sk-to" {
			t.Fatalf("AI 字幕: %+v", s.AISub)
		}
	}

	wrong := davClient{cfg: webdavConfig{URL: srv.URL + "/dav/MyDouyin/", User: "me", Password: "nope"}, http: srv.Client()}
	if err := wrong.upload(ctx, data); err == nil || !strings.Contains(err.Error(), "用户名或密码不对") {
		t.Fatalf("wrong password: %v", err)
	}
}

// A restore refuses what is not a backup, a damaged one and a newer format,
// and leaves the settings as they were; a setting the backup is older than
// starts at its default.
func TestSettingsRestoreRefusesAndFillsDefaults(t *testing.T) {
	t.Parallel()
	a := settingsApp(t, `{"autoNext":true,"volume":0.3}`)
	before, _ := os.ReadFile(a.settingsFile)
	for name, b := range map[string]string{
		"not json":   `{"format":"mydouyin-settings",`,
		"other json": `{"autoNext":false}`,
		"damaged":    `{"format":"mydouyin-settings","version":1,"settings":"oops"}`,
		"newer":      `{"format":"mydouyin-settings","version":2,"settings":{"autoNext":false}}`,
	} {
		if _, err := a.restoreSettings([]byte(b)); err == nil {
			t.Fatalf("%s: restored", name)
		}
		if now, _ := os.ReadFile(a.settingsFile); string(now) != string(before) || !a.autoNext {
			t.Fatalf("%s: the settings changed", name)
		}
	}

	if _, err := a.restoreSettings([]byte(`{"format":"mydouyin-settings","version":1,"settings":{"autoNext":false}}`)); err != nil {
		t.Fatal(err)
	}
	if s := a.current(); s.AutoNext || s.Volume != 1 || !s.Danmaku || s.HGNextSeason != nil {
		t.Fatalf("an older backup's missing settings: %+v", s)
	}
}
