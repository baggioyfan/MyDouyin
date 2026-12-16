package app

// The phone fq 听书's own checks: the session's state machine and the page
// furniture it grows in the reader. No network: the reader carries its
// chapters, the resolve errors post back and land on the page as a message.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/fq/tts"
	"douyin/internal/speech"
)

// resetMobFQL puts the listen session back at cold start.
func resetMobFQL(t *testing.T) {
	t.Helper()
	mobFQL.on, mobFQL.open = false, false
	mobFQL.loading, mobFQL.paused, mobFQL.ended = false, false, false
	mobFQL.errMsg, mobFQL.sourceID, mobFQL.bookID = "", "", ""
	mobFQL.title, mobFQL.cover = "", ""
	mobFQL.chapters, mobFQL.cur = nil, 0
	mobFQL.audio, mobFQL.speed, mobFQL.gen = nil, 1.0, 0
	t.Cleanup(func() { a := fqTestApp(); a.mobileFQListenStop() })
}

// fqListenReader pushes a reader with three chapters, the middle one open.
func fqListenReader(t *testing.T) *app {
	t.Helper()
	resetMobileFQ(t)
	resetMobFQL(t)
	a := fqTestApp()
	mobFQBook = &mobFQBookPage{sourceID: "fq", bookID: "b1", title: "书名", cover: "https://c/x.jpg"}
	mobFQRead = &mobFQReadPage{
		sourceID: "fq", bookID: "b1",
		title: "书名", covr: "https://c/x.jpg",
		cur:    1,
		itemID: "i2",
		chapters: []fq.ChapterMeta{
			{ItemID: "i1", Title: "第一章"},
			{ItemID: "i2", Title: "第二章"},
			{ItemID: "i3", Title: "第三章"},
		},
	}
	return a
}

// Start lifts the session off the reader: on, page open, at the reader's
// chapter, resolving the stream.
func TestMobileFQListenStartLiftsSession(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	if !mobFQL.on || !mobFQL.open {
		t.Fatalf("session not lifted: on=%v open=%v", mobFQL.on, mobFQL.open)
	}
	if mobFQL.cur != 1 || len(mobFQL.chapters) != 3 {
		t.Fatalf("session at wrong chapter: cur=%d n=%d", mobFQL.cur, len(mobFQL.chapters))
	}
	if mobFQL.bookID != "b1" || mobFQL.title != "书名" {
		t.Fatalf("session lost the book: %q %q", mobFQL.bookID, mobFQL.title)
	}
	if !mobFQL.loading {
		t.Fatal("session is not resolving the first stream")
	}
	a.mobileFQListenStop()
	if mobFQL.on || mobFQL.open || mobFQL.audio != nil {
		t.Fatalf("stop left the session behind: %+v", mobFQL)
	}
}

// A second start of the same book retakes the session at the reader's new
// chapter instead of stacking another one.
func TestMobileFQListenStartRetakesSameBook(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	oldGen := mobFQL.gen
	mobFQL.cur = 0
	mobFQRead.cur = 2
	mobFQRead.itemID = "i3"
	a.mobileFQListenStart()
	if mobFQL.cur != 2 {
		t.Fatalf("retake did not follow the reader: cur=%d", mobFQL.cur)
	}
	if mobFQL.gen == oldGen {
		t.Fatal("retake did not retire the old resolve")
	}
}

// The step walks one chapter and stops at the ends of the book.
func TestMobileFQListenStepBounds(t *testing.T) {
	a := fqListenReader(t)
	a.mobileFQListenStart()
	a.mobileFQListenStep(-1)
	if mobFQL.cur != 0 {
		t.Fatalf("prev landed at %d", mobFQL.cur)
	}
	a.mobileFQListenStep(-1) // the book's head: no earlier chapter
	if mobFQL.cur != 0 {
		t.Fatalf("head walk moved to %d", mobFQL.cur)
	}
	a.mobileFQListenStep(1)
	if mobFQL.cur != 1 {
		t.Fatalf("next landed at %d", mobFQL.cur)
	}
}

// The reader page with a live session draws the mini bar and, opened, the
// player slot: the furniture a tap on 听书 promises.
func TestMobileFQListenReaderShowsBarAndPlayer(t *testing.T) {
	a := fqListenReader(t)
	fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	a.mobileFQListenStart()
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("正在听书"); !ok {
		t.Fatal("the player page did not take the reader's body")
	}
	mobFQL.open = false
	mobFQL.loading = false // the bar then shows the chapter's own title
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("第二章"); !ok {
		t.Fatal("the mini bar is missing from the reader")
	}
}

// The 排版 sheet opens over the reader and the paper swatches ride the
// desktop's own settings fields.
func TestMobileFQTypesetSheet(t *testing.T) {
	a := fqListenReader(t)
	mobFQRead.content = &fq.ChapterContent{ItemID: "i2", Title: "第二章", Paragraphs: []string{"夜色落下来。"}}
	mobFQRead.typesetOpen = true
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	for _, want := range []string{"排版", "字号", "行距", "纸张主题", "段落缩进"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("typeset sheet is missing %q", want)
		}
	}
	a.fqPaperTheme = "sepia"
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 390, 780)
	if _, ok := tt.Find("羊皮"); !ok {
		t.Fatal("the sepia swatch did not mark itself on")
	}
	// The size stepper walks the desktop's clamped range.
	a.fqFontSize = 13
	a.fqFontSize = clampFQFontSize(a.fqFontSize - fqFontStep)
	if a.fqFontSize != fqMinFontSize {
		t.Fatalf("size clamped to %d, want %d", a.fqFontSize, fqMinFontSize)
	}
}

// fqStubVoice is a reader that answers without a device behind it.
type fqStubVoice struct{ speaks int }

func (v *fqStubVoice) Speak(text string, rate float64, done func(failed bool, message string)) error {
	v.speaks++
	return nil
}

func (v *fqStubVoice) Stop() error { return nil }

// The player page carries its own 朗读设置: the entry sits under the source
// pill, and the sheet behind it offers the two sources and a line to try.
func TestMobileFQVoiceSettingsOnPlayerPage(t *testing.T) {
	a := fqListenReader(t)
	oldTTS := fqListenTTS
	voice := &fqStubVoice{}
	fqListenTTS = func() (speech.Speaker, error) { return voice, nil }
	t.Cleanup(func() {
		fqListenTTS = oldTTS
		mobFQL.voice = nil
		mobFQL.settingsOpen = false
		a.fqTTS.provider = ""
		a.fqTTS.openAIBaseURL = ""
	})
	a.mobileFQListenStart()
	// Offline the resolve falls back to the phone's voice; a session with a
	// server stream reads 智能朗读, which is the state the page must name.
	mobFQL.mode = "smart"
	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 900, 700)
	if _, ok := tt.Find("朗读设置"); !ok {
		t.Fatal("the player page has no way into 朗读设置")
	}
	// A fresh session reads with 智能朗读, so that is what the line says.
	if _, ok := tt.Find("朗读：智能朗读 · 默认音色"); !ok {
		t.Fatal("the player page does not say what it reads with")
	}

	mobFQL.settingsOpen = true
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 900, 700)
	for _, want := range []string{"朗读设置", "朗读来源", "本机语音", "云端朗读", "试听一句"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("the sheet is missing %q", want)
		}
	}

	// 云端朗读 is the OpenAI-compatible endpoint the settings name, and it
	// only becomes the reader once an address is set.
	a.fqTTS.provider = tts.ProviderOpenAI
	mobFQL.voice = nil
	if v := a.mobileFQVoice(); v != nil {
		if _, cloud := v.(*mobFQCloudVoice); cloud {
			t.Fatal("cloud voice answered without an address")
		}
	}
	a.fqTTS.openAIBaseURL = "http://127.0.0.1:9/v1"
	a.fqTTS.openAIVoice = "echo"
	mobFQL.voice = nil
	v := a.mobileFQVoice()
	if _, ok := v.(*mobFQCloudVoice); !ok {
		t.Fatalf("cloud voice not chosen: %T", v)
	}
	// The line names whatever is reading: 智能朗读 while a server stream is
	// the source, the cloud voice once TTS 朗读 is the one in play.
	if label := a.mobileFQVoiceLabel(); label != "朗读：智能朗读 · 默认音色" {
		t.Fatalf("label says %q", label)
	}
	mobFQL.mode = "tts"
	if label := a.mobileFQVoiceLabel(); label != "朗读：云端 · echo" {
		t.Fatalf("label says %q", label)
	}
}

// fqStubAudio answers like the playinfo endpoint does for a pure-TTS book:
// the default tone has no sound, the reading voices do.
type fqStubAudio struct {
	asked []string
	tones []fq.ListenTone
	fail  map[string]bool
}

func (s *fqStubAudio) ListenAudioStream(_ context.Context, _, bookID, itemID, toneID string) (*fq.AudioStream, error) {
	s.asked = append(s.asked, toneID)
	if s.fail != nil && s.fail[toneID] {
		return nil, errors.New("fq: audio playinfo: NO_THIS_TONE")
	}
	return &fq.AudioStream{ItemID: itemID, URL: "https://example.invalid/" + toneID, ToneID: toneID}, nil
}

func (s *fqStubAudio) AudioTones(context.Context, string, string) []fq.ListenTone {
	return s.tones
}

// 智能朗读 is the only streamed source now: the default reading voice is
// asked for first, without any 真人 audio probe before it.
func TestMobileFQListenAsksReadingVoiceFirst(t *testing.T) {
	a := &app{}
	svc := &fqStubAudio{}
	stream, tone, err := a.mobileFQListenStream(context.Background(), svc, "700000", "800000")
	if err != nil || stream == nil || tone != "1" {
		t.Fatalf("stream=%v tone=%q err=%v", stream, tone, err)
	}
	if got := strings.Join(svc.asked, ","); got != "1" {
		t.Fatalf("asked tones %q, want just 1", got)
	}
}

// A voice the book no longer serves is skipped, and the walk still finds one
// that answers.
func TestMobileFQListenWalksPastADeadVoice(t *testing.T) {
	a := &app{}
	svc := &fqStubAudio{
		tones: []fq.ListenTone{{ID: "74", Label: "成熟大叔音升级版"}, {ID: "6", Label: "温柔淑女音"}},
		fail:  map[string]bool{"1": true, "74": true},
	}
	stream, tone, err := a.mobileFQListenStream(context.Background(), svc, "700000", "800000")
	if err != nil || stream == nil || tone != "6" {
		t.Fatalf("stream=%v tone=%q err=%v", stream, tone, err)
	}
	if got := strings.Join(svc.asked, ","); got != "1,74,6" {
		t.Fatalf("asked tones %q, want the two dead ones then 6", got)
	}
}

// The reading-voice walk skips the default tone and duplicates the book's
// own list, and it never gives up the default reader voice.
func TestMobileFQListenReadingTones(t *testing.T) {
	a := &app{}
	svc := &fqStubAudio{tones: []fq.ListenTone{{ID: "0"}, {ID: "1", Label: "默认"}, {ID: "64", Label: "成熟大叔"}}}
	got := strings.Join(a.mobileFQListenTones(context.Background(), svc, "700000"), ",")
	if got != "1,64" {
		t.Fatalf("tones %q, want 1,64", got)
	}
	if got := a.mobileFQListenTones(context.Background(), &fqStubAudio{}, ""); strings.Join(got, ",") != "1" {
		t.Fatalf("bare book tones %v, want the default reading voice", got)
	}
}

// The player carries its own 音色 page: the book's 智能朗读 voices by the name
// the official app shows, the one in play marked, and a tap switches both the
// voice and the chapter's stream.
func TestMobileFQListenTonePicker(t *testing.T) {
	a := fqListenReader(t)
	oldTTS := fqListenTTS
	fqListenTTS = func() (speech.Speaker, error) { return &fqStubVoice{}, nil }
	t.Cleanup(func() {
		fqListenTTS = oldTTS
		mobFQL.voice = nil
		mobFQL.pickOpen, mobFQL.tone = false, ""
		mobFQL.tones, mobFQL.tonesFor = nil, ""
	})
	a.mobileFQListenStart()
	mobFQL.mode = "smart"
	mobFQL.tone = "1"
	mobFQL.tones = []fq.ListenTone{
		{ID: "1", Label: "甜美少女音", Note: "感染力"},
		{ID: "6", Label: "温柔淑女音", Note: "温暖"},
	}
	mobFQL.tonesFor = mobFQL.bookID

	tt := fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 900, 700)
	if _, ok := tt.Find("音色"); !ok {
		t.Fatal("the player page has no way into 音色")
	}

	mobFQL.pickOpen = true
	tt = fqDraw(a, func(c *ui.Context) { a.mobileFQReadView(c) }, 900, 700)
	for _, want := range []string{"音色", "甜美少女音", "感染力", "温柔淑女音", "温暖"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("the 音色 page is missing %q", want)
		}
	}

	// A tap moves the session to that voice and closes the page.
	a.mobileFQListenUseTone("6")
	if mobFQL.tone != "6" {
		t.Fatalf("tone is %q, want 6", mobFQL.tone)
	}
	if mobFQL.pickOpen {
		t.Fatal("the 音色 page stayed open after a pick")
	}
	// The resolve underneath cannot answer offline, so the session lands on
	// TTS 朗读 -- the designed fallback when 智能朗读 has nothing to give.
	if mobFQL.mode != "smart" && mobFQL.mode != "tts" {
		t.Fatalf("mode is %q", mobFQL.mode)
	}
	if got := a.mobileFQListenToneLabel(); got != "温柔淑女音" {
		t.Fatalf("tone label says %q", got)
	}
}

// The book's voices are fetched once and kept: the picker and the resolve read
// the same list, and the synthetic default row never reaches either.
func TestMobileFQListenVoicesOncePerBook(t *testing.T) {
	a := fqListenReader(t)
	t.Cleanup(func() {
		mobFQL.tones, mobFQL.tonesFor = nil, ""
	})
	svc := &fqStubAudio{tones: []fq.ListenTone{{ID: "0", Label: "默认音色"}, {ID: "1", Label: "甜美少女音"}}}
	got := fqListenVoices(context.Background(), svc, "b1")
	if len(got) != 1 || got[0].Label != "甜美少女音" {
		t.Fatalf("voices %+v, want just the named one", got)
	}
	mobFQL.tones, mobFQL.tonesFor = got, "b1"
	if !mobileFQListenVoicesLoaded("b1") {
		t.Fatal("the session does not see its own list")
	}
	if mobileFQListenVoicesLoaded("b2") {
		t.Fatal("another book took this book's list")
	}
	_ = a
}
