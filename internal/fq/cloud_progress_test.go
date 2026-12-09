// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSyncCloudShelfMergesCloudProgressAndIsolatesCustomSources(t *testing.T) {
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cloudUnreadTS := base.Add(-10 * time.Minute)
	cloudReadTS := base.Add(-2 * time.Minute)
	localReadTS := base.Add(-30 * time.Minute)

	var historyOffsets []string
	var historyFirstLoads []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-agw-login", "1")
		switch r.URL.Path {
		case "/reading/bookapi/bookshelf/info/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"book_shelf_info":[`+
				`{"book_id":"7100000001","book_type":0,"add_shelf_time":1796600000},`+
				`{"book_id":"7100000002","book_type":0,"add_shelf_time":1796600001}`+
				`]}}`)
		case "/api/bookshelf/multidetail":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"detail_list":[`+
				`{"book_id":"7100000001","book_name":"未读新书","serial_count":"200"},`+
				`{"book_id":"7100000002","book_name":"在读老书","serial_count":"300"}`+
				`]}}`)
		case "/api/book/simple/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"bookList":[]}}`)
		case "/reading/bookapi/read_history/list/v:version/":
			q := r.URL.Query()
			if q.Get("book_type") != "0" {
				t.Errorf("book_type = %q, want 0", q.Get("book_type"))
			}
			historyOffsets = append(historyOffsets, q.Get("offset"))
			historyFirstLoads = append(historyFirstLoads, q.Get("is_first_load"))
			if q.Get("offset") == "0" {
				_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{`+
					`"has_more":true,"next_offset":50,"total":60,`+
					`"data_list":[`+
					`{"book_id_str":"7100000001","book_type":0,"item_id_str":"item-12","real_chapter_order":12,"chapter_name":"第十二章 迷雾","progress_rate":"0.45","para_index":8,"read_timestamp_ms":`+strconv.FormatInt(cloudUnreadTS.UnixMilli(), 10)+`},`+
					`{"book_id":"7100000099","book_type":2,"vid":"999","vid_index":5,"read_timestamp_ms":`+strconv.FormatInt(cloudUnreadTS.UnixMilli(), 10)+`}`+
					`]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{`+
				`"has_more":true,"next_offset":100,"total":200,`+
				`"data_list":[`+
				`{"book_id":7100000002,"book_type":0,"last_chapter_item_id":"item-55","chapter_index":55,"item_title":"第五十五章 决战","read_progress":72.5,"read_timestamp_ms":`+strconv.FormatInt(cloudReadTS.UnixMilli(), 10)+`}`+
				`]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestCloudService(t, srv, func() time.Time { return base })
	if _, err := svc.SetAuthCookieString("sessionid=sess-ok"); err != nil {
		t.Fatal(err)
	}
	// Pre-populate book 2 with older local progress and a third-party book with the same numeric ID.
	if _, err := svc.AddToShelf(ShelfItem{BookID: "7100000002", SourceID: BuiltinSourceID, Title: "在读老书"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetProgress(ShelfItem{
		BookID:         "7100000002",
		SourceID:       BuiltinSourceID,
		LastItemID:     "item-10",
		LastTitle:      "第十章 起程",
		LastOrder:      10,
		ParagraphIndex: 4,
		ScrollOffset:   0.2,
		LastReadAt:     localReadTS,
		LocalReadAt:    localReadTS,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddToShelf(ShelfItem{
		BookID:   "7100000001",
		SourceID: "custom-src",
		Title:    "第三方同ID书",
	}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.SyncCloudShelf(context.Background())
	if err != nil {
		t.Fatalf("SyncCloudShelf: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	// Must fetch at most 2 pages even though server advertises has_more=true on page 2.
	if len(historyOffsets) != 2 || historyOffsets[0] != "0" || historyOffsets[1] != "50" {
		t.Fatalf("history offsets = %v, want [0 50]", historyOffsets)
	}
	if historyFirstLoads[0] != "true" || historyFirstLoads[1] != "false" {
		t.Fatalf("is_first_load = %v, want [true false]", historyFirstLoads)
	}

	// Book 1 was unread locally -> cloud progress lands directly as initial progress.
	b1, ok := svc.GetShelfItem(BuiltinSourceID, "7100000001")
	if !ok {
		t.Fatal("book 1 missing")
	}
	if b1.LastItemID != "item-12" || b1.LastOrder != 12 || b1.LastTitle != "第十二章 迷雾" || b1.ParagraphIndex != 8 || b1.ScrollOffset != 0.45 {
		t.Fatalf("unread book 1 did not adopt cloud progress: %+v", b1)
	}
	if b1.CloudProgress == nil || b1.CloudProgress.ItemID != "item-12" || !b1.CloudProgress.UpdatedAt.Equal(cloudUnreadTS) {
		t.Fatalf("book 1 CloudProgress = %+v", b1.CloudProgress)
	}

	// Book 2 had local progress -> local progress stays intact, CloudProgress snapshot is recorded.
	b2, ok := svc.GetShelfItem(BuiltinSourceID, "7100000002")
	if !ok {
		t.Fatal("book 2 missing")
	}
	if b2.LastItemID != "item-10" || b2.LastOrder != 10 || b2.ParagraphIndex != 4 || !b2.LocalReadAt.Equal(localReadTS) {
		t.Fatalf("book 2 local progress was overwritten: %+v", b2)
	}
	if b2.CloudProgress == nil || b2.CloudProgress.ItemID != "item-55" || b2.CloudProgress.ChapterOrder != 55 || b2.CloudProgress.ProgressRate != 0.725 {
		t.Fatalf("book 2 CloudProgress = %+v", b2.CloudProgress)
	}

	// Custom source book with identical BookID must remain completely untouched.
	custom, ok := svc.GetShelfItem("custom-src", "7100000001")
	if !ok || custom.LastItemID != "" || custom.LastOrder != 0 || custom.CloudProgress != nil {
		t.Fatalf("custom source book was polluted: %+v", custom)
	}
}

func TestSyncCloudShelfProgressFailureBecomesWarningOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-agw-login", "1")
		switch r.URL.Path {
		case "/reading/bookapi/bookshelf/info/v:version/":
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"book_shelf_info":[{"book_id":"7100000001","book_type":0}]}}`)
		case "/api/bookshelf/multidetail":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"detail_list":[{"book_id":"7100000001","book_name":"十日终焉"}]}}`)
		case "/api/book/simple/info":
			_, _ = io.WriteString(w, `{"code":0,"message":"success","data":{"bookList":[]}}`)
		case "/reading/bookapi/read_history/list/v:version/":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestCloudService(t, srv, nil)
	if _, err := svc.SetAuthCookieString("sessionid=sess-ok"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.SyncCloudShelf(context.Background())
	if err != nil {
		t.Fatalf("shelf sync should not fail when read_history fails: %v", err)
	}
	if res.Added != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "read_history") {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestFetchCloudProgressUnauthMarksExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":101108,"message":"USER_NOT_LOGIN","data":null}`)
	}))
	defer srv.Close()

	svc := newTestCloudService(t, srv, nil)
	if _, err := svc.SetAuthCookieString("sessionid=sess-stale"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FetchCloudProgress(context.Background()); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("err = %v, want ErrSessionExpired", err)
	}
	if !svc.AuthStatus().Expired {
		t.Fatal("expected AuthStatus().Expired = true after code 101108")
	}
}

func TestUploadCloudProgressPayloadCooldownAndCustomIsolation(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var historyBodies []map[string]any
	var progressBodies []map[string]any
	var mode atomic.Int32 // 0=ok, 1=code 100 ban

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-agw-login", "1")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/reading/bookapi/read_history/update/v:version/":
			mu.Lock()
			historyBodies = append(historyBodies, body)
			mu.Unlock()
			if mode.Load() == 1 {
				_, _ = io.WriteString(w, `{"code":100,"message":"rate limited","data":{"min_ban_time":45}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{"update_fail_datas":[]}}`)
		case "/reading/bookapi/read_progress/upload/v1/":
			mu.Lock()
			progressBodies = append(progressBodies, body)
			mu.Unlock()
			_, _ = io.WriteString(w, `{"code":0,"message":"SUCCESS","data":{}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := newTestCloudService(t, srv, func() time.Time { return now })
	if _, err := svc.SetAuthCookieString("sessionid=sess-ok"); err != nil {
		t.Fatal(err)
	}

	// Custom source must make zero HTTP requests.
	if err := svc.UploadCloudProgress(context.Background(), CloudProgressUpload{
		SourceID:     "custom-src",
		BookID:       "7100000001",
		ItemID:       "item-1",
		ChapterOrder: 1,
	}); err != nil {
		t.Fatalf("custom source upload err = %v, want nil", err)
	}
	if len(historyBodies) != 0 || len(progressBodies) != 0 {
		t.Fatalf("custom source fired cloud requests: history=%d progress=%d", len(historyBodies), len(progressBodies))
	}

	// Built-in upload writes both read_history/update and read_progress/upload.
	err := svc.UploadCloudProgress(context.Background(), CloudProgressUpload{
		SourceID:       BuiltinSourceID,
		BookID:         "7100000001",
		BookTitle:      "十日终焉",
		ItemID:         "item-18",
		ChapterTitle:   "第十八章",
		ChapterOrder:   18,
		ProgressRate:   0.375,
		ParagraphIndex: 6,
		ReadAt:         now,
	})
	if err != nil {
		t.Fatalf("UploadCloudProgress: %v", err)
	}
	if len(historyBodies) != 1 || len(progressBodies) != 1 {
		t.Fatalf("got history=%d progress=%d, want 1 and 1", len(historyBodies), len(progressBodies))
	}
	ud := historyBodies[0]["update_datas"].([]any)[0].(map[string]any)
	if ud["book_id_str"] != "7100000001" || ud["item_id"] != "item-18" || ud["progress_rate"] != "0.3750" {
		t.Fatalf("unexpected history payload: %+v", ud)
	}
	pb := progressBodies[0]["books"].([]any)[0].(map[string]any)
	if pb["book_id"] != "7100000001" || pb["item_id"] != "item-18" || progressBodies[0]["write_mode"].(float64) != 1 {
		t.Fatalf("unexpected progress payload: %+v", progressBodies[0])
	}

	// Code 100 activates cooldown for 45s: subsequent upload inside cooldown returns ErrReportCooling with no HTTP call.
	mode.Store(1)
	if err := svc.UploadCloudProgress(context.Background(), CloudProgressUpload{
		SourceID:     BuiltinSourceID,
		BookID:       "7100000001",
		ItemID:       "item-19",
		ChapterOrder: 19,
	}); !errors.Is(err, ErrReportCooling) {
		t.Fatalf("expected ErrReportCooling on code 100, got %v", err)
	}
	callsAtBan := len(historyBodies)
	now = now.Add(20 * time.Second)
	if err := svc.UploadCloudProgress(context.Background(), CloudProgressUpload{
		SourceID:     BuiltinSourceID,
		BookID:       "7100000001",
		ItemID:       "item-19",
		ChapterOrder: 19,
	}); !errors.Is(err, ErrReportCooling) {
		t.Fatalf("expected ErrReportCooling during cooldown, got %v", err)
	}
	if len(historyBodies) != callsAtBan {
		t.Fatalf("cooldown leaked HTTP request: %d -> %d", callsAtBan, len(historyBodies))
	}

	// After 45s cooldown expires, upload resumes normally.
	mode.Store(0)
	now = now.Add(30 * time.Second)
	if err := svc.UploadCloudProgress(context.Background(), CloudProgressUpload{
		SourceID:     BuiltinSourceID,
		BookID:       "7100000001",
		ItemID:       "item-20",
		ChapterOrder: 20,
	}); err != nil {
		t.Fatalf("upload after cooldown failed: %v", err)
	}
	if len(historyBodies) != callsAtBan+1 {
		t.Fatalf("expected resumed upload, historyCalls=%d", len(historyBodies))
	}
}

func TestCompareCloudProgressRulesAndStorePersistence(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(15 * time.Minute)

	// 1. Cloud timestamp newer, different chapter -> prompts.
	cmp1 := CompareCloudProgress(
		LocalProgressSnapshot{ItemID: "c3", ChapterOrder: 3, ReadAt: t0},
		CloudProgress{ItemID: "c8", ChapterOrder: 8, UpdatedAt: t1},
		nil,
	)
	if !cmp1.ShouldPrompt || !cmp1.CloudNewer || !cmp1.Differs {
		t.Fatalf("case 1 = %+v, want ShouldPrompt=true", cmp1)
	}

	// 2. Local timestamp newer even if cloud order is higher -> does not prompt.
	cmp2 := CompareCloudProgress(
		LocalProgressSnapshot{ItemID: "c3", ChapterOrder: 3, ReadAt: t1},
		CloudProgress{ItemID: "c8", ChapterOrder: 8, UpdatedAt: t0},
		nil,
	)
	if cmp2.ShouldPrompt || cmp2.CloudNewer {
		t.Fatalf("case 2 = %+v, want ShouldPrompt=false", cmp2)
	}

	// 3. Equal timestamp -> breaks tie using TOC-calibrated chapter order.
	tocOrder := func(itemID string) int {
		switch itemID {
		case "c-a":
			return 4
		case "c-b":
			return 9
		default:
			return 0
		}
	}
	cmp3 := CompareCloudProgress(
		LocalProgressSnapshot{ItemID: "c-a", ChapterOrder: 0, ReadAt: t1},
		CloudProgress{ItemID: "c-b", ChapterOrder: 0, UpdatedAt: t1},
		tocOrder,
	)
	if !cmp3.ShouldPrompt || cmp3.ResolvedLocalOrder != 4 || cmp3.ResolvedCloudOrder != 9 {
		t.Fatalf("case 3 = %+v, want ShouldPrompt=true with orders 4->9", cmp3)
	}

	// 4. Same chapter with small drift (<8%) -> no prompt; large drift (>=8%) -> prompt.
	cmpSmall := CompareCloudProgress(
		LocalProgressSnapshot{ItemID: "c5", ChapterOrder: 5, ScrollRatio: 0.40, ReadAt: t0},
		CloudProgress{ItemID: "c5", ChapterOrder: 5, ProgressRate: 0.44, UpdatedAt: t1},
		nil,
	)
	if cmpSmall.ShouldPrompt {
		t.Fatalf("small in-chapter drift should not prompt: %+v", cmpSmall)
	}
	cmpLarge := CompareCloudProgress(
		LocalProgressSnapshot{ItemID: "c5", ChapterOrder: 5, ScrollRatio: 0.40, ReadAt: t0},
		CloudProgress{ItemID: "c5", ChapterOrder: 5, ProgressRate: 0.65, UpdatedAt: t1},
		nil,
	)
	if !cmpLarge.ShouldPrompt || !cmpLarge.SameChapter {
		t.Fatalf("large in-chapter drift should prompt: %+v", cmpLarge)
	}

	// 5. AutoSyncCloudProgress preference & CloudProgress persist across Store reload.
	dir := t.TempDir()
	st, err := NewStore(dir, func() time.Time { return t1 })
	if err != nil {
		t.Fatal(err)
	}
	if st.AutoSyncCloudProgress() {
		t.Fatal("AutoSyncCloudProgress should default to false")
	}
	if err := st.SetAutoSyncCloudProgress(true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToShelf(ShelfItem{BookID: "7100000005", SourceID: BuiltinSourceID, Title: "持久化测试"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyCloudProgress("7100000005", CloudProgress{
		ItemID:         "c9",
		ChapterTitle:   "第九章",
		ChapterOrder:   9,
		ProgressRate:   0.52,
		ParagraphIndex: 7,
		UpdatedAt:      t1,
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewStore(dir, func() time.Time { return t1 })
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.AutoSyncCloudProgress() {
		t.Fatal("AutoSyncCloudProgress did not persist")
	}
	got, ok := reloaded.GetShelfItem(BuiltinSourceID, "7100000005")
	if !ok || got.LastItemID != "c9" || got.LastOrder != 9 || got.ScrollOffset != 0.52 || got.CloudProgress == nil || got.CloudProgress.ItemID != "c9" {
		t.Fatalf("reloaded shelf item mismatch: ok=%v %+v", ok, got)
	}
}
