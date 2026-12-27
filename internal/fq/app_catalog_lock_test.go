// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"testing"
	"time"
)

// A book_info vip_book/need_pay describes the whole book, not its chapters.
// 三体全集 is vip_book: 1 yet every chapter reads whole through the app
// channel, so the directory must not carry a lock on any of them.
func TestAppDirectoryDoesNotLockVIPBookChapters(t *testing.T) {
	raw := &appDirectoryRaw{
		BookInfo: &appDirectoryBook{
			BookID:   flexString("6983938353934634020"),
			BookName: "三体全集",
			VipBook:  flexInt(1),
			NeedPay:  flexInt(1),
			IsStory:  flexInt(1),
			SaleType: flexString("paid_publication"),
			BookType: flexInt(1),
		},
		ItemDataList: []appDirectoryItem{
			{ItemID: flexString("1"), Title: "第一章", VolumeName: "正文", FirstPassTime: flexInt(1700000000)},
			{ItemID: flexString("2"), Title: "第二章", VolumeName: "正文", FirstPassTime: flexInt(1700000100)},
		},
	}
	dir := buildAppDirectory("6983938353934634020", raw, time.Now())
	if dir == nil || len(dir.Chapters) != 2 {
		t.Fatalf("directory = %+v", dir)
	}
	for _, ch := range dir.Chapters {
		if ch.Locked || ch.LockReason != "" || ch.NeedPay != 0 || ch.PaidPublication || ch.PaidStory {
			t.Fatalf("chapter %s carries a whole-book lock: %+v", ch.ItemID, ch)
		}
	}
}

// An app-channel directory cached before the fix has every vip chapter marked
// locked; the next read must refetch it from the app channel instead of
// showing those stale locks for up to the 24h TTL.
func TestDirectoryCacheDropsOldAppSnapshotWithLocks(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	_, srv := newFakeAppServer(t)
	cacheDir := t.TempDir()

	cfg1 := DefaultConfig(cacheDir)
	cfg1.DisableOHG = true
	svc1, err := NewService(cfg1)
	if err != nil {
		t.Fatal(err)
	}
	old := &Directory{
		BookID:     "999",
		SourceID:   BuiltinSourceID,
		SourceName: SourceApp,
		Chapters: []ChapterMeta{
			{ItemID: "100", Title: "第一章", Locked: true, LockReason: LockReasonPaid, PaidPublication: true},
			{ItemID: "101", Title: "第二章", Locked: true, LockReason: LockReasonPaid, PaidPublication: true},
		},
	}
	if err := svc1.cache.PutDirectory(BuiltinSourceID, "999", old); err != nil {
		t.Fatal(err)
	}
	_ = svc1.Close()

	cfg2 := DefaultConfig(cacheDir)
	cfg2.DisableOHG = true
	cfg2.QPS = 100
	cfg2.Burst = 100
	cfg2.AppAPIOrigin = srv.URL
	cfg2.AppRegisterOrigin = srv.URL
	cfg2.WebBaseURL = srv.URL
	cfg2.SearchBaseURL = srv.URL
	cfg2.HTTPClient = srv.Client()
	svc2, err := NewService(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	defer svc2.Close()

	got, err := svc2.Directory(context.Background(), BuiltinSourceID, "999", false)
	if err != nil {
		t.Fatalf("directory: %v", err)
	}
	if got.SourceName != SourceApp {
		t.Fatalf("source = %q, want %q", got.SourceName, SourceApp)
	}
	if len(got.Chapters) != 3 {
		t.Fatalf("chapters = %d, want the app directory's 3 (stale snapshot reused?)", len(got.Chapters))
	}
	for _, ch := range got.Chapters {
		if ch.Locked {
			t.Fatalf("refetched chapter %s still locked", ch.ItemID)
		}
	}
}
