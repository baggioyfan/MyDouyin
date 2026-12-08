package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

const (
	splitFQBook = "7143038691944959011"
	splitFQCh1  = "7143038691944959101"
	splitFQCh2  = "7143038691944959102"
)

// splitFQServer serves two long chapters of one book, the first leading to
// the second.
func splitFQServer(t *testing.T) *httptest.Server {
	t.Helper()
	paras := make([]string, 80)
	for i := range paras {
		paras[i] = fmt.Sprintf("<p>第%d段，雨还在下。</p>", i+1)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(r.URL.Path, "/reader/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		next := ""
		if id == splitFQCh1 {
			next = splitFQCh2
		}
		state, _ := json.Marshal(map[string]any{"reader": map[string]any{"chapterData": map[string]any{
			"bookId": splitFQBook, "itemId": id, "bookName": "十日终焉", "title": "第一章 开始",
			"content": strings.Join(paras, ""), "nextItemId": next,
		}}})
		fmt.Fprintf(w, `<html><script>window.__INITIAL_STATE__=%s;</script></html>`, state)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// #341: MyFanqie dragged beside 抖音 reads in the side pane, with its own
// chips and search box and no picture; its reader leaves the main pane's
// player its keys; it swaps, goes full and vertical, and closes.
func TestSplitReadsFanqieBesideDouyin(t *testing.T) {
	a, tt := newFQTestApp(t, splitFQServer(t))
	const winW = float32(1100)                // newTester's
	const firstPara = "\u3000\u3000第1段，雨还在下。" // indented as the reader shows it

	a.dropMode(modeFanqie) // dragged from the mode menu onto the window's right
	tt.Frame()
	if !a.split.on || a.split.side != modeFanqie || a.mode != modeDouyin {
		t.Fatalf("drop MyFanqie: on %v, side %v, main %v", a.split.on, a.split.side, a.mode)
	}
	if !a.splitVideo.off {
		t.Fatal("the side pane shows a picture hole over MyFanqie")
	}
	for _, want := range []string{"我的书架", "书架", "书城", "榜单", "历史", "MyFanqie"} {
		if !tt.HasText(want) {
			t.Fatalf("side MyFanqie misses %q: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"副栏搜索", "副栏画面"} {
		if _, ok := tt.Find(gone); ok {
			t.Fatalf("side MyFanqie shows the video side's %q", gone)
		}
	}
	// Its pages start at the side pane's left, with no dock's room before them.
	if r, ok := tt.Find("我的书架"); !ok || r.X < winW/2 || r.X > winW/2+60 {
		t.Fatalf("我的书架 at %+v, want just right of %v", r, winW/2)
	}
	shotThemes(t, a, tt, "split-fanqie-shelf", nil)

	// The side's search box is its own, and typing in it keeps the window's keys away.
	click(t, tt, "搜索番茄小说")
	tt.Type("终焉")
	tt.Key(ui.Cmd, ui.Key4)
	tt.Frame()
	if a.split.picker.query != "终焉" || a.query != "" || a.mode != modeDouyin {
		t.Fatalf("typed beside: side query %q, main query %q, main %v", a.split.picker.query, a.query, a.mode)
	}
	click(t, tt, "清空搜索")

	click(t, tt, "书城")
	if a.fq.root != fqRootMall {
		t.Fatalf("书城 chip: root %v", a.fq.root)
	}
	click(t, tt, "书架")

	a.fqOpenChapter("", splitFQBook, splitFQCh1, 1) // as a shelf book's 继续阅读 does
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "chapter beside")
	if r, ok := tt.Find(firstPara); !ok || r.X < winW/2 {
		t.Fatalf("the chapter is not in the side pane: %+v %v", r, ok)
	}
	if _, ok := tt.Find("关闭分屏"); !ok {
		t.Fatal("the reader covers the side bar")
	}
	shotThemes(t, a, tt, "split-fanqie-reader", nil)
	// The main pane's player keeps its keys (→ seeks, ] speeds up); the book
	// takes the ones it leaves.
	speed := a.playSpeed()
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyBracketRight)
	tt.Frame()
	if a.fq.reader.itemID != splitFQCh1 || a.playSpeed() == speed {
		t.Fatalf("→ and ] beside: chapter %s, the main pane's speed %v (was %v)", a.fq.reader.itemID, a.playSpeed(), speed)
	}
	y := a.fq.reader.scroll.Y
	tt.Key(0, ui.KeyPageDown)
	tt.Frame()
	if a.fq.reader.scroll.Y <= y {
		t.Fatalf("PageDown beside left the chapter at %v", a.fq.reader.scroll.Y)
	}

	click(t, tt, "副栏全屏")
	if !a.split.zoomed || !tt.HasText(firstPara) {
		t.Fatalf("副栏全屏: zoomed %v, texts %q", a.split.zoomed, tt.Texts())
	}
	click(t, tt, "退出副栏全屏")
	click(t, tt, "改为上下分屏")
	if r, ok := tt.Find(firstPara); !a.split.vertical || !ok || r.Y < 760/2 {
		t.Fatalf("上下分屏: vertical %v, chapter at %+v", a.split.vertical, r)
	}
	click(t, tt, "改为左右分屏")

	// 交换主副栏: MyFanqie reads on in the main pane; 抖音 cannot go beside.
	click(t, tt, "交换主副栏")
	if a.mode != modeFanqie || a.split.side != modeNone || a.fq.reader.itemID != splitFQCh1 {
		t.Fatalf("swap: main %v, side %v, chapter %s", a.mode, a.split.side, a.fq.reader.itemID)
	}
	// Dragged beside again, it goes back with its chapter, and 抖音 comes back.
	a.dropMode(modeFanqie)
	tt.Frame()
	if a.mode != modeDouyin || a.split.side != modeFanqie || !tt.HasText(firstPara) {
		t.Fatalf("drop MyFanqie from the main pane: main %v, side %v", a.mode, a.split.side)
	}

	click(t, tt, "关闭分屏")
	if a.split.on || a.mode != modeDouyin || a.fq == nil {
		t.Fatalf("关闭分屏: on %v, main %v", a.split.on, a.mode)
	}
}

// A side pane 320 wide fits MyFanqie's shelf, chips and book detail.
func TestSplitFanqieFitsANarrowSide(t *testing.T) {
	a, tt := newFQTestApp(t, nil)
	a.dropMode(modeFanqie)
	a.split.percent = 100 * (1 - 320.0/1100)
	tt.Frame()
	for _, label := range []string{"导出", "榜单", "搜索番茄小说"} {
		r, ok := tt.Find(label)
		if !ok || r.X+r.W > 1100 || r.X < 1100-320 {
			t.Fatalf("%s at %+v (found %v), outside the side pane", label, r, ok)
		}
	}
	shotThemes(t, a, tt, "split-fanqie-narrow", nil)
}
