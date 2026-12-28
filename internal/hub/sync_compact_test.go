package hub

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// 同步文件是整个时间线 + 搜索记录，之前每个条目的签名封面 URL 就占了一半，
// 再加上不压缩，导致每次上传都吃掉免费网盘的大量流量。现在：封面不进同步
// 文件、条目按时间固定排序、整体 gzip 压缩，内容没变时导出字节稳定。
func TestSyncExportIsCompactGzip(t *testing.T) {
	l, _ := OpenLog("")
	longCover := "https://p3-pc-sign.douyinpic.com/tos-cn-p-0015/" + strings.Repeat("x", 400) + "?x-expires=1999999999&x-signature=abc"
	l.now = func() time.Time { return at(10) }
	l.Record(Item{Source: Douyin, ID: "v1", Title: "视频", Cover: longCover, WatchedAt: at(3)})
	l.now = func() time.Time { return at(20) }
	l.Record(Item{Source: Douyin, ID: "v2", Title: "视频2", Cover: longCover, WatchedAt: at(9)})
	l.RecordSearch("老地方", Douyin)

	data, err := l.Export()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		t.Fatalf("Export is not gzip: %q", data[:min(len(data), 16)])
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "x-signature") || strings.Contains(string(raw), "cover") {
		t.Fatalf("cover URL should not travel: %s", raw)
	}
	var p syncPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	// 新的在前，顺序固定
	if len(p.Watched) != 2 || p.Watched[0].ID != "v2" || p.Watched[1].ID != "v1" {
		t.Fatalf("watched order: %+v", p.Watched)
	}
	for _, it := range p.Watched {
		if it.Cover != "" {
			t.Fatalf("cover leaked for %s", it.ID)
		}
	}

	// 没有变化时导出字节稳定，手机端才能据此跳过重复上传。
	again, err := l.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Fatalf("Export is not deterministic: %d vs %d bytes", len(data), len(again))
	}

	// 压缩后应远小于同样条目带封面的 JSON。
	verbose, _ := json.Marshal(syncPayload{Version: 1, Watched: []Item{
		{Source: Douyin, ID: "v1", Title: "视频", Cover: longCover, WatchedAt: at(3)},
		{Source: Douyin, ID: "v2", Title: "视频2", Cover: longCover, WatchedAt: at(9)},
	}})
	if len(data) >= len(verbose) {
		t.Fatalf("gzip payload %d bytes not smaller than plain %d", len(data), len(verbose))
	}

	// 新设备收下后能恢复时间线，只是没有封面。
	b, _ := OpenLog("")
	if _, err := b.ImportMerge(data); err != nil {
		t.Fatal(err)
	}
	got := b.Recent(0)
	if len(got) != 2 || got[0].ID != "v2" || got[0].Title != "视频2" || got[1].ID != "v1" {
		t.Fatalf("timeline did not travel: %+v", got)
	}
	if len(b.Searches(0)) != 1 || b.Searches(0)[0].Text != "老地方" {
		t.Fatalf("search did not travel: %+v", b.Searches(0))
	}
}

// 本地已有封面的设备收到别的设备发来的（无封面）新进度时，不能把本地封面抹掉。
func TestImportMergeWithoutCoverKeepsLocalCover(t *testing.T) {
	a, _ := OpenLog("")
	a.Record(Item{Source: Douyin, ID: "v1", Title: "视频", Cover: "https://example.com/a.jpg", WatchedAt: at(3)})
	a.Record(Item{Source: Douyin, ID: "v1", Progress: 5 * time.Minute, WatchedAt: at(9)})

	b, _ := OpenLog("")
	b.Record(Item{Source: Douyin, ID: "v1", Title: "视频", WatchedAt: at(3)})
	payload, err := b.Export()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImportMerge(payload); err != nil {
		t.Fatal(err)
	}
	got := a.Recent(0)
	if len(got) != 1 || got[0].Cover != "https://example.com/a.jpg" || got[0].Progress != 5*time.Minute {
		t.Fatalf("local cover or progress lost: %+v", got)
	}
}

// 红果的记录只同步最近 5 天：更早的红果条目不上传到别的设备，但也还在本机
// 历史里；其它来源的旧记录照常同步。
func TestSyncExportKeepsOnlyFiveDaysOfHongguo(t *testing.T) {
	l, _ := OpenLog("")
	now := at(0).Add(10 * 24 * time.Hour)
	l.now = func() time.Time { return now }
	l.Record(Item{Source: Hongguo, ID: "old", Title: "很早看的红果", WatchedAt: now.Add(-6 * 24 * time.Hour)})
	l.Record(Item{Source: Hongguo, ID: "recent", Title: "最近看的红果", WatchedAt: now.Add(-4 * 24 * time.Hour)})
	l.Record(Item{Source: Douyin, ID: "dy", Title: "很久前的抖音", WatchedAt: now.Add(-30 * 24 * time.Hour)})

	data, err := l.Export()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	var p syncPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Watched) != 2 {
		t.Fatalf("want recent hongguo + old douyin, got %+v", p.Watched)
	}
	if p.Watched[0].ID != "recent" || p.Watched[1].ID != "dy" {
		t.Fatalf("wrong items travelled: %+v", p.Watched)
	}
	// 本机历史一点没少。
	if got := l.Recent(0); len(got) != 3 {
		t.Fatalf("local history shrank: %d items", len(got))
	}
}

// 旧版设备上传的未压缩 JSON 仍要能合并进来。
func TestImportMergeAcceptsLegacyPlainJSON(t *testing.T) {
	l, _ := OpenLog("")
	plain, err := json.Marshal(syncPayload{Version: 1, Watched: []Item{
		{Source: Douyin, ID: "v9", Title: "旧格式", Cover: "https://example.com/c.jpg", WatchedAt: at(5)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.ImportMerge(plain); err != nil {
		t.Fatalf("plain payload rejected: %v", err)
	}
	got := l.Recent(0)
	if len(got) != 1 || got[0].ID != "v9" || got[0].Cover != "https://example.com/c.jpg" {
		t.Fatalf("plain payload not merged: %+v", got)
	}
}
