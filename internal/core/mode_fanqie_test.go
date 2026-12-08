package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"douyin/internal/fq"
)

// fakeFanqie serves a two-chapter book the way fanqienovel.com's web pages
// do; the app channel finds nothing there and falls back to them.
func fakeFanqie(t *testing.T, book string, chapters map[string][]string, order []string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/reader/directory/detail" {
			var list []map[string]any
			for i, id := range order {
				list = append(list, map[string]any{"itemId": id, "title": fmt.Sprintf("第%d章", i+1), "needPay": 0})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"chapterListWithVolume": [][]map[string]any{list}}})
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/reader/")
		paras, ok := chapters[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		raw, _ := json.Marshal(map[string]any{"reader": map[string]any{"chapterData": map[string]any{
			"bookId": book, "itemId": id, "bookName": "四季", "title": id, "content": "<p>" + strings.Join(paras, "</p><p>") + "</p>",
		}}})
		fmt.Fprintf(w, `<html><script>window.__INITIAL_STATE__=%s;</script></html>`, raw)
	}))
	t.Cleanup(srv.Close)
	old := newFQService
	newFQService = func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableOHG = true
		cfg.QPS, cfg.Burst = 100, 100
		cfg.WebBaseURL, cfg.SearchBaseURL, cfg.AppAPIOrigin, cfg.AppRegisterOrigin = srv.URL, srv.URL, srv.URL, srv.URL
		cfg.HTTPClient = srv.Client()
		return fq.NewService(cfg)
	}
	t.Cleanup(func() { newFQService = old })
}

func TestFanqieReaderResumesWhereItWasLeft(t *testing.T) {
	const book, ch1, ch2 = "7200000000000000001", "7200000000000000101", "7200000000000000102"
	fakeFanqie(t, book, map[string][]string{ch1: {"起风了。", "天黑了。"}, ch2: {"一", "二", "三", "四"}}, []string{ch1, ch2})
	c := startCore(t, Config{})

	var first ReadChapter
	if st := call(t, c, "GET", "/api/v1/fanqie/chapter?book="+book, nil, &first); st != http.StatusOK {
		t.Fatalf("first chapter: status %d", st)
	}
	if first.ItemID != ch1 || first.Index != 0 || first.Total != 2 || first.NextID != ch2 || first.PrevID != "" ||
		strings.Join(first.Paragraphs, "|") != "起风了。|天黑了。" || first.Paragraph != 0 {
		t.Fatalf("a new book opens at its first chapter, got %+v", first)
	}

	call(t, c, "POST", "/api/v1/fanqie/progress", ReadProgress{BookID: book, ItemID: ch2, Paragraph: 3}, nil)

	var again ReadChapter
	call(t, c, "GET", "/api/v1/fanqie/chapter?book="+book, nil, &again)
	if again.ItemID != ch2 || again.Index != 1 || again.PrevID != ch1 || again.Paragraph != 3 || len(again.Paragraphs) != 4 {
		t.Fatalf("reopening the book resumes at chapter 2, paragraph 3, got %+v", again)
	}
	var picked ReadChapter
	call(t, c, "GET", "/api/v1/fanqie/chapter?book="+book+"&item="+ch1, nil, &picked)
	if picked.ItemID != ch1 || picked.Paragraph != 0 {
		t.Fatalf("a chapter picked from the contents starts at its top, got %+v", picked)
	}

	var recent FeedPage
	call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=recent", nil, &recent)
	if len(recent.Items) != 1 || recent.Items[0].ID != book || recent.Items[0].Subtitle != "读到 第2章" {
		t.Fatalf("最近在读 = %+v", recent.Items)
	}
	var h struct{ Items []MediaCard }
	call(t, c, "GET", "/api/v1/hub/history", nil, &h)
	if len(h.Items) != 1 || h.Items[0].Source != ModeFanqie || h.Items[0].ID != book || h.Items[0].Subtitle != "读到第 2 章" {
		t.Fatalf("继续观看 = %+v", h.Items)
	}
}
