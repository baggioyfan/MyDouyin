// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"douyin/internal/fq"
)

func fqAutoReadTestServer(t *testing.T, bookID string, chapters map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := chapters[r.URL.Path]; ok {
			fmt.Fprint(w, body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFQAutoReadScrollSpeedPauseResumeAndManualScroll(t *testing.T) {
	const bookID = "7300000000000000001"
	const ch1ID = "7300000000000000101"
	paras := makeFQParagraphs(40, "滚动正文")
	srv := fqAutoReadTestServer(t, bookID, map[string]string{
		"/reader/" + ch1ID: fqReaderHTMLChapter(bookID, ch1ID, "清风录", "墨客", "第一章 起风", "", "", paras, nil),
	})

	a, tt := newFQTestApp(t, srv)
	tt.SetSize(960, 640)
	a.switchMode(modeFanqie)
	a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "chapter 1 load")
	tt.Frame()
	tt.Frame()

	rd := &a.fq.reader
	if rd.scroll.MaxY <= 300 {
		t.Fatalf("expected scrollable chapter, got MaxY=%v", rd.scroll.MaxY)
	}
	if rd.autoRead.active {
		t.Fatal("auto-read must default to off on open")
	}

	// Click toolbar button to start auto-read at default 120 字/分.
	if err := tt.Click("自动阅读"); err != nil {
		t.Fatalf("click 自动阅读: %v", err)
	}
	tt.Frame()
	if !rd.autoRead.active || rd.autoRead.paused || rd.autoRead.speedWPM() != fqAutoReadDefaultWPM {
		t.Fatalf("unexpected initial auto-read state: active=%v paused=%v wpm=%d",
			rd.autoRead.active, rd.autoRead.paused, rd.autoRead.speedWPM())
	}

	// Advance 2 seconds in 200ms slices at 120 字/分 -> scroll.Y moves forward smoothly.
	y0 := rd.scroll.Y
	for range 10 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	delta120 := rd.scroll.Y - y0
	if delta120 <= 1 {
		t.Fatalf("expected scroll progress at 120 字/分, got delta=%v", delta120)
	}

	// Switch to 快 (200 字/分) via preset button: scroll position must NOT reset,
	// and subsequent 2 seconds must travel farther than at 120 字/分.
	beforeSpeedY := rd.scroll.Y
	if err := tt.Click("快"); err != nil {
		t.Fatalf("click 快 preset: %v", err)
	}
	tt.Frame()
	if rd.autoRead.speedWPM() != fqAutoReadFastWPM {
		t.Fatalf("wpm after 快 preset = %d, want %d", rd.autoRead.speedWPM(), fqAutoReadFastWPM)
	}
	if rd.scroll.Y < beforeSpeedY-0.5 {
		t.Fatalf("changing speed reset scroll position: before=%v after=%v", beforeSpeedY, rd.scroll.Y)
	}
	y1 := rd.scroll.Y
	for range 10 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	delta200 := rd.scroll.Y - y1
	if delta200 <= delta120*1.25 {
		t.Fatalf("expected faster scroll at 200 字/分 than 120 字/分: delta120=%v delta200=%v", delta120, delta200)
	}

	// Hide control panel so body center is completely unobstructed, then click body to pause.
	if err := tt.Click("收起"); err != nil {
		t.Fatalf("click 收起: %v", err)
	}
	tt.Frame()
	tt.ClickAt(480, 340)
	tt.Frame()
	if !rd.autoRead.paused {
		t.Fatal("clicking reader body should pause auto-read")
	}
	pausedY := rd.scroll.Y
	for range 5 {
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
	if math.Abs(float64(rd.scroll.Y-pausedY)) > 0.1 {
		t.Fatalf("scroll moved while paused: %v -> %v", pausedY, rd.scroll.Y)
	}

	// Click reader body again to resume without resetting scroll.Y.
	tt.ClickAt(480, 340)
	tt.Frame()
	if rd.autoRead.paused {
		t.Fatal("clicking reader body again should resume auto-read")
	}
	if math.Abs(float64(rd.scroll.Y-pausedY)) > 1.0 {
		t.Fatalf("resuming reset scroll position: paused=%v resumed=%v", pausedY, rd.scroll.Y)
	}

	// Manual scroll to a further position updates baseline and never snaps back.
	manualY := min(rd.scroll.MaxY-80, rd.scroll.Y+240)
	rd.scroll.Y = manualY
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if rd.scroll.Y < manualY {
		t.Fatalf("auto-read snapped back after manual scroll: manual=%v now=%v", manualY, rd.scroll.Y)
	}
}

func TestFQAutoReadChapterEndAutoNextLockedAndDisabled(t *testing.T) {
	const bookID = "7300000000000000002"
	const ch1ID = "7300000000000000201"
	const ch2ID = "7300000000000000202"
	const ch3ID = "7300000000000000203"
	paras1 := makeFQParagraphs(25, "第一章")
	paras2 := makeFQParagraphs(25, "第二章")

	srv := fqAutoReadTestServer(t, bookID, map[string]string{
		"/reader/" + ch1ID: fqReaderHTMLChapter(bookID, ch1ID, "逐光", "墨客", "第一章 启程", "", ch2ID, paras1, nil),
		"/reader/" + ch2ID: fqReaderHTMLChapter(bookID, ch2ID, "逐光", "墨客", "第二章 前行", ch1ID, ch3ID, paras2, nil),
		"/reader/" + ch3ID: fqReaderHTMLChapter(bookID, ch3ID, "逐光", "墨客", "第三章 付费章", ch2ID, "", []string{"付费试读"}, map[string]any{"needPay": 1, "isPaidStory": true}),
	})

	a, tt := newFQTestApp(t, srv)
	tt.SetSize(960, 640)
	a.switchMode(modeFanqie)
	a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "chapter 1 load")
	tt.Frame()
	tt.Frame()

	rd := &a.fq.reader
	a.fqAutoReadStart()
	tt.Frame()

	// Disable 章末自动下一章 first: reaching chapter end pauses at bottom without advancing.
	rd.autoRead.autoNextOff = true
	rd.scroll.Y = rd.scroll.MaxY
	tt.Frame()
	tt.Advance(1 * time.Second)
	tt.Frame()
	if rd.itemID != ch1ID || !rd.autoRead.paused {
		t.Fatalf("with autoNext disabled: itemID=%q paused=%v, want ch1 paused", rd.itemID, rd.autoRead.paused)
	}

	// Enable 章末自动下一章 and resume: chapter 1 advances automatically into chapter 2.
	rd.autoRead.autoNextOff = false
	a.fqAutoReadTogglePause()
	tt.Frame()
	tt.Advance(1 * time.Second)
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return rd.itemID == ch2ID && rd.chapter != nil }, "auto-advance to chapter 2")
	tt.Frame()
	if !rd.autoRead.active || rd.autoRead.paused {
		t.Fatalf("expected auto-read to continue in chapter 2: active=%v paused=%v", rd.autoRead.active, rd.autoRead.paused)
	}

	// Reach end of chapter 2 -> chapter 3 is locked -> auto-read must stop gracefully.
	rd.scroll.Y = rd.scroll.MaxY
	tt.Frame()
	tt.Advance(1 * time.Second)
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return rd.itemID == ch3ID && rd.chapter != nil }, "load locked chapter 3")
	tt.Frame()
	if rd.autoRead.active {
		t.Fatal("expected auto-read to stop when next chapter is locked")
	}
}

func TestFQAutoReadPagedModeAdvancesByPageWordCount(t *testing.T) {
	const bookID = "7300000000000000003"
	const ch1ID = "7300000000000000301"
	const ch2ID = "7300000000000000302"
	paras1 := makeFQParagraphs(24, "翻页章一")
	paras2 := makeFQParagraphs(12, "翻页章二")

	srv := fqAutoReadTestServer(t, bookID, map[string]string{
		"/reader/" + ch1ID: fqReaderHTMLChapter(bookID, ch1ID, "流光", "墨客", "第一章 翻页", "", ch2ID, paras1, nil),
		"/reader/" + ch2ID: fqReaderHTMLChapter(bookID, ch2ID, "流光", "墨客", "第二章 续读", ch1ID, "", paras2, nil),
	})

	a, tt := newFQTestApp(t, srv)
	a.fqPageMode = "paged"
	tt.SetSize(960, 640)
	a.switchMode(modeFanqie)
	a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "paged chapter 1 load")
	tt.Frame()
	tt.Frame()

	rd := &a.fq.reader
	if rd.totalPages < 2 {
		t.Fatalf("expected multi-page chapter, got totalPages=%d", rd.totalPages)
	}

	a.fqAutoReadStart()
	a.fqAutoReadSetWPM(fqAutoReadMaxWPM) // 300 字/分 (5 字/秒)
	tt.Frame()
	if rd.autoRead.pageDuration < fqAutoReadMinPageSecs {
		t.Fatalf("pageDuration = %v, want >= %v", rd.autoRead.pageDuration, fqAutoReadMinPageSecs)
	}

	// Advance just enough to turn from page 0 to page 1.
	dur := rd.autoRead.pageDuration
	for elapsed := 0.0; elapsed < dur+0.5 && rd.pageIdx == 0; elapsed += 1.0 {
		tt.Advance(1 * time.Second)
		tt.Frame()
	}
	if rd.pageIdx != 1 {
		t.Fatalf("expected paged auto-read to flip to page 1, got pageIdx=%d (dur=%.2fs)", rd.pageIdx, dur)
	}

	// Jump to last page and let paged auto-read advance into chapter 2.
	rd.pageIdx = rd.totalPages - 1
	rd.pageSnap = true
	tt.Frame()
	tt.Frame()
	lastDur := rd.autoRead.pageDuration
	for elapsed := 0.0; elapsed < lastDur+1.0 && rd.itemID == ch1ID; elapsed += 1.0 {
		tt.Advance(1 * time.Second)
		tt.Frame()
	}
	waitFQ(t, a, tt, func() bool { return rd.itemID == ch2ID && rd.chapter != nil }, "paged auto-advance to chapter 2")
	tt.Frame()
	if !rd.autoRead.active {
		t.Fatal("expected paged auto-read to remain active in chapter 2")
	}
}

func TestFQAutoReadTTSMutualExclusionAndLifecycleStop(t *testing.T) {
	const bookID = "7300000000000000004"
	const ch1ID = "7300000000000000401"
	paras := makeFQParagraphs(20, "生命周期")
	srv := fqAutoReadTestServer(t, bookID, map[string]string{
		"/reader/" + ch1ID: fqReaderHTMLChapter(bookID, ch1ID, "归途", "墨客", "第一章 归途", "", "", paras, nil),
	})

	a, tt := newFQTestApp(t, srv)
	tt.SetSize(960, 640)
	a.switchMode(modeFanqie)
	a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "chapter load")
	tt.Frame()

	rd := &a.fq.reader
	// 1. TTS active -> starting auto-read stops TTS.
	a.fq.tts.state.Active = true
	a.fqAutoReadStart()
	tt.Frame()
	if a.fq.tts.state.Active {
		t.Fatal("starting auto-read must stop active TTS")
	}
	if !rd.autoRead.active {
		t.Fatal("auto-read should be active")
	}

	// 2. Starting TTS while auto-read is running stops auto-read.
	a.fq.tts.state.Active = true
	tt.Frame()
	if rd.autoRead.active {
		t.Fatal("active TTS must stop auto-read")
	}
	a.fq.tts.state.Active = false

	// 3. Leaving reader back to shelf (fqPop) stops auto-read.
	a.fqAutoReadStart()
	tt.Frame()
	a.fqPop()
	tt.Frame()
	if rd.autoRead.active {
		t.Fatal("fqPop leaving reader must stop auto-read")
	}

	// 4. Reopening chapter never auto-starts auto-read.
	a.fqOpenChapter(fq.BuiltinSourceID, bookID, ch1ID, 1)
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil }, "chapter reopen")
	tt.Frame()
	if rd.autoRead.active {
		t.Fatal("reopening chapter must not auto-start auto-read")
	}

	// 5. Switching away from Fanqie mode stops auto-read.
	a.fqAutoReadStart()
	tt.Frame()
	if !rd.autoRead.active {
		t.Fatal("expected auto-read active before mode switch")
	}
	a.switchMode(modeDouyin)
	tt.Frame()
	if rd.autoRead.active {
		t.Fatal("switching out of modeFanqie must stop auto-read")
	}
}
