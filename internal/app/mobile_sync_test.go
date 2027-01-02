package app

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"douyin/internal/hub"
)

// 云同步只在本地导出的内容与云端不同时才 PUT：每轮 15 分钟的自动同步
// 若内容没变，之前也会把整个同步文件重传一遍，白白消耗网盘上传流量。
func TestSyncNeedsPutOnlyWhenContentDiffers(t *testing.T) {
	payload := []byte("gzip-bytes")
	if !syncNeedsPut(nil, payload) {
		t.Fatal("missing remote file must be uploaded")
	}
	if syncNeedsPut(payload, payload) {
		t.Fatal("identical remote and local must skip the upload")
	}
	if !syncNeedsPut(payload, []byte("newer")) {
		t.Fatal("changed local payload must be uploaded")
	}
	if !syncNeedsPut([]byte("older"), []byte("newer")) {
		t.Fatal("different remote and local must be uploaded")
	}
}

// 手机云同步不再每看一集就传一次：记一条观看只标记待同步，退出播放/离开
// 应用时才传一轮；文件改用 -mobile- 专属名，旧的共用文件只读一次做迁移，
// 不再被改写。
func TestMobileSyncWaitsForExitAndKeepsDesktopFiles(t *testing.T) {
	old := mobSync
	defer func() { mobSync = old }()
	mobSync.busy, mobSync.msg, mobSync.dirty, mobSync.gen, mobSync.at = "", "", false, 0, time.Time{}
	t.Setenv("DY_FORCE_MOBILE", "1")

	// The folder an older phone build left: the shared files, plus the desktop
	// backup's fanqie shelf beside them.
	legacy, err := hub.OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	legacy.Record(hub.Item{Source: hub.Hongguo, ID: "legacy-drama", Title: "旧手机上看的", Episode: 2, Progress: time.Minute})
	legacyHub, err := legacy.Export()
	if err != nil {
		t.Fatal(err)
	}
	const legacyShelf = `{"version":1,"items":[{"book_id":"8001","source_id":"fanqie","title":"NAS书架书","in_shelf":true}]}`
	const legacySources = `{"version":1,"sources":[]}`
	dav := &fakeDAV{
		dirs: map[string]bool{"/dav/": true},
		files: map[string][]byte{
			"/dav/mydouyin-sync.json":           legacyHub,
			"/dav/mydouyin-fanqie-shelf.json":   []byte(legacyShelf),
			"/dav/mydouyin-fanqie-sources.json": []byte(legacySources),
		},
	}
	srv := httptest.NewServer(dav)
	defer srv.Close()

	a := settingsApp(t, `{}`)
	a.posted = make(chan func(), 16)
	a.openHubLog()
	a.backup.dav = webdavConfig{URL: srv.URL + "/dav/", User: "me", Password: "dav-pass"}

	// Watching an episode marks the history dirty but sends nothing.
	a.recordItem(hub.Item{Source: hub.Hongguo, ID: "new-drama", Title: "新看的", Episode: 1, Progress: 10 * time.Second})
	if !mobSync.dirty {
		t.Fatal("a watch was not noted as unsynced")
	}
	if mobSync.busy != "" || len(dav.methods) != 0 {
		t.Fatalf("watching started a sync on its own: busy=%q methods=%v", mobSync.busy, dav.methods)
	}

	// Leaving the app syncs the session once.
	mobSync.msg = ""
	a.mobileSyncOnExit()
	drain(t, a, func() bool { return mobSync.msg != "" })
	if mobSync.msg != "已同步" {
		t.Fatalf("exit sync: %s", mobSync.msg)
	}
	if mobSync.dirty {
		t.Fatal("a clean round left the history dirty")
	}

	// The phone wrote its own files.
	syncName := "/dav/" + mobSyncFileName
	if len(dav.files[syncName]) == 0 {
		t.Fatalf("phone hub file %s was not written; files=%v", syncName, syncFileNames(dav.files))
	}
	if len(dav.files["/dav/"+mobFQShelfName]) == 0 {
		t.Fatalf("phone shelf %s was not written; files=%v", mobFQShelfName, syncFileNames(dav.files))
	}
	// The legacy contents were merged in on the way.
	if !containsWatch(dav.files[syncName], "legacy-drama") || !containsWatch(dav.files[syncName], "new-drama") {
		t.Fatal("migrated hub file misses a watch")
	}
	if got := a.hub.Recent(0); len(got) == 0 {
		t.Fatal("local hub is empty")
	}
	// The desktop's shared files were read, never rewritten.
	if string(dav.files["/dav/mydouyin-sync.json"]) != string(legacyHub) {
		t.Fatal("legacy hub file was overwritten")
	}
	if string(dav.files["/dav/mydouyin-fanqie-shelf.json"]) != legacyShelf || string(dav.files["/dav/mydouyin-fanqie-sources.json"]) != legacySources {
		t.Fatal("desktop fanqie backup files were overwritten")
	}
	if !strings.Contains(string(dav.files["/dav/"+mobFQShelfName]), "8001") {
		t.Fatalf("migrated shelf misses the old book: %s", dav.files["/dav/"+mobFQShelfName])
	}
}

func syncFileNames(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// containsWatch tells whether a gzipped hub export holds a watch by its id.
func containsWatch(payload []byte, id string) bool {
	if len(payload) == 0 {
		return false
	}
	l, err := hub.OpenLog("")
	if err != nil {
		return false
	}
	if _, err := l.ImportMerge(payload); err != nil {
		return false
	}
	for _, it := range l.Recent(0) {
		if it.ID == id {
			return true
		}
	}
	return false
}
