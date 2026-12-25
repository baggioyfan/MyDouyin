package app

import (
	"testing"

	"douyin/internal/plugin"
)

// TestMobileComicSource pins MyComic's entry in the phone's source table: it
// sits in the 插件 group next to 懂片帝, keeps its own mode, and carries the
// manifest's channels plus 漫源 and 我的.
func TestMobileComicSource(t *testing.T) {
	m := pluginMode("comic")
	idx := mobileSourceIndexOf(m)
	if idx < 0 {
		t.Fatal("MyComic has no phone source entry")
	}
	if got := modeGroupOf(m); got != modeGroupPlugin {
		t.Errorf("modeGroupOf(comic) = %v, want 插件", got)
	}
	if !mobileSearchable(m) {
		t.Error("MyComic must be searchable on the phone")
	}
	src := mobileSources[idx]
	if src.label != "MyComic" {
		t.Errorf("label = %q, want MyComic", src.label)
	}
	want := []string{"shelf", "explore", "category", "sources", "history", "me"}
	if len(src.roots) != len(want) {
		t.Fatalf("roots = %d, want %d", len(src.roots), len(want))
	}
	for i, r := range src.roots {
		if r.key != want[i] {
			t.Errorf("root %d = %q, want %q", i, r.key, want[i])
		}
	}
	// The lookup the source menu filters by must map the plugin mode to it.
	if mobileSourceIndexOf(m) != idx || mobileSourceIndex(m) != idx {
		t.Error("mobileSourceIndex does not find MyComic by its plugin mode")
	}
	if mobileSourceIndexOf(pluginMode("dongpian")) == idx {
		t.Error("懂片帝 and MyComic share a source index")
	}
}

// TestMobileComicCards pins the phone's conversion of plugin cards: the poster
// URL (a comic-img ticket) survives so the plugin's image client can resolve
// it, and a tap opens the comic's detail page.
func TestMobileComicCards(t *testing.T) {
	a := &app{}
	p := &pluginApp{id: "comic"}
	items := a.mobileComicCards(p, []plugin.CatalogCard{
		{ID: "src::c1", Title: "海边", PosterURL: "comic-img://ticket", Remarks: "连载中", Genres: []string{"日常"}},
		{ID: "src::c2", Title: "山间", PosterURL: "comic-img://ticket2", Actors: []string{"某人"}},
		{Title: "无编号"},
	})
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	if items[0].title != "海边" || items[0].cover != "comic-img://ticket" || items[0].desc != "连载中" {
		t.Errorf("item 0 = %+v", items[0])
	}
	if items[1].desc != "某人" {
		t.Errorf("item 1 desc = %q, want the author", items[1].desc)
	}
	if items[0].open == nil {
		t.Error("a card on the phone must open the detail page")
	}
}

// TestEnsureMobileComicPlugin pins the phone's first-launch install: the
// embedded comic bundle mounts when the platform is a handset and the desktop
// stays on the Plugin Market's on-demand install.
func TestEnsureMobileComicPlugin(t *testing.T) {
	t.Setenv("DY_FORCE_MOBILE", "1")
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()
	if _, ok := reg.Manifest("comic"); ok {
		t.Fatal("test registry unexpectedly preinstalled comic")
	}
	ensureMobileComicPlugin(reg)
	if _, ok := reg.Manifest("comic"); !ok {
		t.Fatal("ensureMobileComicPlugin did not install the embedded comic bundle")
	}

	t.Setenv("DY_FORCE_MOBILE", "")
	desk, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer desk.Close()
	ensureMobileComicPlugin(desk)
	if _, ok := desk.Manifest("comic"); ok {
		t.Fatal("desktop registry must not auto-install comic")
	}
}
